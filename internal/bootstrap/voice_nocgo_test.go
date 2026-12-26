//go:build !cgo

package bootstrap

import (
	"context"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	voiceapp "github.com/lynvael/Lily/internal/voice/app"
)

func TestNewVoiceBackendWithoutCgo(t *testing.T) {
	backend, closeVoice := newVoiceBackend(context.Background(), voiceDependencies{
		logger: slog.Default(),
	})
	require.NotNil(t, backend)
	require.NoError(t, closeVoice(context.Background()))

	status := backend.GetVoiceStatus()
	require.False(t, status.Available)
	require.Equal(t, "idle", string(status.State))
	applied, err := backend.SetMicIntent(context.Background(), 1, "conv_1")
	require.ErrorIs(t, err, voiceapp.ErrUnavailable)
	require.False(t, applied)
}
