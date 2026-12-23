package domain_test

import (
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
		require.Equal(t, convdomain.ModelProfile{}, s.DefaultModel())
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

func TestRestoreSettings(t *testing.T) {
	t.Run("valid restore without events", func(t *testing.T) {
		s, err := settingsdomain.RestoreSettings(validProfile(), "stt-1", "tts-1", testNow)
		require.NoError(t, err)
		require.Equal(t, engines.ProfileID("openai-main"), s.DefaultModel().LLMProfile)
		require.Equal(t, engines.ProfileID("stt-1"), s.STTProfile())
		require.Equal(t, engines.ProfileID("tts-1"), s.TTSProfile())
		require.Empty(t, s.PullEvents())
	})

	t.Run("empty default model allowed", func(t *testing.T) {
		s, err := settingsdomain.RestoreSettings(convdomain.ModelProfile{}, "", "", testNow)
		require.NoError(t, err)
		require.Empty(t, s.DefaultModel().LLMProfile)
	})

	t.Run("invalid stored profile rejected", func(t *testing.T) {
		bad := validProfile()
		bad.Params.MaxTokens = 0
		_, err := settingsdomain.RestoreSettings(bad, "", "", testNow)
		require.ErrorIs(t, err, convdomain.ErrInvalidGenerationParams)
	})
}
