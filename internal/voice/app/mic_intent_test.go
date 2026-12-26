package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

type intentResult struct {
	applied bool
	err     error
}

type gatedDialogue struct {
	ports.Dialogue
	blockID string
	block   func()
}

func (g *gatedDialogue) Messages(ctx context.Context, conversationID string, limit int) ([]ports.DialogueMessage, error) {
	if conversationID == g.blockID && g.block != nil {
		g.block()
	}
	return g.Dialogue.Messages(ctx, conversationID, limit)
}

func TestSetMicIntentSlowValidationSupersededByNewerEnable(t *testing.T) {
	env := newTestEnv(t)
	second := env.dialogue.createConversation("Second")
	started := make(chan struct{}, 1)
	gate := make(chan struct{})
	var releaseGate sync.Once
	defer releaseGate.Do(func() { close(gate) })
	env.conversations = &gatedDialogue{
		Dialogue: env.dialogue,
		blockID:  string(env.convID),
		block: func() {
			started <- struct{}{}
			<-gate
		},
	}
	env.start()

	oldResult := make(chan intentResult, 1)
	go func() {
		applied, err := env.svc.SetMicIntent(context.Background(), 1, string(env.convID))
		oldResult <- intentResult{applied: applied, err: err}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("old enable did not reach validation")
	}

	applied, err := env.svc.SetMicIntent(context.Background(), 2, second)
	require.NoError(t, err)
	require.True(t, applied)

	releaseGate.Do(func() { close(gate) })
	select {
	case res := <-oldResult:
		require.NoError(t, res.err)
		require.False(t, res.applied)
	case <-time.After(3 * time.Second):
		t.Fatal("superseded validation did not return")
	}

	require.Equal(t, 1, env.input.openCount())
	require.True(t, env.svc.GetVoiceStatus().MicEnabled)
	env.waitFor("conversation stays on the newer enable", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.ConversationID == second && ev.MicEnabled
	})
	env.disableMic()
}

func TestSetMicIntentSlowValidationSupersededByOff(t *testing.T) {
	env := newTestEnv(t)
	started := make(chan struct{}, 1)
	gate := make(chan struct{})
	var releaseGate sync.Once
	defer releaseGate.Do(func() { close(gate) })
	env.conversations = &gatedDialogue{
		Dialogue: env.dialogue,
		blockID:  string(env.convID),
		block: func() {
			started <- struct{}{}
			<-gate
		},
	}
	env.start()

	oldResult := make(chan intentResult, 1)
	go func() {
		applied, err := env.svc.SetMicIntent(context.Background(), 1, string(env.convID))
		oldResult <- intentResult{applied: applied, err: err}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("old enable did not reach validation")
	}

	applied, err := env.svc.SetMicIntent(context.Background(), 2, "")
	require.NoError(t, err)
	require.True(t, applied)
	require.False(t, env.svc.GetVoiceStatus().MicEnabled)

	releaseGate.Do(func() { close(gate) })
	select {
	case res := <-oldResult:
		require.NoError(t, res.err)
		require.False(t, res.applied)
	case <-time.After(3 * time.Second):
		t.Fatal("superseded validation did not return")
	}

	require.Equal(t, 0, env.input.openCount())
	require.False(t, env.svc.GetVoiceStatus().MicEnabled)
	require.Equal(t, domain.VoiceIdle, env.svc.GetVoiceStatus().State)
}

func TestSetMicIntentPendingOpenSupersededByNewerEnable(t *testing.T) {
	env := newTestEnv(t)
	second := env.dialogue.createConversation("Second")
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
		applied, err := env.svc.SetMicIntent(context.Background(), 1, string(env.convID))
		oldResult <- intentResult{applied: applied, err: err}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("old enable did not reach OpenCapture")
	}

	applied, err := env.svc.SetMicIntent(context.Background(), 2, second)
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
	env.waitFor("conversation is the newer enable", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.ConversationID == second && ev.MicEnabled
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
		applied, err := env.svc.SetMicIntent(context.Background(), 1, string(env.convID))
		oldResult <- intentResult{applied: applied, err: err}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("old enable did not reach OpenCapture")
	}

	applied, err := env.svc.SetMicIntent(context.Background(), 2, "")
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

