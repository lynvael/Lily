package app

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
)

func TestUnavailableBackend(t *testing.T) {
	tests := []struct {
		name       string
		initial    float64
		volume     float64
		wantVolume float64
	}{
		{name: "default volume", initial: 1, volume: 0.5, wantVolume: 0.5},
		{name: "zero", initial: 1, volume: 0, wantVolume: 0},
		{name: "clamps above one", initial: 1, volume: 2, wantVolume: 1},
		{name: "clamps below zero", initial: 0.3, volume: -1, wantVolume: 0},
		{name: "ignores NaN", initial: 0.4, volume: math.NaN(), wantVolume: 0.4},
		{name: "ignores Inf", initial: 0.4, volume: math.Inf(1), wantVolume: 0.4},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := NewUnavailableBackend(tc.initial)
			backend.SetVolume(tc.volume)
			status := backend.GetVoiceStatus()
			require.Equal(t, "idle", string(status.State))
			require.Equal(t, domain.VoiceIdle, status.State)
			require.False(t, status.Available)
			require.False(t, status.MicEnabled)
			require.Equal(t, tc.wantVolume, status.Volume)

			applied, err := backend.SetMicIntent(context.Background(), 1, true)
			require.ErrorIs(t, err, ErrUnavailable)
			require.False(t, applied)
			_, err = backend.SetMicIntent(context.Background(), 2, false)
			require.NoError(t, err)

			devices, err := backend.ListAudioDevices(context.Background())
			require.NoError(t, err)
			require.NotNil(t, devices.Inputs)
			require.NotNil(t, devices.Outputs)
			require.Empty(t, devices.Inputs)
			require.Empty(t, devices.Outputs)
			require.ErrorIs(t, backend.StartMicMonitor(context.Background(), "mic-1"), ErrUnavailable)
			require.NoError(t, backend.StopMicMonitor(context.Background()))
			require.NoError(t, backend.StopPlayback(context.Background(), "msg_1"))
		})
	}
}

func TestUnavailableBackendInitialVolumeClampsAndHandlesInvalid(t *testing.T) {
	require.Equal(t, 1.0, NewUnavailableBackend(2).GetVoiceStatus().Volume)
	require.Equal(t, 0.0, NewUnavailableBackend(-1).GetVoiceStatus().Volume)
	require.Equal(t, 1.0, NewUnavailableBackend(math.NaN()).GetVoiceStatus().Volume)
	require.Equal(t, 1.0, NewUnavailableBackend(math.Inf(-1)).GetVoiceStatus().Volume)
}

func TestUnavailableBackendSetMicIntentSequenceValidation(t *testing.T) {
	backend := NewUnavailableBackend(1)
	for _, sequence := range []int64{0, -1} {
		applied, err := backend.SetMicIntent(context.Background(), sequence, true)
		require.ErrorIs(t, err, ErrInvalidMicSequence)
		require.False(t, applied)
	}

	applied, err := backend.SetMicIntent(context.Background(), 1, false)
	require.NoError(t, err)
	require.True(t, applied)

	applied, err = backend.SetMicIntent(context.Background(), 2, true)
	require.ErrorIs(t, err, ErrUnavailable)
	require.False(t, applied)
}
