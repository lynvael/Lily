package app

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func textReplyStarted(id string) ports.DialogueEvent {
	return ports.DialogueEvent{
		Kind:      ports.DialogueStarted,
		MessageID: id,
		Speech:    &ports.DialogueSpeech{Signal: ports.SpeechSignalFirstRound, Round: 1},
	}
}

func textReplyDelta(id, delta string) ports.DialogueEvent {
	return ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: id, Delta: delta}
}

func textReplyDone(id, text string) ports.DialogueEvent {
	return ports.DialogueEvent{
		Kind:      ports.DialogueDone,
		MessageID: id,
		Text:      text,
		Speech: &ports.DialogueSpeech{
			Signal:          ports.SpeechSignalFinal,
			Round:           1,
			FinalText:       text,
			AlreadyStreamed: true,
		},
	}
}

func ttsTexts(env *testEnv) []string {
	reqs := env.ttsFactory.requestsSnapshot()
	out := make([]string, 0, len(reqs))
	for _, req := range reqs {
		out = append(out, req.Text)
	}
	return out
}

func makeTestClip() ports.AudioClip {
	return ports.AudioClip{Samples: []float32{0.25, -0.25}, SampleRate: 24000, Channels: 1}
}

func TestAcceptedTextDuringCaptureStartsSpeechAndResetsVAD(t *testing.T) {
	env := newTestEnv(t)
	synthStarted := make(chan struct{})
	synthGate := make(chan struct{})
	var startedOnce, gateOnce sync.Once
	releaseSynth := func() { gateOnce.Do(func() { close(synthGate) }) }
	defer releaseSynth()
	env.ttsFactory.setSynthFn(func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
		if req.Text == "Hello." {
			startedOnce.Do(func() { close(synthStarted) })
			select {
			case <-synthGate:
			case <-ctx.Done():
				return ports.AudioClip{}, ctx.Err()
			}
		}
		return makeTestClip(), nil
	})
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	env.feedFrame(0.9, nil)
	env.waitState(domain.VoiceCapturing)
	resetsBefore := env.vadFactory.resetCount()
	mark := env.stateMark()

	env.svc.HandleReplyEvent(textReplyStarted("msg_text_capture"))
	env.svc.HandleReplyEvent(textReplyDelta("msg_text_capture", "Hello."))
	env.waitStateAfter(mark, domain.VoiceListening, "")
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	select {
	case <-synthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("text reply synthesis did not start")
	}
	require.Greater(t, env.vadFactory.resetCount(), resetsBefore)
	env.svc.HandleReplyEvent(textReplyDone("msg_text_capture", "Hello."))
	env.svc.HandleReplySettled("msg_text_capture", nil)
	env.waitPlaybackID("msg_text_capture")
	releaseSynth()
	env.waitListeningClean(0)

	require.Equal(t, []string{"Hello."}, ttsTexts(env))
	require.Empty(t, env.sttFactory.requestsSnapshot())
	require.Empty(t, env.dialogue.requestSnapshot())
	require.Empty(t, env.sink.transcriptsSnapshot())
	for _, ev := range env.statesAfter(mark) {
		require.Empty(t, ev.Error)
	}
	require.Equal(t, 1, env.output.openCount())
	require.True(t, env.svc.GetVoiceStatus().MicEnabled)
}

