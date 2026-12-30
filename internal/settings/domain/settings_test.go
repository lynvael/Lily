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
	require.Empty(t, s.ArbiterProfile())
	require.Empty(t, s.ArbiterSystemPrompt())
	require.Empty(t, s.ArbiterRetortPrompt())
	require.Equal(t, 1.0, s.PlaybackVolume())
	require.Empty(t, s.TTSVoice())
	require.True(t, s.BargeIn())
	require.True(t, s.NoiseSuppression())
	require.Equal(t, 15, s.NoiseSuppressionDb())
	require.Equal(t, -50, s.MicSensitivityDb())
	require.Equal(t, 120, s.TTSPhraseLimitRunes())
	require.True(t, s.PreserveThinking())
	require.True(t, s.MicrophoneEnabled())
	require.True(t, s.LilyVoiceEnabled())
	require.Empty(t, s.AudioInputDevice())
	require.Empty(t, s.AudioOutputDevice())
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

func TestSettingsSelectArbiterProfile(t *testing.T) {
	t.Run("selection emits event and empty disables", func(t *testing.T) {
		later := testNow.Add(time.Hour)
		s := settingsdomain.NewSettings(testNow)
		require.NoError(t, s.SelectArbiterProfile("arbiter-fast", later))
		require.Equal(t, engines.ProfileID("arbiter-fast"), s.ArbiterProfile())
		require.True(t, s.UpdatedAt().Equal(later))

		events := s.PullEvents()
		require.Len(t, events, 1)
		updated, ok := events[0].(settingsdomain.SettingsUpdated)
		require.True(t, ok)
		require.Equal(t, settingsdomain.FieldArbiterProfile, updated.Field)
		require.True(t, updated.OccurredAt.Equal(later))

		require.NoError(t, s.SelectArbiterProfile("", later))
		require.Empty(t, s.ArbiterProfile())
		require.Len(t, s.PullEvents(), 1)
	})
}

func TestSettingsUpdateArbiterSystemPrompt(t *testing.T) {
	later := testNow.Add(time.Hour)
	tests := []struct {
		name    string
		prompt  string
		want    string
		wantErr error
	}{
		{name: "empty", prompt: "", want: ""},
		{name: "whitespace only becomes empty", prompt: " \n\t ", want: ""},
		{name: "trimmed multiline preserved", prompt: "  Line one.\nLine two.  ", want: "Line one.\nLine two."},
		{name: "exactly 8000 chars", prompt: strings.Repeat("a", 8000), want: strings.Repeat("a", 8000)},
		{name: "8000 multibyte runes", prompt: strings.Repeat("я", 8000), want: strings.Repeat("я", 8000)},
		{
			name:    "8001 chars rejected",
			prompt:  strings.Repeat("a", 8001),
			wantErr: settingsdomain.ErrInvalidArbiterPrompt,
		},
		{
			name:    "8001 multibyte runes rejected",
			prompt:  strings.Repeat("я", 8001),
			wantErr: settingsdomain.ErrInvalidArbiterPrompt,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := settingsdomain.NewSettings(testNow)
			err := s.UpdateArbiterSystemPrompt(tc.prompt, later)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Empty(t, s.ArbiterSystemPrompt())
				require.True(t, s.UpdatedAt().Equal(testNow))
				require.Empty(t, s.PullEvents())
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, s.ArbiterSystemPrompt())
			require.True(t, s.UpdatedAt().Equal(later))

			events := s.PullEvents()
			require.Len(t, events, 1)
			updated, ok := events[0].(settingsdomain.SettingsUpdated)
			require.True(t, ok)
			require.Equal(t, settingsdomain.FieldArbiterSystemPrompt, updated.Field)
			require.True(t, updated.OccurredAt.Equal(later))
		})
	}
}

