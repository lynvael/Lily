//go:build cgo

package speexdsp

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
	speex "github.com/lynvael/Lily/third_party/speexdsp"
)

const convergeERLE = 20.0

func echoOptions(hintMs int) ports.EchoOptions {
	return ports.EchoOptions{LatencyHint: time.Duration(hintMs) * time.Millisecond}
}

func TestCancellerEchoSuppression(t *testing.T) {
	tests := []struct {
		name             string
		lagMs            int
		hintMs           int
		wantRealignments int
	}{
		{name: "short lag no hint", lagMs: 5, hintMs: 0, wantRealignments: 0},
		{name: "48 ms with exact hint", lagMs: 48, hintMs: 48, wantRealignments: 0},
		{name: "48 ms calibrated from scratch", lagMs: 48, hintMs: 0, wantRealignments: 1},
		{name: "150 ms calibrated from scratch", lagMs: 150, hintMs: 0, wantRealignments: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ref, mic := benchmarkSignal(msToSamples(tc.lagMs), 0.25)
			out, stats := runCanceller(t, nil, echoOptions(tc.hintMs), ref, mic)

			converged := erleDB(mic[4*sampleRate:6*sampleRate], out[4*sampleRate:6*sampleRate])
			tail := erleDB(mic[6*sampleRate:], out[6*sampleRate:])
			t.Logf("ERLE 4-6s %.1f dB, 6-8s %.1f dB, stats %+v", converged, tail, stats)
			require.GreaterOrEqual(t, converged, convergeERLE)
			require.GreaterOrEqual(t, tail, convergeERLE)
			require.True(t, stats.Calibrated)
			require.InDelta(t, float64(tc.lagMs), float64(stats.Lag)/float64(time.Millisecond), 1.0)
			require.GreaterOrEqual(t, stats.Correlation, 0.5)
			require.Equal(t, tc.wantRealignments, stats.Realignments)
		})
	}
}

// A 60 ms filter centered on a 47-48 ms echo leaves the whole span (minus the
// 10 ms guard) for the echo-path tail. Leaving shift at 0 truncates reflections
// past 60 ms and loses steady-state ERLE; the first calibration must recenter
// to lag - guard even though the delay itself fits at shift 0.
func TestCalibrationCentersEchoPathTail(t *testing.T) {
	cases := []struct {
		name      string
		lagMs     int
		offsetsMs []int
		gains     []float64
		minERLE   float64
	}{
		{
			name: "direct 48 ms", lagMs: 48,
			offsetsMs: []int{0}, gains: []float64{0.25}, minERLE: 35,
		},
		{
			name: "mild tail 48 ms", lagMs: 48,
			offsetsMs: []int{0, 12, 24, 37, 52},
			gains:     []float64{0.25, 0.09, 0.06, 0.045, 0.03},
			minERLE:   30,
		},
		{
			name: "mild tail 47 ms", lagMs: 47,
			offsetsMs: []int{0, 12, 24, 37, 52},
			gains:     []float64{0.25, 0.09, 0.06, 0.045, 0.03},
			minERLE:   30,
		},
		{
			name: "heavy tail 48 ms", lagMs: 48,
			offsetsMs: []int{0, 7, 14, 22, 32, 47},
			gains:     []float64{0.25, 0.15, 0.11, 0.08, 0.065, 0.05},
			minERLE:   38,
		},
		{
			name: "heavy tail 47 ms", lagMs: 47,
			offsetsMs: []int{0, 7, 14, 22, 32, 47},
			gains:     []float64{0.25, 0.15, 0.11, 0.08, 0.065, 0.05},
			minERLE:   38,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := testSeconds * sampleRate
			ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
			noise := whiteNoise(n, 0.004, 11)
			taps := make([]echoTap, len(tc.offsetsMs))
			for i, off := range tc.offsetsMs {
				taps[i] = echoTap{lagMs: tc.lagMs + off, gain: tc.gains[i]}
			}
			mic := echoMicTaps(ref, taps, noise)

			out, stats := runCanceller(t, nil, echoOptions(0), ref, mic)
			erle := erleDB(mic[4*sampleRate:], out[4*sampleRate:])
			t.Logf("steady ERLE %.1f dB, stats %+v", erle, stats)
			require.True(t, stats.Calibrated)
			require.Equal(t, 1, stats.Realignments, "first calibration recenters once")
			require.InDelta(t, float64(tc.lagMs-10), float64(stats.Shift)/float64(time.Millisecond), 1.0)
			require.InDelta(t, float64(tc.lagMs), float64(stats.Lag)/float64(time.Millisecond), 1.0)
			require.GreaterOrEqual(t, erle, tc.minERLE, "steady-state ERLE with centered filter")
		})
	}
}

