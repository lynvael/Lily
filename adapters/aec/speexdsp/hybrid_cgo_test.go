//go:build cgo

package speexdsp

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
	speex "github.com/lynvael/Lily/third_party/speexdsp"
)

func linearEchoMic(ref []float32, taps []echoTap, noise []float32) []float32 {
	mic := make([]float32, len(ref))
	for i := range mic {
		var echo float64
		for _, tap := range taps {
			lag := tap.lagMs * sampleRate / 1000
			if i >= lag {
				echo += tap.gain * float64(ref[i-lag])
			}
		}
		if noise != nil {
			echo += float64(noise[i])
		}
		mic[i] = float32(echo)
	}
	return mic
}

func maxAbsDiff(a, b []float32) float64 {
	var m float64
	for i := range a {
		d := math.Abs(float64(a[i]) - float64(b[i]))
		if d > m {
			m = d
		}
	}
	return m
}

func processEchoFrames(t *testing.T, c ports.EchoCanceller, ref, mic []float32, onFrame func(frame int, micFrame []float32, ev ports.EchoEvidence)) []float32 {
	t.Helper()
	out := append([]float32(nil), mic...)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	frames := len(out) / frameSize
	for f := 0; f < frames; f++ {
		off := f * frameSize
		copy(micFrame, out[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		ev, err := c.Process(micFrame, refFrame)
		require.NoError(t, err)
		if onFrame != nil {
			onFrame(f, micFrame, ev)
		}
		copy(out[off:off+frameSize], micFrame)
	}
	return out
}

func newHybridTestCanceller(t *testing.T, factoryOpts []Option, echoOpts ports.EchoOptions) *hybridCanceller {
	t.Helper()
	c, err := NewHybridFactory(factoryOpts...).New(context.Background(), echoOpts)
	require.NoError(t, err)
	t.Cleanup(c.Close)
	h, ok := c.(*hybridCanceller)
	require.True(t, ok)
	return h
}

func TestHybridFactoryDefaultsValidationAndLifecycle(t *testing.T) {
	factory := NewHybridFactory()
	require.Equal(t, defaultFilterMs, factory.speex.cfg.FilterMs)
	require.Equal(t, defaultGuardMs, factory.speex.cfg.GuardMs)
	require.True(t, factory.speex.cfg.Preprocess)

	_, err := NewHybridFactory(WithFilterMs(9)).New(context.Background(), ports.EchoOptions{})
	require.ErrorIs(t, err, ports.ErrInvalidRequest)
	_, err = NewHybridFactory().New(context.Background(), ports.EchoOptions{LatencyHint: -time.Millisecond})
	require.ErrorIs(t, err, ports.ErrInvalidRequest)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = NewHybridFactory().New(ctx, ports.EchoOptions{})
	require.ErrorIs(t, err, context.Canceled)

	h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
	inner, ok := h.speex.(*Canceller)
	require.True(t, ok)
	require.Nil(t, inner.evidence)
	require.True(t, h.hasSparseDelay)
	require.NotNil(t, h.sparse)

	noPreprocess := newHybridTestCanceller(t, []Option{WithPreprocess(false)}, ports.EchoOptions{})
	require.False(t, noPreprocess.hasSparseDelay)

	require.Panics(t, func() {
		_, _ = h.Process(make([]float32, frameSize), make([]float32, frameSize-1))
	})
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	ev, err := h.Process(micFrame, refFrame)
	require.NoError(t, err)
	require.Equal(t, ports.EchoEvidence{}, ev)

	require.NotPanics(t, func() { h.Close() })
	require.NotPanics(t, func() { h.Close() })
	require.NotPanics(t, func() { h.Reset() })
	require.NotPanics(t, func() { h.InvalidateEvidence() })
	require.NotPanics(t, func() { h.SetNoiseSuppression(ports.NoiseSuppression{Enabled: false, Db: 5}) })
	require.Panics(t, func() {
		_, _ = h.Process(make([]float32, frameSize), make([]float32, frameSize))
	})
}

func TestHybridStartupSparseDelayAndGain(t *testing.T) {
	tests := []struct {
		name        string
		lagMs       int
		gain        float64
		factoryOpts []Option
		delay       int
	}{
		{name: "5 ms short lag", lagMs: 5, gain: 0.25, delay: frameSize},
		{name: "48 ms direct", lagMs: 48, gain: 0.25, delay: frameSize},
		{name: "48 ms low gain", lagMs: 48, gain: 0.08, delay: frameSize},
		{name: "87 ms delayed", lagMs: 87, gain: 0.18, delay: frameSize},
		{
			name: "preprocess off current-frame alignment", lagMs: 48, gain: 0.25,
			factoryOpts: []Option{WithPreprocess(false)}, delay: 0,
		},
	}
	const durationMs = 1200
	n := durationMs * sampleRate / 1000
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
			mic := linearEchoMic(ref, []echoTap{{lagMs: tc.lagMs, gain: tc.gain}}, whiteNoise(n, 0.001, 11))
			h := newHybridTestCanceller(t, tc.factoryOpts, ports.EchoOptions{})
			calibrated := false
			out := processEchoFrames(t, h, ref, mic, func(_ int, _ []float32, ev ports.EchoEvidence) {
				require.Equal(t, ports.EchoEvidence{}, ev)
				if h.Stats().Calibrated {
					calibrated = true
				}
			})
			require.False(t, calibrated, "1.2 s is before first calibration")
			require.Zero(t, h.weight)
			require.Zero(t, h.handoffAnchor)
			require.Positive(t, h.sparse.searchCalls)

			from := 300 * sampleRate / 1000
			to := 1100 * sampleRate / 1000
			erle := erleDB(mic[from:to], out[from+tc.delay:to+tc.delay])
			t.Logf("startup sparse ERLE %.1f dB lag=%dms gain=%.2f searches=%d",
				erle, tc.lagMs, tc.gain, h.sparse.searchCalls)
			require.GreaterOrEqual(t, erle, 10.0, "progressive sparse must cancel startup echo")
		})
	}
}

