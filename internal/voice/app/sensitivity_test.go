package app

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestCaptureSensitivityGateLive(t *testing.T) {
	env := newTestEnv(t)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	env.dialogue.addReply("Answer.")
	env.start()
	env.enableMic()

	quiet := constantSamples(audio.FrameSize, 0.001) // -60 dBFS
	env.feedFrame(0.9, quiet)
	require.Equal(t, domain.VoiceListening, env.svc.GetVoiceStatus().State)
	require.Empty(t, env.sttFactory.requestsSnapshot())

	env.prefs.setMicSensitivityDb(-60)
	env.feedFrame(0.9, quiet)
	env.waitFor("speech started at boundary", func() bool {
		return env.svc.GetVoiceStatus().State == domain.VoiceCapturing
	})

	for range 7 {
		env.feedFrame(0.9, quiet)
	}
	for range 4 {
		env.feedFrame(0.0, quiet)
	}
	env.waitTranscripts(1)
}

func TestCaptureSensitivityReadErrorUsesDefaultAndKeepsPrevious(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setCapturePreferencesErr(errors.New("settings failed"))
	env.start()
	env.enableMic()

	quiet := constantSamples(audio.FrameSize, 0.001)
	env.feedFrame(0.9, quiet)
	require.Equal(t, domain.VoiceListening, env.svc.GetVoiceStatus().State)

	env.prefs.setCapturePreferencesErr(nil)
	env.prefs.setMicSensitivityDb(-60)
	env.feedFrame(0.9, quiet)
	env.waitFor("boundary start after recovery", func() bool {
		return env.svc.GetVoiceStatus().State == domain.VoiceCapturing
	})
}

func TestBargeInSensitivityGateLive(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("stop").fn)
	release := make(chan struct{})
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	startSpeakingTurn(t, env, release, "First.")

	mark := env.stateMark()
	requestsBefore := len(env.sttFactory.requestsSnapshot())
	quiet := constantSamples(audio.FrameSize, 0.001)
	env.feedFrame(0.9, quiet)
	time.Sleep(20 * time.Millisecond)
	require.NotContains(t, env.stateNamesAfter(mark), domain.VoiceCapturing)
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)
	require.Len(t, env.sttFactory.requestsSnapshot(), requestsBefore)

	env.prefs.setMicSensitivityDb(-60)
	env.feedFrame(0.9, quiet)
	env.waitStateAfter(mark, domain.VoiceCapturing, "")
	close(release)
}

func TestMicMonitorInputDbfsRawPreview(t *testing.T) {
	env := startMonitorEnv(t)
	require.NoError(t, env.svc.StartMicMonitor(t.Context(), "mic-2"))

	ev := env.waitMicLevel(0, "tick without samples", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == ""
	})
	require.Nil(t, ev.InputDbfs)
	require.False(t, ev.Processed)

	stream := env.input.currentStream()
	env.pushFrames(stream, 24, 0.1)
	ev = env.waitMicLevel(0, "raw input dbfs", func(ev VoiceMicLevelEvent) bool {
		return ev.InputDbfs != nil
	})
	require.InDelta(t, -20, *ev.InputDbfs, 0.1)
	require.False(t, ev.Processed)
	require.Positive(t, ev.Level)

	env.pushFrames(stream, 24, 1e-6)
	ev = env.waitMicLevel(0, "input dbfs clamped to -80", func(ev VoiceMicLevelEvent) bool {
		return ev.InputDbfs != nil && *ev.InputDbfs <= -79.9
	})
	require.InDelta(t, -80, *ev.InputDbfs, 1e-9)
}

func TestCaptureMicLevelInputDbfsProcessedOnlyAEC(t *testing.T) {
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	factory := newFakeEchoFactory()
	factory.setTransform(func(mic, _ []float32) {
		for i := range mic {
			mic[i] = 0.01
		}
	})
	env.echo = factory
	env.start(WithMicLevelInterval(testMonitorInterval))
	env.enableMic()
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })

	chunk := constantSamples(4*ports.EchoFrameSize, 0.1)
	for range 4 {
		env.pushCaptureSamples(chunk)
	}
	ev := env.waitMicLevel(0, "aec processed input", func(ev VoiceMicLevelEvent) bool {
		return ev.InputDbfs != nil && ev.Processed
	})
	require.InDelta(t, -40, *ev.InputDbfs, 0.5)
	require.Positive(t, ev.Level)
}

