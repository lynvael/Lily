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
	"github.com/lynvael/Lily/internal/settings/ports"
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
	store := &fakeStore{loadErr: ports.ErrSettingsNotFound}
	svc := settingsapp.New(store)
	_, err := svc.Get(context.Background())
	require.ErrorIs(t, err, ports.ErrSettingsNotFound)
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
