package httpx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

// ErrIdleTimeout is returned when a streamed body makes no progress within its
// idle timeout.
var ErrIdleTimeout = errors.New("httpx: idle timeout")

// IdleTimeoutReader wraps an io.ReadCloser and cancels its request when a Read
// makes no progress for timeout. Each Read resets the timer; a non-positive
// timeout disables it. Close stops the timer and closes the wrapped body.
type IdleTimeoutReader struct {
	parent  context.Context
	body    io.ReadCloser
	cancel  context.CancelFunc
	timeout time.Duration

	mu       sync.Mutex
	timer    *time.Timer
	gen      uint64
	timedOut bool
	closed   bool

	closeOnce sync.Once
	closeErr  error
}

var _ io.ReadCloser = (*IdleTimeoutReader)(nil)

// NewIdleTimeoutReader wraps body. cancel must abort the request whose context
// derives from parent; parent cancellation takes precedence over idle expiry.
func NewIdleTimeoutReader(
	parent context.Context,
	body io.ReadCloser,
	cancel context.CancelFunc,
	timeout time.Duration,
) *IdleTimeoutReader {
	if parent == nil {
		parent = context.Background()
	}
	return &IdleTimeoutReader{
		parent:  parent,
		body:    body,
		cancel:  cancel,
		timeout: timeout,
	}
}

// Read reads from the wrapped body, arming a fresh idle timer for the call. On
// expiry the request is canceled and an error wrapping ErrIdleTimeout is
// returned unless the parent context or Close ended the read first.
func (r *IdleTimeoutReader) Read(p []byte) (int, error) {
	if err := r.parent.Err(); err != nil {
		return 0, err
	}

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	if r.timeout <= 0 {
		r.mu.Unlock()
		return r.body.Read(p)
	}
	if r.timedOut {
		r.mu.Unlock()
		return 0, r.idleError()
	}
	r.gen++
	gen := r.gen
	r.timer = time.AfterFunc(r.timeout, func() {
		r.mu.Lock()
		if r.closed || r.gen != gen {
			r.mu.Unlock()
			return
		}
		r.gen++
		r.timedOut = true
		r.timer = nil
		r.mu.Unlock()
		if r.cancel != nil {
			r.cancel()
		}
	})
	r.mu.Unlock()

	n, err := r.body.Read(p)

	r.mu.Lock()
	if r.gen == gen {
		r.gen++
		if r.timer != nil {
			r.timer.Stop()
			r.timer = nil
		}
	}
	timedOut := r.timedOut
	closed := r.closed
	r.mu.Unlock()

	if closed {
		return n, io.EOF
	}
	if parentErr := r.parent.Err(); parentErr != nil {
		return n, parentErr
	}
	if timedOut {
		if err == nil && n > 0 {
			return n, nil
		}
		return n, r.idleError()
	}
	return n, err
}

// Close stops the idle timer, cancels the request and closes the wrapped body.
// It is idempotent and safe to call concurrently with Read.
func (r *IdleTimeoutReader) Close() error {
	r.closeOnce.Do(func() {
		r.mu.Lock()
		r.closed = true
		r.gen++
		if r.timer != nil {
			r.timer.Stop()
			r.timer = nil
		}
		r.mu.Unlock()
		if r.cancel != nil {
			r.cancel()
		}
		if r.body != nil {
			r.closeErr = r.body.Close()
		}
	})
	return r.closeErr
}

func (r *IdleTimeoutReader) idleError() error {
	return fmt.Errorf("%w after %s", ErrIdleTimeout, r.timeout)
}
