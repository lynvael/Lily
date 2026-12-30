package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sync/atomic"

	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voice/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

// voiceCloser tears down the voice backend and process-wide audio resources.
type voiceCloser func(ctx context.Context) error

func noopVoiceCloser(context.Context) error { return nil }

// voiceDependencies are the inputs shared by the cgo and no-cgo voice wiring.
type voiceDependencies struct {
	logger        *slog.Logger
	transcribers  voiceports.TranscriberFactory
	synthesizers  voiceports.SynthesizerFactory
	settings      *settingsapp.Service
	conversations voiceports.Dialogue
	interruptions voiceports.Interruption
	emitter       ui.EventEmitter
	spool         voiceports.EventSpool
	usage         voiceports.UsageRecorder
	platform      *voicePlatform
}

// voicePlatform overrides the cgo local adapters and VAD initialization for
// tests; nil fields leave that capability unavailable.
type voicePlatform struct {
	setupVAD func() (voiceports.VoiceActivityDetectorFactory, func() error, error)
	newAudio func() (voiceports.AudioInput, voiceports.AudioOutput, voiceports.AudioDeviceLister)
	newEcho  func() voiceports.EchoCancellerFactory
}

var (
	_ ui.VoiceBackend                = (*voiceapp.Service)(nil)
	_ ui.VoiceBackend                = (*unavailableVoiceBackend)(nil)
	_ replyEventHandler              = (*voiceapp.Service)(nil)
	_ voiceports.ActiveAudioProfiles = (*settingsAudioProfiles)(nil)
	_ voiceports.AudioPreferences    = (*settingsAudioProfiles)(nil)
)

// settingsAudioProfiles adapts settings/app to voice/ports audio profiles and
// preferences.
type settingsAudioProfiles struct {
	settings *settingsapp.Service
}

func (a *settingsAudioProfiles) ActiveSTTProfile(ctx context.Context) (engines.ProfileID, error) {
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

func (a *settingsAudioProfiles) ActiveTTSProfile(ctx context.Context) (engines.ProfileID, error) {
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

func (a *settingsAudioProfiles) BargeInEnabled(ctx context.Context) (bool, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return false, fmt.Errorf("bootstrap: barge-in preference: %w", err)
	}
	return current.BargeIn(), nil
}

func (a *settingsAudioProfiles) MicrophoneEnabled(context.Context) (bool, error) {
	microphoneEnabled, _, ok := a.settings.VoiceCapabilitiesSnapshot()
	if !ok {
		return false, fmt.Errorf("bootstrap: microphone enabled preference: %w", settingsapp.ErrNotLoaded)
	}
	return microphoneEnabled, nil
}

func (a *settingsAudioProfiles) LilyVoiceEnabled(context.Context) (bool, error) {
	_, lilyVoiceEnabled, ok := a.settings.VoiceCapabilitiesSnapshot()
	if !ok {
		return false, fmt.Errorf("bootstrap: lily voice enabled preference: %w", settingsapp.ErrNotLoaded)
	}
	return lilyVoiceEnabled, nil
}

func (a *settingsAudioProfiles) PlaybackVolume(ctx context.Context) (float64, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return 0, fmt.Errorf("bootstrap: playback volume preference: %w", err)
	}
	return current.PlaybackVolume(), nil
}

func (a *settingsAudioProfiles) TTSVoice(ctx context.Context) (string, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return "", fmt.Errorf("bootstrap: tts voice preference: %w", err)
	}
	return current.TTSVoice(), nil
}

func (a *settingsAudioProfiles) TTSPhraseLimitRunes(ctx context.Context) (int, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return 0, fmt.Errorf("bootstrap: tts phrase limit preference: %w", err)
	}
	return current.TTSPhraseLimitRunes(), nil
}

func (a *settingsAudioProfiles) NoiseSuppression(ctx context.Context) (voiceports.NoiseSuppression, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return voiceports.NoiseSuppression{}, fmt.Errorf("bootstrap: noise suppression preference: %w", err)
	}
	return voiceports.NoiseSuppression{
		Enabled: current.NoiseSuppression(),
		Db:      current.NoiseSuppressionDb(),
	}, nil
}

func (a *settingsAudioProfiles) AudioInputDevice(ctx context.Context) (string, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return "", fmt.Errorf("bootstrap: audio input device preference: %w", err)
	}
	return current.AudioInputDevice(), nil
}

func (a *settingsAudioProfiles) AudioOutputDevice(ctx context.Context) (string, error) {
	current, err := a.settings.Get(ctx)
	if err != nil {
		return "", fmt.Errorf("bootstrap: audio output device preference: %w", err)
	}
	return current.AudioOutputDevice(), nil
}

// unavailableVoiceBackend is the no-cgo/unavailable voice stub: the UI hides
// voice controls from Available=false and EnableMic returns an error.
type unavailableVoiceBackend struct {
	volumeBits atomic.Uint64
}

func newUnavailableVoiceBackend(volume float64) *unavailableVoiceBackend {
	backend := &unavailableVoiceBackend{}
	backend.volumeBits.Store(math.Float64bits(clampVolume(volume, 1)))
	return backend
}

func (b *unavailableVoiceBackend) SetMicIntent(_ context.Context, sequence int64, enabled bool) (bool, error) {
	if sequence <= 0 {
		return false, fmt.Errorf("bootstrap: set mic intent: %w", voiceapp.ErrInvalidMicSequence)
	}
	if !enabled {
		return true, nil
	}
	return false, fmt.Errorf("bootstrap: enable mic: %w", voiceapp.ErrUnavailable)
}

func (b *unavailableVoiceBackend) ListAudioDevices(context.Context) (voiceports.AudioDevices, error) {
	return voiceports.AudioDevices{
		Inputs:  []voiceports.AudioDevice{},
		Outputs: []voiceports.AudioDevice{},
	}, nil
}

func (b *unavailableVoiceBackend) StartMicMonitor(context.Context, string) error {
	return fmt.Errorf("bootstrap: start mic monitor: %w", voiceapp.ErrUnavailable)
}

func (b *unavailableVoiceBackend) StopMicMonitor(context.Context) error { return nil }

func (b *unavailableVoiceBackend) StopPlayback(context.Context, string) error { return nil }

func (b *unavailableVoiceBackend) GetVoiceStatus() voiceapp.VoiceStatus {
	return voiceapp.VoiceStatus{
		State:      domain.VoiceIdle,
		Available:  false,
		MicEnabled: false,
		Volume:     math.Float64frombits(b.volumeBits.Load()),
	}
}

func (b *unavailableVoiceBackend) SetVolume(volume float64) {
	if math.IsNaN(volume) || math.IsInf(volume, 0) {
		return
	}
	b.volumeBits.Store(math.Float64bits(math.Max(0, math.Min(1, volume))))
}

func readPlaybackVolume(ctx context.Context, settings *settingsapp.Service, logger *slog.Logger) float64 {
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
	return clampVolume(current.PlaybackVolume(), 1)
}

func clampVolume(volume, fallback float64) float64 {
	if math.IsNaN(volume) || math.IsInf(volume, 0) {
		return fallback
	}
	return math.Max(0, math.Min(1, volume))
}
