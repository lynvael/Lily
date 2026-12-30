// Package app exposes Lily context use cases to its consumers.
package app

import (
	"context"
	"log/slog"
	"time"

	lilyarbiter "github.com/lynvael/Lily/internal/lily/arbiter"
	lilydomain "github.com/lynvael/Lily/internal/lily/domain"
	"github.com/lynvael/Lily/internal/lily/ports"
)

// DefaultDecisionTimeout bounds the model stage after history is loaded.
const DefaultDecisionTimeout = lilyarbiter.DefaultDecisionTimeout

// SendMessagesCommand carries one batch of user messages and an optional
// transient directive for one turn.
type SendMessagesCommand struct {
	Texts     []string
	Directive string
}

// Option configures a Service.
type Option = lilyarbiter.Option

func WithLogger(logger *slog.Logger) Option {
	return lilyarbiter.WithLogger(logger)
}

func WithDecisionTimeout(timeout time.Duration) Option {
	return lilyarbiter.WithDecisionTimeout(timeout)
}

func WithInterruptionSettings(provider ports.InterruptionSettingsProvider) Option {
	return lilyarbiter.WithInterruptionSettings(provider)
}

func WithHistory(history ports.History) Option {
	return lilyarbiter.WithHistory(history)
}

func WithDecisionModels(factory ports.DecisionModelFactory) Option {
	return lilyarbiter.WithDecisionModels(factory)
}

// Service is the use-case entry point for the application-wide Lily entity.
// Stream is the conversation reply stream type instantiated by bootstrap.
type Service[Stream any] struct {
	lily       *lilydomain.Lily
	generation ports.Generation[Stream]
	arbiter    *lilyarbiter.Arbiter
}

// New creates a service over the given Lily entity and ports.
func New[Stream any](
	lily *lilydomain.Lily,
	generation ports.Generation[Stream],
	opts ...Option,
) (*Service[Stream], error) {
	arbiter, err := lilyarbiter.New(lily, opts...)
	if err != nil {
		return nil, err
	}
	return &Service[Stream]{
		lily:       lily,
		generation: generation,
		arbiter:    arbiter,
	}, nil
}

// SendMessages submits one batch of user messages through the generation port
// with a pure per-turn system prompt composer capturing directive for this turn
// only.
func (s *Service[Stream]) SendMessages(ctx context.Context, cmd SendMessagesCommand) (Stream, error) {
	directive := cmd.Directive
	compose := func(basePrompt string) string {
		return s.lily.EffectiveSystemPrompt(basePrompt, directive)
	}
	return s.generation.SendUserMessages(ctx, ports.SendUserMessagesCommand{
		Texts:               cmd.Texts,
		ComposeSystemPrompt: compose,
	})
}

// CancelReply requests cancellation of the active reply with the expected
// stable reply ID; stale IDs are safe no-ops.
func (s *Service[Stream]) CancelReply(ctx context.Context, replyID string) error {
	return s.generation.CancelReply(ctx, replyID)
}
