package speexdsp

import (
	"math"

	"github.com/lynvael/Lily/internal/voice/ports"
)

// evidenceMinRMS is the minimum clean/reference window RMS for which a
// normalized coherence is reported; below it the window is still supported but
// the coherence value is undefined and reported as zero.
const evidenceMinRMS = 1e-5

// evidenceEstimator computes the per-frame echo evidence on the canceller
// owner goroutine with preallocated buffers. It correlates the cleaned output
// with the raw reference delayed by the measured echo lag plus the output-path
// delay over a short rolling window; an unsupported window (uncalibrated,
// reset, inactive or stale reference, incomplete fill) always reports
// Supported=false.
type evidenceEstimator struct {
	windowSamples     int
	maxDelaySamples   int
	intervalFrames    int
	cleanHist         *sampleHistory
	refHist           *sampleHistory
	cleanBuf          []float32
	refBuf            []float32
	activeSamples     int
	framesSinceUpdate int
	coherence         float64
	supported         bool
	fresh             bool
}

func newEvidenceEstimator(windowMs, intervalMs, rate, frameSize, maxLagSamples, outputDelaySamples int) *evidenceEstimator {
	windowSamples := windowMs * rate / 1000
	if windowSamples < frameSize {
		windowSamples = frameSize
	}
	intervalFrames := intervalMs * rate / (1000 * frameSize)
	if intervalFrames < 1 {
		intervalFrames = 1
	}
	maxDelay := maxLagSamples + outputDelaySamples
	historyCapacity := windowSamples + maxDelay
	return &evidenceEstimator{
		windowSamples:   windowSamples,
		maxDelaySamples: maxDelay,
		intervalFrames:  intervalFrames,
		cleanHist:       newSampleHistory(windowSamples),
		refHist:         newSampleHistory(historyCapacity),
		cleanBuf:        make([]float32, windowSamples),
		refBuf:          make([]float32, historyCapacity),
	}
}

// invalidate drops the current evidence window; a new measurement needs a
// complete continuous window under the new alignment.
func (e *evidenceEstimator) invalidate() {
	e.cleanHist.reset()
	e.refHist.reset()
	e.activeSamples = 0
	e.framesSinceUpdate = 0
	e.coherence = 0
	e.supported = false
	e.fresh = false
}

// observe updates the estimator with one cleaned frame and its raw reference,
// returning the evidence for this frame. delay is the reference-to-cleaned
// output delay in samples (echo lag plus any output-path delay); calibrated
// gates supported evidence because before calibration the lag is only a hint.
// lagConfirmed gates Supported: after a reference gap the old lag stays
// untrusted until post-gap correlation confirms it, while the rolling
// coherence can still be computed for diagnostics (Fresh with Supported false).
func (e *evidenceEstimator) observe(clean, ref []float32, delay int, calibrated, lagConfirmed bool) ports.EchoEvidence {
	refActive := frameRMS(ref) >= ports.EchoRefActiveRMS
	cleanRMS := frameRMS(clean)
	ev := ports.EchoEvidence{
		RefActive:      refActive,
		LagConfirmed:   calibrated && lagConfirmed,
		CleanRMS:       cleanRMS,
		WindowSamples:  e.windowSamples,
		IntervalFrames: e.intervalFrames,
	}
	if !refActive || !calibrated {
		e.invalidate()
		return ev
	}
	delay = clampInt(delay, 0, e.maxDelaySamples)
	e.cleanHist.write(clean)
	e.refHist.write(ref)
	e.activeSamples += len(clean)
	e.framesSinceUpdate++
	e.fresh = false
	required := e.windowSamples + delay
	if e.activeSamples >= required && (e.framesSinceUpdate >= e.intervalFrames || !e.supported) {
		e.framesSinceUpdate = 0
		e.compute(delay)
	}
	ev.Supported = e.supported && lagConfirmed
	ev.Fresh = e.fresh
	ev.Coherence = e.coherence
	return ev
}

func (e *evidenceEstimator) compute(delay int) {
	delay = clampInt(delay, 0, e.maxDelaySamples)
	total := e.windowSamples + delay
	clean := e.cleanBuf
	if e.cleanHist.n < len(clean) || e.refHist.n < total {
		e.supported = false
		e.fresh = false
		e.coherence = 0
		return
	}
	e.cleanHist.copyLast(clean)
	e.refHist.copyLast(e.refBuf[:total])
	// copyLast right-aligns the last total samples; the oldest delay samples
	// precede the clean window and the aligned reference is the first window
	// samples (raw reference delayed by delay).
	ref := e.refBuf[:len(clean)]
	var s, mm, rr float64
	for i := range clean {
		m := float64(clean[i])
		r := float64(ref[i])
		s += m * r
		mm += m * m
		rr += r * r
	}
	e.supported = true
	e.fresh = true
	minEnergy := float64(len(clean)) * evidenceMinRMS * evidenceMinRMS
	if mm <= minEnergy || rr <= minEnergy {
		e.coherence = 0
		return
	}
	coherence := math.Abs(s) / math.Sqrt(mm*rr)
	if coherence > 1 {
		coherence = 1
	}
	e.coherence = coherence
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
