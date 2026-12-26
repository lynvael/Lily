package app

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func constantSamples(n int, v float32) []float32 {
	out := make([]float32, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func (e *testEnv) pushCaptureSamples(samples []float32) {
	e.t.Helper()
	stream := e.input.currentStream()
	require.NotNil(e.t, stream)
	require.True(e.t, stream.pushFrame(ports.AudioFrame{
		Samples:    samples,
		SampleRate: stream.info.SampleRate,
		Channels:   stream.info.Channels,
	}))
}

// feedSilenceVADFrames48k pushes 48 kHz mono audio until want 16 kHz VAD frames
// have been processed with silence probability.
func (e *testEnv) feedSilenceVADFrames48k(want int) {
	e.t.Helper()
	for range want {
		e.vadFactory.pushProb(0)
	}
	before := e.vadFactory.processedCount()
	target := before + want
	chunk := constantSamples(4*ports.EchoFrameSize, 0)
	stream := e.input.currentStream()
	require.NotNil(e.t, stream)
	require.Equal(e.t, 48000, stream.info.SampleRate)
	deadline := time.Now().Add(3 * time.Second)
	for e.vadFactory.processedCount() < target && time.Now().Before(deadline) {
		if stream.pendingFrames() > 8 {
			time.Sleep(time.Millisecond)
			continue
		}
		require.True(e.t, stream.pushFrame(ports.AudioFrame{
			Samples: chunk, SampleRate: stream.info.SampleRate, Channels: stream.info.Channels,
		}))
	}
	require.GreaterOrEqual(e.t, e.vadFactory.processedCount(), target)
}

// feedSegment48k feeds speechFrames speech VAD frames plus the four exit
// frames through the 48 kHz AEC capture path.
func (e *testEnv) feedSegment48k(speechFrames int) {
	e.t.Helper()
	for range speechFrames {
		e.vadFactory.pushProb(0.9)
	}
	for range 4 {
		e.vadFactory.pushProb(0)
	}
	before := e.vadFactory.processedCount()
	target := before + speechFrames + 4
	chunk := constantSamples(4*ports.EchoFrameSize, 0.1)
	stream := e.input.currentStream()
	require.NotNil(e.t, stream)
	require.Equal(e.t, 48000, stream.info.SampleRate)
	deadline := time.Now().Add(5 * time.Second)
	for e.vadFactory.processedCount() < target && time.Now().Before(deadline) {
		if stream.pendingFrames() > 8 {
			time.Sleep(time.Millisecond)
			continue
		}
		require.True(e.t, stream.pushFrame(ports.AudioFrame{
			Samples: chunk, SampleRate: stream.info.SampleRate, Channels: stream.info.Channels,
		}))
	}
	require.GreaterOrEqual(e.t, e.vadFactory.processedCount(), target)
}

// waitAECIdle waits until queued capture frames are consumed and the fake
// canceller has been quiet for 25 ms.
func (e *testEnv) waitAECIdle(c *fakeEchoCanceller) {
	e.t.Helper()
	stream := e.input.currentStream()
	require.NotNil(e.t, stream)
	e.waitFor("capture stream drained", func() bool { return stream.pendingFrames() == 0 })
	prev := -1
	var stableSince time.Time
	e.waitFor("aec idle", func() bool {
		if stream.pendingFrames() != 0 {
			prev = -1
			return false
		}
		n := c.snapshot().attempts
		now := time.Now()
		if n != prev {
			prev = n
			stableSince = now
			return false
		}
		return now.Sub(stableSince) >= 25*time.Millisecond
	})
}

func TestAECCaptureRequest(t *testing.T) {
	tests := []struct {
		name     string
		withEcho bool
		want     ports.CaptureRequest
	}{
		{name: "without echo factory keeps default request", want: ports.CaptureRequest{}},
		{
			name:     "with echo factory requests 48 kHz mono",
			withEcho: true,
			want:     ports.CaptureRequest{SampleRate: 48000, Channels: 1},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			var factory *fakeEchoFactory
			if tc.withEcho {
				factory = newFakeEchoFactory()
				env.echo = factory
			}
			env.start()
			env.enableMic()
			require.Equal(t, []ports.CaptureRequest{tc.want}, env.input.requestSnapshot())
			if tc.withEcho {
				env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
				opts := factory.optionsSnapshot()
				suppression := ports.NoiseSuppression{Enabled: true, Db: 15}
				require.Equal(t, []ports.EchoOptions{{Suppression: &suppression}}, opts)
				env.disableMic()
				require.Equal(t, 1, factory.firstCanceller().snapshot().closes)
			}
		})
	}
}

func TestAECStageBetweenCaptureAndVAD(t *testing.T) {
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	factory := newFakeEchoFactory()
	factory.setTransform(func(mic, _ []float32) {
		for i := range mic {
			mic[i] = 0.25
		}
	})
	env.echo = factory
	env.start()
	env.enableMic()
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })

	chunk := constantSamples(ports.EchoFrameSize, 0.5)
	for range 4 {
		env.pushCaptureSamples(chunk)
	}
	env.waitFor("vad frame", func() bool { return env.vadFactory.processedCount() >= 1 })

	snap := factory.firstCanceller().snapshot()
	require.GreaterOrEqual(t, snap.attempts, 4)
	for i, mic := range snap.micFrames {
		require.Len(t, mic, ports.EchoFrameSize, "mic frame %d", i)
		require.Len(t, snap.refFrames[i], ports.EchoFrameSize, "ref frame %d", i)
		for _, v := range mic {
			require.InDelta(t, 0.5, v, 1e-6)
		}
		for _, v := range snap.refFrames[i] {
			require.Zero(t, v)
		}
	}

	frames := env.vadFactory.framesSnapshot()
	require.NotEmpty(t, frames)
	for i, v := range frames[0] {
		require.InDelta(t, 0.25, v, 1e-5, "vad sample %d must come from the AEC stage", i)
	}
}

