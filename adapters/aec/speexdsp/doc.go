// Package speexdsp adapts the vendored upstream SpeexDSP 1.2.1 MDF echo
// canceller (github.com/lynvael/Lily/third_party/speexdsp) to the voice/ports
// EchoCanceller contract: mono 48 kHz float32 frames of 480 samples, processed
// in place. This package is pure Go; the C sources and their cgo binding live
// in third_party/speexdsp.
//
// Defaults follow the spike tuning on the owner's hardware: a 60 ms adaptive
// filter, a 10 ms alignment guard, and the Speex preprocessor attached for
// residual echo suppression (40 dB inactive, 15 dB during double-talk) plus
// noise suppression. On the synthetic fixture the preprocessor lifts
// echo-only ERLE from 16.9 dB (linear only) to 37.5-38.1 dB.
//
// The reference is aligned to the microphone by delaying it by lag - guard,
// so the echo sits guard samples into the adaptive filter. The lag starts
// from EchoOptions.LatencyHint (0 = filter spans the echo directly) and is
// measured by normalized cross-correlation over the first second of far-end
// activity, then re-checked every 10 s of active far-end. The first
// calibration recenters the shift to lag - guard (one filter reset, subject
// to the 10 ms deadband against the hint) so the converged filter has the
// full span for the echo-path tail. Later re-checks keep the shift while the
// measured lag stays in the covered offset window [guard, 2*guard] inside the
// filter; a shift moves only outside that window and with a correlation
// improvement of at least 0.1 over the anchored lag (near-equal speech-pitch
// side peaks must not keep resetting the converged filter), resetting the
// adaptive filter to reconverge on the new delay. Failed calibration attempts
// retry after another second of active far-end.
//
// Threading: a Canceller is owned by one worker goroutine that calls Process,
// Reset, OnReferenceDiscontinuity, Stats and Close; it is not safe for
// concurrent use. The playback callback reaches only
// ports.RenderReference.PushRender on the reference ring, never the canceller.
// OnReferenceDiscontinuity is a no-op for the SpeexDSP canceller: reference
// history is not kept separately and the adaptive filter reconverges from raw
// samples without resetting alignment, filter state or suppression.
//
// Without cgo New returns ErrUnavailable (the binding's NewEngine stub); the
// package still builds and its alignment logic stays testable.
package speexdsp
