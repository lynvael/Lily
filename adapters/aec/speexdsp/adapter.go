package speexdsp

import (
	"context"
	"fmt"
	"time"

	"github.com/lynvael/Lily/internal/voice/ports"
	speex "github.com/lynvael/Lily/third_party/speexdsp"
)

// Canceller implements ports.EchoCanceller: alignment (lag estimation and
// reference delay) feeds the vendored SpeexDSP engine. Owned by one goroutine.
type Canceller struct {
	engine *speex.Engine
	align  *aligner
	closed bool
}

var _ ports.EchoCanceller = (*Canceller)(nil)

// New creates an independent canceller for one session.
func (f *Factory) New(ctx context.Context, opts ports.EchoOptions) (ports.EchoCanceller, error) {
	if err := f.validateRequest(ctx, opts); err != nil {
		return nil, err
	}
	engine, err := speex.NewEngine(speex.Config{
		SampleRate:           sampleRate,
		FrameSize:            frameSize,
		FilterMs:             f.cfg.FilterMs,
		Preprocess:           f.cfg.Preprocess,
		Denoise:              f.cfg.Denoise,
		NoiseSuppressDB:      f.cfg.NoiseSuppressDB,
		EchoSuppressDB:       f.cfg.EchoSuppressDB,
		EchoSuppressActiveDB: f.cfg.EchoSuppressActiveDB,
	})
	if err != nil {
		return nil, fmt.Errorf("speexdsp: init engine: %w", err)
	}
	hintSamples := int(int64(opts.LatencyHint) * int64(sampleRate) / int64(time.Second))
	guardSamples := f.cfg.GuardMs * sampleRate / 1000
	filterSamples := f.cfg.FilterMs * sampleRate / 1000
	filterSamples = ((filterSamples + frameSize - 1) / frameSize) * frameSize
	align := newAligner(defaultAlignConfig(sampleRate, frameSize, guardSamples, filterSamples), hintSamples)
	c := &Canceller{
		engine: engine,
		align:  align,
	}
	if opts.Suppression != nil {
		c.applySuppression(*opts.Suppression)
	}
	return c, nil
}

// Process removes echo from mic in place using the raw reference frame ref.
// Both slices must be frameSize samples; a mismatch panics. It always returns
// nil: the vendored engine has no runtime error surface.
func (c *Canceller) Process(mic, ref []float32) error {
	return c.processWithHint(mic, ref, -1)
}

func (c *Canceller) processWithHint(mic, ref []float32, hintLag int) error {
	if c.closed {
		panic("speexdsp: Process after Close")
	}
	if len(mic) != frameSize || len(ref) != frameSize {
		panic(fmt.Sprintf("speexdsp: Process frame length mismatch: mic %d, ref %d, want %d",
			len(mic), len(ref), frameSize))
	}
	aligned, realigned := c.align.processWithHint(mic, ref, hintLag)
	if realigned {
		c.engine.Reset()
	}
	c.engine.Process(mic, aligned)
	return nil
}

func (c *Canceller) clearFastCandidate() {
	if c.closed {
		return
	}
	c.align.clearFastCandidate()
}

// OnReferenceDiscontinuity is a no-op: the adaptive filter reconverges from
// raw samples without resetting alignment, filter state or suppression.
func (c *Canceller) OnReferenceDiscontinuity() {}

// Reset clears the adaptive filter and calibration history; the current
// alignment stays as the starting point.
func (c *Canceller) Reset() {
	if c.closed {
		return
	}
	c.engine.Reset()
	c.align.reset()
}

// SetNoiseSuppression applies the preprocessor suppression preference live.
// The engine keeps it so later Reset calls rebuild the preprocessor with it.
func (c *Canceller) SetNoiseSuppression(config ports.NoiseSuppression) {
	if c.closed {
		return
	}
	c.applySuppression(config)
}

func (c *Canceller) applySuppression(config ports.NoiseSuppression) {
	mapped := suppressionFor(config)
	c.engine.SetSuppression(mapped.denoise, mapped.noiseDB, mapped.echoDB, mapped.echoActiveDB)
}

// Stats reports the current alignment.
func (c *Canceller) Stats() ports.EchoStats {
	lag, shift, corr, calibrated, realignments := c.align.stats()
	return ports.EchoStats{
		Lag:          lag,
		Shift:        shift,
		Correlation:  corr,
		Calibrated:   calibrated,
		Realignments: realignments,
	}
}

// Close releases the native state; idempotent.
func (c *Canceller) Close() {
	if c.closed {
		return
	}
	c.closed = true
	c.engine.Close()
}
