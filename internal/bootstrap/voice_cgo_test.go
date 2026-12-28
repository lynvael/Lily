//go:build cgo

package bootstrap

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	aecspeexdsp "github.com/lynvael/Lily/adapters/aec/speexdsp"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
)

func TestVoiceEchoFactoryUsesHybrid(t *testing.T) {
	require.IsType(t, &aecspeexdsp.HybridFactory{}, voiceEchoFactory())
}

func TestNewVoiceBackendFallsBackWithoutONNXRuntime(t *testing.T) {
	t.Setenv("LILY_ONNXRUNTIME_PATH", filepath.Join(t.TempDir(), "missing-onnxruntime.dll"))

	backend, closeVoice := newVoiceBackend(context.Background(), voiceDependencies{})
	require.NotNil(t, backend)
	require.NoError(t, closeVoice(context.Background()))

	status := backend.GetVoiceStatus()
	require.False(t, status.Available)
	require.Equal(t, "idle", string(status.State))
	applied, err := backend.SetMicIntent(context.Background(), 1, "conv_1")
	require.ErrorIs(t, err, voiceapp.ErrUnavailable)
	require.False(t, applied)
}
