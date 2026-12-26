//go:build cgo

package speexdsp

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func evidenceEchoOptions(hintMs int) ports.EchoOptions {
	return ports.EchoOptions{
		LatencyHint: time.Duration(hintMs) * time.Millisecond,
		Evidence:    true,
	}
}

type evidenceSample struct {
	frameIndex int
	ev         ports.EchoEvidence
	calibrated bool
}

func collectEvidence(t *testing.T, factoryOpts []Option, echoOpts ports.EchoOptions, ref, mic []float32) ([]evidenceSample, ports.EchoStats) {
	t.Helper()
	c, err := NewFactory(factoryOpts...).New(context.Background(), echoOpts)
	require.NoError(t, err)
	defer c.Close()

	frames := min(len(ref), len(mic)) / frameSize
	samples := make([]evidenceSample, 0, frames)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	for f := 0; f < frames; f++ {
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		ev, err := c.Process(micFrame, refFrame)
		require.NoError(t, err)
		samples = append(samples, evidenceSample{
			frameIndex: f,
			ev:         ev,
			calibrated: c.Stats().Calibrated,
		})
	}
	return samples, c.Stats()
}

func evidenceRangeStats(samples []evidenceSample, fromFrame, toFrame int) (supported, total int, minC, meanC, maxC float64) {
	minC = 1
	for _, s := range samples {
		if s.frameIndex < fromFrame || s.frameIndex >= toFrame {
			continue
		}
		total++
		if !s.ev.Supported || !s.ev.RefActive {
			continue
		}
		supported++
		minC = min(minC, s.ev.Coherence)
		maxC = max(maxC, s.ev.Coherence)
		meanC += s.ev.Coherence
	}
	if supported > 0 {
		meanC /= float64(supported)
	} else {
		minC = 0
	}
	return supported, total, minC, meanC, maxC
}

func TestEvidenceEchoOnlyFixture(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	samples, stats := collectEvidence(t, nil, evidenceEchoOptions(0), ref, mic)
	framesPerSecond := sampleRate / frameSize

	firstSupported, firstCalibrated := -1, -1
	for _, s := range samples {
		if s.calibrated && firstCalibrated < 0 {
			firstCalibrated = s.frameIndex
		}
		if s.ev.Supported && firstSupported < 0 {
			firstSupported = s.frameIndex
		}
	}
	steadySupported, steadyTotal, minC, meanC, maxC := evidenceRangeStats(samples, 4*framesPerSecond, 8*framesPerSecond)
	t.Logf("calibrated at frame %d (%.2fs), first supported frame %d (%.2fs), steady supported %d/%d coherence min %.3f mean %.3f max %.3f stats %+v",
		firstCalibrated, float64(firstCalibrated)/float64(framesPerSecond),
		firstSupported, float64(firstSupported)/float64(framesPerSecond),
		steadySupported, steadyTotal, minC, meanC, maxC, stats)

	require.True(t, stats.Calibrated)
	require.GreaterOrEqual(t, firstCalibrated, 0)
	require.Greater(t, firstSupported, firstCalibrated, "evidence requires calibrated alignment and a filled window")
	for _, s := range samples {
		if !s.calibrated {
			require.False(t, s.ev.Supported, "uncalibrated frame %d must not be supported", s.frameIndex)
		}
	}
	require.Greater(t, steadySupported, steadyTotal*9/10)
	// The aligner correlation is high but the cleaned residual (noise and
	// nonlinear distortion) is only weakly coherent: the evidence is a fresh
	// clean-vs-reference measurement, not the aligner's calibration number.
	require.Greater(t, stats.Correlation, 0.9)
	require.Greater(t, meanC, 0.05)
	require.Less(t, meanC, stats.Correlation-0.5)
	require.Greater(t, maxC, 0.1)
	require.GreaterOrEqual(t, minC, 0.0)
}

