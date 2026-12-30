package sqlite

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
)

func TestDialogueRepositoryBeginTurnAtomicAndRestore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := NewDialogueRepository(newTestDB(t))
	base := testBaseTime

	turn := mustTurn(t, []convdomain.MessageID{msgID(1), msgID(2)}, msgID(3), []string{"first", "second"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))
	require.Equal(t, 3, rowCount(t, repo.db, "messages"))

	var rows []struct {
		Seq    int64  `db:"seq"`
		ID     string `db:"id"`
		Role   string `db:"role"`
		Status string `db:"status"`
	}
	require.NoError(t, repo.db.sql.SelectContext(ctx, &rows,
		`SELECT seq, id, role, status FROM messages ORDER BY seq`))
	require.Len(t, rows, 3)
	require.Equal(t, string(msgID(1)), rows[0].ID)
	require.Equal(t, "user", rows[0].Role)
	require.Equal(t, "completed", rows[0].Status)
	require.Equal(t, string(msgID(2)), rows[1].ID)
	require.Equal(t, string(msgID(3)), rows[2].ID)
	require.Equal(t, "assistant", rows[2].Role)
	require.Equal(t, "pending", rows[2].Status)
	require.Less(t, rows[0].Seq, rows[1].Seq)
	require.Less(t, rows[1].Seq, rows[2].Seq)

	history := readAllHistory(t, repo)
	require.Len(t, history, 3)
	require.Equal(t, "first", history[0].Message.Text())
	require.Equal(t, "second", history[1].Message.Text())
	require.Equal(t, convdomain.MessagePending, history[2].Message.Status())
	require.Equal(t, 0, rowCount(t, repo.db, "message_stats"))

	second := mustTurn(t, []convdomain.MessageID{msgID(4)}, msgID(5), []string{"third"}, base)
	err := repo.BeginTurn(ctx, second)
	require.ErrorIs(t, err, convdomain.ErrGenerationInProgress)
	require.Equal(t, 3, rowCount(t, repo.db, "messages"))

	reply := turn.Reply
	require.NoError(t, reply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, reply.AppendDelta("answer", base.Add(2*time.Second)))
	stats := fixtureReplyStats(t)
	require.NoError(t, reply.Complete(base.Add(3*time.Second), stats))
	require.NoError(t, repo.FinalizeReply(ctx, reply))

	require.NoError(t, repo.BeginTurn(ctx, second))
	require.Equal(t, 5, rowCount(t, repo.db, "messages"))
	history = readAllHistory(t, repo)
	require.Len(t, history, 5)
	require.Equal(t, convdomain.MessageCompleted, history[2].Message.Status())
	require.Equal(t, stats, history[2].Message.Stats())
	require.Equal(t, convdomain.MessagePending, history[4].Message.Status())
}

func TestDialogueRepositoryBeginTurnValidationAndStreamingPlaceholder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)

	require.Error(t, repo.BeginTurn(ctx, convdomain.Turn{}))
	require.Equal(t, 0, rowCount(t, db, "messages"))

	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, turn.StartReplyStreaming(base.Add(time.Second)))
	require.NoError(t, repo.BeginTurn(ctx, turn))
	history := readAllHistory(t, repo)
	require.Len(t, history, 2)
	require.Equal(t, convdomain.MessageStreaming, history[1].Message.Status())
	assertTimeMillis(t, base.Add(time.Second), history[1].Message.UpdatedAt())
}

func TestDialogueRepositoryBeginTurnRollsBackOnInsertFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1), msgID(2)}, msgID(3), []string{"a", "b"}, base)
	execSQL(t, db, fmt.Sprintf(
		`CREATE TRIGGER reject_reply BEFORE INSERT ON messages
		 WHEN NEW.id = '%s'
		 BEGIN SELECT RAISE(ABORT, 'injected begin failure'); END`,
		string(msgID(3)),
	))
	err := repo.BeginTurn(ctx, turn)
	require.ErrorContains(t, err, "injected begin failure")
	require.Equal(t, 0, rowCount(t, db, "messages"))

	execSQL(t, db, `DROP TRIGGER reject_reply`)
	require.NoError(t, repo.BeginTurn(ctx, turn))
	require.Equal(t, 3, rowCount(t, db, "messages"))
}

