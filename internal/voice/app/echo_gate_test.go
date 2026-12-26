package app

import (
	"log/slog"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestEchoGateConfigValidate(t *testing.T) {
	valid := EchoGateConfig{
		Mode:                      EchoGateShadow,
		CoherenceThreshold:        0.8,
		CoherenceReleaseThreshold: 0.4,
		SilenceFloorRMS:           0.01,
		OnsetFrames:               2,
		HoldFrames:                3,
	}
	tests := []struct {
		name    string
		cfg     EchoGateConfig
		wantErr bool
	}{
		{name: "zero off is valid", cfg: EchoGateConfig{}},
		{name: "valid shadow", cfg: valid},
		{name: "enforce is disabled", cfg: func() EchoGateConfig { c := valid; c.Mode = EchoGateEnforce; return c }(), wantErr: true},
		{name: "unknown mode", cfg: func() EchoGateConfig { c := valid; c.Mode = EchoGateMode(9); return c }(), wantErr: true},
		{name: "zero threshold", cfg: func() EchoGateConfig { c := valid; c.CoherenceThreshold = 0; return c }(), wantErr: true},
		{name: "threshold above one", cfg: func() EchoGateConfig { c := valid; c.CoherenceThreshold = 1.1; return c }(), wantErr: true},
		{name: "threshold NaN", cfg: func() EchoGateConfig { c := valid; c.CoherenceThreshold = math.NaN(); return c }(), wantErr: true},
		{name: "threshold Inf", cfg: func() EchoGateConfig { c := valid; c.CoherenceThreshold = math.Inf(1); return c }(), wantErr: true},
		{name: "release zero is a latch", cfg: func() EchoGateConfig { c := valid; c.CoherenceReleaseThreshold = 0; return c }(), wantErr: true},
		{name: "release negative", cfg: func() EchoGateConfig { c := valid; c.CoherenceReleaseThreshold = -0.1; return c }(), wantErr: true},
		{name: "release equal threshold", cfg: func() EchoGateConfig { c := valid; c.CoherenceReleaseThreshold = 0.8; return c }(), wantErr: true},
		{name: "release above threshold", cfg: func() EchoGateConfig { c := valid; c.CoherenceReleaseThreshold = 0.9; return c }(), wantErr: true},
		{name: "release NaN", cfg: func() EchoGateConfig { c := valid; c.CoherenceReleaseThreshold = math.NaN(); return c }(), wantErr: true},
		{name: "silence floor negative", cfg: func() EchoGateConfig { c := valid; c.SilenceFloorRMS = -0.01; return c }(), wantErr: true},
		{name: "silence floor above one", cfg: func() EchoGateConfig { c := valid; c.SilenceFloorRMS = 1.01; return c }(), wantErr: true},
		{name: "silence floor NaN", cfg: func() EchoGateConfig { c := valid; c.SilenceFloorRMS = math.NaN(); return c }(), wantErr: true},
		{name: "negative onset", cfg: func() EchoGateConfig { c := valid; c.OnsetFrames = -1; return c }(), wantErr: true},
		{name: "negative hold", cfg: func() EchoGateConfig { c := valid; c.HoldFrames = -1; return c }(), wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if tc.wantErr {
				require.ErrorIs(t, err, ErrInvalidEchoGateConfig)
				return
			}
			require.NoError(t, err)
		})
	}
	t.Run("enforce reports disabled", func(t *testing.T) {
		cfg := valid
		cfg.Mode = EchoGateEnforce
		err := cfg.Validate()
		require.ErrorIs(t, err, ErrInvalidEchoGateConfig)
		require.ErrorIs(t, err, ErrEchoGateEnforceDisabled)
	})
}

func gateEvidence(coherence, cleanRMS float64, refActive, supported, fresh bool) ports.EchoEvidence {
	return ports.EchoEvidence{
		RefActive:      refActive,
		Supported:      supported,
		Fresh:          fresh,
		LagConfirmed:   true,
		Coherence:      coherence,
		CleanRMS:       cleanRMS,
		WindowSamples:  12000,
		IntervalFrames: 4,
	}
}

func evalGate(g *echoGate, ev ports.EchoEvidence, refLevel, rawRMS float64, continuous bool) (bool, bool) {
	return g.evaluate(ev, refLevel, rawRMS, ev.CleanRMS, continuous)
}