func TestCaptureMicLevelInputDbfsWithoutAEC(t *testing.T) {
	env := newTestEnv(t)
	env.start(WithMicLevelInterval(testMonitorInterval))
	env.enableMic()
	env.feedFrame(0.0, constantSamples(audio.FrameSize, 0.1))
	ev := env.waitMicLevel(0, "raw capture input", func(ev VoiceMicLevelEvent) bool {
		return ev.InputDbfs != nil
	})
	require.InDelta(t, -20, *ev.InputDbfs, 0.1)
	require.False(t, ev.Processed)
}

func TestCaptureMicLevelInputDbfsAfterAECBypass(t *testing.T) {
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	factory := newFakeEchoFactory()
	factory.setFail(func(int, []float32, []float32) error {
		return errors.New("process failed")
	})
	env.echo = factory
	env.start(WithMicLevelInterval(testMonitorInterval))
	env.enableMic()
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
	c := factory.firstCanceller()

	chunk := constantSamples(4*ports.EchoFrameSize, 0.1)
	env.pushCaptureSamples(chunk)
	env.waitFor("stage bypassed", func() bool { return c.snapshot().closes == 1 })
	env.pushCaptureSamples(chunk)
	ev := env.waitMicLevel(0, "raw input after bypass", func(ev VoiceMicLevelEvent) bool {
		return ev.InputDbfs != nil
	})
	require.InDelta(t, -20, *ev.InputDbfs, 0.5)
	require.False(t, ev.Processed)
}

func TestTapMonitorUsesProcessedCaptureInput(t *testing.T) {
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	factory := newFakeEchoFactory()
	factory.setTransform(func(mic, _ []float32) {
		for i := range mic {
			mic[i] = 0.01
		}
	})
	env.echo = factory
	env.start(WithMicLevelInterval(testMonitorInterval))
	env.enableMic()
	require.NoError(t, env.svc.StartMicMonitor(t.Context(), "mic-2"))
	require.Equal(t, 1, env.input.openCount())
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })

	chunk := constantSamples(4*ports.EchoFrameSize, 0.1)
	for range 4 {
		env.pushCaptureSamples(chunk)
	}
	ev := env.waitMicLevel(0, "tap processed input", func(ev VoiceMicLevelEvent) bool {
		return ev.InputDbfs != nil && ev.Processed
	})
	require.InDelta(t, -40, *ev.InputDbfs, 0.5)
	require.Equal(t, 1, env.input.openCount())
}

func TestMicLevelFeedInputDbfsMaxPerTick(t *testing.T) {
	feed := newMicLevelFeed()
	feed.observeInputSamples(constantSamples(64, 0.1), true)
	feed.observeInputSamples(constantSamples(64, 0.5), true)
	feed.observeInputSamples(constantSamples(64, 0.2), false)

	level, inputDbfs, processed := feed.tick()
	require.Zero(t, level)
	require.NotNil(t, inputDbfs)
	require.InDelta(t, -6.0206, *inputDbfs, 1e-3)
	require.True(t, processed)

	_, inputDbfs, processed = feed.tick()
	require.Nil(t, inputDbfs)
	require.False(t, processed)

	feed.observeInputSamples(constantSamples(64, 0), true)
	_, inputDbfs, processed = feed.tick()
	require.NotNil(t, inputDbfs)
	require.Equal(t, -80.0, *inputDbfs)
	require.True(t, processed)
}

func TestInputDbfsFromRMSClamps(t *testing.T) {
	tests := []struct {
		name string
		rms  float64
		want float64
	}{
		{name: "zero", rms: 0, want: -80},
		{name: "below floor", rms: 1e-6, want: -80},
		{name: "full scale", rms: 1, want: 0},
		{name: "above full scale", rms: 2, want: 0},
		{name: "minus twenty", rms: 0.1, want: -20},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.InDelta(t, tc.want, inputDbfsFromRMS(tc.rms), 1e-6)
		})
	}
}
