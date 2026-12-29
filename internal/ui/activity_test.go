package ui_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
)

func testActivityFixture(
	t *testing.T,
) (domain.ConversationID, domain.MessageID, domain.Message, *domain.ActivityIndex, []domain.Message) {
	t.Helper()
	convID, err := domain.NewConversationID()
	require.NoError(t, err)
	userID, err := domain.NewMessageID()
	require.NoError(t, err)
	replyID, err := domain.NewMessageID()
	require.NoError(t, err)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	start := now.Add(time.Second)
	end := now.Add(2 * time.Second)
	duration := time.Second
	reasoningDuration := 500 * time.Millisecond
	toolDuration := 250 * time.Millisecond
	activity := &domain.ActivityIndex{
		Version: domain.ActivityIndexVersion,
		Entries: []domain.ActivityEntry{
			{
				ID:        "seg_1",
				Kind:      domain.ActivityKindReasoning,
				Round:     1,
				Placement: domain.ActivityPlacementRound,
				Range:     &domain.ActivityRange{Source: domain.ActivitySourceReasoning, Start: 0, End: 5},
				Timing: domain.ActivityTiming{
					Start:    &start,
					End:      &end,
					Duration: &reasoningDuration,
				},
			},
			{
				ID:        "seg_2",
				Kind:      domain.ActivityKindCommentary,
				Round:     1,
				Placement: domain.ActivityPlacementRound,
				Range:     &domain.ActivityRange{Source: domain.ActivitySourceText, Start: 0, End: 4},
			},
			{
				ID:        "call_1",
				Kind:      domain.ActivityKindAction,
				Round:     1,
				Placement: domain.ActivityPlacementToolBoundary,
				Timing: domain.ActivityTiming{
					Start:    &start,
					End:      &end,
					Duration: &toolDuration,
				},
				Metadata: &domain.ActivityMetadata{
					Kind:  "conversation",
					Label: "Create conversation",
					Icon:  "message-square-plus",
					Group: "conversation",
				},
			},
			{
				ID:        "seg_3",
				Kind:      domain.ActivityKindFinal,
				Round:     2,
				Placement: domain.ActivityPlacementRound,
				Range:     &domain.ActivityRange{Source: domain.ActivitySourceText, Start: 4, End: 9},
				Timing: domain.ActivityTiming{
					Start:    &start,
					End:      &end,
					Duration: &duration,
				},
			},
		},
		Rounds: []domain.ActivityRound{
			{Number: 1, Boundary: domain.ActivityBoundaryToolCalls},
			{Number: 2, Boundary: domain.ActivityBoundaryCompleted},
		},
	}
	user, err := domain.RestoreMessage(
		userID,
		domain.RoleUser,
		"hi",
		domain.MessageCompleted,
		now,
		now,
		domain.RestoredArtifacts{},
		nil,
	)
	require.NoError(t, err)
	reply, err := domain.RestoreMessage(
		replyID,
		domain.RoleAssistant,
		"pre final",
		domain.MessageCompleted,
		now,
		now,
		domain.RestoredArtifacts{
			Reasoning: "think",
			ToolCalls: []domain.ToolCallRecord{{
				ID:        "call_1",
				Name:      "create_conversation",
				Arguments: `{"title":"T"}`,
				Result:    `{"conversationId":"conv_x"}`,
				Status:    domain.ToolCallCompleted,
				Duration:  toolDuration,
			}},
			Activity: activity,
		},
		nil,
	)
	require.NoError(t, err)
	conv, err := domain.RestoreConversation(convID, "Chat", now, now, []domain.Message{user, reply})
	require.NoError(t, err)
	messages := conv.Messages()
	return convID, replyID, reply, messages[1].Activity(), messages
}

