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

func TestDraftRecoverableNotSupersededUntilDismissed(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setDictationDelays(100, 500)
	env.sttFactory.setTranscribeFn(newTranscriptScript("first", "second").fn)
	env.start()
	env.enableMic()
	env.feedSegment(8)
	draft := env.waitDraft("first text", func(d VoiceDraftEvent) bool { return d.Text == "first" })
	require.Equal(t, domain.DraftCapturing, draft.Status)
	env.disableMic()
	draft = env.waitDraft("recoverable drained", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftRecoverable && d.PendingFragments == 0 && d.Text == "first"
	})
	require.Equal(t, domain.DraftRecoverable, draft.Status)

	// Re-enable and speak: neither onset nor segment submission may supersede
	// a drained recoverable draft.
	require.NoError(t, env.svc.EnableMic(context.Background()))
	env.waitState(domain.VoiceListening)
	env.feedSegment(8)
	time.Sleep(20 * time.Millisecond)
	draft = env.svc.GetVoiceDraft()
	require.Equal(t, domain.DraftRecoverable, draft.Status)
	require.Equal(t, "first", draft.Text)
	require.Zero(t, draft.PendingFragments)
	require.Len(t, env.sttFactory.requestsSnapshot(), 1)
	require.Equal(t, domain.VoiceListening, env.svc.GetVoiceStatus().State)
	require.Empty(t, env.dialogue.requestSnapshot())

	require.NoError(t, env.svc.DismissVoiceDraft(context.Background()))
	env.waitDraft("idle after dismiss", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
	env.feedSegment(8)
	draft = env.waitDraft("new draft after dismiss", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftCapturing && d.Text == "second"
	})
	require.True(t, draft.AutoSend)
	require.Len(t, env.sttFactory.requestsSnapshot(), 2)
}

func TestDraftOverflowRestoresDuckSettlesAndDismisses(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.prefs.setDictationDelays(100, 100)
	entered := make(chan struct{})
	sttRelease := make(chan struct{})
	var calls atomic.Int32
	env.sttFactory.setTranscribeFn(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
		if calls.Add(1) == 1 {
			return ports.Transcript{Text: "hello"}, nil
		}
		select {
		case <-entered:
		default:
			close(entered)
		}
		select {
		case <-sttRelease:
			return ports.Transcript{Text: "frag"}, nil
		case <-ctx.Done():
			return ports.Transcript{}, ctx.Err()
		}
	})
	replyRelease := make(chan struct{})
	env.dialogue.addBlockingReply(replyRelease, "Long answer.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking)
	env.waitFor("first request", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
	env.waitFor("playback open", func() bool { return env.output.openCount() == 1 })
	env.prefs.setDictationDelays(100, 10000)

	for range maxDraftFragments + 1 {
		env.feedSegment(8)
	}
	draft := env.waitDraft("overflow recoverable", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftRecoverable && d.Error == draftTooManyFragments
	})
	require.False(t, draft.AutoSend)
	require.Equal(t, maxDraftFragments, draft.PendingFragments)
	require.Equal(t, int32(2), calls.Load())

	volumes := playbackVolumes(env)
	require.GreaterOrEqual(t, len(volumes), 3)
	require.Equal(t, 0.25, volumes[1], "speech onset ducks playback")
	require.Equal(t, 1.0, volumes[len(volumes)-1], "overflow restores playback volume")
	ev, ok := env.sink.lastState()
	require.True(t, ok)
	require.Equal(t, domain.VoiceSpeaking, ev.State)
	require.Equal(t, draftTooManyFragments, ev.Error)
	require.Empty(t, env.sink.interruptionsSnapshot())

	// Early dismissal while draining is rejected and changes nothing.
	require.ErrorIs(t, env.svc.DismissVoiceDraft(context.Background()), ErrDraftDraining)
	require.Equal(t, domain.DraftRecoverable, env.svc.GetVoiceDraft().Status)
	require.Equal(t, maxDraftFragments, env.svc.GetVoiceDraft().PendingFragments)

	close(sttRelease)
	draft = env.waitDraft("overflow drained", func(d VoiceDraftEvent) bool {
		return d.PendingFragments == 0 && d.Status == domain.DraftRecoverable
	})
	require.NotEmpty(t, draft.Text)
	require.Equal(t, int32(maxDraftFragments+1), calls.Load())
	require.NoError(t, env.svc.DismissVoiceDraft(context.Background()))
	env.waitDraft("dismissed idle", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)
	require.Len(t, env.dialogue.requestSnapshot(), 1)

	close(replyRelease)
	env.waitTurnDone(2, 1)
}

