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
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/decision/decisions"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/httpx"
	"github.com/lynvael/Lily/internal/voice/ports"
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

func buildModel(t *testing.T, cfg engines.BuildConfig) ports.DecisionModel {
	t.Helper()
	model, err := decisions.NewDecisionModel(context.Background(), cfg)
	require.NoError(t, err)
	return model
}

func validRequest() ports.DecisionRequest {
	return ports.DecisionRequest{
		State: json.RawMessage(`{"userPhrase":"hello"}`),
		Question: ports.DecisionQuestion{
			Key:     "interruption_decision",
			Prompt:  "Pick one.",
			Options: []string{"yield", "continue", "retort"},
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
			reporter, ok := model.(ports.ContextWindowReporter)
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
		require.Equal(t, "application/json", r.Header.Get("Content-Type"))
		require.Equal(t, "application/json", r.Header.Get("Accept"))
		var err error
		raw, err = io.ReadAll(r.Body)
		require.NoError(t, err)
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
	require.Equal(t, &ports.DecisionTokenUsage{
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
					"criteria": {"yield": null, "continue": null, "retort": null}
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
	require.ErrorIs(t, err, ports.ErrDecisionRefused)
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
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"error":"bad key"}`, wantErr: ports.ErrProviderUnauthorized},
		{name: "forbidden", status: http.StatusForbidden, body: `{"error":"forbidden"}`, wantErr: ports.ErrProviderUnauthorized},
		{name: "rate limited", status: http.StatusTooManyRequests, body: `slow down`, wantErr: ports.ErrRateLimited},
		{name: "server error", status: http.StatusInternalServerError, body: `oops`, wantErr: ports.ErrProviderUnavailable},
		{name: "bad request", status: http.StatusBadRequest, body: `{"error":"bad state"}`, wantErr: ports.ErrInvalidRequest},
		{name: "not found", status: http.StatusNotFound, body: `missing`, wantErr: ports.ErrInvalidRequest},
		{name: "payload too large", status: http.StatusRequestEntityTooLarge, body: `too big`, wantErr: ports.ErrInvalidRequest},
		{name: "unsupported media", status: http.StatusUnsupportedMediaType, body: `bad media`, wantErr: ports.ErrInvalidRequest},
		{name: "unprocessable", status: http.StatusUnprocessableEntity, body: `invalid`, wantErr: ports.ErrInvalidRequest},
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
			if tc.wantErr == ports.ErrInvalidRequest {
				require.Contains(t, err.Error(), "decisions: status")
			}
		})
	}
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
	require.ErrorIs(t, err, ports.ErrInvalidRequest)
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
	require.ErrorIs(t, err, ports.ErrInvalidRequest)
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
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "malformed json",
			body:    `{"answers":`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "legacy answers array",
			body:    `{"answers":[{"key":"interruption_decision","choice":"yield","confidence":0.9}]}`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "missing answers",
			body:    `{"answers":{}}`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "null answers",
			body:    `{"answers":null}`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "answer for another key",
			body:    `{"answers":{"other":{"type":"choice","choice":"yield","confidence":0.9}}}`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "choice not in options",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"dance","confidence":0.9}}}`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "missing confidence",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"yield"}}}`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "confidence not a number",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":"high"}}}`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "confidence above one",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":1.2}}}`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "confidence below zero",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":-0.1}}}`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "probabilities not numbers",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.9,"probabilities":{"yield":"high"}}}}`,
			wantErr: ports.ErrInvalidDecisionResponse,
		},
		{
			name:    "probabilities out of range",
			body:    `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.9,"probabilities":{"yield":1.5}}}}`,
			wantErr: ports.ErrInvalidDecisionResponse,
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
		name       string
		params     string
		answer     string
		wantErr    error
		wantChoice string
	}{
		{
			name:       "default threshold passes at half",
			params:     `{}`,
			answer:     `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.5}}}`,
			wantChoice: "yield",
		},
		{
			name:    "default threshold rejects below half",
			params:  `{}`,
			answer:  `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0.49}}}`,
			wantErr: ports.ErrDecisionLowConfidence,
		},
		{
			name:       "custom threshold passes at boundary",
			params:     `{"confidence_threshold":0.7}`,
			answer:     `{"answers":{"interruption_decision":{"type":"choice","choice":"continue","confidence":0.7}}}`,
			wantChoice: "continue",
		},
		{
			name:    "custom threshold rejects below",
			params:  `{"confidence_threshold":0.7}`,
			answer:  `{"answers":{"interruption_decision":{"type":"choice","choice":"continue","confidence":0.69}}}`,
			wantErr: ports.ErrDecisionLowConfidence,
		},
		{
			name:       "zero threshold accepts zero confidence",
			params:     `{"confidence_threshold":0}`,
			answer:     `{"answers":{"interruption_decision":{"type":"choice","choice":"yield","confidence":0}}}`,
			wantChoice: "yield",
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
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantChoice, result.Choice)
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
	require.ErrorIs(t, err, ports.ErrInvalidDecisionResponse)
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
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestDecisionModelNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	endpoint := srv.URL
	srv.Close()

	model := buildModel(t, testConfig(endpoint, `{}`))
	_, err := model.Decide(context.Background(), validRequest())
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.NotContains(t, err.Error(), testSecret)
}

func TestDecisionModelContextAlreadyCanceled(t *testing.T) {
	model := buildModel(t, testConfig("http://127.0.0.1:8088", `{}`))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := model.Decide(ctx, validRequest())
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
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

	valid := func() ports.DecisionRequest {
		return ports.DecisionRequest{
			State: json.RawMessage(`{"ok":true}`),
			Question: ports.DecisionQuestion{
				Key:     "k",
				Prompt:  "Pick.",
				Options: []string{"a", "b"},
			},
		}
	}
	tests := []struct {
		name string
		req  ports.DecisionRequest
	}{
		{
			name: "empty key",
			req: func() ports.DecisionRequest {
				r := valid()
				r.Question.Key = " "
				return r
			}(),
		},
		{
			name: "empty prompt",
			req: func() ports.DecisionRequest {
				r := valid()
				r.Question.Prompt = ""
				return r
			}(),
		},
		{
			name: "too few options",
			req: func() ports.DecisionRequest {
				r := valid()
				r.Question.Options = []string{"a"}
				return r
			}(),
		},
		{
			name: "duplicate options",
			req: func() ports.DecisionRequest {
				r := valid()
				r.Question.Options = []string{"a", "a"}
				return r
			}(),
		},
		{
			name: "empty option",
			req: func() ports.DecisionRequest {
				r := valid()
				r.Question.Options = []string{"a", " "}
				return r
			}(),
		},
		{
			name: "state array",
			req: func() ports.DecisionRequest {
				r := valid()
				r.State = json.RawMessage(`[]`)
				return r
			}(),
		},
		{
			name: "state null",
			req: func() ports.DecisionRequest {
				r := valid()
				r.State = json.RawMessage(`null`)
				return r
			}(),
		},
		{
			name: "state invalid json",
			req: func() ports.DecisionRequest {
				r := valid()
				r.State = json.RawMessage(`{`)
				return r
			}(),
		},
		{
			name: "state empty",
			req: func() ports.DecisionRequest {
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
			require.ErrorIs(t, err, ports.ErrInvalidRequest)
			require.False(t, called, "invalid request must not reach the provider")
		})
	}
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
	require.False(t, errors.Is(err, engines.ErrInvalidProfileParams))
}
