package ui_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/ui"
)

type fakeSettingsBackend struct {
	settings            settingsdomain.Settings
	patches             []settingsapp.DefaultModelPatch
	stt                 []engines.ProfileID
	tts                 []engines.ProfileID
	arbiter             []engines.ProfileID
	prompts             []string
	retorts             []string
	volumes             []float64
	voices              []string
	bargeIns            []bool
	microphones         []bool
	lilyVoices          []bool
	noiseSuppressions   []bool
	noiseSuppressionDbs []int
	micSensitivities    []int
	fragmentSilences    []int
	sendSilences        []int
	ttsPhraseLimits     []int
	preserveThinkings   []bool
	audioInputs         []string
	audioOutputs        []string
	err                 error
	updateErr           error
}

func (f *fakeSettingsBackend) Get(_ context.Context) (settingsdomain.Settings, error) {
	if f.err != nil {
		return settingsdomain.Settings{}, f.err
	}
	return f.settings, nil
}

func (f *fakeSettingsBackend) UpdateDefaultModelPatch(_ context.Context, patch settingsapp.DefaultModelPatch) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.patches = append(f.patches, patch)
	return nil
}

func (f *fakeSettingsBackend) SelectSTTProfile(_ context.Context, id engines.ProfileID) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.stt = append(f.stt, id)
	return nil
}

func (f *fakeSettingsBackend) SelectTTSProfile(_ context.Context, id engines.ProfileID) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.tts = append(f.tts, id)
	return nil
}

func (f *fakeSettingsBackend) SelectArbiterProfile(_ context.Context, id engines.ProfileID) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.arbiter = append(f.arbiter, id)
	return nil
}

func (f *fakeSettingsBackend) UpdateArbiterSystemPrompt(_ context.Context, prompt string) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.prompts = append(f.prompts, prompt)
	return nil
}

func (f *fakeSettingsBackend) UpdateArbiterRetortPrompt(_ context.Context, prompt string) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.retorts = append(f.retorts, prompt)
	return nil
}

func (f *fakeSettingsBackend) UpdatePlaybackVolume(_ context.Context, volume float64) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.volumes = append(f.volumes, volume)
	return nil
}

func (f *fakeSettingsBackend) UpdateTTSVoice(_ context.Context, voice string) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.voices = append(f.voices, voice)
	return nil
}

func (f *fakeSettingsBackend) UpdateBargeIn(_ context.Context, enabled bool) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.bargeIns = append(f.bargeIns, enabled)
	return nil
}

func (f *fakeSettingsBackend) UpdateMicrophoneEnabled(_ context.Context, enabled bool) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.microphones = append(f.microphones, enabled)
	return nil
}

func (f *fakeSettingsBackend) UpdateLilyVoiceEnabled(_ context.Context, enabled bool) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.lilyVoices = append(f.lilyVoices, enabled)
	return nil
}

func (f *fakeSettingsBackend) UpdateNoiseSuppression(_ context.Context, enabled bool) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.noiseSuppressions = append(f.noiseSuppressions, enabled)
	return nil
}

func (f *fakeSettingsBackend) UpdateNoiseSuppressionDb(_ context.Context, db int) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.noiseSuppressionDbs = append(f.noiseSuppressionDbs, db)
	return nil
}

func (f *fakeSettingsBackend) UpdateMicSensitivityDb(_ context.Context, db int) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.micSensitivities = append(f.micSensitivities, db)
	return nil
}

func (f *fakeSettingsBackend) UpdateFragmentSilenceMs(_ context.Context, ms int) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.fragmentSilences = append(f.fragmentSilences, ms)
	return nil
}

func (f *fakeSettingsBackend) UpdateSendSilenceMs(_ context.Context, ms int) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.sendSilences = append(f.sendSilences, ms)
	return nil
}

func (f *fakeSettingsBackend) UpdateTTSPhraseLimitRunes(_ context.Context, runes int) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.ttsPhraseLimits = append(f.ttsPhraseLimits, runes)
	return nil
}

