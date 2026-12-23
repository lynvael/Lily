//go:build cgo

package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	voicearbiter "github.com/lynvael/Lily/adapters/arbiter/llm"
	"github.com/lynvael/Lily/adapters/audio/malgo"
	"github.com/lynvael/Lily/adapters/vad/sileroonnx"
	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
)

// newVoiceBackend builds the full voice pipeline. ONNX Runtime initialization
// failures are reported and leave voice unavailable instead of breaking chat.
// sileroonnx.Initialize resolves LILY_ONNXRUNTIME_PATH or onnxruntime.dll
// next to the executable when given an empty path.
func newVoiceBackend(ctx context.Context, deps voiceDependencies) (ui.VoiceBackend, voiceCloser) {
	logger := deps.logger
	if logger == nil {
		logger = slog.Default()
	}
	unavailable := func(reason string, err error) (ui.VoiceBackend, voiceCloser) {
		logger.Warn("voice unavailable", "reason", reason, "error", err)
		return newUnavailableVoiceBackend(readPlaybackVolume(ctx, deps.settings, logger)), noopVoiceCloser
	}

	if err := sileroonnx.Initialize(""); err != nil {
		_ = sileroonnx.CloseEnvironment()
		return unavailable("onnxruntime init", err)
	}
	vadFactory, err := sileroonnx.NewFactory()
	if err != nil {
		_ = sileroonnx.CloseEnvironment()
		return unavailable("silero vad factory", err)
	}
	sttRegistry, err := newSTTRegistry()
	if err != nil {
		_ = sileroonnx.CloseEnvironment()
		return unavailable("stt registry", err)
	}
	ttsRegistry, err := newTTSRegistry()
	if err != nil {
		_ = sileroonnx.CloseEnvironment()
		return unavailable("tts registry", err)
	}

	profiles := &settingsAudioProfiles{settings: deps.settings}
	audio := malgo.New()
	opts := []voiceapp.Option{
		voiceapp.WithLogger(logger),
		voiceapp.WithEventSink(ui.NewVoiceEventSink(deps.emitter)),
	}
	if deps.cfg.ArbiterProfileID != "" {
		arbiter, arbiterErr := voicearbiter.New(
			deps.chatModels,
			deps.cfg.ArbiterProfileID,
			voicearbiter.WithLogger(logger),
		)
		if arbiterErr != nil {
			logger.Warn(
				"voice: arbiter disabled",
				"profile", deps.cfg.ArbiterProfileID,
				"error", arbiterErr,
			)
		} else {
			opts = append(opts, voiceapp.WithArbiter(arbiter))
		}
	}

	svc, err := voiceapp.NewService(ctx, voiceapp.Dependencies{
		Conversations: deps.conversations,
		Profiles:      profiles,
		Preferences:   profiles,
		Transcribers:  &registryTranscriberFactory{registry: sttRegistry, profiles: deps.cfg.STT, deps: deps.buildDeps},
		Synthesizers:  &registrySynthesizerFactory{registry: ttsRegistry, profiles: deps.cfg.TTS, deps: deps.buildDeps},
		VAD:           vadFactory,
		AudioInput:    audio,
		AudioOutput:   audio,
		Spool:         deps.spool,
	}, opts...)
	if err != nil {
		_ = sileroonnx.CloseEnvironment()
		return unavailable("voice service", err)
	}

	var (
		closeOnce sync.Once
		closeErr  error
	)
	closer := func(closeCtx context.Context) error {
		closeOnce.Do(func() {
			if closeCtx == nil {
				closeCtx = context.Background()
			}
			var errs []error
			if err := svc.Stop(closeCtx); err != nil {
				errs = append(errs, fmt.Errorf("bootstrap: stop voice: %w", err))
				logger.Warn(
					"bootstrap: skip closing onnxruntime: voice stop did not complete",
					"error", err,
				)
			} else if err := sileroonnx.CloseEnvironment(); err != nil {
				errs = append(errs, fmt.Errorf("bootstrap: close onnxruntime: %w", err))
			}
			closeErr = errors.Join(errs...)
		})
		return closeErr
	}
	return svc, closer
}
