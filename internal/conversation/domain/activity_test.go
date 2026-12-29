package domain_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
)

func timePtr(t time.Time) *time.Time { return &t }

func durationPtr(d time.Duration) *time.Duration { return &d }

func TestActivityIndexRecordsGeneration(t *testing.T) {
	conv := newTestConversation(t)
	replyID := mustMessageID(t)
	_, err := conv.BeginAssistantReply(replyID, testNow)
	require.NoError(t, err)
	require.NoError(t, conv.StartAssistantStreaming(replyID, testNow))

	t0 := testNow.Add(time.Second)
	require.NoError(t, conv.StartAssistantRound(replyID, t0))
	_, err = conv.AppendAssistantReasoning(replyID, "Дум", t0.Add(time.Second))
	require.NoError(t, err)
	_, err = conv.AppendAssistantReasoning(replyID, "аю", t0.Add(2*time.Second))
	require.NoError(t, err)
	require.NoError(t, conv.AppendAssistantDelta(replyID, "Привет, ", t0.Add(3*time.Second)))
	require.NoError(t, conv.AppendAssistantDelta(replyID, "мир", t0.Add(4*time.Second)))
	require.NoError(t, conv.EndAssistantRound(replyID, domain.ActivityBoundaryToolCalls, t0.Add(5*time.Second)))

	index, err := conv.StartToolCall(replyID, domain.ToolCallRecord{
		ID:        "call_1",
		Name:      "custom",
		Arguments: `{"secret":"UNIQUE_ARG"}`,
	}, t0.Add(6*time.Second))
	require.NoError(t, err)
	require.NoError(t, conv.FinishToolCall(
		replyID,
		index,
		"UNIQUE_RESULT",
		domain.ToolCallCompleted,
		false,
		5*time.Millisecond,
		false,
		t0.Add(7*time.Second),
	))

	require.NoError(t, conv.StartAssistantRound(replyID, t0.Add(8*time.Second)))
	require.NoError(t, conv.AppendAssistantDelta(replyID, "Ответ", t0.Add(9*time.Second)))
	require.NoError(t, conv.AppendAssistantDelta(replyID, "!", t0.Add(10*time.Second)))
	require.NoError(t, conv.CompleteAssistantReply(replyID, t0.Add(11*time.Second), nil))

	messages := conv.Messages()
	require.Len(t, messages, 1)
	msg := messages[0]
	require.Equal(t, "Привет, мирОтвет!", msg.Text())
	require.Equal(t, "Думаю", msg.Reasoning())

	activity := msg.Activity()
	require.NotNil(t, activity)
	require.Equal(t, domain.ActivityIndexVersion, activity.Version)
	require.Len(t, activity.Rounds, 2)
	require.Equal(t, domain.ActivityRound{
		Number:   1,
		Boundary: domain.ActivityBoundaryToolCalls,
		Timing: domain.ActivityTiming{
			Start:    timePtr(t0),
			End:      timePtr(t0.Add(5 * time.Second)),
			Duration: durationPtr(5 * time.Second),
		},
	}, activity.Rounds[0])
	require.Equal(t, domain.ActivityRound{
		Number:   2,
		Boundary: domain.ActivityBoundaryCompleted,
		Timing: domain.ActivityTiming{
			Start:    timePtr(t0.Add(8 * time.Second)),
			End:      timePtr(t0.Add(11 * time.Second)),
			Duration: durationPtr(3 * time.Second),
		},
	}, activity.Rounds[1])

	require.Len(t, activity.Entries, 4)
	reasoningRange := &domain.ActivityRange{
		Source: domain.ActivitySourceReasoning,
		Start:  0,
		End:    len("Думаю"),
	}
	require.Equal(t, domain.ActivityEntry{
		ID:        "seg_1",
		Kind:      domain.ActivityKindReasoning,
		Round:     1,
		Placement: domain.ActivityPlacementRound,
		Range:     reasoningRange,
		Timing: domain.ActivityTiming{
			Start:    timePtr(t0.Add(time.Second)),
			End:      timePtr(t0.Add(2 * time.Second)),
			Duration: durationPtr(time.Second),
		},
	}, activity.Entries[0])
	require.Equal(t, domain.ActivityEntry{
		ID:        "seg_2",
		Kind:      domain.ActivityKindCommentary,
		Round:     1,
		Placement: domain.ActivityPlacementRound,
		Range: &domain.ActivityRange{
			Source: domain.ActivitySourceText,
			Start:  0,
			End:    len("Привет, мир"),
		},
		Timing: domain.ActivityTiming{
			Start:    timePtr(t0.Add(3 * time.Second)),
			End:      timePtr(t0.Add(4 * time.Second)),
			Duration: durationPtr(time.Second),
		},
	}, activity.Entries[1])
	require.Equal(t, domain.ActivityEntry{
		ID:        "call_1",
		Kind:      domain.ActivityKindAction,
		Round:     1,
		Placement: domain.ActivityPlacementToolBoundary,
		Timing: domain.ActivityTiming{
			Start:    timePtr(t0.Add(6 * time.Second)),
			End:      timePtr(t0.Add(7 * time.Second)),
			Duration: durationPtr(5 * time.Millisecond),
		},
	}, activity.Entries[2])
	require.Equal(t, domain.ActivityEntry{
		ID:        "seg_3",
		Kind:      domain.ActivityKindFinal,
		Round:     2,
		Placement: domain.ActivityPlacementRound,
		Range: &domain.ActivityRange{
			Source: domain.ActivitySourceText,
			Start:  len("Привет, мир"),
			End:    len("Привет, мирОтвет!"),
		},
		Timing: domain.ActivityTiming{
			Start:    timePtr(t0.Add(9 * time.Second)),
			End:      timePtr(t0.Add(10 * time.Second)),
			Duration: durationPtr(time.Second),
		},
	}, activity.Entries[3])

	require.Equal(t, "Ответ!", msg.FinalText())
	require.Equal(t, "Привет, мир", msg.CommentaryText())
	require.Equal(t, "Думаю", msg.ActivityText(domain.ActivityKindReasoning))

	restored, err := domain.RestoreMessage(
		replyID,
		domain.RoleAssistant,
		msg.Text(),
		msg.Status(),
		msg.CreatedAt(),
		msg.UpdatedAt(),
		domain.RestoredArtifacts{
			Reasoning: msg.Reasoning(),
			ToolCalls: msg.ToolCalls(),
			Activity:  activity,
		},
		nil,
	)
	require.NoError(t, err)
	require.Equal(t, activity, restored.Activity())
	require.Equal(t, msg.Text(), restored.Text())
	require.Equal(t, msg.Reasoning(), restored.Reasoning())

	legacy, err := domain.RestoreMessage(
		replyID,
		domain.RoleAssistant,
		msg.Text(),
		msg.Status(),
		msg.CreatedAt(),
		msg.UpdatedAt(),
		domain.RestoredArtifacts{
			Reasoning: msg.Reasoning(),
			ToolCalls: msg.ToolCalls(),
		},
		nil,
	)
	require.NoError(t, err)
	require.Nil(t, legacy.Activity())
	require.Empty(t, legacy.FinalText())
	require.Empty(t, legacy.CommentaryText())

	snapshot := msg.Activity()
	require.NotNil(t, snapshot)
	snapshot.Entries[0].Range.End = 0
	snapshot.Entries[0].Timing.Start = nil
	snapshot.Rounds[0].Boundary = domain.ActivityBoundaryFailed
	again := conv.Messages()[0].Activity()
	require.Equal(t, activity, again)

	fetched, ok := conv.Message(replyID)
	require.True(t, ok)
	fetched.Activity().Entries[1].Kind = domain.ActivityKindFinal
	fromMessages := conv.Messages()[0].Activity()
	require.Equal(t, domain.ActivityKindCommentary, fromMessages.Entries[1].Kind)
}