func (f *fakeSettingsBackend) UpdatePreserveThinking(_ context.Context, enabled bool) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.preserveThinkings = append(f.preserveThinkings, enabled)
	return nil
}

func (f *fakeSettingsBackend) UpdateAudioInputDevice(_ context.Context, id string) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.audioInputs = append(f.audioInputs, id)
	return nil
}

func (f *fakeSettingsBackend) UpdateAudioOutputDevice(_ context.Context, id string) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.audioOutputs = append(f.audioOutputs, id)
	return nil
}

func TestSettingsServiceGetSettings(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	stored, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel: domain.ModelProfile{
			LLMProfile:   engines.ProfileID("openai-main"),
			SystemPrompt: "You are Lily.",
			Params:       domain.DefaultGenerationParams(),
		},
		STTProfile:          "stt-1",
		TTSProfile:          "tts-1",
		ArbiterProfileID:    "decision-1",
		ArbiterSystemPrompt: "Judge the interruption.",
		ArbiterRetortPrompt: "Snap back.",
		PlaybackVolume:      0.6,
		TTSVoice:            "alloy",
		BargeIn:             true,
		MicrophoneEnabled:   false,
		LilyVoiceEnabled:    true,
		NoiseSuppression:    false,
		NoiseSuppressionDb:  25,
		MicSensitivityDb:    -37,
		FragmentSilenceMs:   settingsdomain.DefaultFragmentSilenceMs,
		SendSilenceMs:       settingsdomain.DefaultSendSilenceMs,
		TTSPhraseLimitRunes: 300,
		PreserveThinking:    false,
		AudioInputDevice:    "mic-1",
		AudioOutputDevice:   "spk-2",
		UpdatedAt:           now,
	})
	require.NoError(t, err)

	backend := &fakeSettingsBackend{settings: stored}
	svc := ui.NewSettingsService(
		backend,
		ui.WithArbiterDefaultPrompt("Built-in arbiter prompt."),
		ui.WithArbiterRetortDefaultPrompt("Built-in retort prompt."),
	)

	settings, err := svc.GetSettings()
	require.NoError(t, err)
	require.Equal(t, "openai-main", settings.DefaultModel.LLMProfileID)
	require.Equal(t, "You are Lily.", settings.DefaultModel.SystemPrompt)
	require.Equal(t, "stt-1", settings.STTProfile)
	require.Equal(t, "tts-1", settings.TTSProfile)
	require.Equal(t, "decision-1", settings.ArbiterProfileID)
	require.Equal(t, "Judge the interruption.", settings.ArbiterSystemPrompt)
	require.Equal(t, "Built-in arbiter prompt.", settings.ArbiterDefaultPrompt)
	require.Equal(t, "Snap back.", settings.ArbiterRetortPrompt)
	require.Equal(t, "Built-in retort prompt.", settings.ArbiterRetortDefaultPrompt)
	require.Equal(t, 0.6, settings.PlaybackVolume)
	require.Equal(t, "alloy", settings.TTSVoice)
	require.True(t, settings.BargeIn)
	require.False(t, settings.MicrophoneEnabled)
	require.True(t, settings.LilyVoiceEnabled)
	require.False(t, settings.NoiseSuppression)
	require.Equal(t, 25, settings.NoiseSuppressionDb)
	require.Equal(t, -37, settings.MicSensitivityDb)
	require.Equal(t, 300, settings.TTSPhraseLimitRunes)
	require.False(t, settings.PreserveThinking)
	require.Equal(t, "mic-1", settings.AudioInputDevice)
	require.Equal(t, "spk-2", settings.AudioOutputDevice)

	payload, err := json.Marshal(settings)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"defaultModel":{"llmProfileId":"openai-main","systemPrompt":"You are Lily.","params":{"temperature":0.7,"topP":1,"topK":0,"maxTokens":2048,"presencePenalty":0,"frequencyPenalty":0,"stop":null,"seed":null}},
		"sttProfile":"stt-1",
		"ttsProfile":"tts-1",
		"arbiterProfileId":"decision-1",
		"arbiterSystemPrompt":"Judge the interruption.",
		"arbiterDefaultPrompt":"Built-in arbiter prompt.",
		"arbiterRetortPrompt":"Snap back.",
		"arbiterRetortDefaultPrompt":"Built-in retort prompt.",
		"playbackVolume":0.6,
		"ttsVoice":"alloy",
		"bargeIn":true,
		"microphoneEnabled":false,
		"lilyVoiceEnabled":true,
		"noiseSuppression":false,
		"noiseSuppressionDb":25,
		"micSensitivityDb":-37,
		"fragmentSilenceMs":200,
		"sendSilenceMs":2500,
		"ttsPhraseLimitRunes":300,
		"preserveThinking":false,
		"audioInputDevice":"mic-1",
		"audioOutputDevice":"spk-2"
	}`, string(payload))
	require.NotContains(t, string(payload), "secret")
}

func TestSettingsServiceGetSettingsDefaults(t *testing.T) {
	backend := &fakeSettingsBackend{settings: settingsdomain.NewSettings(time.Now())}
	svc := ui.NewSettingsService(backend)

	settings, err := svc.GetSettings()
	require.NoError(t, err)
	require.Equal(t, 1.0, settings.PlaybackVolume)
	require.Empty(t, settings.TTSVoice)
	require.True(t, settings.BargeIn)
	require.True(t, settings.MicrophoneEnabled)
	require.True(t, settings.LilyVoiceEnabled)
	require.True(t, settings.NoiseSuppression)
	require.Equal(t, 15, settings.NoiseSuppressionDb)
	require.Equal(t, -50, settings.MicSensitivityDb)
	require.Equal(t, 200, settings.FragmentSilenceMs)
	require.Equal(t, 2500, settings.SendSilenceMs)
	require.Equal(t, 120, settings.TTSPhraseLimitRunes)
	require.True(t, settings.PreserveThinking)
	require.Empty(t, settings.AudioInputDevice)
	require.Empty(t, settings.AudioOutputDevice)
	require.Empty(t, settings.ArbiterProfileID)
	require.Empty(t, settings.ArbiterSystemPrompt)
	require.Empty(t, settings.ArbiterDefaultPrompt)
	require.Empty(t, settings.ArbiterRetortPrompt)
	require.Empty(t, settings.ArbiterRetortDefaultPrompt)
	require.Equal(t, 0.7, settings.DefaultModel.Params.Temperature)
	require.Equal(t, 1.0, settings.DefaultModel.Params.TopP)
	require.Equal(t, 2048, settings.DefaultModel.Params.MaxTokens)

	payload, err := json.Marshal(settings)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"defaultModel":{"llmProfileId":"","systemPrompt":"","params":{"temperature":0.7,"topP":1,"topK":0,"maxTokens":2048,"presencePenalty":0,"frequencyPenalty":0,"stop":null,"seed":null}},
		"sttProfile":"",
		"ttsProfile":"",
		"arbiterProfileId":"",
		"arbiterSystemPrompt":"",
		"arbiterDefaultPrompt":"",
		"arbiterRetortPrompt":"",
		"arbiterRetortDefaultPrompt":"",
		"playbackVolume":1,
		"ttsVoice":"",
		"bargeIn":true,
		"microphoneEnabled":true,
		"lilyVoiceEnabled":true,
		"noiseSuppression":true,
		"noiseSuppressionDb":15,
		"micSensitivityDb":-50,
		"fragmentSilenceMs":200,
		"sendSilenceMs":2500,
		"ttsPhraseLimitRunes":120,
		"preserveThinking":true,
		"audioInputDevice":"",
		"audioOutputDevice":""
	}`, string(payload))
}

