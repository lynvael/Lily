package speexdsp

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestEvidenceEstimatorCoherenceAccountsForDelay(t *testing.T) {
	const (
		rate       = 48000
		frame      = 480
		windowMs   = 100
		intervalMs = 10
		delay      = 48 * rate / 1000
		frames     = 40
	)
	maxLag := 300 * rate / 1000
	ref := loopClip(speechLike(2*rate, 7), frames*frame, 0.4)
	clean := make([]float32, len(ref))
	for i := delay; i < len(clean); i++ {
		clean[i] = 0.3 * ref[i-delay]
	}
	estimator := newEvidenceEstimator(windowMs, intervalMs, rate, frame, maxLag, 0)

	var firstSupported int
	var last ports.EchoEvidence
	for f := 0; f < frames; f++ {
		off := f * frame
		last = estimator.observe(clean[off:off+frame], ref[off:off+frame], delay, true, true)
		if last.Supported && firstSupported == 0 {
			firstSupported = f + 1
		}
	}
	t.Logf("first supported frame %d, coherence %.4f cleanRMS %.4f", firstSupported, last.Coherence, last.CleanRMS)
	require.True(t, last.RefActive)
	require.True(t, last.Supported)
	require.Greater(t, last.Coherence, 0.99)
	require.Positive(t, last.CleanRMS)
	// A complete window under the measured lag needs window+lag samples.
	require.GreaterOrEqual(t, firstSupported, (windowMs*rate/1000+delay)/frame+1)

	t.Run("wrong delay lowers coherence", func(t *testing.T) {
		estimator := newEvidenceEstimator(windowMs, intervalMs, rate, frame, maxLag, 0)
		for f := 0; f < frames; f++ {
			off := f * frame
			last = estimator.observe(clean[off:off+frame], ref[off:off+frame], 0, true, true)
		}
		require.True(t, last.Supported)
		require.Less(t, last.Coherence, 0.5)
	})

	t.Run("same level uncorrelated is low", func(t *testing.T) {
		uncorrelated := loopClip(speechLike(2*rate, 99), len(ref), 0.4)
		for i := range uncorrelated {
			uncorrelated[i] *= 0.3
		}
		estimator := newEvidenceEstimator(windowMs, intervalMs, rate, frame, maxLag, 0)
		for f := 0; f < frames; f++ {
			off := f * frame
			last = estimator.observe(uncorrelated[off:off+frame], ref[off:off+frame], delay, true, true)
		}
		require.True(t, last.Supported)
		require.Less(t, last.Coherence, 0.5)
	})
}

func TestEvidenceEstimatorUnsupportedAndStale(t *testing.T) {
	const (
		rate       = 48000
		frame      = 480
		windowMs   = 50
		intervalMs = 10
		delay      = 48 * rate / 1000
	)
	maxLag := 300 * rate / 1000
	frames := 60
	ref := loopClip(speechLike(2*rate, 7), frames*frame, 0.4)
	clean := make([]float32, len(ref))
	zeros := make([]float32, frame)
	for i := delay; i < len(clean); i++ {
		clean[i] = 0.3 * ref[i-delay]
	}
	estimator := newEvidenceEstimator(windowMs, intervalMs, rate, frame, maxLag, 0)

	// Inactive reference: no evidence.
	for f := 0; f < 8; f++ {
		ev := estimator.observe(clean[f*frame:(f+1)*frame], zeros, delay, true, true)
		require.False(t, ev.RefActive)
		require.False(t, ev.Supported)
		require.Zero(t, ev.Coherence)
	}
	require.Positive(t, estimator.observe(clean[5*frame:6*frame], zeros, delay, true, true).CleanRMS)

	// Active reference without calibration: evidence is unsupported even
	// though correlation would be high.
	for f := 0; f < frames; f++ {
		off := f * frame
		ev := estimator.observe(clean[off:off+frame], ref[off:off+frame], delay, false, true)
		require.True(t, ev.RefActive)
		require.False(t, ev.Supported)
	}

	// Calibrated, continuous active window becomes supported.
	var ev ports.EchoEvidence
	for f := 0; f < frames; f++ {
		off := f * frame
		ev = estimator.observe(clean[off:off+frame], ref[off:off+frame], delay, true, true)
	}
	require.True(t, ev.Supported)
	require.Greater(t, ev.Coherence, 0.9)

	// An inactive reference immediately drops the stale window.
	ev = estimator.observe(zeros, zeros, delay, true, true)
	require.False(t, ev.RefActive)
	require.False(t, ev.Supported)
	require.Zero(t, ev.Coherence)

	// Refill is required before evidence is supported again.
	ev = estimator.observe(clean[:frame], ref[:frame], delay, true, true)
	require.True(t, ev.RefActive)
	require.False(t, ev.Supported)

	// Invalidate (reset/realignment) also drops the window.
	for f := 0; f < frames; f++ {
		off := f * frame
		ev = estimator.observe(clean[off:off+frame], ref[off:off+frame], delay, true, true)
	}
	require.True(t, ev.Supported)
	estimator.invalidate()
	ev = estimator.observe(clean[:frame], ref[:frame], delay, true, true)
	require.True(t, ev.RefActive)
	require.False(t, ev.Supported)
	require.Zero(t, ev.Coherence)
}

