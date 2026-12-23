// Package domain holds the Settings aggregate: the default model profile,
// the active STT/TTS engine profiles and voice preferences.
package domain

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
)

const (
	maxTTSVoiceLength = 100
	defaultVolume     = 1.0
)

// Field names used in SettingsUpdated events.
const (
	FieldDefaultModel   = "defaultModel"
	FieldSTTProfile     = "sttProfile"
	FieldTTSProfile     = "ttsProfile"
	FieldPlaybackVolume = "playbackVolume"
	FieldTTSVoice       = "ttsVoice"
	FieldBargeIn        = "bargeIn"
)

// Event is a settings domain fact.
type Event interface {
	isSettingsEvent()
}

// SettingsUpdated records which settings field changed.
type SettingsUpdated struct {
	Field      string
	OccurredAt time.Time
}

func (SettingsUpdated) isSettingsEvent() {}

// Settings is the application settings aggregate.
type Settings struct {
	defaultModel   convdomain.ModelProfile
	sttProfile     engines.ProfileID
	ttsProfile     engines.ProfileID
	playbackVolume float64
	ttsVoice       string
	bargeIn        bool
	updatedAt      time.Time
	events         []Event
}

// NewSettings creates empty settings: no model profile, no audio profiles,
// default generation params, full playback volume, default voice and
// barge-in disabled.
func NewSettings(now time.Time) Settings {
	return Settings{
		defaultModel:   convdomain.ModelProfile{Params: convdomain.DefaultGenerationParams()},
		playbackVolume: defaultVolume,
		updatedAt:      now,
	}
}

// RestoreSettings rebuilds settings from persistence without producing events.
// An empty LLM profile with zero params (older files) gets default generation
// params; non-zero params and non-empty profiles are validated.
func RestoreSettings(
	defaultModel convdomain.ModelProfile,
	stt, tts engines.ProfileID,
	playbackVolume float64,
	ttsVoice string,
	bargeIn bool,
	updatedAt time.Time,
) (Settings, error) {
	if defaultModel.LLMProfile != "" {
		if err := defaultModel.Validate(); err != nil {
			return Settings{}, err
		}
	} else if isZeroParams(defaultModel.Params) {
		defaultModel.Params = convdomain.DefaultGenerationParams()
	} else if err := defaultModel.Params.Validate(); err != nil {
		return Settings{}, err
	}
	if err := validatePlaybackVolume(playbackVolume); err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	voice, err := normalizeTTSVoice(ttsVoice)
	if err != nil {
		return Settings{}, fmt.Errorf("settings: restore: %w", err)
	}
	return Settings{
		defaultModel:   defaultModel,
		sttProfile:     stt,
		ttsProfile:     tts,
		playbackVolume: playbackVolume,
		ttsVoice:       voice,
		bargeIn:        bargeIn,
		updatedAt:      updatedAt,
	}, nil
}

func (s *Settings) DefaultModel() convdomain.ModelProfile { return s.defaultModel }
func (s *Settings) STTProfile() engines.ProfileID         { return s.sttProfile }
func (s *Settings) TTSProfile() engines.ProfileID         { return s.ttsProfile }
func (s *Settings) PlaybackVolume() float64               { return s.playbackVolume }
func (s *Settings) TTSVoice() string                      { return s.ttsVoice }
func (s *Settings) BargeIn() bool                         { return s.bargeIn }
func (s *Settings) UpdatedAt() time.Time                  { return s.updatedAt }

// UpdateDefaultModel validates and replaces the default model profile.
func (s *Settings) UpdateDefaultModel(p convdomain.ModelProfile, now time.Time) error {
	if err := p.Validate(); err != nil {
		return fmt.Errorf("settings: update default model: %w", err)
	}
	s.defaultModel = p
	s.touch(FieldDefaultModel, now)
	return nil
}

// SelectSTTProfile selects the active STT profile; an empty ID disables it.
// Profile existence is checked by the application layer against the config.
func (s *Settings) SelectSTTProfile(id engines.ProfileID, now time.Time) error {
	s.sttProfile = id
	s.touch(FieldSTTProfile, now)
	return nil
}

// SelectTTSProfile selects the active TTS profile; an empty ID disables it.
func (s *Settings) SelectTTSProfile(id engines.ProfileID, now time.Time) error {
	s.ttsProfile = id
	s.touch(FieldTTSProfile, now)
	return nil
}

// UpdatePlaybackVolume sets the playback volume in [0,1].
func (s *Settings) UpdatePlaybackVolume(volume float64, now time.Time) error {
	if err := validatePlaybackVolume(volume); err != nil {
		return fmt.Errorf("settings: update playback volume: %w", err)
	}
	s.playbackVolume = volume
	s.touch(FieldPlaybackVolume, now)
	return nil
}

// UpdateTTSVoice stores the trimmed free-form voice; empty means engine default.
func (s *Settings) UpdateTTSVoice(voice string, now time.Time) error {
	normalized, err := normalizeTTSVoice(voice)
	if err != nil {
		return fmt.Errorf("settings: update tts voice: %w", err)
	}
	s.ttsVoice = normalized
	s.touch(FieldTTSVoice, now)
	return nil
}

// UpdateBargeIn toggles voice barge-in during speaking.
func (s *Settings) UpdateBargeIn(enabled bool, now time.Time) error {
	s.bargeIn = enabled
	s.touch(FieldBargeIn, now)
	return nil
}

// PullEvents returns accumulated events and clears them.
func (s *Settings) PullEvents() []Event {
	if len(s.events) == 0 {
		return nil
	}
	out := s.events
	s.events = nil
	return out
}

func (s *Settings) touch(field string, now time.Time) {
	s.updatedAt = now
	s.events = append(s.events, SettingsUpdated{Field: field, OccurredAt: now})
}

func isZeroParams(p convdomain.GenerationParams) bool {
	return p.Temperature == 0 &&
		p.TopP == 0 &&
		p.TopK == 0 &&
		p.MaxTokens == 0 &&
		p.PresencePenalty == 0 &&
		p.FrequencyPenalty == 0 &&
		len(p.Stop) == 0 &&
		p.Seed == nil
}

func validatePlaybackVolume(volume float64) error {
	if math.IsNaN(volume) || math.IsInf(volume, 0) || volume < 0 || volume > 1 {
		return fmt.Errorf("%w: %v", ErrInvalidPlaybackVolume, volume)
	}
	return nil
}

func normalizeTTSVoice(voice string) (string, error) {
	trimmed := strings.TrimSpace(voice)
	if utf8.RuneCountInString(trimmed) > maxTTSVoiceLength {
		return "", fmt.Errorf("%w: longer than %d characters", ErrInvalidTTSVoice, maxTTSVoiceLength)
	}
	return trimmed, nil
}
