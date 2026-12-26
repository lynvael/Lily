package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

type fakeReplyPreferences struct {
	mu       sync.Mutex
	preserve bool
	err      error
	calls    atomic.Int32
}

func (f *fakeReplyPreferences) PreserveThinking(context.Context) (bool, error) {
	f.calls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return false, f.err
	}
	return f.preserve, nil
}

func (f *fakeReplyPreferences) setPreserve(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.preserve = v
}

func steppingClock(step time.Duration) func() time.Time {
	now := fixedTestTime()
	return func() time.Time {
		now = now.Add(step)
		return now
	}
}

func TestSendMessageReasoningStreamsAndPersists(t *testing.T) {
	tests := []struct {
		name          string
		chunks        []ports.ChatChunk
		wantKinds     []app.ReplyEventKind
		wantReasoning string
		wantText      string
		wantSaves     int
	}{
		{
			name: "reasoning then text",
			chunks: []ports.ChatChunk{
				{ReasoningDelta: "Let me "},
				{ReasoningDelta: "think."},
				{TextDelta: "Hi"},
				{FinishReason: ports.FinishStop},
			},
			wantKinds: []app.ReplyEventKind{
				app.ReplyStarted, app.ReplyReasoning, app.ReplyReasoning, app.ReplyDelta, app.ReplyDone,
			},
			wantReasoning: "Let me think.",
			wantText:      "Hi",
			// create + send + one text delta + completion.
			wantSaves: 4,
		},
		{
			name: "reasoning only",
			chunks: []ports.ChatChunk{
				{ReasoningDelta: "Private "},
				{ReasoningDelta: "plan."},
				{FinishReason: ports.FinishStop},
			},
			wantKinds: []app.ReplyEventKind{
				app.ReplyStarted, app.ReplyReasoning, app.ReplyReasoning, app.ReplyDone,
			},
			wantReasoning: "Private plan.",
			// Reasoning adds no per-chunk save: create + send + completion.
			wantSaves: 3,
		},
		{
			name: "provider without reasoning",
			chunks: []ports.ChatChunk{
				{TextDelta: "plain"},
				{FinishReason: ports.FinishStop},
			},
			wantKinds: []app.ReplyEventKind{
				app.ReplyStarted, app.ReplyDelta, app.ReplyDone,
			},
			wantText:  "plain",
			wantSaves: 4,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
				return &scriptedStream{chunks: tc.chunks}, nil
			}}
			svc, store, _ := setup(t, model)
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "hi",
			})
			require.NoError(t, err)
			events := collect(t, stream)

			require.Equal(t, tc.wantKinds, kinds(events))
			require.Equal(t, tc.wantSaves, store.saveCount())
			replyID := events[0].MessageID
			var reasoning strings.Builder
			for _, ev := range events {
				if ev.Kind == app.ReplyReasoning {
					require.Equal(t, replyID, ev.MessageID)
					reasoning.WriteString(ev.Reasoning)
				}
			}
			require.Equal(t, tc.wantReasoning, reasoning.String())

			conv, err := svc.GetConversation(context.Background(), id)
			require.NoError(t, err)
			messages := conv.Messages()
			require.Len(t, messages, 2)
			require.Equal(t, tc.wantReasoning, messages[1].Reasoning())
			require.Equal(t, tc.wantText, messages[1].Text())

			stored, err := store.Get(context.Background(), id)
			require.NoError(t, err)
			require.Equal(t, tc.wantReasoning, stored.Messages()[1].Reasoning())
		})
	}
}

