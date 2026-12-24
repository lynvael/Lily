package ui

import (
	"context"
	"fmt"

	"github.com/lynvael/Lily/internal/conversation/domain"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

// UsageBackend is the usage app API consumed by UsageService.
type UsageBackend interface {
	DialogueSummary(ctx context.Context, conversationID string) (usagedomain.DialogueSummary, error)
}

// UsageService binds dialogue usage statistics to the frontend.
type UsageService struct {
	usage UsageBackend
}

func NewUsageService(usage UsageBackend) *UsageService {
	return &UsageService{usage: usage}
}

// GetDialogueUsage aggregates the metering ledger of one dialogue into the
// Overall and per-profile views.
func (s *UsageService) GetDialogueUsage(conversationID string) (DialogueUsage, error) {
	id, err := domain.ParseConversationID(conversationID)
	if err != nil {
		return DialogueUsage{}, fmt.Errorf("ui: get dialogue usage: %w", err)
	}
	summary, err := s.usage.DialogueSummary(context.Background(), string(id))
	if err != nil {
		return DialogueUsage{}, fmt.Errorf("ui: get dialogue usage %s: %w", conversationID, err)
	}
	return toDialogueUsageDTO(summary), nil
}

func toDialogueUsageDTO(summary usagedomain.DialogueSummary) DialogueUsage {
	out := DialogueUsage{
		Overall:  toOverallUsageDTO(summary.Overall),
		Profiles: make([]ProfileUsage, 0, len(summary.Profiles)),
	}
	for _, profile := range summary.Profiles {
		out.Profiles = append(out.Profiles, ProfileUsage{
			Kind:                  string(profile.Kind),
			ProfileID:             profile.ProfileID,
			Model:                 profile.Model,
			Calls:                 profile.Calls,
			FailedCalls:           profile.FailedCalls,
			CancelledCalls:        profile.CancelledCalls,
			Tokens:                usageTokenStats(profile.Tokens),
			TokensKnown:           profile.TokensKnown,
			DecodeTokensPerSecond: profile.DecodeTokensPerSecond,
			AvgTtftMs:             profile.AvgTTFTMs,
			TimeMs:                profile.TimeMs,
			AudioInMs:             profile.AudioInMs,
			CharsIn:               profile.CharsIn,
			AudioOutMs:            profile.AudioOutMs,
			Cost:                  costSummaryDTO(profile.Cost),
		})
	}
	return out
}

func toOverallUsageDTO(overall usagedomain.OverallTotals) OverallUsage {
	models := make([]ModelRef, 0, len(overall.Models))
	for _, ref := range overall.Models {
		models = append(models, ModelRef{
			Kind:      string(ref.Kind),
			ProfileID: ref.ProfileID,
			Model:     ref.Model,
		})
	}
	return OverallUsage{
		Models:                models,
		LLMTokens:             usageTokenStats(overall.LLMTokens),
		LLMTokensKnown:        overall.LLMTokensKnown,
		LLMCalls:              overall.LLMCalls,
		DecodeTokensPerSecond: overall.DecodeTokensPerSecond,
		AvgTtftMs:             overall.AvgTTFTMs,
		LLMMs:                 overall.LLMMs,
		DecisionCalls:         overall.DecisionCalls,
		DecisionTokens:        usageTokenStats(overall.DecisionTokens),
		DecisionTokensKnown:   overall.DecisionTokensKnown,
		DecisionMs:            overall.DecisionMs,
		ToolCalls:             overall.ToolCalls,
		ToolFailed:            overall.ToolFailed,
		ToolMs:                overall.ToolMs,
		STTRequests:           overall.STTRequests,
		STTFailed:             overall.STTFailed,
		STTMs:                 overall.STTMs,
		AudioInMs:             overall.AudioInMs,
		TTSPhrases:            overall.TTSPhrases,
		TTSFailed:             overall.TTSFailed,
		TTSMs:                 overall.TTSMs,
		CharsIn:               overall.CharsIn,
		AudioOutMs:            overall.AudioOutMs,
		TTFTTtsMs:             overall.TTFTTtsMs,
		FailedCalls:           overall.FailedCalls,
		CancelledCalls:        overall.CancelledCalls,
		Cost:                  costSummaryDTO(overall.Cost),
	}
}

func usageTokenStats(usage usagedomain.TokenUsage) TokenStats {
	return TokenStats{
		Prompt:       usage.PromptTokens,
		Completion:   usage.CompletionTokens,
		Total:        usage.PromptTokens + usage.CompletionTokens,
		CachedPrompt: usage.CachedPromptTokens,
		CacheWrite:   usage.CacheWriteTokens,
		Reasoning:    usage.ReasoningTokens,
	}
}

func costSummaryDTO(cost usagedomain.CostSummary) CostSummary {
	return CostSummary{
		CostMicros:    cost.CostMicros,
		PricedCalls:   cost.PricedCalls,
		UnpricedCalls: cost.UnpricedCalls,
	}
}
