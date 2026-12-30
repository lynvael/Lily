package app

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func playbackVolumes(env *testEnv) []float64 {
	streams, _ := env.output.snapshot()
	var out []float64
	for _, stream := range streams {
		_, volumes, _, _ := stream.snapshot()
		out = append(out, volumes...)
	}
	return out
}

func TestDraftTTSStartDoesNotAbortInputAndDucksPlayback(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.prefs.setDictationDelays(100, 100)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterContinue}, nil
	})
	replyRelease := make(chan struct{})
	env.dialogue.addWaitThenReply(replyRelease, "Long answer.")
	env.dialogue.addReply("After.")
	drainRelease := make(chan struct{})
	env.output.setStreamHook(func(stream *fakePlaybackStream) {
		stream.setDrainFn(func(ctx context.Context) error {
			select {
			case <-drainRelease:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	})
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceThinking)
	env.waitFor("initial reply accepted", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	// Speech onset during thinking sets ducking; playback that starts while
	// the draft is capturing opens ducked and input is not aborted.
	for range 8 {
		env.feedFrame(0.9, nil)
	}
	env.waitDraft("draft speech active", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftCapturing && d.AutoSend
	})
	close(replyRelease)
	env.waitFor("playback opened", func() bool { return env.output.openCount() == 1 })
	env.waitStateAfter(mark, domain.VoiceSpeaking)
	require.Equal(t, domain.DraftCapturing, env.svc.GetVoiceDraft().Status)
	require.Equal(t, 1.0, env.svc.GetVoiceStatus().Volume)

	for range 4 {
		env.feedFrame(0.0, nil)
	}
	interruptions := env.waitInterruptions(1)
	require.Equal(t, domain.InterruptionContinue, interruptions[0].Decision)
	require.Equal(t, "interrupt", interruptions[0].Transcript)
	env.waitDraft("draft idle after continue", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftIdle
	})
	volumes := playbackVolumes(env)
	require.NotEmpty(t, volumes)
	require.Equal(t, 0.25, volumes[0], "playback must open ducked while speech is active")
	require.Equal(t, 1.0, volumes[len(volumes)-1], "continue restores the user volume")
	require.Equal(t, []string{"interrupt"}, env.pendingTexts())

	close(drainRelease)
	env.waitTurnDone(4, 2)
	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Equal(t, []string{"interrupt"}, reqs[1].Texts)
	require.Equal(t, []VoiceTranscriptEvent{{Text: "hello"}, {Text: "interrupt"}}, env.sink.transcriptsSnapshot())
}

func TestDraftFalseStartRestoresDuck(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.prefs.setDictationDelays(100, 100)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "   ").fn)
	release := make(chan struct{})
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking)
	env.waitFor("first request", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitDraft("false start draft idle", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
	volumes := playbackVolumes(env)
	require.GreaterOrEqual(t, len(volumes), 2)
	require.Equal(t, 1.0, volumes[0])
	require.Equal(t, 0.25, volumes[1])
	require.Equal(t, 1.0, volumes[len(volumes)-1])
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)
	require.Empty(t, env.sink.interruptionsSnapshot())
	close(release)
	env.waitTurnDone(2, 1)
}

