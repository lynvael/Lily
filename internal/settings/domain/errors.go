package domain

import "errors"

var (
	ErrInvalidPlaybackVolume = errors.New("settings: invalid playback volume")
	ErrInvalidTTSVoice       = errors.New("settings: invalid tts voice")
)
