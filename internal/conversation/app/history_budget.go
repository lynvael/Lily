package app

import (
	"fmt"
	"log/slog"
	"unicode/utf8"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

const (
	requestOverheadTokens = 128
	messageOverheadTokens = 4
	runesPerToken         = 2
)

// requestBudget is the model-facing request plan for one reply after fitting
// the persistent history to the model's context window.
type requestBudget struct {
	messages      []ports.ChatMessage
	params        domain.GenerationParams
	tools         []ports.ToolDefinition
	window        int // 0 = no window reported; budgeting disabled
	messageBudget int // tokens available for history plus transient tool messages
	historyCost   int
}

func planRequestBudget(
	model ports.ChatModel,
	params domain.GenerationParams,
	systemPrompt string,
	history []ports.ChatMessage,
	tools []ports.ToolDefinition,
	logger *slog.Logger,
) (requestBudget, error) {
	reporter, ok := model.(ports.ContextWindowReporter)
	if !ok {
		return unfittedBudget(params, history, tools), nil
	}
	window := reporter.ContextWindowTokens()
	if window <= 0 {
		return unfittedBudget(params, history, tools), nil
	}

	effective := params
	effective.MaxTokens = outputReserve(window, params.MaxTokens)

	avail := messageBudgetTokens(window, systemPrompt, effective.MaxTokens, tools)
	if avail <= 0 && len(tools) > 0 {
		if logger != nil {
			logger.Warn(
				"conversation: dropping tools to fit context window",
				"window", window,
				"system_prompt_tokens", estimateTokens(systemPrompt),
				"max_tokens", effective.MaxTokens,
			)
		}
		tools = nil
		avail = messageBudgetTokens(window, systemPrompt, effective.MaxTokens, tools)
	}
	if avail <= 0 {
		return requestBudget{}, fmt.Errorf(
			"%w: context window %d tokens is too small for the system prompt, reply length and the new message",
			domain.ErrContextBudgetExhausted,
			window,
		)
	}

	trimmed, err := trimHistoryToBudget(history, avail, window)
	if err != nil {
		return requestBudget{}, err
	}
	return requestBudget{
		messages:      trimmed,
		params:        effective,
		tools:         tools,
		window:        window,
		messageBudget: avail,
		historyCost:   messagesTokens(trimmed),
	}, nil
}

func unfittedBudget(
	params domain.GenerationParams,
	history []ports.ChatMessage,
	tools []ports.ToolDefinition,
) requestBudget {
	return requestBudget{
		messages:      history,
		params:        params,
		tools:         tools,
		messageBudget: -1,
	}
}

// checkTransient verifies that the persistent history plus the transient
// tool-round messages still fit the window budget.
func (b requestBudget) checkTransient(transient []ports.ChatMessage) error {
	if b.window == 0 {
		return nil
	}
	if b.historyCost+messagesTokens(transient) <= b.messageBudget {
		return nil
	}
	return fmt.Errorf(
		"%w: context window %d tokens is too small for the tool results of this reply",
		domain.ErrContextBudgetExhausted,
		b.window,
	)
}

func messageBudgetTokens(window int, systemPrompt string, maxTokens int, tools []ports.ToolDefinition) int {
	return window - requestOverheadTokens - estimateTokens(systemPrompt) - maxTokens - estimateToolsTokens(tools)
}

// trimHistoryToBudget keeps whole conversation units newest to oldest until
// the next older unit no longer fits.
func trimHistoryToBudget(history []ports.ChatMessage, avail, window int) ([]ports.ChatMessage, error) {
	units := splitHistoryUnits(history)
	if len(units) == 0 {
		return history, nil
	}
	newestIndex := len(units) - 1
	newestCost := messagesTokens(units[newestIndex])
	if newestCost > avail {
		return nil, fmt.Errorf(
			"%w: context window %d tokens is too small for the new message (%d tokens needed, %d available)",
			domain.ErrContextBudgetExhausted,
			window,
			newestCost,
			avail,
		)
	}

	start := newestIndex
	used := newestCost
	for start > 0 {
		cost := messagesTokens(units[start-1])
		if used+cost > avail {
			break
		}
		start--
		used += cost
	}
	if start == 0 {
		return history, nil
	}
	trimmed := make([]ports.ChatMessage, 0)
	for _, unit := range units[start:] {
		trimmed = append(trimmed, unit...)
	}
	return trimmed, nil
}

// splitHistoryUnits groups consecutive user messages and the assistant
// messages that follow them into one unit. Leading assistant-only messages
// form their own oldest unit.
func splitHistoryUnits(history []ports.ChatMessage) [][]ports.ChatMessage {
	units := make([][]ports.ChatMessage, 0, len(history))
	currentClosed := true
	for _, msg := range history {
		if msg.Role == domain.RoleUser {
			if currentClosed {
				units = append(units, nil)
				currentClosed = false
			}
		} else {
			if len(units) == 0 {
				units = append(units, nil)
			}
			currentClosed = true
		}
		last := len(units) - 1
		units[last] = append(units[last], msg)
	}
	return units
}

func outputReserve(window, maxTokens int) int {
	quarter := window / 4
	if quarter < 1 {
		quarter = 1
	}
	if maxTokens < quarter {
		return maxTokens
	}
	return quarter
}

func estimateTokens(text string) int {
	if text == "" {
		return 0
	}
	return (utf8.RuneCountInString(text) + runesPerToken - 1) / runesPerToken
}

func messageTokens(msg ports.ChatMessage) int {
	cost := estimateTokens(msg.Content) + estimateTokens(msg.ReasoningContent) + messageOverheadTokens
	for _, call := range msg.ToolCalls {
		cost += estimateTokens(call.Name) + estimateTokens(call.Arguments)
	}
	return cost
}

func messagesTokens(messages []ports.ChatMessage) int {
	total := 0
	for _, msg := range messages {
		total += messageTokens(msg)
	}
	return total
}

func estimateToolsTokens(tools []ports.ToolDefinition) int {
	total := 0
	for _, tool := range tools {
		total += estimateTokens(tool.Name)
		total += estimateTokens(tool.Description)
		total += estimateTokens(string(tool.Parameters))
	}
	return total
}
