package ports

import (
	"context"
	"time"
)

// Echo cancellation works on mono 48 kHz audio in 10 ms frames.
const (
	EchoSampleRate = 48000
	EchoFrameSize  = 480
)

// RenderReference receives the playback samples that are sent to the device:
// post-volume, interleaved in the stream's negotiated PlaybackInfo format.
// It is called from the playback device callback and must be non-blocking,
// allocation-free and panic-free; the producer drops old samples rather than
// waiting, so the callback never stalls on a slow consumer.
type RenderReference interface {
	PushRender(samples []float32)
}

// EchoOptions configures one EchoCanceller.
type EchoOptions struct {
	// LatencyHint is the expected reference-to-mic delay (playback device
	// latency plus acoustic path) used as the starting alignment until
	// calibration measures the real lag. 0 = unknown.
	LatencyHint time.Duration
}

// EchoStats is the canceller's current alignment report for logging.
type EchoStats struct {
	Lag          time.Duration // reference-to-mic delay estimate (hint until calibrated)
	Shift        time.Duration // delay applied to the reference before the adaptive filter
	Correlation  float64       // normalized correlation of the last accepted calibration
	Calibrated   bool          // Lag was measured by correlation, not the hint
	Realignments int           // reference shifts applied by calibration
}

// EchoCanceller removes the far-end reference echo from microphone frames in
// place. mic and ref are mono 48 kHz slices of EchoFrameSize samples; Process
// writes the cleaned signal to mic. A returned error leaves the frame
// unreliable: the caller may Reset and retry once, then bypass. Panics (frame
// length mismatch, Process after Close) are programmer errors and are not
// recovered by callers.
//
// One owner goroutine calls Process, Reset, Stats and Close; the type is not
// safe for concurrent use.
type EchoCanceller interface {
	Process(mic, ref []float32) error
	// Reset clears the adaptive filter and calibration history while keeping
	// the current alignment as the starting point.
	Reset()
	Stats() EchoStats
	// Close releases native resources; it is idempotent and Process panics
	// after Close.
	Close()
}

// EchoCancellerFactory creates one canceller per voice session; each has its
// own adaptive filter and alignment state.
type EchoCancellerFactory interface {
	New(ctx context.Context, opts EchoOptions) (EchoCanceller, error)
}
