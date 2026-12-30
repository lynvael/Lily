package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
)

func seedActivityReply(t *testing.T, db *DB, repo *DialogueRepository) convdomain.Reply {
	t.Helper()
	ctx := context.Background()
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"Вопрос"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))

	reply := turn.Reply
	t0 := base.Add(2*time.Second + 123456789*time.Nanosecond)
	require.NoError(t, reply.StartStreaming(t0))
	require.NoError(t, reply.StartRound(t0.Add(10*time.Millisecond)))
	_, err := reply.AppendReasoning("Ду", t0.Add(20*time.Millisecond))
	require.NoError(t, err)
	_, err = reply.AppendReasoning("маю", t0.Add(30*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, reply.AppendDelta("Привет, ", t0.Add(40*time.Millisecond)))
	require.NoError(t, reply.AppendDelta("мир", t0.Add(50*time.Millisecond)))
	require.NoError(t, reply.EndRound(convdomain.ActivityBoundaryToolCalls, t0.Add(60*time.Millisecond)))

	index, err := reply.StartToolCallWithMetadata(convdomain.ToolCallRecord{
		ID:        "call_1",
		Name:      "lookup",
		Arguments: `{"q":"ключ"}`,
	}, &convdomain.ActivityMetadata{
		Kind:  "lookup",
		Label: "Lookup",
		Icon:  "search",
		Group: "tools",
	}, t0.Add(70*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, reply.FinishToolCall(
		index, "результат", convdomain.ToolCallCompleted, false,
		5*time.Millisecond, false, t0.Add(80*time.Millisecond),
	))
	require.NoError(t, reply.StartRound(t0.Add(90*time.Millisecond)))
	require.NoError(t, reply.AppendDelta("Ответ", t0.Add(100*time.Millisecond)))
	require.NoError(t, reply.AppendDelta("!", t0.Add(110*time.Millisecond)))
	require.NoError(t, reply.Complete(t0.Add(120*time.Millisecond), nil))
	require.NoError(t, repo.FinalizeReply(ctx, reply))
	return reply
}

func TestDialogueRepositoryActivityRoundTripUnicode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	reply := seedActivityReply(t, db, repo)

	history := readAllHistory(t, repo)
	require.Len(t, history, 2)
	got := history[1].Message
	require.NotNil(t, got.Activity())
	require.Equal(t, reply.Activity(), got.Activity())
	require.Equal(t, "Ответ!", got.FinalText())
	require.Equal(t, "Привет, мир", got.CommentaryText())
	require.Equal(t, "Думаю", got.ActivityText(convdomain.ActivityKindReasoning))
	require.Equal(t, reply.Reasoning(), got.Reasoning())
	require.Equal(t, reply.ToolCalls(), got.ToolCalls())

	var version sql.NullInt64
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT activity_version FROM messages WHERE id = ?`, string(msgID(2))).Scan(&version))
	require.Equal(t, sql.NullInt64{Int64: 1, Valid: true}, version)
	require.False(t, storedActivityVersion(t, db, msgID(1)).Valid)

	calls := storedToolCallRows(t, db, msgID(2))
	require.Len(t, calls, 1)
	require.Equal(t, messageToolCallRow{
		MessageID:  string(msgID(2)),
		Position:   0,
		ID:         "call_1",
		Name:       "lookup",
		Arguments:  `{"q":"ключ"}`,
		Result:     "результат",
		Status:     "completed",
		IsError:    0,
		DurationMs: 5,
		Truncated:  0,
	}, calls[0])

	rounds := storedActivityRoundRows(t, db, msgID(2))
	require.Len(t, rounds, 2)
	t0 := testBaseTime.Add(2*time.Second + 123456789*time.Nanosecond)
	require.Equal(t, int64(1), rounds[0].RoundNumber)
	require.Equal(t, "tool_calls", rounds[0].Boundary)
	require.Equal(t, t0.Add(10*time.Millisecond).UnixNano(), rounds[0].StartedAtNs.Int64)
	require.Equal(t, t0.Add(60*time.Millisecond).UnixNano(), rounds[0].EndedAtNs.Int64)
	require.Equal(t, int64(50*time.Millisecond), rounds[0].DurationNs.Int64)
	require.Equal(t, int64(2), rounds[1].RoundNumber)
	require.Equal(t, "completed", rounds[1].Boundary)

	entries := storedActivityEntryRows(t, db, msgID(2))
	require.Len(t, entries, 4)
	require.Equal(t, "seg_1", entries[0].EntryID)
	require.Equal(t, "reasoning", entries[0].Kind)
	require.Equal(t, int64(len("Думаю")), entries[0].RangeEnd.Int64)
	require.Equal(t, "commentary", entries[1].Kind)
	require.Equal(t, "call_1", entries[2].EntryID)
	require.Equal(t, "action", entries[2].Kind)
	require.Equal(t, "call_1", entries[2].ToolCallID.String)
	require.Equal(t, "Lookup", entries[2].MetadataLabel.String)
	require.Equal(t, "final", entries[3].Kind)
	require.Equal(t, int64(2), entries[3].RoundNumber.Int64)

	// Repeated finalize is stale and keeps children unchanged.
	require.ErrorIs(t, repo.FinalizeReply(ctx, reply), convports.ErrStaleReply)
	require.Len(t, storedToolCallRows(t, db, msgID(2)), 1)
	require.Len(t, storedActivityRoundRows(t, db, msgID(2)), 2)
	require.Len(t, storedActivityEntryRows(t, db, msgID(2)), 4)
}

func TestDialogueRepositoryActivityEncodingAndFutureVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)

	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))
	future, err := convdomain.RestoreReply(
		msgID(2),
		convdomain.MessageStreaming,
		"hello",
		base,
		base.Add(time.Second),
		convdomain.RestoredArtifacts{
			Activity: &convdomain.ActivityIndex{
				Version: 2,
				Entries: []convdomain.ActivityEntry{{
					ID:        "generic",
					Kind:      convdomain.ActivityKindGeneric,
					Placement: convdomain.ActivityPlacementUnknown,
				}},
				Rounds: []convdomain.ActivityRound{},
			},
		},
		nil,
	)
	require.NoError(t, err)
	require.NoError(t, repo.CheckpointReply(ctx, *future))
	require.Equal(t, sql.NullInt64{Int64: 2, Valid: true}, storedActivityVersion(t, db, msgID(2)))
	require.Empty(t, storedActivityRoundRows(t, db, msgID(2)))
	storedEntries := storedActivityEntryRows(t, db, msgID(2))
	require.Len(t, storedEntries, 1)
	require.Equal(t, "generic", storedEntries[0].EntryID)
	require.Equal(t, "generic", storedEntries[0].Kind)
	require.Equal(t, "unknown", storedEntries[0].Placement)
	require.False(t, storedEntries[0].RoundNumber.Valid)

	history := readAllHistory(t, repo)
	require.Len(t, history, 2)
	require.Equal(t, &convdomain.ActivityIndex{
		Version: 2,
		Entries: []convdomain.ActivityEntry{{
			ID:        "generic",
			Kind:      convdomain.ActivityKindGeneric,
			Placement: convdomain.ActivityPlacementUnknown,
		}},
		Rounds: []convdomain.ActivityRound{},
	}, history[1].Message.Activity())

	// A message without an index has NULL version and no child rows.
	db2 := newTestDB(t)
	repo2 := NewDialogueRepository(db2)
	plain := mustTurn(t, []convdomain.MessageID{msgID(10)}, msgID(11), []string{"plain"}, base)
	require.NoError(t, repo2.BeginTurn(ctx, plain))
	reply := plain.Reply
	require.NoError(t, reply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, reply.Complete(base.Add(3*time.Second), nil))
	require.NoError(t, repo2.FinalizeReply(ctx, reply))
	require.False(t, storedActivityVersion(t, db2, msgID(11)).Valid)
	require.Empty(t, storedActivityRoundRows(t, db2, msgID(11)))
	require.Empty(t, storedActivityEntryRows(t, db2, msgID(11)))
	require.Empty(t, storedToolCallRows(t, db2, msgID(11)))
}

func TestDialogueRepositoryChildWritesAreChangedOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))
	reply := turn.Reply
	t0 := base.Add(time.Second)
	require.NoError(t, reply.StartStreaming(t0))
	require.NoError(t, reply.StartRound(t0.Add(10*time.Millisecond)))
	require.NoError(t, reply.AppendDelta("text", t0.Add(20*time.Millisecond)))
	idx1, err := reply.StartToolCall(convdomain.ToolCallRecord{ID: "call_1", Name: "one", Arguments: "{}"}, t0.Add(30*time.Millisecond))
	require.NoError(t, err)
	_, err = reply.StartToolCall(convdomain.ToolCallRecord{ID: "call_2", Name: "two", Arguments: "{}"}, t0.Add(40*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, repo.CheckpointReply(ctx, reply))

	// Finishing call_1 changes only call_1 and its action entry.
	require.NoError(t, reply.FinishToolCall(idx1, "ok", convdomain.ToolCallCompleted, false,
		5*time.Millisecond, false, t0.Add(50*time.Millisecond)))
	execSQL(t, db, `CREATE TRIGGER reject_unchanged_tool BEFORE UPDATE ON message_tool_calls
	 WHEN OLD.id <> 'call_1' BEGIN SELECT RAISE(ABORT, 'unexpected tool call update'); END`)
	execSQL(t, db, `CREATE TRIGGER reject_unchanged_entry BEFORE UPDATE ON message_activity_entries
	 WHEN OLD.entry_id <> 'call_1' BEGIN SELECT RAISE(ABORT, 'unexpected entry update'); END`)
	require.NoError(t, repo.CheckpointReply(ctx, reply))
	execSQL(t, db, `DROP TRIGGER reject_unchanged_tool`)
	execSQL(t, db, `DROP TRIGGER reject_unchanged_entry`)

	calls := storedToolCallRows(t, db, msgID(2))
	require.Len(t, calls, 2)
	require.Equal(t, "ok", calls[0].Result)
	require.Empty(t, calls[1].Result)

	// Unchanged resave must not update any child row.
	for _, table := range []string{
		"message_tool_calls", "message_activity_rounds", "message_activity_entries",
	} {
		execSQL(t, db, `CREATE TRIGGER reject_unchanged_`+table+` BEFORE UPDATE ON `+table+
			` BEGIN SELECT RAISE(ABORT, 'unexpected child update'); END`)
	}
	require.NoError(t, repo.CheckpointReply(ctx, reply))
}

func TestDialogueRepositoryToolCallClippingAndOversizedSource(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime

	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))
	reply := turn.Reply
	require.NoError(t, reply.StartStreaming(base.Add(time.Second)))
	largeArgs := strings.Repeat("a", convdomain.MaxToolArgumentBytes-1) + "é" + "tail"
	index, err := reply.StartToolCall(convdomain.ToolCallRecord{
		ID:        "call_clip",
		Name:      "tool",
		Arguments: largeArgs,
	}, base.Add(2*time.Second))
	require.NoError(t, err)
	largeResult := strings.Repeat("я", convdomain.MaxToolResultBytes/2+10)
	require.NoError(t, reply.FinishToolCall(index, largeResult, convdomain.ToolCallCompleted, false,
		7*time.Millisecond, false, base.Add(3*time.Second)))
	require.NoError(t, reply.Complete(base.Add(4*time.Second), nil))
	require.NoError(t, repo.FinalizeReply(ctx, reply))

	got := readAllHistory(t, repo)[1].Message.ToolCalls()[0]
	require.True(t, got.Truncated)
	require.LessOrEqual(t, len(got.Arguments), convdomain.MaxToolArgumentBytes)
	require.LessOrEqual(t, len(got.Result), convdomain.MaxToolResultBytes)
	require.True(t, utf8.ValidString(got.Arguments))
	require.True(t, utf8.ValidString(got.Result))
	raw := storedToolCallRows(t, db, msgID(2))
	require.Len(t, raw, 1)
	require.Equal(t, int64(1), raw[0].Truncated)
	require.Equal(t, got.Arguments, raw[0].Arguments)
	require.Equal(t, got.Result, raw[0].Result)

	// Raw restored artifacts are stored without extra clipping by the adapter.
	db2 := newTestDB(t)
	repo2 := NewDialogueRepository(db2)
	user := mustMessage(t, msgID(10), convdomain.RoleUser, "hi", convdomain.MessageCompleted, base, base)
	oversizedArgs := strings.Repeat("я", 10_000)
	oversizedResult := strings.Repeat("b", 20_000)
	active, err := convdomain.RestoreReply(
		msgID(11),
		convdomain.MessageStreaming,
		"hello",
		base,
		base,
		convdomain.RestoredArtifacts{ToolCalls: []convdomain.ToolCallRecord{{
			ID:        "call_raw",
			Name:      "tool",
			Arguments: oversizedArgs,
			Result:    oversizedResult,
			Status:    convdomain.ToolCallCompleted,
		}}},
		nil,
	)
	require.NoError(t, err)
	require.NoError(t, repo2.BeginTurn(ctx, convdomain.Turn{
		UserMessages: []convdomain.Message{user},
		Reply:        *active,
	}))
	gotRaw := readAllHistory(t, repo2)[1].Message.ToolCalls()[0]
	require.Equal(t, oversizedArgs, gotRaw.Arguments)
	require.Equal(t, oversizedResult, gotRaw.Result)
	require.False(t, gotRaw.Truncated)
}

func TestDialogueRepositoryActivityCorruptData(t *testing.T) {
	t.Parallel()
	ignoredCheck := func(t *testing.T, db *DB, query string, args ...any) {
		t.Helper()
		execSQL(t, db, `PRAGMA ignore_check_constraints = ON`)
		execSQL(t, db, query, args...)
	}
	tests := []struct {
		name    string
		corrupt func(t *testing.T, db *DB)
	}{
		{
			name: "zero activity version",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE messages SET activity_version = 0 WHERE id = ?`, string(msgID(2)))
			},
		},
		{
			name: "negative activity version",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE messages SET activity_version = -1 WHERE id = ?`, string(msgID(2)))
			},
		},
		{
			name: "activity rows without activity version",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE messages SET activity_version = NULL WHERE id = ?`, string(msgID(2)))
			},
		},
		{
			name: "activity on non-assistant message",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE messages SET activity_version = 1 WHERE id = ?`, string(msgID(1)))
			},
		},
		{
			name: "invalid round boundary",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_activity_rounds SET boundary = 'weird'
				      WHERE message_id = ? AND round_number = 1`, string(msgID(2)))
			},
		},
		{
			name: "negative round duration",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_activity_rounds SET duration_ns = -1
				      WHERE message_id = ? AND round_number = 1`, string(msgID(2)))
			},
		},
		{
			name: "round ends before it starts",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_activity_rounds SET ended_at_ns = started_at_ns - 1
				      WHERE message_id = ? AND round_number = 1`, string(msgID(2)))
			},
		},
		{
			name: "invalid entry kind",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_activity_entries SET kind = 'hologram'
				      WHERE message_id = ? AND entry_id = 'seg_1'`, string(msgID(2)))
			},
		},
		{
			name: "invalid entry placement",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_activity_entries SET placement = 'elsewhere'
				      WHERE message_id = ? AND entry_id = 'seg_1'`, string(msgID(2)))
			},
		},
		{
			name: "invalid range source",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_activity_entries SET range_source = 'other'
				      WHERE message_id = ? AND entry_id = 'seg_1'`, string(msgID(2)))
			},
		},
		{
			name: "partial range",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_activity_entries SET range_end = NULL
				      WHERE message_id = ? AND entry_id = 'seg_1'`, string(msgID(2)))
			},
		},
		{
			name: "empty range",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_activity_entries SET range_end = range_start
				      WHERE message_id = ? AND entry_id = 'seg_1'`, string(msgID(2)))
			},
		},
		{
			name: "range out of bounds",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE message_activity_entries SET range_end = 1000
				      WHERE message_id = ? AND entry_id = 'seg_1'`, string(msgID(2)))
			},
		},
		{
			name: "range splits utf8 rune",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE message_activity_entries SET range_end = 1
				      WHERE message_id = ? AND entry_id = 'seg_1'`, string(msgID(2)))
			},
		},
		{
			name: "negative entry duration",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_activity_entries SET duration_ns = -1
				      WHERE message_id = ? AND entry_id = 'seg_1'`, string(msgID(2)))
			},
		},
		{
			name: "entry ends before it starts",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_activity_entries SET ended_at_ns = started_at_ns - 1
				      WHERE message_id = ? AND entry_id = 'seg_1'`, string(msgID(2)))
			},
		},
		{
			name: "partial metadata",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_activity_entries SET metadata_label = NULL
				      WHERE message_id = ? AND entry_id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "action tool_call_id mismatch",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `PRAGMA foreign_keys = OFF`)
				ignoredCheck(t, db, `UPDATE message_activity_entries SET tool_call_id = 'other'
				      WHERE message_id = ? AND entry_id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "non-action entry carries tool_call_id",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_activity_entries SET tool_call_id = 'call_1'
				      WHERE message_id = ? AND entry_id = 'seg_1'`, string(msgID(2)))
			},
		},
		{
			name: "action entry references missing tool call",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `PRAGMA foreign_keys = OFF`)
				execSQL(t, db, `DELETE FROM message_tool_calls WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "unknown tool call status",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_tool_calls SET status = 'paused'
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "negative tool call duration",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_tool_calls SET duration_ms = -1
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "tool call duration out of range",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_tool_calls SET duration_ms = 9223372036855
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "invalid tool call is_error",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_tool_calls SET is_error = 2
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "invalid tool call truncated",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_tool_calls SET truncated = 2
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "empty tool call name",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_tool_calls SET name = ''
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "empty tool call id",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `PRAGMA foreign_keys = OFF`)
				ignoredCheck(t, db, `UPDATE message_tool_calls SET id = ''
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "running tool call on completed message",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE message_tool_calls SET status = 'running'
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "tool call on non-assistant message",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db,
					`INSERT INTO message_tool_calls (
					     message_id, position, id, name, arguments, result,
					     status, is_error, duration_ms, truncated
					 ) VALUES (?, 0, 'call_user', 'tool', '{}', '', 'completed', 0, 0, 0)`,
					string(msgID(1)),
				)
			},
		},
		{
			name: "reasoning on non-assistant message",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE messages SET reasoning = 'nope' WHERE id = ?`, string(msgID(1)))
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			repo := NewDialogueRepository(db)
			seedActivityReply(t, db, repo)
			tc.corrupt(t, db)
			got, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{Limit: 10})
			require.ErrorIs(t, err, ErrCorruptData)
			require.Nil(t, got.Messages)
		})
	}
}

