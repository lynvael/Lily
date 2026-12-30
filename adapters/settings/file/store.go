// Package file implements the settings store as a JSON file with atomic writes.
package file

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

// Store persists settings as JSON at a fixed path.
type Store struct {
	path string
}

func New(path string) *Store {
	return &Store{path: path}
}

type paramsDTO struct {
	Temperature      float64  `json:"temperature"`
	TopP             float64  `json:"topP"`
	TopK             int      `json:"topK"`
	MaxTokens        int      `json:"maxTokens"`
	PresencePenalty  float64  `json:"presencePenalty"`
	FrequencyPenalty float64  `json:"frequencyPenalty"`
	Stop             []string `json:"stop,omitempty"`
	Seed             *int64   `json:"seed,omitempty"`
}

type modelProfileDTO struct {
	LLMProfile   string    `json:"llmProfile"`
	SystemPrompt string    `json:"systemPrompt"`
	Params       paramsDTO `json:"params"`
}

type settingsDTO struct {
	DefaultModel        modelProfileDTO   `json:"defaultModel"`
	STTProfile          string            `json:"sttProfile"`
	TTSProfile          string            `json:"ttsProfile"`
	ArbiterProfileID    string            `json:"arbiterProfileId"`
	ArbiterSystemPrompt string            `json:"arbiterSystemPrompt"`
	ArbiterRetortPrompt string            `json:"arbiterRetortPrompt"`
	PlaybackVolume      *float64          `json:"playbackVolume,omitempty"`
	TTSVoice            string            `json:"ttsVoice"`
	BargeIn             *bool             `json:"bargeIn"`
	MicrophoneEnabled   *bool             `json:"microphoneEnabled"`
	LilyVoiceEnabled    *bool             `json:"lilyVoiceEnabled"`
	NoiseSuppression    *bool             `json:"noiseSuppression"`
	NoiseSuppressionDb  *int              `json:"noiseSuppressionDb"`
	MicSensitivityDb    *int              `json:"micSensitivityDb"`
	FragmentSilenceMs   *int              `json:"fragmentSilenceMs"`
	SendSilenceMs       *int              `json:"sendSilenceMs"`
	TTSPhraseLimitRunes *int              `json:"ttsPhraseLimitRunes"`
	PreserveThinking    *bool             `json:"preserveThinking"`
	AudioInputDevice    string            `json:"audioInputDevice"`
	AudioOutputDevice   string            `json:"audioOutputDevice"`
	ToolsEnabled        *bool             `json:"mcpEnabled,omitempty"`
	MCPServerEnabled    map[string]bool   `json:"mcpServerEnabled,omitempty"`
	MCPToolEnabled      map[string]bool   `json:"mcpToolEnabled,omitempty"`
	MCPTrust            map[string]string `json:"mcpTrust,omitempty"`
	Instructions        []instructionDTO  `json:"instructions,omitempty"`
	UpdatedAt           int64             `json:"updatedAt"`
}

type instructionDTO struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Enabled bool   `json:"enabled"`
}

