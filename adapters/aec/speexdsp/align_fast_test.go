package speexdsp

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func echoMicAtLag(ref []float32, lagAt func(int) int, gain float64, noise []float32) []float32 {
	mic := make([]float32, len(ref))
	for i := range mic {
		lag := lagAt(i)
		var echo float64
		if lag >= 0 && i >= lag {
			echo = gain * float64(ref[i-lag])
		}
		if noise != nil {
			echo += float64(noise[i])
		}
		mic[i] = float32(echo)
	}
	return mic
}

func TestSampleHistoryCopyAges(t *testing.T) {
	tests := []struct {
		name      string
		cap       int
		writes    [][]float32
		dstLen    int
		newestAge int
		want      []float32
		wantOK    bool
	}{
		{name: "zero length", cap: 4, dstLen: 0, want: []float32{}, wantOK: true},
		{name: "empty history", cap: 4, dstLen: 2, want: []float32{0, 0}, wantOK: false},
		{name: "latest samples", cap: 5, writes: [][]float32{{1, 2, 3}}, dstLen: 2, want: []float32{2, 3}, wantOK: true},
		{name: "nonzero newest age", cap: 5, writes: [][]float32{{1, 2, 3}}, dstLen: 2, newestAge: 1, want: []float32{1, 2}, wantOK: true},
		{name: "wrapped history", cap: 5, writes: [][]float32{{1, 2, 3}, {4, 5}}, dstLen: 3, want: []float32{3, 4, 5}, wantOK: true},
		{name: "wrapped crossing start", cap: 5, writes: [][]float32{{1, 2, 3, 4, 5}, {6}}, dstLen: 4, want: []float32{3, 4, 5, 6}, wantOK: true},
		{name: "missing age", cap: 5, writes: [][]float32{{1, 2, 3}}, dstLen: 2, newestAge: 2, want: []float32{0, 0}, wantOK: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newSampleHistory(tc.cap)
			for _, w := range tc.writes {
				h.write(w)
			}
			dst := make([]float32, tc.dstLen)
			ok := h.copyAges(dst, tc.newestAge)
			require.Equal(t, tc.wantOK, ok)
			require.Equal(t, tc.want, dst)
		})
	}
}

func fastRecoveryConfig(guardMs int) alignConfig {
	cfg := defaultAlignConfig(sampleRate, frameSize, msToSamples(guardMs), msToSamples(60))
	cfg.minInterval = 100 * sampleRate
	cfg.retryInterval = 100 * sampleRate
	return cfg
}

func fastRecoveryTestStream(n int, lagAt func(int) int, gain float64, seed uint64) (ref, mic []float32) {
	ref = loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	mic = echoMicAtLag(ref, lagAt, gain, whiteNoise(n, 0.001, seed))
	return ref, mic
}

func newFastRecoveryTestAligner(cfg alignConfig, ref, mic []float32, preLen, oldLag, oldShift int) *aligner {
	a := newAligner(cfg, 0)
	a.calibrated = true
	a.lag = oldLag
	a.shift = oldShift
	a.refLag = oldLag
	a.refCorr = 0.99
	a.realignments = 1
	a.micHist.write(mic[:preLen])
	a.refHist.write(ref[:preLen])
	a.totalSamples = preLen
	return a
}

