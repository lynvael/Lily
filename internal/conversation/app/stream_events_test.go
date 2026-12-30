package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

const streamBuffer = 8

func sendAndCollectAsync(t *testing.T, svc *app.Service, text string) <-chan []app.ReplyEvent {
	t.Helper()
	done := make(chan []app.ReplyEvent, 1)
	go func() {
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: text})
		if err != nil {
			t.Errorf("SendMessage: %v", err)
			close(done)
			return
		}
		events, err := collectEvents(stream)
		if err != nil {
			t.Errorf("collect: %v", err)
			close(done)
			return
		}
		done <- events
	}()
	return done
}

func waitCollected(t *testing.T, done <-chan []app.ReplyEvent) []app.ReplyEvent {
	t.Helper()
	select {
	case events, ok := <-done:
		if !ok {
			t.Fatal("SendMessage failed")
		}
		return events
	case <-time.After(5 * time.Second):
		t.Fatal("SendMessage blocked after stream cancellation")
		return nil
	}
}

func TestReplyStreamCloseWithoutReadingReleasesDialogue(t *testing.T) {
	var calls atomic.Int32
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		if calls.Add(1) == 1 {
			return newBlockingStream(ctx), nil
		}
		return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "next", FinishReason: ports.FinishStop}}}, nil
	}}
	svc, repo, _ := setup(t, model)
	first, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	require.NoError(t, first.Close())
	waitRepoActiveEmpty(t, repo)

	events := waitCollected(t, sendAndCollectAsync(t, svc, "again"))
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyDone}, kinds(events))

	firstEvents := collect(first)
	require.NotEmpty(t, firstEvents)
	require.Equal(t, app.ReplyCancelled, firstEvents[len(firstEvents)-1].Kind)

	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 4)
	require.Equal(t, domain.MessageCancelled, msgs[1].message.Status())
	require.Equal(t, domain.MessageCompleted, msgs[3].message.Status())
	require.Equal(t, "next", msgs[3].message.Text())
}

func TestReplyStreamCloseWithReadingDeliversTerminal(t *testing.T) {
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return newBlockingStream(ctx), nil
	}}
	svc, _, _ := setup(t, model)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)

	require.NoError(t, stream.Close())
	ev, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyCancelled, ev.Kind)
	require.Equal(t, started.MessageID, ev.MessageID)
	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
}

func TestReplyStreamCancelWhileEmitBlocked(t *testing.T) {
	tests := []struct {
		name   string
		cancel func(svc *app.Service, repo *memRepo, stream app.ReplyStream) error
	}{
		{
			name: "stream close",
			cancel: func(_ *app.Service, _ *memRepo, stream app.ReplyStream) error {
				return stream.Close()
			},
		},
		{
			name: "cancel reply",
			cancel: func(svc *app.Service, repo *memRepo, _ app.ReplyStream) error {
				return svc.CancelReply(context.Background(), repo.active())
			},
		},
		{
			name: "shutdown",
			cancel: func(svc *app.Service, _ *memRepo, _ app.ReplyStream) error {
				return svc.Shutdown(context.Background())
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			const chunks = 64
			var calls atomic.Int32
			model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
				if calls.Add(1) > 1 {
					return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "next", FinishReason: ports.FinishStop}}}, nil
				}
				stream := &scriptedStream{chunks: make([]ports.ChatChunk, 0, chunks+1)}
				for range chunks {
					stream.chunks = append(stream.chunks, ports.ChatChunk{TextDelta: "x"})
				}
				stream.chunks = append(stream.chunks, ports.ChatChunk{FinishReason: ports.FinishStop})
				stream.setContext(ctx)
				return stream, nil
			}}
			svc, repo, _ := setup(t, model)
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
			require.NoError(t, err)

			require.Eventually(t, func() bool {
				msgs := repo.snapshotMessages()
				if len(msgs) != 2 {
					return false
				}
				return len(msgs[1].message.Text()) >= streamBuffer
			}, 2*time.Second, time.Millisecond)

			require.NoError(t, tc.cancel(svc, repo, stream))

			if tc.name == "shutdown" {
				drained := collect(stream)
				require.NotEmpty(t, drained)
				require.Equal(t, app.ReplyCancelled, drained[len(drained)-1].Kind)
				return
			}

			waitRepoActiveEmpty(t, repo)
			events := waitCollected(t, sendAndCollectAsync(t, svc, "again"))
			require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyDone}, kinds(events))

			drained := collect(stream)
			require.NotEmpty(t, drained)
			require.Equal(t, app.ReplyCancelled, drained[len(drained)-1].Kind)

			msgs := repo.snapshotMessages()
			require.Len(t, msgs, 4)
			require.Equal(t, domain.MessageCancelled, msgs[1].message.Status())
			require.Equal(t, domain.MessageCompleted, msgs[3].message.Status())
		})
	}
}

