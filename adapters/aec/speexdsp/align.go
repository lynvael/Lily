package speexdsp

import (
	"math"
	"time"

	"github.com/lynvael/Lily/internal/voice/ports"
)

// Alignment defaults, in time units (converted to samples by the rate).
const (
	defaultMaxLag        = 300 * time.Millisecond
	defaultCalibWindow   = time.Second
	defaultCalibInterval = 10 * time.Second
	defaultCalibRetry    = time.Second
	defaultRealignDelta  = 10 * time.Millisecond
	defaultMinCorr       = 0.2
	// defaultCorrMargin is the NCC improvement over the currently anchored
	// lag required before a re-calibration moves the shift and resets the
	// adaptive filter. Speech pitch side lobes and reference buffer timing
	// jitter produce near-equal peaks ~10 ms apart; without this margin the
	// alignment flips between them and every flip wipes the converged filter.
	defaultCorrMargin = 0.1
	// refActiveRMS is the far-end frame level (-80 dBFS) above which a frame
	// counts as playback activity for calibration pacing.
	refActiveRMS = ports.EchoRefActiveRMS

	// Fast recovery validates an earlier-than-shift Sparse hint over three
	// non-overlapping 40 ms active blocks, then checks both lags on one fresh
	// 160 ms window without running a full lag search.
	fastEarlyMarginMs  = 2
	fastBlockMs        = 40
	fastRequiredBlocks = 3
	fastFinalWindowMs  = 160
	fastLagStabilityMs = 1
	fastMinNCC         = 0.5
)

// alignConfig is the sample-domain alignment configuration.
type alignConfig struct {
	rate             int
	frameSize        int
	guardSamples     int
	maxLagSamples    int
	windowSamples    int
	minInterval      int // active far-end samples between attempts once calibrated
	retryInterval    int // active far-end samples between attempts otherwise
	deviationSamples int // minimum shift change that triggers a realignment
	minCorrelation   float64
	corrMargin       float64
	refActiveRMS     float64
	minOffsetSamples int // comfortable echo offset inside the filter
	maxOffsetSamples int
}

func defaultAlignConfig(rate, frameSize, guardSamples, filterSamples int) alignConfig {
	samples := func(d time.Duration) int { return int(int64(d) * int64(rate) / int64(time.Second)) }
	if filterSamples < frameSize {
		filterSamples = frameSize
	}
	cfg := alignConfig{
		rate:             rate,
		frameSize:        frameSize,
		guardSamples:     guardSamples,
		maxLagSamples:    samples(defaultMaxLag),
		windowSamples:    samples(defaultCalibWindow),
		minInterval:      samples(defaultCalibInterval),
		retryInterval:    samples(defaultCalibRetry),
		deviationSamples: samples(defaultRealignDelta),
		minCorrelation:   defaultMinCorr,
		corrMargin:       defaultCorrMargin,
		refActiveRMS:     refActiveRMS,
	}
	// A covered echo sits at least guard samples inside the filter (early
	// tolerance) and leaves the rest of the span for the echo-path tail;
	// offsets never reach the end of the FIR span.
	limit := filterSamples - 1
	cfg.minOffsetSamples = min(guardSamples, limit)
	cfg.maxOffsetSamples = min(2*guardSamples, limit)
	// The coarse NCC search decimates by 4 samples per lag step and the
	// aligned reference needs one frame plus the maximum lag of history.
	const decim = 4
	cfg.maxLagSamples -= cfg.maxLagSamples % decim
	if cfg.maxLagSamples < decim {
		cfg.maxLagSamples = decim
	}
	if cfg.windowSamples < frameSize {
		cfg.windowSamples = frameSize
	}
	return cfg
}

// sampleHistory is a fixed-capacity ring of the most recent samples.
type sampleHistory struct {
	buf []float32
	pos int // next write index
	n   int // valid samples (<= len(buf))
}

