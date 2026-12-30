package app

import (
	"context"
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

// planRequestBudgetWithRepo loads the lightweight context projection in
// bounded backward pages and applies the ADR-0014 whole-unit budget.
func planRequestBudgetWithRepo(
	ctx context.Context,
	repo ports.DialogueRepository,
	model ports.ChatModel,
	params domain.GenerationParams,
	systemPrompt string,
	preserveThinking bool,
	tools []ports.ToolDefinition,
	logger *slog.Logger,
) (requestBudget, error) {
	reporter, ok := model.(ports.ContextWindowReporter)
	if !ok {
		history, err := loadAllContext(ctx, repo, preserveThinking)
		if err != nil {
			return requestBudget{}, err
		}
		return unfittedBudget(params, history, tools), nil
	}
	window := reporter.ContextWindowTokens()
	if window <= 0 {
		history, err := loadAllContext(ctx, repo, preserveThinking)
		if err != nil {
			return requestBudget{}, err
		}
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

	trimmed, used, err := loadBudgetedContext(ctx, repo, preserveThinking, avail, window)
	if err != nil {
		return requestBudget{}, err
	}
	return requestBudget{
		messages:      trimmed,
		params:        effective,
		tools:         tools,
		window:        window,
		messageBudget: avail,
		historyCost:   used,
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

func loadAllContext(
	ctx context.Context,
	repo ports.DialogueRepository,
	preserveThinking bool,
) ([]ports.ChatMessage, error) {
	var groups [][]ports.ChatMessage
	before := int64(0)
	for {
		page, err := repo.ContextGroups(ctx, ports.ContextQuery{
			PreserveThinking: preserveThinking,
			BeforeSeq:        before,
			Limit:            ports.DefaultContextGroupLimit,
		})
		if err != nil {
			return nil, err
		}
		if len(page.Groups) == 0 {
			break
		}
		for _, group := range page.Groups {
			groups = append(groups, contextGroupMessages(group))
		}
		if !page.HasMore {
			break
		}
		before = page.Groups[len(page.Groups)-1].Seq
	}
	history := make([]ports.ChatMessage, 0)
	for i := len(groups) - 1; i >= 0; i-- {
		history = append(history, groups[i]...)
	}
	return history, nil
}

func loadBudgetedContext(
	ctx context.Context,
	repo ports.DialogueRepository,
	preserveThinking bool,
	avail, window int,
) ([]ports.ChatMessage, int, error) {
	var selected [][]ports.ChatMessage
	used := 0
	newest := true
	stopped := false
	before := int64(0)
	for !stopped {
		page, err := repo.ContextGroups(ctx, ports.ContextQuery{
			PreserveThinking: preserveThinking,
			BeforeSeq:        before,
			Limit:            ports.DefaultContextGroupLimit,
		})
		if err != nil {
			return nil, 0, err
		}
		if len(page.Groups) == 0 {
			break
		}
		for _, group := range page.Groups {
			messages := contextGroupMessages(group)
			cost := messagesTokens(messages)
			if newest {
				newest = false
				if cost > avail {
					return nil, 0, fmt.Errorf(
						"%w: context window %d tokens is too small for the new message (%d tokens needed, %d available)",
						domain.ErrContextBudgetExhausted,
						window,
						cost,
						avail,
					)
				}
			}
			if used+cost > avail {
				stopped = true
				break
			}
			selected = append(selected, messages)
			used += cost
		}
		if stopped || !page.HasMore {
			break
		}
		before = page.Groups[len(page.Groups)-1].Seq
	}
	history := make([]ports.ChatMessage, 0)
	for i := len(selected) - 1; i >= 0; i-- {
		history = append(history, selected[i]...)
	}
	return history, used, nil
}

func contextGroupMessages(group ports.ContextGroup) []ports.ChatMessage {
	out := make([]ports.ChatMessage, 0, len(group.Messages))
	for _, msg := range group.Messages {
		out = append(out, ports.ChatMessage{
			Role:             msg.Role,
			Content:          msg.Text,
			ReasoningContent: msg.Reasoning,
		})
	}
	return out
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