func TestSettingsServiceGetSettingsError(t *testing.T) {
	boom := errors.New("boom")
	svc := ui.NewSettingsService(&fakeSettingsBackend{err: boom})
	_, err := svc.GetSettings()
	require.ErrorIs(t, err, boom)
	require.Contains(t, err.Error(), "ui: get settings: boom")
}

func TestSettingsServiceUpdateVoiceSettings(t *testing.T) {
	boom := errors.New("save failed")

	tests := []struct {
		name      string
		updateErr error
		call      func(svc *ui.SettingsService) error
		check     func(t *testing.T, backend *fakeSettingsBackend)
		wantErr   string
	}{
		{
			name: "playback volume",
			call: func(svc *ui.SettingsService) error { return svc.UpdatePlaybackVolume(0.35) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []float64{0.35}, backend.volumes)
			},
		},
		{
			name: "tts voice",
			call: func(svc *ui.SettingsService) error { return svc.UpdateTTSVoice("mita") },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []string{"mita"}, backend.voices)
			},
		},
		{
			name: "barge in",
			call: func(svc *ui.SettingsService) error { return svc.UpdateBargeIn(true) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []bool{true}, backend.bargeIns)
			},
		},
		{
			name: "microphone enabled",
			call: func(svc *ui.SettingsService) error { return svc.UpdateMicrophoneEnabled(false) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []bool{false}, backend.microphones)
			},
		},
		{
			name: "lily voice enabled",
			call: func(svc *ui.SettingsService) error { return svc.UpdateLilyVoiceEnabled(false) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []bool{false}, backend.lilyVoices)
			},
		},
		{
			name: "noise suppression",
			call: func(svc *ui.SettingsService) error { return svc.UpdateNoiseSuppression(false) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []bool{false}, backend.noiseSuppressions)
			},
		},
		{
			name: "noise suppression db",
			call: func(svc *ui.SettingsService) error { return svc.UpdateNoiseSuppressionDb(30) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []int{30}, backend.noiseSuppressionDbs)
			},
		},
		{
			name: "mic sensitivity db",
			call: func(svc *ui.SettingsService) error { return svc.UpdateMicSensitivityDb(-30) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []int{-30}, backend.micSensitivities)
			},
		},
		{
			name: "tts phrase limit runes",
			call: func(svc *ui.SettingsService) error { return svc.UpdateTTSPhraseLimitRunes(40) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []int{40}, backend.ttsPhraseLimits)
			},
		},
		{
			name: "preserve thinking",
			call: func(svc *ui.SettingsService) error { return svc.UpdatePreserveThinking(false) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []bool{false}, backend.preserveThinkings)
			},
		},
		{
			name: "audio input device",
			call: func(svc *ui.SettingsService) error { return svc.SelectAudioInputDevice("mic-1") },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []string{"mic-1"}, backend.audioInputs)
			},
		},
		{
			name: "audio output device",
			call: func(svc *ui.SettingsService) error { return svc.SelectAudioOutputDevice("") },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []string{""}, backend.audioOutputs)
			},
		},
		{
			name:      "playback volume error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdatePlaybackVolume(0.5) },
			wantErr:   "ui: update playback volume: save failed",
		},
		{
			name:      "tts voice error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateTTSVoice("mita") },
			wantErr:   "ui: update tts voice: save failed",
		},
		{
			name:      "barge in error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateBargeIn(true) },
			wantErr:   "ui: update barge in: save failed",
		},
		{
			name:      "microphone enabled error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateMicrophoneEnabled(false) },
			wantErr:   "ui: update microphone enabled: save failed",
		},
		{
			name:      "lily voice enabled error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateLilyVoiceEnabled(false) },
			wantErr:   "ui: update lily voice enabled: save failed",
		},
		{
			name:      "noise suppression error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateNoiseSuppression(false) },
			wantErr:   "ui: update noise suppression: save failed",
		},
		{
			name:      "noise suppression db error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateNoiseSuppressionDb(30) },
			wantErr:   "ui: update noise suppression db: save failed",
		},
		{
			name:      "mic sensitivity db error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateMicSensitivityDb(-30) },
			wantErr:   "ui: update microphone sensitivity db: save failed",
		},
		{
			name:      "tts phrase limit runes error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateTTSPhraseLimitRunes(40) },
			wantErr:   "ui: update tts phrase limit runes: save failed",
		},
		{
			name:      "preserve thinking error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdatePreserveThinking(false) },
			wantErr:   "ui: update preserve thinking: save failed",
		},
		{
			name:      "audio input device error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.SelectAudioInputDevice("mic-1") },
			wantErr:   "ui: select audio input device: save failed",
		},
		{
			name:      "audio output device error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.SelectAudioOutputDevice("spk-2") },
			wantErr:   "ui: select audio output device: save failed",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeSettingsBackend{updateErr: tc.updateErr}
			svc := ui.NewSettingsService(backend)

			err := tc.call(svc)
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			tc.check(t, backend)
		})
	}
}

