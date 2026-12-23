package app

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	convapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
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
	env.chat.addReply("Hello. ", "World.")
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
		env.chat.addReply()
		env.start()
		env.enableMic()
		env.feedSegment(8)
		env.waitReplyState(0, 1, 0)
		env.waitFor("listening after empty reply", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceListening && ev.Error == "empty reply"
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
		env.chat.addRecvError(errors.New("provider boom"))
		env.start()
		env.enableMic()
		env.feedSegment(8)
		env.waitReplyState(0, 1, 0)
		env.waitFor("listening after provider failure", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceListening && ev.Error == "reply failed"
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
				msgID, err := convdomain.NewMessageID()
				require.NoError(t, err)
				stream := newControlledReplyStream()
				stream.send(convapp.ReplyEvent{Kind: convapp.ReplyStarted, MessageID: msgID})
				stream.send(convapp.ReplyEvent{Kind: convapp.ReplyDelta, MessageID: msgID, Delta: "Hi."})
				if tc.wantCancel {
					stream.send(convapp.ReplyEvent{Kind: convapp.ReplyCancelled, MessageID: msgID})
				} else {
					stream.fail(tc.err)
				}
				env.conversations = &hookConversations{
					base: env.convSvc,
					sendFn: func(context.Context, convapp.SendMessageCommand) (convapp.ReplyStream, error) {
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
					require.Equal(t, string(msgID), cancels[0].MessageID)
					require.Empty(t, env.sink.replyFailuresSnapshot())
				} else {
					env.waitReplyState(0, 1, 0)
					failures := env.sink.replyFailuresSnapshot()
					require.Len(t, failures, 1)
					require.Equal(t, string(msgID), failures[0].MessageID)
					require.Equal(t, tc.wantErr, failures[0].Error)
					require.Empty(t, env.sink.replyCancelsSnapshot())
				}
				require.Empty(t, env.sink.replyDonesSnapshot())
				deltas := env.sink.replyDeltasSnapshot()
				require.Len(t, deltas, 1)
				require.Equal(t, string(msgID), deltas[0].MessageID)
			})
		}
	})
}

func TestReplyEventsBargeInYieldCancelledThenNewTurn(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
	release := make(chan struct{})
	defer close(release)
	env.chat.addBlockingReply(release, "First reply.")
	env.chat.addReply("Second reply.")
	env.start()
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.chat.requestSnapshot()) == 1 })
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
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{
			Decision: ports.ArbiterRetort,
			Emotion:  "annoyed",
			Style:    "dry",
			Retort:   "Hold on!",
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
	env.waitFor("first delta emitted", func() bool { return len(env.sink.replyDeltasSnapshot()) >= 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	env.waitListeningClean(2)
	env.waitReplyState(2, 0, 1)

	dones := env.sink.replyDonesSnapshot()
	require.Len(t, dones, 2)
	require.Equal(t, string(env.convID), dones[0].ConversationID)
	require.NotEmpty(t, dones[0].MessageID)
	require.Equal(t, "Hold on!", dones[0].Text)
	require.Equal(t, "Okay.", dones[1].Text)
	require.NotEqual(t, dones[0].MessageID, dones[1].MessageID)

	cancels := env.sink.replyCancelsSnapshot()
	require.Len(t, cancels, 1)
	deltas := env.sink.replyDeltasSnapshot()
	require.Len(t, deltas, 2)
	require.Equal(t, "Long answer.", deltas[0].Delta)
	require.Equal(t, "Okay.", deltas[1].Delta)
	require.Equal(t, deltas[0].MessageID, cancels[0].MessageID)
	require.Empty(t, env.sink.replyFailuresSnapshot())
}

func TestReplyEventsContinueQueuedTurn(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "queued").fn)
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{Decision: ports.ArbiterContinue, Emotion: "calm", Style: "short"}, nil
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
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{Decision: ports.ArbiterContinue}, nil
	})
	controlled := env.addControlledReply()
	env.chat.addReply("After.")
	env.start(WithArbiter(env.arbiter))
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

func TestRetortPlaybackFailureEmitsSingleReplyTerminal(t *testing.T) {
	tests := []struct {
		name  string
		setup func(env *testEnv)
	}{
		{
			name: "synthesize retort fails",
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
			name: "open playback retort fails",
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
			env.arbiter.setDecideFn(func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
				return ports.ArbiterResult{Decision: ports.ArbiterRetort, Retort: "Retort!"}, nil
			})
			release := make(chan struct{})
			defer close(release)
			env.chat.addBlockingReply(release, "Long answer.")
			env.chat.addReply("After.")
			tc.setup(env)
			env.start(WithArbiter(env.arbiter))
			env.enableMic()

			mark := env.stateMark()
			env.feedSegment(8)
			env.waitStateAfter(mark, domain.VoiceSpeaking, "")
			env.waitFor("first chat stream", func() bool { return len(env.chat.requestSnapshot()) == 1 })
			env.feedSegment(8)
			env.waitInterruptions(1)
			env.waitListeningClean(2)
			env.waitReplyState(2, 0, 1)

			dones := env.sink.replyDonesSnapshot()
			require.Len(t, dones, 2)
			retortDones := 0
			for _, done := range dones {
				if done.Text == "Retort!" {
					retortDones++
					require.Equal(t, string(env.convID), done.ConversationID)
					require.NotEmpty(t, done.MessageID)
				}
			}
			require.Equal(t, 1, retortDones)
			require.Empty(t, env.sink.replyFailuresSnapshot())

			messages := env.messages(env.convID)
			var storedRetortID string
			for _, message := range messages {
				if message.Role() == convdomain.RoleAssistant && message.Text() == "Retort!" {
					storedRetortID = string(message.ID())
				}
			}
			require.NotEmpty(t, storedRetortID)
			for _, done := range dones {
				if done.Text == "Retort!" {
					require.Equal(t, storedRetortID, done.MessageID)
				}
			}

			foundError := false
			for _, ev := range env.statesAfter(mark) {
				if ev.State == domain.VoiceListening && ev.Error == "speech synthesis failed" {
					foundError = true
				}
			}
			require.True(t, foundError, "retort playback failure must surface as voice.state error")
			require.True(t, hasCompletedAssistantText(messages, "After."), messageRolesTexts(messages))
			require.LessOrEqual(t, env.output.maxOpen(), 1)
		})
	}
}
