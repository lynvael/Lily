package app

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func gateTestConfig() EchoGateConfig {
	return EchoGateConfig{
		Mode:                      EchoGateShadow,
		CoherenceThreshold:        0.8,
		CoherenceReleaseThreshold: 0.5,
		SilenceFloorRMS:           0.05,
		OnsetFrames:               1,
		HoldFrames:                0,
	}
}

func newEchoGateTestEnv(t *testing.T, factory *fakeEchoFactory, opts ...Option) *testEnv {
	t.Helper()
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	env.echo = factory
	// Echo-gate tests batch 100 device frames, which produce 31 VAD frames.
	// Keep the test buffer above that so a slow race-instrumented runner does
	// not drop frames and make processed counts timing-dependent.
	baseOpts := []Option{WithCaptureBufferCapacity(64)}
	env.start(append(baseOpts, opts...)...)
	env.enableMic()
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
	ring := env.svc.referenceRing.Load()
	require.NotNil(t, ring)
	env.svc.publishReferenceFormat(ring, ports.PlaybackInfo{SampleRate: 48000, Channels: 2})
	return env
}

func (e *testEnv) pushGateFrames(frames int, withReference bool) {
	e.t.Helper()
	interleaved := make([]float32, 2*ports.EchoFrameSize)
	for i := range interleaved {
		interleaved[i] = 0.6
	}
	chunk := constantSamples(ports.EchoFrameSize, 0.5)
	ring := e.svc.referenceRing.Load()
	for range frames {
		if withReference {
			require.NotNil(e.t, ring)
			e.waitFor("reference ring drained", func() bool { return ring.Stats().Buffered <= 20000 })
			ring.PushRender(interleaved)
		}
		e.pushCaptureSamples(chunk)
	}
}

func (e *testEnv) pushGateFrameWithReferenceFrames(refFrames int) {
	e.t.Helper()
	ring := e.svc.referenceRing.Load()
	require.NotNil(e.t, ring)
	interleaved := make([]float32, 2*refFrames)
	for i := range interleaved {
		interleaved[i] = 0.6
	}
	e.waitFor("reference ring drained", func() bool { return ring.Stats().Buffered <= 20000 })
	if len(interleaved) > 0 {
		ring.PushRender(interleaved)
	}
	e.pushCaptureSamples(constantSamples(ports.EchoFrameSize, 0.5))
}

func realCleanEvidence(coherence float64, supported, active bool) func(int, []float32, []float32) ports.EchoEvidence {
	return func(_ int, mic, _ []float32) ports.EchoEvidence {
		rms, _ := segmentLevel(mic)
		return ports.EchoEvidence{
			RefActive:      active,
			Supported:      supported,
			Fresh:          true,
			LagConfirmed:   true,
			Coherence:      coherence,
			CleanRMS:       rms,
			WindowSamples:  12000,
			IntervalFrames: 4,
		}
	}
}

func (e *testEnv) disableMicAndWaitFinalGateReport(handler *captureLogHandler) capturedLogRecord {
	e.t.Helper()
	e.disableMic()
	e.waitFor("final gate report", func() bool {
		for _, rec := range handler.recordsSnapshot() {
			if rec.msg == "voice: aec gate" && rec.attrs["final"] == true {
				return true
			}
		}
		return false
	})
	for _, rec := range handler.recordsSnapshot() {
		if rec.msg == "voice: aec gate" && rec.attrs["final"] == true {
			return rec
		}
	}
	e.t.Fatal("final gate report not found")
	return capturedLogRecord{}
}

func TestEchoGateDefaultOffPassthrough(t *testing.T) {
	handler := &captureLogHandler{}
	logger := slog.New(handler)
	factory := newFakeEchoFactory()
	factory.setTransform(func(mic, _ []float32) {
		for i := range mic {
			mic[i] = 0.25
		}
	})
	factory.setEvidence(realCleanEvidence(0.9, true, true))

	env := newEchoGateTestEnv(t, factory, WithLogger(logger))
	env.pushGateFrames(100, true)
	env.waitFor("aec levels logged", func() bool {
		_, ok := handler.find("voice: aec levels", slog.LevelDebug)
		return ok
	})
	env.waitFor("vad frames", func() bool { return env.vadFactory.processedCount() >= 31 })
	frames := env.vadFactory.framesSnapshot()
	require.NotEmpty(t, frames)
	for i, v := range frames[0] {
		require.InDelta(t, 0.25, v, 1e-5, "vad sample %d", i)
	}
	rec, ok := handler.find("voice: aec levels", slog.LevelDebug)
	require.True(t, ok)
	require.Equal(t, false, rec.attrs["gated"])
	require.Equal(t, 0.9, rec.attrs["echo_coherence"])
	_, gateConfigured := handler.find("voice: aec gate configured", slog.LevelDebug)
	require.False(t, gateConfigured)
	_, gateReport := handler.find("voice: aec gate", slog.LevelDebug)
	require.False(t, gateReport)
}

