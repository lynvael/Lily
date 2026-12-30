package decisions_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/decision/decisions"
	"github.com/lynvael/Lily/internal/engines"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
	"github.com/lynvael/Lily/internal/platform/httpx"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

const testSecret = "super-secret-token-value"

func testProfile(endpoint, params string) engines.Profile {
	return engines.Profile{
		ID:       "decisions-test",
		Engine:   decisions.EngineID,
		Type:     engines.EngineDecision,
		Endpoint: endpoint,
		Model:    "decision-model",
		Params:   json.RawMessage(params),
	}
}

func testConfig(endpoint, params string) engines.BuildConfig {
	return engines.BuildConfig{
		Profile: testProfile(endpoint, params),
		Secret:  testSecret,
	}
}

func buildModel(t *testing.T, cfg engines.BuildConfig) lilyports.DecisionModel {
	t.Helper()
	model, err := decisions.NewDecisionModel(context.Background(), cfg)
	require.NoError(t, err)
	return model
}

func validRequest() lilyports.DecisionRequest {
	return lilyports.DecisionRequest{
		State: json.RawMessage(`{"userPhrase":"hello"}`),
		Question: lilyports.DecisionQuestion{
			Key:     "interruption_decision",
			Prompt:  "Pick one.",
			Options: []string{"yield", "continue", "retort", "silence"},
		},
	}
}

func TestDecisionDescriptor(t *testing.T) {
	desc := decisions.DecisionDescriptor()
	require.Equal(t, decisions.EngineID, desc.EngineID)
	require.Equal(t, engines.EngineDecision, desc.Type)
	require.Equal(t, "Decisions API", desc.DisplayName)
	require.Equal(t, "Decision model over a TypeSafe Jev /decisions choice API", desc.Description)
	require.False(t, desc.Capabilities.Streaming)
	require.Len(t, desc.Params, 4)
	spec := desc.Params[0]
	require.Equal(t, "confidence_threshold", spec.Key)
	require.Equal(t, engines.ParamNumber, spec.Kind)
	require.Equal(t, 0.5, spec.Default)
	require.NotNil(t, spec.Min)
	require.Equal(t, 0.0, *spec.Min)
	require.NotNil(t, spec.Max)
	require.Equal(t, 1.0, *spec.Max)
	require.NotNil(t, spec.Step)
	require.Equal(t, 0.05, *spec.Step)
	require.Equal(t, "Answers below this confidence fall back to yield (0..1); default 0.5.", spec.Help)

	window := desc.Params[1]
	require.Equal(t, "context_window", window.Key)
	require.Equal(t, "Context window", window.Label)
	require.Equal(t, "Decision model context window in tokens; the arbiter trims its state to fit (default 16384).", window.Help)
	require.Equal(t, engines.ParamInteger, window.Kind)
	require.Equal(t, 16384, window.Default)
	require.NotNil(t, window.Min)
	require.Equal(t, 1024.0, *window.Min)
	require.NotNil(t, window.Max)
	require.Equal(t, 131072.0, *window.Max)
	require.NotNil(t, window.Step)
	require.Equal(t, 1024.0, *window.Step)

	require.Equal(t, "price_input_per_mtok", desc.Params[2].Key)
	require.Equal(t, engines.ParamNumber, desc.Params[2].Kind)
	require.False(t, desc.Params[2].Required)
	require.Equal(t, "price_output_per_mtok", desc.Params[3].Key)
}

