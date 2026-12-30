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
	return a.conversations.SendUserMessages(ctx, conversationapp.SendUserMessagesCommand{
		Texts:               cmd.Texts,
		ComposeSystemPrompt: cmd.ComposeSystemPrompt,
	})
}

func (a *lilyGenerationAdapter) CancelReply(ctx context.Context, replyID string) error {
	id, err := convdomain.ParseMessageID(replyID)
	if err != nil {
		return fmt.Errorf("bootstrap: lily cancel reply: %w", err)
	}
	return a.conversations.CancelReply(ctx, id)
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

// lilyHistory adapts conversation/app.Service tail history to Lily's history
// port.
type lilyHistory struct {
	conversations *conversationapp.Service
}

var _ lilyports.History = (*lilyHistory)(nil)

func (a *lilyHistory) Messages(
	ctx context.Context,
	limit int,
) ([]lilyports.DialogueMessage, error) {
	if a.conversations == nil {
		return nil, fmt.Errorf("bootstrap: lily history: no conversation service")
	}
	if limit <= 0 {
		return []lilyports.DialogueMessage{}, nil
	}
	messages, err := a.conversations.RecentMessages(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]lilyports.DialogueMessage, 0, len(messages))
	for _, m := range messages {
		out = append(out, lilyports.DialogueMessage{
			Role: string(m.Role),
			Text: m.Text,
		})
	}
	return out, nil
}

type settingsSystemInstructions struct {
	settings *settingsapp.Service
}

var _ lilyports.SystemInstructions = (*settingsSystemInstructions)(nil)

func (p *settingsSystemInstructions) SystemInstructions(ctx context.Context) ([]string, error) {
	instructions, ok := p.settings.InstructionsSnapshot()
	if !ok {
		if ctx == nil {
			ctx = context.Background()
		}
		current, err := p.settings.Get(ctx)
		if err != nil {
			return nil, fmt.Errorf("bootstrap: system instructions: %w", err)
		}
		instructions = current.Instructions()
	}
	out := make([]string, 0, len(instructions))
	for _, instruction := range instructions {
		if instruction.Enabled {
			out = append(out, instruction.Content)
		}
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
		lilyapp.WithSystemInstructions(&settingsSystemInstructions{settings: settings}),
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
		CurrentReply: input.CurrentReply,
		UserPhrase:   input.UserPhrase,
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
