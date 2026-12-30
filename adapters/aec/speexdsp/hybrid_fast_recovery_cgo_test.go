//go:build cgo

package speexdsp

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

const (
	fastTestOldLagMs = 49.7
	fastTestNewLagMs = 32
)

func fastTestLagSamples(ms float64) int {
	return int(math.Round(ms * float64(sampleRate) / 1000))
}

func TestHybridFastRecoveryAfterHandoffDelayDrop(t *testing.T) {
	const (
		totalMs      = 9000
		switchMs     = 5000
		resetLimitMs = 350
		erleWindowMs = 200
		erleEndMs    = 500
	)
	n := totalMs * sampleRate / 1000
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.001, 11)
	oldLag := fastTestLagSamples(fastTestOldLagMs)
	newLag := fastTestLagSamples(fastTestNewLagMs)
	switchSample := switchMs * sampleRate / 1000
	mic := echoMicAtLag(ref, func(i int) int {
		if i < switchSample {
			return oldLag
		}
		return newLag
	}, 0.25, noise)

	h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
	inner := h.speex.(*Canceller)
	frames := n / frameSize
	switchFrame := switchSample / frameSize
	out := make([]float32, n)
	weights := make([]float64, frames)
	statsAt := make([]ports.EchoStats, frames)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	resetFrame := -1
	resetsAfterSwitch := 0
	prevRealign := 0
	start := time.Now()
	for f := 0; f < frames; f++ {
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		require.NoError(t, h.Process(micFrame, refFrame))
		copy(out[off:off+frameSize], micFrame)
		statsAt[f] = h.Stats()
		weights[f] = h.weight
		if statsAt[f].Realignments != prevRealign {
			prevRealign = statsAt[f].Realignments
			if f > switchFrame {
				resetsAfterSwitch++
				if resetFrame < 0 {
					resetFrame = f
				}
			}
		}
	}
	elapsed := time.Since(start)
	perFrame := elapsed / time.Duration(frames)
	t.Logf("transition elapsed=%v perFrame=%v resetFrame=%d resetAfterSwitch=%dms resetsAfterSwitch=%d finalStats=%+v",
		elapsed, perFrame, resetFrame, (resetFrame-switchFrame)*10, resetsAfterSwitch, statsAt[frames-1])
	require.GreaterOrEqual(t, resetFrame, 0, "fast recovery must realign")
	require.LessOrEqual(t, (resetFrame-switchFrame)*10, resetLimitMs)
	require.Equal(t, 1, resetsAfterSwitch, "exactly one reset after the delay drop")
	final := statsAt[frames-1]
	require.True(t, final.Calibrated)
	require.Equal(t, 2, final.Realignments)
	require.InDelta(t, float64(newLag), float64(inner.align.lag), float64(msToSamples(1)))
	require.InDelta(t, float64(newLag-msToSamples(10)), float64(inner.align.shift), float64(msToSamples(1)))
	require.InDelta(t, 1.0, weights[frames-1], 1e-12)

	from := switchSample + 300*sampleRate/1000
	to := switchSample + erleEndMs*sampleRate/1000
	require.Equal(t, erleWindowMs*sampleRate/1000, to-from)
	recoveryERLE := erleDB(mic[from:to], out[from+frameSize:to+frameSize])
	require.GreaterOrEqual(t, recoveryERLE, 15.0)
	require.Less(t, perFrame, hybridFrameBudget)
	t.Logf("200ms recovery ERLE [300,500]ms = %.1f dB", recoveryERLE)

	// Normal handoff restarts after the fast realignment: weight fades to
	// Sparse, waits 2 s and fades back to Speex.
	require.Zero(t, weights[resetFrame+8])
	require.Zero(t, weights[resetFrame+201])
	require.InDelta(t, 1.0, weights[resetFrame+209], 1e-12)
	lateERLE := erleDB(mic[8000*sampleRate/1000:8900*sampleRate/1000],
		out[8000*sampleRate/1000+frameSize:8900*sampleRate/1000+frameSize])
	require.GreaterOrEqual(t, lateERLE, 20.0)
	t.Logf("late ERLE after normal handoff = %.1f dB", lateERLE)
}

