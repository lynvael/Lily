package file_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	fileadapter "github.com/lynvael/Lily/adapters/settings/file"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

func testStore(t *testing.T) (*fileadapter.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	return fileadapter.New(path), path
}

func sampleSettings(t *testing.T, now time.Time) settingsdomain.Settings {
	t.Helper()
	seed := int64(42)
	settings, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel: convdomain.ModelProfile{
			LLMProfile:   engines.ProfileID("openai-main"),
			SystemPrompt: "You are Lily.",
			Params: convdomain.GenerationParams{
				Temperature: 0.7,
				TopP:        1,
				MaxTokens:   2048,
				Stop:        []string{"END"},
				Seed:        &seed,
			},
		},
		STTProfile:          "stt-1",
		TTSProfile:          "tts-1",
		ArbiterProfileID:    "arbiter-1",
		ArbiterSystemPrompt: "  You are the arbiter.\nBe brief.  ",
		ArbiterRetortPrompt: "  Retort briefly.\nStay in character.  ",
		PlaybackVolume:      0.6,
		TTSVoice:            "  alloy  ",
		BargeIn:             true,
		MicrophoneEnabled:   true,
		LilyVoiceEnabled:    true,
		NoiseSuppression:    true,
		NoiseSuppressionDb:  25,
		MicSensitivityDb:    -42,
		FragmentSilenceMs:   settingsdomain.DefaultFragmentSilenceMs,
		SendSilenceMs:       settingsdomain.DefaultSendSilenceMs,
		TTSPhraseLimitRunes: 300,
		PreserveThinking:    false,
		AudioInputDevice:    "  mic-1  ",
		AudioOutputDevice:   "spk-2",
		UpdatedAt:           now,
	})
	require.NoError(t, err)
	return settings
}

func TestStoreLoadMissingFile(t *testing.T) {
	store, path := testStore(t)
	settings, err := store.Load(context.Background())
	require.NoError(t, err)
	require.Empty(t, settings.DefaultModel().LLMProfile)
	require.Equal(t, convdomain.DefaultGenerationParams(), settings.DefaultModel().Params)
	require.NoError(t, settings.DefaultModel().Params.Validate())
	require.Equal(t, 1.0, settings.PlaybackVolume())
	require.Empty(t, settings.TTSVoice())
	require.True(t, settings.BargeIn())
	require.True(t, settings.NoiseSuppression())
	require.Equal(t, 15, settings.NoiseSuppressionDb())
	require.Equal(t, -50, settings.MicSensitivityDb())
	require.Equal(t, 120, settings.TTSPhraseLimitRunes())
	require.True(t, settings.PreserveThinking())
	require.True(t, settings.MicrophoneEnabled())
	require.True(t, settings.LilyVoiceEnabled())

	_, err = os.Stat(path)
	require.True(t, os.IsNotExist(err))
}

func TestStoreSaveLoadRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	store, path := testStore(t)

	require.NoError(t, store.Save(context.Background(), sampleSettings(t, now)))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.Equal(t, engines.ProfileID("openai-main"), loaded.DefaultModel().LLMProfile)
	require.Equal(t, "You are Lily.", loaded.DefaultModel().SystemPrompt)
	require.Equal(t, 0.7, loaded.DefaultModel().Params.Temperature)
	require.Equal(t, 2048, loaded.DefaultModel().Params.MaxTokens)
	require.Equal(t, []string{"END"}, loaded.DefaultModel().Params.Stop)
	require.NotNil(t, loaded.DefaultModel().Params.Seed)
	require.Equal(t, int64(42), *loaded.DefaultModel().Params.Seed)
	require.Equal(t, engines.ProfileID("stt-1"), loaded.STTProfile())
	require.Equal(t, engines.ProfileID("tts-1"), loaded.TTSProfile())
	require.Equal(t, engines.ProfileID("arbiter-1"), loaded.ArbiterProfile())
	require.Equal(t, "You are the arbiter.\nBe brief.", loaded.ArbiterSystemPrompt())
	require.Equal(t, "Retort briefly.\nStay in character.", loaded.ArbiterRetortPrompt())
	require.Equal(t, 0.6, loaded.PlaybackVolume())
	require.Equal(t, "alloy", loaded.TTSVoice())
	require.True(t, loaded.BargeIn())
	require.True(t, loaded.NoiseSuppression())
	require.Equal(t, 25, loaded.NoiseSuppressionDb())
	require.Equal(t, -42, loaded.MicSensitivityDb())
	require.Equal(t, 300, loaded.TTSPhraseLimitRunes())
	require.False(t, loaded.PreserveThinking())
	require.True(t, loaded.MicrophoneEnabled())
	require.True(t, loaded.LilyVoiceEnabled())
	require.Equal(t, "mic-1", loaded.AudioInputDevice())
	require.Equal(t, "spk-2", loaded.AudioOutputDevice())
	require.True(t, loaded.UpdatedAt().Equal(now))

	// No temp files left behind.
	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