func newSampleHistory(capacity int) *sampleHistory {
	if capacity < 1 {
		capacity = 1
	}
	return &sampleHistory{buf: make([]float32, capacity)}
}

func (h *sampleHistory) write(p []float32) {
	if len(p) >= len(h.buf) {
		copy(h.buf, p[len(p)-len(h.buf):])
		h.pos = 0
		h.n = len(h.buf)
		return
	}
	first := copy(h.buf[h.pos:], p)
	if first < len(p) {
		copy(h.buf, p[first:])
	}
	h.pos = (h.pos + len(p)) % len(h.buf)
	h.n = min(h.n+len(p), len(h.buf))
}

// copyLast copies the last min(len(dst), available) samples into the end of
// dst, oldest first, zero-padding any leading missing history.
func (h *sampleHistory) copyLast(dst []float32) {
	if len(dst) == 0 {
		return
	}
	take := min(h.n, len(dst))
	pad := len(dst) - take
	clear(dst[:pad])
	if take == 0 {
		return
	}
	start := (h.pos - take + len(h.buf)) % len(h.buf)
	copied := copy(dst[pad:], h.buf[start:min(start+take, len(h.buf))])
	if copied < take {
		copy(dst[pad+copied:], h.buf)
	}
}

// copyAges copies len(dst) samples oldest-first ending at age newestAge
// (0 is the most recent sample) and reports whether the history holds them.
func (h *sampleHistory) copyAges(dst []float32, newestAge int) bool {
	n := len(dst)
	if n == 0 {
		return true
	}
	if newestAge < 0 || n+newestAge > h.n {
		return false
	}
	capN := len(h.buf)
	oldestAge := newestAge + n - 1
	start := ((h.pos-1-oldestAge)%capN + capN) % capN
	copied := copy(dst, h.buf[start:min(start+n, capN)])
	if copied < n {
		copy(dst[copied:], h.buf)
	}
	return true
}

// aligner estimates the reference-to-mic delay and delays the raw reference
// by shift = lag - guard before it reaches the adaptive filter, so the echo
// sits guard samples inside the filter span. The first calibration recenters
// the shift so the converged filter has the full filter-span tail budget. A
// later re-calibration keeps the anchored shift while the measured lag stays
// in the covered offset window [guard, 2*guard] inside the filter; only a
// measurement outside that window with a clear correlation improvement over
// the anchored lag changes the shift and reports a realignment so the owner
// can reset the adaptive filter.
type aligner struct {
	cfg       alignConfig
	micHist   *sampleHistory
	refHist   *sampleHistory
	micWindow []float32
	refWindow []float32
	aligned   []float32
	scratch   estimateScratch

	totalSamples int
	sinceAttempt int // active far-end samples since the last attempt

	lag          int
	shift        int
	refLag       int     // anchored lag the current shift/filter is aligned to
	refCorr      float64 // best correlation observed at refLag
	correlation  float64
	calibrated   bool
	realignments int

	fastLag                int
	fastAnchorLag          int
	fastBlocks             int
	fastFinal              bool
	fastPending            int
	fastMicEnergy          float64
	fastCandDot            float64
	fastCandEnergy         float64
	fastAnchorDot          float64
	fastAnchorEnergy       float64
	fastRefCand            []float32
	fastRefAnchor          []float32
	fastEarlyMarginSamples int
	fastBlockSamples       int
	fastFinalSamples       int
	fastStabilitySamples   int

	// A fast realign bypasses the full-window calibration, so schedule the
	// next full check only after the capture history holds fresh samples.
	awaitingFreshWindow bool
	freshSamples        int
}