func TestDialogueRepositoryCheckpointReplyCurrentOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hello"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))

	reply := turn.Reply
	t0 := base.Add(time.Second)
	require.NoError(t, reply.StartStreaming(t0))
	require.NoError(t, reply.StartRound(t0.Add(10*time.Millisecond)))
	_, err := reply.AppendReasoning("think", t0.Add(20*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, reply.AppendDelta("Hel", t0.Add(30*time.Millisecond)))
	require.NoError(t, reply.EndRound(convdomain.ActivityBoundaryToolCalls, t0.Add(40*time.Millisecond)))
	_, err = reply.StartToolCallWithMetadata(convdomain.ToolCallRecord{
		ID:        "call_1",
		Name:      "lookup",
		Arguments: `{"q":"x"}`,
	}, &convdomain.ActivityMetadata{Kind: "lookup", Label: "Lookup", Icon: "search", Group: "tools"}, t0.Add(50*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, repo.CheckpointReply(ctx, reply))

	history := readAllHistory(t, repo)
	require.Len(t, history, 2)
	require.Equal(t, convdomain.MessageCompleted, history[0].Message.Status())
	require.Equal(t, "hello", history[0].Message.Text())
	got := history[1].Message
	require.Equal(t, convdomain.MessageStreaming, got.Status())
	require.Equal(t, "Hel", got.Text())
	require.Equal(t, "think", got.Reasoning())
	require.Len(t, got.ToolCalls(), 1)
	require.Equal(t, convdomain.ToolCallRunning, got.ToolCalls()[0].Status)
	require.NotNil(t, got.Activity())
	require.Len(t, got.Activity().Rounds, 1)
	require.Equal(t, convdomain.ActivityBoundaryToolCalls, got.Activity().Rounds[0].Boundary)
	require.Equal(t, 0, rowCount(t, db, "message_stats"))

	// A later checkpoint updates only the reply row and its children.
	require.NoError(t, reply.StartRound(t0.Add(60*time.Millisecond)))
	require.NoError(t, reply.AppendDelta("lo", t0.Add(70*time.Millisecond)))
	require.NoError(t, reply.FinishToolCall(0, "ok", convdomain.ToolCallCompleted, false,
		5*time.Millisecond, false, t0.Add(80*time.Millisecond)))
	require.NoError(t, repo.CheckpointReply(ctx, reply))
	history = readAllHistory(t, repo)
	got = history[1].Message
	require.Equal(t, "Hello", got.Text())
	require.Equal(t, "think", got.Reasoning())
	require.Equal(t, convdomain.ToolCallCompleted, got.ToolCalls()[0].Status)
	require.Equal(t, "ok", got.ToolCalls()[0].Result)
	require.Len(t, got.Activity().Rounds, 2)
	require.Equal(t, "hello", history[0].Message.Text())

	// Missing reply id is stale.
	missing, err := convdomain.NewPendingReply(msgID(404), base)
	require.NoError(t, err)
	require.ErrorIs(t, repo.CheckpointReply(ctx, *missing), convports.ErrStaleReply)

	// A terminal input state is stale for checkpoint.
	completed := reply.Clone()
	require.NoError(t, completed.Complete(t0.Add(90*time.Millisecond), nil))
	require.ErrorIs(t, repo.CheckpointReply(ctx, completed), convports.ErrStaleReply)

	require.NoError(t, repo.FinalizeReply(ctx, completed))
	require.ErrorIs(t, repo.CheckpointReply(ctx, reply), convports.ErrStaleReply)
	stored := readAllHistory(t, repo)[1].Message
	require.Equal(t, convdomain.MessageCompleted, stored.Status())
	require.Equal(t, "Hello", stored.Text())
}

func TestDialogueRepositoryCheckpointReplyRollsBackAll(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))

	reply := turn.Reply
	require.NoError(t, reply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, reply.StartRound(base.Add(2*time.Second)))
	require.NoError(t, reply.AppendDelta("one", base.Add(3*time.Second)))
	require.NoError(t, reply.EndRound(convdomain.ActivityBoundaryToolCalls, base.Add(3*time.Second)))
	_, err := reply.StartToolCall(convdomain.ToolCallRecord{ID: "call_1", Name: "tool", Arguments: "{}"}, base.Add(4*time.Second))
	require.NoError(t, err)
	require.NoError(t, repo.CheckpointReply(ctx, reply))

	execSQL(t, db, fmt.Sprintf(
		`CREATE TRIGGER reject_entry BEFORE INSERT ON message_activity_entries
		 WHEN NEW.message_id = '%s'
		 BEGIN SELECT RAISE(ABORT, 'injected checkpoint failure'); END`,
		string(msgID(2)),
	))
	require.NoError(t, reply.StartRound(base.Add(5*time.Second)))
	require.NoError(t, reply.AppendDelta("two", base.Add(6*time.Second)))
	err = repo.CheckpointReply(ctx, reply)
	require.ErrorContains(t, err, "injected checkpoint failure")

	stored := readAllHistory(t, repo)[1].Message
	require.Equal(t, convdomain.MessageStreaming, stored.Status())
	require.Equal(t, "one", stored.Text())
	require.Len(t, stored.Activity().Rounds, 1)
	require.Equal(t, 1, rowCount(t, db, "message_tool_calls"))

	execSQL(t, db, `DROP TRIGGER reject_entry`)
	require.NoError(t, repo.CheckpointReply(ctx, reply))
	stored = readAllHistory(t, repo)[1].Message
	require.Equal(t, "onetwo", stored.Text())
	require.Len(t, stored.Activity().Rounds, 2)
}