func TestValidateDecisionProfile(t *testing.T) {
	tests := []struct {
		name    string
		profile engines.Profile
		wantErr error
	}{
		{
			name:    "valid without secret",
			profile: testProfile("http://127.0.0.1:8088", `{}`),
		},
		{
			name:    "valid trailing slash and threshold",
			profile: testProfile("http://127.0.0.1:8088/", `{"confidence_threshold":0.7}`),
		},
		{
			name: "empty endpoint",
			profile: func() engines.Profile {
				p := testProfile("   ", `{}`)
				return p
			}(),
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "empty model",
			profile: func() engines.Profile {
				p := testProfile("http://127.0.0.1:8088", `{}`)
				p.Model = " "
				return p
			}(),
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name:    "unknown param",
			profile: testProfile("http://127.0.0.1:8088", `{"other":1}`),
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name:    "threshold above max",
			profile: testProfile("http://127.0.0.1:8088", `{"confidence_threshold":1.1}`),
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name:    "threshold below min",
			profile: testProfile("http://127.0.0.1:8088", `{"confidence_threshold":-0.1}`),
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name:    "threshold wrong type",
			profile: testProfile("http://127.0.0.1:8088", `{"confidence_threshold":"high"}`),
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name:    "context window min accepted",
			profile: testProfile("http://127.0.0.1:8088", `{"context_window":1024}`),
		},
		{
			name:    "context window max accepted",
			profile: testProfile("http://127.0.0.1:8088", `{"context_window":131072}`),
		},
		{
			name:    "context window below min",
			profile: testProfile("http://127.0.0.1:8088", `{"context_window":1023}`),
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name:    "context window above max",
			profile: testProfile("http://127.0.0.1:8088", `{"context_window":131073}`),
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name:    "context window wrong type",
			profile: testProfile("http://127.0.0.1:8088", `{"context_window":"16384"}`),
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name:    "context window fractional rejected",
			profile: testProfile("http://127.0.0.1:8088", `{"context_window":16384.5}`),
			wantErr: engines.ErrInvalidProfileParams,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := decisions.ValidateDecisionProfile(tc.profile)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestDecisionProfileRulesDoNotRepeatSchemaValidation(t *testing.T) {
	tests := []struct {
		name        string
		profile     engines.Profile
		validateErr string
		rulesErr    string
		registryErr string
	}{
		{name: "valid profile", profile: testProfile("http://127.0.0.1:8088", `{}`)},
		{
			name:        "schema error only is not rechecked by rules",
			profile:     testProfile("http://127.0.0.1:8088", `{"other":1}`),
			validateErr: "unknown parameter",
			registryErr: "unknown parameter",
		},
		{
			name:        "schema range error only is not rechecked by rules",
			profile:     testProfile("http://127.0.0.1:8088", `{"confidence_threshold":1.1}`),
			validateErr: "above maximum",
			registryErr: "above maximum",
		},
		{
			name:        "missing endpoint",
			profile:     testProfile("   ", `{}`),
			validateErr: "endpoint is required",
			rulesErr:    "endpoint is required",
			registryErr: "endpoint is required",
		},
		{
			name: "missing model",
			profile: func() engines.Profile {
				p := testProfile("http://127.0.0.1:8088", `{}`)
				p.Model = " "
				return p
			}(),
			validateErr: "model is required",
			rulesErr:    "model is required",
			registryErr: "model is required",
		},
		{
			name:        "schema error wins over extra error",
			profile:     testProfile("", `{"other":1}`),
			validateErr: "unknown parameter",
			rulesErr:    "endpoint is required",
			registryErr: "unknown parameter",
		},
	}

	registry := engines.NewRegistry[struct{}](engines.EngineDecision)
	require.NoError(t, registry.Register(
		decisions.DecisionDescriptor(),
		func(context.Context, engines.BuildConfig) (struct{}, error) { return struct{}{}, nil },
		engines.WithProfileValidator(decisions.ValidateDecisionProfileRules),
	))
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			checkProfileErr(t, decisions.ValidateDecisionProfile(tc.profile), tc.validateErr)
			checkProfileErr(t, decisions.ValidateDecisionProfileRules(tc.profile), tc.rulesErr)
			checkProfileErr(t, registry.ValidateProfile(tc.profile), tc.registryErr)
		})
	}
}

func checkProfileErr(t *testing.T, err error, wantText string) {
	t.Helper()
	if wantText == "" {
		require.NoError(t, err)
		return
	}
	require.ErrorIs(t, err, engines.ErrInvalidProfileParams)
	require.Contains(t, err.Error(), wantText)
}

func TestDecisionModelContextWindow(t *testing.T) {
	tests := []struct {
		name   string
		params string
		want   int
	}{
		{name: "default when absent", params: `{}`, want: 16384},
		{name: "default with threshold only", params: `{"confidence_threshold":0.7}`, want: 16384},
		{name: "custom window", params: `{"context_window":32768}`, want: 32768},
		{name: "minimum window", params: `{"context_window":1024}`, want: 1024},
		{name: "maximum window", params: `{"context_window":131072}`, want: 131072},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model := buildModel(t, testConfig("http://127.0.0.1:8088", tc.params))
			reporter, ok := model.(lilyports.ContextWindowReporter)
			require.True(t, ok)
			require.Equal(t, tc.want, reporter.ContextWindowTokens())
			require.NoError(t, model.Close())
		})
	}

	t.Run("invalid window rejected on build", func(t *testing.T) {
		_, err := decisions.NewDecisionModel(
			context.Background(),
			testConfig("http://127.0.0.1:8088", `{"context_window":100}`),
		)
		require.ErrorIs(t, err, engines.ErrInvalidProfileParams)
	})
}

