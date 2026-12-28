package app

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

const testMonitorInterval = 5 * time.Millisecond

func startMonitorEnv(t *testing.T) *testEnv {
	t.Helper()
	env := newTestEnv(t)
	env.start(WithMicLevelInterval(testMonitorInterval))
	return env
}

func monitorSamples(amp float32, count int) []float32 {
	out := make([]float32, count)
	for i := range out {
		out[i] = amp
	}
	return out
}

func (e *testEnv) pushFrames(stream *fakeCaptureStream, count int, amp float32) {
	e.t.Helper()
	for range count {
		require.True(e.t, stream.pushFrame(ports.AudioFrame{
			Samples:    monitorSamples(amp, 320),
			SampleRate: stream.info.SampleRate,
			Channels:   stream.info.Channels,
		}))
	}
}

// waitMicLevel waits for a level event after index matching pred.
func (e *testEnv) waitMicLevel(index int, desc string, pred func(VoiceMicLevelEvent) bool) VoiceMicLevelEvent {
	e.t.Helper()
	var out VoiceMicLevelEvent
	e.waitFor(desc, func() bool {
		levels := e.sink.micLevelsSnapshot()
		for i := index; i < len(levels); i++ {
			if pred(levels[i]) {
				out = levels[i]
				return true
			}
		}
		return false
	})
	return out
}

func TestMicMonitorOwnStream(t *testing.T) {
	env := startMonitorEnv(t)
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))

	require.Equal(t, 1, env.input.openCount())
	require.Equal(t, []ports.CaptureRequest{{
		SampleRate: monitorCaptureSampleRate,
		Channels:   monitorCaptureChannels,
		DeviceID:   "mic-2",
	}}, env.input.requestSnapshot())
	require.Empty(t, env.sink.statesSnapshot(), "monitoring must not change voice state")

	stream := env.input.currentStream()
	env.pushFrames(stream, 24, 0.1)
	ev := env.waitMicLevel(0, "own-stream mic level above half scale", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})
	require.GreaterOrEqual(t, ev.Level, 0.5)
	require.LessOrEqual(t, ev.Level, 1.0)
	for _, sample := range env.sink.micLevelsSnapshot() {
		require.Empty(t, sample.Error)
		require.GreaterOrEqual(t, sample.Level, 0.0)
		require.LessOrEqual(t, sample.Level, 1.0)
	}

	require.NoError(t, env.svc.StopMicMonitor(context.Background()))
	levels := env.sink.micLevelsSnapshot()
	require.Equal(t, VoiceMicLevelEvent{Level: 0}, levels[len(levels)-1])
	require.True(t, stream.closed.Load())

	// Stop is idempotent and emits nothing while not monitoring.
	mark := len(env.sink.micLevelsSnapshot())
	require.NoError(t, env.svc.StopMicMonitor(context.Background()))
	var monitoring bool
	require.True(t, env.svc.postWait(context.Background(), func() {
		monitoring = env.svc.monitor != nil
	}))
	require.False(t, monitoring)
	require.Len(t, env.sink.micLevelsSnapshot(), mark)
}

func TestMicMonitorTapsActiveCapture(t *testing.T) {
	env := startMonitorEnv(t)
	env.enableMic()
	require.Equal(t, 1, env.input.openCount())

	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	require.Equal(t, 1, env.input.openCount(), "monitor must not open a second capture stream while the mic is on")

	before := len(env.sink.micLevelsSnapshot())
	for range 3 {
		env.feedFrame(0.0, nil)
	}
	ev := env.waitMicLevel(before, "tapped mic level above half scale", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})
	require.Positive(t, ev.Level)

	require.NoError(t, env.svc.StopMicMonitor(context.Background()))
	require.Equal(t, 1, env.input.openCount())
}

