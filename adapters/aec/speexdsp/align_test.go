package speexdsp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEstimateLag(t *testing.T) {
	const (
		window = sampleRate
		maxLag = 300 * sampleRate / 1000
	)
	ref := loopClip(speechLike(2*sampleRate, 7), window+maxLag, 0.4)
	noise := whiteNoise(window, 0.004, 11)

	tests := []struct {
		name    string
		lag     int
		invert  bool
		wantLag int
		minCorr float64
	}{
		{name: "zero delay", lag: 0, wantLag: 0, minCorr: 0.9},
		{name: "short delay 5 ms", lag: msToSamples(5), wantLag: msToSamples(5), minCorr: 0.9},
		{name: "typical delay 48 ms", lag: msToSamples(48), wantLag: msToSamples(48), minCorr: 0.9},
		{name: "long delay 150 ms", lag: msToSamples(150), wantLag: msToSamples(150), minCorr: 0.9},
		{name: "near search limit 290 ms", lag: msToSamples(290), wantLag: msToSamples(290), minCorr: 0.9},
		{name: "inverted polarity", lag: msToSamples(48), invert: true, wantLag: msToSamples(48), minCorr: 0.9},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mic := make([]float32, window)
			for i := range mic {
				v := 0.25 * float64(ref[maxLag+i-tc.lag])
				if tc.invert {
					v = -v
				}
				mic[i] = float32(v) + noise[i]
			}
			lag, corr := estimateLag(mic, ref, maxLag, nil)
			t.Logf("lag %d samples (%.2f ms), corr %.3f", lag, float64(lag)*1000/sampleRate, corr)
			require.InDelta(t, tc.wantLag, lag, 2)
			require.GreaterOrEqual(t, corr, tc.minCorr)
		})
	}

	t.Run("invalid inputs", func(t *testing.T) {
		zeros := make([]float32, window)
		short := make([]float32, 40)
		require.Equal(t, 0, func() int { l, _ := estimateLag(zeros, ref, maxLag, nil); return l }())
		lag, corr := estimateLag(zeros, ref, maxLag, nil)
		require.Zero(t, lag)
		require.Zero(t, corr)
		lag, corr = estimateLag(make([]float32, window), short, maxLag, nil)
		require.Zero(t, lag)
		require.Zero(t, corr)
		lag, corr = estimateLag(short, ref, maxLag, nil)
		require.Zero(t, lag)
		require.Zero(t, corr)
	})
}

func testAlignConfig() alignConfig {
	cfg := defaultAlignConfig(sampleRate, frameSize, msToSamples(10), msToSamples(60))
	cfg.maxLagSamples = msToSamples(160)
	cfg.windowSamples = msToSamples(250)
	cfg.minInterval = msToSamples(500)
	cfg.retryInterval = msToSamples(250)
	return cfg
}

type alignerSnapshot struct {
	lag          int
	shift        int
	calibrated   bool
	realignments int
}

// feedAligner streams synthetic ref/mic through an aligner and returns the
// realignment frame indices and the final alignment state.
func feedAligner(a *aligner, ref, mic []float32) (realignedAt []int, stats alignerSnapshot) {
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	for i := 0; i+frameSize <= len(ref) && i+frameSize <= len(mic); i += frameSize {
		copy(micFrame, mic[i:i+frameSize])
		copy(refFrame, ref[i:i+frameSize])
		if _, realigned := a.process(micFrame, refFrame); realigned {
			realignedAt = append(realignedAt, i/frameSize)
		}
	}
	return realignedAt, alignerSnapshot{a.lag, a.shift, a.calibrated, a.realignments}
}

