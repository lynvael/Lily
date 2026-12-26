package app

import (
	"context"
	"io"
	"sync"
)

const eventBufferSize = 8 // mirrored by streamBuffer in stream_test.go

// replyStream bridges the generation goroutine and the caller. While the
// generation is active it applies backpressure: the queue holds at most
// eventBufferSize events and emit blocks when it is full. Once the stream is
// cancelled or closed emit never blocks: ordinary events are dropped when the
// queue is full, while critical events (final tool-call snapshots and terminal
// events) are always appended. Queued events are never evicted, so a reader
// that saw a delta prefix never observes a gap before the terminal event.
// Terminal events are preserved when the caller drains the stream.
type replyStream struct {
	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	events   []ReplyEvent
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

// Close cancels the generation before releasing blocked senders, so a sender
// that observes the closure always observes ctx.Err() as well; the generation
// goroutine settles the aggregate and finishes the stream.
func (s *replyStream) Close() error {
	s.once.Do(func() {
		s.cancel()
		s.mu.Lock()
		s.wakeLocked()
		s.mu.Unlock()
	})
	return nil
}

// emit delivers an ordinary event to the consumer. While the stream is open it
// blocks when the queue is full; after cancellation it never blocks and is
// dropped when the queue is full.
func (s *replyStream) emit(ev ReplyEvent) {
	s.send(ev, false)
}

// emitCritical delivers an event that must survive cancellation backpressure:
// final tool-call snapshots and terminal events. It applies backpressure while
// the stream is open and is always appended after cancellation, keeping its
// order relative to queued events.
func (s *replyStream) emitCritical(ev ReplyEvent) {
	s.send(ev, true)
}

func (s *replyStream) send(ev ReplyEvent, critical bool) {
	for {
		s.mu.Lock()
		if s.finished {
			s.mu.Unlock()
			return
		}
		if s.ctx.Err() == nil && len(s.events) >= eventBufferSize {
			wait := s.changed
			s.mu.Unlock()
			select {
			case <-wait:
			case <-s.ctx.Done():
			}
			continue
		}
		if critical || len(s.events) < eventBufferSize {
			s.events = append(s.events, ev)
			s.wakeLocked()
		}
		s.mu.Unlock()
		return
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