func TestSettingsUpdateArbiterRetortPrompt(t *testing.T) {
	later := testNow.Add(time.Hour)
	multi := "\u044f"
	tests := []struct {
		name    string
		prompt  string
		want    string
		wantErr error
	}{
		{name: "empty", prompt: "", want: ""},
		{name: "whitespace only becomes empty", prompt: " \n\t ", want: ""},
		{name: "trimmed multiline preserved", prompt: "  Snap back.\nStay in character.  ", want: "Snap back.\nStay in character."},
		{name: "exactly 8000 chars", prompt: strings.Repeat("a", 8000), want: strings.Repeat("a", 8000)},
		{name: "8000 multibyte runes", prompt: strings.Repeat(multi, 8000), want: strings.Repeat(multi, 8000)},
		{
			name:    "8001 chars rejected",
			prompt:  strings.Repeat("a", 8001),
			wantErr: settingsdomain.ErrInvalidArbiterPrompt,
		},
		{
			name:    "8001 multibyte runes rejected",
			prompt:  strings.Repeat(multi, 8001),
			wantErr: settingsdomain.ErrInvalidArbiterPrompt,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := settingsdomain.NewSettings(testNow)
			err := s.UpdateArbiterRetortPrompt(tc.prompt, later)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Empty(t, s.ArbiterRetortPrompt())
				require.True(t, s.UpdatedAt().Equal(testNow))
				require.Empty(t, s.PullEvents())
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, s.ArbiterRetortPrompt())
			require.True(t, s.UpdatedAt().Equal(later))

			events := s.PullEvents()
			require.Len(t, events, 1)
			updated, ok := events[0].(settingsdomain.SettingsUpdated)
			require.True(t, ok)
			require.Equal(t, settingsdomain.FieldArbiterRetortPrompt, updated.Field)
			require.True(t, updated.OccurredAt.Equal(later))
		})
	}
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

func TestSettingsUpdateNoiseSuppression(t *testing.T) {
	tests := []struct {
		name    string
		enabled bool
	}{
		{name: "enable", enabled: true},
		{name: "disable", enabled: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			later := testNow.Add(time.Hour)
			s := settingsdomain.NewSettings(testNow)
			require.NoError(t, s.UpdateNoiseSuppression(tc.enabled, later))
			require.Equal(t, tc.enabled, s.NoiseSuppression())
			require.True(t, s.UpdatedAt().Equal(later))

			events := s.PullEvents()
			require.Len(t, events, 1)
			updated, ok := events[0].(settingsdomain.SettingsUpdated)
			require.True(t, ok)
			require.Equal(t, settingsdomain.FieldNoiseSuppression, updated.Field)
			require.True(t, updated.OccurredAt.Equal(later))
		})
	}
}

func TestSettingsUpdateMicSensitivityDb(t *testing.T) {
	later := testNow.Add(time.Hour)
	tests := []struct {
		name    string
		db      int
		wantErr error
	}{
		{name: "default value", db: -50},
		{name: "minimum", db: -80},
		{name: "maximum zero preserved", db: 0},
		{name: "below minimum rejected", db: -81, wantErr: settingsdomain.ErrInvalidMicSensitivityDb},
		{name: "above maximum rejected", db: 1, wantErr: settingsdomain.ErrInvalidMicSensitivityDb},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := settingsdomain.NewSettings(testNow)
			err := s.UpdateMicSensitivityDb(tc.db, later)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Equal(t, -50, s.MicSensitivityDb())
				require.True(t, s.UpdatedAt().Equal(testNow))
				require.Empty(t, s.PullEvents())
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.db, s.MicSensitivityDb())
			require.True(t, s.UpdatedAt().Equal(later))
			events := s.PullEvents()
			require.Len(t, events, 1)
			updated, ok := events[0].(settingsdomain.SettingsUpdated)
			require.True(t, ok)
			require.Equal(t, settingsdomain.FieldMicSensitivityDb, updated.Field)
			require.True(t, updated.OccurredAt.Equal(later))
		})
	}
}