func newAligner(cfg alignConfig, hintSamples int) *aligner {
	maxLag := cfg.maxLagSamples
	hint := min(max(hintSamples, 0), maxLag)
	shift := min(max(hint-cfg.guardSamples, 0), maxLag)
	fastRef := make([]float32, 2*cfg.frameSize)
	samplesMs := func(ms int) int { return int(int64(ms) * int64(cfg.rate) / 1000) }
	return &aligner{
		cfg:                    cfg,
		micHist:                newSampleHistory(cfg.windowSamples),
		refHist:                newSampleHistory(cfg.windowSamples + cfg.maxLagSamples),
		micWindow:              make([]float32, cfg.windowSamples),
		refWindow:              make([]float32, cfg.windowSamples+cfg.maxLagSamples),
		aligned:                make([]float32, cfg.frameSize),
		scratch:                newEstimateScratch(cfg.windowSamples, cfg.maxLagSamples),
		lag:                    hint,
		shift:                  shift,
		refLag:                 hint,
		fastLag:                -1,
		fastRefCand:            fastRef[:cfg.frameSize],
		fastRefAnchor:          fastRef[cfg.frameSize:],
		fastEarlyMarginSamples: samplesMs(fastEarlyMarginMs),
		fastBlockSamples:       samplesMs(fastBlockMs),
		fastFinalSamples:       samplesMs(fastFinalWindowMs),
		fastStabilitySamples:   samplesMs(fastLagStabilityMs),
	}
}

// process records one raw frame pair, attempts calibration when due and
// returns the aligned reference frame for the adaptive filter. realigned is
// true when the reference shift changed, so the filter must be reset.
func (a *aligner) process(mic, ref []float32) (aligned []float32, realigned bool) {
	return a.processWithHint(mic, ref, -1)
}

func (a *aligner) processWithHint(mic, ref []float32, hintLag int) (aligned []float32, realigned bool) {
	a.micHist.write(mic)
	a.refHist.write(ref)
	a.totalSamples += len(mic)
	if a.awaitingFreshWindow {
		a.freshSamples += len(mic)
	}
	active := frameRMS(ref) >= a.cfg.refActiveRMS
	if active {
		a.sinceAttempt += len(ref)
	}
	threshold := a.cfg.retryInterval
	if a.calibrated {
		threshold = a.cfg.minInterval
	}
	freshReady := !a.awaitingFreshWindow || a.freshSamples >= a.cfg.windowSamples
	switch {
	case freshReady && a.sinceAttempt >= threshold && a.totalSamples >= a.cfg.windowSamples+a.cfg.maxLagSamples:
		a.sinceAttempt = 0
		a.awaitingFreshWindow = false
		a.freshSamples = 0
		a.clearFastCandidate()
		realigned = a.calibrate()
	case a.calibrated:
		realigned = a.tryFastRecovery(mic, active, hintLag)
	default:
		a.clearFastCandidate()
	}
	a.fillAligned()
	return a.aligned, realigned
}

func (a *aligner) clearFastCandidate() {
	a.fastLag = -1
	a.fastAnchorLag = 0
	a.fastBlocks = 0
	a.fastFinal = false
	a.resetFastWindow()
}

func (a *aligner) resetFastWindow() {
	a.fastPending = 0
	a.fastMicEnergy = 0
	a.fastCandDot = 0
	a.fastCandEnergy = 0
	a.fastAnchorDot = 0
	a.fastAnchorEnergy = 0
}

func (a *aligner) fastNCC(micEnergy, refEnergy, dot float64) float64 {
	if micEnergy <= 0 || refEnergy <= 0 {
		return 0
	}
	return math.Abs(dot) / math.Sqrt(micEnergy*refEnergy)
}

func (a *aligner) fastWindowValid(samples int) bool {
	if samples <= 0 || a.fastMicEnergy <= 0 {
		return false
	}
	if math.Sqrt(a.fastCandEnergy/float64(samples)) < a.cfg.refActiveRMS {
		return false
	}
	candNCC := a.fastNCC(a.fastMicEnergy, a.fastCandEnergy, a.fastCandDot)
	anchorNCC := a.fastNCC(a.fastMicEnergy, a.fastAnchorEnergy, a.fastAnchorDot)
	if candNCC < fastMinNCC {
		return false
	}
	return candNCC >= anchorNCC+a.cfg.corrMargin
}