func TestEchoGateShadowNeverMutatesAudioAndReportsDiagnostics(t *testing.T) {
	handler := &captureLogHandler{}
	logger := slog.New(handler)
	factory := newFakeEchoFactory()
	factory.setTransform(func(mic, _ []float32) {
		for i := range mic {
			mic[i] = 0.25
		}
	})
	factory.setEvidence(realCleanEvidence(0.9, true, true))

	env := newEchoGateTestEnv(t, factory, WithLogger(logger), WithEchoGate(gateTestConfig()))
	env.pushGateFrames(100, true)
	env.waitFor("gate report logged", func() bool {
		_, ok := handler.find("voice: aec gate", slog.LevelDebug)
		return ok
	})
	env.waitFor("vad frames", func() bool { return env.vadFactory.processedCount() >= 31 })
	require.Equal(t, 31, env.vadFactory.processedCount(), "frames must be replaced, not dropped")
	frames := env.vadFactory.framesSnapshot()
	require.Len(t, frames, 31)
	for fi, frame := range frames {
		for i, v := range frame {
			require.InDelta(t, 0.25, v, 1e-5, "shadow must not mutate vad frame %d sample %d", fi, i)
		}
	}

	levels, ok := handler.find("voice: aec levels", slog.LevelDebug)
	require.True(t, ok)
	require.InDelta(t, 0.5, levels.attrs["raw_rms"], 1e-5)
	require.InDelta(t, 0.25, levels.attrs["clean_rms"], 1e-5)
	require.InDelta(t, 0.6, levels.attrs["ref_rms"], 1e-5)
	require.Equal(t, 0.9, levels.attrs["echo_coherence"])
	require.Equal(t, true, levels.attrs["echo_supported"])
	require.Equal(t, true, levels.attrs["echo_fresh"])
	require.Equal(t, true, levels.attrs["echo_lag_confirmed"])
	require.Equal(t, true, levels.attrs["echo_ref_active"])
	require.Equal(t, false, levels.attrs["gated"])
	require.Equal(t, true, levels.attrs["gate_engaged"])

	report, ok := handler.find("voice: aec gate", slog.LevelDebug)
	require.True(t, ok)
	require.Equal(t, "shadow", report.attrs["mode"])
	require.Equal(t, false, report.attrs["final"])
	require.Equal(t, int64(100), report.attrs["processed_frames"])
	require.Equal(t, int64(99), report.attrs["supported_frames"])
	require.Equal(t, int64(99), report.attrs["fresh_frames"])
	require.Equal(t, int64(99), report.attrs["ref_active_frames"])
	require.Equal(t, int64(1), report.attrs["ref_gap_frames"])
	require.Equal(t, int64(0), report.attrs["lag_unconfirmed_frames"])
	require.Equal(t, int64(99), report.attrs["would_gate_frames"])
	require.Equal(t, int64(0), report.attrs["gated_frames"])
	require.InDelta(t, 0.9, report.attrs["echo_coherence_min"], 1e-9)
	require.InDelta(t, 0.9, report.attrs["echo_coherence_max"], 1e-9)
	require.InDelta(t, 0.9, report.attrs["echo_coherence_mean"], 1e-9)
	require.InDelta(t, 0.5, report.attrs["raw_rms_min"], 1e-5)
	require.InDelta(t, 0.5, report.attrs["raw_rms_max"], 1e-5)
	require.InDelta(t, 0.25, report.attrs["clean_rms_min"], 1e-5)
	require.InDelta(t, 0.25, report.attrs["clean_rms_max"], 1e-5)
	require.InDelta(t, 0.6, report.attrs["ref_rms_min"], 1e-5)
	require.InDelta(t, 0.6, report.attrs["ref_rms_max"], 1e-5)
	require.Equal(t, int64(250), report.attrs["evidence_window_ms"])
	require.Equal(t, int64(40), report.attrs["evidence_interval_ms"])
	require.Equal(t, 0.8, report.attrs["threshold"])
	require.Equal(t, 0.5, report.attrs["release_threshold"])
	require.Equal(t, 0.05, report.attrs["silence_floor"])
	require.Equal(t, true, report.attrs["engaged"])
}