func TestBargeInDisabledMidInterruptionRecoversDraft(t *testing.T) {
	t.Run("mid arbitration", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(true)
		env.prefs.setDictationDelays(100, 100)
		env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
		arbiterEntered := make(chan struct{})
		arbiterRelease := make(chan struct{})
		env.arbiter.setDecideFn(func(ctx context.Context, _ testArbiterConfig, _ testArbiterInput) (testArbiterResult, error) {
			close(arbiterEntered)
			select {
			case <-arbiterRelease:
				return testArbiterResult{Decision: ports.ArbiterYield}, nil
			case <-ctx.Done():
				return testArbiterResult{}, ctx.Err()
			}
		})
		replyRelease := make(chan struct{})
		env.dialogue.addBlockingReply(replyRelease, "Long answer.")
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitStateAfter(mark, domain.VoiceSpeaking)
		env.waitFor("first request", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
		env.feedSegment(8)
		env.waitStateAfter(mark, domain.VoiceArbitrating)
		<-arbiterEntered

		env.prefs.setBargeIn(false)
		require.True(t, env.pushRawFrame())
		draft := env.waitDraft("recovered on toggle off", func(d VoiceDraftEvent) bool {
			return d.Status == domain.DraftRecoverable && d.Text == "wait" && d.PendingFragments == 0
		})
		require.False(t, draft.AutoSend)
		ev, ok := env.sink.lastState()
		require.True(t, ok)
		require.Equal(t, domain.VoiceSpeaking, ev.State)
		require.Empty(t, ev.Error)
		require.Empty(t, env.sink.interruptionsSnapshot())
		volumes := playbackVolumes(env)
		require.GreaterOrEqual(t, len(volumes), 3)
		require.Equal(t, 0.25, volumes[1])
		require.Equal(t, 1.0, volumes[len(volumes)-1])

		close(arbiterRelease)
		time.Sleep(20 * time.Millisecond)
		require.Equal(t, domain.DraftRecoverable, env.svc.GetVoiceDraft().Status)
		require.Empty(t, env.sink.interruptionsSnapshot())
		require.Len(t, env.dialogue.requestSnapshot(), 1)
		require.NoError(t, env.svc.DismissVoiceDraft(context.Background()))
		env.waitDraft("dismissed", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
		require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)

		close(replyRelease)
		env.waitTurnDone(2, 1)
	})

	t.Run("mid stt drain", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(true)
		env.prefs.setDictationDelays(100, 100)
		entered := make(chan struct{})
		release := make(chan struct{})
		var calls atomic.Int32
		env.sttFactory.setTranscribeFn(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
			if calls.Add(1) == 1 {
				return ports.Transcript{Text: "hello"}, nil
			}
			close(entered)
			select {
			case <-release:
				return ports.Transcript{Text: "drain"}, nil
			case <-ctx.Done():
				return ports.Transcript{}, ctx.Err()
			}
		})
		replyRelease := make(chan struct{})
		env.dialogue.addBlockingReply(replyRelease, "Long answer.")
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitStateAfter(mark, domain.VoiceSpeaking)
		env.waitFor("first request", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
		env.feedSegment(8)
		<-entered

		env.prefs.setBargeIn(false)
		require.True(t, env.pushRawFrame())
		draft := env.waitDraft("recoverable pending", func(d VoiceDraftEvent) bool {
			return d.Status == domain.DraftRecoverable && d.PendingFragments == 1
		})
		require.Empty(t, draft.Text)
		ev, ok := env.sink.lastState()
		require.True(t, ok)
		require.Equal(t, domain.VoiceSpeaking, ev.State)
		require.Empty(t, ev.Error)
		close(release)
		draft = env.waitDraft("stt drained", func(d VoiceDraftEvent) bool {
			return d.Status == domain.DraftRecoverable && d.PendingFragments == 0 && d.Text == "drain"
		})
		require.False(t, draft.AutoSend)
		require.Empty(t, env.sink.interruptionsSnapshot())
		require.Len(t, env.dialogue.requestSnapshot(), 1)
		require.Equal(t, 1.0, playbackVolumes(env)[len(playbackVolumes(env))-1])
		require.NoError(t, env.svc.DismissVoiceDraft(context.Background()))
		env.waitDraft("dismissed", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
		close(replyRelease)
		env.waitTurnDone(2, 1)
	})

	t.Run("ordinary dictation continues", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(true)
		env.prefs.setDictationDelays(100, 300)
		entered := make(chan struct{})
		release := make(chan struct{})
		env.sttFactory.setTranscribeFn(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
			close(entered)
			select {
			case <-release:
				return ports.Transcript{Text: "ordinary"}, nil
			case <-ctx.Done():
				return ports.Transcript{}, ctx.Err()
			}
		})
		env.dialogue.addReply("After.")
		env.start()
		env.enableMic()
		env.feedSegment(8)
		<-entered
		env.prefs.setBargeIn(false)
		before := env.vadFactory.processedCount()
		require.True(t, env.pushRawFrame())
		env.waitFor("toggle frame processed", func() bool { return env.vadFactory.processedCount() > before })
		close(release)
		env.waitDraft("ordinary stt preserved", func(d VoiceDraftEvent) bool {
			return d.Status == domain.DraftCapturing && d.Text == "ordinary" && d.AutoSend
		})
		for range 9 {
			env.feedFrame(0.0, nil)
		}
		env.waitFor("ordinary send", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
		require.Equal(t, []string{"ordinary"}, env.dialogue.requestSnapshot()[0].Texts)
		env.waitDraft("quiet after send", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
		env.waitTurnDone(2, 1)
	})
}