func TestAlignerFastRecovery(t *testing.T) {
	const (
		oldLagMs   = 48
		oldShiftMs = 38
		newLagMs   = 32
		preMs      = 300
		totalMs    = 1500
	)
	newLag := msToSamples(newLagMs)
	preLen := msToSamples(preMs)
	n := msToSamples(totalMs)
	stream := func(lagSamples int) ([]float32, []float32) {
		return fastRecoveryTestStream(n, func(int) int { return lagSamples }, 0.25, 11)
	}

	t.Run("recovers earlier stable hint after blocks and common window", func(t *testing.T) {
		ref, mic := stream(newLag)
		a := newFastRecoveryTestAligner(fastRecoveryConfig(10), ref, mic, preLen, msToSamples(oldLagMs), msToSamples(oldShiftMs))
		realignedAt := -1
		for f := 0; f < 40; f++ {
			off := preLen + f*frameSize
			_, realigned := a.processWithHint(mic[off:off+frameSize], ref[off:off+frameSize], newLag)
			if realigned && realignedAt < 0 {
				realignedAt = f
			}
		}
		require.Equal(t, 27, realignedAt, "3x40 ms blocks plus a 160 ms common window")
		require.Equal(t, newLag, a.lag)
		require.Equal(t, msToSamples(newLagMs-10), a.shift)
		require.Equal(t, 2, a.realignments)
	})

	t.Run("requires earlier than shift margin", func(t *testing.T) {
		hint := msToSamples(37)
		ref, mic := stream(hint)
		a := newFastRecoveryTestAligner(fastRecoveryConfig(10), ref, mic, preLen, msToSamples(oldLagMs), msToSamples(oldShiftMs))
		for f := 0; f < 40; f++ {
			off := preLen + f*frameSize
			_, realigned := a.processWithHint(mic[off:off+frameSize], ref[off:off+frameSize], hint)
			require.False(t, realigned)
			require.Equal(t, -1, a.fastLag)
		}
		require.Equal(t, 1, a.realignments)
	})

	t.Run("accepts exact earlier margin", func(t *testing.T) {
		lag := msToSamples(32)
		ref, mic := stream(lag)
		a := newFastRecoveryTestAligner(fastRecoveryConfig(10), ref, mic, preLen, msToSamples(44), msToSamples(34))
		realignedAt := -1
		for f := 0; f < 40; f++ {
			off := preLen + f*frameSize
			_, realigned := a.processWithHint(mic[off:off+frameSize], ref[off:off+frameSize], lag)
			if realigned && realignedAt < 0 {
				realignedAt = f
			}
		}
		require.Equal(t, 27, realignedAt)
		require.Equal(t, msToSamples(22), a.shift)
	})

	t.Run("deadband rejects small shift change", func(t *testing.T) {
		lag := msToSamples(44)
		ref, mic := stream(lag)
		a := newFastRecoveryTestAligner(fastRecoveryConfig(0), ref, mic, preLen, msToSamples(oldLagMs), msToSamples(oldLagMs))
		for f := 0; f < 40; f++ {
			off := preLen + f*frameSize
			_, realigned := a.processWithHint(mic[off:off+frameSize], ref[off:off+frameSize], lag)
			require.False(t, realigned)
			require.Equal(t, -1, a.fastLag)
		}
		require.Equal(t, 1, a.realignments)
	})

	t.Run("hint change clears candidate", func(t *testing.T) {
		ref, mic := stream(newLag)
		a := newFastRecoveryTestAligner(fastRecoveryConfig(10), ref, mic, preLen, msToSamples(oldLagMs), msToSamples(oldShiftMs))
		for f := 0; f < 5; f++ {
			off := preLen + f*frameSize
			_, realigned := a.processWithHint(mic[off:off+frameSize], ref[off:off+frameSize], newLag)
			require.False(t, realigned)
		}
		require.Equal(t, newLag, a.fastLag)
		off := preLen + 5*frameSize
		_, realigned := a.processWithHint(mic[off:off+frameSize], ref[off:off+frameSize], msToSamples(newLagMs+2))
		require.False(t, realigned)
		require.Equal(t, -1, a.fastLag)
		require.Zero(t, a.fastBlocks)
		require.Equal(t, 1, a.realignments)
	})

	t.Run("pause clears candidate", func(t *testing.T) {
		ref, mic := stream(newLag)
		a := newFastRecoveryTestAligner(fastRecoveryConfig(10), ref, mic, preLen, msToSamples(oldLagMs), msToSamples(oldShiftMs))
		for f := 0; f < 5; f++ {
			off := preLen + f*frameSize
			_, realigned := a.processWithHint(mic[off:off+frameSize], ref[off:off+frameSize], newLag)
			require.False(t, realigned)
		}
		require.Equal(t, newLag, a.fastLag)
		zeros := make([]float32, frameSize)
		_, realigned := a.processWithHint(zeros, zeros, newLag)
		require.False(t, realigned)
		require.Equal(t, -1, a.fastLag)
		require.Zero(t, a.fastBlocks)
	})

	t.Run("close side peak margin rejects", func(t *testing.T) {
		ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
		noise := whiteNoise(n, 0.001, 11)
		oldLag := msToSamples(oldLagMs)
		mic := make([]float32, n)
		for i := range mic {
			var echo float64
			if i >= oldLag {
				echo += 0.25 * float64(ref[i-oldLag])
			}
			if i >= newLag {
				echo += 0.25 * float64(ref[i-newLag])
			}
			mic[i] = float32(echo + float64(noise[i]))
		}
		a := newFastRecoveryTestAligner(fastRecoveryConfig(10), ref, mic, preLen, oldLag, msToSamples(oldShiftMs))
		candidateSeen := false
		for f := 0; f < 80; f++ {
			off := preLen + f*frameSize
			_, realigned := a.processWithHint(mic[off:off+frameSize], ref[off:off+frameSize], newLag)
			require.False(t, realigned)
			if a.fastLag >= 0 {
				candidateSeen = true
			}
		}
		require.True(t, candidateSeen)
		require.Equal(t, 1, a.realignments)
		require.Equal(t, msToSamples(oldShiftMs), a.shift)
	})

	t.Run("deviations do not move regular timer", func(t *testing.T) {
		ref, mic := stream(newLag)
		a := newFastRecoveryTestAligner(fastRecoveryConfig(10), ref, mic, preLen, msToSamples(oldLagMs), msToSamples(oldShiftMs))
		a.sinceAttempt = 1000
		uncorrelated := whiteNoise(n, 0.001, 55)
		for f := 0; f < 30; f++ {
			off := preLen + f*frameSize
			_, realigned := a.processWithHint(uncorrelated[off:off+frameSize], ref[off:off+frameSize], newLag)
			require.False(t, realigned)
		}
		require.Equal(t, 1000+30*frameSize, a.sinceAttempt)
		require.Equal(t, 1, a.realignments)
	})

	t.Run("reset clears candidate", func(t *testing.T) {
		ref, mic := stream(newLag)
		a := newFastRecoveryTestAligner(fastRecoveryConfig(10), ref, mic, preLen, msToSamples(oldLagMs), msToSamples(oldShiftMs))
		for f := 0; f < 5; f++ {
			off := preLen + f*frameSize
			_, realigned := a.processWithHint(mic[off:off+frameSize], ref[off:off+frameSize], newLag)
			require.False(t, realigned)
		}
		require.Equal(t, newLag, a.fastLag)
		a.reset()
		require.Equal(t, -1, a.fastLag)
		require.Zero(t, a.fastBlocks)
		require.False(t, a.fastFinal)
	})

	t.Run("reset clears fresh window hold", func(t *testing.T) {
		ref, mic := stream(newLag)
		a := newFastRecoveryTestAligner(fastRecoveryConfig(10), ref, mic, preLen, msToSamples(oldLagMs), msToSamples(oldShiftMs))
		realignedAt := -1
		for f := 0; f < 30; f++ {
			off := preLen + f*frameSize
			_, realigned := a.processWithHint(mic[off:off+frameSize], ref[off:off+frameSize], newLag)
			if realigned && realignedAt < 0 {
				realignedAt = f
			}
		}
		require.Equal(t, 27, realignedAt)
		require.True(t, a.awaitingFreshWindow)
		a.reset()
		require.False(t, a.awaitingFreshWindow)
		require.Zero(t, a.freshSamples)
	})
}