func TestAcceptedTextDuringTranscribingDropsLateSTT(t *testing.T) {
	env := newTestEnv(t)
	sttEntered := make(chan struct{})
	lateRelease := make(chan struct{})
	var sttOnce sync.Once
	env.sttFactory.setTranscribeFn(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		sttOnce.Do(func() { close(sttEntered) })
		<-lateRelease
		return ports.Transcript{Text: "late voice"}, nil
	})
	synthStarted := make(chan struct{})
	synthGate := make(chan struct{})
	var startedOnce, gateOnce sync.Once
	releaseSynth := func() { gateOnce.Do(func() { close(synthGate) }) }
	defer releaseSynth()
	env.ttsFactory.setSynthFn(func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
		if req.Text == "Hello." {
			startedOnce.Do(func() { close(synthStarted) })
			select {
			case <-synthGate:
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
	env.waitState(domain.VoiceTranscribing)
	select {
	case <-sttEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("stt did not start")
	}
	var staleAttempt *captureAttempt
	require.True(t, env.svc.postWait(context.Background(), func() { staleAttempt = env.svc.attempt }))
	require.NotNil(t, staleAttempt)

	mark := env.stateMark()
	env.svc.HandleReplyEvent(textReplyStarted("msg_text_stt"))
	env.svc.HandleReplyEvent(textReplyDelta("msg_text_stt", "Hello."))
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	select {
	case <-synthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("text reply synthesis did not start")
	}
	require.True(t, env.svc.postWait(context.Background(), func() { require.Nil(t, env.svc.attempt) }))

	// A late callback for the aborted STT attempt must be inert even while
	// the new text reply is speaking.
	tr, err := domain.NewTranscript("late voice", "")
	require.NoError(t, err)
	require.True(t, env.svc.postWait(context.Background(), func() {
		env.svc.completeSTT(staleAttempt, sttResult{transcript: tr}, nil)
	}))
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)
	require.Equal(t, "msg_text_stt", env.svc.GetVoiceStatus().PlaybackMessageID)
	require.Empty(t, env.dialogue.requestSnapshot())
	require.Empty(t, env.sink.transcriptsSnapshot())

	env.svc.HandleReplyEvent(textReplyDone("msg_text_stt", "Hello."))
	env.svc.HandleReplySettled("msg_text_stt", nil)
	close(lateRelease)
	env.waitFor("late stt completion recorded", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)) == 1
	})
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)
	require.Equal(t, "msg_text_stt", env.svc.GetVoiceStatus().PlaybackMessageID)
	require.Empty(t, env.dialogue.requestSnapshot())
	require.Empty(t, env.sink.transcriptsSnapshot())

	releaseSynth()
	env.waitListeningClean(0)
	require.Equal(t, []string{"Hello."}, ttsTexts(env))
	require.Empty(t, env.sink.interruptionsSnapshot())
	for _, ev := range env.statesAfter(mark) {
		require.Empty(t, ev.Error)
	}
}

func TestAcceptedTextDuringBargeInCaptureStopsResidualSpeech(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	oldSynthStarted := make(chan struct{})
	oldSynthCanceled := make(chan struct{})
	newSynthGate := make(chan struct{})
	newSynthStarted := make(chan struct{})
	var oldStartedOnce, oldCancelOnce, newStartedOnce, newGateOnce sync.Once
	releaseNew := func() { newGateOnce.Do(func() { close(newSynthGate) }) }
	defer releaseNew()
	env.ttsFactory.setSynthFn(func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
		switch req.Text {
		case "Old phrase.":
			oldStartedOnce.Do(func() { close(oldSynthStarted) })
			<-ctx.Done()
			oldCancelOnce.Do(func() { close(oldSynthCanceled) })
			return ports.AudioClip{}, ctx.Err()
		case "New text.":
			newStartedOnce.Do(func() { close(newSynthStarted) })
			select {
			case <-newSynthGate:
			case <-ctx.Done():
				return ports.AudioClip{}, ctx.Err()
			}
		}
		return makeTestClip(), nil
	})
	env.dialogue.addReply("Old phrase.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	env.feedSegment(8)
	env.waitFor("old turn terminal and speaking", func() bool {
		var ok bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			ok = env.svc.turn != nil &&
				env.svc.turn.terminalReceived &&
				env.svc.turn.streamSettled &&
				env.svc.session.State() == domain.VoiceSpeaking
		}))
		return ok
	})
	select {
	case <-oldSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("old synthesis did not start")
	}
	oldMessages := env.messages(env.convID)
	require.Len(t, oldMessages, 2)
	oldReplyID := oldMessages[1].ID

	mark := env.stateMark()
	env.feedFrame(0.9, nil)
	env.waitStateAfter(mark, domain.VoiceCapturing, "")
	resetsBefore := env.vadFactory.resetCount()

	textMark := env.stateMark()
	env.svc.HandleReplyEvent(textReplyStarted("msg_text_barge_capture"))
	env.svc.HandleReplyEvent(textReplyDelta("msg_text_barge_capture", "New text."))
	env.waitStateAfter(textMark, domain.VoiceSpeaking, "")
	select {
	case <-oldSynthCanceled:
	case <-time.After(3 * time.Second):
		t.Fatal("old residual synthesis was not canceled")
	}
	select {
	case <-newSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("new text synthesis did not start")
	}
	require.Greater(t, env.vadFactory.resetCount(), resetsBefore)
	require.Equal(t, "msg_text_barge_capture", env.svc.GetVoiceStatus().PlaybackMessageID)

	env.svc.HandleReplyEvent(textReplyDone("msg_text_barge_capture", "New text."))
	env.svc.HandleReplySettled("msg_text_barge_capture", nil)
	releaseNew()
	env.waitListeningClean(1)

	require.Equal(t, []string{"Old phrase.", "New text."}, ttsTexts(env))
	require.Equal(t, oldReplyID, env.messages(env.convID)[1].ID)
	require.Equal(t, statusCompleted, env.messages(env.convID)[1].Status)
	require.Len(t, env.dialogue.requestSnapshot(), 1)
	require.Empty(t, env.sttFactory.requestsSnapshot()[1:])
	require.Len(t, env.sttFactory.requestsSnapshot(), 1)
	require.Empty(t, env.sink.interruptionsSnapshot())
	for _, ev := range env.statesAfter(mark) {
		require.Empty(t, ev.Error)
	}
}

