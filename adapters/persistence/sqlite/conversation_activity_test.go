package sqlite

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

func activityConversation(t *testing.T, id convdomain.ConversationID) *convdomain.Conversation {
	t.Helper()
	base := testBaseTime
	conv, err := convdomain.NewConversation(id, "Activity", base)
	require.NoError(t, err)

	_, err = conv.AppendUserMessage(msgID(1), "Вопрос", base.Add(time.Second))
	require.NoError(t, err)

	replyID := msgID(2)
	t0 := base.Add(2*time.Second + 123456789*time.Nanosecond)
	_, err = conv.BeginAssistantReply(replyID, t0)
	require.NoError(t, err)
	require.NoError(t, conv.StartAssistantStreaming(replyID, t0))
	require.NoError(t, conv.StartAssistantRound(replyID, t0.Add(10*time.Millisecond)))

	_, err = conv.AppendAssistantReasoning(replyID, "Ду", t0.Add(20*time.Millisecond))
	require.NoError(t, err)
	_, err = conv.AppendAssistantReasoning(replyID, "маю", t0.Add(30*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, conv.AppendAssistantDelta(replyID, "Привет, ", t0.Add(40*time.Millisecond)))
	require.NoError(t, conv.AppendAssistantDelta(replyID, "мир", t0.Add(50*time.Millisecond)))
	require.NoError(t, conv.EndAssistantRound(replyID, convdomain.ActivityBoundaryToolCalls, t0.Add(60*time.Millisecond)))

	toolIndex, err := conv.StartToolCallWithMetadata(replyID, convdomain.ToolCallRecord{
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
	require.NoError(t, conv.FinishToolCall(
		replyID,
		toolIndex,
		"результат",
		convdomain.ToolCallCompleted,
		false,
		5*time.Millisecond,
		false,
		t0.Add(80*time.Millisecond),
	))

	require.NoError(t, conv.StartAssistantRound(replyID, t0.Add(90*time.Millisecond)))
	require.NoError(t, conv.AppendAssistantDelta(replyID, "Ответ", t0.Add(100*time.Millisecond)))
	require.NoError(t, conv.AppendAssistantDelta(replyID, "!", t0.Add(110*time.Millisecond)))
	require.NoError(t, conv.CompleteAssistantReply(replyID, t0.Add(120*time.Millisecond), nil))
	return conv
}

func completedActivity(label string) *convdomain.ActivityIndex {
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

func activityOnlyConversation(t *testing.T, activity *convdomain.ActivityIndex) *convdomain.Conversation {
	t.Helper()
	base := testBaseTime
	user := mustMessage(t, msgID(1), convdomain.RoleUser, "hi",
		convdomain.MessageCompleted, base, base)
	assistant := mustMessageWithArtifacts(t, msgID(2), convdomain.RoleAssistant, "hello",
		convdomain.MessageCompleted, base.Add(time.Second), base.Add(time.Second),
		convdomain.RestoredArtifacts{Activity: activity})
	return mustConversation(t, convID(1), "Chat", base, base.Add(time.Second), user, assistant)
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

func TestConversationRepositoryMessageActivityRoundTripUnicode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	conv := activityConversation(t, convID(1))

	require.NoError(t, repo.Save(ctx, conv))
	got, err := repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	assertConversationStored(t, conv, got)

	wantReply, ok := conv.Message(msgID(2))
	require.True(t, ok)
	gotReply, ok := got.Message(msgID(2))
	require.True(t, ok)
	require.NotNil(t, gotReply.Activity())
	require.Equal(t, wantReply.Activity(), gotReply.Activity())
	require.Equal(t, "Ответ!", gotReply.FinalText())
	require.Equal(t, "Привет, мир", gotReply.CommentaryText())
	require.Equal(t, "Думаю", gotReply.ActivityText(convdomain.ActivityKindReasoning))

	require.Equal(t, sql.NullInt64{Int64: 1, Valid: true}, storedActivityVersion(t, db, msgID(2)))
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
	require.Equal(t, "round", entries[0].Placement)
	require.Equal(t, int64(1), entries[0].RoundNumber.Int64)
	require.Equal(t, "reasoning", entries[0].RangeSource.String)
	require.Equal(t, int64(0), entries[0].RangeStart.Int64)
	require.Equal(t, int64(len("Думаю")), entries[0].RangeEnd.Int64)
	require.False(t, entries[0].ToolCallID.Valid)
	require.Equal(t, "commentary", entries[1].Kind)
	require.Equal(t, "text", entries[1].RangeSource.String)
	require.Equal(t, "call_1", entries[2].EntryID)
	require.Equal(t, "action", entries[2].Kind)
	require.Equal(t, "tool_boundary", entries[2].Placement)
	require.Equal(t, "call_1", entries[2].ToolCallID.String)
	require.False(t, entries[2].RangeSource.Valid)
	require.Equal(t, "lookup", entries[2].MetadataKind.String)
	require.Equal(t, "Lookup", entries[2].MetadataLabel.String)
	require.Equal(t, "search", entries[2].MetadataIcon.String)
	require.Equal(t, "tools", entries[2].MetadataGroup.String)
	require.Equal(t, "final", entries[3].Kind)
	require.Equal(t, int64(2), entries[3].RoundNumber.Int64)

	// Idempotent resave keeps the same structure and row counts.
	require.NoError(t, repo.Save(ctx, conv))
	gotAgain, err := repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	assertConversationStored(t, conv, gotAgain)
	gotAgainReply, ok := gotAgain.Message(msgID(2))
	require.True(t, ok)
	require.Equal(t, wantReply.Activity(), gotAgainReply.Activity())
	require.Len(t, storedToolCallRows(t, db, msgID(2)), 1)
	require.Len(t, storedActivityRoundRows(t, db, msgID(2)), 2)
	require.Len(t, storedActivityEntryRows(t, db, msgID(2)), 4)
}

func TestConversationRepositoryMessageActivityEncoding(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	withActivity := mustMessageWithArtifacts(t, msgID(1), convdomain.RoleAssistant, "hello",
		convdomain.MessageCompleted, base, base,
		convdomain.RestoredArtifacts{Activity: completedActivity("answer")})
	conv := mustConversation(t, convID(1), "Chat", base, base, withActivity)
	require.NoError(t, repo.Save(ctx, conv))
	require.Equal(t, sql.NullInt64{Int64: 1, Valid: true}, storedActivityVersion(t, db, msgID(1)))
	entries := storedActivityEntryRows(t, db, msgID(1))
	require.Len(t, entries, 1)
	require.Empty(t, entries[0].MetadataKind.String)
	require.Equal(t, "answer", entries[0].MetadataLabel.String)
	require.Empty(t, entries[0].MetadataIcon.String)
	require.Empty(t, entries[0].MetadataGroup.String)

	// A message without an index has NULL version and no child rows.
	legacy := mustMessage(t, msgID(2), convdomain.RoleAssistant, "plain",
		convdomain.MessageCompleted, base, base)
	convNoActivity := mustConversation(t, convID(2), "Plain", base, base, legacy)
	require.NoError(t, repo.Save(ctx, convNoActivity))
	require.False(t, storedActivityVersion(t, db, msgID(2)).Valid)
	require.Empty(t, storedActivityRoundRows(t, db, msgID(2)))
	require.Empty(t, storedActivityEntryRows(t, db, msgID(2)))
	require.Empty(t, storedToolCallRows(t, db, msgID(2)))
}

func TestConversationRepositoryMessageActivityCorruptData(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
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
				ignoredCheck(t, db, `PRAGMA foreign_keys = OFF`)
				execSQL(t, db, `PRAGMA ignore_check_constraints = ON`)
				execSQL(t, db, `UPDATE message_activity_entries SET tool_call_id = 'other'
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
				execSQL(t, db, `DELETE FROM message_tool_calls WHERE message_id = ? AND id = 'call_1'`,
					string(msgID(2)))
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
				execSQL(t, db, `PRAGMA ignore_check_constraints = ON`)
				execSQL(t, db, `UPDATE message_tool_calls SET id = ''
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
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := newTestDB(t)
			repo := NewConversationRepository(db)
			require.NoError(t, repo.Save(ctx, activityConversation(t, convID(1))))
			tc.corrupt(t, db)

			got, err := repo.Get(ctx, convID(1))
			require.ErrorIs(t, err, ErrCorruptData)
			require.Nil(t, got)
		})
	}
}

func TestConversationRepositoryMessageActivityFutureVersionFallback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	require.NoError(t, repo.Save(ctx, activityOnlyConversation(t, completedActivity(""))))
	execSQL(t, db, `UPDATE messages SET activity_version = 2 WHERE id = ?`, string(msgID(2)))

	got, err := repo.Get(ctx, convID(1))
	require.NoError(t, err)
	require.NotNil(t, got)
	msg, ok := got.Message(msgID(2))
	require.True(t, ok)
	require.Equal(t, &convdomain.ActivityIndex{
		Version: 2,
		Entries: []convdomain.ActivityEntry{{
			ID:        "generic",
			Kind:      convdomain.ActivityKindGeneric,
			Placement: convdomain.ActivityPlacementUnknown,
		}},
		Rounds: []convdomain.ActivityRound{},
	}, msg.Activity())

	require.NoError(t, repo.Save(ctx, got))
	require.Equal(t, sql.NullInt64{Int64: 2, Valid: true}, storedActivityVersion(t, db, msgID(2)))
	entries := storedActivityEntryRows(t, db, msgID(2))
	require.Len(t, entries, 1)
	require.Equal(t, "generic", entries[0].EntryID)
	require.Equal(t, "generic", entries[0].Kind)
	require.Equal(t, "unknown", entries[0].Placement)
	require.False(t, entries[0].RoundNumber.Valid)
	require.Empty(t, storedActivityRoundRows(t, db, msgID(2)))
}

func TestConversationRepositorySaveDetectsActivityChange(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		before *convdomain.ActivityIndex
		after  *convdomain.ActivityIndex
	}{
		{
			name:   "activity added",
			before: nil,
			after:  completedActivity(""),
		},
		{
			name:   "activity changed",
			before: completedActivity("first"),
			after:  completedActivity("second"),
		},
		{
			name:   "activity cleared",
			before: completedActivity("first"),
			after:  nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			repo := NewConversationRepository(db)

			before := activityOnlyConversation(t, tc.before)
			require.NoError(t, repo.Save(ctx, before))
			gotBefore, err := repo.Get(ctx, convID(1))
			require.NoError(t, err)
			assertConversationStored(t, before, gotBefore)
			beforeMsg, ok := gotBefore.Message(msgID(2))
			require.True(t, ok)
			require.Equal(t, tc.before, beforeMsg.Activity())

			after := activityOnlyConversation(t, tc.after)
			require.NoError(t, repo.Save(ctx, after))
			gotAfter, err := repo.Get(ctx, convID(1))
			require.NoError(t, err)
			assertConversationStored(t, after, gotAfter)
			afterMsg, ok := gotAfter.Message(msgID(2))
			require.True(t, ok)
			require.Equal(t, tc.after, afterMsg.Activity())

			version := storedActivityVersion(t, db, msgID(2))
			if tc.after == nil {
				require.False(t, version.Valid)
				require.Empty(t, storedActivityRoundRows(t, db, msgID(2)))
				require.Empty(t, storedActivityEntryRows(t, db, msgID(2)))
				return
			}
			require.Equal(t, sql.NullInt64{Int64: 1, Valid: true}, version)
			require.Len(t, storedActivityRoundRows(t, db, msgID(2)), 1)
			require.Len(t, storedActivityEntryRows(t, db, msgID(2)), 1)
		})
	}
}