func TestChatServiceHistoryActivityDTO(t *testing.T) {
	convID, replyID, _, snapshot, activityMessages := testActivityFixture(t)
	legacyReplyID, err := domain.NewMessageID()
	require.NoError(t, err)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	legacyConvID, err := domain.NewConversationID()
	require.NoError(t, err)
	legacyConv, err := domain.NewConversation(legacyConvID, "Legacy", now)
	require.NoError(t, err)
	_, err = legacyConv.AppendUserMessage(mustMessageID(t), "hello", now)
	require.NoError(t, err)
	legacyMsg, err := domain.RestoreMessage(
		legacyReplyID,
		domain.RoleAssistant,
		"legacy answer",
		domain.MessageCompleted,
		now,
		now,
		domain.RestoredArtifacts{},
		nil,
	)
	require.NoError(t, err)
	legacyConv, err = domain.RestoreConversation(
		legacyConvID,
		"Legacy",
		now,
		now,
		append(legacyConv.Messages(), legacyMsg),
	)
	require.NoError(t, err)
	require.Nil(t, legacyConv.Messages()[1].Activity())

	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}}
	activityConv, err := domain.RestoreConversation(
		convID,
		"Chat",
		now,
		now,
		activityMessages,
	)
	require.NoError(t, err)
	backend.conversations[convID] = *activityConv
	backend.conversations[legacyConvID] = *legacyConv
	svc := ui.NewChatService(backend, &fakeEmitter{})

	convDTO, err := svc.GetConversation(string(convID))
	require.NoError(t, err)
	require.Len(t, convDTO.Messages, 2)
	msgDTO := convDTO.Messages[1]
	require.Equal(t, string(replyID), msgDTO.ID)
	require.NotNil(t, msgDTO.Activity)
	require.Equal(t, snapshot, mustDomainActivityFromDTO(t, msgDTO.Activity))
	require.Equal(t, "pre final", msgDTO.Content)
	require.Equal(t, "think", msgDTO.Reasoning)
	require.Len(t, msgDTO.Activity.Entries, 4)
	require.Equal(t, &ui.MessageActivityRange{Source: "text", Start: 4, End: 9}, msgDTO.Activity.Entries[3].Range)
	require.NotNil(t, msgDTO.Activity.Entries[0].Timing)
	require.NotNil(t, msgDTO.Activity.Entries[0].Timing.DurationMs)
	require.Equal(t, int64(500), *msgDTO.Activity.Entries[0].Timing.DurationMs)
	require.Equal(t, "conversation", msgDTO.Activity.Entries[2].Metadata.Kind)
	require.Equal(t, "Create conversation", msgDTO.Activity.Entries[2].Metadata.Label)

	legacyDTO, err := svc.GetConversation(string(legacyConvID))
	require.NoError(t, err)
	require.Nil(t, legacyDTO.Messages[1].Activity)
	payload, err := json.Marshal(legacyDTO.Messages[1])
	require.NoError(t, err)
	require.NotContains(t, string(payload), `"activity"`)
}

func mustMessageID(t *testing.T) domain.MessageID {
	t.Helper()
	id, err := domain.NewMessageID()
	require.NoError(t, err)
	return id
}

func mustDomainActivityFromDTO(t *testing.T, dto *ui.MessageActivity) *domain.ActivityIndex {
	t.Helper()
	require.NotNil(t, dto)
	index := &domain.ActivityIndex{
		Version: dto.Version,
		Entries: make([]domain.ActivityEntry, 0, len(dto.Entries)),
		Rounds:  make([]domain.ActivityRound, 0, len(dto.Rounds)),
	}
	for _, entry := range dto.Entries {
		converted := domain.ActivityEntry{
			ID:        entry.ID,
			Kind:      domain.ActivityKind(entry.Kind),
			Round:     entry.Round,
			Placement: domain.ActivityPlacement(entry.Placement),
		}
		if entry.Range != nil {
			converted.Range = &domain.ActivityRange{
				Source: domain.ActivitySource(entry.Range.Source),
				Start:  entry.Range.Start,
				End:    entry.Range.End,
			}
		}
		if entry.Timing != nil {
			converted.Timing = domain.ActivityTiming{
				Start: entry.Timing.StartedAt,
				End:   entry.Timing.EndedAt,
			}
			if entry.Timing.DurationMs != nil {
				duration := time.Duration(*entry.Timing.DurationMs) * time.Millisecond
				converted.Timing.Duration = &duration
			}
		}
		if entry.Metadata != nil {
			converted.Metadata = &domain.ActivityMetadata{
				Kind:  entry.Metadata.Kind,
				Label: entry.Metadata.Label,
				Icon:  entry.Metadata.Icon,
				Group: entry.Metadata.Group,
			}
		}
		index.Entries = append(index.Entries, converted)
	}
	for _, round := range dto.Rounds {
		converted := domain.ActivityRound{
			Number:   round.Number,
			Boundary: domain.ActivityBoundary(round.Boundary),
		}
		if round.Timing != nil {
			converted.Timing = domain.ActivityTiming{
				Start: round.Timing.StartedAt,
				End:   round.Timing.EndedAt,
			}
			if round.Timing.DurationMs != nil {
				duration := time.Duration(*round.Timing.DurationMs) * time.Millisecond
				converted.Timing.Duration = &duration
			}
		}
		index.Rounds = append(index.Rounds, converted)
	}
	return index
}

