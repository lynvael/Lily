package audioprefs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	settingsports "github.com/lynvael/Lily/internal/settings/ports"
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

func (f *fakeSettingsStore) Save(context.Context, settingsdomain.Settings) error { return nil }

type fakeProfileStore struct{ catalog settingsdomain.ProfileCatalog }

func (f *fakeProfileStore) Load(context.Context) (settingsdomain.ProfileCatalog, error) {
	return f.catalog, nil
}

func (f *fakeProfileStore) Save(context.Context, settingsdomain.ProfileCatalog) error { return nil }

type fakeEngineCatalog struct{}

func (fakeEngineCatalog) List(context.Context, engines.EngineType) ([]engines.Descriptor, error) {
	return nil, nil
}

func (fakeEngineCatalog) ValidateProfile(context.Context, engines.Profile) error { return nil }

type fakeSecretStore struct{}

func (fakeSecretStore) Status(context.Context, string) (settingsports.SecretStatus, error) {
	return settingsports.SecretStatus{Source: settingsports.SecretSourceNone}, nil
}

func (fakeSecretStore) KeyringAvailable(context.Context) bool     { return false }
func (fakeSecretStore) Set(context.Context, string, string) error { return nil }
func (fakeSecretStore) Delete(context.Context, string) error      { return nil }

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func baseCatalog(t *testing.T) settingsdomain.ProfileCatalog {
	t.Helper()
	catalog := settingsdomain.NewProfileCatalog()
	profiles := []engines.Profile{
		{
			ID: "llm-1", Engine: "openai", Type: engines.EngineLLM,
			Endpoint: "https://api.example.com/v1", Model: "gpt-x",
		},
		{
			ID: "stt-1", Engine: "openai", Type: engines.EngineSTT,
			Endpoint: "https://stt.example.com/v1", Model: "whisper",
		},
		{
			ID: "tts-1", Engine: "openai", Type: engines.EngineTTS,
			Endpoint: "https://tts.example.com/v1", Model: "tts-1",
		},
		{
			ID: "decision-1", Engine: "decisions", Type: engines.EngineDecision,
			Endpoint: "http://127.0.0.1:8088", Model: "jev-1",
		},
	}
	for _, profile := range profiles {
		_, err := catalog.Add(profile)
		require.NoError(t, err)
	}
	return catalog
}

func newTestSettingsService(t *testing.T, store *fakeSettingsStore) *settingsapp.Service {
	t.Helper()
	return settingsapp.New(
		store,
		&fakeProfileStore{catalog: baseCatalog(t)},
		fakeEngineCatalog{},
		fakeSecretStore{},
		settingsapp.WithLogger(discardLogger()),
	)
}

