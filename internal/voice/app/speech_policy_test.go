package app

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func useControlledReplyStream(env *testEnv, stream ports.DialogueStream) {
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(context.Context, string, []string, string) (ports.DialogueStream, error) {
			return stream, nil
		},
	}
}

func speechTTSTexts(env *testEnv) []string {
	reqs := env.ttsFactory.requestsSnapshot()
	var out []string
	for _, req := range reqs {
		out = append(out, req.Text)
	}
	return out
}

func replyDeltaTexts(env *testEnv) []string {
	deltas := env.sink.replyDeltasSnapshot()
	out := make([]string, 0, len(deltas))
	for _, delta := range deltas {
		out = append(out, delta.Delta)
	}
	return out
}

func (e *testEnv) waitLiveReasoning(n int) {
	e.t.Helper()
	e.waitFor("live reasoning marker", func() bool {
		return len(e.sink.liveReasoningSnapshot()) >= n
	})
}

func TestSpeechPolicyStreamsFirstRoundFlushesBoundaryAndSpeaksFinalAfterCompletion(t *testing.T) {
	env := newTestEnv(t)
	stream := newControlledReplyStream()
	useControlledReplyStream(env, stream)
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 120}))
	env.enableMic()
	msgID := "msg_policy"

	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueStarted,
		MessageID: msgID,
		Speech:    &ports.DialogueSpeech{Signal: ports.SpeechSignalFirstRound, Round: 1},
	})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "Let me check."})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueReasoning, MessageID: msgID, Reasoning: "mark-1"})
	env.feedSegment(8)
	env.waitLiveReasoning(1)
	env.waitFor("first delta emitted", func() bool { return len(replyDeltaTexts(env)) == 1 })
	require.Equal(t, []string{"Let me check."}, replyDeltaTexts(env))
	require.Empty(t, speechTTSTexts(env), "first-round text under the phrase limit stays buffered")
	require.Zero(t, env.output.openCount())
	var noPlayback bool
	require.True(t, env.svc.postWait(context.Background(), func() {
		noPlayback = env.svc.turn != nil && env.svc.turn.playback == nil
	}))
	require.True(t, noPlayback)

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
	env.waitFor("boundary tail flushed", func() bool { return len(speechTTSTexts(env)) == 1 })
	env.waitState(domain.VoiceSpeaking)
	env.waitFor("playback stream opened", func() bool { return env.output.openCount() == 1 })
	require.Equal(t, []string{"Let me check."}, speechTTSTexts(env))
	var openPlayback bool
	require.True(t, env.svc.postWait(context.Background(), func() {
		openPlayback = env.svc.turn != nil &&
			env.svc.turn.playback != nil &&
			!env.svc.turn.playback.inputClosed
	}))
	require.True(t, openPlayback, "tool boundary must not close the open playback run")
	streams, _ := env.output.snapshot()
	_, _, drains, _ := streams[0].snapshot()
	require.Zero(t, drains)

	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueToolCallEvent,
		MessageID: msgID,
		ToolCall: &ports.DialogueToolCall{
			ID: "call_1", Name: "custom", Status: "completed", Result: `{"ok":true}`,
		},
	})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "Hidden plan."})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueReasoning, MessageID: msgID, Reasoning: "mark-2"})
	env.waitLiveReasoning(2)
	env.waitFor("hidden delta emitted", func() bool { return len(replyDeltaTexts(env)) == 2 })
	require.Equal(t, []string{"Let me check.", "Hidden plan."}, replyDeltaTexts(env))
	require.Equal(t, []string{"Let me check."}, speechTTSTexts(env), "later rounds are not streamed live")
	var queued int
	require.True(t, env.svc.postWait(context.Background(), func() {
		if env.svc.turn != nil && env.svc.turn.playback != nil {
			queued = len(env.svc.turn.deferredPhrases) + len(env.svc.turn.playback.phraseCh)
		}
	}))
	require.Zero(t, queued)

	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueDone,
		MessageID: msgID,
		Text:      "Let me check.Hidden plan.Final answer.",
		Speech: &ports.DialogueSpeech{
			Signal:          ports.SpeechSignalFinal,
			Round:           2,
			FinalText:       "Final answer.",
			AlreadyStreamed: false,
		},
	})
	env.waitReplyState(1, 0, 0)
	env.waitFor("final text synthesized", func() bool { return len(speechTTSTexts(env)) == 2 })
	require.NoError(t, stream.Close())
	env.waitListeningClean(1)

	require.Equal(t, []string{"Let me check.", "Final answer."}, speechTTSTexts(env))
	require.Empty(t, env.sink.replyFailuresSnapshot())
	require.Empty(t, env.sink.replyCancelsSnapshot())
	dones := env.sink.replyDonesSnapshot()
	require.Len(t, dones, 1)
	require.Equal(t, "Let me check.Hidden plan.Final answer.", dones[0].Text)
	streams, _ = env.output.snapshot()
	require.Len(t, streams, 1, "one playback stream stays open across the tool boundary")
	_, _, drains, _ = streams[0].snapshot()
	require.Equal(t, 1, drains)
	require.Equal(t, 1, env.output.maxOpen())
}