func TestEchoGateStateMachine(t *testing.T) {
	activeRef := 0.1
	cfg := EchoGateConfig{
		Mode:                      EchoGateShadow,
		CoherenceThreshold:        0.8,
		CoherenceReleaseThreshold: 0.4,
		SilenceFloorRMS:           0.05,
		OnsetFrames:               2,
		HoldFrames:                2,
	}

	type step struct {
		name        string
		ev          ports.EchoEvidence
		refLevel    float64
		continuous  bool
		wantWould   bool
		wantEngaged bool
	}
	steps := []step{
		{name: "unsupported fresh passes", ev: gateEvidence(0.95, 0.2, true, false, true), refLevel: activeRef, continuous: true},
		{name: "onset frame one", ev: gateEvidence(0.9, 0.2, true, true, true), refLevel: activeRef, continuous: true},
		{name: "held frame is neutral", ev: gateEvidence(0.95, 0.2, true, true, false), refLevel: activeRef, continuous: true},
		{name: "onset frame two engages", ev: gateEvidence(0.9, 0.2, true, true, true), refLevel: activeRef, continuous: true, wantWould: true, wantEngaged: true},
		{name: "held after engage never authorizes", ev: gateEvidence(0.95, 0.2, true, true, false), refLevel: activeRef, continuous: true, wantEngaged: true},
		{name: "release hysteresis keeps engaged with fresh evidence", ev: gateEvidence(0.5, 0.2, true, true, true), refLevel: activeRef, continuous: true, wantWould: true, wantEngaged: true},
		{name: "fresh contradiction hold one passes", ev: gateEvidence(0.2, 0.2, true, true, true), refLevel: activeRef, continuous: true, wantEngaged: true},
		{name: "fresh contradiction hold two passes", ev: gateEvidence(0.2, 0.2, true, true, true), refLevel: activeRef, continuous: true, wantEngaged: true},
		{name: "releases after hold", ev: gateEvidence(0.2, 0.2, true, true, true), refLevel: activeRef, continuous: true},
		{name: "near empty onset first", ev: gateEvidence(0.1, 0.01, true, true, true), refLevel: activeRef, continuous: true},
		{name: "near empty engages", ev: gateEvidence(0.1, 0.01, true, true, true), refLevel: activeRef, continuous: true, wantWould: true, wantEngaged: true},
		{name: "after floor fresh loud contradiction passes with hold", ev: gateEvidence(0.1, 0.2, true, true, true), refLevel: activeRef, continuous: true, wantEngaged: true},
		{name: "unsupported drops engagement", ev: gateEvidence(0.99, 0.2, true, false, true), refLevel: activeRef, continuous: true},
		{name: "inactive evidence ref drops engagement", ev: gateEvidence(0.99, 0.2, false, true, true), refLevel: activeRef, continuous: true},
		{name: "missing real reference drops engagement", ev: gateEvidence(0.99, 0.2, true, true, true), refLevel: 0, continuous: true},
		{name: "reference discontinuity passes", ev: gateEvidence(0.99, 0.2, true, true, true), refLevel: activeRef, continuous: false},
		{name: "fresh low coherence passes", ev: gateEvidence(0.2, 0.2, true, true, true), refLevel: activeRef, continuous: true},
	}
	g := newEchoGate(cfg)
	for _, st := range steps {
		would, gated := evalGate(&g, st.ev, st.refLevel, 0.5, st.continuous)
		require.Equal(t, st.wantWould, would, st.name)
		require.False(t, gated, "%s: Shadow-only gate must never gate", st.name)
		require.Equal(t, st.wantEngaged, g.engaged, st.name)
	}
}

func TestEchoGateLagConfirmationRequired(t *testing.T) {
	cfg := EchoGateConfig{
		Mode:                      EchoGateShadow,
		CoherenceThreshold:        0.8,
		CoherenceReleaseThreshold: 0.4,
		OnsetFrames:               1,
	}
	g := newEchoGate(cfg)
	unconfirmed := gateEvidence(0.95, 0.2, true, false, true)
	unconfirmed.LagConfirmed = false
	would, gated := evalGate(&g, unconfirmed, 0.1, 0.5, true)
	require.False(t, would)
	require.False(t, gated)
	require.Equal(t, 1, g.lagUnconfirmedFrames)
	require.False(t, g.engaged)

	confirmed := gateEvidence(0.95, 0.2, true, true, true)
	would, gated = evalGate(&g, confirmed, 0.1, 0.5, true)
	require.True(t, would)
	require.False(t, gated)
	require.True(t, g.engaged)
}

