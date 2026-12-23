package audio

import (
	"time"
)

const (
	// FrameRate is the voice pipeline rate.
	FrameRate = 16000
	// FrameSize is the VAD frame length in samples at FrameRate.
	FrameSize = 512
	// FrameDuration is one frame at FrameRate (32 ms).
	FrameDuration = FrameSize * time.Second / FrameRate
)

// Frame is one FrameSize window of mono 16 kHz PCM; pass frame[:] to the VAD.
type Frame [FrameSize]float32

// Framer accumulates mono 16 kHz samples and emits only complete frames.
type Framer struct {
	buf [FrameSize]float32
	n   int
}

// NewFramer returns an empty framer.
func NewFramer() *Framer {
	return &Framer{}
}

// Write appends samples and appends every completed frame to dst.
func (f *Framer) Write(dst []Frame, samples []float32) []Frame {
	for _, s := range samples {
		f.buf[f.n] = s
		f.n++
		if f.n == FrameSize {
			dst = append(dst, f.buf)
			f.n = 0
		}
	}
	return dst
}

// Flush zero-pads the buffered partial frame to one complete frame, appends it
// to dst if any samples were buffered, and clears the buffer.
func (f *Framer) Flush(dst []Frame) []Frame {
	if f.n == 0 {
		return dst
	}
	clear(f.buf[f.n:])
	dst = append(dst, f.buf)
	f.n = 0
	return dst
}

// Reset drops the buffered partial frame.
func (f *Framer) Reset() {
	f.n = 0
}
