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
	// streamBuffer in stream_test.go mirrors this unexported constant.
	require.Equal(t, 8, eventBufferSize)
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

	// Close is parked inside cancel: the blocked sender must stay blocked and
	// must not observe a released queue while the context is still live.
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

	// The queue is full, so the first ordinary event after cancellation drops.
	stream.emit(ReplyEvent{Kind: ReplyDelta, Delta: "dropped"})
	first, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, prefix[0], first)

	// Draining a slot must not reopen the stream to ordinary events.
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