func TestMicMonitorEnableDisableTransitions(t *testing.T) {
	env := startMonitorEnv(t)
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	require.Equal(t, 1, env.input.openCount())
	monitorStream := env.input.currentStream()

	// Enabling the mic closes the monitor's own stream and taps the pipeline.
	env.enableMic()
	require.Equal(t, 2, env.input.openCount())
	require.Empty(t, env.input.requestSnapshot()[1].DeviceID)
	env.waitFor("monitor own stream closed on mic enable", func() bool { return monitorStream.closed.Load() })

	beforeTap := len(env.sink.micLevelsSnapshot())
	for range 3 {
		env.feedFrame(0.0, nil)
	}
	env.waitMicLevel(beforeTap, "tapped level after mic enable", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})

	// Disabling the mic reopens the monitor's own stream on its device.
	env.disableMic()
	env.waitFor("monitor reopened own stream", func() bool { return env.input.openCount() == 3 })
	require.Equal(t, "mic-2", env.input.requestSnapshot()[2].DeviceID)
	reopened := env.input.currentStream()
	beforeOwn := len(env.sink.micLevelsSnapshot())
	env.pushFrames(reopened, 24, 0.1)
	env.waitMicLevel(beforeOwn, "own level after mic disable", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})
	require.True(t, monitorStream.closed.Load())
}

func TestMicMonitorReopenFailureAfterDisableMic(t *testing.T) {
	env := startMonitorEnv(t)
	env.enableMic()
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	require.Equal(t, 1, env.input.openCount())

	env.input.openErr = fmt.Errorf("%w: mic-2 unplugged", ports.ErrDeviceUnavailable)
	env.disableMic()

	ev := env.waitMicLevel(0, "monitor reopen error event", func(ev VoiceMicLevelEvent) bool {
		return ev.Error != ""
	})
	require.Zero(t, ev.Level)
	require.Contains(t, ev.Error, "microphone is unavailable")
	require.Contains(t, ev.Error, "mic-2")

	// Monitoring stopped: a later stop is a no-op and no further levels arrive.
	before := len(env.sink.micLevelsSnapshot())
	require.NoError(t, env.svc.StopMicMonitor(context.Background()))
	var monitoring bool
	require.True(t, env.svc.postWait(context.Background(), func() {
		monitoring = env.svc.monitor != nil
	}))
	require.False(t, monitoring)
	require.Len(t, env.sink.micLevelsSnapshot(), before)
}

func TestMicMonitorReadErrorEmitsErrorAndStops(t *testing.T) {
	env := startMonitorEnv(t)
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	stream := env.input.currentStream()
	env.pushFrames(stream, 1, 0.1)
	stream.fail(errors.New("device unplugged"))

	ev := env.waitMicLevel(0, "monitor read error event", func(ev VoiceMicLevelEvent) bool {
		return ev.Error != ""
	})
	require.Equal(t, "microphone is unavailable: device unplugged", ev.Error)
	require.Zero(t, ev.Level)

	before := len(env.sink.micLevelsSnapshot())
	var monitoring bool
	require.True(t, env.svc.postWait(context.Background(), func() {
		monitoring = env.svc.monitor != nil
	}))
	require.False(t, monitoring)
	require.Len(t, env.sink.micLevelsSnapshot(), before)
	require.True(t, stream.closed.Load())

	// Monitoring ended, so a new start opens a fresh stream.
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	require.Equal(t, 2, env.input.openCount())
}

func TestMicMonitorReplace(t *testing.T) {
	env := startMonitorEnv(t)
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-1"))
	first := env.input.currentStream()

	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	require.Equal(t, 2, env.input.openCount())
	require.True(t, first.closed.Load())
	reqs := env.input.requestSnapshot()
	require.Equal(t, "mic-1", reqs[0].DeviceID)
	require.Equal(t, "mic-2", reqs[1].DeviceID)

	second := env.input.currentStream()
	env.pushFrames(second, 24, 0.1)
	env.waitMicLevel(0, "level from replaced monitor", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})
}

func TestMicMonitorStartSuperseded(t *testing.T) {
	env := newTestEnv(t)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	env.input.setOpenHook(func(_ context.Context, call int) error {
		if call == 1 {
			started <- struct{}{}
			<-release
		}
		return nil
	})
	env.start(WithMicLevelInterval(testMonitorInterval))

	first := make(chan error, 1)
	go func() { first <- env.svc.StartMicMonitor(context.Background(), "mic-1") }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("first monitor start did not reach OpenCapture")
	}

	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	close(release)
	select {
	case err := <-first:
		require.ErrorIs(t, err, ErrMonitorSuperseded)
	case <-time.After(3 * time.Second):
		t.Fatal("superseded monitor start did not return")
	}
	require.Equal(t, 2, env.input.openCount())
	require.Equal(t, "mic-2", env.input.requestSnapshot()[1].DeviceID)
	require.NoError(t, env.svc.StopMicMonitor(context.Background()))
}