func TestDecisionModelSuccess(t *testing.T) {
	var (
		method string
		path   string
		auth   string
		raw    []byte
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		path = r.URL.Path
		auth = r.Header.Get("Authorization")
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		assert.Equal(t, "application/json", r.Header.Get("Accept"))
		var err error
		raw, err = io.ReadAll(r.Body)
		assert.NoError(t, err)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": "rai-dec-1",
			"model": "typesafe/jev-1.16",
			"provider": "TypeSafe",
			"answers": {
				"interruption_decision": {
					"type": "choice",
					"choice": "retort",
					"confidence": 0.82,
					"probabilities": {"yield": 0.1, "continue": 0.08, "retort": 0.82}
				}
			},
			"usage": {"input_tokens": 633, "output_tokens": 73}
		}`))
	}))
	defer srv.Close()

	model := buildModel(t, testConfig(srv.URL+"/", `{}`))
	t.Cleanup(func() { require.NoError(t, model.Close()) })

	result, err := model.Decide(context.Background(), validRequest())
	require.NoError(t, err)
	require.Equal(t, "interruption_decision", result.Key)
	require.Equal(t, "retort", result.Choice)
	require.InDelta(t, 0.82, result.Confidence, 1e-9)
	require.Equal(t, map[string]float64{"yield": 0.1, "continue": 0.08, "retort": 0.82}, result.Probabilities)
	require.Equal(t, &lilyports.DecisionTokenUsage{
		PromptTokens: 633, CompletionTokens: 73, TotalTokens: 706,
	}, result.Usage)

	require.Equal(t, http.MethodPost, method)
	require.Equal(t, "/decisions", path)
	require.Equal(t, "Bearer "+testSecret, auth)
	require.JSONEq(
		t,
		`{
			"model": "decision-model",
			"state": {"userPhrase": "hello"},
			"questions": {
				"interruption_decision": {
					"type": "choice",
					"instructions": "Pick one.",
					"criteria": {"yield": null, "continue": null, "retort": null, "silence": null}
				}
			}
		}`,
		string(raw),
	)
}

func TestDecisionModelNoSecretOmitsAuthorization(t *testing.T) {
	var authHeader string
	var sawAuth bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		_, sawAuth = r.Header["Authorization"]
		_, _ = w.Write([]byte(`{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.9}}}`))
	}))
	defer srv.Close()

	cfg := testConfig(srv.URL, `{}`)
	cfg.Secret = ""
	model := buildModel(t, cfg)
	result, err := model.Decide(context.Background(), validRequest())
	require.NoError(t, err)
	require.Equal(t, "yield", result.Choice)
	require.False(t, sawAuth)
	require.Empty(t, authHeader)
	require.Nil(t, result.Probabilities)
}

func TestDecisionModelEndpointWithPath(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"answers":{"interruption_decision":{"type":"choice","choice":"continue","confidence":0.8}}}`))
	}))
	defer srv.Close()

	model := buildModel(t, testConfig(srv.URL+"/api/v1/", `{}`))
	_, err := model.Decide(context.Background(), validRequest())
	require.NoError(t, err)
	require.Equal(t, "/api/v1/decisions", path)
}

