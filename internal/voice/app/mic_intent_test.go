package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
)

type intentResult struct {
	applied bool
	err     error
}

func TestSetMicIntentPendingOpenSupersededByNewerEnable(t *testing.T) {
	env := newTestEnv(t)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	env.input.setOpenHook(func(ctx context.Context, call int) error {
		if call == 1 {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	})
	env.start()

	oldResult := make(chan intentResult, 1)
	go func() {
		applied, err := env.svc.SetMicIntent(context.Background(), 1, true)
		oldResult <- intentResult{applied: applied, err: err}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("old enable did not reach OpenCapture")
	}

	applied, err := env.svc.SetMicIntent(context.Background(), 2, true)
	require.NoError(t, err)
	require.True(t, applied)

	releaseOnce.Do(func() { close(release) })
	select {
	case res := <-oldResult:
		require.NoError(t, res.err)
		require.False(t, res.applied)
	case <-time.After(3 * time.Second):
		t.Fatal("superseded open did not return")
	}

	require.True(t, env.svc.GetVoiceStatus().MicEnabled)
	env.waitFor("newer enable applied", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.MicEnabled
	})
	env.disableMic()
}

func TestSetMicIntentPendingOpenSupersededByOff(t *testing.T) {
	env := newTestEnv(t)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	env.input.setOpenHook(func(ctx context.Context, call int) error {
		if call == 1 {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	})
	env.start()

	oldResult := make(chan intentResult, 1)
	go func() {
		applied, err := env.svc.SetMicIntent(context.Background(), 1, true)
		oldResult <- intentResult{applied: applied, err: err}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("old enable did not reach OpenCapture")
	}

	applied, err := env.svc.SetMicIntent(context.Background(), 2, false)
	require.NoError(t, err)
	require.True(t, applied)

	releaseOnce.Do(func() { close(release) })
	select {
	case res := <-oldResult:
		require.NoError(t, res.err)
		require.False(t, res.applied)
	case <-time.After(3 * time.Second):
		t.Fatal("superseded open did not return")
	}

	require.False(t, env.svc.GetVoiceStatus().MicEnabled)
	require.Equal(t, domain.VoiceIdle, env.svc.GetVoiceStatus().State)
}

func TestSetMicIntentSequenceAndErrors(t *testing.T) {
	env := newTestEnv(t).start()

	applied, err := env.svc.SetMicIntent(context.Background(), 0, true)
	require.ErrorIs(t, err, ErrInvalidMicSequence)
	require.False(t, applied)

	applied, err = env.svc.SetMicIntent(context.Background(), 2, true)
	require.NoError(t, err)
	require.True(t, applied)

	// Out-of-order older intent is stale and must not turn the mic off.
	applied, err = env.svc.SetMicIntent(context.Background(), 1, false)
	require.NoError(t, err)
	require.False(t, applied)
	require.True(t, env.svc.GetVoiceStatus().MicEnabled)

	// Reusing an accepted sequence is stale.
	applied, err = env.svc.SetMicIntent(context.Background(), 2, false)
	require.NoError(t, err)
	require.False(t, applied)
	require.True(t, env.svc.GetVoiceStatus().MicEnabled)

	applied, err = env.svc.SetMicIntent(context.Background(), 3, false)
	require.NoError(t, err)
	require.True(t, applied)
	require.False(t, env.svc.GetVoiceStatus().MicEnabled)

	applied, err = env.svc.SetMicIntent(context.Background(), 4, false)
	require.NoError(t, err)
	require.True(t, applied)

	env.input.openErr = errors.New("no device")
	applied, err = env.svc.SetMicIntent(context.Background(), 5, true)
	require.ErrorContains(t, err, "no device")
	require.False(t, applied)
	require.False(t, env.svc.GetVoiceStatus().MicEnabled)
	env.input.openErr = nil

	applied, err = env.svc.SetMicIntent(context.Background(), 6, true)
	require.NoError(t, err)
	require.True(t, applied)
	require.True(t, env.svc.GetVoiceStatus().MicEnabled)
	env.disableMic()
}

func TestSetMicIntentUnavailable(t *testing.T) {
	env := newTestEnv(t)
	env.input = nil
	env.output = nil
	env.vadFactory = nil
	env.sttFactory = nil
	env.ttsFactory = nil
	env.start()

	applied, err := env.svc.SetMicIntent(context.Background(), 1, true)
	require.ErrorIs(t, err, ErrUnavailable)
	require.False(t, applied)

	applied, err = env.svc.SetMicIntent(context.Background(), 2, false)
	require.NoError(t, err)
	require.True(t, applied)
}

func TestSetMicIntentFailedNewerEnableFencesPendingOpen(t *testing.T) {
	env := newTestEnv(t)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	env.input.setOpenHook(func(ctx context.Context, call int) error {
		if call == 1 {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	})
	env.start()

	oldResult := make(chan intentResult, 1)
	go func() {
		applied, err := env.svc.SetMicIntent(context.Background(), 1, true)
		oldResult <- intentResult{applied: applied, err: err}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("old enable did not reach OpenCapture")
	}

	env.input.mu.Lock()
	env.input.openErr = errors.New("no device")
	env.input.mu.Unlock()
	applied, err := env.svc.SetMicIntent(context.Background(), 2, true)
	require.ErrorContains(t, err, "no device")
	require.False(t, applied)

	releaseOnce.Do(func() { close(release) })
	select {
	case res := <-oldResult:
		require.NoError(t, res.err)
		require.False(t, res.applied)
	case <-time.After(3 * time.Second):
		t.Fatal("pending open did not return")
	}

	require.False(t, env.svc.GetVoiceStatus().MicEnabled)
	require.Equal(t, domain.VoiceIdle, env.svc.GetVoiceStatus().State)
	require.Zero(t, env.input.openCount())
}