func TestDialogueRepositoryFinalizeReplyAtomicAndStale(t *testing.T) {
	tests := []struct {
		name     string
		status   convdomain.MessageStatus
		finalize func(t *testing.T, reply *convdomain.Reply, toolIndex int, now time.Time, stats *convdomain.ReplyStats)
	}{
		{
			name:   "completed",
			status: convdomain.MessageCompleted,
			finalize: func(t *testing.T, reply *convdomain.Reply, toolIndex int, now time.Time, stats *convdomain.ReplyStats) {
				require.NoError(t, reply.FinishToolCall(toolIndex, "ok", convdomain.ToolCallCompleted,
					false, time.Millisecond, false, now.Add(-time.Millisecond)))
				require.NoError(t, reply.Complete(now, stats))
			},
		},
		{
			name:   "failed",
			status: convdomain.MessageFailed,
			finalize: func(t *testing.T, reply *convdomain.Reply, _ int, now time.Time, stats *convdomain.ReplyStats) {
				require.NoError(t, reply.Fail("provider error", now, stats))
			},
		},
		{
			name:   "cancelled",
			status: convdomain.MessageCancelled,
			finalize: func(t *testing.T, reply *convdomain.Reply, _ int, now time.Time, stats *convdomain.ReplyStats) {
				require.NoError(t, reply.Cancel(now, stats))
			},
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

			reply := turn.Reply
			t0 := base.Add(time.Second)
			require.NoError(t, reply.StartStreaming(t0))
			require.NoError(t, reply.StartRound(t0.Add(10*time.Millisecond)))
			require.NoError(t, reply.AppendDelta("partial", t0.Add(20*time.Millisecond)))
			toolIndex, err := reply.StartToolCall(convdomain.ToolCallRecord{ID: "call_1", Name: "tool", Arguments: "{}"}, t0.Add(30*time.Millisecond))
			require.NoError(t, err)
			require.NoError(t, repo.CheckpointReply(ctx, reply))

			stats := fixtureReplyStats(t)
			tc.finalize(t, &reply, toolIndex, t0.Add(40*time.Millisecond), stats)
			require.NoError(t, repo.FinalizeReply(ctx, reply))
			require.Equal(t, 1, rowCount(t, db, "message_stats"))

			history := readAllHistory(t, repo)
			got := history[1].Message
			require.Equal(t, tc.status, got.Status())
			require.Equal(t, stats, got.Stats())
			require.NotNil(t, got.Activity())
			require.Len(t, got.ToolCalls(), 1)
			require.NotEqual(t, convdomain.ToolCallRunning, got.ToolCalls()[0].Status)

			// A second finalize for the same reply is stale and changes nothing.
			require.ErrorIs(t, repo.FinalizeReply(ctx, reply), convports.ErrStaleReply)
			require.Equal(t, 1, rowCount(t, db, "message_stats"))
			again := readAllHistory(t, repo)[1].Message
			require.Equal(t, got.Status(), again.Status())
			require.Equal(t, got.Stats(), again.Stats())

			// A missing reply id is stale.
			missing, err := convdomain.NewPendingReply(msgID(404), base)
			require.NoError(t, err)
			require.NoError(t, missing.StartStreaming(base))
			require.NoError(t, missing.Cancel(base.Add(time.Second), nil))
			require.ErrorIs(t, repo.FinalizeReply(ctx, *missing), convports.ErrStaleReply)
		})
	}
}

