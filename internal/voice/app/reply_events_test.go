package app

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func (e *testEnv) waitReplyState(wantDones, wantFailures, wantCancels int) {
	e.t.Helper()
	e.waitFor("reply terminal events", func() bool {
		return len(e.sink.replyDonesSnapshot()) >= wantDones &&
			len(e.sink.replyFailuresSnapshot()) >= wantFailures &&
			len(e.sink.replyCancelsSnapshot()) >= wantCancels
	})
}

func TestReplyEventsHappyPath(t *testing.T) {
	env := newTestEnv(t)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	env.dialogue.addReply("Hello. ", "World.")
	env.start()
	env.enableMic()
	env.feedSegment(8)
	env.waitListeningClean(1)
	env.waitReplyState(1, 0, 0)

	deltas := env.sink.replyDeltasSnapshot()
	require.Len(t, deltas, 2)
	require.Equal(t, string(env.convID), deltas[0].ConversationID)
	require.Equal(t, "Hello. ", deltas[0].Delta)
	require.Equal(t, "World.", deltas[1].Delta)
	require.NotEmpty(t, deltas[0].MessageID)
	require.Equal(t, deltas[0].MessageID, deltas[1].MessageID)

	dones := env.sink.replyDonesSnapshot()
	require.Len(t, dones, 1)
	require.Equal(t, string(env.convID), dones[0].ConversationID)
	require.Equal(t, deltas[0].MessageID, dones[0].MessageID)
	require.Equal(t, "Hello. World.", dones[0].Text)
	require.Empty(t, env.sink.replyFailuresSnapshot())
	require.Empty(t, env.sink.replyCancelsSnapshot())
}

func TestReplyEventsEmptyAndFailed(t *testing.T) {
	t.Run("empty reply", func(t *testing.T) {
		env := newTestEnv(t)
		env.dialogue.addReply()
		env.start()
		env.enableMic()
		env.feedSegment(8)
		env.waitReplyState(0, 1, 0)
		env.waitFor("listening after empty reply", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceListening && ev.Error == ""
		})
		failures := env.sink.replyFailuresSnapshot()
		require.Len(t, failures, 1)
		require.Equal(t, string(env.convID), failures[0].ConversationID)
		require.Equal(t, "empty reply", failures[0].Error)
		require.NotEmpty(t, failures[0].MessageID)
		require.Empty(t, env.sink.replyDonesSnapshot())
		require.Empty(t, env.sink.replyDeltasSnapshot())
	})

	t.Run("provider failure", func(t *testing.T) {
		env := newTestEnv(t)
		env.dialogue.addRecvError(errors.New("provider boom"))
		env.start()
		env.enableMic()
		env.feedSegment(8)
		env.waitReplyState(0, 1, 0)
		env.waitFor("listening after provider failure", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceListening && ev.Error == ""
		})
		failures := env.sink.replyFailuresSnapshot()
		require.Len(t, failures, 1)
		require.Equal(t, string(env.convID), failures[0].ConversationID)
		require.Contains(t, failures[0].Error, "provider boom")
		require.NotEmpty(t, failures[0].MessageID)
		require.Empty(t, env.sink.replyDonesSnapshot())
	})

	t.Run("stream recv error and unexpected cancel", func(t *testing.T) {
		tests := []struct {
			name       string
			err        error
			wantCancel bool
			wantErr    string
		}{
			{name: "stream error", err: errors.New("stream broke"), wantErr: "stream broke"},
			{name: "unexpected cancel", wantCancel: true},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				env := newTestEnv(t)
				msgID := "msg_test"
				stream := newControlledReplyStream()
				stream.send(ports.DialogueEvent{Kind: ports.DialogueStarted, MessageID: msgID})
				stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "Hi."})
				if tc.wantCancel {
					stream.send(ports.DialogueEvent{Kind: ports.DialogueCancelled, MessageID: msgID})
				} else {
					stream.fail(tc.err)
				}
				env.conversations = &hookDialogue{
					base: env.dialogue,
					sendFn: func(context.Context, string, []string, string) (ports.DialogueStream, error) {
						return stream, nil
					},
				}
				env.start()
				env.enableMic()
				env.feedSegment(8)
				if tc.wantCancel {
					env.waitReplyState(0, 0, 1)
					cancels := env.sink.replyCancelsSnapshot()
					require.Len(t, cancels, 1)
					require.Equal(t, msgID, cancels[0].MessageID)
					require.Empty(t, env.sink.replyFailuresSnapshot())
				} else {
					env.waitReplyState(0, 1, 0)
					failures := env.sink.replyFailuresSnapshot()
					require.Len(t, failures, 1)
					require.Equal(t, msgID, failures[0].MessageID)
					require.Equal(t, tc.wantErr, failures[0].Error)
					require.Empty(t, env.sink.replyCancelsSnapshot())
				}
				require.Empty(t, env.sink.replyDonesSnapshot())
				deltas := env.sink.replyDeltasSnapshot()
				require.Len(t, deltas, 1)
				require.Equal(t, msgID, deltas[0].MessageID)
			})
		}
	})
}