func TestDraftStaleDecisionAfterNaturalCompletionSendsOnce(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.prefs.setDictationDelays(100, 100)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "next").fn)
	entered := make(chan struct{})
	decisionRelease := make(chan struct{})
	var decisions atomic.Int32
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		decisions.Add(1)
		close(entered)
		<-decisionRelease
		return testArbiterResult{Decision: ports.ArbiterYield}, nil
	})
	replyRelease := make(chan struct{})
	env.dialogue.addWaitThenReply(replyRelease, "First.")
	env.dialogue.addReply("After.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceThinking)
	env.waitFor("first request", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	<-entered
	require.Equal(t, "next", env.arbiter.inputSnapshot()[0].UserPhrase)

	// The reply completes naturally while the decision is pending: the stale
	// decision must not cancel or duplicate the input.
	close(replyRelease)
	env.waitStateAfter(mark, domain.VoiceListening)
	close(decisionRelease)
	env.waitTurnDone(4, 2)
	require.Equal(t, int32(1), decisions.Load())
	require.Empty(t, env.sink.interruptionsSnapshot())
	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Equal(t, []string{"next"}, reqs[1].Texts)
	require.Empty(t, reqs[1].Directive)
	require.Equal(t, []VoiceTranscriptEvent{{Text: "hello"}, {Text: "next"}}, env.sink.transcriptsSnapshot())
}

func TestDraftBargeInFalseDuringActiveResponseBlocksNewSpeech(t *testing.T) {
	t.Run("voice thinking reply", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(false)
		env.prefs.setDictationDelays(100, 100)
		env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "ignored").fn)
		replyRelease := make(chan struct{})
		env.dialogue.addWaitThenReply(replyRelease, "First.")
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
		env.enableMic()
		env.feedSegment(8)
		env.waitState(domain.VoiceThinking)
		env.waitFor("first request", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
		require.True(t, env.svc.postWait(context.Background(), func() {}))

		beforeVAD := env.vadFactory.processedCount()
		beforeSTT := len(env.sttFactory.requestsSnapshot())
		for range 12 {
			require.True(t, env.pushRawFrame())
		}
		time.Sleep(20 * time.Millisecond)
		require.Equal(t, beforeVAD, env.vadFactory.processedCount())
		require.Len(t, env.sttFactory.requestsSnapshot(), beforeSTT)
		require.Empty(t, env.pendingTexts())
		require.Empty(t, env.sink.interruptionsSnapshot())
		require.Equal(t, domain.VoiceThinking, env.svc.GetVoiceStatus().State)

		close(replyRelease)
		env.waitTurnDone(2, 1)
		require.Len(t, env.sttFactory.requestsSnapshot(), beforeSTT)
		require.Len(t, env.dialogue.requestSnapshot(), 1)
		require.Empty(t, env.pendingTexts())
		require.Equal(t, []VoiceTranscriptEvent{{Text: "hello"}}, env.sink.transcriptsSnapshot())
	})

	t.Run("text-origin reply", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(false)
		env.prefs.setDictationDelays(100, 100)
		env.start()
		env.enableMic()
		env.svc.HandleReplyEvent(textReplyStarted("msg_text"))
		require.True(t, env.svc.postWait(context.Background(), func() {}))
		require.True(t, env.svc.hasActiveReply())

		beforeVAD := env.vadFactory.processedCount()
		for range 12 {
			require.True(t, env.pushRawFrame())
		}
		time.Sleep(20 * time.Millisecond)
		require.Equal(t, beforeVAD, env.vadFactory.processedCount())
		require.Empty(t, env.sttFactory.requestsSnapshot())
		require.Empty(t, env.pendingTexts())
		require.Empty(t, env.sink.interruptionsSnapshot())

		env.svc.HandleReplyEvent(textReplyDelta("msg_text", "Hi."))
		env.svc.HandleReplyEvent(textReplyDone("msg_text", "Hi."))
		env.svc.HandleReplySettled("msg_text", nil)
		env.waitListeningClean(0)
		require.Empty(t, env.sttFactory.requestsSnapshot())
		require.Empty(t, env.pendingTexts())
		require.Empty(t, env.sink.transcriptsSnapshot())
	})
}