func TestAcceptedTextDuringBargeInTranscribingDropsLateSTT(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	var calls atomic.Int32
	secondEntered := make(chan struct{})
	lateRelease := make(chan struct{})
	var enteredOnce sync.Once
	env.sttFactory.setTranscribeFn(func(_ context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
		if calls.Add(1) == 1 {
			return ports.Transcript{Text: "hello"}, nil
		}
		enteredOnce.Do(func() { close(secondEntered) })
		<-lateRelease
		return ports.Transcript{Text: "late voice"}, nil
	})
	oldSynthStarted := make(chan struct{})
	newSynthGate := make(chan struct{})
	newSynthStarted := make(chan struct{})
	var oldOnce, newOnce, gateOnce sync.Once
	releaseNew := func() { gateOnce.Do(func() { close(newSynthGate) }) }
	defer releaseNew()
	env.ttsFactory.setSynthFn(func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
		switch req.Text {
		case "Old phrase.":
			oldOnce.Do(func() { close(oldSynthStarted) })
			<-ctx.Done()
			return ports.AudioClip{}, ctx.Err()
		case "New text.":
			newOnce.Do(func() { close(newSynthStarted) })
			select {
			case <-newSynthGate:
			case <-ctx.Done():
				return ports.AudioClip{}, ctx.Err()
			}
		}
		return makeTestClip(), nil
	})
	rec := &recordingVoiceUsage{}
	env.dialogue.addReply("Old phrase.")
	env.start(
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
		WithUsageRecorder(rec),
	)
	env.enableMic()

	env.feedSegment(8)
	env.waitFor("old turn terminal and speaking", func() bool {
		var ok bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			ok = env.svc.turn != nil &&
				env.svc.turn.terminalReceived &&
				env.svc.turn.streamSettled &&
				env.svc.session.State() == domain.VoiceSpeaking
		}))
		return ok
	})
	select {
	case <-oldSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("old synthesis did not start")
	}

	bargeMark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(bargeMark, domain.VoiceTranscribing, "")
	select {
	case <-secondEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("barge-in stt did not start")
	}
	var staleAttempt *captureAttempt
	require.True(t, env.svc.postWait(context.Background(), func() { staleAttempt = env.svc.attempt }))
	require.NotNil(t, staleAttempt)

	textMark := env.stateMark()
	env.svc.HandleReplyEvent(textReplyStarted("msg_text_barge_stt"))
	env.svc.HandleReplyEvent(textReplyDelta("msg_text_barge_stt", "New text."))
	env.waitStateAfter(textMark, domain.VoiceSpeaking, "")
	select {
	case <-newSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("new text synthesis did not start")
	}

	tr, err := domain.NewTranscript("late voice", "")
	require.NoError(t, err)
	require.True(t, env.svc.postWait(context.Background(), func() {
		env.svc.completeSTT(staleAttempt, sttResult{transcript: tr}, nil)
	}))
	close(lateRelease)
	env.waitFor("late stt usage recorded", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)) == 2
	})
	env.svc.HandleReplyEvent(textReplyDone("msg_text_barge_stt", "New text."))
	env.svc.HandleReplySettled("msg_text_barge_stt", nil)
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)
	require.Equal(t, "msg_text_barge_stt", env.svc.GetVoiceStatus().PlaybackMessageID)
	require.Empty(t, env.dialogue.requestSnapshot()[1:])
	require.Len(t, env.dialogue.requestSnapshot(), 1)
	require.Len(t, env.sink.transcriptsSnapshot(), 1)

	releaseNew()
	env.waitListeningClean(1)
	require.Equal(t, []string{"Old phrase.", "New text."}, ttsTexts(env))
	require.Len(t, env.messages(env.convID), 2)
	require.Equal(t, statusCompleted, env.messages(env.convID)[1].Status)
	require.Empty(t, env.sink.interruptionsSnapshot())
	for _, ev := range env.statesAfter(textMark) {
		require.Empty(t, ev.Error)
	}
}