func TestDialogueRepositoryFinalizeOldReplyWhileNewerActiveIsStale(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime

	first := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"one"}, base)
	require.NoError(t, repo.BeginTurn(ctx, first))
	reply := first.Reply
	require.NoError(t, reply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, reply.AppendDelta("done", base.Add(2*time.Second)))
	require.NoError(t, reply.Complete(base.Add(3*time.Second), nil))
	require.NoError(t, repo.FinalizeReply(ctx, reply))

	second := mustTurn(t, []convdomain.MessageID{msgID(3)}, msgID(4), []string{"two"}, base.Add(4*time.Second))
	require.NoError(t, repo.BeginTurn(ctx, second))
	require.ErrorIs(t, repo.FinalizeReply(ctx, reply), convports.ErrStaleReply)

	history := readAllHistory(t, repo)
	require.Len(t, history, 4)
	require.Equal(t, convdomain.MessageCompleted, history[1].Message.Status())
	require.Equal(t, convdomain.MessagePending, history[3].Message.Status())
}

func TestDialogueRepositoryFinalizeWithoutStatsRemovesStaleStatsRow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))
	execSQL(t, db, `PRAGMA foreign_keys = ON`)
	// Simulate a stale stats row on an active reply; finalize with nil stats must clear it.
	execSQL(t, db, `INSERT INTO message_stats (message_id, model, profile_id, context_window, usage_known, prompt_tokens, completion_tokens, total_tokens, cached_prompt_tokens, cache_write_tokens, reasoning_tokens, model_ms, tool_ms, decode_ms, steps_json) VALUES (?, 'm', 'p', 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, '[{"kind":"model","durationMs":1}]')`, string(msgID(2)))
	reply := turn.Reply
	require.NoError(t, reply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, reply.AppendDelta("done", base.Add(2*time.Second)))
	require.NoError(t, reply.Complete(base.Add(3*time.Second), nil))
	require.NoError(t, repo.FinalizeReply(ctx, reply))
	require.Equal(t, 0, rowCount(t, db, "message_stats"))
	require.Nil(t, readAllHistory(t, repo)[1].Message.Stats())
}