func TestChatServiceLiveActivityOrderAndMove(t *testing.T) {
	_, replyID, _, snapshot, _ := testActivityFixture(t)
	originID, err := domain.NewConversationID()
	require.NoError(t, err)
	destID, err := domain.NewConversationID()
	require.NoError(t, err)
	userID := mustMessageID(t)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)

	reasoningEntry := snapshot.Entries[0]
	toolEntry := snapshot.Entries[2]
	finalEntry := domain.ActivityEntry{
		ID:        "seg_2",
		Kind:      domain.ActivityKindFinal,
		Round:     2,
		Placement: domain.ActivityPlacementRound,
		Range:     &domain.ActivityRange{Source: domain.ActivitySourceText, Start: 0, End: 3},
	}
	commentaryEntry := domain.ActivityEntry{
		ID:        "seg_2",
		Kind:      domain.ActivityKindCommentary,
		Round:     2,
		Placement: domain.ActivityPlacementRound,
		Range:     &domain.ActivityRange{Source: domain.ActivitySourceText, Start: 0, End: 3},
	}
	round1 := domain.ActivityRound{Number: 1, Boundary: domain.ActivityBoundaryToolCalls}
	round2Open := domain.ActivityRound{Number: 2, Boundary: domain.ActivityBoundaryOpen}
	round2Done := domain.ActivityRound{Number: 2, Boundary: domain.ActivityBoundaryCompleted}

	exchangeAssistant := snapshot
	exchangeReply, err := domain.RestoreMessage(
		replyID,
		domain.RoleAssistant,
		"pre final",
		domain.MessageStreaming,
		now,
		now,
		domain.RestoredArtifacts{
			Reasoning: "think",
			ToolCalls: []domain.ToolCallRecord{{
				ID:        "call_1",
				Name:      "create_conversation",
				Arguments: `{"title":"T"}`,
				Result:    `{"conversationId":"conv_x"}`,
				Status:    domain.ToolCallCompleted,
				Duration:  250 * time.Millisecond,
			}},
			Activity: exchangeAssistant,
		},
		nil,
	)
	require.NoError(t, err)
	exchangeUser, err := domain.RestoreMessage(
		userID,
		domain.RoleUser,
		"hi",
		domain.MessageCompleted,
		now,
		now,
		domain.RestoredArtifacts{},
		nil,
	)
	require.NoError(t, err)

	stream := &scriptedReplyStream{events: []conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, ConversationID: originID, MessageID: replyID, UserMessageIDs: []domain.MessageID{userID}},
		{
			Kind:            conversationapp.ReplyReasoning,
			ConversationID:  originID,
			MessageID:       replyID,
			Reasoning:       "think",
			ActivityEntries: []domain.ActivityEntry{reasoningEntry},
			ActivityRounds:  []domain.ActivityRound{round1},
		},
		{
			Kind:                 conversationapp.ReplyConversationCreated,
			ConversationID:       destID,
			MessageID:            replyID,
			Title:                "Moved",
			OriginConversationID: originID,
			OriginDeleted:        true,
			Exchange:             []domain.Message{exchangeUser, exchangeReply},
		},
		{
			Kind:            conversationapp.ReplyToolCall,
			ConversationID:  destID,
			MessageID:       replyID,
			ToolCall:        &domain.ToolCallRecord{ID: "call_1", Name: "create_conversation", Arguments: `{"title":"T"}`, Result: `{"conversationId":"conv_x"}`, Status: domain.ToolCallCompleted, Duration: 250 * time.Millisecond},
			ActivityEntries: []domain.ActivityEntry{toolEntry},
		},
		{
			Kind:            conversationapp.ReplyDelta,
			ConversationID:  destID,
			MessageID:       replyID,
			Delta:           "Hi.",
			ActivityEntries: []domain.ActivityEntry{commentaryEntry},
			ActivityRounds:  []domain.ActivityRound{round2Open},
		},
		{
			Kind:            conversationapp.ReplyDone,
			ConversationID:  destID,
			MessageID:       replyID,
			Text:            "preHi.",
			ActivityEntries: []domain.ActivityEntry{finalEntry},
			ActivityRounds:  []domain.ActivityRound{round2Done},
		},
	}}
	backend := &fakeChatBackend{
		conversations: map[domain.ConversationID]domain.Conversation{},
		stream:        stream,
	}
	emitter := &fakeEmitter{}
	svc := ui.NewChatService(backend, emitter)
	gotID, err := svc.SendMessage(string(originID), "hi")
	require.NoError(t, err)
	require.Equal(t, string(replyID), gotID)

	require.Eventually(t, func() bool {
		return len(emitter.snapshot()) == 9
	}, time.Second, 10*time.Millisecond)
	events := emitter.snapshot()
	require.Equal(t, []string{
		ui.EventReplyReasoning,
		ui.EventReplyActivity,
		ui.EventConversationCreated,
		ui.EventReplyTool,
		ui.EventReplyActivity,
		ui.EventReplyDelta,
		ui.EventReplyActivity,
		ui.EventReplyActivity,
		ui.EventReplyDone,
	}, eventNames(events))

	reasoningActivity := events[1].Data.(ui.ReplyActivityPayload)
	require.Equal(t, string(originID), reasoningActivity.ConversationID)
	require.Equal(t, string(replyID), reasoningActivity.MessageID)
	require.Equal(t, "seg_1", reasoningActivity.Entries[0].ID)
	require.Equal(t, round1, domainRound(t, reasoningActivity.Rounds[0]))

	created := events[2].Data.(ui.ConversationCreatedPayload)
	require.Equal(t, string(destID), created.ConversationID)
	require.Len(t, created.Messages, 2)
	require.NotNil(t, created.Messages[1].Activity)
	require.Equal(t, snapshot, mustDomainActivityFromDTO(t, created.Messages[1].Activity))

	toolActivity := events[4].Data.(ui.ReplyActivityPayload)
	require.Equal(t, string(destID), toolActivity.ConversationID)
	require.Equal(t, "call_1", toolActivity.Entries[0].ID)
	require.Equal(t, "action", toolActivity.Entries[0].Kind)

	deltaActivity := events[6].Data.(ui.ReplyActivityPayload)
	require.Equal(t, string(destID), deltaActivity.ConversationID)
	require.Equal(t, "seg_2", deltaActivity.Entries[0].ID)
	require.Equal(t, "commentary", deltaActivity.Entries[0].Kind)

	terminalActivity := events[7].Data.(ui.ReplyActivityPayload)
	require.Equal(t, "seg_2", terminalActivity.Entries[0].ID)
	require.Equal(t, "final", terminalActivity.Entries[0].Kind)
	require.Equal(t, "completed", terminalActivity.Rounds[0].Boundary)
	require.Equal(t, ui.EventReplyDone, events[8].Name)

	// Live activity payloads never duplicate canonical payload strings.
	for _, index := range []int{1, 4, 6, 7} {
		raw, marshalErr := json.Marshal(events[index].Data)
		require.NoError(t, marshalErr)
		for _, payload := range []string{"think", `{"title":"T"}`, "conv_x", "Hi."} {
			require.NotContains(t, string(raw), payload)
		}
	}
}