func TestSendMessageToolCallRecords(t *testing.T) {
	tests := []struct {
		name               string
		callID             string
		callName           string
		arguments          string
		execute            func(context.Context, ports.ToolCall) (app.ToolResult, error)
		wantID             string
		wantStatus         domain.ToolCallStatus
		wantIsError        bool
		wantResultContains string
	}{
		{
			name:       "completed call",
			callID:     "call_1",
			callName:   "custom",
			arguments:  `{"v":1}`,
			wantID:     "call_1",
			wantStatus: domain.ToolCallCompleted,
		},
		{
			name:      "tool returns error result",
			callID:    "call_1",
			callName:  "custom",
			arguments: `{}`,
			execute: func(context.Context, ports.ToolCall) (app.ToolResult, error) {
				return app.ToolResult{Content: `{"error":"nope"}`, IsError: true}, nil
			},
			wantID:             "call_1",
			wantStatus:         domain.ToolCallFailed,
			wantIsError:        true,
			wantResultContains: "nope",
		},
		{
			name:      "tool execution error",
			callID:    "call_1",
			callName:  "custom",
			arguments: `{}`,
			execute: func(context.Context, ports.ToolCall) (app.ToolResult, error) {
				return app.ToolResult{}, errors.New("boom")
			},
			wantID:             "call_1",
			wantStatus:         domain.ToolCallFailed,
			wantIsError:        true,
			wantResultContains: "boom",
		},
		{
			name:               "unknown tool",
			callID:             "call_1",
			callName:           "missing_tool",
			arguments:          `{}`,
			wantID:             "call_1",
			wantStatus:         domain.ToolCallFailed,
			wantIsError:        true,
			wantResultContains: "unknown tool",
		},
		{
			name:               "invalid arguments",
			callID:             "call_1",
			callName:           "custom",
			arguments:          `{"v":`,
			wantID:             "call_1",
			wantStatus:         domain.ToolCallFailed,
			wantIsError:        true,
			wantResultContains: "invalid arguments",
		},
		{
			name:       "empty provider id is synthesized",
			callID:     "",
			callName:   "custom",
			arguments:  `{}`,
			wantID:     "tc_1",
			wantStatus: domain.ToolCallCompleted,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tool := &fakeTool{
				definition: ports.ToolDefinition{
					Name:       "custom",
					Parameters: json.RawMessage(`{"type":"object"}`),
				},
				execute: tc.execute,
			}
			model, requests := newRequestsRecorder(
				[]ports.ChatChunk{
					scriptedToolCallChunk(tc.callID, tc.callName, tc.arguments, ports.FinishToolCalls),
				},
				[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
			)
			svc, _, _ := setupWithOptions(t, model, app.WithTools(app.NewToolRegistry(tool)))
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "hi",
			})
			require.NoError(t, err)
			events := collect(t, stream)

			require.Equal(t, []app.ReplyEventKind{
				app.ReplyStarted, app.ReplyToolCall, app.ReplyToolCall, app.ReplyDelta, app.ReplyDone,
			}, kinds(events))
			require.Len(t, *requests, 2)

			running := events[1].ToolCall
			require.NotNil(t, running)
			require.Equal(t, tc.wantID, running.ID)
			require.Equal(t, domain.ToolCallRunning, running.Status)
			require.Equal(t, tc.callName, running.Name)
			require.Equal(t, tc.arguments, running.Arguments)
			require.Empty(t, running.Result)
			require.Zero(t, running.Duration)

			final := events[2].ToolCall
			require.NotNil(t, final)
			require.Equal(t, tc.wantID, final.ID)
			require.Equal(t, tc.wantStatus, final.Status)
			require.Equal(t, tc.wantIsError, final.IsError)
			require.Equal(t, tc.callName, final.Name)
			require.Equal(t, tc.arguments, final.Arguments)
			if tc.wantResultContains == "" {
				require.Equal(t, `{"ok":true}`, final.Result)
			} else {
				require.Contains(t, final.Result, tc.wantResultContains)
			}

			conv, err := svc.GetConversation(context.Background(), id)
			require.NoError(t, err)
			messages := conv.Messages()
			require.Len(t, messages, 2)
			records := messages[1].ToolCalls()
			require.Len(t, records, 1)
			require.Equal(t, *final, records[0])
		})
	}
}

