package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	usageapp "github.com/lynvael/Lily/internal/usage/app"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

// usageAdapter maps consumer usage entries onto the usage ledger and resolves
// profile model names and USD price snapshots at record time.
type usageAdapter struct {
	usage    *usageapp.Service
	settings *settingsapp.Service
	logger   *slog.Logger
	now      func() time.Time
}

var (
	_ convports.UsageRecorder  = (*usageAdapter)(nil)
	_ voiceports.UsageRecorder = (*usageAdapter)(nil)
)

func newUsageAdapter(
	usage *usageapp.Service,
	settings *settingsapp.Service,
	logger *slog.Logger,
) *usageAdapter {
	if logger == nil {
		logger = slog.Default()
	}
	return &usageAdapter{
		usage:    usage,
		settings: settings,
		logger:   logger,
		now:      time.Now,
	}
}

// RecordUsage records the LLM and tool steps of one reply.
func (a *usageAdapter) RecordUsage(
	ctx context.Context,
	conversationID convdomain.ConversationID,
	messageID convdomain.MessageID,
	entries []convports.UsageEntry,
) error {
	if len(entries) == 0 {
		return nil
	}
	profileID, model, pricing := a.resolveActiveLLMProfile(ctx)
	now := a.now().UTC()
	records := make([]usagedomain.Record, 0, len(entries))
	for _, entry := range entries {
		kind, err := usageKindFromConversation(entry.Kind)
		if err != nil {
			return err
		}
		outcome, err := usageOutcomeFromConversation(entry.Outcome)
		if err != nil {
			return err
		}
		rec := usagedomain.Record{
			ConversationID: string(conversationID),
			MessageID:      string(messageID),
			Kind:           kind,
			Outcome:        outcome,
			OccurredAt:     now,
			DurationMs:     entry.Duration.Milliseconds(),
		}
		if kind == usagedomain.KindTool {
			rec.Tool = entry.Tool
		} else {
			rec.ProfileID = string(profileID)
			rec.Model = model
			rec.Pricing = clonePricing(pricing)
			rec.TokensKnown = entry.TokensKnown
			rec.Tokens = usagedomain.TokenUsage{
				PromptTokens:       entry.Tokens.PromptTokens,
				CompletionTokens:   entry.Tokens.CompletionTokens,
				TotalTokens:        entry.Tokens.PromptTokens + entry.Tokens.CompletionTokens,
				CachedPromptTokens: entry.Tokens.CachedPromptTokens,
				CacheWriteTokens:   entry.Tokens.CacheWriteTokens,
				ReasoningTokens:    entry.Tokens.ReasoningTokens,
			}
			if entry.TTFT > 0 {
				ttftMs := entry.TTFT.Milliseconds()
				rec.TTFTMs = &ttftMs
			}
		}
		records = append(records, rec)
	}
	return a.usage.Record(ctx, records)
}

// RecordSpeechUsage records one STT or TTS call.
func (a *usageAdapter) RecordSpeechUsage(ctx context.Context, entry voiceports.SpeechUsageEntry) error {
	var (
		kind       usagedomain.Kind
		engineType engines.EngineType
	)
	switch entry.Kind {
	case voiceports.UsageKindSTT:
		kind = usagedomain.KindSTT
		engineType = engines.EngineSTT
	case voiceports.UsageKindTTS:
		kind = usagedomain.KindTTS
		engineType = engines.EngineTTS
	default:
		return fmt.Errorf("bootstrap: usage: unsupported speech kind %q", entry.Kind)
	}
	outcome, err := usageOutcomeFromVoice(entry.Outcome)
	if err != nil {
		return err
	}
	model, pricing := a.resolveProfile(ctx, engineType, entry.ProfileID)
	rec := usagedomain.Record{
		ConversationID: entry.ConversationID,
		MessageID:      entry.MessageID,
		SessionID:      entry.SessionID,
		Kind:           kind,
		ProfileID:      string(entry.ProfileID),
		Model:          model,
		Outcome:        outcome,
		OccurredAt:     a.now().UTC(),
		DurationMs:     entry.Duration.Milliseconds(),
		AudioInMs:      entry.AudioIn.Milliseconds(),
		CharsIn:        entry.CharsIn,
		AudioOutMs:     entry.AudioOut.Milliseconds(),
		Pricing:        clonePricing(pricing),
	}
	if entry.TTFTKnown {
		ttftMs := entry.TTFT.Milliseconds()
		rec.TTFTMs = &ttftMs
	}
	return a.usage.Record(ctx, []usagedomain.Record{rec})
}

