package conversationprefs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	settingsports "github.com/lynvael/Lily/internal/settings/ports"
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

type fakeProfileStore struct {
	catalog settingsdomain.ProfileCatalog
}

func (f fakeProfileStore) Load(context.Context) (settingsdomain.ProfileCatalog, error) {
	if f.catalog.Profiles() == nil {
		return settingsdomain.NewProfileCatalog(), nil
	}
	return f.catalog, nil
}

func (fakeProfileStore) Save(context.Context, settingsdomain.ProfileCatalog) error { return nil }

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
		fakeProfileStore{catalog: baseCatalog(t)},
		fakeEngineCatalog{},
		fakeSecretStore{},
		settingsapp.WithLogger(discardLogger()),
	)
}

func TestProviderActiveModelProfile(t *testing.T) {
	restored, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel: convdomain.ModelProfile{
			LLMProfile:   "llm-1",
			SystemPrompt: "You are Lily.",
			Params:       convdomain.DefaultGenerationParams(),
		},
		PlaybackVolume:      1,
		BargeIn:             false,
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
	svc := newTestSettingsService(t, &fakeSettingsStore{settings: restored})
	provider := New(svc)

	profile, err := provider.ActiveModelProfile(context.Background())
	require.NoError(t, err)
	require.Equal(t, "llm-1", string(profile.LLMProfile))
	require.Equal(t, "You are Lily.", profile.SystemPrompt)

	loadErr := errors.New("load failed")
	failed := New(newTestSettingsService(t, &fakeSettingsStore{err: loadErr}))
	_, err = failed.ActiveModelProfile(context.Background())
	require.ErrorIs(t, err, loadErr)
	require.ErrorContains(t, err, "bootstrap: active model profile: settings: load: load failed")
}

func TestProviderPreserveThinking(t *testing.T) {
	tests := []struct {
		name      string
		preserve  bool
		storeErr  error
		want      bool
		wantError string
	}{
		{name: "enabled", preserve: true, want: true},
		{name: "disabled", preserve: false, want: false},
		{
			name:      "read error wrapped",
			storeErr:  errors.New("load failed"),
			wantError: "bootstrap: preserve thinking preference: settings: load: load failed",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			restored, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
				DefaultModel:        convdomain.ModelProfile{},
				STTProfile:          "stt-1",
				TTSProfile:          "tts-1",
				ArbiterProfileID:    "decision-1",
				PlaybackVolume:      1,
				BargeIn:             false,
				MicrophoneEnabled:   true,
				LilyVoiceEnabled:    true,
				NoiseSuppression:    true,
				NoiseSuppressionDb:  15,
				MicSensitivityDb:    -50,
				FragmentSilenceMs:   settingsdomain.DefaultFragmentSilenceMs,
				SendSilenceMs:       settingsdomain.DefaultSendSilenceMs,
				TTSPhraseLimitRunes: 120,
				PreserveThinking:    tc.preserve,
				UpdatedAt:           time.Now(),
			})
			require.NoError(t, err)
			svc := newTestSettingsService(t, &fakeSettingsStore{settings: restored, err: tc.storeErr})
			provider := New(svc)

			got, err := provider.PreserveThinking(context.Background())
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

type blockingSettingsStore struct {
	mu       sync.Mutex
	settings settingsdomain.Settings
	started  chan struct{}
	release  chan struct{}
	once     sync.Once
}

func (s *blockingSettingsStore) Load(context.Context) (settingsdomain.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings, nil
}

func (s *blockingSettingsStore) Save(ctx context.Context, settings settingsdomain.Settings) error {
	s.once.Do(func() { close(s.started) })
	select {
	case <-s.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = settings
	return nil
}

func TestProviderPreserveThinkingDoesNotStallBehindSave(t *testing.T) {
	store := &blockingSettingsStore{
		settings: settingsdomain.NewSettings(time.Now()),
		started:  make(chan struct{}),
		release:  make(chan struct{}),
	}
	svc := settingsapp.New(
		store,
		fakeProfileStore{catalog: baseCatalog(t)},
		fakeEngineCatalog{},
		fakeSecretStore{},
		settingsapp.WithLogger(discardLogger()),
	)
	require.NoError(t, svc.Load(context.Background()))
	provider := New(svc)

	updateErr := make(chan error, 1)
	go func() {
		updateErr <- svc.UpdatePreserveThinking(context.Background(), false)
	}()
	select {
	case <-store.started:
	case <-time.After(time.Second):
		t.Fatal("update did not reach the store save")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	got, err := provider.PreserveThinking(ctx)
	require.NoError(t, err)
	require.True(t, got)

	close(store.release)
	require.NoError(t, <-updateErr)
	got, err = provider.PreserveThinking(context.Background())
	require.NoError(t, err)
	require.False(t, got)
}

func TestProviderPreserveThinkingSnapshotAndRestore(t *testing.T) {
	store := &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())}
	svc := newTestSettingsService(t, store)
	provider := New(svc)
	got, err := provider.PreserveThinking(context.Background())
	require.NoError(t, err)
	require.True(t, got)
	require.NoError(t, svc.UpdatePreserveThinking(context.Background(), false))
	got, err = provider.PreserveThinking(context.Background())
	require.NoError(t, err)
	require.False(t, got)
}

type blockingLoadStore struct {
	settings settingsdomain.Settings
	started  chan struct{}
	release  chan struct{}
	once     sync.Once
}

func (s *blockingLoadStore) Load(ctx context.Context) (settingsdomain.Settings, error) {
	s.once.Do(func() { close(s.started) })
	select {
	case <-s.release:
		return s.settings, nil
	case <-ctx.Done():
		return settingsdomain.Settings{}, ctx.Err()
	}
}

func (s *blockingLoadStore) Save(context.Context, settingsdomain.Settings) error { return nil }

func TestProviderPreserveThinkingFallbackHonorsDeadline(t *testing.T) {
	store := &blockingLoadStore{
		settings: settingsdomain.NewSettings(time.Now()),
		started:  make(chan struct{}),
		release:  make(chan struct{}),
	}
	svc := settingsapp.New(
		store,
		fakeProfileStore{catalog: baseCatalog(t)},
		fakeEngineCatalog{},
		fakeSecretStore{},
		settingsapp.WithLogger(discardLogger()),
	)
	provider := New(svc)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := provider.PreserveThinking(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorContains(t, err, "bootstrap: preserve thinking preference")
	close(store.release)
}