func TestSpeechPolicyFirstEqualsFinalSpeaksOnce(t *testing.T) {
	env := newTestEnv(t)
	stream := newControlledReplyStream()
	useControlledReplyStream(env, stream)
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 6}))
	env.enableMic()
	msgID := "msg_single"

	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueStarted,
		MessageID: msgID,
		Speech:    &ports.DialogueSpeech{Signal: ports.SpeechSignalFirstRound, Round: 1},
	})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "Hello. Hi."})
	env.feedSegment(8)
	env.waitFor("streamed phrase", func() bool { return len(speechTTSTexts(env)) == 1 })
	stream.send(ports.DialogueEvent{Kind: ports.DialogueReasoning, MessageID: msgID, Reasoning: "mark"})
	env.waitLiveReasoning(1)
	require.Equal(t, []string{"Hello."}, speechTTSTexts(env))
	require.Equal(t, domain.VoiceSpeaking, domain.VoiceState(env.svc.GetVoiceStatus().State))

	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueDone,
		MessageID: msgID,
		Text:      "Hello. Hi.",
		Speech: &ports.DialogueSpeech{
			Signal:          ports.SpeechSignalFinal,
			Round:           1,
			FinalText:       "Hello. Hi.",
			AlreadyStreamed: true,
		},
	})
	env.waitReplyState(1, 0, 0)
	require.NoError(t, stream.Close())
	env.waitListeningClean(1)
	require.Equal(t, []string{"Hello.", "Hi."}, speechTTSTexts(env))
	dones := env.sink.replyDonesSnapshot()
	require.Len(t, dones, 1)
	require.Equal(t, "Hello. Hi.", dones[0].Text)
	require.Empty(t, env.sink.replyFailuresSnapshot())
}

func TestSpeechPolicySilentFirstRoundIsNotSubstitutedByLaterRounds(t *testing.T) {
	env := newTestEnv(t)
	stream := newControlledReplyStream()
	useControlledReplyStream(env, stream)
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 120}))
	env.enableMic()
	mark := env.stateMark()
	msgID := "msg_silent_first"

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
	stream.send(ports.DialogueEvent{Kind: ports.DialogueReasoning, MessageID: msgID, Reasoning: "mark-1"})
	env.feedSegment(8)
	env.waitLiveReasoning(1)
	require.Empty(t, speechTTSTexts(env))
	require.Zero(t, env.output.openCount())

	stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "Hidden answer."})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueReasoning, MessageID: msgID, Reasoning: "mark-2"})
	env.waitLiveReasoning(2)
	env.waitFor("hidden delta emitted", func() bool { return len(replyDeltaTexts(env)) == 1 })
	require.Equal(t, []string{"Hidden answer."}, replyDeltaTexts(env))
	require.Empty(t, speechTTSTexts(env), "silent first round must not be substituted live")
	require.False(t, containsState(env.stateNamesAfter(mark), domain.VoiceSpeaking))

	stream.send(ports.DialogueEvent{
		Kind:      ports.DialogueDone,
		MessageID: msgID,
		Text:      "Final answer.",
		Speech: &ports.DialogueSpeech{
			Signal:          ports.SpeechSignalFinal,
			Round:           2,
			FinalText:       "Final answer.",
			AlreadyStreamed: false,
		},
	})
	env.waitReplyState(1, 0, 0)
	env.waitFor("final spoken after completion", func() bool { return len(speechTTSTexts(env)) == 1 })
	require.NoError(t, stream.Close())
	env.waitListeningClean(1)
	require.Equal(t, []string{"Final answer."}, speechTTSTexts(env))
	require.Empty(t, env.sink.replyFailuresSnapshot())
	require.True(t, containsState(env.stateNamesAfter(mark), domain.VoiceSpeaking))
}

