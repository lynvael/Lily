//go:build !cgo

package bootstrap

import (
	"context"

	"github.com/lynvael/Lily/internal/bootstrap/internal/audioprefs"
	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
)

// newVoiceBackend returns the unavailable voice stub: without cgo the local
// audio and ONNX Runtime adapters are not built.
func newVoiceBackend(ctx context.Context, deps voiceDependencies) (ui.VoiceBackend, voiceCloser) {
	if deps.logger != nil {
		deps.logger.Info("voice unavailable", "reason", "build without cgo")
	}
	return voiceapp.NewUnavailableBackend(
		audioprefs.ReadPlaybackVolume(ctx, deps.settings, deps.logger),
	), noopVoiceCloser
}
