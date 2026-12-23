package app_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

type fakeStore struct {
	settings settingsdomain.Settings
	loaded   int
	saved    int
	loadErr  error
	saveErr  error
}

func (f *fakeStore) Load(_ context.Context) (settingsdomain.Settings, error) {
	f.loaded++
	if f.loadErr != nil {
		return settingsdomain.Settings{}, f.loadErr
	}
	return f.settings, nil
}

func (f *fakeStore) Save(_ context.Context, s settingsdomain.Settings) error {
	f.saved++
	if f.saveErr != nil {
		return f.saveErr
	}
	f.settings = s
	return nil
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

func TestServiceGetLoadsOnce(t *testing.T) {
	store := &fakeStore{}
	svc := settingsapp.New(store)

	_, err := svc.Get(context.Background())
	require.NoError(t, err)
	_, err = svc.Get(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, store.loaded)
}

func TestServiceGetPropagatesLoadError(t *testing.T) {
	notFound := errors.New("settings not found")
	store := &fakeStore{loadErr: notFound}
	svc := settingsapp.New(store)
	_, err := svc.Get(context.Background())
	require.ErrorIs(t, err, notFound)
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
			store := &fakeStore{}
			svc := settingsapp.New(store)

			require.NoError(t, svc.UpdateDefaultModelPatch(context.Background(), tc.patch))
			require.Equal(t, 1, store.saved)

			got, err := svc.Get(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.want, got.DefaultModel())

			reloaded := settingsapp.New(store)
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
	store := &fakeStore{settings: stored}
	svc := settingsapp.New(store)

	err := svc.UpdateDefaultModelPatch(context.Background(), settingsapp.DefaultModelPatch{
		LLMProfile: "openai-main",
		Params:     settingsapp.GenerationParamsPatch{TopP: ptr(0.8)},
	})
	require.NoError(t, err)

	got, err := svc.Get(context.Background())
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
			store := &fakeStore{}
			svc := settingsapp.New(store)

			err := svc.UpdateDefaultModelPatch(context.Background(), tc.patch)
			require.ErrorIs(t, err, tc.wantErr)
			require.Equal(t, 0, store.saved)
		})
	}
}

func TestServiceUpdateDefaultModelPatchProfileLookup(t *testing.T) {
	lookupErr := errors.New("profile not in config")
	var seenKind engines.EngineType
	var seenID engines.ProfileID
	store := &fakeStore{}
	svc := settingsapp.New(store, settingsapp.WithProfileLookup(
		func(_ context.Context, kind engines.EngineType, id engines.ProfileID) error {
			seenKind, seenID = kind, id
			return lookupErr
		},
	))

	err := svc.UpdateDefaultModelPatch(context.Background(), settingsapp.DefaultModelPatch{
		LLMProfile: "missing-profile",
	})
	require.ErrorIs(t, err, lookupErr)
	require.Contains(t, err.Error(), `settings: profile "missing-profile"`)
	require.Equal(t, engines.EngineLLM, seenKind)
	require.Equal(t, engines.ProfileID("missing-profile"), seenID)
	require.Equal(t, 0, store.saved)
}

func TestServiceUpdateDefaultModelPatchSaveError(t *testing.T) {
	store := &fakeStore{saveErr: errors.New("disk full")}
	svc := settingsapp.New(store)

	err := svc.UpdateDefaultModelPatch(context.Background(), settingsapp.DefaultModelPatch{
		LLMProfile: "openai-main",
	})
	require.ErrorContains(t, err, "settings: save")
	require.ErrorContains(t, err, "disk full")
	require.Equal(t, 1, store.saved)

	got, err := svc.Get(context.Background())
	require.NoError(t, err)
	require.Empty(t, got.DefaultModel().LLMProfile)
}

