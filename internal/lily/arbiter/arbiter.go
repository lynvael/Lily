// Package arbiter runs Lily's decision-model arbitration scenarios.
package arbiter

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/lynvael/Lily/internal/engines"
	lilydomain "github.com/lynvael/Lily/internal/lily/domain"
	"github.com/lynvael/Lily/internal/lily/ports"
)

// DefaultDecisionTimeout bounds the model stage after history is loaded.
const DefaultDecisionTimeout = 1200 * time.Millisecond

var (
	ErrInvalidConfig   = errors.New("lily: invalid config")
	ErrInvalidInput    = errors.New("lily: invalid input")
	ErrInvalidResponse = errors.New("lily: invalid response")
)

type options struct {
	logger          *slog.Logger
	decisionTimeout time.Duration
	settings        ports.InterruptionSettingsProvider
	history         ports.History
	decisions       ports.DecisionModelFactory
}

// Option configures an Arbiter.
type Option func(*options)

func WithLogger(logger *slog.Logger) Option {
	return func(o *options) {
		if logger != nil {
			o.logger = logger
		}
	}
}

func WithDecisionTimeout(timeout time.Duration) Option {
	return func(o *options) { o.decisionTimeout = timeout }
}

func WithInterruptionSettings(provider ports.InterruptionSettingsProvider) Option {
	return func(o *options) { o.settings = provider }
}

func WithHistory(history ports.History) Option {
	return func(o *options) { o.history = history }
}

func WithDecisionModels(factory ports.DecisionModelFactory) Option {
	return func(o *options) { o.decisions = factory }
}

// Arbiter runs decision-model arbitration for the Lily entity.
type Arbiter struct {
	lily            *lilydomain.Lily
	logger          *slog.Logger
	decisionTimeout time.Duration
	settings        ports.InterruptionSettingsProvider
	history         ports.History
	decisions       ports.DecisionModelFactory
}

// New creates an arbiter over the given Lily entity and outbound ports.
func New(lily *lilydomain.Lily, opts ...Option) (*Arbiter, error) {
	o := options{
		logger:          slog.Default(),
		decisionTimeout: DefaultDecisionTimeout,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	if lily == nil {
		return nil, ErrInvalidConfig
	}
	if o.settings == nil {
		return nil, fmt.Errorf("%w: nil interruption settings provider", ErrInvalidConfig)
	}
	if o.history == nil {
		return nil, fmt.Errorf("%w: nil interruption history", ErrInvalidConfig)
	}
	if o.decisions == nil {
		return nil, fmt.Errorf("%w: nil decision model factory", ErrInvalidConfig)
	}
	if o.decisionTimeout <= 0 {
		return nil, fmt.Errorf("%w: decision timeout must be positive", ErrInvalidConfig)
	}
	return &Arbiter{
		lily:            lily,
		logger:          o.logger,
		decisionTimeout: o.decisionTimeout,
		settings:        o.settings,
		history:         o.history,
		decisions:       o.decisions,
	}, nil
}

type decisionCall struct {
	profileID engines.ProfileID
	question  ports.DecisionQuestion
	inputs    stateInputs
}

func (a *Arbiter) decide(
	parent context.Context,
	call decisionCall,
) (ports.DecisionResult, error) {
	ctx, cancel := context.WithTimeout(parent, a.decisionTimeout)
	defer cancel()

	model, err := a.decisions.Build(ctx, engines.ProfileID(strings.TrimSpace(string(call.profileID))))
	if err != nil {
		if model != nil {
			a.closeDecisionModel(model)
		}
		return ports.DecisionResult{}, withContextError(
			ctx,
			fmt.Errorf("lily: interruption: build decision model: %w", err),
		)
	}
	if model == nil {
		return ports.DecisionResult{}, fmt.Errorf(
			"%w: %w: nil decision model",
			ErrInvalidResponse,
			ports.ErrInvalidDecisionResponse,
		)
	}
	windowTokens := contextWindow(model)
	state, err := buildState(windowTokens, call.question.Prompt, call.inputs)
	if err != nil {
		a.closeDecisionModel(model)
		return ports.DecisionResult{}, withContextError(ctx, err)
	}
	result, decideErr := model.Decide(ctx, ports.DecisionRequest{
		State:    state,
		Question: call.question,
	})
	a.closeDecisionModel(model)
	if decideErr != nil {
		return result, withContextError(
			ctx,
			fmt.Errorf("lily: interruption: decision model: %w", decideErr),
		)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return result, fmt.Errorf("lily: interruption: decide: %w", ctxErr)
	}
	return result, nil
}

func (a *Arbiter) closeDecisionModel(model ports.DecisionModel) {
	if err := model.Close(); err != nil {
		a.logger.Warn("lily: interruption: close decision model", "error", err)
	}
}

func contextWindow(model ports.DecisionModel) int {
	if reporter, ok := model.(ports.ContextWindowReporter); ok {
		if tokens := reporter.ContextWindowTokens(); tokens > 0 {
			return tokens
		}
	}
	return fallbackContextWindowTokens
}

func withContextError(ctx context.Context, err error) error {
	ctxErr := ctx.Err()
	if ctxErr == nil {
		return err
	}
	if err == nil {
		return fmt.Errorf("lily: interruption: decide: %w", ctxErr)
	}
	if errors.Is(err, ctxErr) {
		return err
	}
	return errors.Join(err, fmt.Errorf("lily: interruption: decide: %w", ctxErr))
}

func decisionFallback(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, ports.ErrDecisionLowConfidence):
		return "low_confidence"
	case errors.Is(err, ports.ErrDecisionRefused):
		return "refused"
	case errors.Is(err, ports.ErrInvalidDecisionResponse):
		return "invalid_response"
	case errors.Is(err, ports.ErrRateLimited):
		return "rate_limited"
	case errors.Is(err, ports.ErrProviderUnauthorized):
		return "unauthorized"
	case errors.Is(err, ports.ErrInvalidRequest):
		return "invalid_request"
	default:
		return "provider_error"
	}
}