func TestSendMessageToolCallDurationRecorded(t *testing.T) {
	step := 250 * time.Millisecond
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "custom",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	model, _ := newRequestsRecorder(
		[]ports.ChatChunk{scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls)},
		[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
	)
	svc, _, _ := setupWithOptions(
		t,
		model,
		app.WithClock(steppingClock(step)),
		app.WithTools(app.NewToolRegistry(tool)),
	)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	_ = collect(t, stream)

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	records := conv.Messages()[1].ToolCalls()
	require.Len(t, records, 1)
	require.Equal(t, step, records[0].Duration)
}

func TestSendMessageMultipleToolCallRecordsKeepOrder(t *testing.T) {
	tool := &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "echo",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(_ context.Context, call ports.ToolCall) (app.ToolResult, error) {
			return app.ToolResult{Content: call.Arguments}, nil
		},
	}
	model, _ := newRequestsRecorder(
		[]ports.ChatChunk{
			{ToolCalls: []ports.ToolCallDelta{
				{Index: 0, ID: "call_a", Name: "echo", ArgumentsDelta: `{"v":`},
				{Index: 1, ID: "call_b", Name: "echo", ArgumentsDelta: `{"v":`},
			}},
			{ToolCalls: []ports.ToolCallDelta{{Index: 0, ArgumentsDelta: `"one"}`}}},
			{ToolCalls: []ports.ToolCallDelta{{Index: 1, ArgumentsDelta: `"two"}`}}},
			{FinishReason: ports.FinishToolCalls},
		},
		[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
	)
	svc, _, _ := setupWithOptions(t, model, app.WithTools(app.NewToolRegistry(tool)))
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)

	var recorded []struct {
		id     string
		status domain.ToolCallStatus
	}
	for _, ev := range events {
		if ev.Kind == app.ReplyToolCall {
			require.NotNil(t, ev.ToolCall)
			recorded = append(recorded, struct {
				id     string
				status domain.ToolCallStatus
			}{id: ev.ToolCall.ID, status: ev.ToolCall.Status})
		}
	}
	require.Equal(t, []struct {
		id     string
		status domain.ToolCallStatus
	}{
		{id: "call_a", status: domain.ToolCallRunning},
		{id: "call_a", status: domain.ToolCallCompleted},
		{id: "call_b", status: domain.ToolCallRunning},
		{id: "call_b", status: domain.ToolCallCompleted},
	}, recorded)

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	records := conv.Messages()[1].ToolCalls()
	require.Len(t, records, 2)
	require.Equal(t, "call_a", records[0].ID)
	require.Equal(t, `{"v":"one"}`, records[0].Result)
	require.Equal(t, "call_b", records[1].ID)
	require.Equal(t, `{"v":"two"}`, records[1].Result)
}

func TestSendMessageToolStartSaveFailureFinalizesRunningCall(t *testing.T) {
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "custom",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	model, _ := newRequestsRecorder(
		[]ports.ChatChunk{scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls)},
		[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setupWithOptions(t, model, app.WithTools(app.NewToolRegistry(tool)))
	id := createConversation(t, svc)

	saveErr := errors.New("disk full")
	var failed atomic.Bool
	store.setSaveHook(func(c *domain.Conversation) error {
		if !hasAssistantToolCalls(c) || failed.Load() {
			return nil
		}
		if failed.CompareAndSwap(false, true) {
			return saveErr
		}
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyToolCall, app.ReplyFailed}, kinds(events))
	require.ErrorIs(t, events[2].Err, saveErr)
	require.NotNil(t, events[1].ToolCall)
	require.Equal(t, domain.ToolCallFailed, events[1].ToolCall.Status)
	require.True(t, events[1].ToolCall.IsError)

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	messages := stored.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageFailed, messages[1].Status())
	records := messages[1].ToolCalls()
	require.Len(t, records, 1)
	require.Equal(t, domain.ToolCallFailed, records[0].Status)
	require.True(t, records[0].IsError)
}

