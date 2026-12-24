//go:build !cgo

package speexdsp

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
	speex "github.com/lynvael/Lily/third_party/speexdsp"
)

func TestNewWithoutCgo(t *testing.T) {
	c, err := NewFactory().New(context.Background(), ports.EchoOptions{LatencyHint: 48 * time.Millisecond})
	require.ErrorIs(t, err, ErrUnavailable)
	require.ErrorIs(t, err, speex.ErrUnavailable)
	require.Nil(t, c)
}