func TestReplyStreamCloseDropsNonTerminalWhenFull(t *testing.T) {
	first := &ignoreCancelStream{chunks: []ports.ChatChunk{
		{TextDelta: "1"}, {TextDelta: "2"}, {TextDelta: "3"}, {TextDelta: "4"},
		{TextDelta: "5"}, {TextDelta: "6"}, {TextDelta: "7"}, {TextDelta: "8"},
		{TextDelta: "9"}, {TextDelta: "10"}, {TextDelta: "11"}, {TextDelta: "12"},
		{FinishReason: ports.FinishStop},
	}}
	var calls atomic.Int32
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		if calls.Add(1) == 1 {
			return first, nil
		}
		return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "next", FinishReason: ports.FinishStop}}}, nil
	}}
	svc, repo, _ := setup(t, model)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	require.NoError(t, stream.Close())
	waitRepoActiveEmpty(t, repo)

	events := waitCollected(t, sendAndCollectAsync(t, svc, "again"))
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyDone}, kinds(events))

	drained := collect(stream)
	require.NotEmpty(t, drained)
	require.LessOrEqual(t, len(drained), streamBuffer+1)
	last := drained[len(drained)-1]
	require.Contains(t, []app.ReplyEventKind{app.ReplyDone, app.ReplyCancelled}, last.Kind)
}

func TestSendMessageCancelWhileFinalToolSnapshotBlocked(t *testing.T) {
	tests := []struct {
		name   string
		cancel func(svc *app.Service, repo *memRepo, stream app.ReplyStream) error
	}{
		{
			name: "stream close",
			cancel: func(_ *app.Service, _ *memRepo, stream app.ReplyStream) error {
				return stream.Close()
			},
		},
		{
			name: "cancel reply",
			cancel: func(svc *app.Service, repo *memRepo, _ app.ReplyStream) error {
				return svc.CancelReply(context.Background(), repo.active())
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sideEvents := make([]app.ReplyEvent, 0, 6)
			for i := range 6 {
				sideEvents = append(sideEvents, app.ReplyEvent{
					Kind: app.ReplyEventKind(fmt.Sprintf("notice_%d", i)),
				})
			}
			var executed atomic.Int32
			tool := &fakeTool{
				definition: ports.ToolDefinition{
					Name:       "custom",
					Parameters: json.RawMessage(`{"type":"object"}`),
				},
				execute: func(_ context.Context, _ ports.ToolCall) (testToolResult, error) {
					executed.Add(1)
					return testToolResult{Content: `{"ok":true}`, Events: sideEvents}, nil
				},
			}
			roundStream := &scriptedStream{chunks: []ports.ChatChunk{
				scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
			}}
			streamCalls := 0
			model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
				streamCalls++
				if streamCalls == 1 {
					return roundStream, nil
				}
				return &scriptedStream{chunks: []ports.ChatChunk{
					{TextDelta: "late", FinishReason: ports.FinishStop},
				}}, nil
			}}
			svc, repo, _ := setupWithTools(t, model, newTestToolRegistry(tool))
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
			require.NoError(t, err)

			require.Eventually(t, func() bool {
				msgs := repo.snapshotMessages()
				if len(msgs) != 2 {
					return false
				}
				calls := msgs[1].message.ToolCalls()
				return len(calls) == 1 && calls[0].Status == domain.ToolCallCompleted
			}, 2*time.Second, time.Millisecond)

			require.NoError(t, tc.cancel(svc, repo, stream))

			events := collect(stream)
			require.Equal(t, int32(1), executed.Load())
			wantKinds := []app.ReplyEventKind{
				app.ReplyStarted,
				app.ReplyToolCall,
				app.ReplyEventKind("notice_0"),
				app.ReplyEventKind("notice_1"),
				app.ReplyEventKind("notice_2"),
				app.ReplyEventKind("notice_3"),
				app.ReplyEventKind("notice_4"),
				app.ReplyEventKind("notice_5"),
				app.ReplyToolCall,
				app.ReplyCancelled,
			}
			require.Equal(t, wantKinds, kinds(events))
			require.Equal(t, domain.ToolCallRunning, events[1].ToolCall.Status)
			final := events[len(events)-2].ToolCall
			require.NotNil(t, final)
			require.Equal(t, "call_1", final.ID)
			require.Equal(t, domain.ToolCallCompleted, final.Status)
			require.Equal(t, `{"ok":true}`, final.Result)
		})
	}
}