// RecordDecisionUsage records one decision-model (arbiter) call.
func (a *usageAdapter) RecordDecisionUsage(ctx context.Context, entry voiceports.DecisionUsageEntry) error {
	if entry.Kind != "" && entry.Kind != voiceports.UsageKindDecision {
		return fmt.Errorf("bootstrap: usage: unsupported decision kind %q", entry.Kind)
	}
	outcome, err := usageOutcomeFromVoice(entry.Outcome)
	if err != nil {
		return err
	}
	model, pricing := a.resolveProfile(ctx, engines.EngineDecision, entry.ProfileID)
	rec := usagedomain.Record{
		ConversationID: entry.ConversationID,
		MessageID:      entry.MessageID,
		SessionID:      entry.SessionID,
		Kind:           usagedomain.KindDecision,
		ProfileID:      string(entry.ProfileID),
		Model:          model,
		Outcome:        outcome,
		OccurredAt:     a.now().UTC(),
		DurationMs:     entry.Duration.Milliseconds(),
		TokensKnown:    entry.TokensKnown,
		Tokens: usagedomain.TokenUsage{
			PromptTokens:       entry.Tokens.PromptTokens,
			CompletionTokens:   entry.Tokens.CompletionTokens,
			TotalTokens:        entry.Tokens.PromptTokens + entry.Tokens.CompletionTokens,
			CachedPromptTokens: entry.Tokens.CachedPromptTokens,
			CacheWriteTokens:   entry.Tokens.CacheWriteTokens,
			ReasoningTokens:    entry.Tokens.ReasoningTokens,
		},
		Pricing: clonePricing(pricing),
		Detail:  cloneDecisionDetail(entry.Detail),
	}
	return a.usage.Record(ctx, []usagedomain.Record{rec})
}

func cloneDecisionDetail(detail *voiceports.DecisionDetail) *usagedomain.DecisionDetail {
	if detail == nil {
		return nil
	}
	out := &usagedomain.DecisionDetail{
		QuestionKey: detail.QuestionKey,
		ModelChoice: detail.ModelChoice,
		Refusal:     detail.Refusal,
		ResponseID:  detail.ResponseID,
		Model:       detail.Model,
		Provider:    detail.Provider,
		Effective:   detail.Effective,
		Fallback:    detail.Fallback,
	}
	if detail.Confidence != nil {
		confidence := *detail.Confidence
		out.Confidence = &confidence
	}
	if detail.Threshold != nil {
		threshold := *detail.Threshold
		out.Threshold = &threshold
	}
	if detail.Probabilities != nil {
		out.Probabilities = make(map[string]float64, len(detail.Probabilities))
		for key, probability := range detail.Probabilities {
			out.Probabilities[key] = probability
		}
	}
	if len(detail.Response) > 0 {
		out.Response = append(json.RawMessage(nil), detail.Response...)
	}
	return out
}

func (a *usageAdapter) resolveActiveLLMProfile(
	ctx context.Context,
) (engines.ProfileID, string, *usagedomain.Pricing) {
	if a.settings == nil {
		return "", "", nil
	}
	current, err := a.settings.Get(ctx)
	if err != nil {
		a.logger.Debug("usage: read active llm profile, recording unpriced", "error", err)
		return "", "", nil
	}
	profileID := current.DefaultModel().LLMProfile
	model, pricing := a.resolveProfile(ctx, engines.EngineLLM, profileID)
	return profileID, model, pricing
}

func (a *usageAdapter) resolveProfile(
	ctx context.Context,
	kind engines.EngineType,
	id engines.ProfileID,
) (string, *usagedomain.Pricing) {
	if id == "" || a.settings == nil {
		return "", nil
	}
	profile, err := a.settings.GetProfile(ctx, kind, id)
	if err != nil {
		a.logger.Debug(
			"usage: profile unavailable, recording unpriced",
			"kind", string(kind),
			"profile", string(id),
			"error", err,
		)
		return "", nil
	}
	pricing, err := engines.ParsePricing(profile.Params)
	if err != nil {
		a.logger.Warn(
			"usage: parse profile pricing",
			"kind", string(kind),
			"profile", string(id),
			"error", err,
		)
		return profile.Model, nil
	}
	if pricing.IsEmpty() {
		return profile.Model, nil
	}
	return profile.Model, &pricing
}

func usageKindFromConversation(kind convdomain.UsageKind) (usagedomain.Kind, error) {
	switch kind {
	case convdomain.UsageKindLLM:
		return usagedomain.KindLLM, nil
	case convdomain.UsageKindTool:
		return usagedomain.KindTool, nil
	default:
		return "", fmt.Errorf("bootstrap: usage: unsupported conversation kind %q", kind)
	}
}

func usageOutcomeFromConversation(outcome convdomain.UsageOutcome) (usagedomain.Outcome, error) {
	switch outcome {
	case convdomain.UsageOutcomeOK:
		return usagedomain.OutcomeOK, nil
	case convdomain.UsageOutcomeFailed:
		return usagedomain.OutcomeFailed, nil
	case convdomain.UsageOutcomeCancelled:
		return usagedomain.OutcomeCancelled, nil
	default:
		return "", fmt.Errorf("bootstrap: usage: unsupported conversation outcome %q", outcome)
	}
}

func usageOutcomeFromVoice(outcome voiceports.UsageOutcome) (usagedomain.Outcome, error) {
	switch outcome {
	case voiceports.UsageOutcomeOK:
		return usagedomain.OutcomeOK, nil
	case voiceports.UsageOutcomeFailed:
		return usagedomain.OutcomeFailed, nil
	case voiceports.UsageOutcomeCancelled:
		return usagedomain.OutcomeCancelled, nil
	default:
		return "", fmt.Errorf("bootstrap: usage: unsupported voice outcome %q", outcome)
	}
}

func clonePricing(pricing *usagedomain.Pricing) *usagedomain.Pricing {
	if pricing == nil {
		return nil
	}
	cloned := pricing.Clone()
	return &cloned
}