func TestEvidenceDoubleTalkFixture(t *testing.T) {
	const (
		totalSeconds = 8
		dtStart      = 4
		dtEnd        = 6
	)
	n := totalSeconds * sampleRate
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.004, 11)
	echoMicSig := echoMic(ref, msToSamples(48), echoGain(0.25), noise)
	mic := append([]float32(nil), echoMicSig...)
	near := loopClip(speechLike(2*sampleRate, 99), n, 0.4)
	for i := dtStart * sampleRate; i < dtEnd*sampleRate; i++ {
		mic[i] += near[i]
	}

	echoSamples, _ := collectEvidence(t, nil, evidenceEchoOptions(48), ref, echoMicSig)
	dtSamples, _ := collectEvidence(t, nil, evidenceEchoOptions(48), ref, mic)
	fps := sampleRate / frameSize
	echoSup, echoTot, echoMin, echoMean, echoMax := evidenceRangeStats(echoSamples, (dtStart-1)*fps, (dtEnd+1)*fps)
	dtSup, dtTot, dtMin, dtMean, dtMax := evidenceRangeStats(dtSamples, dtStart*fps, dtEnd*fps)

	// Compare a narrower core of the double-talk episode away from boundaries.
	coreFrom := (dtStart*fps + fps/2)
	coreTo := (dtEnd*fps - fps/2)
	coreSup, coreTot, coreMin, coreMean, coreMax := evidenceRangeStats(dtSamples, coreFrom, coreTo)
	t.Logf("echo-only supported %d/%d coh min %.3f mean %.3f max %.3f", echoSup, echoTot, echoMin, echoMean, echoMax)
	t.Logf("double-talk supported %d/%d coh min %.3f mean %.3f max %.3f", dtSup, dtTot, dtMin, dtMean, dtMax)
	t.Logf("double-talk core supported %d/%d coh min %.3f mean %.3f max %.3f", coreSup, coreTot, coreMin, coreMean, coreMax)
	require.Greater(t, echoMean, 0.05)
	require.Greater(t, echoMean, coreMean+0.03, "echo-only coherence must exceed double-talk coherence")
	require.Greater(t, echoMax, coreMax+0.05, "echo-only peak coherence must exceed double-talk peak")
}

func TestEvidenceResetAndInactiveReferenceFixture(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	_, _ = ref, mic

	t.Run("startup and reset invalidate evidence", func(t *testing.T) {
		c, err := NewFactory().New(context.Background(), evidenceEchoOptions(0))
		require.NoError(t, err)
		defer c.Close()
		micFrame := make([]float32, frameSize)
		refFrame := make([]float32, frameSize)
		framesPerSecond := sampleRate / frameSize

		process := func(start, end int) []ports.EchoEvidence {
			out := make([]ports.EchoEvidence, 0, end-start)
			for f := start; f < end; f++ {
				off := f * frameSize
				copy(micFrame, mic[off:off+frameSize])
				copy(refFrame, ref[off:off+frameSize])
				ev, err := c.Process(micFrame, refFrame)
				require.NoError(t, err)
				out = append(out, ev)
			}
			return out
		}

		// Before calibration, evidence is unsupported.
		startup := process(0, framesPerSecond/4)
		for i, ev := range startup {
			require.True(t, ev.RefActive, "frame %d", i)
			require.False(t, ev.Supported, "startup frame %d", i)
		}
		// After calibration and fill, evidence is supported and stays
		// supported across continuous active frames.
		steady := process(framesPerSecond/4, 4*framesPerSecond)
		last := steady[len(steady)-1]
		require.True(t, last.RefActive)
		require.True(t, last.Supported)
		supportedCount, meanC := 0, 0.0
		for _, ev := range steady[len(steady)-framesPerSecond:] {
			if ev.Supported {
				supportedCount++
				meanC += ev.Coherence
			}
		}
		meanC /= float64(framesPerSecond)
		require.Equal(t, framesPerSecond, supportedCount)
		require.Greater(t, meanC, 0.05)

		// Reset invalidates immediately; the window must refill.
		c.Reset()
		afterReset := process(4*framesPerSecond, 4*framesPerSecond+framesPerSecond)
		require.False(t, afterReset[0].Supported, "first frame after reset")
		require.Zero(t, afterReset[0].Coherence)
		refilled := false
		for _, ev := range afterReset {
			if ev.Supported {
				refilled = true
				break
			}
		}
		require.True(t, refilled, "window must refill after reset")

		// Inactive reference frame: unsupported immediately.
		zeroRef := make([]float32, frameSize)
		zeroMic := make([]float32, frameSize)
		clear(zeroRef)
		ev, err := c.Process(zeroMic, zeroRef)
		require.NoError(t, err)
		require.False(t, ev.RefActive)
		require.False(t, ev.Supported)
		require.Zero(t, ev.Coherence)
	})

}