func TestEchoGateHeldCadenceFramesDoNotAuthorize(t *testing.T) {
	handler := &captureLogHandler{}
	logger := slog.New(handler)
	factory := newFakeEchoFactory()
	factory.setTransform(func(mic, _ []float32) {
		for i := range mic {
			mic[i] = 0.25
		}
	})
	factory.setEvidence(func(call int, mic, _ []float32) ports.EchoEvidence {
		rms, _ := segmentLevel(mic)
		return ports.EchoEvidence{
			RefActive:      true,
			Supported:      true,
			Fresh:          call != 3,
			LagConfirmed:   true,
			Coherence:      0.95,
			CleanRMS:       rms,
			WindowSamples:  12000,
			IntervalFrames: 4,
		}
	})
	env := newEchoGateTestEnv(t, factory, WithLogger(logger), WithEchoGate(gateTestConfig()))
	env.pushGateFrames(4, true)
	env.waitFor("frames processed", func() bool {
		return factory.firstCanceller().snapshot().attempts >= 4
	})
	rec := env.disableMicAndWaitFinalGateReport(handler)
	require.Equal(t, int64(4), rec.attrs["processed_frames"])
	require.Equal(t, int64(1), rec.attrs["ref_gap_frames"])
	// Call 3 is held: supported but not fresh, so fresh/would only count 2.
	require.Equal(t, int64(3), rec.attrs["supported_frames"])
	require.Equal(t, int64(2), rec.attrs["fresh_frames"])
	require.Equal(t, int64(2), rec.attrs["would_gate_frames"])
	require.Equal(t, int64(0), rec.attrs["gated_frames"])
}

func TestEchoGatePassesOnMissingEvidenceOrReferenceCounters(t *testing.T) {
	tests := []struct {
		name     string
		withRef  bool
		evidence func(int, []float32, []float32) ports.EchoEvidence
	}{
		{
			name:     "no real reference",
			withRef:  false,
			evidence: realCleanEvidence(0.95, true, true),
		},
		{
			name:     "evidence ref inactive",
			withRef:  true,
			evidence: realCleanEvidence(0.95, true, false),
		},
		{
			name:     "unsupported evidence",
			withRef:  true,
			evidence: realCleanEvidence(0.95, false, true),
		},
		{
			name:     "zero evidence",
			withRef:  true,
			evidence: nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler := &captureLogHandler{}
			logger := slog.New(handler)
			factory := newFakeEchoFactory()
			factory.setTransform(func(mic, _ []float32) {
				for i := range mic {
					mic[i] = 0.25
				}
			})
			if tc.evidence != nil {
				factory.setEvidence(tc.evidence)
			}
			env := newEchoGateTestEnv(t, factory, WithLogger(logger), WithEchoGate(gateTestConfig()))
			env.pushGateFrames(4, tc.withRef)
			env.waitFor("frames processed", func() bool {
				return factory.firstCanceller().snapshot().attempts >= 4
			})
			env.waitFor("vad frame", func() bool { return env.vadFactory.processedCount() >= 1 })
			frames := env.vadFactory.framesSnapshot()
			require.NotEmpty(t, frames)
			for i, v := range frames[0] {
				require.InDelta(t, 0.25, v, 1e-5, "shadow pass sample %d", i)
			}
			rec := env.disableMicAndWaitFinalGateReport(handler)
			require.Equal(t, int64(4), rec.attrs["processed_frames"])
			require.Zero(t, rec.attrs["fresh_frames"], "no usable fresh evidence")
			require.Zero(t, rec.attrs["would_gate_frames"])
			require.Zero(t, rec.attrs["gated_frames"])
		})
	}
}

