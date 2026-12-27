package app

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lynvael/Lily/internal/voice/ports"
)

const (
	maxEventQueue      = 256
	maxEventSpill      = 768
	maxEventQueueTotal = maxEventQueue + maxEventSpill
	eventSpoolTimeout  = 2 * time.Second
)

// eventBuffer owns presentation event ordering, memory/spill capacity, drop
// accounting and delivery to the sink. mu guards queue and spillCount and is
// held across spool calls; the event loop is the only sink caller.
type eventBuffer struct {
	spool  ports.EventSpool
	logger *slog.Logger
	sink   EventSink

	mu          sync.Mutex
	queue       []any
	spillCount  int
	wake        chan struct{}
	stop        chan struct{}
	dropped     atomic.Uint64
	spoolErrors atomic.Uint64
}

func newEventBuffer(spool ports.EventSpool, logger *slog.Logger, sink EventSink) *eventBuffer {
	return &eventBuffer{
		spool:  spool,
		logger: logger,
		sink:   sink,
		wake:   make(chan struct{}, 1),
		stop:   make(chan struct{}),
	}
}

// enqueue appends a presentation event. Memory holds the oldest prefix
// (up to 256 events); the spool holds the tail, and the total is capped at
// 1024. On overflow non-priority events are dropped first; priority events
// (voice state, committed move notifications and terminal reply events)
// evict the oldest non-priority record or, if every record is priority, the
// oldest record overall.
func (b *eventBuffer) enqueue(event any) {
	if b.sink == nil {
		return
	}
	b.mu.Lock()
	b.enqueueLocked(event)
	b.mu.Unlock()
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

func (b *eventBuffer) enqueueLocked(event any) {
	if b.spool == nil {
		b.enqueueMemoryOnlyLocked(event)
		return
	}
	priority := isPriorityEvent(event)
	if len(b.queue)+b.spillCount >= maxEventQueueTotal {
		if !priority {
			b.dropLocked("queue full")
			return
		}
		if !b.makeRoomForPriorityLocked() {
			b.dropLocked("event spool unavailable")
			return
		}
	}
	b.appendLocked(event, priority)
}

// enqueueMemoryOnlyLocked bounds the queue when no spool is configured:
// non-priority events are evicted first while priority events are kept; when
// every queued event is priority the oldest is evicted, and a non-priority
// event is dropped instead of evicting priority.
func (b *eventBuffer) enqueueMemoryOnlyLocked(event any) {
	if len(b.queue) >= maxEventQueue {
		evicted := false
		for i, queued := range b.queue {
			if isPriorityEvent(queued) {
				continue
			}
			b.removeMemoryAtLocked(i)
			b.dropLocked("evicted non-priority event")
			evicted = true
			break
		}
		if !evicted {
			if !isPriorityEvent(event) {
				b.dropLocked("queue full")
				return
			}
			b.removeMemoryAtLocked(0)
			b.dropLocked("evicted oldest event")
		}
	}
	b.queue = append(b.queue, event)
}

func (b *eventBuffer) appendLocked(event any, priority bool) {
	if b.spillCount > 0 && len(b.queue) < maxEventQueue {
		b.topUpMemoryLocked()
	}
	if b.spillCount == 0 && len(b.queue) < maxEventQueue {
		b.queue = append(b.queue, event)
		return
	}
	payload, err := encodeVoiceEvent(event)
	if err != nil {
		b.logger.Warn("voice: encode spooled event", "error", err)
		b.dropLocked("event encode failed")
		return
	}
	if err := b.pushSpoolLocked(ports.EventRecord{Priority: priority, Payload: payload}); err != nil {
		b.warnSpool("voice: push event spool", err)
		b.dropLocked("event spool push failed")
		return
	}
	b.spillCount++
}

// makeRoomForPriorityLocked frees one slot for a priority event. It reports
// false when the spool cannot be accessed to make room.
func (b *eventBuffer) makeRoomForPriorityLocked() bool {
	for i, event := range b.queue {
		if isPriorityEvent(event) {
			continue
		}
		b.removeMemoryAtLocked(i)
		b.topUpMemoryLocked()
		b.dropLocked("evicted non-priority event")
		return true
	}
	if b.spillCount > 0 {
		ctx, cancel := b.spoolContext()
		evicted, err := b.spool.EvictOldestNonPriority(ctx)
		cancel()
		if err != nil {
			b.warnSpool("voice: evict non-priority event spool", err)
			return false
		}
		if evicted {
			b.spillCount--
			b.dropLocked("evicted non-priority spooled event")
			return true
		}
	}
	return b.dropOldestLocked()
}

// dropOldestLocked removes the oldest queued or spilled event and pulls the
// next spilled event into memory so ordering and capacity stay consistent.
func (b *eventBuffer) dropOldestLocked() bool {
	if len(b.queue) > 0 {
		b.removeMemoryAtLocked(0)
		b.topUpMemoryLocked()
		b.dropLocked("evicted oldest event")
		return true
	}
	if b.spillCount > 0 {
		ctx, cancel := b.spoolContext()
		_, ok, err := b.spool.Pop(ctx)
		cancel()
		if err != nil {
			b.warnSpool("voice: pop event spool", err)
			return false
		}
		if !ok {
			b.spillCount = 0
			return false
		}
		b.spillCount--
		b.dropLocked("evicted oldest spooled event")
		return true
	}
	return true
}

func (b *eventBuffer) removeMemoryAtLocked(index int) {
	copy(b.queue[index:], b.queue[index+1:])
	b.queue[len(b.queue)-1] = nil
	b.queue = b.queue[:len(b.queue)-1]
}

// topUpMemoryLocked moves oldest spilled records into memory until memory is
// full or the spill is empty, preserving FIFO order.
func (b *eventBuffer) topUpMemoryLocked() {
	for len(b.queue) < maxEventQueue && b.spillCount > 0 {
		if !b.moveOneFromSpillLocked() {
			return
		}
	}
}

// moveOneFromSpillLocked moves the oldest spill record into memory. It
// reports false when the spool cannot be read; corrupt records are skipped.
func (b *eventBuffer) moveOneFromSpillLocked() bool {
	ctx, cancel := b.spoolContext()
	record, ok, err := b.spool.Pop(ctx)
	cancel()
	if err != nil {
		b.warnSpool("voice: pop event spool", err)
		return false
	}
	if !ok {
		b.spillCount = 0
		return false
	}
	b.spillCount--
	event, err := decodeVoiceEvent(record.Payload)
	if err != nil {
		b.logger.Warn("voice: decode spooled event", "error", err)
		b.dropLocked("invalid spooled event")
		return true
	}
	b.queue = append(b.queue, event)
	return true
}

func (b *eventBuffer) pushSpoolLocked(record ports.EventRecord) error {
	ctx, cancel := b.spoolContext()
	defer cancel()
	return b.spool.Push(ctx, record)
}

// spoolContext is rooted at Background so the final drain during shutdown can
// still read the spool after the service context is cancelled.
func (b *eventBuffer) spoolContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), eventSpoolTimeout)
}

