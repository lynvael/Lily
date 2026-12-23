package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

type transcriptScript struct {
	mu    sync.Mutex
	items []any // string or error
}

func newTranscriptScript(items ...any) *transcriptScript {
	return &transcriptScript{items: items}
}

func (s *transcriptScript) fn(_ context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items) == 0 {
		return ports.Transcript{}, errors.New("test: no transcript script left")
	}
	item := s.items[0]
	s.items = s.items[1:]
	switch v := item.(type) {
	case string:
		return ports.Transcript{Text: v}, nil
	case error:
		return ports.Transcript{}, v
	default:
		return ports.Transcript{}, errors.New("test: invalid transcript script item")
	}
}

func (e *testEnv) waitTurnDone(mark, wantMessages, wantRequests int) {
	e.t.Helper()
	e.waitFor("turn done", func() bool {
		ev, ok := e.sink.lastState()
		if !ok || ev.State != domain.VoiceListening || ev.Error != "" {
			return false
		}
		return len(e.chat.requestSnapshot()) >= wantRequests && len(e.messages(e.convID)) >= wantMessages
	})
}

func TestBargeInContinueQueuesPendingTurnWithDirective(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "queued phrase").fn)
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{
			Decision: ports.ArbiterContinue,
			Emotion:  "curious",
			Style:    "whisper",
		}, nil
	})
	release := make(chan struct{})
	env.chat.addBlockingReply(release, "Long answer.")
	env.chat.addReply("Queued answer.")
	env.start(WithArbiter(env.arbiter))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.chat.requestSnapshot()) == 1 })

	env.feedSegment(8)
	interruptions := env.waitInterruptions(1)
	ev := interruptions[0]
	require.Equal(t, domain.InterruptionContinue, ev.Decision)
	require.Equal(t, "queued phrase", ev.Transcript)
	require.Equal(t, "curious", ev.Emotion)
	require.Equal(t, "whisper", ev.Style)
	require.Empty(t, ev.Retort)
	require.NotEmpty(t, ev.SessionID)
	require.Equal(t, string(env.convID), ev.ConversationID)

	inputs := env.arbiter.inputSnapshot()
	require.Len(t, inputs, 1)
	require.Equal(t, "queued phrase", inputs[0].UserPhrase)
	require.Contains(t, inputs[0].CurrentReply, "Long answer.")
	require.Contains(t, inputs[0].Context, "hello")

	states := env.stateNamesAfter(mark)
	require.True(t, containsState(states, domain.VoiceCapturing), states)
	require.True(t, containsState(states, domain.VoiceTranscribing), states)
	require.True(t, containsState(states, domain.VoiceArbitrating), states)
	require.True(t, containsState(states, domain.VoiceSpeaking), states)
	require.Equal(t, 1, len(env.chat.requestSnapshot()), "pending phrase must wait for playback to finish")

	close(release)
	env.waitTurnDone(mark, 4, 2)

	require.Equal(t, []string{
		"user:hello",
		"assistant:Long answer.",
		"user:queued phrase",
		"assistant:Queued answer.",
	}, messageRolesTexts(env.messages(env.convID)))
	reqs := env.chat.requestSnapshot()
	require.Len(t, reqs, 2)
	require.NotContains(t, reqs[0].SystemPrompt, "Emotion:")
	require.Contains(t, reqs[1].SystemPrompt, "You are Lily.")
	require.Contains(t, reqs[1].SystemPrompt, "Emotion: curious.")
	require.Contains(t, reqs[1].SystemPrompt, "Style: whisper.")

	transcripts := env.sink.transcriptsSnapshot()
	require.Equal(t, []VoiceTranscriptEvent{
		{ConversationID: string(env.convID), Text: "hello"},
		{ConversationID: string(env.convID), Text: "queued phrase"},
	}, transcripts)
	tts := env.ttsFactory.requestsSnapshot()
	texts := make([]string, 0, len(tts))
	for _, req := range tts {
		texts = append(texts, req.Text)
	}
	require.Equal(t, []string{"Long answer.", "Queued answer."}, texts)
	require.Equal(t, 2, env.output.openCount())
	require.LessOrEqual(t, env.output.maxOpen(), 1, "playback streams must not overlap")
	for i, stream := range playbackStreams(env) {
		_, _, drains, _ := stream.snapshot()
		require.Equal(t, 1, drains, "playback stream %d", i)
	}
}

