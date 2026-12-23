package app_test

import (
	"context"
	"errors"
	"testing"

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