func TestEchoGateSilenceFloorCountersWithoutMuting(t *testing.T) {
	handler := &captureLogHandler{}
	logger := slog.New(handler)
	factory := newFakeEchoFactory()
	factory.setTransform(func(mic, _ []float32) {
		for i := range mic {
			mic[i] = 0.01
		}
	})
	factory.setEvidence(realCleanEvidence(0.1, true, true))
	env := newEchoGateTestEnv(t, factory, WithLogger(logger), WithEchoGate(gateTestConfig()))
	env.pushGateFrames(4, true)
	env.waitFor("frames processed", func() bool {
		return factory.firstCanceller().snapshot().attempts >= 4
	})
	env.waitFor("vad frame", func() bool { return env.vadFactory.processedCount() >= 1 })
	frames := env.vadFactory.framesSnapshot()
	require.NotEmpty(t, frames)
	for i, v := range frames[0] {
		require.InDelta(t, 0.01, v, 1e-5, "shadow must not mute near-empty frame sample %d", i)
	}
	rec := env.disableMicAndWaitFinalGateReport(handler)
	require.Equal(t, int64(4), rec.attrs["processed_frames"])
	require.Equal(t, int64(1), rec.attrs["ref_gap_frames"])
	require.Equal(t, int64(3), rec.attrs["fresh_frames"])
	require.Equal(t, int64(3), rec.attrs["would_gate_frames"])
	require.Equal(t, int64(0), rec.attrs["gated_frames"])
}

func TestEchoGateBypassAfterProcessFailure(t *testing.T) {
	factory := newFakeEchoFactory()
	factory.setFail(func(int, []float32, []float32) error {
		return errors.New("process failed")
	})
	env := newEchoGateTestEnv(t, factory, WithEchoGate(gateTestConfig()))
	c := factory.firstCanceller()
	env.pushGateFrames(4, true)
	env.waitFor("bypassed", func() bool {
		snap := c.snapshot()
		return snap.attempts == 2 && snap.resets == 1 && snap.closes == 1
	})
	env.waitFor("vad frames", func() bool { return env.vadFactory.processedCount() >= 1 })
	frames := env.vadFactory.framesSnapshot()
	require.NotEmpty(t, frames)
	for i, v := range frames[0] {
		require.InDelta(t, 0.5, v, 1e-5, "bypass frame must stay raw, sample %d", i)
	}
}

func TestEchoGateResetRetryFrameObservation(t *testing.T) {
	handler := &captureLogHandler{}
	logger := slog.New(handler)
	factory := newFakeEchoFactory()
	factory.setFail(func(call int, _ []float32, _ []float32) error {
		if call == 1 {
			return errors.New("transient failure")
		}
		return nil
	})
	factory.setTransform(func(mic, _ []float32) {
		for i := range mic {
			mic[i] = 0.25
		}
	})
	factory.setEvidence(realCleanEvidence(0.9, true, true))
	env := newEchoGateTestEnv(t, factory, WithLogger(logger), WithEchoGate(gateTestConfig()))
	env.pushGateFrames(4, true)
	env.waitFor("frames processed", func() bool {
		return factory.firstCanceller().snapshot().attempts >= 5
	})
	env.waitFor("vad frame", func() bool { return env.vadFactory.processedCount() >= 1 })
	frames := env.vadFactory.framesSnapshot()
	require.NotEmpty(t, frames)
	for i, v := range frames[0] {
		require.InDelta(t, 0.25, v, 1e-5, "shadow must not mutate retry frame sample %d", i)
	}
	snap := factory.firstCanceller().snapshot()
	require.Equal(t, 5, snap.attempts)
	require.Equal(t, 1, snap.resets)
	rec := env.disableMicAndWaitFinalGateReport(handler)
	require.Equal(t, int64(4), rec.attrs["processed_frames"])
	require.Equal(t, int64(1), rec.attrs["ref_gap_frames"])
	require.Equal(t, int64(3), rec.attrs["fresh_frames"])
	require.Equal(t, int64(3), rec.attrs["would_gate_frames"])
	require.Equal(t, int64(0), rec.attrs["gated_frames"])
}

