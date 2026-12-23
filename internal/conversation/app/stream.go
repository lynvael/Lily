package app

import (
	"context"
	"io"
	"sync"
)

const eventBufferSize = 8

// replyStream bridges the generation goroutine and the caller. The channel
// is closed by the generation goroutine after the terminal event.
type replyStream struct {
	ctx    context.Context
	cancel context.CancelFunc
	events chan ReplyEvent
	once   sync.Once
}

func newReplyStream(ctx context.Context, cancel context.CancelFunc) *replyStream {
	return &replyStream{
		ctx:    ctx,
		cancel: cancel,
		events: make(chan ReplyEvent, eventBufferSize),
	}
}

func (s *replyStream) Recv() (ReplyEvent, error) {
	ev, ok := <-s.events
	if !ok {
		return ReplyEvent{}, io.EOF
	}
	return ev, nil
}

// Close cancels the generation; the goroutine settles the aggregate and
// closes the event channel.
func (s *replyStream) Close() error {
	s.once.Do(s.cancel)
	return nil
}

// emit delivers an event to the consumer. It blocks while the consumer is
// slow (backpressure) and never drops events: a stream whose caller stops
// reading keeps the generation goroutine parked until it reads or the
// process exits.
func (s *replyStream) emit(ev ReplyEvent) {
	s.events <- ev
}

func (s *replyStream) finish() {
	s.cancel()
	close(s.events)
}

var _ ReplyStream = (*replyStream)(nil)