// After the first calibration recenters, a later re-check whose NCC peak
// prefers a near-equal side lag must keep the anchored shift and the
// converged filter instead of resetting it.
func TestRecalibrationNearEqualSidePeakDoesNotReset(t *testing.T) {
	const (
		totalSec = 8
		switchS  = 2
	)
	n := totalSec * sampleRate
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.004, 11)
	mic := make([]float32, n)
	switchAt := switchS * sampleRate
	for i := range mic {
		taps := []echoTap{{lagMs: 48, gain: 0.25}}
		if i >= switchAt {
			// Competing echo slightly stronger than the anchored lag.
			taps = append(taps, echoTap{lagMs: 60, gain: 0.26})
		}
		var echo float64
		for _, tap := range taps {
			lag := tap.lagMs * sampleRate / 1000
			if i >= lag {
				echo += tap.gain * float64(ref[i-lag])
			}
		}
		mic[i] = float32(echo) + noise[i]
	}

	c, err := NewFactory().New(context.Background(), echoOptions(0))
	require.NoError(t, err)
	defer c.Close()
	canceller := c.(*Canceller)
	canceller.align.cfg.minInterval = 2 * sampleRate

	out := append([]float32(nil), mic...)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	prev := 0
	for i := 0; i < len(out); i += frameSize {
		copy(micFrame, out[i:i+frameSize])
		copy(refFrame, ref[i:i+frameSize])
		require.NoError(t, c.Process(micFrame, refFrame))
		copy(out[i:i+frameSize], micFrame)
		if r := c.Stats().Realignments; r != prev {
			prev = r
			t.Logf("realign %d at %.2fs lag=%v shift=%v", r, float64(i)/sampleRate, c.Stats().Lag, c.Stats().Shift)
		}
	}
	stats := c.Stats()
	erle := erleDB(mic[6*sampleRate:], out[6*sampleRate:])
	t.Logf("steady ERLE %.1f dB, stats %+v", erle, stats)
	require.Equal(t, 1, stats.Realignments, "side-peak recheck must not reset the filter")
	require.InDelta(t, float64(38*time.Millisecond), float64(stats.Shift), float64(time.Millisecond))
	require.GreaterOrEqual(t, erle, 20.0)
}

func TestPreprocessorRequiredForEchoSuppression(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	withPre, _ := runCanceller(t, []Option{WithPreprocess(true)}, echoOptions(48), ref, mic)
	linear, _ := runCanceller(t, []Option{WithPreprocess(false)}, echoOptions(48), ref, mic)

	preERLE := erleDB(mic[4*sampleRate:], withPre[4*sampleRate:])
	linearERLE := erleDB(mic[4*sampleRate:], linear[4*sampleRate:])
	t.Logf("ERLE with preprocessor %.1f dB, linear only %.1f dB", preERLE, linearERLE)
	require.GreaterOrEqual(t, preERLE, 25.0)
	require.Less(t, linearERLE, 25.0)
	require.GreaterOrEqual(t, preERLE-linearERLE, 8.0)
}