func TestSettingsServiceUpdateDefaultModel(t *testing.T) {
	backend := &fakeSettingsBackend{}
	svc := ui.NewSettingsService(backend)

	err := svc.UpdateDefaultModel(ui.UpdateDefaultModelArgs{
		LLMProfileID: "openai-main",
		SystemPrompt: "prompt",
	})
	require.NoError(t, err)
	require.Len(t, backend.patches, 1)
	require.Equal(t, settingsapp.DefaultModelPatch{
		LLMProfile:   engines.ProfileID("openai-main"),
		SystemPrompt: "prompt",
	}, backend.patches[0])
}

func ptr[T any](v T) *T { return new(v) }

func TestSettingsServiceUpdateDefaultModelMapsParamsToPatch(t *testing.T) {
	tests := []struct {
		name   string
		params ui.UpdateParams
		want   settingsapp.GenerationParamsPatch
	}{
		{
			name:   "empty params map to empty patch",
			params: ui.UpdateParams{},
			want:   settingsapp.GenerationParamsPatch{},
		},
		{
			name:   "temperature only",
			params: ui.UpdateParams{Temperature: new(0.5)},
			want:   settingsapp.GenerationParamsPatch{Temperature: new(0.5)},
		},
		{
			name:   "explicit zero temperature",
			params: ui.UpdateParams{Temperature: ptr[float64](0)},
			want:   settingsapp.GenerationParamsPatch{Temperature: ptr[float64](0)},
		},
		{
			name:   "topP and maxTokens",
			params: ui.UpdateParams{TopP: new(0.8), MaxTokens: new(128)},
			want:   settingsapp.GenerationParamsPatch{TopP: new(0.8), MaxTokens: new(128)},
		},
		{
			name: "all params",
			params: ui.UpdateParams{
				Temperature:      new(0.4),
				TopP:             new(0.9),
				TopK:             new(40),
				MaxTokens:        new(512),
				PresencePenalty:  new(0.5),
				FrequencyPenalty: ptr[float64](-1),
				Stop:             []string{"END"},
				Seed:             new(int64(9)),
			},
			want: settingsapp.GenerationParamsPatch{
				Temperature:      new(0.4),
				TopP:             new(0.9),
				TopK:             new(40),
				MaxTokens:        new(512),
				PresencePenalty:  new(0.5),
				FrequencyPenalty: ptr[float64](-1),
				Stop:             []string{"END"},
				Seed:             new(int64(9)),
			},
		},
		{
			name:   "explicit empty stop is passed through",
			params: ui.UpdateParams{Stop: []string{}},
			want:   settingsapp.GenerationParamsPatch{Stop: []string{}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeSettingsBackend{}
			svc := ui.NewSettingsService(backend)

			err := svc.UpdateDefaultModel(ui.UpdateDefaultModelArgs{
				LLMProfileID: "openai-main",
				Params:       tc.params,
			})
			require.NoError(t, err)
			require.Len(t, backend.patches, 1)
			require.Equal(t, settingsapp.DefaultModelPatch{
				LLMProfile: "openai-main",
				Params:     tc.want,
			}, backend.patches[0])
		})
	}
}