func TestConversationRepositoryMessageActivitySaveRollsBackAndRecovers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	before := activityOnlyConversation(t, completedActivity("before"))
	require.NoError(t, repo.Save(ctx, before))

	execSQL(t, db, `CREATE TRIGGER reject_activity_entry_update
	 BEFORE UPDATE ON message_activity_entries
	 WHEN OLD.message_id = '`+string(msgID(2))+`'
	 BEGIN SELECT RAISE(ABORT, 'injected activity entry failure'); END`)

	after := activityOnlyConversation(t, completedActivity("after"))
	err := repo.Save(ctx, after)
	require.ErrorContains(t, err, "injected activity entry failure")

	got, err := repo.Get(ctx, convID(1))
	require.NoError(t, err)
	msg, ok := got.Message(msgID(2))
	require.True(t, ok)
	require.Equal(t, before.Messages()[1].Activity(), msg.Activity())
	entries := storedActivityEntryRows(t, db, msgID(2))
	require.Len(t, entries, 1)
	require.Equal(t, "before", entries[0].MetadataLabel.String)

	execSQL(t, db, `DROP TRIGGER reject_activity_entry_update`)
	require.NoError(t, repo.Save(ctx, after))
	recovered, err := repo.Get(ctx, convID(1))
	require.NoError(t, err)
	recoveredMsg, ok := recovered.Message(msgID(2))
	require.True(t, ok)
	require.Equal(t, after.Messages()[1].Activity(), recoveredMsg.Activity())
}

