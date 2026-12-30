//go:build cgo

package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	aecspeexdsp "github.com/lynvael/Lily/adapters/aec/speexdsp"
	"github.com/lynvael/Lily/adapters/audio/malgo"
	"github.com/lynvael/Lily/adapters/vad/sileroonnx"
	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

// voiceEchoFactory returns the desktop echo canceller factory: progressive
// sparse multitap during SpeexDSP warm-up and after realignments, crossfading
// to SpeexDSP once calibrated.
func voiceEchoFactory() *aecspeexdsp.HybridFactory {
	return aecspeexdsp.NewHybridFactory()
}

func productionVoicePlatform() *voicePlatform {
	return &voicePlatform{
		setupVAD: setupSileroVAD,
		newAudio: func() (voiceports.AudioInput, voiceports.AudioOutput, voiceports.AudioDeviceLister) {
			audio := malgo.New()
			return audio, audio, audio
		},
		newEcho: func() voiceports.EchoCancellerFactory { return voiceEchoFactory() },
	}
}

func setupSileroVAD() (voiceports.VoiceActivityDetectorFactory, func() error, error) {
	if err := sileroonnx.Initialize(""); err != nil {
		_ = sileroonnx.CloseEnvironment()
		return nil, nil, fmt.Errorf("onnxruntime init: %w", err)
	}
	factory, err := sileroonnx.NewFactory()
	if err != nil {
		_ = sileroonnx.CloseEnvironment()
		return nil, nil, fmt.Errorf("silero vad factory: %w", err)
	}
	return factory, sileroonnx.CloseEnvironment, nil
}

// newVoiceBackend builds the voice pipeline. A VAD/ONNX failure leaves capture
// unavailable while still allowing text replies to synthesize through TTS and
// use playback controls when TTS and audio output are wired. Without required
// output dependencies it falls back to the unavailable stub so text chat keeps
// working. sileroonnx.Initialize resolves LILY_ONNXRUNTIME_PATH or
// onnxruntime.dll next to the executable when given an empty path.
func newVoiceBackend(ctx context.Context, deps voiceDependencies) (ui.VoiceBackend, voiceCloser) {
	logger := deps.logger
	if logger == nil {
		logger = slog.Default()
	}
	unavailable := func(reason string, err error) (ui.VoiceBackend, voiceCloser) {
		logger.Warn("voice unavailable", "reason", reason, "error", err)
		return newUnavailableVoiceBackend(readPlaybackVolume(ctx, deps.settings, logger)), noopVoiceCloser
	}

	platform := deps.platform
	if platform == nil {
		platform = productionVoicePlatform()
	}
	var (
		vadFactory voiceports.VoiceActivityDetectorFactory
		closeVAD   func() error
	)
	if platform.setupVAD != nil {
		var err error
		vadFactory, closeVAD, err = platform.setupVAD()
		if err != nil {
			logger.Warn("voice capture unavailable", "reason", "vad init", "error", err)
			vadFactory = nil
			closeVAD = nil
		}
	}

	var (
		audioInput   voiceports.AudioInput
		audioOutput  voiceports.AudioOutput
		audioDevices voiceports.AudioDeviceLister
	)
	if platform.newAudio != nil {
		audioInput, audioOutput, audioDevices = platform.newAudio()
	}
	if deps.settings == nil || deps.conversations == nil || deps.interruptions == nil ||
		deps.synthesizers == nil || audioOutput == nil {
		if closeVAD != nil {
			_ = closeVAD()
		}
		return unavailable("voice output unavailable", errors.New("tts or audio output unavailable"))
	}

	profiles := &settingsAudioProfiles{settings: deps.settings}
	var echoFactory voiceports.EchoCancellerFactory
	if platform.newEcho != nil {
		echoFactory = platform.newEcho()
	}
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
	svc, err := voiceapp.NewService(ctx, voiceapp.Dependencies{
		Conversations: deps.conversations,
		Profiles:      profiles,
		Preferences:   profiles,
		Interruptions: deps.interruptions,
		Transcribers:  deps.transcribers,
		Synthesizers:  deps.synthesizers,
		VAD:           vadFactory,
		AudioInput:    audioInput,
		AudioOutput:   audioOutput,
		AudioDevices:  audioDevices,
		Echo:          echoFactory,
		Spool:         deps.spool,
		Usage:         deps.usage,
	}, opts...)
	if err != nil {
		if closeVAD != nil {
			_ = closeVAD()
		}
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
				if closeVAD != nil {
					logger.Warn(
						"bootstrap: skip closing onnxruntime: voice stop did not complete",
						"error", err,
					)
				}
			} else if closeVAD != nil {
				if err := closeVAD(); err != nil {
					errs = append(errs, fmt.Errorf("bootstrap: close onnxruntime: %w", err))
				}
			}
			closeErr = errors.Join(errs...)
		})
		return closeErr
	}
	return svc, closer
}
