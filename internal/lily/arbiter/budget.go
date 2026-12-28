package arbiter

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	fallbackContextWindowTokens = 16384

	outputReserveTokens   = 256
	requestOverheadTokens = 128
	runesPerToken         = 2

	systemPromptShare = 15
	contextShare      = 35
	currentReplyShare = 25
	userPhraseShare   = 25
)

type stateDTO struct {
	SystemPrompt string `json:"systemPrompt,omitempty"`
	Context      string `json:"context,omitempty"`
	CurrentReply string `json:"currentReply,omitempty"`
	UserPhrase   string `json:"userPhrase"`
}

type stateInputs struct {
	systemPrompt string
	context      string
	currentReply string
	userPhrase   string
}

type stateRunes struct {
	systemPrompt int
	context      int
	currentReply int
	userPhrase   int
}

func buildState(windowTokens int, instructions string, in stateInputs) (json.RawMessage, error) {
	trimmed, err := trimStateToWindow(windowTokens, instructions, in)
	if err != nil {
		return nil, err
	}
	state := stateDTO{
		SystemPrompt: trimmed.systemPrompt,
		Context:      trimmed.context,
		CurrentReply: trimmed.currentReply,
		UserPhrase:   trimmed.userPhrase,
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("lily: encode state: %w", err)
	}
	return raw, nil
}

func trimStateToWindow(windowTokens int, instructions string, in stateInputs) (stateInputs, error) {
	instructionTokens := estimateTokens(instructions)
	usableTokens := windowTokens - outputReserveTokens - requestOverheadTokens - instructionTokens
	if usableTokens <= 0 {
		return stateInputs{}, fmt.Errorf(
			"%w: context window %d tokens cannot fit instructions (%d tokens) and reserves (%d output + %d request)",
			ErrInvalidConfig,
			windowTokens,
			instructionTokens,
			outputReserveTokens,
			requestOverheadTokens,
		)
	}
	maxInt := int(^uint(0) >> 1)
	if usableTokens > maxInt/100/runesPerToken {
		return stateInputs{}, fmt.Errorf("%w: context window %d tokens is too large", ErrInvalidConfig, windowTokens)
	}
	usableRunes := usableTokens * runesPerToken
	demands := stateRunes{
		systemPrompt: utf8.RuneCountInString(in.systemPrompt),
		context:      utf8.RuneCountInString(in.context),
		currentReply: utf8.RuneCountInString(in.currentReply),
		userPhrase:   utf8.RuneCountInString(in.userPhrase),
	}
	limits := allocateRuneBudgets(usableRunes, demands)
	return stateInputs{
		systemPrompt: truncateHeadRunes(in.systemPrompt, limits.systemPrompt),
		context:      truncateContextTail(in.context, limits.context),
		currentReply: truncateTailRunes(in.currentReply, limits.currentReply),
		userPhrase:   truncateHeadRunes(in.userPhrase, limits.userPhrase),
	}, nil
}

func estimateTokens(s string) int {
	runes := utf8.RuneCountInString(s)
	if runes <= 0 {
		return 0
	}
	return (runes + runesPerToken - 1) / runesPerToken
}

func allocateRuneBudgets(usableRunes int, demands stateRunes) stateRunes {
	if usableRunes <= 0 {
		return stateRunes{}
	}
	allocated := stateRunes{
		systemPrompt: minInt(usableRunes*systemPromptShare/100, demands.systemPrompt),
		context:      minInt(usableRunes*contextShare/100, demands.context),
		currentReply: minInt(usableRunes*currentReplyShare/100, demands.currentReply),
		userPhrase:   minInt(usableRunes*userPhraseShare/100, demands.userPhrase),
	}
	leftover := usableRunes -
		allocated.systemPrompt - allocated.context - allocated.currentReply - allocated.userPhrase
	fillBudget(&allocated.userPhrase, &leftover, demands.userPhrase)
	fillBudget(&allocated.currentReply, &leftover, demands.currentReply)
	fillBudget(&allocated.context, &leftover, demands.context)
	fillBudget(&allocated.systemPrompt, &leftover, demands.systemPrompt)
	return allocated
}

func fillBudget(allocated *int, leftover *int, demand int) {
	if *leftover <= 0 || *allocated >= demand {
		return
	}
	extra := demand - *allocated
	if extra > *leftover {
		extra = *leftover
	}
	*allocated += extra
	*leftover -= extra
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func truncateHeadRunes(s string, limit int) string {
	if s == "" || limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit])
}

func truncateTailRunes(s string, limit int) string {
	if s == "" || limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[len(runes)-limit:])
}

// truncateContextTail keeps the newest context tail, dropping whole oldest
// lines when possible and falling back to a rune-tail of the newest line.
func truncateContextTail(s string, limit int) string {
	if s == "" || limit <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	lines := strings.Split(s, "\n")
	total := 0
	start := len(lines)
	for i := len(lines) - 1; i >= 0; i-- {
		add := utf8.RuneCountInString(lines[i])
		if start < len(lines) {
			add++
		}
		if total+add > limit {
			if start == len(lines) {
				return truncateTailRunes(lines[i], limit)
			}
			break
		}
		total += add
		start = i
	}
	if start == len(lines) {
		return ""
	}
	return strings.Join(lines[start:], "\n")
}
