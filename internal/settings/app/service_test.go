package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	settingsports "github.com/lynvael/Lily/internal/settings/ports"
)

type fakeStore struct {
	mu          sync.Mutex
	settings    settingsdomain.Settings
	loaded      int
	saved       int
	loadErr     error
	saveErr     error
	saveStarted chan struct{}
	saveRelease chan struct{}
}

func (f *fakeStore) Load(_ context.Context) (settingsdomain.Settings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loaded++
	if f.loadErr != nil {
		return settingsdomain.Settings{}, f.loadErr
	}
	return f.settings, nil
}

func (f *fakeStore) Save(_ context.Context, s settingsdomain.Settings) error {
	if f.saveStarted != nil {
		select {
		case f.saveStarted <- struct{}{}:
		default:
		}
		<-f.saveRelease
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved++
	if f.saveErr != nil {
		return f.saveErr
	}
	f.settings = s
	return nil
}

func (f *fakeStore) snapshot() (loaded, saved int, settings settingsdomain.Settings) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.loaded, f.saved, f.settings
}

func (f *fakeStore) setSettings(s settingsdomain.Settings) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settings = s
}

type fakeProfileStore struct {
	mu       sync.Mutex
	catalog  settingsdomain.ProfileCatalog
	loaded   int
	saved    int
	loadErr  error
	saveErr  error
	lastSave settingsdomain.ProfileCatalog
}

func (f *fakeProfileStore) Load(context.Context) (settingsdomain.ProfileCatalog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loaded++
	if f.loadErr != nil {
		return settingsdomain.ProfileCatalog{}, f.loadErr
	}
	return f.catalog, nil
}

func (f *fakeProfileStore) Save(_ context.Context, c settingsdomain.ProfileCatalog) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved++
	if f.saveErr != nil {
		return f.saveErr
	}
	f.catalog = c
	f.lastSave = c
	return nil
}

func (f *fakeProfileStore) snapshot() (loaded, saved int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.loaded, f.saved
}

type fakeEngineCatalog struct {
	mu          sync.Mutex
	descriptors map[engines.EngineType][]engines.Descriptor
	listErr     error
	validateErr error
	validated   []engines.Profile
}

func (f *fakeEngineCatalog) List(_ context.Context, kind engines.EngineType) ([]engines.Descriptor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.descriptors[kind], nil
}

func (f *fakeEngineCatalog) ValidateProfile(_ context.Context, p engines.Profile) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.validated = append(f.validated, p)
	return f.validateErr
}

func (f *fakeEngineCatalog) validatedProfiles() []engines.Profile {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]engines.Profile, len(f.validated))
	copy(out, f.validated)
	return out
}

type fakeSecretStore struct {
	mu               sync.Mutex
	statuses         map[string]settingsports.SecretStatus
	statusErr        error
	setErr           error
	deleteErr        error
	statusCalls      int
	keyringAvailable bool
	sets             []string
	deletes          []string
}

func newFakeSecretStore() *fakeSecretStore {
	return &fakeSecretStore{statuses: map[string]settingsports.SecretStatus{}}
}

func (f *fakeSecretStore) KeyringAvailable(_ context.Context) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.keyringAvailable
}

func (f *fakeSecretStore) Status(_ context.Context, ref string) (settingsports.SecretStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statusCalls++
	if f.statusErr != nil {
		return settingsports.SecretStatus{}, f.statusErr
	}
	if status, ok := f.statuses[ref]; ok {
		return status, nil
	}
	if ref == "" {
		return settingsports.SecretStatus{Ref: ref, Source: settingsports.SecretSourceNone}, nil
	}
	return settingsports.SecretStatus{Ref: ref, Source: settingsports.SecretSourceNone}, nil
}

func (f *fakeSecretStore) Set(_ context.Context, ref, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sets = append(f.sets, ref)
	if f.setErr != nil {
		return f.setErr
	}
	f.statuses[ref] = settingsports.SecretStatus{
		Ref:              ref,
		HasSecret:        true,
		Source:           settingsports.SecretSourceKeyring,
		KeyringStored:    true,
		KeyringAvailable: true,
	}
	return nil
}

func (f *fakeSecretStore) Delete(_ context.Context, ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, ref)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	delete(f.statuses, ref)
	return nil
}

func (f *fakeSecretStore) deleteSnapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.deletes))
	copy(out, f.deletes)
	return out
}

func baseProfiles(t *testing.T) []engines.Profile {
	t.Helper()
	return []engines.Profile{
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
}

type testService struct {
	svc      *settingsapp.Service
	store    *fakeStore
	profiles *fakeProfileStore
	engines  *fakeEngineCatalog
	secrets  *fakeSecretStore
}

func newTestService(t *testing.T, opts ...settingsapp.Option) *testService {
	t.Helper()
	catalog := settingsdomain.NewProfileCatalog()
	for _, profile := range baseProfiles(t) {
		_, err := catalog.Add(profile)
		require.NoError(t, err)
	}
	ts := &testService{
		store: &fakeStore{
			settings: settingsdomain.NewSettings(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)),
		},
		profiles: &fakeProfileStore{catalog: catalog},
		engines: &fakeEngineCatalog{
			descriptors: map[engines.EngineType][]engines.Descriptor{
				engines.EngineLLM: {{EngineID: "openai", Type: engines.EngineLLM, DisplayName: "OpenAI"}},
				engines.EngineDecision: {{
					EngineID:    "decisions",
					Type:        engines.EngineDecision,
					DisplayName: "Decisions API",
				}},
			},
		},
		secrets: newFakeSecretStore(),
	}
	ts.svc = settingsapp.New(ts.store, ts.profiles, ts.engines, ts.secrets, opts...)
	return ts
}

func validProfile() convdomain.ModelProfile {
	return convdomain.ModelProfile{
		LLMProfile:   engines.ProfileID("openai-main"),
		SystemPrompt: "You are Lily.",
		Params:       convdomain.DefaultGenerationParams(),
	}
}

func ptr[T any](v T) *T { return &v }

func withTemperature(p convdomain.GenerationParams, v float64) convdomain.GenerationParams {
	p.Temperature = v
	return p
}

func withTopP(p convdomain.GenerationParams, v float64) convdomain.GenerationParams {
	p.TopP = v
	return p
}

func withMaxTokens(p convdomain.GenerationParams, v int) convdomain.GenerationParams {
	p.MaxTokens = v
	return p
}

func withStop(p convdomain.GenerationParams, v []string) convdomain.GenerationParams {
	p.Stop = v
	return p
}

func storedSettings(t *testing.T, mutate func(s *settingsdomain.Settings)) settingsdomain.Settings {
	t.Helper()
	s := settingsdomain.NewSettings(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))
	if mutate != nil {
		mutate(&s)
	}
	return s
}

func TestServicePreserveThinkingSnapshotReadsWhileSaveBlocked(t *testing.T) {
	ts := newTestService(t)
	require.NoError(t, ts.svc.Load(context.Background()))
	initial, ok := ts.svc.PreserveThinkingSnapshot()
	require.True(t, ok)
	require.True(t, initial)

	ts.store.saveStarted = make(chan struct{}, 1)
	ts.store.saveRelease = make(chan struct{})
	errCh := make(chan error, 1)
	go func() {
		errCh <- ts.svc.UpdatePreserveThinking(context.Background(), false)
	}()
	select {
	case <-ts.store.saveStarted:
	case <-time.After(time.Second):
		t.Fatal("update did not reach the store save")
	}

	type snapshotResult struct {
		preserve bool
		ok       bool
	}
	read := make(chan snapshotResult, 1)
	go func() {
		preserve, snapshotOK := ts.svc.PreserveThinkingSnapshot()
		read <- snapshotResult{preserve: preserve, ok: snapshotOK}
	}()
	select {
	case res := <-read:
		require.True(t, res.ok)
		require.True(t, res.preserve)
	case <-time.After(500 * time.Millisecond):
		t.Fatal("snapshot read stalled behind a blocked save")
	}

	close(ts.store.saveRelease)
	require.NoError(t, <-errCh)
	updated, ok := ts.svc.PreserveThinkingSnapshot()
	require.True(t, ok)
	require.False(t, updated)
}

