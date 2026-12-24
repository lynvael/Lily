package bootstrap

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRunWithCanceledContextReturnsCleanly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.NoError(t, Run(ctx))
}

func TestWatchContext(t *testing.T) {
	t.Run("cancellation calls quit once and exits", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		appCtx, cancelApp := context.WithCancel(context.Background())
		defer cancelApp()
		var calls atomic.Int32

		done := watchContext(ctx, appCtx, func() { calls.Add(1) })
		cancel()
		<-done
		require.Equal(t, int32(1), calls.Load())
	})

	t.Run("already canceled context calls quit", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		appCtx, cancelApp := context.WithCancel(context.Background())
		defer cancelApp()
		var calls atomic.Int32

		done := watchContext(ctx, appCtx, func() { calls.Add(1) })
		<-done
		require.Equal(t, int32(1), calls.Load())
	})

	t.Run("app context ending first skips quit", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		appCtx, cancelApp := context.WithCancel(context.Background())
		var calls atomic.Int32

		done := watchContext(ctx, appCtx, func() { calls.Add(1) })
		cancelApp()
		<-done
		cancel()
		require.Zero(t, calls.Load())
	})

	t.Run("finished app context suppresses pre-canceled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		appCtx, cancelApp := context.WithCancel(context.Background())
		cancelApp()
		var calls atomic.Int32

		done := watchContext(ctx, appCtx, func() { calls.Add(1) })
		<-done
		require.Zero(t, calls.Load())
	})

	t.Run("nil quit is a no-op", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		<-watchContext(ctx, nil, nil)
	})

	t.Run("nil app context defaults to background", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var calls atomic.Int32
		done := watchContext(ctx, nil, func() { calls.Add(1) })
		cancel()
		<-done
		require.Equal(t, int32(1), calls.Load())
	})
}
