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
	MessageUsagesForConversation(
		ctx context.Context,
		conversationID string,
		knownMessageIDs []string,
	) (usagedomain.MessageUsageReport, error)
	MessageCosts(ctx context.Context, conversationID string) (map[string]usagedomain.MessageCost, error)
}

// ConversationReader reads the conversation aggregate needed to join messages
// with their metered usage.
type ConversationReader interface {
	GetConversation(ctx context.Context, id domain.ConversationID) (domain.Conversation, error)
}

// UsageOption configures UsageService.
type UsageOption func(*UsageService)

// WithConversationReader attaches the conversation lookup used by
// GetDialogueMessages.
func WithConversationReader(reader ConversationReader) UsageOption {
	return func(s *UsageService) { s.conversations = reader }
}

// UsageService binds dialogue usage statistics to the frontend.
type UsageService struct {
	usage         UsageBackend
	conversations ConversationReader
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

// GetDialogueMessages joins conversation messages with their metered usage
// groups, reply statistics and per-call decision details. Ledger records whose
// message id is unknown to the conversation are folded into Unattributed.
func (s *UsageService) GetDialogueMessages(conversationID string) (DialogueMessages, error) {
	id, err := domain.ParseConversationID(conversationID)
	if err != nil {
		return DialogueMessages{}, fmt.Errorf("ui: get dialogue messages: %w", err)
	}
	if s.conversations == nil {
		return DialogueMessages{}, fmt.Errorf(
			"ui: get dialogue messages %s: conversation reader unavailable",
			conversationID,
		)
	}
	conv, err := s.conversations.GetConversation(context.Background(), id)
	if err != nil {
		return DialogueMessages{}, fmt.Errorf("ui: get dialogue messages %s: %w", conversationID, err)
	}
	messages := conv.Messages()
	knownIDs := make([]string, 0, len(messages))
	for _, message := range messages {
		knownIDs = append(knownIDs, string(message.ID()))
	}
	report, err := s.usage.MessageUsagesForConversation(
		context.Background(),
		string(id),
		knownIDs,
	)
	if err != nil {
		return DialogueMessages{}, fmt.Errorf("ui: get dialogue messages %s: %w", conversationID, err)
	}
	costs := loadMessageCosts(s.usage, id)
	groupsByMessage := make(map[string][]usagedomain.MessageKindUsage, len(report.Messages))
	for _, usageMessage := range report.Messages {
		groupsByMessage[usageMessage.MessageID] = usageMessage.Groups
	}

	out := DialogueMessages{
		Messages:     make([]DialogueMessage, 0, len(messages)),
		Unattributed: make([]MessageKindUsage, 0, len(report.Unattributed)),
	}
	for _, message := range messages {
		stats := message.Stats()
		groups := groupsByMessage[string(message.ID())]
		if stats == nil && len(groups) == 0 {
			continue
		}
		dto := DialogueMessage{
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
			if costs != nil {
				if found, ok := costs[string(message.ID())]; ok {
					cost = &found
				}
			}
			dto.Reply = toMessageStats(stats, message.CreatedAt(), message.UpdatedAt(), cost)
		}
		out.Messages = append(out.Messages, dto)
	}
	for _, group := range report.Unattributed {
		out.Unattributed = append(out.Unattributed, toMessageKindUsageDTO(group))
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
