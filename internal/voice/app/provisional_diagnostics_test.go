package app

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestEchoProvisionalDiagnosticsAndGateIsolation(t *testing.T) {
	handler := &captureLogHandler{}
	logger := slog.New(handler)
	factory := newFakeEchoFactory()
	factory.setTransform(func(mic, _ []float32) {
		for i := range mic {
			mic[i] = 0.25
		}
	})
	// Established evidence is explicitly unsupported during warm-up; the
	// provisional candidate is fresh every 10 calls and held otherwise.
	factory.setEvidence(func(call int, mic, _ []float32) ports.EchoEvidence {
		rms, _ := segmentLevel(mic)
		ev := ports.EchoEvidence{
			RefActive:      true,
			Supported:      false,
			Fresh:          false,
			LagConfirmed:   false,
			CleanRMS:       rms,
			WindowSamples:  12000,
			IntervalFrames: 4,
		}
		if call%10 == 0 {
			ev.Provisional = ports.ProvisionalEchoEvidence{
				RefActive:            true,
				Fresh:                true,
				Coherence:            0.9,
				LagSamples:           2304,
				LagStable:            call%20 == 0,
				SecondPeakCoherence:  0.3,
				SecondPeakLagSamples: 5760,
				MaxLagSamples:        14400,
				WindowSamples:        4800,
				IntervalFrames:       10,
			}
		} else {
			ev.Provisional = ports.ProvisionalEchoEvidence{
				RefActive:           true,
				Fresh:               false,
				Coherence:           0.42,
				LagSamples:          1111,
				SecondPeakCoherence: 0.33,
				MaxLagSamples:       14400,
				WindowSamples:       4800,
				IntervalFrames:      10,
			}
		}
		return ev
	})
	env := newEchoGateTestEnv(t, factory, WithLogger(logger), WithEchoGate(gateTestConfig()))
	env.pushGateFrames(100, true)
	env.waitFor("gate report logged", func() bool {
		_, ok := handler.find("voice: aec gate", slog.LevelDebug)
		return ok
	})
	env.waitFor("vad frames", func() bool { return env.vadFactory.processedCount() >= 31 })

	provisionalLogs := 0
	var lastProvisional capturedLogRecord
	for _, rec := range handler.recordsSnapshot() {
		if rec.msg == "voice: aec provisional" {
			require.Equal(t, slog.LevelDebug, rec.level)
			provisionalLogs++
			lastProvisional = rec
		}
	}
	require.Equal(t, 10, provisionalLogs, "one compact line per fresh provisional update")
	require.InDelta(t, 0.9, lastProvisional.attrs["coherence"], 1e-9)
	require.InDelta(t, 48.0, lastProvisional.attrs["lag_ms"], 1e-9)
	require.Equal(t, true, lastProvisional.attrs["lag_stable"])
	require.InDelta(t, 0.3, lastProvisional.attrs["second_peak_coherence"], 1e-9)
	require.InDelta(t, 120.0, lastProvisional.attrs["second_peak_lag_ms"], 1e-9)
	require.InDelta(t, 300.0, lastProvisional.attrs["max_lag_ms"], 1e-9)
	require.Equal(t, int64(100), lastProvisional.attrs["window_ms"])
	require.Equal(t, int64(100), lastProvisional.attrs["interval_ms"])
	require.InDelta(t, 0.25, lastProvisional.attrs["clean_rms"], 1e-5)

	levels, ok := handler.find("voice: aec levels", slog.LevelDebug)
	require.True(t, ok)
	require.Equal(t, true, levels.attrs["echo_provisional_fresh"])
	require.InDelta(t, 0.9, levels.attrs["echo_provisional_coherence"], 1e-9)
	require.InDelta(t, 48.0, levels.attrs["echo_provisional_lag_ms"], 1e-9)
	require.Equal(t, true, levels.attrs["echo_provisional_lag_stable"])
	require.InDelta(t, 0.3, levels.attrs["echo_provisional_second_peak_coherence"], 1e-9)
	require.InDelta(t, 120.0, levels.attrs["echo_provisional_second_peak_lag_ms"], 1e-9)

	report, ok := handler.find("voice: aec gate", slog.LevelDebug)
	require.True(t, ok)
	require.Equal(t, int64(10), report.attrs["provisional_fresh_frames"])
	require.Equal(t, int64(5), report.attrs["provisional_stable_frames"])
	require.InDelta(t, 0.9, report.attrs["provisional_coherence_min"], 1e-9)
	require.InDelta(t, 0.9, report.attrs["provisional_coherence_max"], 1e-9)
	require.InDelta(t, 0.9, report.attrs["provisional_coherence_mean"], 1e-9)
	require.InDelta(t, 0.3, report.attrs["provisional_second_peak_max"], 1e-9)
	require.InDelta(t, 48.0, report.attrs["provisional_lag_ms_min"], 1e-9)
	require.InDelta(t, 48.0, report.attrs["provisional_lag_ms_max"], 1e-9)

	// Provisional evidence is observation-only: with unsupported established
	// evidence it never engages or counts the gate, and frames stay unchanged.
	require.Equal(t, int64(0), report.attrs["fresh_frames"])
	require.Equal(t, int64(0), report.attrs["would_gate_frames"])
	require.Equal(t, int64(0), report.attrs["gated_frames"])
	require.Equal(t, false, report.attrs["engaged"])
	require.Equal(t, false, levels.attrs["gated"])
	require.Equal(t, false, levels.attrs["gate_engaged"])
	frames := env.vadFactory.framesSnapshot()
	require.NotEmpty(t, frames)
	for fi, frame := range frames {
		for i, v := range frame {
			require.InDelta(t, 0.25, v, 1e-5, "vad frame %d sample %d must stay unchanged", fi, i)
		}
	}
}

