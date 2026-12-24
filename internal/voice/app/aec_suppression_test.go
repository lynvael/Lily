package app

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestAECInitialNoiseSuppressionPassedToFactory(t *testing.T) {
	tests := []struct {
		name string
		pref ports.NoiseSuppression
	}{
		{name: "default on 15 db", pref: ports.NoiseSuppression{Enabled: true, Db: 15}},
		{name: "disabled zero db", pref: ports.NoiseSuppression{Enabled: false, Db: 0}},
		{name: "custom 30 db", pref: ports.NoiseSuppression{Enabled: true, Db: 30}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.input = newFakeAudioInput(48000, 1)
			factory := newFakeEchoFactory()
			env.echo = factory
			env.prefs.setNoiseSuppression(tc.pref)
			env.start()
			env.enableMic()
			env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })

			opts := factory.optionsSnapshot()
			require.Len(t, opts, 1)
			require.NotNil(t, opts[0].Suppression)
			require.Equal(t, tc.pref, *opts[0].Suppression)
			env.disableMic()
		})
	}
}

func TestAECInitialNoiseSuppressionReadErrorUsesDefault(t *testing.T) {
	handler := &captureLogHandler{}
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	factory := newFakeEchoFactory()
	env.echo = factory
	env.prefs.setNoiseSuppression(ports.NoiseSuppression{Enabled: false, Db: 0})
	env.prefs.setNoiseSuppressionErr(errors.New("settings unavailable"))
	env.start(WithLogger(slog.New(handler)))
	env.enableMic()
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })

	opts := factory.optionsSnapshot()
	require.Len(t, opts, 1)
	require.NotNil(t, opts[0].Suppression)
	require.Equal(t, ports.NoiseSuppression{Enabled: true, Db: 15}, *opts[0].Suppression)
	_, ok := handler.find("voice: read noise suppression preference", slog.LevelWarn)
	require.True(t, ok)
	env.disableMic()
}

func TestAECLiveNoiseSuppressionAppliedOnChange(t *testing.T) {
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	factory := newFakeEchoFactory()
	env.echo = factory
	env.start()
	env.enableMic()
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
	c := factory.firstCanceller()

	// Initial preference is delivered through EchoOptions, not SetNoiseSuppression.
	env.feedSilenceVADFrames48k(6)
	require.Empty(t, c.snapshot().suppression)

	off := ports.NoiseSuppression{Enabled: false, Db: 30}
	env.prefs.setNoiseSuppression(off)
	env.feedSilenceVADFrames48k(6)
	env.waitFor("disabled preference applied", func() bool {
		return len(c.snapshot().suppression) >= 1
	})
	require.Equal(t, []ports.NoiseSuppression{off}, c.snapshot().suppression)

	// Polling the same value must not call SetNoiseSuppression again.
	env.feedSilenceVADFrames48k(6)
	require.Len(t, c.snapshot().suppression, 1)

	on := ports.NoiseSuppression{Enabled: true, Db: 40}
	env.prefs.setNoiseSuppression(on)
	env.feedSilenceVADFrames48k(6)
	env.waitFor("reenabled preference applied", func() bool {
		return len(c.snapshot().suppression) >= 2
	})
	require.Equal(t, []ports.NoiseSuppression{off, on}, c.snapshot().suppression)

	// Disabling the mic closes the canceller cleanly after live changes.
	env.disableMic()
	require.Equal(t, 1, c.snapshot().closes)
}

func TestAECNoiseSuppressionReadErrorKeepsPrevious(t *testing.T) {
	handler := &captureLogHandler{}
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	factory := newFakeEchoFactory()
	env.echo = factory
	initial := ports.NoiseSuppression{Enabled: false, Db: 20}
	env.prefs.setNoiseSuppression(initial)
	env.start(WithLogger(slog.New(handler)))
	env.enableMic()
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
	c := factory.firstCanceller()
	opts := factory.optionsSnapshot()
	require.Len(t, opts, 1)
	require.NotNil(t, opts[0].Suppression)
	require.Equal(t, initial, *opts[0].Suppression)

	env.prefs.setNoiseSuppressionErr(errors.New("settings unavailable"))
	env.feedSilenceVADFrames48k(12)
	require.Empty(t, c.snapshot().suppression)
	_, ok := handler.find("voice: read noise suppression preference", slog.LevelWarn)
	require.True(t, ok, "read error must be logged")
	require.Equal(t, 1, handler.count("voice: read noise suppression preference"), "read errors are throttled")

	// Recovering with the same value applies nothing; a changed value applies live.
	env.prefs.setNoiseSuppressionErr(nil)
	env.feedSilenceVADFrames48k(6)
	require.Empty(t, c.snapshot().suppression)

	changed := ports.NoiseSuppression{Enabled: true, Db: 35}
	env.prefs.setNoiseSuppression(changed)
	env.feedSilenceVADFrames48k(6)
	env.waitFor("changed preference applied after recovery", func() bool {
		return len(c.snapshot().suppression) == 1
	})
	require.Equal(t, []ports.NoiseSuppression{changed}, c.snapshot().suppression)
	env.disableMic()
}

func TestAECNoiseSuppressionBypassedStageSafe(t *testing.T) {
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	factory := newFakeEchoFactory()
	factory.setFail(func(int, []float32, []float32) error {
		return errors.New("process failed")
	})
	env.echo = factory
	env.start()
	env.enableMic()
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
	c := factory.firstCanceller()

	env.pushCaptureSamples(constantSamples(ports.EchoFrameSize, 0.1))
	env.waitFor("stage bypassed and canceller closed", func() bool {
		return c.snapshot().closes == 1
	})

	env.prefs.setNoiseSuppression(ports.NoiseSuppression{Enabled: false, Db: 0})
	env.feedSilenceVADFrames48k(6)
	require.Empty(t, c.snapshot().suppression)
	env.disableMic()
	require.Equal(t, 1, c.snapshot().closes)
}

func (h *captureLogHandler) count(msg string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, rec := range h.records {
		if rec.msg == msg {
			n++
		}
	}
	return n
}