func TestHybridHandoffCrossfadeAndBranchParity(t *testing.T) {
	n := 4000 * sampleRate / 1000
	frames := n / frameSize
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	mic := linearEchoMic(ref, []echoTap{{lagMs: 48, gain: 0.25}}, whiteNoise(n, 0.001, 11))

	h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
	stock, err := NewFactory().New(context.Background(), ports.EchoOptions{})
	require.NoError(t, err)
	defer stock.Close()
	sparse := newSparsePredictor()

	outH := make([]float32, n)
	outS := make([]float32, n)
	sparseBlocks := make([][]float32, frames)
	weights := make([]float64, frames)
	calibrated := make([]bool, frames)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	sparseOut := make([]float32, frameSize)
	stockFrame := make([]float32, frameSize)
	sparseIn := make([]float32, frameSize)
	for f := 0; f < frames; f++ {
		off := f * frameSize
		raw := mic[off : off+frameSize]
		copy(micFrame, raw)
		copy(refFrame, ref[off:off+frameSize])
		ev, err := h.Process(micFrame, refFrame)
		require.NoError(t, err)
		require.Equal(t, ports.EchoEvidence{}, ev)
		weights[f] = h.weight
		calibrated[f] = h.Stats().Calibrated
		copy(outH[off:off+frameSize], micFrame)

		copy(stockFrame, raw)
		_, err = stock.Process(stockFrame, refFrame)
		require.NoError(t, err)
		copy(outS[off:off+frameSize], stockFrame)

		copy(sparseIn, raw)
		sparse.process(sparseIn, refFrame, sparseOut)
		sparseBlocks[f] = append([]float32(nil), sparseOut...)
	}

	calFrame := -1
	for f, ok := range calibrated {
		if ok {
			calFrame = f
			break
		}
	}
	require.GreaterOrEqual(t, calFrame, 0)
	anchor := (int64(calFrame) + 1) * int64(frameSize)
	require.Equal(t, anchor, h.handoffAnchor)
	threshold := anchor + hybridHandoffSamples
	require.Zero(t, threshold%int64(frameSize))
	firstMixCall := int(threshold/int64(frameSize)) + 1
	fullCall := firstMixCall + hybridFadeSamples/frameSize - 1
	require.Less(t, fullCall, frames)
	t.Logf("calFrame=%d firstMixCall=%d fullCall=%d", calFrame, firstMixCall, fullCall)

	require.Zero(t, weights[0])
	for f := 1; f < firstMixCall; f++ {
		require.Zero(t, weights[f], "frame %d", f)
		require.Zero(t, maxAbsDiff(outH[f*frameSize:(f+1)*frameSize], sparseBlocks[f-1]),
			"pre-handoff frame %d must be delayed sparse output", f)
	}
	require.Zero(t, maxAbsDiff(outH[:frameSize], outS[:frameSize]))

	weight := 0.0
	for f := firstMixCall; f <= fullCall; f++ {
		blk := outH[f*frameSize : (f+1)*frameSize]
		sp := sparseBlocks[f-1]
		for i := 0; i < frameSize; i++ {
			weight = math.Min(1, weight+hybridFadeStep)
			want := float32((1-weight)*float64(sp[i]) + weight*float64(outS[f*frameSize+i]))
			require.InDelta(t, float64(want), float64(blk[i]), 1e-6,
				"crossfade frame %d sample %d", f, i)
		}
		require.InDelta(t, weight, weights[f], 1e-12)
		weights[f] = weight
	}
	require.InDelta(t, 1.0, weights[fullCall], 1e-12)
	for f := fullCall + 1; f < frames; f++ {
		require.InDelta(t, 1.0, weights[f], 1e-12, "frame %d", f)
		require.Zero(t, maxAbsDiff(outH[f*frameSize:(f+1)*frameSize], outS[f*frameSize:(f+1)*frameSize]),
			"handed-off frame %d must equal Speex output", f)
	}
	lateERLE := erleDB(mic[3500*sampleRate/1000:3900*sampleRate/1000],
		outH[3500*sampleRate/1000+frameSize:3900*sampleRate/1000+frameSize])
	t.Logf("handoff complete ERLE %.1f dB", lateERLE)
	require.GreaterOrEqual(t, lateERLE, 20.0)
}

