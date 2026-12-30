package arbiter_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
	arbiter "github.com/lynvael/Lily/internal/lily/arbiter"
	domain "github.com/lynvael/Lily/internal/lily/domain"
	"github.com/lynvael/Lily/internal/lily/ports"
)

func resolvePrepared(
	t *testing.T,
	fx *fixture,
	ctx context.Context,
	input arbiter.InterruptionInput,
) arbiter.InterruptionResult {
	t.Helper()
	prep, err := fx.svc.PrepareInterruption(context.Background())
	require.NoError(t, err)
	return fx.svc.ResolveInterruption(ctx, prep, input)
}

func TestResolveInterruptionInputValidation(t *testing.T) {
	tests := []struct {
		name     string
		settings ports.InterruptionSettings
		input    arbiter.InterruptionInput
	}{
		{
			name:     "empty decision profile",
			settings: ports.InterruptionSettings{MainSystemPrompt: "p"},
			input:    baseInput(),
		},
		{
			name:     "blank decision profile",
			settings: ports.InterruptionSettings{DecisionProfileID: "  ", MainSystemPrompt: "p"},
			input:    baseInput(),
		},
		{
			name:     "empty user phrase",
			settings: baseConfig(),
			input: func() arbiter.InterruptionInput {
				in := baseInput()
				in.UserPhrase = "   "
				return in
			}(),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			fx.settings.set(tc.settings)
			got := resolvePrepared(t, fx, context.Background(), tc.input)
			require.ErrorIs(t, got.Err, arbiter.ErrInvalidInput)
			require.True(t, got.Failed)
			require.False(t, got.Attempted)
			require.Equal(t, domain.InterruptionYield, got.Decision)
			require.Empty(t, fx.factory.buildIDs())
		})
	}

	t.Run("canceled context", func(t *testing.T) {
		fx := newFixture(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		got := resolvePrepared(t, fx, ctx, baseInput())
		require.ErrorIs(t, got.Err, context.Canceled)
		require.False(t, got.Attempted)
		require.True(t, got.Failed)
		require.Equal(t, "cancelled", got.Fallback)
		require.Equal(t, domain.InterruptionYield, got.Decision)
		require.Empty(t, fx.factory.buildIDs())
	})
}

func TestResolveInterruptionOutcomes(t *testing.T) {
	tests := []struct {
		choice        string
		wantDecision  domain.InterruptionDecision
		wantDirective string
	}{
		{choice: ports.DecisionKeyYield, wantDecision: domain.InterruptionYield},
		{choice: ports.DecisionKeyContinue, wantDecision: domain.InterruptionContinue},
		{
			choice:        ports.DecisionKeyRetort,
			wantDecision:  domain.InterruptionRetort,
			wantDirective: domain.DefaultRetortPrompt,
		},
		{choice: ports.DecisionKeySilence, wantDecision: domain.InterruptionSilence},
	}
	for _, tc := range tests {
		t.Run(tc.choice, func(t *testing.T) {
			fx := newFixture(t)
			decideChoice(fx.model, tc.choice)
			got := resolvePrepared(t, fx, context.Background(), baseInput())
			require.NoError(t, got.Err)
			require.True(t, got.Attempted)
			require.False(t, got.Failed)
			require.Equal(t, tc.wantDecision, got.Decision)
			require.Equal(t, tc.wantDirective, got.Directive)
			require.Empty(t, got.Fallback)
			require.Equal(t, engines.ProfileID("decision-main"), got.ProfileID)
			require.GreaterOrEqual(t, got.Duration, time.Duration(0))

			reqs, closes := fx.model.snapshot()
			require.Len(t, reqs, 1)
			require.Equal(t, 1, closes)
			require.Equal(t, []engines.ProfileID{"decision-main"}, fx.factory.buildIDs())
			req := reqs[0]
			require.Equal(t, ports.DecisionKey, req.Question.Key)
			require.Equal(t, domain.DefaultDecisionSystemPrompt, req.Question.Prompt)
			require.Equal(
				t,
				[]string{"yield", "continue", "retort", "silence"},
				req.Question.Options,
			)
			require.GreaterOrEqual(t, len(req.Question.Options), 2)
			require.LessOrEqual(t, len(req.Question.Options), 255)
			seen := make(map[string]struct{}, len(req.Question.Options))
			for _, option := range req.Question.Options {
				require.NotEmpty(t, strings.TrimSpace(option))
				_, duplicate := seen[option]
				require.False(t, duplicate, "duplicate option %q", option)
				seen[option] = struct{}{}
			}

			var state map[string]any
			require.NoError(t, json.Unmarshal(req.State, &state))
			require.Equal(t, map[string]any{
				"systemPrompt": "Main system prompt.",
				"context":      "user: hello",
				"currentReply": "Lily: hi there",
				"userPhrase":   "wait a second",
			}, state)
			historyCalls := fx.history.snapshot()
			require.Len(t, historyCalls, 1)
			require.Equal(t, 12, historyCalls[0].limit)
		})
	}
}