func TestActivityIndexTextRangeInterleaving(t *testing.T) {
	conv := newTestConversation(t)
	replyID := mustMessageID(t)
	_, err := conv.BeginAssistantReply(replyID, testNow)
	require.NoError(t, err)
	require.NoError(t, conv.StartAssistantStreaming(replyID, testNow))
	require.NoError(t, conv.StartAssistantRound(replyID, testNow))

	require.NoError(t, conv.AppendAssistantDelta(replyID, "one ", testNow.Add(time.Millisecond)))
	_, err = conv.AppendAssistantReasoning(replyID, "think", testNow.Add(2*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, conv.AppendAssistantDelta(replyID, "two", testNow.Add(3*time.Millisecond)))
	require.NoError(t, conv.CompleteAssistantReply(replyID, testNow.Add(4*time.Millisecond), nil))

	msg := conv.Messages()[0]
	activity := msg.Activity()
	require.Len(t, activity.Entries, 3)
	require.Equal(t, domain.ActivityKindFinal, activity.Entries[0].Kind)
	require.Equal(t, domain.ActivityKindReasoning, activity.Entries[1].Kind)
	require.Equal(t, domain.ActivityKindFinal, activity.Entries[2].Kind)
	require.Equal(t, &domain.ActivityRange{Source: domain.ActivitySourceText, Start: 0, End: 4}, activity.Entries[0].Range)
	require.Equal(t, &domain.ActivityRange{
		Source: domain.ActivitySourceReasoning,
		Start:  0,
		End:    len("think"),
	}, activity.Entries[1].Range)
	require.Equal(t, &domain.ActivityRange{Source: domain.ActivitySourceText, Start: 4, End: 7}, activity.Entries[2].Range)
	require.Equal(t, "one two", msg.FinalText())
	require.Empty(t, msg.CommentaryText())
	require.Equal(t, "one two", msg.Text())
}

func TestActivityIndexRoundClassification(t *testing.T) {
	tests := []struct {
		name               string
		build              func(t *testing.T, conv *domain.Conversation, replyID domain.MessageID)
		wantText           string
		wantStatus         domain.MessageStatus
		wantBoundaries     []domain.ActivityBoundary
		wantEntryKinds     []domain.ActivityKind
		wantEntryRounds    []int
		wantFinal          string
		wantCommentary     string
		wantActionEntryIDs []string
	}{
		{
			name: "single round final",
			build: func(t *testing.T, conv *domain.Conversation, replyID domain.MessageID) {
				t.Helper()
				require.NoError(t, conv.StartAssistantRound(replyID, testNow))
				require.NoError(t, conv.AppendAssistantDelta(replyID, "final", testNow.Add(time.Millisecond)))
				require.NoError(t, conv.CompleteAssistantReply(replyID, testNow.Add(2*time.Millisecond), nil))
			},
			wantText:        "final",
			wantStatus:      domain.MessageCompleted,
			wantBoundaries:  []domain.ActivityBoundary{domain.ActivityBoundaryCompleted},
			wantEntryKinds:  []domain.ActivityKind{domain.ActivityKindFinal},
			wantEntryRounds: []int{1},
			wantFinal:       "final",
		},
		{
			name: "tool-bound commentary then final",
			build: func(t *testing.T, conv *domain.Conversation, replyID domain.MessageID) {
				t.Helper()
				require.NoError(t, conv.StartAssistantRound(replyID, testNow))
				require.NoError(t, conv.AppendAssistantDelta(replyID, "plan", testNow.Add(time.Millisecond)))
				require.NoError(t, conv.EndAssistantRound(replyID, domain.ActivityBoundaryToolCalls, testNow.Add(2*time.Millisecond)))
				index, err := conv.StartToolCall(replyID, domain.ToolCallRecord{ID: "call_1", Name: "custom"}, testNow.Add(3*time.Millisecond))
				require.NoError(t, err)
				require.NoError(t, conv.FinishToolCall(replyID, index, "ok", domain.ToolCallCompleted, false, time.Millisecond, false, testNow.Add(4*time.Millisecond)))
				require.NoError(t, conv.StartAssistantRound(replyID, testNow.Add(5*time.Millisecond)))
				require.NoError(t, conv.AppendAssistantDelta(replyID, "answer", testNow.Add(6*time.Millisecond)))
				require.NoError(t, conv.CompleteAssistantReply(replyID, testNow.Add(7*time.Millisecond), nil))
			},
			wantText:           "plananswer",
			wantStatus:         domain.MessageCompleted,
			wantBoundaries:     []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryCompleted},
			wantEntryKinds:     []domain.ActivityKind{domain.ActivityKindCommentary, domain.ActivityKindAction, domain.ActivityKindFinal},
			wantEntryRounds:    []int{1, 1, 2},
			wantFinal:          "answer",
			wantCommentary:     "plan",
			wantActionEntryIDs: []string{"call_1"},
		},
		{
			name: "failed keeps commentary without final",
			build: func(t *testing.T, conv *domain.Conversation, replyID domain.MessageID) {
				t.Helper()
				require.NoError(t, conv.StartAssistantRound(replyID, testNow))
				require.NoError(t, conv.AppendAssistantDelta(replyID, "plan", testNow.Add(time.Millisecond)))
				require.NoError(t, conv.FailAssistantReply(replyID, "boom", testNow.Add(2*time.Millisecond), nil))
			},
			wantText:        "plan",
			wantStatus:      domain.MessageFailed,
			wantBoundaries:  []domain.ActivityBoundary{domain.ActivityBoundaryFailed},
			wantEntryKinds:  []domain.ActivityKind{domain.ActivityKindCommentary},
			wantEntryRounds: []int{1},
			wantCommentary:  "plan",
		},
		{
			name: "cancelled keeps commentary without final",
			build: func(t *testing.T, conv *domain.Conversation, replyID domain.MessageID) {
				t.Helper()
				require.NoError(t, conv.StartAssistantRound(replyID, testNow))
				require.NoError(t, conv.AppendAssistantDelta(replyID, "plan", testNow.Add(time.Millisecond)))
				require.NoError(t, conv.CancelAssistantReply(replyID, testNow.Add(2*time.Millisecond), nil))
			},
			wantText:        "plan",
			wantStatus:      domain.MessageCancelled,
			wantBoundaries:  []domain.ActivityBoundary{domain.ActivityBoundaryCancelled},
			wantEntryKinds:  []domain.ActivityKind{domain.ActivityKindCommentary},
			wantEntryRounds: []int{1},
			wantCommentary:  "plan",
		},
		{
			name: "failed second round after tool boundary",
			build: func(t *testing.T, conv *domain.Conversation, replyID domain.MessageID) {
				t.Helper()
				require.NoError(t, conv.StartAssistantRound(replyID, testNow))
				require.NoError(t, conv.AppendAssistantDelta(replyID, "plan", testNow.Add(time.Millisecond)))
				require.NoError(t, conv.EndAssistantRound(replyID, domain.ActivityBoundaryToolCalls, testNow.Add(2*time.Millisecond)))
				index, err := conv.StartToolCall(replyID, domain.ToolCallRecord{ID: "call_1", Name: "custom"}, testNow.Add(3*time.Millisecond))
				require.NoError(t, err)
				require.NoError(t, conv.FinishToolCall(replyID, index, "ok", domain.ToolCallCompleted, false, time.Millisecond, false, testNow.Add(4*time.Millisecond)))
				require.NoError(t, conv.StartAssistantRound(replyID, testNow.Add(5*time.Millisecond)))
				require.NoError(t, conv.AppendAssistantDelta(replyID, "later", testNow.Add(6*time.Millisecond)))
				require.NoError(t, conv.FailAssistantReply(replyID, "boom", testNow.Add(7*time.Millisecond), nil))
			},
			wantText:           "planlater",
			wantStatus:         domain.MessageFailed,
			wantBoundaries:     []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryFailed},
			wantEntryKinds:     []domain.ActivityKind{domain.ActivityKindCommentary, domain.ActivityKindAction, domain.ActivityKindCommentary},
			wantEntryRounds:    []int{1, 1, 2},
			wantCommentary:     "planlater",
			wantActionEntryIDs: []string{"call_1"},
		},
		{
			name: "failed after tool boundary without new round",
			build: func(t *testing.T, conv *domain.Conversation, replyID domain.MessageID) {
				t.Helper()
				require.NoError(t, conv.StartAssistantRound(replyID, testNow))
				require.NoError(t, conv.EndAssistantRound(replyID, domain.ActivityBoundaryToolCalls, testNow.Add(time.Millisecond)))
				index, err := conv.StartToolCall(replyID, domain.ToolCallRecord{ID: "call_1", Name: "custom"}, testNow.Add(2*time.Millisecond))
				require.NoError(t, err)
				require.NoError(t, conv.FailAssistantReply(replyID, "boom", testNow.Add(3*time.Millisecond), nil))
				require.Equal(t, domain.ToolCallFailed, conv.Messages()[0].ToolCalls()[index].Status)
			},
			wantStatus:         domain.MessageFailed,
			wantBoundaries:     []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls},
			wantEntryKinds:     []domain.ActivityKind{domain.ActivityKindAction},
			wantEntryRounds:    []int{1},
			wantActionEntryIDs: []string{"call_1"},
		},
		{
			name: "action-only success",
			build: func(t *testing.T, conv *domain.Conversation, replyID domain.MessageID) {
				t.Helper()
				require.NoError(t, conv.StartAssistantRound(replyID, testNow))
				require.NoError(t, conv.EndAssistantRound(replyID, domain.ActivityBoundaryToolCalls, testNow.Add(time.Millisecond)))
				index, err := conv.StartToolCall(replyID, domain.ToolCallRecord{ID: "call_1", Name: "custom"}, testNow.Add(2*time.Millisecond))
				require.NoError(t, err)
				require.NoError(t, conv.FinishToolCall(replyID, index, "ok", domain.ToolCallCompleted, false, time.Millisecond, false, testNow.Add(3*time.Millisecond)))
				require.NoError(t, conv.StartAssistantRound(replyID, testNow.Add(4*time.Millisecond)))
				require.NoError(t, conv.CompleteAssistantReply(replyID, testNow.Add(5*time.Millisecond), nil))
			},
			wantStatus:         domain.MessageCompleted,
			wantBoundaries:     []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryCompleted},
			wantEntryKinds:     []domain.ActivityKind{domain.ActivityKindAction},
			wantEntryRounds:    []int{1},
			wantActionEntryIDs: []string{"call_1"},
		},
		{
			name: "silent first round boundary preserved",
			build: func(t *testing.T, conv *domain.Conversation, replyID domain.MessageID) {
				t.Helper()
				require.NoError(t, conv.StartAssistantRound(replyID, testNow))
				require.NoError(t, conv.EndAssistantRound(replyID, domain.ActivityBoundaryToolCalls, testNow.Add(time.Millisecond)))
				index, err := conv.StartToolCall(replyID, domain.ToolCallRecord{ID: "call_1", Name: "custom"}, testNow.Add(2*time.Millisecond))
				require.NoError(t, err)
				require.NoError(t, conv.FinishToolCall(replyID, index, "ok", domain.ToolCallCompleted, false, time.Millisecond, false, testNow.Add(3*time.Millisecond)))
				require.NoError(t, conv.StartAssistantRound(replyID, testNow.Add(4*time.Millisecond)))
				require.NoError(t, conv.AppendAssistantDelta(replyID, "done", testNow.Add(5*time.Millisecond)))
				require.NoError(t, conv.CompleteAssistantReply(replyID, testNow.Add(6*time.Millisecond), nil))
			},
			wantText:           "done",
			wantStatus:         domain.MessageCompleted,
			wantBoundaries:     []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryCompleted},
			wantEntryKinds:     []domain.ActivityKind{domain.ActivityKindAction, domain.ActivityKindFinal},
			wantEntryRounds:    []int{1, 2},
			wantFinal:          "done",
			wantActionEntryIDs: []string{"call_1"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			conv := newTestConversation(t)
			replyID := mustMessageID(t)
			_, err := conv.BeginAssistantReply(replyID, testNow)
			require.NoError(t, err)
			require.NoError(t, conv.StartAssistantStreaming(replyID, testNow))
			tc.build(t, conv, replyID)

			msg := conv.Messages()[0]
			require.Equal(t, tc.wantStatus, msg.Status())
			require.Equal(t, tc.wantText, msg.Text())
			require.Equal(t, tc.wantFinal, msg.FinalText())
			require.Equal(t, tc.wantCommentary, msg.CommentaryText())

			activity := msg.Activity()
			require.NotNil(t, activity)
			require.Equal(t, domain.ActivityIndexVersion, activity.Version)
			boundaries := make([]domain.ActivityBoundary, 0, len(activity.Rounds))
			for _, round := range activity.Rounds {
				boundaries = append(boundaries, round.Boundary)
			}
			require.Equal(t, tc.wantBoundaries, boundaries)
			kinds := make([]domain.ActivityKind, 0, len(activity.Entries))
			rounds := make([]int, 0, len(activity.Entries))
			var actionIDs []string
			for _, entry := range activity.Entries {
				kinds = append(kinds, entry.Kind)
				rounds = append(rounds, entry.Round)
				if entry.Kind == domain.ActivityKindAction {
					actionIDs = append(actionIDs, entry.ID)
				}
			}
			require.Equal(t, tc.wantEntryKinds, kinds)
			require.Equal(t, tc.wantEntryRounds, rounds)
			require.Equal(t, tc.wantActionEntryIDs, actionIDs)

			_, err = domain.RestoreMessage(
				replyID,
				domain.RoleAssistant,
				msg.Text(),
				msg.Status(),
				msg.CreatedAt(),
				msg.UpdatedAt(),
				domain.RestoredArtifacts{
					Reasoning: msg.Reasoning(),
					ToolCalls: msg.ToolCalls(),
					Activity:  activity,
				},
				nil,
			)
			require.NoError(t, err)
		})
	}
}