func TestDialogueRepositoryFinalizeRollsBackOnStatsFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))

	reply := turn.Reply
	require.NoError(t, reply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, reply.StartRound(base.Add(2*time.Second)))
	require.NoError(t, reply.AppendDelta("partial", base.Add(3*time.Second)))
	require.NoError(t, repo.CheckpointReply(ctx, reply))

	execSQL(t, db, fmt.Sprintf(
		`CREATE TRIGGER reject_stats BEFORE INSERT ON message_stats
		 WHEN NEW.message_id = '%s'
		 BEGIN SELECT RAISE(ABORT, 'injected stats failure'); END`,
		string(msgID(2)),
	))
	require.NoError(t, reply.AppendDelta(" final", base.Add(5*time.Second)))
	require.NoError(t, reply.Complete(base.Add(6*time.Second), fixtureReplyStats(t)))
	err := repo.FinalizeReply(ctx, reply)
	require.ErrorContains(t, err, "injected stats failure")

	require.Equal(t, 0, rowCount(t, db, "message_stats"))
	stored := readAllHistory(t, repo)[1].Message
	require.Equal(t, convdomain.MessageStreaming, stored.Status())
	require.Equal(t, "partial", stored.Text())
	require.Nil(t, stored.Stats())
	require.Len(t, stored.Activity().Rounds, 1)

	execSQL(t, db, `DROP TRIGGER reject_stats`)
	require.NoError(t, repo.FinalizeReply(ctx, reply))
	require.Equal(t, 1, rowCount(t, db, "message_stats"))
	stored = readAllHistory(t, repo)[1].Message
	require.Equal(t, convdomain.MessageCompleted, stored.Status())
	require.Equal(t, "partial final", stored.Text())
	require.Equal(t, fixtureReplyStats(t), stored.Stats())
}

func TestDialogueRepositoryFinalizeRollsBackOnChildFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))
	reply := turn.Reply
	require.NoError(t, reply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, reply.AppendDelta("partial", base.Add(2*time.Second)))
	require.NoError(t, repo.CheckpointReply(ctx, reply))

	execSQL(t, db, fmt.Sprintf(
		`CREATE TRIGGER reject_entry_update BEFORE UPDATE ON message_activity_entries
		 WHEN OLD.message_id = '%s'
		 BEGIN SELECT RAISE(ABORT, 'injected finalize child failure'); END`,
		string(msgID(2)),
	))
	require.NoError(t, reply.AppendDelta(" more", base.Add(3*time.Second)))
	require.NoError(t, reply.Complete(base.Add(4*time.Second), fixtureReplyStats(t)))
	err := repo.FinalizeReply(ctx, reply)
	require.ErrorContains(t, err, "injected finalize child failure")
	require.Equal(t, 0, rowCount(t, db, "message_stats"))
	stored := readAllHistory(t, repo)[1].Message
	require.Equal(t, convdomain.MessageStreaming, stored.Status())
	require.Equal(t, "partial", stored.Text())
}