func TestResolveInterruptionCustomInstructionsAndRetortPrompt(t *testing.T) {
	fx := newFixture(t)
	settings := baseConfig()
	settings.DecisionInstructions = "  Pick the best option.  "
	settings.RetortPrompt = "  Snap back in character.  "
	fx.settings.set(settings)
	decideChoice(fx.model, ports.DecisionKeyRetort)

	got := resolvePrepared(t, fx, context.Background(), baseInput())
	require.NoError(t, got.Err)
	require.Equal(t, domain.InterruptionRetort, got.Decision)
	require.Equal(t, "Snap back in character.", got.Directive)

	reqs, _ := fx.model.snapshot()
	require.Len(t, reqs, 1)
	require.Equal(t, "Pick the best option.", reqs[0].Question.Prompt)
	require.Equal(
		t,
		[]string{"yield", "continue", "retort", "silence"},
		reqs[0].Question.Options,
	)

	settings.RetortPrompt = "   "
	fx.settings.set(settings)
	got = resolvePrepared(t, fx, context.Background(), baseInput())
	require.NoError(t, got.Err)
	require.Equal(t, domain.DefaultRetortPrompt, got.Directive)
}

func TestResolveInterruptionHistoryFormattingAndBestEffort(t *testing.T) {
	t.Run("formats last messages and trims empty", func(t *testing.T) {
		fx := newFixture(t)
		fx.history.setMessages(
			ports.DialogueMessage{Role: "user", Text: " hello "},
			ports.DialogueMessage{Role: "assistant", Text: "  "},
			ports.DialogueMessage{Role: "assistant", Text: " previous "},
		)
		got := resolvePrepared(t, fx, context.Background(), baseInput())
		require.NoError(t, got.Err)
		reqs, _ := fx.model.snapshot()
		require.Len(t, reqs, 1)
		var state struct {
			Context string `json:"context"`
		}
		require.NoError(t, json.Unmarshal(reqs[0].State, &state))
		require.Equal(t, "user: hello\nassistant: previous", state.Context)
	})

	t.Run("history failure is best effort", func(t *testing.T) {
		fx := newFixture(t)
		fx.history.setErr(errors.New("history down"))
		got := resolvePrepared(t, fx, context.Background(), baseInput())
		require.NoError(t, got.Err)
		require.True(t, got.Attempted)
		reqs, _ := fx.model.snapshot()
		require.Len(t, reqs, 1)
		var raw map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(reqs[0].State, &raw))
		_, hasContext := raw["context"]
		require.False(t, hasContext)
		require.Contains(t, fx.logs.String(), "lily: interruption context")
	})
}

func TestResolveInterruptionThresholdAndChoice(t *testing.T) {
	t.Run("confidence below threshold falls back", func(t *testing.T) {
		fx := newFixture(t)
		usage := &ports.DecisionTokenUsage{PromptTokens: 10, CompletionTokens: 2, TotalTokens: 12}
		answer := &ports.DecisionAnswerSnapshot{QuestionKey: ports.DecisionKey, Choice: "yield"}
		fx.model.decideFn = func(_ context.Context, req ports.DecisionRequest) (ports.DecisionResult, error) {
			return ports.DecisionResult{
				Key:        req.Question.Key,
				Choice:     "yield",
				Confidence: 0.3,
				Threshold:  0.5,
				Usage:      usage,
				Answer:     answer,
			}, nil
		}
		got := resolvePrepared(t, fx, context.Background(), baseInput())
		require.ErrorIs(t, got.Err, ports.ErrDecisionLowConfidence)
		require.True(t, got.Failed)
		require.True(t, got.Attempted)
		require.Equal(t, domain.InterruptionYield, got.Decision)
		require.Equal(t, "low_confidence", got.Fallback)
		require.Empty(t, got.Directive)
		require.Same(t, usage, got.Tokens)
		require.Same(t, answer, got.Answer)
	})

	t.Run("silence below threshold falls back to yield", func(t *testing.T) {
		fx := newFixture(t)
		fx.model.decideFn = func(_ context.Context, req ports.DecisionRequest) (ports.DecisionResult, error) {
			return ports.DecisionResult{
				Key:        req.Question.Key,
				Choice:     ports.DecisionKeySilence,
				Confidence: 0.3,
				Threshold:  0.5,
			}, nil
		}
		got := resolvePrepared(t, fx, context.Background(), baseInput())
		require.ErrorIs(t, got.Err, ports.ErrDecisionLowConfidence)
		require.True(t, got.Failed)
		require.Equal(t, domain.InterruptionYield, got.Decision)
		require.Equal(t, "low_confidence", got.Fallback)
		require.Empty(t, got.Directive)
	})

	t.Run("confidence at threshold applies", func(t *testing.T) {
		fx := newFixture(t)
		fx.model.decideFn = func(_ context.Context, req ports.DecisionRequest) (ports.DecisionResult, error) {
			return ports.DecisionResult{
				Key:        req.Question.Key,
				Choice:     "continue",
				Confidence: 0.5,
				Threshold:  0.5,
			}, nil
		}
		got := resolvePrepared(t, fx, context.Background(), baseInput())
		require.NoError(t, got.Err)
		require.Equal(t, domain.InterruptionContinue, got.Decision)
		require.Empty(t, got.Fallback)
	})

	t.Run("unknown choice is invalid response", func(t *testing.T) {
		fx := newFixture(t)
		decideChoice(fx.model, "dance")
		got := resolvePrepared(t, fx, context.Background(), baseInput())
		require.ErrorIs(t, got.Err, arbiter.ErrInvalidResponse)
		require.ErrorIs(t, got.Err, ports.ErrInvalidDecisionResponse)
		require.True(t, got.Failed)
		require.Equal(t, domain.InterruptionYield, got.Decision)
		require.Equal(t, "invalid_response", got.Fallback)
	})

	t.Run("choice is trimmed", func(t *testing.T) {
		fx := newFixture(t)
		fx.model.decideFn = func(_ context.Context, req ports.DecisionRequest) (ports.DecisionResult, error) {
			return ports.DecisionResult{
				Key:        req.Question.Key,
				Choice:     "  retort  ",
				Confidence: 0.9,
				Threshold:  0.5,
			}, nil
		}
		got := resolvePrepared(t, fx, context.Background(), baseInput())
		require.NoError(t, got.Err)
		require.Equal(t, domain.InterruptionRetort, got.Decision)
		require.Equal(t, domain.DefaultRetortPrompt, got.Directive)
	})
}

