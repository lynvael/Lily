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

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

// streamBuffer must match the unexported eventBufferSize in stream.go;
// TestEventBufferSize guards that value.
const streamBuffer = 8

func sendAndCollectAsync(t *testing.T, svc *app.Service, id domain.ConversationID, text string) <-chan []app.ReplyEvent {
	t.Helper()
	done := make(chan []app.ReplyEvent, 1)
	go func() {
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: text})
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

func TestReplyStreamCloseWithoutReadingReleasesConversation(t *testing.T) {
	var calls atomic.Int32
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		if calls.Add(1) == 1 {
			return &blockingStream{ctx: ctx}, nil
		}
		return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "next", FinishReason: ports.FinishStop}}}, nil
	}}
	svc, store, _ := setup(t, model)
	id := createConversation(t, svc)

	first, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	require.NoError(t, first.Close())

	events := waitCollected(t, sendAndCollectAsync(t, svc, id, "again"))
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyDone}, kinds(events))

	// The cancelled stream still delivers its terminal event to a late reader.
	firstEvents := collect(t, first)
	require.NotEmpty(t, firstEvents)
	require.Equal(t, app.ReplyCancelled, firstEvents[len(firstEvents)-1].Kind)

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	messages := stored.Messages()
	require.Len(t, messages, 4)
	require.Equal(t, domain.MessageCancelled, messages[1].Status())
	require.Equal(t, domain.MessageCompleted, messages[3].Status())
	require.Equal(t, "next", messages[3].Text())
}

func TestReplyStreamCloseWithReadingDeliversTerminal(t *testing.T) {
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &blockingStream{ctx: ctx}, nil
	}}
	svc, _, _ := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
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
		cancel func(svc *app.Service, id domain.ConversationID, stream app.ReplyStream) error
	}{
		{
			name: "stream close",
			cancel: func(_ *app.Service, _ domain.ConversationID, stream app.ReplyStream) error {
				return stream.Close()
			},
		},
		{
			name: "cancel generation",
			cancel: func(svc *app.Service, id domain.ConversationID, _ app.ReplyStream) error {
				return svc.CancelGeneration(context.Background(), id)
			},
		},
		{
			name: "shutdown",
			cancel: func(svc *app.Service, _ domain.ConversationID, _ app.ReplyStream) error {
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
			svc, store, _ := setup(t, model)
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
			require.NoError(t, err)

			// We never read the stream; the emitter blocks once the buffer is full.
			require.Eventually(t, func() bool {
				stored, getErr := store.Get(context.Background(), id)
				if getErr != nil || len(stored.Messages()) != 2 {
					return false
				}
				return len(stored.Messages()[1].Text()) >= streamBuffer
			}, 2*time.Second, time.Millisecond)

			require.NoError(t, tc.cancel(svc, id, stream))

			if tc.name == "shutdown" {
				drained := collect(t, stream)
				require.NotEmpty(t, drained)
				require.Equal(t, app.ReplyCancelled, drained[len(drained)-1].Kind)
				return
			}

			events := waitCollected(t, sendAndCollectAsync(t, svc, id, "again"))
			require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyDone}, kinds(events))

			drained := collect(t, stream)
			require.NotEmpty(t, drained)
			require.Equal(t, app.ReplyCancelled, drained[len(drained)-1].Kind)

			stored, err := store.Get(context.Background(), id)
			require.NoError(t, err)
			messages := stored.Messages()
			require.Len(t, messages, 4)
			require.Equal(t, domain.MessageCancelled, messages[1].Status())
			require.Equal(t, domain.MessageCompleted, messages[3].Status())
		})
	}
}

func TestReplyStreamCloseDropsNonTerminalWhenFull(t *testing.T) {
	// This model stream ignores cancellation, so the generator keeps emitting
	// until the natural end; after Close those emits must not block.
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
	svc, _, _ := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	require.NoError(t, stream.Close())

	events := waitCollected(t, sendAndCollectAsync(t, svc, id, "again"))
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyDone}, kinds(events))

	drained := collect(t, stream)
	require.NotEmpty(t, drained)
	// The terminal event is appended past the ordinary buffer.
	require.LessOrEqual(t, len(drained), streamBuffer+1)
	last := drained[len(drained)-1]
	require.Contains(t, []app.ReplyEventKind{app.ReplyDone, app.ReplyCancelled}, last.Kind)
}

