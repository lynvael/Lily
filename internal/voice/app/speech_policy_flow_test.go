package app

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestSpeechPolicyFailedOrCancelledReplySpeaksNoFinalText(t *testing.T) {
	tests := []struct {
		name         string
		earlyFailure bool
		cancel       bool
		wantFailure  int
		wantCancel   int
		wantTTS      []string
	}{
		{name: "early stream failure", earlyFailure: true, wantFailure: 1},
		{name: "failure after boundary", wantFailure: 1, wantTTS: []string{"Checking."}},
		{name: "cancel after boundary", cancel: true, wantCancel: 1, wantTTS: []string{"Checking."}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			stream := newControlledReplyStream()
			useControlledReplyStream(env, stream)
			env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 120}))
			env.enableMic()
			msgID := "msg_failed"
			stream.send(ports.DialogueEvent{
				Kind:      ports.DialogueStarted,
				MessageID: msgID,
				Speech:    &ports.DialogueSpeech{Signal: ports.SpeechSignalFirstRound, Round: 1},
			})
			env.feedSegment(8)
			if tc.earlyFailure {
				stream.fail(errors.New("early boom"))
			} else {
				stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "Checking."})
				stream.send(ports.DialogueEvent{
					Kind:      ports.DialogueToolCallEvent,
					MessageID: msgID,
					ToolCall:  &ports.DialogueToolCall{ID: "call_1", Name: "custom", Status: "running"},
					Speech: &ports.DialogueSpeech{
						Signal:            ports.SpeechSignalToolBoundary,
						Round:             1,
						FirstRoundHadText: true,
					},
				})
				env.waitFor("boundary phrase synthesized", func() bool { return len(speechTTSTexts(env)) == 1 })
				stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "Hidden."})
				stream.send(ports.DialogueEvent{Kind: ports.DialogueReasoning, MessageID: msgID, Reasoning: "mark"})
				env.waitLiveReasoning(1)
				if tc.cancel {
					stream.send(ports.DialogueEvent{Kind: ports.DialogueCancelled, MessageID: msgID})
				} else {
					stream.fail(errors.New("provider boom"))
				}
			}
			env.waitReplyState(0, tc.wantFailure, tc.wantCancel)
			env.waitFor("listening after terminal", func() bool {
				ev, ok := env.sink.lastState()
				return ok && ev.State == domain.VoiceListening
			})
			if tc.wantFailure > 0 {
				require.Len(t, env.sink.replyFailuresSnapshot(), 1)
			}
			if tc.wantCancel > 0 {
				require.Len(t, env.sink.replyCancelsSnapshot(), 1)
			}
			require.Empty(t, env.sink.replyDonesSnapshot())
			require.Equal(t, tc.wantTTS, speechTTSTexts(env))
		})
	}
}