func TestAdapter(t *testing.T) {
	restored, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel: convdomain.ModelProfile{
			LLMProfile:   "llm-1",
			SystemPrompt: "You are Lily.",
			Params:       convdomain.DefaultGenerationParams(),
		},
		STTProfile:          "stt-1",
		TTSProfile:          "tts-1",
		ArbiterProfileID:    "decision-1",
		ArbiterSystemPrompt: "Judge the interruption.",
		ArbiterRetortPrompt: "  Snap back in character.  ",
		PlaybackVolume:      0.6,
		TTSVoice:            "mita",
		BargeIn:             true,
		MicrophoneEnabled:   true,
		LilyVoiceEnabled:    false,
		NoiseSuppression:    false,
		NoiseSuppressionDb:  25,
		MicSensitivityDb:    -42,
		FragmentSilenceMs:   settingsdomain.DefaultFragmentSilenceMs,
		SendSilenceMs:       settingsdomain.DefaultSendSilenceMs,
		TTSPhraseLimitRunes: 350,
		PreserveThinking:    true,
		AudioInputDevice:    "mic-1",
		AudioOutputDevice:   "spk-2",
		UpdatedAt:           time.Now(),
	})
	require.NoError(t, err)

	tests := []struct {
		name     string
		settings settingsdomain.Settings
		storeErr error
		check    func(t *testing.T, adapter *Adapter)
	}{
		{
			name:     "active profiles and preferences",
			settings: restored,
			check: func(t *testing.T, a *Adapter) {
				ctx := context.Background()
				stt, err := a.ActiveSTTProfile(ctx)
				require.NoError(t, err)
				require.Equal(t, engines.ProfileID("stt-1"), stt)

				tts, err := a.ActiveTTSProfile(ctx)
				require.NoError(t, err)
				require.Equal(t, engines.ProfileID("tts-1"), tts)

				volume, err := a.PlaybackVolume(ctx)
				require.NoError(t, err)
				require.Equal(t, 0.6, volume)

				voice, err := a.TTSVoice(ctx)
				require.NoError(t, err)
				require.Equal(t, "mita", voice)

				phraseLimit, err := a.TTSPhraseLimitRunes(ctx)
				require.NoError(t, err)
				require.Equal(t, 350, phraseLimit)

				capture, err := a.CapturePreferences(ctx)
				require.NoError(t, err)
				require.True(t, capture.BargeIn)
				require.Equal(t, -42, capture.MicSensitivityDb)

				microphone, err := a.MicrophoneEnabled(ctx)
				require.NoError(t, err)
				require.True(t, microphone)

				lilyVoice, err := a.LilyVoiceEnabled(ctx)
				require.NoError(t, err)
				require.False(t, lilyVoice)

				noise, err := a.NoiseSuppression(ctx)
				require.NoError(t, err)
				require.Equal(t, voiceports.NoiseSuppression{Enabled: false, Db: 25}, noise)

				inputDevice, err := a.AudioInputDevice(ctx)
				require.NoError(t, err)
				require.Equal(t, "mic-1", inputDevice)

				outputDevice, err := a.AudioOutputDevice(ctx)
				require.NoError(t, err)
				require.Equal(t, "spk-2", outputDevice)
			},
		},
		{
			name:     "no active stt profile",
			settings: settingsdomain.NewSettings(time.Now()),
			check: func(t *testing.T, a *Adapter) {
				_, err := a.ActiveSTTProfile(context.Background())
				require.ErrorIs(t, err, voiceports.ErrNoActiveProfile)
			},
		},
		{
			name:     "no active tts profile",
			settings: settingsdomain.NewSettings(time.Now()),
			check: func(t *testing.T, a *Adapter) {
				_, err := a.ActiveTTSProfile(context.Background())
				require.ErrorIs(t, err, voiceports.ErrNoActiveProfile)
			},
		},
		{
			name:     "defaults when unset",
			settings: settingsdomain.NewSettings(time.Now()),
			check: func(t *testing.T, a *Adapter) {
				ctx := context.Background()
				noise, err := a.NoiseSuppression(ctx)
				require.NoError(t, err)
				require.Equal(t, voiceports.NoiseSuppression{Enabled: true, Db: 15}, noise)

				phraseLimit, err := a.TTSPhraseLimitRunes(ctx)
				require.NoError(t, err)
				require.Equal(t, 120, phraseLimit)

				inputDevice, err := a.AudioInputDevice(ctx)
				require.NoError(t, err)
				require.Empty(t, inputDevice)

				outputDevice, err := a.AudioOutputDevice(ctx)
				require.NoError(t, err)
				require.Empty(t, outputDevice)

				capture, err := a.CapturePreferences(ctx)
				require.NoError(t, err)
				require.True(t, capture.BargeIn)
				require.Equal(t, settingsdomain.DefaultMicSensitivityDb, capture.MicSensitivityDb)

				microphone, err := a.MicrophoneEnabled(ctx)
				require.NoError(t, err)
				require.True(t, microphone)

				lilyVoice, err := a.LilyVoiceEnabled(ctx)
				require.NoError(t, err)
				require.True(t, lilyVoice)
			},
		},
		{
			name:     "store error wraps in preferences and profiles",
			settings: restored,
			storeErr: errors.New("disk failed"),
			check: func(t *testing.T, a *Adapter) {
				ctx := context.Background()
				_, err := a.ActiveSTTProfile(ctx)
				require.ErrorContains(t, err, "bootstrap: active stt profile: settings: load: disk failed")

				_, err = a.ActiveTTSProfile(ctx)
				require.ErrorContains(t, err, "bootstrap: active tts profile: settings: load: disk failed")

				capture, err := a.CapturePreferences(ctx)
				require.ErrorIs(t, err, settingsapp.ErrNotLoaded)
				require.ErrorContains(t, err, "bootstrap: capture preferences")
				require.False(t, capture.BargeIn)
				require.Zero(t, capture.MicSensitivityDb)

				_, err = a.MicrophoneEnabled(ctx)
				require.ErrorIs(t, err, settingsapp.ErrNotLoaded)
				require.ErrorContains(t, err, "bootstrap: microphone enabled preference")

				_, err = a.LilyVoiceEnabled(ctx)
				require.ErrorIs(t, err, settingsapp.ErrNotLoaded)
				require.ErrorContains(t, err, "bootstrap: lily voice enabled preference")

				_, err = a.PlaybackVolume(ctx)
				require.ErrorContains(t, err, "bootstrap: playback volume preference")

				_, err = a.TTSVoice(ctx)
				require.ErrorContains(t, err, "bootstrap: tts voice preference")

				_, err = a.NoiseSuppression(ctx)
				require.ErrorContains(t, err, "bootstrap: noise suppression preference")

				_, err = a.TTSPhraseLimitRunes(ctx)
				require.ErrorContains(t, err, "bootstrap: tts phrase limit preference")

				_, err = a.AudioInputDevice(ctx)
				require.ErrorContains(t, err, "bootstrap: audio input device preference")

				_, err = a.AudioOutputDevice(ctx)
				require.ErrorContains(t, err, "bootstrap: audio output device preference")
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeSettingsStore{settings: tc.settings, err: tc.storeErr}
			adapter := New(newTestSettingsService(t, store))
			tc.check(t, adapter)
		})
	}
}

