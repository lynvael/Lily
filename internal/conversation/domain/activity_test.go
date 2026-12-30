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

func streamingReply(t *testing.T) (*domain.Reply, domain.MessageID) {
	t.Helper()
	replyID := mustMessageID(t)
	reply, err := domain.NewPendingReply(replyID, testNow)
	require.NoError(t, err)
	require.NoError(t, reply.StartStreaming(testNow))
	return reply, replyID
}

func TestActivityIndexRecordsGeneration(t *testing.T) {
	reply, replyID := streamingReply(t)

	t0 := testNow.Add(time.Second)
	require.NoError(t, reply.StartRound(t0))
	_, err := reply.AppendReasoning("Дум", t0.Add(time.Second))
	require.NoError(t, err)
	_, err = reply.AppendReasoning("аю", t0.Add(2*time.Second))
	require.NoError(t, err)
	require.NoError(t, reply.AppendDelta("Привет, ", t0.Add(3*time.Second)))
	require.NoError(t, reply.AppendDelta("мир", t0.Add(4*time.Second)))
	require.NoError(t, reply.EndRound(domain.ActivityBoundaryToolCalls, t0.Add(5*time.Second)))

	index, err := reply.StartToolCall(domain.ToolCallRecord{
		ID:        "call_1",
		Name:      "custom",
		Arguments: `{"secret":"UNIQUE_ARG"}`,
	}, t0.Add(6*time.Second))
	require.NoError(t, err)
	require.NoError(t, reply.FinishToolCall(
		index,
		"UNIQUE_RESULT",
		domain.ToolCallCompleted,
		false,
		5*time.Millisecond,
		false,
		t0.Add(7*time.Second),
	))

	require.NoError(t, reply.StartRound(t0.Add(8*time.Second)))
	require.NoError(t, reply.AppendDelta("Ответ", t0.Add(9*time.Second)))
	require.NoError(t, reply.AppendDelta("!", t0.Add(10*time.Second)))
	require.NoError(t, reply.Complete(t0.Add(11*time.Second), nil))

	msg := reply.Message()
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
	again := msg.Activity()
	require.Equal(t, activity, again)
}