func TestSpeechPolicyActionOnlySuccess(t *testing.T) {
	t.Run("silent first action only", func(t *testing.T) {
		env := newTestEnv(t)
		stream := newControlledReplyStream()
		useControlledReplyStream(env, stream)
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 120}))
		env.enableMic()
		mark := env.stateMark()
		msgID := "msg_action_only"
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
			Kind:      ports.DialogueToolCallEvent,
			MessageID: msgID,
			ToolCall:  &ports.DialogueToolCall{ID: "call_1", Name: "custom", Status: "completed"},
		})
		stream.send(ports.DialogueEvent{
			Kind:      ports.DialogueDone,
			MessageID: msgID,
			Text:      "",
			Speech: &ports.DialogueSpeech{
				Signal:          ports.SpeechSignalFinal,
				Round:           2,
				FinalText:       "",
				AlreadyStreamed: false,
			},
		})
		env.feedSegment(8)
		env.waitReplyState(1, 0, 0)
		require.NoError(t, stream.Close())
		env.waitListeningClean(1)
		require.Empty(t, env.sink.replyFailuresSnapshot())
		require.Empty(t, env.ttsFactory.buildSnapshot())
		require.Zero(t, env.output.openCount())
		require.False(t, containsState(env.stateNamesAfter(mark), domain.VoiceSpeaking))
		dones := env.sink.replyDonesSnapshot()
		require.Len(t, dones, 1)
		require.Empty(t, dones[0].Text)
	})

	t.Run("first round spoken then action only", func(t *testing.T) {
		env := newTestEnv(t)
		stream := newControlledReplyStream()
		useControlledReplyStream(env, stream)
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 120}))
		env.enableMic()
		msgID := "msg_spoken_action_only"
		stream.send(ports.DialogueEvent{
			Kind:      ports.DialogueStarted,
			MessageID: msgID,
			Speech:    &ports.DialogueSpeech{Signal: ports.SpeechSignalFirstRound, Round: 1},
		})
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
		stream.send(ports.DialogueEvent{
			Kind:      ports.DialogueDone,
			MessageID: msgID,
			Text:      "Checking.",
			Speech: &ports.DialogueSpeech{
				Signal:          ports.SpeechSignalFinal,
				Round:           2,
				FinalText:       "",
				AlreadyStreamed: false,
			},
		})
		env.feedSegment(8)
		env.waitReplyState(1, 0, 0)
		env.waitFor("first round phrase synthesized", func() bool { return len(speechTTSTexts(env)) == 1 })
		require.NoError(t, stream.Close())
		env.waitListeningClean(1)
		require.Equal(t, []string{"Checking."}, speechTTSTexts(env))
		require.Empty(t, env.sink.replyFailuresSnapshot())
		dones := env.sink.replyDonesSnapshot()
		require.Len(t, dones, 1)
		require.Equal(t, "Checking.", dones[0].Text)
		streams, _ := env.output.snapshot()
		require.Len(t, streams, 1)
		_, _, drains, _ := streams[0].snapshot()
		require.Equal(t, 1, drains)
	})

	t.Run("action only with whitespace final", func(t *testing.T) {
		env := newTestEnv(t)
		stream := newControlledReplyStream()
		useControlledReplyStream(env, stream)
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 120}))
		env.enableMic()
		msgID := "msg_action_ws"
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
			Text:      "   ",
			Speech: &ports.DialogueSpeech{
				Signal:          ports.SpeechSignalFinal,
				Round:           2,
				FinalText:       "   ",
				AlreadyStreamed: false,
			},
		})
		env.feedSegment(8)
		env.waitReplyState(1, 0, 0)
		require.NoError(t, stream.Close())
		env.waitListeningClean(1)
		require.Empty(t, speechTTSTexts(env))
		require.Empty(t, env.sink.replyFailuresSnapshot())
	})
}

