package ports_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestAudioSegmentDuration(t *testing.T) {
	tests := []struct {
		name    string
		segment ports.AudioSegment
		want    time.Duration
	}{
		{name: "zero value", segment: ports.AudioSegment{}, want: 0},
		{
			name:    "zero sample rate",
			segment: ports.AudioSegment{Samples: make([]float32, 160), SampleRate: 0},
			want:    0,
		},
		{
			name:    "one second",
			segment: ports.AudioSegment{Samples: make([]float32, 16000), SampleRate: 16000},
			want:    time.Second,
		},
		{
			name:    "512 samples",
			segment: ports.AudioSegment{Samples: make([]float32, 512), SampleRate: 16000},
			want:    32 * time.Millisecond,
		},
		{
			name:    "8 khz buffer",
			segment: ports.AudioSegment{Samples: make([]float32, 8000), SampleRate: 8000},
			want:    time.Second,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.segment.Duration())
		})
	}
}
