package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
)

func activeActivityFixture(label string) *convdomain.ActivityIndex {
	var metadata *convdomain.ActivityMetadata
	if label != "" {
		metadata = &convdomain.ActivityMetadata{Label: label}
	}
	return &convdomain.ActivityIndex{
		Version: convdomain.ActivityIndexVersion,
		Entries: []convdomain.ActivityEntry{{
			ID:        "seg_1",
			Kind:      convdomain.ActivityKindFinal,
			Round:     1,
			Placement: convdomain.ActivityPlacementRound,
			Range: &convdomain.ActivityRange{
				Source: convdomain.ActivitySourceText,
				Start:  0,
				End:    len("hello"),
			},
			Metadata: metadata,
		}},
		Rounds: []convdomain.ActivityRound{{
			Number:   1,
			Boundary: convdomain.ActivityBoundaryCompleted,
		}},
	}
}

func TestDialogueRepositoryChildRowsBatchAcrossBatchesAndPruneStale(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))

	entries := make([]convdomain.ActivityEntry, activityEntryUpsertBatchSize*10+5)
	for i := range entries {
		entries[i] = convdomain.ActivityEntry{
			ID:        fmt.Sprintf("seg_%d", i+1),
			Kind:      convdomain.ActivityKindGeneric,
			Placement: convdomain.ActivityPlacementUnknown,
		}
	}
	calls := make([]convdomain.ToolCallRecord, toolCallUpsertBatchSize*2+20)
	for i := range calls {
		calls[i] = convdomain.ToolCallRecord{
			ID:        fmt.Sprintf("call_%d", i+1),
			Name:      "tool",
			Arguments: "{}",
			Status:    convdomain.ToolCallCompleted,
		}
	}
	rounds := make([]convdomain.ActivityRound, activityRoundUpsertBatchSize+10)
	for i := range rounds {
		rounds[i] = convdomain.ActivityRound{
			Number:   i + 1,
			Boundary: convdomain.ActivityBoundaryCompleted,
		}
	}
	active, err := convdomain.RestoreReply(
		msgID(2),
		convdomain.MessageStreaming,
		"hello",
		base,
		base.Add(time.Second),
		convdomain.RestoredArtifacts{
			ToolCalls: calls,
			Activity: &convdomain.ActivityIndex{
				Version: convdomain.ActivityIndexVersion,
				Entries: entries,
				Rounds:  rounds,
			},
		},
		nil,
	)
	require.NoError(t, err)
	require.NoError(t, repo.CheckpointReply(ctx, *active))
	require.Equal(t, len(entries), rowCount(t, db, "message_activity_entries"))
	require.Equal(t, len(calls), rowCount(t, db, "message_tool_calls"))
	require.Equal(t, len(rounds), rowCount(t, db, "message_activity_rounds"))

	got := readAllHistory(t, repo)[1].Message
	require.Equal(t, calls, got.ToolCalls())
	require.Equal(t, active.Activity(), got.Activity())

	cleared, err := convdomain.RestoreReply(
		msgID(2),
		convdomain.MessageStreaming,
		"hello",
		base,
		base.Add(2*time.Second),
		convdomain.RestoredArtifacts{},
		nil,
	)
	require.NoError(t, err)
	require.NoError(t, repo.CheckpointReply(ctx, *cleared))
	require.Equal(t, 0, rowCount(t, db, "message_activity_entries"))
	require.Equal(t, 0, rowCount(t, db, "message_tool_calls"))
	require.Equal(t, 0, rowCount(t, db, "message_activity_rounds"))
	require.False(t, storedActivityVersion(t, db, msgID(2)).Valid)
	got = readAllHistory(t, repo)[1].Message
	require.Nil(t, got.Activity())
	require.Nil(t, got.ToolCalls())
}

