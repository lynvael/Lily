package app

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestBargeInSilenceSavesPendingAndCurrentWithoutReply(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "first", "current").fn)
	env.arbiter.setDecideFn(sequenceDecisions("continue", "silence"))
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("Must not be generated.")
	rec := &recordingVoiceUsage{}
	env.start(
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
		WithUsageRecorder(rec),
	)
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	env.waitFor("pending phrase queued", func() bool { return len(env.pendingTexts()) == 1 })

	appendEntered := make(chan struct{})
	appendRelease := make(chan struct{})
	var appendOnce sync.Once
	env.dialogue.setAppendFn(func(ctx context.Context, texts []string) error {
		appendOnce.Do(func() { close(appendEntered) })
		select {
		case <-appendRelease:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	env.feedSegment(8)
	select {
	case <-appendEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("silence append did not start after old reply drained")
	}
	require.Len(t, env.sink.interruptionsSnapshot(), 1, "no silence event before commit")
	require.Len(t, env.messages(env.convID), 2, "append must happen only before its commit")
	require.Equal(t, domain.VoiceThinking, env.svc.GetVoiceStatus().State)
	close(appendRelease)

	env.waitListeningClean(3)
	interruptions := env.sink.interruptionsSnapshot()
	require.Len(t, interruptions, 2)
	require.Equal(t, domain.InterruptionContinue, interruptions[0].Decision)
	require.Equal(t, "first", interruptions[0].Transcript)
	require.Equal(t, domain.InterruptionSilence, interruptions[1].Decision)
	require.Equal(t, "current", interruptions[1].Transcript)

	messages := env.messages(env.convID)
	require.Equal(t, []string{
		"user:hello",
		"assistant:Long answer.",
		"user:first",
		"user:current",
	}, messageRolesTexts(messages))
	require.Equal(t, statusCancelled, messages[1].Status)
	require.Len(t, env.dialogue.requestSnapshot(), 1, "silence must not start a reply")
	require.Equal(t, [][]string{{"first", "current"}}, env.dialogue.appendRequestSnapshot())
	require.Equal(t, []string{"Long answer."}, ttsTexts(env))
	require.Equal(t, 1, env.output.openCount())
	require.Equal(t, []VoiceTranscriptEvent{
		{Text: "hello"},
		{Text: "first"},
		{Text: "current"},
	}, env.sink.transcriptsSnapshot())

	env.waitFor("stt usage entries", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)) == 3
	})
	entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
	gotIDs := make(map[string]bool, len(entries))
	for _, entry := range entries {
		require.NotEmpty(t, entry.MessageID)
		gotIDs[entry.MessageID] = true
	}
	require.True(t, gotIDs[messages[0].ID])
	require.True(t, gotIDs[messages[2].ID])
	require.True(t, gotIDs[messages[3].ID])
}

func TestBargeInSilenceAppendFailureEmitsNoSilenceEvent(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "be quiet").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterSilence}, nil
	})
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.setAppendErr(errors.New("disk full"))
	rec := &recordingVoiceUsage{}
	env.start(
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
		WithUsageRecorder(rec),
	)
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitStateError(domain.VoiceListening, "failed to save message")
	require.Empty(t, env.sink.interruptionsSnapshot())
	require.Equal(t, []string{"user:hello", "assistant:Long answer."},
		messageRolesTexts(env.messages(env.convID)))
	require.Len(t, env.dialogue.requestSnapshot(), 1)
	require.Equal(t, []string{"Long answer."}, ttsTexts(env))
	require.Len(t, env.sink.transcriptsSnapshot(), 1)

	env.waitFor("stt usage entries", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)) == 2
	})
	entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
	var attributed, unattributed int
	for _, entry := range entries {
		switch entry.MessageID {
		case "":
			unattributed++
		default:
			attributed++
		}
	}
	require.Equal(t, 1, attributed)
	require.Equal(t, 1, unattributed)
}