func TestResolveInterruptionErrors(t *testing.T) {
	errProviderDown := errors.New("provider down")
	errBadDecision := errors.New("bad decision")
	tests := []struct {
		name         string
		prepare      func(fx *fixture)
		wantErr      error
		wantFallback string
		wantBuilds   bool
		wantCloses   int
	}{
		{
			name: "decision build error",
			prepare: func(fx *fixture) {
				fx.factory.buildFn = func(
					context.Context,
					engines.ProfileID,
				) (ports.DecisionModel, error) {
					return nil, errProviderDown
				}
			},
			wantErr:      errProviderDown,
			wantFallback: "provider_error",
			wantBuilds:   true,
		},
		{
			name: "decision model error",
			prepare: func(fx *fixture) {
				fx.model.mu.Lock()
				fx.model.decideFn = func(context.Context, ports.DecisionRequest) (ports.DecisionResult, error) {
					return ports.DecisionResult{}, errBadDecision
				}
				fx.model.mu.Unlock()
			},
			wantErr:      errBadDecision,
			wantFallback: "provider_error",
			wantBuilds:   true,
			wantCloses:   1,
		},
		{
			name: "low confidence propagates",
			prepare: func(fx *fixture) {
				fx.model.mu.Lock()
				fx.model.decideFn = func(context.Context, ports.DecisionRequest) (ports.DecisionResult, error) {
					return ports.DecisionResult{}, ports.ErrDecisionLowConfidence
				}
				fx.model.mu.Unlock()
			},
			wantErr:      ports.ErrDecisionLowConfidence,
			wantFallback: "low_confidence",
			wantBuilds:   true,
			wantCloses:   1,
		},
		{
			name: "refusal propagates",
			prepare: func(fx *fixture) {
				fx.model.mu.Lock()
				fx.model.decideFn = func(context.Context, ports.DecisionRequest) (ports.DecisionResult, error) {
					return ports.DecisionResult{}, ports.ErrDecisionRefused
				}
				fx.model.mu.Unlock()
			},
			wantErr:      ports.ErrDecisionRefused,
			wantFallback: "refused",
			wantBuilds:   true,
			wantCloses:   1,
		},
		{
			name: "nil decision model",
			prepare: func(fx *fixture) {
				fx.factory.buildFn = func(
					context.Context,
					engines.ProfileID,
				) (ports.DecisionModel, error) {
					return nil, nil
				}
			},
			wantErr:      arbiter.ErrInvalidResponse,
			wantFallback: "invalid_response",
			wantBuilds:   true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			tc.prepare(fx)
			got := resolvePrepared(t, fx, context.Background(), baseInput())
			require.ErrorIs(t, got.Err, tc.wantErr)
			require.True(t, got.Failed)
			require.True(t, got.Attempted)
			require.Equal(t, tc.wantFallback, got.Fallback)
			require.Equal(t, domain.InterruptionYield, got.Decision)
			if tc.wantBuilds {
				require.NotEmpty(t, fx.factory.buildIDs())
			} else {
				require.Empty(t, fx.factory.buildIDs())
			}
			_, closes := fx.model.snapshot()
			require.Equal(t, tc.wantCloses, closes)
		})
	}

	t.Run("decision timeout", func(t *testing.T) {
		fx := newFixture(t, arbiter.WithDecisionTimeout(20*time.Millisecond))
		fx.model.mu.Lock()
		fx.model.decideFn = func(ctx context.Context, _ ports.DecisionRequest) (ports.DecisionResult, error) {
			<-ctx.Done()
			return ports.DecisionResult{}, ctx.Err()
		}
		fx.model.mu.Unlock()
		got := resolvePrepared(t, fx, context.Background(), baseInput())
		require.ErrorIs(t, got.Err, context.DeadlineExceeded)
		require.True(t, got.Failed)
		require.True(t, got.Attempted)
		require.Equal(t, "timeout", got.Fallback)
		_, closes := fx.model.snapshot()
		require.Equal(t, 1, closes)
	})
}

