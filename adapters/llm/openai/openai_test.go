package openai_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/llm/openai"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/httpx"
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
			name: "reasoning_content delta",
			events: []string{
				"data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"think\"}}]}\n\n",
				"data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\n",
				"data: [DONE]\n\n",
			},
			want: []ports.ChatChunk{
				{ReasoningDelta: "think"},
				{TextDelta: "answer"},
			},
		},
		{
			name: "reasoning alias delta",
			events: []string{
				"data: {\"choices\":[{\"delta\":{\"reasoning\":\"plan\"}}]}\n\n",
				"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n",
			},
			want: []ports.ChatChunk{
				{ReasoningDelta: "plan"},
				{FinishReason: ports.FinishStop},
			},
		},
		{
			name: "both reasoning fields prefer reasoning_content",
			events: []string{
				"data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"primary\",\"reasoning\":\"alias\"}}]}\n\n",
				"data: [DONE]\n\n",
			},
			want: []ports.ChatChunk{{ReasoningDelta: "primary"}},
		},
		{
			name: "no reasoning fields leave reasoning empty",
			events: []string{
				"data: {\"choices\":[{\"delta\":{\"content\":\"plain\"}}]}\n\n",
				"data: [DONE]\n\n",
			},
			want: []ports.ChatChunk{{TextDelta: "plain"}},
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

func TestStreamSSEToolCalls(t *testing.T) {
	tests := []struct {
		name   string
		events []string
		want   []ports.ChatChunk
	}{
		{
			name: "fragments with empty arguments fragment and finish reason",
			events: []string{
				"data: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"create_conversation\",\"arguments\":\"\"}}]}}]}\n\n",
				"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"{\\\"title\\\":\"}}]}}]}\n\n",
				"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"\\\"New chat\\\"}\"}}]}}]}\n\n",
				"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n",
				"data: [DONE]\n\n",
			},
			want: []ports.ChatChunk{
				{ToolCalls: []ports.ToolCallDelta{{Index: 0, ID: "call_1", Name: "create_conversation", ArgumentsDelta: ""}}},
				{ToolCalls: []ports.ToolCallDelta{{Index: 0, ArgumentsDelta: `{"title":`}}},
				{ToolCalls: []ports.ToolCallDelta{{Index: 0, ArgumentsDelta: `"New chat"}`}}},
				{FinishReason: ports.FinishToolCalls},
			},
		},
		{
			name: "multiple calls interleaved by index",
			events: []string{
				"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_a\",\"function\":{\"name\":\"first\",\"arguments\":\"\"}},{\"index\":1,\"id\":\"call_b\",\"function\":{\"name\":\"second\",\"arguments\":\"\"}}]}}]}\n\n",
				"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":1,\"function\":{\"arguments\":\"{\\\"b\\\":2}\"}}]}}]}\n\n",
				"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"{\\\"a\\\":1}\"}}]}}]}\n\n",
				"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n",
			},
			want: []ports.ChatChunk{
				{ToolCalls: []ports.ToolCallDelta{
					{Index: 0, ID: "call_a", Name: "first"},
					{Index: 1, ID: "call_b", Name: "second"},
				}},
				{ToolCalls: []ports.ToolCallDelta{{Index: 1, ArgumentsDelta: `{"b":2}`}}},
				{ToolCalls: []ports.ToolCallDelta{{Index: 0, ArgumentsDelta: `{"a":1}`}}},
				{FinishReason: ports.FinishToolCalls},
			},
		},
		{
			name: "mixed text and tool calls",
			events: []string{
				"data: {\"choices\":[{\"delta\":{\"content\":\"Calling \",\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"function\":{\"name\":\"create_conversation\",\"arguments\":\"{}\"}}]}}]}\n\n",
				"data: {\"choices\":[{\"delta\":{\"content\":\"now\"},\"finish_reason\":\"tool_calls\"}]}\n\n",
			},
			want: []ports.ChatChunk{
				{
					TextDelta: "Calling ",
					ToolCalls: []ports.ToolCallDelta{
						{Index: 0, ID: "call_1", Name: "create_conversation", ArgumentsDelta: "{}"},
					},
				},
				{TextDelta: "now", FinishReason: ports.FinishToolCalls},
			},
		},
		{
			name: "empty tool_calls array and empty fragment",
			events: []string{
				"data: {\"choices\":[{\"delta\":{\"tool_calls\":[]}}]}\n\n",
				"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"\"}}]}}]}\n\n",
			},
			want: []ports.ChatChunk{
				{},
				{ToolCalls: []ports.ToolCallDelta{{Index: 0}}},
			},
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

func TestStreamToolCallsSplitMidLine(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",")
		flusher.Flush()
		time.Sleep(10 * time.Millisecond)
		_, _ = io.WriteString(w, "\"function\":{\"name\":\"create_conversation\",\"arguments\":\"{\\\"title\\\":\\\"Split\\\"}\"}}]}}]}")
		flusher.Flush()
		time.Sleep(10 * time.Millisecond)
		_, _ = io.WriteString(w, "\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n")
		flusher.Flush()
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)

	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)

	chunk, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, []ports.ToolCallDelta{{
		Index:          0,
		ID:             "call_1",
		Name:           "create_conversation",
		ArgumentsDelta: `{"title":"Split"}`,
	}}, chunk.ToolCalls)

	chunk, err = stream.Recv()
	require.NoError(t, err)
	require.Equal(t, ports.FinishToolCalls, chunk.FinishReason)

	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
	require.NoError(t, stream.Close())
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
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/v1/chat/completions", r.URL.Path)
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		assert.NoError(t, json.Unmarshal(data, &gotBody))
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
	require.NotContains(t, gotBody, "tools")
	require.NotContains(t, gotBody, "tool_choice")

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

func TestStreamRequestBodyTools(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		assert.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)

	req := sampleRequest()
	req.Tools = []ports.ToolDefinition{
		{
			Name:        "create_conversation",
			Description: "Create a conversation",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"title":{"type":"string","maxLength":200}},"required":["title"]}`),
		},
		{Name: "no_params"},
	}
	stream, err := model.Stream(context.Background(), req)
	require.NoError(t, err)
	_, _ = stream.Recv()
	require.NoError(t, stream.Close())

	require.Equal(t, "auto", gotBody["tool_choice"])
	tools, ok := gotBody["tools"].([]any)
	require.True(t, ok)
	require.Len(t, tools, 2)

	first := tools[0].(map[string]any)
	require.Equal(t, "function", first["type"])
	fn := first["function"].(map[string]any)
	require.Equal(t, "create_conversation", fn["name"])
	require.Equal(t, "Create a conversation", fn["description"])
	require.Equal(t, map[string]any{
		"type": "object",
		"properties": map[string]any{
			"title": map[string]any{"type": "string", "maxLength": float64(200)},
		},
		"required": []any{"title"},
	}, fn["parameters"])

	second := tools[1].(map[string]any)
	fn2 := second["function"].(map[string]any)
	require.Equal(t, "no_params", fn2["name"])
	require.NotContains(t, fn2, "description")
	require.Equal(t, map[string]any{"type": "object", "properties": map[string]any{}}, fn2["parameters"])
}

func TestStreamRequestBodyToolMessages(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		assert.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)

	req := sampleRequest()
	req.Messages = []ports.ChatMessage{
		{Role: domain.RoleUser, Content: "start a new topic"},
		{
			Role: domain.RoleAssistant,
			ToolCalls: []ports.ToolCall{{
				ID:        "call_1",
				Name:      "create_conversation",
				Arguments: `{"title":"New topic"}`,
			}},
		},
		{
			Role:       domain.RoleTool,
			Content:    `{"conversationId":"conv_1","title":"New topic"}`,
			ToolCallID: "call_1",
			Name:       "create_conversation",
		},
		{Role: domain.RoleAssistant, Content: "Done."},
	}
	stream, err := model.Stream(context.Background(), req)
	require.NoError(t, err)
	_, _ = stream.Recv()
	require.NoError(t, stream.Close())

	messages := gotBody["messages"].([]any)
	require.Len(t, messages, 5)

	user := messages[1].(map[string]any)
	require.Equal(t, "user", user["role"])
	require.Equal(t, "start a new topic", user["content"])
	require.NotContains(t, user, "tool_calls")
	require.NotContains(t, user, "tool_call_id")
	require.NotContains(t, user, "name")

	assistant := messages[2].(map[string]any)
	require.Equal(t, "assistant", assistant["role"])
	require.Empty(t, assistant["content"])
	require.NotContains(t, assistant, "tool_call_id")
	require.NotContains(t, assistant, "name")
	require.Equal(t, []any{map[string]any{
		"id":   "call_1",
		"type": "function",
		"function": map[string]any{
			"name":      "create_conversation",
			"arguments": `{"title":"New topic"}`,
		},
	}}, assistant["tool_calls"])

	tool := messages[3].(map[string]any)
	require.Equal(t, "tool", tool["role"])
	require.Equal(t, "call_1", tool["tool_call_id"])
	require.NotContains(t, tool, "name")
	require.Equal(t, `{"conversationId":"conv_1","title":"New topic"}`, tool["content"])
	require.NotContains(t, tool, "tool_calls")

	reply := messages[4].(map[string]any)
	require.Equal(t, "assistant", reply["role"])
	require.Equal(t, "Done.", reply["content"])
	require.NotContains(t, reply, "tool_calls")
}

func TestStreamRequestBodyReasoningContent(t *testing.T) {
	tests := []struct {
		name          string
		messages      []ports.ChatMessage
		wantReason    *string
		wantToolCalls bool
	}{
		{
			name: "assistant reasoning included",
			messages: []ports.ChatMessage{
				{Role: domain.RoleUser, Content: "hi"},
				{Role: domain.RoleAssistant, Content: "hello", ReasoningContent: "chain"},
			},
			wantReason: ptrString("chain"),
		},
		{
			name: "assistant tool call message keeps reasoning",
			messages: []ports.ChatMessage{
				{Role: domain.RoleUser, Content: "hi"},
				{
					Role:             domain.RoleAssistant,
					ReasoningContent: "need tool",
					ToolCalls: []ports.ToolCall{{
						ID:        "call_1",
						Name:      "custom",
						Arguments: `{}`,
					}},
				},
				{Role: domain.RoleTool, Content: `{"ok":true}`, ToolCallID: "call_1"},
			},
			wantReason:    ptrString("need tool"),
			wantToolCalls: true,
		},
		{
			name: "empty reasoning omitted",
			messages: []ports.ChatMessage{
				{Role: domain.RoleUser, Content: "hi"},
				{Role: domain.RoleAssistant, Content: "hello"},
			},
			wantReason: nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotBody map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, _ := io.ReadAll(r.Body)
				assert.NoError(t, json.Unmarshal(data, &gotBody))
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
			}))
			t.Cleanup(server.Close)

			model, err := openai.New(testConfig(server.URL))
			require.NoError(t, err)
			req := sampleRequest()
			req.Messages = tc.messages
			stream, err := model.Stream(context.Background(), req)
			require.NoError(t, err)
			_, _ = stream.Recv()
			require.NoError(t, stream.Close())

			messages := gotBody["messages"].([]any)
			// messages[0] is the system prompt.
			assistant := messages[2].(map[string]any)
			if tc.wantReason == nil {
				for _, raw := range messages[1:] {
					require.NotContains(t, raw.(map[string]any), "reasoning_content")
				}
			} else {
				require.Equal(t, *tc.wantReason, assistant["reasoning_content"])
			}
			if tc.wantToolCalls {
				require.Contains(t, assistant, "tool_calls")
			} else {
				require.NotContains(t, assistant, "tool_calls")
			}
		})
	}
}

func ptrString(v string) *string { return &v }

func TestStreamRequestBodyTopKAndNoSecret(t *testing.T) {
	var gotBody map[string]any
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		assert.NoError(t, json.Unmarshal(data, &gotBody))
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
		{name: "tools not supported", status: 400, body: `{"error":{"message":"model does not support tools"}}`, wantErr: ports.ErrUnsupportedCapability},
		{name: "tools unknown field", status: 400, body: `{"error":{"message":"Unrecognized request argument supplied: tools"}}`, wantErr: ports.ErrUnsupportedCapability},
		{name: "invalid tool definition", status: 400, body: `{"error":{"message":"tools[0].function.name is invalid"}}`, wantErr: ports.ErrInvalidRequest},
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

func TestStreamStatusErrorRedactsSecretAndCapsSnippet(t *testing.T) {
	const secret = "sk-llm-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(
			w,
			"rejected auth="+r.Header.Get("Authorization")+" "+strings.Repeat("y", 5000),
		)
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(openai.Config{Endpoint: server.URL, Model: "m", Secret: secret})
	require.NoError(t, err)

	_, err = model.Stream(context.Background(), sampleRequest())
	require.ErrorIs(t, err, ports.ErrProviderUnauthorized)
	require.NotContains(t, err.Error(), secret)
	require.Contains(t, err.Error(), "[redacted]")
	require.LessOrEqual(t, strings.Count(err.Error(), "y"), httpx.MaxSnippetRunes)
}

func TestStreamErrorRedactsSecretAndCapsSnippet(t *testing.T) {
	const secret = "sk-llm-stream-secret"
	message := "provider echoed " + secret + " " + strings.Repeat("z", 5000)
	payload, err := json.Marshal(map[string]any{
		"error": map[string]any{
			"message": message,
			"type":    "invalid_request_error",
		},
	})
	require.NoError(t, err)

	server := httptest.NewServer(sseHandler(t, []string{"data: " + string(payload) + "\n\n"}))
	t.Cleanup(server.Close)

	model, err := openai.New(openai.Config{Endpoint: server.URL, Model: "m", Secret: secret})
	require.NoError(t, err)

	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })

	_, err = stream.Recv()
	require.ErrorIs(t, err, ports.ErrInvalidRequest)
	require.NotContains(t, err.Error(), secret)
	require.Contains(t, err.Error(), "[redacted]")
	require.LessOrEqual(t, strings.Count(err.Error(), "z"), httpx.MaxSnippetRunes)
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
		name    string
		cfg     openai.Config
		wantErr error
	}{
		{name: "valid", cfg: openai.Config{Endpoint: "http://x", Model: "m"}},
		{name: "empty endpoint", cfg: openai.Config{Model: "m"}, wantErr: ports.ErrInvalidRequest},
		{name: "blank endpoint", cfg: openai.Config{Endpoint: "  ", Model: "m"}, wantErr: ports.ErrInvalidRequest},
		{name: "empty model", cfg: openai.Config{Endpoint: "http://x"}, wantErr: ports.ErrInvalidRequest},
		{name: "blank model", cfg: openai.Config{Endpoint: "http://x", Model: "  "}, wantErr: ports.ErrInvalidRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model, err := openai.New(tc.cfg)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Nil(t, model)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, model)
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

func TestStreamSSELargeLine(t *testing.T) {
	content := strings.Repeat("a", 256<<10)
	payload, err := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"delta": map[string]any{"content": content}}},
	})
	require.NoError(t, err)

	server := httptest.NewServer(sseHandler(t, []string{
		"data: " + string(payload) + "\n\n",
		"data: [DONE]\n\n",
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)

	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)

	chunk, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, content, chunk.TextDelta)

	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
	require.NoError(t, stream.Close())
}

func TestStreamProviderErrorChunk(t *testing.T) {
	tests := []struct {
		name         string
		events       []string
		wantText     string
		wantErr      error
		wantContains string
	}{
		{
			name: "error mid-stream terminates stream",
			events: []string{
				"data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n",
				"data: {\"error\":{\"message\":\"upstream overloaded\",\"type\":\"server_error\",\"code\":\"server_error\"}}\n\n",
				"data: {\"choices\":[{\"delta\":{\"content\":\"never\"}}]}\n\n",
			},
			wantText:     "partial",
			wantErr:      ports.ErrProviderUnavailable,
			wantContains: "upstream overloaded",
		},
		{
			name: "error at end without done",
			events: []string{
				"data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n",
				"data: {\"error\":{\"message\":\"connection lost\"}}\n\n",
			},
			wantText:     "partial",
			wantErr:      ports.ErrProviderUnavailable,
			wantContains: "connection lost",
		},
		{
			name: "error before any content",
			events: []string{
				"data: {\"error\":{\"message\":\"model failed\"}}\n\n",
			},
			wantErr:      ports.ErrProviderUnavailable,
			wantContains: "model failed",
		},
		{
			name: "rate limit error maps to sentinel",
			events: []string{
				"data: {\"error\":{\"message\":\"slow down\",\"type\":\"rate_limit_error\",\"code\":\"rate_limit_exceeded\"}}\n\n",
			},
			wantErr:      ports.ErrRateLimited,
			wantContains: "slow down",
		},
		{
			name: "context length error maps to sentinel",
			events: []string{
				"data: {\"error\":{\"message\":\"too long\",\"type\":\"invalid_request_error\",\"code\":\"context_length_exceeded\"}}\n\n",
			},
			wantErr:      ports.ErrContextLengthExceeded,
			wantContains: "too long",
		},
		{
			name: "string error",
			events: []string{
				"data: {\"error\":\"plain failure\"}\n\n",
			},
			wantErr:      ports.ErrProviderUnavailable,
			wantContains: "plain failure",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(sseHandler(t, tc.events))
			t.Cleanup(server.Close)

			model, err := openai.New(testConfig(server.URL))
			require.NoError(t, err)

			stream, err := model.Stream(context.Background(), sampleRequest())
			require.NoError(t, err)
			t.Cleanup(func() { _ = stream.Close() })

			if tc.wantText != "" {
				chunk, err := stream.Recv()
				require.NoError(t, err)
				require.Equal(t, tc.wantText, chunk.TextDelta)
			}
			_, err = stream.Recv()
			require.ErrorIs(t, err, tc.wantErr)
			require.Contains(t, err.Error(), tc.wantContains)

			_, err = stream.Recv()
			require.ErrorIs(t, err, io.EOF)
		})
	}
}

func TestStreamErrorAfterDoneIgnored(t *testing.T) {
	server := httptest.NewServer(sseHandler(t, []string{
		"data: [DONE]\n\n",
		"data: {\"error\":{\"message\":\"too late\"}}\n\n",
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)

	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)

	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
	require.NoError(t, stream.Close())
}

func TestStreamConcurrentCloseAndRecv(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"chunk\"}}]}\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		close(started)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	model, err := openai.New(testConfig(server.URL))
	require.NoError(t, err)

	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)

	chunk, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, "chunk", chunk.TextDelta)
	<-started

	recvDone := make(chan error, 1)
	go func() {
		for {
			_, err := stream.Recv()
			if err != nil {
				recvDone <- err
				return
			}
		}
	}()

	closeErrs := make(chan error, 4)
	for range 4 {
		go func() { closeErrs <- stream.Close() }()
	}
	for range 4 {
		require.NoError(t, <-closeErrs)
	}

	select {
	case err := <-recvDone:
		require.Error(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Recv did not return after Close")
	}
	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
}

func TestStreamIdleTimeout(t *testing.T) {
	t.Parallel()

	serverCanceled := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"start\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			close(serverCanceled)
		case <-release:
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	model, err := openai.New(
		testConfig(server.URL),
		openai.WithStreamIdleTimeout(30*time.Millisecond),
	)
	require.NoError(t, err)

	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })

	chunk, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, "start", chunk.TextDelta)

	_, err = stream.Recv()
	require.ErrorIs(t, err, ports.ErrProviderUnavailable)
	require.ErrorIs(t, err, httpx.ErrIdleTimeout)
	require.Contains(t, err.Error(), "idle timeout")

	select {
	case <-serverCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("server request was not canceled on idle timeout")
	}
}

func TestStreamIdleTimeoutResetsOnChunks(t *testing.T) {
	t.Parallel()

	const (
		chunks      = 12
		interval    = 50 * time.Millisecond
		idleTimeout = 500 * time.Millisecond
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher := w.(http.Flusher)
		for range chunks {
			_, _ = io.WriteString(
				w,
				"data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n",
			)
			flusher.Flush()
			select {
			case <-time.After(interval):
			case <-r.Context().Done():
				return
			}
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	t.Cleanup(server.Close)

	model, err := openai.New(
		testConfig(server.URL),
		openai.WithStreamIdleTimeout(idleTimeout),
	)
	require.NoError(t, err)

	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })

	started := time.Now()
	var got strings.Builder
	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		got.WriteString(chunk.TextDelta)
	}
	require.Greater(t, time.Since(started), idleTimeout)
	require.Equal(t, strings.Repeat("x", chunks), got.String())
}

func TestWithTimeoutPreservesHTTPClient(t *testing.T) {
	headerSeen := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headerSeen <- r.Header.Get("X-Test-Transport")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	base := server.Client()
	base.Transport = &headerTransport{base: base.Transport}
	base.CheckRedirect = func(*http.Request, []*http.Request) error { return nil }

	model, err := openai.New(
		testConfig(server.URL),
		openai.WithHTTPClient(base),
		openai.WithTimeout(3*time.Second),
	)
	require.NoError(t, err)

	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)
	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
	require.NoError(t, stream.Close())

	require.Equal(t, "preserved", <-headerSeen)
	require.Zero(t, base.Timeout)
}

func TestWithTimeoutAndNilHTTPClient(t *testing.T) {
	server := httptest.NewServer(sseHandler(t, []string{"data: [DONE]\n\n"}))
	t.Cleanup(server.Close)

	model, err := openai.New(
		testConfig(server.URL),
		openai.WithHTTPClient(nil),
		openai.WithTimeout(3*time.Second),
	)
	require.NoError(t, err)

	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)
	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
	require.NoError(t, stream.Close())
}

func TestContextWindowTokens(t *testing.T) {
	tests := []struct {
		name    string
		params  json.RawMessage
		want    int
		wantErr bool
	}{
		{name: "nil params defaults to zero", want: 0},
		{name: "null params defaults to zero", params: json.RawMessage(`null`), want: 0},
		{name: "absent context window", params: json.RawMessage(`{}`), want: 0},
		{
			name:   "custom context window",
			params: json.RawMessage(`{"context_window":32768}`),
			want:   32768,
		},
		{
			name:   "unknown fields ignored",
			params: json.RawMessage(`{"context_window":8192,"other":{"x":1}}`),
			want:   8192,
		},
		{name: "malformed params rejected", params: json.RawMessage(`{`), wantErr: true},
		{name: "wrong type rejected", params: json.RawMessage(`{"context_window":"8192"}`), wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model, err := openai.NewChatModel(context.Background(), engines.BuildConfig{
				Profile: engines.Profile{
					ID:       "openai-main",
					Engine:   openai.EngineID,
					Type:     engines.EngineLLM,
					Endpoint: "http://example.test",
					Model:    "m",
					Params:   tc.params,
				},
			})
			if tc.wantErr {
				require.ErrorIs(t, err, ports.ErrInvalidRequest)
				require.Nil(t, model)
				return
			}
			require.NoError(t, err)
			reporter, ok := model.(ports.ContextWindowReporter)
			require.True(t, ok)
			require.Equal(t, tc.want, reporter.ContextWindowTokens())
			require.NoError(t, model.Close())
		})
	}
}

func TestContextWindowTokensFromConfig(t *testing.T) {
	model, err := openai.New(openai.Config{Endpoint: "http://example.test", Model: "m"})
	require.NoError(t, err)
	require.Zero(t, model.ContextWindowTokens())

	model, err = openai.New(openai.Config{
		Endpoint:      "http://example.test",
		Model:         "m",
		ContextWindow: 4096,
	})
	require.NoError(t, err)
	require.Equal(t, 4096, model.ContextWindowTokens())
}

func TestStreamRequestBodyOmitsContextWindow(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		assert.NoError(t, json.Unmarshal(data, &gotBody))
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	model, err := openai.NewChatModel(context.Background(), engines.BuildConfig{
		Profile: engines.Profile{
			ID:       "openai-main",
			Engine:   openai.EngineID,
			Type:     engines.EngineLLM,
			Endpoint: server.URL,
			Model:    "test-model",
			Params:   json.RawMessage(`{"context_window":4096}`),
		},
	})
	require.NoError(t, err)
	reporter, ok := model.(ports.ContextWindowReporter)
	require.True(t, ok)
	require.Equal(t, 4096, reporter.ContextWindowTokens())

	stream, err := model.Stream(context.Background(), sampleRequest())
	require.NoError(t, err)
	_, _ = stream.Recv()
	require.NoError(t, stream.Close())

	require.NotContains(t, gotBody, "context_window")
	require.NotContains(t, gotBody, "contextWindow")
	require.Equal(t, float64(512), gotBody["max_tokens"])
}

type headerTransport struct {
	base http.RoundTripper
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("X-Test-Transport", "preserved")
	return t.base.RoundTrip(clone)
}
