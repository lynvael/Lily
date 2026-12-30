package speexdsp

import (
	"context"
	"fmt"
	"math"

	"github.com/lynvael/Lily/internal/voice/ports"
)

const (
	sparseWindowMs            = 40
	sparseMaxLagMs            = 300
	sparseWindowSamples       = sparseWindowMs * sampleRate / 1000
	sparseMaxLagSamples       = sparseMaxLagMs * sampleRate / 1000
	sparseHistorySamples      = sparseWindowSamples + sparseMaxLagSamples
	sparseHistoryFrames       = sparseHistorySamples / frameSize
	sparseMaxTaps             = 4
	sparsePrimaryMinCorr      = 0.5
	sparseResidualMinCorr     = 0.22
	sparseMinTapGain          = 0.003
	sparseMaxGain             = 1.0
	sparseTapExclusionMs      = 4
	sparseTapExclusionSamples = sparseTapExclusionMs * sampleRate / 1000
	sparseMinEnergyImprove    = 0.02
	sparseMinRefRMS           = 0.001
	sparseRidgePower          = 1e-6

	hybridHandoffAfterMs = 2000
	hybridCrossfadeMs    = 80
	hybridHandoffSamples = hybridHandoffAfterMs * sampleRate / 1000
	hybridFadeSamples    = hybridCrossfadeMs * sampleRate / 1000
	hybridFadeStep       = 1.0 / hybridFadeSamples
)

// HybridFactory creates cancellers that run the progressive sparse predictor
// in parallel with the SpeexDSP branch. Process output follows the sparse
// branch until SpeexDSP has been calibrated for 2 s, then crossfades over
// 80 ms. Stats report Speex only.
type HybridFactory struct {
	speex *Factory
}

var _ ports.EchoCancellerFactory = (*HybridFactory)(nil)

// NewHybridFactory returns a hybrid factory with the tuned SpeexDSP defaults
// and applies opts to the SpeexDSP branch.
func NewHybridFactory(opts ...Option) *HybridFactory {
	return &HybridFactory{speex: NewFactory(opts...)}
}

// New creates one hybrid canceller.
func (f *HybridFactory) New(ctx context.Context, opts ports.EchoOptions) (ports.EchoCanceller, error) {
	inner, err := f.speex.New(ctx, opts)
	if err != nil {
		return nil, err
	}
	return newHybridCanceller(inner, f.speex.cfg.Preprocess), nil
}

type hybridCanceller struct {
	speex            ports.EchoCanceller
	sparse           *sparsePredictor
	hasSparseDelay   bool
	rawMic           [frameSize]float32
	rawRef           [frameSize]float32
	sparseOut        [frameSize]float32
	prevSparse       [frameSize]float32
	hasPrevSparse    bool
	blockIndex       int64
	prevStats        ports.EchoStats
	hasPrevStats     bool
	handoffAnchor    int64
	hasHandoffAnchor bool
	weight           float64
	isClosed         bool
}

var _ ports.EchoCanceller = (*hybridCanceller)(nil)

func newHybridCanceller(inner ports.EchoCanceller, preprocess bool) *hybridCanceller {
	return &hybridCanceller{
		speex:          inner,
		sparse:         newSparsePredictor(),
		hasSparseDelay: preprocess,
	}
}

