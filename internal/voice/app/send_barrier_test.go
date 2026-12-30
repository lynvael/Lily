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

type funcDialogue struct {
	send   func(ctx context.Context, texts []string, directive string) (string, error)
	append func(ctx context.Context, texts []string) ([]string, error)
	cancel func(ctx context.Context, replyID string) error
}

func (d *funcDialogue) SendMessages(ctx context.Context, texts []string, directive string) (string, error) {
	return d.send(ctx, texts, directive)
}

func (d *funcDialogue) AppendUserMessages(ctx context.Context, texts []string) ([]string, error) {
	if d.append == nil {
		return nil, errors.New("test: no append script")
	}
	return d.append(ctx, texts)
}

func (d *funcDialogue) CancelReply(ctx context.Context, replyID string) error {
	if d.cancel != nil {
		return d.cancel(ctx, replyID)
	}
	return nil
}

func textStartedWith(id string, admissionSeq uint64, fromVoice bool, users ...string) ports.DialogueEvent {
	ev := textReplyStarted(id)
	ev.AdmissionSeq = admissionSeq
	ev.FromVoice = fromVoice
	ev.UserMessageIDs = users
	return ev
}

func textDeltaWith(id, delta string, admissionSeq uint64, fromVoice bool) ports.DialogueEvent {
	ev := textReplyDelta(id, delta)
	ev.AdmissionSeq = admissionSeq
	ev.FromVoice = fromVoice
	return ev
}

func textDoneWith(id, text string, admissionSeq uint64, fromVoice bool) ports.DialogueEvent {
	ev := textReplyDone(id, text)
	ev.AdmissionSeq = admissionSeq
	ev.FromVoice = fromVoice
	return ev
}

func TestTextStartedCancelsPendingVoiceSendBeforeAdmission(t *testing.T) {
	env := newTestEnv(t)
	sendEntered := make(chan struct{})
	sendReturned := make(chan struct{})
	var sends atomic.Int32
	env.conversations = &funcDialogue{send: func(ctx context.Context, _ []string, _ string) (string, error) {
		sends.Add(1)
		close(sendEntered)
		<-ctx.Done()
		close(sendReturned)
		return "", ctx.Err()
	}}
	env.sttFactory.setTranscribeFn(newTranscriptScript("voice phrase").fn)
	synthStarted := make(chan struct{})
	synthGate := make(chan struct{})
	var startedOnce, gateOnce sync.Once
	releaseSynth := func() { gateOnce.Do(func() { close(synthGate) }) }
	defer releaseSynth()
	env.ttsFactory.setSynthFn(func(ctx context.Context, _ ports.SynthesizeRequest) (ports.AudioClip, error) {
		startedOnce.Do(func() { close(synthStarted) })
		select {
		case <-synthGate:
			return makeTestClip(), nil
		case <-ctx.Done():
			return ports.AudioClip{}, ctx.Err()
		}
	})
	rec := &recordingVoiceUsage{}
	env.start(
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
		WithUsageRecorder(rec),
	)
	env.enableMic()
	env.feedSegment(8)
	select {
	case <-sendEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("voice send did not start")
	}

	mark := env.stateMark()
	env.svc.HandleReplyEvent(textReplyStarted("msg_text_priority"))
	env.svc.HandleReplyEvent(textReplyDelta("msg_text_priority", "Hello."))
	select {
	case <-sendReturned:
	case <-time.After(3 * time.Second):
		t.Fatal("stale voice send was not canceled before admission")
	}
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	select {
	case <-synthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("text reply synthesis did not start")
	}

	env.svc.HandleReplyEvent(textReplyDone("msg_text_priority", "Hello."))
	env.svc.HandleReplySettled("msg_text_priority", nil)
	releaseSynth()
	env.waitListeningClean(0)

	require.Equal(t, int32(1), sends.Load())
	require.Equal(t, []string{"Hello."}, ttsTexts(env))
	require.Empty(t, env.sink.transcriptsSnapshot())
	entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
	require.Len(t, entries, 1)
	require.Empty(t, entries[0].MessageID, "stale voice STT stays unattributed")
	require.Equal(t, ports.UsageOutcomeOK, entries[0].Outcome)
	for _, ev := range env.statesAfter(mark) {
		require.NotEqual(t, "failed to send message", ev.Error)
		require.Empty(t, ev.Error)
	}
}

func TestFromVoiceStartedKeepsPendingVoiceSendAttribution(t *testing.T) {
	env := newTestEnv(t)
	sendEntered := make(chan struct{})
	releaseSend := make(chan struct{})
	var svc *Service
	var sendOnce sync.Once
	env.conversations = &funcDialogue{send: func(_ context.Context, _ []string, _ string) (string, error) {
		sendOnce.Do(func() {
			svc.HandleReplyEvent(textStartedWith("msg_voice_send", 0, true, "u1"))
		})
		close(sendEntered)
		<-releaseSend
		return "msg_voice_send", nil
	}}
	env.sttFactory.setTranscribeFn(newTranscriptScript("voice phrase").fn)
	rec := &recordingVoiceUsage{}
	env.start(
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
		WithUsageRecorder(rec),
	)
	svc = env.svc
	env.enableMic()
	env.feedSegment(8)
	select {
	case <-sendEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("voice send did not reach dialogue")
	}
	env.waitFor("own voice send accepted", func() bool {
		var accepted bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			for _, attempt := range env.svc.voiceSends {
				if attempt.accepted && attempt.replyID == "msg_voice_send" {
					accepted = true
				}
			}
		}))
		return accepted
	})
	close(releaseSend)
	env.waitTranscripts(1)
	entries := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindSTT)
	require.Len(t, entries, 1)
	require.Equal(t, "u1", entries[0].MessageID)

	env.svc.HandleReplyEvent(textDeltaWith("msg_voice_send", "Reply.", 0, true))
	env.svc.HandleReplyEvent(textDoneWith("msg_voice_send", "Reply.", 0, true))
	env.svc.HandleReplySettled("msg_voice_send", nil)
	env.waitListeningClean(1)
	require.Equal(t, []string{"Reply."}, ttsTexts(env))
}