func TestServiceUpdateDefaultModel(t *testing.T) {
	tests := []struct {
		name    string
		profile convdomain.ModelProfile
		wantErr error
	}{
		{name: "valid", profile: validProfile(), wantErr: nil},
		{name: "empty profile", profile: convdomain.ModelProfile{}, wantErr: convdomain.ErrInvalidModelProfile},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			svc := settingsapp.New(store)

			err := svc.UpdateDefaultModel(context.Background(), tc.profile)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Equal(t, 0, store.saved)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, store.saved)

			got, err := svc.Get(context.Background())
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
	}{
		{name: "stt select", call: func(s *settingsapp.Service, ctx context.Context, id engines.ProfileID) error {
			return s.SelectSTTProfile(ctx, id)
		}, id: "whisper"},
		{name: "stt deselect", call: func(s *settingsapp.Service, ctx context.Context, id engines.ProfileID) error {
			return s.SelectSTTProfile(ctx, id)
		}, id: ""},
		{name: "tts select", call: func(s *settingsapp.Service, ctx context.Context, id engines.ProfileID) error {
			return s.SelectTTSProfile(ctx, id)
		}, id: "omnivoice-local"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			svc := settingsapp.New(store)
			require.NoError(t, tc.call(svc, context.Background(), tc.id))
			require.Equal(t, 1, store.saved)
		})
	}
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
				return s.UpdateBargeIn(ctx, true)
			},
			check: func(t *testing.T, got settingsdomain.Settings) {
				require.True(t, got.BargeIn())
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			svc := settingsapp.New(store)
			require.NoError(t, tc.apply(svc, context.Background()))
			require.Equal(t, 1, store.saved)

			got, err := svc.Get(context.Background())
			require.NoError(t, err)
			tc.check(t, got)

			persisted, err := store.Load(context.Background())
			require.NoError(t, err)
			tc.check(t, persisted)

			reloaded := settingsapp.New(store)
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
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{settings: settingsdomain.NewSettings(time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC))}
			svc := settingsapp.New(store)
			err := tc.apply(svc, context.Background())
			require.ErrorIs(t, err, tc.wantErr)
			require.Equal(t, 0, store.saved)

			got, err := svc.Get(context.Background())
			require.NoError(t, err)
			require.Equal(t, 1.0, got.PlaybackVolume())
			require.Empty(t, got.TTSVoice())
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
				return s.UpdateBargeIn(ctx, true)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{saveErr: errors.New("disk full")}
			svc := settingsapp.New(store)
			err := tc.apply(svc, context.Background())
			require.ErrorContains(t, err, "disk full")
			require.Contains(t, err.Error(), "settings: save")
		})
	}
}

func TestServiceProfileLookup(t *testing.T) {
	lookupErr := errors.New("profile not in config")
	store := &fakeStore{}
	svc := settingsapp.New(store, settingsapp.WithProfileLookup(
		func(_ context.Context, _ engines.EngineType, _ engines.ProfileID) error {
			return lookupErr
		},
	))

	err := svc.UpdateDefaultModel(context.Background(), validProfile())
	require.ErrorIs(t, err, lookupErr)
	require.Equal(t, 0, store.saved)

	err = svc.SelectSTTProfile(context.Background(), "whatever")
	require.ErrorIs(t, err, lookupErr)
}

func TestServiceSaveError(t *testing.T) {
	store := &fakeStore{saveErr: errors.New("disk full")}
	svc := settingsapp.New(store)
	err := svc.UpdateDefaultModel(context.Background(), validProfile())
	require.Error(t, err)
	require.Contains(t, err.Error(), "disk full")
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
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{settings: base, saveErr: errors.New("disk full")}
			svc := settingsapp.New(store)

			err := tc.apply(svc)
			require.ErrorContains(t, err, "settings: save")
			require.ErrorContains(t, err, "disk full")
			require.Equal(t, 1, store.saved)

			got, err := svc.Get(context.Background())
			require.NoError(t, err)
			require.Equal(t, base.DefaultModel(), got.DefaultModel())
			require.Equal(t, base.STTProfile(), got.STTProfile())
			require.Equal(t, base.TTSProfile(), got.TTSProfile())
			require.Equal(t, base.PlaybackVolume(), got.PlaybackVolume())
			require.Equal(t, base.TTSVoice(), got.TTSVoice())
			require.Equal(t, base.BargeIn(), got.BargeIn())
			require.True(t, got.UpdatedAt().Equal(now))

			events := got.PullEvents()
			require.Len(t, events, 1)
			updated, ok := events[0].(settingsdomain.SettingsUpdated)
			require.True(t, ok)
			require.Equal(t, settingsdomain.FieldBargeIn, updated.Field)
			require.True(t, updated.OccurredAt.Equal(now))

			require.Equal(t, base.DefaultModel(), store.settings.DefaultModel())
			require.Equal(t, base.PlaybackVolume(), store.settings.PlaybackVolume())
			require.True(t, store.settings.UpdatedAt().Equal(now))
		})
	}
}
