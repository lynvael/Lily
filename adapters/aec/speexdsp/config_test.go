package speexdsp

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestFactoryConfigValidation(t *testing.T) {
	tests := []struct {
		name    string
		opts    []Option
		wantErr error
	}{
		{name: "filter below minimum", opts: []Option{WithFilterMs(9)}, wantErr: ports.ErrInvalidRequest},
		{name: "filter above maximum", opts: []Option{WithFilterMs(501)}, wantErr: ports.ErrInvalidRequest},
		{name: "negative guard", opts: []Option{WithGuardMs(-1)}, wantErr: ports.ErrInvalidRequest},
		{name: "guard above filter", opts: []Option{WithFilterMs(60), WithGuardMs(61)}, wantErr: ports.ErrInvalidRequest},
		{name: "negative inactive suppression", opts: []Option{WithEchoSuppress(-1, 15)}, wantErr: ports.ErrInvalidRequest},
		{name: "active suppression above maximum", opts: []Option{WithEchoSuppress(40, 101)}, wantErr: ports.ErrInvalidRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := NewFactory(tc.opts...).New(context.Background(), ports.EchoOptions{})
			require.ErrorIs(t, err, tc.wantErr)
			require.Nil(t, c)
		})
	}
}

func TestNewRequestValidation(t *testing.T) {
	f := NewFactory()
	t.Run("negative latency hint", func(t *testing.T) {
		c, err := f.New(context.Background(), ports.EchoOptions{LatencyHint: -time.Millisecond})
		require.ErrorIs(t, err, ports.ErrInvalidRequest)
		require.Nil(t, c)
	})
	t.Run("cancelled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		c, err := f.New(ctx, ports.EchoOptions{})
		require.ErrorIs(t, err, context.Canceled)
		require.Nil(t, c)
	})
}
