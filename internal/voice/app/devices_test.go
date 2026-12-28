package app

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestListAudioDevicesService(t *testing.T) {
	devices := ports.AudioDevices{
		Inputs:  []ports.AudioDevice{{ID: "mic-1", Name: "USB Mic", IsDefault: true}},
		Outputs: []ports.AudioDevice{{ID: "spk-1", Name: "Speakers"}},
	}
	tests := []struct {
		name     string
		setup    func(env *testEnv)
		want     ports.AudioDevices
		wantErr  error
		wantText string
	}{
		{
			name:  "available returns devices",
			setup: func(env *testEnv) { env.devices = &fakeAudioDevices{devices: devices} },
			want:  devices,
		},
		{
			name: "lister error wrapped",
			setup: func(env *testEnv) {
				env.devices = &fakeAudioDevices{err: fmt.Errorf("%w: backend down", ports.ErrDeviceUnavailable)}
			},
			wantErr:  ports.ErrDeviceUnavailable,
			wantText: "voice: list audio devices",
		},
		{
			name:     "nil lister",
			wantErr:  ports.ErrDeviceUnavailable,
			wantText: "no device lister",
		},
		{
			name: "unavailable service",
			setup: func(env *testEnv) {
				env.devices = &fakeAudioDevices{devices: devices}
				env.input = nil
				env.output = nil
			},
			wantErr: ErrUnavailable,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			if tc.setup != nil {
				tc.setup(env)
			}
			env.start()

			got, err := env.svc.ListAudioDevices(context.Background())
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				if tc.wantText != "" {
					require.ErrorContains(t, err, tc.wantText)
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}

	t.Run("stopped service", func(t *testing.T) {
		env := newTestEnv(t)
		env.devices = &fakeAudioDevices{devices: devices}
		env.start()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, env.svc.Stop(ctx))

		_, err := env.svc.ListAudioDevices(context.Background())
		require.ErrorIs(t, err, ErrStopped)
	})

	t.Run("canceled context", func(t *testing.T) {
		env := newTestEnv(t)
		env.devices = &fakeAudioDevices{devices: devices}
		env.start()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := env.svc.ListAudioDevices(ctx)
		require.ErrorIs(t, err, context.Canceled)
	})
}

func TestCaptureDeviceSelection(t *testing.T) {
	tests := []struct {
		name       string
		device     string
		prefErr    error
		openErr    error
		wantDevice string
		wantErrIs  error
		wantErr    string
	}{
		{name: "selected device forwarded", device: "mic-1", wantDevice: "mic-1"},
		{
			name:       "preference read error falls back to default",
			prefErr:    errors.New("settings down"),
			wantDevice: "",
		},
		{
			name:       "device open error propagates without fallback",
			device:     "mic-1",
			openErr:    fmt.Errorf("%w: mic-1 unplugged", ports.ErrDeviceUnavailable),
			wantDevice: "mic-1",
			wantErrIs:  ports.ErrDeviceUnavailable,
			wantErr:    "mic-1 unplugged",
		},
		{
			name:       "invalid device error propagates",
			device:     "zz",
			openErr:    fmt.Errorf("%w: bad id", ports.ErrInvalidDevice),
			wantDevice: "zz",
			wantErrIs:  ports.ErrInvalidDevice,
			wantErr:    "bad id",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.prefs.setAudioInputDevice(tc.device, tc.prefErr)
			env.input.openErr = tc.openErr
			env.start()

			err := env.svc.EnableMic(context.Background(), string(env.convID))
			if tc.wantErr != "" {
				require.ErrorContains(t, err, "voice: open capture")
				require.ErrorIs(t, err, tc.wantErrIs)
				require.ErrorContains(t, err, tc.wantErr)
				require.Equal(t, domain.VoiceIdle, env.svc.GetVoiceStatus().State)
				require.False(t, env.svc.GetVoiceStatus().MicEnabled)
			} else {
				require.NoError(t, err)
				env.waitState(domain.VoiceListening)
			}

			reqs := env.input.requestSnapshot()
			require.Len(t, reqs, 1, "capture open must not fall back to another microphone")
			require.Equal(t, ports.CaptureRequest{DeviceID: tc.wantDevice}, reqs[0])
		})
	}
}