func TestAcceptedTextDuringBargeInArbitrationAbortsStaleAttempt(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
	arbiterEntered := make(chan struct{})
	arbiterRelease := make(chan struct{})
	var arbiterOnce, releaseOnce sync.Once
	releaseArbiter := func() { releaseOnce.Do(func() { close(arbiterRelease) }) }
	defer releaseArbiter()
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		arbiterOnce.Do(func() { close(arbiterEntered) })
		<-arbiterRelease
		return testArbiterResult{Decision: ports.ArbiterYield}, nil
	})
	oldSynthStarted := make(chan struct{})
	newSynthGate := make(chan struct{})
	newSynthStarted := make(chan struct{})
	var oldOnce, newOnce, gateOnce sync.Once
	releaseNew := func() { gateOnce.Do(func() { close(newSynthGate) }) }
	defer releaseNew()
	env.ttsFactory.setSynthFn(func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
		switch req.Text {
		case "Old phrase.":
			oldOnce.Do(func() { close(oldSynthStarted) })
			<-ctx.Done()
			return ports.AudioClip{}, ctx.Err()
		case "New text.":
			newOnce.Do(func() { close(newSynthStarted) })
			select {
			case <-newSynthGate:
			case <-ctx.Done():
				return ports.AudioClip{}, ctx.Err()
			}
		}
		return makeTestClip(), nil
	})
	env.dialogue.addReply("Old phrase.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	env.feedSegment(8)
	env.waitFor("old turn terminal and speaking", func() bool {
		var ok bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			ok = env.svc.turn != nil &&
				env.svc.turn.terminalReceived &&
				env.svc.turn.streamSettled &&
				env.svc.session.State() == domain.VoiceSpeaking
		}))
		return ok
	})
	select {
	case <-oldSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("old synthesis did not start")
	}

	arbMark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(arbMark, domain.VoiceArbitrating, "")
	select {
	case <-arbiterEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("arbiter did not start")
	}
	var staleAttempt *captureAttempt
	require.True(t, env.svc.postWait(context.Background(), func() { staleAttempt = env.svc.attempt }))
	require.NotNil(t, staleAttempt)
	staleResult := ports.InterruptionResult{
		Decision:  ports.ArbiterYield,
		Attempted: true,
		ProfileID: "decision-1",
	}

	textMark := env.stateMark()
	env.svc.HandleReplyEvent(textReplyStarted("msg_text_arbiter"))
	env.svc.HandleReplyEvent(textReplyDelta("msg_text_arbiter", "New text."))
	env.waitStateAfter(textMark, domain.VoiceSpeaking, "")
	select {
	case <-newSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("new text synthesis did not start")
	}
	require.True(t, env.svc.postWait(context.Background(), func() {
		require.Nil(t, env.svc.attempt)
		env.svc.completeArbiter(staleAttempt, staleResult)
	}))
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)
	require.Equal(t, "msg_text_arbiter", env.svc.GetVoiceStatus().PlaybackMessageID)
	require.Empty(t, env.sink.interruptionsSnapshot())
	require.Len(t, env.dialogue.requestSnapshot(), 1)
	require.Empty(t, env.dialogue.requestSnapshot()[1:])

	env.svc.HandleReplyEvent(textReplyDone("msg_text_arbiter", "New text."))
	env.svc.HandleReplySettled("msg_text_arbiter", nil)
	releaseNew()
	env.waitListeningClean(1)
	require.Equal(t, []string{"Old phrase.", "New text."}, ttsTexts(env))
	require.Len(t, env.messages(env.convID), 2)
	require.Equal(t, statusCompleted, env.messages(env.convID)[1].Status)

	releaseArbiter()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	require.NoError(t, env.svc.Stop(ctx))
	require.Empty(t, env.sink.interruptionsSnapshot())
	require.Len(t, env.dialogue.requestSnapshot(), 1)
}