func hasAssistantToolCalls(conv *domain.Conversation) bool {
	for _, m := range conv.Messages() {
		if m.Role() == domain.RoleAssistant && len(m.ToolCalls()) > 0 {
			return true
		}
	}
	return false
}

func hasRunningToolCall(conv *domain.Conversation) bool {
	for _, m := range conv.Messages() {
		if m.Role() != domain.RoleAssistant {
			continue
		}
		for _, rec := range m.ToolCalls() {
			if rec.Status == domain.ToolCallRunning {
				return true
			}
		}
	}
	return false
}

func TestSendMessageHistoryReasoningReplay(t *testing.T) {
	tests := []struct {
		name  string
		prefs *fakeReplyPreferences
		want  string
	}{
		{name: "no preferences defaults to preserve", prefs: nil, want: "plan"},
		{name: "preserve enabled", prefs: &fakeReplyPreferences{preserve: true}, want: "plan"},
		{name: "preserve disabled", prefs: &fakeReplyPreferences{preserve: false}, want: ""},
		{
			name:  "read error defaults to preserve",
			prefs: &fakeReplyPreferences{err: errors.New("read failed")},
			want:  "plan",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var (
				mu       sync.Mutex
				requests []ports.ChatRequest
			)
			turn := 0
			model := &fakeChatModel{streamFn: func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
				mu.Lock()
				requests = append(requests, req)
				turn++
				current := turn
				mu.Unlock()
				if current == 1 {
					return &scriptedStream{chunks: []ports.ChatChunk{
						{ReasoningDelta: "plan"},
						{TextDelta: "first"},
						{FinishReason: ports.FinishStop},
					}}, nil
				}
				return &scriptedStream{chunks: []ports.ChatChunk{
					{TextDelta: "second"},
					{FinishReason: ports.FinishStop},
				}}, nil
			}}
			opts := []app.Option{}
			if tc.prefs != nil {
				opts = append(opts, app.WithReplyPreferences(tc.prefs))
			}
			svc, _, _ := setupWithOptions(t, model, opts...)
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "one",
			})
			require.NoError(t, err)
			_ = collect(t, stream)

			stream, err = svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "two",
			})
			require.NoError(t, err)
			_ = collect(t, stream)

			mu.Lock()
			require.Len(t, requests, 2)
			history := append([]ports.ChatMessage(nil), requests[1].Messages...)
			mu.Unlock()
			require.Equal(t, []ports.ChatMessage{
				{Role: domain.RoleUser, Content: "one"},
				{Role: domain.RoleAssistant, Content: "first", ReasoningContent: tc.want},
				{Role: domain.RoleUser, Content: "two"},
			}, history)
			if tc.prefs != nil {
				require.Equal(t, int32(2), tc.prefs.calls.Load())
			}
		})
	}
}

func TestSendMessagePreserveThinkingChangeAppliesFromNextReply(t *testing.T) {
	prefs := &fakeReplyPreferences{preserve: true}
	var (
		mu       sync.Mutex
		requests []ports.ChatRequest
	)
	turn := 0
	model := &fakeChatModel{streamFn: func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
		mu.Lock()
		requests = append(requests, req)
		turn++
		current := turn
		mu.Unlock()
		if current == 1 {
			return &scriptedStream{chunks: []ports.ChatChunk{
				{ReasoningDelta: "plan"},
				{TextDelta: "first"},
				{FinishReason: ports.FinishStop},
			}}, nil
		}
		return &scriptedStream{chunks: []ports.ChatChunk{
			{TextDelta: "ok"},
			{FinishReason: ports.FinishStop},
		}}, nil
	}}
	svc, _, _ := setupWithOptions(t, model, app.WithReplyPreferences(prefs))
	id := createConversation(t, svc)

	send := func(text string) {
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
			ConversationID: id,
			Text:           text,
		})
		require.NoError(t, err)
		_ = collect(t, stream)
	}

	send("one")
	send("two")
	prefs.setPreserve(false)
	send("three")

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, requests, 3)
	findAssistant := func(req ports.ChatRequest) ports.ChatMessage {
		for _, msg := range req.Messages {
			if msg.Role == domain.RoleAssistant && msg.Content == "first" {
				return msg
			}
		}
		t.Fatal("first assistant message not found")
		return ports.ChatMessage{}
	}
	require.Equal(t, "plan", findAssistant(requests[1]).ReasoningContent)
	require.Empty(t, findAssistant(requests[2]).ReasoningContent)
	require.Equal(t, int32(3), prefs.calls.Load())
}

