package ui_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/ui"
	usageapp "github.com/lynvael/Lily/internal/usage/app"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
)

func TestChatServiceSendAndCancelReply(t *testing.T) {
	id, err := domain.NewMessageID()
	require.NoError(t, err)
	backend := &fakeChatBackend{replyID: id}
	svc := ui.NewChatService(backend, &emitter{})
	got, err := svc.SendMessage("hello")
	require.NoError(t, err)
	require.Equal(t, string(id), got)
	require.Equal(t, "hello", backend.sentText)
	require.NoError(t, svc.CancelReply(string(id)))
	require.Equal(t, id, backend.cancelled)
	require.Error(t, svc.CancelReply("bad"))
	require.Equal(t, id, backend.cancelled)
}

func TestChatServiceSendMessageErrors(t *testing.T) {
	boom := errors.New("provider down")
	svc := ui.NewChatService(&fakeChatBackend{sendErr: boom}, &emitter{})
	_, err := svc.SendMessage("hello")
	require.ErrorIs(t, err, boom)
	require.ErrorContains(t, err, "ui: send message")

	cancelErr := errors.New("cancel failed")
	id, err := domain.NewMessageID()
	require.NoError(t, err)
	svc = ui.NewChatService(&fakeChatBackend{cancelErr: cancelErr}, &emitter{})
	err = svc.CancelReply(string(id))
	require.ErrorIs(t, err, cancelErr)
	require.ErrorContains(t, err, "ui: cancel reply "+string(id))
}

func TestChatServiceGetHistoryNormalizesAndMaps(t *testing.T) {
	userID, err := domain.NewMessageID()
	require.NoError(t, err)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	user, err := domain.RestoreMessage(userID, domain.RoleUser, "hi", domain.MessageCompleted, now, now, domain.RestoredArtifacts{}, nil)
	require.NoError(t, err)
	stats, err := domain.NewReplyStats("m", "p", 4096, []domain.ReplyStep{{
		Kind: domain.StepModel, Duration: time.Second,
		Usage: domain.Usage{PromptTokens: 10, CompletionTokens: 5}, UsageKnown: true,
	}})
	require.NoError(t, err)
	backend := &fakeChatBackend{
		page: convports.HistoryPage{
			Messages:    []convports.HistoryMessage{{Seq: 2, Message: user}},
			OlderCursor: "o", NewerCursor: "n",
		},
		latest: stats,
	}
	cost := int64(123)
	costs := &fakeCosts{costs: map[string]usagedomain.MessageCost{
		string(userID): {Micros: cost},
	}}
	svc := ui.NewChatService(backend, &emitter{}, ui.WithMessageCosts(costs))
	got, err := svc.GetHistory("c", "newer", 500)
	require.NoError(t, err)
	require.Equal(t, convports.PageDirection("newer"), backend.historyQuery.Direction)
	require.Equal(t, convports.MaxHistoryLimit, backend.historyQuery.Limit)
	require.Equal(t, "c", backend.historyQuery.Cursor)
	require.Len(t, got.Messages, 1)
	require.Equal(t, string(userID), got.Messages[0].ID)
	require.Equal(t, "o", got.OlderCursor)
	require.Equal(t, "n", got.NewerCursor)
	require.NotNil(t, got.Context)
	require.Contains(t, costs.requestedIDs(), string(userID))
	_, err = svc.GetHistory("", "older", 0)
	require.NoError(t, err)
	require.Equal(t, convports.DefaultHistoryLimit, backend.historyQuery.Limit)
	_, err = svc.GetHistory("", "sideways", 10)
	require.Error(t, err)
}

func TestChatServiceGetHistoryErrors(t *testing.T) {
	boom := errors.New("stats fail")
	backend := &fakeChatBackend{latestErr: boom}
	svc := ui.NewChatService(backend, &emitter{})
	_, err := svc.GetHistory("", "", 10)
	require.ErrorIs(t, err, boom)
	require.ErrorContains(t, err, "ui: get history context")

	historyErr := errors.New("history fail")
	backend = &fakeChatBackend{historyErr: historyErr}
	svc = ui.NewChatService(backend, &emitter{})
	_, err = svc.GetHistory("", "", 10)
	require.ErrorIs(t, err, historyErr)
	require.ErrorContains(t, err, "ui: get history")

	_, err = svc.GetHistory("", "sideways", 10)
	require.Error(t, err)
	require.ErrorContains(t, err, "ui: get history")
}

