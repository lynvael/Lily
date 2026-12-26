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
	// Evidence requests per-frame echo evidence from Process. False (the
	// production default) returns the zero evidence without computing it.
	Evidence bool
}

// EchoStats is the canceller's current alignment report for logging.
type EchoStats struct {
	Lag          time.Duration // latest measured reference-to-mic delay (hint until calibrated; may vary on re-checks)
	Shift        time.Duration // anchored reference delay applied before the adaptive filter (moves only on realignments)
	Correlation  float64       // normalized correlation of the latest accepted calibration (matching Lag)
	Calibrated   bool          // at least one correlation calibration succeeded
	Realignments int           // reference shift changes applied by calibration
}

// EchoEvidence is the per-frame echo evidence returned alongside Process.
// The zero value means "no evidence" and must never gate a frame. Supported
// separates an unsupported or stale measurement from a genuinely low
// Coherence: when Supported is false the caller must pass the frame. Fresh
// separates a newly measured rolling observation from a held value: a held
// Coherence may remain Supported but must never authorize a gate.
type EchoEvidence struct {
	// RefActive reports that the reference frame passed to Process was active
	// playback (port EchoRefActiveRMS), not underrun/stale silence.
	RefActive bool
	// Supported reports that Coherence comes from a complete continuous window
	// under the current alignment and a lag confirmed since the last reference
	// discontinuity/generation change.
	Supported bool
	// Fresh reports that Coherence was measured on this Process call. False
	// means the value is held from an earlier update (or unavailable) and
	// cannot authorize a gate.
	Fresh bool
	// LagConfirmed reports whether the aligned echo delay is trusted for this
	// frame; after a reference discontinuity the old lag is not trusted until
	// post-gap correlation confirms it.
	LagConfirmed bool
	// Coherence is 0..1, the energy-normalized correlation between the cleaned
	// output and the reference delayed by the measured echo lag.
	Coherence float64
	// CleanRMS is the RMS level of the cleaned output frame.
	CleanRMS float64
	// WindowSamples and IntervalFrames report the configured evidence window
	// and update cadence for diagnostics (zero when evidence is disabled).
	WindowSamples  int
	IntervalFrames int
}

// EchoCanceller removes the far-end reference echo from microphone frames in
// place. mic and ref are mono 48 kHz slices of EchoFrameSize samples; Process
// writes the cleaned signal to mic and returns per-frame echo evidence. On a
// returned error the evidence is zero and the frame is unreliable: the caller
// may Reset and retry once, then bypass. Panics (frame length mismatch, Process
// after Close) are programmer errors and are not recovered by callers.
//
// One owner goroutine calls Process, Reset, Stats and Close; the type is not
// safe for concurrent use.
type EchoCanceller interface {
	Process(mic, ref []float32) (EchoEvidence, error)
	// InvalidateEvidence clears the rolling echo-evidence window and marks the
	// currently aligned lag untrusted (if calibration had completed) without
	// changing alignment, the adaptive filter or suppression. The caller
	// invokes it after a reference continuity gap or playback generation
	// change; evidence must not report Supported again until post-gap data
	// confirms the lag.
	InvalidateEvidence()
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
