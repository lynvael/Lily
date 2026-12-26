package decision_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	arbiterdecision "github.com/lynvael/Lily/adapters/arbiter/decision"
	"github.com/lynvael/Lily/internal/engines"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type fakeDecisionModel struct {
	mu       sync.Mutex
	decideFn func(ctx context.Context, req voiceports.DecisionRequest) (voiceports.DecisionResult, error)
	reqs     []voiceports.DecisionRequest
	closes   int
	closeErr error
}

func (m *fakeDecisionModel) Decide(
	ctx context.Context,
	req voiceports.DecisionRequest,
) (voiceports.DecisionResult, error) {
	m.mu.Lock()
	m.reqs = append(m.reqs, req)
	fn := m.decideFn
	m.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return voiceports.DecisionResult{Key: req.Question.Key, Choice: voiceports.DecisionKeyYield, Confidence: 0.9}, nil
}

func (m *fakeDecisionModel) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closes++
	return m.closeErr
}

func (m *fakeDecisionModel) snapshot() ([]voiceports.DecisionRequest, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]voiceports.DecisionRequest, len(m.reqs))
	copy(out, m.reqs)
	return out, m.closes
}

type fakeDecisionFactory struct {
	mu      sync.Mutex
	builds  []engines.ProfileID
	model   *fakeDecisionModel
	buildFn func(ctx context.Context, id engines.ProfileID) (voiceports.DecisionModel, error)
}

func (f *fakeDecisionFactory) Build(
	ctx context.Context,
	id engines.ProfileID,
) (voiceports.DecisionModel, error) {
	f.mu.Lock()
	f.builds = append(f.builds, id)
	fn := f.buildFn
	model := f.model
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, id)
	}
	return model, nil
}

func (f *fakeDecisionFactory) buildIDs() []engines.ProfileID {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]engines.ProfileID, len(f.builds))
	copy(out, f.builds)
	return out
}

type fixture struct {
	arbiter *arbiterdecision.Arbiter
	factory *fakeDecisionFactory
	model   *fakeDecisionModel
	logs    *bytes.Buffer
}

func newFixture(t *testing.T, opts ...arbiterdecision.Option) *fixture {
	t.Helper()
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	model := &fakeDecisionModel{}
	factory := &fakeDecisionFactory{model: model}
	all := append([]arbiterdecision.Option{arbiterdecision.WithLogger(logger)}, opts...)
	arbiter, err := arbiterdecision.New(factory, all...)
	require.NoError(t, err)
	return &fixture{arbiter: arbiter, factory: factory, model: model, logs: logs}
}

func baseConfig() voiceports.ArbiterConfig {
	return voiceports.ArbiterConfig{
		DecisionProfileID: "decision-main",
		MainSystemPrompt:  "Main system prompt.",
	}
}

func baseInput() voiceports.ArbiterInput {
	return voiceports.ArbiterInput{
		Context:      " user: hello ",
		CurrentReply: " Lily: hi there ",
		UserPhrase:   "  wait a second  ",
	}
}

func decideChoice(model *fakeDecisionModel, choice string) {
	model.mu.Lock()
	defer model.mu.Unlock()
	model.decideFn = func(_ context.Context, req voiceports.DecisionRequest) (voiceports.DecisionResult, error) {
		return voiceports.DecisionResult{Key: req.Question.Key, Choice: choice, Confidence: 0.9}, nil
	}
}

func TestDefaultPrompts(t *testing.T) {
	for _, want := range []string{"yield", "continue", "retort", "doubt", "backchannel", "data"} {
		require.Contains(t, arbiterdecision.DefaultSystemPrompt, want)
	}
	require.NotEmpty(t, arbiterdecision.DefaultRetortPrompt)
	require.Equal(t, voiceports.RetortPrompt, arbiterdecision.DefaultRetortPrompt)
	require.Contains(t, arbiterdecision.DefaultRetortPrompt, "interrupted")
	require.Contains(t, arbiterdecision.DefaultRetortPrompt, "context")
}

