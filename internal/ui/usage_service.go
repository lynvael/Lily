package ui

import (
	"context"
	"fmt"

	convports "github.com/lynvael/Lily/internal/conversation/ports"
	usageapp "github.com/lynvael/Lily/internal/usage/app"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

// UsageBackend is the usage app API consumed by UsageService.
type UsageBackend interface {
	GlobalSummary(ctx context.Context) (usageapp.GlobalSummary, error)
	MessageUsageDetails(
		ctx context.Context,
		messageIDs []string,
	) (usageapp.MessageUsageDetails, error)
}

// HistoryReader reads dialogue history pages needed to join messages with
// their metered usage.
type HistoryReader interface {
	GetHistory(ctx context.Context, query convports.HistoryPageQuery) (convports.HistoryPage, error)
}

// UsageOption configures UsageService.
type UsageOption func(*UsageService)

// WithHistoryReader attaches the history reader used by GetUsageMessages.
func WithHistoryReader(reader HistoryReader) UsageOption {
	return func(s *UsageService) { s.history = reader }
}

// UsageService binds global usage statistics to the frontend.
type UsageService struct {
	usage   UsageBackend
	history HistoryReader
}

func NewUsageService(usage UsageBackend, opts ...UsageOption) *UsageService {
	s := &UsageService{usage: usage}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// GetUsageSummary aggregates the metering ledger over all time into the
// Overall and per-profile views plus the unattributed detail bucket.
func (s *UsageService) GetUsageSummary() (UsageSummary, error) {
	global, err := s.usage.GlobalSummary(context.Background())
	if err != nil {
		return UsageSummary{}, fmt.Errorf("ui: get usage summary: %w", err)
	}
	out := UsageSummary{
		Overall:      toOverallUsageDTO(global.Summary.Overall),
		Profiles:     make([]ProfileUsage, 0, len(global.Summary.Profiles)),
		Unattributed: make([]MessageKindUsage, 0, len(global.Unattributed)),
	}
	for _, profile := range global.Summary.Profiles {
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
	for _, group := range global.Unattributed {
		out.Unattributed = append(out.Unattributed, toMessageKindUsageDTO(group))
	}
	return out, nil
}

// GetUsageMessages joins a keyset page of dialogue messages with their metered
// usage groups, reply statistics and per-call decision details. Ledger records
// are selected only for the message ids on the page.
func (s *UsageService) GetUsageMessages(cursor string, direction string, limit int) (UsageMessagesPage, error) {
	query, err := convports.NormalizeHistoryPageQuery(cursor, convports.PageDirection(direction), limit)
	if err != nil {
		return UsageMessagesPage{}, fmt.Errorf("ui: get usage messages: %w", err)
	}
	if s.history == nil {
		return UsageMessagesPage{}, fmt.Errorf("ui: get usage messages: history reader unavailable")
	}
	page, err := s.history.GetHistory(context.Background(), query)
	if err != nil {
		return UsageMessagesPage{}, fmt.Errorf("ui: get usage messages: %w", err)
	}
	knownIDs := make([]string, 0, len(page.Messages))
	for _, item := range page.Messages {
		knownIDs = append(knownIDs, string(item.Message.ID()))
	}
	details, err := s.usage.MessageUsageDetails(context.Background(), knownIDs)
	if err != nil {
		return UsageMessagesPage{}, fmt.Errorf("ui: get usage messages: %w", err)
	}
	groupsByMessage := make(map[string][]usagedomain.MessageKindUsage, len(details.Report.Messages))
	for _, usageMessage := range details.Report.Messages {
		groupsByMessage[usageMessage.MessageID] = usageMessage.Groups
	}
	out := UsageMessagesPage{
		Messages:    make([]UsageMessage, 0, len(page.Messages)),
		OlderCursor: page.OlderCursor,
		NewerCursor: page.NewerCursor,
	}
	for _, item := range page.Messages {
		message := item.Message
		stats := message.Stats()
		groups := groupsByMessage[string(message.ID())]
		if stats == nil && len(groups) == 0 {
			continue
		}
		dto := UsageMessage{
			MessageID: string(message.ID()),
			Role:      string(message.Role()),
			Status:    string(message.Status()),
			CreatedAt: message.CreatedAt(),
			Text:      message.Text(),
			Groups:    make([]MessageKindUsage, 0, len(groups)),
		}
		for _, group := range groups {
			dto.Groups = append(dto.Groups, toMessageKindUsageDTO(group))
		}
		if stats != nil {
			var cost *usagedomain.MessageCost
			if details.Costs != nil {
				if found, ok := details.Costs[string(message.ID())]; ok {
					cost = &found
				}
			}
			dto.Reply = toMessageStats(stats, message.CreatedAt(), message.UpdatedAt(), cost)
		}
		out.Messages = append(out.Messages, dto)
	}
	return out, nil
}

func toMessageKindUsageDTO(group usagedomain.MessageKindUsage) MessageKindUsage {
	dto := MessageKindUsage{
		Kind:           string(group.Kind),
		ProfileID:      group.ProfileID,
		Model:          group.Model,
		Calls:          group.Calls,
		FailedCalls:    group.FailedCalls,
		CancelledCalls: group.CancelledCalls,
		Tokens:         usageTokenStats(group.Tokens),
		TokensKnown:    group.TokensKnown,
		TimeMs:         group.TimeMs,
		AudioInMs:      group.AudioInMs,
		CharsIn:        group.CharsIn,
		AudioOutMs:     group.AudioOutMs,
		AvgTtftMs:      group.AvgTTFTMs,
		Cost:           costSummaryDTO(group.Cost),
		Decisions:      make([]DecisionCall, 0, len(group.Decisions)),
	}
	for _, call := range group.Decisions {
		dto.Decisions = append(dto.Decisions, DecisionCall{
			RecordID:    call.RecordID,
			OccurredAt:  call.OccurredAt,
			Outcome:     string(call.Outcome),
			DurationMs:  call.DurationMs,
			Tokens:      usageTokenStats(call.Tokens),
			TokensKnown: call.TokensKnown,
			CostMicros:  call.CostMicros,
			Detail:      toDecisionDetailDTO(call.Detail),
		})
	}
	return dto
}

func toDecisionDetailDTO(detail *usagedomain.DecisionDetail) *DecisionDetail {
	if detail == nil {
		return nil
	}
	return &DecisionDetail{
		QuestionKey:   detail.QuestionKey,
		ModelChoice:   detail.ModelChoice,
		Confidence:    detail.Confidence,
		Threshold:     detail.Threshold,
		Probabilities: detail.Probabilities,
		Refusal:       detail.Refusal,
		ResponseID:    detail.ResponseID,
		Model:         detail.Model,
		Provider:      detail.Provider,
		Effective:     detail.Effective,
		Fallback:      detail.Fallback,
		ResponseJSON:  string(detail.Response),
	}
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
