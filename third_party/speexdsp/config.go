// Package speexdsp is a thin cgo binding to the vendored upstream SpeexDSP
// 1.2.1 echo canceller (MDF) and preprocessor. It converts float32 frames to
// the int16 entry points SpeexDSP 1.2.1 exposes and back, keeping all native
// state in an Engine. Builds without cgo get a stub whose NewEngine returns
// ErrUnavailable.
package speexdsp

import "errors"

// Config configures an Engine. SampleRate, FrameSize and FilterMs must be
// positive; the FilterMs span is rounded up to a whole number of frames.
type Config struct {
	SampleRate int
	FrameSize  int
	FilterMs   int
	Preprocess bool
	Denoise    bool
	// NoiseSuppressDB is the preprocessor noise suppression ceiling in dB;
	// the Speex ctl stores it as a negative dB value.
	NoiseSuppressDB float64
	// EchoSuppressDB is the preprocessor's inactive-state residual echo
	// suppression in dB; EchoSuppressActiveDB applies during double-talk.
	EchoSuppressDB       float64
	EchoSuppressActiveDB float64
}

// Suppression is the effective preprocessor suppression configuration. Db
// values are positive magnitudes in dB.
type Suppression struct {
	Denoise              bool
	NoiseSuppressDB      float64
	EchoSuppressDB       float64
	EchoSuppressActiveDB float64
}

var ErrUnavailable = errors.New("speexdsp: echo canceller unavailable: built without cgo")

func (c Config) validate() error {
	if c.SampleRate <= 0 || c.FrameSize <= 0 || c.FilterMs <= 0 {
		return errors.New("speexdsp: invalid config: SampleRate, FrameSize and FilterMs must be positive")
	}
	return nil
}