func TestHybridFastRecoveryStableDelayNoReset(t *testing.T) {
	tests := []struct {
		name  string
		lagMs float64
	}{
		{name: "stable 49.7 ms", lagMs: fastTestOldLagMs},
		{name: "stable 32 ms", lagMs: fastTestNewLagMs},
	}
	const totalMs = 7000
	n := totalMs * sampleRate / 1000
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lag := fastTestLagSamples(tc.lagMs)
			ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
			mic := echoMicAtLag(ref, func(int) int { return lag }, 0.25, whiteNoise(n, 0.001, 11))
			h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
			out := make([]float32, n)
			micFrame := make([]float32, frameSize)
			refFrame := make([]float32, frameSize)
			weights := make([]float64, n/frameSize)
			candidateSeen := false
			prevRealign := 0
			realignFrames := []int{}
			for f := 0; f < n/frameSize; f++ {
				off := f * frameSize
				copy(micFrame, mic[off:off+frameSize])
				copy(refFrame, ref[off:off+frameSize])
				require.NoError(t, h.Process(micFrame, refFrame))
				copy(out[off:off+frameSize], micFrame)
				weights[f] = h.weight
				if h.speex.(*Canceller).align.fastLag >= 0 {
					candidateSeen = true
				}
				if stats := h.Stats(); stats.Realignments != prevRealign {
					prevRealign = stats.Realignments
					realignFrames = append(realignFrames, f)
				}
			}
			stats := h.Stats()
			from := 5 * sampleRate
			to := 7 * sampleRate
			erle := erleDB(mic[from:to], out[from+frameSize:to])
			t.Logf("realignFrames=%v finalStats=%+v ERLE=%.1f dB", realignFrames, stats, erle)
			require.False(t, candidateSeen, "stable delay must not start a fast candidate")
			require.Equal(t, 1, stats.Realignments, "only the first calibration")
			require.Len(t, realignFrames, 1)
			require.InDelta(t, 1.0, weights[len(weights)-1], 1e-12)
			require.GreaterOrEqual(t, erle, 20.0)
		})
	}
}

func TestHybridFastRecoveryNearSidePeaksNoReset(t *testing.T) {
	const (
		totalMs  = 7000
		switchMs = 5000
	)
	n := totalMs * sampleRate / 1000
	oldLag := fastTestLagSamples(fastTestOldLagMs)
	newLag := fastTestLagSamples(fastTestNewLagMs)
	switchSample := switchMs * sampleRate / 1000
	tests := []struct {
		name     string
		sideGain float64
	}{
		{name: "equal side peak", sideGain: 0.25},
		{name: "slightly stronger side peak", sideGain: 0.26},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
			noise := whiteNoise(n, 0.001, 11)
			mic := make([]float32, n)
			for i := range mic {
				var echo float64
				if i >= oldLag {
					echo += 0.25 * float64(ref[i-oldLag])
				}
				if i >= switchSample && i >= newLag {
					echo += tc.sideGain * float64(ref[i-newLag])
				}
				mic[i] = float32(echo + float64(noise[i]))
			}
			h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
			inner := h.speex.(*Canceller)
			micFrame := make([]float32, frameSize)
			refFrame := make([]float32, frameSize)
			sideHintSeen := false
			candidateSeen := false
			for f := 0; f < n/frameSize; f++ {
				off := f * frameSize
				copy(micFrame, mic[off:off+frameSize])
				copy(refFrame, ref[off:off+frameSize])
				require.NoError(t, h.Process(micFrame, refFrame))
				if off >= switchSample {
					if lag, ok := h.sparse.primaryLagHint(); ok && lag == newLag {
						sideHintSeen = true
					}
					if inner.align.fastLag >= 0 {
						candidateSeen = true
					}
				}
			}
			stats := h.Stats()
			t.Logf("sideHintSeen=%v candidateSeen=%v finalStats=%+v", sideHintSeen, candidateSeen, stats)
			require.True(t, sideHintSeen, "side peak must reach Sparse as primary hint")
			require.True(t, candidateSeen, "fast candidate path must be exercised")
			require.Equal(t, 1, stats.Realignments, "close side peak must not realign")
			require.InDelta(t, float64(oldLag-msToSamples(10)), float64(inner.align.shift), float64(msToSamples(1)))
		})
	}
}

