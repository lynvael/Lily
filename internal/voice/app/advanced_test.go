package app

import (
	"context"
	"errors"
	"io"
	"math"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestSwitchConversationWhileReplyActive(t *testing.T) {
	env := newTestEnv(t)
	second := env.dialogue.createConversation("Second")
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "next").fn)
	release := make(chan struct{})
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.dialogue.addBlockingReply(release, "First.")
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
	env.dialogue.addReply("Second.")
	resets := env.vadFactory.resetCount()

	markSwitch := env.stateMark()
	require.NoError(t, env.svc.EnableMic(context.Background(), second))
	switched := env.waitStateAfter(markSwitch, domain.VoiceSpeaking, "")
	require.Equal(t, second, switched.ConversationID)
	require.True(t, switched.MicEnabled)
	require.Equal(t, 1, env.input.openCount())
	require.Greater(t, env.vadFactory.resetCount(), resets)

	close(release)
	env.waitFor("first reply finishes in origin", func() bool {
		messages := env.messages(env.convID)
		if len(messages) != 2 {
			return false
		}
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening && ev.ConversationID == second
	})
	originMessages := env.messages(env.convID)
	require.Equal(t, statusCompleted, originMessages[1].Status)

	mark2 := env.stateMark()
	env.feedSegment(8)
	env.waitFor("second turn uses switched conversation", func() bool {
		messages := env.messages(second)
		if len(messages) != 2 {
			return false
		}
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening && ev.Error == "" && ev.ConversationID == second
	})
	require.Equal(t, []string{"user:next", "assistant:Second."}, messageRolesTexts(env.messages(second)))
	require.NotNil(t, env.statesAfter(mark2))
	transcripts := env.sink.transcriptsSnapshot()
	require.Equal(t, []VoiceTranscriptEvent{
		{ConversationID: string(env.convID), Text: "hello"},
		{ConversationID: second, Text: "next"},
	}, transcripts)
}

func TestConversationCreatedSwitchesTarget(t *testing.T) {
	env := newTestEnv(t)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "follow up").fn)
	env.dialogue.addToolCallThenReply(`{"title":"Fresh topic"}`, "Tool done.")
	env.dialogue.addReply("Next.")
	env.start()
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	var newConvID string
	env.waitFor("reply done and target switched", func() bool {
		created := env.sink.createdConvsSnapshot()
		if len(created) != 1 {
			return false
		}
		newConvID = created[0].ConversationID
		if newConvID == "" || newConvID == string(env.convID) {
			return false
		}
		messages := env.messages(newConvID)
		if len(messages) != 2 || messages[1].Status != statusCompleted {
			return false
		}
		ev, ok := env.sink.lastState()
		if !ok || ev.State != domain.VoiceListening || ev.Error != "" {
			return false
		}
		return ev.ConversationID == newConvID
	})
	require.Equal(t, []string{"user:hello", "assistant:Tool done."}, messageRolesTexts(env.messages(newConvID)))
	require.Empty(t, env.messages(env.convID))
	_, err := env.dialogue.Messages(context.Background(), string(env.convID), 0)
	require.ErrorIs(t, err, ports.ErrDialogueNotFound)

	messages := env.messages(newConvID)
	created := env.sink.createdConvsSnapshot()
	require.Len(t, created, 1)
	require.Equal(t, VoiceConversationCreatedEvent{
		ConversationID:       newConvID,
		Title:                "Fresh topic",
		MessageID:            messages[1].ID,
		UserMessageIDs:       []string{messages[0].ID},
		OriginConversationID: string(env.convID),
		OriginDeleted:        true,
	}, created[0])

	dones := env.sink.replyDonesSnapshot()
	require.Len(t, dones, 1)
	require.Equal(t, newConvID, dones[0].ConversationID)
	require.Equal(t, messages[1].ID, dones[0].MessageID)
	deltas := env.sink.replyDeltasSnapshot()
	require.Len(t, deltas, 1)
	require.Equal(t, newConvID, deltas[0].ConversationID)

	foundSwitch := false
	for _, ev := range env.statesAfter(mark) {
		if ev.ConversationID == newConvID {
			foundSwitch = true
			break
		}
	}
	require.True(t, foundSwitch, "voice.state must be emitted with the new conversationId")

	title, ok := env.dialogue.conversationTitle(newConvID)
	require.True(t, ok)
	require.Equal(t, "Fresh topic", title)

	mark2 := env.stateMark()
	env.feedSegment(8)
	env.waitFor("next turn goes to new conversation", func() bool {
		messages := env.messages(newConvID)
		if len(messages) != 4 {
			return false
		}
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening && ev.Error == "" && ev.ConversationID == newConvID
	})
	require.NotNil(t, env.statesAfter(mark2))
	require.Equal(t, []string{
		"user:hello",
		"assistant:Tool done.",
		"user:follow up",
		"assistant:Next.",
	}, messageRolesTexts(env.messages(newConvID)))
	transcripts := env.sink.transcriptsSnapshot()
	require.Len(t, transcripts, 2)
	require.Equal(t, VoiceTranscriptEvent{ConversationID: string(env.convID), Text: "hello"}, transcripts[0])
	require.Equal(t, VoiceTranscriptEvent{ConversationID: newConvID, Text: "follow up"}, transcripts[1])
}