func eventNames(events []recordedEvent) []string {
	out := make([]string, len(events))
	for i, ev := range events {
		out[i] = ev.Name
	}
	return out
}

func domainRound(t *testing.T, round ui.MessageActivityRound) domain.ActivityRound {
	t.Helper()
	return domain.ActivityRound{
		Number:   round.Number,
		Boundary: domain.ActivityBoundary(round.Boundary),
	}
}

func TestVoiceTextActivityParity(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	duration := int64(120)
	entries := []domain.ActivityEntry{
		{
			ID:        "seg_1",
			Kind:      domain.ActivityKindReasoning,
			Round:     1,
			Placement: domain.ActivityPlacementRound,
			Range:     &domain.ActivityRange{Source: domain.ActivitySourceReasoning, Start: 0, End: 5},
			Timing:    domain.ActivityTiming{Start: &now, End: &now, Duration: func() *time.Duration { d := time.Duration(duration) * time.Millisecond; return &d }()},
		},
		{
			ID:        "call_1",
			Kind:      domain.ActivityKindAction,
			Round:     1,
			Placement: domain.ActivityPlacementToolBoundary,
			Metadata:  &domain.ActivityMetadata{Kind: "conversation", Label: "Create conversation", Icon: "message-square-plus", Group: "conversation"},
		},
		{
			ID:        "seg_2",
			Kind:      domain.ActivityKindFinal,
			Round:     2,
			Placement: domain.ActivityPlacementRound,
			Range:     &domain.ActivityRange{Source: domain.ActivitySourceText, Start: 0, End: 3},
		},
	}
	rounds := []domain.ActivityRound{
		{Number: 1, Boundary: domain.ActivityBoundaryToolCalls},
		{Number: 2, Boundary: domain.ActivityBoundaryCompleted},
	}
	convID, err := domain.NewConversationID()
	require.NoError(t, err)
	msgID, err := domain.NewMessageID()
	require.NoError(t, err)
	toolCall := domain.ToolCallRecord{
		ID:        "call_1",
		Name:      "create_conversation",
		Arguments: `{"title":"T"}`,
		Result:    `{"conversationId":"conv_x"}`,
		Status:    domain.ToolCallCompleted,
		Duration:  250 * time.Millisecond,
		Truncated: false,
	}

	stream := &scriptedReplyStream{events: []conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, ConversationID: convID, MessageID: msgID},
		{
			Kind:            conversationapp.ReplyReasoning,
			ConversationID:  convID,
			MessageID:       msgID,
			Reasoning:       "think",
			ActivityEntries: []domain.ActivityEntry{entries[0]},
			ActivityRounds:  []domain.ActivityRound{rounds[1]},
		},
		{
			Kind:            conversationapp.ReplyToolCall,
			ConversationID:  convID,
			MessageID:       msgID,
			ToolCall:        &toolCall,
			ActivityEntries: []domain.ActivityEntry{entries[1]},
		},
		{
			Kind:            conversationapp.ReplyDelta,
			ConversationID:  convID,
			MessageID:       msgID,
			Delta:           "Hi.",
			ActivityEntries: []domain.ActivityEntry{entries[2]},
		},
		{
			Kind:            conversationapp.ReplyDone,
			ConversationID:  convID,
			MessageID:       msgID,
			Text:            "Hi.",
			ActivityEntries: []domain.ActivityEntry{entries[2]},
			ActivityRounds:  []domain.ActivityRound{rounds[1]},
		},
	}}
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}, stream: stream}
	textEmitter := &fakeEmitter{}
	textSvc := ui.NewChatService(backend, textEmitter)
	_, err = textSvc.SendMessage(string(convID), "hi")
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(textEmitter.snapshot()) == 8 }, time.Second, 10*time.Millisecond)
	textEvents := textEmitter.snapshot()

	voiceEmitter := &fakeEmitter{}
	voiceSink := ui.NewVoiceEventSink(voiceEmitter)
	voiceSink.VoiceReplyReasoning(voiceapp.VoiceReplyReasoningEvent{
		ConversationID: string(convID),
		MessageID:      string(msgID),
		Delta:          "think",
	})
	voiceSink.VoiceReplyActivity(voiceapp.VoiceReplyActivityEvent{
		ConversationID: string(convID),
		MessageID:      string(msgID),
		Entries:        voiceEntries(entries[0:1]),
		Rounds:         voiceRounds(rounds[1:]),
	})
	voiceSink.VoiceReplyToolCall(voiceapp.VoiceReplyToolCallEvent{
		ConversationID: string(convID),
		MessageID:      string(msgID),
		Call: voiceapp.VoiceMessageToolCall{
			ID:         toolCall.ID,
			Name:       toolCall.Name,
			Arguments:  toolCall.Arguments,
			Result:     toolCall.Result,
			Status:     string(toolCall.Status),
			IsError:    toolCall.IsError,
			DurationMs: toolCall.Duration.Milliseconds(),
			Truncated:  toolCall.Truncated,
		},
	})
	voiceSink.VoiceReplyActivity(voiceapp.VoiceReplyActivityEvent{
		ConversationID: string(convID),
		MessageID:      string(msgID),
		Entries:        voiceEntries(entries[1:2]),
	})
	voiceSink.VoiceReplyDelta(voiceapp.VoiceReplyDeltaEvent{
		ConversationID: string(convID),
		MessageID:      string(msgID),
		Delta:          "Hi.",
	})
	voiceSink.VoiceReplyActivity(voiceapp.VoiceReplyActivityEvent{
		ConversationID: string(convID),
		MessageID:      string(msgID),
		Entries:        voiceEntries(entries[2:3]),
	})
	voiceSink.VoiceReplyActivity(voiceapp.VoiceReplyActivityEvent{
		ConversationID: string(convID),
		MessageID:      string(msgID),
		Entries:        voiceEntries(entries[2:3]),
		Rounds:         voiceRounds(rounds[1:]),
	})
	voiceSink.VoiceReplyDone(voiceapp.VoiceReplyDoneEvent{
		ConversationID: string(convID),
		MessageID:      string(msgID),
		Text:           "Hi.",
	})
	voiceEvents := voiceEmitter.snapshot()

	require.Len(t, voiceEvents, len(textEvents))
	for i := range textEvents {
		require.Equal(t, textEvents[i].Name, voiceEvents[i].Name, "event %d name", i)
		textJSON, marshalErr := json.Marshal(textEvents[i].Data)
		require.NoError(t, marshalErr)
		voiceJSON, marshalErr := json.Marshal(voiceEvents[i].Data)
		require.NoError(t, marshalErr)
		require.JSONEq(t, string(textJSON), string(voiceJSON), "event %d payload", i)
	}
}