func TestTextOriginDecisionFailuresSurface(t *testing.T) {
	tests := []struct {
		name     string
		decision ports.ArbiterDecision
		wantErr  string
		silence  bool
	}{
		{name: "yield send failure", decision: ports.ArbiterYield, wantErr: "failed to send message"},
		{name: "retort send failure", decision: ports.ArbiterRetort, wantErr: "failed to send message"},
		{name: "silence append failure", decision: ports.ArbiterSilence, wantErr: "failed to save message", silence: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.prefs.setBargeIn(true)
			env.prefs.setDictationDelays(100, 100)
			env.sttFactory.setTranscribeFn(newTranscriptScript("interrupt").fn)
			env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
				return testArbiterResult{Decision: tc.decision}, nil
			})
			if tc.silence {
				env.dialogue.setAppendErr(errors.New("append failed"))
			} else {
				env.dialogue.sendErr = errors.New("send failed")
			}
			env.start()
			env.enableMic()
			env.svc.HandleReplyEvent(textReplyStarted("msg_text_origin"))
			require.True(t, env.svc.postWait(context.Background(), func() {}))

			env.feedSegment(8)
			env.waitFor("decision applied", func() bool {
				if tc.silence {
					ev, ok := env.sink.lastState()
					return ok && ev.State == domain.VoiceThinking
				}
				return len(env.sink.interruptionsSnapshot()) == 1
			})
			env.svc.HandleReplySettled("msg_text_origin", nil)
			env.waitStateError(domain.VoiceListening, tc.wantErr)
			ev, ok := env.sink.lastState()
			require.True(t, ok)
			require.Contains(t, ev.Error, tc.wantErr)
			if tc.silence {
				require.Empty(t, env.sink.interruptionsSnapshot())
				require.Empty(t, env.sink.transcriptsSnapshot())
			} else {
				require.Len(t, env.sink.interruptionsSnapshot(), 1)
				require.Equal(t, string(tc.decision), string(env.sink.interruptionsSnapshot()[0].Decision))
			}
		})
	}
}

