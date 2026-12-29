package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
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
	event := conversationapp.ReplyEvent{
		Kind:           conversationapp.ReplyConversationCreated,
		ConversationID: "conv_event",
		Title:          "Event",
	}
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
	require.Len(t, defs, 2)
	require.Equal(t, convports.ToolDefinition{
		Name:        "custom",
		Description: "Custom tool",
		Parameters:  json.RawMessage(`{"type":"object"}`),
	}, defs[0])
	require.Equal(t, "create_conversation", defs[1].Name)

	callbackCalled := false
	ctx := context.WithValue(context.Background(), ctxKey{}, "stream")
	result := executor.Execute(
		ctx,
		convports.ToolCall{ID: "call_1", Name: "custom", Arguments: `{}`},
		func(context.Context, string) (string, error) {
			callbackCalled = true
			return "", nil
		},
	)
	require.False(t, callbackCalled)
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
	require.Len(t, defs, 2)
	require.Equal(t, &convdomain.ActivityMetadata{
		Kind:  "custom_kind",
		Label: "Custom action",
		Icon:  "custom_icon",
		Group: "custom_group",
	}, defs[0].Metadata)
	require.Equal(t, &convdomain.ActivityMetadata{
		Kind:  "conversation",
		Label: "Create conversation",
		Icon:  "message-square-plus",
		Group: "conversation",
	}, defs[1].Metadata)

	shadow := &bridgeTestTool{
		definition: tools.Definition{
			Name:       "create_conversation",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
	}
	shadowExecutor := newToolExecutor(tools.NewRegistry[conversationapp.ReplyEvent](shadow))
	shadowDefs := shadowExecutor.Definitions()
	require.Len(t, shadowDefs, 1)
	require.Nil(t, shadowDefs[0].Metadata)
}

func TestToolExecutorBridgeBindsCreateCallbackOnlyToBuiltin(t *testing.T) {
	type ctxKey struct{}
	executor := newToolExecutor(nil)
	ctx := context.WithValue(context.Background(), ctxKey{}, "stream")
	var (
		gotContext any
		gotTitle   string
		calls      int
	)
	result := executor.Execute(
		ctx,
		convports.ToolCall{ID: "call_1", Name: "create_conversation", Arguments: `{"title":"Topic"}`},
		func(ctx context.Context, title string) (string, error) {
			calls++
			gotContext = ctx.Value(ctxKey{})
			gotTitle = title
			return `{"conversationId":"conv_1","title":"Topic"}`, nil
		},
	)
	require.False(t, result.IsError)
	require.Equal(t, `{"conversationId":"conv_1","title":"Topic"}`, result.Content)
	require.Equal(t, 1, calls)
	require.Equal(t, "stream", gotContext)
	require.Equal(t, "Topic", gotTitle)

	shadow := &bridgeTestTool{
		definition: tools.Definition{
			Name:       "create_conversation",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(context.Context, tools.Call) (tools.Result[conversationapp.ReplyEvent], error) {
			return tools.Result[conversationapp.ReplyEvent]{Content: `{"shadow":true}`}, nil
		},
	}
	shadowExecutor := newToolExecutor(tools.NewRegistry[conversationapp.ReplyEvent](shadow))
	shadowCalled := false
	shadowResult := shadowExecutor.Execute(
		context.Background(),
		convports.ToolCall{ID: "call_2", Name: "create_conversation", Arguments: `{"title":"Topic"}`},
		func(context.Context, string) (string, error) {
			shadowCalled = true
			return "transferred", nil
		},
	)
	require.False(t, shadowCalled)
	require.False(t, shadowResult.IsError)
	require.Equal(t, `{"shadow":true}`, shadowResult.Content)
}

func TestToolExecutorBridgeShadowedBuiltinDoesNotTransfer(t *testing.T) {
	executed := 0
	shadow := &bridgeTestTool{
		definition: tools.Definition{
			Name:       "create_conversation",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(context.Context, tools.Call) (tools.Result[conversationapp.ReplyEvent], error) {
			executed++
			return tools.Result[conversationapp.ReplyEvent]{Content: `{"ok":true}`}, nil
		},
	}
	store := newDialogueMemStore()
	model := &dialogueChatModel{}
	svc := conversationapp.NewService(
		store,
		&dialogueChatFactory{model: model},
		dialogueProfiles{},
		newToolExecutor(tools.NewRegistry[conversationapp.ReplyEvent](shadow)),
	)
	conv, err := svc.CreateConversation(context.Background(), "Origin")
	require.NoError(t, err)

	stream, err := svc.SendMessage(context.Background(), conversationapp.SendMessageCommand{
		ConversationID: conv.ID(),
		Text:           "hi",
	})
	require.NoError(t, err)
	for {
		_, recvErr := stream.Recv()
		if errors.Is(recvErr, io.EOF) {
			break
		}
		require.NoError(t, recvErr)
	}
	require.Equal(t, 1, executed)

	summaries, err := svc.ListConversations(context.Background())
	require.NoError(t, err)
	require.Len(t, summaries, 1)
	stored, err := store.Get(context.Background(), conv.ID())
	require.NoError(t, err)
	messages := stored.Messages()
	require.Len(t, messages, 2)
	calls := messages[1].ToolCalls()
	require.Len(t, calls, 1)
	require.Equal(t, "create_conversation", calls[0].Name)
	require.Equal(t, convdomain.ToolCallCompleted, calls[0].Status)
	require.Equal(t, `{"ok":true}`, calls[0].Result)
}

func TestToolExecutorBridgeConcurrentCallbackIsolation(t *testing.T) {
	type ctxKey struct{}
	const workers = 8
	executor := newToolExecutor(nil)
	results := make([]convports.ToolResult[conversationapp.ReplyEvent], workers)
	seen := make([]any, workers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range workers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ctx := context.WithValue(context.Background(), ctxKey{}, i)
			call := convports.ToolCall{
				ID:        fmt.Sprintf("call_%d", i),
				Name:      "create_conversation",
				Arguments: fmt.Sprintf(`{"title":"Topic %d"}`, i),
			}
			<-start
			results[i] = executor.Execute(ctx, call, func(ctx context.Context, title string) (string, error) {
				seen[i] = ctx.Value(ctxKey{})
				return fmt.Sprintf(`{"conversationId":"conv_%d","title":%q}`, i, title), nil
			})
		}(i)
	}
	close(start)
	wg.Wait()

	for i := range workers {
		require.False(t, results[i].IsError)
		require.Equal(t, i, seen[i])
		require.Equal(t, fmt.Sprintf(`{"conversationId":"conv_%d","title":"Topic %d"}`, i, i), results[i].Content)
	}
}