func TestSpeechPolicyDecisionCurrentReplyOnlySpeechEligible(t *testing.T) {
	t.Run("commentary phase excludes hidden later round", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(true)
		env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
		env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
			return testArbiterResult{Decision: ports.ArbiterContinue}, nil
		})
		stream := newControlledReplyStream()
		var sends atomic.Int32
		env.conversations = &hookDialogue{
			base: env.dialogue,
			sendFn: func(ctx context.Context, convID string, texts []string, directive string) (ports.DialogueStream, error) {
				if sends.Add(1) == 1 {
					return stream, nil
				}
				return env.dialogue.SendMessages(ctx, convID, texts, directive)
			},
		}
		env.dialogue.addReply("Second reply.")
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 120}))
		env.enableMic()
		msgID := "msg_current_reply"
		env.feedSegment(8)
		stream.send(ports.DialogueEvent{
			Kind:      ports.DialogueStarted,
			MessageID: msgID,
			Speech:    &ports.DialogueSpeech{Signal: ports.SpeechSignalFirstRound, Round: 1},
		})
		stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "Let me check."})
		stream.send(ports.DialogueEvent{
			Kind:      ports.DialogueToolCallEvent,
			MessageID: msgID,
			ToolCall:  &ports.DialogueToolCall{ID: "call_1", Name: "custom", Status: "running"},
			Speech: &ports.DialogueSpeech{
				Signal:            ports.SpeechSignalToolBoundary,
				Round:             1,
				FirstRoundHadText: true,
			},
		})
		env.waitState(domain.VoiceSpeaking)
		stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "SECRET_PLAN."})
		stream.send(ports.DialogueEvent{Kind: ports.DialogueReasoning, MessageID: msgID, Reasoning: "SECRET_THOUGHT"})
		env.waitLiveReasoning(1)
		env.feedSegment(8)
		interruptions := env.waitInterruptions(1)
		require.Equal(t, domain.InterruptionContinue, interruptions[0].Decision)
		inputs := env.arbiter.inputSnapshot()
		require.Len(t, inputs, 1)
		require.Equal(t, "Let me check.", inputs[0].CurrentReply)
		require.NotContains(t, inputs[0].CurrentReply, "SECRET_PLAN")
		require.NotContains(t, inputs[0].CurrentReply, "SECRET_THOUGHT")

		stream.send(ports.DialogueEvent{
			Kind:      ports.DialogueDone,
			MessageID: msgID,
			Text:      "Let me check.SECRET_PLAN.Final answer.",
			Speech: &ports.DialogueSpeech{
				Signal:          ports.SpeechSignalFinal,
				Round:           2,
				FinalText:       "Final answer.",
				AlreadyStreamed: false,
			},
		})
		env.waitFor("first done", func() bool {
			return len(env.sink.replyDonesSnapshot()) >= 1
		})
		require.NoError(t, stream.Close())
		env.waitListeningClean(2)
		env.waitFor("second reply done", func() bool {
			return len(env.sink.replyDonesSnapshot()) >= 2
		})
		require.Equal(t, []string{"Let me check.", "Final answer.", "Second reply."}, speechTTSTexts(env))
	})

	t.Run("final phase excludes hidden later round", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(true)
		env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
		env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
			return testArbiterResult{Decision: ports.ArbiterContinue}, nil
		})
		stream := newControlledReplyStream()
		var sends atomic.Int32
		env.conversations = &hookDialogue{
			base: env.dialogue,
			sendFn: func(ctx context.Context, convID string, texts []string, directive string) (ports.DialogueStream, error) {
				if sends.Add(1) == 1 {
					return stream, nil
				}
				return env.dialogue.SendMessages(ctx, convID, texts, directive)
			},
		}
		env.dialogue.addReply("Second reply.")
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 120}))
		env.enableMic()
		msgID := "msg_current_final"
		env.feedSegment(8)
		stream.send(ports.DialogueEvent{
			Kind:      ports.DialogueStarted,
			MessageID: msgID,
			Speech:    &ports.DialogueSpeech{Signal: ports.SpeechSignalFirstRound, Round: 1},
		})
		stream.send(ports.DialogueEvent{
			Kind:      ports.DialogueToolCallEvent,
			MessageID: msgID,
			ToolCall:  &ports.DialogueToolCall{ID: "call_1", Name: "custom", Status: "running"},
			Speech: &ports.DialogueSpeech{
				Signal:            ports.SpeechSignalToolBoundary,
				Round:             1,
				FirstRoundHadText: false,
			},
		})
		stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "SECRET_PLAN."})
		stream.send(ports.DialogueEvent{
			Kind:      ports.DialogueDone,
			MessageID: msgID,
			Text:      "SECRET_PLAN.Final answer.",
			Speech: &ports.DialogueSpeech{
				Signal:          ports.SpeechSignalFinal,
				Round:           2,
				FinalText:       "Final answer.",
				AlreadyStreamed: false,
			},
		})
		env.waitState(domain.VoiceSpeaking)
		env.waitFor("final synthesized", func() bool { return len(speechTTSTexts(env)) == 1 })
		env.feedSegment(8)
		env.waitInterruptions(1)
		inputs := env.arbiter.inputSnapshot()
		require.Len(t, inputs, 1)
		require.Equal(t, "Final answer.", inputs[0].CurrentReply)
		require.NotContains(t, inputs[0].CurrentReply, "SECRET_PLAN")

		require.NoError(t, stream.Close())
		env.waitListeningClean(2)
		env.waitFor("second reply done", func() bool {
			return len(env.sink.replyDonesSnapshot()) >= 2
		})
		require.Equal(t, []string{"Final answer.", "Second reply."}, speechTTSTexts(env))
	})
}