func (b *eventBuffer) dropLocked(reason string) {
	dropped := b.dropped.Add(1)
	if dropped == 1 || dropped%100 == 0 {
		b.logger.Warn("voice: event dropped", "dropped", dropped, "reason", reason)
	}
}

func (b *eventBuffer) warnSpool(message string, err error) {
	errors := b.spoolErrors.Add(1)
	if errors == 1 || errors%100 == 0 {
		b.logger.Warn(message, "error", err, "errors", errors)
	}
}

func (b *eventBuffer) run() {
	for {
		b.drain()
		select {
		case <-b.wake:
		case <-b.stop:
			b.drain()
			return
		}
	}
}

func (b *eventBuffer) shutdown() {
	close(b.stop)
}

// drain delivers queued events in FIFO order, pulling spilled records into
// memory as slots free up. A spool read failure ends this pass instead of
// spinning; the next wake or the final shutdown drain retries.
func (b *eventBuffer) drain() {
	for {
		b.mu.Lock()
		if len(b.queue) == 0 && b.spillCount > 0 {
			b.topUpMemoryLocked()
		}
		if len(b.queue) == 0 {
			b.queue = nil
			b.mu.Unlock()
			return
		}
		event := b.queue[0]
		b.queue[0] = nil
		b.queue = b.queue[1:]
		if len(b.queue) < maxEventQueue && b.spillCount > 0 {
			b.topUpMemoryLocked()
		}
		b.mu.Unlock()
		b.deliver(event)
	}
}

func (b *eventBuffer) deliver(event any) {
	if b.sink == nil {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			b.logger.Error("voice: event sink panic", "panic", recovered)
		}
	}()
	switch ev := event.(type) {
	case VoiceStateEvent:
		b.sink.VoiceState(ev)
	case VoiceTranscriptEvent:
		b.sink.VoiceTranscript(ev)
	case VoiceConversationCreatedEvent:
		b.sink.VoiceConversationCreated(ev)
	case VoiceInterruptionEvent:
		b.sink.VoiceInterruption(ev)
	case VoiceReplyDeltaEvent:
		b.sink.VoiceReplyDelta(ev)
	case VoiceReplyDoneEvent:
		b.sink.VoiceReplyDone(ev)
	case VoiceReplyFailedEvent:
		b.sink.VoiceReplyFailed(ev)
	case VoiceReplyCancelledEvent:
		b.sink.VoiceReplyCancelled(ev)
	}
}

// enqueueEvent appends a presentation event through the event buffer.
func (s *Service) enqueueEvent(event any) {
	s.events.enqueue(event)
}

// runEvents runs the event loop on the service wait group.
func (s *Service) runEvents() {
	defer s.wg.Done()
	s.events.run()
}
