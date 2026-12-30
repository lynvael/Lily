package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

func TestSendMessageToolLoopReturnsToolErrorsToModel(t *testing.T) {
	tests := []struct {
		name           string
		call           ports.ToolCall
		toolResult     testToolResult
		toolErr        error
		wantExecuted   bool
		wantContentHas string
	}{
		{
			name:           "unknown tool",
			call:           ports.ToolCall{ID: "call_1", Name: "missing_tool", Arguments: `{}`},
			wantContentHas: "unknown tool",
		},
		{
			name:           "invalid json arguments",
			call:           ports.ToolCall{ID: "call_1", Name: "custom", Arguments: `{"x":`},
			wantContentHas: "invalid arguments",
		},
		{
			name:           "non-object arguments",
			call:           ports.ToolCall{ID: "call_1", Name: "custom", Arguments: `"text"`},
			wantContentHas: "invalid arguments",
		},
		{
			name:           "empty arguments",
			call:           ports.ToolCall{ID: "call_1", Name: "custom", Arguments: ""},
			wantContentHas: "invalid arguments",
		},
		{
			name:           "tool returns error",
			call:           ports.ToolCall{ID: "call_1", Name: "custom", Arguments: `{}`},
			toolErr:        errors.New("boom"),
			wantExecuted:   true,
			wantContentHas: "boom",
		},
		{
			name:           "tool returns error result",
			call:           ports.ToolCall{ID: "call_1", Name: "custom", Arguments: `{}`},
			toolResult:     testToolResult{Content: `{"error":"handle failed"}`, IsError: true},
			wantExecuted:   true,
			wantContentHas: `{"error":"handle failed"}`,
		},
		{
			name:           "tool returns empty error result",
			call:           ports.ToolCall{ID: "call_1", Name: "custom", Arguments: `{}`},
			toolResult:     testToolResult{IsError: true},
			wantExecuted:   true,
			wantContentHas: "failed",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tool := &fakeTool{
				definition: ports.ToolDefinition{
					Name:       "custom",
					Parameters: json.RawMessage(`{"type":"object"}`),
				},
				execute: func(_ context.Context, _ ports.ToolCall) (testToolResult, error) {
					if tc.toolErr != nil {
						return testToolResult{}, tc.toolErr
					}
					if tc.toolResult.Content != "" || tc.toolResult.IsError {
						return tc.toolResult, nil
					}
					return testToolResult{Content: `{"ok":true}`}, nil
				},
			}
			model, requests := newRequestsRecorder(
				[]ports.ChatChunk{
					scriptedToolCallChunk(tc.call.ID, tc.call.Name, tc.call.Arguments, ports.FinishToolCalls),
				},
				[]ports.ChatChunk{{TextDelta: "Recovered", FinishReason: ports.FinishStop}},
			)
			svc, _, _ := setupWithTools(t, model, newTestToolRegistry(tool))
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
			require.NoError(t, err)
			events := collect(stream)

			require.Equal(t, []app.ReplyEventKind{
				app.ReplyStarted, app.ReplyToolCall, app.ReplyToolCall, app.ReplyDelta, app.ReplyDone,
			}, kinds(events))
			require.Equal(t, "Recovered", events[len(events)-1].Text)
			require.Len(t, *requests, 2)

			messages := (*requests)[1].Messages
			require.Len(t, messages, 3)
			toolMsg := messages[2]
			require.Equal(t, domain.RoleTool, toolMsg.Role)
			require.Equal(t, tc.call.ID, toolMsg.ToolCallID)
			require.Equal(t, tc.call.Name, toolMsg.Name)
			require.Contains(t, toolMsg.Content, tc.wantContentHas)

			calls := tool.recordedCalls()
			if tc.wantExecuted {
				require.Equal(t, []ports.ToolCall{tc.call}, calls)
			} else {
				require.Empty(t, calls)
			}
		})
	}
}