func TestAECStageUsesNegotiatedCaptureRate(t *testing.T) {
	env := newTestEnv(t)
	env.input = newFakeAudioInput(16000, 1) // negotiated 16 kHz despite requesting 48 kHz
	factory := newFakeEchoFactory()
	factory.setTransform(func(mic, _ []float32) {
		for i := range mic {
			mic[i] = 0.25
		}
	})
	env.echo = factory
	env.start()
	env.enableMic()
	require.Equal(t, []ports.CaptureRequest{{SampleRate: 48000, Channels: 1}}, env.input.requestSnapshot())
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })

	// Two 512-sample 16 kHz device frames = 64 ms -> about 6 resampled 10 ms
	// AEC frames (not 2, which would mean the negotiated rate was ignored).
	chunk := constantSamples(512, 0.5)
	env.pushCaptureSamples(chunk)
	env.pushCaptureSamples(chunk)
	env.waitFor("aec frames after resample", func() bool {
		return factory.firstCanceller().snapshot().attempts >= 6
	})
	time.Sleep(20 * time.Millisecond)
	snap := factory.firstCanceller().snapshot()
	require.Equal(t, 6, snap.attempts)
	for i, mic := range snap.micFrames {
		require.Len(t, mic, ports.EchoFrameSize, "mic frame %d", i)
	}
	env.waitFor("vad frame", func() bool { return env.vadFactory.processedCount() >= 1 })
}