func TestEchoGateFreshContradictionAndHoldNeverAuthorize(t *testing.T) {
	cfg := EchoGateConfig{
		Mode:                      EchoGateShadow,
		CoherenceThreshold:        0.8,
		CoherenceReleaseThreshold: 0.4,
		SilenceFloorRMS:           0.05,
		OnsetFrames:               1,
		HoldFrames:                3,
	}
	g := newEchoGate(cfg)
	// Engage via near-empty echo.
	would, gated := evalGate(&g, gateEvidence(0.1, 0.01, true, true, true), 0.1, 0.5, true)
	require.True(t, would)
	require.False(t, gated)
	require.True(t, g.engaged)

	// Fresh quiet onset (above floor, low coherence) passes during hold.
	quiet := gateEvidence(0.1, 0.06, true, true, true)
	for i := range 3 {
		would, gated = evalGate(&g, quiet, 0.1, 0.5, true)
		require.False(t, would, "hold frame %d must not authorize", i)
		require.False(t, gated, "hold frame %d must not mute", i)
		require.True(t, g.engaged, "hold retains internal state only")
	}
	would, gated = evalGate(&g, quiet, 0.1, 0.5, true)
	require.False(t, would)
	require.False(t, gated)
	require.False(t, g.engaged, "hold expires after configured frames")

	// Re-engage on loud echo, then a fresh loud onset contradicts immediately.
	would, gated = evalGate(&g, gateEvidence(0.95, 0.2, true, true, true), 0.1, 0.5, true)
	require.True(t, would)
	require.False(t, gated)
	would, gated = evalGate(&g, gateEvidence(0.05, 0.2, true, true, true), 0.1, 0.5, true)
	require.False(t, would)
	require.False(t, gated)

	// Held evidence is never an affirmative current-frame observation.
	for i := range 5 {
		would, gated = evalGate(&g, gateEvidence(0.99, 0.01, true, true, false), 0.1, 0.5, true)
		require.False(t, would, "held frame %d", i)
		require.False(t, gated, "held frame %d", i)
	}
	// Fresh near-empty evidence after updates can engage again.
	would, gated = evalGate(&g, gateEvidence(0.1, 0.01, true, true, true), 0.1, 0.5, true)
	require.True(t, would)
	require.False(t, gated)
}

func TestEchoGateQuietAndLoudOnsetBeforeAndAfterUpdates(t *testing.T) {
	cfg := EchoGateConfig{
		Mode:                      EchoGateShadow,
		CoherenceThreshold:        0.8,
		CoherenceReleaseThreshold: 0.4,
		SilenceFloorRMS:           0.05,
		OnsetFrames:               1,
		HoldFrames:                3,
	}
	engageNearEmpty := func(g *echoGate) {
		would, gated := evalGate(g, gateEvidence(0.1, 0.01, true, true, true), 0.1, 0.5, true)
		require.True(t, would)
		require.False(t, gated)
	}
	engageCoherent := func(g *echoGate) {
		would, gated := evalGate(g, gateEvidence(0.95, 0.2, true, true, true), 0.1, 0.5, true)
		require.True(t, would)
		require.False(t, gated)
	}
	tests := []struct {
		name     string
		setup    func(*echoGate)
		ev       ports.EchoEvidence
		wantGate bool
	}{
		{name: "quiet onset before any update", setup: func(*echoGate) {}, ev: gateEvidence(0.9, 0.06, true, true, false)},
		{name: "loud onset before any update", setup: func(*echoGate) {}, ev: gateEvidence(0.9, 0.2, true, true, false)},
		{name: "held cadence boundary never authorizes", setup: engageCoherent, ev: gateEvidence(0.99, 0.06, true, true, false)},
		{name: "quiet onset after coherent echo update", setup: engageCoherent, ev: gateEvidence(0.2, 0.06, true, true, true)},
		{name: "loud onset after coherent echo update", setup: engageCoherent, ev: gateEvidence(0.05, 0.2, true, true, true)},
		{name: "quiet onset first fresh sample after held observation", setup: func(g *echoGate) {
			engageCoherent(g)
			evalGate(g, gateEvidence(0.95, 0.2, true, true, false), 0.1, 0.5, true)
		}, ev: gateEvidence(0.2, 0.06, true, true, true)},
		{name: "loud onset first fresh sample after held observation", setup: func(g *echoGate) {
			engageCoherent(g)
			evalGate(g, gateEvidence(0.95, 0.2, true, true, false), 0.1, 0.5, true)
		}, ev: gateEvidence(0.05, 0.2, true, true, true)},
		{name: "quiet onset after silence-floor engagement", setup: engageNearEmpty, ev: gateEvidence(0.2, 0.06, true, true, true)},
		{name: "loud onset after silence-floor engagement", setup: engageNearEmpty, ev: gateEvidence(0.05, 0.2, true, true, true)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := newEchoGate(cfg)
			tc.setup(&g)
			would, gated := evalGate(&g, tc.ev, 0.1, 0.5, true)
			require.Equal(t, tc.wantGate, would)
			require.False(t, gated, "Shadow-only gate must never mutate")
		})
	}
}