// Load reads settings from disk. A missing file yields default settings;
// the file is not created until the first Save.
func (s *Store) Load(_ context.Context) (settingsdomain.Settings, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return settingsdomain.NewSettings(time.Now()), nil
		}
		return settingsdomain.Settings{}, fmt.Errorf("settings/file: read %s: %w", s.path, err)
	}

	var dto settingsDTO
	if err := json.Unmarshal(data, &dto); err != nil {
		return settingsdomain.Settings{}, fmt.Errorf("settings/file: parse %s: %w", s.path, err)
	}

	updatedAt := time.Now()
	if dto.UpdatedAt > 0 {
		updatedAt = time.UnixMilli(dto.UpdatedAt).UTC()
	}
	profile := convdomain.ModelProfile{
		LLMProfile:   engines.ProfileID(dto.DefaultModel.LLMProfile),
		SystemPrompt: dto.DefaultModel.SystemPrompt,
		Params: convdomain.GenerationParams{
			Temperature:      dto.DefaultModel.Params.Temperature,
			TopP:             dto.DefaultModel.Params.TopP,
			TopK:             dto.DefaultModel.Params.TopK,
			MaxTokens:        dto.DefaultModel.Params.MaxTokens,
			PresencePenalty:  dto.DefaultModel.Params.PresencePenalty,
			FrequencyPenalty: dto.DefaultModel.Params.FrequencyPenalty,
			Stop:             dto.DefaultModel.Params.Stop,
			Seed:             dto.DefaultModel.Params.Seed,
		},
	}
	// Older files lack playbackVolume: default to full volume, not 0.
	playbackVolume := settingsdomain.DefaultPlaybackVolume
	if dto.PlaybackVolume != nil {
		playbackVolume = *dto.PlaybackVolume
	}
	// Older files lack bargeIn: default on while preserving explicit false.
	bargeIn := settingsdomain.DefaultBargeIn
	if dto.BargeIn != nil {
		bargeIn = *dto.BargeIn
	}
	// Older files lack the voice capability switches: both default on while
	// explicit false is preserved.
	microphoneEnabled := settingsdomain.DefaultMicrophoneEnabled
	if dto.MicrophoneEnabled != nil {
		microphoneEnabled = *dto.MicrophoneEnabled
	}
	lilyVoiceEnabled := settingsdomain.DefaultLilyVoiceEnabled
	if dto.LilyVoiceEnabled != nil {
		lilyVoiceEnabled = *dto.LilyVoiceEnabled
	}
	// Older files lack noise suppression fields: keep suppression on at the
	// tuned dB ceiling while preserving explicit false/0.
	noiseSuppression := settingsdomain.DefaultNoiseSuppression
	if dto.NoiseSuppression != nil {
		noiseSuppression = *dto.NoiseSuppression
	}
	noiseSuppressionDb := settingsdomain.DefaultNoiseSuppressionDb
	if dto.NoiseSuppressionDb != nil {
		noiseSuppressionDb = *dto.NoiseSuppressionDb
	}
	// Older files lack the speech-start sensitivity: keep the default threshold
	// while preserving explicit zero.
	micSensitivityDb := settingsdomain.DefaultMicSensitivityDb
	if dto.MicSensitivityDb != nil {
		micSensitivityDb = *dto.MicSensitivityDb
	}
	// Older files lack the dictation delays: keep the defaults while preserving
	// explicit values.
	fragmentSilenceMs := settingsdomain.DefaultFragmentSilenceMs
	if dto.FragmentSilenceMs != nil {
		fragmentSilenceMs = *dto.FragmentSilenceMs
	}
	sendSilenceMs := settingsdomain.DefaultSendSilenceMs
	if dto.SendSilenceMs != nil {
		sendSilenceMs = *dto.SendSilenceMs
	}
	// Older files lack the phrase limit: keep the default soft limit.
	ttsPhraseLimitRunes := settingsdomain.DefaultTTSPhraseLimitRunes
	if dto.TTSPhraseLimitRunes != nil {
		ttsPhraseLimitRunes = *dto.TTSPhraseLimitRunes
	}
	// Older files lack the preserve-thinking toggle: keep reasoning replay on.
	preserveThinking := settingsdomain.DefaultPreserveThinking
	if dto.PreserveThinking != nil {
		preserveThinking = *dto.PreserveThinking
	}
	toolsEnabled := settingsdomain.DefaultToolsEnabled
	if dto.ToolsEnabled != nil {
		toolsEnabled = *dto.ToolsEnabled
	}
	settings, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel:        profile,
		STTProfile:          engines.ProfileID(dto.STTProfile),
		TTSProfile:          engines.ProfileID(dto.TTSProfile),
		ArbiterProfileID:    engines.ProfileID(dto.ArbiterProfileID),
		ArbiterSystemPrompt: dto.ArbiterSystemPrompt,
		ArbiterRetortPrompt: dto.ArbiterRetortPrompt,
		PlaybackVolume:      playbackVolume,
		TTSVoice:            dto.TTSVoice,
		BargeIn:             bargeIn,
		MicrophoneEnabled:   microphoneEnabled,
		LilyVoiceEnabled:    lilyVoiceEnabled,
		NoiseSuppression:    noiseSuppression,
		NoiseSuppressionDb:  noiseSuppressionDb,
		MicSensitivityDb:    micSensitivityDb,
		FragmentSilenceMs:   fragmentSilenceMs,
		SendSilenceMs:       sendSilenceMs,
		TTSPhraseLimitRunes: ttsPhraseLimitRunes,
		PreserveThinking:    preserveThinking,
		AudioInputDevice:    dto.AudioInputDevice,
		AudioOutputDevice:   dto.AudioOutputDevice,
		UpdatedAt:           updatedAt,
	})
	if err != nil {
		return settingsdomain.Settings{}, fmt.Errorf("settings/file: parse %s: %w", s.path, err)
	}
	instructions := make([]settingsdomain.Instruction, 0, len(dto.Instructions))
	for _, instruction := range dto.Instructions {
		instructions = append(instructions, settingsdomain.Instruction{
			ID:      instruction.ID,
			Name:    instruction.Name,
			Content: instruction.Content,
			Enabled: instruction.Enabled,
		})
	}
	settings, err = settingsdomain.RestoreAgentConfig(settings, settingsdomain.AgentConfig{
		ToolsEnabled: toolsEnabled,
		MCPServers:   dto.MCPServerEnabled,
		MCPTools:     dto.MCPToolEnabled,
		MCPTrust:     dto.MCPTrust,
		Instructions: instructions,
	})
	if err != nil {
		return settingsdomain.Settings{}, fmt.Errorf("settings/file: parse %s: %w", s.path, err)
	}
	return settings, nil
}