// Process runs both branches on the raw frame pair. The sparse alignment keeps
// one frame behind when the SpeexDSP preprocessor is attached (its output
// delay is one echo frame).
func (c *hybridCanceller) Process(mic, ref []float32) error {
	if c.isClosed {
		panic("speexdsp: Process after Close")
	}
	if len(mic) != frameSize || len(ref) != frameSize {
		panic(fmt.Sprintf("speexdsp: Process frame length mismatch: mic %d, ref %d, want %d",
			len(mic), len(ref), frameSize))
	}
	copy(c.rawMic[:], mic)
	copy(c.rawRef[:], ref)
	hintLag := -1
	if c.weight >= 1 && c.hasPrevStats && c.prevStats.Calibrated {
		if lag, ok := c.sparse.primaryLagHint(); ok {
			hintLag = lag
		}
	}
	if processor, ok := c.speex.(interface {
		processWithHint(mic, ref []float32, hintLag int) error
	}); ok {
		if err := processor.processWithHint(mic, c.rawRef[:], hintLag); err != nil {
			return err
		}
	} else if err := c.speex.Process(mic, c.rawRef[:]); err != nil {
		return err
	}
	c.sparse.process(c.rawMic[:], c.rawRef[:], c.sparseOut[:])
	c.observeCalibration()
	if c.hasSparseDelay {
		if c.blockIndex > 0 && c.hasPrevSparse {
			c.mixFrame(mic, c.prevSparse[:], (c.blockIndex-1)*int64(frameSize))
		}
		copy(c.prevSparse[:], c.sparseOut[:])
		c.hasPrevSparse = true
	} else {
		c.mixFrame(mic, c.sparseOut[:], c.blockIndex*int64(frameSize))
	}
	c.blockIndex++
	return nil
}

// observeCalibration starts the 2 s handoff timer after calibration or a
// realignment, including when the shift changes on the first calibration.
func (c *hybridCanceller) observeCalibration() {
	stats := c.speex.Stats()
	changed := stats.Calibrated && (!c.hasPrevStats || !c.prevStats.Calibrated ||
		stats.Shift != c.prevStats.Shift || stats.Realignments != c.prevStats.Realignments)
	if changed {
		c.handoffAnchor = (c.blockIndex + 1) * int64(frameSize)
		c.hasHandoffAnchor = true
	}
	c.prevStats = stats
	c.hasPrevStats = true
}

// mixFrame linearly crossfades sparse (weight 0) to SpeexDSP (weight 1) over
// 80 ms on the output content timeline.
func (c *hybridCanceller) mixFrame(mic, sparse []float32, contentBase int64) {
	for i := 0; i < frameSize; i++ {
		target := 0.0
		if c.hasHandoffAnchor && contentBase+int64(i) >= c.handoffAnchor+hybridHandoffSamples {
			target = 1
		}
		if target > c.weight {
			c.weight = math.Min(target, c.weight+hybridFadeStep)
		} else if target < c.weight {
			c.weight = math.Max(target, c.weight-hybridFadeStep)
		}
		mic[i] = float32((1-c.weight)*float64(sparse[i]) + c.weight*float64(mic[i]))
	}
}

// OnReferenceDiscontinuity clears the sparse estimation history without
// resetting SpeexDSP or restarting the handoff timeline.
func (c *hybridCanceller) OnReferenceDiscontinuity() {
	if c.isClosed {
		return
	}
	c.speex.OnReferenceDiscontinuity()
	if clearer, ok := c.speex.(interface{ clearFastCandidate() }); ok {
		clearer.clearFastCandidate()
	}
	c.sparse.clearHistory()
}

// Reset clears the delayed sparse output, estimation history and handoff
// state. Retained calibration re-arms the handoff timer from the reset point.
func (c *hybridCanceller) Reset() {
	if c.isClosed {
		return
	}
	c.speex.Reset()
	c.sparse.clearHistory()
	clear(c.prevSparse[:])
	clear(c.sparseOut[:])
	c.hasPrevSparse = false
	c.weight = 0
	c.blockIndex = 0
	c.prevStats = c.speex.Stats()
	c.hasPrevStats = true
	c.handoffAnchor = 0
	c.hasHandoffAnchor = c.prevStats.Calibrated
}

func (c *hybridCanceller) SetNoiseSuppression(config ports.NoiseSuppression) {
	if c.isClosed {
		return
	}
	c.speex.SetNoiseSuppression(config)
}

func (c *hybridCanceller) Stats() ports.EchoStats {
	return c.speex.Stats()
}

func (c *hybridCanceller) Close() {
	if c.isClosed {
		return
	}
	c.isClosed = true
	c.speex.Close()
}

// sparsePredictor is the causal progressive sparse multitap echo predictor.
// History, scratch and search buffers are preallocated once; process performs
// no allocations.
type sparsePredictor struct {
	rawHist  []float32
	refHist  []float32
	residual []float32
	scratch  estimateScratch
	resDec   []float64
	refDec   []float64
	prefix   []float64

	searchLags      [sparseMaxTaps]int
	searchTaps      int
	searchCalls     int64
	refFrameActive  [sparseHistoryFrames]bool
	refFramePos     int
	refActiveFrames int

	primaryLag    int
	hasPrimaryLag bool
}