func TestStoreSaveWritesVoiceFields(t *testing.T) {
	store, path := testStore(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	settings, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel:        convdomain.ModelProfile{},
		STTProfile:          "",
		TTSProfile:          "",
		ArbiterProfileID:    "",
		ArbiterSystemPrompt: "",
		ArbiterRetortPrompt: "",
		PlaybackVolume:      0.25,
		TTSVoice:            "some-voice",
		BargeIn:             true,
		MicrophoneEnabled:   true,
		LilyVoiceEnabled:    false,
		NoiseSuppression:    false,
		NoiseSuppressionDb:  0,
		MicSensitivityDb:    0,
		FragmentSilenceMs:   settingsdomain.DefaultFragmentSilenceMs,
		SendSilenceMs:       settingsdomain.DefaultSendSilenceMs,
		TTSPhraseLimitRunes: 40,
		PreserveThinking:    false,
		AudioInputDevice:    "",
		AudioOutputDevice:   "",
		UpdatedAt:           now,
	})
	require.NoError(t, err)
	require.NoError(t, store.Save(context.Background(), settings))

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &raw))
	for _, key := range []string{
		"playbackVolume",
		"ttsVoice",
		"bargeIn",
		"noiseSuppression",
		"noiseSuppressionDb",
		"micSensitivityDb",
		"ttsPhraseLimitRunes",
		"preserveThinking",
		"microphoneEnabled",
		"lilyVoiceEnabled",
		"arbiterProfileId",
		"arbiterSystemPrompt",
		"arbiterRetortPrompt",
		"audioInputDevice",
		"audioOutputDevice",
	} {
		_, ok := raw[key]
		require.True(t, ok, "missing json field %q", key)
	}
	require.Equal(t, "true", string(raw["bargeIn"]))
	require.Equal(t, "false", string(raw["noiseSuppression"]))
	require.Equal(t, "0", string(raw["noiseSuppressionDb"]))
	require.Equal(t, "0", string(raw["micSensitivityDb"]))
	require.Equal(t, "40", string(raw["ttsPhraseLimitRunes"]))
	require.Equal(t, "false", string(raw["preserveThinking"]))
	require.Equal(t, "true", string(raw["microphoneEnabled"]))
	require.Equal(t, "false", string(raw["lilyVoiceEnabled"]))
}

func TestStoreVoiceCapabilitiesExplicitFalseRoundTrip(t *testing.T) {
	store, path := testStore(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	settings, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel:        convdomain.ModelProfile{},
		PlaybackVolume:      1,
		BargeIn:             false,
		MicrophoneEnabled:   false,
		LilyVoiceEnabled:    false,
		NoiseSuppression:    true,
		NoiseSuppressionDb:  15,
		MicSensitivityDb:    -50,
		FragmentSilenceMs:   settingsdomain.DefaultFragmentSilenceMs,
		SendSilenceMs:       settingsdomain.DefaultSendSilenceMs,
		TTSPhraseLimitRunes: 120,
		PreserveThinking:    true,
		UpdatedAt:           now,
	})
	require.NoError(t, err)
	require.NoError(t, store.Save(context.Background(), settings))

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &raw))
	require.Equal(t, "false", string(raw["microphoneEnabled"]))
	require.Equal(t, "false", string(raw["lilyVoiceEnabled"]))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.False(t, loaded.MicrophoneEnabled())
	require.False(t, loaded.LilyVoiceEnabled())
}

