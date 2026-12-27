package app

import (
	"context"
	"io"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

type closeSignalReplyStream struct {
	events    chan ports.DialogueEvent
	closed    chan struct{}
	closeOnce sync.Once
	finishOne sync.Once
}

func newCloseSignalReplyStream() *closeSignalReplyStream {
	return &closeSignalReplyStream{
		events: make(chan ports.DialogueEvent, 8),
		closed: make(chan struct{}),
	}
}

func (s *closeSignalReplyStream) send(event ports.DialogueEvent) {
	s.events <- event
}

func (s *closeSignalReplyStream) Recv() (ports.DialogueEvent, error) {
	event, ok := <-s.events
	if !ok {
		return ports.DialogueEvent{}, io.EOF
	}
	return event, nil
}

func (s *closeSignalReplyStream) Close() error {
	s.closeOnce.Do(func() { close(s.closed) })
	return nil
}

func (s *closeSignalReplyStream) finish() {
	s.finishOne.Do(func() { close(s.events) })
}

func TestConversationCreatedKeepsSurvivingOrigin(t *testing.T) {
	env := newTestEnv(t)
	env.sttFactory.setTranscribeFn(newTranscriptScript("first", "second").fn)
	env.dialogue.addReply("Earlier.")
	env.dialogue.addToolCallThenReply(`{"title":"Fresh topic"}`, "Tool done.")
	env.start()
	env.enableMic()

	env.feedSegment(8)
	env.waitFor("first reply done", func() bool { return len(env.sink.replyDonesSnapshot()) == 1 })
	env.waitFor("listening after first reply", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening && ev.Error == ""
	})
	require.Equal(t, []string{"user:first", "assistant:Earlier."}, messageRolesTexts(env.messages(env.convID)))

	env.feedSegment(8)
	var destID string
	env.waitFor("move applied", func() bool {
		created := env.sink.createdConvsSnapshot()
		if len(created) != 1 {
			return false
		}
		destID = created[0].ConversationID
		return len(env.sink.replyDonesSnapshot()) == 2 &&
			len(env.messages(destID)) == 2
	})
	created := env.sink.createdConvsSnapshot()[0]
	require.Equal(t, destID, created.ConversationID)
	require.NotEqual(t, string(env.convID), destID)
	require.Equal(t, "Fresh topic", created.Title)
	require.Equal(t, string(env.convID), created.OriginConversationID)
	require.False(t, created.OriginDeleted)
	require.Equal(t, []string{"user:second", "assistant:Tool done."}, messageRolesTexts(env.messages(destID)))
	require.Equal(t, []string{"user:first", "assistant:Earlier."}, messageRolesTexts(env.messages(env.convID)))

	moved := env.messages(destID)
	require.Equal(t, moved[1].ID, created.MessageID)
	require.Equal(t, []string{moved[0].ID}, created.UserMessageIDs)

	ev, ok := env.sink.lastState()
	require.True(t, ok)
	require.Equal(t, domain.VoiceListening, ev.State)
	require.Equal(t, destID, ev.ConversationID)
	dones := env.sink.replyDonesSnapshot()
	require.Len(t, dones, 2)
	require.Equal(t, destID, dones[1].ConversationID)
	require.Equal(t, created.MessageID, dones[1].MessageID)

	originMessages, err := env.dialogue.Messages(context.Background(), string(env.convID), 0)
	require.NoError(t, err)
	require.Empty(t, originMessages)
}