func TestDialogueRepositoryRecoverInterruptedClosesActivityAndTools(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime

	// Completed turn with stats must remain untouched.
	completedTurn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"done"}, base)
	require.NoError(t, repo.BeginTurn(ctx, completedTurn))
	completedReply := completedTurn.Reply
	require.NoError(t, completedReply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, completedReply.StartRound(base.Add(2*time.Second)))
	require.NoError(t, completedReply.AppendDelta("complete", base.Add(3*time.Second)))
	stats := fixtureReplyStats(t)
	require.NoError(t, completedReply.Complete(base.Add(4*time.Second), stats))
	require.NoError(t, repo.FinalizeReply(ctx, completedReply))

	// Active streaming reply with an open round and a running tool call.
	activeTurn := mustTurn(t, []convdomain.MessageID{msgID(3)}, msgID(4), []string{"work"}, base.Add(10*time.Second))
	require.NoError(t, repo.BeginTurn(ctx, activeTurn))
	activeReply := activeTurn.Reply
	t0 := base.Add(11 * time.Second)
	require.NoError(t, activeReply.StartStreaming(t0))
	require.NoError(t, activeReply.StartRound(t0.Add(10*time.Millisecond)))
	_, err := activeReply.AppendReasoning("thinking", t0.Add(20*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, activeReply.AppendDelta("partial", t0.Add(30*time.Millisecond)))
	_, err = activeReply.StartToolCallWithMetadata(convdomain.ToolCallRecord{
		ID:        "call_running",
		Name:      "slow",
		Arguments: `{}`,
	}, &convdomain.ActivityMetadata{Kind: "slow", Label: "Slow", Icon: "clock", Group: "tools"}, t0.Add(40*time.Millisecond))
	require.NoError(t, err)
	require.NoError(t, repo.CheckpointReply(ctx, activeReply))

	recoveredAt := t0.Add(55 * time.Millisecond)
	require.NoError(t, repo.RecoverInterrupted(ctx, recoveredAt))

	history := readAllHistory(t, repo)
	require.Len(t, history, 4)
	require.Equal(t, convdomain.MessageCompleted, history[1].Message.Status())
	require.Equal(t, stats, history[1].Message.Stats())

	got := history[3].Message
	require.Equal(t, convdomain.MessageFailed, got.Status())
	require.Equal(t, "partial", got.Text())
	require.Equal(t, "thinking", got.Reasoning())
	require.Nil(t, got.Stats())
	assertTimeMillis(t, recoveredAt, got.UpdatedAt())
	require.Len(t, got.ToolCalls(), 1)
	require.Equal(t, convdomain.ToolCallFailed, got.ToolCalls()[0].Status)
	require.True(t, got.ToolCalls()[0].IsError)
	activity := got.Activity()
	require.NotNil(t, activity)
	require.Len(t, activity.Rounds, 1)
	require.Equal(t, convdomain.ActivityBoundaryFailed, activity.Rounds[0].Boundary)
	require.NotNil(t, activity.Rounds[0].Timing.End)
	require.NotNil(t, activity.Rounds[0].Timing.Duration)
	require.False(t, activity.Rounds[0].Timing.End.Before(*activity.Rounds[0].Timing.Start))
	// The recovered activity index and tool-call rows restore as valid data.
	require.Equal(t, 1, rowCount(t, db, "message_stats"))
	require.Equal(t, string(convdomain.ActivityBoundaryFailed),
		queryString(t, db, `SELECT boundary FROM message_activity_rounds WHERE message_id = ?`, string(msgID(4))))

	// Recovery is a no-op once no active reply remains.
	require.NoError(t, repo.RecoverInterrupted(ctx, recoveredAt.Add(time.Second)))
	stored := readAllHistory(t, repo)[3].Message
	assertTimeMillis(t, recoveredAt, stored.UpdatedAt())

	// A new turn is accepted after recovery; a pending placeholder is recovered too.
	pendingTurn := mustTurn(t, []convdomain.MessageID{msgID(5)}, msgID(6), []string{"next"}, base.Add(20*time.Second))
	require.NoError(t, repo.BeginTurn(ctx, pendingTurn))
	require.NoError(t, repo.RecoverInterrupted(ctx, base.Add(21*time.Second)))
	history = readAllHistory(t, repo)
	require.Len(t, history, 6)
	require.Equal(t, convdomain.MessageFailed, history[5].Message.Status())
	require.Equal(t, convdomain.RoleAssistant, history[5].Message.Role())
	require.Empty(t, history[5].Message.Text())
	require.Equal(t, 1, rowCount(t, db, "message_stats"))
}

