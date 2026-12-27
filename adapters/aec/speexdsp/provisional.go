package speexdsp

import (
	"math"

	"github.com/lynvael/Lily/internal/voice/ports"
)

// Provisional startup-evidence tuning. These are algorithmic bounds, not gate
// thresholds: the estimator only measures delay-search correlation for
// diagnostics and never changes alignment, filter state or frames.
const (
	provisionalWindowMs          = 100
	provisionalIntervalMs        = 100
	provisionalDecim             = 16
	provisionalStableUpdates     = 3
	provisionalStableToleranceMs = 10
	provisionalPeakSeparationMs  = 5
)

// provisionalEstimator computes observation-only startup evidence on the
// canceller owner goroutine with preallocated buffers: a bounded normalized
// cross-correlation delay search between the cleaned output and the recent raw
// reference. It does not use or change the aligner's calibration result, so it
// can observe the warm-up window before the first calibration and the
// reconvergence window after resets or realignments.
type provisionalEstimator struct {
	windowSamples      int
	intervalFrames     int
	maxDelaySamples    int // acoustic max lag plus preprocessor output delay
	outputDelaySamples int
	stableTolerance    int
	peakSeparation     int
	decim              int

	cleanHist *sampleHistory
	refHist   *sampleHistory
	cleanBuf  []float32
	refBuf    []float32

	micDec []float64
	refDec []float64
	prefix []float64
	coarse []float64

	activeSamples     int
	framesSinceUpdate int
	haveCandidate     bool
	fresh             bool

	coherence        float64
	lagSamples       int // acoustic reference-to-mic delay
	secondCoherence  float64
	secondLagSamples int
	maxLagSamples    int
	stable           bool
	recentLags       [provisionalStableUpdates]int
	recentPos        int
	recentCount      int
}

func newProvisionalEstimator(windowMs, intervalMs, rate, frameSize, maxLagSamples, outputDelaySamples int) *provisionalEstimator {
	decim := provisionalDecim
	windowSamples := windowMs * rate / 1000
	if windowSamples < frameSize {
		windowSamples = frameSize
	}
	windowSamples -= windowSamples % decim
	if windowSamples < decim*64 {
		windowSamples = decim * 64
	}
	intervalFrames := intervalMs * rate / (1000 * frameSize)
	if intervalFrames < 1 {
		intervalFrames = 1
	}
	maxDelay := maxLagSamples + outputDelaySamples
	maxDelay -= maxDelay % decim
	historySamples := windowSamples + maxDelay
	n := windowSamples / decim
	base := maxDelay / decim
	return &provisionalEstimator{
		windowSamples:      windowSamples,
		intervalFrames:     intervalFrames,
		maxDelaySamples:    maxDelay,
		outputDelaySamples: outputDelaySamples,
		stableTolerance:    provisionalStableToleranceMs * rate / 1000,
		peakSeparation:     provisionalPeakSeparationMs * rate / 1000,
		decim:              decim,
		cleanHist:          newSampleHistory(windowSamples),
		refHist:            newSampleHistory(historySamples),
		cleanBuf:           make([]float32, windowSamples),
		refBuf:             make([]float32, historySamples),
		micDec:             make([]float64, n),
		refDec:             make([]float64, base+n),
		prefix:             make([]float64, base+n+1),
		coarse:             make([]float64, base+1),
	}
}

// invalidate drops the provisional window and candidate history; a new
// candidate needs a complete continuous active window again.
func (e *provisionalEstimator) invalidate() {
	e.cleanHist.reset()
	e.refHist.reset()
	e.activeSamples = 0
	e.framesSinceUpdate = 0
	e.haveCandidate = false
	e.fresh = false
	e.coherence = 0
	e.lagSamples = 0
	e.secondCoherence = 0
	e.secondLagSamples = 0
	e.maxLagSamples = 0
	e.stable = false
	e.recentPos = 0
	e.recentCount = 0
	clear(e.recentLags[:])
}