func TestDoubleTalkPreservesNearEndAndRecovers(t *testing.T) {
	const (
		totalSeconds = 12
		dtStart      = 5
		dtEnd        = 9
	)
	n := totalSeconds * sampleRate
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.004, 11)
	mic := echoMic(ref, msToSamples(48), echoGain(0.25), noise)
	near := loopClip(speechLike(2*sampleRate, 99), n, 0.4)
	for i := dtStart * sampleRate; i < dtEnd*sampleRate; i++ {
		mic[i] += near[i]
	}

	out, stats := runCanceller(t, nil, echoOptions(48), ref, mic)
	seg := func(a, b int) float64 {
		return erleDB(mic[a*sampleRate:b*sampleRate], out[a*sampleRate:b*sampleRate])
	}
	preERLE := seg(3, 5)
	nearLoss := rmsDB(out[dtStart*sampleRate:dtEnd*sampleRate]) - rmsDB(near[dtStart*sampleRate:dtEnd*sampleRate])
	postERLE := seg(10, 12)
	t.Logf("pre-DT ERLE %.1f dB, DT near-end loss %.1f dB, post-DT ERLE %.1f dB, stats %+v",
		preERLE, nearLoss, postERLE, stats)
	require.GreaterOrEqual(t, preERLE, 25.0)
	require.GreaterOrEqual(t, nearLoss, -6.0, "near-end speech must survive double-talk")
	require.LessOrEqual(t, nearLoss, 3.0, "double-talk output must not exceed near-end speech")
	require.GreaterOrEqual(t, postERLE, 15.0, "must recover after double-talk")
}

func TestGainStepRecovers(t *testing.T) {
	const gainStepSample = 4
	n := testSeconds * sampleRate
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.004, 11)
	mic := echoMic(ref, msToSamples(48), func(i int) float64 {
		if i < gainStepSample*sampleRate {
			return 0.25
		}
		return 0.08
	}, noise)

	out, _ := runCanceller(t, nil, echoOptions(48), ref, mic)
	seg := func(a, b int) float64 {
		return erleDB(mic[a*sampleRate:b*sampleRate], out[a*sampleRate:b*sampleRate])
	}
	before, dip, after := seg(2, 4), seg(4, 5), seg(6, 8)
	t.Logf("gain step ERLE: before %.1f dB, dip %.1f dB, recovered %.1f dB", before, dip, after)
	require.GreaterOrEqual(t, before, convergeERLE)
	require.GreaterOrEqual(t, after, 15.0)
}

func TestFilterGuardTolerance(t *testing.T) {
	const (
		actualLagMs = 28
		hintMs      = 48 // echo arrives 20 ms earlier than the hint
	)
	ref, mic := benchmarkSignal(msToSamples(actualLagMs), 0.25)
	tests := []struct {
		name         string
		filterMs     int
		guardMs      int
		earlyMin     float64
		earlyMax     float64
		convergedMin float64
	}{
		{
			name:     "60/10 cannot cover echo earlier than its guard before calibration",
			filterMs: 60, guardMs: 10, earlyMax: 10, convergedMin: convergeERLE,
		},
		{
			name:     "120/30 covers echo 20 ms earlier than the hint before calibration",
			filterMs: 120, guardMs: 30, earlyMin: 12, earlyMax: 100, convergedMin: convergeERLE,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			opts := []Option{WithFilterMs(tc.filterMs), WithGuardMs(tc.guardMs)}
			out, stats := runCanceller(t, opts, echoOptions(hintMs), ref, mic)
			early := erleDB(mic[sampleRate/5:6*sampleRate/5], out[sampleRate/5:6*sampleRate/5])
			converged := erleDB(mic[2*sampleRate:4*sampleRate], out[2*sampleRate:4*sampleRate])
			t.Logf("early ERLE %.1f dB (0.2-1.2 s), calibrated ERLE %.1f dB, stats %+v", early, converged, stats)
			require.GreaterOrEqual(t, early, tc.earlyMin)
			require.LessOrEqual(t, early, tc.earlyMax)
			require.GreaterOrEqual(t, converged, tc.convergedMin)
			require.True(t, stats.Calibrated)
			require.InDelta(t, float64(actualLagMs), float64(stats.Lag)/float64(time.Millisecond), 1.0)
		})
	}
}