func TestNewValidation(t *testing.T) {
	_, err := arbiterdecision.New(nil)
	require.ErrorIs(t, err, arbiterdecision.ErrInvalidConfig)

	factory := &fakeDecisionFactory{model: &fakeDecisionModel{}}
	_, err = arbiterdecision.New(factory, arbiterdecision.WithDecisionTimeout(0))
	require.ErrorIs(t, err, arbiterdecision.ErrInvalidConfig)
	_, err = arbiterdecision.New(factory, arbiterdecision.WithDecisionTimeout(-time.Second))
	require.ErrorIs(t, err, arbiterdecision.ErrInvalidConfig)

	arbiter, err := arbiterdecision.New(factory)
	require.NoError(t, err)
	require.NotNil(t, arbiter)
}

func TestDecideInputValidation(t *testing.T) {
	tests := []struct {
		name string
		cfg  voiceports.ArbiterConfig
		in   voiceports.ArbiterInput
	}{
		{
			name: "empty decision profile",
			cfg:  voiceports.ArbiterConfig{MainSystemPrompt: "p"},
			in:   baseInput(),
		},
		{
			name: "blank decision profile",
			cfg:  voiceports.ArbiterConfig{DecisionProfileID: "  ", MainSystemPrompt: "p"},
			in:   baseInput(),
		},
		{
			name: "empty user phrase",
			cfg:  baseConfig(),
			in: func() voiceports.ArbiterInput {
				in := baseInput()
				in.UserPhrase = "   "
				return in
			}(),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			_, err := fx.arbiter.Decide(context.Background(), tc.cfg, tc.in)
			require.ErrorIs(t, err, arbiterdecision.ErrInvalidInput)
			require.Empty(t, fx.factory.buildIDs())
		})
	}

	t.Run("canceled context", func(t *testing.T) {
		fx := newFixture(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := fx.arbiter.Decide(ctx, baseConfig(), baseInput())
		require.ErrorIs(t, err, context.Canceled)
		require.Empty(t, fx.factory.buildIDs())
	})
}

func TestDecideOutcomes(t *testing.T) {
	tests := []struct {
		choice string
		want   voiceports.ArbiterDecision
	}{
		{choice: voiceports.DecisionKeyYield, want: voiceports.ArbiterYield},
		{choice: voiceports.DecisionKeyContinue, want: voiceports.ArbiterContinue},
		{choice: voiceports.DecisionKeyRetort, want: voiceports.ArbiterRetort},
	}
	for _, tc := range tests {
		t.Run(tc.choice, func(t *testing.T) {
			fx := newFixture(t)
			decideChoice(fx.model, tc.choice)
			result, err := fx.arbiter.Decide(context.Background(), baseConfig(), baseInput())
			require.NoError(t, err)
			require.Equal(t, voiceports.ArbiterResult{Decision: tc.want}, result)

			reqs, closes := fx.model.snapshot()
			require.Len(t, reqs, 1)
			require.Equal(t, 1, closes)
			require.Equal(t, []engines.ProfileID{"decision-main"}, fx.factory.buildIDs())
			req := reqs[0]
			require.Equal(t, arbiterdecision.DecisionKey, req.Question.Key)
			require.Equal(t, arbiterdecision.DefaultSystemPrompt, req.Question.Prompt)
			require.Equal(t, []string{"yield", "continue", "retort"}, req.Question.Options)

			var state map[string]any
			require.NoError(t, json.Unmarshal(req.State, &state))
			require.Equal(t, map[string]any{
				"systemPrompt": "Main system prompt.",
				"context":      "user: hello",
				"currentReply": "Lily: hi there",
				"userPhrase":   "wait a second",
			}, state)
		})
	}
}

func TestDecideCustomInstructions(t *testing.T) {
	fx := newFixture(t)
	cfg := baseConfig()
	cfg.DecisionInstructions = "  Pick the best option.  "
	_, err := fx.arbiter.Decide(context.Background(), cfg, baseInput())
	require.NoError(t, err)

	reqs, _ := fx.model.snapshot()
	require.Len(t, reqs, 1)
	require.Equal(t, "Pick the best option.", reqs[0].Question.Prompt)
}

