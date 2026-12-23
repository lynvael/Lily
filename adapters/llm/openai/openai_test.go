package openai_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/llm/openai"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
)

func testConfig(serverURL string) openai.Config {
	return openai.Config{
		Endpoint: serverURL,
		Model:    "test-model",
		Secret:   "test-secret",
	}
}

func sampleRequest() ports.ChatRequest {
	seed := int64(7)
	return ports.ChatRequest{
		SystemPrompt: "You are Lily.",
		Messages: []ports.ChatMessage{
			{Role: domain.RoleUser, Content: "hello"},
		},
		Params: domain.GenerationParams{
			Temperature: 0.7,
			TopP:        0.9,
			MaxTokens:   512,
			Stop:        []string{"END"},
			Seed:        &seed,
		},
	}
}

func sseHandler(t *testing.T, events []string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		for _, ev := range events {
			_, _ = io.WriteString(w, ev)
		}
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
}

func TestStreamSSE(t *testing.T) {
	tests := []struct {
		name    string
		events  []string
		want    []ports.ChatChunk
		wantEOF bool
	}{
		{
			name: "deltas then finish",
			events: []string{
				"data: {\"choices\":[{\"delta\":{\"content\":\"He\"}}]}\n\n",
				"data: {\"choices\":[{\"delta\":{\"content\":\"llo\"}}]}\n\n",
				"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n",
				"data: [DONE]\n\n",
			},
			want: []ports.ChatChunk{
				{TextDelta: "He"},
				{TextDelta: "llo"},
				{FinishReason: ports.FinishStop},
			},
		},
		{
			name: "usage reported",
			events: []string{
				"data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":1,\"total_tokens\":4}}\n\n",
			},
			want: []ports.ChatChunk{
				{TextDelta: "ok", FinishReason: ports.FinishStop, Usage: &ports.TokenUsage{PromptTokens: 3, CompletionTokens: 1, TotalTokens: 4}},
			},
		},
		{
			name: "done without finish reason",
			events: []string{
				"data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n",
				"data: [DONE]\n\n",
			},
			want: []ports.ChatChunk{{TextDelta: "partial"}},
		},
		{
			name: "comments and empty data ignored",
			events: []string{
				": keep-alive\n\n",
				"data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n",
				"data: [DONE]\n\n",
			},
			want: []ports.ChatChunk{{TextDelta: "x"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(sseHandler(t, tc.events))
			t.Cleanup(server.Close)

			model, err := openai.New(testConfig(server.URL))
			require.NoError(t, err)
			t.Cleanup(func() { _ = model.Close() })

			stream, err := model.Stream(context.Background(), sampleRequest())
			require.NoError(t, err)

			var got []ports.ChatChunk
			for {
				chunk, err := stream.Recv()
				if errors.Is(err, io.EOF) {
					break
				}
				require.NoError(t, err)
				got = append(got, chunk)
			}
			require.Equal(t, tc.want, got)
			require.NoError(t, stream.Close())
		})
	}
}

func TestStreamChunkSplitMidLine(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher := w.(http.Flusher)
		// Split one SSE event across several writes, mid-line and mid-event.
		_, _ = io.WriteString(w, "data: {\"choi")
		flusher.Flush()
		time.Sleep(10 * time.Millisecond)
		_, _ = io.WriteString(w, "ces\":[{\"delta\":{\"content\":\"split\"}}")
		flusher.Flush()
		time.Sleep(10 * time.Millisecond)
		_, _ = io.WriteString(w, "]}\n\ndata: [DONE]\n\n")
		flusher.Flush()
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)

	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)

	chunk, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, "split", chunk.TextDelta)

	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
	require.NoError(t, stream.Close())
}

func TestStreamRequestBody(t *testing.T) {
	var gotBody map[string]any
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(openai.Config{
		Endpoint: server.URL + "/v1",
		Model:    "test-model",
		Secret:   "test-secret",
	})
	require.NoError(t, err)

	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)
	_, _ = stream.Recv()
	require.NoError(t, stream.Close())

	require.Equal(t, "Bearer test-secret", gotAuth)
	require.Equal(t, "test-model", gotBody["model"])
	require.Equal(t, true, gotBody["stream"])
	require.Equal(t, 0.7, gotBody["temperature"])
	require.Equal(t, 0.9, gotBody["top_p"])
	require.Equal(t, float64(512), gotBody["max_tokens"])
	require.Equal(t, []any{"END"}, gotBody["stop"])
	require.Equal(t, float64(7), gotBody["seed"])
	require.NotContains(t, gotBody, "top_k")

	messages, ok := gotBody["messages"].([]any)
	require.True(t, ok)
	require.Len(t, messages, 2)
	first := messages[0].(map[string]any)
	require.Equal(t, "system", first["role"])
	require.Equal(t, "You are Lily.", first["content"])
	second := messages[1].(map[string]any)
	require.Equal(t, "user", second["role"])
	require.Equal(t, "hello", second["content"])
}