func TestSendMessageToolLoopReplaysRoundReasoning(t *testing.T) {
	tests := []struct {
		name  string
		prefs *fakeReplyPreferences
	}{
		{name: "preserve disabled", prefs: &fakeReplyPreferences{preserve: false}},
		{name: "preserve enabled", prefs: &fakeReplyPreferences{preserve: true}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tool := &fakeTool{definition: ports.ToolDefinition{
				Name:       "custom",
				Parameters: json.RawMessage(`{"type":"object"}`),
			}}
			model, requests := newRequestsRecorder(
				[]ports.ChatChunk{
					{ReasoningDelta: "need "},
					{ReasoningDelta: "tool"},
					scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
				},
				[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
			)
			svc, _, _ := setupWithOptions(
				t,
				model,
				app.WithReplyPreferences(tc.prefs),
				app.WithTools(app.NewToolRegistry(tool)),
			)
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "hi",
			})
			require.NoError(t, err)
			events := collect(t, stream)
			require.Equal(t, []app.ReplyEventKind{
				app.ReplyStarted,
				app.ReplyReasoning,
				app.ReplyReasoning,
				app.ReplyToolCall,
				app.ReplyToolCall,
				app.ReplyDelta,
				app.ReplyDone,
			}, kinds(events))

			require.Len(t, *requests, 2)
			history := (*requests)[1].Messages
			require.Len(t, history, 3)
			assistant := history[1]
			require.Equal(t, domain.RoleAssistant, assistant.Role)
			require.Equal(t, "need tool", assistant.ReasoningContent)
			require.Len(t, assistant.ToolCalls, 1)

			conv, err := svc.GetConversation(context.Background(), id)
			require.NoError(t, err)
			require.Equal(t, "need tool", conv.Messages()[1].Reasoning())
		})
	}
}