func TestDecideErrors(t *testing.T) {
	errProviderDown := errors.New("provider down")
	errBadDecision := errors.New("bad decision")
	tests := []struct {
		name    string
		prepare func(fx *fixture) *arbiterdecision.Arbiter
		wantErr error
		check   func(t *testing.T, fx *fixture)
	}{
		{
			name: "decision build error",
			prepare: func(fx *fixture) *arbiterdecision.Arbiter {
				fx.factory.buildFn = func(
					context.Context,
					engines.ProfileID,
				) (voiceports.DecisionModel, error) {
					return nil, errProviderDown
				}
				arbiter, err := arbiterdecision.New(fx.factory)
				require.NoError(t, err)
				return arbiter
			},
			wantErr: errProviderDown,
		},
		{
			name: "decision model error",
			prepare: func(fx *fixture) *arbiterdecision.Arbiter {
				fx.model.mu.Lock()
				fx.model.decideFn = func(context.Context, voiceports.DecisionRequest) (voiceports.DecisionResult, error) {
					return voiceports.DecisionResult{}, errBadDecision
				}
				fx.model.mu.Unlock()
				return fx.arbiter
			},
			wantErr: errBadDecision,
			check: func(t *testing.T, fx *fixture) {
				reqs, closes := fx.model.snapshot()
				require.Len(t, reqs, 1)
				require.Equal(t, 1, closes)
			},
		},
		{
			name: "low confidence propagates",
			prepare: func(fx *fixture) *arbiterdecision.Arbiter {
				fx.model.mu.Lock()
				fx.model.decideFn = func(context.Context, voiceports.DecisionRequest) (voiceports.DecisionResult, error) {
					return voiceports.DecisionResult{}, voiceports.ErrDecisionLowConfidence
				}
				fx.model.mu.Unlock()
				return fx.arbiter
			},
			wantErr: voiceports.ErrDecisionLowConfidence,
		},
		{
			name: "refusal propagates",
			prepare: func(fx *fixture) *arbiterdecision.Arbiter {
				fx.model.mu.Lock()
				fx.model.decideFn = func(context.Context, voiceports.DecisionRequest) (voiceports.DecisionResult, error) {
					return voiceports.DecisionResult{}, voiceports.ErrDecisionRefused
				}
				fx.model.mu.Unlock()
				return fx.arbiter
			},
			wantErr: voiceports.ErrDecisionRefused,
		},
		{
			name: "unknown decision choice",
			prepare: func(fx *fixture) *arbiterdecision.Arbiter {
				decideChoice(fx.model, "dance")
				return fx.arbiter
			},
			wantErr: arbiterdecision.ErrInvalidResponse,
		},
		{
			name: "nil decision model",
			prepare: func(fx *fixture) *arbiterdecision.Arbiter {
				fx.factory.buildFn = func(
					context.Context,
					engines.ProfileID,
				) (voiceports.DecisionModel, error) {
					return nil, nil
				}
				arbiter, err := arbiterdecision.New(fx.factory)
				require.NoError(t, err)
				return arbiter
			},
			wantErr: arbiterdecision.ErrInvalidResponse,
		},
		{
			name: "decision timeout",
			prepare: func(fx *fixture) *arbiterdecision.Arbiter {
				fx.model.mu.Lock()
				fx.model.decideFn = func(ctx context.Context, _ voiceports.DecisionRequest) (voiceports.DecisionResult, error) {
					<-ctx.Done()
					return voiceports.DecisionResult{}, ctx.Err()
				}
				fx.model.mu.Unlock()
				arbiter, err := arbiterdecision.New(
					fx.factory,
					arbiterdecision.WithDecisionTimeout(20*time.Millisecond),
				)
				require.NoError(t, err)
				return arbiter
			},
			wantErr: context.DeadlineExceeded,
			check: func(t *testing.T, fx *fixture) {
				_, closes := fx.model.snapshot()
				require.Equal(t, 1, closes)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			arbiter := tc.prepare(fx)
			_, err := arbiter.Decide(context.Background(), baseConfig(), baseInput())
			require.ErrorIs(t, err, tc.wantErr)
			if tc.check != nil {
				tc.check(t, fx)
			}
		})
	}
}