func (a *aligner) tryFastRecovery(mic []float32, active bool, hintLag int) bool {
	if !active || hintLag < 0 || hintLag > a.cfg.maxLagSamples {
		if a.fastLag >= 0 {
			a.clearFastCandidate()
		}
		return false
	}
	if a.shift-hintLag < a.fastEarlyMarginSamples {
		if a.fastLag >= 0 {
			a.clearFastCandidate()
		}
		return false
	}
	if a.fastLag < 0 {
		candidateShift := min(max(hintLag-a.cfg.guardSamples, 0), a.cfg.maxLagSamples)
		if absInt(candidateShift-a.shift) < a.cfg.deviationSamples {
			return false
		}
		a.clearFastCandidate()
		a.fastLag = hintLag
		a.fastAnchorLag = min(max(a.refLag, 0), a.cfg.maxLagSamples)
	} else if absInt(hintLag-a.fastLag) > a.fastStabilitySamples {
		a.clearFastCandidate()
		return false
	}
	return a.accumulateFast(mic)
}

func (a *aligner) accumulateFast(mic []float32) bool {
	if !a.refHist.copyAges(a.fastRefCand, a.fastLag) ||
		!a.refHist.copyAges(a.fastRefAnchor, a.fastAnchorLag) {
		a.clearFastCandidate()
		return false
	}
	var micEnergy, candDot, candEnergy, anchorDot, anchorEnergy float64
	for i, m := range mic {
		fm := float64(m)
		c := float64(a.fastRefCand[i])
		anchor := float64(a.fastRefAnchor[i])
		micEnergy += fm * fm
		candDot += fm * c
		candEnergy += c * c
		anchorDot += fm * anchor
		anchorEnergy += anchor * anchor
	}
	a.fastMicEnergy += micEnergy
	a.fastCandDot += candDot
	a.fastCandEnergy += candEnergy
	a.fastAnchorDot += anchorDot
	a.fastAnchorEnergy += anchorEnergy
	a.fastPending += len(mic)

	windowSamples := a.fastBlockSamples
	if a.fastFinal {
		windowSamples = a.fastFinalSamples
	}
	if a.fastPending < windowSamples {
		return false
	}
	if a.fastFinal {
		return a.finishFastFinal(windowSamples)
	}
	return a.finishFastBlock(windowSamples)
}

func (a *aligner) finishFastBlock(samples int) bool {
	if !a.fastWindowValid(samples) {
		a.clearFastCandidate()
		return false
	}
	a.fastBlocks++
	a.resetFastWindow()
	if a.fastBlocks >= fastRequiredBlocks {
		a.fastFinal = true
	}
	return false
}

func (a *aligner) finishFastFinal(samples int) bool {
	if !a.fastWindowValid(samples) {
		a.clearFastCandidate()
		return false
	}
	candidateShift := min(max(a.fastLag-a.cfg.guardSamples, 0), a.cfg.maxLagSamples)
	if absInt(candidateShift-a.shift) < a.cfg.deviationSamples {
		a.clearFastCandidate()
		return false
	}
	candNCC := a.fastNCC(a.fastMicEnergy, a.fastCandEnergy, a.fastCandDot)
	a.lag = a.fastLag
	a.correlation = candNCC
	a.shift = candidateShift
	a.refLag = a.fastLag
	a.refCorr = candNCC
	a.realignments++
	a.awaitingFreshWindow = true
	a.freshSamples = 0
	a.clearFastCandidate()
	return true
}

// covered reports whether lag lands the echo inside the comfortable offset
// window of the filter under the current shift. Inside that window the
// adaptive filter already covers the echo, so moving the shift (and wiping
// the filter) would only create a reconvergence leak.
func (a *aligner) covered(lag int) bool {
	offset := lag - a.shift
	return offset >= a.cfg.minOffsetSamples && offset <= a.cfg.maxOffsetSamples
}