func TestDecisionModelAnswerSnapshot(t *testing.T) {
	successBody := `{
		"id": "rai-dec-9",
		"model": "typesafe/jev-1.16",
		"provider": "TypeSafe",
		"answers": {
			"interruption_decision": {
				"type": "choice",
				"choice": "retort",
				"confidence": 0.82,
				"probabilities": {"yield": 0.1, "continue": 0.08, "retort": 0.82}
			}
		},
		"usage": {"input_tokens": 633, "output_tokens": 73}
	}`
	lowConfidenceBody := `{"id":"rai-low","model":"m-low","provider":"p-low","answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.3,"probabilities":{"yield":0.3,"continue":0.7}}}}`
	refusalBody := `{"id":"rai-ref","model":"m-ref","provider":"p-ref","answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.9}},"refusal":"policy refusal"}`
	missingAnswerBody := `{"id":"rai-missing","model":"m-missing","provider":"p-missing","answers":{}}`
	invalidChoiceBody := `{"id":"rai-choice","model":"m-choice","provider":"p-choice","answers":{"interruption_decision":{"type":"choice","choice":"dance","confidence":0.9}}}`
	invalidConfidenceBody := `{"id":"rai-conf","model":"m-conf","provider":"p-conf","answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":1.2}}}`

	tests := []struct {
		name    string
		params  string
		body    string
		wantErr error
		check   func(t *testing.T, result lilyports.DecisionResult)
	}{
		{
			name:   "success",
			params: `{}`,
			body:   successBody,
			check: func(t *testing.T, result lilyports.DecisionResult) {
				require.Equal(t, "interruption_decision", result.Key)
				require.Equal(t, "retort", result.Choice)
				require.Equal(t, &lilyports.DecisionTokenUsage{
					PromptTokens: 633, CompletionTokens: 73, TotalTokens: 706,
				}, result.Usage)
				answer := result.Answer
				require.NotNil(t, answer)
				require.Equal(t, "interruption_decision", answer.QuestionKey)
				require.Equal(t, "retort", answer.Choice)
				require.NotNil(t, answer.Confidence)
				require.Equal(t, 0.82, *answer.Confidence)
				require.NotNil(t, answer.Threshold)
				require.Equal(t, 0.5, *answer.Threshold)
				require.Equal(t, map[string]float64{
					"yield": 0.1, "continue": 0.08, "retort": 0.82,
				}, answer.Probabilities)
				require.Empty(t, answer.Refusal)
				require.Equal(t, "rai-dec-9", answer.ResponseID)
				require.Equal(t, "typesafe/jev-1.16", answer.Model)
				require.Equal(t, "TypeSafe", answer.Provider)
				require.JSONEq(t, successBody, string(answer.RawResponse))
			},
		},
		{
			name:   "low confidence returns threshold",
			params: `{"confidence_threshold":0.4}`,
			body:   lowConfidenceBody,
			check: func(t *testing.T, result lilyports.DecisionResult) {
				require.Equal(t, "interruption_decision", result.Key)
				require.Equal(t, "yield", result.Choice)
				require.Equal(t, 0.3, result.Confidence)
				require.Equal(t, 0.4, result.Threshold)
				answer := result.Answer
				require.NotNil(t, answer)
				require.Equal(t, "yield", answer.Choice)
				require.NotNil(t, answer.Confidence)
				require.Equal(t, 0.3, *answer.Confidence)
				require.NotNil(t, answer.Threshold)
				require.Equal(t, 0.4, *answer.Threshold)
				require.Equal(t, map[string]float64{"yield": 0.3, "continue": 0.7}, answer.Probabilities)
				require.Equal(t, "rai-low", answer.ResponseID)
				require.Equal(t, "m-low", answer.Model)
				require.Equal(t, "p-low", answer.Provider)
				require.JSONEq(t, lowConfidenceBody, string(answer.RawResponse))
			},
		},
		{
			name:    "refusal",
			params:  `{}`,
			body:    refusalBody,
			wantErr: lilyports.ErrDecisionRefused,
			check: func(t *testing.T, result lilyports.DecisionResult) {
				answer := result.Answer
				require.NotNil(t, answer)
				require.Equal(t, "policy refusal", answer.Refusal)
				require.Equal(t, "rai-ref", answer.ResponseID)
				require.Equal(t, "m-ref", answer.Model)
				require.Equal(t, "p-ref", answer.Provider)
				require.Equal(t, "yield", answer.Choice)
				require.JSONEq(t, refusalBody, string(answer.RawResponse))
			},
		},
		{
			name:    "missing answer",
			params:  `{}`,
			body:    missingAnswerBody,
			wantErr: lilyports.ErrInvalidDecisionResponse,
			check: func(t *testing.T, result lilyports.DecisionResult) {
				answer := result.Answer
				require.NotNil(t, answer)
				require.Equal(t, "interruption_decision", answer.QuestionKey)
				require.Empty(t, answer.Choice)
				require.Nil(t, answer.Confidence)
				require.Equal(t, "rai-missing", answer.ResponseID)
				require.Equal(t, "m-missing", answer.Model)
				require.Equal(t, "p-missing", answer.Provider)
				require.JSONEq(t, missingAnswerBody, string(answer.RawResponse))
			},
		},
		{
			name:    "invalid choice",
			params:  `{}`,
			body:    invalidChoiceBody,
			wantErr: lilyports.ErrInvalidDecisionResponse,
			check: func(t *testing.T, result lilyports.DecisionResult) {
				answer := result.Answer
				require.NotNil(t, answer)
				require.Equal(t, "dance", answer.Choice)
				require.Equal(t, "rai-choice", answer.ResponseID)
				require.JSONEq(t, invalidChoiceBody, string(answer.RawResponse))
			},
		},
		{
			name:    "invalid confidence",
			params:  `{}`,
			body:    invalidConfidenceBody,
			wantErr: lilyports.ErrInvalidDecisionResponse,
			check: func(t *testing.T, result lilyports.DecisionResult) {
				answer := result.Answer
				require.NotNil(t, answer)
				require.NotNil(t, answer.Confidence)
				require.Equal(t, 1.2, *answer.Confidence)
				require.Equal(t, "rai-conf", answer.ResponseID)
				require.JSONEq(t, invalidConfidenceBody, string(answer.RawResponse))
			},
		},
		{
			name:    "empty body",
			params:  `{}`,
			body:    ``,
			wantErr: lilyports.ErrInvalidDecisionResponse,
			check: func(t *testing.T, result lilyports.DecisionResult) {
				require.Nil(t, result.Answer)
			},
		},
		{
			name:    "malformed json",
			params:  `{}`,
			body:    `{"answers":`,
			wantErr: lilyports.ErrInvalidDecisionResponse,
			check: func(t *testing.T, result lilyports.DecisionResult) {
				require.Nil(t, result.Answer)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			model := buildModel(t, testConfig(srv.URL, tc.params))
			result, err := model.Decide(context.Background(), validRequest())
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			tc.check(t, result)
		})
	}
}