func TestSpeechPolicyStopPlaybackSuppressesFinalText(t *testing.T) {
	env := newTestEnv(t)
	stream := newControlledReplyStream()
	useControlledReplyStream(env, stream)
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 120}))
	env.enableMic()
	msgID := "msg_stop_policy"
	env.feedSegment(8)
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueStarted,
		MessageID: msgID,
		Speech:    &ports.DialogueSpeech{Signal: ports.SpeechSignalFirstRound, Round: 1},
	})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "First part."})
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueToolCallEvent,
		MessageID: msgID,
		ToolCall:  &ports.DialogueToolCall{ID: "call_1", Name: "custom", Status: "running"},
		Speech: &ports.DialogueSpeech{
			Signal:            ports.SpeechSignalToolBoundary,
			Round:             1,
			FirstRoundHadText: true,
		},
	})
	env.waitState(domain.VoiceSpeaking)
	env.waitFor("first part synthesized", func() bool { return len(speechTTSTexts(env)) == 1 })
	require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
	env.waitFor("thinking after stop playback", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && ev.PlaybackMessageID == ""
	})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "Hidden."})
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueDone,
		MessageID: msgID,
		Text:      "First part.Hidden.Final answer.",
		Speech: &ports.DialogueSpeech{
			Signal:          ports.SpeechSignalFinal,
			Round:           2,
			FinalText:       "Final answer.",
			AlreadyStreamed: false,
		},
	})
	env.waitReplyState(1, 0, 0)
	require.NoError(t, stream.Close())
	env.waitListeningClean(1)
	require.Equal(t, []string{"First part."}, speechTTSTexts(env))
	require.Empty(t, env.sink.replyFailuresSnapshot())
	require.Empty(t, env.sink.replyCancelsSnapshot())
}

func TestSpeechPolicySuppressedVoiceActionOnlySuccess(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setLilyVoiceEnabled(false, nil)
	stream := newControlledReplyStream()
	useControlledReplyStream(env, stream)
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 120}))
	env.enableMic()
	msgID := "msg_suppressed_action"
	env.feedSegment(8)
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueStarted,
		MessageID: msgID,
		Speech:    &ports.DialogueSpeech{Signal: ports.SpeechSignalFirstRound, Round: 1},
	})
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueToolCallEvent,
		MessageID: msgID,
		ToolCall:  &ports.DialogueToolCall{ID: "call_1", Name: "custom", Status: "running"},
		Speech: &ports.DialogueSpeech{
			Signal:            ports.SpeechSignalToolBoundary,
			Round:             1,
			FirstRoundHadText: false,
		},
	})
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueDone,
		MessageID: msgID,
		Speech: &ports.DialogueSpeech{
			Signal:          ports.SpeechSignalFinal,
			Round:           2,
			FinalText:       "",
			AlreadyStreamed: false,
		},
	})
	env.waitReplyState(1, 0, 0)
	require.NoError(t, stream.Close())
	env.waitListeningClean(1)
	require.Empty(t, env.sink.replyFailuresSnapshot())
	require.Empty(t, env.ttsFactory.buildSnapshot())
	require.Empty(t, env.ttsFactory.requestsSnapshot())
}

func TestSpeechPolicyTTSFailureOnFirstRoundPreservesCancelledTurn(t *testing.T) {
	env := newTestEnv(t)
	stream := newControlledReplyStream()
	useControlledReplyStream(env, stream)
	env.ttsFactory.setSynthFn(func(context.Context, ports.SynthesizeRequest) (ports.AudioClip, error) {
		return ports.AudioClip{}, errors.New("synthesis failed")
	})
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	msgID := "msg_tts_error"
	env.feedSegment(8)
	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueStarted,
		MessageID: msgID,
		Speech:    &ports.DialogueSpeech{Signal: ports.SpeechSignalFirstRound, Round: 1},
	})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "Hello."})
	env.waitReplyState(0, 0, 1)
	env.waitStateError(domain.VoiceListening, "speech synthesis failed")
	require.Empty(t, env.sink.replyDonesSnapshot())
	require.Empty(t, env.sink.replyFailuresSnapshot())
}