// The first calibration recenters the shift (lag - guard), keeping a shift
// within deviationSamples of the hint; one reset there is expected and leaves
// the filter centered with the full span for the echo-path tail. A
// re-calibration keeps the shift while the measurement is covered by the
// current alignment; outside the covered window it only moves the shift when
// the candidate correlates clearly better than the anchored lag. Failed
// attempts retry after retryInterval of active far-end; once calibrated,
// attempts run every minInterval of active far-end.
func (a *aligner) calibrate() bool {
	a.micHist.copyLast(a.micWindow)
	a.refHist.copyLast(a.refWindow)
	lag, corr := estimateLag(a.micWindow, a.refWindow, a.cfg.maxLagSamples, &a.scratch)
	if corr < a.cfg.minCorrelation {
		return false
	}
	lag = min(max(lag, 0), a.cfg.maxLagSamples)
	shift := min(max(lag-a.cfg.guardSamples, 0), a.cfg.maxLagSamples)
	first := !a.calibrated
	a.lag = lag
	a.correlation = corr
	a.calibrated = true
	if !first && a.covered(lag) {
		a.anchor(lag, corr)
		return false
	}
	if absInt(shift-a.shift) < a.cfg.deviationSamples {
		a.anchor(lag, corr)
		return false
	}
	if !first {
		anchorLag := min(max(a.refLag, 0), a.cfg.maxLagSamples)
		anchorCorr := correlationAt(a.micWindow, a.refWindow, a.cfg.maxLagSamples, anchorLag)
		if corr < anchorCorr+a.cfg.corrMargin {
			return false
		}
	}
	a.shift = shift
	a.refLag = lag
	a.refCorr = corr
	a.realignments++
	return true
}

// anchor records the best observed correlation for the lag currently served
// by the existing shift, used as the baseline for realignment decisions.
func (a *aligner) anchor(lag int, corr float64) {
	if a.refCorr == 0 || corr >= a.refCorr {
		a.refLag = lag
		a.refCorr = corr
	}
}

// correlationAt returns the absolute normalized cross-correlation between mic
// and ref at one lag, using the same window layout as estimateLag.
func correlationAt(mic, ref []float32, maxLag, lag int) float64 {
	window := len(mic)
	if lag < 0 || lag > maxLag || len(ref) != window+maxLag {
		return 0
	}
	var s, mm, rr float64
	for i := range window {
		m := float64(mic[i])
		r := float64(ref[maxLag+i-lag])
		s += m * r
		mm += m * m
		rr += r * r
	}
	if mm <= 0 || rr <= 0 {
		return 0
	}
	return math.Abs(s) / math.Sqrt(mm*rr)
}

func (a *aligner) fillAligned() {
	buf := a.refHist.buf
	capN := len(buf)
	pos := a.refHist.pos
	n := a.refHist.n
	frame := a.cfg.frameSize
	shift := a.shift
	for k := range frame {
		age := frame - 1 - k + shift
		if age >= n {
			a.aligned[k] = 0
			continue
		}
		idx := pos - 1 - age
		if idx < 0 {
			idx += capN
		}
		a.aligned[k] = buf[idx]
	}
}

// reset drops the sample history and calibration pacing while keeping the
// current alignment and counters as a starting point.
func (a *aligner) reset() {
	a.micHist.pos, a.micHist.n = 0, 0
	a.refHist.pos, a.refHist.n = 0, 0
	a.totalSamples = 0
	a.sinceAttempt = 0
	a.awaitingFreshWindow = false
	a.freshSamples = 0
	a.clearFastCandidate()
}

func (a *aligner) stats() (lag, shift time.Duration, corr float64, calibrated bool, realignments int) {
	return samplesToDuration(a.lag, a.cfg.rate), samplesToDuration(a.shift, a.cfg.rate),
		a.correlation, a.calibrated, a.realignments
}

func samplesToDuration(samples, rate int) time.Duration {
	if rate <= 0 {
		return 0
	}
	return time.Duration(int64(samples) * int64(time.Second) / int64(rate))
}

