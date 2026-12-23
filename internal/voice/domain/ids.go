package domain

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const voiceSessionIDPrefix = "vs_"

// VoiceSessionID identifies a voice session: "vs_" prefix + UUIDv7.
type VoiceSessionID string

func NewVoiceSessionID() (VoiceSessionID, error) {
	u, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("domain: new voice session id: %w", err)
	}
	return VoiceSessionID(voiceSessionIDPrefix + u.String()), nil
}

func ParseVoiceSessionID(s string) (VoiceSessionID, error) {
	id := VoiceSessionID(s)
	if err := id.Validate(); err != nil {
		return "", err
	}
	return id, nil
}

func (id VoiceSessionID) Validate() error {
	value := string(id)
	if !strings.HasPrefix(value, voiceSessionIDPrefix) {
		return fmt.Errorf("domain: invalid id %q: missing prefix %q", value, voiceSessionIDPrefix)
	}
	if _, err := uuid.Parse(value[len(voiceSessionIDPrefix):]); err != nil {
		return fmt.Errorf("domain: invalid id %q: %w", value, err)
	}
	return nil
}