func TestActivityIndexTextRangeInterleaving(t *testing.T) {
	reply, _ := streamingReply(t)
	require.NoError(t, reply.StartRound(testNow))

	require.NoError(t, reply.AppendDelta("one ", testNow.Add(time.Millisecond)))
	_, err := reply.AppendReasoning("think", testNow.Add(2*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, reply.AppendDelta("two", testNow.Add(3*time.Millisecond)))
	require.NoError(t, reply.Complete(testNow.Add(4*time.Millisecond), nil))

	msg := reply.Message()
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
		build              func(t *testing.T, reply *domain.Reply)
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
			build: func(t *testing.T, reply *domain.Reply) {
				t.Helper()
				require.NoError(t, reply.StartRound(testNow))
				require.NoError(t, reply.AppendDelta("final", testNow.Add(time.Millisecond)))
				require.NoError(t, reply.Complete(testNow.Add(2*time.Millisecond), nil))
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
			build: func(t *testing.T, reply *domain.Reply) {
				t.Helper()
				require.NoError(t, reply.StartRound(testNow))
				require.NoError(t, reply.AppendDelta("plan", testNow.Add(time.Millisecond)))
				require.NoError(t, reply.EndRound(domain.ActivityBoundaryToolCalls, testNow.Add(2*time.Millisecond)))
				index, err := reply.StartToolCall(domain.ToolCallRecord{ID: "call_1", Name: "custom"}, testNow.Add(3*time.Millisecond))
				require.NoError(t, err)
				require.NoError(t, reply.FinishToolCall(index, "ok", domain.ToolCallCompleted, false, time.Millisecond, false, testNow.Add(4*time.Millisecond)))
				require.NoError(t, reply.StartRound(testNow.Add(5*time.Millisecond)))
				require.NoError(t, reply.AppendDelta("answer", testNow.Add(6*time.Millisecond)))
				require.NoError(t, reply.Complete(testNow.Add(7*time.Millisecond), nil))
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
			build: func(t *testing.T, reply *domain.Reply) {
				t.Helper()
				require.NoError(t, reply.StartRound(testNow))
				require.NoError(t, reply.AppendDelta("plan", testNow.Add(time.Millisecond)))
				require.NoError(t, reply.Fail("boom", testNow.Add(2*time.Millisecond), nil))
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
			build: func(t *testing.T, reply *domain.Reply) {
				t.Helper()
				require.NoError(t, reply.StartRound(testNow))
				require.NoError(t, reply.AppendDelta("plan", testNow.Add(time.Millisecond)))
				require.NoError(t, reply.Cancel(testNow.Add(2*time.Millisecond), nil))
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
			build: func(t *testing.T, reply *domain.Reply) {
				t.Helper()
				require.NoError(t, reply.StartRound(testNow))
				require.NoError(t, reply.AppendDelta("plan", testNow.Add(time.Millisecond)))
				require.NoError(t, reply.EndRound(domain.ActivityBoundaryToolCalls, testNow.Add(2*time.Millisecond)))
				index, err := reply.StartToolCall(domain.ToolCallRecord{ID: "call_1", Name: "custom"}, testNow.Add(3*time.Millisecond))
				require.NoError(t, err)
				require.NoError(t, reply.FinishToolCall(index, "ok", domain.ToolCallCompleted, false, time.Millisecond, false, testNow.Add(4*time.Millisecond)))
				require.NoError(t, reply.StartRound(testNow.Add(5*time.Millisecond)))
				require.NoError(t, reply.AppendDelta("later", testNow.Add(6*time.Millisecond)))
				require.NoError(t, reply.Fail("boom", testNow.Add(7*time.Millisecond), nil))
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
			build: func(t *testing.T, reply *domain.Reply) {
				t.Helper()
				require.NoError(t, reply.StartRound(testNow))
				require.NoError(t, reply.EndRound(domain.ActivityBoundaryToolCalls, testNow.Add(time.Millisecond)))
				index, err := reply.StartToolCall(domain.ToolCallRecord{ID: "call_1", Name: "custom"}, testNow.Add(2*time.Millisecond))
				require.NoError(t, err)
				require.NoError(t, reply.Fail("boom", testNow.Add(3*time.Millisecond), nil))
				require.Equal(t, domain.ToolCallFailed, reply.ToolCalls()[index].Status)
			},
			wantStatus:         domain.MessageFailed,
			wantBoundaries:     []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls},
			wantEntryKinds:     []domain.ActivityKind{domain.ActivityKindAction},
			wantEntryRounds:    []int{1},
			wantActionEntryIDs: []string{"call_1"},
		},
		{
			name: "action-only success",
			build: func(t *testing.T, reply *domain.Reply) {
				t.Helper()
				require.NoError(t, reply.StartRound(testNow))
				require.NoError(t, reply.EndRound(domain.ActivityBoundaryToolCalls, testNow.Add(time.Millisecond)))
				index, err := reply.StartToolCall(domain.ToolCallRecord{ID: "call_1", Name: "custom"}, testNow.Add(2*time.Millisecond))
				require.NoError(t, err)
				require.NoError(t, reply.FinishToolCall(index, "ok", domain.ToolCallCompleted, false, time.Millisecond, false, testNow.Add(3*time.Millisecond)))
				require.NoError(t, reply.StartRound(testNow.Add(4*time.Millisecond)))
				require.NoError(t, reply.Complete(testNow.Add(5*time.Millisecond), nil))
			},
			wantStatus:         domain.MessageCompleted,
			wantBoundaries:     []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryCompleted},
			wantEntryKinds:     []domain.ActivityKind{domain.ActivityKindAction},
			wantEntryRounds:    []int{1},
			wantActionEntryIDs: []string{"call_1"},
		},
		{
			name: "silent first round boundary preserved",
			build: func(t *testing.T, reply *domain.Reply) {
				t.Helper()
				require.NoError(t, reply.StartRound(testNow))
				require.NoError(t, reply.EndRound(domain.ActivityBoundaryToolCalls, testNow.Add(time.Millisecond)))
				index, err := reply.StartToolCall(domain.ToolCallRecord{ID: "call_1", Name: "custom"}, testNow.Add(2*time.Millisecond))
				require.NoError(t, err)
				require.NoError(t, reply.FinishToolCall(index, "ok", domain.ToolCallCompleted, false, time.Millisecond, false, testNow.Add(3*time.Millisecond)))
				require.NoError(t, reply.StartRound(testNow.Add(4*time.Millisecond)))
				require.NoError(t, reply.AppendDelta("done", testNow.Add(5*time.Millisecond)))
				require.NoError(t, reply.Complete(testNow.Add(6*time.Millisecond), nil))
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
			reply, _ := streamingReply(t)
			tc.build(t, reply)

			msg := reply.Message()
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

			_, err := domain.RestoreMessage(
				msg.ID(),
				msg.Role(),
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
	reply, replyID := streamingReply(t)
	require.NoError(t, reply.StartRound(testNow))

	prefix := strings.Repeat("a", domain.MaxReasoningBytes-2)
	accepted, err := reply.AppendReasoning(prefix, testNow.Add(time.Millisecond))
	require.NoError(t, err)
	require.Equal(t, prefix, accepted)
	accepted, err = reply.AppendReasoning("éx", testNow.Add(2*time.Millisecond))
	require.NoError(t, err)
	require.Equal(t, "é", accepted)
	accepted, err = reply.AppendReasoning("later", testNow.Add(3*time.Millisecond))
	require.NoError(t, err)
	require.Empty(t, accepted)

	msg := reply.Message()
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

	require.NoError(t, reply.Fail("stopped", testNow.Add(4*time.Millisecond), nil))
	msg = reply.Message()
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
	reply, replyID := streamingReply(t)
	require.NoError(t, reply.StartRound(testNow))
	require.NoError(t, reply.AppendDelta("При", testNow.Add(time.Millisecond)))
	require.NoError(t, reply.AppendDelta("вет", testNow.Add(2*time.Millisecond)))
	require.NoError(t, reply.Complete(testNow.Add(3*time.Millisecond), nil))

	msg := reply.Message()
	activity := msg.Activity()
	require.Len(t, activity.Entries, 1)
	require.Equal(t, &domain.ActivityRange{
		Source: domain.ActivitySourceText,
		Start:  0,
		End:    len("Привет"),
	}, activity.Entries[0].Range)
	require.Equal(t, "Привет", msg.FinalText())

	_, err := domain.RestoreMessage(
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
	reply, replyID := streamingReply(t)
	require.NoError(t, reply.StartRound(testNow))
	require.NoError(t, reply.AppendDelta("text", testNow.Add(time.Millisecond)))
	require.NoError(t, reply.EndRound(domain.ActivityBoundaryToolCalls, testNow.Add(2*time.Millisecond)))

	first, err := reply.StartToolCall(domain.ToolCallRecord{
		ID:   "seg_1",
		Name: "custom",
	}, testNow.Add(3*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, reply.FinishToolCall(first, "ok", domain.ToolCallCompleted, false, time.Millisecond, false, testNow.Add(4*time.Millisecond)))
	second, err := reply.StartToolCall(domain.ToolCallRecord{
		Name: "custom",
	}, testNow.Add(5*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, reply.FinishToolCall(second, "ok", domain.ToolCallCompleted, false, time.Millisecond, false, testNow.Add(6*time.Millisecond)))

	msg := reply.Message()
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
	replyID := mustMessageID(t)
	start := testNow.Add(time.Second)
	restored, err := domain.RestoreReply(
		replyID,
		domain.MessageStreaming,
		"part",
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

	require.NoError(t, restored.Fail("interrupted by restart", start.Add(time.Hour), nil))
	msg := restored.Message()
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

func TestActivityReplySnapshotDeepCopyAndPreservation(t *testing.T) {
	reply, replyID := streamingReply(t)
	require.NoError(t, reply.StartRound(testNow))
	_, err := reply.AppendReasoning("plan", testNow.Add(time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, reply.AppendDelta("before", testNow.Add(2*time.Millisecond)))
	require.NoError(t, reply.EndRound(domain.ActivityBoundaryToolCalls, testNow.Add(3*time.Millisecond)))
	index, err := reply.StartToolCall(domain.ToolCallRecord{
		ID:        "call_1",
		Name:      "custom",
		Arguments: "{}",
	}, testNow.Add(4*time.Millisecond))
	require.NoError(t, err)

	beforeActivity := reply.Activity()
	beforeMessage := reply.Message()
	clone := reply.Clone()

	mutated := reply.Activity()
	mutated.Entries[0].Range.End = 0
	mutated.Rounds[0].Boundary = domain.ActivityBoundaryFailed
	require.Equal(t, beforeActivity, reply.Activity())

	require.NoError(t, reply.FinishToolCall(
		index,
		"ok",
		domain.ToolCallCompleted,
		false,
		7*time.Millisecond,
		false,
		testNow.Add(5*time.Millisecond),
	))

	require.Equal(t, beforeActivity, beforeMessage.Activity(), "message snapshot observes later mutation")
	require.Equal(t, beforeActivity, clone.Activity(), "reply clone observes later mutation")

	after := reply.Activity()
	require.Len(t, after.Rounds, 1)
	require.Equal(t, domain.ActivityBoundaryToolCalls, after.Rounds[0].Boundary)
	require.Equal(t, beforeActivity.Rounds[0].Timing, after.Rounds[0].Timing)
	require.Len(t, after.Entries, 3)
	require.Equal(t, beforeActivity.Entries[0], after.Entries[0])
	require.Equal(t, beforeActivity.Entries[1], after.Entries[1])
	require.Equal(t, "call_1", after.Entries[2].ID)
	require.Equal(t, domain.ActivityKindAction, after.Entries[2].Kind)
	require.NotNil(t, after.Entries[2].Timing.End)
	require.Equal(t, testNow.Add(5*time.Millisecond), *after.Entries[2].Timing.End)
	require.NotNil(t, after.Entries[2].Timing.Duration)
	require.Equal(t, 7*time.Millisecond, *after.Entries[2].Timing.Duration)

	require.NoError(t, reply.Complete(testNow.Add(6*time.Millisecond), nil))
	require.NotEqual(t, beforeActivity, reply.Activity())
	msg := reply.Message()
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
			Activity:  msg.Activity(),
		},
		msg.Stats(),
	)
	require.NoError(t, err)
}