func TestEchoGateOnsetAcrossUpdatesAndGaps(t *testing.T) {
	cfg := EchoGateConfig{
		Mode:                      EchoGateShadow,
		CoherenceThreshold:        0.8,
		CoherenceReleaseThreshold: 0.4,
		OnsetFrames:               2,
	}
	g := newEchoGate(cfg)
	// Held frames are neutral: onset counts fresh observations independently of
	// the evidence cadence.
	_, gated := evalGate(&g, gateEvidence(0.9, 0.2, true, true, true), 0.1, 0.5, true)
	require.False(t, gated)
	_, _ = evalGate(&g, gateEvidence(0.9, 0.2, true, true, false), 0.1, 0.5, true)
	would, _ := evalGate(&g, gateEvidence(0.9, 0.2, true, true, true), 0.1, 0.5, true)
	require.True(t, would, "second fresh observation engages across held cadence frames")
	require.Equal(t, 2, g.freshFrames)

	// A reference continuity gap resets onset.
	g.resetState()
	_, _ = evalGate(&g, gateEvidence(0.9, 0.2, true, true, true), 0.1, 0.5, true)
	_, _ = evalGate(&g, gateEvidence(0.9, 0.2, true, true, true), 0.1, 0.5, false)
	would, _ = evalGate(&g, gateEvidence(0.9, 0.2, true, true, true), 0.1, 0.5, true)
	require.False(t, would)
	would, _ = evalGate(&g, gateEvidence(0.9, 0.2, true, true, true), 0.1, 0.5, true)
	require.True(t, would)
}

func TestEchoGateShadowAndOffModes(t *testing.T) {
	base := EchoGateConfig{
		CoherenceThreshold:        0.8,
		CoherenceReleaseThreshold: 0.4,
		OnsetFrames:               1,
	}
	t.Run("shadow decides but never gates", func(t *testing.T) {
		cfg := base
		cfg.Mode = EchoGateShadow
		g := newEchoGate(cfg)
		would, gated := evalGate(&g, gateEvidence(0.95, 0.2, true, true, true), 0.1, 0.5, true)
		require.True(t, would)
		require.False(t, gated)
		require.True(t, g.engaged)
		require.Equal(t, 1, g.wouldGateFrames)
		require.Zero(t, g.gatedFrames)
	})
	t.Run("off is inert", func(t *testing.T) {
		g := newEchoGate(EchoGateConfig{})
		would, gated := evalGate(&g, gateEvidence(0.99, 0.0, true, true, true), 0.1, 0.5, true)
		require.False(t, would)
		require.False(t, gated)
		require.False(t, g.active())
		require.Zero(t, g.frames)
	})
}