func TestServiceVoiceCapabilitiesSnapshot(t *testing.T) {
	t.Run("unloaded snapshot reports not ok", func(t *testing.T) {
		ts := newTestService(t)
		microphone, lilyVoice, ok := ts.svc.VoiceCapabilitiesSnapshot()
		require.False(t, ok)
		require.False(t, microphone)
		require.False(t, lilyVoice)
	})

	t.Run("defaults are true after load", func(t *testing.T) {
		ts := newTestService(t)
		require.NoError(t, ts.svc.Load(context.Background()))
		microphone, lilyVoice, ok := ts.svc.VoiceCapabilitiesSnapshot()
		require.True(t, ok)
		require.True(t, microphone)
		require.True(t, lilyVoice)
	})

	t.Run("explicit false loaded", func(t *testing.T) {
		ts := newTestService(t)
		stored := settingsdomain.NewSettings(time.Now())
		require.NoError(t, stored.UpdateMicrophoneEnabled(false, time.Now()))
		require.NoError(t, stored.UpdateLilyVoiceEnabled(false, time.Now()))
		ts.store.setSettings(stored)
		require.NoError(t, ts.svc.Load(context.Background()))
		microphone, lilyVoice, ok := ts.svc.VoiceCapabilitiesSnapshot()
		require.True(t, ok)
		require.False(t, microphone)
		require.False(t, lilyVoice)
	})

	t.Run("updates publish only after commit", func(t *testing.T) {
		ts := newTestService(t)
		require.NoError(t, ts.svc.Load(context.Background()))

		ts.store.saveStarted = make(chan struct{}, 1)
		ts.store.saveRelease = make(chan struct{})
		errCh := make(chan error, 1)
		go func() {
			errCh <- ts.svc.UpdateLilyVoiceEnabled(context.Background(), false)
		}()
		select {
		case <-ts.store.saveStarted:
		case <-time.After(time.Second):
			t.Fatal("update did not reach the store save")
		}

		type snapshotResult struct {
			microphone bool
			lilyVoice  bool
			ok         bool
		}
		read := make(chan snapshotResult, 1)
		go func() {
			microphone, lilyVoice, ok := ts.svc.VoiceCapabilitiesSnapshot()
			read <- snapshotResult{microphone: microphone, lilyVoice: lilyVoice, ok: ok}
		}()
		select {
		case res := <-read:
			require.True(t, res.ok)
			require.True(t, res.microphone)
			require.True(t, res.lilyVoice)
		case <-time.After(500 * time.Millisecond):
			t.Fatal("snapshot read stalled behind a blocked save")
		}

		close(ts.store.saveRelease)
		require.NoError(t, <-errCh)
		microphone, lilyVoice, ok := ts.svc.VoiceCapabilitiesSnapshot()
		require.True(t, ok)
		require.True(t, microphone)
		require.False(t, lilyVoice)

		require.NoError(t, ts.svc.UpdateMicrophoneEnabled(context.Background(), false))
		microphone, lilyVoice, ok = ts.svc.VoiceCapabilitiesSnapshot()
		require.True(t, ok)
		require.False(t, microphone)
		require.False(t, lilyVoice)
	})
}

func TestServiceCapturePreferencesSnapshot(t *testing.T) {
	t.Run("unloaded snapshot reports not ok", func(t *testing.T) {
		ts := newTestService(t)
		bargeIn, sensitivity, ok := ts.svc.CapturePreferencesSnapshot()
		require.False(t, ok)
		require.False(t, bargeIn)
		require.Zero(t, sensitivity)
	})

	t.Run("defaults after load", func(t *testing.T) {
		ts := newTestService(t)
		require.NoError(t, ts.svc.Load(context.Background()))
		bargeIn, sensitivity, ok := ts.svc.CapturePreferencesSnapshot()
		require.True(t, ok)
		require.True(t, bargeIn)
		require.Equal(t, settingsdomain.DefaultMicSensitivityDb, sensitivity)
	})

	t.Run("explicit values loaded", func(t *testing.T) {
		ts := newTestService(t)
		stored := settingsdomain.NewSettings(time.Now())
		require.NoError(t, stored.UpdateBargeIn(false, time.Now()))
		require.NoError(t, stored.UpdateMicSensitivityDb(0, time.Now()))
		ts.store.setSettings(stored)
		require.NoError(t, ts.svc.Load(context.Background()))
		bargeIn, sensitivity, ok := ts.svc.CapturePreferencesSnapshot()
		require.True(t, ok)
		require.False(t, bargeIn)
		require.Zero(t, sensitivity)
	})

	t.Run("updates publish only after commit", func(t *testing.T) {
		ts := newTestService(t)
		require.NoError(t, ts.svc.Load(context.Background()))
		ts.store.saveStarted = make(chan struct{}, 1)
		ts.store.saveRelease = make(chan struct{})
		errCh := make(chan error, 1)
		go func() {
			errCh <- ts.svc.UpdateMicSensitivityDb(context.Background(), -30)
		}()
		select {
		case <-ts.store.saveStarted:
		case <-time.After(time.Second):
			t.Fatal("update did not reach the store save")
		}
		bargeIn, sensitivity, ok := ts.svc.CapturePreferencesSnapshot()
		require.True(t, ok)
		require.True(t, bargeIn)
		require.Equal(t, settingsdomain.DefaultMicSensitivityDb, sensitivity)
		close(ts.store.saveRelease)
		require.NoError(t, <-errCh)
		_, sensitivity, ok = ts.svc.CapturePreferencesSnapshot()
		require.True(t, ok)
		require.Equal(t, -30, sensitivity)
	})
}

func TestServiceGetLoadsOnce(t *testing.T) {
	ts := newTestService(t)
	_, err := ts.svc.Get(context.Background())
	require.NoError(t, err)
	_, err = ts.svc.Get(context.Background())
	require.NoError(t, err)
	loaded, _, _ := ts.store.snapshot()
	require.Equal(t, 1, loaded)
	profileLoaded, _ := ts.profiles.snapshot()
	require.Equal(t, 1, profileLoaded)
}

func TestServiceGetPropagatesLoadError(t *testing.T) {
	errSettings := errors.New("settings not found")
	errProfiles := errors.New("profiles corrupt")
	tests := []struct {
		name    string
		prepare func(ts *testService)
		wantErr error
	}{
		{
			name: "settings load error",
			prepare: func(ts *testService) {
				ts.store.loadErr = errSettings
			},
			wantErr: errSettings,
		},
		{
			name: "profile store load error",
			prepare: func(ts *testService) {
				ts.profiles.loadErr = errProfiles
			},
			wantErr: errProfiles,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			tc.prepare(ts)
			_, err := ts.svc.Get(context.Background())
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}

func TestServiceLoadCleansMissingReferences(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	parameterized := map[string]func(s *settingsdomain.Settings) error{
		"missing llm": func(s *settingsdomain.Settings) error {
			return s.UpdateDefaultModel(convdomain.ModelProfile{
				LLMProfile: "gone-llm",
				Params:     convdomain.DefaultGenerationParams(),
			}, now)
		},
		"missing stt": func(s *settingsdomain.Settings) error {
			return s.SelectSTTProfile("gone-stt", now)
		},
		"missing tts": func(s *settingsdomain.Settings) error {
			return s.SelectTTSProfile("gone-tts", now)
		},
		"missing arbiter": func(s *settingsdomain.Settings) error {
			return s.SelectArbiterProfile("gone-decision", now)
		},
		"existing references kept": func(s *settingsdomain.Settings) error {
			if err := s.UpdateDefaultModel(convdomain.ModelProfile{
				LLMProfile: "openai-main",
				Params:     convdomain.DefaultGenerationParams(),
			}, now); err != nil {
				return err
			}
			if err := s.SelectSTTProfile("stt-1", now); err != nil {
				return err
			}
			if err := s.SelectTTSProfile("tts-1", now); err != nil {
				return err
			}
			return s.SelectArbiterProfile("decision-1", now)
		},
	}
	for name, setup := range parameterized {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			ts := newTestService(t, settingsapp.WithLogger(logger))
			stored := settingsdomain.NewSettings(now)
			require.NoError(t, setup(&stored))
			ts.store.setSettings(stored)
			require.NoError(t, ts.svc.Load(context.Background()))

			got, err := ts.svc.Get(context.Background())
			require.NoError(t, err)
			_, saved, persisted := ts.store.snapshot()
			if name == "existing references kept" {
				require.Equal(t, 0, saved)
				require.Empty(t, logs.String())
				require.Equal(t, engines.ProfileID("openai-main"), got.DefaultModel().LLMProfile)
				require.Equal(t, engines.ProfileID("stt-1"), got.STTProfile())
				require.Equal(t, engines.ProfileID("tts-1"), got.TTSProfile())
				require.Equal(t, engines.ProfileID("decision-1"), got.ArbiterProfile())
				return
			}
			require.Equal(t, 1, saved)
			require.Contains(t, logs.String(), "clearing missing profile reference")
			require.Empty(t, got.DefaultModel().LLMProfile)
			require.Empty(t, got.STTProfile())
			require.Empty(t, got.TTSProfile())
			require.Empty(t, got.ArbiterProfile())
			require.Equal(t, persisted.STTProfile(), got.STTProfile())
			require.Equal(t, persisted.TTSProfile(), got.TTSProfile())
			require.Equal(t, persisted.ArbiterProfile(), got.ArbiterProfile())
			require.Equal(t, convdomain.DefaultGenerationParams(), got.DefaultModel().Params)
		})
	}
}

func TestServiceLoadCleanupSaveErrorIsBestEffort(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	ts := newTestService(t, settingsapp.WithLogger(logger))
	stored := storedSettings(t, func(s *settingsdomain.Settings) {
		require.NoError(t, s.SelectSTTProfile("gone", time.Now()))
	})
	ts.store.setSettings(stored)
	ts.store.saveErr = errors.New("disk full")
	require.NoError(t, ts.svc.Load(context.Background()))

	got, err := ts.svc.Get(context.Background())
	require.NoError(t, err)
	require.Empty(t, got.STTProfile())
	require.Contains(t, logs.String(), "save cleaned profile references")
}