func TestConversationRepositoryMessageActivityStartupRecovery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	conv, err := convdomain.NewConversation(convID(1), "Recover", base)
	require.NoError(t, err)
	_, err = conv.AppendUserMessage(msgID(1), "hi", base.Add(time.Second))
	require.NoError(t, err)
	replyID := msgID(2)
	_, err = conv.BeginAssistantReply(replyID, base.Add(2*time.Second))
	require.NoError(t, err)
	require.NoError(t, conv.StartAssistantStreaming(replyID, base.Add(2*time.Second)))
	require.NoError(t, conv.StartAssistantRound(replyID, base.Add(2*time.Second)))
	require.NoError(t, conv.AppendAssistantDelta(replyID, "partial", base.Add(3*time.Second)))
	_, err = conv.StartToolCall(replyID, convdomain.ToolCallRecord{
		ID:        "call_recover",
		Name:      "slow",
		Arguments: `{}`,
	}, base.Add(3*time.Second))
	require.NoError(t, err)

	require.NoError(t, repo.Save(ctx, conv))
	stored, err := repo.Get(ctx, convID(1))
	require.NoError(t, err)
	storedReply, ok := stored.Message(replyID)
	require.True(t, ok)
	require.NotNil(t, storedReply.Activity())
	require.Equal(t, convdomain.ActivityBoundaryOpen, storedReply.Activity().Rounds[0].Boundary)
	require.Equal(t, convdomain.ToolCallRunning, storedReply.ToolCalls()[0].Status)

	require.NoError(t, stored.FailAssistantReply(replyID, "interrupted by restart", base.Add(4*time.Second), nil))
	require.NoError(t, repo.Save(ctx, stored))

	recovered, err := repo.Get(ctx, convID(1))
	require.NoError(t, err)
	recoveredReply, ok := recovered.Message(replyID)
	require.True(t, ok)
	require.Equal(t, convdomain.MessageFailed, recoveredReply.Status())
	activity := recoveredReply.Activity()
	require.NotNil(t, activity)
	require.Len(t, activity.Rounds, 1)
	require.Equal(t, convdomain.ActivityBoundaryFailed, activity.Rounds[0].Boundary)
	require.Equal(t, "partial", recoveredReply.CommentaryText())
	require.Len(t, recoveredReply.ToolCalls(), 1)
	require.Equal(t, convdomain.ToolCallFailed, recoveredReply.ToolCalls()[0].Status)
	require.True(t, recoveredReply.ToolCalls()[0].IsError)
	rounds := storedActivityRoundRows(t, db, replyID)
	require.Len(t, rounds, 1)
	require.Equal(t, "failed", rounds[0].Boundary)
	require.True(t, rounds[0].StartedAtNs.Valid)
	require.Equal(t, base.Add(2*time.Second).UnixNano(), rounds[0].StartedAtNs.Int64)
}

