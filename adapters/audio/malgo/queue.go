//go:build cgo

package malgo

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"sync"
	"sync/atomic"

	"github.com/lynvael/Lily/internal/voice/ports"
)

// ErrClosed is returned when a stream has been closed.
var ErrClosed = errors.New("malgo: stream closed")

// frameQueue is a bounded, non-blocking FIFO of capture frames. The producer is
// the miniaudio callback: it never blocks and drops frames on overflow. Sample
// buffers are preallocated and recycled, so steady-state pushes allocate
// nothing.
type frameQueue struct {
	frames       chan ports.AudioFrame
	free         chan []float32
	frameSamples int
	dropped      atomic.Uint64
}

func newFrameQueue(capacity, frameSamples int) *frameQueue {
	if capacity < 1 {
		capacity = 1
	}
	if frameSamples < 1 {
		frameSamples = 1
	}
	q := &frameQueue{
		frames:       make(chan ports.AudioFrame, capacity),
		free:         make(chan []float32, capacity),
		frameSamples: frameSamples,
	}
	for range capacity {
		q.free <- make([]float32, frameSamples)
	}
	return q
}

// push enqueues a frame without blocking, dropping it on overflow.
func (q *frameQueue) push(frame ports.AudioFrame) bool {
	select {
	case q.frames <- frame:
		return true
	default:
		q.dropped.Add(1)
		return false
	}
}

// pushPCM decodes one interleaved float32 callback buffer into a pooled frame
// and enqueues it without blocking. It returns false when a pooled buffer or
// queue slot is unavailable; the frame is dropped and counted. A callback
// buffer larger than one pooled frame (two 20 ms device periods) is dropped
// the same way, because the audio callback must not allocate.
func (q *frameQueue) pushPCM(input []byte, sampleRate, channels int) bool {
	sampleCount := len(input) / 4
	if sampleCount == 0 {
		return false
	}
	select {
	case buf := <-q.free:
		if sampleCount > len(buf) {
			q.recycle(buf)
			q.dropped.Add(1)
			return false
		}
		samples := buf[:sampleCount]
		for i := range samples {
			samples[i] = math.Float32frombits(binary.NativeEndian.Uint32(input[i*4:]))
		}
		if !q.push(ports.AudioFrame{Samples: samples, SampleRate: sampleRate, Channels: channels}) {
			q.recycle(samples)
			return false
		}
		return true
	default:
		q.dropped.Add(1)
		return false
	}
}

func (q *frameQueue) recycle(buf []float32) {
	if cap(buf) != q.frameSamples {
		return
	}
	select {
	case q.free <- buf[:cap(buf)]:
	default:
	}
}

// reset discards buffered frames and recycles their buffers. It is called on
// Close so a closed stream never hands out stale frames.
func (q *frameQueue) reset() {
	for {
		select {
		case frame := <-q.frames:
			q.recycle(frame.Samples)
		default:
			return
		}
	}
}

func (q *frameQueue) droppedCount() uint64 {
	return q.dropped.Load()
}

// sampleQueue is a bounded ring buffer of interleaved float32 samples with
// backpressure for writers and non-blocking reads for the playback callback.
// Volume is applied at read time, so SetVolume affects buffered and subsequent
// samples alike.
//
// Writers are serialized. If ctx is cancelled (or the write is aborted) after
// a partial copy, write rolls back the samples it added so a retry cannot
// duplicate an already-queued prefix; samples already consumed by the device
// cannot be taken back.
type sampleQueue struct {
	writeMu sync.Mutex

	mu           sync.Mutex
	buf          []float32
	head         int
	size         int
	volume       float64
	closed       bool
	popped       uint64
	spaceWake    chan struct{}
	emptyWaiters *emptyWaiter
}

// emptyWaiter is a parked waitEmpty caller. Every waiter owns a buffered signal
// channel so a broadcast wakes all waiters without allocating on the read/write
// hot path.
type emptyWaiter struct {
	ch   chan struct{}
	next *emptyWaiter
}

func newSampleQueue(capacity int) *sampleQueue {
	if capacity < 1 {
		capacity = 1
	}
	return &sampleQueue{
		buf:       make([]float32, capacity),
		volume:    1,
		spaceWake: make(chan struct{}, 1),
	}
}