func TestServiceUpdateDefaultModelPatch(t *testing.T) {
	base := convdomain.DefaultGenerationParams()

	tests := []struct {
		name  string
		patch settingsapp.DefaultModelPatch
		want  convdomain.ModelProfile
	}{
		{
			name:  "empty patch falls back to defaults",
			patch: settingsapp.DefaultModelPatch{LLMProfile: "openai-main"},
			want: convdomain.ModelProfile{
				LLMProfile: "openai-main",
				Params:     base,
			},
		},
		{
			name: "system prompt and partial temperature",
			patch: settingsapp.DefaultModelPatch{
				LLMProfile:   "openai-main",
				SystemPrompt: "You are Lily.",
				Params:       settingsapp.GenerationParamsPatch{Temperature: ptr(0.5)},
			},
			want: convdomain.ModelProfile{
				LLMProfile:   "openai-main",
				SystemPrompt: "You are Lily.",
				Params:       withTemperature(base, 0.5),
			},
		},
		{
			name: "explicit zero temperature is preserved",
			patch: settingsapp.DefaultModelPatch{
				LLMProfile: "openai-main",
				Params:     settingsapp.GenerationParamsPatch{Temperature: ptr[float64](0)},
			},
			want: convdomain.ModelProfile{
				LLMProfile: "openai-main",
				Params:     withTemperature(base, 0),
			},
		},
		{
			name: "partial topP and maxTokens",
			patch: settingsapp.DefaultModelPatch{
				LLMProfile: "openai-main",
				Params: settingsapp.GenerationParamsPatch{
					TopP:      ptr(0.8),
					MaxTokens: ptr(128),
				},
			},
			want: convdomain.ModelProfile{
				LLMProfile: "openai-main",
				Params:     withTopP(withMaxTokens(base, 128), 0.8),
			},
		},
		{
			name: "penalties seed stop topK only",
			patch: settingsapp.DefaultModelPatch{
				LLMProfile: "openai-main",
				Params: settingsapp.GenerationParamsPatch{
					TopK:             ptr(40),
					PresencePenalty:  ptr(0.5),
					FrequencyPenalty: ptr[float64](-1),
					Stop:             []string{"END"},
					Seed:             ptr(int64(9)),
				},
			},
			want: convdomain.ModelProfile{
				LLMProfile: "openai-main",
				Params: convdomain.GenerationParams{
					Temperature:      base.Temperature,
					TopP:             base.TopP,
					MaxTokens:        base.MaxTokens,
					TopK:             40,
					PresencePenalty:  0.5,
					FrequencyPenalty: -1,
					Stop:             []string{"END"},
					Seed:             ptr(int64(9)),
				},
			},
		},
		{
			name: "explicit empty stop clears defaults",
			patch: settingsapp.DefaultModelPatch{
				LLMProfile: "openai-main",
				Params:     settingsapp.GenerationParamsPatch{Stop: []string{}},
			},
			want: convdomain.ModelProfile{
				LLMProfile: "openai-main",
				Params:     withStop(base, []string{}),
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			require.NoError(t, ts.svc.UpdateDefaultModelPatch(context.Background(), tc.patch))
			_, saved, _ := ts.store.snapshot()
			require.Equal(t, 1, saved)

			got, err := ts.svc.Get(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.want, got.DefaultModel())

			reloaded := settingsapp.New(ts.store, ts.profiles, ts.engines, ts.secrets)
			fromStore, err := reloaded.Get(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.want, fromStore.DefaultModel())
		})
	}
}

func TestServiceUpdateDefaultModelPatchStartsFromDefaults(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	stored := settingsdomain.NewSettings(now)
	require.NoError(t, stored.UpdateDefaultModel(convdomain.ModelProfile{
		LLMProfile: "openai-main",
		Params:     withTemperature(convdomain.DefaultGenerationParams(), 0.2),
	}, now))
	ts := newTestService(t)
	ts.store.setSettings(stored)

	err := ts.svc.UpdateDefaultModelPatch(context.Background(), settingsapp.DefaultModelPatch{
		LLMProfile: "openai-main",
		Params:     settingsapp.GenerationParamsPatch{TopP: ptr(0.8)},
	})
	require.NoError(t, err)
	got, err := ts.svc.Get(context.Background())
	require.NoError(t, err)
	want := withTopP(convdomain.DefaultGenerationParams(), 0.8)
	require.Equal(t, want, got.DefaultModel().Params)
}

func TestServiceUpdateDefaultModelPatchValidation(t *testing.T) {
	tests := []struct {
		name    string
		patch   settingsapp.DefaultModelPatch
		wantErr error
	}{
		{
			name:    "empty llm profile",
			patch:   settingsapp.DefaultModelPatch{},
			wantErr: convdomain.ErrInvalidModelProfile,
		},
		{
			name: "temperature above range",
			patch: settingsapp.DefaultModelPatch{
				LLMProfile: "openai-main",
				Params:     settingsapp.GenerationParamsPatch{Temperature: ptr(2.5)},
			},
			wantErr: convdomain.ErrInvalidGenerationParams,
		},
		{
			name: "topP zero",
			patch: settingsapp.DefaultModelPatch{
				LLMProfile: "openai-main",
				Params:     settingsapp.GenerationParamsPatch{TopP: ptr[float64](0)},
			},
			wantErr: convdomain.ErrInvalidGenerationParams,
		},
		{
			name: "topK negative",
			patch: settingsapp.DefaultModelPatch{
				LLMProfile: "openai-main",
				Params:     settingsapp.GenerationParamsPatch{TopK: ptr(-1)},
			},
			wantErr: convdomain.ErrInvalidGenerationParams,
		},
		{
			name: "maxTokens zero",
			patch: settingsapp.DefaultModelPatch{
				LLMProfile: "openai-main",
				Params:     settingsapp.GenerationParamsPatch{MaxTokens: ptr(0)},
			},
			wantErr: convdomain.ErrInvalidGenerationParams,
		},
		{
			name: "presence penalty out of range",
			patch: settingsapp.DefaultModelPatch{
				LLMProfile: "openai-main",
				Params:     settingsapp.GenerationParamsPatch{PresencePenalty: ptr(3.0)},
			},
			wantErr: convdomain.ErrInvalidGenerationParams,
		},
		{
			name: "frequency penalty out of range",
			patch: settingsapp.DefaultModelPatch{
				LLMProfile: "openai-main",
				Params:     settingsapp.GenerationParamsPatch{FrequencyPenalty: ptr(-3.0)},
			},
			wantErr: convdomain.ErrInvalidGenerationParams,
		},
		{
			name: "too many stop sequences",
			patch: settingsapp.DefaultModelPatch{
				LLMProfile: "openai-main",
				Params:     settingsapp.GenerationParamsPatch{Stop: []string{"a", "b", "c", "d", "e"}},
			},
			wantErr: convdomain.ErrInvalidGenerationParams,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			err := ts.svc.UpdateDefaultModelPatch(context.Background(), tc.patch)
			require.ErrorIs(t, err, tc.wantErr)
			_, saved, _ := ts.store.snapshot()
			require.Equal(t, 0, saved)
		})
	}
}

func TestServiceProfileValidationForSettings(t *testing.T) {
	tests := []struct {
		name    string
		apply   func(s *settingsapp.Service, ctx context.Context) error
		wantErr error
	}{
		{
			name: "unknown llm profile",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateDefaultModelPatch(ctx, settingsapp.DefaultModelPatch{LLMProfile: "missing"})
			},
			wantErr: settingsdomain.ErrProfileNotFound,
		},
		{
			name: "llm profile of wrong kind",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateDefaultModelPatch(ctx, settingsapp.DefaultModelPatch{LLMProfile: "stt-1"})
			},
			wantErr: settingsdomain.ErrProfileNotFound,
		},
		{
			name: "unknown stt profile",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.SelectSTTProfile(ctx, "missing")
			},
			wantErr: settingsdomain.ErrProfileNotFound,
		},
		{
			name: "stt profile of wrong kind",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.SelectSTTProfile(ctx, "tts-1")
			},
			wantErr: settingsdomain.ErrProfileNotFound,
		},
		{
			name: "unknown tts profile",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.SelectTTSProfile(ctx, "missing")
			},
			wantErr: settingsdomain.ErrProfileNotFound,
		},
		{
			name: "tts profile of wrong kind",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.SelectTTSProfile(ctx, "stt-1")
			},
			wantErr: settingsdomain.ErrProfileNotFound,
		},
		{
			name: "unknown arbiter profile",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.SelectArbiterProfile(ctx, "missing")
			},
			wantErr: settingsdomain.ErrProfileNotFound,
		},
		{
			name: "arbiter profile of wrong kind",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.SelectArbiterProfile(ctx, "openai-main")
			},
			wantErr: settingsdomain.ErrProfileNotFound,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			err := tc.apply(ts.svc, context.Background())
			require.ErrorIs(t, err, tc.wantErr)
			_, saved, _ := ts.store.snapshot()
			require.Equal(t, 0, saved)
		})
	}
}

