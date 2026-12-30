package ui_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/ui"
)

func testActivityFixture(
	t *testing.T,
) (domain.MessageID, *domain.ActivityIndex, []domain.Message) {
	t.Helper()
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
					Kind:  "utility",
					Label: "Calculate",
					Icon:  "calculator",
					Group: "tools",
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
				Name:      "calculator",
				Arguments: `{"v":1}`,
				Result:    `{"ok":true}`,
				Status:    domain.ToolCallCompleted,
				Duration:  toolDuration,
			}},
			Activity: activity,
		},
		nil,
	)
	require.NoError(t, err)
	return replyID, reply.Activity(), []domain.Message{user, reply}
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

func TestChatServiceHistoryActivityDTO(t *testing.T) {
	replyID, snapshot, messages := testActivityFixture(t)
	legacyReplyID, err := domain.NewMessageID()
	require.NoError(t, err)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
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
	require.Nil(t, legacyMsg.Activity())

	backend := &fakeChatBackend{page: convports.HistoryPage{
		Messages: []convports.HistoryMessage{
			{Seq: 1, Message: messages[0]},
			{Seq: 2, Message: messages[1]},
			{Seq: 3, Message: legacyMsg},
		},
		OlderCursor: "older", NewerCursor: "newer",
	}}
	svc := ui.NewChatService(backend, &emitter{})

	page, err := svc.GetHistory("", "", 10)
	require.NoError(t, err)
	require.Equal(t, "older", page.OlderCursor)
	require.Equal(t, "newer", page.NewerCursor)
	require.Len(t, page.Messages, 3)
	require.Nil(t, page.Messages[0].Activity)
	msgDTO := page.Messages[1]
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
	require.Equal(t, "utility", msgDTO.Activity.Entries[2].Metadata.Kind)
	require.Equal(t, "Calculate", msgDTO.Activity.Entries[2].Metadata.Label)
	require.Equal(t, "tool_calls", msgDTO.Activity.Rounds[0].Boundary)
	require.Equal(t, "completed", msgDTO.Activity.Rounds[1].Boundary)

	legacyDTO := page.Messages[2]
	require.Nil(t, legacyDTO.Activity)
	payload, err := json.Marshal(legacyDTO)
	require.NoError(t, err)
	require.NotContains(t, string(payload), `"activity"`)
}