func TestHybridRealignmentRestartsHandoff(t *testing.T) {
	const (
		totalMs       = 9000
		switchMs      = 4000
		firstLagMs    = 48
		secondLagMs   = 120
		minIntervalMs = 500
	)
	n := totalMs * sampleRate / 1000
	frames := n / frameSize
	switchSample := switchMs * sampleRate / 1000
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.001, 11)
	mic := make([]float32, n)
	for i := range mic {
		lag := firstLagMs * sampleRate / 1000
		if i >= switchSample {
			lag = secondLagMs * sampleRate / 1000
		}
		echo := 0.0
		if i >= lag {
			echo = 0.25 * float64(ref[i-lag])
		}
		mic[i] = float32(echo + float64(noise[i]))
	}

	h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
	inner := h.speex.(*Canceller)
	inner.align.cfg.minInterval = minIntervalMs * sampleRate / 1000

	weights := make([]float64, frames)
	calFrame, realignFrame := -1, -1
	realignAnchor := int64(0)
	for f := 0; f < frames; f++ {
		off := f * frameSize
		micFrame := append([]float32(nil), mic[off:off+frameSize]...)
		refFrame := append([]float32(nil), ref[off:off+frameSize]...)
		_, err := h.Process(micFrame, refFrame)
		require.NoError(t, err)
		weights[f] = h.weight
		stats := h.Stats()
		if stats.Calibrated && calFrame < 0 {
			calFrame = f
		}
		if stats.Realignments >= 2 && realignFrame < 0 {
			realignFrame = f
			realignAnchor = h.handoffAnchor
		}
	}
	require.GreaterOrEqual(t, calFrame, 0)
	require.GreaterOrEqual(t, realignFrame, 0, "expected a realignment after the delay switch")
	require.Less(t, realignFrame, frames-209, "need room for the post-realignment handoff")
	require.Equal(t, (int64(realignFrame)+1)*int64(frameSize), realignAnchor)
	require.InDelta(t, 1.0, weights[realignFrame-1], 1e-12, "first handoff must complete before realignment")
	require.InDelta(t, 0.0, weights[realignFrame+7], 1e-12, "realignment fades back to sparse")
	require.InDelta(t, 0.0, weights[realignFrame+20], 1e-12)
	require.InDelta(t, 0.0, weights[realignFrame+201], 1e-12)
	require.InDelta(t, 1.0/8.0, weights[realignFrame+202], 1e-12)
	require.InDelta(t, 1.0, weights[realignFrame+209], 1e-12)
	require.InDelta(t, 1.0, weights[realignFrame+220], 1e-12)
	t.Logf("calFrame=%d realignFrame=%d weightAfterRealign=%.3f weightSecondHandoff=%.3f",
		calFrame, realignFrame, weights[realignFrame+20], weights[realignFrame+209])
}

