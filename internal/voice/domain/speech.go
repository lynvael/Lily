package domain

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

const sampleRate16k = 16000

// SpeechSegment is a validated 16 kHz mono speech fragment.
type SpeechSegment struct {
	Samples    []float32     // PCM float32, mono, normalized to [-1, 1]
	SampleRate int           // must be 16000
	StartedAt  time.Duration // offset from the start of the session
}

// NewSpeechSegment validates the buffer and copies it so the caller cannot
// mutate the segment afterwards.
func NewSpeechSegment(samples []float32, sampleRate int, startedAt time.Duration) (SpeechSegment, error) {
	if len(samples) == 0 {
		return SpeechSegment{}, fmt.Errorf("%w: empty samples", ErrInvalidSegment)
	}
	if sampleRate != sampleRate16k {
		return SpeechSegment{}, fmt.Errorf("%w: sample rate %d, want %d", ErrInvalidSegment, sampleRate, sampleRate16k)
	}
	return SpeechSegment{
		Samples:    slices.Clone(samples),
		SampleRate: sampleRate,
		StartedAt:  startedAt,
	}, nil
}

// Duration is the playback length of the segment.
func (s SpeechSegment) Duration() time.Duration {
	if s.SampleRate <= 0 {
		return 0
	}
	return time.Duration(int64(len(s.Samples)) * int64(time.Second) / int64(s.SampleRate))
}

// Transcript is a recognized user phrase.
type Transcript struct {
	Text     string // trimmed, non-empty
	Language string // BCP-47 or ""
}

// NewTranscript trims the text and rejects an empty transcript.
func NewTranscript(text, language string) (Transcript, error) {
	normalized := strings.TrimSpace(text)
	if normalized == "" {
		return Transcript{}, fmt.Errorf("%w: text is empty", ErrEmptyTranscript)
	}
	return Transcript{
		Text:     normalized,
		Language: strings.TrimSpace(language),
	}, nil
}
