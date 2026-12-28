package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	conversationports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	lilydomain "github.com/lynvael/Lily/internal/lily/domain"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
	"github.com/lynvael/Lily/internal/platform/secrets"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	settingsports "github.com/lynvael/Lily/internal/settings/ports"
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

type fakeProfileStore struct {
	catalog settingsdomain.ProfileCatalog
	saved   int
}

func (f *fakeProfileStore) Load(context.Context) (settingsdomain.ProfileCatalog, error) {
	return f.catalog, nil
}

func (f *fakeProfileStore) Save(_ context.Context, catalog settingsdomain.ProfileCatalog) error {
	f.saved++
	f.catalog = catalog
	return nil
}

type fakeEngineCatalog struct {
	list        map[engines.EngineType][]engines.Descriptor
	listErr     error
	validateErr error
}

func (f *fakeEngineCatalog) List(
	_ context.Context,
	kind engines.EngineType,
) ([]engines.Descriptor, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.list[kind], nil
}

func (f *fakeEngineCatalog) ValidateProfile(context.Context, engines.Profile) error {
	return f.validateErr
}

type fakeSecretStore struct {
	err              error
	keyringAvailable bool
}

func (f *fakeSecretStore) Status(context.Context, string) (settingsports.SecretStatus, error) {
	return settingsports.SecretStatus{Source: settingsports.SecretSourceNone}, f.err
}

func (f *fakeSecretStore) KeyringAvailable(context.Context) bool { return f.keyringAvailable }

func (f *fakeSecretStore) Set(context.Context, string, string) error { return f.err }

func (f *fakeSecretStore) Delete(context.Context, string) error { return f.err }

type reachableKeyring struct{}

func (reachableKeyring) Get(context.Context, string) (string, error) {
	return "", secrets.ErrNotFound
}

func (reachableKeyring) Set(context.Context, string, string) error { return nil }

func (reachableKeyring) Delete(context.Context, string) error { return nil }

func baseBootstrapCatalog(t *testing.T) settingsdomain.ProfileCatalog {
	t.Helper()
	catalog := settingsdomain.NewProfileCatalog()
	profiles := []engines.Profile{
		{
			ID:       "openai-main",
			Engine:   "openai",
			Type:     engines.EngineLLM,
			Endpoint: "https://api.example.com/v1",
			Model:    "gpt-x",
			Params:   json.RawMessage(`{}`),
		},
		{
			ID:       "stt-1",
			Engine:   "openai",
			Type:     engines.EngineSTT,
			Endpoint: "https://stt.example.com/v1",
			Model:    "whisper",
		},
		{
			ID:       "tts-1",
			Engine:   "openai",
			Type:     engines.EngineTTS,
			Endpoint: "https://tts.example.com/v1",
			Model:    "tts-1",
		},
		{
			ID:       "decision-1",
			Engine:   "decisions",
			Type:     engines.EngineDecision,
			Endpoint: "http://127.0.0.1:8088",
			Model:    "jev-1",
			Params:   json.RawMessage(`{"confidence_threshold":0.5}`),
		},
	}
	for _, profile := range profiles {
		_, err := catalog.Add(profile)
		require.NoError(t, err)
	}
	return catalog
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestSettingsService(t *testing.T, store *fakeSettingsStore) *settingsapp.Service {
	t.Helper()
	return settingsapp.New(
		store,
		&fakeProfileStore{catalog: baseBootstrapCatalog(t)},
		&fakeEngineCatalog{},
		&fakeSecretStore{},
		settingsapp.WithLogger(discardLogger()),
	)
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

			applied, err := backend.SetMicIntent(context.Background(), 1, "conv_1")
			require.ErrorIs(t, err, voiceapp.ErrUnavailable)
			require.False(t, applied)
			_, err = backend.SetMicIntent(context.Background(), 2, "")
			require.NoError(t, err)

			devices, err := backend.ListAudioDevices(context.Background())
			require.NoError(t, err)
			require.NotNil(t, devices.Inputs)
			require.NotNil(t, devices.Outputs)
			require.Empty(t, devices.Inputs)
			require.Empty(t, devices.Outputs)
			require.ErrorIs(t, backend.StartMicMonitor(context.Background(), "mic-1"), voiceapp.ErrUnavailable)
			require.NoError(t, backend.StopMicMonitor(context.Background()))
		})
	}
}

