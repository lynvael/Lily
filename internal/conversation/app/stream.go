package app

import (
	"context"
	"io"
	"sync"
)

const eventBufferSize = 8 // mirrored by streamBuffer in stream_test.go

// replyStream bridges the generation goroutine and the caller. While the
// generation is active it applies backpressure (bounded queue); once the
// stream is closed or its context is cancelled emit never blocks, so a caller
// that stops reading cannot pin the generation or the conversation lock.
// Terminal events are preserved when the caller drains the stream.
type replyStream struct {
	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	events   []ReplyEvent
	closing  bool
	finished bool
	changed  chan struct{}
	once     sync.Once
}

func newReplyStream(ctx context.Context, cancel context.CancelFunc) *replyStream {
	return &replyStream{
		ctx:     ctx,
		cancel:  cancel,
		changed: make(chan struct{}),
	}
}

func (s *replyStream) wakeLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *replyStream) Recv() (ReplyEvent, error) {
	for {
		s.mu.Lock()
		if len(s.events) > 0 {
			ev := s.events[0]
			s.events[0] = ReplyEvent{}
			s.events = s.events[1:]
			if len(s.events) == 0 {
				s.events = nil
			}
			s.wakeLocked()
			s.mu.Unlock()
			return ev, nil
		}
		if s.finished {
			s.mu.Unlock()
			return ReplyEvent{}, io.EOF
		}
		wait := s.changed
		s.mu.Unlock()
		<-wait
	}
}

// Close cancels the generation; the goroutine settles the aggregate and
// finishes the stream.
func (s *replyStream) Close() error {
	s.once.Do(func() {
		s.mu.Lock()
		s.closing = true
		s.wakeLocked()
		s.mu.Unlock()
		s.cancel()
	})
	return nil
}

// emit delivers an event to the consumer. While the stream is open and not
// cancelled it blocks when the queue is full; after Close or cancellation it
// never blocks: non-terminal events are dropped when the queue is full and a
// terminal event replaces the oldest queued one.
func (s *replyStream) emit(ev ReplyEvent) {
	for {
		s.mu.Lock()
		if s.finished {
			s.mu.Unlock()
			return
		}
		if s.closing || s.ctx.Err() != nil {
			if len(s.events) >= eventBufferSize {
				if !isTerminalReplyEvent(ev.Kind) {
					s.mu.Unlock()
					return
				}
				s.events = s.events[1:]
			}
			s.events = append(s.events, ev)
			s.wakeLocked()
			s.mu.Unlock()
			return
		}
		if len(s.events) < eventBufferSize {
			s.events = append(s.events, ev)
			s.wakeLocked()
			s.mu.Unlock()
			return
		}
		wait := s.changed
		s.mu.Unlock()
		select {
		case <-wait:
		case <-s.ctx.Done():
		}
	}
}

func (s *replyStream) finish() {
	s.cancel()
	s.mu.Lock()
	s.finished = true
	s.wakeLocked()
	s.mu.Unlock()
}

func isTerminalReplyEvent(kind ReplyEventKind) bool {
	switch kind {
	case ReplyDone, ReplyFailed, ReplyCancelled:
		return true
	default:
		return false
	}
}

var _ ReplyStream = (*replyStream)(nil)
