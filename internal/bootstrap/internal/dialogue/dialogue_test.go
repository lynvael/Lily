package dialogue

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type fakeCoordinator struct {
	texts       []string
	directive   string
	replyID     string
	sendErr     error
	appendTexts []string
	appendIDs   []convdomain.MessageID
	appendErr   error
	cancelID    convdomain.MessageID
	cancelErr   error
}

func (f *fakeCoordinator) SendVoice(
	_ context.Context,
	texts []string,
	directive string,
) (string, error) {
	f.texts = append([]string(nil), texts...)
	f.directive = directive
	return f.replyID, f.sendErr
}

func (f *fakeCoordinator) AppendUserMessages(
	_ context.Context,
	texts []string,
) ([]convdomain.MessageID, error) {
	f.appendTexts = append([]string(nil), texts...)
	return append([]convdomain.MessageID(nil), f.appendIDs...), f.appendErr
}

func (f *fakeCoordinator) CancelReply(_ context.Context, id convdomain.MessageID) error {
	f.cancelID = id
	return f.cancelErr
}

type fakeVoiceHandler struct {
	events     []voiceports.DialogueEvent
	settledID  string
	settledErr error
	retired    []string
}

func (h *fakeVoiceHandler) HandleReplyEvent(ev voiceports.DialogueEvent) {
	h.events = append(h.events, ev)
}

func (h *fakeVoiceHandler) HandleReplySettled(replyID string, err error) {
	h.settledID = replyID
	h.settledErr = err
}

func (h *fakeVoiceHandler) RetireReplySpeech(_ context.Context, replyID string) {
	h.retired = append(h.retired, replyID)
}

func TestSubscriberMapsEventsSettlesAndRetires(t *testing.T) {
	subscriber := NewSubscriber()
	subscriber.HandleReplyEvent(conversationapp.ReplyEvent{Kind: conversationapp.ReplyStarted}, false, 1)
	subscriber.HandleReplySettled("msg_1", errors.New("settled"))
	subscriber.RetireReplySpeech(context.Background(), "msg_1")

	handler := &fakeVoiceHandler{}
	subscriber.SetHandler(handler)
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	subscriber.HandleReplyEvent(conversationapp.ReplyEvent{
		Kind:      conversationapp.ReplyDone,
		MessageID: id,
		Text:      "Hi.",
	}, true, 3)
	settleErr := errors.New("done")
	subscriber.HandleReplySettled(string(id), settleErr)
	subscriber.RetireReplySpeech(context.Background(), string(id))

	require.Len(t, handler.events, 1)
	require.Equal(t, voiceports.DialogueDone, handler.events[0].Kind)
	require.Equal(t, string(id), handler.events[0].MessageID)
	require.True(t, handler.events[0].FromVoice)
	require.Equal(t, uint64(3), handler.events[0].AdmissionSeq)
	require.Equal(t, string(id), handler.settledID)
	require.ErrorIs(t, handler.settledErr, settleErr)
	require.Equal(t, []string{string(id)}, handler.retired)
}

type plainVoiceHandler struct {
	events []voiceports.DialogueEvent
}

func (h *plainVoiceHandler) HandleReplyEvent(ev voiceports.DialogueEvent) {
	h.events = append(h.events, ev)
}

func (h *plainVoiceHandler) HandleReplySettled(string, error) {}

func TestSubscriberRetireIgnoresHandlerWithoutRetirer(t *testing.T) {
	subscriber := NewSubscriber()
	handler := &plainVoiceHandler{}
	subscriber.SetHandler(handler)
	subscriber.RetireReplySpeech(context.Background(), "msg_1")
	require.Empty(t, handler.events)
}

func TestAdapterDelegatesSendAndCancel(t *testing.T) {
	replyID, err := convdomain.NewMessageID()
	require.NoError(t, err)
	boom := errors.New("cancel failed")
	coord := &fakeCoordinator{replyID: string(replyID), cancelErr: boom}
	adapter := New(coord)

	gotID, err := adapter.SendMessages(context.Background(), []string{"first", "second"}, "  brief  ")
	require.NoError(t, err)
	require.Equal(t, string(replyID), gotID)
	require.Equal(t, []string{"first", "second"}, coord.texts)
	require.Equal(t, "  brief  ", coord.directive)

	require.ErrorIs(t, adapter.CancelReply(context.Background(), string(replyID)), boom)
	require.Equal(t, replyID, coord.cancelID)

	appendedID, err := convdomain.NewMessageID()
	require.NoError(t, err)
	coord.appendIDs = []convdomain.MessageID{appendedID}
	ids, err := adapter.AppendUserMessages(context.Background(), []string{"kept", "silence"})
	require.NoError(t, err)
	require.Equal(t, []string{string(appendedID)}, ids)
	require.Equal(t, []string{"kept", "silence"}, coord.appendTexts)

	appendErr := errors.New("append failed")
	coord.appendErr = appendErr
	_, err = adapter.AppendUserMessages(context.Background(), []string{"x"})
	require.ErrorIs(t, err, appendErr)

	coord.cancelErr = nil
	require.Error(t, adapter.CancelReply(context.Background(), "bogus"))
	require.Equal(t, replyID, coord.cancelID, "invalid id must not reach the coordinator")
}