func TestAdapterVoiceCapabilitiesNotLoaded(t *testing.T) {
	store := &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())}
	adapter := New(newTestSettingsService(t, store))

	_, err := adapter.MicrophoneEnabled(context.Background())
	require.ErrorIs(t, err, settingsapp.ErrNotLoaded)
	require.ErrorContains(t, err, "bootstrap: microphone enabled preference: settings: not loaded")

	_, err = adapter.LilyVoiceEnabled(context.Background())
	require.ErrorIs(t, err, settingsapp.ErrNotLoaded)
	require.ErrorContains(t, err, "bootstrap: lily voice enabled preference: settings: not loaded")
}

func TestAdapterCapturePreferencesExplicitValues(t *testing.T) {
	stored := settingsdomain.NewSettings(time.Now())
	require.NoError(t, stored.UpdateBargeIn(false, time.Now()))
	require.NoError(t, stored.UpdateMicSensitivityDb(0, time.Now()))
	store := &fakeSettingsStore{settings: stored}
	settingsSvc := newTestSettingsService(t, store)
	require.NoError(t, settingsSvc.Load(context.Background()))
	adapter := New(settingsSvc)

	capture, err := adapter.CapturePreferences(context.Background())
	require.NoError(t, err)
	require.False(t, capture.BargeIn)
	require.Zero(t, capture.MicSensitivityDb)

	require.NoError(t, settingsSvc.UpdateMicSensitivityDb(context.Background(), -80))
	capture, err = adapter.CapturePreferences(context.Background())
	require.NoError(t, err)
	require.Equal(t, -80, capture.MicSensitivityDb)

	require.NoError(t, settingsSvc.UpdateBargeIn(context.Background(), true))
	capture, err = adapter.CapturePreferences(context.Background())
	require.NoError(t, err)
	require.True(t, capture.BargeIn)
	require.Equal(t, -80, capture.MicSensitivityDb)
}

func TestAdapterVoiceCapabilitiesExplicitFalse(t *testing.T) {
	stored := settingsdomain.NewSettings(time.Now())
	require.NoError(t, stored.UpdateMicrophoneEnabled(false, time.Now()))
	require.NoError(t, stored.UpdateLilyVoiceEnabled(false, time.Now()))
	store := &fakeSettingsStore{settings: stored}
	settingsSvc := newTestSettingsService(t, store)
	require.NoError(t, settingsSvc.Load(context.Background()))
	adapter := New(settingsSvc)

	microphone, err := adapter.MicrophoneEnabled(context.Background())
	require.NoError(t, err)
	require.False(t, microphone)

	lilyVoice, err := adapter.LilyVoiceEnabled(context.Background())
	require.NoError(t, err)
	require.False(t, lilyVoice)
}

func TestReadPlaybackVolumeFallsBackAndClamps(t *testing.T) {
	require.Equal(t, 1.0, ReadPlaybackVolume(context.Background(), nil, nil))

	settingsSvc := newTestSettingsService(t, &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())})
	require.NoError(t, settingsSvc.Load(context.Background()))
	require.Equal(t, 1.0, ReadPlaybackVolume(context.Background(), settingsSvc, discardLogger()))

	restored, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel:        convdomain.ModelProfile{},
		PlaybackVolume:      0.4,
		BargeIn:             true,
		MicrophoneEnabled:   true,
		LilyVoiceEnabled:    true,
		NoiseSuppression:    true,
		NoiseSuppressionDb:  15,
		MicSensitivityDb:    -50,
		FragmentSilenceMs:   settingsdomain.DefaultFragmentSilenceMs,
		SendSilenceMs:       settingsdomain.DefaultSendSilenceMs,
		TTSPhraseLimitRunes: 120,
		PreserveThinking:    true,
		UpdatedAt:           time.Now(),
	})
	require.NoError(t, err)
	otherSvc := newTestSettingsService(t, &fakeSettingsStore{settings: restored})
	require.NoError(t, otherSvc.Load(context.Background()))
	require.Equal(t, 0.4, ReadPlaybackVolume(context.Background(), otherSvc, discardLogger()))

	failed := newTestSettingsService(t, &fakeSettingsStore{err: errors.New("disk")})
	require.Equal(t, 1.0, ReadPlaybackVolume(context.Background(), failed, discardLogger()))

	require.Equal(t, 1.0, clampVolume(2))
	require.Equal(t, 0.0, clampVolume(-1))
	require.Equal(t, 0.5, clampVolume(0.5))
}