func TestDialogueRepositoryCheckpointRollsBackOnLaterChildBatchFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))

	entries := make([]convdomain.ActivityEntry, activityEntryUpsertBatchSize*2+5)
	for i := range entries {
		entries[i] = convdomain.ActivityEntry{
			ID:        fmt.Sprintf("seg_%d", i+1),
			Kind:      convdomain.ActivityKindGeneric,
			Placement: convdomain.ActivityPlacementUnknown,
		}
	}
	active, err := convdomain.RestoreReply(
		msgID(2),
		convdomain.MessageStreaming,
		"hello",
		base,
		base.Add(time.Second),
		convdomain.RestoredArtifacts{
			Activity: &convdomain.ActivityIndex{
				Version: convdomain.ActivityIndexVersion,
				Entries: entries,
				Rounds:  []convdomain.ActivityRound{},
			},
		},
		nil,
	)
	require.NoError(t, err)

	// seg_76 sits in the second entry batch (positions 50..99).
	execSQL(t, db, `CREATE TRIGGER reject_later_entry_batch
	 BEFORE INSERT ON message_activity_entries
	 WHEN NEW.entry_id = 'seg_76'
	 BEGIN SELECT RAISE(ABORT, 'injected later child batch failure'); END`)
	err = repo.CheckpointReply(ctx, *active)
	require.ErrorContains(t, err, "injected later child batch failure")
	require.Equal(t, 0, rowCount(t, db, "message_activity_entries"))
	require.Equal(t, 0, rowCount(t, db, "message_tool_calls"))
	require.Equal(t, 0, rowCount(t, db, "message_activity_rounds"))
	require.Equal(t, string(convdomain.MessagePending),
		queryString(t, db, `SELECT status FROM messages WHERE id = ?`, string(msgID(2))))
	require.Empty(t, queryString(t, db, `SELECT content FROM messages WHERE id = ?`, string(msgID(2))))

	execSQL(t, db, `DROP TRIGGER reject_later_entry_batch`)
	require.NoError(t, repo.CheckpointReply(ctx, *active))
	require.Equal(t, len(entries), rowCount(t, db, "message_activity_entries"))
}

func TestDialogueRepositoryBeginTurnRollsBackOnReplyChildFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	user := mustMessage(t, msgID(1), convdomain.RoleUser, "hi", convdomain.MessageCompleted, base, base)
	reply, err := convdomain.RestoreReply(
		msgID(2),
		convdomain.MessageStreaming,
		"hello",
		base,
		base,
		convdomain.RestoredArtifacts{ToolCalls: []convdomain.ToolCallRecord{{
			ID:        "call_1",
			Name:      "tool",
			Arguments: "{}",
			Status:    convdomain.ToolCallCompleted,
		}}},
		nil,
	)
	require.NoError(t, err)
	turn := convdomain.Turn{UserMessages: []convdomain.Message{user}, Reply: *reply}
	execSQL(t, db, fmt.Sprintf(
		`CREATE TRIGGER reject_reply_child BEFORE INSERT ON message_tool_calls
		 WHEN NEW.message_id = '%s'
		 BEGIN SELECT RAISE(ABORT, 'injected begin child failure'); END`,
		string(msgID(2)),
	))
	err = repo.BeginTurn(ctx, turn)
	require.ErrorContains(t, err, "injected begin child failure")
	require.Equal(t, 0, rowCount(t, db, "messages"))
	require.Equal(t, 0, rowCount(t, db, "message_tool_calls"))

	execSQL(t, db, `DROP TRIGGER reject_reply_child`)
	require.NoError(t, repo.BeginTurn(ctx, turn))
	history := readAllHistory(t, repo)
	require.Len(t, history, 2)
	require.Len(t, history[1].Message.ToolCalls(), 1)
}