func TestReplyEventSinkLiveActivityOrder(t *testing.T) {
	replyID, snapshot, _ := testActivityFixture(t)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)

	reasoningEntry := snapshot.Entries[0]
	commentaryEntry := snapshot.Entries[1]
	toolEntry := snapshot.Entries[2]
	finalEntry := snapshot.Entries[3]
	round1 := snapshot.Rounds[0]
	round2Open := domain.ActivityRound{Number: 2, Boundary: domain.ActivityBoundaryOpen}
	round2Done := snapshot.Rounds[1]

	events := []conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: replyID},
		{
			Kind:            conversationapp.ReplyReasoning,
			MessageID:       replyID,
			Reasoning:       "think",
			ActivityEntries: []domain.ActivityEntry{reasoningEntry},
			ActivityRounds:  []domain.ActivityRound{round1},
		},
		{
			Kind:      conversationapp.ReplyToolCall,
			MessageID: replyID,
			ToolCall: &domain.ToolCallRecord{
				ID:        "call_1",
				Name:      "calculator",
				Arguments: `{"v":1}`,
				Result:    `{"ok":true}`,
				Status:    domain.ToolCallCompleted,
				Duration:  250 * time.Millisecond,
			},
			ActivityEntries: []domain.ActivityEntry{toolEntry},
		},
		{
			Kind:            conversationapp.ReplyDelta,
			MessageID:       replyID,
			Delta:           "Hi.",
			ActivityEntries: []domain.ActivityEntry{commentaryEntry},
			ActivityRounds:  []domain.ActivityRound{round2Open},
		},
		{
			Kind:            conversationapp.ReplyDone,
			MessageID:       replyID,
			Text:            "preHi.",
			ActivityEntries: []domain.ActivityEntry{finalEntry},
			ActivityRounds:  []domain.ActivityRound{round2Done},
			CreatedAt:       now,
			UpdatedAt:       now.Add(time.Second),
		},
	}

	em := &emitter{}
	sink := ui.NewReplyEventSink(em, nil)
	for _, ev := range events {
		sink.EmitReplyEvent(ev)
	}

	got := em.snapshot()
	require.Equal(t, []string{
		ui.EventReplyStarted,
		ui.EventReplyReasoning,
		ui.EventReplyActivity,
		ui.EventReplyTool,
		ui.EventReplyActivity,
		ui.EventReplyDelta,
		ui.EventReplyActivity,
		ui.EventReplyActivity,
		ui.EventReplyDone,
	}, eventNames(got))

	started := got[0].data.(ui.ReplyStartedPayload)
	require.Equal(t, string(replyID), started.MessageID)

	reasoning := got[1].data.(ui.ReplyReasoningPayload)
	require.Equal(t, "think", reasoning.Delta)

	reasoningActivity := got[2].data.(ui.ReplyActivityPayload)
	require.Equal(t, string(replyID), reasoningActivity.MessageID)
	require.Equal(t, "seg_1", reasoningActivity.Entries[0].ID)
	require.Equal(t, round1, domainRound(t, reasoningActivity.Rounds[0]))

	toolEvent := got[3].data.(ui.ReplyToolCallPayload)
	require.Equal(t, "call_1", toolEvent.Call.ID)
	require.Equal(t, int64(250), toolEvent.Call.DurationMs)

	toolActivity := got[4].data.(ui.ReplyActivityPayload)
	require.Equal(t, "call_1", toolActivity.Entries[0].ID)
	require.Equal(t, "action", toolActivity.Entries[0].Kind)
	require.Equal(t, "tool_boundary", toolActivity.Entries[0].Placement)
	require.Equal(t, "utility", toolActivity.Entries[0].Metadata.Kind)

	delta := got[5].data.(ui.ReplyDeltaPayload)
	require.Equal(t, "Hi.", delta.Delta)

	deltaActivity := got[6].data.(ui.ReplyActivityPayload)
	require.Equal(t, "seg_2", deltaActivity.Entries[0].ID)
	require.Equal(t, "commentary", deltaActivity.Entries[0].Kind)
	require.Equal(t, "open", deltaActivity.Rounds[0].Boundary)

	terminalActivity := got[7].data.(ui.ReplyActivityPayload)
	require.Equal(t, "seg_3", terminalActivity.Entries[0].ID)
	require.Equal(t, "final", terminalActivity.Entries[0].Kind)
	require.Equal(t, "completed", terminalActivity.Rounds[0].Boundary)

	done := got[8].data.(ui.ReplyDonePayload)
	require.Equal(t, "preHi.", done.Text)
	require.Nil(t, done.Stats)

	// Live activity payloads never duplicate canonical payload strings.
	for _, index := range []int{2, 4, 6, 7} {
		raw, marshalErr := json.Marshal(got[index].data)
		require.NoError(t, marshalErr)
		for _, payload := range []string{"think", `{"v":1}`, `{"ok":true}`, "Hi."} {
			require.NotContains(t, string(raw), payload)
		}
	}
	for _, ev := range got {
		raw, marshalErr := json.Marshal(ev.data)
		require.NoError(t, marshalErr)
		require.NotContains(t, string(raw), "conversationId")
	}
}

func TestActivityHistoryAndLiveDTOParity(t *testing.T) {
	replyID, snapshot, messages := testActivityFixture(t)
	backend := &fakeChatBackend{page: convports.HistoryPage{
		Messages: []convports.HistoryMessage{{Seq: 1, Message: messages[1]}},
	}}
	svc := ui.NewChatService(backend, &emitter{})
	page, err := svc.GetHistory("", "", 10)
	require.NoError(t, err)
	require.Len(t, page.Messages, 1)
	historyActivity := page.Messages[0].Activity
	require.NotNil(t, historyActivity)

	em := &emitter{}
	sink := ui.NewReplyEventSink(em, nil)
	sink.EmitReplyEvent(conversationapp.ReplyEvent{
		Kind:            conversationapp.ReplyDelta,
		MessageID:       replyID,
		Delta:           "x",
		ActivityEntries: snapshot.Entries,
		ActivityRounds:  snapshot.Rounds,
	})
	var live ui.ReplyActivityPayload
	found := false
	for _, ev := range em.snapshot() {
		if ev.name == ui.EventReplyActivity {
			live = ev.data.(ui.ReplyActivityPayload)
			found = true
		}
	}
	require.True(t, found)
	require.Equal(t, historyActivity.Entries, live.Entries)
	require.Equal(t, historyActivity.Rounds, live.Rounds)

	historyEntries, err := json.Marshal(historyActivity.Entries)
	require.NoError(t, err)
	liveEntries, err := json.Marshal(live.Entries)
	require.NoError(t, err)
	require.JSONEq(t, string(historyEntries), string(liveEntries))

	historyRounds, err := json.Marshal(historyActivity.Rounds)
	require.NoError(t, err)
	liveRounds, err := json.Marshal(live.Rounds)
	require.NoError(t, err)
	require.JSONEq(t, string(historyRounds), string(liveRounds))
}

func domainRound(t *testing.T, round ui.MessageActivityRound) domain.ActivityRound {
	t.Helper()
	return domain.ActivityRound{
		Number:   round.Number,
		Boundary: domain.ActivityBoundary(round.Boundary),
	}
}