// observe updates the provisional estimator with one cleaned frame and its raw
// reference. Inactive reference frames clear the rolling window; fresh
// candidates are computed at the configured cadence (and once as soon as a
// complete active window with a full output delay is available).
func (e *provisionalEstimator) observe(clean, ref []float32) ports.ProvisionalEchoEvidence {
	refActive := frameRMS(ref) >= ports.EchoRefActiveRMS
	p := ports.ProvisionalEchoEvidence{
		RefActive:      refActive,
		WindowSamples:  e.windowSamples,
		IntervalFrames: e.intervalFrames,
	}
	if !refActive {
		e.invalidate()
		return p
	}
	e.cleanHist.write(clean)
	e.refHist.write(ref)
	e.activeSamples = min(e.activeSamples+len(clean), e.windowSamples+e.maxDelaySamples)
	e.framesSinceUpdate++
	e.fresh = false
	maxSearch := e.activeSamples - e.windowSamples
	if maxSearch < 0 {
		maxSearch = 0
	}
	if maxSearch > e.maxDelaySamples {
		maxSearch = e.maxDelaySamples
	}
	// The first eligible candidate appears once active history covers the
	// window plus the preprocessor output delay; maxSearch then equals
	// outputDelay, so only acoustic lag 0 is searched (MaxLagSamples == 0).
	// Wider acoustic delays become searchable as active history grows.
	if e.activeSamples >= e.windowSamples+e.outputDelaySamples &&
		(e.framesSinceUpdate >= e.intervalFrames || !e.haveCandidate) {
		e.framesSinceUpdate = 0
		e.compute(maxSearch)
	}
	p.Fresh = e.fresh
	p.Coherence = e.coherence
	p.LagSamples = e.lagSamples
	p.LagStable = e.stable
	p.SecondPeakCoherence = e.secondCoherence
	p.SecondPeakLagSamples = e.secondLagSamples
	p.MaxLagSamples = e.maxLagSamples
	return p
}

func (e *provisionalEstimator) compute(maxSearch int) {
	e.haveCandidate = true
	e.fresh = false
	e.maxLagSamples = max(0, maxSearch-e.outputDelaySamples)
	if !e.search(maxSearch) {
		// A failed search (negligible window energy or no admissible
		// reference candidate) is unavailable, not a zero-coherence candidate.
		e.coherence = 0
		e.lagSamples = 0
		e.secondCoherence = 0
		e.secondLagSamples = 0
		e.maxLagSamples = 0
		e.stable = false
		e.recentPos = 0
		e.recentCount = 0
		return
	}
	e.fresh = true
}