func TestConversationMovePreservesNewerNavigation(t *testing.T) {
	env := newTestEnv(t)
	second := env.dialogue.createConversation("Second")
	moveGate := make(chan struct{})
	env.dialogue.addScript(func(ctx context.Context, _ *fakeDialogue, run *replyRun) {
		run.start()
		run.delta("First. ")
		select {
		case <-moveGate:
		case <-ctx.Done():
			run.cancelled()
			return
		}
		run.emitConversationCreated("Fresh topic")
		run.delta("Second.")
		run.complete()
	})
	env.dialogue.addReply("Next.")
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "follow up").fn)
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first delta emitted", func() bool { return len(env.sink.replyDeltasSnapshot()) >= 1 })

	require.NoError(t, env.svc.EnableMic(context.Background(), second))
	env.waitFor("manual navigation applied", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.ConversationID == second
	})
	navMark := env.stateMark()
	close(moveGate)

	env.waitFor("move applied", func() bool { return len(env.sink.createdConvsSnapshot()) == 1 })
	env.waitFor("first reply done", func() bool { return len(env.sink.replyDonesSnapshot()) == 1 })

	created := env.sink.createdConvsSnapshot()[0]
	destID := created.ConversationID
	require.NotEqual(t, second, destID)
	require.Equal(t, "Fresh topic", created.Title)
	require.Equal(t, string(env.convID), created.OriginConversationID)
	require.True(t, created.OriginDeleted)

	dones := env.sink.replyDonesSnapshot()
	require.Equal(t, destID, dones[0].ConversationID)
	require.Equal(t, created.MessageID, dones[0].MessageID)
	deltas := env.sink.replyDeltasSnapshot()
	require.Len(t, deltas, 2)
	require.Equal(t, string(env.convID), deltas[0].ConversationID)
	require.Equal(t, destID, deltas[1].ConversationID)
	require.Equal(t, []string{"user:hello", "assistant:First. Second."}, messageRolesTexts(env.messages(destID)))
	require.Empty(t, env.messages(env.convID))

	for _, ev := range env.statesAfter(navMark) {
		require.Equal(t, second, ev.ConversationID, "move must not retarget a manually navigated session")
	}
	last, ok := env.sink.lastState()
	require.True(t, ok)
	require.Equal(t, domain.VoiceListening, last.State)
	require.Equal(t, second, last.ConversationID)

	env.feedSegment(8)
	env.waitFor("next turn uses preserved target", func() bool {
		messages := env.messages(second)
		if len(messages) != 2 {
			return false
		}
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening && ev.Error == "" && ev.ConversationID == second
	})
	require.Equal(t, []string{"user:follow up", "assistant:Next."}, messageRolesTexts(env.messages(second)))
	require.Equal(t, []string{"user:hello", "assistant:First. Second."}, messageRolesTexts(env.messages(destID)))
	transcripts := env.sink.transcriptsSnapshot()
	require.Len(t, transcripts, 2)
	require.Equal(t, VoiceTranscriptEvent{ConversationID: string(env.convID), Text: "hello"}, transcripts[0])
	require.Equal(t, VoiceTranscriptEvent{ConversationID: second, Text: "follow up"}, transcripts[1])
}

