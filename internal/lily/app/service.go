// Package app exposes Lily context use cases to its consumers.
package app

import (
	"context"
	"fmt"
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
type Option func(*options)

type options struct {
	arbiter      []lilyarbiter.Option
	instructions ports.SystemInstructions
}

func WithLogger(logger *slog.Logger) Option {
	return func(o *options) {
		o.arbiter = append(o.arbiter, lilyarbiter.WithLogger(logger))
	}
}

func WithDecisionTimeout(timeout time.Duration) Option {
	return func(o *options) {
		o.arbiter = append(o.arbiter, lilyarbiter.WithDecisionTimeout(timeout))
	}
}

func WithInterruptionSettings(provider ports.InterruptionSettingsProvider) Option {
	return func(o *options) {
		o.arbiter = append(o.arbiter, lilyarbiter.WithInterruptionSettings(provider))
	}
}

func WithHistory(history ports.History) Option {
	return func(o *options) {
		o.arbiter = append(o.arbiter, lilyarbiter.WithHistory(history))
	}
}

func WithDecisionModels(factory ports.DecisionModelFactory) Option {
	return func(o *options) {
		o.arbiter = append(o.arbiter, lilyarbiter.WithDecisionModels(factory))
	}
}

// WithSystemInstructions supplies the ordered enabled instructions snapshot
// used by the shared text and voice prompt builder.
func WithSystemInstructions(instructions ports.SystemInstructions) Option {
	return func(o *options) { o.instructions = instructions }
}

// Service is the use-case entry point for the application-wide Lily entity.
// Stream is the conversation reply stream type instantiated by bootstrap.
type Service[Stream any] struct {
	lily         *lilydomain.Lily
	generation   ports.Generation[Stream]
	arbiter      *lilyarbiter.Arbiter
	instructions ports.SystemInstructions
}

// New creates a service over the given Lily entity and ports.
func New[Stream any](
	lily *lilydomain.Lily,
	generation ports.Generation[Stream],
	opts ...Option,
) (*Service[Stream], error) {
	var cfg options
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	arbiter, err := lilyarbiter.New(lily, cfg.arbiter...)
	if err != nil {
		return nil, err
	}
	return &Service[Stream]{
		lily:         lily,
		generation:   generation,
		arbiter:      arbiter,
		instructions: cfg.instructions,
	}, nil
}

// SendMessages submits one batch of user messages through the generation port
// with a pure per-turn system prompt composer capturing the instruction snapshot
// and directive for this turn only.
func (s *Service[Stream]) SendMessages(ctx context.Context, cmd SendMessagesCommand) (Stream, error) {
	instructions, err := s.snapshotInstructions(ctx)
	if err != nil {
		return zero[Stream](), err
	}
	directive := cmd.Directive
	compose := func(basePrompt string) string {
		return s.lily.EffectiveSystemPromptWithInstructions(basePrompt, instructions, directive)
	}
	return s.generation.SendUserMessages(ctx, ports.SendUserMessagesCommand{
		Texts:               cmd.Texts,
		ComposeSystemPrompt: compose,
	})
}

func (s *Service[Stream]) snapshotInstructions(ctx context.Context) ([]string, error) {
	if s.instructions == nil {
		return nil, nil
	}
	instructions, err := s.instructions.SystemInstructions(ctx)
	if err != nil {
		return nil, fmt.Errorf("lily: system instructions: %w", err)
	}
	return instructions, nil
}

func zero[T any]() T {
	var value T
	return value
}

// CancelReply requests cancellation of the active reply with the expected
// stable reply ID; stale IDs are safe no-ops.
func (s *Service[Stream]) CancelReply(ctx context.Context, replyID string) error {
	return s.generation.CancelReply(ctx, replyID)
}