func TestHybridInvalidateEvidenceGap(t *testing.T) {
	t.Run("sparse phase clears history and preserves timeline", func(t *testing.T) {
		n := 1200 * sampleRate / 1000
		frames := n / frameSize
		ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
		mic := linearEchoMic(ref, []echoTap{{lagMs: 48, gain: 0.25}}, whiteNoise(n, 0.001, 11))
		h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
		inner := h.speex.(*Canceller)
		require.Nil(t, inner.evidence)

		out := make([]float32, n)
		micFrame := make([]float32, frameSize)
		refFrame := make([]float32, frameSize)
		const invalidateFrame = 20
		var prevBefore []float32
		for f := 0; f < frames; f++ {
			off := f * frameSize
			copy(micFrame, mic[off:off+frameSize])
			copy(refFrame, ref[off:off+frameSize])
			if f == invalidateFrame {
				require.Positive(t, h.sparse.searchCalls)
				require.NotEmpty(t, h.sparse.rawHist)
				require.True(t, h.hasPrevSparse)
				prevBefore = append([]float32(nil), h.prevSparse[:]...)
				blockBefore := h.blockIndex
				statsBefore := h.Stats()
				alignSamplesBefore := inner.align.totalSamples
				h.InvalidateEvidence()
				require.Empty(t, h.sparse.rawHist)
				require.Empty(t, h.sparse.refHist)
				require.Zero(t, h.sparse.refActiveFrames)
				require.Equal(t, blockBefore, h.blockIndex, "timeline must be preserved")
				require.True(t, h.hasPrevSparse, "delayed output timeline must be preserved")
				require.Equal(t, prevBefore, h.prevSparse[:])
				require.Equal(t, statsBefore, h.Stats())
				require.Equal(t, alignSamplesBefore, inner.align.totalSamples, "Speex must not be reset on gap")
			}
			ev, err := h.Process(micFrame, refFrame)
			require.NoError(t, err)
			require.Equal(t, ports.EchoEvidence{}, ev)
			if f == invalidateFrame {
				require.Zero(t, maxAbsDiff(micFrame, prevBefore), "delayed output timeline changed")
				require.Positive(t, inner.align.totalSamples)
			}
			if f == invalidateFrame+1 {
				require.Zero(t, maxAbsDiff(micFrame, mic[off-frameSize:off]),
					"cleared sparse history must pass raw with the same one-frame delay")
			}
			copy(out[off:off+frameSize], micFrame)
		}
		require.Equal(t, int64(frames), h.blockIndex)
		require.Positive(t, h.sparse.searchCalls)
		from := 600 * sampleRate / 1000
		to := 1150 * sampleRate / 1000
		recoveryERLE := erleDB(mic[from:to], out[from+frameSize:to+frameSize])
		t.Logf("post-gap sparse recovery ERLE=%.1f dB searches=%d", recoveryERLE, h.sparse.searchCalls)
		require.GreaterOrEqual(t, recoveryERLE, 8.0)
	})

	t.Run("full handoff preserves Speex and timer", func(t *testing.T) {
		n := 4500 * sampleRate / 1000
		frames := n / frameSize
		ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
		mic := linearEchoMic(ref, []echoTap{{lagMs: 48, gain: 0.25}}, whiteNoise(n, 0.001, 11))
		h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
		stock, err := NewFactory().New(context.Background(), ports.EchoOptions{})
		require.NoError(t, err)
		defer stock.Close()

		outH := make([]float32, n)
		outS := make([]float32, n)
		micFrame := make([]float32, frameSize)
		refFrame := make([]float32, frameSize)
		stockFrame := make([]float32, frameSize)
		const invalidateFrame = 380
		for f := 0; f < frames; f++ {
			off := f * frameSize
			raw := mic[off : off+frameSize]
			copy(micFrame, raw)
			copy(refFrame, ref[off:off+frameSize])
			if f == invalidateFrame {
				require.InDelta(t, 1.0, h.weight, 1e-12)
				before := h.Stats()
				anchorBefore := h.handoffAnchor
				blockBefore := h.blockIndex
				inner := h.speex.(*Canceller)
				alignBefore := inner.align.totalSamples
				prevBefore := append([]float32(nil), h.prevSparse[:]...)
				h.InvalidateEvidence()
				require.Empty(t, h.sparse.rawHist)
				require.Empty(t, h.sparse.refHist)
				require.Equal(t, before, h.Stats())
				require.Equal(t, anchorBefore, h.handoffAnchor)
				require.Equal(t, blockBefore, h.blockIndex)
				require.InDelta(t, 1.0, h.weight, 1e-12)
				require.Equal(t, alignBefore, inner.align.totalSamples)
				require.Equal(t, prevBefore, h.prevSparse[:])
			}
			_, err := h.Process(micFrame, refFrame)
			require.NoError(t, err)
			copy(outH[off:off+frameSize], micFrame)

			copy(stockFrame, raw)
			_, err = stock.Process(stockFrame, refFrame)
			require.NoError(t, err)
			copy(outS[off:off+frameSize], stockFrame)
			if f >= invalidateFrame {
				require.InDelta(t, 1.0, h.weight, 1e-12, "frame %d", f)
			}
		}
		require.Zero(t, maxAbsDiff(outH[invalidateFrame*frameSize:], outS[invalidateFrame*frameSize:]),
			"gap must not reset Speex or restart handoff")
	})
}

