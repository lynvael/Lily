//go:build cgo

package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	aecspeexdsp "github.com/lynvael/Lily/adapters/aec/speexdsp"
	arbiterdecision "github.com/lynvael/Lily/adapters/arbiter/decision"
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

	profiles := &settingsAudioProfiles{settings: deps.settings}
	audio := malgo.New()
	opts := []voiceapp.Option{
		voiceapp.WithLogger(logger),
		voiceapp.WithEventSink(ui.NewVoiceEventSink(deps.emitter)),
		// TODO: Подобрать значения и сделать EchoGate, который будет фильтровать кадры, чтобы не отправлять лишние запросы в STT
		// voiceapp.WithEchoGate(voiceapp.EchoGateConfig{
		// 	Mode:                      voiceapp.EchoGateShadow,
		// 	CoherenceThreshold:        0.8, // пример; пороги подбираются по P6
		// 	CoherenceReleaseThreshold: 0.5, // >0 и < CoherenceThreshold
		// 	SilenceFloorRMS:           0,   // 0 = near-empty ветка выключена
		// 	OnsetFrames:               1,
		// 	HoldFrames:                0,
		// }),
	}
	arbiter, arbiterErr := arbiterdecision.New(
		deps.decisionModels,
		arbiterdecision.WithLogger(logger),
	)
	if arbiterErr != nil {
		logger.Warn("voice: arbiter disabled", "error", arbiterErr)
	} else {
		opts = append(opts, voiceapp.WithArbiter(arbiter))
	}

	svc, err := voiceapp.NewService(ctx, voiceapp.Dependencies{
		Conversations: deps.conversations,
		Profiles:      profiles,
		Preferences:   profiles,
		Transcribers:  deps.transcribers,
		Synthesizers:  deps.synthesizers,
		VAD:           vadFactory,
		AudioInput:    audio,
		AudioOutput:   audio,
		AudioDevices:  audio,
		Echo:          aecspeexdsp.NewFactory(),
		Spool:         deps.spool,
		Usage:         deps.usage,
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
