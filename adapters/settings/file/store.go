// Package file implements the settings store as a JSON file with atomic writes.
package file

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	DefaultModel   modelProfileDTO `json:"defaultModel"`
	STTProfile     string          `json:"sttProfile"`
	TTSProfile     string          `json:"ttsProfile"`
	PlaybackVolume *float64        `json:"playbackVolume,omitempty"`
	TTSVoice       string          `json:"ttsVoice"`
	BargeIn        bool            `json:"bargeIn"`
	UpdatedAt      int64           `json:"updatedAt"`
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
	playbackVolume := 1.0
	if dto.PlaybackVolume != nil {
		playbackVolume = *dto.PlaybackVolume
	}
	settings, err := settingsdomain.RestoreSettings(
		profile,
		engines.ProfileID(dto.STTProfile),
		engines.ProfileID(dto.TTSProfile),
		playbackVolume,
		dto.TTSVoice,
		dto.BargeIn,
		updatedAt,
	)
	if err != nil {
		return settingsdomain.Settings{}, fmt.Errorf("settings/file: parse %s: %w", s.path, err)
	}
	return settings, nil
}

// Save writes settings atomically: temp file in the same directory, then rename.
func (s *Store) Save(_ context.Context, settings settingsdomain.Settings) error {
	playbackVolume := settings.PlaybackVolume()
	dto := settingsDTO{
		DefaultModel: modelProfileDTO{
			LLMProfile:   string(settings.DefaultModel().LLMProfile),
			SystemPrompt: settings.DefaultModel().SystemPrompt,
			Params:       paramsFromDomain(settings.DefaultModel().Params),
		},
		STTProfile:     string(settings.STTProfile()),
		TTSProfile:     string(settings.TTSProfile()),
		PlaybackVolume: &playbackVolume,
		TTSVoice:       settings.TTSVoice(),
		BargeIn:        settings.BargeIn(),
		UpdatedAt:      settings.UpdatedAt().UnixMilli(),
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

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("settings/file: create dir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return fmt.Errorf("settings/file: create temp: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()

	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("settings/file: write temp: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("settings/file: sync temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("settings/file: close temp: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("settings/file: rename to %s: %w", path, err)
	}
	return nil
}