func TestHybridResetClearsDelayedOutputHandoffAndRearms(t *testing.T) {
	t.Run("reset clears state and rearms retained calibration", func(t *testing.T) {
		preN := 3600 * sampleRate / 1000
		preRef := loopClip(speechLike(2*sampleRate, 7), preN, 0.4)
		preMic := linearEchoMic(preRef, []echoTap{{lagMs: 48, gain: 0.25}}, whiteNoise(preN, 0.001, 11))
		h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
		stock, err := NewFactory().New(context.Background(), ports.EchoOptions{})
		require.NoError(t, err)
		defer stock.Close()
		processEchoFrames(t, h, preRef, preMic, func(frame int, _ []float32, _ ports.EchoEvidence) {
			off := frame * frameSize
			micFrame := append([]float32(nil), preMic[off:off+frameSize]...)
			refFrame := append([]float32(nil), preRef[off:off+frameSize]...)
			_, err := stock.Process(micFrame, refFrame)
			require.NoError(t, err)
		})
		statsBefore := h.Stats()
		require.True(t, statsBefore.Calibrated)
		require.InDelta(t, 1.0, h.weight, 1e-12)
		require.True(t, h.hasPrevSparse)
		require.NotEmpty(t, h.sparse.rawHist)

		h.Reset()
		stock.Reset()
		require.Equal(t, statsBefore.Lag, h.Stats().Lag)
		require.Equal(t, statsBefore.Shift, h.Stats().Shift)
		require.Equal(t, statsBefore.Realignments, h.Stats().Realignments)
		require.True(t, h.Stats().Calibrated)
		require.Zero(t, h.blockIndex)
		require.Zero(t, h.weight)
		require.False(t, h.hasPrevSparse)
		require.True(t, h.hasPrevStats)
		require.True(t, h.prevStats.Calibrated)
		require.True(t, h.hasHandoffAnchor)
		require.Zero(t, h.handoffAnchor)
		require.Empty(t, h.sparse.rawHist)
		require.Empty(t, h.sparse.refHist)
		require.Zero(t, h.sparse.refActiveFrames)
		for _, v := range h.prevSparse[:] {
			require.Zero(t, v)
		}
		for _, v := range h.sparseOut[:] {
			require.Zero(t, v)
		}

		postN := 3500 * sampleRate / 1000
		postFrames := postN / frameSize
		postRef := loopClip(speechLike(2*sampleRate, 17), postN, 0.4)
		postMic := linearEchoMic(postRef, []echoTap{{lagMs: 48, gain: 0.25}}, whiteNoise(postN, 0.001, 13))
		outH := make([]float32, postN)
		outS := make([]float32, postN)
		weights := make([]float64, postFrames)
		micFrame := make([]float32, frameSize)
		refFrame := make([]float32, frameSize)
		stockFrame := make([]float32, frameSize)
		for f := 0; f < postFrames; f++ {
			off := f * frameSize
			raw := postMic[off : off+frameSize]
			copy(micFrame, raw)
			copy(refFrame, postRef[off:off+frameSize])
			_, err := h.Process(micFrame, refFrame)
			require.NoError(t, err)
			weights[f] = h.weight
			copy(outH[off:off+frameSize], micFrame)

			copy(stockFrame, raw)
			_, err = stock.Process(stockFrame, refFrame)
			require.NoError(t, err)
			copy(outS[off:off+frameSize], stockFrame)
		}
		require.Zero(t, maxAbsDiff(outH[:frameSize], outS[:frameSize]),
			"first post-reset output must be Speex with no stale sparse delay")
		require.Zero(t, weights[200])
		require.InDelta(t, 1.0/8.0, weights[201], 1e-12)
		require.InDelta(t, 1.0, weights[208], 1e-12)
		require.GreaterOrEqual(t, postFrames, 220)
		require.Zero(t, maxAbsDiff(outH[209*frameSize:], outS[209*frameSize:]),
			"retained calibration must re-arm handoff to Speex")
		require.Equal(t, 1, h.Stats().Realignments)
		require.Equal(t, statsBefore.Lag, h.Stats().Lag)
		require.Equal(t, statsBefore.Shift, h.Stats().Shift)
		require.Equal(t, statsBefore.Calibrated, h.Stats().Calibrated)
		lateERLE := erleDB(postMic[2800*sampleRate/1000:3400*sampleRate/1000],
			outH[2800*sampleRate/1000+frameSize:3400*sampleRate/1000+frameSize])
		t.Logf("post-reset handoff weights: w200=%.6f w201=%.6f w208=%.6f lateERLE=%.1f dB",
			weights[200], weights[201], weights[208], lateERLE)
		require.GreaterOrEqual(t, lateERLE, 20.0)
	})

	t.Run("reset before calibration waits for calibration", func(t *testing.T) {
		h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
		h.Reset()
		require.False(t, h.Stats().Calibrated)
		require.False(t, h.hasHandoffAnchor)
		require.False(t, h.hasPrevSparse)
		require.Zero(t, h.weight)
		require.Zero(t, h.blockIndex)
	})
}

