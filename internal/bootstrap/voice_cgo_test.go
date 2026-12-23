//go:build cgo

package bootstrap

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/config"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
)

func TestNewVoiceBackendFallsBackWithoutONNXRuntime(t *testing.T) {
	t.Setenv("LILY_ONNXRUNTIME_PATH", filepath.Join(t.TempDir(), "missing-onnxruntime.dll"))

	backend, closeVoice := newVoiceBackend(context.Background(), voiceDependencies{
		cfg: &config.Config{},
	})
	require.NotNil(t, backend)
	require.NoError(t, closeVoice(context.Background()))

	status := backend.GetVoiceStatus()
	require.False(t, status.Available)
	require.Equal(t, "idle", string(status.State))
	require.ErrorIs(t, backend.EnableMic(context.Background(), "conv_1"), voiceapp.ErrUnavailable)
}