// Save writes settings atomically: temp file in the same directory, then rename.
func (s *Store) Save(_ context.Context, settings settingsdomain.Settings) error {
	playbackVolume := settings.PlaybackVolume()
	bargeIn := settings.BargeIn()
	noiseSuppression := settings.NoiseSuppression()
	noiseSuppressionDb := settings.NoiseSuppressionDb()
	micSensitivityDb := settings.MicSensitivityDb()
	fragmentSilenceMs := settings.FragmentSilenceMs()
	sendSilenceMs := settings.SendSilenceMs()
	ttsPhraseLimitRunes := settings.TTSPhraseLimitRunes()
	preserveThinking := settings.PreserveThinking()
	microphoneEnabled := settings.MicrophoneEnabled()
	lilyVoiceEnabled := settings.LilyVoiceEnabled()
	toolsEnabled := settings.ToolsEnabled()
	prefs := settings.MCPPreferences()
	instructions := settings.Instructions()
	instructionDTOs := make([]instructionDTO, 0, len(instructions))
	for _, instruction := range instructions {
		instructionDTOs = append(instructionDTOs, instructionDTO{
			ID:      instruction.ID,
			Name:    instruction.Name,
			Content: instruction.Content,
			Enabled: instruction.Enabled,
		})
	}
	dto := settingsDTO{
		DefaultModel: modelProfileDTO{
			LLMProfile:   string(settings.DefaultModel().LLMProfile),
			SystemPrompt: settings.DefaultModel().SystemPrompt,
			Params:       paramsFromDomain(settings.DefaultModel().Params),
		},
		STTProfile:          string(settings.STTProfile()),
		TTSProfile:          string(settings.TTSProfile()),
		ArbiterProfileID:    string(settings.ArbiterProfile()),
		ArbiterSystemPrompt: settings.ArbiterSystemPrompt(),
		ArbiterRetortPrompt: settings.ArbiterRetortPrompt(),
		PlaybackVolume:      &playbackVolume,
		TTSVoice:            settings.TTSVoice(),
		BargeIn:             &bargeIn,
		MicrophoneEnabled:   &microphoneEnabled,
		LilyVoiceEnabled:    &lilyVoiceEnabled,
		NoiseSuppression:    &noiseSuppression,
		NoiseSuppressionDb:  &noiseSuppressionDb,
		MicSensitivityDb:    &micSensitivityDb,
		FragmentSilenceMs:   &fragmentSilenceMs,
		SendSilenceMs:       &sendSilenceMs,
		TTSPhraseLimitRunes: &ttsPhraseLimitRunes,
		PreserveThinking:    &preserveThinking,
		AudioInputDevice:    settings.AudioInputDevice(),
		AudioOutputDevice:   settings.AudioOutputDevice(),
		ToolsEnabled:        &toolsEnabled,
		MCPServerEnabled:    prefs.Servers,
		MCPToolEnabled:      prefs.Tools,
		MCPTrust:            prefs.Trust,
		Instructions:        instructionDTOs,
		UpdatedAt:           settings.UpdatedAt().UnixMilli(),
	}
	data, err := json.MarshalIndent(dto, "", "  ")
	if err != nil {
		return fmt.Errorf("settings/file: marshal: %w", err)
	}
	return writeFileAtomic(s.path, data)
}

func paramsFromDomain(p convdomain.GenerationParams) paramsDTO {
	return paramsDTO{
		Temperature:      p.Temperature,
		TopP:             p.TopP,
		TopK:             p.TopK,
		MaxTokens:        p.MaxTokens,
		PresencePenalty:  p.PresencePenalty,
		FrequencyPenalty: p.FrequencyPenalty,
		Stop:             p.Stop,
		Seed:             p.Seed,
	}
}