func TestDialogueRepositoryRecoverInterruptedRollsBackAndHonorsContext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))
	reply := turn.Reply
	require.NoError(t, reply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, reply.StartRound(base.Add(2*time.Second)))
	require.NoError(t, reply.AppendDelta("partial", base.Add(3*time.Second)))
	_, err := reply.StartToolCall(convdomain.ToolCallRecord{ID: "call_1", Name: "slow", Arguments: "{}"}, base.Add(4*time.Second))
	require.NoError(t, err)
	require.NoError(t, repo.CheckpointReply(ctx, reply))

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, repo.RecoverInterrupted(canceled, base.Add(5*time.Second)), context.Canceled)
	require.Equal(t, string(convdomain.MessageStreaming),
		queryString(t, db, `SELECT status FROM messages WHERE id = ?`, string(msgID(2))))

	execSQL(t, db, fmt.Sprintf(
		`CREATE TRIGGER reject_tool_update BEFORE UPDATE ON message_tool_calls
		 WHEN OLD.message_id = '%s'
		 BEGIN SELECT RAISE(ABORT, 'injected recovery failure'); END`,
		string(msgID(2)),
	))
	// Entries/rounds update before the tool-call failure; the transaction rolls all back.
	err = repo.RecoverInterrupted(ctx, base.Add(6*time.Second))
	require.ErrorContains(t, err, "injected recovery failure")
	require.Equal(t, string(convdomain.MessageStreaming),
		queryString(t, db, `SELECT status FROM messages WHERE id = ?`, string(msgID(2))))
	require.Equal(t, string(convdomain.ActivityBoundaryOpen),
		queryString(t, db, `SELECT boundary FROM message_activity_rounds WHERE message_id = ?`, string(msgID(2))))
	require.Equal(t, string(convdomain.ToolCallRunning),
		queryString(t, db, `SELECT status FROM message_tool_calls WHERE message_id = ?`, string(msgID(2))))

	execSQL(t, db, `DROP TRIGGER reject_tool_update`)
	require.NoError(t, repo.RecoverInterrupted(ctx, base.Add(7*time.Second)))
	require.Equal(t, string(convdomain.MessageFailed),
		queryString(t, db, `SELECT status FROM messages WHERE id = ?`, string(msgID(2))))
}