func TestMicMonitorStopWhileOpening(t *testing.T) {
	env := newTestEnv(t)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	env.input.setOpenHook(func(_ context.Context, call int) error {
		if call == 1 {
			started <- struct{}{}
			<-release
		}
		return nil
	})
	env.start(WithMicLevelInterval(testMonitorInterval))

	result := make(chan error, 1)
	go func() { result <- env.svc.StartMicMonitor(context.Background(), "mic-1") }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("monitor start did not reach OpenCapture")
	}

	require.NoError(t, env.svc.StopMicMonitor(context.Background()))
	close(release)
	select {
	case err := <-result:
		require.ErrorIs(t, err, ErrMonitorSuperseded)
	case <-time.After(3 * time.Second):
		t.Fatal("stopped monitor start did not return")
	}
	env.waitFor("superseded monitor stream closed", func() bool {
		return env.input.currentStream().closed.Load()
	})
	levels := env.sink.micLevelsSnapshot()
	require.NotEmpty(t, levels)
	require.Equal(t, VoiceMicLevelEvent{Level: 0}, levels[len(levels)-1])
}

func TestServiceStopClosesMonitor(t *testing.T) {
	env := startMonitorEnv(t)
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	stream := env.input.currentStream()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, env.svc.Stop(ctx))
	require.True(t, stream.closed.Load())
}

func TestMicMonitorUnavailableService(t *testing.T) {
	env := newTestEnv(t)
	env.input = nil
	env.output = nil
	env.vadFactory = nil
	env.sttFactory = nil
	env.ttsFactory = nil
	env.start()

	require.ErrorIs(t, env.svc.StartMicMonitor(context.Background(), "mic-1"), ErrUnavailable)
	require.NoError(t, env.svc.StopMicMonitor(context.Background()))
	require.Empty(t, env.sink.micLevelsSnapshot())
}

func TestMicLevelsBypassEventBufferAndSpool(t *testing.T) {
	env := newTestEnv(t)
	env.spool = &fakeEventSpool{}
	env.start(WithMicLevelInterval(testMonitorInterval))
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	env.pushFrames(env.input.currentStream(), 24, 0.1)
	env.waitMicLevel(0, "level emitted", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})
	require.NoError(t, env.svc.StopMicMonitor(context.Background()))

	env.spool.mu.Lock()
	pushCalls := env.spool.pushCalls
	records := len(env.spool.records)
	env.spool.mu.Unlock()
	require.Zero(t, pushCalls, "levels must not be spooled")
	require.Zero(t, records)
	require.Empty(t, env.sink.statesSnapshot())
	require.NotEmpty(t, env.sink.micLevelsSnapshot())
}

func TestMicMonitorStartOpenErrorIsSynchronous(t *testing.T) {
	env := startMonitorEnv(t)
	env.input.openErr = fmt.Errorf("%w: mic-2 unavailable", ports.ErrDeviceUnavailable)

	err := env.svc.StartMicMonitor(context.Background(), "mic-2")
	require.ErrorIs(t, err, ports.ErrDeviceUnavailable)
	require.ErrorContains(t, err, "voice: open monitor capture device")
	require.ErrorContains(t, err, "mic-2 unavailable")

	var monitoring bool
	require.True(t, env.svc.postWait(context.Background(), func() {
		monitoring = env.svc.monitor != nil
	}))
	require.False(t, monitoring)

	require.Empty(t, env.sink.micLevelsSnapshot())
	require.NoError(t, env.svc.StopMicMonitor(context.Background()))
}

func TestMicMonitorPendingOpenHandedOverToEnableMic(t *testing.T) {
	env := newTestEnv(t)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	env.input.setOpenHook(func(_ context.Context, call int) error {
		if call == 1 {
			started <- struct{}{}
			<-release
		}
		return nil
	})
	env.start(WithMicLevelInterval(testMonitorInterval))

	result := make(chan error, 1)
	go func() { result <- env.svc.StartMicMonitor(context.Background(), "mic-2") }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("monitor start did not reach OpenCapture")
	}

	// The mic is enabled while the monitor stream is still opening.
	env.enableMic()
	close(release)
	select {
	case err := <-result:
		require.ErrorIs(t, err, ErrMonitorSuperseded)
	case <-time.After(3 * time.Second):
		t.Fatal("pending monitor start did not return")
	}
	require.Equal(t, 2, env.input.openCount())
	env.waitFor("stale monitor stream closed", func() bool {
		return env.input.openCount() == 2 && env.input.currentStream().closed.Load()
	})
	reqs := env.input.requestSnapshot()
	require.Equal(t, ports.CaptureRequest{
		SampleRate: monitorCaptureSampleRate,
		Channels:   monitorCaptureChannels,
		DeviceID:   "mic-2",
	}, reqs[0])

	var tap bool
	require.True(t, env.svc.postWait(context.Background(), func() {
		tap = env.svc.monitor != nil && env.svc.monitor.run != nil &&
			env.svc.monitor.run.mode == micMonitorTap
	}))
	require.True(t, tap, "monitor must tap the capture pipeline after the handover")

	before := len(env.sink.micLevelsSnapshot())
	// The capture stream is the first opened stream; the stale monitor stream
	// is the closed second one.
	env.pushFrames(env.input.firstStream(), 3, 0.1)
	env.waitMicLevel(before, "tap level after pending-open handover", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})
}

