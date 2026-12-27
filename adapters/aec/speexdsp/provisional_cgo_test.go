//go:build cgo

package speexdsp

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

type provisionalStreamSample struct {
	frame      int
	ev         ports.EchoEvidence
	calibrated bool
}

func collectProvisionalStream(t *testing.T, factoryOpts []Option, echoOpts ports.EchoOptions, ref, mic []float32) ([]provisionalStreamSample, ports.EchoStats) {
	t.Helper()
	c, err := NewFactory(factoryOpts...).New(context.Background(), echoOpts)
	require.NoError(t, err)
	defer c.Close()
	frames := min(len(ref), len(mic)) / frameSize
	out := make([]provisionalStreamSample, 0, frames)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	for f := 0; f < frames; f++ {
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		ev, err := c.Process(micFrame, refFrame)
		require.NoError(t, err)
		out = append(out, provisionalStreamSample{frame: f, ev: ev, calibrated: c.Stats().Calibrated})
	}
	return out, c.Stats()
}

func TestProvisionalStartupEchoOnlyBeforeCalibration(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	samples, stats := collectProvisionalStream(t, nil, evidenceEchoOptions(0), ref, mic)
	fps := sampleRate / frameSize

	firstCalibrated, firstSupported, firstProvFresh, firstProvHigh := -1, -1, -1, -1
	var firstFreshEv, high ports.ProvisionalEchoEvidence
	for _, s := range samples {
		if s.calibrated && firstCalibrated < 0 {
			firstCalibrated = s.frame
		}
		if s.ev.Supported && firstSupported < 0 {
			firstSupported = s.frame
		}
		if s.ev.Provisional.Fresh && firstProvFresh < 0 {
			firstProvFresh = s.frame
			firstFreshEv = s.ev.Provisional
		}
		if s.ev.Provisional.Fresh && s.ev.Provisional.Coherence > 0.5 && firstProvHigh < 0 {
			firstProvHigh = s.frame
			high = s.ev.Provisional
		}
	}
	t.Logf("calibrated %d (%.2fs), supported %d (%.2fs), prov fresh %d (%.2fs), prov high %d (%.2fs) coh %.3f lag %.2fms second %.3f@%.2fms maxlag %.1fms stable %v stats %+v",
		firstCalibrated, float64(firstCalibrated)/float64(fps),
		firstSupported, float64(firstSupported)/float64(fps),
		firstProvFresh, float64(firstProvFresh)/float64(fps),
		firstProvHigh, float64(firstProvHigh)/float64(fps),
		high.Coherence, float64(high.LagSamples)*1000/sampleRate,
		high.SecondPeakCoherence, float64(high.SecondPeakLagSamples)*1000/sampleRate,
		float64(high.MaxLagSamples)*1000/sampleRate, high.LagStable, stats)
	require.True(t, stats.Calibrated)
	require.GreaterOrEqual(t, firstCalibrated, 0)
	wantFirstFresh := (provisionalWindowMs*sampleRate/1000+frameSize)/frameSize - 1
	require.Equal(t, wantFirstFresh, firstProvFresh, "first fresh frame requires window+preprocessor output delay history")
	require.Zero(t, firstFreshEv.MaxLagSamples, "first candidate searches acoustic lag 0 only")
	require.GreaterOrEqual(t, firstProvHigh, 0, "provisional evidence must detect warm-up echo before calibration")
	require.Less(t, firstProvHigh, firstCalibrated)
	require.Less(t, firstProvHigh, fps, "detection must occur in the first second")
	require.InDelta(t, 48, float64(high.LagSamples)*1000/sampleRate, 2.0)
	require.Greater(t, high.Coherence, 0.6)
	require.Less(t, high.SecondPeakCoherence, high.Coherence)
	stableWarmup := false
	for _, s := range samples {
		if s.frame < firstCalibrated && s.ev.Provisional.Fresh && s.ev.Provisional.LagStable &&
			absInt(s.ev.Provisional.LagSamples-msToSamples(48)) <= msToSamples(2) {
			stableWarmup = true
		}
	}
	require.True(t, stableWarmup, "warm-up candidates must report a stable echo delay")
	// Established evidence stays explicitly unsupported before calibration.
	for _, s := range samples {
		if !s.calibrated {
			require.False(t, s.ev.Supported)
			require.False(t, s.ev.Fresh)
		}
	}
}