func TestQueuePendingOverflowReleasesAllUsages(t *testing.T) {
	env := newTestEnv(t)
	rec := &recordingVoiceUsage{}
	env.start(WithUsageRecorder(rec))
	require.True(t, env.svc.postWait(context.Background(), func() {
		for range maxPendingUtterances {
			env.svc.queuePending(pendingUtterance{text: "queued"})
		}
		first := newSTTUsageHold(ports.SpeechUsageEntry{Kind: ports.UsageKindSTT, Outcome: ports.UsageOutcomeOK})
		second := newSTTUsageHold(ports.SpeechUsageEntry{Kind: ports.UsageKindSTT, Outcome: ports.UsageOutcomeOK})
		env.svc.queuePending(pendingUtterance{
			text:   "overflow",
			usages: []*sttUsageHold{first, second},
		})
	}))
	env.waitFor("overflow usages released", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)) == 2
	})
	entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
	for _, entry := range entries {
		require.Empty(t, entry.MessageID)
	}
	require.Len(t, env.pendingTexts(), maxPendingUtterances)
}

func TestDraftNilSinkStillUpdatesStatus(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setDictationDelays(100, 500)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	env.start()
	require.True(t, env.svc.postWait(context.Background(), func() { env.svc.draftSink = nil }))
	env.enableMic()
	env.feedSegment(8)
	env.waitDraft("status updated without sink", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftCapturing && d.Text == "hello"
	})
	require.NotEmpty(t, env.svc.GetVoiceDraft().Text)
}

func TestDraftDismissReleasesHoldsBeforeClear(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setDictationDelays(100, 500)
	env.sttFactory.setTranscribeFn(newTranscriptScript("recovered").fn)
	rec := &recordingVoiceUsage{}
	env.start(WithUsageRecorder(rec))
	env.enableMic()
	env.feedSegment(8)
	env.waitDraft("recoverable drained", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftCapturing && d.Text == "recovered"
	})
	env.disableMic()
	env.waitDraft("recoverable", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftRecoverable && d.PendingFragments == 0
	})
	before := len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT))
	require.True(t, env.svc.postWait(context.Background(), func() {
		env.svc.draft.usages = append(env.svc.draft.usages, newSTTUsageHold(ports.SpeechUsageEntry{
			Kind:      ports.UsageKindSTT,
			Outcome:   ports.UsageOutcomeOK,
			MessageID: "must-not-bind",
		}))
	}))
	require.NoError(t, env.svc.DismissVoiceDraft(context.Background()))
	env.waitDraft("idle", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
	env.waitFor("injected hold released unattributed", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)) == before+1
	})
	entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
	require.Empty(t, entries[len(entries)-1].MessageID)
}

func TestRecoverableDrainFailurePreservesReasonAndDoesNotResettle(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.prefs.setDictationDelays(100, 100)
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	env.sttFactory.setTranscribeFn(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
		if calls.Add(1) == 1 {
			return ports.Transcript{Text: "hello"}, nil
		}
		select {
		case <-entered:
		default:
			close(entered)
		}
		select {
		case <-release:
			return ports.Transcript{}, errors.New("drain failed")
		case <-ctx.Done():
			return ports.Transcript{}, ctx.Err()
		}
	})
	replyRelease := make(chan struct{})
	env.dialogue.addBlockingReply(replyRelease, "Long answer.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	env.waitState(domain.VoiceSpeaking)
	env.waitFor("first request", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
	env.prefs.setDictationDelays(100, 10000)
	for range maxDraftFragments + 1 {
		env.feedSegment(8)
	}
	draft := env.waitDraft("overflow recoverable", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftRecoverable && d.Error == draftTooManyFragments
	})
	require.Equal(t, maxDraftFragments, draft.PendingFragments)
	stateCount := env.sink.stateCount()
	close(release)
	draft = env.waitDraft("all drain failures settled", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftRecoverable && d.PendingFragments == 0
	})
	require.Equal(t, draftTooManyFragments, draft.Error)
	require.Empty(t, draft.Text)
	require.Equal(t, stateCount, env.sink.stateCount(), "draining failure must not settle the reply again")
	ev, ok := env.sink.lastState()
	require.True(t, ok)
	require.Equal(t, domain.VoiceSpeaking, ev.State)
	require.Equal(t, draftTooManyFragments, ev.Error)
	require.NoError(t, env.svc.DismissVoiceDraft(context.Background()))
	close(replyRelease)
	env.waitTurnDone(2, 1)
}