func TestConversationMoveDuringCancellationRetargetsDeferredSend(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
	destID := env.dialogue.createConversation("Fresh topic")
	env.dialogue.addReply("Deferred answer.")

	stream := newCloseSignalReplyStream()
	var (
		mu       sync.Mutex
		targets  []string
		sendCall int
	)
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(ctx context.Context, conversationID string, texts []string, directive string) (ports.DialogueStream, error) {
			mu.Lock()
			sendCall++
			call := sendCall
			targets = append(targets, conversationID)
			mu.Unlock()
			if call == 1 {
				return stream, nil
			}
			if conversationID != destID {
				return nil, ports.ErrDialogueNotFound
			}
			return env.dialogue.SendMessages(ctx, conversationID, texts, directive)
		},
	}
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	t.Cleanup(stream.finish)
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitFor("first send started", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return sendCall == 1
	})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueStarted, MessageID: "msg_first"})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: "msg_first", Delta: "Long answer."})
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")

	env.feedSegment(8)
	env.waitFor("first stream closed by cancellation", func() bool {
		select {
		case <-stream.closed:
			return true
		default:
			return false
		}
	})

	// The committed move notification arrives while the cancelled turn is
	// draining and ordinary events are ignored.
	stream.send(ports.DialogueEvent{
		Kind:                 ports.DialogueConversationCreated,
		ConversationID:       destID,
		MessageID:            "msg_first",
		UserMessageIDs:       []string{"msg_user"},
		Title:                "Fresh topic",
		OriginConversationID: string(env.convID),
		OriginDeleted:        true,
	})
	env.waitFor("move notification emitted during drain", func() bool {
		return len(env.sink.createdConvsSnapshot()) == 1
	})
	env.waitFor("session target retargeted while draining", func() bool {
		for _, ev := range env.sink.statesSnapshot() {
			if ev.ConversationID == destID {
				return true
			}
		}
		return false
	})
	created := env.sink.createdConvsSnapshot()[0]
	require.Equal(t, destID, created.ConversationID)
	require.Equal(t, string(env.convID), created.OriginConversationID)
	require.True(t, created.OriginDeleted)
	require.Equal(t, "msg_first", created.MessageID)
	require.Equal(t, []string{"msg_user"}, created.UserMessageIDs)

	stream.send(ports.DialogueEvent{Kind: ports.DialogueCancelled, MessageID: "msg_first"})
	stream.finish()

	env.waitFor("deferred send delivered to destination", func() bool {
		return len(env.messages(destID)) == 2
	})
	env.waitFor("deferred reply listening", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening && ev.Error == "" && ev.ConversationID == destID
	})

	mu.Lock()
	gotTargets := append([]string(nil), targets...)
	mu.Unlock()
	require.Equal(t, []string{string(env.convID), destID}, gotTargets)
	require.Equal(t, []string{"user:interrupt", "assistant:Deferred answer."}, messageRolesTexts(env.messages(destID)))
	cancels := env.sink.replyCancelsSnapshot()
	require.Len(t, cancels, 1)
	require.Equal(t, "msg_first", cancels[0].MessageID)
	dones := env.sink.replyDonesSnapshot()
	require.Len(t, dones, 1)
	require.Equal(t, destID, dones[0].ConversationID)
	require.Equal(t, "Deferred answer.", dones[0].Text)
	transcripts := env.sink.transcriptsSnapshot()
	require.Len(t, transcripts, 2)
	require.Equal(t, VoiceTranscriptEvent{ConversationID: string(env.convID), Text: "hello"}, transcripts[0])
	require.Equal(t, VoiceTranscriptEvent{ConversationID: destID, Text: "interrupt"}, transcripts[1])
}

func TestConversationMoveUpdatesPlaybackUsageOwner(t *testing.T) {
	env := newTestEnv(t)
	synthStarted := make(chan struct{})
	synthRelease := make(chan struct{})
	var once sync.Once
	env.ttsFactory.setSynthFn(func(ctx context.Context, _ ports.SynthesizeRequest) (ports.AudioClip, error) {
		once.Do(func() { close(synthStarted) })
		select {
		case <-synthRelease:
		case <-ctx.Done():
			return ports.AudioClip{}, ctx.Err()
		}
		return ports.AudioClip{Samples: []float32{0.25, -0.25}, SampleRate: 24000, Channels: 1}, nil
	})
	env.dialogue.addScript(func(ctx context.Context, _ *fakeDialogue, run *replyRun) {
		run.start()
		run.delta("Hello. ")
		select {
		case <-synthStarted:
		case <-ctx.Done():
			run.cancelled()
			return
		}
		run.emitConversationCreated("Fresh topic")
		run.complete()
	})
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	rec := &recordingVoiceUsage{}
	env.start(WithUsageRecorder(rec), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	env.feedSegment(8)
	env.waitFor("move applied", func() bool { return len(env.sink.createdConvsSnapshot()) == 1 })
	created := env.sink.createdConvsSnapshot()[0]
	close(synthRelease)

	env.waitFor("tts usage recorded", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS)) >= 1
	})
	tts := speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS)[0]
	require.Equal(t, created.ConversationID, tts.ConversationID)
	require.Equal(t, created.MessageID, tts.MessageID)
	require.Equal(t, ports.UsageOutcomeOK, tts.Outcome)

	env.waitFor("reply done", func() bool { return len(env.sink.replyDonesSnapshot()) == 1 })
	dones := env.sink.replyDonesSnapshot()
	require.Equal(t, created.ConversationID, dones[0].ConversationID)
	require.Equal(t, created.MessageID, dones[0].MessageID)
	require.Equal(t, []string{"user:hello", "assistant:Hello. "}, messageRolesTexts(env.messages(created.ConversationID)))
	require.Empty(t, env.messages(env.convID))
}