func TestAcceptedTextDuringActiveReplyIsIgnored(t *testing.T) {
	env := newTestEnv(t)
	release := make(chan struct{})
	env.dialogue.addBlockingReply(release, "Old answer.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	env.waitFor("old reply speaking", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceSpeaking
	})
	oldMessages := env.messages(env.convID)
	require.Len(t, oldMessages, 2)
	oldID := oldMessages[1].ID

	env.svc.HandleReplyEvent(textReplyStarted("msg_text_rejected"))
	env.svc.HandleReplyEvent(textReplyDelta("msg_text_rejected", "New text."))
	env.svc.HandleReplyEvent(textReplyDone("msg_text_rejected", "New text."))
	env.svc.HandleReplySettled("msg_text_rejected", nil)
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)
	require.Equal(t, oldID, env.svc.GetVoiceStatus().PlaybackMessageID)
	require.Equal(t, []string{"Old answer."}, ttsTexts(env))
	require.Len(t, env.dialogue.requestSnapshot(), 1)

	close(release)
	env.waitListeningClean(1)
	require.Equal(t, []string{"Old answer."}, ttsTexts(env))
	require.Len(t, env.dialogue.requestSnapshot(), 1)
	require.Equal(t, statusCompleted, env.messages(env.convID)[1].Status)
}

func TestAcceptedTextAfterTerminalBeforeSettlementInterruptsResidualSpeech(t *testing.T) {
	env := newTestEnv(t)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	oldStream := newControlledReplyStream()
	oldStream.send(textReplyStarted("msg_old_terminal"))
	oldStream.send(textReplyDelta("msg_old_terminal", "Old answer."))
	oldStream.send(textReplyDone("msg_old_terminal", "Old answer."))
	var sent atomic.Int32
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(context.Context, string, []string, string) (dialogueStream, error) {
			if sent.Add(1) == 1 {
				return oldStream, nil
			}
			return nil, nil
		},
	}
	oldSynthStarted := make(chan struct{})
	oldSynthCanceled := make(chan struct{})
	newSynthGate := make(chan struct{})
	newSynthStarted := make(chan struct{})
	var oldStartedOnce, oldCancelOnce, newStartedOnce, newGateOnce sync.Once
	releaseNew := func() { newGateOnce.Do(func() { close(newSynthGate) }) }
	defer releaseNew()
	env.ttsFactory.setSynthFn(func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
		switch req.Text {
		case "Old answer.":
			oldStartedOnce.Do(func() { close(oldSynthStarted) })
			<-ctx.Done()
			oldCancelOnce.Do(func() { close(oldSynthCanceled) })
			return ports.AudioClip{}, ctx.Err()
		case "New text.":
			newStartedOnce.Do(func() { close(newSynthStarted) })
			select {
			case <-newSynthGate:
			case <-ctx.Done():
				return ports.AudioClip{}, ctx.Err()
			}
		}
		return makeTestClip(), nil
	})
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	env.waitFor("old turn terminal without settlement", func() bool {
		var ok bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			ok = env.svc.turn != nil &&
				env.svc.turn.terminalReceived &&
				!env.svc.turn.streamSettled &&
				env.svc.session.State() == domain.VoiceSpeaking
		}))
		return ok
	})
	select {
	case <-oldSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("old synthesis did not start")
	}

	env.svc.HandleReplyEvent(textReplyStarted("msg_new_text"))
	env.svc.HandleReplyEvent(textReplyDelta("msg_new_text", "New text."))
	select {
	case <-oldSynthCanceled:
	case <-time.After(3 * time.Second):
		t.Fatal("old residual synthesis was not canceled")
	}
	select {
	case <-newSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("new text synthesis did not start")
	}
	require.Equal(t, "msg_new_text", env.svc.GetVoiceStatus().PlaybackMessageID)

	// Stale completion/cancel events and playback stops for the old reply must
	// not settle or cancel the new text reply.
	env.svc.HandleReplyEvent(ports.DialogueEvent{Kind: ports.DialogueCancelled, MessageID: "msg_old_terminal"})
	env.svc.HandleReplySettled("msg_old_terminal", errors.New("stale old stream"))
	require.NoError(t, env.svc.StopPlayback(context.Background(), "msg_old_terminal"))
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)
	require.Equal(t, "msg_new_text", env.svc.GetVoiceStatus().PlaybackMessageID)

	env.svc.HandleReplyEvent(textReplyDone("msg_new_text", "New text."))
	env.svc.HandleReplySettled("msg_new_text", nil)
	releaseNew()
	env.waitListeningClean(1)
	require.NoError(t, oldStream.Close())

	require.Equal(t, []string{"Old answer.", "New text."}, ttsTexts(env))
	last, ok := env.sink.lastState()
	require.True(t, ok)
	require.Empty(t, last.Error)
	require.Equal(t, int32(1), sent.Load())
}

