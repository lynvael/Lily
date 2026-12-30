package app

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
)

func TestEventBufferSize(t *testing.T) {
	// streamBuffer in stream_events_test.go mirrors this unexported constant.
	require.Equal(t, 8, eventBufferSize)
}

func TestReplyStreamAppliesBackpressureWhileOpen(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := newReplyStream(ctx, cancel)
	for i := 0; i < eventBufferSize; i++ {
		stream.emit(ReplyEvent{Kind: ReplyDelta, Delta: "x"})
	}
	blocked := make(chan struct{})
	go func() {
		stream.emit(ReplyEvent{Kind: ReplyDelta, Delta: "blocked"})
		close(blocked)
	}()
	select {
	case <-blocked:
		require.Fail(t, "emit did not block on full queue")
	case <-time.After(20 * time.Millisecond):
	}
	ev, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, ReplyDelta, ev.Kind)
	select {
	case <-blocked:
	case <-time.After(time.Second):
		require.Fail(t, "emit stayed blocked after Recv")
	}
	stream.finish()
	for {
		if _, err := stream.Recv(); err != nil {
			break
		}
	}
}

func TestReplyStreamDropsOrdinaryAndKeepsCriticalAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := newReplyStream(ctx, cancel)
	for i := 0; i < eventBufferSize; i++ {
		stream.emit(ReplyEvent{Kind: ReplyDelta, Delta: "x"})
	}
	require.NoError(t, stream.Close())
	stream.emit(ReplyEvent{Kind: ReplyDelta, Delta: "ordinary"})
	stream.emitCritical(ReplyEvent{Kind: ReplyDone, MessageID: "msg_1"})
	stream.finish()
	var kinds []ReplyEventKind
	for {
		ev, err := stream.Recv()
		if err != nil {
			break
		}
		kinds = append(kinds, ev.Kind)
	}
	require.Len(t, kinds, eventBufferSize+1)
	require.Equal(t, ReplyDone, kinds[len(kinds)-1])
	_ = domain.MessageID("")
}

func TestReplyStreamCloseCancelsBeforeReleasingBlockedSender(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	releaseCancel := make(chan struct{})
	cancelStarted := make(chan struct{})
	stream := newReplyStream(ctx, func() {
		close(cancelStarted)
		<-releaseCancel
		cancel()
	})

	for range eventBufferSize {
		stream.emit(ReplyEvent{Kind: ReplyDelta, Delta: "queued"})
	}
	senderDone := make(chan error, 1)
	go func() {
		stream.emit(ReplyEvent{
			Kind:     ReplyToolCall,
			ToolCall: &domain.ToolCallRecord{ID: "call_1", Name: "tool"},
		})
		senderDone <- ctx.Err()
	}()

	closed := make(chan struct{})
	go func() {
		defer close(closed)
		_ = stream.Close()
	}()

	select {
	case <-cancelStarted:
	case <-time.After(time.Second):
		t.Fatal("Close did not start cancelling")
	}
	select {
	case err := <-senderDone:
		t.Fatalf("sender released before cancellation completed: ctx err = %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	close(releaseCancel)
	select {
	case err := <-senderDone:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("sender did not unblock after cancellation")
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close did not return")
	}
}

func TestReplyStreamDropsLaterOrdinaryEventsAfterFirstPostCancelDrop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := newReplyStream(ctx, cancel)
	prefix := []ReplyEvent{
		{Kind: ReplyReasoning, Reasoning: "r1"},
		{Kind: ReplyReasoning, Reasoning: "r2"},
		{Kind: ReplyReasoning, Reasoning: "r3"},
		{Kind: ReplyDelta, Delta: "t1"},
		{Kind: ReplyDelta, Delta: "t2"},
		{Kind: ReplyDelta, Delta: "t3"},
		{Kind: ReplyDelta, Delta: "t4"},
		{Kind: ReplyDelta, Delta: "t5"},
	}
	for _, ev := range prefix {
		stream.emit(ev)
	}
	require.NoError(t, stream.Close())

	stream.emit(ReplyEvent{Kind: ReplyDelta, Delta: "dropped"})
	first, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, prefix[0], first)

	stream.emit(ReplyEvent{Kind: ReplyReasoning, Reasoning: "late-reasoning"})
	stream.emit(ReplyEvent{Kind: ReplyDelta, Delta: "late-delta"})

	final := domain.ToolCallRecord{ID: "call_1", Name: "tool", Status: domain.ToolCallCancelled}
	stream.emitCritical(ReplyEvent{Kind: ReplyToolCall, MessageID: "msg_1", ToolCall: &final})
	stream.emitCritical(ReplyEvent{Kind: ReplyCancelled, MessageID: "msg_1"})
	stream.finish()

	var rest []ReplyEvent
	for {
		ev, recvErr := stream.Recv()
		if errors.Is(recvErr, io.EOF) {
			break
		}
		require.NoError(t, recvErr)
		rest = append(rest, ev)
	}

	require.Len(t, rest, len(prefix)-1+2)
	require.Equal(t, prefix[1:], rest[:len(prefix)-1])
	require.Equal(t, ReplyToolCall, rest[len(prefix)-1].Kind)
	require.NotNil(t, rest[len(prefix)-1].ToolCall)
	require.Equal(t, "call_1", rest[len(prefix)-1].ToolCall.ID)
	require.Equal(t, domain.ToolCallCancelled, rest[len(prefix)-1].ToolCall.Status)
	require.Equal(t, ReplyCancelled, rest[len(prefix)].Kind)
	for _, ev := range rest {
		require.NotEqual(t, ReplyDone, ev.Kind)
		require.NotEqual(t, "dropped", ev.Delta)
		require.NotEqual(t, "late-reasoning", ev.Reasoning)
		require.NotEqual(t, "late-delta", ev.Delta)
	}
}