type recordingMessagesDialogue struct {
	ports.Dialogue
	mu        sync.Mutex
	requested []string
}

func (d *recordingMessagesDialogue) Messages(
	ctx context.Context,
	conversationID string,
	limit int,
) ([]ports.DialogueMessage, error) {
	if limit > 0 {
		d.mu.Lock()
		d.requested = append(d.requested, conversationID)
		d.mu.Unlock()
	}
	return d.Dialogue.Messages(ctx, conversationID, limit)
}

func (d *recordingMessagesDialogue) snapshot() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]string, len(d.requested))
	copy(out, d.requested)
	return out
}

func TestConversationMoveRetargetsArbiterContextAndDecisionUsage(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
	var arbiterInput ports.ArbiterInput
	env.arbiter.setDecideFn(func(_ context.Context, _ ports.ArbiterConfig, in ports.ArbiterInput) (ports.ArbiterResult, error) {
		arbiterInput = in
		return ports.ArbiterResult{Decision: ports.ArbiterYield}, nil
	})
	release := make(chan struct{})
	env.dialogue.addScript(func(ctx context.Context, _ *fakeDialogue, run *replyRun) {
		run.start()
		run.delta("Long answer. ")
		run.emitConversationCreated("Fresh topic")
		select {
		case <-release:
			run.complete()
		case <-ctx.Done():
			run.cancelled()
		}
	})
	env.dialogue.addReply("After move.")
	recDialogue := &recordingMessagesDialogue{Dialogue: env.dialogue}
	env.conversations = recDialogue
	rec := &recordingVoiceUsage{}
	env.start(WithArbiter(env.arbiter), WithUsageRecorder(rec), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	env.feedSegment(8)
	env.waitFor("move applied", func() bool { return len(env.sink.createdConvsSnapshot()) == 1 })
	created := env.sink.createdConvsSnapshot()[0]
	destID := created.ConversationID
	env.waitFor("speaking destination", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceSpeaking && ev.ConversationID == destID
	})

	env.feedSegment(8)
	env.waitInterruptions(1)
	env.waitFor("decision usage recorded", func() bool { return len(rec.decisionSnapshot()) >= 1 })
	env.waitFor("second reply done", func() bool { return len(env.sink.replyDonesSnapshot()) >= 1 })
	env.waitFor("listening after second reply", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening && ev.Error == "" && ev.ConversationID == destID
	})

	requested := recDialogue.snapshot()
	require.Contains(t, requested, destID)
	require.False(t, slices.Contains(requested, string(env.convID)), "arbiter context must load from the new owner")
	require.Contains(t, arbiterInput.Context, "assistant: Long answer.")
	decision := rec.decisionSnapshot()[0]
	require.Equal(t, destID, decision.ConversationID)
	require.Equal(t, created.MessageID, decision.MessageID)
	require.Equal(t, []string{
		"user:hello",
		"assistant:Long answer. ",
		"user:interrupt",
		"assistant:After move.",
	}, messageRolesTexts(env.messages(destID)))
	require.Empty(t, env.messages(env.convID))
}