func TestDialogueRepositoryActivityTimingAndMetadataPrecision(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))

	start := time.Date(2026, 2, 3, 4, 5, 6, 123456789, time.UTC)
	zero := time.Duration(0)
	activity := &convdomain.ActivityIndex{
		Version: convdomain.ActivityIndexVersion,
		Rounds: []convdomain.ActivityRound{{
			Number:   1,
			Boundary: convdomain.ActivityBoundaryCompleted,
			Timing:   convdomain.ActivityTiming{Start: &start},
		}},
		Entries: []convdomain.ActivityEntry{{
			ID:        "seg_1",
			Kind:      convdomain.ActivityKindFinal,
			Round:     1,
			Placement: convdomain.ActivityPlacementRound,
			Range: &convdomain.ActivityRange{
				Source: convdomain.ActivitySourceText,
				Start:  0,
				End:    len("hello"),
			},
			Timing:   convdomain.ActivityTiming{Duration: &zero},
			Metadata: &convdomain.ActivityMetadata{},
		}},
	}
	active, err := convdomain.RestoreReply(
		msgID(2),
		convdomain.MessageStreaming,
		"hello",
		base,
		base.Add(time.Second),
		convdomain.RestoredArtifacts{Activity: activity},
		nil,
	)
	require.NoError(t, err)
	require.NoError(t, repo.CheckpointReply(ctx, *active))

	got := readAllHistory(t, repo)[1].Message
	require.Equal(t, activity, got.Activity())
	rounds := storedActivityRoundRows(t, db, msgID(2))
	require.Len(t, rounds, 1)
	require.True(t, rounds[0].StartedAtNs.Valid)
	require.Equal(t, start.UnixNano(), rounds[0].StartedAtNs.Int64)
	require.False(t, rounds[0].EndedAtNs.Valid)
	require.False(t, rounds[0].DurationNs.Valid)
	entries := storedActivityEntryRows(t, db, msgID(2))
	require.Len(t, entries, 1)
	require.False(t, entries[0].StartedAtNs.Valid)
	require.False(t, entries[0].EndedAtNs.Valid)
	require.True(t, entries[0].DurationNs.Valid)
	require.Equal(t, int64(0), entries[0].DurationNs.Int64)
	require.True(t, entries[0].MetadataKind.Valid)
	require.Empty(t, entries[0].MetadataKind.String)
	require.True(t, entries[0].MetadataLabel.Valid)
	require.True(t, entries[0].MetadataIcon.Valid)
	require.True(t, entries[0].MetadataGroup.Valid)
}

func TestDialogueRepositoryToolCallPositionGapCorrupt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))
	active, err := convdomain.RestoreReply(
		msgID(2),
		convdomain.MessageStreaming,
		"hello",
		base,
		base.Add(time.Second),
		convdomain.RestoredArtifacts{ToolCalls: []convdomain.ToolCallRecord{
			{ID: "call_1", Name: "one", Arguments: "{}", Status: convdomain.ToolCallCompleted},
			{ID: "call_2", Name: "two", Arguments: "{}", Status: convdomain.ToolCallCompleted},
		}},
		nil,
	)
	require.NoError(t, err)
	require.NoError(t, repo.CheckpointReply(ctx, *active))
	execSQL(t, db, `DELETE FROM message_tool_calls WHERE message_id = ? AND position = 0`, string(msgID(2)))
	got, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{Limit: 10})
	require.ErrorIs(t, err, ErrCorruptData)
	require.Nil(t, got.Messages)
}

