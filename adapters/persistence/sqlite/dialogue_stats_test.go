package sqlite

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
)

func seedReplyWithStats(
	t *testing.T,
	db *DB,
	repo *DialogueRepository,
	n int,
	status convdomain.MessageStatus,
	stats *convdomain.ReplyStats,
) (convdomain.MessageID, convdomain.MessageID) {
	t.Helper()
	ctx := context.Background()
	base := testBaseTime
	userID := msgID(n*2 - 1)
	replyID := msgID(n * 2)
	turn := mustTurn(t, []convdomain.MessageID{userID}, replyID, []string{"hi"}, base)
	require.NoError(t, repo.BeginTurn(ctx, turn))
	reply := turn.Reply
	require.NoError(t, reply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, reply.StartRound(base.Add(2*time.Second)))
	require.NoError(t, reply.AppendDelta("hello", base.Add(3*time.Second)))
	switch status {
	case convdomain.MessageCompleted:
		require.NoError(t, reply.Complete(base.Add(4*time.Second), stats))
	case convdomain.MessageFailed:
		require.NoError(t, reply.Fail("failed", base.Add(4*time.Second), stats))
	case convdomain.MessageCancelled:
		require.NoError(t, reply.Cancel(base.Add(4*time.Second), stats))
	default:
		t.Fatalf("unsupported status %q", status)
	}
	require.NoError(t, repo.FinalizeReply(ctx, reply))
	return userID, replyID
}

func TestDialogueRepositoryMessageStatsRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	stats := fixtureReplyStats(t)

	for i, status := range []convdomain.MessageStatus{
		convdomain.MessageCompleted,
		convdomain.MessageFailed,
		convdomain.MessageCancelled,
	} {
		_, replyID := seedReplyWithStats(t, db, repo, i+1, status, stats)
		history := readAllHistory(t, repo)
		var found bool
		for _, item := range history {
			if item.Message.ID() == replyID {
				found = true
				require.Equal(t, status, item.Message.Status())
				require.Equal(t, stats, item.Message.Stats())
			}
		}
		require.True(t, found)
	}
	require.Equal(t, 3, rowCount(t, db, "message_stats"))

	// LatestAssistantStats returns the newest assistant stats snapshot.
	latest, err := repo.LatestAssistantStats(ctx)
	require.NoError(t, err)
	require.Equal(t, stats, latest)
}