func storedActivityVersion(t *testing.T, db *DB, messageID convdomain.MessageID) sql.NullInt64 {
	t.Helper()
	var version sql.NullInt64
	require.NoError(t, db.sql.QueryRowContext(context.Background(),
		`SELECT activity_version FROM messages WHERE id = ?`, string(messageID)).Scan(&version))
	return version
}

func storedToolCallRows(t *testing.T, db *DB, messageID convdomain.MessageID) []messageToolCallRow {
	t.Helper()
	var rows []messageToolCallRow
	require.NoError(t, db.sql.SelectContext(context.Background(), &rows,
		`SELECT message_id, position, id, name, arguments, result,
		        status, is_error, duration_ms, truncated
		   FROM message_tool_calls
		  WHERE message_id = ?
		  ORDER BY position`,
		string(messageID),
	))
	return rows
}

func storedActivityRoundRows(t *testing.T, db *DB, messageID convdomain.MessageID) []messageActivityRoundRow {
	t.Helper()
	var rows []messageActivityRoundRow
	require.NoError(t, db.sql.SelectContext(context.Background(), &rows,
		`SELECT message_id, round_number, boundary, started_at_ns, ended_at_ns, duration_ns
		   FROM message_activity_rounds
		  WHERE message_id = ?
		  ORDER BY round_number`,
		string(messageID),
	))
	return rows
}

func storedActivityEntryRows(t *testing.T, db *DB, messageID convdomain.MessageID) []messageActivityEntryRow {
	t.Helper()
	var rows []messageActivityEntryRow
	require.NoError(t, db.sql.SelectContext(context.Background(), &rows,
		`SELECT message_id, position, entry_id, kind, placement, round_number,
		        range_source, range_start, range_end,
		        started_at_ns, ended_at_ns, duration_ns,
		        metadata_kind, metadata_label, metadata_icon, metadata_group,
		        tool_call_id
		   FROM message_activity_entries
		  WHERE message_id = ?
		  ORDER BY position`,
		string(messageID),
	))
	return rows
}