func TestSendMessageCancelReconcileEmitsFinalToolSnapshot(t *testing.T) {
	toolStarted := make(chan struct{})
	tool := &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "custom",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(ctx context.Context, _ ports.ToolCall) (app.ToolResult, error) {
			close(toolStarted)
			<-ctx.Done()
			return app.ToolResult{}, ctx.Err()
		},
	}
	roundStream := &scriptedStream{chunks: []ports.ChatChunk{
		scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
	}}
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return roundStream, nil
	}}
	svc, store, _ := setupWithOptions(t, model, app.WithTools(app.NewToolRegistry(tool)))
	id := createConversation(t, svc)

	var reconcileFailed atomic.Bool
	store.setSaveHook(func(c *domain.Conversation) error {
		if hasAssistantStatus(c, domain.MessageCancelled) && reconcileFailed.CompareAndSwap(false, true) {
			return errors.New("transient terminal save failure")
		}
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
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

	events := collect(t, stream)
	require.True(t, reconcileFailed.Load())
	require.Equal(t, []app.ReplyEventKind{app.ReplyToolCall, app.ReplyToolCall, app.ReplyCancelled}, kinds(events))
	require.Equal(t, domain.ToolCallRunning, events[0].ToolCall.Status)
	require.Equal(t, domain.ToolCallCancelled, events[1].ToolCall.Status)
	require.False(t, events[1].ToolCall.IsError)

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	records := stored.Messages()[1].ToolCalls()
	require.Len(t, records, 1)
	require.Equal(t, domain.ToolCallCancelled, records[0].Status)
}

func TestSendMessageCancelWhileToolSnapshotBlocked(t *testing.T) {
	sideEvents := make([]app.ReplyEvent, 0, 5)
	for range 5 {
		sideEvents = append(sideEvents, app.ReplyEvent{
			Kind:           app.ReplyConversationCreated,
			ConversationID: "conv_side",
			Title:          "Side",
		})
	}
	var executed atomic.Int32
	tool := &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "custom",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(_ context.Context, call ports.ToolCall) (app.ToolResult, error) {
			executed.Add(1)
			if call.ID == "call_1" {
				return app.ToolResult{Content: `{"ok":true}`, Events: sideEvents}, nil
			}
			return app.ToolResult{Content: `{"late":true}`}, nil
		},
	}
	roundStream := &scriptedStream{chunks: []ports.ChatChunk{{
		ToolCalls: []ports.ToolCallDelta{
			{Index: 0, ID: "call_1", Name: "custom", ArgumentsDelta: `{}`},
			{Index: 1, ID: "call_2", Name: "custom", ArgumentsDelta: `{}`},
		},
		FinishReason: ports.FinishToolCalls,
	}}}
	streamCalls := 0
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		streamCalls++
		return roundStream, nil
	}}
	svc, store, _ := setupWithOptions(t, model, app.WithTools(app.NewToolRegistry(tool)))
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)

	// The stream queue fills after call_1; call_2 starts and its running
	// snapshot blocks on the full queue.
	require.Eventually(t, func() bool {
		conv, getErr := store.Get(context.Background(), id)
		if getErr != nil || len(conv.Messages()) != 2 {
			return false
		}
		calls := conv.Messages()[1].ToolCalls()
		return len(calls) == 2 &&
			calls[0].Status == domain.ToolCallCompleted &&
			calls[1].Status == domain.ToolCallRunning
	}, 2*time.Second, time.Millisecond)

	require.NoError(t, stream.Close())
	// Wait for the cancelled generation to settle before draining so the
	// queue stays full while the terminal snapshots are emitted.
	require.Eventually(t, func() bool {
		conv, getErr := store.Get(context.Background(), id)
		if getErr != nil || len(conv.Messages()) != 2 {
			return false
		}
		msg := conv.Messages()[1]
		calls := msg.ToolCalls()
		return msg.Status() == domain.MessageCancelled &&
			len(calls) == 2 &&
			calls[1].Status == domain.ToolCallCancelled
	}, 2*time.Second, time.Millisecond)

	events := collect(t, stream)

	require.Equal(t, int32(1), executed.Load())
	require.Equal(t, 1, streamCalls)
	require.NotEmpty(t, events)
	// The ordinary buffer plus the critical final snapshot and terminal event.
	require.LessOrEqual(t, len(events), streamBuffer+2)
	require.Equal(t, app.ReplyCancelled, events[len(events)-1].Kind)

	var final *domain.ToolCallRecord
	for i := range events {
		rec := events[i].ToolCall
		if events[i].Kind == app.ReplyToolCall && rec != nil &&
			rec.ID == "call_2" && rec.Status == domain.ToolCallCancelled {
			cp := *rec
			final = &cp
		}
	}
	require.NotNil(t, final, "final cancelled tool snapshot dropped by backpressure")
}