func TestDialogueRepositoryMessageStatsScalarsAndPrecision(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	stats := fixtureReplyStats(t)
	_, replyID := seedReplyWithStats(t, db, repo, 1, convdomain.MessageCompleted, stats)

	var row messageStatsRow
	require.NoError(t, db.sql.GetContext(ctx, &row,
		`SELECT message_id, model, profile_id, context_window, usage_known, prompt_tokens, completion_tokens,
		        total_tokens, cached_prompt_tokens, cache_write_tokens, reasoning_tokens,
		        model_ms, tool_ms, decode_ms, steps_json
		   FROM message_stats WHERE message_id = ?`,
		string(replyID),
	))
	require.Equal(t, "gpt-4o-mini", row.Model)
	require.Equal(t, "openai-main", row.ProfileID)
	require.Equal(t, int64(128000), row.ContextWindow)
	require.Equal(t, int64(1), row.UsageKnown)
	require.Equal(t, int64(2600), row.PromptTokens)
	require.Equal(t, int64(180), row.CompletionTokens)
	require.Equal(t, int64(2780), row.TotalTokens)
	require.Equal(t, int64(400), row.CachedPrompt)
	require.Equal(t, int64(50), row.CacheWrite)
	require.Equal(t, int64(30), row.Reasoning)
	require.Equal(t, int64(2300), row.ModelMs)
	require.Equal(t, int64(25), row.ToolMs)
	require.Equal(t, int64(1830), row.DecodeMs)

	// Sub-millisecond precision preserves nanoseconds in steps_json.
	db2 := newTestDB(t)
	repo2 := NewDialogueRepository(db2)
	precise, err := convdomain.NewReplyStats("gpt-model", "openai-main", 128000, []convdomain.ReplyStep{
		{
			Kind:         convdomain.StepModel,
			Duration:     1500*time.Millisecond + 500*time.Microsecond,
			FirstOutput:  300*time.Millisecond + 700*time.Microsecond,
			Usage:        convdomain.Usage{PromptTokens: 100, CompletionTokens: 40, TotalTokens: 140},
			UsageKnown:   true,
			FinishReason: "tool_calls",
		},
		{
			Kind:     convdomain.StepTool,
			Tool:     "lookup",
			Duration: 500 * time.Microsecond,
		},
		{
			Kind:         convdomain.StepModel,
			Duration:     500 * time.Microsecond,
			FirstOutput:  100 * time.Microsecond,
			Usage:        convdomain.Usage{PromptTokens: 50, CompletionTokens: 10, TotalTokens: 60},
			UsageKnown:   true,
			FinishReason: "stop",
		},
	})
	require.NoError(t, err)
	_, preciseID := seedReplyWithStats(t, db2, repo2, 1, convdomain.MessageCompleted, precise)
	got := readAllHistory(t, repo2)[1].Message.Stats()
	require.Equal(t, precise, got)
	require.Equal(t, 1500*time.Millisecond+500*time.Microsecond, got.Steps[0].Duration)
	require.Equal(t, 300*time.Millisecond+700*time.Microsecond, got.Steps[0].FirstOutput)
	var raw messageStatsRow
	require.NoError(t, db2.sql.GetContext(ctx, &raw,
		`SELECT message_id, model, profile_id, context_window, usage_known, prompt_tokens, completion_tokens,
		        total_tokens, cached_prompt_tokens, cache_write_tokens, reasoning_tokens,
		        model_ms, tool_ms, decode_ms, steps_json
		   FROM message_stats WHERE message_id = ?`, string(preciseID)))
	require.Equal(t, int64(1501), raw.ModelMs)
	require.Equal(t, int64(0), raw.ToolMs)
	require.Contains(t, raw.StepsJSON, `"durationNs":1500500000`)
	require.Contains(t, raw.StepsJSON, `"durationMs":1500`)

	subMs, err := convdomain.NewReplyStats("gpt-model", "openai-main", 0, []convdomain.ReplyStep{{
		Kind:        convdomain.StepModel,
		Duration:    500 * time.Microsecond,
		FirstOutput: 200 * time.Microsecond,
	}})
	require.NoError(t, err)
	_, subID := seedReplyWithStats(t, db2, repo2, 2, convdomain.MessageCompleted, subMs)
	var subGot *convdomain.ReplyStats
	for _, item := range readAllHistory(t, repo2) {
		if item.Message.ID() == subID {
			subGot = item.Message.Stats()
		}
	}
	require.Equal(t, subMs, subGot)
	require.Equal(t, 500*time.Microsecond, subGot.Steps[0].Duration)
}