func TestDecisionModelAnswerNilWhenBodyNotParsed(t *testing.T) {
	t.Run("status error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"id":"never-parsed"}`))
		}))
		defer srv.Close()

		model := buildModel(t, testConfig(srv.URL, `{}`))
		result, err := model.Decide(context.Background(), validRequest())
		require.ErrorIs(t, err, lilyports.ErrProviderUnavailable)
		require.Nil(t, result.Answer)
	})

	t.Run("body too large", func(t *testing.T) {
		big := `{"id":"too-big","padding":"` + strings.Repeat("a", 70<<10) + `"}`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(big))
		}))
		defer srv.Close()

		model := buildModel(t, testConfig(srv.URL, `{}`))
		result, err := model.Decide(context.Background(), validRequest())
		require.ErrorIs(t, err, lilyports.ErrInvalidDecisionResponse)
		require.Nil(t, result.Answer)
	})

	t.Run("transport error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		endpoint := srv.URL
		srv.Close()

		model := buildModel(t, testConfig(endpoint, `{}`))
		result, err := model.Decide(context.Background(), validRequest())
		require.ErrorIs(t, err, lilyports.ErrProviderUnavailable)
		require.Nil(t, result.Answer)
	})

	t.Run("context already canceled", func(t *testing.T) {
		model := buildModel(t, testConfig("http://127.0.0.1:8088", `{}`))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		result, err := model.Decide(ctx, validRequest())
		require.ErrorIs(t, err, lilyports.ErrProviderUnavailable)
		require.ErrorIs(t, err, context.Canceled)
		require.Nil(t, result.Answer)
	})
}

func TestDecisionInvalidAnswerDetailPersistsInUsageRecord(t *testing.T) {
	const body = `{"id":"rai-bad","model":"m","provider":"p","answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.9,"probabilities":{"yield":0.9,"continue":-0.1}}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	model := buildModel(t, testConfig(srv.URL, `{}`))
	result, err := model.Decide(context.Background(), validRequest())
	require.ErrorIs(t, err, lilyports.ErrInvalidDecisionResponse)
	require.NotNil(t, result.Answer)
	require.Equal(t, "interruption_decision", result.Answer.QuestionKey)
	require.Equal(t, "yield", result.Answer.Choice)
	require.Equal(t, -0.1, result.Answer.Probabilities["continue"])
	require.JSONEq(t, body, string(result.Answer.RawResponse))

	answer := result.Answer
	record, err := usagedomain.NewRecord(usagedomain.Record{
		ID:         "use_1",
		MessageID:  "msg_1",
		SessionID:  "vs_1",
		Kind:       usagedomain.KindDecision,
		ProfileID:  "dec-1",
		Model:      "jev",
		Outcome:    usagedomain.OutcomeFailed,
		OccurredAt: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC),
		DurationMs: 10,
		Detail: &usagedomain.DecisionDetail{
			QuestionKey:   answer.QuestionKey,
			ModelChoice:   answer.Choice,
			Confidence:    answer.Confidence,
			Threshold:     answer.Threshold,
			Probabilities: answer.Probabilities,
			Refusal:       answer.Refusal,
			ResponseID:    answer.ResponseID,
			Model:         answer.Model,
			Provider:      answer.Provider,
			Effective:     "yield",
			Fallback:      "invalid_response",
			Response:      answer.RawResponse,
		},
	})
	require.NoError(t, err, "untrusted provider detail must still be persistable")
	require.NotNil(t, record.Detail)
	require.Equal(t, -0.1, record.Detail.Probabilities["continue"])
	require.JSONEq(t, body, string(record.Detail.Response))
}

func TestDecisionModelRefusal(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.9}},"refusal":"policy refusal ` + testSecret + `"}`))
	}))
	defer srv.Close()

	cfg := testConfig(srv.URL, `{}`)
	cfg.Logger = logger
	model := buildModel(t, cfg)
	_, err := model.Decide(context.Background(), validRequest())
	require.ErrorIs(t, err, lilyports.ErrDecisionRefused)
	require.NotContains(t, err.Error(), testSecret)
	require.NotContains(t, logs.String(), testSecret)
}