func TestAlignerCalibratesAndRealignsOnLagChange(t *testing.T) {
	cfg := testAlignConfig()
	n := 3 * sampleRate
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.004, 11)
	lagAt := func(i int) int {
		if i < sampleRate {
			return msToSamples(48)
		}
		return msToSamples(80)
	}
	mic := make([]float32, n)
	for i := range mic {
		lag := lagAt(i)
		if i >= lag {
			mic[i] = float32(0.25 * float64(ref[i-lag]))
		}
		mic[i] += noise[i]
	}

	a := newAligner(cfg, 0)
	realignedAt, stats := feedAligner(a, ref, mic)
	t.Logf("realigned at frames %v (%.2f s, %.2f s); lag %.2f ms shift %.2f ms calibrated=%v realignments=%d",
		realignedAt, float64(realignedAt[0])*0.01, float64(realignedAt[len(realignedAt)-1])*0.01,
		float64(stats.lag)*1000/sampleRate, float64(stats.shift)*1000/sampleRate, stats.calibrated, stats.realignments)
	require.Len(t, realignedAt, 2)
	require.InDelta(t, 41, realignedAt[0], 5)
	require.InDelta(t, 141, realignedAt[1], 10)
	require.True(t, stats.calibrated)
	require.InDelta(t, float64(msToSamples(80)), float64(stats.lag), float64(msToSamples(1)))
	require.InDelta(t, float64(msToSamples(70)), float64(stats.shift), float64(msToSamples(1)))
	require.Equal(t, 2, stats.realignments)
}

func TestAlignerAccurateHintDoesNotRealign(t *testing.T) {
	cfg := testAlignConfig()
	n := 1500 * sampleRate / 1000 // 1.5 s
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	mic := echoMic(ref, msToSamples(48), echoGain(0.25), whiteNoise(n, 0.004, 11))

	a := newAligner(cfg, msToSamples(48))
	require.Equal(t, msToSamples(38), a.shift)
	realignedAt, stats := feedAligner(a, ref, mic)
	require.Empty(t, realignedAt)
	require.True(t, stats.calibrated)
	require.InDelta(t, float64(msToSamples(48)), float64(stats.lag), float64(msToSamples(1)))
	require.Equal(t, msToSamples(38), stats.shift)
	require.Zero(t, stats.realignments)
}

func TestAlignerIgnoresUncorrelatedInput(t *testing.T) {
	cfg := testAlignConfig()
	n := sampleRate
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	mic := whiteNoise(n, 0.004, 42)

	a := newAligner(cfg, 0)
	realignedAt, stats := feedAligner(a, ref, mic)
	require.Empty(t, realignedAt)
	require.False(t, stats.calibrated)
	require.Zero(t, stats.lag)
	require.Zero(t, stats.shift)
	require.Zero(t, stats.realignments)
}

func TestAlignerResetKeepsAlignmentAndClearsPacing(t *testing.T) {
	cfg := testAlignConfig()
	n := 1500 * sampleRate / 1000
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	mic := echoMic(ref, msToSamples(48), echoGain(0.25), whiteNoise(n, 0.004, 11))

	a := newAligner(cfg, 0)
	realignedAt, _ := feedAligner(a, ref, mic)
	require.NotEmpty(t, realignedAt)
	require.True(t, a.calibrated)
	lagBefore, shiftBefore := a.lag, a.shift

	a.reset()
	require.Zero(t, a.totalSamples)
	require.Zero(t, a.sinceAttempt)
	require.Equal(t, lagBefore, a.lag)
	require.Equal(t, shiftBefore, a.shift)
	require.True(t, a.calibrated)

	// Less than window+maxLag: the first attempt cannot run yet.
	short := msToSamples(200)
	realignedAt, _ = feedAligner(a, ref[:short], mic[:short])
	require.Empty(t, realignedAt)
	require.Equal(t, short, a.totalSamples)
	require.Less(t, a.totalSamples, cfg.windowSamples+cfg.maxLagSamples)
	require.Equal(t, 1, a.realignments, "reset keeps the realignment count")
}

func TestSampleHistoryCopyLast(t *testing.T) {
	writeInts := func(h *sampleHistory, vs ...float32) {
		if len(vs) > 0 {
			h.write(vs)
		}
	}
	tests := []struct {
		name   string
		cap    int
		writes [][]float32
		want   []float32
	}{
		{name: "empty", cap: 5, want: []float32{0, 0, 0}},
		{name: "partial pads leading zeros", cap: 5, writes: [][]float32{{1, 2, 3}}, want: []float32{0, 0, 0, 1, 2, 3}},
		{name: "wraps", cap: 5, writes: [][]float32{{1, 2, 3}, {4, 5, 6}}, want: []float32{2, 3, 4, 5, 6}},
		{name: "write larger than capacity keeps tail", cap: 3, writes: [][]float32{{1, 2, 3, 4, 5}}, want: []float32{3, 4, 5}},
		{name: "dst shorter than history", cap: 5, writes: [][]float32{{1, 2, 3, 4, 5}}, want: []float32{3, 4, 5}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newSampleHistory(tc.cap)
			for _, w := range tc.writes {
				writeInts(h, w...)
			}
			dst := make([]float32, len(tc.want))
			h.copyLast(dst)
			require.Equal(t, tc.want, dst)
		})
	}
}