func TestStoreLoadLegacyFileDefaults(t *testing.T) {
	store, path := testStore(t)
	legacy := map[string]any{
		"defaultModel": map[string]any{
			"llmProfile": "openai-main",
			"params": map[string]any{
				"temperature": 0.7,
				"topP":        1,
				"maxTokens":   2048,
			},
		},
		"sttProfile": "stt-1",
		"ttsProfile": "tts-1",
		"updatedAt":  time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC).UnixMilli(),
	}
	data, err := json.Marshal(legacy)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.Equal(t, engines.ProfileID("openai-main"), loaded.DefaultModel().LLMProfile)
	require.Equal(t, engines.ProfileID("stt-1"), loaded.STTProfile())
	require.Equal(t, engines.ProfileID("tts-1"), loaded.TTSProfile())
	require.Empty(t, loaded.ArbiterProfile())
	require.Empty(t, loaded.ArbiterSystemPrompt())
	require.Empty(t, loaded.ArbiterRetortPrompt())
	require.Equal(t, 1.0, loaded.PlaybackVolume())
	require.Empty(t, loaded.TTSVoice())
	require.True(t, loaded.BargeIn())
	require.True(t, loaded.NoiseSuppression())
	require.Equal(t, 15, loaded.NoiseSuppressionDb())
	require.Equal(t, -50, loaded.MicSensitivityDb())
	require.Equal(t, 120, loaded.TTSPhraseLimitRunes())
	require.True(t, loaded.PreserveThinking())
	require.True(t, loaded.MicrophoneEnabled())
	require.True(t, loaded.LilyVoiceEnabled())
	require.Empty(t, loaded.AudioInputDevice())
	require.Empty(t, loaded.AudioOutputDevice())
}

func TestStoreLoadLegacyFileBargeInDefaultsOn(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "missing barge in defaults on", raw: `{}`, want: true},
		{name: "explicit true", raw: `{"bargeIn":true}`, want: true},
		{name: "explicit false", raw: `{"bargeIn":false}`, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store, path := testStore(t)
			require.NoError(t, os.WriteFile(path, []byte(tc.raw), 0o600))

			loaded, err := store.Load(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.want, loaded.BargeIn())
		})
	}
}

func TestStoreLoadExplicitVoiceCapabilitiesKept(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "microphone explicit false", raw: `{"microphoneEnabled":false}`, want: false},
		{name: "microphone explicit true", raw: `{"microphoneEnabled":true}`, want: true},
		{name: "lily voice explicit false", raw: `{"lilyVoiceEnabled":false}`, want: false},
		{name: "lily voice explicit true", raw: `{"lilyVoiceEnabled":true}`, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store, path := testStore(t)
			require.NoError(t, os.WriteFile(path, []byte(tc.raw), 0o600))

			loaded, err := store.Load(context.Background())
			require.NoError(t, err)
			if strings.Contains(tc.raw, "microphoneEnabled") {
				require.Equal(t, tc.want, loaded.MicrophoneEnabled())
				return
			}
			require.Equal(t, tc.want, loaded.LilyVoiceEnabled())
		})
	}
}

func TestStoreLoadExplicitTTSPhraseLimitKept(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want int
	}{
		{name: "minimum", raw: `{"ttsPhraseLimitRunes":20}`, want: 20},
		{name: "maximum", raw: `{"ttsPhraseLimitRunes":1000}`, want: 1000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store, path := testStore(t)
			require.NoError(t, os.WriteFile(path, []byte(tc.raw), 0o600))

			loaded, err := store.Load(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.want, loaded.TTSPhraseLimitRunes())
		})
	}
}

