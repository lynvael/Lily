package ports

import (
	"context"
	"time"
)

// Echo cancellation works on mono 48 kHz audio in 10 ms frames.
const (
	EchoSampleRate = 48000
	EchoFrameSize  = 480
	// EchoRefActiveRMS is the frame-RMS activity threshold (about -80 dBFS)
	// above which a reference frame counts as active playback.
	EchoRefActiveRMS = 1e-4
	// DefaultNoiseSuppressionEnabled and DefaultNoiseSuppressionDb are the
	// consumer-side fallback preference when settings cannot be read; they
	// mirror the settings domain defaults.
	DefaultNoiseSuppressionEnabled = true
	DefaultNoiseSuppressionDb      = 15
)

// RenderReference receives the playback samples that are sent to the device:
// post-volume, interleaved in the stream's negotiated PlaybackInfo format.
// It is called from the playback device callback and must be non-blocking,
// allocation-free and panic-free; the producer drops old samples rather than
// waiting, so the callback never stalls on a slow consumer.
type RenderReference interface {
	PushRender(samples []float32)
}

// NoiseSuppression is the user-facing preprocessor suppression preference:
// Enabled is the master switch (off bypasses denoise and residual echo
// suppression, leaving linear AEC active) and Db is the maximum suppression
// ceiling in dB (0..40).
type NoiseSuppression struct {
	Enabled bool
	Db      int
}

// EchoOptions configures one EchoCanceller.
type EchoOptions struct {
	// LatencyHint is the expected reference-to-mic delay (playback device
	// latency plus acoustic path) used as the starting alignment until
	// calibration measures the real lag. 0 = unknown.
	LatencyHint time.Duration
	// Suppression is the optional initial preprocessor suppression; nil uses
	// the factory's configured defaults.
	Suppression *NoiseSuppression
}

// EchoStats is the canceller's current alignment report for logging.
type EchoStats struct {
	Lag          time.Duration // latest measured reference-to-mic delay (hint until calibrated; may vary on re-checks)
	Shift        time.Duration // anchored reference delay applied before the adaptive filter (moves only on realignments)
	Correlation  float64       // normalized correlation of the latest accepted calibration (matching Lag)
	Calibrated   bool          // at least one correlation calibration succeeded
	Realignments int           // reference shift changes applied by calibration
}

// EchoCanceller removes the far-end reference echo from microphone frames in
// place. mic and ref are mono 48 kHz slices of EchoFrameSize samples; Process
// writes the cleaned signal to mic. On a returned error the frame is
// unreliable: the caller may Reset and retry once, then bypass. Panics (frame
// length mismatch, Process after Close) are programmer errors and are not
// recovered by callers.
//
// One owner goroutine calls Process, Reset, OnReferenceDiscontinuity, Stats
// and Close; the type is not safe for concurrent use.
type EchoCanceller interface {
	Process(mic, ref []float32) error
	// OnReferenceDiscontinuity reports a reference continuity gap (called
	// after processing the frame with the gap) or a playback generation change
	// (called before processing the first frame under the new generation).
	// Implementations drop reference-history state that assumed continuity
	// without changing alignment, suppression or resetting the adaptive
	// filter; it may be a no-op.
	OnReferenceDiscontinuity()
	// Reset clears the adaptive filter and calibration history while keeping
	// the current alignment as the starting point and preserving the latest
	// noise suppression configuration.
	Reset()
	// SetNoiseSuppression applies the suppression preference live to the
	// preprocessor; it is a no-op when the engine has no preprocessor and
	// subsequent Reset calls keep this configuration.
	SetNoiseSuppression(config NoiseSuppression)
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
