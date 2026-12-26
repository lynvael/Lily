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
		{name: "noise suppression below zero", opts: []Option{WithNoiseSuppress(-1)}, wantErr: ports.ErrInvalidRequest},
		{name: "noise suppression above maximum", opts: []Option{WithNoiseSuppress(41)}, wantErr: ports.ErrInvalidRequest},
		{name: "evidence window below minimum", opts: []Option{WithEvidenceWindow(9)}, wantErr: ports.ErrInvalidRequest},
		{name: "evidence window above maximum", opts: []Option{WithEvidenceWindow(1001)}, wantErr: ports.ErrInvalidRequest},
		{name: "evidence interval below minimum", opts: []Option{WithEvidenceInterval(9)}, wantErr: ports.ErrInvalidRequest},
		{name: "evidence interval above maximum", opts: []Option{WithEvidenceInterval(1001)}, wantErr: ports.ErrInvalidRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := NewFactory(tc.opts...).New(context.Background(), ports.EchoOptions{})
			require.ErrorIs(t, err, tc.wantErr)
			require.Nil(t, c)
		})
	}
}

func TestFactoryDefaults(t *testing.T) {
	f := NewFactory()
	require.NoError(t, f.err)
	require.Equal(t, 15.0, f.cfg.NoiseSuppressDB)
	require.Equal(t, 40.0, f.cfg.EchoSuppressDB)
	require.Equal(t, 15.0, f.cfg.EchoSuppressActiveDB)
	require.True(t, f.cfg.Preprocess)
	require.True(t, f.cfg.Denoise)
	require.Equal(t, defaultEvidenceWindowMs, f.cfg.EvidenceWindowMs)
	require.Equal(t, defaultEvidenceIntervalMs, f.cfg.EvidenceIntervalMs)
}

func TestSuppressionMapping(t *testing.T) {
	tests := []struct {
		name string
		pref ports.NoiseSuppression
		want suppressionSettings
	}{
		{
			name: "default 15 dB maps to tuned 15/40/15",
			pref: ports.NoiseSuppression{Enabled: true, Db: 15},
			want: suppressionSettings{denoise: true, noiseDB: 15, echoDB: 40, echoActiveDB: 15},
		},
		{
			name: "zero dB is valid",
			pref: ports.NoiseSuppression{Enabled: true, Db: 0},
			want: suppressionSettings{denoise: true, noiseDB: 0, echoDB: 25, echoActiveDB: 0},
		},
		{
			name: "maximum 40 dB",
			pref: ports.NoiseSuppression{Enabled: true, Db: 40},
			want: suppressionSettings{denoise: true, noiseDB: 40, echoDB: 65, echoActiveDB: 40},
		},
		{
			name: "disabled keeps mapped ceilings but turns denoise off",
			pref: ports.NoiseSuppression{Enabled: false, Db: 15},
			want: suppressionSettings{denoise: false, noiseDB: 15, echoDB: 40, echoActiveDB: 15},
		},
		{
			name: "negative db clamps to zero",
			pref: ports.NoiseSuppression{Enabled: true, Db: -5},
			want: suppressionSettings{denoise: true, noiseDB: 0, echoDB: 25, echoActiveDB: 0},
		},
		{
			name: "above maximum clamps to 40",
			pref: ports.NoiseSuppression{Enabled: true, Db: 99},
			want: suppressionSettings{denoise: true, noiseDB: 40, echoDB: 65, echoActiveDB: 40},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, suppressionFor(tc.pref))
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
