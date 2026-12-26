package app

import (
	"context"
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