func TestServiceUpdateDefaultModelPatchSaveError(t *testing.T) {
	ts := newTestService(t)
	ts.store.saveErr = errors.New("disk full")
	err := ts.svc.UpdateDefaultModelPatch(context.Background(), settingsapp.DefaultModelPatch{
		LLMProfile: "openai-main",
	})
	require.ErrorContains(t, err, "settings: save")
	require.ErrorContains(t, err, "disk full")
	_, saved, _ := ts.store.snapshot()
	require.Equal(t, 1, saved)

	got, err := ts.svc.Get(context.Background())
	require.NoError(t, err)
	require.Empty(t, got.DefaultModel().LLMProfile)
}

func TestServiceUpdateDefaultModel(t *testing.T) {
	tests := []struct {
		name    string
		profile convdomain.ModelProfile
		wantErr error
	}{
		{name: "valid", profile: validProfile()},
		{name: "empty profile", profile: convdomain.ModelProfile{}, wantErr: convdomain.ErrInvalidModelProfile},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			err := ts.svc.UpdateDefaultModel(context.Background(), tc.profile)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				_, saved, _ := ts.store.snapshot()
				require.Equal(t, 0, saved)
				return
			}
			require.NoError(t, err)
			_, saved, _ := ts.store.snapshot()
			require.Equal(t, 1, saved)

			got, err := ts.svc.Get(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.profile.LLMProfile, got.DefaultModel().LLMProfile)
		})
	}
}

func TestServiceSelectAudioProfiles(t *testing.T) {
	tests := []struct {
		name string
		call func(s *settingsapp.Service, ctx context.Context, id engines.ProfileID) error
		id   engines.ProfileID
		want func(t *testing.T, got settingsdomain.Settings)
	}{
		{
			name: "stt select",
			call: func(s *settingsapp.Service, ctx context.Context, id engines.ProfileID) error {
				return s.SelectSTTProfile(ctx, id)
			},
			id: "stt-1",
			want: func(t *testing.T, got settingsdomain.Settings) {
				require.Equal(t, engines.ProfileID("stt-1"), got.STTProfile())
			},
		},
		{
			name: "stt deselect",
			call: func(s *settingsapp.Service, ctx context.Context, id engines.ProfileID) error {
				return s.SelectSTTProfile(ctx, id)
			},
			id: "",
			want: func(t *testing.T, got settingsdomain.Settings) {
				require.Empty(t, got.STTProfile())
			},
		},
		{
			name: "tts select",
			call: func(s *settingsapp.Service, ctx context.Context, id engines.ProfileID) error {
				return s.SelectTTSProfile(ctx, id)
			},
			id: "tts-1",
			want: func(t *testing.T, got settingsdomain.Settings) {
				require.Equal(t, engines.ProfileID("tts-1"), got.TTSProfile())
			},
		},
		{
			name: "tts deselect",
			call: func(s *settingsapp.Service, ctx context.Context, id engines.ProfileID) error {
				return s.SelectTTSProfile(ctx, id)
			},
			id: "",
			want: func(t *testing.T, got settingsdomain.Settings) {
				require.Empty(t, got.TTSProfile())
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			require.NoError(t, tc.call(ts.svc, context.Background(), tc.id))
			_, saved, _ := ts.store.snapshot()
			require.Equal(t, 1, saved)
			got, err := ts.svc.Get(context.Background())
			require.NoError(t, err)
			tc.want(t, got)
		})
	}
}

func TestServiceSelectArbiterProfile(t *testing.T) {
	t.Run("select decision profile", func(t *testing.T) {
		ts := newTestService(t)
		require.NoError(t, ts.svc.SelectArbiterProfile(context.Background(), "decision-1"))
		got, err := ts.svc.Get(context.Background())
		require.NoError(t, err)
		require.Equal(t, engines.ProfileID("decision-1"), got.ArbiterProfile())
	})

	t.Run("empty clears arbiter", func(t *testing.T) {
		ts := newTestService(t)
		require.NoError(t, ts.svc.SelectArbiterProfile(context.Background(), "decision-1"))
		require.NoError(t, ts.svc.SelectArbiterProfile(context.Background(), ""))
		got, err := ts.svc.Get(context.Background())
		require.NoError(t, err)
		require.Empty(t, got.ArbiterProfile())
	})

	t.Run("save error preserves state", func(t *testing.T) {
		ts := newTestService(t)
		ts.store.saveErr = errors.New("disk full")
		err := ts.svc.SelectArbiterProfile(context.Background(), "decision-1")
		require.ErrorContains(t, err, "settings: save arbiter profile")
		got, getErr := ts.svc.Get(context.Background())
		require.NoError(t, getErr)
		require.Empty(t, got.ArbiterProfile())
	})
}

func TestServiceUpdateArbiterSystemPrompt(t *testing.T) {
	tests := []struct {
		name    string
		prompt  string
		want    string
		wantErr error
	}{
		{name: "custom prompt trimmed", prompt: "  Be brief.  ", want: "Be brief."},
		{name: "empty restores default", prompt: "   ", want: ""},
		{
			name:    "too long",
			prompt:  strings.Repeat("a", 8001),
			wantErr: settingsdomain.ErrInvalidArbiterPrompt,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			err := ts.svc.UpdateArbiterSystemPrompt(context.Background(), tc.prompt)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				_, saved, _ := ts.store.snapshot()
				require.Equal(t, 0, saved)
				return
			}
			require.NoError(t, err)
			got, err := ts.svc.Get(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.want, got.ArbiterSystemPrompt())
		})
	}

	t.Run("save error", func(t *testing.T) {
		ts := newTestService(t)
		ts.store.saveErr = errors.New("disk full")
		require.ErrorContains(
			t,
			ts.svc.UpdateArbiterSystemPrompt(context.Background(), "prompt"),
			"settings: save arbiter system prompt",
		)
	})
}

func TestServiceUpdateArbiterRetortPrompt(t *testing.T) {
	tests := []struct {
		name    string
		prompt  string
		want    string
		wantErr error
	}{
		{name: "custom prompt trimmed", prompt: "  Snap back.  ", want: "Snap back."},
		{name: "empty restores default", prompt: "   ", want: ""},
		{
			name:    "too long",
			prompt:  strings.Repeat("a", 8001),
			wantErr: settingsdomain.ErrInvalidArbiterPrompt,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			err := ts.svc.UpdateArbiterRetortPrompt(context.Background(), tc.prompt)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				_, saved, _ := ts.store.snapshot()
				require.Equal(t, 0, saved)
				return
			}
			require.NoError(t, err)
			got, err := ts.svc.Get(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.want, got.ArbiterRetortPrompt())
		})
	}

	t.Run("save error", func(t *testing.T) {
		ts := newTestService(t)
		ts.store.saveErr = errors.New("disk full")
		require.ErrorContains(
			t,
			ts.svc.UpdateArbiterRetortPrompt(context.Background(), "prompt"),
			"settings: save arbiter retort prompt",
		)
	})
}

func TestServiceUpdateVoiceSettings(t *testing.T) {
	tests := []struct {
		name  string
		apply func(s *settingsapp.Service, ctx context.Context) error
		check func(t *testing.T, got settingsdomain.Settings)
	}{
		{
			name: "playback volume",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdatePlaybackVolume(ctx, 0.4)
			},
			check: func(t *testing.T, got settingsdomain.Settings) {
				require.Equal(t, 0.4, got.PlaybackVolume())
			},
		},
		{
			name: "tts voice",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateTTSVoice(ctx, "  alloy  ")
			},
			check: func(t *testing.T, got settingsdomain.Settings) {
				require.Equal(t, "alloy", got.TTSVoice())
			},
		},
		{
			name: "barge in",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateBargeIn(ctx, false)
			},
			check: func(t *testing.T, got settingsdomain.Settings) {
				require.False(t, got.BargeIn())
			},
		},
		{
			name: "microphone enabled",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateMicrophoneEnabled(ctx, false)
			},
			check: func(t *testing.T, got settingsdomain.Settings) {
				require.False(t, got.MicrophoneEnabled())
				require.True(t, got.LilyVoiceEnabled())
			},
		},
		{
			name: "lily voice enabled",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateLilyVoiceEnabled(ctx, false)
			},
			check: func(t *testing.T, got settingsdomain.Settings) {
				require.True(t, got.MicrophoneEnabled())
				require.False(t, got.LilyVoiceEnabled())
			},
		},
		{
			name: "noise suppression",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateNoiseSuppression(ctx, false)
			},
			check: func(t *testing.T, got settingsdomain.Settings) {
				require.False(t, got.NoiseSuppression())
			},
		},
		{
			name: "noise suppression db",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateNoiseSuppressionDb(ctx, 30)
			},
			check: func(t *testing.T, got settingsdomain.Settings) {
				require.Equal(t, 30, got.NoiseSuppressionDb())
			},
		},
		{
			name: "mic sensitivity db",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateMicSensitivityDb(ctx, -42)
			},
			check: func(t *testing.T, got settingsdomain.Settings) {
				require.Equal(t, -42, got.MicSensitivityDb())
			},
		},
		{
			name: "tts phrase limit runes",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateTTSPhraseLimitRunes(ctx, 40)
			},
			check: func(t *testing.T, got settingsdomain.Settings) {
				require.Equal(t, 40, got.TTSPhraseLimitRunes())
			},
		},
		{
			name: "preserve thinking",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdatePreserveThinking(ctx, false)
			},
			check: func(t *testing.T, got settingsdomain.Settings) {
				require.False(t, got.PreserveThinking())
			},
		},
		{
			name: "audio input device",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateAudioInputDevice(ctx, "  mic-1  ")
			},
			check: func(t *testing.T, got settingsdomain.Settings) {
				require.Equal(t, "mic-1", got.AudioInputDevice())
			},
		},
		{
			name: "audio output device",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateAudioOutputDevice(ctx, " spk-2 ")
			},
			check: func(t *testing.T, got settingsdomain.Settings) {
				require.Equal(t, "spk-2", got.AudioOutputDevice())
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			require.NoError(t, tc.apply(ts.svc, context.Background()))
			_, saved, _ := ts.store.snapshot()
			require.Equal(t, 1, saved)

			got, err := ts.svc.Get(context.Background())
			require.NoError(t, err)
			tc.check(t, got)

			reloaded := settingsapp.New(ts.store, ts.profiles, ts.engines, ts.secrets)
			fromStore, err := reloaded.Get(context.Background())
			require.NoError(t, err)
			tc.check(t, fromStore)
		})
	}
}

