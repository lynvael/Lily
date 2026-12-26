package sqlite

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

func fixtureReplyStats(t *testing.T) *convdomain.ReplyStats {
	t.Helper()
	steps := []convdomain.ReplyStep{
		{
			Kind:         convdomain.StepModel,
			Duration:     1500 * time.Millisecond,
			FirstOutput:  350 * time.Millisecond,
			Usage:        convdomain.Usage{PromptTokens: 1200, CompletionTokens: 120, TotalTokens: 1320, CachedPromptTokens: 400, CacheWriteTokens: 50, ReasoningTokens: 30},
			UsageKnown:   true,
			FinishReason: "tool_calls",
		},
		{
			Kind:     convdomain.StepTool,
			Tool:     "create_conversation",
			Failed:   false,
			Duration: 25 * time.Millisecond,
		},
		{
			Kind:         convdomain.StepModel,
			Duration:     800 * time.Millisecond,
			FirstOutput:  120 * time.Millisecond,
			Usage:        convdomain.Usage{PromptTokens: 1400, CompletionTokens: 60, TotalTokens: 1460},
			UsageKnown:   true,
			FinishReason: "stop",
		},
	}
	stats, err := convdomain.NewReplyStats("gpt-4o-mini", "openai-main", 128000, steps)
	require.NoError(t, err)
	return stats
}

func conversationWithStats(t *testing.T, id convdomain.ConversationID, stats *convdomain.ReplyStats, status convdomain.MessageStatus) *convdomain.Conversation {
	t.Helper()
	base := testBaseTime
	user, err := convdomain.RestoreMessage(
		msgID(1), convdomain.RoleUser, "hi", convdomain.MessageCompleted,
		base, base,
		convdomain.RestoredArtifacts{},
		nil,
	)
	require.NoError(t, err)
	assistant, err := convdomain.RestoreMessage(
		msgID(2), convdomain.RoleAssistant, "hello", status,
		base.Add(time.Second), base.Add(3*time.Second),
		convdomain.RestoredArtifacts{},
		stats,
	)
	require.NoError(t, err)
	conv, err := convdomain.RestoreConversation(id, "Chat", base, base.Add(3*time.Second), []convdomain.Message{user, assistant})
	require.NoError(t, err)
	return conv
}

func TestConversationRepositoryMessageStatsRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	stats := fixtureReplyStats(t)

	for _, status := range []convdomain.MessageStatus{
		convdomain.MessageCompleted,
		convdomain.MessageFailed,
		convdomain.MessageCancelled,
	} {
		t.Run(string(status), func(t *testing.T) {
			id := convID(1)
			conv := conversationWithStats(t, id, stats, status)
			require.NoError(t, repo.Save(ctx, conv))
			got, err := repo.Get(ctx, id)
			require.NoError(t, err)
			require.Len(t, got.Messages(), 2)
			require.Nil(t, got.Messages()[0].Stats())
			gotStats := got.Messages()[1].Stats()
			require.NotNil(t, gotStats)
			require.Equal(t, stats, gotStats)

			// Saving unchanged does not fail and keeps a single row.
			require.NoError(t, repo.Save(ctx, conv))
			require.Equal(t, 1, rowCount(t, db, "message_stats"))
		})
	}
}