func TestResolveInterruptionPropagatesPartialResults(t *testing.T) {
	threshold := 0.5
	confidence := 0.82
	answer := &ports.DecisionAnswerSnapshot{
		QuestionKey:   ports.DecisionKey,
		Choice:        ports.DecisionKeyContinue,
		Confidence:    &confidence,
		Threshold:     &threshold,
		Probabilities: map[string]float64{"yield": 0.1, "continue": 0.82, "retort": 0.08},
		ResponseID:    "resp_1",
		Model:         "jev",
		Provider:      "TypeSafe",
		RawResponse:   json.RawMessage(`{"id":"resp_1","answers":{}}`),
	}
	usage := &ports.DecisionTokenUsage{PromptTokens: 10, CompletionTokens: 2, TotalTokens: 12}

	tests := []struct {
		name         string
		decide       func(ctx context.Context, req ports.DecisionRequest) (ports.DecisionResult, error)
		wantDecision domain.InterruptionDecision
		wantErrs     []error
	}{
		{
			name: "success",
			decide: func(_ context.Context, req ports.DecisionRequest) (ports.DecisionResult, error) {
				return ports.DecisionResult{
					Key: req.Question.Key, Choice: ports.DecisionKeyContinue,
					Confidence: 0.82, Threshold: 0.5, Usage: usage, Answer: answer,
				}, nil
			},
			wantDecision: domain.InterruptionContinue,
		},
		{
			name: "low confidence error",
			decide: func(_ context.Context, req ports.DecisionRequest) (ports.DecisionResult, error) {
				return ports.DecisionResult{
					Key: req.Question.Key, Choice: ports.DecisionKeyYield,
					Confidence: 0.3, Threshold: 0.5, Usage: usage, Answer: answer,
				}, ports.ErrDecisionLowConfidence
			},
			wantDecision: domain.InterruptionYield,
			wantErrs:     []error{ports.ErrDecisionLowConfidence},
		},
		{
			name: "refusal",
			decide: func(_ context.Context, req ports.DecisionRequest) (ports.DecisionResult, error) {
				return ports.DecisionResult{
					Key: req.Question.Key, Answer: answer,
				}, ports.ErrDecisionRefused
			},
			wantDecision: domain.InterruptionYield,
			wantErrs:     []error{ports.ErrDecisionRefused},
		},
		{
			name: "unknown choice",
			decide: func(_ context.Context, req ports.DecisionRequest) (ports.DecisionResult, error) {
				return ports.DecisionResult{
					Key: req.Question.Key, Choice: "dance",
					Confidence: 0.9, Threshold: 0.5, Usage: usage, Answer: answer,
				}, nil
			},
			wantDecision: domain.InterruptionYield,
			wantErrs: []error{
				arbiter.ErrInvalidResponse,
				ports.ErrInvalidDecisionResponse,
			},
		},
		{
			name: "transport error without answer",
			decide: func(_ context.Context, _ ports.DecisionRequest) (ports.DecisionResult, error) {
				return ports.DecisionResult{}, ports.ErrProviderUnavailable
			},
			wantDecision: domain.InterruptionYield,
			wantErrs:     []error{ports.ErrProviderUnavailable},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			fx.model.mu.Lock()
			fx.model.decideFn = tc.decide
			fx.model.mu.Unlock()

			got := resolvePrepared(t, fx, context.Background(), baseInput())
			require.Equal(t, tc.wantDecision, got.Decision)
			require.True(t, got.Attempted)
			if len(tc.wantErrs) == 0 {
				require.NoError(t, got.Err)
			}
			for _, wantErr := range tc.wantErrs {
				require.ErrorIs(t, got.Err, wantErr)
			}
			if tc.name == "success" || tc.name == "unknown choice" {
				require.Same(t, answer, got.Answer)
				require.Same(t, usage, got.Tokens)
			}
			if tc.name == "low confidence error" {
				require.Same(t, answer, got.Answer)
				require.Same(t, usage, got.Tokens)
			}
		})
	}
}