func TestAECReferenceTap(t *testing.T) {
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	factory := newFakeEchoFactory()
	env.echo = factory
	env.sttFactory.setTranscribeFn(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		return ports.Transcript{Text: "hello"}, nil
	})
	env.dialogue.addReply("Answer.")
	env.start()
	env.enableMic()
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
	c := factory.firstCanceller()

	// No playback yet: the reference frame is silence.
	env.pushCaptureSamples(constantSamples(ports.EchoFrameSize, 0.1))
	env.waitFor("first process", func() bool { return c.snapshot().attempts >= 1 })
	snap := c.snapshot()
	for _, v := range snap.refFrames[0] {
		require.Zero(t, v)
	}

	// A completed turn opens a playback stream with the session ring attached.
	env.feedSegment48k(8)
	env.waitListeningClean(1)
	_, reqs := env.output.snapshot()
	require.NotEmpty(t, reqs)
	playReq := reqs[len(reqs)-1]
	require.NotNil(t, playReq.Reference)
	ring := env.svc.referenceRing.Load()
	require.NotNil(t, ring)
	gotRing, ok := playReq.Reference.(*audio.ReferenceRing)
	require.True(t, ok)
	require.Same(t, ring, gotRing)
	format := env.svc.referenceFormat.Load()
	require.NotNil(t, format)
	require.Same(t, ring, format.ring)
	require.Equal(t, ports.PlaybackInfo{SampleRate: 48000, Channels: 2}, format.info)

	// Simulate the device callback: 480 stereo frames (48 kHz) with L=0.5,
	// R=0.25; the reader downmixes to 0.375 mono.
	interleaved := make([]float32, 480*2)
	for i := range 480 {
		interleaved[2*i] = 0.5
		interleaved[2*i+1] = 0.25
	}
	env.waitAECIdle(c)
	playReq.Reference.PushRender(interleaved)
	require.Equal(t, uint64(960), ring.Stats().Buffered)
	before := c.snapshot().attempts
	env.pushCaptureSamples(constantSamples(ports.EchoFrameSize, 0.1))
	env.waitFor("process after reference", func() bool { return c.snapshot().attempts > before })
	snap = c.snapshot()
	last := len(snap.refFrames) - 1
	require.Len(t, snap.refFrames[last], ports.EchoFrameSize)
	for i, v := range snap.refFrames[last] {
		require.InDelta(t, 0.375, v, 1e-6, "ref sample %d", i)
	}
}

func TestPlaybackReferenceNilWithoutAEC(t *testing.T) {
	env := newTestEnv(t)
	env.dialogue.addReply("Hi.")
	env.sttFactory.setTranscribeFn(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		return ports.Transcript{Text: "hello"}, nil
	})
	env.start()
	env.enableMic()
	env.feedSegment(8)
	env.waitListeningClean(1)
	_, reqs := env.output.snapshot()
	require.NotEmpty(t, reqs)
	for i, req := range reqs {
		require.Nil(t, req.Reference, "request %d", i)
	}
}