func TestDraftNewSpeechDoesNotOverwriteRecoverableWithPendingSTT(t *testing.T) {
	t.Run("after fragment error", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setDictationDelays(100, 100)
		firstEntered := make(chan struct{})
		firstRelease := make(chan struct{})
		secondEntered := make(chan struct{})
		secondRelease := make(chan struct{})
		var calls atomic.Int32
		env.sttFactory.setTranscribeFn(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
			switch calls.Add(1) {
			case 1:
				close(firstEntered)
				<-firstRelease
				return ports.Transcript{}, errors.New("stt failed")
			case 2:
				close(secondEntered)
				<-secondRelease
				return ports.Transcript{Text: "second"}, nil
			default:
				return ports.Transcript{Text: "overwritten"}, nil
			}
		})
		env.start()
		env.enableMic()

		env.feedSegment(8)
		<-firstEntered
		env.feedSegment(8)
		env.waitDraft("two fragments pending", func(d VoiceDraftEvent) bool {
			return d.PendingFragments == 2
		})
		close(firstRelease)
		<-secondEntered
		draft := env.waitDraft("recoverable draining", func(d VoiceDraftEvent) bool {
			return d.Status == domain.DraftRecoverable && d.PendingFragments == 1
		})
		require.Equal(t, "transcription failed", draft.Error)
		require.Empty(t, draft.Text)

		env.feedSegment(8)
		env.waitFor("ignored speech processed", func() bool { return env.vadFactory.processedCount() > 0 })
		time.Sleep(20 * time.Millisecond)
		require.Equal(t, int32(2), calls.Load())
		require.Len(t, env.sttFactory.requestsSnapshot(), 2)
		draft = env.svc.GetVoiceDraft()
		require.Equal(t, domain.DraftRecoverable, draft.Status)
		require.Equal(t, 1, draft.PendingFragments)

		close(secondRelease)
		draft = env.waitDraft("drained recoverable", func(d VoiceDraftEvent) bool {
			return d.PendingFragments == 0 && d.Text == "second"
		})
		require.Equal(t, domain.DraftRecoverable, draft.Status)
		require.Equal(t, int32(2), calls.Load())
		require.Len(t, env.sttFactory.requestsSnapshot(), 2)
		require.Empty(t, env.dialogue.requestSnapshot())
	})

	t.Run("after stop and re-enable", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setDictationDelays(100, 100)
		entered := make(chan struct{})
		release := make(chan struct{})
		var calls atomic.Int32
		env.sttFactory.setTranscribeFn(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
			if calls.Add(1) == 1 {
				close(entered)
				<-release
				return ports.Transcript{Text: "one"}, nil
			}
			return ports.Transcript{Text: "overwritten"}, nil
		})
		env.start()
		env.enableMic()
		env.feedSegment(8)
		<-entered
		env.waitDraft("pending one", func(d VoiceDraftEvent) bool { return d.PendingFragments == 1 })
		env.disableMic()
		env.waitDraft("recoverable pending", func(d VoiceDraftEvent) bool {
			return d.Status == domain.DraftRecoverable && d.PendingFragments == 1
		})

		require.NoError(t, env.svc.EnableMic(context.Background()))
		env.waitState(domain.VoiceListening)
		env.feedSegment(8)
		time.Sleep(20 * time.Millisecond)
		require.Equal(t, int32(1), calls.Load())
		require.Len(t, env.sttFactory.requestsSnapshot(), 1)
		require.Equal(t, domain.DraftRecoverable, env.svc.GetVoiceDraft().Status)
		require.Equal(t, 1, env.svc.GetVoiceDraft().PendingFragments)

		close(release)
		draft := env.waitDraft("drained", func(d VoiceDraftEvent) bool {
			return d.PendingFragments == 0 && d.Text == "one"
		})
		require.Equal(t, domain.DraftRecoverable, draft.Status)
		require.Equal(t, int32(1), calls.Load())
		require.Empty(t, env.dialogue.requestSnapshot())
		require.Empty(t, env.sink.transcriptsSnapshot())
	})
}

func TestDraftStopDuringArbitrationRetainsRecoverableText(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.prefs.setDictationDelays(100, 100)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
	entered := make(chan struct{})
	release := make(chan struct{})
	env.arbiter.setDecideFn(func(ctx context.Context, _ testArbiterConfig, _ testArbiterInput) (testArbiterResult, error) {
		close(entered)
		select {
		case <-release:
			return testArbiterResult{Decision: ports.ArbiterYield}, nil
		case <-ctx.Done():
			return testArbiterResult{}, ctx.Err()
		}
	})
	playRelease := make(chan struct{})
	env.dialogue.addBlockingReply(playRelease, "Long answer.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking)
	env.waitFor("first request", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceArbitrating)
	<-entered
	env.disableMic()
	draft := env.waitDraft("recoverable after stop during arbitration", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftRecoverable && d.Text == "wait" && d.PendingFragments == 0
	})
	require.False(t, draft.AutoSend)
	require.True(t, draft.Recoverable)
	close(release)
	close(playRelease)
	env.waitFor("idle clean", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceIdle && !ev.MicEnabled && ev.Error == "" &&
			len(env.sink.transcriptsSnapshot()) == 1
	})
	require.Empty(t, env.sink.interruptionsSnapshot())
	require.Len(t, env.dialogue.requestSnapshot(), 1)
	require.Equal(t, []VoiceTranscriptEvent{{Text: "hello"}}, env.sink.transcriptsSnapshot())
	require.NoError(t, env.svc.DismissVoiceDraft(context.Background()))
	env.waitDraft("idle after dismiss", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
}