func TestResolveInterruptionPreservesPartialResultsOnContextError(t *testing.T) {
	fx := newFixture(t, arbiter.WithDecisionTimeout(20*time.Millisecond))
	usage := &ports.DecisionTokenUsage{PromptTokens: 10, CompletionTokens: 2, TotalTokens: 12}
	answer := &ports.DecisionAnswerSnapshot{QuestionKey: ports.DecisionKey, Choice: "retort"}
	fx.model.mu.Lock()
	fx.model.decideFn = func(ctx context.Context, req ports.DecisionRequest) (ports.DecisionResult, error) {
		<-ctx.Done()
		return ports.DecisionResult{
			Key:        req.Question.Key,
			Choice:     ports.DecisionKeyRetort,
			Confidence: 0.9,
			Threshold:  0.5,
			Usage:      usage,
			Answer:     answer,
		}, ctx.Err()
	}
	fx.model.mu.Unlock()

	got := resolvePrepared(t, fx, context.Background(), baseInput())
	require.ErrorIs(t, got.Err, context.DeadlineExceeded)
	require.True(t, got.Failed)
	require.True(t, got.Attempted)
	require.Equal(t, domain.InterruptionYield, got.Decision)
	require.Equal(t, "timeout", got.Fallback)
	require.Empty(t, got.Directive)
	require.Same(t, usage, got.Tokens)
	require.Same(t, answer, got.Answer)
	_, closes := fx.model.snapshot()
	require.Equal(t, 1, closes)
}

func TestResolveInterruptionJoinsContextError(t *testing.T) {
	fx := newFixture(t, arbiter.WithDecisionTimeout(20*time.Millisecond))
	fx.model.mu.Lock()
	fx.model.decideFn = func(ctx context.Context, _ ports.DecisionRequest) (ports.DecisionResult, error) {
		<-ctx.Done()
		return ports.DecisionResult{}, ports.ErrProviderUnavailable
	}
	fx.model.mu.Unlock()

	got := resolvePrepared(t, fx, context.Background(), baseInput())
	require.ErrorIs(t, got.Err, ports.ErrProviderUnavailable)
	require.ErrorIs(t, got.Err, context.DeadlineExceeded)
	require.Equal(t, "timeout", got.Fallback)
	require.Equal(t, domain.InterruptionYield, got.Decision)
}

func TestResolveInterruptionCloseErrorDoesNotOverrideSuccess(t *testing.T) {
	fx := newFixture(t)
	decideChoice(fx.model, ports.DecisionKeyRetort)
	fx.model.mu.Lock()
	fx.model.closeErr = errors.New("close failed")
	fx.model.mu.Unlock()

	got := resolvePrepared(t, fx, context.Background(), baseInput())
	require.NoError(t, got.Err)
	require.Equal(t, domain.InterruptionRetort, got.Decision)
	require.Contains(t, fx.logs.String(), "close decision model")
}

func TestResolveInterruptionSnapshotOnceAtPrepare(t *testing.T) {
	fx := newFixture(t)
	prep, err := fx.svc.PrepareInterruption(context.Background())
	require.NoError(t, err)
	require.True(t, prep.Configured())
	require.Equal(t, 1, fx.settings.callCount())

	next := ports.InterruptionSettings{
		DecisionProfileID:    "decision-next",
		DecisionInstructions: "next instructions",
		MainSystemPrompt:     "Next system prompt.",
		RetortPrompt:         "Next retort.",
	}
	fx.settings.set(next)
	decideChoice(fx.model, ports.DecisionKeyRetort)

	got := fx.svc.ResolveInterruption(context.Background(), prep, baseInput())
	require.NoError(t, got.Err)
	require.Equal(t, 1, fx.settings.callCount(), "resolve must use the prepared snapshot")
	require.Equal(t, []engines.ProfileID{"decision-main"}, fx.factory.buildIDs())
	reqs, _ := fx.model.snapshot()
	require.Len(t, reqs, 1)
	var state struct {
		SystemPrompt string `json:"systemPrompt"`
	}
	require.NoError(t, json.Unmarshal(reqs[0].State, &state))
	require.Equal(t, "Main system prompt.", state.SystemPrompt)
	require.Equal(t, domain.DefaultDecisionSystemPrompt, reqs[0].Question.Prompt)
	require.Equal(t, domain.DefaultRetortPrompt, got.Directive)

	prepNext, err := fx.svc.PrepareInterruption(context.Background())
	require.NoError(t, err)
	require.Equal(t, 2, fx.settings.callCount())
	gotNext := fx.svc.ResolveInterruption(context.Background(), prepNext, baseInput())
	require.NoError(t, gotNext.Err)
	require.Equal(t, []engines.ProfileID{"decision-main", "decision-next"}, fx.factory.buildIDs())
	require.Equal(t, "Next retort.", gotNext.Directive)
}

