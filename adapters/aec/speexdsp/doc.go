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
// activity, then re-checked every 10 s of active far-end; a shift that moves
// by at least 10 ms resets the adaptive filter to reconverge on the new delay
// (smaller changes stay within the filter/guard margins and are ignored,
// including on the first calibration). Failed calibration attempts retry
// after another second of active far-end.
//
// Threading: a Canceller is owned by one worker goroutine that calls Process,
// Reset, Stats and Close; it is not safe for concurrent use. The playback
// callback reaches only ports.RenderReference.PushRender on the reference
// ring, never the canceller.
//
// Without cgo New returns ErrUnavailable (the binding's NewEngine stub); the
// package still builds and its alignment logic stays testable.
package speexdsp