func TestAECLifecycle(t *testing.T) {
	t.Run("disable closes and re-enable creates a fresh canceller", func(t *testing.T) {
		env := newTestEnv(t)
		factory := newFakeEchoFactory()
		env.echo = factory
		env.start()
		env.enableMic()
		env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
		first := factory.firstCanceller()
		require.NotNil(t, env.svc.referenceRing.Load())
		env.disableMic()
		require.Equal(t, 1, first.snapshot().closes)
		require.Nil(t, env.svc.referenceRing.Load())

		env.enableMic()
		env.waitFor("second canceller", func() bool { return factory.cancellerCount() == 2 })
		require.Equal(t, 1, first.snapshot().closes)
		env.disableMic()
		second := factory.firstCanceller()
		require.Equal(t, 1, second.snapshot().closes)
	})

	t.Run("conversation switch keeps canceller", func(t *testing.T) {
		env := newTestEnv(t)
		factory := newFakeEchoFactory()
		env.echo = factory
		env.start()
		env.enableMic()
		env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
		second := env.dialogue.createConversation("Second")
		resetsBefore := env.vadFactory.resetCount()
		mark := env.stateMark()
		require.NoError(t, env.svc.EnableMic(context.Background(), second))
		ev := env.waitStateAfter(mark, domain.VoiceListening, "")
		require.Equal(t, second, ev.ConversationID)
		require.Greater(t, env.vadFactory.resetCount(), resetsBefore)

		snap := factory.firstCanceller().snapshot()
		require.Equal(t, 1, factory.cancellerCount())
		require.Zero(t, snap.resets)
		require.Zero(t, snap.closes)
		require.Zero(t, snap.attempts)
	})

	t.Run("barge-in toggle keeps canceller", func(t *testing.T) {
		env := newTestEnv(t)
		env.input = newFakeAudioInput(48000, 1)
		factory := newFakeEchoFactory()
		env.echo = factory
		env.start()
		env.enableMic()
		env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
		env.feedSilenceVADFrames48k(1)
		resetsBefore := env.vadFactory.resetCount()
		env.prefs.setBargeIn(true)
		env.feedSilenceVADFrames48k(1)
		env.waitFor("vad reset after barge-in toggle", func() bool {
			return env.vadFactory.resetCount() > resetsBefore
		})
		snap := factory.firstCanceller().snapshot()
		require.Zero(t, snap.resets)
		require.Zero(t, snap.closes)
	})

	t.Run("stop closes canceller", func(t *testing.T) {
		env := newTestEnv(t)
		factory := newFakeEchoFactory()
		env.echo = factory
		env.start()
		env.enableMic()
		env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
		require.NotNil(t, env.svc.referenceRing.Load())
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, env.svc.Stop(ctx))
		require.Equal(t, 1, factory.firstCanceller().snapshot().closes)
		require.Nil(t, env.svc.referenceRing.Load())
	})

	t.Run("factory error bypasses to legacy path", func(t *testing.T) {
		env := newTestEnv(t)
		factory := newFakeEchoFactory()
		factory.setNewErr(errors.New("factory failed"))
		env.echo = factory
		env.dialogue.addReply("Answer.")
		env.sttFactory.setTranscribeFn(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
			return ports.Transcript{Text: "hello"}, nil
		})
		env.start()
		env.enableMic()
		env.waitFor("ring released", func() bool { return env.svc.referenceRing.Load() == nil })
		require.Equal(t, []ports.CaptureRequest{{SampleRate: 48000, Channels: 1}}, env.input.requestSnapshot())
		require.Zero(t, factory.cancellerCount())

		env.feedSegment(8)
		env.waitListeningClean(1)
		_, reqs := env.output.snapshot()
		require.NotEmpty(t, reqs)
		for i, req := range reqs {
			require.Nil(t, req.Reference, "request %d", i)
		}
	})

	t.Run("process error resets once then bypasses", func(t *testing.T) {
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
		env.waitFor("bypassed after process failure", func() bool {
			snap := c.snapshot()
			return snap.attempts == 2 && snap.resets == 1 && snap.closes == 1 && env.svc.referenceRing.Load() == nil
		})

		env.feedSilenceVADFrames48k(1)
		snap := c.snapshot()
		require.Equal(t, 2, snap.attempts)
		require.Equal(t, 1, snap.resets)
		require.Equal(t, 1, snap.closes)
		require.Zero(t, snap.successes)
	})

	t.Run("process error reset then recovers", func(t *testing.T) {
		env := newTestEnv(t)
		env.input = newFakeAudioInput(48000, 1)
		factory := newFakeEchoFactory()
		factory.setFail(func(call int, _ []float32, _ []float32) error {
			if call == 1 {
				return errors.New("transient failure")
			}
			return nil
		})
		factory.setTransform(func(mic, _ []float32) {
			for i := range mic {
				mic[i] = 0.2
			}
		})
		env.echo = factory
		env.start()
		env.enableMic()
		env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
		c := factory.firstCanceller()
		chunk := constantSamples(ports.EchoFrameSize, 0.5)
		for range 4 {
			env.pushCaptureSamples(chunk)
		}
		env.waitFor("vad frame", func() bool { return env.vadFactory.processedCount() >= 1 })
		snap := c.snapshot()
		require.GreaterOrEqual(t, snap.attempts, 5)
		require.Equal(t, 1, snap.resets)
		require.Zero(t, snap.closes)
		require.NotNil(t, env.svc.referenceRing.Load())
		frames := env.vadFactory.framesSnapshot()
		require.NotEmpty(t, frames)
		for i, v := range frames[0] {
			require.InDelta(t, 0.2, v, 1e-5, "vad sample %d", i)
		}
	})
}