func TestAlignerFastRecoveryScheduledCheckWaitsForFreshWindow(t *testing.T) {
	const (
		preMs     = 1300
		switchMs  = 1000
		totalMs   = 2600
		dueActive = 1400
	)
	cfg := defaultAlignConfig(sampleRate, frameSize, msToSamples(10), msToSamples(60))
	oldLag := fastTestLagSamples(fastTestOldLagMs)
	newLag := msToSamples(fastTestNewLagMs)
	start := msToSamples(preMs)
	switchAt := start + msToSamples(switchMs)
	n := start + msToSamples(totalMs)
	raw := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	ref := make([]float32, n)
	state, peak := 0.0, 0.0
	for i, v := range raw {
		state += 0.08 * (float64(v) - state)
		ref[i] = float32(state)
		if abs := math.Abs(state); abs > peak {
			peak = abs
		}
	}
	for i := range ref {
		ref[i] = float32(float64(ref[i]) * 0.4 / peak)
	}
	mic := echoMicAtLag(ref, func(i int) int {
		if i < switchAt {
			return oldLag
		}
		return newLag
	}, 0.25, whiteNoise(n, 0.001, 11))

	a := newAligner(cfg, 0)
	a.calibrated = true
	a.lag = oldLag
	a.shift = oldLag - msToSamples(10)
	a.refLag = oldLag
	a.refCorr = 0.99
	a.realignments = 1
	a.sinceAttempt = cfg.minInterval - msToSamples(dueActive)
	a.micHist.write(mic[:start])
	a.refHist.write(ref[:start])
	a.totalSamples = start

	frames := msToSamples(totalMs) / frameSize
	realignedFrames := []int{}
	scheduledFrames := []int{}
	sinceAtFast := -1
	for f := 0; f < frames; f++ {
		off := start + f*frameSize
		hint := -1
		if off >= switchAt {
			hint = newLag
		}
		prevSince := a.sinceAttempt
		_, realigned := a.processWithHint(mic[off:off+frameSize], ref[off:off+frameSize], hint)
		if realigned {
			realignedFrames = append(realignedFrames, f)
			if f == 127 {
				sinceAtFast = a.sinceAttempt
				require.True(t, a.awaitingFreshWindow)
				require.Zero(t, a.freshSamples)
			}
		}
		if prevSince+frameSize >= cfg.minInterval && a.sinceAttempt == 0 {
			scheduledFrames = append(scheduledFrames, f)
		}
	}
	t.Logf("realignedFrames=%v scheduledFrames=%v final lag=%.2fms shift=%.2fms realignments=%d sinceAttempt=%d",
		realignedFrames, scheduledFrames,
		float64(a.lag)*1000/sampleRate, float64(a.shift)*1000/sampleRate,
		a.realignments, a.sinceAttempt)
	require.Equal(t, []int{127}, realignedFrames, "only the fast realignment")
	require.Equal(t, cfg.minInterval-msToSamples(dueActive)+128*frameSize, sinceAtFast,
		"fast realign must keep the regular timer count")
	require.Len(t, scheduledFrames, 1, "the deferred scheduled check must run once")
	require.Equal(t, 127+msToSamples(1000)/frameSize, scheduledFrames[0],
		"the scheduled check waits for windowSamples fresh capture samples")
	require.False(t, a.awaitingFreshWindow)
	require.Zero(t, a.freshSamples)
	require.Equal(t, 2, a.realignments)
	require.Equal(t, newLag-msToSamples(10), a.shift)
	require.InDelta(t, float64(newLag), float64(a.lag), float64(msToSamples(1)))
}

func TestAlignerFastCandidateNoAllocs(t *testing.T) {
	const (
		preMs   = 300
		totalMs = 600
	)
	lag := msToSamples(32)
	preLen := msToSamples(preMs)
	n := msToSamples(totalMs)
	ref, mic := fastRecoveryTestStream(n, func(int) int { return lag }, 0.25, 11)
	a := newFastRecoveryTestAligner(fastRecoveryConfig(10), ref, mic, preLen, msToSamples(48), msToSamples(38))
	micFrame := append([]float32(nil), mic[preLen:preLen+frameSize]...)
	refFrame := append([]float32(nil), ref[preLen:preLen+frameSize]...)
	allocs := testing.AllocsPerRun(20, func() {
		a.clearFastCandidate()
		a.sinceAttempt = 0
		a.totalSamples = 0
		for i := 0; i < 5; i++ {
			a.processWithHint(micFrame, refFrame, lag)
		}
	})
	require.Zero(t, allocs)
}
