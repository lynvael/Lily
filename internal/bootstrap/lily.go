package bootstrap

import (
	"context"
	"fmt"
	"log/slog"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	lilyapp "github.com/lynvael/Lily/internal/lily/app"
	lilydomain "github.com/lynvael/Lily/internal/lily/domain"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

// lilyGenerationAdapter adapts conversation/app.Service to
// lily/ports.Generation with conversation's own reply stream type.
type lilyGenerationAdapter struct {
	conversations *conversationapp.Service
}

var _ lilyports.Generation[conversationapp.ReplyStream] = (*lilyGenerationAdapter)(nil)

func (a *lilyGenerationAdapter) SendUserMessages(
	ctx context.Context,
	cmd lilyports.SendUserMessagesCommand,
) (conversationapp.ReplyStream, error) {
	id, err := convdomain.ParseConversationID(cmd.ConversationID)
	if err != nil {
		return nil, fmt.Errorf("bootstrap: lily send: %w", err)
	}
	return a.conversations.SendUserMessages(ctx, conversationapp.SendUserMessagesCommand{
		ConversationID:      id,
		Texts:               cmd.Texts,
		ComposeSystemPrompt: cmd.ComposeSystemPrompt,
	})
}

// lilyInterruptionSettings adapts settings/app to Lily's settings snapshot
// port.
type lilyInterruptionSettings struct {
	settings *settingsapp.Service
}

var _ lilyports.InterruptionSettingsProvider = (*lilyInterruptionSettings)(nil)

func (a *lilyInterruptionSettings) InterruptionSettings(
	ctx context.Context,
) (lilyports.InterruptionSettings, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return lilyports.InterruptionSettings{}, fmt.Errorf("bootstrap: arbiter config: %w", err)
	}
	return lilyports.InterruptionSettings{
		DecisionProfileID:    current.ArbiterProfile(),
		DecisionInstructions: current.ArbiterSystemPrompt(),
		MainSystemPrompt:     current.DefaultModel().SystemPrompt,
		RetortPrompt:         current.ArbiterRetortPrompt(),
	}, nil
}

// lilyHistory adapts conversation/app.Service history to Lily's history port.
type lilyHistory struct {
	conversations *conversationapp.Service
}

var _ lilyports.History = (*lilyHistory)(nil)

func (a *lilyHistory) Messages(
	ctx context.Context,
	conversationID string,
	limit int,
) ([]lilyports.DialogueMessage, error) {
	id, err := convdomain.ParseConversationID(conversationID)
	if err != nil {
		return nil, fmt.Errorf("bootstrap: lily history: %w", err)
	}
	if a.conversations == nil {
		return nil, fmt.Errorf("bootstrap: lily history: no conversation service")
	}
	conv, err := a.conversations.GetConversation(ctx, id)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		return []lilyports.DialogueMessage{}, nil
	}
	messages := conv.Messages()
	start := len(messages) - limit
	if start < 0 {
		start = 0
	}
	out := make([]lilyports.DialogueMessage, 0, len(messages)-start)
	for _, m := range messages[start:] {
		out = append(out, lilyports.DialogueMessage{
			Role: string(m.Role()),
			Text: m.Text(),
		})
	}
	return out, nil
}

// newLilyService creates the one application-wide Lily entity and its bridged
// ports for one application lifetime.
func newLilyService(
	conversations *conversationapp.Service,
	settings *settingsapp.Service,
	decisions lilyports.DecisionModelFactory,
	logger *slog.Logger,
	opts ...lilyapp.Option,
) (*lilyapp.Service[conversationapp.ReplyStream], error) {
	all := []lilyapp.Option{
		lilyapp.WithInterruptionSettings(&lilyInterruptionSettings{settings: settings}),
		lilyapp.WithHistory(&lilyHistory{conversations: conversations}),
		lilyapp.WithDecisionModels(decisions),
		lilyapp.WithLogger(logger),
	}
	all = append(all, opts...)
	return lilyapp.New(lilydomain.NewLily(), &lilyGenerationAdapter{conversations: conversations}, all...)
}

// lilyInterruptionAdapter bridges voice/ports.Interruption to Lily.
type lilyInterruptionAdapter struct {
	service *lilyapp.Service[conversationapp.ReplyStream]
}

var _ voiceports.Interruption = (*lilyInterruptionAdapter)(nil)

type lilyInterruptionPreparation struct {
	preparation lilyapp.InterruptionPreparation
}

func (p lilyInterruptionPreparation) Configured() bool {
	return p.preparation.Configured()
}

func newLilyInterruption(service *lilyapp.Service[conversationapp.ReplyStream]) voiceports.Interruption {
	return &lilyInterruptionAdapter{service: service}
}

func (a *lilyInterruptionAdapter) Prepare(
	ctx context.Context,
) (voiceports.InterruptionPreparation, error) {
	preparation, err := a.service.PrepareInterruption(ctx)
	if err != nil {
		return nil, err
	}
	return lilyInterruptionPreparation{preparation: preparation}, nil
}

func (a *lilyInterruptionAdapter) Resolve(
	ctx context.Context,
	preparation voiceports.InterruptionPreparation,
	input voiceports.InterruptionInput,
) voiceports.InterruptionResult {
	prepared, ok := preparation.(lilyInterruptionPreparation)
	if !ok {
		return voiceports.InterruptionResult{
			Decision: voiceports.ArbiterYield,
			Failed:   true,
			Fallback: "provider_error",
			Err:      fmt.Errorf("%w: invalid interruption preparation", lilyapp.ErrInvalidInput),
		}
	}
	result := a.service.ResolveInterruption(ctx, prepared.preparation, lilyapp.InterruptionInput{
		ConversationID: input.ConversationID,
		CurrentReply:   input.CurrentReply,
		UserPhrase:     input.UserPhrase,
	})
	return voiceports.InterruptionResult{
		Decision:  voiceports.ArbiterDecision(result.Decision),
		Directive: result.Directive,
		Fallback:  result.Fallback,
		Attempted: result.Attempted,
		Failed:    result.Failed,
		Duration:  result.Duration,
		ProfileID: result.ProfileID,
		Tokens:    mapDecisionTokens(result.Tokens),
		Detail:    mapDecisionDetail(result),
		Err:       result.Err,
	}
}

func mapDecisionTokens(usage *lilyports.DecisionTokenUsage) *voiceports.DecisionTokenUsage {
	if usage == nil {
		return nil
	}
	return &voiceports.DecisionTokenUsage{
		PromptTokens:       usage.PromptTokens,
		CompletionTokens:   usage.CompletionTokens,
		TotalTokens:        usage.TotalTokens,
		CachedPromptTokens: usage.CachedPromptTokens,
		CacheWriteTokens:   usage.CacheWriteTokens,
		ReasoningTokens:    usage.ReasoningTokens,
	}
}

func mapDecisionDetail(result lilyapp.InterruptionResult) *voiceports.DecisionDetail {
	detail := &voiceports.DecisionDetail{
		Effective: string(result.Decision),
		Fallback:  result.Fallback,
	}
	answer := result.Answer
	if answer == nil {
		return detail
	}
	detail.QuestionKey = answer.QuestionKey
	detail.ModelChoice = answer.Choice
	detail.Confidence = answer.Confidence
	detail.Threshold = answer.Threshold
	detail.Probabilities = answer.Probabilities
	detail.Refusal = answer.Refusal
	detail.ResponseID = answer.ResponseID
	detail.Model = answer.Model
	detail.Provider = answer.Provider
	detail.Response = answer.RawResponse
	return detail
}