func TestSendMessageCancelWhileFinalToolSnapshotBlocked(t *testing.T) {
	tests := []struct {
		name   string
		cancel func(svc *app.Service, id domain.ConversationID, stream app.ReplyStream) error
	}{
		{
			name: "stream close",
			cancel: func(_ *app.Service, _ domain.ConversationID, stream app.ReplyStream) error {
				return stream.Close()
			},
		},
		{
			name: "cancel generation",
			cancel: func(svc *app.Service, id domain.ConversationID, _ app.ReplyStream) error {
				return svc.CancelGeneration(context.Background(), id)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sideEvents := make([]app.ReplyEvent, 0, 6)
			for i := range 6 {
				sideEvents = append(sideEvents, app.ReplyEvent{
					Kind:           app.ReplyConversationCreated,
					ConversationID: domain.ConversationID(fmt.Sprintf("conv_side_%d", i)),
					Title:          "Side",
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
			svc, store, _ := setupWithTools(t, model, newTestToolRegistry(tool))
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
			require.NoError(t, err)

			// The queue fills with started, the running snapshot and the side
			// events; the completed snapshot then blocks on the full queue.
			require.Eventually(t, func() bool {
				conv, getErr := store.Get(context.Background(), id)
				if getErr != nil || len(conv.Messages()) != 2 {
					return false
				}
				calls := conv.Messages()[1].ToolCalls()
				return len(calls) == 1 && calls[0].Status == domain.ToolCallCompleted
			}, 2*time.Second, time.Millisecond)

			require.NoError(t, tc.cancel(svc, id, stream))

			events := collect(t, stream)
			require.Equal(t, int32(1), executed.Load())
			require.Equal(t, []app.ReplyEventKind{
				app.ReplyStarted,
				app.ReplyToolCall,
				app.ReplyConversationCreated,
				app.ReplyConversationCreated,
				app.ReplyConversationCreated,
				app.ReplyConversationCreated,
				app.ReplyConversationCreated,
				app.ReplyConversationCreated,
				app.ReplyToolCall,
				app.ReplyCancelled,
			}, kinds(events))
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
		cancel func(svc *app.Service, id domain.ConversationID, stream app.ReplyStream) error
	}{
		{
			name: "stream close",
			cancel: func(_ *app.Service, _ domain.ConversationID, stream app.ReplyStream) error {
				return stream.Close()
			},
		},
		{
			name: "cancel generation",
			cancel: func(svc *app.Service, id domain.ConversationID, _ app.ReplyStream) error {
				return svc.CancelGeneration(context.Background(), id)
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
			svc, store, _ := setupWithTools(t, model, newTestToolRegistry(tool))
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
			require.NoError(t, err)

			// The queue fills with started plus the seven deltas; the running
			// tool snapshot blocks on the full queue.
			require.Eventually(t, func() bool {
				conv, getErr := store.Get(context.Background(), id)
				if getErr != nil || len(conv.Messages()) != 2 {
					return false
				}
				return len(conv.Messages()[1].ToolCalls()) == 1
			}, 2*time.Second, time.Millisecond)

			require.NoError(t, tc.cancel(svc, id, stream))
			// Wait for the generation to settle before draining so the queue
			// stays full while the final snapshot and terminal are emitted.
			require.Eventually(t, func() bool {
				conv, getErr := store.Get(context.Background(), id)
				if getErr != nil || len(conv.Messages()) != 2 {
					return false
				}
				msg := conv.Messages()[1]
				return msg.Status() == domain.MessageCancelled && len(msg.ToolCalls()) == 1
			}, 2*time.Second, time.Millisecond)

			events := collect(t, stream)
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
	svc, store, _ := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)

	// Started, r1, t1, r2, t2, r3, t3, r4 fill the queue; t4 is saved and
	// blocked on emit while chunks 5..6 stay buffered in the provider stream.
	require.Eventually(t, func() bool {
		stored, getErr := store.Get(context.Background(), id)
		if getErr != nil || len(stored.Messages()) != 2 {
			return false
		}
		return stored.Messages()[1].Text() == "t1t2t3t4"
	}, 2*time.Second, time.Millisecond)

	require.NoError(t, stream.Close())
	// Wait for the generation to settle before draining so the blocked t4
	// delta drops against the still-full queue.
	require.Eventually(t, func() bool {
		stored, getErr := store.Get(context.Background(), id)
		if getErr != nil || len(stored.Messages()) != 2 {
			return false
		}
		return stored.Messages()[1].Status() == domain.MessageCancelled
	}, 2*time.Second, time.Millisecond)

	events := collect(t, stream)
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

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	require.Equal(t, domain.MessageCancelled, stored.Messages()[1].Status())
	require.Equal(t, "t1t2t3t4", stored.Messages()[1].Text())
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
	svc, store, _ := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)

	select {
	case <-modelStream.waiting:
	case <-time.After(2 * time.Second):
		t.Fatal("generation did not reach the EOF wait")
	}
	require.NoError(t, stream.Close())
	close(modelStream.release)

	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyDelta,
		app.ReplyCancelled,
	}, kinds(events))

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	require.Equal(t, domain.MessageCancelled, stored.Messages()[1].Status())
}

type ignoreCancelStream struct {
	chunks []ports.ChatChunk
	idx    int
}

func (s *ignoreCancelStream) Recv() (ports.ChatChunk, error) {
	if s.idx >= len(s.chunks) {
		return ports.ChatChunk{}, io.EOF
	}
	chunk := s.chunks[s.idx]
	s.idx++
	return chunk, nil
}

func (s *ignoreCancelStream) Close() error { return nil }

// eofAfterCancelStream emits one chunk, then blocks in Recv until released and
// returns io.EOF regardless of cancellation, mimicking a provider stream that
// ends normally after the turn was cancelled.
type eofAfterCancelStream struct {
	chunk   ports.ChatChunk
	sent    bool
	waiting chan struct{}
	release chan struct{}
}

func (s *eofAfterCancelStream) Recv() (ports.ChatChunk, error) {
	if !s.sent {
		s.sent = true
		return s.chunk, nil
	}
	close(s.waiting)
	<-s.release
	return ports.ChatChunk{}, io.EOF
}

func (s *eofAfterCancelStream) Close() error { return nil }
