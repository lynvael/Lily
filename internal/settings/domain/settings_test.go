package domain_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

var testNow = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func validProfile() convdomain.ModelProfile {
	return convdomain.ModelProfile{
		LLMProfile:   engines.ProfileID("openai-main"),
		SystemPrompt: "You are Lily.",
		Params:       convdomain.DefaultGenerationParams(),
	}
}

func TestNewSettingsDefaults(t *testing.T) {
	s := settingsdomain.NewSettings(testNow)
	require.Empty(t, s.DefaultModel().LLMProfile)
	require.Empty(t, s.DefaultModel().SystemPrompt)
	require.Equal(t, convdomain.DefaultGenerationParams(), s.DefaultModel().Params)
	require.NoError(t, s.DefaultModel().Params.Validate())
	require.Empty(t, s.STTProfile())
	require.Empty(t, s.TTSProfile())
	require.Equal(t, 1.0, s.PlaybackVolume())
	require.Empty(t, s.TTSVoice())
	require.False(t, s.BargeIn())
	require.True(t, s.UpdatedAt().Equal(testNow))
	require.Empty(t, s.PullEvents())
}

func TestSettingsUpdateDefaultModel(t *testing.T) {
	t.Run("valid update emits event", func(t *testing.T) {
		s := settingsdomain.NewSettings(testNow)
		require.NoError(t, s.UpdateDefaultModel(validProfile(), testNow))
		require.Equal(t, engines.ProfileID("openai-main"), s.DefaultModel().LLMProfile)

		events := s.PullEvents()
		require.Len(t, events, 1)
		updated, ok := events[0].(settingsdomain.SettingsUpdated)
		require.True(t, ok)
		require.Equal(t, settingsdomain.FieldDefaultModel, updated.Field)
		require.Empty(t, s.PullEvents())
	})

	t.Run("invalid profile rejected", func(t *testing.T) {
		s := settingsdomain.NewSettings(testNow)
		err := s.UpdateDefaultModel(convdomain.ModelProfile{}, testNow)
		require.ErrorIs(t, err, convdomain.ErrInvalidModelProfile)
		require.Equal(t, convdomain.ModelProfile{Params: convdomain.DefaultGenerationParams()}, s.DefaultModel())
	})

	t.Run("invalid params rejected", func(t *testing.T) {
		s := settingsdomain.NewSettings(testNow)
		bad := validProfile()
		bad.Params.Temperature = 9
		err := s.UpdateDefaultModel(bad, testNow)
		require.ErrorIs(t, err, convdomain.ErrInvalidGenerationParams)
	})
}

func TestSettingsSelectAudioProfiles(t *testing.T) {
	t.Run("empty id allowed", func(t *testing.T) {
		s := settingsdomain.NewSettings(testNow)
		require.NoError(t, s.SelectSTTProfile("", testNow))
		require.NoError(t, s.SelectTTSProfile("", testNow))
		require.Empty(t, s.STTProfile())
		require.Empty(t, s.TTSProfile())
		require.Len(t, s.PullEvents(), 2)
	})

	t.Run("selection replaces previous", func(t *testing.T) {
		s := settingsdomain.NewSettings(testNow)
		require.NoError(t, s.SelectSTTProfile("whisper", testNow))
		require.NoError(t, s.SelectSTTProfile("other", testNow))
		require.Equal(t, engines.ProfileID("other"), s.STTProfile())
	})
}

func TestSettingsUpdatePlaybackVolume(t *testing.T) {
	later := testNow.Add(time.Hour)
	tests := []struct {
		name    string
		volume  float64
		wantErr error
	}{
		{name: "zero", volume: 0},
		{name: "mid", volume: 0.5},
		{name: "one", volume: 1},
		{name: "below zero", volume: -0.01, wantErr: settingsdomain.ErrInvalidPlaybackVolume},
		{name: "above one", volume: 1.01, wantErr: settingsdomain.ErrInvalidPlaybackVolume},
		{name: "nan", volume: math.NaN(), wantErr: settingsdomain.ErrInvalidPlaybackVolume},
		{name: "positive inf", volume: math.Inf(1), wantErr: settingsdomain.ErrInvalidPlaybackVolume},
		{name: "negative inf", volume: math.Inf(-1), wantErr: settingsdomain.ErrInvalidPlaybackVolume},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := settingsdomain.NewSettings(testNow)
			err := s.UpdatePlaybackVolume(tc.volume, later)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Equal(t, 1.0, s.PlaybackVolume())
				require.True(t, s.UpdatedAt().Equal(testNow))
				require.Empty(t, s.PullEvents())
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.volume, s.PlaybackVolume())
			require.True(t, s.UpdatedAt().Equal(later))

			events := s.PullEvents()
			require.Len(t, events, 1)
			updated, ok := events[0].(settingsdomain.SettingsUpdated)
			require.True(t, ok)
			require.Equal(t, settingsdomain.FieldPlaybackVolume, updated.Field)
			require.True(t, updated.OccurredAt.Equal(later))
		})
	}
}