func newSparsePredictor() *sparsePredictor {
	const decim = 16
	n := sparseWindowSamples / decim
	base := sparseMaxLagSamples / decim
	return &sparsePredictor{
		rawHist:  make([]float32, 0, sparseHistorySamples),
		refHist:  make([]float32, 0, sparseHistorySamples),
		residual: make([]float32, sparseWindowSamples),
		scratch:  newEstimateScratch(sparseWindowSamples, sparseMaxLagSamples),
		resDec:   make([]float64, n),
		refDec:   make([]float64, base+n),
		prefix:   make([]float64, base+n+1),
	}
}

func (s *sparsePredictor) clearHistory() {
	s.rawHist = s.rawHist[:0]
	s.refHist = s.refHist[:0]
	clear(s.residual)
	s.searchTaps = 0
	clear(s.refFrameActive[:])
	s.refFramePos = 0
	s.refActiveFrames = 0
	s.primaryLag = 0
	s.hasPrimaryLag = false
}

func (s *sparsePredictor) primaryLagHint() (int, bool) {
	return s.primaryLag, s.hasPrimaryLag
}

func appendBoundedHistory(history, frame []float32, capacity int) []float32 {
	if len(frame) >= capacity {
		return append(history[:0], frame[len(frame)-capacity:]...)
	}
	if len(history)+len(frame) > capacity {
		drop := len(history) + len(frame) - capacity
		copy(history, history[drop:])
		history = history[:len(history)-drop]
	}
	return append(history, frame...)
}

func (s *sparsePredictor) noteReference(refFrame []float32) {
	active := frameRMS(refFrame) >= ports.EchoRefActiveRMS
	if s.refFrameActive[s.refFramePos] {
		s.refActiveFrames--
	}
	s.refFrameActive[s.refFramePos] = active
	if active {
		s.refActiveFrames++
	}
	s.refFramePos++
	if s.refFramePos == sparseHistoryFrames {
		s.refFramePos = 0
	}
}

func (s *sparsePredictor) lagExcluded(lag int) bool {
	for i := 0; i < s.searchTaps; i++ {
		d := lag - s.searchLags[i]
		if d < 0 {
			d = -d
		}
		if d <= sparseTapExclusionSamples {
			return true
		}
	}
	return false
}

func (s *sparsePredictor) searchResidual(res, refWin []float32, maxLag int) (int, float64) {
	const decim = 16
	window := len(res)
	n := window / decim
	base := maxLag / decim
	if n < 1 || base < 1 || len(refWin) != window+maxLag {
		return -1, 0
	}
	if base+n > len(s.refDec) || n > len(s.resDec) {
		return -1, 0
	}
	for i := 0; i < n; i++ {
		var sum float64
		off := i * decim
		for k := 0; k < decim; k++ {
			sum += float64(res[off+k])
		}
		s.resDec[i] = sum / float64(decim)
	}
	var resEnergy float64
	for i := 0; i < n; i++ {
		resEnergy += s.resDec[i] * s.resDec[i]
	}
	if resEnergy <= 0 {
		return -1, 0
	}
	refLen := base + n
	for j := 0; j < refLen; j++ {
		var sum float64
		off := j * decim
		for k := 0; k < decim; k++ {
			sum += float64(refWin[off+k])
		}
		s.refDec[j] = sum / float64(decim)
	}
	s.prefix[0] = 0
	for j := 0; j < refLen; j++ {
		s.prefix[j+1] = s.prefix[j] + s.refDec[j]*s.refDec[j]
	}
	bestDec := -1
	bestNCC := -1.0
	for lagDec := 0; lagDec <= base; lagDec++ {
		lagApprox := lagDec * decim
		if s.lagExcluded(lagApprox) {
			continue
		}
		start := base - lagDec
		var dot float64
		for i := 0; i < n; i++ {
			dot += s.resDec[i] * s.refDec[start+i]
		}
		refEnergy := s.prefix[start+n] - s.prefix[start]
		if refEnergy <= 0 {
			continue
		}
		ncc := math.Abs(dot) / math.Sqrt(resEnergy*refEnergy)
		if ncc > bestNCC {
			bestNCC = ncc
			bestDec = lagDec
		}
	}
	if bestDec < 0 || bestNCC <= 0 {
		return -1, 0
	}
	var fullResEnergy float64
	for _, v := range res {
		fullResEnergy += float64(v) * float64(v)
	}
	if fullResEnergy <= 0 {
		return -1, 0
	}
	center := bestDec * decim
	lo := max(0, center-decim)
	hi := min(maxLag, center+decim)
	bestLag := -1
	bestCorr := -1.0
	for lagTry := lo; lagTry <= hi; lagTry++ {
		if s.lagExcluded(lagTry) {
			continue
		}
		var dot, rr float64
		for i := 0; i < window; i++ {
			r := float64(refWin[maxLag+i-lagTry])
			dot += float64(res[i]) * r
			rr += r * r
		}
		if rr <= 0 {
			continue
		}
		corr := math.Abs(dot) / math.Sqrt(fullResEnergy*rr)
		if corr > bestCorr {
			bestCorr = corr
			bestLag = lagTry
		}
	}
	return bestLag, bestCorr
}

