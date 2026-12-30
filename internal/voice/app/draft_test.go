package app

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func (e *testEnv) waitDraft(desc string, cond func(VoiceDraftEvent) bool) VoiceDraftEvent {
	e.t.Helper()
	var out VoiceDraftEvent
	e.waitFor(desc, func() bool {
		draft := e.svc.GetVoiceDraft()
		if cond(draft) {
			out = draft
			return true
		}
		return false
	})
	return out
}

func TestDraftCombinesFragmentsFreezesDelaysAndSendsOnce(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setDictationDelays(100, 300)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "world").fn)
	env.dialogue.addReply("Answer.")
	env.start()
	env.enableMic()

	env.feedSegment(8)
	draft := env.waitDraft("first fragment recognized", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftCapturing && d.Text == "hello"
	})
	require.True(t, draft.AutoSend)
	require.False(t, draft.Recoverable)
	require.Equal(t, int64(172), draft.CountdownMs)
	require.Zero(t, draft.PendingFragments)
	require.Empty(t, env.dialogue.requestSnapshot())

	// A settings change mid-draft applies only to the next draft.
	env.prefs.setDictationDelays(200, 1000)
	env.feedSegment(8)
	draft = env.waitDraft("second fragment recognized", func(d VoiceDraftEvent) bool {
		return d.Text == "hello world"
	})
	require.Equal(t, domain.DraftCapturing, draft.Status)
	require.Equal(t, int64(172), draft.CountdownMs)
	require.Empty(t, env.dialogue.requestSnapshot())

	for range 6 {
		env.feedFrame(0.0, nil)
	}
	env.waitFor("combined send", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
	env.waitFor("combined transcript", func() bool { return len(env.sink.transcriptsSnapshot()) == 1 })
	reqs := env.dialogue.requestSnapshot()
	require.Equal(t, []string{"hello world"}, reqs[0].Texts)
	require.Equal(t, []VoiceTranscriptEvent{{Text: "hello world"}}, env.sink.transcriptsSnapshot())
	require.Len(t, env.sttFactory.requestsSnapshot(), 2)
	env.waitDraft("draft idle after send", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftIdle && d.Text == ""
	})

	// Versions are strictly increasing.
	events := env.sink.draftSnapshot()
	require.NotEmpty(t, events)
	for i, event := range events {
		require.NotEqual(t, domain.DraftCapturing, event.Status == "" && event.CountdownMs == 0, event)
		require.False(t, event.Status == domain.DraftCapturing && event.CountdownMs == 0)
		if i > 0 {
			require.Greater(t, event.Version, events[i-1].Version)
		}
	}
	env.waitTurnDone(2, 1)
}

func TestDraftSlowSTTWaitsWithoutRestartingDelay(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setDictationDelays(100, 300)
	entered := make(chan struct{})
	release := make(chan struct{})
	env.sttFactory.setTranscribeFn(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
		close(entered)
		select {
		case <-release:
			return ports.Transcript{Text: "slow phrase"}, nil
		case <-ctx.Done():
			return ports.Transcript{}, ctx.Err()
		}
	})
	env.dialogue.addReply("Answer.")
	env.start()
	env.enableMic()

	env.feedSegment(8)
	<-entered
	for range 6 {
		env.feedFrame(0.0, nil)
	}
	draft := env.waitDraft("waiting for slow stt", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftTranscribing && d.PendingFragments == 1
	})
	require.Zero(t, draft.CountdownMs)
	require.True(t, draft.AutoSend)
	require.Empty(t, env.dialogue.requestSnapshot())

	close(release)
	env.waitFor("send after stt completes", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })
	require.Equal(t, []string{"slow phrase"}, env.dialogue.requestSnapshot()[0].Texts)
	env.waitDraft("idle", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
	env.waitTurnDone(2, 1)
}

func TestDraftFragmentErrorDisablesAutoSendAndDrains(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setDictationDelays(100, 500)
	secondEntered := make(chan struct{})
	secondRelease := make(chan struct{})
	var calls atomic.Int32
	env.sttFactory.setTranscribeFn(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
		switch calls.Add(1) {
		case 1:
			return ports.Transcript{Text: "first"}, nil
		case 2:
			close(secondEntered)
			select {
			case <-secondRelease:
				return ports.Transcript{}, errors.New("stt failed")
			case <-ctx.Done():
				return ports.Transcript{}, ctx.Err()
			}
		default:
			return ports.Transcript{Text: "third"}, nil
		}
	})
	rec := &recordingVoiceUsage{}
	env.start(WithUsageRecorder(rec))
	env.enableMic()

	env.feedSegment(8)
	env.waitDraft("first text", func(d VoiceDraftEvent) bool { return d.Text == "first" })
	env.feedSegment(8)
	<-secondEntered
	env.feedSegment(8)
	env.waitDraft("queued third", func(d VoiceDraftEvent) bool { return d.PendingFragments >= 2 })
	close(secondRelease)
	draft := env.waitDraft("recoverable after error", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftRecoverable && d.PendingFragments == 0
	})
	require.False(t, draft.AutoSend)
	require.True(t, draft.Recoverable)
	require.Equal(t, "transcription failed", draft.Error)
	require.Equal(t, "first third", draft.Text)
	for range 10 {
		env.feedFrame(0.0, nil)
	}
	require.Empty(t, env.dialogue.requestSnapshot())
	require.Empty(t, env.sink.transcriptsSnapshot())
	require.Len(t, env.sttFactory.requestsSnapshot(), 3)
	entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
	require.Len(t, entries, 3)
	failed := 0
	for _, entry := range entries {
		if entry.Outcome == ports.UsageOutcomeFailed {
			failed++
		}
	}
	require.Equal(t, 1, failed)

	// Dismiss clears only a recoverable draft.
	require.NoError(t, env.svc.DismissVoiceDraft(context.Background()))
	draft = env.waitDraft("dismissed", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle && d.Text == "" })
	require.False(t, draft.Recoverable)
	require.Empty(t, draft.Error)
}