func TestDecisionModelStatusMapping(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr error
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"error":"bad key"}`, wantErr: lilyports.ErrProviderUnauthorized},
		{name: "forbidden", status: http.StatusForbidden, body: `{"error":"forbidden"}`, wantErr: lilyports.ErrProviderUnauthorized},
		{name: "rate limited", status: http.StatusTooManyRequests, body: `slow down`, wantErr: lilyports.ErrRateLimited},
		{name: "server error", status: http.StatusInternalServerError, body: `oops`, wantErr: lilyports.ErrProviderUnavailable},
		{name: "bad request", status: http.StatusBadRequest, body: `{"error":"bad state"}`, wantErr: lilyports.ErrInvalidRequest},
		{name: "not found", status: http.StatusNotFound, body: `missing`, wantErr: lilyports.ErrInvalidRequest},
		{name: "payload too large", status: http.StatusRequestEntityTooLarge, body: `too big`, wantErr: lilyports.ErrInvalidRequest},
		{name: "unsupported media", status: http.StatusUnsupportedMediaType, body: `bad media`, wantErr: lilyports.ErrInvalidRequest},
		{name: "unprocessable", status: http.StatusUnprocessableEntity, body: `invalid`, wantErr: lilyports.ErrInvalidRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body + " " + testSecret))
			}))
			defer srv.Close()

			cfg := testConfig(srv.URL, `{}`)
			cfg.Logger = logger
			model := buildModel(t, cfg)
			_, err := model.Decide(context.Background(), validRequest())
			require.ErrorIs(t, err, tc.wantErr)
			require.NotContains(t, err.Error(), testSecret)
			require.NotContains(t, err.Error(), "Bearer ")
			require.NotContains(t, logs.String(), testSecret)
			if errors.Is(tc.wantErr, lilyports.ErrInvalidRequest) {
				require.Contains(t, err.Error(), "decisions: status")
			}
		})
	}
}

func TestDecisionModelStatusBodyReadCancellation(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.(http.Flusher).Flush()
		close(started)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(server.Close)

	model := buildModel(t, testConfig(server.URL, `{}`))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	go func() {
		<-started
		cancel()
	}()

	_, err := model.Decide(ctx, validRequest())
	require.ErrorIs(t, err, lilyports.ErrProviderUnavailable)
	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, lilyports.ErrInvalidRequest)
}

func TestDecisionModelStatusSnippetRedactsAndCaps(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(
			w,
			"rejected auth="+r.Header.Get("Authorization")+" "+strings.Repeat("z", 5000),
		)
	}))
	defer srv.Close()

	model := buildModel(t, testConfig(srv.URL, `{}`))
	_, err := model.Decide(context.Background(), validRequest())
	require.ErrorIs(t, err, lilyports.ErrInvalidRequest)
	require.NotContains(t, err.Error(), testSecret)
	require.Contains(t, err.Error(), "[redacted]")
	require.LessOrEqual(t, strings.Count(err.Error(), "z"), httpx.MaxSnippetRunes)
}

func TestDecisionModelBadRequestSnippet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"state must be an object"}`))
	}))
	defer srv.Close()

	model := buildModel(t, testConfig(srv.URL, `{}`))
	_, err := model.Decide(context.Background(), validRequest())
	require.ErrorIs(t, err, lilyports.ErrInvalidRequest)
	require.Contains(t, err.Error(), `state must be an object`)
}