// search computes the best delayed correlation over acoustic delays up to
// maxSearch-outputDelay. It returns false when the window has no usable energy
// or no admissible reference candidate.
func (e *provisionalEstimator) search(maxSearch int) bool {
	window := e.windowSamples
	decim := e.decim
	n := window / decim
	full := e.maxDelaySamples
	baseFull := full / decim
	e.cleanHist.copyLast(e.cleanBuf)
	e.refHist.copyLast(e.refBuf)

	var cleanEnergy float64
	for _, v := range e.cleanBuf {
		cleanEnergy += float64(v) * float64(v)
	}
	minEnergy := float64(window) * evidenceMinRMS * evidenceMinRMS
	if cleanEnergy <= minEnergy {
		return false
	}
	// Block means low-pass before decimation: picking every decim-th sample
	// would only correlate delays on the decimation grid and miss off-grid
	// offsets; averaging each block keeps a strong coarse peak for any
	// fractional delay, and the full-rate refine recovers the exact lag.
	var micEnergy float64
	for i := 0; i < n; i++ {
		base := i * decim
		var sum float64
		for k := 0; k < decim; k++ {
			sum += float64(e.cleanBuf[base+k])
		}
		v := sum / float64(decim)
		e.micDec[i] = v
		micEnergy += v * v
	}
	refLen := (window + full) / decim
	for j := 0; j < refLen; j++ {
		base := j * decim
		var sum float64
		for k := 0; k < decim; k++ {
			sum += float64(e.refBuf[base+k])
		}
		e.refDec[j] = sum / float64(decim)
	}
	e.prefix[0] = 0
	for j := 0; j < refLen; j++ {
		e.prefix[j+1] = e.prefix[j] + e.refDec[j]*e.refDec[j]
	}
	if micEnergy <= 0 {
		return false
	}
	maxLagDec := min(maxSearch/decim, baseFull)
	bestDec, bestNCC := -1, -1.0
	for lagDec := 0; lagDec <= maxLagDec; lagDec++ {
		start := baseFull - lagDec
		var s float64
		for i := 0; i < n; i++ {
			s += e.micDec[i] * e.refDec[start+i]
		}
		refEnergy := e.prefix[start+n] - e.prefix[start]
		ncc := 0.0
		if refEnergy > 0 {
			ncc = math.Abs(s) / math.Sqrt(micEnergy*refEnergy)
		}
		e.coarse[lagDec] = ncc
		if ncc > bestNCC {
			bestNCC = ncc
			bestDec = lagDec
		}
	}
	if bestDec < 0 || bestNCC <= 0 {
		return false
	}
	bestLag, bestCorr := e.refine(bestDec, maxSearch, cleanEnergy, minEnergy)
	if bestCorr <= 0 {
		return false
	}

	secondDec := 0
	secondNCC := -1.0
	sepDec := max(1, e.peakSeparation/decim)
	for lagDec := 0; lagDec <= maxLagDec; lagDec++ {
		if absInt(lagDec-bestDec) < sepDec {
			continue
		}
		if e.coarse[lagDec] > secondNCC {
			secondNCC = e.coarse[lagDec]
			secondDec = lagDec
		}
	}
	secondLag, secondCorr := 0, 0.0
	if secondNCC > 0 {
		secondLag, secondCorr = e.refine(secondDec, maxSearch, cleanEnergy, minEnergy)
		if absInt(secondLag-bestLag) < e.peakSeparation {
			secondLag, secondCorr = 0, 0
		}
	}

	e.coherence = min(bestCorr, 1)
	e.lagSamples = clampInt(bestLag-e.outputDelaySamples, 0, e.maxLagSamples)
	e.secondCoherence = min(secondCorr, 1)
	e.secondLagSamples = 0
	if secondCorr > 0 {
		e.secondLagSamples = clampInt(secondLag-e.outputDelaySamples, 0, e.maxLagSamples)
	}
	e.recordLagStability(e.lagSamples)
	return true
}

// refine re-evaluates the full-rate normalized correlation around a coarse
// decimated peak candidate.
func (e *provisionalEstimator) refine(coarseDec, maxSearch int, cleanEnergy, minEnergy float64) (int, float64) {
	center := coarseDec * e.decim
	lo := max(0, center-e.decim)
	hi := min(maxSearch, center+e.decim)
	window := e.windowSamples
	full := e.maxDelaySamples
	bestLag, bestCorr := center, -1.0
	for lag := lo; lag <= hi; lag++ {
		var s, rr float64
		for i := 0; i < window; i++ {
			m := float64(e.cleanBuf[i])
			r := float64(e.refBuf[full+i-lag])
			s += m * r
			rr += r * r
		}
		if rr <= minEnergy {
			continue
		}
		corr := math.Abs(s) / math.Sqrt(cleanEnergy*rr)
		if corr > bestCorr {
			bestCorr = corr
			bestLag = lag
		}
	}
	if bestCorr < 0 {
		return center, 0
	}
	return bestLag, bestCorr
}

func (e *provisionalEstimator) recordLagStability(lag int) {
	e.recentLags[e.recentPos] = lag
	e.recentPos = (e.recentPos + 1) % provisionalStableUpdates
	if e.recentCount < provisionalStableUpdates {
		e.recentCount++
	}
	if e.recentCount < provisionalStableUpdates {
		e.stable = false
		return
	}
	lo, hi := e.recentLags[0], e.recentLags[0]
	for _, v := range e.recentLags[1:] {
		lo = min(lo, v)
		hi = max(hi, v)
	}
	e.stable = hi-lo <= e.stableTolerance
}
