package app_test

import (
	"context"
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
		done <- collect(t, stream)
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
	require.LessOrEqual(t, len(drained), streamBuffer)
	last := drained[len(drained)-1]
	require.Contains(t, []app.ReplyEventKind{app.ReplyDone, app.ReplyCancelled}, last.Kind)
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