func playbackStreams(env *testEnv) []*fakePlaybackStream {
	streams, _ := env.output.snapshot()
	return streams
}

func TestBargeInRetortRecordsSpeaksAndQueues(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{
			Decision: ports.ArbiterRetort,
			Emotion:  "annoyed",
			Style:    "dry",
			Retort:   "Hold on, I'm talking!",
		}, nil
	})
	release := make(chan struct{})
	defer close(release)
	env.chat.addBlockingReply(release, "Long answer.")
	env.chat.addReply("Okay.")
	env.start(WithArbiter(env.arbiter))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.chat.requestSnapshot()) == 1 })

	env.feedSegment(8)
	interruptions := env.waitInterruptions(1)
	ev := interruptions[0]
	require.Equal(t, domain.InterruptionRetort, ev.Decision)
	require.Equal(t, "Hold on, I'm talking!", ev.Retort)
	require.Equal(t, "annoyed", ev.Emotion)
	require.Equal(t, "dry", ev.Style)
	require.Equal(t, "wait", ev.Transcript)

	env.waitTurnDone(mark, 5, 2)

	messages := env.messages(env.convID)
	require.Equal(t, []string{
		"user:hello",
		"assistant:Long answer.",
		"assistant:Hold on, I'm talking!",
		"user:wait",
		"assistant:Okay.",
	}, messageRolesTexts(messages))
	require.Equal(t, convdomain.MessageCancelled, messages[1].Status())
	require.Equal(t, convdomain.MessageCompleted, messages[2].Status())

	reqs := env.chat.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Contains(t, reqs[1].SystemPrompt, "Emotion: annoyed.")
	require.Contains(t, reqs[1].SystemPrompt, "Style: dry.")
	require.NotContains(t, reqs[0].SystemPrompt, "Emotion:")

	tts := env.ttsFactory.requestsSnapshot()
	texts := make([]string, 0, len(tts))
	for _, req := range tts {
		texts = append(texts, req.Text)
	}
	require.Equal(t, []string{"Long answer.", "Hold on, I'm talking!", "Okay."}, texts)
	require.Equal(t, 3, env.output.openCount())
	require.LessOrEqual(t, env.output.maxOpen(), 1, "playback streams must not overlap")
	streams := playbackStreams(env)
	_, _, retortDrains, _ := streams[1].snapshot()
	require.Equal(t, 1, retortDrains)
	_, _, lastDrains, _ := streams[2].snapshot()
	require.Equal(t, 1, lastDrains)

	transcripts := env.sink.transcriptsSnapshot()
	require.Equal(t, []VoiceTranscriptEvent{
		{ConversationID: string(env.convID), Text: "hello"},
		{ConversationID: string(env.convID), Text: "wait"},
	}, transcripts)
}

func TestBargeInWithoutArbiterImmediateYield(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
	release := make(chan struct{})
	defer close(release)
	env.chat.addBlockingReply(release, "First reply.")
	env.chat.addReply("New reply.")
	env.start()
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.chat.requestSnapshot()) == 1 })

	env.feedSegment(8)
	interruptions := env.waitInterruptions(1)
	ev := interruptions[0]
	require.Equal(t, domain.InterruptionYield, ev.Decision)
	require.Equal(t, "interrupt", ev.Transcript)
	require.Empty(t, ev.Emotion)
	require.Empty(t, ev.Style)
	require.Empty(t, ev.Retort)

	env.waitTurnDone(mark, 4, 2)
	states := env.stateNamesAfter(mark)
	require.False(t, containsState(states, domain.VoiceArbitrating), states)
	require.True(t, containsState(states, domain.VoiceCapturing), states)
	require.True(t, containsState(states, domain.VoiceThinking), states)

	messages := env.messages(env.convID)
	require.Equal(t, []string{
		"user:hello",
		"assistant:First reply.",
		"user:interrupt",
		"assistant:New reply.",
	}, messageRolesTexts(messages))
	require.Equal(t, convdomain.MessageCancelled, messages[1].Status())

	reqs := env.chat.requestSnapshot()
	require.Len(t, reqs, 2)
	require.NotContains(t, reqs[1].SystemPrompt, "Emotion:")
	require.Equal(t, 2, len(env.sink.transcriptsSnapshot()))
}