func TestConversationRepositoryMessageActivityTimingAndMetadataPrecision(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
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
	conv := activityOnlyConversation(t, activity)
	require.NoError(t, repo.Save(ctx, conv))
	got, err := repo.Get(ctx, convID(1))
	require.NoError(t, err)
	reply, ok := got.Message(msgID(2))
	require.True(t, ok)
	require.Equal(t, activity, reply.Activity())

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

func TestConversationRepositoryMessageActivityClearsStaleChildren(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	conv := activityConversation(t, convID(1))
	require.NoError(t, repo.Save(ctx, conv))
	require.Len(t, storedToolCallRows(t, db, msgID(2)), 1)
	require.Len(t, storedActivityRoundRows(t, db, msgID(2)), 2)
	require.Len(t, storedActivityEntryRows(t, db, msgID(2)), 4)

	cleared := mustConversation(t, convID(1), "Activity", testBaseTime, testBaseTime.Add(3*time.Second),
		mustMessage(t, msgID(1), convdomain.RoleUser, "Вопрос",
			convdomain.MessageCompleted, testBaseTime, testBaseTime.Add(time.Second)),
		mustMessage(t, msgID(2), convdomain.RoleAssistant, "Ответ!",
			convdomain.MessageCompleted, testBaseTime.Add(2*time.Second), testBaseTime.Add(2*time.Second)),
	)
	require.NoError(t, repo.Save(ctx, cleared))
	got, err := repo.Get(ctx, convID(1))
	require.NoError(t, err)
	gotReply, ok := got.Message(msgID(2))
	require.True(t, ok)
	require.Nil(t, gotReply.Activity())
	require.Nil(t, gotReply.ToolCalls())
	require.False(t, storedActivityVersion(t, db, msgID(2)).Valid)
	require.Empty(t, storedToolCallRows(t, db, msgID(2)))
	require.Empty(t, storedActivityRoundRows(t, db, msgID(2)))
	require.Empty(t, storedActivityEntryRows(t, db, msgID(2)))
}