func TestResolveInterruptionDurationExcludesHistoryIncludesBuild(t *testing.T) {
	fx := newFixture(t)
	fx.history.fn = func(ctx context.Context, _ int) ([]ports.DialogueMessage, error) {
		select {
		case <-time.After(150 * time.Millisecond):
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	fx.factory.buildFn = func(ctx context.Context, _ engines.ProfileID) (ports.DecisionModel, error) {
		select {
		case <-time.After(20 * time.Millisecond):
			return fx.model, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	decideChoice(fx.model, ports.DecisionKeyYield)

	got := resolvePrepared(t, fx, context.Background(), baseInput())
	require.NoError(t, got.Err)
	require.True(t, got.Attempted)
	require.GreaterOrEqual(t, got.Duration, 20*time.Millisecond)
	require.Less(t, got.Duration, 120*time.Millisecond)
}

func TestResolveInterruptionOuterTimeoutIncludesHistory(t *testing.T) {
	fx := newFixture(t)
	fx.history.fn = func(ctx context.Context, _ int) ([]ports.DialogueMessage, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	prep, err := fx.svc.PrepareInterruption(context.Background())
	require.NoError(t, err)
	got := fx.svc.ResolveInterruption(ctx, prep, baseInput())
	require.ErrorIs(t, got.Err, context.DeadlineExceeded)
	require.True(t, got.Failed)
	require.False(t, got.Attempted)
	require.Equal(t, "timeout", got.Fallback)
	require.Zero(t, got.Duration)
	require.Empty(t, fx.factory.buildIDs())
}

func TestResolveInterruptionInnerTimeoutStartsAfterHistory(t *testing.T) {
	fx := newFixture(t, arbiter.WithDecisionTimeout(40*time.Millisecond))
	buildStarted := make(chan time.Time, 1)
	fx.history.fn = func(ctx context.Context, _ int) ([]ports.DialogueMessage, error) {
		select {
		case <-time.After(80 * time.Millisecond):
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	fx.factory.buildFn = func(ctx context.Context, _ engines.ProfileID) (ports.DecisionModel, error) {
		buildStarted <- time.Now()
		require.NoError(t, ctx.Err(), "inner timeout must start after history")
		return fx.model, nil
	}
	fx.model.mu.Lock()
	fx.model.decideFn = func(ctx context.Context, _ ports.DecisionRequest) (ports.DecisionResult, error) {
		<-ctx.Done()
		return ports.DecisionResult{}, ctx.Err()
	}
	fx.model.mu.Unlock()

	start := time.Now()
	got := resolvePrepared(t, fx, context.Background(), baseInput())
	require.ErrorIs(t, got.Err, context.DeadlineExceeded)
	require.True(t, got.Attempted)
	require.Equal(t, "timeout", got.Fallback)
	require.GreaterOrEqual(t, <-buildStarted, start.Add(70*time.Millisecond))
	require.GreaterOrEqual(t, time.Since(start), 110*time.Millisecond)
	require.Less(t, got.Duration, 75*time.Millisecond)
}

func TestResolveInterruptionOversizedConfigProviderError(t *testing.T) {
	fx := newFixture(t)
	fx.factory.buildFn = func(context.Context, engines.ProfileID) (ports.DecisionModel, error) {
		return &windowDecisionModel{fakeDecisionModel: fx.model, window: 1024}, nil
	}
	settings := baseConfig()
	settings.DecisionInstructions = strings.Repeat("x", 1300)
	fx.settings.set(settings)

	got := resolvePrepared(t, fx, context.Background(), baseInput())
	require.ErrorIs(t, got.Err, arbiter.ErrInvalidConfig)
	require.Contains(t, got.Err.Error(), "context window")
	require.Contains(t, got.Err.Error(), "instructions")
	require.True(t, got.Attempted)
	require.True(t, got.Failed)
	require.Equal(t, "provider_error", got.Fallback)
	require.Equal(t, domain.InterruptionYield, got.Decision)
	reqs, closes := fx.model.snapshot()
	require.Empty(t, reqs)
	require.Equal(t, 1, closes)
}

func TestResolveInterruptionBudgetExactSharesAndTruncationDirections(t *testing.T) {
	fx := newFixture(t)
	fx.factory.buildFn = func(context.Context, engines.ProfileID) (ports.DecisionModel, error) {
		return &windowDecisionModel{fakeDecisionModel: fx.model, window: 1024}, nil
	}
	settings := baseConfig()
	settings.DecisionInstructions = "rule"
	settings.MainSystemPrompt = "SYS-HEAD:" + strings.Repeat("\u044f", 5000)
	fx.settings.set(settings)
	fx.history.setMessages(ports.DialogueMessage{
		Role: "user",
		Text: strings.Repeat("\u043a", 5000) + "CONTEXT-END",
	})
	input := arbiter.InterruptionInput{
		CurrentReply: "REPLY-START" + strings.Repeat("\u0440", 5000) + "REPLY-END",
		UserPhrase:   "PHRASE-START" + strings.Repeat("\u0443", 5000) + "PHRASE-END",
	}

	got := resolvePrepared(t, fx, context.Background(), input)
	require.NoError(t, got.Err)
	reqs, _ := fx.model.snapshot()
	require.Len(t, reqs, 1)
	var state map[string]string
	require.NoError(t, json.Unmarshal(reqs[0].State, &state))
	require.Len(t, []rune(state["systemPrompt"]), 191)
	require.True(t, strings.HasPrefix(state["systemPrompt"], "SYS-HEAD:"))
	require.Len(t, []rune(state["context"]), 446)
	require.True(t, strings.HasSuffix(state["context"], "CONTEXT-END"))
	require.Len(t, []rune(state["currentReply"]), 319)
	require.True(t, strings.HasSuffix(state["currentReply"], "REPLY-END"))
	require.False(t, strings.HasPrefix(state["currentReply"], "REPLY-START"))
	require.Len(t, []rune(state["userPhrase"]), 320)
	require.True(t, strings.HasPrefix(state["userPhrase"], "PHRASE-START"))
	require.False(t, strings.HasSuffix(state["userPhrase"], "PHRASE-END"))
	for _, field := range []string{"systemPrompt", "context", "currentReply", "userPhrase"} {
		require.True(t, utf8.ValidString(state[field]))
	}
	total := 0
	for _, field := range []string{"systemPrompt", "context", "currentReply", "userPhrase"} {
		total += utf8.RuneCountInString(state[field])
	}
	require.Equal(t, 1276, total)
}

func TestResolveInterruptionStateOmitsEmptyFieldsAndUsesFullBudget(t *testing.T) {
	fx := newFixture(t)
	fx.factory.buildFn = func(context.Context, engines.ProfileID) (ports.DecisionModel, error) {
		return &windowDecisionModel{fakeDecisionModel: fx.model, window: 1024}, nil
	}
	settings := ports.InterruptionSettings{
		DecisionProfileID:    "decision-main",
		DecisionInstructions: "rule",
	}
	fx.settings.set(settings)
	fx.history.setMessages()
	input := arbiter.InterruptionInput{
		UserPhrase: "  " + strings.Repeat("u", 5000) + "  ",
	}

	got := resolvePrepared(t, fx, context.Background(), input)
	require.NoError(t, got.Err)
	reqs, _ := fx.model.snapshot()
	require.Len(t, reqs, 1)
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(reqs[0].State, &raw))
	_, hasSystem := raw["systemPrompt"]
	require.False(t, hasSystem)
	_, hasContext := raw["context"]
	require.False(t, hasContext)
	_, hasReply := raw["currentReply"]
	require.False(t, hasReply)
	require.Len(t, raw, 1)
	var state struct {
		UserPhrase string `json:"userPhrase"`
	}
	require.NoError(t, json.Unmarshal(reqs[0].State, &state))
	require.Len(t, []rune(state.UserPhrase), 1276)
}

func TestResolveInterruptionBudgetWaterFillPriority(t *testing.T) {
	tests := []struct {
		name         string
		systemPrompt string
		contextText  string
		currentReply string
		userPhrase   string
		want         map[string]int
		absent       []string
	}{
		{
			name:         "short user phrase and reply give leftover to context",
			contextText:  strings.Repeat("c", 5000),
			currentReply: "now",
			userPhrase:   "go",
			want: map[string]int{
				"context":      1271,
				"currentReply": 3,
				"userPhrase":   2,
			},
			absent: []string{"systemPrompt"},
		},
		{
			name:         "leftover stops at current reply before context and system",
			systemPrompt: strings.Repeat("s", 5000),
			contextText:  strings.Repeat("c", 94),
			currentReply: strings.Repeat("r", 5000),
			userPhrase:   "go",
			want: map[string]int{
				"systemPrompt": 191,
				"context":      100,
				"currentReply": 983,
				"userPhrase":   2,
			},
		},
		{
			name:         "leftover reaches context before system",
			systemPrompt: strings.Repeat("s", 5000),
			contextText:  strings.Repeat("c", 5000),
			currentReply: strings.Repeat("r", 10),
			userPhrase:   "go",
			want: map[string]int{
				"systemPrompt": 191,
				"context":      1073,
				"currentReply": 10,
				"userPhrase":   2,
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			fx.factory.buildFn = func(context.Context, engines.ProfileID) (ports.DecisionModel, error) {
				return &windowDecisionModel{fakeDecisionModel: fx.model, window: 1024}, nil
			}
			settings := baseConfig()
			settings.DecisionInstructions = "rule"
			settings.MainSystemPrompt = tc.systemPrompt
			fx.settings.set(settings)
			fx.history.setMessages(ports.DialogueMessage{Role: "user", Text: tc.contextText})
			input := arbiter.InterruptionInput{
				CurrentReply: tc.currentReply,
				UserPhrase:   tc.userPhrase,
			}
			got := resolvePrepared(t, fx, context.Background(), input)
			require.NoError(t, got.Err)
			reqs, _ := fx.model.snapshot()
			require.Len(t, reqs, 1)
			var raw map[string]string
			require.NoError(t, json.Unmarshal(reqs[0].State, &raw))
			for _, absent := range tc.absent {
				_, ok := raw[absent]
				require.False(t, ok, "field %s must be omitted", absent)
			}
			total := 0
			for field, wantLen := range tc.want {
				value, ok := raw[field]
				require.True(t, ok, "field %s must be present", field)
				require.Len(t, []rune(value), wantLen, "field %s", field)
				total += wantLen
			}
			require.Equal(t, 1276, total)
		})
	}
}

func TestResolveInterruptionInstructionsReduceBudget(t *testing.T) {
	tests := []struct {
		name         string
		instructions string
		wantRunes    int
	}{
		{name: "one rune instruction", instructions: "x", wantRunes: 1278},
		{name: "two token instruction", instructions: "rule", wantRunes: 1276},
		{name: "even rune instruction", instructions: strings.Repeat("x", 204), wantRunes: 1076},
		{name: "odd rune instruction rounds up", instructions: strings.Repeat("x", 205), wantRunes: 1074},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			fx.factory.buildFn = func(context.Context, engines.ProfileID) (ports.DecisionModel, error) {
				return &windowDecisionModel{fakeDecisionModel: fx.model, window: 1024}, nil
			}
			settings := baseConfig()
			settings.DecisionInstructions = tc.instructions
			settings.MainSystemPrompt = ""
			fx.settings.set(settings)
			fx.history.setMessages()
			got := resolvePrepared(t, fx, context.Background(), arbiter.InterruptionInput{
				UserPhrase: strings.Repeat("u", 5000),
			})
			require.NoError(t, got.Err)
			reqs, _ := fx.model.snapshot()
			require.Len(t, reqs, 1)
			var state struct {
				UserPhrase string `json:"userPhrase"`
			}
			require.NoError(t, json.Unmarshal(reqs[0].State, &state))
			require.Len(t, []rune(state.UserPhrase), tc.wantRunes)
		})
	}
}

func TestResolveInterruptionDefaultContextWindowFallback(t *testing.T) {
	defaultTokens := (utf8.RuneCountInString(domain.DefaultDecisionSystemPrompt) + 1) / 2
	defaultRunes := (16384 - 256 - 128 - defaultTokens) * 2
	overrideRunes := (2048 - 256 - 128 - defaultTokens) * 2
	tests := []struct {
		name      string
		window    *int
		wantRunes int
	}{
		{name: "model without window reporter uses fallback", wantRunes: defaultRunes},
		{name: "zero reported window uses fallback", window: intPtr(0), wantRunes: defaultRunes},
		{name: "reported window overrides fallback", window: intPtr(2048), wantRunes: overrideRunes},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			if tc.window != nil {
				window := *tc.window
				fx.factory.buildFn = func(context.Context, engines.ProfileID) (ports.DecisionModel, error) {
					return &windowDecisionModel{fakeDecisionModel: fx.model, window: window}, nil
				}
			}
			settings := ports.InterruptionSettings{DecisionProfileID: "decision-main"}
			fx.settings.set(settings)
			fx.history.setMessages()
			got := resolvePrepared(t, fx, context.Background(), arbiter.InterruptionInput{
				UserPhrase: strings.Repeat("u", 40000),
			})
			require.NoError(t, got.Err)
			reqs, _ := fx.model.snapshot()
			require.Len(t, reqs, 1)
			var state struct {
				SystemPrompt string `json:"systemPrompt"`
				Context      string `json:"context"`
				CurrentReply string `json:"currentReply"`
				UserPhrase   string `json:"userPhrase"`
			}
			require.NoError(t, json.Unmarshal(reqs[0].State, &state))
			require.Len(t, []rune(state.UserPhrase), tc.wantRunes)
			require.Empty(t, state.SystemPrompt)
			require.Empty(t, state.Context)
			require.Empty(t, state.CurrentReply)
		})
	}
}

func TestResolveInterruptionContextKeepsNewestLines(t *testing.T) {
	fx := newFixture(t)
	fx.factory.buildFn = func(context.Context, engines.ProfileID) (ports.DecisionModel, error) {
		return &windowDecisionModel{fakeDecisionModel: fx.model, window: 1024}, nil
	}
	settings := baseConfig()
	settings.DecisionInstructions = "rule"
	settings.MainSystemPrompt = ""
	fx.settings.set(settings)
	fx.history.setMessages(ports.DialogueMessage{
		Role: "user",
		Text: "oldest\n" + strings.Repeat("x", 1270) + "\nnewest",
	})
	got := resolvePrepared(t, fx, context.Background(), arbiter.InterruptionInput{
		UserPhrase: "go",
	})
	require.NoError(t, got.Err)
	reqs, _ := fx.model.snapshot()
	require.Len(t, reqs, 1)
	var state struct {
		Context    string `json:"context"`
		UserPhrase string `json:"userPhrase"`
	}
	require.NoError(t, json.Unmarshal(reqs[0].State, &state))
	require.Equal(t, "newest", state.Context)
	require.Equal(t, "go", state.UserPhrase)
}

func intPtr(v int) *int { return &v }
