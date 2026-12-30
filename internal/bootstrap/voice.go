package bootstrap

import (
	"context"
	"log/slog"
	"reflect"

	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
	"github.com/lynvael/Lily/internal/voiceprefs"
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
	_ ui.VoiceBackend   = (*voiceapp.Service)(nil)
	_ ui.VoiceBackend   = (*voiceapp.UnavailableBackend)(nil)
	_ replyEventHandler = (*voiceapp.Service)(nil)
)

// optionalVoiceReconciler returns the backend's reconcile capability or nil
// when it is absent or a typed nil.
func optionalVoiceReconciler(candidate any) voiceprefs.Reconciler {
	if candidate == nil {
		return nil
	}
	reconciler, ok := candidate.(voiceprefs.Reconciler)
	if !ok {
		return nil
	}
	value := reflect.ValueOf(reconciler)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if value.IsNil() {
			return nil
		}
	default:
	}
	return reconciler
}
