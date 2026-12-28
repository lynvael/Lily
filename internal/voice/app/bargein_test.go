package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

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
		return len(e.dialogue.requestSnapshot()) >= wantRequests && len(e.messages(e.convID)) >= wantMessages
	})
}

func TestBargeInContinueQueuesPendingTurn(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "queued phrase").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterContinue}, nil
	})
	release := make(chan struct{})
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("Queued answer.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	interruptions := env.waitInterruptions(1)
	ev := interruptions[0]
	require.Equal(t, domain.InterruptionContinue, ev.Decision)
	require.Equal(t, "queued phrase", ev.Transcript)
	require.NotEmpty(t, ev.SessionID)
	require.Equal(t, string(env.convID), ev.ConversationID)

	inputs := env.arbiter.inputSnapshot()
	require.Len(t, inputs, 1)
	require.Equal(t, string(env.convID), inputs[0].ConversationID)
	require.Equal(t, "queued phrase", inputs[0].UserPhrase)
	require.Contains(t, inputs[0].CurrentReply, "Long answer.")

	states := env.stateNamesAfter(mark)
	require.True(t, containsState(states, domain.VoiceCapturing), states)
	require.True(t, containsState(states, domain.VoiceTranscribing), states)
	require.True(t, containsState(states, domain.VoiceArbitrating), states)
	require.True(t, containsState(states, domain.VoiceSpeaking), states)
	require.Len(t, env.dialogue.requestSnapshot(), 1, "pending phrase must wait for playback to finish")

	close(release)
	env.waitTurnDone(mark, 4, 2)

	require.Equal(t, []string{
		"user:hello",
		"assistant:Long answer.",
		"user:queued phrase",
		"assistant:Queued answer.",
	}, messageRolesTexts(env.messages(env.convID)))
	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Empty(t, reqs[0].Directive)
	require.Empty(t, reqs[1].Directive)
	require.Equal(t, []string{"queued phrase"}, reqs[1].Texts)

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

func TestBargeInRetortFlushesBatchWithRetortPrompt(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterRetort}, nil
	})
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("Okay.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	interruptions := env.waitInterruptions(1)
	ev := interruptions[0]
	require.Equal(t, domain.InterruptionRetort, ev.Decision)
	require.Equal(t, "wait", ev.Transcript)

	env.waitTurnDone(mark, 4, 2)

	messages := env.messages(env.convID)
	require.Equal(t, []string{
		"user:hello",
		"assistant:Long answer.",
		"user:wait",
		"assistant:Okay.",
	}, messageRolesTexts(messages))
	require.Equal(t, statusCancelled, messages[1].Status)
	require.Equal(t, statusCompleted, messages[3].Status)

	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Empty(t, reqs[0].Directive)
	require.Equal(t, testRetortPrompt, reqs[1].Directive)
	require.Equal(t, []string{"wait"}, reqs[1].Texts)

	tts := env.ttsFactory.requestsSnapshot()
	texts := make([]string, 0, len(tts))
	for _, req := range tts {
		texts = append(texts, req.Text)
	}
	require.Equal(t, []string{"Long answer.", "Okay."}, texts)
	require.Equal(t, 2, env.output.openCount())
	require.LessOrEqual(t, env.output.maxOpen(), 1, "playback streams must not overlap")
	streams := playbackStreams(env)
	_, _, lastDrains, _ := streams[1].snapshot()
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
	env.prefs.setArbiterConfig(testArbiterConfig{})
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "First reply.")
	env.dialogue.addReply("New reply.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	interruptions := env.waitInterruptions(1)
	ev := interruptions[0]
	require.Equal(t, domain.InterruptionYield, ev.Decision)
	require.Equal(t, "interrupt", ev.Transcript)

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
	require.Equal(t, statusCancelled, messages[1].Status)

	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Len(t, env.sink.transcriptsSnapshot(), 2)
}

