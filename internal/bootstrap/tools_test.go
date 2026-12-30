package bootstrap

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
	executor := newToolExecutor(tools.NewRegistry[conversationapp.ReplyEvent](custom))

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
	executor := newToolExecutor(tools.NewRegistry[conversationapp.ReplyEvent](custom))
	defs := executor.Definitions()
	require.Len(t, defs, 1)
	require.Equal(t, &convdomain.ActivityMetadata{
		Kind:  "custom_kind",
		Label: "Custom action",
		Icon:  "custom_icon",
		Group: "custom_group",
	}, defs[0].Metadata)
}

func TestToolExecutorBridgeRunsInsideConversationTurn(t *testing.T) {
	executed := 0
	custom := &bridgeTestTool{
		definition: tools.Definition{Name: "custom", Parameters: json.RawMessage(`{"type":"object"}`)},
		execute: func(context.Context, tools.Call) (tools.Result[conversationapp.ReplyEvent], error) {
			executed++
			return tools.Result[conversationapp.ReplyEvent]{Content: `{"ok":true}`}, nil
		},
	}
	model := &dialogueChatModel{rounds: [][]convports.ChatChunk{
		{{ToolCalls: []convports.ToolCallDelta{{Index: 0, ID: "call_1", Name: "custom", ArgumentsDelta: `{}`}}, FinishReason: convports.FinishToolCalls}},
		{{TextDelta: "done", FinishReason: convports.FinishStop}},
	}}
	store := newDialogueMemStore()
	svc := conversationapp.NewService(
		store,
		&dialogueChatFactory{model: model},
		dialogueProfiles{},
		newToolExecutor(tools.NewRegistry[conversationapp.ReplyEvent](custom)),
		conversationapp.WithLogger(discardLogger()),
	)
	t.Cleanup(func() { require.NoError(t, svc.Shutdown(context.Background())) })

	stream, err := svc.SendMessage(context.Background(), conversationapp.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	_ = collectConversationEvents(stream)
	require.Equal(t, 1, executed)

	page, err := svc.GetHistory(context.Background(), convports.HistoryPageQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Messages, 2)
	calls := page.Messages[1].Message.ToolCalls()
	require.Len(t, calls, 1)
	require.Equal(t, "custom", calls[0].Name)
	require.Equal(t, convdomain.ToolCallCompleted, calls[0].Status)
	require.Equal(t, `{"ok":true}`, calls[0].Result)
}