func TestDialogueRepositoryReadTail(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)

	empty, err := repo.ReadTail(ctx, 5)
	require.NoError(t, err)
	require.NotNil(t, empty)
	require.Empty(t, empty)
	empty, err = repo.ReadTail(ctx, 0)
	require.NoError(t, err)
	require.Empty(t, empty)

	base := testBaseTime.UnixMilli()
	stmts := []struct {
		id, role, content, status string
	}{
		{"msg_1", "system", "rules", "completed"},
		{"msg_2", "user", "one", "completed"},
		{"msg_3", "assistant", "two", "completed"},
		{"msg_4", "user", "three", "failed"},
		{"msg_5", "assistant", "four", "streaming"},
	}
	for _, s := range stmts {
		execSQL(t, db,
			`INSERT INTO messages (id, role, content, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			s.id, s.role, s.content, s.status, base, base)
	}

	tail, err := repo.ReadTail(ctx, 3)
	require.NoError(t, err)
	require.Equal(t, []convports.RecentMessage{
		{Role: convdomain.RoleAssistant, Text: "two"},
		{Role: convdomain.RoleUser, Text: "three"},
		{Role: convdomain.RoleAssistant, Text: "four"},
	}, tail)

	all, err := repo.ReadTail(ctx, 10)
	require.NoError(t, err)
	require.Len(t, all, 5)
	require.Equal(t, "rules", all[0].Text)
	require.Equal(t, "four", all[4].Text)
}

func TestDialogueRepositoryLatestAssistantStats(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime

	stats, err := repo.LatestAssistantStats(ctx)
	require.NoError(t, err)
	require.Nil(t, stats)

	first := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"one"}, base)
	require.NoError(t, repo.BeginTurn(ctx, first))
	reply := first.Reply
	require.NoError(t, reply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, reply.StartRound(base.Add(2*time.Second)))
	require.NoError(t, reply.AppendDelta("answer", base.Add(3*time.Second)))
	firstStats := fixtureReplyStats(t)
	require.NoError(t, reply.Complete(base.Add(4*time.Second), firstStats))
	require.NoError(t, repo.FinalizeReply(ctx, reply))
	got, err := repo.LatestAssistantStats(ctx)
	require.NoError(t, err)
	require.Equal(t, firstStats, got)

	// A newer assistant without stats does not hide the newest stats snapshot.
	second := mustTurn(t, []convdomain.MessageID{msgID(3)}, msgID(4), []string{"two"}, base.Add(10*time.Second))
	require.NoError(t, repo.BeginTurn(ctx, second))
	secondReply := second.Reply
	require.NoError(t, secondReply.StartStreaming(base.Add(11*time.Second)))
	require.NoError(t, secondReply.AppendDelta("no stats", base.Add(12*time.Second)))
	require.NoError(t, secondReply.Complete(base.Add(13*time.Second), nil))
	require.NoError(t, repo.FinalizeReply(ctx, secondReply))
	got, err = repo.LatestAssistantStats(ctx)
	require.NoError(t, err)
	require.Equal(t, firstStats, got)

	// A newer assistant with its own stats snapshot wins.
	execSQL(t, db, `INSERT INTO message_stats (message_id, model, profile_id, context_window, usage_known, prompt_tokens, completion_tokens, total_tokens, cached_prompt_tokens, cache_write_tokens, reasoning_tokens, model_ms, tool_ms, decode_ms, steps_json)
	                SELECT ?, model, profile_id, context_window, usage_known, prompt_tokens, completion_tokens, total_tokens, cached_prompt_tokens, cache_write_tokens, reasoning_tokens, model_ms, tool_ms, decode_ms, steps_json
	                  FROM message_stats WHERE message_id = ?`, string(msgID(4)), string(msgID(2)))
	execSQL(t, db, `UPDATE message_stats SET model = 'newest' WHERE message_id = ?`, string(msgID(4)))
	expectedNewest := *firstStats
	expectedNewest.Model = "newest"
	got, err = repo.LatestAssistantStats(ctx)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, &expectedNewest, got)

	// Corrupt stats are reported as ErrCorruptData.
	execSQL(t, db, `UPDATE message_stats SET steps_json = '{' WHERE message_id = ?`, string(msgID(4)))
	got, err = repo.LatestAssistantStats(ctx)
	require.ErrorIs(t, err, ErrCorruptData)
	require.Nil(t, got)
}

func TestDialogueRepositoryConcurrentBeginTurnAndFinalize(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime

	const workers = 8
	turns := make([]convdomain.Turn, workers)
	for i := 0; i < workers; i++ {
		turns[i] = mustTurn(t,
			[]convdomain.MessageID{msgID(100 + i)},
			msgID(200+i),
			[]string{fmt.Sprintf("text %d", i)},
			base.Add(time.Duration(i)*time.Millisecond),
		)
	}
	type result struct {
		idx  int
		turn convdomain.Turn
		err  error
	}
	results := make(chan result, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			err := repo.BeginTurn(ctx, turns[i])
			results <- result{idx: i, turn: turns[i], err: err}
		}(i)
	}
	wg.Wait()
	close(results)

	var winner *convdomain.Turn
	for r := range results {
		if r.err == nil {
			require.Nil(t, winner, "only one BeginTurn may win")
			turn := r.turn
			winner = &turn
			continue
		}
		require.ErrorIs(t, r.err, convdomain.ErrGenerationInProgress)
	}
	require.NotNil(t, winner)
	require.Equal(t, 2, rowCount(t, db, "messages"))
	require.Equal(t, 1, queryCount(t, db,
		`SELECT COUNT(*) FROM messages WHERE role = 'assistant' AND status IN ('pending','streaming')`))

	reply := winner.Reply
	require.NoError(t, reply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, reply.AppendDelta("answer", base.Add(2*time.Second)))
	stats := fixtureReplyStats(t)
	require.NoError(t, reply.Complete(base.Add(3*time.Second), stats))

	var fw sync.WaitGroup
	finalErrs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		fw.Add(1)
		go func() {
			defer fw.Done()
			finalErrs <- repo.FinalizeReply(ctx, reply)
		}()
	}
	fw.Wait()
	close(finalErrs)
	successes := 0
	for err := range finalErrs {
		if err == nil {
			successes++
			continue
		}
		require.ErrorIs(t, err, convports.ErrStaleReply)
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 1, rowCount(t, db, "message_stats"))
	stored := readAllHistory(t, repo)[1].Message
	require.Equal(t, convdomain.MessageCompleted, stored.Status())
	require.Equal(t, stats, stored.Stats())
}

func queryString(t *testing.T, db *DB, query string, args ...any) string {
	t.Helper()
	var out string
	require.NoError(t, db.sql.QueryRowContext(context.Background(), query, args...).Scan(&out))
	return out
}
