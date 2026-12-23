package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sync/atomic"

	"github.com/lynvael/Lily/adapters/stt/openai"
	ttsomnivoice "github.com/lynvael/Lily/adapters/tts/omnivoice"
	ttsopenai "github.com/lynvael/Lily/adapters/tts/openai"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/config"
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
	cfg           *config.Config
	logger        *slog.Logger
	buildDeps     engines.BuildDeps
	chatModels    convports.ChatModelFactory
	settings      *settingsapp.Service
	conversations voiceports.Dialogue
	emitter       ui.EventEmitter
	spool         voiceports.EventSpool
}

var (
	_ ui.VoiceBackend                = (*voiceapp.Service)(nil)
	_ ui.VoiceBackend                = (*unavailableVoiceBackend)(nil)
	_ voiceports.ActiveAudioProfiles = (*settingsAudioProfiles)(nil)
	_ voiceports.AudioPreferences    = (*settingsAudioProfiles)(nil)
)

func newSTTRegistry() (*engines.Registry[voiceports.Transcriber], error) {
	registry := engines.NewRegistry[voiceports.Transcriber](engines.EngineSTT)
	if err := registry.Register(openai.STTDescriptor(), openai.NewTranscriber); err != nil {
		return nil, fmt.Errorf("bootstrap: register openai stt: %w", err)
	}
	return registry, nil
}

func newTTSRegistry() (*engines.Registry[voiceports.Synthesizer], error) {
	registry := engines.NewRegistry[voiceports.Synthesizer](engines.EngineTTS)
	if err := registry.Register(ttsopenai.TTSDescriptor(), ttsopenai.NewSynthesizer); err != nil {
		return nil, fmt.Errorf("bootstrap: register openai tts: %w", err)
	}
	if err := registry.Register(ttsomnivoice.TTSDescriptor(), ttsomnivoice.NewSynthesizer); err != nil {
		return nil, fmt.Errorf("bootstrap: register omnivoice tts: %w", err)
	}
	return registry, nil
}

// registryTranscriberFactory builds STT engines from the registry by profile ID.
type registryTranscriberFactory struct {
	registry *engines.Registry[voiceports.Transcriber]
	profiles []engines.Profile
	deps     engines.BuildDeps
}

func (f *registryTranscriberFactory) Build(ctx context.Context, profileID engines.ProfileID) (voiceports.Transcriber, error) {
	profile, ok := findProfile(f.profiles, profileID)
	if !ok {
		return nil, fmt.Errorf("bootstrap: unknown stt profile %q", profileID)
	}
	return f.registry.Build(ctx, profile, f.deps)
}

// registrySynthesizerFactory builds TTS engines from the registry by profile ID.
type registrySynthesizerFactory struct {
	registry *engines.Registry[voiceports.Synthesizer]
	profiles []engines.Profile
	deps     engines.BuildDeps
}

func (f *registrySynthesizerFactory) Build(ctx context.Context, profileID engines.ProfileID) (voiceports.Synthesizer, error) {
	profile, ok := findProfile(f.profiles, profileID)
	if !ok {
		return nil, fmt.Errorf("bootstrap: unknown tts profile %q", profileID)
	}
	return f.registry.Build(ctx, profile, f.deps)
}

func findProfile(profiles []engines.Profile, id engines.ProfileID) (engines.Profile, bool) {
	for _, profile := range profiles {
		if profile.ID == id {
			return profile, true
		}
	}
	return engines.Profile{}, false
}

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

func (b *unavailableVoiceBackend) EnableMic(context.Context, string) error {
	return fmt.Errorf("bootstrap: enable mic: %w", voiceapp.ErrUnavailable)
}

func (b *unavailableVoiceBackend) DisableMic(context.Context) error { return nil }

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
