// Package domain holds the Settings aggregate: the default model profile
// and the active STT/TTS engine profiles.
package domain

import (
	"fmt"
	"time"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
)

// Field names used in SettingsUpdated events.
const (
	FieldDefaultModel = "defaultModel"
	FieldSTTProfile   = "sttProfile"
	FieldTTSProfile   = "ttsProfile"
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
	defaultModel convdomain.ModelProfile
	sttProfile   engines.ProfileID
	ttsProfile   engines.ProfileID
	updatedAt    time.Time
	events       []Event
}

// NewSettings creates empty settings: no model profile, no audio profiles.
func NewSettings(now time.Time) Settings {
	return Settings{updatedAt: now}
}

// RestoreSettings rebuilds settings from persistence without producing events.
func RestoreSettings(defaultModel convdomain.ModelProfile, stt, tts engines.ProfileID, updatedAt time.Time) (Settings, error) {
	if defaultModel.LLMProfile != "" {
		if err := defaultModel.Validate(); err != nil {
			return Settings{}, err
		}
	}
	return Settings{
		defaultModel: defaultModel,
		sttProfile:   stt,
		ttsProfile:   tts,
		updatedAt:    updatedAt,
	}, nil
}

func (s *Settings) DefaultModel() convdomain.ModelProfile { return s.defaultModel }
func (s *Settings) STTProfile() engines.ProfileID         { return s.sttProfile }
func (s *Settings) TTSProfile() engines.ProfileID         { return s.ttsProfile }
func (s *Settings) UpdatedAt() time.Time                  { return s.updatedAt }

// UpdateDefaultModel validates and replaces the default model profile.
func (s *Settings) UpdateDefaultModel(p convdomain.ModelProfile, now time.Time) error {
	if err := p.Validate(); err != nil {
		return fmt.Errorf("settings: update default model: %w", err)
	}
	s.defaultModel = p
	s.updatedAt = now
	s.events = append(s.events, SettingsUpdated{Field: FieldDefaultModel, OccurredAt: now})
	return nil
}

// SelectSTTProfile selects the active STT profile; an empty ID disables it.
// Profile existence is checked by the application layer against the config.
func (s *Settings) SelectSTTProfile(id engines.ProfileID, now time.Time) error {
	s.sttProfile = id
	s.updatedAt = now
	s.events = append(s.events, SettingsUpdated{Field: FieldSTTProfile, OccurredAt: now})
	return nil
}

// SelectTTSProfile selects the active TTS profile; an empty ID disables it.
func (s *Settings) SelectTTSProfile(id engines.ProfileID, now time.Time) error {
	s.ttsProfile = id
	s.updatedAt = now
	s.events = append(s.events, SettingsUpdated{Field: FieldTTSProfile, OccurredAt: now})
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