func TestSettingsServiceUpdateDefaultModelError(t *testing.T) {
	backend := &fakeSettingsBackend{updateErr: errors.New("save failed")}
	svc := ui.NewSettingsService(backend)

	err := svc.UpdateDefaultModel(ui.UpdateDefaultModelArgs{LLMProfileID: "openai-main"})
	require.ErrorContains(t, err, "ui: update default model: save failed")
	require.Empty(t, backend.patches)
}

func TestUpdateDefaultModelArgsJSONContract(t *testing.T) {
	args := ui.UpdateDefaultModelArgs{
		LLMProfileID: "openai-main",
		SystemPrompt: "prompt",
		Params:       ui.UpdateParams{Temperature: new(0.5), Stop: []string{"END"}},
	}

	payload, err := json.Marshal(args)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"llmProfileId":"openai-main",
		"systemPrompt":"prompt",
		"params":{
			"temperature":0.5,
			"topP":null,
			"topK":null,
			"maxTokens":null,
			"presencePenalty":null,
			"frequencyPenalty":null,
			"stop":["END"],
			"seed":null
		}
	}`, string(payload))
}

func TestSettingsServiceSelectProfiles(t *testing.T) {
	backend := &fakeSettingsBackend{}
	svc := ui.NewSettingsService(backend)

	require.NoError(t, svc.SelectSTTProfile("stt-1"))
	require.NoError(t, svc.SelectTTSProfile(""))
	require.NoError(t, svc.SelectArbiterProfile("decision-1"))
	require.NoError(t, svc.SelectArbiterProfile(""))
	require.NoError(t, svc.UpdateArbiterSystemPrompt("  Be brief.  "))
	require.NoError(t, svc.UpdateArbiterRetortPrompt("  Snap back.  "))
	require.Equal(t, []engines.ProfileID{"stt-1"}, backend.stt)
	require.Equal(t, []engines.ProfileID{""}, backend.tts)
	require.Equal(t, []engines.ProfileID{"decision-1", ""}, backend.arbiter)
	require.Equal(t, []string{"  Be brief.  "}, backend.prompts)
	require.Equal(t, []string{"  Snap back.  "}, backend.retorts)

	boom := errors.New("boom")
	backend = &fakeSettingsBackend{updateErr: boom}
	svc = ui.NewSettingsService(backend)
	require.ErrorContains(t, svc.SelectSTTProfile("stt-1"), "ui: select stt profile: boom")
	require.ErrorContains(t, svc.SelectTTSProfile("tts-1"), "ui: select tts profile: boom")
	require.ErrorContains(t, svc.SelectArbiterProfile("decision-1"), "ui: select arbiter profile: boom")
	require.ErrorContains(
		t,
		svc.UpdateArbiterSystemPrompt("prompt"),
		"ui: update arbiter system prompt: boom",
	)
	require.ErrorContains(
		t,
		svc.UpdateArbiterRetortPrompt("prompt"),
		"ui: update arbiter retort prompt: boom",
	)
}

func TestSettingsServiceUpdateDictationDelays(t *testing.T) {
	backend := &fakeSettingsBackend{settings: settingsdomain.NewSettings(time.Now())}
	svc := ui.NewSettingsService(backend)
	require.NoError(t, svc.UpdateFragmentSilenceMs(150))
	require.NoError(t, svc.UpdateSendSilenceMs(1500))
	require.Equal(t, []int{150}, backend.fragmentSilences)
	require.Equal(t, []int{1500}, backend.sendSilences)

	backend.updateErr = errors.New("save failed")
	require.ErrorContains(t, svc.UpdateFragmentSilenceMs(160), "ui: update fragment silence ms: save failed")
	require.ErrorContains(t, svc.UpdateSendSilenceMs(1600), "ui: update send silence ms: save failed")
}