func TestEchoGateReferenceContinuity(t *testing.T) {
	handler := &captureLogHandler{}
	logger := slog.New(handler)
	setup := func(t *testing.T) (*testEnv, *fakeEchoCanceller) {
		t.Helper()
		handler.records = nil
		factory := newFakeEchoFactory()
		factory.setTransform(func(mic, _ []float32) {
			for i := range mic {
				mic[i] = 0.25
			}
		})
		factory.setEvidence(realCleanEvidence(0.9, true, true))
		env := newEchoGateTestEnv(t, factory, WithLogger(logger), WithEchoGate(gateTestConfig()))
		c := factory.firstCanceller()
		env.pushGateFrames(2, true)
		env.waitFor("warmup processed", func() bool { return c.snapshot().attempts >= 2 })
		env.waitFor("ring drained", func() bool { return env.svc.referenceRing.Load().Stats().Buffered == 0 })
		return env, c
	}
	finishAndCheck := func(t *testing.T, env *testEnv, c *fakeEchoCanceller, before int, addReference bool) {
		t.Helper()
		if addReference {
			env.pushGateFrameWithReferenceFrames(ports.EchoFrameSize)
		} else {
			env.pushCaptureSamples(constantSamples(ports.EchoFrameSize, 0.5))
		}
		env.waitFor("resumed frame processed", func() bool { return c.snapshot().attempts >= 4 })
		require.Greater(t, c.snapshot().evidenceInvalidations, before)
		require.Zero(t, c.snapshot().resets, "continuity handling must not reset the adaptive filter")
		rec := env.disableMicAndWaitFinalGateReport(handler)
		require.Equal(t, int64(4), rec.attrs["processed_frames"])
		require.Equal(t, int64(2), rec.attrs["ref_gap_frames"])
		require.Equal(t, int64(2), rec.attrs["fresh_frames"])
		require.Equal(t, int64(2), rec.attrs["would_gate_frames"])
		require.Equal(t, int64(0), rec.attrs["gated_frames"])
	}

	t.Run("partial underrun", func(t *testing.T) {
		env, c := setup(t)
		before := c.snapshot().evidenceInvalidations
		env.pushGateFrameWithReferenceFrames(ports.EchoFrameSize / 2)
		env.waitFor("partial frame processed", func() bool { return c.snapshot().attempts >= 3 })
		require.Greater(t, c.snapshot().evidenceInvalidations, before)
		finishAndCheck(t, env, c, before, true)
	})

	t.Run("producer overwrite", func(t *testing.T) {
		env, c := setup(t)
		before := c.snapshot().evidenceInvalidations
		ring := env.svc.referenceRing.Load()
		require.NotNil(t, ring)
		overwrite := make([]float32, ring.Capacity()+4000)
		for i := range overwrite {
			overwrite[i] = 0.6
		}
		ring.PushRender(overwrite)
		env.pushCaptureSamples(constantSamples(ports.EchoFrameSize, 0.5))
		env.waitFor("overwrite frame processed", func() bool { return c.snapshot().attempts >= 3 })
		require.Greater(t, c.snapshot().evidenceInvalidations, before)
		finishAndCheck(t, env, c, before, false)
	})

	t.Run("generation change without silence", func(t *testing.T) {
		env, c := setup(t)
		before := c.snapshot().evidenceInvalidations
		ring := env.svc.referenceRing.Load()
		require.NotNil(t, ring)
		env.svc.publishReferenceFormat(ring, ports.PlaybackInfo{SampleRate: 48000, Channels: 2})
		env.pushGateFrameWithReferenceFrames(ports.EchoFrameSize)
		env.waitFor("generation frame processed", func() bool { return c.snapshot().attempts >= 3 })
		require.Greater(t, c.snapshot().evidenceInvalidations, before)
		finishAndCheck(t, env, c, before, true)
	})
}