func TestFilterGuardConfigsSanity(t *testing.T) {
	configs := []struct {
		name     string
		filterMs int
		guardMs  int
	}{
		{name: "default 60/10", filterMs: 60, guardMs: 10},
		{name: "wide 120/30", filterMs: 120, guardMs: 30},
	}
	paths := []struct {
		name   string
		lagMs  int
		hintMs int
	}{
		{name: "48 ms with hint", lagMs: 48, hintMs: 48},
		{name: "48 ms calibrated", lagMs: 48, hintMs: 0},
		{name: "150 ms calibrated", lagMs: 150, hintMs: 0},
	}
	for _, cfg := range configs {
		for _, path := range paths {
			t.Run(cfg.name+"/"+path.name, func(t *testing.T) {
				ref, mic := benchmarkSignal(msToSamples(path.lagMs), 0.25)
				opts := []Option{WithFilterMs(cfg.filterMs), WithGuardMs(cfg.guardMs)}
				out, stats := runCanceller(t, opts, echoOptions(path.hintMs), ref, mic)
				got := erleDB(mic[6*sampleRate:], out[6*sampleRate:])
				t.Logf("ERLE %.1f dB, stats %+v", got, stats)
				require.GreaterOrEqual(t, got, convergeERLE)
				require.True(t, stats.Calibrated)
			})
		}
	}
}

func TestCancellerResetAndClose(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	c, err := NewFactory().New(context.Background(), echoOptions(48))
	require.NoError(t, err)

	processStream := func() []float32 {
		out := append([]float32(nil), mic...)
		micFrame := make([]float32, frameSize)
		refFrame := make([]float32, frameSize)
		for i := 0; i < len(out); i += frameSize {
			n := min(frameSize, len(out)-i)
			clear(micFrame)
			clear(refFrame)
			copy(micFrame, out[i:i+n])
			copy(refFrame, ref[i:min(i+frameSize, len(ref))])
			require.NoError(t, c.Process(micFrame, refFrame))
			copy(out[i:i+n], micFrame[:n])
		}
		return out
	}

	first := processStream()
	require.GreaterOrEqual(t, erleDB(mic[4*sampleRate:], first[4*sampleRate:]), convergeERLE)
	before := c.Stats()
	require.True(t, before.Calibrated)

	c.Reset()
	c.Reset()
	require.Equal(t, before.Lag, c.Stats().Lag)
	second := processStream()
	require.GreaterOrEqual(t, erleDB(mic[4*sampleRate:], second[4*sampleRate:]), convergeERLE)

	require.Panics(t, func() {
		_ = c.Process(make([]float32, frameSize), make([]float32, frameSize-1))
	})

	require.NotPanics(t, func() { c.Close() })
	require.NotPanics(t, func() { c.Close() })
	require.NotPanics(t, func() { c.Reset() })
	require.Panics(t, func() {
		_ = c.Process(make([]float32, frameSize), make([]float32, frameSize))
	})
}

func TestStatsFromLatencyHint(t *testing.T) {
	tests := []struct {
		name      string
		hintMs    int
		wantLagMs float64
		wantShift time.Duration
	}{
		{name: "zero hint", hintMs: 0, wantLagMs: 0, wantShift: 0},
		{name: "typical hint", hintMs: 48, wantLagMs: 48, wantShift: 38 * time.Millisecond},
		{name: "below guard clamps shift", hintMs: 5, wantLagMs: 5, wantShift: 0},
		{name: "hint clamped to search range", hintMs: 1000, wantLagMs: 300, wantShift: 290 * time.Millisecond},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := NewFactory().New(context.Background(), echoOptions(tc.hintMs))
			require.NoError(t, err)
			t.Cleanup(c.Close)

			stats := c.Stats()
			require.InDelta(t, tc.wantLagMs, float64(stats.Lag)/float64(time.Millisecond), 0.01)
			require.InDelta(t, float64(tc.wantShift), float64(stats.Shift), float64(time.Microsecond))
			require.False(t, stats.Calibrated)
			require.Zero(t, stats.Correlation)
			require.Zero(t, stats.Realignments)

			micFrame := make([]float32, frameSize)
			refFrame := make([]float32, frameSize)
			for range 10 {
				require.NoError(t, c.Process(micFrame, refFrame))
			}
			stats = c.Stats()
			require.False(t, stats.Calibrated, "silence must not calibrate")
			require.Zero(t, stats.Realignments)
		})
	}
}