type capturedLogRecord struct {
	level slog.Level
	msg   string
	attrs map[string]any
}

type captureLogHandler struct {
	mu      sync.Mutex
	records []capturedLogRecord
}

func (h *captureLogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *captureLogHandler) Handle(_ context.Context, r slog.Record) error {
	rec := capturedLogRecord{level: r.Level, msg: r.Message, attrs: map[string]any{}}
	r.Attrs(func(a slog.Attr) bool {
		rec.attrs[a.Key] = a.Value.Any()
		return true
	})
	h.mu.Lock()
	h.records = append(h.records, rec)
	h.mu.Unlock()
	return nil
}

func (h *captureLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureLogHandler) WithGroup(string) slog.Handler      { return h }

func (h *captureLogHandler) find(msg string, level slog.Level) (capturedLogRecord, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, rec := range h.records {
		if rec.msg == msg && rec.level == level {
			return rec, true
		}
	}
	return capturedLogRecord{}, false
}

func (h *captureLogHandler) recordsSnapshot() []capturedLogRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]capturedLogRecord(nil), h.records...)
}

func TestAECStatsLogging(t *testing.T) {
	handler := &captureLogHandler{}
	logger := slog.New(handler)
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	factory := newFakeEchoFactory()
	factory.setStats(ports.EchoStats{
		Lag:          48 * time.Millisecond,
		Shift:        38 * time.Millisecond,
		Correlation:  0.98,
		Calibrated:   true,
		Realignments: 2,
	})
	env.echo = factory
	env.start(WithLogger(logger))
	env.enableMic()
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })

	chunk := constantSamples(ports.EchoFrameSize, 0.1)
	for range 100 {
		env.pushCaptureSamples(chunk)
	}
	env.waitFor("alignment logged", func() bool {
		_, ok := handler.find("voice: aec alignment", slog.LevelInfo)
		return ok
	})
	rec, ok := handler.find("voice: aec alignment", slog.LevelInfo)
	require.True(t, ok)
	require.Equal(t, 48*time.Millisecond, rec.attrs["lag"])
	require.Equal(t, 38*time.Millisecond, rec.attrs["shift"])
	require.InDelta(t, 0.98, rec.attrs["correlation"], 1e-9)
	require.Equal(t, true, rec.attrs["calibrated"])
	require.Equal(t, int64(2), rec.attrs["realignments"])
	require.Contains(t, rec.attrs, "ring_dropped")
	require.Contains(t, rec.attrs, "ring_underrun")

	env.disableMic()
	_, ok = handler.find("voice: aec stopped", slog.LevelInfo)
	require.True(t, ok)
}

func TestAECReferenceFormatChangeAcrossPlaybackStreams(t *testing.T) {
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	factory := newFakeEchoFactory()
	env.echo = factory
	env.sttFactory.setTranscribeFn(newTranscriptScript("one", "two").fn)
	env.dialogue.addReply("First.")
	env.dialogue.addReply("Second.")
	env.start()
	env.enableMic()
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
	c := factory.firstCanceller()

	env.feedSegment48k(8)
	env.waitListeningClean(1)
	_, reqs := env.output.snapshot()
	require.Len(t, reqs, 1)
	require.NotNil(t, reqs[0].Reference)
	ring := env.svc.referenceRing.Load()
	require.Same(t, ring, reqs[0].Reference)
	format := env.svc.referenceFormat.Load()
	require.NotNil(t, format)
	require.Equal(t, ports.PlaybackInfo{SampleRate: 48000, Channels: 2}, format.info)

	env.output.setPlaybackInfo(44100, 1)
	env.feedSegment48k(8)
	env.waitListeningClean(2)
	_, reqs = env.output.snapshot()
	require.Len(t, reqs, 2)
	require.NotNil(t, reqs[1].Reference)
	require.Same(t, ring, reqs[1].Reference, "ring persists across playback streams")
	format = env.svc.referenceFormat.Load()
	require.NotNil(t, format)
	require.Equal(t, ports.PlaybackInfo{SampleRate: 44100, Channels: 1}, format.info)

	env.waitAECIdle(c)
	// Push 44100 Hz mono reference; the reader maps it to 48 kHz mono. The
	// reader's resampler still holds the tail of earlier underrun silence, so
	// check the second 10 ms frame after the pipeline flushes.
	refPush := constantSamples(1000, 0.6)
	reqs[1].Reference.PushRender(refPush)
	before := c.snapshot().attempts
	chunk := constantSamples(ports.EchoFrameSize, 0.1)
	env.pushCaptureSamples(chunk)
	env.pushCaptureSamples(chunk)
	env.waitFor("process after format change", func() bool { return c.snapshot().attempts >= before+2 })
	snap := c.snapshot()
	last := len(snap.refFrames) - 1
	for i, v := range snap.refFrames[last] {
		require.InDelta(t, 0.6, v, 1e-5, "ref sample %d", i)
	}
}