func TestHybridFastRecoveryCausalDriftNoReset(t *testing.T) {
	const (
		totalMs   = 7500
		driftMs   = 5000
		driftSpan = 1000
	)
	n := totalMs * sampleRate / 1000
	oldLag := fastTestLagSamples(fastTestOldLagMs)
	endLag := msToSamples(60)
	driftStart := driftMs * sampleRate / 1000
	driftSamples := driftSpan * sampleRate / 1000
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	mic := echoMicAtLag(ref, func(i int) int {
		if i < driftStart {
			return oldLag
		}
		if i >= driftStart+driftSamples {
			return endLag
		}
		return oldLag + (endLag-oldLag)*(i-driftStart)/driftSamples
	}, 0.25, whiteNoise(n, 0.001, 11))
	h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
	inner := h.speex.(*Canceller)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	candidateSeen := false
	for f := 0; f < n/frameSize; f++ {
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		require.NoError(t, h.Process(micFrame, refFrame))
		if off >= driftStart && inner.align.fastLag >= 0 {
			candidateSeen = true
		}
	}
	stats := h.Stats()
	t.Logf("causal later drift candidateSeen=%v finalStats=%+v", candidateSeen, stats)
	require.False(t, candidateSeen, "later lag drift is causal and must not trigger fast recovery")
	require.Equal(t, 1, stats.Realignments)
	require.InDelta(t, float64(oldLag-msToSamples(10)), float64(inner.align.shift), float64(msToSamples(1)))
}

func TestHybridFastRecoveryDoubleTalkPreservesNearEnd(t *testing.T) {
	const (
		totalMs   = 8000
		dtStartMs = 5000
		dtEndMs   = 6500
	)
	n := totalMs * sampleRate / 1000
	lag := fastTestLagSamples(fastTestOldLagMs)
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.004, 11)
	mic := echoMicAtLag(ref, func(int) int { return lag }, 0.25, noise)
	near := loopClip(speechLike(2*sampleRate, 99), (dtEndMs-dtStartMs)*sampleRate/1000, 0.4)
	dtStart := dtStartMs * sampleRate / 1000
	dtEnd := dtEndMs * sampleRate / 1000
	for i := dtStart; i < dtEnd; i++ {
		mic[i] += near[i-dtStart]
	}
	h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
	out := make([]float32, n)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	for f := 0; f < n/frameSize; f++ {
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		require.NoError(t, h.Process(micFrame, refFrame))
		copy(out[off:off+frameSize], micFrame)
	}
	stats := h.Stats()
	nearDelta := rmsDB(out[dtStart:dtEnd]) - rmsDB(near)
	t.Logf("double talk nearDelta=%.2f dB finalStats=%+v", nearDelta, stats)
	require.Equal(t, 1, stats.Realignments, "double talk must not trigger a realignment")
	require.GreaterOrEqual(t, nearDelta, -6.0, "near speech must survive")
	require.LessOrEqual(t, nearDelta, 3.0, "double talk output must not exceed near speech")
}