func TestCaptureReadErrorWithActiveTapMonitor(t *testing.T) {
	env := startMonitorEnv(t)
	env.enableMic()
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	require.Equal(t, 1, env.input.openCount())

	stream := env.input.currentStream()
	mark := env.stateMark()
	stream.fail(errors.New("device unplugged"))

	ev := env.waitLastStateAfter(mark, domain.VoiceIdle, "microphone is unavailable")
	require.False(t, ev.MicEnabled)
	require.Contains(t, ev.Error, "device unplugged")

	// The tap monitor loses its capture pipeline and reopens its own stream.
	env.waitFor("monitor reopened after capture failure", func() bool { return env.input.openCount() == 2 })
	require.Equal(t, "mic-2", env.input.requestSnapshot()[1].DeviceID)
	before := len(env.sink.micLevelsSnapshot())
	env.pushFrames(env.input.currentStream(), 24, 0.1)
	env.waitMicLevel(before, "own level after capture failure", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})
}

func TestStaleMonitorReadErrorDoesNotKillTapMonitor(t *testing.T) {
	env := startMonitorEnv(t)
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))

	var (
		state *micMonitorState
		run   *micMonitorRun
	)
	require.True(t, env.svc.postWait(context.Background(), func() {
		state = env.svc.monitor
		run = state.run
	}))
	require.NotNil(t, state)
	require.NotNil(t, run)
	require.Equal(t, micMonitorOwn, run.mode)

	env.enableMic()

	// A late read error from the stopped own stream must not stop the tap run.
	require.True(t, env.svc.postWait(context.Background(), func() {
		env.svc.handleMonitorReadError(state, run, errors.New("stale read error"))
	}))

	before := len(env.sink.micLevelsSnapshot())
	for range 3 {
		env.feedFrame(0.0, nil)
	}
	env.waitMicLevel(before, "tap monitor keeps emitting after stale error", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})

	var (
		active bool
		mode   micMonitorMode
	)
	require.True(t, env.svc.postWait(context.Background(), func() {
		active = env.svc.monitor == state && state.run != nil
		if state.run != nil {
			mode = state.run.mode
		}
	}))
	require.True(t, active)
	require.Equal(t, micMonitorTap, mode)
	for _, ev := range env.sink.micLevelsSnapshot() {
		require.Empty(t, ev.Error)
	}
}

func TestMonitorWithoutSourceEmitsFinalZeroWhenCaptureStops(t *testing.T) {
	env := startMonitorEnv(t)
	env.enableMic()
	env.feedFrame(0.0, nil)
	env.waitMicLevel(0, "capture level before stop", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})
	// Simulate a monitor state that owns neither a stream nor a publisher.
	require.True(t, env.svc.postWait(context.Background(), func() {
		env.svc.monitor = &micMonitorState{deviceID: "mic-2"}
	}))

	env.disableMic()
	env.waitFor("final zero after capture stop without monitor source", func() bool {
		levels := env.sink.micLevelsSnapshot()
		return len(levels) > 0 && levels[len(levels)-1] == (VoiceMicLevelEvent{Level: 0})
	})
}