func TestDialogueRepositoryCheckpointDetectsActivityChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))

	streaming := func(activity *convdomain.ActivityIndex, updated time.Time) convdomain.Reply {
		t.Helper()
		reply, err := convdomain.RestoreReply(
			msgID(2),
			convdomain.MessageStreaming,
			"hello",
			base,
			updated,
			convdomain.RestoredArtifacts{Activity: activity},
			nil,
		)
		require.NoError(t, err)
		return *reply
	}

	require.NoError(t, repo.CheckpointReply(ctx, streaming(nil, base.Add(time.Second))))
	require.False(t, storedActivityVersion(t, db, msgID(2)).Valid)
	require.Nil(t, readAllHistory(t, repo)[1].Message.Activity())

	first := streaming(activeActivityFixture("first"), base.Add(2*time.Second))
	require.NoError(t, repo.CheckpointReply(ctx, first))
	require.Equal(t, sql.NullInt64{Int64: 1, Valid: true}, storedActivityVersion(t, db, msgID(2)))
	require.Len(t, storedActivityRoundRows(t, db, msgID(2)), 1)
	require.Len(t, storedActivityEntryRows(t, db, msgID(2)), 1)
	require.Equal(t, activeActivityFixture("first"), readAllHistory(t, repo)[1].Message.Activity())

	second := streaming(activeActivityFixture("second"), base.Add(3*time.Second))
	require.NoError(t, repo.CheckpointReply(ctx, second))
	entries := storedActivityEntryRows(t, db, msgID(2))
	require.Len(t, entries, 1)
	require.Equal(t, "second", entries[0].MetadataLabel.String)
	require.Equal(t, activeActivityFixture("second"), readAllHistory(t, repo)[1].Message.Activity())

	require.NoError(t, repo.CheckpointReply(ctx, streaming(nil, base.Add(4*time.Second))))
	require.False(t, storedActivityVersion(t, db, msgID(2)).Valid)
	require.Empty(t, storedActivityRoundRows(t, db, msgID(2)))
	require.Empty(t, storedActivityEntryRows(t, db, msgID(2)))
	require.Nil(t, readAllHistory(t, repo)[1].Message.Activity())
}

func TestDialogueRepositoryCheckpointDetectsArtifactChanges(t *testing.T) {
	t.Parallel()
	call := func(id, name, result string, status convdomain.ToolCallStatus, duration time.Duration) []convdomain.ToolCallRecord {
		return []convdomain.ToolCallRecord{{
			ID: id, Name: name, Arguments: "{}", Result: result, Status: status, Duration: duration,
		}}
	}
	tests := []struct {
		name   string
		before convdomain.RestoredArtifacts
		after  convdomain.RestoredArtifacts
	}{
		{
			name:   "reasoning added",
			before: convdomain.RestoredArtifacts{},
			after:  convdomain.RestoredArtifacts{Reasoning: "thinking"},
		},
		{
			name:   "reasoning changed",
			before: convdomain.RestoredArtifacts{Reasoning: "first"},
			after:  convdomain.RestoredArtifacts{Reasoning: "second"},
		},
		{
			name:   "reasoning cleared",
			before: convdomain.RestoredArtifacts{Reasoning: "first"},
			after:  convdomain.RestoredArtifacts{},
		},
		{
			name:   "tool calls added",
			before: convdomain.RestoredArtifacts{},
			after: convdomain.RestoredArtifacts{
				ToolCalls: call("call_1", "search", "found", convdomain.ToolCallCompleted, 12*time.Millisecond),
			},
		},
		{
			name: "tool call status and result changed",
			before: convdomain.RestoredArtifacts{
				ToolCalls: call("call_1", "search", "", convdomain.ToolCallCancelled, 0),
			},
			after: convdomain.RestoredArtifacts{
				ToolCalls: call("call_1", "search", "found", convdomain.ToolCallCompleted, 40*time.Millisecond),
			},
		},
		{
			name: "tool calls cleared",
			before: convdomain.RestoredArtifacts{
				Reasoning: "kept reasoning",
				ToolCalls: call("call_1", "search", "found", convdomain.ToolCallCompleted, 40*time.Millisecond),
			},
			after: convdomain.RestoredArtifacts{Reasoning: "kept reasoning"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			repo := NewDialogueRepository(db)
			base := testBaseTime
			turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
			require.NoError(t, repo.BeginTurn(ctx, turn))

			streaming := func(artifacts convdomain.RestoredArtifacts, updated time.Time) convdomain.Reply {
				t.Helper()
				reply, err := convdomain.RestoreReply(
					msgID(2),
					convdomain.MessageStreaming,
					"hello",
					base,
					updated,
					artifacts,
					nil,
				)
				require.NoError(t, err)
				return *reply
			}
			require.NoError(t, repo.CheckpointReply(ctx, streaming(tc.before, base.Add(time.Second))))
			gotBefore := readAllHistory(t, repo)[1].Message
			require.Equal(t, tc.before.Reasoning, gotBefore.Reasoning())
			require.Equal(t, tc.before.ToolCalls, gotBefore.ToolCalls())

			require.NoError(t, repo.CheckpointReply(ctx, streaming(tc.after, base.Add(2*time.Second))))
			gotAfter := readAllHistory(t, repo)[1].Message
			require.Equal(t, tc.after.Reasoning, gotAfter.Reasoning())
			require.Equal(t, tc.after.ToolCalls, gotAfter.ToolCalls())
			require.Nil(t, gotAfter.Activity())
		})
	}
}

