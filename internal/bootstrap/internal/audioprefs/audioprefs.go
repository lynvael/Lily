// Package audioprefs adapts settings/app to voice's audio profile and
// preference ports.
package audioprefs

import (
	"context"
	"fmt"
	"log/slog"
	"math"

	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

// Adapter adapts settings/app to voice/ports audio profiles and preferences.
type Adapter struct {
	settings *settingsapp.Service
}

var (
	_ voiceports.ActiveAudioProfiles = (*Adapter)(nil)
	_ voiceports.AudioPreferences    = (*Adapter)(nil)
)

// New creates the audio preferences adapter over settings.
func New(settings *settingsapp.Service) *Adapter {
	return &Adapter{settings: settings}
}

func (a *Adapter) ActiveSTTProfile(ctx context.Context) (engines.ProfileID, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return "", fmt.Errorf("bootstrap: active stt profile: %w", err)
	}
	id := current.STTProfile()
	if id == "" {
		return "", fmt.Errorf("bootstrap: active stt profile: %w", voiceports.ErrNoActiveProfile)
	}
	return id, nil
}

func (a *Adapter) ActiveTTSProfile(ctx context.Context) (engines.ProfileID, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return "", fmt.Errorf("bootstrap: active tts profile: %w", err)
	}
	id := current.TTSProfile()
	if id == "" {
		return "", fmt.Errorf("bootstrap: active tts profile: %w", voiceports.ErrNoActiveProfile)
	}
	return id, nil
}

func (a *Adapter) CapturePreferences(context.Context) (voiceports.CapturePreferences, error) {
	bargeIn, micSensitivityDb, ok := a.settings.CapturePreferencesSnapshot()
	if !ok {
		return voiceports.CapturePreferences{}, fmt.Errorf(
			"bootstrap: capture preferences: %w",
			settingsapp.ErrNotLoaded,
		)
	}
	fragmentMs, sendMs, ok := a.settings.DictationSilenceSnapshot()
	if !ok {
		return voiceports.CapturePreferences{}, fmt.Errorf(
			"bootstrap: capture preferences: %w",
			settingsapp.ErrNotLoaded,
		)
	}
	return voiceports.CapturePreferences{
		BargeIn:           bargeIn,
		MicSensitivityDb:  micSensitivityDb,
		FragmentSilenceMs: fragmentMs,
		SendSilenceMs:     sendMs,
	}, nil
}

func (a *Adapter) MicrophoneEnabled(context.Context) (bool, error) {
	microphoneEnabled, _, ok := a.settings.VoiceCapabilitiesSnapshot()
	if !ok {
		return false, fmt.Errorf("bootstrap: microphone enabled preference: %w", settingsapp.ErrNotLoaded)
	}
	return microphoneEnabled, nil
}

func (a *Adapter) LilyVoiceEnabled(context.Context) (bool, error) {
	_, lilyVoiceEnabled, ok := a.settings.VoiceCapabilitiesSnapshot()
	if !ok {
		return false, fmt.Errorf("bootstrap: lily voice enabled preference: %w", settingsapp.ErrNotLoaded)
	}
	return lilyVoiceEnabled, nil
}

func (a *Adapter) PlaybackVolume(ctx context.Context) (float64, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return 0, fmt.Errorf("bootstrap: playback volume preference: %w", err)
	}
	return current.PlaybackVolume(), nil
}

func (a *Adapter) TTSVoice(ctx context.Context) (string, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return "", fmt.Errorf("bootstrap: tts voice preference: %w", err)
	}
	return current.TTSVoice(), nil
}

func (a *Adapter) TTSPhraseLimitRunes(ctx context.Context) (int, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return 0, fmt.Errorf("bootstrap: tts phrase limit preference: %w", err)
	}
	return current.TTSPhraseLimitRunes(), nil
}

func (a *Adapter) NoiseSuppression(ctx context.Context) (voiceports.NoiseSuppression, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return voiceports.NoiseSuppression{}, fmt.Errorf("bootstrap: noise suppression preference: %w", err)
	}
	return voiceports.NoiseSuppression{
		Enabled: current.NoiseSuppression(),
		Db:      current.NoiseSuppressionDb(),
	}, nil
}

func (a *Adapter) AudioInputDevice(ctx context.Context) (string, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return "", fmt.Errorf("bootstrap: audio input device preference: %w", err)
	}
	return current.AudioInputDevice(), nil
}

func (a *Adapter) AudioOutputDevice(ctx context.Context) (string, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return "", fmt.Errorf("bootstrap: audio output device preference: %w", err)
	}
	return current.AudioOutputDevice(), nil
}

// ReadPlaybackVolume reads the committed playback volume, falling back to 1
// when settings are unavailable.
func ReadPlaybackVolume(
	ctx context.Context,
	settings *settingsapp.Service,
	logger *slog.Logger,
) float64 {
	if settings == nil {
		return 1
	}
	if ctx == nil {
		ctx = context.Background()
	}
	current, err := settings.Get(ctx)
	if err != nil {
		if logger != nil {
			logger.Warn("bootstrap: read playback volume", "error", err)
		}
		return 1
	}
	return clampVolume(current.PlaybackVolume())
}

func clampVolume(volume float64) float64 {
	if math.IsNaN(volume) || math.IsInf(volume, 0) {
		return 1
	}
	return math.Max(0, math.Min(1, volume))
}
