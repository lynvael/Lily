// Package audio provides pure-Go PCM primitives for the voice pipeline:
// channel conversion, streaming sample-rate conversion, 16 kHz framing and
// WAV decoding/encoding.
package audio

import "errors"

// Sample rates accepted by this package (inclusive). WAV headers with a rate
// outside this range are rejected instead of driving huge resampler outputs.
const (
	MinSampleRate = 8000
	MaxSampleRate = 384000
)

var (
	ErrInvalidChannels   = errors.New("audio: invalid channel count")
	ErrUnalignedSamples  = errors.New("audio: sample count is not a multiple of channels")
	ErrInvalidBuffer     = errors.New("audio: destination buffer has wrong length")
	ErrInvalidSampleRate = errors.New("audio: invalid sample rate")
	ErrInvalidWAV        = errors.New("audio: invalid wav")
	ErrUnsupportedWAV    = errors.New("audio: unsupported wav format")
	ErrTooLarge          = errors.New("audio: result too large")
)