func TestHybridSuppressionForwardedAndResetPreserved(t *testing.T) {
	initial := ports.NoiseSuppression{Enabled: true, Db: 20}
	h := newHybridTestCanceller(t, nil, ports.EchoOptions{Suppression: &initial})
	inner := h.speex.(*Canceller)
	require.Equal(t, speex.Suppression{
		Denoise:              true,
		NoiseSuppressDB:      20,
		EchoSuppressDB:       45,
		EchoSuppressActiveDB: 20,
	}, inner.engine.Suppression())

	off := ports.NoiseSuppression{Enabled: false, Db: 5}
	h.SetNoiseSuppression(off)
	require.Equal(t, speex.Suppression{
		Denoise:              false,
		NoiseSuppressDB:      5,
		EchoSuppressDB:       30,
		EchoSuppressActiveDB: 5,
	}, inner.engine.Suppression())

	h.Reset()
	require.Equal(t, speex.Suppression{
		Denoise:              false,
		NoiseSuppressDB:      5,
		EchoSuppressDB:       30,
		EchoSuppressActiveDB: 5,
	}, inner.engine.Suppression(), "hybrid Reset must preserve latest suppression")

	h.SetNoiseSuppression(ports.NoiseSuppression{Enabled: true, Db: 40})
	require.Equal(t, speex.Suppression{
		Denoise:              true,
		NoiseSuppressDB:      40,
		EchoSuppressDB:       65,
		EchoSuppressActiveDB: 40,
	}, inner.engine.Suppression())
	h.Close()
	require.NotPanics(t, func() { h.SetNoiseSuppression(ports.NoiseSuppression{Enabled: false, Db: 0}) })
}