func TestEchoGateFlushesFinalPartialWindow(t *testing.T) {
	handler := &captureLogHandler{}
	logger := slog.New(handler)
	factory := newFakeEchoFactory()
	factory.setTransform(func(mic, _ []float32) {
		for i := range mic {
			mic[i] = 0.25
		}
	})
	factory.setEvidence(realCleanEvidence(0.9, true, true))
	env := newEchoGateTestEnv(t, factory, WithLogger(logger), WithEchoGate(gateTestConfig()))
	env.pushGateFrames(10, true)
	env.waitFor("frames processed", func() bool {
		return factory.firstCanceller().snapshot().attempts >= 10
	})
	rec := env.disableMicAndWaitFinalGateReport(handler)
	require.Equal(t, true, rec.attrs["final"])
	require.Equal(t, int64(10), rec.attrs["processed_frames"])
	require.Equal(t, int64(9), rec.attrs["fresh_frames"])
	require.Equal(t, int64(9), rec.attrs["would_gate_frames"])
	require.Equal(t, int64(0), rec.attrs["gated_frames"])
	require.Equal(t, int64(1), rec.attrs["ref_gap_frames"])
	require.InDelta(t, 0.25, rec.attrs["clean_rms_min"], 1e-5)
	require.InDelta(t, 0.25, rec.attrs["clean_rms_max"], 1e-5)
}

func TestEchoGateFlushesPartialWindowOnFailureBypass(t *testing.T) {
	handler := &captureLogHandler{}
	logger := slog.New(handler)
	factory := newFakeEchoFactory()
	factory.setFail(func(call int, _ []float32, _ []float32) error {
		if call >= 4 {
			return errors.New("process failed")
		}
		return nil
	})
	factory.setTransform(func(mic, _ []float32) {
		for i := range mic {
			mic[i] = 0.25
		}
	})
	factory.setEvidence(realCleanEvidence(0.9, true, true))
	env := newEchoGateTestEnv(t, factory, WithLogger(logger), WithEchoGate(gateTestConfig()))
	env.pushGateFrames(4, true)
	env.waitFor("final gate report on disable", func() bool {
		for _, rec := range handler.recordsSnapshot() {
			if rec.msg == "voice: aec gate" && rec.attrs["final"] == true {
				return true
			}
		}
		return false
	})
	rec, ok := handler.find("voice: aec gate", slog.LevelDebug)
	require.True(t, ok)
	require.Equal(t, true, rec.attrs["final"])
	require.Equal(t, int64(3), rec.attrs["processed_frames"])
	require.Equal(t, int64(2), rec.attrs["fresh_frames"])
	require.Equal(t, int64(2), rec.attrs["would_gate_frames"])
	require.Equal(t, int64(0), rec.attrs["gated_frames"])
	require.Equal(t, int64(1), rec.attrs["ref_gap_frames"])
}

func TestEchoGateRequestsEvidenceOnlyWhenEnabled(t *testing.T) {
	tests := []struct {
		name        string
		opts        []Option
		wantRequest bool
	}{
		{name: "default off does not request evidence", opts: nil, wantRequest: false},
		{name: "shadow requests evidence", opts: []Option{WithEchoGate(gateTestConfig())}, wantRequest: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			factory := newFakeEchoFactory()
			env := newTestEnv(t)
			env.input = newFakeAudioInput(48000, 1)
			env.echo = factory
			env.start(tc.opts...)
			env.enableMic()
			env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
			opts := factory.optionsSnapshot()
			require.Len(t, opts, 1)
			require.Equal(t, tc.wantRequest, opts[0].Evidence)
		})
	}
}

func TestNewServiceRejectsEnforceEchoGate(t *testing.T) {
	env := newTestEnv(t)
	_, err := NewService(context.Background(), Dependencies{
		Conversations: env.dialogue,
		Profiles:      env.profiles,
		Preferences:   env.prefs,
		Interruptions: env.arbiter,
	}, WithEchoGate(EchoGateConfig{
		Mode:                      EchoGateEnforce,
		CoherenceThreshold:        0.8,
		CoherenceReleaseThreshold: 0.4,
	}))
	require.ErrorIs(t, err, ErrEchoGateEnforceDisabled)
	require.ErrorIs(t, err, ErrInvalidEchoGateConfig)
}

func TestNewServiceRejectsInvalidEchoGate(t *testing.T) {
	env := newTestEnv(t)
	_, err := NewService(context.Background(), Dependencies{
		Conversations: env.dialogue,
		Profiles:      env.profiles,
		Preferences:   env.prefs,
		Interruptions: env.arbiter,
	}, WithEchoGate(EchoGateConfig{Mode: EchoGateShadow}))
	require.ErrorIs(t, err, ErrInvalidEchoGateConfig)
}