func TestProvisionalWarmupDoubleTalkLowersCoherence(t *testing.T) {
	ref := loopClip(speechLike(2*sampleRate, 7), 2*sampleRate, 0.4)
	n := len(ref)
	noise := whiteNoise(n, 0.004, 11)
	echoMicSig := echoMic(ref, msToSamples(48), echoGain(0.25), noise)
	near := whiteNoise(n, 0.25, 99)
	dtMic := append([]float32(nil), echoMicSig...)
	for i := msToSamples(200); i < n; i++ {
		dtMic[i] += near[i]
	}
	echoSamples, _ := collectProvisionalStream(t, nil, evidenceEchoOptions(0), ref, echoMicSig)
	dtSamples, _ := collectProvisionalStream(t, nil, evidenceEchoOptions(0), ref, dtMic)
	fps := sampleRate / frameSize
	echoSum, dtSum := 0.0, 0.0
	echoCount, dtCount := 0, 0
	for f := 30; f < 60 && f < fps; f++ {
		if echoSamples[f].ev.Provisional.Fresh {
			echoSum += echoSamples[f].ev.Provisional.Coherence
			echoCount++
		}
		if dtSamples[f].ev.Provisional.Fresh {
			dtSum += dtSamples[f].ev.Provisional.Coherence
			dtCount++
		}
	}
	require.Positive(t, echoCount)
	require.Positive(t, dtCount)
	echoMean := echoSum / float64(echoCount)
	dtMean := dtSum / float64(dtCount)
	t.Logf("warm-up 0.3-0.6s coherence mean: echo-only %.3f (%d) double-talk %.3f (%d)", echoMean, echoCount, dtMean, dtCount)
	require.Greater(t, echoMean, 0.4)
	require.Less(t, dtMean, echoMean-0.15, "uncorrelated near-end speech must lower warm-up provisional coherence")
}

func TestProvisionalInvalidationAndRealignment(t *testing.T) {
	const switchSeconds = 3
	n := 6 * sampleRate
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.004, 11)
	mic := make([]float32, n)
	switchAt := switchSeconds * sampleRate
	for i := range mic {
		lag := msToSamples(48)
		if i >= switchAt {
			lag = msToSamples(80)
		}
		if i >= lag {
			mic[i] = 0.25 * ref[i-lag]
		}
		mic[i] += noise[i]
	}
	c, err := NewFactory().New(context.Background(), evidenceEchoOptions(0))
	require.NoError(t, err)
	defer c.Close()
	canceller := c.(*Canceller)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	process := func(frame int) ports.EchoEvidence {
		off := frame * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		ev, err := c.Process(micFrame, refFrame)
		require.NoError(t, err)
		return ev
	}
	fps := sampleRate / frameSize
	var ev ports.EchoEvidence
	for f := 0; f < 3*fps; f++ {
		ev = process(f)
	}
	require.True(t, canceller.align.calibrated)
	require.True(t, ev.Supported)

	statsBefore := c.Stats()
	c.InvalidateEvidence()
	require.Equal(t, statsBefore, c.Stats(), "invalidation must not change alignment or filter stats")
	ev = process(3 * fps)
	require.True(t, ev.RefActive)
	require.False(t, ev.Provisional.Fresh)
	require.Zero(t, ev.Provisional.Coherence)
	require.Zero(t, ev.Provisional.LagSamples)
	// Provisional evidence refills without waiting for calibration or lag confirmation.
	refilled := false
	for f := 3*fps + 1; f < 4*fps; f++ {
		ev = process(f)
		if ev.Provisional.Fresh {
			refilled = true
			break
		}
	}
	require.True(t, refilled)

	// Trigger a realignment; both established and provisional evidence are
	// invalidated on that frame without changing alignment any further.
	for f := 4 * fps; f < 5*fps; f++ {
		process(f)
	}
	canceller.align.sinceAttempt = canceller.align.cfg.minInterval
	realignFrame := 5 * fps
	ev = process(realignFrame)
	require.True(t, canceller.align.realignments > 0, "fixture must trigger a realignment")
	require.False(t, ev.Supported)
	require.False(t, ev.Provisional.Fresh)
	require.Zero(t, ev.Provisional.Coherence)
	refilled = false
	for f := realignFrame + 1; f < realignFrame+fps; f++ {
		ev = process(f)
		if ev.Provisional.Fresh && ev.Provisional.Coherence > 0.2 {
			refilled = true
			break
		}
	}
	require.True(t, refilled, "provisional evidence must refill after realignment reset")
}

func TestProvisionalDoesNotChangeOutputOrAlignment(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	offOpts := echoOptions(0)
	onOpts := evidenceEchoOptions(0)
	offOut, offStats := runCanceller(t, nil, offOpts, ref, mic)
	onOut, onStats := runCanceller(t, nil, onOpts, ref, mic)
	require.Equal(t, offOut, onOut, "evidence computation must not alter cleaned samples")
	require.Equal(t, offStats, onStats, "evidence computation must not alter alignment")
}