func TestAcceptedTextWithSuppressedSpeechStillAbortsCapture(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setLilyVoiceEnabled(false, nil)
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedFrame(0.9, nil)
	env.waitState(domain.VoiceCapturing)
	resetsBefore := env.vadFactory.resetCount()

	env.svc.HandleReplyEvent(textReplyStarted("msg_text_silent"))
	env.svc.HandleReplyEvent(textReplyDelta("msg_text_silent", "Hello."))
	env.svc.HandleReplyEvent(textReplyDone("msg_text_silent", "Hello."))
	env.svc.HandleReplySettled("msg_text_silent", nil)
	env.waitFor("silent text turn completed", func() bool {
		var done bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			done = env.svc.turn == nil && env.svc.session.State() == domain.VoiceListening
		}))
		return done
	})

	require.Greater(t, env.vadFactory.resetCount(), resetsBefore)
	require.Empty(t, env.ttsFactory.buildSnapshot())
	require.Empty(t, env.ttsFactory.requestsSnapshot())
	require.Empty(t, env.sttFactory.requestsSnapshot())
	require.Zero(t, env.output.openCount())
	require.True(t, env.svc.GetVoiceStatus().MicEnabled)
	require.Equal(t, domain.VoiceListening, env.svc.GetVoiceStatus().State)
}

type stubbornReplyStream struct {
	events  chan replyOrErr
	release chan struct{}
}

func newStubbornReplyStream() *stubbornReplyStream {
	return &stubbornReplyStream{
		events:  make(chan replyOrErr, 8),
		release: make(chan struct{}),
	}
}

func (s *stubbornReplyStream) send(event ports.DialogueEvent) {
	s.events <- replyOrErr{event: event}
}

func (s *stubbornReplyStream) Recv() (ports.DialogueEvent, error) {
	select {
	case item := <-s.events:
		return item.event, item.err
	case <-s.release:
		return ports.DialogueEvent{}, io.EOF
	}
}

func (s *stubbornReplyStream) Close() error { return nil }