func TestCancellerWithCustomOptions(t *testing.T) {
	factory := NewFactory(
		WithFilterMs(120),
		WithGuardMs(30),
		WithPreprocess(true),
		WithDenoise(false),
		WithNoiseSuppress(20),
		WithEchoSuppress(30, 10),
	)
	c, err := factory.New(context.Background(), echoOptions(48))
	require.NoError(t, err)
	c.Close()
}

func TestCancellerNoiseSuppressionLiveAndReset(t *testing.T) {
	initial := ports.NoiseSuppression{Enabled: true, Db: 20}
	c, err := NewFactory().New(context.Background(), ports.EchoOptions{Suppression: &initial})
	require.NoError(t, err)
	defer c.Close()
	canceller, ok := c.(*Canceller)
	require.True(t, ok)
	suppression := func() speex.Suppression { return canceller.engine.Suppression() }

	require.Equal(t, speex.Suppression{
		Denoise:              true,
		NoiseSuppressDB:      20,
		EchoSuppressDB:       45,
		EchoSuppressActiveDB: 20,
	}, suppression())
	require.Equal(t, ports.NoiseSuppression{Enabled: true, Db: 20}, initial)

	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	for i := range micFrame {
		micFrame[i] = 0.1
		refFrame[i] = 0.05
	}
	require.NoError(t, c.Process(micFrame, refFrame))

	off := ports.NoiseSuppression{Enabled: false, Db: 5}
	c.SetNoiseSuppression(off)
	require.Equal(t, speex.Suppression{
		Denoise:              false,
		NoiseSuppressDB:      5,
		EchoSuppressDB:       30,
		EchoSuppressActiveDB: 5,
	}, suppression())

	c.Reset()
	require.Equal(t, speex.Suppression{
		Denoise:              false,
		NoiseSuppressDB:      5,
		EchoSuppressDB:       30,
		EchoSuppressActiveDB: 5,
	}, suppression(), "Reset must preserve latest suppression")

	c.SetNoiseSuppression(ports.NoiseSuppression{Enabled: true, Db: 40})
	require.Equal(t, speex.Suppression{
		Denoise:              true,
		NoiseSuppressDB:      40,
		EchoSuppressDB:       65,
		EchoSuppressActiveDB: 40,
	}, suppression())
	require.NoError(t, c.Process(micFrame, refFrame))

	c.Close()
	require.NotPanics(t, func() { c.SetNoiseSuppression(ports.NoiseSuppression{Enabled: false, Db: 0}) })
}

func TestCancellerNoiseSuppressionDefaultsAndNoPreprocessor(t *testing.T) {
	c, err := NewFactory().New(context.Background(), ports.EchoOptions{})
	require.NoError(t, err)
	canceller, ok := c.(*Canceller)
	require.True(t, ok)
	require.Equal(t, speex.Suppression{
		Denoise:              true,
		NoiseSuppressDB:      15,
		EchoSuppressDB:       40,
		EchoSuppressActiveDB: 15,
	}, canceller.engine.Suppression())
	c.Close()

	linear, err := NewFactory(WithPreprocess(false)).New(context.Background(), ports.EchoOptions{
		Suppression: &ports.NoiseSuppression{Enabled: true, Db: 25},
	})
	require.NoError(t, err)
	defer linear.Close()
	linear.SetNoiseSuppression(ports.NoiseSuppression{Enabled: false, Db: 0})
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	for i := range micFrame {
		micFrame[i] = 0.1
		refFrame[i] = 0.05
	}
	require.NoError(t, linear.Process(micFrame, refFrame))
	linear.Reset()
	require.NoError(t, linear.Process(micFrame, refFrame))
}