func TestStreamRequestBodyTopKAndNoSecret(t *testing.T) {
	var gotBody map[string]any
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(openai.Config{Endpoint: server.URL, Model: "m"})
	require.NoError(t, err)

	req := sampleRequest()
	req.Params.TopK = 40
	stream, err := model.Stream(context.Background(), req)
	require.NoError(t, err)
	_, _ = stream.Recv()
	require.NoError(t, stream.Close())

	require.Empty(t, gotAuth)
	require.Equal(t, float64(40), gotBody["top_k"])
}

func TestStreamStatusErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr error
	}{
		{name: "unauthorized", status: 401, body: `{"error":{"message":"bad key"}}`, wantErr: ports.ErrProviderUnauthorized},
		{name: "forbidden", status: 403, body: `{}`, wantErr: ports.ErrProviderUnauthorized},
		{name: "rate limited", status: 429, body: `{}`, wantErr: ports.ErrRateLimited},
		{name: "context length", status: 400, body: `{"error":{"message":"This model's maximum context length is 4096"}}`, wantErr: ports.ErrContextLengthExceeded},
		{name: "bad request", status: 400, body: `{"error":{"message":"invalid model"}}`, wantErr: ports.ErrInvalidRequest},
		{name: "server error", status: 500, body: `{}`, wantErr: ports.ErrProviderUnavailable},
		{name: "bad gateway", status: 502, body: `{}`, wantErr: ports.ErrProviderUnavailable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(server.Close)

			model, err := openai.New(testConfig(server.URL))
			require.NoError(t, err)

			_, err = model.Stream(context.Background(), sampleRequest())
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}

func TestStreamNetworkError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	url := server.URL
	server.Close()

	model, err := openai.New(openai.Config{Endpoint: url, Model: "m"})
	require.NoError(t, err)

	_, err = model.Stream(context.Background(), sampleRequest())
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
}

func TestStreamCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"start\"}}]}\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	stream, err := model.Stream(ctx, sampleRequest())
	require.NoError(t, err)

	chunk, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, "start", chunk.TextDelta)

	cancel()
	_, err = stream.Recv()
	require.Error(t, err)
	require.NotErrorIs(t, err, io.EOF)
	require.NoError(t, stream.Close())
}

func TestCloseIdempotent(t *testing.T) {
	server := httptest.NewServer(sseHandler(t, []string{"data: [DONE]\n\n"}))
	t.Cleanup(server.Close)

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)
	require.NoError(t, model.Close())
	require.NoError(t, model.Close())
}

func TestNewValidation(t *testing.T) {
	tests := []struct {
		name  string
		cfg   openai.Config
		isErr bool
	}{
		{name: "valid", cfg: openai.Config{Endpoint: "http://x", Model: "m"}, isErr: false},
		{name: "empty endpoint", cfg: openai.Config{Model: "m"}, isErr: true},
		{name: "empty model", cfg: openai.Config{Endpoint: "http://x"}, isErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := openai.New(tc.cfg)
			if tc.isErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestDescriptor(t *testing.T) {
	desc := openai.LLMDescriptor()
	require.Equal(t, engines.EngineID("openai"), desc.EngineID)
	require.Equal(t, engines.EngineLLM, desc.Type)
	require.True(t, desc.Capabilities.Streaming)
}

func TestNewChatModelFactory(t *testing.T) {
	server := httptest.NewServer(sseHandler(t, []string{"data: [DONE]\n\n"}))
	t.Cleanup(server.Close)

	model, err := openai.NewChatModel(context.Background(), engines.BuildConfig{
		Profile: engines.Profile{
			ID:       "openai-main",
			Engine:   engines.EngineID("openai"),
			Type:     engines.EngineLLM,
			Endpoint: server.URL,
			Model:    "factory-model",
		},
		Secret: "factory-secret",
	})
	require.NoError(t, err)
	require.NotNil(t, model)
	require.NoError(t, model.Close())
}

func TestStreamInvalidParams(t *testing.T) {
	server := httptest.NewServer(sseHandler(t, nil))
	t.Cleanup(server.Close)

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)

	req := sampleRequest()
	req.Params.Temperature = 9
	_, err = model.Stream(context.Background(), req)
	require.ErrorIs(t, err, domain.ErrInvalidGenerationParams)
}