func TestSettingsUpdateNoiseSuppressionDb(t *testing.T) {
	later := testNow.Add(time.Hour)
	tests := []struct {
		name    string
		db      int
		wantErr error
	}{
		{name: "zero", db: 0},
		{name: "default value", db: 15},
		{name: "maximum", db: 40},
		{name: "below zero rejected", db: -1, wantErr: settingsdomain.ErrInvalidNoiseSuppressionDb},
		{name: "above maximum rejected", db: 41, wantErr: settingsdomain.ErrInvalidNoiseSuppressionDb},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := settingsdomain.NewSettings(testNow)
			err := s.UpdateNoiseSuppressionDb(tc.db, later)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Equal(t, 15, s.NoiseSuppressionDb())
				require.True(t, s.UpdatedAt().Equal(testNow))
				require.Empty(t, s.PullEvents())
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.db, s.NoiseSuppressionDb())
			require.True(t, s.UpdatedAt().Equal(later))

			events := s.PullEvents()
			require.Len(t, events, 1)
			updated, ok := events[0].(settingsdomain.SettingsUpdated)
			require.True(t, ok)
			require.Equal(t, settingsdomain.FieldNoiseSuppressionDb, updated.Field)
			require.True(t, updated.OccurredAt.Equal(later))
		})
	}
}

func TestSettingsUpdateTTSPhraseLimitRunes(t *testing.T) {
	later := testNow.Add(time.Hour)
	tests := []struct {
		name    string
		runes   int
		wantErr error
	}{
		{name: "minimum", runes: 20},
		{name: "default value", runes: 120},
		{name: "maximum", runes: 1000},
		{name: "below minimum rejected", runes: 19, wantErr: settingsdomain.ErrInvalidTTSPhraseLimitRunes},
		{name: "above maximum rejected", runes: 1001, wantErr: settingsdomain.ErrInvalidTTSPhraseLimitRunes},
		{name: "zero rejected", runes: 0, wantErr: settingsdomain.ErrInvalidTTSPhraseLimitRunes},
		{name: "negative rejected", runes: -1, wantErr: settingsdomain.ErrInvalidTTSPhraseLimitRunes},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := settingsdomain.NewSettings(testNow)
			err := s.UpdateTTSPhraseLimitRunes(tc.runes, later)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Equal(t, 120, s.TTSPhraseLimitRunes())
				require.True(t, s.UpdatedAt().Equal(testNow))
				require.Empty(t, s.PullEvents())
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.runes, s.TTSPhraseLimitRunes())
			require.True(t, s.UpdatedAt().Equal(later))

			events := s.PullEvents()
			require.Len(t, events, 1)
			updated, ok := events[0].(settingsdomain.SettingsUpdated)
			require.True(t, ok)
			require.Equal(t, settingsdomain.FieldTTSPhraseLimitRunes, updated.Field)
			require.True(t, updated.OccurredAt.Equal(later))
		})
	}
}

func TestSettingsUpdatePreserveThinking(t *testing.T) {
	tests := []struct {
		name    string
		enabled bool
	}{
		{name: "enable", enabled: true},
		{name: "disable", enabled: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			later := testNow.Add(time.Hour)
			s := settingsdomain.NewSettings(testNow)
			require.NoError(t, s.UpdatePreserveThinking(tc.enabled, later))
			require.Equal(t, tc.enabled, s.PreserveThinking())
			require.True(t, s.UpdatedAt().Equal(later))

			events := s.PullEvents()
			require.Len(t, events, 1)
			updated, ok := events[0].(settingsdomain.SettingsUpdated)
			require.True(t, ok)
			require.Equal(t, settingsdomain.FieldPreserveThinking, updated.Field)
			require.True(t, updated.OccurredAt.Equal(later))
		})
	}
}

