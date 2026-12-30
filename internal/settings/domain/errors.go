package domain

import "errors"

var (
	ErrInvalidPlaybackVolume      = errors.New("settings: invalid playback volume")
	ErrInvalidTTSVoice            = errors.New("settings: invalid tts voice")
	ErrInvalidNoiseSuppressionDb  = errors.New("settings: invalid noise suppression db")
	ErrInvalidMicSensitivityDb    = errors.New("settings: invalid microphone sensitivity db")
	ErrInvalidFragmentSilenceMs   = errors.New("settings: invalid fragment silence ms")
	ErrInvalidSendSilenceMs       = errors.New("settings: invalid send silence ms")
	ErrInvalidTTSPhraseLimitRunes = errors.New("settings: invalid tts phrase limit runes")
	ErrInvalidAudioDevice         = errors.New("settings: invalid audio device")
	ErrInvalidArbiterPrompt       = errors.New("settings: invalid arbiter prompt")
	ErrInvalidProfile             = errors.New("settings: invalid profile")
	ErrInvalidSecretRef           = errors.New("settings: invalid secret ref")
	ErrDuplicateProfile           = errors.New("settings: duplicate profile")
	ErrProfileNotFound            = errors.New("settings: profile not found")
	ErrInvalidInstruction         = errors.New("settings: invalid instruction")
	ErrInstructionNotFound        = errors.New("settings: instruction not found")
	ErrInvalidInstructionOrder    = errors.New("settings: invalid instruction order")
	ErrInvalidMCPPreference       = errors.New("settings: invalid mcp preference")
)
