package domain_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
)

func TestNewSpeechSegment(t *testing.T) {
	t.Run("valid segment is copied", func(t *testing.T) {
		samples := []float32{0.25, -0.5, 1}
		seg, err := domain.NewSpeechSegment(samples, 16000, 250*time.Millisecond)
		require.NoError(t, err)
		require.Equal(t, 16000, seg.SampleRate)
		require.Equal(t, 250*time.Millisecond, seg.StartedAt)
		require.Equal(t, samples, seg.Samples)

		samples[0] = 0.9
		require.Equal(t, float32(0.25), seg.Samples[0])
	})

	tests := []struct {
		name       string
		samples    []float32
		sampleRate int
	}{
		{name: "nil samples", samples: nil, sampleRate: 16000},
		{name: "empty samples", samples: []float32{}, sampleRate: 16000},
		{name: "zero sample rate", samples: []float32{0}, sampleRate: 0},
		{name: "8 khz sample rate", samples: []float32{0}, sampleRate: 8000},
		{name: "48 khz sample rate", samples: []float32{0}, sampleRate: 48000},
		{name: "negative sample rate", samples: []float32{0}, sampleRate: -16000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := domain.NewSpeechSegment(tc.samples, tc.sampleRate, 0)
			require.ErrorIs(t, err, domain.ErrInvalidSegment)
		})
	}
}

func TestSpeechSegmentDuration(t *testing.T) {
	tests := []struct {
		name    string
		segment domain.SpeechSegment
		want    time.Duration
	}{
		{name: "zero value", segment: domain.SpeechSegment{}, want: 0},
		{
			name:    "one second",
			segment: domain.SpeechSegment{Samples: make([]float32, 16000), SampleRate: 16000},
			want:    time.Second,
		},
		{
			name:    "512 samples",
			segment: domain.SpeechSegment{Samples: make([]float32, 512), SampleRate: 16000},
			want:    32 * time.Millisecond,
		},
		{
			name:    "1600 samples",
			segment: domain.SpeechSegment{Samples: make([]float32, 1600), SampleRate: 16000},
			want:    100 * time.Millisecond,
		},
		{
			name:    "8 khz buffer",
			segment: domain.SpeechSegment{Samples: make([]float32, 8000), SampleRate: 8000},
			want:    time.Second,
		},
		{
			name:    "single sample",
			segment: domain.SpeechSegment{Samples: make([]float32, 1), SampleRate: 16000},
			want:    62500 * time.Nanosecond,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.segment.Duration())
		})
	}
}

func TestNewTranscript(t *testing.T) {
	t.Run("text and language are trimmed", func(t *testing.T) {
		tr, err := domain.NewTranscript("  hello world  ", " en ")
		require.NoError(t, err)
		require.Equal(t, "hello world", tr.Text)
		require.Equal(t, "en", tr.Language)
	})

	t.Run("empty language allowed", func(t *testing.T) {
		tr, err := domain.NewTranscript("hello", "")
		require.NoError(t, err)
		require.Empty(t, tr.Language)
	})

	tests := []struct {
		name string
		text string
	}{
		{name: "empty", text: ""},
		{name: "spaces", text: "   "},
		{name: "whitespace", text: "\t\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := domain.NewTranscript(tc.text, "en")
			require.ErrorIs(t, err, domain.ErrEmptyTranscript)
		})
	}
}
