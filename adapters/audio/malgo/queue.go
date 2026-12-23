//go:build cgo

package malgo

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/lynvael/Lily/internal/voice/ports"
)

// ErrClosed is returned when a stream has been closed.
var ErrClosed = errors.New("malgo: stream closed")

// frameQueue is a bounded, non-blocking FIFO of capture frames. The producer is
// the miniaudio callback: it never blocks and drops frames on overflow.
type frameQueue struct {
	frames  chan ports.AudioFrame
	dropped atomic.Uint64
}

func newFrameQueue(capacity int) *frameQueue {
	if capacity < 1 {
		capacity = 1
	}
	return &frameQueue{frames: make(chan ports.AudioFrame, capacity)}
}

func (q *frameQueue) push(frame ports.AudioFrame) bool {
	select {
	case q.frames <- frame:
		return true
	default:
		q.dropped.Add(1)
		return false
	}
}

// reset discards buffered frames. It is called on Close so a closed stream
// never hands out stale frames.
func (q *frameQueue) reset() {
	for {
		select {
		case <-q.frames:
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

	mu      sync.Mutex
	buf     []float32
	head    int
	size    int
	volume  float64
	closed  bool
	popped  uint64
	spaceCh chan struct{}
	emptyCh chan struct{}
}

func newSampleQueue(capacity int) *sampleQueue {
	if capacity < 1 {
		capacity = 1
	}
	q := &sampleQueue{
		buf:     make([]float32, capacity),
		volume:  1,
		spaceCh: make(chan struct{}),
		emptyCh: make(chan struct{}),
	}
	close(q.emptyCh)
	return q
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
		if q.size == 0 {
			// Invariant: emptyCh is closed exactly when size == 0.
			q.emptyCh = make(chan struct{})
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
		ch := q.spaceCh
		q.mu.Unlock()

		select {
		case <-ch:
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
		close(q.emptyCh)
	}
	close(q.spaceCh)
	q.spaceCh = make(chan struct{})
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
		close(q.spaceCh)
		q.spaceCh = make(chan struct{})
		if q.size == 0 {
			close(q.emptyCh)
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
		empty := q.emptyCh
		q.mu.Unlock()

		select {
		case <-empty:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (q *sampleQueue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	q.closed = true
	if q.size > 0 {
		q.size = 0
		q.head = 0
		close(q.emptyCh)
	}
	close(q.spaceCh)
}

func (q *sampleQueue) pending() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.size
}