type countingDialogueStream struct {
	events chan ports.DialogueEvent
	closed chan struct{}
	once   sync.Once
	mu     sync.Mutex
	sent   int
}

func newCountingDialogueStream(phrases int) *countingDialogueStream {
	stream := &countingDialogueStream{
		events: make(chan ports.DialogueEvent, 4),
		closed: make(chan struct{}),
	}
	go func() {
		defer close(stream.events)
		send := func(ev ports.DialogueEvent) bool {
			select {
			case stream.events <- ev:
				stream.mu.Lock()
				stream.sent++
				stream.mu.Unlock()
				return true
			case <-stream.closed:
				return false
			}
		}
		if !send(ports.DialogueEvent{Kind: ports.DialogueStarted, MessageID: "msg_1"}) {
			return
		}
		var full strings.Builder
		for i := 1; i <= phrases; i++ {
			delta := "P" + itoa(i) + ". "
			full.WriteString(delta)
			if !send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: "msg_1", Delta: delta}) {
				return
			}
		}
		send(ports.DialogueEvent{Kind: ports.DialogueDone, MessageID: "msg_1", Text: full.String()})
	}()
	return stream
}

func (s *countingDialogueStream) Recv() (ports.DialogueEvent, error) {
	ev, ok := <-s.events
	if !ok {
		return ports.DialogueEvent{}, io.EOF
	}
	return ev, nil
}

func (s *countingDialogueStream) Close() error {
	s.once.Do(func() { close(s.closed) })
	return nil
}

func (s *countingDialogueStream) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sent
}