func TestReplyStreamCancelPreservesQueuedDeltasAndFinalToolSnapshot(t *testing.T) {
	tests := []struct {
		name   string
		cancel func(svc *app.Service, repo *memRepo, stream app.ReplyStream) error
	}{
		{
			name: "stream close",
			cancel: func(_ *app.Service, _ *memRepo, stream app.ReplyStream) error {
				return stream.Close()
			},
		},
		{
			name: "cancel reply",
			cancel: func(svc *app.Service, repo *memRepo, _ app.ReplyStream) error {
				return svc.CancelReply(context.Background(), repo.active())
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var executed atomic.Int32
			tool := &fakeTool{
				definition: ports.ToolDefinition{
					Name:       "custom",
					Parameters: json.RawMessage(`{"type":"object"}`),
				},
				execute: func(_ context.Context, _ ports.ToolCall) (testToolResult, error) {
					executed.Add(1)
					return testToolResult{Content: `{"ok":true}`}, nil
				},
			}
			roundStream := &scriptedStream{chunks: []ports.ChatChunk{
				{ReasoningDelta: "r1"},
				{ReasoningDelta: "r2"},
				{ReasoningDelta: "r3"},
				{TextDelta: "t1"},
				{TextDelta: "t2"},
				{TextDelta: "t3"},
				{TextDelta: "t4"},
				{
					ToolCalls: []ports.ToolCallDelta{{
						Index: 0, ID: "call_1", Name: "custom", ArgumentsDelta: `{}`,
					}},
					FinishReason: ports.FinishToolCalls,
				},
			}}
			streamCalls := 0
			model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
				streamCalls++
				if streamCalls == 1 {
					return roundStream, nil
				}
				return &scriptedStream{chunks: []ports.ChatChunk{
					{TextDelta: "late", FinishReason: ports.FinishStop},
				}}, nil
			}}
			svc, repo, _ := setupWithTools(t, model, newTestToolRegistry(tool))
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
			require.NoError(t, err)

			require.Eventually(t, func() bool {
				msgs := repo.snapshotMessages()
				if len(msgs) != 2 {
					return false
				}
				return len(msgs[1].message.ToolCalls()) == 1
			}, 2*time.Second, time.Millisecond)

			require.NoError(t, tc.cancel(svc, repo, stream))
			require.Eventually(t, func() bool {
				msgs := repo.snapshotMessages()
				if len(msgs) != 2 {
					return false
				}
				msg := msgs[1].message
				return msg.Status() == domain.MessageCancelled && len(msg.ToolCalls()) == 1
			}, 2*time.Second, time.Millisecond)

			events := collect(stream)
			require.Equal(t, int32(0), executed.Load())
			require.Equal(t, []app.ReplyEventKind{
				app.ReplyStarted,
				app.ReplyReasoning,
				app.ReplyReasoning,
				app.ReplyReasoning,
				app.ReplyDelta,
				app.ReplyDelta,
				app.ReplyDelta,
				app.ReplyDelta,
				app.ReplyToolCall,
				app.ReplyCancelled,
			}, kinds(events))

			var reasoning, text []string
			for _, ev := range events {
				switch ev.Kind {
				case app.ReplyReasoning:
					reasoning = append(reasoning, ev.Reasoning)
				case app.ReplyDelta:
					text = append(text, ev.Delta)
				default:
				}
			}
			require.Equal(t, []string{"r1", "r2", "r3"}, reasoning)
			require.Equal(t, []string{"t1", "t2", "t3", "t4"}, text)
			final := events[len(events)-2].ToolCall
			require.NotNil(t, final)
			require.Equal(t, "call_1", final.ID)
			require.Equal(t, domain.ToolCallCancelled, final.Status)
		})
	}
}