func TestArbiterFallbacksYield(t *testing.T) {
	tests := []struct {
		name    string
		timeout time.Duration
		decide  func(ctx context.Context, cfg testArbiterConfig, in testArbiterInput) (testArbiterResult, error)
	}{
		{
			name: "arbiter error",
			decide: func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
				return testArbiterResult{}, errors.New("arbiter down")
			},
		},
		{
			name:    "arbiter timeout",
			timeout: 20 * time.Millisecond,
			decide: func(ctx context.Context, _ testArbiterConfig, _ testArbiterInput) (testArbiterResult, error) {
				<-ctx.Done()
				return testArbiterResult{}, ctx.Err()
			},
		},
		{
			name: "invalid decision",
			decide: func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
				return testArbiterResult{Decision: "dance"}, nil
			},
		},
		{
			name: "empty decision",
			decide: func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
				return testArbiterResult{}, errors.New("bad json")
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
			env.dialogue.addBlockingReply(release, "First.")
			env.dialogue.addReply("Second.")
			opts := []Option{WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1})}
			if tc.timeout > 0 {
				opts = append(opts, WithArbiterTimeout(tc.timeout))
			}
			env.start(opts...)
			env.enableMic()

			mark := env.stateMark()
			env.feedSegment(8)
			env.waitStateAfter(mark, domain.VoiceSpeaking, "")
			env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

			env.feedSegment(8)
			interruptions := env.waitInterruptions(1)
			ev := interruptions[0]
			require.Equal(t, domain.InterruptionYield, ev.Decision)
			require.Equal(t, "next", ev.Transcript)

			env.waitTurnDone(mark, 4, 2)
			states := env.stateNamesAfter(mark)
			require.True(t, containsState(states, domain.VoiceArbitrating), states)
			reqs := env.dialogue.requestSnapshot()
			require.Len(t, reqs, 2)
		})
	}
}

func TestBargeInSpeechDiscardedKeepsReply(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	release := make(chan struct{})
	env.dialogue.addBlockingReply(release, "First.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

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
	require.Len(t, env.dialogue.requestSnapshot(), 1)

	close(release)
	env.waitTurnDone(mark, 2, 1)
	messages := env.messages(env.convID)
	require.Equal(t, statusCompleted, messages[1].Status)
}

func TestBargeInArbiterConfigSnapshot(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	oldCfg := testArbiterConfig{
		DecisionProfileID:    "decision-old",
		DecisionInstructions: "old instructions",
		MainSystemPrompt:     "old system",
		RetortPrompt:         "old retort",
	}
	newCfg := testArbiterConfig{
		DecisionProfileID:    "decision-new",
		DecisionInstructions: "new instructions",
		MainSystemPrompt:     "new system",
		RetortPrompt:         "new retort",
	}
	env.prefs.setArbiterConfig(oldCfg)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "first-interrupt", "second-interrupt").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterYield}, nil
	})
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "First answer.")
	env.dialogue.addBlockingReply(release, "Second answer.")
	env.dialogue.addReply("Third answer.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	env.waitFor("second chat stream", func() bool {
		return len(env.dialogue.requestSnapshot()) == 2 && env.svc.GetVoiceStatus().State == domain.VoiceSpeaking
	})

	env.prefs.setArbiterConfig(newCfg)
	env.feedSegment(8)
	interruptions := env.waitInterruptions(2)
	require.Equal(t, "first-interrupt", interruptions[0].Transcript)
	require.Equal(t, "second-interrupt", interruptions[1].Transcript)
	require.Equal(t, domain.InterruptionYield, interruptions[0].Decision)
	require.Equal(t, domain.InterruptionYield, interruptions[1].Decision)

	configs := env.arbiter.configSnapshot()
	require.Len(t, configs, 2)
	require.Equal(t, oldCfg, configs[0])
	require.Equal(t, newCfg, configs[1])
	inputs := env.arbiter.inputSnapshot()
	require.Len(t, inputs, 2)
	require.Equal(t, "first-interrupt", inputs[0].UserPhrase)
	require.Equal(t, "second-interrupt", inputs[1].UserPhrase)
	require.Equal(t, oldCfg.RetortPrompt, configs[0].RetortPrompt)
	require.Equal(t, newCfg.RetortPrompt, configs[1].RetortPrompt)

	env.waitFor("third reply queued", func() bool { return len(env.dialogue.requestSnapshot()) == 3 })
}