func TestPendingMonitorHandoverKeepsFeedAliveWithoutFinalZero(t *testing.T) {
	env := newTestEnv(t)
	started := make(chan struct{}, 1)
	release := newTestSignal()
	defer release.Release()
	env.input.setOpenHook(func(ctx context.Context, call int) error {
		if call == 2 {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release.C():
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	})
	env.start(WithMicLevelInterval(testMonitorInterval))
	env.enableMic()
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	env.feedFrame(0.0, nil)
	env.waitMicLevel(0, "capture level before handover", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})

	env.disableMic()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("monitor open did not start")
	}
	before := len(env.sink.micLevelsSnapshot())
	require.NotEqual(t, VoiceMicLevelEvent{Level: 0}, env.sink.micLevelsSnapshot()[before-1])
	time.Sleep(20 * time.Millisecond)
	require.Len(t, env.sink.micLevelsSnapshot(), before, "pending monitor open must not spawn a second feed")

	release.Release()
	env.waitFor("monitor own stream reopened", func() bool { return env.input.openCount() == 2 })
	env.pushFrames(env.input.currentStream(), 24, 0.1)
	env.waitMicLevel(before, "own level after handover", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})
	require.NoError(t, env.svc.StopMicMonitor(context.Background()))
	levels := env.sink.micLevelsSnapshot()
	require.Equal(t, VoiceMicLevelEvent{Level: 0}, levels[len(levels)-1])
}

func TestDisableMicWithDisabledPermissionStopsMonitorAndEmitsSingleFinalZero(t *testing.T) {
	env := startMonitorEnv(t)
	env.enableMic()
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	env.feedFrame(0.0, nil)
	env.waitMicLevel(0, "capture level before permission disable", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})
	env.prefs.setMicrophoneEnabled(false, nil)
	mark := len(env.sink.micLevelsSnapshot())

	env.disableMic()
	env.waitFor("final zero after permission-disabled disable", func() bool {
		levels := env.sink.micLevelsSnapshot()
		return len(levels) > mark && levels[len(levels)-1] == (VoiceMicLevelEvent{Level: 0})
	})
	zeros := 0
	for _, ev := range env.sink.micLevelsSnapshot()[mark:] {
		if ev == (VoiceMicLevelEvent{Level: 0}) {
			zeros++
		}
	}
	require.Equal(t, 1, zeros)
	require.Equal(t, 1, env.input.openCount())
	var monitoring bool
	require.True(t, env.svc.postWait(context.Background(), func() { monitoring = env.svc.monitor != nil }))
	require.False(t, monitoring)
}

func TestMicLevelIntervalDefault(t *testing.T) {
	require.Equal(t, 100*time.Millisecond, defaultMicLevelInterval)

	env := newTestEnv(t)
	env.start()
	var interval time.Duration
	require.True(t, env.svc.postWait(context.Background(), func() {
		interval = env.svc.cfg.micLevelInterval
	}))
	require.Equal(t, 100*time.Millisecond, interval)
}

func TestMicLevelFromSamples(t *testing.T) {
	tests := []struct {
		name    string
		samples []float32
		want    float64
	}{
		{name: "empty is silence", samples: nil, want: 0},
		{name: "zero samples", samples: []float32{0, 0, 0, 0}, want: 0},
		{name: "full scale", samples: []float32{1, -1, 1, -1}, want: 1},
		{name: "clamped above full scale", samples: []float32{2, -2}, want: 1},
		{name: "minus 20 dBFS", samples: monitorSamples(0.1, 64), want: 40.0 / 60.0},
		{name: "minus 40 dBFS", samples: monitorSamples(0.01, 64), want: 20.0 / 60.0},
		{name: "minus 60 dBFS floor", samples: monitorSamples(0.001, 64), want: 0},
		{name: "below floor clamps to zero", samples: monitorSamples(0.0001, 64), want: 0},
		{name: "tiny values clamp to zero", samples: monitorSamples(1e-9, 64), want: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := micLevelFromSamples(tc.samples)
			require.InDelta(t, tc.want, got, 1e-5)
			require.GreaterOrEqual(t, got, 0.0)
			require.LessOrEqual(t, got, 1.0)
		})
	}
}

func TestMicLevelSmooth(t *testing.T) {
	tests := []struct {
		name string
		prev float64
		raw  float64
		want float64
	}{
		{name: "attack rise", prev: 0, raw: 1, want: 0.6},
		{name: "release fall", prev: 1, raw: 0, want: 0.85},
		{name: "steady", prev: 0.5, raw: 0.5, want: 0.5},
		{name: "clamped at one", prev: 1, raw: 2, want: 1},
		{name: "never negative", prev: 0, raw: -1, want: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.InDelta(t, tc.want, micLevelSmooth(tc.prev, tc.raw), 1e-9)
		})
	}
}