// write copies samples into the queue, blocking while the queue is full until
// space is freed, ctx is cancelled or the queue is closed. On ctx cancellation
// any prefix already appended by this call is rolled back.
func (q *sampleQueue) write(ctx context.Context, samples []float32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(samples) == 0 {
		q.mu.Lock()
		defer q.mu.Unlock()
		if q.closed {
			return ErrClosed
		}
		return nil
	}

	q.writeMu.Lock()
	defer q.writeMu.Unlock()

	q.mu.Lock()
	startSize := q.size
	startPopped := q.popped
	q.mu.Unlock()

	written := 0
	rollback := func(cause error) error {
		if written > 0 {
			q.mu.Lock()
			q.rollbackLocked(startSize, startPopped, written)
			q.mu.Unlock()
		}
		return cause
	}

	for written < len(samples) {
		if err := ctx.Err(); err != nil {
			return rollback(err)
		}

		q.mu.Lock()
		if q.closed {
			q.mu.Unlock()
			return ErrClosed
		}
		free := len(q.buf) - q.size
		n := min(free, len(samples)-written)
		if n > 0 {
			q.pushLocked(samples[written : written+n])
			written += n
		}
		if written == len(samples) {
			q.mu.Unlock()
			return nil
		}
		q.mu.Unlock()

		select {
		case <-q.spaceWake:
		case <-ctx.Done():
			return rollback(ctx.Err())
		}
	}
	return nil
}

// rollbackLocked removes the prefix this write appended that has not been
// consumed yet. The caller must hold writeMu so no other writer appended after
// this call, and must hold mu.
func (q *sampleQueue) rollbackLocked(startSize int, startPopped uint64, written int) {
	if q.closed || q.size == 0 || written == 0 {
		return
	}
	consumed := int(q.popped - startPopped)
	oldRemaining := max(startSize-consumed, 0)
	mineRemaining := min(max(q.size-oldRemaining, 0), written)
	if mineRemaining <= 0 {
		return
	}
	q.size -= mineRemaining
	if q.size == 0 {
		q.broadcastEmptyLocked()
	}
	q.signalSpaceLocked()
}

// signalSpaceLocked wakes the single serialized writer waiting for space.
func (q *sampleQueue) signalSpaceLocked() {
	select {
	case q.spaceWake <- struct{}{}:
	default:
	}
}

// broadcastEmptyLocked wakes every waitEmpty caller. Waiters re-check the
// predicate under mu, so signals are coalesced hints rather than state.
func (q *sampleQueue) broadcastEmptyLocked() {
	for w := q.emptyWaiters; w != nil; w = w.next {
		select {
		case w.ch <- struct{}{}:
		default:
		}
	}
	q.emptyWaiters = nil
}

func (q *sampleQueue) removeEmptyWaiter(target *emptyWaiter) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for link := &q.emptyWaiters; *link != nil; link = &(*link).next {
		if *link == target {
			*link = target.next
			return
		}
	}
}

func (q *sampleQueue) pushLocked(samples []float32) {
	tail := (q.head + q.size) % len(q.buf)
	n := copy(q.buf[tail:], samples)
	if n < len(samples) {
		copy(q.buf, samples[n:])
	}
	q.size += len(samples)
}

// read fills dst with up to len(dst) queued samples scaled by the current
// volume, zero-padding any remainder on underrun. It returns the number of
// samples read. It never blocks on writers.
func (q *sampleQueue) read(dst []float32) int {
	if len(dst) == 0 {
		return 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()

	if q.closed {
		clear(dst)
		return 0
	}

	n := min(q.size, len(dst))
	volume := float32(q.volume)
	first := min(n, len(q.buf)-q.head)
	for i := range first {
		dst[i] = q.buf[q.head+i] * volume
	}
	for i := range n - first {
		dst[first+i] = q.buf[i] * volume
	}
	clear(dst[n:])

	q.head = (q.head + n) % len(q.buf)
	q.size -= n
	q.popped += uint64(n)
	if n > 0 {
		q.signalSpaceLocked()
		if q.size == 0 {
			q.broadcastEmptyLocked()
		}
	}
	return n
}

func (q *sampleQueue) setVolume(volume float64) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return ErrClosed
	}
	q.volume = volume
	return nil
}

// waitEmpty blocks until the queue has no pending samples, ctx is cancelled or
// the queue is closed.
func (q *sampleQueue) waitEmpty(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for {
		q.mu.Lock()
		if q.closed {
			q.mu.Unlock()
			return ErrClosed
		}
		if q.size == 0 {
			q.mu.Unlock()
			return nil
		}
		w := &emptyWaiter{ch: make(chan struct{}, 1), next: q.emptyWaiters}
		q.emptyWaiters = w
		q.mu.Unlock()

		select {
		case <-w.ch:
		case <-ctx.Done():
			q.removeEmptyWaiter(w)
			return ctx.Err()
		}
		q.removeEmptyWaiter(w)
	}
}

func (q *sampleQueue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	q.closed = true
	q.size = 0
	q.head = 0
	q.broadcastEmptyLocked()
	q.signalSpaceLocked()
}

func (q *sampleQueue) pending() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.size
}