func TestEvidenceLeakWindowAfterReset(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	c, err := NewFactory(WithEvidenceWindow(100), WithEvidenceInterval(10)).New(context.Background(), evidenceEchoOptions(48))
	require.NoError(t, err)
	defer c.Close()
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
	framesPerSecond := sampleRate / frameSize
	for f := 0; f < 4*framesPerSecond; f++ {
		process(f)
	}
	steady := process(4*framesPerSecond - 1)
	require.True(t, steady.Supported)

	// Reset makes the adaptive filter unconverged: the leak is loud and
	// coherent with the delayed reference once the short window fills.
	c.Reset()
	firstSupported := -1
	var leakEv ports.EchoEvidence
	for f := 4 * framesPerSecond; f < 5*framesPerSecond; f++ {
		ev := process(f)
		if ev.Supported && firstSupported < 0 {
			firstSupported = f
			leakEv = ev
			break
		}
	}
	require.GreaterOrEqual(t, firstSupported, 4*framesPerSecond)
	t.Logf("leak evidence first supported at +%d frames: coherence %.3f cleanRMS %.5f",
		firstSupported-4*framesPerSecond, leakEv.Coherence, leakEv.CleanRMS)
	require.True(t, leakEv.RefActive)
	require.True(t, leakEv.Supported)
	require.Greater(t, leakEv.Coherence, 0.35, "unconverged leak must be coherent with the delayed reference")
	require.Greater(t, leakEv.CleanRMS, 0.001, "leak window is loud before the filter reconverges")
}

func TestEvidenceInvalidatedByRealignment(t *testing.T) {
	const (
		totalSeconds  = 8
		switchSeconds = 4
	)
	n := totalSeconds * sampleRate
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
			mic[i] = float32(0.25 * float64(ref[i-lag]))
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
	framesPerSecond := sampleRate / frameSize
	var ev ports.EchoEvidence
	for f := 0; f < 3*framesPerSecond; f++ {
		ev = process(f)
	}
	require.True(t, ev.Supported)
	require.True(t, canceller.align.calibrated)

	// Feed the new lag for longer than the calibration window, then force a
	// re-check. The accepted realignment resets the filter and invalidates
	// evidence until a complete window under the new lag is filled.
	for f := 3 * framesPerSecond; f < 6*framesPerSecond; f++ {
		process(f)
	}
	before := canceller.align.realignments
	canceller.align.sinceAttempt = canceller.align.cfg.minInterval
	ev = process(6 * framesPerSecond)
	require.Greater(t, canceller.align.realignments, before, "test fixture must trigger a realignment")
	require.False(t, ev.Supported, "realignment must invalidate echo evidence")
	require.Zero(t, ev.Coherence)

	refilled := false
	for f := 6*framesPerSecond + 1; f < 7*framesPerSecond; f++ {
		ev = process(f)
		if ev.Supported {
			refilled = true
			break
		}
	}
	require.True(t, refilled, "evidence must refill under the new alignment")
}