func TestSettingsAudioProfiles(t *testing.T) {
	restored, err := settingsdomain.RestoreSettings(
		convdomain.ModelProfile{
			SystemPrompt: "You are Lily.",
			Params:       convdomain.DefaultGenerationParams(),
		},
		"stt-1",
		"tts-1",
		"decision-1",
		"Judge the interruption.",
		"  Snap back in character.  ",
		0.6,
		"mita",
		true,
		true,
		false,
		false,
		25,
		350,
		true,
		"mic-1",
		"spk-2",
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
				ctx := context.Background()
				stt, err := profiles.ActiveSTTProfile(ctx)
				require.NoError(t, err)
				require.Equal(t, engines.ProfileID("stt-1"), stt)

				tts, err := profiles.ActiveTTSProfile(ctx)
				require.NoError(t, err)
				require.Equal(t, engines.ProfileID("tts-1"), tts)

				volume, err := profiles.PlaybackVolume(ctx)
				require.NoError(t, err)
				require.Equal(t, 0.6, volume)

				voice, err := profiles.TTSVoice(ctx)
				require.NoError(t, err)
				require.Equal(t, "mita", voice)

				phraseLimit, err := profiles.TTSPhraseLimitRunes(ctx)
				require.NoError(t, err)
				require.Equal(t, 350, phraseLimit)

				bargeIn, err := profiles.BargeInEnabled(ctx)
				require.NoError(t, err)
				require.True(t, bargeIn)

				microphone, err := profiles.MicrophoneEnabled(ctx)
				require.NoError(t, err)
				require.True(t, microphone)

				lilyVoice, err := profiles.LilyVoiceEnabled(ctx)
				require.NoError(t, err)
				require.False(t, lilyVoice)

				noise, err := profiles.NoiseSuppression(ctx)
				require.NoError(t, err)
				require.Equal(t, voiceports.NoiseSuppression{Enabled: false, Db: 25}, noise)

				inputDevice, err := profiles.AudioInputDevice(ctx)
				require.NoError(t, err)
				require.Equal(t, "mic-1", inputDevice)

				outputDevice, err := profiles.AudioOutputDevice(ctx)
				require.NoError(t, err)
				require.Equal(t, "spk-2", outputDevice)

				snapshot, err := (&lilyInterruptionSettings{settings: profiles.settings}).InterruptionSettings(ctx)
				require.NoError(t, err)
				require.Equal(t, lilyports.InterruptionSettings{
					DecisionProfileID:    "decision-1",
					DecisionInstructions: "Judge the interruption.",
					MainSystemPrompt:     "You are Lily.",
					RetortPrompt:         "Snap back in character.",
				}, snapshot)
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
			name:     "empty arbiter config when disabled",
			settings: settingsdomain.NewSettings(time.Now()),
			check: func(t *testing.T, profiles *settingsAudioProfiles) {
				cfg, err := (&lilyInterruptionSettings{settings: profiles.settings}).InterruptionSettings(context.Background())
				require.NoError(t, err)
				require.Zero(t, cfg.DecisionProfileID)
				require.Empty(t, cfg.RetortPrompt)

				noise, err := profiles.NoiseSuppression(context.Background())
				require.NoError(t, err)
				require.Equal(t, voiceports.NoiseSuppression{Enabled: true, Db: 15}, noise)

				phraseLimit, err := profiles.TTSPhraseLimitRunes(context.Background())
				require.NoError(t, err)
				require.Equal(t, 120, phraseLimit)

				inputDevice, err := profiles.AudioInputDevice(context.Background())
				require.NoError(t, err)
				require.Empty(t, inputDevice)

				outputDevice, err := profiles.AudioOutputDevice(context.Background())
				require.NoError(t, err)
				require.Empty(t, outputDevice)

				bargeIn, err := profiles.BargeInEnabled(context.Background())
				require.NoError(t, err)
				require.True(t, bargeIn)

				microphone, err := profiles.MicrophoneEnabled(context.Background())
				require.NoError(t, err)
				require.True(t, microphone)

				lilyVoice, err := profiles.LilyVoiceEnabled(context.Background())
				require.NoError(t, err)
				require.True(t, lilyVoice)
			},
		},
		{
			name:     "store error wraps in preferences and profiles",
			settings: restored,
			storeErr: errors.New("disk failed"),
			check: func(t *testing.T, profiles *settingsAudioProfiles) {
				ctx := context.Background()
				_, err := profiles.ActiveSTTProfile(ctx)
				require.ErrorContains(t, err, "bootstrap: active stt profile: settings: load: disk failed")

				_, err = profiles.ActiveTTSProfile(ctx)
				require.ErrorContains(t, err, "bootstrap: active tts profile: settings: load: disk failed")

				bargeIn, err := profiles.BargeInEnabled(ctx)
				require.ErrorContains(t, err, "bootstrap: barge-in preference")
				require.False(t, bargeIn)

				_, err = profiles.MicrophoneEnabled(ctx)
				require.ErrorIs(t, err, settingsapp.ErrNotLoaded)
				require.ErrorContains(t, err, "bootstrap: microphone enabled preference")

				_, err = profiles.LilyVoiceEnabled(ctx)
				require.ErrorIs(t, err, settingsapp.ErrNotLoaded)
				require.ErrorContains(t, err, "bootstrap: lily voice enabled preference")

				_, err = profiles.PlaybackVolume(ctx)
				require.ErrorContains(t, err, "bootstrap: playback volume preference")

				_, err = profiles.TTSVoice(ctx)
				require.ErrorContains(t, err, "bootstrap: tts voice preference")

				_, err = profiles.NoiseSuppression(ctx)
				require.ErrorContains(t, err, "bootstrap: noise suppression preference")

				_, err = profiles.TTSPhraseLimitRunes(ctx)
				require.ErrorContains(t, err, "bootstrap: tts phrase limit preference")

				_, err = profiles.AudioInputDevice(ctx)
				require.ErrorContains(t, err, "bootstrap: audio input device preference")

				_, err = profiles.AudioOutputDevice(ctx)
				require.ErrorContains(t, err, "bootstrap: audio output device preference")

				_, err = (&lilyInterruptionSettings{settings: profiles.settings}).InterruptionSettings(ctx)
				require.ErrorContains(t, err, "bootstrap: arbiter config")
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

func TestSettingsAudioProfilesVoiceCapabilitiesNotLoaded(t *testing.T) {
	store := &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())}
	profiles := &settingsAudioProfiles{settings: newTestSettingsService(t, store)}

	_, err := profiles.MicrophoneEnabled(context.Background())
	require.ErrorIs(t, err, settingsapp.ErrNotLoaded)
	require.ErrorContains(t, err, "bootstrap: microphone enabled preference: settings: not loaded")

	_, err = profiles.LilyVoiceEnabled(context.Background())
	require.ErrorIs(t, err, settingsapp.ErrNotLoaded)
	require.ErrorContains(t, err, "bootstrap: lily voice enabled preference: settings: not loaded")
}

func TestSettingsAudioProfilesBargeInExplicitFalse(t *testing.T) {
	stored := settingsdomain.NewSettings(time.Now())
	require.NoError(t, stored.UpdateBargeIn(false, time.Now()))
	store := &fakeSettingsStore{settings: stored}
	profiles := &settingsAudioProfiles{settings: newTestSettingsService(t, store)}
	require.NoError(t, profiles.settings.Load(context.Background()))

	bargeIn, err := profiles.BargeInEnabled(context.Background())
	require.NoError(t, err)
	require.False(t, bargeIn)
}

func TestSettingsAudioProfilesVoiceCapabilitiesExplicitFalse(t *testing.T) {
	stored := settingsdomain.NewSettings(time.Now())
	require.NoError(t, stored.UpdateMicrophoneEnabled(false, time.Now()))
	require.NoError(t, stored.UpdateLilyVoiceEnabled(false, time.Now()))
	store := &fakeSettingsStore{settings: stored}
	profiles := &settingsAudioProfiles{settings: newTestSettingsService(t, store)}
	require.NoError(t, profiles.settings.Load(context.Background()))

	microphone, err := profiles.MicrophoneEnabled(context.Background())
	require.NoError(t, err)
	require.False(t, microphone)

	lilyVoice, err := profiles.LilyVoiceEnabled(context.Background())
	require.NoError(t, err)
	require.False(t, lilyVoice)
}

func newTestEngineCatalog(t *testing.T) (*engineCatalog, settingsdomain.ProfileCatalog) {
	t.Helper()
	llmRegistry, err := newLLMRegistry()
	require.NoError(t, err)
	sttRegistry, err := newSTTRegistry()
	require.NoError(t, err)
	ttsRegistry, err := newTTSRegistry()
	require.NoError(t, err)
	decisionRegistry, err := newDecisionRegistry()
	require.NoError(t, err)
	return &engineCatalog{
		llm:      llmRegistry,
		stt:      sttRegistry,
		tts:      ttsRegistry,
		decision: decisionRegistry,
	}, baseBootstrapCatalog(t)
}

func TestEngineCatalogValidatesProfiles(t *testing.T) {
	catalog, _ := newTestEngineCatalog(t)
	ctx := context.Background()

	tests := []struct {
		name     string
		kind     engines.EngineType
		profiles []engines.Profile
		wantErr  error
	}{
		{
			name: "valid decision profile",
			profiles: []engines.Profile{{
				ID:       "dec",
				Engine:   "decisions",
				Type:     engines.EngineDecision,
				Endpoint: "http://127.0.0.1:8088",
				Model:    "jev-1",
				Params:   json.RawMessage(`{"confidence_threshold":0.6}`),
			}},
		},
		{
			name: "decision threshold above one",
			profiles: []engines.Profile{{
				ID:       "dec",
				Engine:   "decisions",
				Type:     engines.EngineDecision,
				Endpoint: "http://127.0.0.1:8088",
				Model:    "jev-1",
				Params:   json.RawMessage(`{"confidence_threshold":2}`),
			}},
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "decision missing endpoint",
			profiles: []engines.Profile{{
				ID:     "dec",
				Engine: "decisions",
				Type:   engines.EngineDecision,
				Model:  "jev-1",
			}},
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "decision missing model",
			profiles: []engines.Profile{{
				ID:       "dec",
				Engine:   "decisions",
				Type:     engines.EngineDecision,
				Endpoint: "http://127.0.0.1:8088",
			}},
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "decision unknown engine",
			profiles: []engines.Profile{{
				ID:       "dec",
				Engine:   "missing",
				Type:     engines.EngineDecision,
				Endpoint: "http://127.0.0.1:8088",
				Model:    "jev-1",
			}},
			wantErr: engines.ErrUnknownEngine,
		},
		{
			name: "llm validator rejects empty endpoint",
			profiles: []engines.Profile{{
				ID:     "llm",
				Engine: "openai",
				Type:   engines.EngineLLM,
				Model:  "gpt-x",
			}},
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "stt validator rejects missing model",
			profiles: []engines.Profile{{
				ID:       "stt",
				Engine:   "openai",
				Type:     engines.EngineSTT,
				Endpoint: "https://stt.example.com/v1",
			}},
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "tts omnivoice rejects /v1 endpoint",
			profiles: []engines.Profile{{
				ID:       "tts",
				Engine:   "omnivoice",
				Type:     engines.EngineTTS,
				Endpoint: "http://127.0.0.1:8080/v1",
			}},
			wantErr: engines.ErrInvalidProfileParams,
		},
		{
			name: "unknown profile type",
			profiles: []engines.Profile{{
				ID:     "x",
				Engine: "openai",
				Type:   "image",
			}},
			wantErr: engines.ErrInvalidEngineType,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := catalog.ValidateProfile(ctx, tc.profiles[0])
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}

	for _, kind := range []engines.EngineType{
		engines.EngineLLM,
		engines.EngineSTT,
		engines.EngineTTS,
		engines.EngineDecision,
	} {
		descriptors, err := catalog.List(ctx, kind)
		require.NoError(t, err)
		require.NotEmpty(t, descriptors, "kind %s", kind)
	}
	descriptors, err := catalog.List(ctx, engines.EngineDecision)
	require.NoError(t, err)
	require.Len(t, descriptors, 1)
	require.Equal(t, engines.EngineID("decisions"), descriptors[0].EngineID)
	require.NotEmpty(t, descriptors[0].Params)

	_, err = catalog.List(ctx, "unknown")
	require.ErrorIs(t, err, engines.ErrKindMismatch)
}

func TestSettingsSelectArbiterProfileWithEngineCatalog(t *testing.T) {
	catalog, profiles := newTestEngineCatalog(t)
	store := &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())}
	profileStore := &fakeProfileStore{catalog: profiles}
	svc := settingsapp.New(store, profileStore, catalog, &fakeSecretStore{}, settingsapp.WithLogger(discardLogger()))
	ctx := context.Background()
	require.NoError(t, svc.Load(ctx))

	require.NoError(t, svc.SelectArbiterProfile(ctx, "decision-1"))
	settings, err := svc.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, engines.ProfileID("decision-1"), settings.ArbiterProfile())

	err = svc.SelectArbiterProfile(ctx, "openai-main")
	require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)

	created, err := svc.CreateProfile(ctx, engines.Profile{
		ID:       "decision-2",
		Engine:   "decisions",
		Type:     engines.EngineDecision,
		Endpoint: "https://router.example.com/v1/",
		Model:    "jev-2",
		Params:   json.RawMessage(`{"confidence_threshold":0.7}`),
	})
	require.NoError(t, err)
	require.Equal(t, engines.ProfileID("decision-2"), created.ID)
	require.Positive(t, profileStore.saved)

	_, err = svc.CreateProfile(ctx, engines.Profile{
		ID:     "decision-bad",
		Engine: "decisions",
		Type:   engines.EngineDecision,
		Model:  "jev-2",
	})
	require.ErrorIs(t, err, engines.ErrInvalidProfileParams)
}