// selectTaps searches only the lag range the available history can support
// (a 40 ms window plus growing lag, capped at 300 ms), so startup and
// post-discontinuity taps do not wait for the full 340 ms history. A history
// with no active reference frame cannot produce an estimate, so skip NCC work.
func (s *sparsePredictor) selectTaps() (lags [sparseMaxTaps]int, gains [sparseMaxTaps]float64, n int) {
	histLen := len(s.rawHist)
	if len(s.refHist) < histLen {
		histLen = len(s.refHist)
	}
	if histLen < sparseWindowSamples {
		return lags, gains, 0
	}
	if s.refActiveFrames == 0 {
		return lags, gains, 0
	}
	maxLag := histLen - sparseWindowSamples
	if maxLag > sparseMaxLagSamples {
		maxLag = sparseMaxLagSamples
	}
	if maxLag <= 0 {
		return lags, gains, 0
	}
	s.searchCalls++
	micWin := s.rawHist[len(s.rawHist)-sparseWindowSamples:]
	refWin := s.refHist[len(s.refHist)-(sparseWindowSamples+maxLag):]
	lag0, corr0 := estimateLag(micWin, refWin, maxLag, &s.scratch)
	if corr0 < sparsePrimaryMinCorr {
		return lags, gains, 0
	}
	var refEnergy float64
	for t := 0; t < sparseWindowSamples; t++ {
		r := float64(refWin[maxLag+t-lag0])
		refEnergy += r * r
	}
	if refEnergy < float64(sparseWindowSamples)*sparseMinRefRMS*sparseMinRefRMS {
		return lags, gains, 0
	}
	lags[0] = lag0
	if !jointTapGains(micWin, refWin, maxLag, &lags, 1, &gains) {
		return lags, gains, 0
	}
	n = 1
	prevEnergy := residualEnergy(micWin, refWin, maxLag, &lags, n, &gains)
	for n < sparseMaxTaps {
		for t := 0; t < sparseWindowSamples; t++ {
			y := float64(micWin[t])
			for i := 0; i < n; i++ {
				y -= gains[i] * float64(refWin[maxLag+t-lags[i]])
			}
			s.residual[t] = float32(y)
		}
		s.searchLags = lags
		s.searchTaps = n
		lagNew, corrNew := s.searchResidual(s.residual, refWin, maxLag)
		if lagNew < 0 || corrNew < sparseResidualMinCorr {
			break
		}
		candLags := lags
		candLags[n] = lagNew
		var candGains [sparseMaxTaps]float64
		if !jointTapGains(micWin, refWin, maxLag, &candLags, n+1, &candGains) {
			break
		}
		newEnergy := residualEnergy(micWin, refWin, maxLag, &candLags, n+1, &candGains)
		if newEnergy > prevEnergy*(1-sparseMinEnergyImprove) {
			break
		}
		lags = candLags
		gains = candGains
		n++
		prevEnergy = newEnergy
	}
	return lags, gains, n
}