func TestSettingsUpdateVoiceCapabilities(t *testing.T) {
	tests := []struct {
		name    string
		field   string
		update  func(s *settingsdomain.Settings, enabled bool, now time.Time) error
		getter  func(s *settingsdomain.Settings) bool
		enabled bool
	}{
		{
			name:  "microphone enable",
			field: settingsdomain.FieldMicrophoneEnabled,
			update: func(s *settingsdomain.Settings, enabled bool, now time.Time) error {
				return s.UpdateMicrophoneEnabled(enabled, now)
			},
			getter:  func(s *settingsdomain.Settings) bool { return s.MicrophoneEnabled() },
			enabled: true,
		},
		{
			name:  "microphone disable",
			field: settingsdomain.FieldMicrophoneEnabled,
			update: func(s *settingsdomain.Settings, enabled bool, now time.Time) error {
				return s.UpdateMicrophoneEnabled(enabled, now)
			},
			getter:  func(s *settingsdomain.Settings) bool { return s.MicrophoneEnabled() },
			enabled: false,
		},
		{
			name:  "lily voice enable",
			field: settingsdomain.FieldLilyVoiceEnabled,
			update: func(s *settingsdomain.Settings, enabled bool, now time.Time) error {
				return s.UpdateLilyVoiceEnabled(enabled, now)
			},
			getter:  func(s *settingsdomain.Settings) bool { return s.LilyVoiceEnabled() },
			enabled: true,
		},
		{
			name:  "lily voice disable",
			field: settingsdomain.FieldLilyVoiceEnabled,
			update: func(s *settingsdomain.Settings, enabled bool, now time.Time) error {
				return s.UpdateLilyVoiceEnabled(enabled, now)
			},
			getter:  func(s *settingsdomain.Settings) bool { return s.LilyVoiceEnabled() },
			enabled: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			later := testNow.Add(time.Hour)
			s := settingsdomain.NewSettings(testNow)
			require.NoError(t, tc.update(&s, tc.enabled, later))
			require.Equal(t, tc.enabled, tc.getter(&s))
			require.True(t, s.UpdatedAt().Equal(later))

			events := s.PullEvents()
			require.Len(t, events, 1)
			updated, ok := events[0].(settingsdomain.SettingsUpdated)
			require.True(t, ok)
			require.Equal(t, tc.field, updated.Field)
			require.True(t, updated.OccurredAt.Equal(later))
		})
	}
}