func TestBargeInSilenceWithMicDisabledReturnsIdle(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "be quiet").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterSilence}, nil
	})
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Long answer.")
	appendEntered := make(chan struct{})
	appendRelease := make(chan struct{})
	var appendOnce sync.Once
	env.dialogue.setAppendFn(func(ctx context.Context, _ []string) error {
		appendOnce.Do(func() { close(appendEntered) })
		select {
		case <-appendRelease:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	select {
	case <-appendEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("silence append did not start")
	}
	env.disableMic()
	env.waitFor("thinking with mic off", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && !ev.MicEnabled
	})
	close(appendRelease)
	final := env.waitLastStateAfter(mark, domain.VoiceIdle, "")
	require.False(t, final.MicEnabled)

	interruptions := env.sink.interruptionsSnapshot()
	require.Len(t, interruptions, 1)
	require.Equal(t, domain.InterruptionSilence, interruptions[0].Decision)
	require.Equal(t, []string{
		"user:hello",
		"assistant:Long answer.",
		"user:be quiet",
	}, messageRolesTexts(env.messages(env.convID)))
	require.Len(t, env.dialogue.requestSnapshot(), 1)
}

func TestBargeInSilenceLeavesTerminalReplyUnchanged(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "be quiet").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterSilence}, nil
	})
	synthStarted := make(chan struct{})
	var synthOnce sync.Once
	env.ttsFactory.setSynthFn(func(ctx context.Context, _ ports.SynthesizeRequest) (ports.AudioClip, error) {
		synthOnce.Do(func() { close(synthStarted) })
		<-ctx.Done()
		return ports.AudioClip{}, ctx.Err()
	})
	env.dialogue.addReply("First reply.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	select {
	case <-synthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("first synthesis did not start")
	}
	env.waitFor("first turn terminal and speaking", func() bool {
		var ok bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			ok = env.svc.turn != nil &&
				env.svc.turn.terminalReceived &&
				env.svc.turn.streamSettled &&
				env.svc.session.State() == domain.VoiceSpeaking
		}))
		return ok
	})

	env.feedSegment(8)
	env.waitListeningClean(2)
	interruptions := env.sink.interruptionsSnapshot()
	require.Len(t, interruptions, 1)
	require.Equal(t, domain.InterruptionSilence, interruptions[0].Decision)
	messages := env.messages(env.convID)
	require.Equal(t, []string{
		"user:hello",
		"assistant:First reply.",
		"user:be quiet",
	}, messageRolesTexts(messages))
	require.Equal(t, statusCompleted, messages[1].Status)
	require.Len(t, env.dialogue.requestSnapshot(), 1)
	states := env.stateNamesAfter(mark)
	require.True(t, containsState(states, domain.VoiceCapturing), states)
	require.True(t, containsState(states, domain.VoiceThinking), states)
}

func TestAcceptedTextAbortsStaleDeferredSilenceAppend(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "be quiet").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterSilence}, nil
	})
	oldStream := newStubbornReplyStream()
	oldStream.send(textReplyStarted("msg_old_silence"))
	oldStream.send(textReplyDelta("msg_old_silence", "Long answer."))
	var sends atomic.Int32
	var appends atomic.Int32
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(context.Context, string, []string, string) (dialogueStream, error) {
			if sends.Add(1) == 1 {
				return oldStream, nil
			}
			return nil, nil
		},
		appendFn: func(context.Context, []string) ([]string, error) {
			appends.Add(1)
			return nil, errors.New("stale silence append must not run")
		},
	}
	oldSynthStarted := make(chan struct{})
	oldSynthCanceled := make(chan struct{})
	newSynthGate := make(chan struct{})
	newSynthStarted := make(chan struct{})
	var oldStartOnce, oldCancelOnce, newStartOnce, newGateOnce sync.Once
	releaseNew := func() { newGateOnce.Do(func() { close(newSynthGate) }) }
	defer releaseNew()
	env.ttsFactory.setSynthFn(func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
		switch req.Text {
		case "Long answer.":
			oldStartOnce.Do(func() { close(oldSynthStarted) })
			<-ctx.Done()
			oldCancelOnce.Do(func() { close(oldSynthCanceled) })
			return ports.AudioClip{}, ctx.Err()
		case "New text.":
			newStartOnce.Do(func() { close(newSynthStarted) })
			select {
			case <-newSynthGate:
				return makeTestClip(), nil
			case <-ctx.Done():
				return ports.AudioClip{}, ctx.Err()
			}
		}
		return makeTestClip(), nil
	})
	rec := &recordingVoiceUsage{}
	env.start(
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
		WithUsageRecorder(rec),
	)
	env.enableMic()

	env.feedSegment(8)
	select {
	case <-oldSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("old synthesis did not start")
	}
	env.feedSegment(8)
	env.waitFor("deferred silence append queued", func() bool {
		var pending int
		require.True(t, env.svc.postWait(context.Background(), func() {
			pending = len(env.svc.pendingSends)
		}))
		return pending == 1
	})

	env.svc.HandleReplyEvent(textReplyStarted("msg_new_text"))
	env.svc.HandleReplyEvent(textReplyDelta("msg_new_text", "New text."))
	select {
	case <-newSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("new text synthesis did not start")
	}
	require.True(t, env.svc.postWait(context.Background(), func() {
		require.Empty(t, env.svc.pendingSends)
	}))

	close(oldStream.release)
	env.waitFor("old stale turn settled", func() bool {
		var gone bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			_, exists := env.svc.turns["msg_old_silence"]
			gone = !exists
		}))
		return gone
	})
	require.Zero(t, appends.Load())
	require.Empty(t, env.sink.interruptionsSnapshot())

	env.svc.HandleReplyEvent(textReplyDone("msg_new_text", "New text."))
	env.svc.HandleReplySettled("msg_new_text", nil)
	releaseNew()
	env.waitListeningClean(1)
	require.Zero(t, appends.Load())
	require.Equal(t, int32(1), sends.Load())
	env.waitFor("stale stt usage released", func() bool {
		entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
		if len(entries) != 2 {
			return false
		}
		for _, entry := range entries {
			if entry.MessageID == "" {
				return true
			}
		}
		return false
	})
}