func TestBargeInArbiterConfigReadErrorImmediateYield(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.prefs.setArbiterConfigErr(errors.New("settings unavailable"))
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "First answer.")
	env.dialogue.addReply("Second answer.")
	rec := &recordingVoiceUsage{}
	env.start(
		WithUsageRecorder(rec),
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
	)
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	interruptions := env.waitInterruptions(1)
	require.Equal(t, domain.InterruptionYield, interruptions[0].Decision)
	require.Equal(t, "interrupt", interruptions[0].Transcript)
	require.Empty(t, env.arbiter.inputSnapshot())
	require.Empty(t, rec.decisionSnapshot())
	states := env.stateNamesAfter(mark)
	require.False(t, containsState(states, domain.VoiceArbitrating), states)
	require.True(t, containsState(states, domain.VoiceThinking), states)
}

func TestBargeInEmptyDecisionProfileImmediateYield(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.prefs.setArbiterConfig(testArbiterConfig{
		DecisionProfileID: "   ",
	})
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "First answer.")
	env.dialogue.addReply("Second answer.")
	rec := &recordingVoiceUsage{}
	env.start(
		WithUsageRecorder(rec),
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
	)
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	interruptions := env.waitInterruptions(1)
	require.Equal(t, domain.InterruptionYield, interruptions[0].Decision)
	require.Equal(t, "interrupt", interruptions[0].Transcript)
	require.Empty(t, env.arbiter.inputSnapshot())
	require.Empty(t, rec.decisionSnapshot())
	states := env.stateNamesAfter(mark)
	require.False(t, containsState(states, domain.VoiceArbitrating), states)
}

func TestBargeInSnapshotTakenAtSpeechOnset(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	oldCfg := testArbiterConfig{
		DecisionProfileID:    "decision-old",
		DecisionInstructions: "old instructions",
		MainSystemPrompt:     "old system",
		RetortPrompt:         "old retort",
	}
	newCfg := testArbiterConfig{
		DecisionProfileID:    "decision-new",
		DecisionInstructions: "new instructions",
		MainSystemPrompt:     "new system",
		RetortPrompt:         "new retort",
	}
	env.prefs.setArbiterConfig(oldCfg)
	script := newTranscriptScript("hello", "wait")
	sttStarted := make(chan struct{})
	sttRelease := make(chan struct{})
	var once sync.Once
	env.sttFactory.setTranscribeFn(func(ctx context.Context, req ports.TranscribeRequest) (ports.Transcript, error) {
		first := false
		script.mu.Lock()
		if len(script.items) > 1 {
			first = true
		}
		script.mu.Unlock()
		if first {
			return script.fn(ctx, req)
		}
		once.Do(func() { close(sttStarted) })
		select {
		case <-sttRelease:
			return script.fn(ctx, req)
		case <-ctx.Done():
			return ports.Transcript{}, ctx.Err()
		}
	})
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterYield}, nil
	})
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("After.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	select {
	case <-sttStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("barge-in STT did not start")
	}
	env.prefs.setArbiterConfig(newCfg)
	close(sttRelease)
	env.waitInterruptions(1)

	configs := env.arbiter.configSnapshot()
	require.Len(t, configs, 1)
	require.Equal(t, oldCfg, configs[0], "settings snapshot must be taken at speech onset")
}