func TestHybridEvidenceUnsupportedZero(t *testing.T) {
	n := 2000 * sampleRate / 1000
	frames := n / frameSize
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	mic := linearEchoMic(ref, []echoTap{{lagMs: 48, gain: 0.25}}, whiteNoise(n, 0.001, 11))

	withEvidence := newHybridTestCanceller(t, nil, ports.EchoOptions{Evidence: true})
	withoutEvidence := newHybridTestCanceller(t, nil, ports.EchoOptions{Evidence: false})
	require.Nil(t, withEvidence.speex.(*Canceller).evidence)
	require.Nil(t, withoutEvidence.speex.(*Canceller).evidence)

	outWith := make([]float32, n)
	outWithout := make([]float32, n)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	for f := 0; f < frames; f++ {
		off := f * frameSize
		raw := mic[off : off+frameSize]
		copy(micFrame, raw)
		copy(refFrame, ref[off:off+frameSize])
		ev, err := withEvidence.Process(micFrame, refFrame)
		require.NoError(t, err)
		require.Equal(t, ports.EchoEvidence{}, ev)
		copy(outWith[off:off+frameSize], micFrame)

		copy(micFrame, raw)
		copy(refFrame, ref[off:off+frameSize])
		ev, err = withoutEvidence.Process(micFrame, refFrame)
		require.NoError(t, err)
		require.Equal(t, ports.EchoEvidence{}, ev)
		copy(outWithout[off:off+frameSize], micFrame)
	}
	require.Zero(t, maxAbsDiff(outWith, outWithout))
	require.True(t, withEvidence.Stats().Calibrated)
	earlyERLE := erleDB(mic[300*sampleRate/1000:1100*sampleRate/1000],
		outWith[300*sampleRate/1000+frameSize:1100*sampleRate/1000+frameSize])
	require.GreaterOrEqual(t, earlyERLE, 10.0, "requesting evidence must not disable AEC")
	t.Logf("evidence requested: calibrated=%v earlyERLE=%.1f dB", withEvidence.Stats().Calibrated, earlyERLE)
}

func TestHybridInactiveReferenceSkipsSearchAndPreservesNearEnd(t *testing.T) {
	t.Run("near only passes delayed raw and skips search", func(t *testing.T) {
		n := 2000 * sampleRate / 1000
		frames := n / frameSize
		ref := make([]float32, n)
		mic := loopClip(speechLike(2*sampleRate, 99), n, 0.2)
		h := newHybridTestCanceller(t, []Option{WithNoiseSuppress(40), WithEchoSuppress(40, 40)}, ports.EchoOptions{})
		out := processEchoFrames(t, h, ref, mic, func(_ int, _ []float32, ev ports.EchoEvidence) {
			require.Equal(t, ports.EchoEvidence{}, ev)
		})
		require.Zero(t, h.sparse.searchCalls, "inactive reference must skip heavy search")
		require.Zero(t, h.weight)
		for f := 1; f < frames; f++ {
			off := f * frameSize
			require.Zero(t, maxAbsDiff(out[off:off+frameSize], mic[off-frameSize:off]),
				"near-only frame %d must pass raw with one-frame delay", f)
		}
		require.Greater(t, rmsDB(out[frameSize:]), rmsDB(mic[:n-frameSize])-0.1,
			"near speech must not be muted")
	})

	t.Run("silence", func(t *testing.T) {
		n := 1000 * sampleRate / 1000
		ref := make([]float32, n)
		mic := make([]float32, n)
		h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
		out := processEchoFrames(t, h, ref, mic, nil)
		require.Zero(t, h.sparse.searchCalls)
		for _, v := range out {
			require.Zero(t, v)
		}
	})

	t.Run("resumes search when reference activates", func(t *testing.T) {
		inactiveN := 1000 * sampleRate / 1000
		activeN := 700 * sampleRate / 1000
		n := inactiveN + activeN
		ref := make([]float32, n)
		mic := loopClip(speechLike(2*sampleRate, 99), inactiveN, 0.2)
		mic = append(mic, make([]float32, activeN)...)
		activeRef := loopClip(speechLike(2*sampleRate, 7), activeN, 0.4)
		activeEcho := linearEchoMic(activeRef, []echoTap{{lagMs: 48, gain: 0.25}},
			whiteNoise(activeN, 0.001, 11))
		copy(ref[inactiveN:], activeRef)
		copy(mic[inactiveN:], activeEcho)
		h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
		out := make([]float32, n)
		micFrame := make([]float32, frameSize)
		refFrame := make([]float32, frameSize)
		frames := n / frameSize
		for f := 0; f < frames; f++ {
			off := f * frameSize
			copy(micFrame, mic[off:off+frameSize])
			copy(refFrame, ref[off:off+frameSize])
			_, err := h.Process(micFrame, refFrame)
			require.NoError(t, err)
			copy(out[off:off+frameSize], micFrame)
			if f == inactiveN/frameSize-1 {
				require.Zero(t, h.sparse.searchCalls)
			}
		}
		require.Positive(t, h.sparse.searchCalls)
		from := inactiveN + 400*sampleRate/1000
		to := inactiveN + 650*sampleRate/1000
		erle := erleDB(mic[from:to], out[from+frameSize:to+frameSize])
		t.Logf("resume searchCalls=%d ERLE=%.1f dB", h.sparse.searchCalls, erle)
		require.GreaterOrEqual(t, erle, 8.0)
	})

	t.Run("double talk preserves near end", func(t *testing.T) {
		n := 1200 * sampleRate / 1000
		ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
		noise := whiteNoise(n, 0.001, 11)
		mic := linearEchoMic(ref, []echoTap{{lagMs: 48, gain: 0.25}}, noise)
		near := loopClip(speechLike(2*sampleRate, 99), n, 0.2)
		from := 300 * sampleRate / 1000
		to := 1100 * sampleRate / 1000
		for i := from; i < to; i++ {
			mic[i] += near[i]
		}
		h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
		out := processEchoFrames(t, h, ref, mic, nil)
		nearLoss := rmsDB(out[from+frameSize:to+frameSize]) - rmsDB(near[from:to])
		t.Logf("sparse-phase double-talk nearLoss=%.2f dB", nearLoss)
		require.GreaterOrEqual(t, nearLoss, -6.0)
		require.LessOrEqual(t, nearLoss, 3.0)
	})
}