func TestMapDialogueEventKind(t *testing.T) {
	tests := []struct {
		in   conversationapp.ReplyEventKind
		want voiceports.DialogueEventKind
	}{
		{in: conversationapp.ReplyStarted, want: voiceports.DialogueStarted},
		{in: conversationapp.ReplyDelta, want: voiceports.DialogueDelta},
		{in: conversationapp.ReplyReasoning, want: voiceports.DialogueReasoning},
		{in: conversationapp.ReplyToolCall, want: voiceports.DialogueToolCallEvent},
		{in: conversationapp.ReplyDone, want: voiceports.DialogueDone},
		{in: conversationapp.ReplyFailed, want: voiceports.DialogueFailed},
		{in: conversationapp.ReplyCancelled, want: voiceports.DialogueCancelled},
	}
	for _, tc := range tests {
		require.Equal(t, tc.want, mapDialogueEventKind(tc.in))
	}
}

func TestMapDialogueEventForwardsReasoningToolActivityAndSpeech(t *testing.T) {
	msgID, err := convdomain.NewMessageID()
	require.NoError(t, err)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	duration := time.Second
	event := MapEvent(conversationapp.ReplyEvent{
		Kind:      conversationapp.ReplyReasoning,
		MessageID: msgID,
		Reasoning: "think",
		ActivityEntries: []convdomain.ActivityEntry{{
			ID:        "seg_1",
			Kind:      convdomain.ActivityKindReasoning,
			Round:     1,
			Placement: convdomain.ActivityPlacementRound,
			Range:     &convdomain.ActivityRange{Source: convdomain.ActivitySourceReasoning, Start: 0, End: 5},
			Timing:    convdomain.ActivityTiming{Start: &now, End: &now, Duration: &duration},
		}},
		ActivityRounds: []convdomain.ActivityRound{{Number: 1, Boundary: convdomain.ActivityBoundaryOpen}},
		Speech:         &conversationapp.SpeechEvent{Signal: conversationapp.SpeechFirstRound, Round: 1},
	}, false, 0)
	require.Equal(t, voiceports.DialogueReasoning, event.Kind)
	require.Equal(t, "think", event.Reasoning)
	require.Len(t, event.ActivityEntries, 1)
	require.Equal(t, "seg_1", event.ActivityEntries[0].ID)
	require.NotNil(t, event.ActivityEntries[0].Range)
	require.Equal(t, 5, event.ActivityEntries[0].Range.End)
	require.NotNil(t, event.ActivityEntries[0].Timing)
	require.Equal(t, int64(1000), *event.ActivityEntries[0].Timing.DurationMs)
	require.Len(t, event.ActivityRounds, 1)
	require.Equal(t, 1, event.ActivityRounds[0].Number)
	require.NotNil(t, event.Speech)
	require.Equal(t, "first_round", event.Speech.Signal)

	toolEvent := MapEvent(conversationapp.ReplyEvent{
		Kind:      conversationapp.ReplyToolCall,
		MessageID: msgID,
		ToolCall: &convdomain.ToolCallRecord{
			ID:     "call_1",
			Name:   "custom",
			Status: convdomain.ToolCallRunning,
		},
	}, false, 0)
	require.Equal(t, voiceports.DialogueToolCallEvent, toolEvent.Kind)
	require.NotNil(t, toolEvent.ToolCall)
	require.Equal(t, "call_1", toolEvent.ToolCall.ID)

	doneEvent := MapEvent(conversationapp.ReplyEvent{
		Kind:      conversationapp.ReplyDone,
		MessageID: msgID,
		Text:      "Hi.",
		Speech: &conversationapp.SpeechEvent{
			Signal:          conversationapp.SpeechFinal,
			Round:           1,
			FinalText:       "Hi.",
			AlreadyStreamed: true,
		},
	}, true, 7)
	require.Equal(t, voiceports.DialogueDone, doneEvent.Kind)
	require.Equal(t, "Hi.", doneEvent.Text)
	require.True(t, doneEvent.FromVoice)
	require.Equal(t, uint64(7), doneEvent.AdmissionSeq)
	require.NotNil(t, doneEvent.Speech)
	require.Equal(t, "Hi.", doneEvent.Speech.FinalText)
	require.True(t, doneEvent.Speech.AlreadyStreamed)
}