func TestSendMessageToolCallIDNormalization(t *testing.T) {
	tests := []struct {
		name        string
		providerIDs []string
		wantRecords []string
		wantWireIDs []string
	}{
		{
			name:        "missing provider id is synthesized",
			providerIDs: []string{""},
			wantRecords: []string{"tc_1"},
			wantWireIDs: []string{"tc_1"},
		},
		{
			name:        "repeated provider id across rounds",
			providerIDs: []string{"call_1", "call_1"},
			wantRecords: []string{"call_1", "call_1_2"},
			wantWireIDs: []string{"call_1", "call_1"},
		},
		{
			name:        "provider id collides with synthesized id",
			providerIDs: []string{"", "tc_1"},
			wantRecords: []string{"tc_1", "tc_1_2"},
			wantWireIDs: []string{"tc_1", "tc_1"},
		},
		{
			name:        "synthesized id skips provider ids",
			providerIDs: []string{"tc_2", ""},
			wantRecords: []string{"tc_2", "tc_3"},
			wantWireIDs: []string{"tc_2", "tc_3"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tool := &fakeTool{definition: ports.ToolDefinition{
				Name:       "custom",
				Parameters: json.RawMessage(`{"type":"object"}`),
			}}
			rounds := make([][]ports.ChatChunk, 0, len(tc.providerIDs))
			for _, providerID := range tc.providerIDs {
				rounds = append(rounds, []ports.ChatChunk{
					scriptedToolCallChunk(providerID, "custom", `{}`, ports.FinishToolCalls),
				})
			}
			model, requests := newRequestsRecorder(rounds...)
			svc, _, _ := setupWithOptions(t, model, app.WithTools(app.NewToolRegistry(tool)))
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "hi",
			})
			require.NoError(t, err)
			_ = collect(t, stream)

			conv, err := svc.GetConversation(context.Background(), id)
			require.NoError(t, err)
			records := conv.Messages()[1].ToolCalls()
			recordIDs := make([]string, 0, len(records))
			for _, rec := range records {
				recordIDs = append(recordIDs, rec.ID)
			}
			require.Equal(t, tc.wantRecords, recordIDs)

			require.Len(t, *requests, len(tc.wantWireIDs)+1)
			for i, wantWire := range tc.wantWireIDs {
				messages := (*requests)[i+1].Messages
				require.GreaterOrEqual(t, len(messages), 2)
				assistantMsg := messages[len(messages)-2]
				require.Equal(t, domain.RoleAssistant, assistantMsg.Role)
				require.Len(t, assistantMsg.ToolCalls, 1)
				require.Equal(t, wantWire, assistantMsg.ToolCalls[0].ID)
				toolMsg := messages[len(messages)-1]
				require.Equal(t, domain.RoleTool, toolMsg.Role)
				require.Equal(t, wantWire, toolMsg.ToolCallID)
			}
		})
	}
}

func TestSendMessageSameRoundToolCallIDsAreUnique(t *testing.T) {
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "custom",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{{
			ToolCalls: []ports.ToolCallDelta{
				{Index: 0, ID: "", Name: "custom", ArgumentsDelta: `{}`},
				{Index: 1, ID: "tc_1", Name: "custom", ArgumentsDelta: `{}`},
			},
			FinishReason: ports.FinishToolCalls,
		}},
		[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
	)
	svc, _, _ := setupWithOptions(t, model, app.WithTools(app.NewToolRegistry(tool)))
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: id,
		Text:           "hi",
	})
	require.NoError(t, err)
	_ = collect(t, stream)

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	records := conv.Messages()[1].ToolCalls()
	require.Len(t, records, 2)
	require.Equal(t, "tc_2", records[0].ID, "synthesized id must skip the round's reserved provider id")
	require.Equal(t, "tc_1", records[1].ID)

	require.Len(t, *requests, 2)
	messages := (*requests)[1].Messages
	require.Len(t, messages, 4)
	assistantMsg := messages[1]
	require.Equal(t, domain.RoleAssistant, assistantMsg.Role)
	require.Len(t, assistantMsg.ToolCalls, 2)
	require.Equal(t, "tc_2", assistantMsg.ToolCalls[0].ID)
	require.Equal(t, "tc_1", assistantMsg.ToolCalls[1].ID)
	require.Equal(t, domain.RoleTool, messages[2].Role)
	require.Equal(t, "tc_2", messages[2].ToolCallID)
	require.Equal(t, domain.RoleTool, messages[3].Role)
	require.Equal(t, "tc_1", messages[3].ToolCallID)
}