func jointTapGains(micWin, refWin []float32, maxLag int, lags *[sparseMaxTaps]int, nTaps int, gains *[sparseMaxTaps]float64) bool {
	if nTaps <= 0 || nTaps > sparseMaxTaps {
		return false
	}
	var a [sparseMaxTaps][sparseMaxTaps]float64
	var b [sparseMaxTaps]float64
	var cols [sparseMaxTaps]float64
	for t, m := range micWin {
		for i := 0; i < nTaps; i++ {
			cols[i] = float64(refWin[maxLag+t-lags[i]])
		}
		fm := float64(m)
		for i := 0; i < nTaps; i++ {
			c := cols[i]
			b[i] += c * fm
			for j := i; j < nTaps; j++ {
				a[i][j] += c * cols[j]
			}
		}
	}
	lambda := float64(len(micWin)) * sparseRidgePower
	for i := 0; i < nTaps; i++ {
		for j := 0; j < i; j++ {
			a[i][j] = a[j][i]
		}
		a[i][i] += lambda
	}
	var aug [sparseMaxTaps][sparseMaxTaps + 1]float64
	for i := 0; i < nTaps; i++ {
		for j := 0; j < nTaps; j++ {
			aug[i][j] = a[i][j]
		}
		aug[i][nTaps] = b[i]
	}
	for col := 0; col < nTaps; col++ {
		pivot := col
		for row := col + 1; row < nTaps; row++ {
			if math.Abs(aug[row][col]) > math.Abs(aug[pivot][col]) {
				pivot = row
			}
		}
		if math.Abs(aug[pivot][col]) < 1e-18 {
			return false
		}
		aug[col], aug[pivot] = aug[pivot], aug[col]
		div := aug[col][col]
		for j := col; j <= nTaps; j++ {
			aug[col][j] /= div
		}
		for row := 0; row < nTaps; row++ {
			if row == col {
				continue
			}
			factor := aug[row][col]
			if factor == 0 {
				continue
			}
			for j := col; j <= nTaps; j++ {
				aug[row][j] -= factor * aug[col][j]
			}
		}
	}
	for i := 0; i < nTaps; i++ {
		g := aug[i][nTaps]
		if math.IsNaN(g) || math.IsInf(g, 0) || math.Abs(g) < sparseMinTapGain || math.Abs(g) > sparseMaxGain {
			return false
		}
		gains[i] = g
	}
	return true
}

func residualEnergy(micWin, refWin []float32, maxLag int, lags *[sparseMaxTaps]int, nTaps int, gains *[sparseMaxTaps]float64) float64 {
	var energy float64
	for t, m := range micWin {
		y := float64(m)
		for i := 0; i < nTaps; i++ {
			y -= gains[i] * float64(refWin[maxLag+t-lags[i]])
		}
		energy += y * y
	}
	return energy
}

func (s *sparsePredictor) process(rawFrame, refFrame, out []float32) {
	lags, gains, n := s.selectTaps()
	if n == 0 {
		s.hasPrimaryLag = false
		copy(out, rawFrame)
	} else {
		s.primaryLag = lags[0]
		s.hasPrimaryLag = true
		histLen := len(s.refHist)
		for i := 0; i < frameSize; i++ {
			var y float64
			for k := 0; k < n; k++ {
				idx := histLen + i - lags[k]
				var r float64
				if idx >= histLen {
					j := idx - histLen
					if j >= 0 && j < frameSize {
						r = float64(refFrame[j])
					}
				} else if idx >= 0 {
					r = float64(s.refHist[idx])
				}
				y += gains[k] * r
			}
			out[i] = float32(float64(rawFrame[i]) - y)
		}
	}
	s.rawHist = appendBoundedHistory(s.rawHist, rawFrame, sparseHistorySamples)
	s.refHist = appendBoundedHistory(s.refHist, refFrame, sparseHistorySamples)
	s.noteReference(refFrame)
}