func TestCancellerNoiseSuppressionClampsRange(t *testing.T) {
	c, err := NewFactory().New(context.Background(), ports.EchoOptions{
		Suppression: &ports.NoiseSuppression{Enabled: true, Db: 100},
	})
	require.NoError(t, err)
	defer c.Close()
	canceller, ok := c.(*Canceller)
	require.True(t, ok)
	require.Equal(t, speex.Suppression{
		Denoise:              true,
		NoiseSuppressDB:      40,
		EchoSuppressDB:       65,
		EchoSuppressActiveDB: 40,
	}, canceller.engine.Suppression())
}

func TestCancellerProcessNoAllocs(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	c, err := NewFactory().New(context.Background(), echoOptions(48))
	require.NoError(t, err)
	defer c.Close()

	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	for f := 0; f < 3*(sampleRate/frameSize); f++ {
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		require.NoError(t, c.Process(micFrame, refFrame))
	}
	offsets := make([]int, 0, sampleRate/frameSize)
	for f := 3 * (sampleRate / frameSize); f < 4*(sampleRate/frameSize); f++ {
		offsets = append(offsets, f*frameSize)
	}
	allocs := testing.AllocsPerRun(20, func() {
		for _, off := range offsets {
			copy(micFrame, mic[off:off+frameSize])
			copy(refFrame, ref[off:off+frameSize])
			if err := c.Process(micFrame, refFrame); err != nil {
				t.Fatal(err)
			}
		}
	})
	require.Zero(t, allocs)
}

func TestOnReferenceDiscontinuityIsNoop(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	c, err := NewFactory().New(context.Background(), echoOptions(48))
	require.NoError(t, err)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	process := func(frame int) float64 {
		off := frame * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		require.NoError(t, c.Process(micFrame, refFrame))
		return rms(micFrame)
	}
	for f := 0; f < 4*(sampleRate/frameSize); f++ {
		process(f)
	}
	statsBefore := c.Stats()
	c.OnReferenceDiscontinuity()
	require.Equal(t, statsBefore, c.Stats(), "discontinuity must not reset alignment or filter stats")
	cleanRMS := process(4 * (sampleRate / frameSize))
	require.Less(t, cleanRMS, 0.001, "adaptive filter must remain converged")
	require.Equal(t, statsBefore, c.Stats())
	c.Close()
	require.NotPanics(t, func() { c.OnReferenceDiscontinuity() })
}

func TestCalibrationStall(t *testing.T) {
	ref, mic := benchmarkSignal(msToSamples(48), 0.25)
	n := 3 * sampleRate
	c, err := NewFactory().New(context.Background(), echoOptions(0))
	require.NoError(t, err)
	defer c.Close()

	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	var maxElapsed time.Duration
	maxFrame := 0
	calibratedAt := -1
	for i := 0; i+frameSize <= n; i += frameSize {
		copy(micFrame, mic[i:i+frameSize])
		copy(refFrame, ref[i:i+frameSize])
		start := time.Now()
		require.NoError(t, c.Process(micFrame, refFrame))
		elapsed := time.Since(start)
		frame := i / frameSize
		if elapsed > maxElapsed {
			maxElapsed = elapsed
			maxFrame = frame
		}
		if calibratedAt < 0 && c.Stats().Calibrated {
			calibratedAt = frame
		}
	}
	stallRingSamples := maxElapsed.Seconds() * float64(ports.EchoSampleRate*2)
	t.Logf("calibration stall: max frame %d took %v (linearized stereo reference %.0f samples of the 48000-sample ring); calibrated at frame %d",
		maxFrame, maxElapsed, stallRingSamples, calibratedAt)
	require.GreaterOrEqual(t, calibratedAt, 0)
	// The 48000-sample ring holds 500 ms of stereo reference. Production
	// (non-race) calibration is ~30 ms and must fit well inside the ring;
	// -race instrumentation multiplies the pure-Go NCC cost, so race builds
	// only enforce the generous hang guard (see stall_budget_*_test.go).
	require.Less(t, maxElapsed, calibrationStallCeiling)
	if enforceRingAbsorption {
		require.Less(t, stallRingSamples, float64(48000), "ring capacity must absorb the longest frame")
	}
}