func TestDecisionModelInvalidAnswerBranches(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr error
	}{
		{
			name:    "empty body",
			body:    ``,
			wantErr: lilyports.ErrInvalidDecisionResponse,
		},
		{
			name:    "malformed json",
			body:    `{"answers":`,
			wantErr: lilyports.ErrInvalidDecisionResponse,
		},
		{
			name:    "legacy answers array",
			body:    `{"answers":[{"key":"interruption_decision","choice":"yield","confidence":0.9}]}`,
			wantErr: lilyports.ErrInvalidDecisionResponse,
		},
		{
			name:    "missing answers",
			body:    `{"answers":{}}`,
			wantErr: lilyports.ErrInvalidDecisionResponse,
		},
		{
			name:    "null answers",
			body:    `{"answers":null}`,
			wantErr: lilyports.ErrInvalidDecisionResponse,
		},
		{
			name:    "answer for another key",
			body:    `{"answers":{"other":{"type":"choice","choice":"yield","confidence":0.9}}}`,
			wantErr: lilyports.ErrInvalidDecisionResponse,
		},
		{
			name:    "choice not in options",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"dance","confidence":0.9}}}`,
			wantErr: lilyports.ErrInvalidDecisionResponse,
		},
		{
			name:    "missing confidence",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"yield"}}}`,
			wantErr: lilyports.ErrInvalidDecisionResponse,
		},
		{
			name:    "confidence not a number",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":"high"}}}`,
			wantErr: lilyports.ErrInvalidDecisionResponse,
		},
		{
			name:    "confidence above one",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":1.2}}}`,
			wantErr: lilyports.ErrInvalidDecisionResponse,
		},
		{
			name:    "confidence below zero",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":-0.1}}}`,
			wantErr: lilyports.ErrInvalidDecisionResponse,
		},
		{
			name:    "probabilities not numbers",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.9,"probabilities":{"yield":"high"}}}}`,
			wantErr: lilyports.ErrInvalidDecisionResponse,
		},
		{
			name:    "probabilities out of range",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.9,"probabilities":{"yield":1.5}}}}`,
			wantErr: lilyports.ErrInvalidDecisionResponse,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			model := buildModel(t, testConfig(srv.URL, `{}`))
			_, err := model.Decide(context.Background(), validRequest())
			require.ErrorIs(t, err, tc.wantErr)
			require.NotContains(t, err.Error(), testSecret)
		})
	}
}

func TestDecisionModelThreshold(t *testing.T) {
	tests := []struct {
		name           string
		params         string
		answer         string
		wantChoice     string
		wantConfidence float64
		wantThreshold  float64
	}{
		{
			name:           "default threshold at half",
			params:         `{}`,
			answer:         `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.5}}}`,
			wantChoice:     "yield",
			wantConfidence: 0.5,
			wantThreshold:  0.5,
		},
		{
			name:           "default threshold below half",
			params:         `{}`,
			answer:         `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.49}}}`,
			wantChoice:     "yield",
			wantConfidence: 0.49,
			wantThreshold:  0.5,
		},
		{
			name:           "custom threshold at boundary",
			params:         `{"confidence_threshold":0.7}`,
			answer:         `{"answers":{"interruption_decision":{"type":"choice","choice":"continue","confidence":0.7}}}`,
			wantChoice:     "continue",
			wantConfidence: 0.7,
			wantThreshold:  0.7,
		},
		{
			name:           "custom threshold below boundary",
			params:         `{"confidence_threshold":0.7}`,
			answer:         `{"answers":{"interruption_decision":{"type":"choice","choice":"continue","confidence":0.69}}}`,
			wantChoice:     "continue",
			wantConfidence: 0.69,
			wantThreshold:  0.7,
		},
		{
			name:           "zero threshold accepts zero confidence",
			params:         `{"confidence_threshold":0}`,
			answer:         `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0}}}`,
			wantChoice:     "yield",
			wantConfidence: 0,
			wantThreshold:  0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.answer))
			}))
			defer srv.Close()

			model := buildModel(t, testConfig(srv.URL, tc.params))
			result, err := model.Decide(context.Background(), validRequest())
			require.NoError(t, err)
			require.Equal(t, tc.wantChoice, result.Choice)
			require.InDelta(t, tc.wantConfidence, result.Confidence, 1e-9)
			require.InDelta(t, tc.wantThreshold, result.Threshold, 1e-9)
		})
	}
}