func TestDialogueRepositoryMessageStatsLegacyJSON(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	stats := fixtureReplyStats(t)
	_, replyID := seedReplyWithStats(t, db, repo, 1, convdomain.MessageCompleted, stats)

	var rawSteps string
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT steps_json FROM message_stats WHERE message_id = ?`, string(replyID),
	).Scan(&rawSteps))
	var steps []map[string]any
	require.NoError(t, json.Unmarshal([]byte(rawSteps), &steps))
	for _, step := range steps {
		delete(step, "durationNs")
		delete(step, "firstOutputNs")
	}
	legacy, err := json.Marshal(steps)
	require.NoError(t, err)
	execSQL(t, db, `UPDATE message_stats SET steps_json = ? WHERE message_id = ?`, string(legacy), string(replyID))
	got := readAllHistory(t, repo)[1].Message.Stats()
	require.Equal(t, stats, got)

	// Unknown future JSON fields are ignored.
	stepsWithFuture := make([]map[string]any, 0)
	for _, step := range stats.Steps {
		stepsWithFuture = append(stepsWithFuture, map[string]any{
			"kind":          string(step.Kind),
			"tool":          step.Tool,
			"failed":        step.Failed,
			"durationMs":    step.Duration.Milliseconds(),
			"firstOutputMs": step.FirstOutput.Milliseconds(),
			"usageKnown":    step.UsageKnown,
			"finishReason":  step.FinishReason,
			"futureField":   "ignored",
			"usage": map[string]any{
				"promptTokens":       step.Usage.PromptTokens,
				"completionTokens":   step.Usage.CompletionTokens,
				"totalTokens":        step.Usage.TotalTokens,
				"cachedPromptTokens": step.Usage.CachedPromptTokens,
				"cacheWriteTokens":   step.Usage.CacheWriteTokens,
				"reasoningTokens":    step.Usage.ReasoningTokens,
			},
		})
	}
	future, err := json.Marshal(stepsWithFuture)
	require.NoError(t, err)
	execSQL(t, db, `UPDATE message_stats SET steps_json = ? WHERE message_id = ?`, string(future), string(replyID))
	require.Equal(t, stats, readAllHistory(t, repo)[1].Message.Stats())
}

func TestDialogueRepositoryMessageStatsCorruptData(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		corrupt func(t *testing.T, db *DB, userID, replyID convdomain.MessageID)
	}{
		{
			name: "malformed steps json",
			corrupt: func(t *testing.T, db *DB, _, replyID convdomain.MessageID) {
				execSQL(t, db, `UPDATE message_stats SET steps_json = '{' WHERE message_id = ?`, string(replyID))
			},
		},
		{
			name: "unknown step kind",
			corrupt: func(t *testing.T, db *DB, _, replyID convdomain.MessageID) {
				execSQL(t, db, `UPDATE message_stats SET steps_json = '[{"kind":"bogus","durationMs":5}]' WHERE message_id = ?`, string(replyID))
			},
		},
		{
			name: "zero steps",
			corrupt: func(t *testing.T, db *DB, _, replyID convdomain.MessageID) {
				execSQL(t, db, `UPDATE message_stats SET steps_json = '[]' WHERE message_id = ?`, string(replyID))
			},
		},
		{
			name: "scalar totals mismatch",
			corrupt: func(t *testing.T, db *DB, _, replyID convdomain.MessageID) {
				execSQL(t, db, `UPDATE message_stats SET prompt_tokens = 999 WHERE message_id = ?`, string(replyID))
			},
		},
		{
			name: "invalid usage known flag",
			corrupt: func(t *testing.T, db *DB, _, replyID convdomain.MessageID) {
				execSQL(t, db, `PRAGMA ignore_check_constraints = ON`)
				execSQL(t, db, `UPDATE message_stats SET usage_known = 2 WHERE message_id = ?`, string(replyID))
			},
		},
		{
			name: "negative context window",
			corrupt: func(t *testing.T, db *DB, _, replyID convdomain.MessageID) {
				execSQL(t, db, `PRAGMA ignore_check_constraints = ON`)
				execSQL(t, db, `UPDATE message_stats SET context_window = -1 WHERE message_id = ?`, string(replyID))
			},
		},
		{
			name: "corrupt nanoseconds",
			corrupt: func(t *testing.T, db *DB, _, replyID convdomain.MessageID) {
				execSQL(t, db,
					`UPDATE message_stats SET steps_json = '[{"kind":"model","durationMs":5,"durationNs":-1,"firstOutputNs":0}]' WHERE message_id = ?`,
					string(replyID))
			},
		},
		{
			name: "stats on user message",
			corrupt: func(t *testing.T, db *DB, userID, _ convdomain.MessageID) {
				execSQL(t, db,
					`INSERT INTO message_stats (
					     message_id, model, profile_id, context_window, usage_known,
					     prompt_tokens, completion_tokens, total_tokens, cached_prompt_tokens,
					     cache_write_tokens, reasoning_tokens, model_ms, tool_ms, decode_ms, steps_json
					 ) VALUES (?, 'm', 'p', 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
					           '[{"kind":"model","durationMs":5,"usageKnown":false}]')`,
					string(userID))
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			repo := NewDialogueRepository(db)
			userID, replyID := seedReplyWithStats(t, db, repo, 1, convdomain.MessageCompleted, fixtureReplyStats(t))
			tc.corrupt(t, db, userID, replyID)
			got, err := repo.ReadHistory(ctx, convports.HistoryPageQuery{Limit: 10})
			require.ErrorIs(t, err, ErrCorruptData)
			require.Nil(t, got.Messages)
		})
	}
}