func TestEvidenceEstimatorLowCoherenceSupported(t *testing.T) {
	const (
		rate       = 48000
		frame      = 480
		windowMs   = 50
		intervalMs = 10
		delay      = 48 * rate / 1000
	)
	maxLag := 300 * rate / 1000
	ref := loopClip(speechLike(2*rate, 7), 40*frame, 0.4)
	estimator := newEvidenceEstimator(windowMs, intervalMs, rate, frame, maxLag, 0)
	zeros := make([]float32, frame)
	var ev ports.EchoEvidence
	for f := 0; f < 40; f++ {
		off := f * frame
		ev = estimator.observe(zeros, ref[off:off+frame], delay, true, true)
	}
	require.True(t, ev.RefActive)
	require.True(t, ev.Supported, "complete window with silent clean output is valid low-value evidence")
	require.True(t, ev.Fresh)
	require.Zero(t, ev.Coherence)
	require.Zero(t, ev.CleanRMS)
}

func TestEvidenceEstimatorFreshAndHeld(t *testing.T) {
	const (
		rate       = 48000
		frame      = 480
		windowMs   = 100
		intervalMs = 40
		delay      = 48 * rate / 1000
	)
	maxLag := 300 * rate / 1000
	ref := loopClip(speechLike(2*rate, 7), 60*frame, 0.4)
	clean := make([]float32, len(ref))
	for i := delay; i < len(clean); i++ {
		clean[i] = 0.3 * ref[i-delay]
	}
	estimator := newEvidenceEstimator(windowMs, intervalMs, rate, frame, maxLag, 0)
	var ev ports.EchoEvidence
	var freshCount, heldCount int
	heldWithSupported := 0
	for f := 0; f < 60; f++ {
		off := f * frame
		ev = estimator.observe(clean[off:off+frame], ref[off:off+frame], delay, true, true)
		if ev.Fresh {
			require.True(t, ev.Supported)
			freshCount++
		}
		if !ev.Fresh && ev.Supported {
			heldCount++
			heldWithSupported++
		}
	}
	require.Positive(t, freshCount)
	require.Positive(t, heldCount)
	require.Greater(t, heldWithSupported, freshCount, "updates are held over multiple frames")
}

func TestEvidenceEstimatorLagUnconfirmed(t *testing.T) {
	const (
		rate       = 48000
		frame      = 480
		windowMs   = 50
		intervalMs = 10
		delay      = 48 * rate / 1000
	)
	maxLag := 300 * rate / 1000
	ref := loopClip(speechLike(2*rate, 7), 40*frame, 0.4)
	clean := make([]float32, len(ref))
	for i := delay; i < len(clean); i++ {
		clean[i] = 0.3 * ref[i-delay]
	}
	estimator := newEvidenceEstimator(windowMs, intervalMs, rate, frame, maxLag, 0)
	var ev ports.EchoEvidence
	for f := 0; f < 40; f++ {
		off := f * frame
		ev = estimator.observe(clean[off:off+frame], ref[off:off+frame], delay, true, false)
	}
	require.True(t, ev.RefActive)
	require.False(t, ev.LagConfirmed)
	require.False(t, ev.Supported, "unconfirmed lag must never claim supported")
	require.True(t, ev.Fresh, "diagnostic coherence observation is still distinguishable")
	require.Greater(t, ev.Coherence, 0.9)
	require.Equal(t, windowMs*rate/1000, ev.WindowSamples)
	require.Equal(t, 1, ev.IntervalFrames)
}
