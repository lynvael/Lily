package httpx_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/httpx"
)

type readResult struct {
	n   int
	err error
}

func TestIdleTimeoutReaderTimesOutStalledRead(t *testing.T) {
	t.Parallel()

	reader, writer := io.Pipe()
	var cancels atomic.Int32
	stream := httpx.NewIdleTimeoutReader(
		context.Background(),
		reader,
		func() {
			cancels.Add(1)
			_ = writer.CloseWithError(context.Canceled)
		},
		30*time.Millisecond,
	)
	t.Cleanup(func() { _ = stream.Close() })

	done := make(chan readResult, 1)
	go func() {
		buf := make([]byte, 8)
		n, err := stream.Read(buf)
		done <- readResult{n: n, err: err}
	}()

	select {
	case res := <-done:
		require.Zero(t, res.n)
		require.ErrorIs(t, res.err, httpx.ErrIdleTimeout)
		require.Contains(t, res.err.Error(), "idle timeout")
		require.Equal(t, int32(1), cancels.Load())
	case <-time.After(2 * time.Second):
		t.Fatal("Read did not time out")
	}

	n, err := stream.Read(make([]byte, 1))
	require.Zero(t, n)
	require.ErrorIs(t, err, httpx.ErrIdleTimeout)
	require.Equal(t, int32(1), cancels.Load())
}

func TestIdleTimeoutReaderActiveReadsResetTimer(t *testing.T) {
	t.Parallel()

	const (
		idleTimeout = 300 * time.Millisecond
		chunks      = 12
		interval    = 50 * time.Millisecond
	)
	reader, writer := io.Pipe()
	var cancels atomic.Int32
	stream := httpx.NewIdleTimeoutReader(
		context.Background(),
		reader,
		func() {
			cancels.Add(1)
			_ = writer.CloseWithError(context.Canceled)
		},
		idleTimeout,
	)
	t.Cleanup(func() {
		_ = writer.CloseWithError(io.ErrClosedPipe)
		_ = stream.Close()
	})

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for range chunks {
			time.Sleep(interval)
			if _, err := writer.Write([]byte{'x'}); err != nil {
				return
			}
		}
		_ = writer.Close()
	}()

	started := time.Now()
	var got int
	buf := make([]byte, 1)
	for {
		n, err := stream.Read(buf)
		got += n
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
	}
	require.Equal(t, chunks, got)
	require.Greater(t, time.Since(started), idleTimeout)
	require.Zero(t, cancels.Load())
	<-writerDone
}

type blockingBody struct {
	started   chan struct{}
	release   chan struct{}
	startOnce sync.Once
	closeOnce sync.Once
}

func newBlockingBody() *blockingBody {
	return &blockingBody{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (b *blockingBody) Read([]byte) (int, error) {
	b.startOnce.Do(func() { close(b.started) })
	<-b.release
	return 0, io.ErrClosedPipe
}

func (b *blockingBody) Close() error {
	b.closeOnce.Do(func() { close(b.release) })
	return nil
}

func TestIdleTimeoutReaderCloseStopsTimerAndUnblocksRead(t *testing.T) {
	t.Parallel()

	const idleTimeout = 30 * time.Millisecond
	body := newBlockingBody()
	var cancels atomic.Int32
	stream := httpx.NewIdleTimeoutReader(
		context.Background(),
		body,
		func() { cancels.Add(1) },
		idleTimeout,
	)

	done := make(chan readResult, 1)
	go func() {
		n, err := stream.Read(make([]byte, 8))
		done <- readResult{n: n, err: err}
	}()
	<-body.started

	require.NoError(t, stream.Close())
	require.NoError(t, stream.Close())

	select {
	case res := <-done:
		require.Zero(t, res.n)
		require.ErrorIs(t, res.err, io.EOF)
	case <-time.After(2 * time.Second):
		t.Fatal("Read did not unblock after Close")
	}

	time.Sleep(2 * idleTimeout)
	require.Equal(t, int32(1), cancels.Load())
}

func TestIdleTimeoutReaderParentCancellationWins(t *testing.T) {
	t.Parallel()

	t.Run("canceled before read", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		body := newBlockingBody()
		var cancels atomic.Int32
		stream := httpx.NewIdleTimeoutReader(
			ctx,
			body,
			func() { cancels.Add(1) },
			30*time.Millisecond,
		)
		t.Cleanup(func() { _ = stream.Close() })

		n, err := stream.Read(make([]byte, 1))
		require.Zero(t, n)
		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, httpx.ErrIdleTimeout)
		require.Zero(t, cancels.Load())
	})

	t.Run("canceled during read", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		body := newBlockingBody()
		var cancels atomic.Int32
		stream := httpx.NewIdleTimeoutReader(
			ctx,
			body,
			func() { cancels.Add(1) },
			time.Second,
		)
		t.Cleanup(func() { _ = stream.Close() })

		done := make(chan readResult, 1)
		go func() {
			n, err := stream.Read(make([]byte, 8))
			done <- readResult{n: n, err: err}
		}()
		<-body.started
		cancel()
		_ = body.Close()

		select {
		case res := <-done:
			require.Zero(t, res.n)
			require.ErrorIs(t, res.err, context.Canceled)
			require.NotErrorIs(t, res.err, httpx.ErrIdleTimeout)
		case <-time.After(2 * time.Second):
			t.Fatal("Read did not return after parent cancellation")
		}
		require.Zero(t, cancels.Load())
	})
}

func TestIdleTimeoutReaderDisabled(t *testing.T) {
	t.Parallel()

	var cancels atomic.Int32
	stream := httpx.NewIdleTimeoutReader(
		context.Background(),
		io.NopCloser(strings.NewReader("ok")),
		func() { cancels.Add(1) },
		0,
	)
	buf := make([]byte, 2)
	n, err := stream.Read(buf)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Equal(t, "ok", string(buf[:n]))
	require.Zero(t, cancels.Load())
	require.NoError(t, stream.Close())
	require.Equal(t, int32(1), cancels.Load())
	n, err = stream.Read(buf)
	require.Zero(t, n)
	require.ErrorIs(t, err, io.ErrClosedPipe)
}