func TestActivityReasoningClipUnicodeAlignment(t *testing.T) {
	conv := newTestConversation(t)
	replyID := mustMessageID(t)
	_, err := conv.BeginAssistantReply(replyID, testNow)
	require.NoError(t, err)
	require.NoError(t, conv.StartAssistantStreaming(replyID, testNow))
	require.NoError(t, conv.StartAssistantRound(replyID, testNow))

	prefix := strings.Repeat("a", domain.MaxReasoningBytes-2)
	accepted, err := conv.AppendAssistantReasoning(replyID, prefix, testNow.Add(time.Millisecond))
	require.NoError(t, err)
	require.Equal(t, prefix, accepted)
	accepted, err = conv.AppendAssistantReasoning(replyID, "éx", testNow.Add(2*time.Millisecond))
	require.NoError(t, err)
	require.Equal(t, "é", accepted)
	accepted, err = conv.AppendAssistantReasoning(replyID, "later", testNow.Add(3*time.Millisecond))
	require.NoError(t, err)
	require.Empty(t, accepted)

	msg := conv.Messages()[0]
	require.Equal(t, prefix+"é", msg.Reasoning())
	require.Len(t, msg.Reasoning(), domain.MaxReasoningBytes)
	activity := msg.Activity()
	require.Len(t, activity.Entries, 1)
	rangeRef := activity.Entries[0].Range
	require.NotNil(t, rangeRef)
	require.Equal(t, domain.ActivitySourceReasoning, rangeRef.Source)
	require.Equal(t, 0, rangeRef.Start)
	require.Equal(t, domain.MaxReasoningBytes, rangeRef.End)
	require.Equal(t, msg.Reasoning(), msg.ActivityText(domain.ActivityKindReasoning))

	require.NoError(t, conv.FailAssistantReply(replyID, "stopped", testNow.Add(4*time.Millisecond), nil))
	msg = conv.Messages()[0]
	activity = msg.Activity()
	_, err = domain.RestoreMessage(
		replyID,
		domain.RoleAssistant,
		msg.Text(),
		msg.Status(),
		msg.CreatedAt(),
		msg.UpdatedAt(),
		domain.RestoredArtifacts{
			Reasoning: msg.Reasoning(),
			Activity:  activity,
		},
		nil,
	)
	require.NoError(t, err)
}