func TestTypedTurnPreservesRecoverableDraftDuringDrain(t *testing.T) {
	t.Run("after stop", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setDictationDelays(100, 100)
		entered := make(chan struct{})
		release := make(chan struct{})
		env.sttFactory.setTranscribeFn(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
			close(entered)
			select {
			case <-release:
				return ports.Transcript{Text: "preserved"}, nil
			case <-ctx.Done():
				return ports.Transcript{}, ctx.Err()
			}
		})
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
		env.enableMic()
		env.feedSegment(8)
		<-entered
		env.disableMic()
		env.waitDraft("recoverable pending", func(d VoiceDraftEvent) bool {
			return d.Status == domain.DraftRecoverable && d.PendingFragments == 1
		})

		mark := env.stateMark()
		env.svc.HandleReplyEvent(textReplyStarted("msg_typed"))
		env.svc.HandleReplyEvent(textReplyDelta("msg_typed", "Hi."))
		env.waitStateAfter(mark, domain.VoiceSpeaking)
		draft := env.svc.GetVoiceDraft()
		require.Equal(t, domain.DraftRecoverable, draft.Status)
		require.Equal(t, 1, draft.PendingFragments)
		require.Len(t, env.sttFactory.requestsSnapshot(), 1)

		close(release)
		draft = env.waitDraft("drained preserved", func(d VoiceDraftEvent) bool {
			return d.Status == domain.DraftRecoverable && d.PendingFragments == 0 && d.Text == "preserved"
		})
		require.True(t, draft.Recoverable)
		env.svc.HandleReplyEvent(textReplyDone("msg_typed", "Hi."))
		env.svc.HandleReplySettled("msg_typed", nil)
		env.waitFor("typed reply finished idle", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceIdle && ev.Error == ""
		})
		require.Contains(t, ttsTexts(env), "Hi.")
		require.Empty(t, env.dialogue.requestSnapshot())
		require.Empty(t, env.sink.transcriptsSnapshot())
		require.Empty(t, env.pendingTexts())
		require.Empty(t, env.sink.interruptionsSnapshot())
		require.Equal(t, domain.DraftRecoverable, env.svc.GetVoiceDraft().Status)
		require.NoError(t, env.svc.DismissVoiceDraft(context.Background()))
		env.waitDraft("idle after dismiss", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
	})

	t.Run("after fragment error", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setDictationDelays(100, 100)
		firstEntered := make(chan struct{})
		firstRelease := make(chan struct{})
		secondEntered := make(chan struct{})
		secondRelease := make(chan struct{})
		var calls atomic.Int32
		env.sttFactory.setTranscribeFn(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
			switch calls.Add(1) {
			case 1:
				close(firstEntered)
				<-firstRelease
				return ports.Transcript{}, errors.New("stt failed")
			case 2:
				close(secondEntered)
				<-secondRelease
				return ports.Transcript{Text: "second"}, nil
			default:
				return ports.Transcript{Text: "unexpected"}, nil
			}
		})
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
		env.enableMic()
		env.feedSegment(8)
		<-firstEntered
		env.feedSegment(8)
		env.waitDraft("two pending", func(d VoiceDraftEvent) bool { return d.PendingFragments == 2 })
		close(firstRelease)
		<-secondEntered
		env.waitDraft("recoverable draining", func(d VoiceDraftEvent) bool {
			return d.Status == domain.DraftRecoverable && d.PendingFragments == 1
		})

		mark := env.stateMark()
		env.svc.HandleReplyEvent(textReplyStarted("msg_typed_error"))
		env.svc.HandleReplyEvent(textReplyDelta("msg_typed_error", "Typed."))
		env.waitStateAfter(mark, domain.VoiceSpeaking)
		draft := env.svc.GetVoiceDraft()
		require.Equal(t, domain.DraftRecoverable, draft.Status)
		require.Equal(t, 1, draft.PendingFragments)
		require.Equal(t, "transcription failed", draft.Error)

		close(secondRelease)
		draft = env.waitDraft("drained second", func(d VoiceDraftEvent) bool {
			return d.Status == domain.DraftRecoverable && d.PendingFragments == 0 && d.Text == "second"
		})
		require.True(t, draft.Recoverable)
		env.svc.HandleReplyEvent(textReplyDone("msg_typed_error", "Typed."))
		env.svc.HandleReplySettled("msg_typed_error", nil)
		env.waitFor("typed reply finished listening", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceListening && ev.Error == ""
		})
		require.Contains(t, ttsTexts(env), "Typed.")
		require.Len(t, env.sttFactory.requestsSnapshot(), 2)
		require.Empty(t, env.dialogue.requestSnapshot())
		require.Empty(t, env.sink.transcriptsSnapshot())
		require.Equal(t, domain.DraftRecoverable, env.svc.GetVoiceDraft().Status)
		require.NoError(t, env.svc.DismissVoiceDraft(context.Background()))
		env.waitDraft("idle after dismiss", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
	})
}
