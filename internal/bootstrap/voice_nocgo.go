//go:build !cgo

package bootstrap

import (
	"context"

	"github.com/lynvael/Lily/internal/ui"
)

// newVoiceBackend returns the unavailable voice stub: without cgo the local
// audio and ONNX Runtime adapters are not built.
func newVoiceBackend(ctx context.Context, deps voiceDependencies) (ui.VoiceBackend, voiceCloser) {
	if deps.logger != nil {
		deps.logger.Info("voice unavailable", "reason", "build without cgo")
	}
	return newUnavailableVoiceBackend(readPlaybackVolume(ctx, deps.settings, deps.logger)), noopVoiceCloser
}