func TestDecidePropagatesAnswer(t *testing.T) {
	threshold := 0.5
	confidence := 0.82
	answer := &voiceports.DecisionAnswerSnapshot{
		QuestionKey:   arbiterdecision.DecisionKey,
		Choice:        voiceports.DecisionKeyContinue,
		Confidence:    &confidence,
		Threshold:     &threshold,
		Probabilities: map[string]float64{"yield": 0.1, "continue": 0.82, "retort": 0.08},
		ResponseID:    "resp_1",
		Model:         "jev",
		Provider:      "TypeSafe",
		RawResponse:   json.RawMessage(`{"id":"resp_1","answers":{}}`),
	}
	usage := &voiceports.DecisionTokenUsage{PromptTokens: 10, CompletionTokens: 2, TotalTokens: 12}

	tests := []struct {
		name       string
		decide     func(ctx context.Context, req voiceports.DecisionRequest) (voiceports.DecisionResult, error)
		wantResult voiceports.ArbiterResult
		wantErrs   []error
	}{
		{
			name: "success",
			decide: func(_ context.Context, req voiceports.DecisionRequest) (voiceports.DecisionResult, error) {
				return voiceports.DecisionResult{
					Key: req.Question.Key, Choice: voiceports.DecisionKeyContinue,
					Confidence: 0.82, Usage: usage, Answer: answer,
				}, nil
			},
			wantResult: voiceports.ArbiterResult{
				Decision: voiceports.ArbiterContinue,
				Usage:    usage,
				Answer:   answer,
			},
		},
		{
			name: "low confidence",
			decide: func(_ context.Context, req voiceports.DecisionRequest) (voiceports.DecisionResult, error) {
				return voiceports.DecisionResult{
					Key: req.Question.Key, Choice: voiceports.DecisionKeyYield,
					Confidence: 0.3, Usage: usage, Answer: answer,
				}, voiceports.ErrDecisionLowConfidence
			},
			wantResult: voiceports.ArbiterResult{Usage: usage, Answer: answer},
			wantErrs:   []error{voiceports.ErrDecisionLowConfidence},
		},
		{
			name: "refusal",
			decide: func(_ context.Context, req voiceports.DecisionRequest) (voiceports.DecisionResult, error) {
				return voiceports.DecisionResult{
					Key: req.Question.Key, Answer: answer,
				}, voiceports.ErrDecisionRefused
			},
			wantResult: voiceports.ArbiterResult{Answer: answer},
			wantErrs:   []error{voiceports.ErrDecisionRefused},
		},
		{
			name: "unknown choice",
			decide: func(_ context.Context, req voiceports.DecisionRequest) (voiceports.DecisionResult, error) {
				return voiceports.DecisionResult{
					Key: req.Question.Key, Choice: "dance", Usage: usage, Answer: answer,
				}, nil
			},
			wantResult: voiceports.ArbiterResult{Usage: usage, Answer: answer},
			wantErrs: []error{
				arbiterdecision.ErrInvalidResponse,
				voiceports.ErrInvalidDecisionResponse,
			},
		},
		{
			name: "transport error without answer",
			decide: func(_ context.Context, _ voiceports.DecisionRequest) (voiceports.DecisionResult, error) {
				return voiceports.DecisionResult{}, voiceports.ErrProviderUnavailable
			},
			wantResult: voiceports.ArbiterResult{},
			wantErrs:   []error{voiceports.ErrProviderUnavailable},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			fx.model.mu.Lock()
			fx.model.decideFn = tc.decide
			fx.model.mu.Unlock()

			result, err := fx.arbiter.Decide(context.Background(), baseConfig(), baseInput())
			require.Equal(t, tc.wantResult, result)
			if tc.wantResult.Answer != nil {
				require.Same(t, answer, result.Answer)
			}
			for _, wantErr := range tc.wantErrs {
				require.ErrorIs(t, err, wantErr)
			}
			if len(tc.wantErrs) == 0 {
				require.NoError(t, err)
			}
		})
	}
}

func TestDecideCloseErrorDoesNotOverrideSuccess(t *testing.T) {
	fx := newFixture(t)
	decideChoice(fx.model, voiceports.DecisionKeyRetort)
	fx.model.mu.Lock()
	fx.model.closeErr = errors.New("close failed")
	fx.model.mu.Unlock()

	result, err := fx.arbiter.Decide(context.Background(), baseConfig(), baseInput())
	require.NoError(t, err)
	require.Equal(t, voiceports.ArbiterResult{Decision: voiceports.ArbiterRetort}, result)
	require.Contains(t, fx.logs.String(), "close decision model")
}
