// Package lily adapts conversation, settings and Lily services to Lily's
// consumer ports and to the voice interruption port.
package lily

import (
	"context"
	"fmt"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	lilyapp "github.com/lynvael/Lily/internal/lily/app"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	"github.com/lynvael/Lily/internal/turns"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type turnStarter struct {
	service *lilyapp.Service[conversationapp.ReplyStream]
}

var _ turns.Starter = (*turnStarter)(nil)

// NewTurnStarter adapts Lily's send entry to the turns start contract.
func NewTurnStarter(
	service *lilyapp.Service[conversationapp.ReplyStream],
) turns.Starter {
	return &turnStarter{service: service}
}

func (s *turnStarter) StartTurn(
	ctx context.Context,
	texts []string,
	directive string,
) (conversationapp.ReplyStream, error) {
	return s.service.SendMessages(ctx, lilyapp.SendMessagesCommand{
		Texts:     texts,
		Directive: directive,
	})
}

type generationAdapter struct {
	conversations *conversationapp.Service
}

var _ lilyports.Generation[conversationapp.ReplyStream] = (*generationAdapter)(nil)

// NewGeneration adapts conversation's send entry to Lily's generation port.
func NewGeneration(
	conversations *conversationapp.Service,
) lilyports.Generation[conversationapp.ReplyStream] {
	return &generationAdapter{conversations: conversations}
}

func (a *generationAdapter) SendUserMessages(
	ctx context.Context,
	cmd lilyports.SendUserMessagesCommand,
) (conversationapp.ReplyStream, error) {
	return a.conversations.SendUserMessages(ctx, conversationapp.SendUserMessagesCommand{
		Texts:               cmd.Texts,
		ComposeSystemPrompt: cmd.ComposeSystemPrompt,
	})
}

func (a *generationAdapter) CancelReply(ctx context.Context, replyID string) error {
	id, err := convdomain.ParseMessageID(replyID)
	if err != nil {
		return fmt.Errorf("bootstrap: lily cancel reply: %w", err)
	}
	return a.conversations.CancelReply(ctx, id)
}

type interruptionSettingsAdapter struct {
	settings *settingsapp.Service
}

var _ lilyports.InterruptionSettingsProvider = (*interruptionSettingsAdapter)(nil)

// NewInterruptionSettings adapts settings/app to Lily's interruption settings
// snapshot port.
func NewInterruptionSettings(
	settings *settingsapp.Service,
) lilyports.InterruptionSettingsProvider {
	return &interruptionSettingsAdapter{settings: settings}
}

func (a *interruptionSettingsAdapter) InterruptionSettings(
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

type historyAdapter struct {
	conversations *conversationapp.Service
}

var _ lilyports.History = (*historyAdapter)(nil)

// NewHistory adapts conversation's recent-message tail to Lily's history port.
func NewHistory(conversations *conversationapp.Service) lilyports.History {
	return &historyAdapter{conversations: conversations}
}

func (a *historyAdapter) Messages(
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

type systemInstructionsAdapter struct {
	settings *settingsapp.Service
}

var _ lilyports.SystemInstructions = (*systemInstructionsAdapter)(nil)

// NewSystemInstructions adapts settings instruction snapshots to Lily's
// system instructions port.
func NewSystemInstructions(
	settings *settingsapp.Service,
) lilyports.SystemInstructions {
	return &systemInstructionsAdapter{settings: settings}
}

func (p *systemInstructionsAdapter) SystemInstructions(ctx context.Context) ([]string, error) {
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

// interruptionAdapter bridges voice/ports.Interruption to Lily.
type interruptionAdapter struct {
	service *lilyapp.Service[conversationapp.ReplyStream]
}

var _ voiceports.Interruption = (*interruptionAdapter)(nil)

type interruptionPreparation struct {
	preparation lilyapp.InterruptionPreparation
}

func (p interruptionPreparation) Configured() bool {
	return p.preparation.Configured()
}

// NewInterruption bridges Lily's interruption resolution to voice/ports.
func NewInterruption(
	service *lilyapp.Service[conversationapp.ReplyStream],
) voiceports.Interruption {
	return &interruptionAdapter{service: service}
}

func (a *interruptionAdapter) Prepare(
	ctx context.Context,
) (voiceports.InterruptionPreparation, error) {
	preparation, err := a.service.PrepareInterruption(ctx)
	if err != nil {
		return nil, err
	}
	return interruptionPreparation{preparation: preparation}, nil
}

func (a *interruptionAdapter) Resolve(
	ctx context.Context,
	preparation voiceports.InterruptionPreparation,
	input voiceports.InterruptionInput,
) voiceports.InterruptionResult {
	prepared, ok := preparation.(interruptionPreparation)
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