func TestConversationRepositoryMessageStatsScalars(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	stats := fixtureReplyStats(t)
	require.NoError(t, repo.Save(ctx, conversationWithStats(t, convID(1), stats, convdomain.MessageCompleted)))

	var row struct {
		Model            string `db:"model"`
		ProfileID        string `db:"profile_id"`
		ContextWindow    int64  `db:"context_window"`
		UsageKnown       int64  `db:"usage_known"`
		PromptTokens     int64  `db:"prompt_tokens"`
		CompletionTokens int64  `db:"completion_tokens"`
		TotalTokens      int64  `db:"total_tokens"`
		CachedPrompt     int64  `db:"cached_prompt_tokens"`
		CacheWrite       int64  `db:"cache_write_tokens"`
		Reasoning        int64  `db:"reasoning_tokens"`
		ModelMs          int64  `db:"model_ms"`
		ToolMs           int64  `db:"tool_ms"`
		DecodeMs         int64  `db:"decode_ms"`
	}
	require.NoError(t, db.sql.GetContext(ctx, &row,
		`SELECT model, profile_id, context_window, usage_known, prompt_tokens, completion_tokens,
		        total_tokens, cached_prompt_tokens, cache_write_tokens, reasoning_tokens,
		        model_ms, tool_ms, decode_ms
		   FROM message_stats WHERE message_id = ?`,
		string(msgID(2)),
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
}

func TestConversationRepositoryMessageStatsAddedAtTerminalAndOrphanDeleted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	user, err := convdomain.RestoreMessage(msgID(1), convdomain.RoleUser, "hi", convdomain.MessageCompleted, base, base, convdomain.RestoredArtifacts{}, nil)
	require.NoError(t, err)
	streaming, err := convdomain.RestoreMessage(msgID(2), convdomain.RoleAssistant, "hel", convdomain.MessageStreaming, base.Add(time.Second), base.Add(time.Second), convdomain.RestoredArtifacts{}, nil)
	require.NoError(t, err)
	conv, err := convdomain.RestoreConversation(convID(1), "Chat", base, base.Add(time.Second), []convdomain.Message{user, streaming})
	require.NoError(t, err)
	require.NoError(t, repo.Save(ctx, conv))
	require.Equal(t, 0, rowCount(t, db, "message_stats"))

	stats := fixtureReplyStats(t)
	require.NoError(t, conv.CompleteAssistantReply(msgID(2), base.Add(3*time.Second), stats))
	require.NoError(t, repo.Save(ctx, conv))
	require.Equal(t, 1, rowCount(t, db, "message_stats"))

	got, err := repo.Get(ctx, convID(1))
	require.NoError(t, err)
	require.Equal(t, stats, got.Messages()[1].Stats())

	// Replacing the message with a stats-less aggregate removes the orphan row.
	withoutStats, err := convdomain.RestoreConversation(convID(1), "Chat", base, base.Add(3*time.Second), []convdomain.Message{user, streaming})
	require.NoError(t, err)
	require.NoError(t, repo.Save(ctx, withoutStats))
	require.Equal(t, 0, rowCount(t, db, "message_stats"))
	got, err = repo.Get(ctx, convID(1))
	require.NoError(t, err)
	require.Nil(t, got.Messages()[1].Stats())
}

func TestConversationRepositoryMessageStatsCorruptData(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		corrupt func(t *testing.T, db *DB)
	}{
		{
			name: "malformed steps json",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE message_stats SET steps_json = '{' WHERE message_id = ?`, string(msgID(2)))
			},
		},
		{
			name: "unknown step kind",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE message_stats SET steps_json = '[{"kind":"bogus","durationMs":5}]' WHERE message_id = ?`, string(msgID(2)))
			},
		},
		{
			name: "zero steps",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE message_stats SET steps_json = '[]' WHERE message_id = ?`, string(msgID(2)))
			},
		},
		{
			name: "scalar totals mismatch",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE message_stats SET prompt_tokens = 999 WHERE message_id = ?`, string(msgID(2)))
			},
		},
		{
			name: "invalid usage known flag",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `PRAGMA ignore_check_constraints = ON`)
				execSQL(t, db, `UPDATE message_stats SET usage_known = 2 WHERE message_id = ?`, string(msgID(2)))
			},
		},
		{
			name: "negative context window",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `PRAGMA ignore_check_constraints = ON`)
				execSQL(t, db, `UPDATE message_stats SET context_window = -1 WHERE message_id = ?`, string(msgID(2)))
			},
		},
		{
			name: "stats on user message",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db,
					`INSERT INTO message_stats (
					     message_id, model, profile_id, context_window, usage_known,
					     prompt_tokens, completion_tokens, total_tokens, cached_prompt_tokens,
					     cache_write_tokens, reasoning_tokens, model_ms, tool_ms, decode_ms, steps_json
					 ) VALUES (?, 'm', 'p', 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
					           '[{"kind":"model","durationMs":5,"usageKnown":false}]')`,
					string(msgID(1)),
				)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			repo := NewConversationRepository(db)
			require.NoError(t, repo.Save(ctx, conversationWithStats(t, convID(1), fixtureReplyStats(t), convdomain.MessageCompleted)))
			tc.corrupt(t, db)
			got, err := repo.Get(ctx, convID(1))
			require.ErrorIs(t, err, ErrCorruptData)
			require.Nil(t, got)
		})
	}
}