func TestSamplesToDuration(t *testing.T) {
	tests := []struct {
		name    string
		samples int
		rate    int
		want    time.Duration
	}{
		{name: "48 ms at 48 kHz", samples: 2304, rate: 48000, want: 48 * time.Millisecond},
		{name: "zero", samples: 0, rate: 48000, want: 0},
		{name: "invalid rate", samples: 100, rate: 0, want: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, samplesToDuration(tc.samples, tc.rate))
		})
	}
}

func TestAlignerFirstCalibrationDeadband(t *testing.T) {
	cfg := testAlignConfig()
	n := 1500 * sampleRate / 1000
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.004, 11)
	tests := []struct {
		name            string
		actualLagMs     int
		wantShiftMs     int
		wantRealignment bool
	}{
		{name: "sub-deadband change keeps hint shift", actualLagMs: 43, wantShiftMs: 38, wantRealignment: false},
		{name: "change at deadband realigns", actualLagMs: 30, wantShiftMs: 20, wantRealignment: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mic := echoMic(ref, msToSamples(tc.actualLagMs), echoGain(0.25), noise)
			a := newAligner(cfg, msToSamples(48))
			realignedAt, stats := feedAligner(a, ref, mic)
			require.True(t, stats.calibrated)
			require.InDelta(t, float64(msToSamples(tc.actualLagMs)), float64(stats.lag), float64(msToSamples(1)))
			require.Equal(t, msToSamples(tc.wantShiftMs), stats.shift)
			if tc.wantRealignment {
				require.NotEmpty(t, realignedAt)
				require.Equal(t, 1, stats.realignments)
			} else {
				require.Empty(t, realignedAt)
				require.Zero(t, stats.realignments)
			}
		})
	}
}

func TestAlignerRetriesAfterFailedCalibration(t *testing.T) {
	cfg := testAlignConfig()
	n := 2 * sampleRate
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.004, 11)
	const echoStartMs = 800
	echoStart := msToSamples(echoStartMs)
	lag := msToSamples(48)
	mic := append([]float32(nil), noise...)
	for i := echoStart; i < n; i++ {
		mic[i] += float32(0.25 * float64(ref[i-lag]))
	}

	a := newAligner(cfg, 0)
	realignedAt, stats := feedAligner(a, ref, mic)
	require.True(t, stats.calibrated, "calibration must retry after earlier failures")
	require.NotEmpty(t, realignedAt)
	require.GreaterOrEqual(t, realignedAt[0], echoStart/frameSize, "must not calibrate on uncorrelated audio")
	require.InDelta(t, float64(lag), float64(stats.lag), float64(msToSamples(1)))
	require.Equal(t, msToSamples(38), stats.shift)
	require.Equal(t, 1, stats.realignments)
}

func TestAlignerRecalibrationHysteresis(t *testing.T) {
	cfg := testAlignConfig()
	n := 1100 * sampleRate / 1000
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.004, 11)
	const (
		lagA     = 48
		lagB     = 60
		switchAt = 600
	)
	mic := make([]float32, n)
	for i := range mic {
		if i < msToSamples(switchAt) {
			if i >= msToSamples(lagA) {
				mic[i] = 0.25 * ref[i-msToSamples(lagA)]
			}
		} else {
			// A competing echo slightly stronger than the anchored lag: NCC
			// prefers lagB but the anchored lag stays within the margin.
			if i >= msToSamples(lagA) {
				mic[i] += 0.25 * ref[i-msToSamples(lagA)]
			}
			if i >= msToSamples(lagB) {
				mic[i] += 0.26 * ref[i-msToSamples(lagB)]
			}
		}
		mic[i] += noise[i]
	}

	a := newAligner(cfg, 0)
	realignedAt, stats := feedAligner(a, ref, mic)
	// The first calibration recenters shift to lagA - guard; the later
	// near-equal peak at lagB (outside the covered window) must not move it.
	require.Len(t, realignedAt, 1)
	require.InDelta(t, 41, realignedAt[0], 5)
	require.Equal(t, 1, stats.realignments)
	require.Equal(t, msToSamples(38), stats.shift)
	require.True(t, stats.calibrated)
	require.InDelta(t, float64(msToSamples(lagB)), float64(stats.lag), float64(msToSamples(1)))
}