func TestDecisionModelBodyTooLarge(t *testing.T) {
	big := `{"answers":{},"padding":"` + strings.Repeat("a", 70<<10) + `"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(big))
	}))
	defer srv.Close()

	model := buildModel(t, testConfig(srv.URL, `{}`))
	_, err := model.Decide(context.Background(), validRequest())
	require.ErrorIs(t, err, lilyports.ErrInvalidDecisionResponse)
	require.Contains(t, err.Error(), "exceeds")
}

func TestDecisionModelContextTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer srv.Close()
	defer close(release)

	model := buildModel(t, testConfig(srv.URL, `{}`))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := model.Decide(ctx, validRequest())
	require.ErrorIs(t, err, lilyports.ErrProviderUnavailable)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestDecisionModelNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	endpoint := srv.URL
	srv.Close()

	model := buildModel(t, testConfig(endpoint, `{}`))
	_, err := model.Decide(context.Background(), validRequest())
	require.ErrorIs(t, err, lilyports.ErrProviderUnavailable)
	require.NotContains(t, err.Error(), testSecret)
}

func TestDecisionModelContextAlreadyCanceled(t *testing.T) {
	model := buildModel(t, testConfig("http://127.0.0.1:8088", `{}`))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := model.Decide(ctx, validRequest())
	require.ErrorIs(t, err, lilyports.ErrProviderUnavailable)
	require.ErrorIs(t, err, context.Canceled)
}

func TestDecisionModelRequestValidation(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		_, _ = w.Write([]byte(`{"answers":{"k":{"type":"choice","choice":"a","confidence":0.9}}}`))
	}))
	defer srv.Close()
	model := buildModel(t, testConfig(srv.URL, `{}`))

	valid := func() lilyports.DecisionRequest {
		return lilyports.DecisionRequest{
			State: json.RawMessage(`{"ok":true}`),
			Question: lilyports.DecisionQuestion{
				Key:     "k",
				Prompt:  "Pick.",
				Options: []string{"a", "b"},
			},
		}
	}
	tests := []struct {
		name string
		req  lilyports.DecisionRequest
	}{
		{
			name: "empty key",
			req: func() lilyports.DecisionRequest {
				r := valid()
				r.Question.Key = " "
				return r
			}(),
		},
		{
			name: "empty prompt",
			req: func() lilyports.DecisionRequest {
				r := valid()
				r.Question.Prompt = ""
				return r
			}(),
		},
		{
			name: "too few options",
			req: func() lilyports.DecisionRequest {
				r := valid()
				r.Question.Options = []string{"a"}
				return r
			}(),
		},
		{
			name: "duplicate options",
			req: func() lilyports.DecisionRequest {
				r := valid()
				r.Question.Options = []string{"a", "a"}
				return r
			}(),
		},
		{
			name: "empty option",
			req: func() lilyports.DecisionRequest {
				r := valid()
				r.Question.Options = []string{"a", " "}
				return r
			}(),
		},
		{
			name: "state array",
			req: func() lilyports.DecisionRequest {
				r := valid()
				r.State = json.RawMessage(`[]`)
				return r
			}(),
		},
		{
			name: "state null",
			req: func() lilyports.DecisionRequest {
				r := valid()
				r.State = json.RawMessage(`null`)
				return r
			}(),
		},
		{
			name: "state invalid json",
			req: func() lilyports.DecisionRequest {
				r := valid()
				r.State = json.RawMessage(`{`)
				return r
			}(),
		},
		{
			name: "state empty",
			req: func() lilyports.DecisionRequest {
				r := valid()
				r.State = nil
				return r
			}(),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			called = false
			_, err := model.Decide(context.Background(), tc.req)
			require.ErrorIs(t, err, lilyports.ErrInvalidRequest)
			require.False(t, called, "invalid request must not reach the provider")
		})
	}
}

func TestDecisionModelAcceptsSilenceChoice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(
			`{"answers":{"interruption_decision":{"type":"choice","choice":"silence","confidence":0.9}}}`,
		))
	}))
	defer srv.Close()

	model := buildModel(t, testConfig(srv.URL, `{}`))
	result, err := model.Decide(context.Background(), validRequest())
	require.NoError(t, err)
	require.Equal(t, "silence", result.Choice)
	require.Equal(t, "silence", result.Answer.Choice)
}

func TestDecisionModelCloseIdempotent(t *testing.T) {
	model := buildModel(t, testConfig("http://127.0.0.1:8088", `{}`))
	require.NoError(t, model.Close())
	require.NoError(t, model.Close())
}

func TestNewDecisionModelInvalidProfile(t *testing.T) {
	cfg := testConfig("", `{}`)
	_, err := decisions.NewDecisionModel(context.Background(), cfg)
	require.ErrorIs(t, err, engines.ErrInvalidProfileParams)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = decisions.NewDecisionModel(ctx, testConfig("http://127.0.0.1:8088", `{}`))
	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, engines.ErrInvalidProfileParams)
}