func TestSetMicIntentFailedNewerValidationFencesPendingOpen(t *testing.T) {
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
		applied, err := env.svc.SetMicIntent(context.Background(), 1, string(env.convID))
		oldResult <- intentResult{applied: applied, err: err}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("old enable did not reach OpenCapture")
	}

	applied, err := env.svc.SetMicIntent(context.Background(), 2, "conv_missing")
	require.ErrorIs(t, err, ports.ErrDialogueNotFound)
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
}

func TestSetMicIntentFailedNewerValidationFencesOlderValidation(t *testing.T) {
	env := newTestEnv(t)
	started := make(chan struct{}, 1)
	gate := make(chan struct{})
	var releaseGate sync.Once
	defer releaseGate.Do(func() { close(gate) })
	env.conversations = &gatedDialogue{
		Dialogue: env.dialogue,
		blockID:  string(env.convID),
		block: func() {
			started <- struct{}{}
			<-gate
		},
	}
	env.start()

	oldResult := make(chan intentResult, 1)
	go func() {
		applied, err := env.svc.SetMicIntent(context.Background(), 1, string(env.convID))
		oldResult <- intentResult{applied: applied, err: err}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("old enable did not reach validation")
	}

	applied, err := env.svc.SetMicIntent(context.Background(), 2, "conv_missing")
	require.ErrorIs(t, err, ports.ErrDialogueNotFound)
	require.False(t, applied)

	releaseGate.Do(func() { close(gate) })
	select {
	case res := <-oldResult:
		require.NoError(t, res.err)
		require.False(t, res.applied)
	case <-time.After(3 * time.Second):
		t.Fatal("superseded validation did not return")
	}

	require.Equal(t, 0, env.input.openCount())
	require.False(t, env.svc.GetVoiceStatus().MicEnabled)
}

func TestSetMicIntentSequenceAndErrors(t *testing.T) {
	env := newTestEnv(t).start()

	applied, err := env.svc.SetMicIntent(context.Background(), 0, string(env.convID))
	require.ErrorIs(t, err, ErrInvalidMicSequence)
	require.False(t, applied)

	applied, err = env.svc.SetMicIntent(context.Background(), 2, string(env.convID))
	require.NoError(t, err)
	require.True(t, applied)

	// Out-of-order older intent is stale and must not turn the mic off.
	applied, err = env.svc.SetMicIntent(context.Background(), 1, "")
	require.NoError(t, err)
	require.False(t, applied)
	require.True(t, env.svc.GetVoiceStatus().MicEnabled)

	// Reusing an accepted sequence is stale.
	applied, err = env.svc.SetMicIntent(context.Background(), 2, "")
	require.NoError(t, err)
	require.False(t, applied)
	require.True(t, env.svc.GetVoiceStatus().MicEnabled)

	applied, err = env.svc.SetMicIntent(context.Background(), 3, "")
	require.NoError(t, err)
	require.True(t, applied)
	require.False(t, env.svc.GetVoiceStatus().MicEnabled)

	applied, err = env.svc.SetMicIntent(context.Background(), 4, "")
	require.NoError(t, err)
	require.True(t, applied)

	applied, err = env.svc.SetMicIntent(context.Background(), 5, "   ")
	require.ErrorIs(t, err, ErrInvalidConversationID)
	require.False(t, applied)

	applied, err = env.svc.SetMicIntent(context.Background(), 6, "conv_missing")
	require.ErrorIs(t, err, ports.ErrDialogueNotFound)
	require.False(t, applied)
	require.Equal(t, 1, env.input.openCount())

	env.input.openErr = errors.New("no device")
	applied, err = env.svc.SetMicIntent(context.Background(), 7, string(env.convID))
	require.ErrorContains(t, err, "no device")
	require.False(t, applied)
	require.False(t, env.svc.GetVoiceStatus().MicEnabled)
	env.input.openErr = nil

	applied, err = env.svc.SetMicIntent(context.Background(), 8, string(env.convID))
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

	applied, err := env.svc.SetMicIntent(context.Background(), 1, string(env.convID))
	require.ErrorIs(t, err, ErrUnavailable)
	require.False(t, applied)

	applied, err = env.svc.SetMicIntent(context.Background(), 2, "")
	require.NoError(t, err)
	require.True(t, applied)
}