func TestServiceUpdateVoiceSettingsValidation(t *testing.T) {
	tests := []struct {
		name    string
		apply   func(s *settingsapp.Service, ctx context.Context) error
		wantErr error
	}{
		{
			name: "volume below zero",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdatePlaybackVolume(ctx, -0.1)
			},
			wantErr: settingsdomain.ErrInvalidPlaybackVolume,
		},
		{
			name: "volume above one",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdatePlaybackVolume(ctx, 1.1)
			},
			wantErr: settingsdomain.ErrInvalidPlaybackVolume,
		},
		{
			name: "volume nan",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdatePlaybackVolume(ctx, math.NaN())
			},
			wantErr: settingsdomain.ErrInvalidPlaybackVolume,
		},
		{
			name: "voice too long",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateTTSVoice(ctx, strings.Repeat("a", 101))
			},
			wantErr: settingsdomain.ErrInvalidTTSVoice,
		},
		{
			name: "noise suppression db below zero",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateNoiseSuppressionDb(ctx, -1)
			},
			wantErr: settingsdomain.ErrInvalidNoiseSuppressionDb,
		},
		{
			name: "noise suppression db above maximum",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateNoiseSuppressionDb(ctx, 41)
			},
			wantErr: settingsdomain.ErrInvalidNoiseSuppressionDb,
		},
		{
			name: "mic sensitivity db below minimum",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateMicSensitivityDb(ctx, -81)
			},
			wantErr: settingsdomain.ErrInvalidMicSensitivityDb,
		},
		{
			name: "mic sensitivity db above maximum",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateMicSensitivityDb(ctx, 1)
			},
			wantErr: settingsdomain.ErrInvalidMicSensitivityDb,
		},
		{
			name: "tts phrase limit below minimum",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateTTSPhraseLimitRunes(ctx, 19)
			},
			wantErr: settingsdomain.ErrInvalidTTSPhraseLimitRunes,
		},
		{
			name: "tts phrase limit above maximum",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateTTSPhraseLimitRunes(ctx, 1001)
			},
			wantErr: settingsdomain.ErrInvalidTTSPhraseLimitRunes,
		},
		{
			name: "audio input device too long",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateAudioInputDevice(ctx, strings.Repeat("a", 257))
			},
			wantErr: settingsdomain.ErrInvalidAudioDevice,
		},
		{
			name: "audio output device too long",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateAudioOutputDevice(ctx, strings.Repeat("a", 257))
			},
			wantErr: settingsdomain.ErrInvalidAudioDevice,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			err := tc.apply(ts.svc, context.Background())
			require.ErrorIs(t, err, tc.wantErr)
			_, saved, _ := ts.store.snapshot()
			require.Equal(t, 0, saved)

			got, err := ts.svc.Get(context.Background())
			require.NoError(t, err)
			require.Equal(t, 1.0, got.PlaybackVolume())
			require.Empty(t, got.TTSVoice())
			require.True(t, got.NoiseSuppression())
			require.Equal(t, 15, got.NoiseSuppressionDb())
			require.Equal(t, 120, got.TTSPhraseLimitRunes())
			require.True(t, got.PreserveThinking())
			require.True(t, got.MicrophoneEnabled())
			require.True(t, got.LilyVoiceEnabled())
			require.Empty(t, got.AudioInputDevice())
			require.Empty(t, got.AudioOutputDevice())
		})
	}
}

func TestServiceUpdateVoiceSettingsSaveError(t *testing.T) {
	tests := []struct {
		name  string
		apply func(s *settingsapp.Service, ctx context.Context) error
	}{
		{
			name: "playback volume",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdatePlaybackVolume(ctx, 0.5)
			},
		},
		{
			name: "tts voice",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateTTSVoice(ctx, "alloy")
			},
		},
		{
			name: "barge in",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateBargeIn(ctx, false)
			},
		},
		{
			name: "microphone enabled",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateMicrophoneEnabled(ctx, false)
			},
		},
		{
			name: "lily voice enabled",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateLilyVoiceEnabled(ctx, false)
			},
		},
		{
			name: "noise suppression",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateNoiseSuppression(ctx, false)
			},
		},
		{
			name: "noise suppression db",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateNoiseSuppressionDb(ctx, 30)
			},
		},
		{
			name: "tts phrase limit runes",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateTTSPhraseLimitRunes(ctx, 40)
			},
		},
		{
			name: "preserve thinking",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdatePreserveThinking(ctx, false)
			},
		},
		{
			name: "audio input device",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateAudioInputDevice(ctx, "mic-1")
			},
		},
		{
			name: "audio output device",
			apply: func(s *settingsapp.Service, ctx context.Context) error {
				return s.UpdateAudioOutputDevice(ctx, "spk-2")
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			ts.store.saveErr = errors.New("disk full")
			err := tc.apply(ts.svc, context.Background())
			require.ErrorContains(t, err, "disk full")
			require.Contains(t, err.Error(), "settings: save")
		})
	}
}

func TestServiceSaveErrorPreservesState(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	base := settingsdomain.NewSettings(now)
	require.NoError(t, base.UpdateBargeIn(false, now))

	tests := []struct {
		name  string
		apply func(svc *settingsapp.Service) error
	}{
		{
			name: "update default model",
			apply: func(svc *settingsapp.Service) error {
				return svc.UpdateDefaultModel(context.Background(), validProfile())
			},
		},
		{
			name: "select stt profile",
			apply: func(svc *settingsapp.Service) error {
				return svc.SelectSTTProfile(context.Background(), "stt-1")
			},
		},
		{
			name: "select tts profile",
			apply: func(svc *settingsapp.Service) error {
				return svc.SelectTTSProfile(context.Background(), "tts-1")
			},
		},
		{
			name: "update playback volume",
			apply: func(svc *settingsapp.Service) error {
				return svc.UpdatePlaybackVolume(context.Background(), 0.4)
			},
		},
		{
			name: "update tts voice",
			apply: func(svc *settingsapp.Service) error {
				return svc.UpdateTTSVoice(context.Background(), "alloy")
			},
		},
		{
			name: "update barge in",
			apply: func(svc *settingsapp.Service) error {
				return svc.UpdateBargeIn(context.Background(), true)
			},
		},
		{
			name: "update noise suppression",
			apply: func(svc *settingsapp.Service) error {
				return svc.UpdateNoiseSuppression(context.Background(), false)
			},
		},
		{
			name: "update noise suppression db",
			apply: func(svc *settingsapp.Service) error {
				return svc.UpdateNoiseSuppressionDb(context.Background(), 30)
			},
		},
		{
			name: "update tts phrase limit runes",
			apply: func(svc *settingsapp.Service) error {
				return svc.UpdateTTSPhraseLimitRunes(context.Background(), 40)
			},
		},
		{
			name: "update preserve thinking",
			apply: func(svc *settingsapp.Service) error {
				return svc.UpdatePreserveThinking(context.Background(), false)
			},
		},
		{
			name: "update microphone enabled",
			apply: func(svc *settingsapp.Service) error {
				return svc.UpdateMicrophoneEnabled(context.Background(), false)
			},
		},
		{
			name: "update lily voice enabled",
			apply: func(svc *settingsapp.Service) error {
				return svc.UpdateLilyVoiceEnabled(context.Background(), false)
			},
		},
		{
			name: "update audio input device",
			apply: func(svc *settingsapp.Service) error {
				return svc.UpdateAudioInputDevice(context.Background(), "mic-1")
			},
		},
		{
			name: "update audio output device",
			apply: func(svc *settingsapp.Service) error {
				return svc.UpdateAudioOutputDevice(context.Background(), "spk-2")
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			ts.store.setSettings(base)
			ts.store.saveErr = errors.New("disk full")

			err := tc.apply(ts.svc)
			require.ErrorContains(t, err, "settings: save")
			require.ErrorContains(t, err, "disk full")
			_, saved, _ := ts.store.snapshot()
			require.Equal(t, 1, saved)

			got, err := ts.svc.Get(context.Background())
			require.NoError(t, err)
			require.Equal(t, base.DefaultModel(), got.DefaultModel())
			require.Equal(t, base.STTProfile(), got.STTProfile())
			require.Equal(t, base.TTSProfile(), got.TTSProfile())
			require.Equal(t, base.PlaybackVolume(), got.PlaybackVolume())
			require.Equal(t, base.TTSVoice(), got.TTSVoice())
			require.Equal(t, base.BargeIn(), got.BargeIn())
			require.Equal(t, base.NoiseSuppression(), got.NoiseSuppression())
			require.Equal(t, base.NoiseSuppressionDb(), got.NoiseSuppressionDb())
			require.Equal(t, base.TTSPhraseLimitRunes(), got.TTSPhraseLimitRunes())
			require.Equal(t, base.PreserveThinking(), got.PreserveThinking())
			require.Equal(t, base.MicrophoneEnabled(), got.MicrophoneEnabled())
			require.Equal(t, base.LilyVoiceEnabled(), got.LilyVoiceEnabled())
			require.Equal(t, base.AudioInputDevice(), got.AudioInputDevice())
			require.Equal(t, base.AudioOutputDevice(), got.AudioOutputDevice())
			require.True(t, got.UpdatedAt().Equal(now))
		})
	}
}