func TestHybridFastRecoveryWeakReferenceClearsAndRecovers(t *testing.T) {
	const (
		totalMs     = 9000
		switchMs    = 5000
		weakEndMs   = 6000
		recoverSpan = 500
	)
	n := totalMs * sampleRate / 1000
	oldLag := fastTestLagSamples(fastTestOldLagMs)
	newLag := fastTestLagSamples(fastTestNewLagMs)
	switchSample := switchMs * sampleRate / 1000
	weakEndSample := weakEndMs * sampleRate / 1000
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	weak := make([]float32, n)
	copy(weak, ref)
	for i := switchSample; i < weakEndSample; i++ {
		weak[i] *= 1e-5
	}
	mic := echoMicAtLag(weak, func(i int) int {
		if i < switchSample {
			return oldLag
		}
		return newLag
	}, 0.25, whiteNoise(n, 0.001, 11))
	h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
	inner := h.speex.(*Canceller)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	weakRealigns := 0
	recoverFrame := -1
	prevRealign := 0
	for f := 0; f < n/frameSize; f++ {
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, weak[off:off+frameSize])
		require.NoError(t, h.Process(micFrame, refFrame))
		if off >= switchSample && off < weakEndSample {
			require.Equal(t, -1, inner.align.fastLag, "pause must keep candidate cleared")
		}
		if stats := h.Stats(); stats.Realignments != prevRealign {
			prevRealign = stats.Realignments
			if off >= switchSample && off < weakEndSample {
				weakRealigns++
			} else if off >= weakEndSample && recoverFrame < 0 {
				recoverFrame = f
			}
		}
	}
	stats := h.Stats()
	recoverMs := (recoverFrame - weakEndSample/frameSize) * 10
	t.Logf("weakRealigns=%d recoverFrame=%d recoverAfterRestore=%dms finalStats=%+v", weakRealigns, recoverFrame, recoverMs, stats)
	require.Zero(t, weakRealigns, "weak reference must not realign")
	require.GreaterOrEqual(t, recoverFrame, 0, "stable strong reference must recover")
	require.LessOrEqual(t, recoverMs, recoverSpan)
	require.Equal(t, 2, stats.Realignments)
	require.InDelta(t, float64(newLag), float64(inner.align.lag), float64(msToSamples(1)))
}

func TestHybridFastRecoveryDiscontinuityClearsCandidate(t *testing.T) {
	const (
		totalMs  = 9000
		switchMs = 5000
	)
	n := totalMs * sampleRate / 1000
	oldLag := fastTestLagSamples(fastTestOldLagMs)
	newLag := fastTestLagSamples(fastTestNewLagMs)
	switchSample := switchMs * sampleRate / 1000
	switchFrame := switchSample / frameSize
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	mic := echoMicAtLag(ref, func(i int) int {
		if i < switchSample {
			return oldLag
		}
		return newLag
	}, 0.25, whiteNoise(n, 0.001, 11))
	h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
	inner := h.speex.(*Canceller)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	resetFrame := -1
	prevRealign := 0
	gapFrame := switchFrame + 15
	for f := 0; f < n/frameSize; f++ {
		off := f * frameSize
		if f == gapFrame {
			require.True(t, h.hasPrevStats)
			require.GreaterOrEqual(t, inner.align.fastLag, 0, "candidate must be in progress before gap")
			beforeStats := h.Stats()
			beforeSamples := inner.align.totalSamples
			beforeWeight := h.weight
			h.OnReferenceDiscontinuity()
			require.Equal(t, -1, inner.align.fastLag)
			require.Zero(t, inner.align.fastBlocks)
			require.False(t, inner.align.fastFinal)
			require.False(t, h.sparse.hasPrimaryLag)
			require.Equal(t, beforeStats, h.Stats(), "gap must not change alignment stats")
			require.Equal(t, beforeSamples, inner.align.totalSamples, "gap must not reset alignment history")
			require.InDelta(t, beforeWeight, h.weight, 1e-12)
		}
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		require.NoError(t, h.Process(micFrame, refFrame))
		if stats := h.Stats(); stats.Realignments != prevRealign {
			prevRealign = stats.Realignments
			if f > switchFrame && resetFrame < 0 {
				resetFrame = f
			}
		}
	}
	stats := h.Stats()
	t.Logf("resetFrame=%d delayAfterSwitch=%dms finalStats=%+v", resetFrame, (resetFrame-switchFrame)*10, stats)
	require.Greater(t, resetFrame, gapFrame, "gap must clear candidate progress and delay recovery")
	require.Equal(t, 2, stats.Realignments)
	require.InDelta(t, float64(newLag), float64(inner.align.lag), float64(msToSamples(1)))
	require.InDelta(t, float64(newLag-msToSamples(10)), float64(inner.align.shift), float64(msToSamples(1)))
}