func TestArbiterFallbacksYield(t *testing.T) {
	tests := []struct {
		name    string
		timeout time.Duration
		decide  func(ctx context.Context, in ports.ArbiterInput) (ports.ArbiterResult, error)
	}{
		{
			name: "arbiter error",
			decide: func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
				return ports.ArbiterResult{}, errors.New("arbiter down")
			},
		},
		{
			name:    "arbiter timeout",
			timeout: 20 * time.Millisecond,
			decide: func(ctx context.Context, _ ports.ArbiterInput) (ports.ArbiterResult, error) {
				<-ctx.Done()
				return ports.ArbiterResult{}, ctx.Err()
			},
		},
		{
			name: "invalid decision",
			decide: func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
				return ports.ArbiterResult{Decision: "dance", Emotion: "x"}, nil
			},
		},
		{
			name: "retort without text",
			decide: func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
				return ports.ArbiterResult{Decision: ports.ArbiterRetort, Emotion: "x", Style: "y", Retort: "  "}, nil
			},
		},
		{
			name: "empty decision",
			decide: func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
				return ports.ArbiterResult{}, errors.New("bad json")
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.prefs.setBargeIn(true)
			env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "next").fn)
			env.arbiter.setDecideFn(tc.decide)
			release := make(chan struct{})
			defer close(release)
			env.chat.addBlockingReply(release, "First.")
			env.chat.addReply("Second.")
			opts := []Option{WithArbiter(env.arbiter)}
			if tc.timeout > 0 {
				opts = append(opts, WithArbiterTimeout(tc.timeout))
			}
			env.start(opts...)
			env.enableMic()

			mark := env.stateMark()
			env.feedSegment(8)
			env.waitStateAfter(mark, domain.VoiceSpeaking, "")
			env.waitFor("first chat stream", func() bool { return len(env.chat.requestSnapshot()) == 1 })

			env.feedSegment(8)
			interruptions := env.waitInterruptions(1)
			ev := interruptions[0]
			require.Equal(t, domain.InterruptionYield, ev.Decision)
			require.Equal(t, "next", ev.Transcript)
			require.Empty(t, ev.Emotion)
			require.Empty(t, ev.Style)
			require.Empty(t, ev.Retort)

			env.waitTurnDone(mark, 4, 2)
			states := env.stateNamesAfter(mark)
			require.True(t, containsState(states, domain.VoiceArbitrating), states)
			reqs := env.chat.requestSnapshot()
			require.Len(t, reqs, 2)
			require.NotContains(t, reqs[1].SystemPrompt, "Emotion:")
		})
	}
}

func TestBargeInSpeechDiscardedKeepsReply(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	release := make(chan struct{})
	env.chat.addBlockingReply(release, "First.")
	env.start(WithArbiter(env.arbiter))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.chat.requestSnapshot()) == 1 })

	// Short barge-in speech (7 frames) is discarded and returns to speaking.
	for range 7 {
		env.feedFrame(0.9, nil)
	}
	for range 4 {
		env.feedFrame(0.0, nil)
	}
	env.waitFor("back to speaking", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceSpeaking
	})
	require.Empty(t, env.sink.interruptionsSnapshot())
	require.Len(t, env.sttFactory.requestsSnapshot(), 1)
	require.Equal(t, 1, len(env.chat.requestSnapshot()))

	close(release)
	env.waitTurnDone(mark, 2, 1)
	messages := env.messages(env.convID)
	require.Equal(t, convdomain.MessageCompleted, messages[1].Status())
}