func TestServiceUsesInjectedClock(t *testing.T) {
	fixed := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	ts := newTestService(t, settingsapp.WithClock(func() time.Time { return fixed }))
	ctx := context.Background()

	require.NoError(t, ts.svc.UpdateDefaultModel(ctx, validProfile()))
	got, err := ts.svc.Get(ctx)
	require.NoError(t, err)
	require.True(t, got.UpdatedAt().Equal(fixed))

	require.NoError(t, ts.svc.SelectSTTProfile(ctx, "stt-1"))
	got, err = ts.svc.Get(ctx)
	require.NoError(t, err)
	require.True(t, got.UpdatedAt().Equal(fixed))

	require.NoError(t, ts.svc.SelectTTSProfile(ctx, "tts-1"))
	got, err = ts.svc.Get(ctx)
	require.NoError(t, err)
	require.True(t, got.UpdatedAt().Equal(fixed))

	require.NoError(t, ts.svc.SelectArbiterProfile(ctx, "decision-1"))
	got, err = ts.svc.Get(ctx)
	require.NoError(t, err)
	require.True(t, got.UpdatedAt().Equal(fixed))

	require.NoError(t, ts.svc.UpdateBargeIn(ctx, false))
	got, err = ts.svc.Get(ctx)
	require.NoError(t, err)
	require.True(t, got.UpdatedAt().Equal(fixed))
}

func TestServiceProfileCRUD(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t)

	profiles, err := ts.svc.ListProfiles(ctx)
	require.NoError(t, err)
	require.Len(t, profiles, 4)

	got, err := ts.svc.GetProfile(ctx, engines.EngineLLM, "openai-main")
	require.NoError(t, err)
	require.Equal(t, engines.ProfileID("openai-main"), got.ID)
	_, err = ts.svc.GetProfile(ctx, engines.EngineLLM, "missing")
	require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)
	_, err = ts.svc.GetProfile(ctx, engines.EngineSTT, "openai-main")
	require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)

	created, err := ts.svc.CreateProfile(ctx, engines.Profile{
		ID:       " new-llm ",
		Engine:   " openai ",
		Type:     engines.EngineLLM,
		Endpoint: " https://new.example.com/v1 ",
		Model:    " model-new ",
	})
	require.NoError(t, err)
	require.Equal(t, engines.ProfileID("new-llm"), created.ID)
	require.Equal(t, "https://new.example.com/v1", created.Endpoint)
	require.Equal(t, "model-new", created.Model)
	require.JSONEq(t, `{}`, string(created.Params))
	validated := ts.engines.validatedProfiles()
	require.Len(t, validated, 1)
	require.Equal(t, created, validated[0])
	_, saved := ts.profiles.snapshot()
	require.Equal(t, 1, saved)

	_, err = ts.svc.GetProfile(ctx, engines.EngineLLM, "new-llm")
	require.NoError(t, err)

	updatedInput := created
	updatedInput.Endpoint = "https://updated.example.com/v1"
	updatedInput.Model = "model-updated"
	updatedInput.Params = json.RawMessage(`{"temperature":0.5}`)
	updated, err := ts.svc.UpdateProfile(ctx, updatedInput)
	require.NoError(t, err)
	require.Equal(t, "https://updated.example.com/v1", updated.Endpoint)
	require.Equal(t, "model-updated", updated.Model)
	got, err = ts.svc.GetProfile(ctx, engines.EngineLLM, "new-llm")
	require.NoError(t, err)
	require.Equal(t, "model-updated", got.Model)
	_, saved = ts.profiles.snapshot()
	require.Equal(t, 2, saved)

	require.NoError(t, ts.svc.DeleteProfile(ctx, engines.EngineLLM, "new-llm"))
	_, err = ts.svc.GetProfile(ctx, engines.EngineLLM, "new-llm")
	require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)
	_, saved = ts.profiles.snapshot()
	require.Equal(t, 3, saved)
	require.Equal(t, []string{"LILY_LLM_NEW_LLM"}, ts.secrets.deleteSnapshot())
}

func TestServiceProfileCreateValidation(t *testing.T) {
	tests := []struct {
		name    string
		profile engines.Profile
		prepare func(ts *testService)
		wantErr error
	}{
		{
			name: "empty id",
			profile: engines.Profile{
				Engine: "openai",
				Type:   engines.EngineLLM,
			},
			wantErr: settingsdomain.ErrInvalidProfile,
		},
		{
			name: "invalid type",
			profile: engines.Profile{
				ID:     "x",
				Engine: "openai",
				Type:   "image",
			},
			wantErr: settingsdomain.ErrInvalidProfile,
		},
		{
			name: "duplicate",
			profile: engines.Profile{
				ID:     "openai-main",
				Engine: "openai",
				Type:   engines.EngineLLM,
			},
			wantErr: settingsdomain.ErrDuplicateProfile,
		},
		{
			name: "engine validation failure",
			profile: engines.Profile{
				ID:     "new-profile",
				Engine: "openai",
				Type:   engines.EngineLLM,
			},
			prepare: func(ts *testService) {
				ts.engines.validateErr = engines.ErrInvalidProfileParams
			},
			wantErr: engines.ErrInvalidProfileParams,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			if tc.prepare != nil {
				tc.prepare(ts)
			}
			_, err := ts.svc.CreateProfile(context.Background(), tc.profile)
			require.ErrorIs(t, err, tc.wantErr)
			_, saved := ts.profiles.snapshot()
			require.Equal(t, 0, saved)
			if tc.name != "duplicate" {
				_, getErr := ts.svc.GetProfile(context.Background(), tc.profile.Type, tc.profile.ID)
				require.ErrorIs(t, getErr, settingsdomain.ErrProfileNotFound)
			}
		})
	}
}

func TestServiceProfileCreateSaveErrorPreservesCatalog(t *testing.T) {
	ts := newTestService(t)
	ts.profiles.saveErr = errors.New("disk full")
	_, err := ts.svc.CreateProfile(context.Background(), engines.Profile{
		ID:       "new-profile",
		Engine:   "openai",
		Type:     engines.EngineLLM,
		Endpoint: "https://x/v1",
		Model:    "m",
	})
	require.ErrorContains(t, err, "settings: save create profile")
	require.ErrorContains(t, err, "disk full")
	_, err = ts.svc.GetProfile(context.Background(), engines.EngineLLM, "new-profile")
	require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)
}