func TestChatServiceGetHistoryArtifacts(t *testing.T) {
	userID, err := domain.NewMessageID()
	require.NoError(t, err)
	assistantID, err := domain.NewMessageID()
	require.NoError(t, err)

	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	user, err := domain.RestoreMessage(
		userID, domain.RoleUser, "hi", domain.MessageCompleted,
		now, now, domain.RestoredArtifacts{}, nil,
	)
	require.NoError(t, err)
	assistant, err := domain.RestoreMessage(
		assistantID, domain.RoleAssistant, "hello", domain.MessageCompleted,
		now, now, domain.RestoredArtifacts{
			Reasoning: "plan",
			ToolCalls: []domain.ToolCallRecord{{
				ID:        "call_1",
				Name:      "calculator",
				Arguments: `{"v":1}`,
				Result:    `{"ok":true}`,
				Status:    domain.ToolCallCompleted,
				Duration:  1200 * time.Millisecond,
				Truncated: true,
			}},
		}, nil,
	)
	require.NoError(t, err)

	backend := &fakeChatBackend{
		page: convports.HistoryPage{Messages: []convports.HistoryMessage{
			{Seq: 1, Message: user},
			{Seq: 2, Message: assistant},
		}},
	}
	svc := ui.NewChatService(backend, &emitter{})

	got, err := svc.GetHistory("", "", 10)
	require.NoError(t, err)
	require.Len(t, got.Messages, 2)

	userDTO := got.Messages[0]
	require.Empty(t, userDTO.Reasoning)
	require.NotNil(t, userDTO.ToolCalls)
	require.Empty(t, userDTO.ToolCalls)

	assistantDTO := got.Messages[1]
	require.Equal(t, "plan", assistantDTO.Reasoning)
	require.Equal(t, []ui.MessageToolCall{{
		ID:         "call_1",
		Name:       "calculator",
		Arguments:  `{"v":1}`,
		Result:     `{"ok":true}`,
		Status:     "completed",
		DurationMs: 1200,
		Truncated:  true,
	}}, assistantDTO.ToolCalls)

	userPayload, err := json.Marshal(userDTO)
	require.NoError(t, err)
	require.NotContains(t, string(userPayload), `"reasoning"`)
	require.Contains(t, string(userPayload), `"toolCalls":[]`)

	assistantPayload, err := json.Marshal(assistantDTO)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"id":"`+string(assistantID)+`",
		"role":"assistant",
		"content":"hello",
		"reasoning":"plan",
		"toolCalls":[{
			"id":"call_1",
			"name":"calculator",
			"arguments":"{\"v\":1}",
			"result":"{\"ok\":true}",
			"status":"completed",
			"durationMs":1200,
			"truncated":true
		}],
		"status":"completed",
		"createdAt":"`+now.Format(time.RFC3339)+`",
		"updatedAt":"`+now.Format(time.RFC3339)+`",
		"stats":null
	}`, string(assistantPayload))
}

func TestReplyEventSinkMapsStartedAndTerminalPayloadsWithoutConversationID(t *testing.T) {
	id, err := domain.NewMessageID()
	require.NoError(t, err)
	em := &emitter{}
	sink := ui.NewReplyEventSink(em, nil)
	sink.EmitReplyEvent(conversationapp.ReplyEvent{Kind: conversationapp.ReplyStarted, MessageID: id})
	sink.EmitReplyEvent(conversationapp.ReplyEvent{Kind: conversationapp.ReplyDelta, MessageID: id, Delta: "x"})
	stats, err := domain.NewReplyStats("m", "p", 1, []domain.ReplyStep{{Kind: domain.StepModel, Duration: time.Second}})
	require.NoError(t, err)
	sink.EmitReplyEvent(conversationapp.ReplyEvent{
		Kind: conversationapp.ReplyDone, MessageID: id, Text: "x", Stats: stats,
		CreatedAt: time.Unix(1, 0).UTC(), UpdatedAt: time.Unix(2, 0).UTC(),
	})
	events := em.snapshot()
	require.Len(t, events, 3)
	require.Equal(t, ui.EventReplyStarted, events[0].name)
	raw, err := json.Marshal(events[0].data)
	require.NoError(t, err)
	require.JSONEq(t, `{"messageId":"`+string(id)+`"}`, string(raw))
	require.NotContains(t, string(raw), "conversationId")
	require.Equal(t, ui.EventReplyDelta, events[1].name)
	require.Equal(t, ui.EventReplyDone, events[2].name)
	for _, ev := range events {
		encoded, marshalErr := json.Marshal(ev.data)
		require.NoError(t, marshalErr)
		require.NotContains(t, string(encoded), "conversationId")
	}
}

func TestReplyEventSinkReasoningAndToolEvents(t *testing.T) {
	id, err := domain.NewMessageID()
	require.NoError(t, err)
	em := &emitter{}
	sink := ui.NewReplyEventSink(em, nil)
	sink.EmitReplyEvent(conversationapp.ReplyEvent{
		Kind: conversationapp.ReplyReasoning, MessageID: id, Reasoning: "think",
	})
	sink.EmitReplyEvent(conversationapp.ReplyEvent{
		Kind:      conversationapp.ReplyToolCall,
		MessageID: id,
		ToolCall: &domain.ToolCallRecord{
			ID:        "call_1",
			Name:      "calculator",
			Arguments: `{"v":1}`,
			Result:    `{"ok":true}`,
			Status:    domain.ToolCallCompleted,
			Duration:  1500 * time.Millisecond,
		},
	})
	sink.EmitReplyEvent(conversationapp.ReplyEvent{
		Kind: conversationapp.ReplyDone, MessageID: id, Text: "Hi",
	})

	events := em.snapshot()
	require.Equal(t, []string{ui.EventReplyReasoning, ui.EventReplyTool, ui.EventReplyDone}, eventNames(events))

	reasoning, ok := events[0].data.(ui.ReplyReasoningPayload)
	require.True(t, ok)
	require.Equal(t, string(id), reasoning.MessageID)
	require.Equal(t, "think", reasoning.Delta)
	rawReasoning, err := json.Marshal(reasoning)
	require.NoError(t, err)
	require.JSONEq(t, `{"messageId":"`+string(id)+`","delta":"think"}`, string(rawReasoning))

	toolCall, ok := events[1].data.(ui.ReplyToolCallPayload)
	require.True(t, ok)
	require.Equal(t, string(id), toolCall.MessageID)
	require.Equal(t, ui.MessageToolCall{
		ID:         "call_1",
		Name:       "calculator",
		Arguments:  `{"v":1}`,
		Result:     `{"ok":true}`,
		Status:     "completed",
		DurationMs: 1500,
	}, toolCall.Call)
	payload, err := json.Marshal(toolCall)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"messageId":"`+string(id)+`",
		"call":{
			"id":"call_1",
			"name":"calculator",
			"arguments":"{\"v\":1}",
			"result":"{\"ok\":true}",
			"status":"completed",
			"durationMs":1500
		}
	}`, string(payload))
	require.Equal(t, ui.EventReplyDone, events[2].name)
}