func TestRegistryFactoryResolvesProfile(t *testing.T) {
	catalog, profiles := newTestEngineCatalog(t)
	store := &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())}
	settingsSvc := settingsapp.New(
		store,
		&fakeProfileStore{catalog: profiles},
		catalog,
		&fakeSecretStore{},
		settingsapp.WithLogger(discardLogger()),
	)
	ctx := context.Background()
	require.NoError(t, settingsSvc.Load(ctx))

	chatFactory := &registryFactory[conversationports.ChatModel]{
		registry: catalog.llm,
		lookup:   settingsSvc,
		kind:     engines.EngineLLM,
	}
	chat, err := chatFactory.Build(ctx, "openai-main")
	require.NoError(t, err)
	require.NoError(t, chat.Close())

	_, err = chatFactory.Build(ctx, "missing")
	require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)
	_, err = chatFactory.Build(ctx, "stt-1")
	require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)

	decisionFactory := &registryFactory[lilyports.DecisionModel]{
		registry: catalog.decision,
		lookup:   settingsSvc,
		kind:     engines.EngineDecision,
	}
	decision, err := decisionFactory.Build(ctx, "decision-1")
	require.NoError(t, err)
	require.NoError(t, decision.Close())

	sttFactory := &registryFactory[voiceports.Transcriber]{
		registry: catalog.stt,
		lookup:   settingsSvc,
		kind:     engines.EngineSTT,
	}
	transcriber, err := sttFactory.Build(ctx, "stt-1")
	require.NoError(t, err)
	require.NoError(t, transcriber.Close())

	ttsFactory := &registryFactory[voiceports.Synthesizer]{
		registry: catalog.tts,
		lookup:   settingsSvc,
		kind:     engines.EngineTTS,
	}
	synth, err := ttsFactory.Build(ctx, "tts-1")
	require.NoError(t, err)
	require.NoError(t, synth.Close())

	emptyFactory := &registryFactory[lilyports.DecisionModel]{registry: catalog.decision, kind: engines.EngineDecision}
	_, err = emptyFactory.Build(ctx, "decision-1")
	require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)
}

