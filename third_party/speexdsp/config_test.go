package speexdsp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewEngineRejectsInvalidConfig(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{name: "zero sample rate", cfg: Config{SampleRate: 0, FrameSize: 480, FilterMs: 60}},
		{name: "negative sample rate", cfg: Config{SampleRate: -48000, FrameSize: 480, FilterMs: 60}},
		{name: "zero frame size", cfg: Config{SampleRate: 48000, FrameSize: 0, FilterMs: 60}},
		{name: "zero filter", cfg: Config{SampleRate: 48000, FrameSize: 480, FilterMs: 0}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			engine, err := NewEngine(tc.cfg)
			require.Error(t, err)
			require.ErrorContains(t, err, "invalid config")
			require.NotErrorIs(t, err, ErrUnavailable)
			require.Nil(t, engine)
		})
	}
}