func TestStoreLoadLegacyFileZeroVolumeKept(t *testing.T) {
	store, path := testStore(t)
	data := []byte(`{"defaultModel":{"llmProfile":"","params":{}},"playbackVolume":0}`)
	require.NoError(t, os.WriteFile(path, data, 0o600))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.Empty(t, loaded.DefaultModel().LLMProfile)
	require.Equal(t, convdomain.DefaultGenerationParams(), loaded.DefaultModel().Params)
	require.NoError(t, loaded.DefaultModel().Params.Validate())
	require.Equal(t, 0.0, loaded.PlaybackVolume())
}

func TestStoreLoadExplicitNoiseSuppressionFalseZeroKept(t *testing.T) {
	store, path := testStore(t)
	data := []byte(`{"noiseSuppression":false,"noiseSuppressionDb":0,"micSensitivityDb":0}`)
	require.NoError(t, os.WriteFile(path, data, 0o600))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.False(t, loaded.NoiseSuppression())
	require.Equal(t, 0, loaded.NoiseSuppressionDb())
	require.Equal(t, 0, loaded.MicSensitivityDb())
}

func TestStoreLoadLegacyMicSensitivityDefaults(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want int
	}{
		{name: "missing field defaults to -50", raw: `{}`, want: -50},
		{name: "minimum kept", raw: `{"micSensitivityDb":-80}`, want: -80},
		{name: "explicit zero kept", raw: `{"micSensitivityDb":0}`, want: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store, path := testStore(t)
			require.NoError(t, os.WriteFile(path, []byte(tc.raw), 0o600))

			loaded, err := store.Load(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.want, loaded.MicSensitivityDb())
		})
	}
}

func TestStoreLoadExplicitPreserveThinkingKept(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "enabled", raw: `{"preserveThinking":true}`, want: true},
		{name: "explicit false", raw: `{"preserveThinking":false}`, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store, path := testStore(t)
			require.NoError(t, os.WriteFile(path, []byte(tc.raw), 0o600))

			loaded, err := store.Load(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.want, loaded.PreserveThinking())
		})
	}
}

func TestStoreLoadLegacyFileZeroParamsMaterializesDefaults(t *testing.T) {
	store, path := testStore(t)
	legacy := map[string]any{
		"defaultModel": map[string]any{
			"llmProfile": "",
			"params": map[string]any{
				"temperature": 0,
				"topP":        0,
				"maxTokens":   0,
			},
		},
		"playbackVolume": 0.5,
	}
	data, err := json.Marshal(legacy)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.Empty(t, loaded.DefaultModel().LLMProfile)
	require.Equal(t, convdomain.DefaultGenerationParams(), loaded.DefaultModel().Params)
	require.NoError(t, loaded.DefaultModel().Params.Validate())
	require.Equal(t, 0.5, loaded.PlaybackVolume())
}

func TestStoreSaveOverwrites(t *testing.T) {
	store, _ := testStore(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	require.NoError(t, store.Save(context.Background(), sampleSettings(t, now)))

	updated, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel: convdomain.ModelProfile{
			LLMProfile: engines.ProfileID("local"),
			Params:     convdomain.DefaultGenerationParams(),
		},
		PlaybackVolume:      0.2,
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
		UpdatedAt:           now.Add(time.Hour),
	})
	require.NoError(t, err)
	require.NoError(t, store.Save(context.Background(), updated))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.Equal(t, engines.ProfileID("local"), loaded.DefaultModel().LLMProfile)
	require.Empty(t, loaded.STTProfile())
	require.Empty(t, loaded.ArbiterProfile())
	require.Empty(t, loaded.ArbiterSystemPrompt())
	require.Empty(t, loaded.ArbiterRetortPrompt())
	require.Equal(t, 0.2, loaded.PlaybackVolume())
	require.Empty(t, loaded.TTSVoice())
	require.False(t, loaded.BargeIn())
	require.True(t, loaded.NoiseSuppression())
	require.Equal(t, 15, loaded.NoiseSuppressionDb())
	require.Equal(t, 120, loaded.TTSPhraseLimitRunes())
	require.True(t, loaded.PreserveThinking())
	require.True(t, loaded.MicrophoneEnabled())
	require.True(t, loaded.LilyVoiceEnabled())
}