func TestSendMessageToolLoopAccumulatesMultipleCalls(t *testing.T) {
	tool := &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "echo",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(_ context.Context, call ports.ToolCall) (testToolResult, error) {
			return testToolResult{Content: call.Arguments}, nil
		},
	}
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			{ToolCalls: []ports.ToolCallDelta{
				{Index: 0, ID: "call_a", Name: "echo", ArgumentsDelta: `{"v":`},
				{Index: 1, ID: "call_b", Name: "echo", ArgumentsDelta: `{"v":`},
			}},
			{ToolCalls: []ports.ToolCallDelta{{Index: 1, ArgumentsDelta: `"two"}`}}},
			{ToolCalls: []ports.ToolCallDelta{{Index: 0, ArgumentsDelta: `"one"}`}}},
			{FinishReason: ports.FinishToolCalls},
		},
		[]ports.ChatChunk{{TextDelta: "Both done.", FinishReason: ports.FinishStop}},
	)
	svc, _, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyDelta,
		app.ReplyDone,
	}, kinds(events))

	wantCalls := []ports.ToolCall{
		{ID: "call_a", Name: "echo", Arguments: `{"v":"one"}`},
		{ID: "call_b", Name: "echo", Arguments: `{"v":"two"}`},
	}
	require.Equal(t, wantCalls, tool.recordedCalls())

	messages := (*requests)[1].Messages
	require.Len(t, messages, 4)
	require.Equal(t, domain.RoleAssistant, messages[1].Role)
	require.Equal(t, wantCalls, messages[1].ToolCalls)
	require.Equal(t, domain.RoleTool, messages[2].Role)
	require.Equal(t, "call_a", messages[2].ToolCallID)
	require.Equal(t, `{"v":"one"}`, messages[2].Content)
	require.Equal(t, domain.RoleTool, messages[3].Role)
	require.Equal(t, "call_b", messages[3].ToolCallID)
	require.Equal(t, `{"v":"two"}`, messages[3].Content)
}

func TestSendMessageToolLoopRoundLimit(t *testing.T) {
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "tick",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	streamCalls := 0
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		streamCalls++
		return &scriptedStream{chunks: []ports.ChatChunk{
			scriptedToolCallChunk("call_1", "tick", `{}`, ports.FinishToolCalls),
		}}, nil
	}}
	svc, repo, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyToolCall, app.ReplyToolCall,
		app.ReplyToolCall, app.ReplyToolCall,
		app.ReplyToolCall, app.ReplyToolCall,
		app.ReplyToolCall, app.ReplyToolCall,
		app.ReplyFailed,
	}, kinds(events))
	require.ErrorContains(t, events[len(events)-1].Err, "exceeded 4 rounds")
	require.Equal(t, 5, streamCalls)
	require.Len(t, tool.recordedCalls(), 4)
	require.Equal(t, domain.MessageFailed, repo.snapshotMessages()[1].message.Status())
}

func TestSendMessageToolLoopFinishWithoutCalls(t *testing.T) {
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{{FinishReason: ports.FinishToolCalls}},
	)
	svc, repo, _ := setup(t, model)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyFailed}, kinds(events))
	require.ErrorContains(t, events[1].Err, "without returning any")
	require.Len(t, *requests, 1)
	require.Equal(t, domain.MessageFailed, repo.snapshotMessages()[1].message.Status())
}

func TestSendMessageToolLoopEmptyFinalText(t *testing.T) {
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "custom",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls)},
		[]ports.ChatChunk{{FinishReason: ports.FinishStop}},
	)
	svc, repo, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted, app.ReplyToolCall, app.ReplyToolCall, app.ReplyDone,
	}, kinds(events))
	require.Empty(t, events[len(events)-1].Text)
	require.Len(t, *requests, 2)
	msg := repo.snapshotMessages()[1].message
	require.Equal(t, domain.MessageCompleted, msg.Status())
	require.Empty(t, msg.Text())
}

type mutableToolExecutor struct {
	mu         sync.Mutex
	defs       []ports.ToolDefinition
	calls      []ports.ToolCall
	executeErr bool
}

func (e *mutableToolExecutor) Definitions() []ports.ToolDefinition {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]ports.ToolDefinition(nil), e.defs...)
}

func (e *mutableToolExecutor) Execute(_ context.Context, call ports.ToolCall) ports.ToolResult[app.ReplyEvent] {
	e.mu.Lock()
	e.calls = append(e.calls, call)
	executeErr := e.executeErr
	e.mu.Unlock()
	if executeErr {
		return ports.ToolResult[app.ReplyEvent]{Content: `{"error":"boom"}`, IsError: true}
	}
	return ports.ToolResult[app.ReplyEvent]{Content: `{"ok":true}`}
}

func (e *mutableToolExecutor) setDefinitions(defs ...ports.ToolDefinition) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.defs = append([]ports.ToolDefinition(nil), defs...)
}

func (e *mutableToolExecutor) recordedCalls() []ports.ToolCall {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]ports.ToolCall(nil), e.calls...)
}

