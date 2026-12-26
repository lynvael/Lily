package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

func TestTerminalCancellationBeforeFailedClaimWins(t *testing.T) {
	tests := []struct {
		name           string
		chunks         []ports.ChatChunk
		streamErr      error
		wantKinds      []app.ReplyEventKind
		wantStepFailed bool
		wantOutcome    domain.UsageOutcome
	}{
		{
			name:           "stream error after delta",
			chunks:         []ports.ChatChunk{{TextDelta: "partial"}},
			streamErr:      errors.New("provider boom"),
			wantKinds:      []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyCancelled},
			wantStepFailed: true,
			wantOutcome:    domain.UsageOutcomeFailed,
		},
		{
			name: "tool calls without tool_calls finish reason",
			chunks: []ports.ChatChunk{{ToolCalls: []ports.ToolCallDelta{{
				Index: 0, ID: "call_1", Name: "custom", ArgumentsDelta: `{}`,
			}}}},
			wantKinds:      []app.ReplyEventKind{app.ReplyStarted, app.ReplyCancelled},
			wantStepFailed: false,
			wantOutcome:    domain.UsageOutcomeOK,
		},
		{
			name:           "tool_calls finish without calls",
			chunks:         []ports.ChatChunk{{FinishReason: ports.FinishToolCalls}},
			wantKinds:      []app.ReplyEventKind{app.ReplyStarted, app.ReplyCancelled},
			wantStepFailed: false,
			wantOutcome:    domain.UsageOutcomeOK,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			recorder := &recordingUsageRecorder{}
			model := &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
				return &scriptedStream{chunks: tc.chunks, err: tc.streamErr}, nil
			}}
			svc, store, _ := setupWithOptions(
				t,
				model,
				app.WithClock(steppingClock(time.Millisecond)),
				app.WithUsageRecorder(recorder),
			)
			id := createConversation(t, svc)

			claimReached := make(chan struct{})
			release := make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() {
				releaseOnce.Do(func() { close(release) })
			}
			t.Cleanup(unblock)
			app.SetBeforeTerminalClaimHookForTest(svc, func() {
				close(claimReached)
				<-release
			})

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "hi",
			})
			require.NoError(t, err)
			select {
			case <-claimReached:
			case <-time.After(5 * time.Second):
				t.Fatal("generation did not reach the terminal claim")
			}
			require.NoError(t, stream.Close())
			unblock()

			events := collect(t, stream)
			require.Equal(t, tc.wantKinds, kinds(events))
			terminal := events[len(events)-1]
			require.Equal(t, app.ReplyCancelled, terminal.Kind)
			require.NotNil(t, terminal.Stats)
			require.Len(t, terminal.Stats.Steps, 1)
			require.Equal(t, tc.wantStepFailed, terminal.Stats.Steps[0].Failed)

			stored, err := store.Get(context.Background(), id)
			require.NoError(t, err)
			messages := stored.Messages()
			require.Len(t, messages, 2)
			require.Equal(t, domain.MessageCancelled, messages[1].Status())
			require.Equal(t, terminal.Stats, messages[1].Stats())

			calls := recorder.snapshot()
			require.Len(t, calls, 1)
			require.Len(t, calls[0].entries, 1)
			require.Equal(t, tc.wantOutcome, calls[0].entries[0].Outcome)
		})
	}
}

func TestCancelSaveAndReconcileFailureEmitsLocalFinalToolSnapshot(t *testing.T) {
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
	recorder := &recordingUsageRecorder{}
	svc, store, _ := setupWithOptions(
		t,
		model,
		app.WithClock(steppingClock(time.Millisecond)),
		app.WithUsageRecorder(recorder),
		app.WithTools(app.NewToolRegistry(tool)),
	)
	id := createConversation(t, svc)

	saveErr := errors.New("store unavailable")
	store.setSaveHook(func(c *domain.Conversation) error {
		if hasAssistantStatus(c, domain.MessageCancelled) {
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
	require.NoError(t, stream.Close())

	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyFailed,
	}, kinds(events))
	require.Equal(t, domain.ToolCallRunning, events[0].ToolCall.Status)
	require.Equal(t, domain.ToolCallCancelled, events[1].ToolCall.Status)
	require.False(t, events[1].ToolCall.IsError)
	require.ErrorIs(t, events[2].Err, saveErr)
	require.NotNil(t, events[2].Stats)
	require.Len(t, events[2].Stats.Steps, 2)
	require.False(t, events[2].Stats.Steps[0].Failed)
	require.True(t, events[2].Stats.Steps[1].Failed)

	calls := recorder.snapshot()
	require.Len(t, calls, 1)
	require.Len(t, calls[0].entries, 2)
	require.Equal(t, domain.UsageOutcomeOK, calls[0].entries[0].Outcome)
	require.Equal(t, domain.UsageOutcomeCancelled, calls[0].entries[1].Outcome)

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	messages := stored.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageStreaming, messages[1].Status())
	records := messages[1].ToolCalls()
	require.Len(t, records, 1)
	require.Equal(t, domain.ToolCallRunning, records[0].Status)
}