func TestConversationRepositoryMessageStatsIgnoresUnknownJSONFields(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	stats := fixtureReplyStats(t)
	require.NoError(t, repo.Save(ctx, conversationWithStats(t, convID(1), stats, convdomain.MessageCompleted)))

	steps := make([]map[string]any, 0)
	for _, step := range stats.Steps {
		steps = append(steps, map[string]any{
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
	raw, err := json.Marshal(steps)
	require.NoError(t, err)
	execSQL(t, db, `UPDATE message_stats SET steps_json = ? WHERE message_id = ?`, string(raw), string(msgID(2)))

	got, err := repo.Get(ctx, convID(1))
	require.NoError(t, err)
	require.Equal(t, stats, got.Messages()[1].Stats())
}

func TestConversationRepositoryDeleteCascadesMessageStatsAndUsage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	id := convID(1)
	require.NoError(t, repo.Save(ctx, conversationWithStats(t, id, fixtureReplyStats(t), convdomain.MessageCompleted)))

	usageRepo := NewUsageRepository(db)
	rec := mustUsageRecord(t, usagedomain.Record{
		ID:             "use_cascade",
		ConversationID: string(id),
		Kind:           usagedomain.KindTTS,
		ProfileID:      "tts-1",
		Model:          "voice",
		Outcome:        usagedomain.OutcomeOK,
		OccurredAt:     testBaseTime,
		CharsIn:        1,
	})
	require.NoError(t, usageRepo.Append(ctx, []usagedomain.Record{rec}))

	require.NoError(t, repo.Delete(ctx, id))
	require.Equal(t, 0, rowCount(t, db, "message_stats"))
	require.Equal(t, 0, rowCount(t, db, "usage_records"))
}

func TestConversationRepositoryMessageStatsPreservesSubMillisecondPrecision(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)

	stats, err := convdomain.NewReplyStats("gpt-model", "openai-main", 128000, []convdomain.ReplyStep{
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
			Tool:     "create_conversation",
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

	id := convID(1)
	require.NoError(t, repo.Save(ctx, conversationWithStats(t, id, stats, convdomain.MessageCompleted)))
	got, err := repo.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, stats, got.Messages()[1].Stats())
	require.Equal(t, 1500*time.Millisecond+500*time.Microsecond, got.Messages()[1].Stats().Steps[0].Duration)
	require.Equal(t, 300*time.Millisecond+700*time.Microsecond, got.Messages()[1].Stats().Steps[0].FirstOutput)
	require.Equal(t, 500*time.Microsecond, got.Messages()[1].Stats().Steps[2].Duration)

	var row struct {
		ModelMs  int64  `db:"model_ms"`
		ToolMs   int64  `db:"tool_ms"`
		DecodeMs int64  `db:"decode_ms"`
		Steps    string `db:"steps_json"`
	}
	require.NoError(t, db.sql.GetContext(ctx, &row,
		`SELECT model_ms, tool_ms, decode_ms, steps_json FROM message_stats WHERE message_id = ?`,
		string(msgID(2)),
	))
	require.Equal(t, int64(1501), row.ModelMs)
	require.Equal(t, int64(0), row.ToolMs)
	require.Equal(t, int64(1200), row.DecodeMs)
	require.Contains(t, row.Steps, `"durationNs":1500500000`)
	require.Contains(t, row.Steps, `"durationMs":1500`)

	// A single sub-millisecond model step persists with a zero millisecond
	// scalar but still validates and round-trips.
	subMs, err := convdomain.NewReplyStats("gpt-model", "openai-main", 0, []convdomain.ReplyStep{{
		Kind:        convdomain.StepModel,
		Duration:    500 * time.Microsecond,
		FirstOutput: 200 * time.Microsecond,
	}})
	require.NoError(t, err)
	subID := convID(2)
	require.NoError(t, repo.Save(ctx, conversationWithStats(t, subID, subMs, convdomain.MessageCompleted)))
	gotSub, err := repo.Get(ctx, subID)
	require.NoError(t, err)
	require.Equal(t, subMs, gotSub.Messages()[1].Stats())
	require.Equal(t, 500*time.Microsecond, gotSub.Messages()[1].Stats().Steps[0].Duration)
}

func TestConversationRepositoryMessageStatsLegacyMillisecondsOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	stats := fixtureReplyStats(t)
	id := convID(1)
	require.NoError(t, repo.Save(ctx, conversationWithStats(t, id, stats, convdomain.MessageCompleted)))

	var rawSteps string
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT steps_json FROM message_stats WHERE message_id = ?`, string(msgID(2)),
	).Scan(&rawSteps))
	var steps []map[string]any
	require.NoError(t, json.Unmarshal([]byte(rawSteps), &steps))
	for _, step := range steps {
		delete(step, "durationNs")
		delete(step, "firstOutputNs")
	}
	legacy, err := json.Marshal(steps)
	require.NoError(t, err)
	execSQL(t, db, `UPDATE message_stats SET steps_json = ? WHERE message_id = ?`, string(legacy), string(msgID(2)))

	got, err := repo.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, stats, got.Messages()[1].Stats())
	require.NotContains(t, string(legacy), "durationNs")
}

func TestConversationRepositoryMessageStatsCorruptNanoseconds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	require.NoError(t, repo.Save(ctx, conversationWithStats(t, convID(1), fixtureReplyStats(t), convdomain.MessageCompleted)))
	execSQL(t, db,
		`UPDATE message_stats SET steps_json = '[{"kind":"model","durationMs":5,"durationNs":-1,"firstOutputNs":0}]' WHERE message_id = ?`,
		string(msgID(2)),
	)
	got, err := repo.Get(ctx, convID(1))
	require.ErrorIs(t, err, ErrCorruptData)
	require.Nil(t, got)
}