func TestStoreLoadInvalidJSON(t *testing.T) {
	store, path := testStore(t)
	require.NoError(t, os.WriteFile(path, []byte("{not json"), 0o600))

	_, err := store.Load(context.Background())
	require.Error(t, err)
}

func TestStoreLoadInvalidSettings(t *testing.T) {
	store, path := testStore(t)
	bad := map[string]any{
		"defaultModel": map[string]any{
			"llmProfile": "openai-main",
			"params": map[string]any{
				"temperature": 9,
				"topP":        1,
				"maxTokens":   1,
			},
		},
	}
	data, err := json.Marshal(bad)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))

	_, err = store.Load(context.Background())
	require.ErrorIs(t, err, convdomain.ErrInvalidGenerationParams)
}

func TestStoreLoadInvalidVoiceFields(t *testing.T) {
	tests := []struct {
		name    string
		payload map[string]any
		wantErr error
	}{
		{
			name:    "volume out of range",
			payload: map[string]any{"playbackVolume": 1.5},
			wantErr: settingsdomain.ErrInvalidPlaybackVolume,
		},
		{
			name:    "tts voice too long",
			payload: map[string]any{"ttsVoice": strings.Repeat("a", 101)},
			wantErr: settingsdomain.ErrInvalidTTSVoice,
		},
		{
			name:    "arbiter prompt too long",
			payload: map[string]any{"arbiterSystemPrompt": strings.Repeat("a", 8001)},
			wantErr: settingsdomain.ErrInvalidArbiterPrompt,
		},
		{
			name:    "arbiter retort prompt too long",
			payload: map[string]any{"arbiterRetortPrompt": strings.Repeat("a", 8001)},
			wantErr: settingsdomain.ErrInvalidArbiterPrompt,
		},
		{
			name:    "noise suppression db below range",
			payload: map[string]any{"noiseSuppressionDb": -1},
			wantErr: settingsdomain.ErrInvalidNoiseSuppressionDb,
		},
		{
			name:    "noise suppression db above range",
			payload: map[string]any{"noiseSuppressionDb": 41},
			wantErr: settingsdomain.ErrInvalidNoiseSuppressionDb,
		},
		{
			name:    "mic sensitivity db below range",
			payload: map[string]any{"micSensitivityDb": -81},
			wantErr: settingsdomain.ErrInvalidMicSensitivityDb,
		},
		{
			name:    "mic sensitivity db above range",
			payload: map[string]any{"micSensitivityDb": 1},
			wantErr: settingsdomain.ErrInvalidMicSensitivityDb,
		},
		{
			name:    "tts phrase limit below range",
			payload: map[string]any{"ttsPhraseLimitRunes": 19},
			wantErr: settingsdomain.ErrInvalidTTSPhraseLimitRunes,
		},
		{
			name:    "tts phrase limit above range",
			payload: map[string]any{"ttsPhraseLimitRunes": 1001},
			wantErr: settingsdomain.ErrInvalidTTSPhraseLimitRunes,
		},
		{
			name:    "tts phrase limit zero",
			payload: map[string]any{"ttsPhraseLimitRunes": 0},
			wantErr: settingsdomain.ErrInvalidTTSPhraseLimitRunes,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store, path := testStore(t)
			data, err := json.Marshal(tc.payload)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(path, data, 0o600))

			_, err = store.Load(context.Background())
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}

func TestStoreSaveCreatesDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "settings.json")
	store := fileadapter.New(path)

	require.NoError(t, store.Save(context.Background(), sampleSettings(t, time.Now())))
	require.FileExists(t, path)
}