func TestActivityTextUnicodeRanges(t *testing.T) {
	conv := newTestConversation(t)
	replyID := mustMessageID(t)
	_, err := conv.BeginAssistantReply(replyID, testNow)
	require.NoError(t, err)
	require.NoError(t, conv.StartAssistantStreaming(replyID, testNow))
	require.NoError(t, conv.StartAssistantRound(replyID, testNow))
	require.NoError(t, conv.AppendAssistantDelta(replyID, "При", testNow.Add(time.Millisecond)))
	require.NoError(t, conv.AppendAssistantDelta(replyID, "вет", testNow.Add(2*time.Millisecond)))
	require.NoError(t, conv.CompleteAssistantReply(replyID, testNow.Add(3*time.Millisecond), nil))

	msg := conv.Messages()[0]
	activity := msg.Activity()
	require.Len(t, activity.Entries, 1)
	require.Equal(t, &domain.ActivityRange{
		Source: domain.ActivitySourceText,
		Start:  0,
		End:    len("Привет"),
	}, activity.Entries[0].Range)
	require.Equal(t, "Привет", msg.FinalText())

	_, err = domain.RestoreMessage(
		replyID,
		domain.RoleAssistant,
		msg.Text(),
		msg.Status(),
		msg.CreatedAt(),
		msg.UpdatedAt(),
		domain.RestoredArtifacts{Activity: activity},
		nil,
	)
	require.NoError(t, err)
}