func TestRecoverableDrainFailureDuringTypedReplySurfacesOnlyInDraft(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setDictationDelays(100, 100)
	entered := make(chan struct{})
	release := make(chan struct{})
	env.sttFactory.setTranscribeFn(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
		close(entered)
		select {
		case <-release:
			return ports.Transcript{}, errors.New("drain failed")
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
		return d.Status == domain.DraftRecoverable && d.PendingFragments == 1 && d.Error == ""
	})

	mark := env.stateMark()
	env.svc.HandleReplyEvent(textReplyStarted("msg_typed_drain"))
	env.svc.HandleReplyEvent(textReplyDelta("msg_typed_drain", "Typed."))
	env.waitStateAfter(mark, domain.VoiceSpeaking)
	close(release)
	draft := env.waitDraft("draft failure surfaced", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftRecoverable && d.PendingFragments == 0 && d.Error == draftSTTFailed
	})
	require.True(t, draft.Recoverable)
	require.Empty(t, draft.Text)
	ev, ok := env.sink.lastState()
	require.True(t, ok)
	require.Equal(t, domain.VoiceSpeaking, ev.State)
	require.Empty(t, ev.Error)
	env.svc.HandleReplyEvent(textReplyDone("msg_typed_drain", "Typed."))
	env.svc.HandleReplySettled("msg_typed_drain", nil)
	env.waitFor("typed reply finished", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceIdle && ev.Error == ""
	})
	require.Contains(t, ttsTexts(env), "Typed.")
	require.NoError(t, env.svc.DismissVoiceDraft(context.Background()))
	env.waitDraft("dismissed", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
}

func TestDraftDismissResetsSegmenterAfterIgnoredSpeech(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setDictationDelays(100, 500)
	env.sttFactory.setTranscribeFn(newTranscriptScript("first", "leaked").fn)
	env.start()
	env.enableMic()
	env.feedSegment(8)
	env.waitDraft("first draft", func(d VoiceDraftEvent) bool { return d.Text == "first" })
	env.disableMic()
	env.waitDraft("recoverable", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftRecoverable && d.PendingFragments == 0
	})
	require.NoError(t, env.svc.EnableMic(context.Background()))
	env.waitState(domain.VoiceListening)

	// Ignored speech during recovery leaves the segmenter in speech state.
	for range 8 {
		env.feedFrame(0.9, nil)
	}
	require.Equal(t, domain.DraftRecoverable, env.svc.GetVoiceDraft().Status)
	require.Len(t, env.sttFactory.requestsSnapshot(), 1)
	resets := env.vadFactory.resetCount()
	require.NoError(t, env.svc.DismissVoiceDraft(context.Background()))
	env.waitDraft("dismissed", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
	env.waitFor("vad reset on dismiss", func() bool { return env.vadFactory.resetCount() > resets })

	for range 4 {
		env.feedFrame(0.0, nil)
	}
	time.Sleep(20 * time.Millisecond)
	require.Len(t, env.sttFactory.requestsSnapshot(), 1)
	require.Equal(t, domain.DraftIdle, env.svc.GetVoiceDraft().Status)
	require.Equal(t, domain.VoiceListening, env.svc.GetVoiceStatus().State)
	require.Empty(t, env.dialogue.requestSnapshot())
}