func TestReplyEventsPlaybackFailureBeforeTerminalEmitsCancelled(t *testing.T) {
	env := newTestEnv(t)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	controlled := env.addControlledReply()
	env.ttsFactory.setSynthFn(func(context.Context, ports.SynthesizeRequest) (ports.AudioClip, error) {
		return ports.AudioClip{}, errors.New("synthesis failed")
	})
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	controlled.sendDelta("Long answer.")

	env.waitStateError(domain.VoiceListening, "speech synthesis failed")
	env.waitReplyState(0, 0, 1)

	cancels := env.sink.replyCancelsSnapshot()
	require.Len(t, cancels, 1)
	require.NotEmpty(t, cancels[0].MessageID)
	require.Empty(t, env.sink.replyFailuresSnapshot())
	require.Empty(t, env.sink.replyDonesSnapshot())
	require.True(t, containsState(env.stateNamesAfter(mark), domain.VoiceSpeaking))
	env.waitFor("cancelled message reconciled", func() bool {
		messages := env.messages(env.convID)
		return len(messages) == 2 && messages[1].Status == statusCancelled
	})
}

func TestReplyEventsBargeInYieldCancelledThenNewTurn(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "First reply.")
	env.dialogue.addReply("Second reply.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
	env.waitFor("first delta emitted", func() bool { return len(env.sink.replyDeltasSnapshot()) >= 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	env.waitListeningClean(2)
	env.waitReplyState(1, 0, 1)

	deltas := env.sink.replyDeltasSnapshot()
	require.Len(t, deltas, 2)
	require.Equal(t, "First reply.", deltas[0].Delta)
	require.Equal(t, "Second reply.", deltas[1].Delta)
	require.NotEqual(t, deltas[0].MessageID, deltas[1].MessageID)

	cancels := env.sink.replyCancelsSnapshot()
	require.Len(t, cancels, 1)
	require.Equal(t, string(env.convID), cancels[0].ConversationID)
	require.Equal(t, deltas[0].MessageID, cancels[0].MessageID)

	dones := env.sink.replyDonesSnapshot()
	require.Len(t, dones, 1)
	require.Equal(t, deltas[1].MessageID, dones[0].MessageID)
	require.Equal(t, "Second reply.", dones[0].Text)
	require.Empty(t, env.sink.replyFailuresSnapshot())
}

func TestReplyEventsRetortAndQueuedTurn(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterConfig, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{Decision: ports.ArbiterRetort}, nil
	})
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("Okay.")
	env.start(WithArbiter(env.arbiter), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
	env.waitFor("first delta emitted", func() bool { return len(env.sink.replyDeltasSnapshot()) >= 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	env.waitListeningClean(2)
	env.waitReplyState(1, 0, 1)

	dones := env.sink.replyDonesSnapshot()
	require.Len(t, dones, 1)
	require.Equal(t, string(env.convID), dones[0].ConversationID)
	require.NotEmpty(t, dones[0].MessageID)
	require.Equal(t, "Okay.", dones[0].Text)

	cancels := env.sink.replyCancelsSnapshot()
	require.Len(t, cancels, 1)
	deltas := env.sink.replyDeltasSnapshot()
	require.Len(t, deltas, 2)
	require.Equal(t, "Long answer.", deltas[0].Delta)
	require.Equal(t, "Okay.", deltas[1].Delta)
	require.Equal(t, deltas[0].MessageID, cancels[0].MessageID)
	require.NotEqual(t, deltas[0].MessageID, dones[0].MessageID)
	require.Empty(t, env.sink.replyFailuresSnapshot())

	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Equal(t, []string{"wait"}, reqs[1].Texts)
	require.Equal(t, ports.RetortPrompt, reqs[1].Directive)
	messages := env.messages(env.convID)
	require.Equal(t, []string{
		"user:hello",
		"assistant:Long answer.",
		"user:wait",
		"assistant:Okay.",
	}, messageRolesTexts(messages))
	require.Equal(t, statusCancelled, messages[1].Status)
	require.Equal(t, statusCompleted, messages[3].Status)
}

func TestReplyEventsContinueQueuedTurn(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "queued").fn)
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterConfig, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{Decision: ports.ArbiterContinue}, nil
	})
	release := make(chan struct{})
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("Queued answer.")
	env.start(WithArbiter(env.arbiter), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
	env.waitFor("first delta emitted", func() bool { return len(env.sink.replyDeltasSnapshot()) >= 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	close(release)
	env.waitListeningClean(2)
	env.waitReplyState(2, 0, 0)

	dones := env.sink.replyDonesSnapshot()
	require.Len(t, dones, 2)
	require.Equal(t, "Long answer.", dones[0].Text)
	require.Equal(t, "Queued answer.", dones[1].Text)
	require.NotEqual(t, dones[0].MessageID, dones[1].MessageID)
	deltas := env.sink.replyDeltasSnapshot()
	require.Len(t, deltas, 2)
	require.Equal(t, "Long answer.", deltas[0].Delta)
	require.Equal(t, "Queued answer.", deltas[1].Delta)
	require.Empty(t, env.sink.replyCancelsSnapshot())
	require.Empty(t, env.sink.replyFailuresSnapshot())
}

func TestReplyEventsDeferredFailureDuringBargeIn(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "phrase").fn)
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterConfig, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{Decision: ports.ArbiterContinue}, nil
	})
	controlled := env.addControlledReply()
	env.dialogue.addReply("After.")
	env.start(WithArbiter(env.arbiter), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	controlled.sendDelta("Long answer.")
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first delta emitted", func() bool { return len(env.sink.replyDeltasSnapshot()) >= 1 })

	env.feedFrame(0.9, nil)
	env.waitStateAfter(mark, domain.VoiceCapturing, "")
	controlled.fail(errors.New("provider died"))
	env.waitTurnFailure(turnFailureReply)
	env.feedSegment(7)
	env.waitListeningClean(2)
	env.waitReplyState(1, 1, 0)

	failures := env.sink.replyFailuresSnapshot()
	require.Contains(t, failures[0].Error, "provider died")
	dones := env.sink.replyDonesSnapshot()
	require.Len(t, dones, 1)
	require.Equal(t, "After.", dones[0].Text)
	require.Empty(t, env.sink.replyCancelsSnapshot())
}