func TestRestoreMessageActivityValidation(t *testing.T) {
	completedRound := func() []domain.ActivityRound {
		return []domain.ActivityRound{{Number: 1, Boundary: domain.ActivityBoundaryCompleted}}
	}
	validEntry := func() domain.ActivityEntry {
		return domain.ActivityEntry{
			ID:        "seg_1",
			Kind:      domain.ActivityKindFinal,
			Round:     1,
			Placement: domain.ActivityPlacementRound,
			Range:     &domain.ActivityRange{Source: domain.ActivitySourceText, Start: 0, End: len("hello")},
		}
	}
	tests := []struct {
		name      string
		role      domain.Role
		content   string
		reasoning string
		toolCalls []domain.ToolCallRecord
		status    domain.MessageStatus
		activity  *domain.ActivityIndex
		wantErr   error
	}{
		{
			name:    "valid index accepted",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{validEntry()},
				Rounds:  completedRound(),
			},
		},
		{
			name:    "invalid version rejected",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: 0,
				Entries: []domain.ActivityEntry{},
				Rounds:  completedRound(),
			},
			wantErr: domain.ErrInvalidReplyActivity,
		},
		{
			name:    "non-assistant activity rejected",
			role:    domain.RoleUser,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{},
				Rounds:  completedRound(),
			},
			wantErr: domain.ErrInvalidMessageArtifacts,
		},
		{
			name:    "range out of bounds rejected",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: func() []domain.ActivityEntry {
					entry := validEntry()
					entry.Range.End = 6
					return []domain.ActivityEntry{entry}
				}(),
				Rounds: completedRound(),
			},
			wantErr: domain.ErrInvalidReplyActivity,
		},
		{
			name:    "range splitting UTF-8 rune rejected",
			role:    domain.RoleAssistant,
			content: "é",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{{
					ID:        "seg_1",
					Kind:      domain.ActivityKindFinal,
					Round:     1,
					Placement: domain.ActivityPlacementRound,
					Range:     &domain.ActivityRange{Source: domain.ActivitySourceText, Start: 0, End: 1},
				}},
				Rounds: completedRound(),
			},
			wantErr: domain.ErrInvalidReplyActivity,
		},
		{
			name:      "reasoning entry wrong source rejected",
			role:      domain.RoleAssistant,
			content:   "hello",
			reasoning: "think",
			status:    domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{{
					ID:        "seg_1",
					Kind:      domain.ActivityKindReasoning,
					Round:     1,
					Placement: domain.ActivityPlacementRound,
					Range:     &domain.ActivityRange{Source: domain.ActivitySourceText, Start: 0, End: 3},
				}},
				Rounds: completedRound(),
			},
			wantErr: domain.ErrInvalidReplyActivity,
		},
		{
			name:    "action references missing tool record",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{{
					ID:        "call_missing",
					Kind:      domain.ActivityKindAction,
					Round:     1,
					Placement: domain.ActivityPlacementToolBoundary,
				}},
				Rounds: []domain.ActivityRound{{Number: 1, Boundary: domain.ActivityBoundaryToolCalls}},
			},
			wantErr: domain.ErrInvalidReplyActivity,
		},
		{
			name:    "duplicate entry id rejected",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{validEntry(), validEntry()},
				Rounds:  completedRound(),
			},
			wantErr: domain.ErrInvalidReplyActivity,
		},
		{
			name:    "open round on terminal message rejected",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{validEntry()},
				Rounds:  []domain.ActivityRound{{Number: 1, Boundary: domain.ActivityBoundaryOpen}},
			},
			wantErr: domain.ErrInvalidReplyActivity,
		},
		{
			name:    "open round on streaming message accepted",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageStreaming,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{validEntry()},
				Rounds:  []domain.ActivityRound{{Number: 1, Boundary: domain.ActivityBoundaryOpen}},
			},
		},
		{
			name:    "unknown round reference rejected",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: func() []domain.ActivityEntry {
					entry := validEntry()
					entry.Round = 2
					return []domain.ActivityEntry{entry}
				}(),
				Rounds: completedRound(),
			},
			wantErr: domain.ErrInvalidReplyActivity,
		},
		{
			name:    "rounds out of sequence rejected",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{},
				Rounds: []domain.ActivityRound{
					{Number: 1, Boundary: domain.ActivityBoundaryToolCalls},
					{Number: 3, Boundary: domain.ActivityBoundaryCompleted},
				},
			},
			wantErr: domain.ErrInvalidReplyActivity,
		},
		{
			name:    "negative duration rejected",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{
					func() domain.ActivityEntry {
						entry := validEntry()
						entry.Timing.Duration = durationPtr(-time.Millisecond)
						return entry
					}(),
				},
				Rounds: completedRound(),
			},
			wantErr: domain.ErrInvalidReplyActivity,
		},
		{
			name:    "timing end before start rejected",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{},
				Rounds: []domain.ActivityRound{{
					Number:   1,
					Boundary: domain.ActivityBoundaryCompleted,
					Timing: domain.ActivityTiming{
						Start: timePtr(testNow.Add(time.Second)),
						End:   timePtr(testNow),
					},
				}},
			},
			wantErr: domain.ErrInvalidReplyActivity,
		},
		{
			name:    "entry out of round order rejected",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{
					func() domain.ActivityEntry {
						entry := validEntry()
						entry.ID = "seg_2"
						entry.Round = 2
						return entry
					}(),
					func() domain.ActivityEntry {
						entry := validEntry()
						entry.ID = "seg_1"
						entry.Round = 1
						return entry
					}(),
				},
				Rounds: []domain.ActivityRound{
					{Number: 1, Boundary: domain.ActivityBoundaryToolCalls},
					{Number: 2, Boundary: domain.ActivityBoundaryCompleted},
				},
			},
			wantErr: domain.ErrInvalidReplyActivity,
		},
		{
			name:    "generic entry without round accepted with unknown metadata",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{{
					ID:        "generic",
					Kind:      domain.ActivityKindGeneric,
					Placement: domain.ActivityPlacementUnknown,
					Metadata: &domain.ActivityMetadata{
						Kind:  "future_kind",
						Label: "Future",
						Icon:  "future_icon",
						Group: "future_group",
					},
				}},
				Rounds: []domain.ActivityRound{},
			},
		},
		{
			name:    "future version generic fallback accepted",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: 2,
				Entries: []domain.ActivityEntry{{
					ID:        "generic",
					Kind:      domain.ActivityKindGeneric,
					Placement: domain.ActivityPlacementUnknown,
				}},
				Rounds: []domain.ActivityRound{},
			},
		},
		{
			name:    "unknown entry kind rejected",
			role:    domain.RoleAssistant,
			content: "hello",
			status:  domain.MessageCompleted,
			activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{{
					ID:        "future_1",
					Kind:      "future_kind",
					Round:     0,
					Placement: domain.ActivityPlacementUnknown,
				}},
				Rounds: []domain.ActivityRound{},
			},
			wantErr: domain.ErrInvalidReplyActivity,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := domain.RestoreMessage(
				mustMessageID(t),
				tc.role,
				tc.content,
				tc.status,
				testNow,
				testNow,
				domain.RestoredArtifacts{
					Reasoning: tc.reasoning,
					ToolCalls: tc.toolCalls,
					Activity:  tc.activity,
				},
				nil,
			)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestActivityToolRecordIDs(t *testing.T) {
	conv := newTestConversation(t)
	replyID := mustMessageID(t)
	_, err := conv.BeginAssistantReply(replyID, testNow)
	require.NoError(t, err)
	require.NoError(t, conv.StartAssistantStreaming(replyID, testNow))
	require.NoError(t, conv.StartAssistantRound(replyID, testNow))
	require.NoError(t, conv.AppendAssistantDelta(replyID, "text", testNow.Add(time.Millisecond)))
	require.NoError(t, conv.EndAssistantRound(replyID, domain.ActivityBoundaryToolCalls, testNow.Add(2*time.Millisecond)))

	first, err := conv.StartToolCall(replyID, domain.ToolCallRecord{
		ID:   "seg_1",
		Name: "custom",
	}, testNow.Add(3*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, conv.FinishToolCall(replyID, first, "ok", domain.ToolCallCompleted, false, time.Millisecond, false, testNow.Add(4*time.Millisecond)))
	second, err := conv.StartToolCall(replyID, domain.ToolCallRecord{
		Name: "custom",
	}, testNow.Add(5*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, conv.FinishToolCall(replyID, second, "ok", domain.ToolCallCompleted, false, time.Millisecond, false, testNow.Add(6*time.Millisecond)))

	msg := conv.Messages()[0]
	calls := msg.ToolCalls()
	require.Len(t, calls, 2)
	require.Equal(t, "seg_1_2", calls[0].ID)
	require.Equal(t, "tc_2", calls[1].ID)
	activity := msg.Activity()
	require.NotNil(t, activity)
	require.Len(t, activity.Entries, 3)
	require.Equal(t, "seg_1", activity.Entries[0].ID)
	require.Equal(t, domain.ActivityKindCommentary, activity.Entries[0].Kind)
	require.Equal(t, "seg_1_2", activity.Entries[1].ID)
	require.Equal(t, domain.ActivityKindAction, activity.Entries[1].Kind)
	require.Equal(t, "tc_2", activity.Entries[2].ID)
	require.Equal(t, domain.ActivityKindAction, activity.Entries[2].Kind)

	_, err = domain.RestoreMessage(
		replyID,
		domain.RoleAssistant,
		msg.Text(),
		msg.Status(),
		msg.CreatedAt(),
		msg.UpdatedAt(),
		domain.RestoredArtifacts{
			ToolCalls: calls,
			Activity:  activity,
		},
		nil,
	)
	require.NoError(t, err)
}

func TestActivityRestoredStreamingRecoveryDoesNotSynthesizeTiming(t *testing.T) {
	convID := mustConversationID(t)
	replyID := mustMessageID(t)
	start := testNow.Add(time.Second)
	restoredReply, err := domain.RestoreMessage(
		replyID,
		domain.RoleAssistant,
		"part",
		domain.MessageStreaming,
		testNow,
		testNow,
		domain.RestoredArtifacts{
			ToolCalls: []domain.ToolCallRecord{{
				ID:     "call_1",
				Name:   "custom",
				Status: domain.ToolCallRunning,
			}},
			Activity: &domain.ActivityIndex{
				Version: domain.ActivityIndexVersion,
				Entries: []domain.ActivityEntry{
					{
						ID:        "seg_1",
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
						Timing:    domain.ActivityTiming{Start: timePtr(start)},
					},
				},
				Rounds: []domain.ActivityRound{{
					Number:   1,
					Boundary: domain.ActivityBoundaryOpen,
					Timing:   domain.ActivityTiming{Start: timePtr(start)},
				}},
			},
		},
		nil,
	)
	require.NoError(t, err)
	conv, err := domain.RestoreConversation(convID, "Chat", testNow, testNow, []domain.Message{restoredReply})
	require.NoError(t, err)

	require.NoError(t, conv.FailAssistantReply(
		replyID,
		"interrupted by restart",
		start.Add(time.Hour),
		nil,
	))
	msg := conv.Messages()[0]
	activity := msg.Activity()
	require.NotNil(t, activity)
	require.Equal(t, domain.ActivityBoundaryFailed, activity.Rounds[0].Boundary)
	require.Equal(t, domain.ActivityTiming{Start: timePtr(start)}, activity.Rounds[0].Timing)
	require.Equal(t, domain.ActivityTiming{Start: timePtr(start)}, activity.Entries[1].Timing)
	require.Equal(t, time.Duration(0), msg.ToolCalls()[0].Duration)
	require.Equal(t, domain.ToolCallFailed, msg.ToolCalls()[0].Status)
	require.Nil(t, activity.Entries[0].Timing.Start)
	require.Nil(t, activity.Entries[0].Timing.End)
	require.Nil(t, activity.Entries[0].Timing.Duration)

	_, err = domain.RestoreMessage(
		replyID,
		domain.RoleAssistant,
		msg.Text(),
		msg.Status(),
		msg.CreatedAt(),
		msg.UpdatedAt(),
		domain.RestoredArtifacts{
			ToolCalls: msg.ToolCalls(),
			Activity:  activity,
		},
		nil,
	)
	require.NoError(t, err)
}

func TestActivityMoveDeepCopyAndPreservation(t *testing.T) {
	conv := newTestConversation(t)
	oldUserID := mustMessageID(t)
	_, err := conv.AppendUserMessage(oldUserID, "old question", testNow)
	require.NoError(t, err)
	oldReplyID := mustMessageID(t)
	_, err = conv.BeginAssistantReply(oldReplyID, testNow)
	require.NoError(t, err)
	require.NoError(t, conv.StartAssistantStreaming(oldReplyID, testNow))
	require.NoError(t, conv.StartAssistantRound(oldReplyID, testNow))
	require.NoError(t, conv.AppendAssistantDelta(oldReplyID, "old", testNow.Add(time.Millisecond)))
	require.NoError(t, conv.CompleteAssistantReply(oldReplyID, testNow.Add(2*time.Millisecond), nil))

	userID := mustMessageID(t)
	_, err = conv.AppendUserMessage(userID, "question", testNow.Add(3*time.Millisecond))
	require.NoError(t, err)
	replyID := mustMessageID(t)
	_, err = conv.BeginAssistantReply(replyID, testNow.Add(4*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, conv.StartAssistantStreaming(replyID, testNow.Add(4*time.Millisecond)))
	require.NoError(t, conv.StartAssistantRound(replyID, testNow.Add(5*time.Millisecond)))
	_, err = conv.AppendAssistantReasoning(replyID, "plan", testNow.Add(6*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, conv.AppendAssistantDelta(replyID, "before", testNow.Add(7*time.Millisecond)))
	require.NoError(t, conv.EndAssistantRound(replyID, domain.ActivityBoundaryToolCalls, testNow.Add(8*time.Millisecond)))
	index, err := conv.StartToolCall(replyID, domain.ToolCallRecord{
		ID:        "call_1",
		Name:      "custom",
		Arguments: "{}",
	}, testNow.Add(9*time.Millisecond))
	require.NoError(t, err)

	beforeMove, ok := conv.Message(replyID)
	require.True(t, ok)
	beforeActivity := beforeMove.Activity()

	destinationID := mustConversationID(t)
	destination, err := domain.NewConversation(destinationID, "Moved", testNow.Add(10*time.Millisecond))
	require.NoError(t, err)
	move, err := conv.PlanExchangeMove(destination, []domain.MessageID{userID}, replyID, testNow.Add(10*time.Millisecond))
	require.NoError(t, err)

	staleDestination := move.Destination()
	staleReply := staleDestination.Messages()[len(staleDestination.Messages())-1]
	require.Equal(t, beforeActivity, staleReply.Activity())
	staleActivity := staleReply.Activity()
	staleActivity.Entries[0].Range.End = 0
	staleActivity.Rounds[0].Boundary = domain.ActivityBoundaryFailed

	require.NoError(t, move.FinishToolCall(
		replyID,
		index,
		"ok",
		domain.ToolCallCompleted,
		false,
		7*time.Millisecond,
		false,
		testNow.Add(11*time.Millisecond),
	))

	origin := move.Origin()
	require.Len(t, origin.Messages(), 2)
	require.Equal(t, oldUserID, origin.Messages()[0].ID())
	require.Equal(t, oldReplyID, origin.Messages()[1].ID())
	require.Equal(t, "old", origin.Messages()[1].FinalText())
	require.Len(t, origin.Messages()[1].Activity().Entries, 1)

	destinationAfter := move.Destination()
	require.Len(t, destinationAfter.Messages(), 2)
	movedReply := destinationAfter.Messages()[1]
	require.Equal(t, replyID, movedReply.ID())
	afterActivity := movedReply.Activity()
	require.Len(t, afterActivity.Rounds, 1)
	require.Equal(t, domain.ActivityBoundaryToolCalls, afterActivity.Rounds[0].Boundary)
	require.Equal(t, beforeActivity.Rounds[0].Timing, afterActivity.Rounds[0].Timing)
	require.Len(t, afterActivity.Entries, 3)
	require.Equal(t, beforeActivity.Entries[0].ID, afterActivity.Entries[0].ID)
	require.Equal(t, beforeActivity.Entries[0].Range, afterActivity.Entries[0].Range)
	require.Equal(t, beforeActivity.Entries[0].Timing, afterActivity.Entries[0].Timing)
	require.Equal(t, beforeActivity.Entries[1].ID, afterActivity.Entries[1].ID)
	require.Equal(t, beforeActivity.Entries[1].Range, afterActivity.Entries[1].Range)
	require.Equal(t, beforeActivity.Entries[2].ID, afterActivity.Entries[2].ID)
	require.Equal(t, beforeActivity.Entries[2].Kind, afterActivity.Entries[2].Kind)
	require.Equal(t, beforeActivity.Entries[2].Round, afterActivity.Entries[2].Round)
	require.Equal(t, beforeActivity.Entries[2].Placement, afterActivity.Entries[2].Placement)
	require.Equal(t, beforeActivity.Entries[2].Timing.Start, afterActivity.Entries[2].Timing.Start)
	require.Equal(t, "call_1", afterActivity.Entries[2].ID)
	require.NotNil(t, afterActivity.Entries[2].Timing.End)
	require.Equal(t, testNow.Add(11*time.Millisecond), *afterActivity.Entries[2].Timing.End)
	require.NotNil(t, afterActivity.Entries[2].Timing.Duration)
	require.Equal(t, 7*time.Millisecond, *afterActivity.Entries[2].Timing.Duration)

	again := move.Destination()
	require.Equal(t, afterActivity, again.Messages()[1].Activity())

	sourceReply, ok := conv.Message(replyID)
	require.True(t, ok)
	require.Equal(t, beforeActivity, sourceReply.Activity())
}