func frameRMS(frame []float32) float64 {
	if len(frame) == 0 {
		return 0
	}
	var sum float64
	for _, s := range frame {
		sum += float64(s) * float64(s)
	}
	return math.Sqrt(sum / float64(len(frame)))
}

// estimateScratch holds the reusable buffers for one estimateLag call.
type estimateScratch struct {
	micDec []float64
	refDec []float64
	prefix []float64
}

func newEstimateScratch(window, maxLag int) estimateScratch {
	const decim = 4
	n := window / decim
	base := maxLag / decim
	return estimateScratch{
		micDec: make([]float64, n),
		refDec: make([]float64, base+n),
		prefix: make([]float64, base+n+1),
	}
}

func scratchBuffer(buf *[]float64, n int) []float64 {
	if cap(*buf) < n {
		*buf = make([]float64, n)
	} else {
		*buf = (*buf)[:n]
	}
	return *buf
}

// estimateLag finds the delay lag in [0, maxLag] that maximizes the absolute
// normalized cross-correlation between mic[i] and ref[maxLag+i-lag]: mic has
// window samples, ref has window+maxLag samples and ends at the same time as
// mic. A coarse 4x decimated pass is refined at full rate around its peak.
// scratch reuses the decimated buffers across calls; nil allocates them once.
func estimateLag(mic, ref []float32, maxLag int, scratch *estimateScratch) (lag int, corr float64) {
	const decim = 4
	window := len(mic)
	if window < decim*64 || maxLag <= 0 || len(ref) != window+maxLag {
		return 0, 0
	}
	n := window / decim
	base := maxLag / decim
	if base < 1 || n < 1 {
		return 0, 0
	}
	if scratch == nil {
		scratch = &estimateScratch{}
	}

	micDec := scratchBuffer(&scratch.micDec, n)
	var micEnergy float64
	for i := range micDec {
		v := float64(mic[i*decim])
		micDec[i] = v
		micEnergy += v * v
	}
	if micEnergy <= 0 {
		return 0, 0
	}
	refDec := scratchBuffer(&scratch.refDec, base+n)
	for j := range refDec {
		refDec[j] = float64(ref[j*decim])
	}
	prefix := scratchBuffer(&scratch.prefix, len(refDec)+1)
	prefix[0] = 0
	for j, v := range refDec {
		prefix[j+1] = prefix[j] + v*v
	}

	bestLagDec, bestNCC := 0, -1.0
	for lagDec := 0; lagDec <= base; lagDec++ {
		start := base - lagDec
		var s float64
		for i, m := range micDec {
			s += m * refDec[start+i]
		}
		refEnergy := prefix[start+n] - prefix[start]
		if refEnergy <= 0 {
			continue
		}
		ncc := math.Abs(s) / math.Sqrt(micEnergy*refEnergy)
		if ncc > bestNCC {
			bestNCC = ncc
			bestLagDec = lagDec
		}
	}
	if bestLagDec == 0 && bestNCC < 0 {
		return 0, 0
	}

	coarse := bestLagDec * decim
	lagMin := max(0, coarse-2*decim)
	lagMax := min(maxLag, coarse+2*decim)
	bestLag, bestCorr := coarse, -1.0
	for lagTry := lagMin; lagTry <= lagMax; lagTry++ {
		var s, mm, rr float64
		for i := 0; i < window; i++ {
			m := float64(mic[i])
			r := float64(ref[maxLag+i-lagTry])
			s += m * r
			mm += m * m
			rr += r * r
		}
		if mm <= 0 || rr <= 0 {
			continue
		}
		ncc := math.Abs(s) / math.Sqrt(mm*rr)
		if ncc > bestCorr {
			bestCorr = ncc
			bestLag = lagTry
		}
	}
	if bestCorr < 0 {
		return coarse, bestNCC
	}
	return bestLag, bestCorr
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