func TestBargeInMissingArbiterFallsBackToYield(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "First answer.")
	env.dialogue.addReply("Second answer.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	interruptions := env.waitInterruptions(1)
	require.Equal(t, domain.InterruptionYield, interruptions[0].Decision)
	require.Equal(t, "interrupt", interruptions[0].Transcript)
	states := env.stateNamesAfter(mark)
	require.True(t, containsState(states, domain.VoiceArbitrating), states)
	require.True(t, containsState(states, domain.VoiceThinking), states)
	env.waitFor("second chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 2 })
}

func TestDefaultArbiterTimeout(t *testing.T) {
	env := newTestEnv(t).start()
	require.Equal(t, 3*time.Second, env.svc.cfg.arbiterTimeout)
}

func TestBargeInRetortUsesConfiguredRetortPrompt(t *testing.T) {
	tests := []struct {
		name      string
		prompt    string
		wantAfter string
	}{
		{
			name:      "custom trimmed prompt",
			prompt:    "  Snap back in character.  ",
			wantAfter: "Snap back in character.",
		},
		{
			name:      "empty prompt falls back to built-in",
			prompt:    "   ",
			wantAfter: testRetortPrompt,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.prefs.setBargeIn(true)
			env.prefs.setArbiterConfig(testArbiterConfig{
				DecisionProfileID: "decision-1",
				RetortPrompt:      tc.prompt,
			})
			env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
			env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
				return testArbiterResult{Decision: ports.ArbiterRetort}, nil
			})
			release := make(chan struct{})
			defer close(release)
			env.dialogue.addBlockingReply(release, "Long answer.")
			env.dialogue.addReply("Okay.")
			env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
			env.enableMic()

			mark := env.stateMark()
			env.feedSegment(8)
			env.waitStateAfter(mark, domain.VoiceSpeaking, "")
			env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

			env.feedSegment(8)
			env.waitInterruptions(1)
			env.waitTurnDone(mark, 4, 2)

			reqs := env.dialogue.requestSnapshot()
			require.Len(t, reqs, 2)
			require.Equal(t, []string{"wait"}, reqs[1].Texts)
			require.Equal(t, tc.wantAfter, reqs[1].Directive)
		})
	}
}

func (e *testEnv) pendingTexts() []string {
	e.t.Helper()
	var out []string
	ok := e.svc.postWait(context.Background(), func() {
		out = make([]string, 0, len(e.svc.pending))
		for _, item := range e.svc.pending {
			out = append(out, item.text)
		}
	})
	require.True(e.t, ok)
	return out
}

func sequenceDecisions(choices ...string) func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
	var mu sync.Mutex
	index := 0
	return func(_ context.Context, _ testArbiterConfig, _ testArbiterInput) (testArbiterResult, error) {
		mu.Lock()
		defer mu.Unlock()
		if index >= len(choices) {
			return testArbiterResult{Decision: ports.ArbiterYield}, nil
		}
		choice := choices[index]
		index++
		return testArbiterResult{Decision: ports.ArbiterDecision(choice)}, nil
	}
}

func TestBargeInContinueFlushesPendingBatchOnNaturalEnd(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "first", "second").fn)
	env.arbiter.setDecideFn(sequenceDecisions(
		"continue",
		"continue",
	))
	release := make(chan struct{})
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("Batch answer.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	env.waitFor("first pending phrase", func() bool { return len(env.pendingTexts()) == 1 })
	env.feedSegment(8)
	env.waitInterruptions(2)
	env.waitFor("two pending phrases", func() bool { return len(env.pendingTexts()) == 2 })
	require.Len(t, env.dialogue.requestSnapshot(), 1, "pending phrases wait for the reply to end")
	require.Equal(t, []string{"first", "second"}, env.pendingTexts())

	close(release)
	env.waitTurnDone(mark, 5, 2)
	require.Empty(t, env.pendingTexts())

	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Equal(t, []string{"first", "second"}, reqs[1].Texts)
	require.Empty(t, reqs[1].Directive)
	require.Equal(t, []string{
		"user:hello",
		"assistant:Long answer.",
		"user:first",
		"user:second",
		"assistant:Batch answer.",
	}, messageRolesTexts(env.messages(env.convID)))
	transcripts := env.sink.transcriptsSnapshot()
	require.Equal(t, []VoiceTranscriptEvent{
		{ConversationID: string(env.convID), Text: "hello"},
		{ConversationID: string(env.convID), Text: "first"},
		{ConversationID: string(env.convID), Text: "second"},
	}, transcripts)
}

