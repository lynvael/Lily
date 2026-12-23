package bootstrap

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type fakeSettingsStore struct {
	settings settingsdomain.Settings
	err      error
}

func (f *fakeSettingsStore) Load(context.Context) (settingsdomain.Settings, error) {
	if f.err != nil {
		return settingsdomain.Settings{}, f.err
	}
	return f.settings, nil
}

func (f *fakeSettingsStore) Save(context.Context, settingsdomain.Settings) error {
	return nil
}

func newTestSettingsService(t *testing.T, store *fakeSettingsStore) *settingsapp.Service {
	t.Helper()
	return settingsapp.New(store)
}

func TestUnavailableVoiceBackend(t *testing.T) {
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
			backend := newUnavailableVoiceBackend(tc.initial)
			backend.SetVolume(tc.volume)
			status := backend.GetVoiceStatus()
			require.Equal(t, "idle", string(status.State))
			require.False(t, status.Available)
			require.False(t, status.MicEnabled)
			require.Equal(t, tc.wantVolume, status.Volume)

			err := backend.EnableMic(context.Background(), "conv_1")
			require.ErrorIs(t, err, voiceapp.ErrUnavailable)
			require.NoError(t, backend.DisableMic(context.Background()))
		})
	}
}

func TestSettingsAudioProfiles(t *testing.T) {
	restored, err := settingsdomain.RestoreSettings(
		convdomain.ModelProfile{},
		"stt-1",
		"tts-1",
		0.6,
		"mita",
		true,
		time.Now(),
	)
	require.NoError(t, err)

	tests := []struct {
		name     string
		settings settingsdomain.Settings
		storeErr error
		check    func(t *testing.T, profiles *settingsAudioProfiles)
	}{
		{
			name:     "active profiles and preferences",
			settings: restored,
			check: func(t *testing.T, profiles *settingsAudioProfiles) {
				stt, err := profiles.ActiveSTTProfile(context.Background())
				require.NoError(t, err)
				require.Equal(t, engines.ProfileID("stt-1"), stt)

				tts, err := profiles.ActiveTTSProfile(context.Background())
				require.NoError(t, err)
				require.Equal(t, engines.ProfileID("tts-1"), tts)

				volume, err := profiles.PlaybackVolume(context.Background())
				require.NoError(t, err)
				require.Equal(t, 0.6, volume)

				voice, err := profiles.TTSVoice(context.Background())
				require.NoError(t, err)
				require.Equal(t, "mita", voice)

				bargeIn, err := profiles.BargeInEnabled(context.Background())
				require.NoError(t, err)
				require.True(t, bargeIn)
			},
		},
		{
			name:     "no active stt profile",
			settings: settingsdomain.NewSettings(time.Now()),
			check: func(t *testing.T, profiles *settingsAudioProfiles) {
				_, err := profiles.ActiveSTTProfile(context.Background())
				require.ErrorIs(t, err, voiceports.ErrNoActiveProfile)
			},
		},
		{
			name:     "no active tts profile",
			settings: settingsdomain.NewSettings(time.Now()),
			check: func(t *testing.T, profiles *settingsAudioProfiles) {
				_, err := profiles.ActiveTTSProfile(context.Background())
				require.ErrorIs(t, err, voiceports.ErrNoActiveProfile)
			},
		},
		{
			name:     "store error wraps in preferences and profiles",
			storeErr: errors.New("disk failed"),
			check: func(t *testing.T, profiles *settingsAudioProfiles) {
				_, err := profiles.ActiveSTTProfile(context.Background())
				require.ErrorContains(t, err, "bootstrap: active stt profile: settings: load: disk failed")

				_, err = profiles.ActiveTTSProfile(context.Background())
				require.ErrorContains(t, err, "bootstrap: active tts profile: settings: load: disk failed")

				_, err = profiles.BargeInEnabled(context.Background())
				require.ErrorContains(t, err, "bootstrap: barge-in preference")

				_, err = profiles.PlaybackVolume(context.Background())
				require.ErrorContains(t, err, "bootstrap: playback volume preference")

				_, err = profiles.TTSVoice(context.Background())
				require.ErrorContains(t, err, "bootstrap: tts voice preference")
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeSettingsStore{settings: tc.settings, err: tc.storeErr}
			profiles := &settingsAudioProfiles{settings: newTestSettingsService(t, store)}
			tc.check(t, profiles)
		})
	}
}

func TestAudioRegistryFactories(t *testing.T) {
	sttRegistry, err := newSTTRegistry()
	require.NoError(t, err)
	require.Len(t, sttRegistry.List(), 1)

	ttsRegistry, err := newTTSRegistry()
	require.NoError(t, err)
	require.Len(t, ttsRegistry.List(), 2)

	transcribers := &registryTranscriberFactory{
		registry: sttRegistry,
		profiles: []engines.Profile{{ID: "stt-1", Engine: "openai", Type: engines.EngineSTT}},
	}
	_, err = transcribers.Build(context.Background(), "missing")
	require.ErrorContains(t, err, "unknown stt profile")

	synthesizers := &registrySynthesizerFactory{
		registry: ttsRegistry,
		profiles: []engines.Profile{{ID: "tts-1", Engine: "omnivoice", Type: engines.EngineTTS}},
	}
	_, err = synthesizers.Build(context.Background(), "missing")
	require.ErrorContains(t, err, "unknown tts profile")

	found, ok := findProfile([]engines.Profile{{ID: "a"}, {ID: "b"}}, "b")
	require.True(t, ok)
	require.Equal(t, engines.ProfileID("b"), found.ID)
	_, ok = findProfile(nil, "b")
	require.False(t, ok)
}