func TestAcceptedTextAbortsStaleDeferredVoiceSend(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "next").fn)
	oldStream := newStubbornReplyStream()
	oldStream.send(textReplyStarted("msg_old_voice"))
	oldStream.send(textReplyDelta("msg_old_voice", "Long answer."))
	var sends atomic.Int32
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(context.Context, string, []string, string) (dialogueStream, error) {
			if sends.Add(1) == 1 {
				return oldStream, nil
			}
			return nil, nil
		},
	}
	oldSynthStarted := make(chan struct{})
	newSynthGate := make(chan struct{})
	newSynthStarted := make(chan struct{})
	var oldOnce, newOnce, gateOnce sync.Once
	releaseNew := func() { gateOnce.Do(func() { close(newSynthGate) }) }
	defer releaseNew()
	env.ttsFactory.setSynthFn(func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
		switch req.Text {
		case "Long answer.":
			oldOnce.Do(func() { close(oldSynthStarted) })
			<-ctx.Done()
			return ports.AudioClip{}, ctx.Err()
		case "New text.":
			newOnce.Do(func() { close(newSynthStarted) })
			select {
			case <-newSynthGate:
			case <-ctx.Done():
				return ports.AudioClip{}, ctx.Err()
			}
		}
		return makeTestClip(), nil
	})
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	env.feedSegment(8)
	select {
	case <-oldSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("old synthesis did not start")
	}
	// Barge-in yield cancels the old reply and leaves the voice send waiting
	// for the old stream to settle.
	env.feedSegment(8)
	env.waitFor("deferred voice send queued", func() bool {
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
	require.Equal(t, int32(1), sends.Load())

	// The old stream settles late; the aborted deferred voice send must not
	// run and must not disturb the new text reply.
	close(oldStream.release)
	env.waitFor("old stale turn settled", func() bool {
		var gone bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			_, exists := env.svc.turns["msg_old_voice"]
			gone = !exists
		}))
		return gone
	})
	require.Equal(t, int32(1), sends.Load())
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)
	require.Equal(t, "msg_new_text", env.svc.GetVoiceStatus().PlaybackMessageID)
	require.Len(t, env.sink.transcriptsSnapshot(), 1)

	env.svc.HandleReplyEvent(textReplyDone("msg_new_text", "New text."))
	env.svc.HandleReplySettled("msg_new_text", nil)
	releaseNew()
	env.waitListeningClean(1)
	require.Equal(t, []string{"Long answer.", "New text."}, ttsTexts(env))
	require.Equal(t, int32(1), sends.Load())
	interruptions := env.sink.interruptionsSnapshot()
	require.Len(t, interruptions, 1)
	require.Equal(t, domain.InterruptionYield, interruptions[0].Decision)
	require.Equal(t, "next", interruptions[0].Transcript)
}

func TestAcceptedTextDropsQueuedBargeInContinuePhrase(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "queued").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterContinue}, nil
	})
	oldSynthStarted := make(chan struct{})
	var oldOnce sync.Once
	env.ttsFactory.setSynthFn(func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
		if req.Text == "Old phrase." {
			oldOnce.Do(func() { close(oldSynthStarted) })
			<-ctx.Done()
			return ports.AudioClip{}, ctx.Err()
		}
		return makeTestClip(), nil
	})
	env.dialogue.addReply("Old phrase.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	select {
	case <-oldSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("old synthesis did not start")
	}
	env.waitFor("old turn terminal and speaking", func() bool {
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
	env.waitInterruptions(1)
	env.waitFor("continue queued pending phrase", func() bool {
		var pending int
		require.True(t, env.svc.postWait(context.Background(), func() {
			pending = len(env.svc.pending)
		}))
		return pending == 1
	})

	env.svc.HandleReplyEvent(textReplyStarted("msg_text_after_continue"))
	env.svc.HandleReplyEvent(textReplyDelta("msg_text_after_continue", "New text."))
	env.svc.HandleReplyEvent(textReplyDone("msg_text_after_continue", "New text."))
	env.svc.HandleReplySettled("msg_text_after_continue", nil)
	env.waitFor("new text synthesized", func() bool {
		for _, text := range ttsTexts(env) {
			if text == "New text." {
				return true
			}
		}
		return false
	})
	env.waitFor("new text turn completed", func() bool {
		var done bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			done = env.svc.turn == nil && env.svc.session.State() == domain.VoiceListening
			if done {
				require.Empty(t, env.svc.pending)
			}
		}))
		return done
	})
	env.waitListeningClean(1)

	require.Equal(t, []string{"Old phrase.", "New text."}, ttsTexts(env))
	require.Len(t, env.dialogue.requestSnapshot(), 1)
	require.Len(t, env.sink.transcriptsSnapshot(), 1)
	require.Equal(t, "hello", env.sink.transcriptsSnapshot()[0].Text)
}