func TestRetortReplyPlaybackFailureEmitsSingleReplyTerminal(t *testing.T) {
	tests := []struct {
		name  string
		setup func(env *testEnv)
	}{
		{
			name: "synthesize retort reply fails",
			setup: func(env *testEnv) {
				var synthMu sync.Mutex
				synthCalls := 0
				env.ttsFactory.setSynthFn(func(_ context.Context, _ ports.SynthesizeRequest) (ports.AudioClip, error) {
					synthMu.Lock()
					synthCalls++
					call := synthCalls
					synthMu.Unlock()
					if call == 2 {
						return ports.AudioClip{}, errors.New("retort synthesis failed")
					}
					return ports.AudioClip{Samples: []float32{0.25, -0.25}, SampleRate: 24000, Channels: 1}, nil
				})
			},
		},
		{
			name: "open playback retort reply fails",
			setup: func(env *testEnv) {
				env.output.setOpenErrAt(2, errors.New("retort playback open failed"))
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.prefs.setBargeIn(true)
			env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
			env.arbiter.setDecideFn(func(context.Context, ports.ArbiterConfig, ports.ArbiterInput) (ports.ArbiterResult, error) {
				return ports.ArbiterResult{Decision: ports.ArbiterRetort}, nil
			})
			release := make(chan struct{})
			defer close(release)
			env.dialogue.addBlockingReply(release, "Long answer.")
			env.dialogue.addReply("After.")
			tc.setup(env)
			env.start(WithArbiter(env.arbiter), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
			env.enableMic()

			mark := env.stateMark()
			env.feedSegment(8)
			env.waitStateAfter(mark, domain.VoiceSpeaking, "")
			env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
			env.feedSegment(8)
			env.waitInterruptions(1)
			env.waitStateError(domain.VoiceListening, "speech synthesis failed")

			dones := env.sink.replyDonesSnapshot()
			require.Len(t, dones, 1)
			require.Equal(t, "After.", dones[0].Text)
			require.Empty(t, env.sink.replyFailuresSnapshot())
			cancels := env.sink.replyCancelsSnapshot()
			require.Len(t, cancels, 1)

			reqs := env.dialogue.requestSnapshot()
			require.Len(t, reqs, 2)
			require.Equal(t, []string{"wait"}, reqs[1].Texts)
			require.Equal(t, ports.RetortPrompt, reqs[1].Directive)

			messages := env.messages(env.convID)
			require.Equal(t, []string{
				"user:hello",
				"assistant:Long answer.",
				"user:wait",
				"assistant:After.",
			}, messageRolesTexts(messages))
			require.Equal(t, statusCancelled, messages[1].Status)
			require.Equal(t, statusCompleted, messages[3].Status)
			require.LessOrEqual(t, env.output.maxOpen(), 1)
		})
	}
}