func TestSettingsSelectAudioDevices(t *testing.T) {
	later := testNow.Add(time.Hour)
	tests := []struct {
		name     string
		selectFn func(s *settingsdomain.Settings, id string) error
		field    string
		getter   func(s *settingsdomain.Settings) string
		id       string
		want     string
		wantErr  error
	}{
		{
			name:     "input device trimmed",
			selectFn: func(s *settingsdomain.Settings, id string) error { return s.SelectAudioInputDevice(id, later) },
			field:    settingsdomain.FieldAudioInputDevice,
			getter:   func(s *settingsdomain.Settings) string { return s.AudioInputDevice() },
			id:       "  0a1b2c  ",
			want:     "0a1b2c",
		},
		{
			name:     "input device empty selects default",
			selectFn: func(s *settingsdomain.Settings, id string) error { return s.SelectAudioInputDevice(id, later) },
			field:    settingsdomain.FieldAudioInputDevice,
			getter:   func(s *settingsdomain.Settings) string { return s.AudioInputDevice() },
			id:       "   ",
			want:     "",
		},
		{
			name:     "input device at limit",
			selectFn: func(s *settingsdomain.Settings, id string) error { return s.SelectAudioInputDevice(id, later) },
			field:    settingsdomain.FieldAudioInputDevice,
			getter:   func(s *settingsdomain.Settings) string { return s.AudioInputDevice() },
			id:       strings.Repeat("a", 256),
			want:     strings.Repeat("a", 256),
		},
		{
			name:     "input device too long rejected",
			selectFn: func(s *settingsdomain.Settings, id string) error { return s.SelectAudioInputDevice(id, later) },
			field:    settingsdomain.FieldAudioInputDevice,
			getter:   func(s *settingsdomain.Settings) string { return s.AudioInputDevice() },
			id:       strings.Repeat("a", 257),
			wantErr:  settingsdomain.ErrInvalidAudioDevice,
		},
		{
			name:     "output device opaque id kept",
			selectFn: func(s *settingsdomain.Settings, id string) error { return s.SelectAudioOutputDevice(id, later) },
			field:    settingsdomain.FieldAudioOutputDevice,
			getter:   func(s *settingsdomain.Settings) string { return s.AudioOutputDevice() },
			id:       "speaker::usb",
			want:     "speaker::usb",
		},
		{
			name:     "output device empty selects default",
			selectFn: func(s *settingsdomain.Settings, id string) error { return s.SelectAudioOutputDevice(id, later) },
			field:    settingsdomain.FieldAudioOutputDevice,
			getter:   func(s *settingsdomain.Settings) string { return s.AudioOutputDevice() },
			id:       "",
			want:     "",
		},
		{
			name:     "output device too long rejected",
			selectFn: func(s *settingsdomain.Settings, id string) error { return s.SelectAudioOutputDevice(id, later) },
			field:    settingsdomain.FieldAudioOutputDevice,
			getter:   func(s *settingsdomain.Settings) string { return s.AudioOutputDevice() },
			id:       strings.Repeat("a", 257),
			wantErr:  settingsdomain.ErrInvalidAudioDevice,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := settingsdomain.NewSettings(testNow)
			err := tc.selectFn(&s, tc.id)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Empty(t, tc.getter(&s))
				require.True(t, s.UpdatedAt().Equal(testNow))
				require.Empty(t, s.PullEvents())
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, tc.getter(&s))
			require.True(t, s.UpdatedAt().Equal(later))

			events := s.PullEvents()
			require.Len(t, events, 1)
			updated, ok := events[0].(settingsdomain.SettingsUpdated)
			require.True(t, ok)
			require.Equal(t, tc.field, updated.Field)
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
	noiseOff := false
	zeroDb := 0
	belowDb := -1
	aboveDb := 41
	minSensitivity := -80
	maxSensitivity := 0
	belowSensitivity := -81
	aboveSensitivity := 1
	minLimit := 20
	maxLimit := 1000
	belowLimit := 19
	zeroLimit := 0
	aboveLimit := 1001
	preserveOff := false
	preserveOn := true
	voiceOff := false
	voiceOn := true
	tests := []struct {
		name             string
		profile          convdomain.ModelProfile
		arbiter          engines.ProfileID
		prompt           string
		retortPrompt     string
		volume           float64
		voice            string
		bargeIn          bool
		noise            *bool
		noiseDb          *int
		sensitivityDb    *int
		phraseLimit      *int
		preserveThinking *bool
		microphone       *bool
		lilyVoice        *bool
		inputDevice      string
		outputDevice     string
		wantArbiter      engines.ProfileID
		wantPrompt       string
		wantRetortPrompt string
		wantErr          error
		wantProfile      convdomain.ModelProfile
	}{
		{
			name:        "barge in enabled restored",
			profile:     validProfile(),
			volume:      0.35,
			voice:       "  alloy  ",
			bargeIn:     true,
			wantProfile: validProfile(),
		},
		{
			name:        "barge in disabled restored",
			profile:     validProfile(),
			volume:      1,
			bargeIn:     false,
			wantProfile: validProfile(),
		},
		{
			name:        "arbiter profile and prompt restored",
			profile:     validProfile(),
			arbiter:     "arbiter-1",
			prompt:      "  You are the arbiter.\nBe strict.  ",
			volume:      1,
			wantArbiter: "arbiter-1",
			wantPrompt:  "You are the arbiter.\nBe strict.",
			wantProfile: validProfile(),
		},
		{
			name:        "arbiter prompt at limit restored",
			profile:     validProfile(),
			prompt:      strings.Repeat("я", 8000),
			volume:      1,
			wantPrompt:  strings.Repeat("я", 8000),
			wantProfile: validProfile(),
		},
		{
			name:             "arbiter retort prompt restored",
			profile:          validProfile(),
			prompt:           "Arbitrate.",
			retortPrompt:     "  Snap back.\nStay in character.  ",
			volume:           1,
			wantPrompt:       "Arbitrate.",
			wantRetortPrompt: "Snap back.\nStay in character.",
			wantProfile:      validProfile(),
		},
		{
			name:         "arbiter retort prompt too long rejected",
			profile:      validProfile(),
			retortPrompt: strings.Repeat("a", 8001),
			volume:       1,
			wantErr:      settingsdomain.ErrInvalidArbiterPrompt,
		},
		{
			name:    "arbiter prompt too long rejected",
			profile: validProfile(),
			prompt:  strings.Repeat("a", 8001),
			volume:  1,
			wantErr: settingsdomain.ErrInvalidArbiterPrompt,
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
		{
			name:        "noise suppression disabled and zero db restored",
			profile:     validProfile(),
			volume:      1,
			noise:       &noiseOff,
			noiseDb:     &zeroDb,
			wantProfile: validProfile(),
		},
		{
			name:    "noise suppression db below range rejected",
			profile: validProfile(),
			volume:  1,
			noiseDb: &belowDb,
			wantErr: settingsdomain.ErrInvalidNoiseSuppressionDb,
		},
		{
			name:    "noise suppression db above range rejected",
			profile: validProfile(),
			volume:  1,
			noiseDb: &aboveDb,
			wantErr: settingsdomain.ErrInvalidNoiseSuppressionDb,
		},
		{
			name:          "sensitivity minimum restored",
			profile:       validProfile(),
			volume:        1,
			sensitivityDb: &minSensitivity,
			wantProfile:   validProfile(),
		},
		{
			name:          "sensitivity maximum zero restored",
			profile:       validProfile(),
			volume:        1,
			sensitivityDb: &maxSensitivity,
			wantProfile:   validProfile(),
		},
		{
			name:          "sensitivity below range rejected",
			profile:       validProfile(),
			volume:        1,
			sensitivityDb: &belowSensitivity,
			wantErr:       settingsdomain.ErrInvalidMicSensitivityDb,
		},
		{
			name:          "sensitivity above range rejected",
			profile:       validProfile(),
			volume:        1,
			sensitivityDb: &aboveSensitivity,
			wantErr:       settingsdomain.ErrInvalidMicSensitivityDb,
		},
		{
			name:        "tts phrase limit minimum restored",
			profile:     validProfile(),
			volume:      1,
			phraseLimit: &minLimit,
			wantProfile: validProfile(),
		},
		{
			name:        "tts phrase limit maximum restored",
			profile:     validProfile(),
			volume:      1,
			phraseLimit: &maxLimit,
			wantProfile: validProfile(),
		},
		{
			name:        "tts phrase limit below range rejected",
			profile:     validProfile(),
			volume:      1,
			phraseLimit: &belowLimit,
			wantErr:     settingsdomain.ErrInvalidTTSPhraseLimitRunes,
		},
		{
			name:        "tts phrase limit above range rejected",
			profile:     validProfile(),
			volume:      1,
			phraseLimit: &aboveLimit,
			wantErr:     settingsdomain.ErrInvalidTTSPhraseLimitRunes,
		},
		{
			name:        "tts phrase limit zero rejected",
			profile:     validProfile(),
			volume:      1,
			phraseLimit: &zeroLimit,
			wantErr:     settingsdomain.ErrInvalidTTSPhraseLimitRunes,
		},
		{
			name:             "preserve thinking disabled restored",
			profile:          validProfile(),
			volume:           1,
			preserveThinking: &preserveOff,
			wantProfile:      validProfile(),
		},
		{
			name:             "preserve thinking enabled restored",
			profile:          validProfile(),
			volume:           1,
			preserveThinking: &preserveOn,
			wantProfile:      validProfile(),
		},
		{
			name:        "voice capabilities disabled restored",
			profile:     validProfile(),
			volume:      1,
			microphone:  &voiceOff,
			lilyVoice:   &voiceOff,
			wantProfile: validProfile(),
		},
		{
			name:        "voice capabilities enabled restored",
			profile:     validProfile(),
			volume:      1,
			microphone:  &voiceOn,
			lilyVoice:   &voiceOn,
			wantProfile: validProfile(),
		},
		{
			name:         "audio devices trimmed restored",
			profile:      validProfile(),
			volume:       1,
			inputDevice:  "  mic-1  ",
			outputDevice: " spk-2 ",
			wantProfile:  validProfile(),
		},
		{
			name:        "audio input device too long rejected",
			profile:     validProfile(),
			volume:      1,
			inputDevice: strings.Repeat("a", 257),
			wantErr:     settingsdomain.ErrInvalidAudioDevice,
		},
		{
			name:         "audio output device too long rejected",
			profile:      validProfile(),
			volume:       1,
			outputDevice: strings.Repeat("a", 257),
			wantErr:      settingsdomain.ErrInvalidAudioDevice,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			noiseSuppression := true
			if tc.noise != nil {
				noiseSuppression = *tc.noise
			}
			noiseSuppressionDb := 15
			if tc.noiseDb != nil {
				noiseSuppressionDb = *tc.noiseDb
			}
			micSensitivityDb := settingsdomain.DefaultMicSensitivityDb
			if tc.sensitivityDb != nil {
				micSensitivityDb = *tc.sensitivityDb
			}
			phraseLimit := 120
			if tc.phraseLimit != nil {
				phraseLimit = *tc.phraseLimit
			}
			preserveThinking := true
			if tc.preserveThinking != nil {
				preserveThinking = *tc.preserveThinking
			}
			microphoneEnabled := true
			if tc.microphone != nil {
				microphoneEnabled = *tc.microphone
			}
			lilyVoiceEnabled := true
			if tc.lilyVoice != nil {
				lilyVoiceEnabled = *tc.lilyVoice
			}
			s, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
				DefaultModel:        tc.profile,
				STTProfile:          "stt-1",
				TTSProfile:          "tts-1",
				ArbiterProfileID:    tc.arbiter,
				ArbiterSystemPrompt: tc.prompt,
				ArbiterRetortPrompt: tc.retortPrompt,
				PlaybackVolume:      tc.volume,
				TTSVoice:            tc.voice,
				BargeIn:             tc.bargeIn,
				MicrophoneEnabled:   microphoneEnabled,
				LilyVoiceEnabled:    lilyVoiceEnabled,
				NoiseSuppression:    noiseSuppression,
				NoiseSuppressionDb:  noiseSuppressionDb,
				MicSensitivityDb:    micSensitivityDb,
				FragmentSilenceMs:   settingsdomain.DefaultFragmentSilenceMs,
				SendSilenceMs:       settingsdomain.DefaultSendSilenceMs,
				TTSPhraseLimitRunes: phraseLimit,
				PreserveThinking:    preserveThinking,
				AudioInputDevice:    tc.inputDevice,
				AudioOutputDevice:   tc.outputDevice,
				UpdatedAt:           testNow,
			})
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Empty(t, s.PullEvents())
				return
			}
			require.NoError(t, err)
			require.Equal(t, engines.ProfileID("stt-1"), s.STTProfile())
			require.Equal(t, engines.ProfileID("tts-1"), s.TTSProfile())
			require.Equal(t, tc.wantArbiter, s.ArbiterProfile())
			require.Equal(t, tc.wantPrompt, s.ArbiterSystemPrompt())
			require.Equal(t, tc.wantRetortPrompt, s.ArbiterRetortPrompt())
			require.Equal(t, tc.volume, s.PlaybackVolume())
			require.Equal(t, strings.TrimSpace(tc.voice), s.TTSVoice())
			require.Equal(t, tc.bargeIn, s.BargeIn())
			require.Equal(t, noiseSuppression, s.NoiseSuppression())
			require.Equal(t, noiseSuppressionDb, s.NoiseSuppressionDb())
			require.Equal(t, phraseLimit, s.TTSPhraseLimitRunes())
			require.Equal(t, preserveThinking, s.PreserveThinking())
			require.Equal(t, microphoneEnabled, s.MicrophoneEnabled())
			require.Equal(t, lilyVoiceEnabled, s.LilyVoiceEnabled())
			require.Equal(t, strings.TrimSpace(tc.inputDevice), s.AudioInputDevice())
			require.Equal(t, strings.TrimSpace(tc.outputDevice), s.AudioOutputDevice())
			require.True(t, s.UpdatedAt().Equal(testNow))
			require.Empty(t, s.PullEvents())
			require.Equal(t, tc.wantProfile, s.DefaultModel())
		})
	}
}