func TestSecretStoreAdapter(t *testing.T) {
	ctx := context.Background()
	store, err := secrets.NewStore("", nil, func(key string) (string, bool) {
		if key == "KEY" {
			return "s3cret", true
		}
		return "", false
	})
	require.NoError(t, err)
	adapter := &secretStoreAdapter{store: store}

	status, err := adapter.Status(ctx, "")
	require.NoError(t, err)
	require.Equal(t, settingsports.SecretSourceNone, status.Source)
	require.False(t, status.HasSecret)

	status, err = adapter.Status(ctx, "KEY")
	require.NoError(t, err)
	require.True(t, status.HasSecret)
	require.Equal(t, settingsports.SecretSourceEnv, status.Source)

	_, err = adapter.Status(ctx, "1BAD")
	require.ErrorIs(t, err, secrets.ErrInvalidSecretID)

	err = adapter.Set(ctx, "KEY", "value")
	require.ErrorIs(t, err, settingsports.ErrSecretStoreUnavailable)
	require.ErrorIs(t, err, secrets.ErrUnavailable)

	err = adapter.Set(ctx, "KEY", "  ")
	require.ErrorIs(t, err, settingsports.ErrEmptySecret)

	err = adapter.Set(ctx, "KEY", strings.Repeat("a", 4096))
	require.ErrorIs(t, err, settingsports.ErrSecretTooLarge)

	err = adapter.Delete(ctx, "KEY")
	require.ErrorIs(t, err, settingsports.ErrSecretStoreUnavailable)

	require.False(t, adapter.KeyringAvailable(ctx))

	nilAdapter := &secretStoreAdapter{}
	_, err = nilAdapter.Status(ctx, "KEY")
	require.ErrorIs(t, err, settingsports.ErrSecretStoreUnavailable)
	require.ErrorIs(t, nilAdapter.Set(ctx, "KEY", "value"), settingsports.ErrSecretStoreUnavailable)
	require.ErrorIs(t, nilAdapter.Delete(ctx, "KEY"), settingsports.ErrSecretStoreUnavailable)
	require.False(t, nilAdapter.KeyringAvailable(ctx))

	reachableStore, err := secrets.NewStore("", reachableKeyring{}, nil)
	require.NoError(t, err)
	require.True(t, (&secretStoreAdapter{store: reachableStore}).KeyringAvailable(ctx))

	var resolver engines.SecretResolver = &engineSecretResolver{store: store}
	value, err := resolver.Resolve(ctx, "KEY")
	require.NoError(t, err)
	require.Equal(t, "s3cret", value)

	_, err = resolver.Resolve(ctx, "LILY_LLM_MISSING")
	require.ErrorIs(t, err, engines.ErrSecretNotFound)

	_, err = resolver.Resolve(ctx, "1BAD")
	require.ErrorIs(t, err, secrets.ErrInvalidSecretID)
	require.NotErrorIs(t, err, engines.ErrSecretNotFound)

	var nilResolver engines.SecretResolver = (*engineSecretResolver)(nil)
	_, err = nilResolver.Resolve(ctx, "KEY")
	require.ErrorIs(t, err, engines.ErrSecretNotFound)
}

func TestArbiterDefaultPromptsAvailable(t *testing.T) {
	require.NotEmpty(t, lilydomain.DefaultDecisionSystemPrompt)
	require.NotEmpty(t, lilydomain.DefaultRetortPrompt)
}