func TestSendMessageFailureSaveAndReconcileFailureEmitsLocalFinalToolSnapshot(t *testing.T) {
	toolStarted := make(chan struct{})
	releaseTool := make(chan struct{})
	tool := &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "custom",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(_ context.Context, _ ports.ToolCall) (app.ToolResult, error) {
			close(toolStarted)
			<-releaseTool
			return app.ToolResult{Content: `{"ok":true}`}, nil
		},
	}
	model, _ := newRequestsRecorder(
		[]ports.ChatChunk{scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls)},
		[]ports.ChatChunk{{TextDelta: "unreachable", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setupWithOptions(t, model, app.WithTools(app.NewToolRegistry(tool)))
	id := createConversation(t, svc)

	// Fail every save after the tool call started, so the finish save, the
	// failed-reply save and the reconciliation save all fail.
	saveErr := errors.New("store unavailable")
	store.setSaveHook(func(c *domain.Conversation) error {
		if hasAssistantToolCalls(c) && !hasRunningToolCall(c) {
			return saveErr
		}
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)

	select {
	case <-toolStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("tool did not start")
	}
	running, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyToolCall, running.Kind)
	require.NotNil(t, running.ToolCall)
	require.Equal(t, domain.ToolCallRunning, running.ToolCall.Status)
	close(releaseTool)

	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyToolCall, app.ReplyFailed}, kinds(events))
	final := events[0].ToolCall
	require.NotNil(t, final)
	require.Equal(t, "call_1", final.ID)
	require.Equal(t, domain.ToolCallCompleted, final.Status)
	require.Equal(t, `{"ok":true}`, final.Result)
	require.ErrorIs(t, events[1].Err, saveErr)

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	require.Equal(t, domain.MessageStreaming, stored.Messages()[1].Status())
}

func TestSendMessageReasoningLiveDeltaMatchesLatchedStorage(t *testing.T) {
	prefix := strings.Repeat("a", domain.MaxReasoningBytes-3)
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &scriptedStream{chunks: []ports.ChatChunk{
			{ReasoningDelta: prefix},
			{ReasoningDelta: "éé"},
			{ReasoningDelta: "tail"},
			{TextDelta: "ok", FinishReason: ports.FinishStop},
		}}, nil
	}}
	svc, _, _ := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted, app.ReplyReasoning, app.ReplyReasoning, app.ReplyDelta, app.ReplyDone,
	}, kinds(events))
	require.Equal(t, prefix, events[1].Reasoning)
	require.Equal(t, "é", events[2].Reasoning)

	var live strings.Builder
	for _, ev := range events {
		if ev.Kind == app.ReplyReasoning {
			live.WriteString(ev.Reasoning)
		}
	}
	require.Equal(t, prefix+"é", live.String())

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	require.Equal(t, live.String(), conv.Messages()[1].Reasoning())
}

func TestSendMessageReasoningReplayKeepsProviderStreamWhenClipped(t *testing.T) {
	prefix := strings.Repeat("a", domain.MaxReasoningBytes-3)
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "custom",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			{ReasoningDelta: prefix},
			{ReasoningDelta: "éé"},
			{ReasoningDelta: "tail"},
			scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
	)
	svc, _, _ := setupWithOptions(t, model, app.WithTools(app.NewToolRegistry(tool)))
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: id,
		Text:           "hi",
	})
	require.NoError(t, err)
	_ = collect(t, stream)

	require.Len(t, *requests, 2)
	history := (*requests)[1].Messages
	require.Len(t, history, 3)
	require.Equal(t, prefix+"éétail", history[1].ReasoningContent)
}