func TestHigherAdmissionSequenceReplacesUnseenTerminalTurn(t *testing.T) {
	env := newTestEnv(t)
	oldSynthStarted := make(chan struct{})
	oldSynthCanceled := make(chan struct{})
	newSynthStarted := make(chan struct{})
	newSynthGate := make(chan struct{})
	var oldStartOnce, oldCancelOnce, newStartOnce, newGateOnce sync.Once
	releaseNew := func() { newGateOnce.Do(func() { close(newSynthGate) }) }
	defer releaseNew()
	env.ttsFactory.setSynthFn(func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
		switch req.Text {
		case "Old answer.":
			oldStartOnce.Do(func() { close(oldSynthStarted) })
			<-ctx.Done()
			oldCancelOnce.Do(func() { close(oldSynthCanceled) })
			return ports.AudioClip{}, ctx.Err()
		case "New answer.":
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
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))

	env.svc.HandleReplyEvent(textStartedWith("msg_old_unseen", 1, false))
	env.svc.HandleReplyEvent(textDeltaWith("msg_old_unseen", "Old answer.", 1, false))
	select {
	case <-oldSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("old synthesis did not start")
	}

	mark := env.stateMark()
	env.svc.HandleReplyEvent(textStartedWith("msg_new_accepted", 2, false))
	env.svc.HandleReplyEvent(textDeltaWith("msg_new_accepted", "New answer.", 2, false))
	select {
	case <-oldSynthCanceled:
	case <-time.After(3 * time.Second):
		t.Fatal("old unseen-terminal turn was not retired")
	}
	select {
	case <-newSynthStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("new accepted turn did not start synthesis")
	}
	require.Equal(t, "msg_new_accepted", env.svc.GetVoiceStatus().PlaybackMessageID)
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)

	for _, stale := range []ports.DialogueEvent{
		textDeltaWith("msg_old_unseen", "late old", 1, false),
		textDoneWith("msg_old_unseen", "Old answer.", 1, false),
		{Kind: ports.DialogueCancelled, MessageID: "msg_old_unseen", AdmissionSeq: 1},
		textStartedWith("msg_other_same_seq", 2, false),
	} {
		env.svc.HandleReplyEvent(stale)
	}
	env.svc.HandleReplySettled("msg_old_unseen", errors.New("stale settle"))
	require.Equal(t, "msg_new_accepted", env.svc.GetVoiceStatus().PlaybackMessageID)
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)
	require.Equal(t, []string{"Old answer.", "New answer."}, ttsTexts(env))

	env.svc.HandleReplyEvent(textDoneWith("msg_new_accepted", "New answer.", 2, false))
	env.svc.HandleReplySettled("msg_new_accepted", nil)
	releaseNew()
	env.waitFor("new text turn completed", func() bool {
		var done bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			done = env.svc.turn == nil && env.svc.session.State() == domain.VoiceIdle
		}))
		return done
	})
	env.waitState(domain.VoiceIdle)
	require.Equal(t, []string{"Old answer.", "New answer."}, ttsTexts(env))
	for _, ev := range env.statesAfter(mark) {
		require.Empty(t, ev.Error)
	}
}

func TestRepeatedStartedAfterCompletionDoesNotRecreateTurn(t *testing.T) {
	env := newTestEnv(t)
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.svc.HandleReplyEvent(textStartedWith("msg_done_seq", 7, false))
	env.svc.HandleReplyEvent(textDeltaWith("msg_done_seq", "Done.", 7, false))
	env.svc.HandleReplyEvent(textDoneWith("msg_done_seq", "Done.", 7, false))
	env.svc.HandleReplySettled("msg_done_seq", nil)
	env.waitFor("text turn completed", func() bool {
		var done bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			done = env.svc.turn == nil && env.svc.session.State() == domain.VoiceIdle
		}))
		return done
	})
	env.waitState(domain.VoiceIdle)
	require.Equal(t, []string{"Done."}, ttsTexts(env))
	mark := env.stateMark()

	env.svc.HandleReplyEvent(textStartedWith("msg_done_seq", 7, false))
	env.svc.HandleReplyEvent(textDeltaWith("msg_done_seq", "Done.", 7, false))
	env.svc.HandleReplyEvent(textDoneWith("msg_done_seq", "Done.", 7, false))
	time.Sleep(20 * time.Millisecond)
	require.True(t, env.svc.postWait(context.Background(), func() {
		require.Nil(t, env.svc.turn)
	}))
	require.Equal(t, []string{"Done."}, ttsTexts(env))
	require.Empty(t, env.statesAfter(mark))
}