func TestCorrelationAt(t *testing.T) {
	ref := loopClip(speechLike(2*sampleRate, 7), 2*sampleRate, 0.4)
	maxLag := msToSamples(100)
	window := sampleRate
	reference := ref[:window+maxLag]
	lag := msToSamples(40)
	mic := make([]float32, window)
	for i := range mic {
		mic[i] = 0.25 * ref[maxLag+i-lag]
	}
	tests := []struct {
		name     string
		lag      int
		min, max float64
	}{
		{name: "matching lag", lag: lag, min: 0.99, max: 1.01},
		{name: "opposite lag lower", lag: msToSamples(80), min: 0, max: 0.5},
		{name: "negative lag", lag: -1, min: 0, max: 0},
		{name: "beyond search range", lag: maxLag + 1, min: 0, max: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			corr := correlationAt(mic, reference, maxLag, tc.lag)
			require.GreaterOrEqual(t, corr, tc.min)
			require.LessOrEqual(t, corr, tc.max)
		})
	}
	t.Run("invalid inputs", func(t *testing.T) {
		require.Zero(t, correlationAt(make([]float32, window), reference, maxLag, lag),
			"zero mic energy")
		require.Zero(t, correlationAt(mic, make([]float32, window+maxLag), maxLag, lag),
			"zero reference energy")
		require.Zero(t, correlationAt(mic, reference[:len(reference)-1], maxLag, lag),
			"reference length mismatch")
	})
}

func TestAlignerCalibrationNoAllocs(t *testing.T) {
	cfg := testAlignConfig()
	n := sampleRate
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	mic := echoMic(ref, msToSamples(48), echoGain(0.25), whiteNoise(n, 0.004, 11))

	t.Run("calibrate", func(t *testing.T) {
		a := newAligner(cfg, 0)
		history := cfg.windowSamples + cfg.maxLagSamples
		a.micHist.write(mic[:min(len(mic), history)])
		a.refHist.write(ref[:min(len(ref), history)])
		a.totalSamples = history
		a.calibrate()
		allocs := testing.AllocsPerRun(20, func() {
			a.calibrate()
		})
		require.Zero(t, allocs)
	})

	t.Run("process with calibration", func(t *testing.T) {
		cfg := cfg
		cfg.retryInterval = frameSize
		history := cfg.windowSamples + cfg.maxLagSamples
		a := newAligner(cfg, 0)
		a.micHist.write(mic[:min(len(mic), history)])
		a.refHist.write(ref[:min(len(ref), history)])
		a.totalSamples = history
		micFrame := append([]float32(nil), mic[:frameSize]...)
		refFrame := append([]float32(nil), ref[:frameSize]...)
		a.process(micFrame, refFrame)
		allocs := testing.AllocsPerRun(20, func() {
			a.process(micFrame, refFrame)
		})
		require.Zero(t, allocs)
	})

	t.Run("rejected out-of-window recalibration", func(t *testing.T) {
		history := cfg.windowSamples + cfg.maxLagSamples
		mixRef := loopClip(speechLike(2*sampleRate, 7), history, 0.4)
		mixNoise := whiteNoise(history, 0.004, 11)
		mixMic := make([]float32, history)
		for i := range mixMic {
			if i >= msToSamples(48) {
				mixMic[i] += 0.25 * mixRef[i-msToSamples(48)]
			}
			if i >= msToSamples(60) {
				mixMic[i] += 0.26 * mixRef[i-msToSamples(60)]
			}
			mixMic[i] += mixNoise[i]
		}
		a := newAligner(cfg, 0)
		a.micHist.write(mixMic)
		a.refHist.write(mixRef)
		a.totalSamples = history
		a.calibrated = true
		a.shift = msToSamples(38)
		a.refLag = msToSamples(48)
		a.refCorr = 0.99
		require.False(t, a.calibrate())
		require.Zero(t, a.realignments)
		require.Equal(t, msToSamples(38), a.shift)
		allocs := testing.AllocsPerRun(20, func() {
			a.calibrate()
		})
		require.Zero(t, allocs)
	})
}