func TestReplyEventSinkFailedPayload(t *testing.T) {
	id, err := domain.NewMessageID()
	require.NoError(t, err)
	em := &emitter{}
	sink := ui.NewReplyEventSink(em, nil)
	sink.EmitReplyEvent(conversationapp.ReplyEvent{
		Kind: conversationapp.ReplyFailed, MessageID: id, Err: errors.New("provider down"),
	})
	sink.EmitReplyEvent(conversationapp.ReplyEvent{
		Kind: conversationapp.ReplyFailed, MessageID: id,
	})
	sink.EmitReplyEvent(conversationapp.ReplyEvent{
		Kind: conversationapp.ReplyCancelled, MessageID: id,
	})

	events := em.snapshot()
	require.Len(t, events, 3)
	require.Equal(t, ui.EventReplyFailed, events[0].name)
	failed, ok := events[0].data.(ui.ReplyFailedPayload)
	require.True(t, ok)
	require.Equal(t, string(id), failed.MessageID)
	require.Equal(t, "provider down", failed.Error)
	require.Nil(t, failed.Stats)
	raw, err := json.Marshal(failed)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "stats")

	failedNoErr, ok := events[1].data.(ui.ReplyFailedPayload)
	require.True(t, ok)
	require.Equal(t, "reply failed", failedNoErr.Error)

	require.Equal(t, ui.EventReplyCancelled, events[2].name)
	cancelled, ok := events[2].data.(ui.ReplyCancelledPayload)
	require.True(t, ok)
	require.Equal(t, string(id), cancelled.MessageID)
	require.Nil(t, cancelled.Stats)
}

func TestReplyEventSinkNilEmitter(t *testing.T) {
	id, err := domain.NewMessageID()
	require.NoError(t, err)
	sink := ui.NewReplyEventSink(nil, nil)
	require.NotPanics(t, func() {
		sink.EmitReplyEvent(conversationapp.ReplyEvent{Kind: conversationapp.ReplyStarted, MessageID: id})
		sink.EmitReplyEvent(conversationapp.ReplyEvent{Kind: conversationapp.ReplyDelta, MessageID: id, Delta: "x"})
		sink.EmitReplyEvent(conversationapp.ReplyEvent{Kind: conversationapp.ReplyReasoning, MessageID: id, Reasoning: "think"})
		sink.EmitReplyEvent(conversationapp.ReplyEvent{
			Kind: conversationapp.ReplyToolCall, MessageID: id,
			ToolCall: &domain.ToolCallRecord{ID: "call_1", Name: "calculator"},
		})
		sink.EmitReplyEvent(conversationapp.ReplyEvent{Kind: conversationapp.ReplyDone, MessageID: id, Text: "x"})
		sink.EmitReplyEvent(conversationapp.ReplyEvent{Kind: conversationapp.ReplyFailed, MessageID: id})
		sink.EmitReplyEvent(conversationapp.ReplyEvent{Kind: conversationapp.ReplyCancelled, MessageID: id})
	})
}