func TestDraftDismissActiveReturnsErrorAndStopDrains(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setDictationDelays(100, 500)
	firstEntered := make(chan struct{})
	firstRelease := make(chan struct{})
	var calls atomic.Int32
	env.sttFactory.setTranscribeFn(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
		switch calls.Add(1) {
		case 1:
			close(firstEntered)
			select {
			case <-firstRelease:
				return ports.Transcript{Text: "one"}, nil
			case <-ctx.Done():
				return ports.Transcript{}, ctx.Err()
			}
		default:
			return ports.Transcript{Text: "two"}, nil
		}
	})
	env.start()
	env.enableMic()

	env.feedSegment(8)
	<-firstEntered
	require.ErrorIs(t, env.svc.DismissVoiceDraft(context.Background()), ErrDraftActive)
	env.feedSegment(8)
	env.waitDraft("queued second", func(d VoiceDraftEvent) bool { return d.PendingFragments == 2 })
	env.disableMic()
	draft := env.waitDraft("recoverable on stop", func(d VoiceDraftEvent) bool {
		return d.Status == domain.DraftRecoverable && !d.AutoSend && d.Text == ""
	})
	require.True(t, draft.Recoverable)
	require.Equal(t, 2, draft.PendingFragments)
	require.ErrorIs(t, env.svc.DismissVoiceDraft(context.Background()), ErrDraftDraining)
	require.Equal(t, 2, env.svc.GetVoiceDraft().PendingFragments)
	close(firstRelease)
	draft = env.waitDraft("drained recoverable text", func(d VoiceDraftEvent) bool {
		return d.PendingFragments == 0 && d.Text == "one two"
	})
	require.Equal(t, domain.DraftRecoverable, draft.Status)
	require.Empty(t, env.dialogue.requestSnapshot())
	require.Empty(t, env.sink.transcriptsSnapshot())
	require.Len(t, env.sttFactory.requestsSnapshot(), 2)
	require.NoError(t, env.svc.DismissVoiceDraft(context.Background()))
	env.waitDraft("idle after dismiss", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
}

func TestDraftSpeechDuringArbitrationInvalidatesStaleDecision(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.prefs.setDictationDelays(100, 100)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "first", "second").fn)
	firstEntered := make(chan struct{})
	firstRelease := make(chan struct{})
	var arbiterCalls atomic.Int32
	var secondOnce sync.Once
	env.arbiter.setDecideFn(func(ctx context.Context, _ testArbiterConfig, in testArbiterInput) (testArbiterResult, error) {
		call := arbiterCalls.Add(1)
		if call == 1 {
			close(firstEntered)
			<-firstRelease
			return testArbiterResult{Decision: ports.ArbiterRetort}, nil
		}
		secondOnce.Do(func() {})
		return testArbiterResult{Decision: ports.ArbiterYield}, nil
	})
	release := make(chan struct{})
	env.dialogue.addBlockingReply(release, "Long answer.")
	env.dialogue.addReply("After.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking)
	env.waitFor("first reply", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceArbitrating)
	<-firstEntered
	env.waitFor("draft has first", func() bool { return env.svc.GetVoiceDraft().Text == "first" })

	// Renewed speech during arbitration cancels the stale decision, keeps
	// earlier fragments and re-arbitrates the combined draft.
	env.feedSegment(8)
	env.waitFor("second arbitration", func() bool { return arbiterCalls.Load() == 2 })
	close(firstRelease)
	interruptions := env.waitInterruptions(1)
	require.Equal(t, domain.InterruptionYield, interruptions[0].Decision)
	require.Equal(t, "first second", interruptions[0].Transcript)
	close(release)
	env.waitTurnDone(4, 2)

	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Equal(t, []string{"first second"}, reqs[1].Texts)
	transcripts := env.sink.transcriptsSnapshot()
	require.Equal(t, []VoiceTranscriptEvent{{Text: "hello"}, {Text: "first second"}}, transcripts)
	require.Len(t, env.sttFactory.requestsSnapshot(), 3)
	env.waitDraft("idle after decision", func(d VoiceDraftEvent) bool { return d.Status == domain.DraftIdle })
}

func TestDraftDuringThinkingUsesArbiterAndContinueRestoresDuck(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.prefs.setDictationDelays(100, 100)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "queued").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterContinue}, nil
	})
	replyRelease := make(chan struct{})
	env.dialogue.addWaitThenReply(replyRelease, "Long answer.")
	env.dialogue.addReply("After.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceThinking)
	require.Equal(t, domain.VoiceThinking, env.svc.GetVoiceStatus().State)

	// Speech during thinking is captured and arbitrated after the full draft.
	var entered atomic.Int32
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		entered.Add(1)
		return testArbiterResult{Decision: ports.ArbiterContinue}, nil
	})
	env.feedSegment(8)
	env.waitFor("thinking arbitration", func() bool { return entered.Load() == 1 })
	interruptions := env.waitInterruptions(1)
	require.Equal(t, domain.InterruptionContinue, interruptions[0].Decision)
	require.Equal(t, "queued", interruptions[0].Transcript)
	env.waitFor("pending queued", func() bool { return len(env.pendingTexts()) == 1 })
	require.Equal(t, []string{"queued"}, env.pendingTexts())
	close(replyRelease)
	env.waitTurnDone(4, 2)
	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Equal(t, []string{"queued"}, reqs[1].Texts)
	require.Equal(t, []VoiceTranscriptEvent{{Text: "hello"}, {Text: "queued"}}, env.sink.transcriptsSnapshot())
}
