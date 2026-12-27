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
	engine      *speex.Engine
	align       *aligner
	evidence    *evidenceEstimator
	provisional *provisionalEstimator
	// outputDelay is the preprocessor WOLA analysis/synthesis delay (one
	// echo frame when the preprocessor is attached) relative to microphone
	// time; the cleaned output lags raw mic and ref by this many samples.
	outputDelay int
	// lagConfirmed is false after a reference continuity gap/generation until
	// post-gap raw correlation confirms the aligned lag; confirmSamples counts
	// samples seen since that invalidation.
	lagConfirmed   bool
	confirmSamples int
	closed         bool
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
	outputDelay := 0
	if f.cfg.Preprocess {
		outputDelay = frameSize
	}
	var evidence *evidenceEstimator
	var provisional *provisionalEstimator
	if opts.Evidence {
		evidence = newEvidenceEstimator(f.cfg.EvidenceWindowMs, f.cfg.EvidenceIntervalMs,
			sampleRate, frameSize, align.cfg.maxLagSamples, outputDelay)
		provisional = newProvisionalEstimator(provisionalWindowMs, provisionalIntervalMs,
			sampleRate, frameSize, align.cfg.maxLagSamples, outputDelay)
	}
	c := &Canceller{
		engine:       engine,
		align:        align,
		evidence:     evidence,
		provisional:  provisional,
		outputDelay:  outputDelay,
		lagConfirmed: true,
	}
	if opts.Suppression != nil {
		c.applySuppression(*opts.Suppression)
	}
	return c, nil
}

// Process removes echo from mic in place using the raw reference frame ref
// and returns per-frame echo evidence. Both slices must be frameSize samples; a
// mismatch panics. The vendored engine itself has no runtime error surface, so
// this returns nil error and zero evidence only on error paths.
func (c *Canceller) Process(mic, ref []float32) (ports.EchoEvidence, error) {
	if c.closed {
		panic("speexdsp: Process after Close")
	}
	if len(mic) != frameSize || len(ref) != frameSize {
		panic(fmt.Sprintf("speexdsp: Process frame length mismatch: mic %d, ref %d, want %d",
			len(mic), len(ref), frameSize))
	}
	prevCalibrated := c.align.calibrated
	prevLag := c.align.lag
	prevRefLag := c.align.refLag
	prevShift := c.align.shift
	aligned, realigned := c.align.process(mic, ref)
	if realigned {
		c.engine.Reset()
	}
	if c.evidence != nil && (c.align.calibrated != prevCalibrated || c.align.lag != prevLag ||
		c.align.refLag != prevRefLag || c.align.shift != prevShift || realigned) {
		c.evidence.invalidate()
		c.provisional.invalidate()
		if !c.lagConfirmed && (c.align.refLag != prevRefLag || c.align.shift != prevShift || c.align.calibrated != prevCalibrated) {
			c.confirmSamples = 0
		}
	}
	c.engine.Process(mic, aligned)
	if c.evidence == nil {
		return ports.EchoEvidence{}, nil
	}
	if !c.lagConfirmed {
		c.confirmSamples += len(mic)
		need := c.align.cfg.windowSamples + c.align.cfg.maxLagSamples
		if c.confirmSamples >= need {
			if corr, ready := c.align.anchorCorrelation(); ready && corr >= c.align.cfg.minCorrelation {
				c.lagConfirmed = true
			}
		}
	}
	ev := c.evidence.observe(mic, ref, c.align.refLag+c.outputDelay, c.align.calibrated, c.lagConfirmed)
	ev.Provisional = c.provisional.observe(mic, ref)
	return ev, nil
}

// InvalidateEvidence clears the rolling echo-evidence window and, once
// calibration exists, untrusts the old aligned lag until post-gap data
// confirms it. It never changes alignment, the adaptive filter or suppression.
func (c *Canceller) InvalidateEvidence() {
	if c.closed || c.evidence == nil {
		return
	}
	c.evidence.invalidate()
	c.provisional.invalidate()
	if c.align.calibrated {
		c.lagConfirmed = false
		c.confirmSamples = 0
	}
}

// Reset clears the adaptive filter and calibration history; the current
// alignment stays as the starting point. Echo evidence requires a fresh window.
func (c *Canceller) Reset() {
	if c.closed {
		return
	}
	c.engine.Reset()
	c.align.reset()
	if c.evidence != nil {
		c.evidence.invalidate()
		c.provisional.invalidate()
		c.confirmSamples = 0
	}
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
