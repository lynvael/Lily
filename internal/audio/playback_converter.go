package audio

import (
	"fmt"
	"math"
	"slices"
)

// PlaybackConverter incrementally converts mono stream chunks from inRate to
// the interleaved playback format (outRate, channels). It keeps resampler
// state between calls; call Flush once at the end to emit the resampler tail.
type PlaybackConverter struct {
	resampler *Resampler
	channels  int
	scratch   []float32
}

// NewPlaybackConverter validates the rates and channel count and builds a
// converter from inRate mono to outRate interleaved with channels channels.
func NewPlaybackConverter(inRate, outRate, channels int) (*PlaybackConverter, error) {
	if channels < 1 {
		return nil, fmt.Errorf("%w: %d", ErrInvalidChannels, channels)
	}
	resampler, err := NewResampler(inRate, outRate)
	if err != nil {
		return nil, err
	}
	return &PlaybackConverter{resampler: resampler, channels: channels}, nil
}

// Process resamples one mono chunk and appends it interleaved to dst.
func (c *PlaybackConverter) Process(dst, mono []float32) ([]float32, error) {
	c.scratch = c.resampler.Process(c.scratch[:0], mono)
	return c.appendInterleaved(dst, c.scratch)
}

// Flush emits the pending resampler tail interleaved and resets the stream.
func (c *PlaybackConverter) Flush(dst []float32) ([]float32, error) {
	c.scratch = c.resampler.Flush(c.scratch[:0])
	return c.appendInterleaved(dst, c.scratch)
}

func (c *PlaybackConverter) appendInterleaved(dst, mono []float32) ([]float32, error) {
	if len(mono) > math.MaxInt/c.channels {
		return nil, ErrTooLarge
	}
	total := len(mono) * c.channels
	if total > math.MaxInt-len(dst) {
		return nil, ErrTooLarge
	}
	base := len(dst)
	dst = slices.Grow(dst, total)[:base+total]
	upmix(dst[base:], mono, c.channels)
	return dst, nil
}
