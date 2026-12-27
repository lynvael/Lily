package speexdsp

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

type provisionalSample struct {
	frame int
	ev    ports.ProvisionalEchoEvidence
}

func collectProvisional(t *testing.T, est *provisionalEstimator, ref, clean []float32) []provisionalSample {
	t.Helper()
	frames := min(len(ref), len(clean)) / frameSize
	out := make([]provisionalSample, 0, frames)
	cleanFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	for f := 0; f < frames; f++ {
		off := f * frameSize
		copy(cleanFrame, clean[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		out = append(out, provisionalSample{frame: f, ev: est.observe(cleanFrame, refFrame)})
	}
	return out
}

func delayedCopy(ref []float32, delaySamples int, gain float32) []float32 {
	out := make([]float32, len(ref))
	for i := delaySamples; i < len(ref); i++ {
		out[i] = gain * ref[i-delaySamples]
	}
	return out
}

func TestProvisionalEstimatorDelaySearchBeforeCalibration(t *testing.T) {
	const (
		rate        = 48000
		frame       = 480
		outputDelay = 480
		acousticLag = 48 * rate / 1000
		maxLag      = 300 * rate / 1000
	)
	n := 2 * rate
	ref := loopClip(speechLike(2*rate, 7), n, 0.4)
	clean := delayedCopy(ref, acousticLag+outputDelay, 0.3)
	est := newProvisionalEstimator(provisionalWindowMs, provisionalIntervalMs, rate, frame, maxLag, outputDelay)
	samples := collectProvisional(t, est, ref, clean)

	firstFresh, firstDetected := -1, -1
	var firstFreshEv, detected ports.ProvisionalEchoEvidence
	for _, s := range samples {
		require.True(t, s.ev.RefActive, "frame %d", s.frame)
		require.Equal(t, 100*rate/1000, s.ev.WindowSamples)
		require.Equal(t, provisionalWindowMs*rate/(1000*frame), s.ev.IntervalFrames)
		if s.ev.Fresh && firstFresh < 0 {
			firstFresh = s.frame
			firstFreshEv = s.ev
		}
		if s.ev.Fresh && s.ev.Coherence > 0.5 && firstDetected < 0 {
			firstDetected = s.frame
			detected = s.ev
		}
	}
	t.Logf("first fresh %d (maxlag %.1fms), first detected %d lag %.2fms coherence %.3f second %.3f@%.2fms maxlag %.1fms",
		firstFresh, float64(firstFreshEv.MaxLagSamples)*1000/rate,
		firstDetected, float64(detected.LagSamples)*1000/rate, detected.Coherence,
		detected.SecondPeakCoherence, float64(detected.SecondPeakLagSamples)*1000/rate,
		float64(detected.MaxLagSamples)*1000/rate)
	wantFirstFresh := (provisionalWindowMs*rate/1000+outputDelay)/frame - 1
	require.Equal(t, wantFirstFresh, firstFresh, "first fresh frame requires window+outputDelay history")
	require.Zero(t, firstFreshEv.MaxLagSamples, "first candidate searches acoustic lag 0 only")
	require.Equal(t, wantFirstFresh+provisionalWindowMs*rate/(1000*frame), firstDetected)
	require.InDelta(t, acousticLag, detected.LagSamples, 32)
	require.Greater(t, detected.Coherence, 0.9)
	require.Less(t, detected.SecondPeakCoherence, detected.Coherence-0.3)
	require.Equal(t,
		(firstDetected+1)*frame-(provisionalWindowMs*rate/1000)-outputDelay,
		detected.MaxLagSamples)
	// Cadence: fresh updates are spaced by intervalFrames after the first one.
	freshFrames := make([]int, 0, 8)
	for _, s := range samples {
		if s.ev.Fresh {
			freshFrames = append(freshFrames, s.frame)
			if len(freshFrames) == 5 {
				break
			}
		}
	}
	for i := 1; i < len(freshFrames); i++ {
		require.Equal(t, provisionalWindowMs*rate/(1000*frame), freshFrames[i]-freshFrames[i-1])
	}

	// Candidate delay stability requires several consistent fresh updates.
	firstStable := -1
	var stableSeen ports.ProvisionalEchoEvidence
	for i, s := range samples {
		if s.ev.LagStable && firstStable < 0 {
			firstStable = i
			stableSeen = s.ev
			break
		}
	}
	require.GreaterOrEqual(t, firstStable, 0)
	require.Greater(t, firstStable, firstFresh, "stability needs multiple fresh candidates")
	require.InDelta(t, acousticLag, stableSeen.LagSamples, 32)
	require.Greater(t, stableSeen.Coherence, 0.9)
}

func TestProvisionalEstimatorCompetingPeak(t *testing.T) {
	const (
		rate        = 48000
		frame       = 480
		outputDelay = 480
		maxLag      = 300 * rate / 1000
	)
	// Use off-grid delays so both the best and competing peaks exercise the
	// block-averaged coarse search and full-rate refinement.
	lagA := 48*rate/1000 + 7
	lagB := 120*rate/1000 + 11
	n := 2 * rate
	ref := loopClip(whiteNoise(2*rate, 0.4, 7), n, 0.4)
	clean := delayedCopy(ref, lagA+outputDelay, 0.3)
	second := delayedCopy(ref, lagB+outputDelay, 0.25)
	for i := range clean {
		clean[i] += second[i]
	}
	est := newProvisionalEstimator(provisionalWindowMs, provisionalIntervalMs, rate, frame, maxLag, outputDelay)
	samples := collectProvisional(t, est, ref, clean)
	var ev ports.ProvisionalEchoEvidence
	for _, s := range samples {
		if s.ev.Fresh && s.frame >= rate/frame {
			ev = s.ev
			break
		}
	}
	t.Logf("best %.3f@%.2fms (%d samples) second %.3f@%.2fms (%d samples)", ev.Coherence,
		float64(ev.LagSamples)*1000/rate, ev.LagSamples,
		ev.SecondPeakCoherence, float64(ev.SecondPeakLagSamples)*1000/rate, ev.SecondPeakLagSamples)
	require.InDelta(t, lagA, ev.LagSamples, 2)
	require.InDelta(t, lagB, ev.SecondPeakLagSamples, 4)
	require.Greater(t, ev.SecondPeakCoherence, 0.5)
	require.Less(t, ev.SecondPeakCoherence, ev.Coherence)
}

func TestProvisionalEstimatorOffGridDelaySweep(t *testing.T) {
	const (
		rate        = 48000
		frame       = 480
		outputDelay = 480
		maxLag      = 300 * rate / 1000
		baseLag     = 48 * rate / 1000
	)
	n := 2 * rate
	refs := []struct {
		name string
		ref  []float32
	}{
		{name: "speech-like", ref: loopClip(speechLike(2*rate, 7), n, 0.4)},
		{name: "white-noise", ref: whiteNoise(n, 0.4, 17)},
	}
	for _, tc := range refs {
		t.Run(tc.name, func(t *testing.T) {
			for offset := 0; offset < 16; offset++ {
				lag := baseLag + offset
				clean := delayedCopy(tc.ref, lag+outputDelay, 0.3)
				est := newProvisionalEstimator(provisionalWindowMs, provisionalIntervalMs, rate, frame, maxLag, outputDelay)
				samples := collectProvisional(t, est, tc.ref, clean)
				totalFresh, detected, correct, stable := 0, 0, 0, 0
				for _, s := range samples {
					if !s.ev.Fresh {
						continue
					}
					totalFresh++
					if s.ev.MaxLagSamples < lag {
						continue
					}
					if s.ev.Coherence > 0.9 {
						detected++
					}
					if absInt(s.ev.LagSamples-lag) <= 1 && s.ev.Coherence > 0.9 {
						correct++
						if s.ev.LagStable {
							stable++
						}
					}
				}
				t.Logf("offset %d lag %d: fresh=%d detected=%d correct=%d stable=%d",
					offset, lag, totalFresh, detected, correct, stable)
				require.GreaterOrEqual(t, totalFresh, 3, "offset %d must produce fresh candidates", offset)
				require.Greater(t, correct, 0, "offset %d must detect the delay within 1 sample", offset)
				require.GreaterOrEqual(t, detected, totalFresh*2/3, "offset %d coherence must stay high", offset)
				require.Greater(t, stable, 0, "offset %d delay must become stable", offset)
			}
		})
	}
}

func TestProvisionalEstimatorFailedSearchNotFresh(t *testing.T) {
	const (
		rate        = 48000
		frame       = 480
		outputDelay = 480
		maxLag      = 300 * rate / 1000
	)
	ref := loopClip(speechLike(2*rate, 7), 2*rate, 0.4)
	clean := delayedCopy(ref, 48*rate/1000+outputDelay, 0.3)
	zeros := make([]float32, frame)
	est := newProvisionalEstimator(provisionalWindowMs, provisionalIntervalMs, rate, frame, maxLag, outputDelay)
	cleanFrame := make([]float32, frame)
	refFrame := make([]float32, frame)
	process := func(f int, useClean bool) ports.ProvisionalEchoEvidence {
		off := f * frame
		copy(refFrame, ref[off:off+frame])
		if useClean {
			copy(cleanFrame, clean[off:off+frame])
		} else {
			copy(cleanFrame, zeros)
		}
		return est.observe(cleanFrame, refFrame)
	}
	// A silent cleaned window with an active reference has no usable peak:
	// it must report Fresh=false and zero candidate fields, not a zero
	// coherence candidate at lag 0.
	for f := 0; f < 40; f++ {
		ev := process(f, false)
		require.False(t, ev.Fresh, "frame %d", f)
		require.Zero(t, ev.Coherence)
		require.Zero(t, ev.LagSamples)
		require.Zero(t, ev.MaxLagSamples)
		require.False(t, ev.LagStable)
	}
	// Real echo then yields fresh candidates again.
	firstFresh := -1
	for f := 40; f < 80; f++ {
		ev := process(f, true)
		if ev.Fresh && firstFresh < 0 {
			firstFresh = f
			require.Greater(t, ev.MaxLagSamples, 0)
		}
	}
	require.GreaterOrEqual(t, firstFresh, 40)
}

func TestProvisionalEstimatorNearEndLowersCoherence(t *testing.T) {
	const (
		rate        = 48000
		frame       = 480
		outputDelay = 480
		lag         = 48 * rate / 1000
		maxLag      = 300 * rate / 1000
	)
	n := 2 * rate
	ref := loopClip(speechLike(2*rate, 7), n, 0.4)
	echoClean := delayedCopy(ref, lag+outputDelay, 0.3)
	near := whiteNoise(n, 0.25, 99)
	dtClean := append([]float32(nil), echoClean...)
	for i := range dtClean {
		dtClean[i] += near[i]
	}
	estEcho := newProvisionalEstimator(provisionalWindowMs, provisionalIntervalMs, rate, frame, maxLag, outputDelay)
	echoSamples := collectProvisional(t, estEcho, ref, echoClean)
	estDT := newProvisionalEstimator(provisionalWindowMs, provisionalIntervalMs, rate, frame, maxLag, outputDelay)
	dtSamples := collectProvisional(t, estDT, ref, dtClean)
	echoMax, dtMax, dtAtDetect := 0.0, 0.0, 0.0
	for i := range echoSamples {
		echoMax = max(echoMax, echoSamples[i].ev.Coherence)
		dtMax = max(dtMax, dtSamples[i].ev.Coherence)
		if dtSamples[i].ev.Fresh && i >= rate/frame {
			dtAtDetect = max(dtAtDetect, dtSamples[i].ev.Coherence)
		}
	}
	t.Logf("echo max %.3f, double-talk max %.3f steady %.3f", echoMax, dtMax, dtAtDetect)
	require.Greater(t, echoMax, 0.9)
	require.Less(t, dtAtDetect, echoMax-0.15, "uncorrelated near-end speech must lower provisional coherence")
}

func TestProvisionalEstimatorStabilityAndJitter(t *testing.T) {
	const (
		rate        = 48000
		frame       = 480
		outputDelay = 480
		maxLag      = 300 * rate / 1000
	)
	n := 4 * rate
	ref := loopClip(speechLike(2*rate, 7), n, 0.4)
	clean := delayedCopy(ref, 48*rate/1000+outputDelay, 0.3)
	est := newProvisionalEstimator(provisionalWindowMs, provisionalIntervalMs, rate, frame, maxLag, outputDelay)
	samples := collectProvisional(t, est, ref, clean)
	sawUnstable, sawStable := false, false
	for _, s := range samples {
		if !s.ev.Fresh {
			continue
		}
		if !s.ev.LagStable {
			sawUnstable = true
		}
		if s.ev.LagStable {
			sawStable = true
			require.InDelta(t, 48*rate/1000, s.ev.LagSamples, 32)
			break
		}
	}
	require.True(t, sawUnstable, "first candidates must not claim stability")
	require.True(t, sawStable)

	// A delay jump beyond the stability tolerance resets stability until the
	// new candidate settles.
	jumped := make([]float32, len(ref))
	copy(jumped, clean[:rate])
	for i := rate; i < len(jumped); i++ {
		lag := 100 * rate / 1000
		if i >= lag+outputDelay {
			jumped[i] = 0.3 * ref[i-lag-outputDelay]
		}
	}
	est2 := newProvisionalEstimator(provisionalWindowMs, provisionalIntervalMs, rate, frame, maxLag, outputDelay)
	var unstableAfterJump, stableAtNewLag bool
	for _, s := range collectProvisional(t, est2, ref, jumped) {
		if !s.ev.Fresh || s.frame < rate/frame+20 {
			continue
		}
		if !s.ev.LagStable {
			unstableAfterJump = true
		}
		if s.ev.LagStable && absInt(s.ev.LagSamples-100*rate/1000) <= 32 {
			stableAtNewLag = true
			break
		}
	}
	require.True(t, unstableAfterJump, "lag jump must break stability")
	require.True(t, stableAtNewLag, "new lag must become stable after consistent updates")
}

func TestProvisionalEstimatorInvalidationAndRefill(t *testing.T) {
	const (
		rate        = 48000
		frame       = 480
		outputDelay = 480
		maxLag      = 300 * rate / 1000
	)
	n := 2 * rate
	ref := loopClip(speechLike(2*rate, 7), n, 0.4)
	clean := delayedCopy(ref, 48*rate/1000+outputDelay, 0.3)
	est := newProvisionalEstimator(provisionalWindowMs, provisionalIntervalMs, rate, frame, maxLag, outputDelay)
	cleanFrame := make([]float32, frame)
	refFrame := make([]float32, frame)
	zeros := make([]float32, frame)
	process := func(frameIndex int) ports.ProvisionalEchoEvidence {
		off := frameIndex * frame
		copy(cleanFrame, clean[off:off+frame])
		copy(refFrame, ref[off:off+frame])
		return est.observe(cleanFrame, refFrame)
	}
	var ev ports.ProvisionalEchoEvidence
	lastFresh := ports.ProvisionalEchoEvidence{}
	for f := 0; f < 40; f++ {
		ev = process(f)
		if ev.Fresh {
			lastFresh = ev
		}
	}
	require.Greater(t, lastFresh.Coherence, 0.9)

	// Inactive reference clears the provisional window immediately.
	ev = est.observe(zeros, zeros)
	require.False(t, ev.RefActive)
	require.False(t, ev.Fresh)
	require.Zero(t, ev.Coherence)
	require.Zero(t, ev.LagSamples)
	require.False(t, ev.LagStable)

	// Refill requires a complete active window plus the output delay.
	firstFresh := -1
	var firstFreshEv ports.ProvisionalEchoEvidence
	for f := 40; f < 70; f++ {
		ev = process(f)
		if ev.Fresh {
			firstFresh = f
			firstFreshEv = ev
			break
		}
	}
	wantFirstFresh := 40 + (provisionalWindowMs*rate/1000+outputDelay)/frame - 1
	require.Equal(t, wantFirstFresh, firstFresh, "refill needs window+outputDelay active frames")
	require.Zero(t, firstFreshEv.MaxLagSamples, "first refill candidate searches acoustic lag 0 only")

	// Explicit invalidation behaves like a discontinuity without touching
	// alignment state (the estimator has no alignment state at all).
	for f := 70; f < 100; f++ {
		ev = process(f)
	}
	require.True(t, ev.Fresh)
	est.invalidate()
	ev = process(100)
	require.True(t, ev.RefActive)
	require.False(t, ev.Fresh)
	require.Zero(t, ev.Coherence)
}

func TestProvisionalEstimatorNoAllocs(t *testing.T) {
	const (
		rate        = 48000
		frame       = 480
		outputDelay = 480
		maxLag      = 300 * rate / 1000
	)
	n := 2 * rate
	ref := loopClip(speechLike(2*rate, 7), n, 0.4)
	clean := delayedCopy(ref, 48*rate/1000+outputDelay, 0.3)
	est := newProvisionalEstimator(provisionalWindowMs, provisionalIntervalMs, rate, frame, maxLag, outputDelay)
	for f := 0; f < 40; f++ {
		off := f * frame
		est.observe(clean[off:off+frame], ref[off:off+frame])
	}
	offsets := make([]int, 0, 100)
	for f := 40; f < 140; f++ {
		offsets = append(offsets, f*frame)
	}
	allocs := testing.AllocsPerRun(5, func() {
		for _, off := range offsets {
			est.observe(clean[off:off+frame], ref[off:off+frame])
		}
	})
	require.Zero(t, allocs)
}
