package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/ui"
)

type recordingSettingsBackend struct {
	ui.SettingsBackend
	mu     sync.Mutex
	order  *[]string
	micErr error
	vvErr  error
	calls  int
}

func (f *recordingSettingsBackend) record(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.order != nil {
		*f.order = append(*f.order, "settings:"+name)
	}
}

func (f *recordingSettingsBackend) UpdateMicrophoneEnabled(context.Context, bool) error {
	f.record("microphoneEnabled")
	return f.micErr
}

func (f *recordingSettingsBackend) UpdateLilyVoiceEnabled(context.Context, bool) error {
	f.record("lilyVoiceEnabled")
	return f.vvErr
}

type recordingVoiceReconciler struct {
	mu    sync.Mutex
	order *[]string
	err   error
	calls int
}

func (f *recordingVoiceReconciler) ApplyVoicePreferences(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.order != nil {
		*f.order = append(*f.order, "voice:apply")
	}
	return f.err
}

func TestVoiceReconcilingSettingsCallsReconcileAfterSuccessfulWrite(t *testing.T) {
	tests := []struct {
		name      string
		call      func(w ui.SettingsBackend) error
		wantOrder []string
	}{
		{
			name: "microphone updated",
			call: func(w ui.SettingsBackend) error {
				return w.UpdateMicrophoneEnabled(context.Background(), false)
			},
			wantOrder: []string{"settings:microphoneEnabled", "voice:apply"},
		},
		{
			name: "lily voice updated",
			call: func(w ui.SettingsBackend) error {
				return w.UpdateLilyVoiceEnabled(context.Background(), false)
			},
			wantOrder: []string{"settings:lilyVoiceEnabled", "voice:apply"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var order []string
			settings := &recordingSettingsBackend{order: &order}
			voice := &recordingVoiceReconciler{order: &order}
			wrapped := wrapSettingsWithVoiceReconcile(settings, voice, nil)

			require.NoError(t, tc.call(wrapped))
			require.Equal(t, tc.wantOrder, order)
			require.Equal(t, 1, voice.calls)
		})
	}
}

func TestVoiceReconcilingSettingsSkipsReconcileOnWriteError(t *testing.T) {
	var order []string
	boom := errors.New("save failed")
	settings := &recordingSettingsBackend{order: &order, micErr: boom, vvErr: boom}
	voice := &recordingVoiceReconciler{order: &order}
	wrapped := wrapSettingsWithVoiceReconcile(settings, voice, nil)

	require.ErrorIs(t, wrapped.UpdateMicrophoneEnabled(context.Background(), true), boom)
	require.ErrorIs(t, wrapped.UpdateLilyVoiceEnabled(context.Background(), true), boom)
	require.Equal(t, []string{"settings:microphoneEnabled", "settings:lilyVoiceEnabled"}, order)
	require.Zero(t, voice.calls)
}

func TestVoiceReconcilingSettingsSwallowsAndLogsReconcileError(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	reconcileErr := errors.New("reconcile failed")
	settings := &recordingSettingsBackend{}
	voice := &recordingVoiceReconciler{err: reconcileErr}
	wrapped := wrapSettingsWithVoiceReconcile(settings, voice, logger)

	require.NoError(t, wrapped.UpdateMicrophoneEnabled(context.Background(), false))
	require.Equal(t, 1, voice.calls)
	require.Contains(t, logs.String(), "bootstrap: reconcile voice preferences")
	require.Contains(t, logs.String(), "microphoneEnabled")
	require.Contains(t, logs.String(), "reconcile failed")
}

func TestVoiceReconcilingSettingsUnavailableVoiceIsNoOp(t *testing.T) {
	settings := &recordingSettingsBackend{}
	wrapped := wrapSettingsWithVoiceReconcile(settings, &unavailableVoiceBackend{}, nil)

	require.NoError(t, wrapped.UpdateMicrophoneEnabled(context.Background(), false))
	require.NoError(t, wrapped.UpdateLilyVoiceEnabled(context.Background(), false))
	require.Equal(t, 2, settings.calls)
}
