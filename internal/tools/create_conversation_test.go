package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/tools"
)

func TestCreateConversationToolDefinition(t *testing.T) {
	registry := tools.NewDefaultRegistry[string](nil)
	defs := registry.Definitions()
	require.Len(t, defs, 1)
	require.Equal(t, "create_conversation", defs[0].Name)
	require.NotEmpty(t, defs[0].Description)
	require.JSONEq(t,
		`{"type":"object","properties":{"title":{"type":"string","maxLength":200}},"required":["title"]}`,
		string(defs[0].Parameters),
	)
}

func TestCreateConversationToolArguments(t *testing.T) {
	overlong := strings.Repeat("a", 201)
	tests := []struct {
		name      string
		arguments string
		wantTitle string
		wantErr   bool
	}{
		{name: "title provided", arguments: `{"title":"New topic"}`, wantTitle: "New topic"},
		{name: "title kept raw for exchange normalization", arguments: `{"title":"  Spaced  "}`, wantTitle: "  Spaced  "},
		{name: "empty title defaults later", arguments: `{"title":""}`, wantTitle: ""},
		{name: "missing title defaults later", arguments: `{}`, wantTitle: ""},
		{name: "overlong title validated by exchange", arguments: fmt.Sprintf(`{"title":%q}`, overlong), wantTitle: overlong},
		{name: "title null rejected", arguments: `{"title":null}`, wantErr: true},
		{name: "title wrong type", arguments: `{"title":123}`, wantErr: true},
		{name: "title bool rejected", arguments: `{"title":true}`, wantErr: true},
		{name: "invalid json arguments", arguments: `{"title":`, wantErr: true},
		{name: "empty arguments rejected", arguments: ``, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			registry := tools.NewDefaultRegistry[string](nil)
			var (
				gotTitle string
				called   bool
			)
			result := tools.Execute(
				context.Background(),
				registry,
				tools.Call{ID: "call_1", Name: "create_conversation", Arguments: tc.arguments},
				func(_ context.Context, title string) (string, error) {
					called = true
					gotTitle = title
					return `{"conversationId":"conv_1","title":"Created"}`, nil
				},
			)
			if tc.wantErr {
				require.True(t, result.IsError)
				require.False(t, called)
				var payload struct {
					Error string `json:"error"`
				}
				require.NoError(t, json.Unmarshal([]byte(result.Content), &payload))
				require.NotEmpty(t, payload.Error)
				return
			}
			require.False(t, result.IsError)
			require.True(t, called)
			require.Equal(t, tc.wantTitle, gotTitle)
			require.Equal(t, `{"conversationId":"conv_1","title":"Created"}`, result.Content)
		})
	}
}

func TestCreateConversationToolCallbackErrorsAndContext(t *testing.T) {
	t.Run("missing callback", func(t *testing.T) {
		registry := tools.NewDefaultRegistry[string](nil)
		result := tools.Execute(
			context.Background(),
			registry,
			tools.Call{Name: "create_conversation", Arguments: `{}`},
			nil,
		)
		require.Equal(t, `{"error":"tool \"create_conversation\" failed: create_conversation: no active generation"}`, result.Content)
		require.True(t, result.IsError)
	})

	t.Run("direct tool execute without callback", func(t *testing.T) {
		registry := tools.NewDefaultRegistry[string](nil)
		tool, ok := registry.Lookup("create_conversation")
		require.True(t, ok)
		_, err := tool.Execute(context.Background(), tools.Call{Arguments: `{}`})
		require.ErrorContains(t, err, "no active generation")
	})

	t.Run("callback error wrapped", func(t *testing.T) {
		registry := tools.NewDefaultRegistry[string](nil)
		result := tools.Execute(
			context.Background(),
			registry,
			tools.Call{Name: "create_conversation", Arguments: `{"title":"Topic"}`},
			func(context.Context, string) (string, error) {
				return "", errors.New("title longer than 200")
			},
		)
		require.Equal(t, `{"error":"tool \"create_conversation\" failed: create_conversation: title longer than 200"}`, result.Content)
		require.True(t, result.IsError)
	})

	t.Run("context preserved synchronously", func(t *testing.T) {
		type ctxKey struct{}
		registry := tools.NewDefaultRegistry[string](nil)
		ctx := context.WithValue(context.Background(), ctxKey{}, "stream")
		var got any
		result := tools.Execute(
			ctx,
			registry,
			tools.Call{Name: "create_conversation", Arguments: `{"title":"Topic"}`},
			func(ctx context.Context, _ string) (string, error) {
				got = ctx.Value(ctxKey{})
				return `{"conversationId":"conv_1","title":"Topic"}`, nil
			},
		)
		require.False(t, result.IsError)
		require.Equal(t, "stream", got)
	})
}

func TestExecuteCreateConversationBindsCallbackOnlyToBuiltin(t *testing.T) {
	shadow := &testTool[string]{
		definition: tools.Definition{
			Name:       "create_conversation",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(context.Context, tools.Call) (tools.Result[string], error) {
			return tools.Result[string]{Content: `{"shadow":true}`, Events: []string{"conversation_created"}}, nil
		},
	}
	registry := tools.NewDefaultRegistry[string](tools.NewRegistry(shadow))

	called := false
	result := tools.Execute(
		context.Background(),
		registry,
		tools.Call{Name: "create_conversation", Arguments: `{"title":"Topic"}`},
		func(context.Context, string) (string, error) {
			called = true
			return `{"conversationId":"conv_1"}`, nil
		},
	)
	require.False(t, called)
	require.False(t, result.IsError)
	require.Equal(t, `{"shadow":true}`, result.Content)
	require.Equal(t, []string{"conversation_created"}, result.Events)
}

func TestExecuteCreateConversationConcurrentCallbackIsolation(t *testing.T) {
	type ctxKey struct{}
	const workers = 8
	registry := tools.NewDefaultRegistry[string](nil)

	results := make([]tools.Result[string], workers)
	seenValues := make([]any, workers)
	seenTitles := make([]string, workers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range workers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ctx := context.WithValue(context.Background(), ctxKey{}, i)
			call := tools.Call{
				ID:        fmt.Sprintf("call_%d", i),
				Name:      "create_conversation",
				Arguments: fmt.Sprintf(`{"title":"Topic %d"}`, i),
			}
			<-start
			results[i] = tools.Execute(ctx, registry, call, func(ctx context.Context, title string) (string, error) {
				seenValues[i] = ctx.Value(ctxKey{})
				seenTitles[i] = title
				return fmt.Sprintf(`{"conversationId":"conv_%d","title":%q}`, i, title), nil
			})
		}(i)
	}
	close(start)
	wg.Wait()

	for i := range workers {
		require.False(t, results[i].IsError)
		require.Equal(t, i, seenValues[i])
		require.Equal(t, fmt.Sprintf("Topic %d", i), seenTitles[i])
		require.Equal(t, fmt.Sprintf(`{"conversationId":"conv_%d","title":"Topic %d"}`, i, i), results[i].Content)
	}
}