func TestSpeechPolicyTrulyEmptyReplyStillFails(t *testing.T) {
	tests := []struct {
		name      string
		text      string
		finalText string
	}{
		{name: "single round empty", text: "", finalText: ""},
		{name: "single round whitespace", text: "   ", finalText: "   "},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			stream := newControlledReplyStream()
			useControlledReplyStream(env, stream)
			env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 120}))
			env.enableMic()
			mark := env.stateMark()
			msgID := "msg_empty"
			stream.send(ports.DialogueEvent{
				Kind:      ports.DialogueStarted,
				MessageID: msgID,
				Speech:    &ports.DialogueSpeech{Signal: ports.SpeechSignalFirstRound, Round: 1},
			})
			stream.send(ports.DialogueEvent{
				Kind:      ports.DialogueDone,
				MessageID: msgID,
				Text:      tc.text,
				Speech: &ports.DialogueSpeech{
					Signal:          ports.SpeechSignalFinal,
					Round:           1,
					FinalText:       tc.finalText,
					AlreadyStreamed: true,
				},
			})
			env.feedSegment(8)
			env.waitReplyState(0, 1, 0)
			require.NoError(t, stream.Close())
			env.waitListeningClean(1)
			failures := env.sink.replyFailuresSnapshot()
			require.Len(t, failures, 1)
			require.Equal(t, "empty reply", failures[0].Error)
			require.Empty(t, env.sink.replyDonesSnapshot())
			require.Empty(t, speechTTSTexts(env))
			require.False(t, containsState(env.stateNamesAfter(mark), domain.VoiceSpeaking))
		})
	}
}
func TestSpeechPolicyFinalTextUsesPhraseLimitWithBackpressure(t *testing.T) {
	env := newTestEnv(t)
	stream := newControlledReplyStream()
	useControlledReplyStream(env, stream)

	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseSynth := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseSynth()
	started := make(chan struct{})
	var startedOnce sync.Once
	var firstSynth atomic.Bool
	env.ttsFactory.setSynthFn(func(ctx context.Context, _ ports.SynthesizeRequest) (ports.AudioClip, error) {
		if !firstSynth.CompareAndSwap(false, true) {
			return ports.AudioClip{Samples: []float32{0.1, -0.1}, SampleRate: 24000, Channels: 1}, nil
		}
		startedOnce.Do(func() { close(started) })
		select {
		case <-release:
		case <-ctx.Done():
			return ports.AudioClip{}, ctx.Err()
		}
		return ports.AudioClip{Samples: []float32{0.1, -0.1}, SampleRate: 24000, Channels: 1}, nil
	})
	env.start(
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 10}),
		WithPhraseQueueCapacity(1),
	)
	env.enableMic()
	msgID := "msg_long_final"
	finalText := "One sentence. Two sentence. Three sentence. Four sentence. Five sentence. Tail"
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
		Text:      finalText,
		Speech: &ports.DialogueSpeech{
			Signal:          ports.SpeechSignalFinal,
			Round:           2,
			FinalText:       finalText,
			AlreadyStreamed: false,
		},
	})
	env.feedSegment(8)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("first final phrase synthesis did not start")
	}
	var deferred int
	var queued int
	var hasAck bool
	require.True(t, env.svc.postWait(context.Background(), func() {
		if env.svc.turn == nil {
			return
		}
		deferred = len(env.svc.turn.deferredPhrases)
		hasAck = env.svc.turn.deferredAck != nil
		if env.svc.turn.playback != nil {
			queued = len(env.svc.turn.playback.phraseCh)
		}
	}))
	require.NotZero(t, deferred, "remaining final phrases must be deferred under backpressure")
	require.True(t, hasAck, "deferred phrases must hold the reader ack")
	require.LessOrEqual(t, queued, 1)

	releaseSynth()
	env.waitFor("all final phrases synthesized", func() bool {
		return len(speechTTSTexts(env)) == 6
	})
	env.waitReplyState(1, 0, 0)
	require.NoError(t, stream.Close())
	env.waitListeningClean(1)
	require.Equal(t, []string{
		"One sentence.",
		"Two sentence.",
		"Three sentence.",
		"Four sentence.",
		"Five sentence.",
		"Tail",
	}, speechTTSTexts(env))
	require.Empty(t, env.sink.replyFailuresSnapshot())
	require.Empty(t, env.sink.replyCancelsSnapshot())
	dones := env.sink.replyDonesSnapshot()
	require.Len(t, dones, 1)
	require.Equal(t, finalText, dones[0].Text)
}
