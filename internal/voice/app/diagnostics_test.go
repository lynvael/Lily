package app

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSegmentLevel(t *testing.T) {
	tests := []struct {
		name     string
		samples  []float32
		wantRMS  float64
		wantPeak float64
	}{
		{name: "empty", samples: nil, wantRMS: 0, wantPeak: 0},
		{name: "silence", samples: []float32{0, 0, 0}, wantRMS: 0, wantPeak: 0},
		{name: "constant", samples: []float32{0.5, -0.5, 0.5, -0.5}, wantRMS: 0.5, wantPeak: 0.5},
		{name: "mixed", samples: []float32{0.25, -0.75, 0, 0.5}, wantRMS: 0.46770717, wantPeak: 0.75},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rms, peak := segmentLevel(tc.samples)
			require.InDelta(t, tc.wantRMS, rms, 1e-6)
			require.InDelta(t, tc.wantPeak, peak, 1e-6)
		})
	}
}