func TestEchoGateReportCountersAndExtrema(t *testing.T) {
	cfg := EchoGateConfig{
		Mode:                      EchoGateShadow,
		CoherenceThreshold:        0.8,
		CoherenceReleaseThreshold: 0.4,
		SilenceFloorRMS:           0.01,
		OnsetFrames:               1,
		HoldFrames:                0,
	}
	g := newEchoGate(cfg)
	const outlierFrame = 37
	for i := range 100 {
		coherence, clean, raw, ref := 0.9, 0.2, 0.5, 0.6
		ev := gateEvidence(coherence, clean, true, true, true)
		continuous := true
		switch i {
		case outlierFrame:
			ev = gateEvidence(0.05, 0.01, true, true, true)
			raw = 0.1
			ref = 0.08
		case outlierFrame + 1:
			// Held observation with different RMS: included in all-frame RMS
			// extrema but excluded from fresh coherence extrema.
			ev = gateEvidence(0.95, 0.3, true, true, false)
		case outlierFrame + 2:
			ev = gateEvidence(0.95, 0.3, true, true, true)
			continuous = false
		}
		_, _ = evalGate(&g, ev, ref, raw, continuous)
	}
	handler := &captureLogHandler{}
	logger := slog.New(handler)
	g.report(logger, false)

	rec, ok := handler.find("voice: aec gate", slog.LevelDebug)
	require.True(t, ok)
	require.Equal(t, "shadow", rec.attrs["mode"])
	require.Equal(t, false, rec.attrs["final"])
	require.Equal(t, int64(100), rec.attrs["processed_frames"])
	require.Equal(t, int64(98), rec.attrs["fresh_frames"])
	require.Equal(t, int64(99), rec.attrs["supported_frames"])
	require.Equal(t, int64(1), rec.attrs["ref_gap_frames"])
	require.Equal(t, int64(97), rec.attrs["would_gate_frames"])
	require.Equal(t, int64(0), rec.attrs["gated_frames"])
	require.InDelta(t, 0.05, rec.attrs["echo_coherence_min"], 1e-9)
	require.InDelta(t, 0.9, rec.attrs["echo_coherence_max"], 1e-9)
	// All-frame RMS extrema include held and gap frames separately from fresh coherence.
	require.InDelta(t, 0.08, rec.attrs["ref_rms_min"], 1e-9)
	require.InDelta(t, 0.6, rec.attrs["ref_rms_max"], 1e-9)
	require.InDelta(t, 0.1, rec.attrs["raw_rms_min"], 1e-9)
	require.InDelta(t, 0.5, rec.attrs["raw_rms_max"], 1e-9)
	require.InDelta(t, 0.01, rec.attrs["clean_rms_min"], 1e-9)
	require.InDelta(t, 0.3, rec.attrs["clean_rms_max"], 1e-9)
	require.Equal(t, int64(250), rec.attrs["evidence_window_ms"])
	require.Equal(t, int64(40), rec.attrs["evidence_interval_ms"])
	require.Equal(t, 0.8, rec.attrs["threshold"])
	require.Equal(t, 0.4, rec.attrs["release_threshold"])
	require.Equal(t, 0.01, rec.attrs["silence_floor"])
	require.Equal(t, int64(0), rec.attrs["lag_unconfirmed_frames"])

	require.Zero(t, g.frames, "report resets window counters")
	require.Zero(t, g.wouldGateFrames)
}

func TestEchoGateReportFinalPartialWindow(t *testing.T) {
	handler := &captureLogHandler{}
	logger := slog.New(handler)
	cfg := EchoGateConfig{
		Mode:                      EchoGateShadow,
		CoherenceThreshold:        0.8,
		CoherenceReleaseThreshold: 0.4,
		OnsetFrames:               1,
	}
	g := newEchoGate(cfg)
	g.report(logger, true)
	_, ok := handler.find("voice: aec gate", slog.LevelDebug)
	require.False(t, ok, "empty window emits no final report")

	for range 7 {
		_, _ = evalGate(&g, gateEvidence(0.9, 0.2, true, true, true), 0.1, 0.5, true)
	}
	g.report(logger, true)
	rec, ok := handler.find("voice: aec gate", slog.LevelDebug)
	require.True(t, ok)
	require.Equal(t, true, rec.attrs["final"])
	require.Equal(t, int64(7), rec.attrs["processed_frames"])
	require.Equal(t, int64(7), rec.attrs["fresh_frames"])
	require.Equal(t, int64(7), rec.attrs["would_gate_frames"])
	require.Equal(t, int64(0), rec.attrs["gated_frames"])
}

func TestEchoGateEnforceRejected(t *testing.T) {
	cfg := EchoGateConfig{
		Mode:                      EchoGateEnforce,
		CoherenceThreshold:        0.8,
		CoherenceReleaseThreshold: 0.4,
	}
	err := cfg.Validate()
	require.ErrorIs(t, err, ErrEchoGateEnforceDisabled)
	require.ErrorIs(t, err, ErrInvalidEchoGateConfig)
}