func TestHybridHotPathZeroAllocationsAndCPUBudget(t *testing.T) {
	n := 5000 * sampleRate / 1000
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	mic := linearEchoMic(ref, []echoTap{
		{lagMs: 48, gain: 0.25},
		{lagMs: 55, gain: 0.09},
		{lagMs: 79, gain: 0.06},
	}, whiteNoise(n, 0.001, 11))
	h := newHybridTestCanceller(t, nil, ports.EchoOptions{})
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	load := func(frame int) {
		off := frame * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
	}
	for f := 0; f < 160; f++ {
		load(f)
		_, err := h.Process(micFrame, refFrame)
		require.NoError(t, err)
	}
	allocsSteady := testing.AllocsPerRun(3, func() {
		for i := 0; i < 50; i++ {
			load(160 + i)
			if _, err := h.Process(micFrame, refFrame); err != nil {
				panic(err)
			}
		}
	})
	allocsGap := testing.AllocsPerRun(3, func() {
		for i := 0; i < 50; i++ {
			if i == 25 {
				h.InvalidateEvidence()
			}
			load(210 + i)
			if _, err := h.Process(micFrame, refFrame); err != nil {
				panic(err)
			}
		}
	})
	require.Zero(t, allocsSteady)
	require.Zero(t, allocsGap)
	require.Equal(t, sparseHistorySamples, cap(h.sparse.rawHist))
	require.Equal(t, sparseHistorySamples, cap(h.sparse.refHist))
	require.Equal(t, sparseHistorySamples, sparseWindowSamples+sparseMaxLagSamples)

	start := time.Now()
	const latencyFrames = 200
	for i := 0; i < latencyFrames; i++ {
		load(280 + i)
		_, err := h.Process(micFrame, refFrame)
		require.NoError(t, err)
	}
	elapsed := time.Since(start)
	perFrame := elapsed / latencyFrames
	realtimeFactor := (float64(latencyFrames) * 0.010) / elapsed.Seconds()
	t.Logf("hybrid hot path: allocs steady=%.0f gap=%.0f perFrame=%v realtime=%.2fx",
		allocsSteady, allocsGap, perFrame, realtimeFactor)
	require.Less(t, perFrame, hybridFrameBudget)
}