func voiceEntries(entries []domain.ActivityEntry) []voiceapp.VoiceActivityEntry {
	out := make([]voiceapp.VoiceActivityEntry, 0, len(entries))
	for _, entry := range entries {
		dto := voiceapp.VoiceActivityEntry{
			ID:        entry.ID,
			Kind:      string(entry.Kind),
			Round:     entry.Round,
			Placement: string(entry.Placement),
		}
		if entry.Range != nil {
			dto.Range = &voiceapp.VoiceActivityRange{
				Source: string(entry.Range.Source),
				Start:  entry.Range.Start,
				End:    entry.Range.End,
			}
		}
		if entry.Timing.Start != nil || entry.Timing.End != nil || entry.Timing.Duration != nil {
			timing := &voiceapp.VoiceActivityTiming{
				StartedAt: entry.Timing.Start,
				EndedAt:   entry.Timing.End,
			}
			if entry.Timing.Duration != nil {
				ms := entry.Timing.Duration.Milliseconds()
				timing.DurationMs = &ms
			}
			dto.Timing = timing
		}
		if entry.Metadata != nil {
			dto.Metadata = &voiceapp.VoiceActivityMetadata{
				Kind:  entry.Metadata.Kind,
				Label: entry.Metadata.Label,
				Icon:  entry.Metadata.Icon,
				Group: entry.Metadata.Group,
			}
		}
		out = append(out, dto)
	}
	return out
}

func voiceRounds(rounds []domain.ActivityRound) []voiceapp.VoiceActivityRound {
	out := make([]voiceapp.VoiceActivityRound, 0, len(rounds))
	for _, round := range rounds {
		out = append(out, voiceapp.VoiceActivityRound{
			Number:   round.Number,
			Boundary: string(round.Boundary),
		})
	}
	return out
}