func TestCancellerProcessNoAllocsWithEvidence(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	c, err := NewFactory().New(context.Background(), evidenceEchoOptions(48))
	require.NoError(t, err)
	defer c.Close()

	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	// Warm up calibration and the evidence window.
	for f := 0; f < 3*(sampleRate/frameSize); f++ {
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		_, err := c.Process(micFrame, refFrame)
		require.NoError(t, err)
	}
	offsets := make([]int, 0, sampleRate/frameSize)
	for f := 3 * (sampleRate / frameSize); f < 4*(sampleRate/frameSize); f++ {
		offsets = append(offsets, f*frameSize)
	}
	allocs := testing.AllocsPerRun(20, func() {
		for _, off := range offsets {
			copy(micFrame, mic[off:off+frameSize])
			copy(refFrame, ref[off:off+frameSize])
			_, err := c.Process(micFrame, refFrame)
			if err != nil {
				t.Fatal(err)
			}
		}
	})
	require.Zero(t, allocs)
}

func TestEvidenceOptInDefaultOff(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	off, err := NewFactory().New(context.Background(), echoOptions(48))
	require.NoError(t, err)
	defer off.Close()
	on, err := NewFactory().New(context.Background(), evidenceEchoOptions(48))
	require.NoError(t, err)
	defer on.Close()

	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	sawEnabled := false
	for f := 0; f < 4*(sampleRate/frameSize); f++ {
		offFrame := f * frameSize
		copy(micFrame, mic[offFrame:offFrame+frameSize])
		copy(refFrame, ref[offFrame:offFrame+frameSize])
		evOff, err := off.Process(micFrame, refFrame)
		require.NoError(t, err)
		require.Equal(t, ports.EchoEvidence{}, evOff, "evidence is opt-in and default off")

		copy(micFrame, mic[offFrame:offFrame+frameSize])
		copy(refFrame, ref[offFrame:offFrame+frameSize])
		evOn, err := on.Process(micFrame, refFrame)
		require.NoError(t, err)
		if evOn.Supported {
			sawEnabled = true
		}
	}
	require.True(t, sawEnabled)
	require.NotPanics(t, off.InvalidateEvidence)
}

func TestEvidenceFreshCadence(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	c, err := NewFactory(WithEvidenceWindow(100), WithEvidenceInterval(40)).New(
		context.Background(), evidenceEchoOptions(48))
	require.NoError(t, err)
	defer c.Close()
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	var fresh, held int
	for f := 0; f < 2*(sampleRate/frameSize); f++ {
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		ev, err := c.Process(micFrame, refFrame)
		require.NoError(t, err)
		if ev.Supported && ev.Fresh {
			fresh++
		}
		if ev.Supported && !ev.Fresh {
			held++
		}
	}
	t.Logf("fresh %d held %d", fresh, held)
	require.Positive(t, fresh)
	require.Positive(t, held, "held frames must be distinguishable from fresh measurements")
}

func TestInvalidateEvidencePreservesFilter(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	c, err := NewFactory().New(context.Background(), evidenceEchoOptions(48))
	require.NoError(t, err)
	defer c.Close()
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	process := func(frame int) (ports.EchoEvidence, float64) {
		off := frame * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		ev, err := c.Process(micFrame, refFrame)
		require.NoError(t, err)
		return ev, rms(micFrame)
	}
	var ev ports.EchoEvidence
	for f := 0; f < 4*(sampleRate/frameSize); f++ {
		ev, _ = process(f)
	}
	require.True(t, ev.Supported)
	statsBefore := c.Stats()
	c.InvalidateEvidence()
	statsAfter := c.Stats()
	require.Equal(t, statsBefore, statsAfter, "invalidation must not reset alignment or filter stats")
	ev, cleanRMS := process(4 * (sampleRate / frameSize))
	require.True(t, ev.RefActive)
	require.False(t, ev.Supported, "evidence window must restart after invalidation")
	require.Zero(t, ev.Coherence)
	require.Less(t, cleanRMS, 0.001, "adaptive filter must remain converged, not reset by evidence invalidation")
}