func TestServiceProfileUpdateErrors(t *testing.T) {
	tests := []struct {
		name    string
		profile engines.Profile
		prepare func(ts *testService)
		wantErr error
	}{
		{
			name: "not found",
			profile: engines.Profile{
				ID:       "missing",
				Engine:   "openai",
				Type:     engines.EngineLLM,
				Endpoint: "https://x/v1",
			},
			wantErr: settingsdomain.ErrProfileNotFound,
		},
		{
			name: "wrong key type",
			profile: engines.Profile{
				ID:       "openai-main",
				Engine:   "openai",
				Type:     engines.EngineSTT,
				Endpoint: "https://x/v1",
			},
			wantErr: settingsdomain.ErrProfileNotFound,
		},
		{
			name: "engine validation failure",
			profile: engines.Profile{
				ID:       "openai-main",
				Engine:   "openai",
				Type:     engines.EngineLLM,
				Endpoint: "https://changed/v1",
				Model:    "changed",
			},
			prepare: func(ts *testService) {
				ts.engines.validateErr = engines.ErrInvalidProfileParams
			},
			wantErr: engines.ErrInvalidProfileParams,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			original, err := ts.svc.GetProfile(
				context.Background(),
				engines.EngineLLM,
				"openai-main",
			)
			require.NoError(t, err)
			if tc.prepare != nil {
				tc.prepare(ts)
			}
			_, err = ts.svc.UpdateProfile(context.Background(), tc.profile)
			require.ErrorIs(t, err, tc.wantErr)
			_, saved := ts.profiles.snapshot()
			require.Equal(t, 0, saved)
			after, err := ts.svc.GetProfile(context.Background(), engines.EngineLLM, "openai-main")
			require.NoError(t, err)
			require.Equal(t, original, after)
		})
	}

	t.Run("save error preserves profile", func(t *testing.T) {
		ts := newTestService(t)
		ts.profiles.saveErr = errors.New("disk full")
		_, err := ts.svc.UpdateProfile(context.Background(), engines.Profile{
			ID:       "openai-main",
			Engine:   "openai",
			Type:     engines.EngineLLM,
			Endpoint: "https://changed/v1",
			Model:    "changed",
		})
		require.ErrorContains(t, err, "settings: save update profile")
		got, err := ts.svc.GetProfile(context.Background(), engines.EngineLLM, "openai-main")
		require.NoError(t, err)
		require.Equal(t, "https://api.example.com/v1", got.Endpoint)
	})
}

func TestServiceDeleteProfileInUse(t *testing.T) {
	tests := []struct {
		name     string
		kind     engines.EngineType
		id       engines.ProfileID
		settings func(s *settingsdomain.Settings)
		usage    settingsapp.ProfileUsage
	}{
		{
			name: "default model",
			kind: engines.EngineLLM,
			id:   "openai-main",
			settings: func(s *settingsdomain.Settings) {
				require.NoError(t, s.UpdateDefaultModel(convdomain.ModelProfile{
					LLMProfile: "openai-main",
					Params:     convdomain.DefaultGenerationParams(),
				}, time.Now()))
			},
			usage: settingsapp.UsageDefaultModel,
		},
		{
			name: "stt profile",
			kind: engines.EngineSTT,
			id:   "stt-1",
			settings: func(s *settingsdomain.Settings) {
				require.NoError(t, s.SelectSTTProfile("stt-1", time.Now()))
			},
			usage: settingsapp.UsageSTTProfile,
		},
		{
			name: "tts profile",
			kind: engines.EngineTTS,
			id:   "tts-1",
			settings: func(s *settingsdomain.Settings) {
				require.NoError(t, s.SelectTTSProfile("tts-1", time.Now()))
			},
			usage: settingsapp.UsageTTSProfile,
		},
		{
			name: "arbiter profile",
			kind: engines.EngineDecision,
			id:   "decision-1",
			settings: func(s *settingsdomain.Settings) {
				require.NoError(t, s.SelectArbiterProfile("decision-1", time.Now()))
			},
			usage: settingsapp.UsageArbiterProfile,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestService(t)
			stored := settingsdomain.NewSettings(time.Now())
			tc.settings(&stored)
			ts.store.setSettings(stored)

			err := ts.svc.DeleteProfile(context.Background(), tc.kind, tc.id)
			require.ErrorIs(t, err, settingsapp.ErrProfileInUse)
			var inUse *settingsapp.ProfileInUseError
			require.ErrorAs(t, err, &inUse)
			require.Equal(t, tc.kind, inUse.Kind)
			require.Equal(t, tc.id, inUse.ID)
			require.Equal(t, []settingsapp.ProfileUsage{tc.usage}, inUse.UsedBy)
			_, saved := ts.profiles.snapshot()
			require.Equal(t, 0, saved)
			require.Empty(t, ts.secrets.deleteSnapshot())
			_, getErr := ts.svc.GetProfile(context.Background(), tc.kind, tc.id)
			require.NoError(t, getErr)
		})
	}

	t.Run("same id under another kind is not in use", func(t *testing.T) {
		ts := newTestService(t)
		stored := settingsdomain.NewSettings(time.Now())
		require.NoError(t, stored.UpdateDefaultModel(convdomain.ModelProfile{
			LLMProfile: "openai-main",
			Params:     convdomain.DefaultGenerationParams(),
		}, time.Now()))
		ts.store.setSettings(stored)
		_, err := ts.svc.CreateProfile(context.Background(), engines.Profile{
			ID:       "openai-main",
			Engine:   "openai",
			Type:     engines.EngineSTT,
			Endpoint: "https://x/v1",
		})
		require.NoError(t, err)

		require.NoError(t, ts.svc.DeleteProfile(context.Background(), engines.EngineSTT, "openai-main"))
		_, err = ts.svc.GetProfile(context.Background(), engines.EngineSTT, "openai-main")
		require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)
		_, err = ts.svc.GetProfile(context.Background(), engines.EngineLLM, "openai-main")
		require.NoError(t, err)
		require.Equal(t, []string{"LILY_STT_OPENAI_MAIN"}, ts.secrets.deleteSnapshot())
	})
}

func TestServiceDeleteProfileErrors(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		ts := newTestService(t)
		err := ts.svc.DeleteProfile(context.Background(), engines.EngineLLM, "missing")
		require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)
		require.Empty(t, ts.secrets.deleteSnapshot())
	})

	t.Run("save error preserves profile", func(t *testing.T) {
		ts := newTestService(t)
		ts.profiles.saveErr = errors.New("disk full")
		err := ts.svc.DeleteProfile(context.Background(), engines.EngineLLM, "openai-main")
		require.ErrorContains(t, err, "settings: save delete profile")
		_, err = ts.svc.GetProfile(context.Background(), engines.EngineLLM, "openai-main")
		require.NoError(t, err)
		require.Empty(t, ts.secrets.deleteSnapshot())
	})
}

func TestServiceDeleteProfileSecretCleanup(t *testing.T) {
	t.Run("deletes derived secret after catalog save", func(t *testing.T) {
		ts := newTestService(t)
		require.NoError(t, ts.svc.DeleteProfile(
			context.Background(),
			engines.EngineDecision,
			"decision-1",
		))
		require.Equal(t, []string{"LILY_DECISION_DECISION_1"}, ts.secrets.deleteSnapshot())
		_, err := ts.svc.GetProfile(context.Background(), engines.EngineDecision, "decision-1")
		require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)
	})

	t.Run("delete failure warns and keeps profile deletion", func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logs, nil))
		ts := newTestService(t, settingsapp.WithLogger(logger))
		ts.secrets.deleteErr = errors.New("keyring unavailable")

		require.NoError(t, ts.svc.DeleteProfile(context.Background(), engines.EngineSTT, "stt-1"))
		_, err := ts.svc.GetProfile(context.Background(), engines.EngineSTT, "stt-1")
		require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)
		require.Equal(t, []string{"LILY_STT_STT_1"}, ts.secrets.deleteSnapshot())
		require.Contains(t, logs.String(), "delete profile secret")
		require.Contains(t, logs.String(), "LILY_STT_STT_1")
		require.Contains(t, logs.String(), "keyring unavailable")
	})

	t.Run("nil secret store skips cleanup", func(t *testing.T) {
		ts := newTestService(t)
		svc := settingsapp.New(ts.store, ts.profiles, ts.engines, nil)
		require.NoError(t, svc.DeleteProfile(context.Background(), engines.EngineTTS, "tts-1"))
		_, err := svc.GetProfile(context.Background(), engines.EngineTTS, "tts-1")
		require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)
	})
}

func TestServiceListEngines(t *testing.T) {
	ts := newTestService(t)
	descriptors, err := ts.svc.ListEngines(context.Background(), engines.EngineLLM)
	require.NoError(t, err)
	require.Len(t, descriptors, 1)
	require.Equal(t, engines.EngineID("openai"), descriptors[0].EngineID)

	ts.engines.listErr = engines.ErrKindMismatch
	_, err = ts.svc.ListEngines(context.Background(), engines.EngineTTS)
	require.ErrorIs(t, err, engines.ErrKindMismatch)
}