func TestEchoGateProvisionalIgnoresDiscontinuityAndInactive(t *testing.T) {
	tests := []struct {
		name       string
		continuous bool
		refActive  bool
	}{
		{name: "reference discontinuity", continuous: false, refActive: true},
		{name: "provisional ref inactive", continuous: true, refActive: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler := &captureLogHandler{}
			logger := slog.New(handler)
			g := newEchoGate(gateTestConfig())
			ev := ports.EchoEvidence{
				RefActive: true,
				Provisional: ports.ProvisionalEchoEvidence{
					RefActive:      tc.refActive,
					Fresh:          true,
					Coherence:      0.9,
					LagSamples:     2304,
					MaxLagSamples:  14400,
					WindowSamples:  4800,
					IntervalFrames: 10,
				},
			}
			would, gated := g.evaluate(ev, 0.1, 0.1, 0.1, tc.continuous)
			require.False(t, would)
			require.False(t, gated)
			g.report(logger, false)
			rec, ok := handler.find("voice: aec gate", slog.LevelDebug)
			require.True(t, ok)
			require.Equal(t, int64(0), rec.attrs["provisional_fresh_frames"])
			require.Equal(t, int64(0), rec.attrs["provisional_stable_frames"])
			require.Zero(t, rec.attrs["provisional_coherence_max"])
		})
	}
}

func TestEchoProvisionalAbsentWhenGateOff(t *testing.T) {
	handler := &captureLogHandler{}
	logger := slog.New(handler)
	factory := newFakeEchoFactory()
	factory.setTransform(func(mic, _ []float32) {
		for i := range mic {
			mic[i] = 0.25
		}
	})
	env := newEchoGateTestEnv(t, factory, WithLogger(logger))
	env.pushGateFrames(100, true)
	env.waitFor("aec levels logged", func() bool {
		_, ok := handler.find("voice: aec levels", slog.LevelDebug)
		return ok
	})
	_, hasProvisional := handler.find("voice: aec provisional", slog.LevelDebug)
	require.False(t, hasProvisional)
	levels, ok := handler.find("voice: aec levels", slog.LevelDebug)
	require.True(t, ok)
	require.Equal(t, false, levels.attrs["echo_provisional_fresh"])
	require.Zero(t, levels.attrs["echo_provisional_coherence"])
	require.Zero(t, levels.attrs["echo_provisional_lag_ms"])
	require.Equal(t, false, levels.attrs["echo_provisional_lag_stable"])
}