func TestPlaybackDeviceFallback(t *testing.T) {
	deviceErr := fmt.Errorf("%w: device gone", ports.ErrDeviceUnavailable)
	invalidErr := fmt.Errorf("%w: bad id", ports.ErrInvalidDevice)
	defaultReq := ports.PlaybackRequest{SampleRate: 48000, Channels: 2}
	deviceReq := ports.PlaybackRequest{SampleRate: 48000, Channels: 2, DeviceID: "spk-1"}

	tests := []struct {
		name       string
		device     string
		prefErr    error
		openErrs   map[int]error
		openErr    error
		wantReqs   []ports.PlaybackRequest
		wantFailed bool
	}{
		{
			name:     "selected device used",
			device:   "spk-1",
			wantReqs: []ports.PlaybackRequest{deviceReq},
		},
		{
			name:     "unavailable device falls back to default",
			device:   "spk-1",
			openErrs: map[int]error{1: deviceErr},
			wantReqs: []ports.PlaybackRequest{deviceReq, defaultReq},
		},
		{
			name:     "invalid device falls back to default",
			device:   "spk-1",
			openErrs: map[int]error{1: invalidErr},
			wantReqs: []ports.PlaybackRequest{deviceReq, defaultReq},
		},
		{
			name:       "default retry failure is reported",
			device:     "spk-1",
			openErrs:   map[int]error{1: deviceErr, 2: deviceErr},
			wantReqs:   []ports.PlaybackRequest{deviceReq, defaultReq},
			wantFailed: true,
		},
		{
			name:       "non-device error is not retried",
			device:     "spk-1",
			openErrs:   map[int]error{1: ports.ErrInvalidRequest},
			wantReqs:   []ports.PlaybackRequest{deviceReq},
			wantFailed: true,
		},
		{
			name:       "default device error is not retried",
			openErr:    deviceErr,
			wantReqs:   []ports.PlaybackRequest{defaultReq},
			wantFailed: true,
		},
		{
			name:     "preference read error uses default",
			prefErr:  errors.New("settings down"),
			wantReqs: []ports.PlaybackRequest{defaultReq},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.prefs.setAudioOutputDevice(tc.device, tc.prefErr)
			for call, err := range tc.openErrs {
				env.output.setOpenErrByCall(call, err)
			}
			env.output.openErr = tc.openErr
			env.dialogue.addReply("Hello.")
			env.start()
			env.enableMic()

			mark := env.stateMark()
			env.feedSegment(8)
			if tc.wantFailed {
				ev := env.waitLastStateError(domain.VoiceListening)
				require.Equal(t, "speech synthesis failed", ev.Error)
			} else {
				env.waitLastStateAfter(mark, domain.VoiceListening, "")
			}
			_, reqs := env.output.snapshot()
			require.Equal(t, tc.wantReqs, reqs)
		})
	}
}

func TestCaptureReadErrorTurnsMicOff(t *testing.T) {
	env := newTestEnv(t)
	env.start()
	env.enableMic()
	stream := env.input.currentStream()
	mark := env.stateMark()
	stream.fail(errors.New("device unplugged"))

	ev := env.waitLastStateAfter(mark, domain.VoiceIdle, "microphone is unavailable")
	require.Contains(t, ev.Error, "device unplugged")
	require.False(t, ev.MicEnabled)
	status := env.svc.GetVoiceStatus()
	require.Equal(t, domain.VoiceIdle, status.State)
	require.False(t, status.MicEnabled)
	env.waitFor("capture cleared", func() bool {
		cleared := false
		if env.svc.postWait(context.Background(), func() { cleared = env.svc.capture == nil }) {
			return cleared
		}
		return false
	})
	require.True(t, stream.closed.Load())

	// The pipeline recovers: the mic can be enabled again.
	env.enableMic()
	require.Equal(t, 2, env.input.openCount())
}

func TestNewServiceRejectsNonPositiveMicLevelInterval(t *testing.T) {
	env := newTestEnv(t)
	deps := Dependencies{
		Conversations: env.dialogue,
		Profiles:      env.profiles,
		Preferences:   env.prefs,
		Interruptions: env.arbiter,
	}
	svc, err := NewService(context.Background(), deps, WithMicLevelInterval(0))
	require.ErrorIs(t, err, ErrInvalidOption)
	require.Nil(t, svc)

	svc, err = NewService(context.Background(), deps, WithMicLevelInterval(-time.Millisecond))
	require.ErrorIs(t, err, ErrInvalidOption)
	require.Nil(t, svc)
}