func TestPhraseQueueBackpressure(t *testing.T) {
	env := newTestEnv(t)
	const phrases = 20
	gate := make(chan struct{})
	env.ttsFactory.setSynthFn(func(ctx context.Context, _ ports.SynthesizeRequest) (ports.AudioClip, error) {
		select {
		case <-gate:
		case <-ctx.Done():
			return ports.AudioClip{}, ctx.Err()
		}
		return ports.AudioClip{Samples: []float32{0.25, -0.25}, SampleRate: 24000, Channels: 1}, nil
	})
	counted := newCountingDialogueStream(phrases)
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(context.Context, string, []string, string) (ports.DialogueStream, error) {
			return counted, nil
		},
	}
	env.start(WithPhraseQueueCapacity(1), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first synthesis started", func() bool {
		return len(env.ttsFactory.requestsSnapshot()) == 1
	})
	time.Sleep(50 * time.Millisecond)
	require.Len(t, env.ttsFactory.requestsSnapshot(), 1, "synthesis is sequential and blocked")
	require.Less(t, counted.calls(), phrases+1, "reply stream reading must pause under backpressure")
	require.Equal(t, 0, env.output.openCount(), "playback opens only after the first successful synthesis")

	close(gate)
	env.waitLastStateAfter(mark, domain.VoiceListening, "")
	tts := env.ttsFactory.requestsSnapshot()
	require.Len(t, tts, phrases)
	for i, req := range tts {
		require.Equal(t, "P"+itoa(i+1)+".", req.Text)
	}
	require.Equal(t, 1, env.output.openCount())
	stream := env.output.lastStream()
	require.NotNil(t, stream)
	samples, _, drains, _ := stream.snapshot()
	require.Len(t, samples, phrases)
	require.Equal(t, 1, drains)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func TestCaptureBufferDropsFramesAndCountsLoss(t *testing.T) {
	env := newTestEnv(t)
	release := make(chan struct{})
	env.vadFactory.setProcessHook(func(ctx context.Context) error {
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	env.start()
	env.enableMic()
	stream := env.input.currentStream()
	for range 32 {
		require.True(t, stream.pushFrame(ports.AudioFrame{
			Samples:    defaultSamples(),
			SampleRate: stream.info.SampleRate,
			Channels:   stream.info.Channels,
		}))
	}
	env.waitFor("capture frames dropped", func() bool { return env.captureDropped() >= 20 })
	env.waitFor("capture frames consumed", func() bool { return stream.pendingFrames() == 0 })
	time.Sleep(50 * time.Millisecond)
	dropped := env.captureDropped()
	require.GreaterOrEqual(t, dropped, int64(20))
	require.LessOrEqual(t, dropped, int64(24))

	close(release)
	env.waitFor("accepted frames processed", func() bool {
		return int64(env.vadFactory.processedCount()) == 32-dropped
	})
	frames := env.vadFactory.framesSnapshot()
	require.Len(t, frames, int(32-dropped))
	for _, frame := range frames {
		require.Len(t, frame, audio.FrameSize)
	}
	env.disableMic()
	require.Equal(t, 1, env.vadFactory.closeCount())
	require.Equal(t, domain.VoiceIdle, env.svc.GetVoiceStatus().State)
}

func TestCaptureResampleAndDownmix(t *testing.T) {
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 2)
	env.start()
	env.enableMic()
	stream := env.input.currentStream()
	const frames = 1536 // 3 samples per output sample at 48k -> 512 samples at 16k
	interleaved := make([]float32, frames*2)
	for i := range frames {
		interleaved[2*i] = 1
		interleaved[2*i+1] = 0
	}
	env.vadFactory.pushProb(0.0)
	before := env.vadFactory.processedCount()
	require.True(t, stream.pushFrame(ports.AudioFrame{
		Samples:    interleaved,
		SampleRate: 48000,
		Channels:   2,
	}))
	env.waitFor("resampled frame processed", func() bool {
		return env.vadFactory.processedCount() >= before+1
	})
	recorded := env.vadFactory.framesSnapshot()
	require.Len(t, recorded, 1)
	require.Len(t, recorded[0], audio.FrameSize)
	require.Equal(t, float32(0.5), recorded[0][0])
	require.Equal(t, float32(0.5), recorded[0][len(recorded[0])-1])
}

func TestInitialVolumeAndLiveSetVolume(t *testing.T) {
	t.Run("preferences volume and live update", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setVolume(0.25)
		release := make(chan struct{})
		env.dialogue.addBlockingReply(release, "Hello.")
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
		require.Equal(t, 0.25, env.svc.GetVoiceStatus().Volume)
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitStateAfter(mark, domain.VoiceSpeaking, "")
		env.waitFor("playback stream opened", func() bool { return env.output.openCount() == 1 })
		stream := env.output.lastStream()
		env.waitFor("initial volume applied", func() bool {
			_, volumes, _, _ := stream.snapshot()
			return containsFloat(volumes, 0.25)
		})

		env.prefs.setVolume(0.1) // stale debounced settings read must not win
		env.svc.SetVolume(0.4)
		require.Equal(t, 0.4, env.svc.GetVoiceStatus().Volume)
		env.waitFor("live volume applied", func() bool {
			_, volumes, _, _ := stream.snapshot()
			return containsFloat(volumes, 0.4)
		})

		close(release)
		env.waitLastStateAfter(mark, domain.VoiceListening, "")
		require.Equal(t, 0.4, env.svc.GetVoiceStatus().Volume)
	})

	t.Run("set volume clamps and ignores non-finite", func(t *testing.T) {
		env := newTestEnv(t).start()
		env.svc.SetVolume(1.5)
		require.Equal(t, 1.0, env.svc.GetVoiceStatus().Volume)
		env.svc.SetVolume(-0.5)
		require.Equal(t, 0.0, env.svc.GetVoiceStatus().Volume)
		env.svc.SetVolume(math.NaN())
		require.Equal(t, 0.0, env.svc.GetVoiceStatus().Volume)
		env.svc.SetVolume(math.Inf(1))
		require.Equal(t, 0.0, env.svc.GetVoiceStatus().Volume)
	})

	t.Run("initial volume option overrides preference", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setVolume(0.2)
		env.dialogue.addReply("Hello.")
		env.start(WithInitialVolume(0.7))
		require.Equal(t, 0.7, env.svc.GetVoiceStatus().Volume)
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitLastStateAfter(mark, domain.VoiceListening, "")
		stream := env.output.lastStream()
		require.NotNil(t, stream)
		_, volumes, _, _ := stream.snapshot()
		require.Contains(t, volumes, 0.7)
		require.NotContains(t, volumes, 0.2)
	})

	t.Run("preference error defaults to one", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setPlaybackErr(errors.New("settings unavailable"))
		env.start()
		require.Equal(t, 1.0, env.svc.GetVoiceStatus().Volume)
	})
}