func TestBargeInYieldFlushesPendingAndCurrent(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "first", "current").fn)
	env.arbiter.setDecideFn(sequenceDecisions(
		"continue",
		"yield",
	))
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("After yield.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	env.waitFor("pending phrase queued", func() bool { return len(env.pendingTexts()) == 1 })

	env.feedSegment(8)
	interruptions := env.waitInterruptions(2)
	require.Equal(t, domain.InterruptionYield, interruptions[1].Decision)
	env.waitTurnDone(mark, 5, 2)
	require.Empty(t, env.pendingTexts())

	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Equal(t, []string{"first", "current"}, reqs[1].Texts)
	require.Empty(t, reqs[1].Directive)
	messages := env.messages(env.convID)
	require.Equal(t, []string{
		"user:hello",
		"assistant:Long answer.",
		"user:first",
		"user:current",
		"assistant:After yield.",
	}, messageRolesTexts(messages))
	require.Equal(t, statusCancelled, messages[1].Status)
	require.Equal(t, statusCompleted, messages[4].Status)
}

func TestBargeInRetortFlushesPendingAndCurrentWithConfiguredPrompt(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.prefs.setArbiterConfig(testArbiterConfig{
		DecisionProfileID: "decision-1",
		RetortPrompt:      "  Snap back in character.  ",
	})
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "first", "current").fn)
	env.arbiter.setDecideFn(sequenceDecisions(
		"continue",
		"retort",
	))
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("After retort.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	env.waitFor("pending phrase queued", func() bool { return len(env.pendingTexts()) == 1 })

	env.feedSegment(8)
	interruptions := env.waitInterruptions(2)
	require.Equal(t, domain.InterruptionRetort, interruptions[1].Decision)
	env.waitTurnDone(mark, 5, 2)
	require.Empty(t, env.pendingTexts())

	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Equal(t, []string{"first", "current"}, reqs[1].Texts)
	require.Equal(t, "Snap back in character.", reqs[1].Directive)
	messages := env.messages(env.convID)
	require.Equal(t, []string{
		"user:hello",
		"assistant:Long answer.",
		"user:first",
		"user:current",
		"assistant:After retort.",
	}, messageRolesTexts(messages))
	require.Equal(t, statusCancelled, messages[1].Status)
	require.Equal(t, statusCompleted, messages[4].Status)
}

func TestBargeInArbiterConfigSnapshotWhileDeciding(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	oldCfg := testArbiterConfig{
		DecisionProfileID:    "decision-1",
		DecisionInstructions: "old instructions",
		MainSystemPrompt:     "old system",
		RetortPrompt:         "old retort",
	}
	newCfg := testArbiterConfig{
		DecisionProfileID:    "decision-2",
		DecisionInstructions: "new instructions",
		MainSystemPrompt:     "new system",
		RetortPrompt:         "new retort",
	}
	env.prefs.setArbiterConfig(oldCfg)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "phrase").fn)
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	env.arbiter.setDecideFn(func(ctx context.Context, _ testArbiterConfig, _ testArbiterInput) (testArbiterResult, error) {
		once.Do(func() { close(entered) })
		select {
		case <-release:
			return testArbiterResult{Decision: ports.ArbiterYield}, nil
		case <-ctx.Done():
			return testArbiterResult{}, ctx.Err()
		}
	})
	replyRelease := make(chan struct{})
	defer close(replyRelease)
	env.dialogue.addBlockingReply(replyRelease, "Long answer.")
	env.dialogue.addReply("After.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceArbitrating, "")
	<-entered
	env.prefs.setArbiterConfig(newCfg)
	close(release)
	env.waitInterruptions(1)
	env.waitTurnDone(mark, 4, 2)

	configs := env.arbiter.configSnapshot()
	require.Len(t, configs, 1)
	require.Equal(t, oldCfg, configs[0])
}
