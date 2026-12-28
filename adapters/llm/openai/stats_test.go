package openai_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/llm/openai"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

func TestStreamRequestIncludesUsageOption(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		assert.NoError(t, json.Unmarshal(data, &gotBody))
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)
	require.Equal(t, "test-model", model.ModelName())
	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)
	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)

	options, ok := gotBody["stream_options"].(map[string]any)
	require.True(t, ok, "stream_options missing: %v", gotBody["stream_options"])
	require.Equal(t, true, options["include_usage"])
}

func TestStreamUsageChunkAfterFinish(t *testing.T) {
	server := httptest.NewServer(sseHandler(t, []string{
		"data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n",
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":4,\"total_tokens\":99,\"prompt_tokens_details\":{\"cached_tokens\":3},\"completion_tokens_details\":{\"reasoning_tokens\":2}}}\n\n",
		"data: [DONE]\n\n",
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)
	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })

	first, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, "ok", first.TextDelta)
	require.Equal(t, ports.FinishStop, first.FinishReason)
	require.Nil(t, first.Usage)

	second, err := stream.Recv()
	require.NoError(t, err)
	require.Empty(t, second.TextDelta)
	require.NotNil(t, second.Usage)
	require.Equal(t, ports.TokenUsage{
		PromptTokens:       10,
		CompletionTokens:   4,
		TotalTokens:        14, // provider total 99 ignored
		CachedPromptTokens: 3,
		ReasoningTokens:    2,
	}, *second.Usage)

	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
}

func TestStreamOptionFallbackOncePerInstance(t *testing.T) {
	var (
		mu       sync.Mutex
		bodies   []map[string]any
		requests int
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		assert.NoError(t, json.Unmarshal(data, &body))
		mu.Lock()
		requests++
		bodies = append(bodies, body)
		mu.Unlock()
		if _, hasOptions := body["stream_options"]; hasOptions {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"unknown parameter: stream_options"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":2,\"completion_tokens\":1,\"total_tokens\":3}}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)

	// First Stream: rejected with stream_options, retried without it.
	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)
	chunk, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, "ok", chunk.TextDelta)
	usageChunk, err := stream.Recv()
	require.NoError(t, err)
	require.NotNil(t, usageChunk.Usage)
	require.Equal(t, 3, usageChunk.Usage.TotalTokens)
	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
	require.NoError(t, stream.Close())

	mu.Lock()
	require.Equal(t, 2, requests)
	require.Contains(t, bodies[0], "stream_options")
	require.NotContains(t, bodies[1], "stream_options")
	mu.Unlock()

	// Second Stream on the same instance skips the rejected option up front.
	stream, err = model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)
	_, err = stream.Recv()
	require.NoError(t, err)
	_, _ = stream.Recv()
	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
	mu.Lock()
	require.Equal(t, 3, requests)
	require.NotContains(t, bodies[2], "stream_options")
	mu.Unlock()
}

func TestStreamBadRequestUnrelatedIsNotRetried(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid model name"}}`)
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)
	_, err = model.Stream(context.Background(), sampleRequest())
	require.ErrorIs(t, err, ports.ErrInvalidRequest)
	require.Equal(t, 1, requests)
}

func TestStreamUsageShapeParsing(t *testing.T) {
	tests := []struct {
		name   string
		usage  string
		wanted ports.TokenUsage
	}{
		{
			name:  "openai cached and reasoning details",
			usage: `{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120,"prompt_tokens_details":{"cached_tokens":40},"completion_tokens_details":{"reasoning_tokens":5}}`,
			wanted: ports.TokenUsage{
				PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120,
				CachedPromptTokens: 40, ReasoningTokens: 5,
			},
		},
		{
			name:  "anthropic style input and cache fields",
			usage: `{"input_tokens":10,"output_tokens":7,"cache_read_input_tokens":20,"cache_creation_input_tokens":5,"total_tokens":999}`,
			wanted: ports.TokenUsage{
				PromptTokens: 35, CompletionTokens: 7, TotalTokens: 42,
				CachedPromptTokens: 20, CacheWriteTokens: 5,
			},
		},
		{
			name:  "deepseek cache hit tokens",
			usage: `{"prompt_tokens":50,"completion_tokens":10,"total_tokens":60,"prompt_cache_hit_tokens":30,"prompt_cache_miss_tokens":20}`,
			wanted: ports.TokenUsage{
				PromptTokens: 50, CompletionTokens: 10, TotalTokens: 60, CachedPromptTokens: 30,
			},
		},
		{
			name:  "deepseek hit and miss without prompt tokens",
			usage: `{"prompt_cache_hit_tokens":12,"prompt_cache_miss_tokens":8,"completion_tokens":3}`,
			wanted: ports.TokenUsage{
				PromptTokens: 20, CompletionTokens: 3, TotalTokens: 23, CachedPromptTokens: 12,
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			events := []string{
				"data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}],\"usage\":" + tc.usage + "}\n\n",
				"data: [DONE]\n\n",
			}
			server := httptest.NewServer(sseHandler(t, events))
			t.Cleanup(server.Close)
			model, err := openai.New(testConfig(server.URL))
			require.NoError(t, err)
			stream, err := model.Stream(context.Background(), sampleRequest())
			require.NoError(t, err)
			t.Cleanup(func() { _ = stream.Close() })
			chunk, err := stream.Recv()
			require.NoError(t, err)
			require.NotNil(t, chunk.Usage)
			require.Equal(t, tc.wanted, *chunk.Usage)
		})
	}
}

func TestStreamOptionsRejectionDetection(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		status int
		want   error
	}{
		{name: "unsupported phrase", body: `{"error":{"message":"stream_options is not supported"}}`, status: http.StatusBadRequest, want: ports.ErrInvalidRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var requests int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if requests == 1 {
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, tc.body)
					return
				}
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"still rejected"}}`)
			}))
			t.Cleanup(server.Close)
			model, err := openai.New(testConfig(server.URL))
			require.NoError(t, err)
			_, err = model.Stream(context.Background(), sampleRequest())
			require.ErrorIs(t, err, tc.want)
			require.Equal(t, 2, requests)
		})
	}
}

func TestStreamEmptyUsageIsUnknown(t *testing.T) {
	tests := []struct {
		name  string
		usage string
	}{
		{name: "empty object", usage: `{}`},
		{
			name:  "all fields null",
			usage: `{"prompt_tokens":null,"completion_tokens":null,"total_tokens":null,"input_tokens":null,"output_tokens":null,"prompt_tokens_details":{"cached_tokens":null},"completion_tokens_details":{"reasoning_tokens":null},"cache_read_input_tokens":null,"cache_creation_input_tokens":null,"prompt_cache_hit_tokens":null,"prompt_cache_miss_tokens":null}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(sseHandler(t, []string{
				"data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n",
				"data: {\"choices\":[],\"usage\":" + tc.usage + "}\n\n",
				"data: [DONE]\n\n",
			}))
			t.Cleanup(server.Close)
			model, err := openai.New(testConfig(server.URL))
			require.NoError(t, err)
			stream, err := model.Stream(context.Background(), sampleRequest())
			require.NoError(t, err)
			t.Cleanup(func() { _ = stream.Close() })

			first, err := stream.Recv()
			require.NoError(t, err)
			require.Nil(t, first.Usage)
			second, err := stream.Recv()
			require.NoError(t, err)
			require.Nil(t, second.Usage)
			_, err = stream.Recv()
			require.ErrorIs(t, err, io.EOF)
		})
	}
}