func containsFloat(values []float64, want float64) bool {
	for _, v := range values {
		if math.Abs(v-want) < 1e-9 {
			return true
		}
	}
	return false
}

func TestTTSVoiceMapping(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setTTSVoice("nova")
	env.sttFactory.setTranscribeFn(newTranscriptScript("one", "two", "three").fn)
	env.dialogue.addReply("Reply one.")
	env.dialogue.addReply("Reply two.")
	env.dialogue.addReply("Reply three.")
	env.start()
	env.enableMic()

	turn := func(expectedMessages, expectedTTS int) {
		t.Helper()
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitFor("turn done", func() bool {
			ev, ok := env.sink.lastState()
			if !ok || ev.State != domain.VoiceListening || ev.Error != "" {
				return false
			}
			return len(env.messages(env.convID)) >= expectedMessages &&
				len(env.ttsFactory.requestsSnapshot()) >= expectedTTS
		})
		_ = mark
	}
	turn(2, 1)
	reqs := env.ttsFactory.requestsSnapshot()
	require.Equal(t, "nova", reqs[0].Voice)

	env.prefs.setTTSVoice("echo")
	turn(4, 2)
	reqs = env.ttsFactory.requestsSnapshot()
	require.Equal(t, "nova", reqs[0].Voice)
	require.Equal(t, "echo", reqs[1].Voice)

	env.prefs.setTTSVoice("")
	turn(6, 3)
	reqs = env.ttsFactory.requestsSnapshot()
	require.Equal(t, "", reqs[2].Voice)
}

func TestStopTearsDownActiveTurn(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Hello.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("playback stream opened", func() bool { return env.output.openCount() == 1 })
	stream := env.input.currentStream()

	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.NoError(t, env.svc.Stop(stopCtx))
	require.True(t, stream.closed.Load())
	require.Equal(t, 1, env.vadFactory.closeCount())
	require.Equal(t, 1, env.ttsFactory.closeCount())
	playback := env.output.lastStream()
	require.NotNil(t, playback)
	_, _, _, closes := playback.snapshot()
	require.GreaterOrEqual(t, closes, 1)

	last, ok := env.sink.lastState()
	require.True(t, ok)
	require.Equal(t, domain.VoiceIdle, last.State)
	require.False(t, last.MicEnabled)

	require.ErrorIs(t, env.svc.EnableMic(context.Background(), string(env.convID)), ErrStopped)
	require.NoError(t, env.svc.DisableMic(context.Background()))
	require.NoError(t, env.svc.Stop(context.Background()))
}

func TestRepeatedCyclesNoGoroutineLeak(t *testing.T) {
	baseline := runtime.NumGoroutine()
	env := newTestEnv(t)
	env.sttFactory.setTranscribeFn(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		return ports.Transcript{Text: "hello"}, nil
	})
	for range 3 {
		env.dialogue.addReply("Reply.")
	}
	env.start()
	for i := range 3 {
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitLastStateAfter(mark, domain.VoiceListening, "")
		env.waitFor("reply stored", func() bool {
			return len(env.messages(env.convID)) == 2*(i+1)
		})
		env.disableMic()
		env.waitState(domain.VoiceIdle)
	}
	require.Equal(t, 3, env.vadFactory.detectorCount())
	require.Equal(t, 3, env.vadFactory.closeCount())
	require.Equal(t, 3, env.input.openCount())
	require.Len(t, env.sink.transcriptsSnapshot(), 3)

	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.NoError(t, env.svc.Stop(stopCtx))
	require.Eventually(t, func() bool {
		return runtime.NumGoroutine() <= baseline+2
	}, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, 3, len(env.sink.transcriptsSnapshot()))
}

func TestVolumeWhileUnavailableAndStopIdempotent(t *testing.T) {
	env := newTestEnv(t)
	env.output = nil
	env.start()
	require.False(t, env.svc.GetVoiceStatus().Available)
	env.svc.SetVolume(0.3)
	require.Equal(t, 0.3, env.svc.GetVoiceStatus().Volume)
	require.NoError(t, env.svc.Stop(context.Background()))
	require.NoError(t, env.svc.Stop(context.Background()))
}
