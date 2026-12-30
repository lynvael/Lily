package toolsexecutor

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/tools"
)

type bridgeTestTool struct {
	definition tools.Definition
	execute    func(ctx context.Context, call tools.Call) (tools.Result[conversationapp.ReplyEvent], error)
}

func (t *bridgeTestTool) Definition() tools.Definition { return t.definition }

func (t *bridgeTestTool) Execute(
	ctx context.Context,
	call tools.Call,
) (tools.Result[conversationapp.ReplyEvent], error) {
	return t.execute(ctx, call)
}

func TestToolExecutorBridgeTranslatesDefinitionsCallsAndEvents(t *testing.T) {
	type ctxKey struct{}
	var (
		gotCall    tools.Call
		gotContext any
	)
	event := conversationapp.ReplyEvent{Kind: conversationapp.ReplyDelta, MessageID: "msg_1", Delta: "tool event"}
	custom := &bridgeTestTool{
		definition: tools.Definition{
			Name:        "custom",
			Description: "Custom tool",
			Parameters:  json.RawMessage(`{"type":"object"}`),
		},
		execute: func(ctx context.Context, call tools.Call) (tools.Result[conversationapp.ReplyEvent], error) {
			gotCall = call
			gotContext = ctx.Value(ctxKey{})
			return tools.Result[conversationapp.ReplyEvent]{
				Content: `{"ok":true}`,
				IsError: true,
				Events:  []conversationapp.ReplyEvent{event},
			}, nil
		},
	}
	executor := NewExecutor(tools.NewRegistry[conversationapp.ReplyEvent](custom))

	defs := executor.Definitions()
	require.Len(t, defs, 1)
	require.Equal(t, convports.ToolDefinition{
		Name:        "custom",
		Description: "Custom tool",
		Parameters:  json.RawMessage(`{"type":"object"}`),
	}, defs[0])

	ctx := context.WithValue(context.Background(), ctxKey{}, "stream")
	result := executor.Execute(ctx, convports.ToolCall{ID: "call_1", Name: "custom", Arguments: `{}`})
	require.Equal(t, tools.Call{ID: "call_1", Name: "custom", Arguments: `{}`}, gotCall)
	require.Equal(t, "stream", gotContext)
	require.Equal(t, convports.ToolResult[conversationapp.ReplyEvent]{
		Content: `{"ok":true}`,
		IsError: true,
		Events:  []conversationapp.ReplyEvent{event},
	}, result)
}

func TestToolExecutorBridgeCarriesTrustedToolMetadata(t *testing.T) {
	custom := &bridgeTestTool{
		definition: tools.Definition{
			Name:       "custom",
			Parameters: json.RawMessage(`{"type":"object"}`),
			Metadata: &tools.SemanticMetadata{
				Kind:  "custom_kind",
				Label: "Custom action",
				Icon:  "custom_icon",
				Group: "custom_group",
			},
		},
	}
	executor := NewExecutor(tools.NewRegistry[conversationapp.ReplyEvent](custom))
	defs := executor.Definitions()
	require.Len(t, defs, 1)
	require.Equal(t, &convdomain.ActivityMetadata{
		Kind:  "custom_kind",
		Label: "Custom action",
		Icon:  "custom_icon",
		Group: "custom_group",
	}, defs[0].Metadata)
}