func TestSettingsUpdateTTSVoice(t *testing.T) {
	later := testNow.Add(time.Hour)
	tests := []struct {
		name    string
		voice   string
		want    string
		wantErr error
	}{
		{name: "empty", voice: "", want: ""},
		{name: "whitespace only becomes empty", voice: "   ", want: ""},
		{name: "trimmed", voice: "  alloy  ", want: "alloy"},
		{name: "exactly 100 chars", voice: strings.Repeat("a", 100), want: strings.Repeat("a", 100)},
		{name: "100 runes multibyte", voice: strings.Repeat("я", 100), want: strings.Repeat("я", 100)},
		{name: "101 chars rejected", voice: strings.Repeat("a", 101), wantErr: settingsdomain.ErrInvalidTTSVoice},
		{name: "101 runes rejected", voice: strings.Repeat("я", 101), wantErr: settingsdomain.ErrInvalidTTSVoice},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := settingsdomain.NewSettings(testNow)
			err := s.UpdateTTSVoice(tc.voice, later)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Empty(t, s.TTSVoice())
				require.True(t, s.UpdatedAt().Equal(testNow))
				require.Empty(t, s.PullEvents())
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, s.TTSVoice())
			require.True(t, s.UpdatedAt().Equal(later))

			events := s.PullEvents()
			require.Len(t, events, 1)
			updated, ok := events[0].(settingsdomain.SettingsUpdated)
			require.True(t, ok)
			require.Equal(t, settingsdomain.FieldTTSVoice, updated.Field)
			require.True(t, updated.OccurredAt.Equal(later))
		})
	}
}

func TestSettingsUpdateBargeIn(t *testing.T) {
	tests := []struct {
		name    string
		enabled bool
		want    bool
	}{
		{name: "enable", enabled: true, want: true},
		{name: "disable", enabled: false, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			later := testNow.Add(time.Hour)
			s := settingsdomain.NewSettings(testNow)
			require.NoError(t, s.UpdateBargeIn(tc.enabled, later))
			require.Equal(t, tc.want, s.BargeIn())
			require.True(t, s.UpdatedAt().Equal(later))

			events := s.PullEvents()
			require.Len(t, events, 1)
			updated, ok := events[0].(settingsdomain.SettingsUpdated)
			require.True(t, ok)
			require.Equal(t, settingsdomain.FieldBargeIn, updated.Field)
			require.True(t, updated.OccurredAt.Equal(later))
		})
	}
}

func TestRestoreSettings(t *testing.T) {
	customParams := convdomain.GenerationParams{
		Temperature: 0.2,
		TopP:        0.5,
		MaxTokens:   64,
	}
	tests := []struct {
		name        string
		profile     convdomain.ModelProfile
		volume      float64
		voice       string
		bargeIn     bool
		wantVoice   string
		wantErr     error
		wantProfile convdomain.ModelProfile
	}{
		{
			name:        "valid restore",
			profile:     validProfile(),
			volume:      0.35,
			voice:       "  alloy  ",
			bargeIn:     true,
			wantProfile: validProfile(),
		},
		{
			name:        "empty default model materializes default params",
			profile:     convdomain.ModelProfile{},
			volume:      1,
			wantProfile: convdomain.ModelProfile{Params: convdomain.DefaultGenerationParams()},
		},
		{
			name: "empty profile custom valid params kept",
			profile: convdomain.ModelProfile{
				SystemPrompt: "Be brief.",
				Params:       customParams,
			},
			volume: 1,
			wantProfile: convdomain.ModelProfile{
				SystemPrompt: "Be brief.",
				Params:       customParams,
			},
		},
		{
			name: "empty profile invalid params rejected",
			profile: convdomain.ModelProfile{
				Params: convdomain.GenerationParams{Temperature: 9, TopP: 1, MaxTokens: 10},
			},
			volume:  1,
			wantErr: convdomain.ErrInvalidGenerationParams,
		},
		{
			name:        "zero volume allowed",
			profile:     validProfile(),
			volume:      0,
			wantProfile: validProfile(),
		},
		{
			name: "invalid stored profile rejected",
			profile: func() convdomain.ModelProfile {
				bad := validProfile()
				bad.Params.MaxTokens = 0
				return bad
			}(),
			volume:  1,
			wantErr: convdomain.ErrInvalidGenerationParams,
		},
		{
			name:    "volume out of range rejected",
			profile: validProfile(),
			volume:  1.5,
			wantErr: settingsdomain.ErrInvalidPlaybackVolume,
		},
		{
			name:    "volume nan rejected",
			profile: validProfile(),
			volume:  math.NaN(),
			wantErr: settingsdomain.ErrInvalidPlaybackVolume,
		},
		{
			name:    "tts voice too long rejected",
			profile: validProfile(),
			volume:  1,
			voice:   strings.Repeat("a", 101),
			wantErr: settingsdomain.ErrInvalidTTSVoice,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, err := settingsdomain.RestoreSettings(
				tc.profile, "stt-1", "tts-1", tc.volume, tc.voice, tc.bargeIn, testNow,
			)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Empty(t, s.PullEvents())
				return
			}
			require.NoError(t, err)
			require.Equal(t, engines.ProfileID("stt-1"), s.STTProfile())
			require.Equal(t, engines.ProfileID("tts-1"), s.TTSProfile())
			require.Equal(t, tc.volume, s.PlaybackVolume())
			require.Equal(t, strings.TrimSpace(tc.voice), s.TTSVoice())
			require.Equal(t, tc.bargeIn, s.BargeIn())
			require.True(t, s.UpdatedAt().Equal(testNow))
			require.Empty(t, s.PullEvents())
			require.Equal(t, tc.wantProfile, s.DefaultModel())
		})
	}
}