func TestReplyStreamCancelStopsBeforeBufferedChunks(t *testing.T) {
	const rounds = 6
	chunks := make([]ports.ChatChunk, 0, rounds+1)
	for i := 1; i <= rounds; i++ {
		chunks = append(chunks, ports.ChatChunk{
			ReasoningDelta: fmt.Sprintf("r%d", i),
			TextDelta:      fmt.Sprintf("t%d", i),
		})
	}
	chunks = append(chunks, ports.ChatChunk{FinishReason: ports.FinishStop})
	var calls atomic.Int32
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		if calls.Add(1) == 1 {
			return &ignoreCancelStream{chunks: chunks}, nil
		}
		return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "next", FinishReason: ports.FinishStop}}}, nil
	}}
	svc, repo, _ := setup(t, model)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		msgs := repo.snapshotMessages()
		if len(msgs) != 2 {
			return false
		}
		return msgs[1].message.Text() == "t1t2t3t4"
	}, 2*time.Second, time.Millisecond)

	require.NoError(t, stream.Close())
	require.Eventually(t, func() bool {
		msgs := repo.snapshotMessages()
		if len(msgs) != 2 {
			return false
		}
		return msgs[1].message.Status() == domain.MessageCancelled
	}, 2*time.Second, time.Millisecond)

	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyReasoning, app.ReplyDelta,
		app.ReplyReasoning, app.ReplyDelta,
		app.ReplyReasoning, app.ReplyDelta,
		app.ReplyReasoning,
		app.ReplyCancelled,
	}, kinds(events))
	var reasoning, text []string
	for _, ev := range events {
		switch ev.Kind {
		case app.ReplyReasoning:
			reasoning = append(reasoning, ev.Reasoning)
		case app.ReplyDelta:
			text = append(text, ev.Delta)
		default:
		}
	}
	require.Equal(t, []string{"r1", "r2", "r3", "r4"}, reasoning)
	require.Equal(t, []string{"t1", "t2", "t3"}, text)

	msgs := repo.snapshotMessages()
	require.Equal(t, domain.MessageCancelled, msgs[1].message.Status())
	require.Equal(t, "t1t2t3t4", msgs[1].message.Text())
}

func TestReplyStreamCancelBeforeEOFDoesNotComplete(t *testing.T) {
	modelStream := &eofAfterCancelStream{
		chunk:   ports.ChatChunk{TextDelta: "hello", FinishReason: ports.FinishStop},
		waiting: make(chan struct{}),
		release: make(chan struct{}),
	}
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return modelStream, nil
	}}
	svc, repo, _ := setup(t, model)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)

	select {
	case <-modelStream.waiting:
	case <-time.After(2 * time.Second):
		t.Fatal("generation did not reach the EOF wait")
	}
	require.NoError(t, stream.Close())
	close(modelStream.release)

	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyDelta,
		app.ReplyCancelled,
	}, kinds(events))

	msgs := repo.snapshotMessages()
	require.Equal(t, domain.MessageCancelled, msgs[1].message.Status())
}
