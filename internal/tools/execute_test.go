package tools_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/tools"
)

func TestExecuteLookupBeforeJSONValidation(t *testing.T) {
	executed := false
	echo := &testTool[string]{
		definition: tools.Definition{
			Name:       "echo",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(_ context.Context, call tools.Call) (tools.Result[string], error) {
			executed = true
			return tools.Result[string]{Content: call.Arguments}, nil
		},
	}
	registry := tools.NewRegistry[string](echo)

	unknown := tools.Execute(context.Background(), registry, tools.Call{Name: "missing", Arguments: `{"x":`}, nil)
	require.True(t, unknown.IsError)
	require.Equal(t, `{"error":"unknown tool \"missing\""}`, unknown.Content)
	require.False(t, executed)

	for _, arguments := range []string{`{"x":`, `"text"`, ` [] `, ``} {
		result := tools.Execute(context.Background(), registry, tools.Call{Name: "echo", Arguments: arguments}, nil)
		require.True(t, result.IsError)
		require.Equal(t, `{"error":"invalid arguments for tool \"echo\": expected a JSON object"}`, result.Content)
		require.False(t, executed, "arguments %q", arguments)
	}

	ok := tools.Execute(context.Background(), registry, tools.Call{Name: "echo", Arguments: `{"x":1}`}, nil)
	require.False(t, ok.IsError)
	require.Equal(t, `{"x":1}`, ok.Content)
	require.True(t, executed)
}

func TestExecuteResults(t *testing.T) {
	tests := []struct {
		name        string
		execute     func(context.Context, tools.Call) (tools.Result[string], error)
		wantContent string
		wantError   bool
		wantEvents  []string
	}{
		{
			name: "success with events",
			execute: func(context.Context, tools.Call) (tools.Result[string], error) {
				return tools.Result[string]{Content: `{"ok":true}`, Events: []string{"ev1", "ev2"}}, nil
			},
			wantContent: `{"ok":true}`,
			wantEvents:  []string{"ev1", "ev2"},
		},
		{
			name: "tool error result",
			execute: func(context.Context, tools.Call) (tools.Result[string], error) {
				return tools.Result[string]{Content: `{"error":"nope"}`, IsError: true}, nil
			},
			wantContent: `{"error":"nope"}`,
			wantError:   true,
		},
		{
			name: "tool error result with empty content",
			execute: func(context.Context, tools.Call) (tools.Result[string], error) {
				return tools.Result[string]{IsError: true}, nil
			},
			wantContent: `{"error":"tool \"echo\" failed"}`,
			wantError:   true,
		},
		{
			name: "tool execution error",
			execute: func(context.Context, tools.Call) (tools.Result[string], error) {
				return tools.Result[string]{}, context.DeadlineExceeded
			},
			wantContent: `{"error":"tool \"echo\" failed: context deadline exceeded"}`,
			wantError:   true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tool := &testTool[string]{
				definition: tools.Definition{
					Name:       "echo",
					Parameters: json.RawMessage(`{"type":"object"}`),
				},
				execute: tc.execute,
			}
			registry := tools.NewRegistry[string](tool)
			result := tools.Execute(
				context.Background(),
				registry,
				tools.Call{ID: "call_1", Name: "echo", Arguments: `{}`},
				nil,
			)
			require.Equal(t, tc.wantContent, result.Content)
			require.Equal(t, tc.wantError, result.IsError)
			require.Equal(t, tc.wantEvents, result.Events)
		})
	}
}