func TestReplyEventSinkEmitterPanicDoesNotStopEvents(t *testing.T) {
	id, err := domain.NewMessageID()
	require.NoError(t, err)
	em := &panicOnceEmitter{}
	sink := ui.NewReplyEventSink(em, nil)
	require.NotPanics(t, func() {
		sink.EmitReplyEvent(conversationapp.ReplyEvent{
			Kind:      conversationapp.ReplyDelta,
			MessageID: id,
			Delta:     "Hi",
			ActivityEntries: []domain.ActivityEntry{{
				ID:        "seg_1",
				Kind:      domain.ActivityKindCommentary,
				Round:     1,
				Placement: domain.ActivityPlacementRound,
				Range:     &domain.ActivityRange{Source: domain.ActivitySourceText, Start: 0, End: 2},
			}},
		})
		sink.EmitReplyEvent(conversationapp.ReplyEvent{Kind: conversationapp.ReplyDone, MessageID: id, Text: "Hi"})
	})
	events := em.snapshot()
	require.Equal(t, []string{ui.EventReplyDelta, ui.EventReplyActivity, ui.EventReplyDone}, eventNames(events))
}

func TestUsageServiceSummaryAndMessages(t *testing.T) {
	usage := &fakeUsageBackend{
		summary: usageapp.GlobalSummary{
			Summary:      usagedomain.Summary{Overall: usagedomain.OverallTotals{LLMCalls: 2}},
			Unattributed: []usagedomain.MessageKindUsage{{Kind: usagedomain.KindLLM, Calls: 1}},
		},
	}
	svc := ui.NewUsageService(usage)
	summary, err := svc.GetUsageSummary()
	require.NoError(t, err)
	require.Equal(t, 2, summary.Overall.LLMCalls)
	require.Len(t, summary.Unattributed, 1)
	require.NotNil(t, summary.Profiles)

	id, err := domain.NewMessageID()
	require.NoError(t, err)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	stats, err := domain.NewReplyStats("m", "p", 4096, []domain.ReplyStep{{Kind: domain.StepModel, Duration: time.Second}})
	require.NoError(t, err)
	msg, err := domain.RestoreMessage(id, domain.RoleAssistant, "answer", domain.MessageCompleted, now, now, domain.RestoredArtifacts{}, stats)
	require.NoError(t, err)
	history := &fakeHistoryReader{page: convports.HistoryPage{
		Messages: []convports.HistoryMessage{{Seq: 3, Message: msg}}, OlderCursor: "o",
	}}
	usage.details = usageapp.MessageUsageDetails{
		Report: usagedomain.MessageUsageReport{
			Messages:     []usagedomain.MessageUsage{{MessageID: string(id), Groups: []usagedomain.MessageKindUsage{{Kind: usagedomain.KindLLM, Calls: 1}}}},
			Unattributed: []usagedomain.MessageKindUsage{},
		},
		Costs: map[string]usagedomain.MessageCost{},
	}
	svc = ui.NewUsageService(usage, ui.WithHistoryReader(history))
	page, err := svc.GetUsageMessages("", "older", 10)
	require.NoError(t, err)
	require.Equal(t, []string{string(id)}, usage.ids)
	require.Len(t, page.Messages, 1)
	require.Equal(t, "o", page.OlderCursor)
	require.NotNil(t, page.Messages[0].Reply)
}

func TestVoiceServiceTargetFreeMicAndStopPlayback(t *testing.T) {
	backend := &fakeVoiceBackend{intentResult: true, status: voiceapp.VoiceStatus{Available: true, PlaybackMessageID: "msg_1"}}
	svc := ui.NewVoiceService(backend)
	applied, err := svc.SetMicIntent(7, true)
	require.NoError(t, err)
	require.True(t, applied)
	require.Equal(t, int64(7), backend.seq)
	require.True(t, backend.enabled)
	status := svc.GetVoiceStatus()
	require.Equal(t, "msg_1", status.PlaybackMessageID)
	require.NoError(t, svc.StopPlayback("msg_1"))
	require.Equal(t, "msg_1", backend.stopped)
}

func TestVoiceEventPayloadsHaveNoConversationID(t *testing.T) {
	em := &emitter{}
	sink := ui.NewVoiceEventSink(em)
	sink.VoiceState(voiceapp.VoiceStateEvent{State: "speaking", SessionID: "s", PlaybackMessageID: "m"})
	sink.VoiceTranscript(voiceapp.VoiceTranscriptEvent{Text: "hi"})
	sink.VoiceInterruption(voiceapp.VoiceInterruptionEvent{SessionID: "s", Decision: "yield", Transcript: "hi"})
	for _, ev := range em.snapshot() {
		raw, err := json.Marshal(ev.data)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "conversationId")
	}
}