func TestEvidencePostGapLagConfirmUnchangedLag(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	c, err := NewFactory().New(context.Background(), evidenceEchoOptions(48))
	require.NoError(t, err)
	defer c.Close()
	canceller := c.(*Canceller)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	process := func(frame int) (ports.EchoEvidence, float64) {
		off := frame * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		ev, err := c.Process(micFrame, refFrame)
		require.NoError(t, err)
		return ev, rms(micFrame)
	}
	fps := sampleRate / frameSize
	for f := 0; f < 4*fps; f++ {
		ev, _ := process(f)
		if f == 4*fps-1 {
			require.True(t, ev.Supported)
		}
	}
	statsBefore := c.Stats()
	c.InvalidateEvidence()
	ev, cleanRMS := process(4 * fps)
	require.False(t, ev.LagConfirmed)
	require.False(t, ev.Supported)
	require.Less(t, cleanRMS, 0.001, "invalidation must not reset the converged filter")
	firstSupported := -1
	for f := 4*fps + 1; f < 8*fps; f++ {
		ev, _ = process(f)
		if ev.Supported && firstSupported < 0 {
			require.True(t, ev.LagConfirmed)
			firstSupported = f - 4*fps
		}
	}
	require.Positive(t, firstSupported, "unchanged lag must confirm after post-gap data")
	require.GreaterOrEqual(t, firstSupported, (canceller.align.cfg.windowSamples+canceller.align.cfg.maxLagSamples)/frameSize-1)
	require.Equal(t, statsBefore, c.Stats(), "lag confirmation must not move shift or realign")
}

func TestEvidencePostGapChangedLagNeverSupportedAtOldLag(t *testing.T) {
	const (
		totalSeconds  = 8
		switchSeconds = 3
	)
	n := totalSeconds * sampleRate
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
	c, err := NewFactory(WithEvidenceWindow(100), WithEvidenceInterval(10)).New(
		context.Background(), evidenceEchoOptions(0))
	require.NoError(t, err)
	defer c.Close()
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
	for f := 0; f < switchSeconds*fps; f++ {
		ev = process(f)
	}
	require.True(t, c.Stats().Calibrated)
	require.True(t, ev.Supported)
	statsBefore := c.Stats()
	require.Equal(t, 48*time.Millisecond, statsBefore.Lag)
	require.Equal(t, 38*time.Millisecond, statsBefore.Shift)

	// Simulate a reference generation/discontinuity whose lag changed to 80 ms
	// with no intervening silence.
	c.InvalidateEvidence()
	freshDiagnostic := false
	for f := switchSeconds * fps; f < totalSeconds*fps; f++ {
		ev = process(f)
		require.False(t, ev.Supported, "post-gap changed lag must not reuse old lag as supported")
		require.False(t, ev.LagConfirmed, "old lag must stay unconfirmed while new lag dominates")
		if ev.Fresh {
			freshDiagnostic = true
		}
	}
	require.True(t, freshDiagnostic, "diagnostic coherence observations remain distinguishable")
	// The aligner's normal 10 s recheck has not fired, and evidence handling did
	// not reset the filter or shift.
	require.Equal(t, statsBefore, c.Stats())
}

func BenchmarkCancellerProcessWithEvidence(b *testing.B) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	c, err := NewFactory().New(context.Background(), evidenceEchoOptions(48))
	if err != nil {
		b.Fatal(err)
	}
	defer c.Close()
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	// Warm up calibration and the evidence window.
	for f := 0; f < 3*(sampleRate/frameSize); f++ {
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		if _, err := c.Process(micFrame, refFrame); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f := (3*(sampleRate/frameSize) + i%(2*(sampleRate/frameSize))) % (len(mic) / frameSize)
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		if _, err := c.Process(micFrame, refFrame); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCancellerProcessNoEvidence(b *testing.B) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	c, err := NewFactory().New(context.Background(), echoOptions(48))
	if err != nil {
		b.Fatal(err)
	}
	defer c.Close()
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	for f := 0; f < 3*(sampleRate/frameSize); f++ {
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		if _, err := c.Process(micFrame, refFrame); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f := (3*(sampleRate/frameSize) + i%(2*(sampleRate/frameSize))) % (len(mic) / frameSize)
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		if _, err := c.Process(micFrame, refFrame); err != nil {
			b.Fatal(err)
		}
	}
}
