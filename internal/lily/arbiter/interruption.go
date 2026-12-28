package arbiter

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/lynvael/Lily/internal/engines"
	lilydomain "github.com/lynvael/Lily/internal/lily/domain"
	"github.com/lynvael/Lily/internal/lily/ports"
)

const interruptionContextMessages = 12

// InterruptionPreparation is the immutable settings snapshot taken at speech
// onset for one barge-in attempt.
type InterruptionPreparation struct {
	settings   ports.InterruptionSettings
	configured bool
}

// Configured reports whether a decision profile selected.
func (p InterruptionPreparation) Configured() bool { return p.configured }

// InterruptionInput carries the voice observations for one attempt.
type InterruptionInput struct {
	ConversationID string
	CurrentReply   string
	UserPhrase     string
}

// InterruptionResult is the effective outcome and usage payload of one attempt.
type InterruptionResult struct {
	Decision  lilydomain.InterruptionDecision
	Directive string
	Fallback  string
	Attempted bool
	Failed    bool
	Duration  time.Duration
	ProfileID engines.ProfileID
	Tokens    *ports.DecisionTokenUsage
	Answer    *ports.DecisionAnswerSnapshot
	Err       error
}

// PrepareInterruption snapshots interruption settings once at speech onset.
func (a *Arbiter) PrepareInterruption(ctx context.Context) (InterruptionPreparation, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	settings, err := a.settings.InterruptionSettings(ctx)
	if err != nil {
		return InterruptionPreparation{}, fmt.Errorf("lily: interruption settings: %w", err)
	}
	return InterruptionPreparation{
		settings:   settings,
		configured: strings.TrimSpace(string(settings.DecisionProfileID)) != "",
	}, nil
}

// ResolveInterruption runs one interruption decision attempt against the
// prepared settings snapshot and returns the effective outcome for execution
// and usage recording.
func (a *Arbiter) ResolveInterruption(
	outer context.Context,
	prep InterruptionPreparation,
	in InterruptionInput,
) InterruptionResult {
	if outer == nil {
		outer = context.Background()
	}
	result := InterruptionResult{
		Decision:  lilydomain.InterruptionYield,
		ProfileID: prep.settings.DecisionProfileID,
	}
	contextText := a.loadContext(outer, in.ConversationID)
	if err := outer.Err(); err != nil {
		result.Failed = true
		result.Err = fmt.Errorf("lily: interruption: decide: %w", err)
		result.Fallback = decisionFallback(err)
		return result
	}
	if !prep.configured || strings.TrimSpace(string(prep.settings.DecisionProfileID)) == "" {
		err := fmt.Errorf("%w: empty decision profile", ErrInvalidInput)
		return failedInterruptionResult(result, err)
	}
	userPhrase := strings.TrimSpace(in.UserPhrase)
	if userPhrase == "" {
		err := fmt.Errorf("%w: empty user phrase", ErrInvalidInput)
		return failedInterruptionResult(result, err)
	}
	instructions := decisionInstructions(prep.settings.DecisionInstructions)
	started := time.Now()
	decisionResult, err := a.decide(outer, decisionCall{
		profileID: prep.settings.DecisionProfileID,
		question:  interruptionQuestion(instructions),
		inputs: stateInputs{
			systemPrompt: strings.TrimSpace(prep.settings.MainSystemPrompt),
			context:      strings.TrimSpace(contextText),
			currentReply: strings.TrimSpace(in.CurrentReply),
			userPhrase:   userPhrase,
		},
	})
	result.Attempted = true
	result.Duration = time.Since(started)
	result.Tokens = decisionResult.Usage
	result.Answer = decisionResult.Answer
	if err == nil {
		choice := strings.TrimSpace(decisionResult.Choice)
		switch choice {
		case ports.DecisionKeyYield, ports.DecisionKeyContinue, ports.DecisionKeyRetort:
		default:
			err = fmt.Errorf(
				"%w: %w: unknown decision %q",
				ErrInvalidResponse,
				ports.ErrInvalidDecisionResponse,
				choice,
			)
		}
		if err == nil && decisionResult.Confidence < decisionResult.Threshold {
			err = fmt.Errorf(
				"%w: confidence %.3f below threshold %.3f",
				ports.ErrDecisionLowConfidence,
				decisionResult.Confidence,
				decisionResult.Threshold,
			)
		}
	}
	result.Failed = err != nil
	result.Err = err
	fallback := ""
	if err != nil {
		fallback = decisionFallback(err)
	}
	resolution := a.lily.ResolveInterruption(lilydomain.InterruptionInput{
		Choice:       strings.TrimSpace(decisionResult.Choice),
		Fallback:     fallback,
		RetortPrompt: prep.settings.RetortPrompt,
	})
	result.Decision = resolution.Decision
	result.Directive = resolution.Directive
	result.Fallback = resolution.Fallback
	return result
}

func failedInterruptionResult(result InterruptionResult, err error) InterruptionResult {
	result.Failed = true
	result.Err = err
	result.Fallback = decisionFallback(err)
	return result
}

func (a *Arbiter) loadContext(ctx context.Context, conversationID string) string {
	messages, err := a.history.Messages(ctx, conversationID, interruptionContextMessages)
	if err != nil {
		if ctx.Err() == nil {
			a.logger.Warn("lily: interruption context", "error", err)
		}
		return ""
	}
	return formatConversationContext(messages)
}

func formatConversationContext(messages []ports.DialogueMessage) string {
	lines := make([]string, 0, len(messages))
	for _, message := range messages {
		text := strings.TrimSpace(message.Text)
		if text == "" {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s: %s", message.Role, text))
	}
	return strings.Join(lines, "\n")
}