func TestPublishReferenceFormatDoesNotRetainReleasedRing(t *testing.T) {
	s := &Service{}
	ring := audio.NewReferenceRing(16)
	s.referenceRing.Store(ring)
	s.publishReferenceFormat(ring, ports.PlaybackInfo{SampleRate: 48000, Channels: 2})
	require.NotNil(t, s.referenceFormat.Load())

	s.releaseReferenceRing(ring)
	require.Nil(t, s.referenceRing.Load())
	require.Nil(t, s.referenceFormat.Load())

	// Publishing against an already released ring leaves nothing behind.
	s.publishReferenceFormat(ring, ports.PlaybackInfo{SampleRate: 48000, Channels: 2})
	require.Nil(t, s.referenceFormat.Load())

	// Concurrent publish/release never retains a stale format for the ring.
	for range 50 {
		r := audio.NewReferenceRing(16)
		s.referenceRing.Store(r)
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range 50 {
					s.publishReferenceFormat(r, ports.PlaybackInfo{SampleRate: 48000, Channels: 2})
				}
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.releaseReferenceRing(r)
		}()
		wg.Wait()
		require.Nil(t, s.referenceFormat.Load())
	}
}

func TestAECProcessErrorResetsOncePerFailure(t *testing.T) {
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	factory := newFakeEchoFactory()
	factory.setFail(func(call int, _ []float32, _ []float32) error {
		if call == 1 || call == 3 {
			return errors.New("transient failure")
		}
		return nil
	})
	env.echo = factory
	env.start()
	env.enableMic()
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
	c := factory.firstCanceller()
	chunk := constantSamples(ports.EchoFrameSize, 0.5)
	for range 5 {
		env.pushCaptureSamples(chunk)
	}
	env.waitFor("all frames processed", func() bool { return c.snapshot().successes >= 5 })
	snap := c.snapshot()
	// Five frames, two transient failures: calls 1 fail -> Reset -> 2 OK
	// (clears reset), 3 fail -> Reset -> 4 OK, then three more OK frames.
	require.Equal(t, 7, snap.attempts)
	require.Equal(t, 2, snap.resets)
	require.Equal(t, 5, snap.successes)
	require.Zero(t, snap.closes)
	require.NotNil(t, env.svc.referenceRing.Load())
}

func TestAECBypassFlushesPartialFrame(t *testing.T) {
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

	// First device frame is 512 samples: the AEC fails on the first 480-sample
	// frame and bypasses with 32 samples still buffered. Without flushing the
	// partial frame, the second frame (2566 samples) yields 1015 samples at
	// 16 kHz (< 2 VAD frames); with the flush it yields 1025 (>= 2 frames).
	env.vadFactory.pushProb(0)
	env.vadFactory.pushProb(0)
	env.pushCaptureSamples(constantSamples(512, 0.1))
	env.pushCaptureSamples(constantSamples(2566, 0.1))
	env.waitFor("two vad frames", func() bool { return env.vadFactory.processedCount() >= 2 })
	snap := c.snapshot()
	require.Equal(t, 2, snap.attempts)
	require.Equal(t, 1, snap.resets)
	require.Equal(t, 1, snap.closes)
}