func TestSendMessageToolLoopChecksSentIntersectionBeforeCall(t *testing.T) {
	definition := ports.ToolDefinition{Name: "custom", Parameters: json.RawMessage(`{"type":"object"}`)}
	tests := []struct {
		name         string
		mutate       func(*mutableToolExecutor)
		call         ports.ToolCall
		wantExecuted bool
		wantResult   string
	}{
		{
			name:       "sent tool removed after planning",
			mutate:     func(e *mutableToolExecutor) { e.setDefinitions() },
			call:       ports.ToolCall{ID: "call_1", Name: "custom", Arguments: `{}`},
			wantResult: "not available",
		},
		{
			name: "new tool added after planning is not sent",
			mutate: func(e *mutableToolExecutor) {
				e.setDefinitions(definition, ports.ToolDefinition{
					Name:       "added",
					Parameters: json.RawMessage(`{"type":"object"}`),
				})
			},
			call:       ports.ToolCall{ID: "call_1", Name: "added", Arguments: `{}`},
			wantResult: "unknown tool",
		},
		{
			name: "same name new instance binding is rejected",
			mutate: func(e *mutableToolExecutor) {
				replaced := definition
				replaced.Binding = "instance-b"
				e.setDefinitions(replaced)
			},
			call:       ports.ToolCall{ID: "call_1", Name: "custom", Arguments: `{}`},
			wantResult: "not available",
		},
		{
			name:         "unchanged sent tool executes",
			mutate:       func(*mutableToolExecutor) {},
			call:         ports.ToolCall{ID: "call_1", Name: "custom", Arguments: `{}`},
			wantExecuted: true,
			wantResult:   `{"ok":true}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			executor := &mutableToolExecutor{defs: []ports.ToolDefinition{definition}}
			model, requests := newRequestsRecorder(
				[]ports.ChatChunk{scriptedToolCallChunk(tc.call.ID, tc.call.Name, tc.call.Arguments, ports.FinishToolCalls)},
				[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
			)
			mutated := false
			originalStreamFn := model.streamFn
			model.streamFn = func(ctx context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
				if !mutated {
					mutated = true
					tc.mutate(executor)
				}
				return originalStreamFn(ctx, req)
			}
			repo := newMemRepo()
			svc := app.NewService(
				repo,
				&fakeModelFactory{model: model},
				&profileProvider{profile: testProfile()},
				executor,
				app.WithClock(fixedTestTime),
			)
			t.Cleanup(func() { require.NoError(t, svc.Shutdown(context.Background())) })

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
			require.NoError(t, err)
			events := collect(stream)
			require.Equal(t, app.ReplyDone, events[len(events)-1].Kind)
			require.Len(t, *requests, 2)

			if tc.wantExecuted {
				require.Len(t, executor.recordedCalls(), 1)
			} else {
				require.Empty(t, executor.recordedCalls())
			}
			toolMessage := (*requests)[1].Messages[len((*requests)[1].Messages)-1]
			require.Equal(t, domain.RoleTool, toolMessage.Role)
			require.Contains(t, toolMessage.Content, tc.wantResult)
			if tc.wantResult != `{"ok":true}` {
				calls := repo.snapshotMessages()[1].message.ToolCalls()
				require.Len(t, calls, 1)
				require.Equal(t, domain.ToolCallFailed, calls[0].Status)
				require.True(t, calls[0].IsError)
			}
		})
	}
}

func TestSendMessageToolLoopForwardsSentToolBinding(t *testing.T) {
	executor := &mutableToolExecutor{defs: []ports.ToolDefinition{{
		Name:       "custom",
		Parameters: json.RawMessage(`{"type":"object"}`),
		Binding:    "instance-a",
	}}}
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls)},
		[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
	)
	svc := app.NewService(
		newMemRepo(),
		&fakeModelFactory{model: model},
		&profileProvider{profile: testProfile()},
		executor,
		app.WithClock(fixedTestTime),
	)
	t.Cleanup(func() { require.NoError(t, svc.Shutdown(context.Background())) })
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collect(stream)
	require.Equal(t, app.ReplyDone, events[len(events)-1].Kind)
	require.Len(t, *requests, 2)
	require.Equal(t, []ports.ToolCall{{
		ID:        "call_1",
		Name:      "custom",
		Arguments: `{}`,
		Binding:   "instance-a",
	}}, executor.recordedCalls())
}

func TestSendMessageToolLoopMixedContent(t *testing.T) {
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "custom",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			{TextDelta: "Let me "},
			{
				TextDelta: "check. ",
				ToolCalls: []ports.ToolCallDelta{{Index: 0, ID: "call_1", Name: "custom", ArgumentsDelta: `{}`}},
			},
			{FinishReason: ports.FinishToolCalls},
		},
		[]ports.ChatChunk{{TextDelta: "Done.", FinishReason: ports.FinishStop}},
	)
	svc, repo, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyDelta,
		app.ReplyDelta,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyDelta,
		app.ReplyDone,
	}, kinds(events))
	deltas := make([]string, 0, 3)
	for _, ev := range events {
		if ev.Kind == app.ReplyDelta {
			deltas = append(deltas, ev.Delta)
		}
	}
	require.Equal(t, []string{"Let me ", "check. ", "Done."}, deltas)
	require.Equal(t, "Let me check. Done.", events[len(events)-1].Text)

	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 2)
	require.Equal(t, domain.RoleUser, msgs[0].message.Role())
	require.Equal(t, domain.RoleAssistant, msgs[1].message.Role())
	require.Equal(t, domain.MessageCompleted, msgs[1].message.Status())
	require.Equal(t, "Let me check. Done.", msgs[1].message.Text())
	for _, m := range msgs {
		require.NotEqual(t, domain.RoleTool, m.message.Role())
	}

	require.Len(t, *requests, 2)
	history := (*requests)[1].Messages
	require.Len(t, history, 3)
	assistantMsg := history[1]
	require.Equal(t, domain.RoleAssistant, assistantMsg.Role)
	require.Equal(t, "Let me check. ", assistantMsg.Content)
	require.Equal(t, []ports.ToolCall{{ID: "call_1", Name: "custom", Arguments: "{}"}}, assistantMsg.ToolCalls)
	require.Equal(t, domain.RoleTool, history[2].Role)
	require.Equal(t, "call_1", history[2].ToolCallID)
}

func TestSendMessageToolLoopRoundStreamsClosed(t *testing.T) {
	first := &scriptedStream{chunks: []ports.ChatChunk{
		scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
	}}
	second := &scriptedStream{chunks: []ports.ChatChunk{
		{TextDelta: "done", FinishReason: ports.FinishStop},
	}}
	rounds := []*scriptedStream{first, second}
	var contexts []context.Context
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		roundStream := rounds[len(contexts)]
		contexts = append(contexts, ctx)
		return roundStream, nil
	}}
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "custom",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	svc, _, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	_ = collect(stream)
	require.True(t, first.wasClosed())
	require.True(t, second.wasClosed())
	require.Len(t, contexts, 2)
	require.Same(t, contexts[0], contexts[1])
	require.ErrorIs(t, contexts[0].Err(), context.Canceled)
}

func TestSendMessageToolLoopCancelBetweenRounds(t *testing.T) {
	tests := []struct {
		name   string
		cancel func(svc *app.Service, repo *memRepo, stream app.ReplyStream)
	}{
		{
			name: "stream close",
			cancel: func(_ *app.Service, _ *memRepo, stream app.ReplyStream) {
				_ = stream.Close()
			},
		},
		{
			name: "cancel reply",
			cancel: func(svc *app.Service, repo *memRepo, _ app.ReplyStream) {
				_ = svc.CancelReply(context.Background(), repo.active())
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tool := &fakeTool{definition: ports.ToolDefinition{
				Name:       "custom",
				Parameters: json.RawMessage(`{"type":"object"}`),
			}}
			trigger := make(chan struct{})
			modelStream := &cancelThenEOFStream{
				chunk:   scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
				trigger: trigger,
			}
			streamCalls := 0
			model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
				streamCalls++
				return modelStream, nil
			}}
			svc, repo, _ := setupWithTools(t, model, newTestToolRegistry(tool))
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
			require.NoError(t, err)
			started, err := stream.Recv()
			require.NoError(t, err)
			require.Equal(t, app.ReplyStarted, started.Kind)

			tc.cancel(svc, repo, stream)
			close(trigger)

			events := collect(stream)
			require.Equal(t, []app.ReplyEventKind{app.ReplyCancelled}, kinds(events))
			require.Equal(t, 1, streamCalls)
			require.Empty(t, tool.recordedCalls())
			require.True(t, modelStream.wasClosed())
			require.Equal(t, domain.MessageCancelled, repo.snapshotMessages()[1].message.Status())
		})
	}
}

func TestSendMessageToolLoopCancelDuringToolExecute(t *testing.T) {
	toolStarted := make(chan struct{})
	tool := &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "custom",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(ctx context.Context, _ ports.ToolCall) (testToolResult, error) {
			close(toolStarted)
			<-ctx.Done()
			return testToolResult{}, ctx.Err()
		},
	}
	roundStream := &scriptedStream{chunks: []ports.ChatChunk{
		scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
	}}
	streamCalls := 0
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		streamCalls++
		return roundStream, nil
	}}
	svc, repo, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)
	select {
	case <-toolStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("tool did not start")
	}
	require.NoError(t, stream.Close())
	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyToolCall, app.ReplyToolCall, app.ReplyCancelled}, kinds(events))
	require.Equal(t, domain.ToolCallRunning, events[0].ToolCall.Status)
	require.Equal(t, domain.ToolCallCancelled, events[1].ToolCall.Status)
	require.False(t, events[1].ToolCall.IsError)
	require.Equal(t, 1, streamCalls)
	require.True(t, roundStream.wasClosed())
	require.Len(t, tool.recordedCalls(), 1)
	msg := repo.snapshotMessages()[1].message
	require.Equal(t, domain.MessageCancelled, msg.Status())
	require.Len(t, msg.ToolCalls(), 1)
	require.Equal(t, domain.ToolCallCancelled, msg.ToolCalls()[0].Status)
}

func TestSendMessageToolLoopUnfinishedToolCalls(t *testing.T) {
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "custom",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	roundStream := &scriptedStream{chunks: []ports.ChatChunk{
		{ToolCalls: []ports.ToolCallDelta{{Index: 0, ID: "call_1", Name: "custom", ArgumentsDelta: `{}`}}},
	}}
	streamCalls := 0
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		streamCalls++
		return roundStream, nil
	}}
	svc, repo, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyFailed}, kinds(events))
	require.ErrorContains(t, events[1].Err, "tool call")
	require.Equal(t, 1, streamCalls)
	require.Empty(t, tool.recordedCalls())
	require.True(t, roundStream.wasClosed())
	require.Equal(t, domain.MessageFailed, repo.snapshotMessages()[1].message.Status())
}

func TestToolTerminalEventsAreSkipped(t *testing.T) {
	tool := &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "custom",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(context.Context, ports.ToolCall) (testToolResult, error) {
			return testToolResult{
				Content: `{"ok":true}`,
				Events: []app.ReplyEvent{
					{Kind: app.ReplyDone, Text: "fake done"},
					{Kind: app.ReplyFailed, Err: errors.New("fake failed")},
					{Kind: app.ReplyCancelled},
					{Kind: app.ReplyEventKind("notice")},
				},
			}, nil
		},
	}
	model, _ := newRequestsRecorder(
		[]ports.ChatChunk{scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls)},
		[]ports.ChatChunk{{TextDelta: "real", FinishReason: ports.FinishStop}},
	)
	svc, _, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collect(stream)

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyToolCall,
		app.ReplyEventKind("notice"),
		app.ReplyToolCall,
		app.ReplyDelta,
		app.ReplyDone,
	}, kinds(events))
	terminals := 0
	for _, ev := range events {
		if ev.Kind == app.ReplyDone || ev.Kind == app.ReplyFailed || ev.Kind == app.ReplyCancelled {
			terminals++
			require.Equal(t, app.ReplyDone, ev.Kind)
			require.Equal(t, "real", ev.Text)
		}
		if ev.Kind == app.ReplyEventKind("notice") {
			require.NotEmpty(t, ev.MessageID)
		}
	}
	require.Equal(t, 1, terminals)
}

func TestSharedToolExecutorReusableAcrossTurns(t *testing.T) {
	tool := &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "custom",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(_ context.Context, call ports.ToolCall) (testToolResult, error) {
			return testToolResult{Content: call.Arguments}, nil
		},
	}
	executor := newTestToolExecutor(newTestToolRegistry(tool))
	defs := executor.Definitions()
	require.Len(t, defs, 1)
	require.Equal(t, "custom", defs[0].Name)

	model := &fakeChatModel{}
	round := 0
	model.streamFn = func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		round++
		if round%2 == 1 {
			return &scriptedStream{chunks: []ports.ChatChunk{
				scriptedToolCallChunk("call_1", "custom", `{"n":1}`, ports.FinishToolCalls),
			}}, nil
		}
		return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}}}, nil
	}
	repo := newMemRepo()
	svc := app.NewService(repo, &fakeModelFactory{model: model},
		&profileProvider{profile: testProfile()}, executor,
		app.WithLogger(discardLogger()), app.WithClock(fixedTestTime))
	for i := 0; i < 2; i++ {
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
		require.NoError(t, err)
		events := collect(stream)
		require.Equal(t, app.ReplyDone, events[len(events)-1].Kind)
	}
	require.Equal(t, []ports.ToolCall{
		{ID: "call_1", Name: "custom", Arguments: `{"n":1}`},
		{ID: "call_1", Name: "custom", Arguments: `{"n":1}`},
	}, tool.recordedCalls())
	require.Len(t, executor.Definitions(), 1)
}