func TestDialogueRepositoryToolCallsWithoutActivity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))
	active, err := convdomain.RestoreReply(
		msgID(2),
		convdomain.MessageStreaming,
		"hello",
		base,
		base.Add(time.Second),
		convdomain.RestoredArtifacts{ToolCalls: []convdomain.ToolCallRecord{
			{
				ID:        "call_1",
				Name:      "search",
				Arguments: `{"query":"lily"}`,
				Result:    `{"ok":true}`,
				Status:    convdomain.ToolCallCompleted,
				Duration:  12 * time.Millisecond,
			},
			{
				ID:        "call_2",
				Name:      "slow",
				Arguments: "{}",
				Status:    convdomain.ToolCallCancelled,
				Duration:  2 * time.Second,
			},
		}},
		nil,
	)
	require.NoError(t, err)
	require.NoError(t, repo.CheckpointReply(ctx, *active))
	require.False(t, storedActivityVersion(t, db, msgID(2)).Valid)
	require.Empty(t, storedActivityRoundRows(t, db, msgID(2)))
	require.Empty(t, storedActivityEntryRows(t, db, msgID(2)))
	require.Len(t, storedToolCallRows(t, db, msgID(2)), 2)

	completed := active.Clone()
	require.NoError(t, completed.Complete(base.Add(2*time.Second), nil))
	require.NoError(t, repo.FinalizeReply(ctx, completed))
	got := readAllHistory(t, repo)[1].Message
	require.Equal(t, active.Reasoning(), got.Reasoning())
	require.Equal(t, active.ToolCalls(), got.ToolCalls())
	require.Nil(t, got.Activity())
}

func TestCheckpointReplyQueriesDoNotScanHistory(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	seedCompletedMessages(t, db, 100)
	target := string(msgID(101))
	plans := []struct {
		name  string
		query string
		args  []any
	}{
		{
			name:  "active reply lookup",
			query: activeReplyStatusSQL,
			args:  []any{target},
		},
		{
			name:  "active reply update",
			query: updateActiveReplySQL,
			args:  []any{"fixed answer", "fixed reasoning", "streaming", int64(123), nil, target},
		},
		{
			name:  "tool call prune",
			query: `SELECT rowid AS row_id, position AS key_value FROM message_tool_calls WHERE message_id = ?`,
			args:  []any{target},
		},
		{
			name:  "activity round prune",
			query: `SELECT rowid AS row_id, round_number AS key_value FROM message_activity_rounds WHERE message_id = ?`,
			args:  []any{target},
		},
		{
			name:  "activity entry prune",
			query: `SELECT rowid AS row_id, position AS key_value FROM message_activity_entries WHERE message_id = ?`,
			args:  []any{target},
		},
	}
	for _, tc := range plans {
		t.Run(tc.name, func(t *testing.T) {
			details := explainQueryPlan(t, db, tc.query, tc.args...)
			joined := strings.Join(details, "\n")
			require.NotContains(t, joined, "SCAN", "checkpoint query must seek: %s", joined)
			require.NotContains(t, joined, "TEMP B-TREE", "checkpoint query must not sort: %s", joined)
			require.Contains(t, joined, "SEARCH", "checkpoint query must use an index: %s", joined)
		})
	}
}