func TestServiceSecrets(t *testing.T) {
	ctx := context.Background()

	t.Run("status passthrough", func(t *testing.T) {
		ts := newTestService(t)
		ts.secrets.statuses["OPENAI_API_KEY"] = settingsports.SecretStatus{
			Ref:              "OPENAI_API_KEY",
			HasSecret:        true,
			Source:           settingsports.SecretSourceEnv,
			KeyringAvailable: true,
		}
		status, err := ts.svc.SecretStatus(ctx, "OPENAI_API_KEY")
		require.NoError(t, err)
		require.Equal(t, ts.secrets.statuses["OPENAI_API_KEY"], status)
	})

	t.Run("empty ref status delegates", func(t *testing.T) {
		ts := newTestService(t)
		status, err := ts.svc.SecretStatus(ctx, "")
		require.NoError(t, err)
		require.Equal(t, settingsports.SecretSourceNone, status.Source)
		require.False(t, status.HasSecret)
	})

	t.Run("status error", func(t *testing.T) {
		ts := newTestService(t)
		ts.secrets.statusErr = settingsports.ErrSecretStoreUnavailable
		_, err := ts.svc.SecretStatus(ctx, "KEY")
		require.ErrorIs(t, err, settingsports.ErrSecretStoreUnavailable)
	})

	t.Run("keyring availability delegates", func(t *testing.T) {
		ts := newTestService(t)
		require.False(t, ts.svc.KeyringAvailable(ctx))
		ts.secrets.keyringAvailable = true
		require.True(t, ts.svc.KeyringAvailable(ctx))
	})

	t.Run("nil secret store keyring unavailable", func(t *testing.T) {
		ts := newTestService(t)
		svc := settingsapp.New(ts.store, ts.profiles, ts.engines, nil)
		require.False(t, svc.KeyringAvailable(ctx))
	})

	t.Run("set stores and returns fresh status", func(t *testing.T) {
		ts := newTestService(t)
		status, err := ts.svc.SetSecret(ctx, "OPENAI_API_KEY", "sk-secret")
		require.NoError(t, err)
		require.Equal(t, "OPENAI_API_KEY", status.Ref)
		require.True(t, status.HasSecret)
		require.Equal(t, settingsports.SecretSourceKeyring, status.Source)
		require.True(t, status.KeyringStored)
		require.True(t, status.KeyringAvailable)
		require.Equal(t, []string{"OPENAI_API_KEY"}, ts.secrets.sets)
		require.Equal(t, 1, ts.secrets.statusCalls)
	})

	t.Run("derived refs accepted", func(t *testing.T) {
		ts := newTestService(t)
		status, err := ts.svc.SetSecret(ctx, "LILY_LLM_OPENAI_MAIN", "sk-secret")
		require.NoError(t, err)
		require.Equal(t, "LILY_LLM_OPENAI_MAIN", status.Ref)
		require.True(t, status.HasSecret)
		status, err = ts.svc.ClearSecret(ctx, "LILY_TTS_OMNIVOICE_LOCAL")
		require.NoError(t, err)
		require.False(t, status.HasSecret)
	})

	t.Run("set empty ref rejected", func(t *testing.T) {
		ts := newTestService(t)
		_, err := ts.svc.SetSecret(ctx, "  ", "sk-secret")
		require.ErrorIs(t, err, settingsdomain.ErrInvalidSecretRef)
		require.Empty(t, ts.secrets.sets)
	})

	t.Run("set error propagates", func(t *testing.T) {
		tests := []error{
			settingsports.ErrEmptySecret,
			settingsports.ErrSecretTooLarge,
			settingsports.ErrSecretStoreUnavailable,
		}
		for _, storeErr := range tests {
			ts := newTestService(t)
			ts.secrets.setErr = storeErr
			_, err := ts.svc.SetSecret(ctx, "KEY", "value")
			require.ErrorIs(t, err, storeErr)
		}
	})

	t.Run("clear deletes and returns fresh status", func(t *testing.T) {
		ts := newTestService(t)
		_, err := ts.svc.SetSecret(ctx, "KEY", "value")
		require.NoError(t, err)
		status, err := ts.svc.ClearSecret(ctx, "KEY")
		require.NoError(t, err)
		require.False(t, status.HasSecret)
		require.Equal(t, settingsports.SecretSourceNone, status.Source)
		require.Equal(t, []string{"KEY"}, ts.secrets.deletes)
	})

	t.Run("clear empty ref rejected", func(t *testing.T) {
		ts := newTestService(t)
		_, err := ts.svc.ClearSecret(ctx, "")
		require.ErrorIs(t, err, settingsdomain.ErrInvalidSecretRef)
		require.Empty(t, ts.secrets.deletes)
	})

	t.Run("clear error propagates", func(t *testing.T) {
		ts := newTestService(t)
		ts.secrets.deleteErr = settingsports.ErrSecretStoreUnavailable
		_, err := ts.svc.ClearSecret(ctx, "KEY")
		require.ErrorIs(t, err, settingsports.ErrSecretStoreUnavailable)
	})

	t.Run("nil secret store", func(t *testing.T) {
		ts := newTestService(t)
		svc := settingsapp.New(ts.store, ts.profiles, ts.engines, nil)
		_, err := svc.SecretStatus(ctx, "KEY")
		require.ErrorIs(t, err, settingsports.ErrSecretStoreUnavailable)
		_, err = svc.SetSecret(ctx, "KEY", "value")
		require.ErrorIs(t, err, settingsports.ErrSecretStoreUnavailable)
		_, err = svc.ClearSecret(ctx, "KEY")
		require.ErrorIs(t, err, settingsports.ErrSecretStoreUnavailable)
	})
}

func TestServiceConcurrentReadsAndUpdates(t *testing.T) {
	ts := newTestService(t)
	require.NoError(t, ts.svc.Load(context.Background()))

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				_, err := ts.svc.Get(context.Background())
				assert.NoError(t, err)
				_, err = ts.svc.ListProfiles(context.Background())
				assert.NoError(t, err)
				assert.NoError(t, ts.svc.UpdateBargeIn(context.Background(), true))
			}
		}()
	}
	wg.Wait()
}

func TestServiceLoadCleanupPreservesRetortPrompt(t *testing.T) {
	ts := newTestService(t)
	stored := settingsdomain.NewSettings(time.Now())
	require.NoError(t, stored.SelectSTTProfile("gone", time.Now()))
	require.NoError(t, stored.UpdateArbiterRetortPrompt("  Snap back.  ", time.Now()))
	ts.store.setSettings(stored)

	require.NoError(t, ts.svc.Load(context.Background()))
	got, err := ts.svc.Get(context.Background())
	require.NoError(t, err)
	require.Empty(t, got.STTProfile())
	require.Equal(t, "Snap back.", got.ArbiterRetortPrompt())
}

func TestServiceLoadCleanupPreservesTTSPhraseLimitRunes(t *testing.T) {
	ts := newTestService(t)
	stored := settingsdomain.NewSettings(time.Now())
	require.NoError(t, stored.SelectSTTProfile("gone", time.Now()))
	require.NoError(t, stored.UpdateTTSPhraseLimitRunes(40, time.Now()))
	ts.store.setSettings(stored)

	require.NoError(t, ts.svc.Load(context.Background()))
	got, err := ts.svc.Get(context.Background())
	require.NoError(t, err)
	require.Empty(t, got.STTProfile())
	require.Equal(t, 40, got.TTSPhraseLimitRunes())
}

func TestServiceLoadCleanupPreservesPreserveThinking(t *testing.T) {
	ts := newTestService(t)
	stored := settingsdomain.NewSettings(time.Now())
	require.NoError(t, stored.SelectSTTProfile("gone", time.Now()))
	require.NoError(t, stored.UpdatePreserveThinking(false, time.Now()))
	ts.store.setSettings(stored)

	require.NoError(t, ts.svc.Load(context.Background()))
	got, err := ts.svc.Get(context.Background())
	require.NoError(t, err)
	require.Empty(t, got.STTProfile())
	require.False(t, got.PreserveThinking())
}

func TestServiceLoadCleanupPreservesBargeIn(t *testing.T) {
	ts := newTestService(t)
	stored := settingsdomain.NewSettings(time.Now())
	require.NoError(t, stored.SelectSTTProfile("gone", time.Now()))
	require.NoError(t, stored.UpdateBargeIn(false, time.Now()))
	ts.store.setSettings(stored)

	require.NoError(t, ts.svc.Load(context.Background()))
	got, err := ts.svc.Get(context.Background())
	require.NoError(t, err)
	require.Empty(t, got.STTProfile())
	require.False(t, got.BargeIn())

	_, _, persisted := ts.store.snapshot()
	require.False(t, persisted.BargeIn())
}

func TestServiceLoadCleanupPreservesVoiceCapabilities(t *testing.T) {
	ts := newTestService(t)
	stored := settingsdomain.NewSettings(time.Now())
	require.NoError(t, stored.SelectSTTProfile("gone", time.Now()))
	require.NoError(t, stored.UpdateMicrophoneEnabled(false, time.Now()))
	require.NoError(t, stored.UpdateLilyVoiceEnabled(false, time.Now()))
	ts.store.setSettings(stored)

	require.NoError(t, ts.svc.Load(context.Background()))
	got, err := ts.svc.Get(context.Background())
	require.NoError(t, err)
	require.Empty(t, got.STTProfile())
	require.False(t, got.MicrophoneEnabled())
	require.False(t, got.LilyVoiceEnabled())

	_, _, persisted := ts.store.snapshot()
	require.False(t, persisted.MicrophoneEnabled())
	require.False(t, persisted.LilyVoiceEnabled())
}