func TestAcceptedTextCancelsInFlightSilenceAppend(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "be quiet").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterSilence}, nil
	})
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Long answer.")
	synthStarted := make(chan struct{})
	var synthOnce sync.Once
	env.ttsFactory.setSynthFn(func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
		if req.Text == "Long answer." {
			synthOnce.Do(func() { close(synthStarted) })
			<-ctx.Done()
			return ports.AudioClip{}, ctx.Err()
		}
		return makeTestClip(), nil
	})
	appendEntered := make(chan struct{})
	appendCanceled := make(chan struct{})
	var appendOnce, cancelOnce sync.Once
	env.dialogue.setAppendFn(func(ctx context.Context, _ []string) error {
		appendOnce.Do(func() { close(appendEntered) })
		<-ctx.Done()
		cancelOnce.Do(func() { close(appendCanceled) })
		return ctx.Err()
	})
	rec := &recordingVoiceUsage{}
	env.start(
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
		WithUsageRecorder(rec),
	)
	env.enableMic()

	env.feedSegment(8)
	select {
	case <-synthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("old synthesis did not start")
	}
	env.feedSegment(8)
	select {
	case <-appendEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("silence append did not start")
	}

	textMark := env.stateMark()
	env.svc.HandleReplyEvent(textReplyStarted("msg_text_during_silence"))
	env.svc.HandleReplyEvent(textReplyDelta("msg_text_during_silence", "New text."))
	select {
	case <-appendCanceled:
	case <-time.After(3 * time.Second):
		t.Fatal("silence append was not cancelled by accepted text")
	}
	env.waitStateAfter(textMark, domain.VoiceSpeaking, "")
	require.Empty(t, env.sink.interruptionsSnapshot())

	env.svc.HandleReplyEvent(textReplyDone("msg_text_during_silence", "New text."))
	env.svc.HandleReplySettled("msg_text_during_silence", nil)
	env.waitListeningClean(1)
	require.Empty(t, env.sink.interruptionsSnapshot())
	require.Len(t, env.messages(env.convID), 2)
	env.waitFor("stale stt usage released", func() bool {
		entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
		if len(entries) != 2 {
			return false
		}
		for _, entry := range entries {
			if entry.MessageID == "" {
				return true
			}
		}
		return false
	})
}

func TestStopCancelsInFlightSilenceAppend(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "be quiet").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterSilence}, nil
	})
	release := make(chan struct{})
	defer close(release)
	env.dialogue.addBlockingReply(release, "Long answer.")
	appendEntered := make(chan struct{})
	var once sync.Once
	env.dialogue.setAppendFn(func(ctx context.Context, _ []string) error {
		once.Do(func() { close(appendEntered) })
		<-ctx.Done()
		return ctx.Err()
	})
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
	env.feedSegment(8)
	select {
	case <-appendEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("silence append did not start")
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	require.NoError(t, env.svc.Stop(stopCtx))
	require.Empty(t, env.sink.interruptionsSnapshot())
}
