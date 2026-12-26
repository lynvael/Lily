package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

type messageStatsRow struct {
	MessageID        string `db:"message_id"`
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
	StepsJSON        string `db:"steps_json"`
}

type statsStepJSON struct {
	Kind          string         `json:"kind"`
	Tool          string         `json:"tool"`
	Failed        bool           `json:"failed"`
	DurationMs    int64          `json:"durationMs"`
	FirstOutputMs int64          `json:"firstOutputMs"`
	DurationNs    *int64         `json:"durationNs,omitempty"`
	FirstOutputNs *int64         `json:"firstOutputNs,omitempty"`
	Usage         statsUsageJSON `json:"usage"`
	UsageKnown    bool           `json:"usageKnown"`
	FinishReason  string         `json:"finishReason"`
}

type statsUsageJSON struct {
	PromptTokens       int `json:"promptTokens"`
	CompletionTokens   int `json:"completionTokens"`
	TotalTokens        int `json:"totalTokens"`
	CachedPromptTokens int `json:"cachedPromptTokens"`
	CacheWriteTokens   int `json:"cacheWriteTokens"`
	ReasoningTokens    int `json:"reasoningTokens"`
}

func encodeStatsSteps(steps []convdomain.ReplyStep) (string, error) {
	rows := make([]statsStepJSON, 0, len(steps))
	for _, step := range steps {
		durationNs := step.Duration.Nanoseconds()
		firstOutputNs := step.FirstOutput.Nanoseconds()
		rows = append(rows, statsStepJSON{
			Kind:          string(step.Kind),
			Tool:          step.Tool,
			Failed:        step.Failed,
			DurationMs:    step.Duration.Milliseconds(),
			FirstOutputMs: step.FirstOutput.Milliseconds(),
			DurationNs:    &durationNs,
			FirstOutputNs: &firstOutputNs,
			Usage: statsUsageJSON{
				PromptTokens:       step.Usage.PromptTokens,
				CompletionTokens:   step.Usage.CompletionTokens,
				TotalTokens:        step.Usage.TotalTokens,
				CachedPromptTokens: step.Usage.CachedPromptTokens,
				CacheWriteTokens:   step.Usage.CacheWriteTokens,
				ReasoningTokens:    step.Usage.ReasoningTokens,
			},
			UsageKnown:   step.UsageKnown,
			FinishReason: step.FinishReason,
		})
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return "", fmt.Errorf("encode steps: %w", err)
	}
	return string(raw), nil
}

func decodeStatsSteps(raw string) ([]convdomain.ReplyStep, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil, fmt.Errorf("steps_json is empty")
	}
	var rows []statsStepJSON
	if err := json.Unmarshal([]byte(trimmed), &rows); err != nil {
		return nil, fmt.Errorf("decode steps: %w", err)
	}
	steps := make([]convdomain.ReplyStep, 0, len(rows))
	for _, row := range rows {
		steps = append(steps, convdomain.ReplyStep{
			Kind:        convdomain.ReplyStepKind(row.Kind),
			Tool:        row.Tool,
			Failed:      row.Failed,
			Duration:    statsStepDuration(row.DurationNs, row.DurationMs),
			FirstOutput: statsStepDuration(row.FirstOutputNs, row.FirstOutputMs),
			Usage: convdomain.Usage{
				PromptTokens:       row.Usage.PromptTokens,
				CompletionTokens:   row.Usage.CompletionTokens,
				TotalTokens:        row.Usage.TotalTokens,
				CachedPromptTokens: row.Usage.CachedPromptTokens,
				CacheWriteTokens:   row.Usage.CacheWriteTokens,
				ReasoningTokens:    row.Usage.ReasoningTokens,
			},
			UsageKnown:   row.UsageKnown,
			FinishReason: row.FinishReason,
		})
	}
	return steps, nil
}

// statsStepDuration prefers the precision-preserving nanosecond field and
// falls back to the legacy millisecond field for older rows.
func statsStepDuration(ns *int64, ms int64) time.Duration {
	if ns != nil {
		return time.Duration(*ns)
	}
	return time.Duration(ms) * time.Millisecond
}

func buildMessageStatsRow(messageID string, stats *convdomain.ReplyStats) (messageStatsRow, error) {
	stepsJSON, err := encodeStatsSteps(stats.Steps)
	if err != nil {
		return messageStatsRow{}, err
	}
	totals, usageKnown := stats.Totals()
	row := messageStatsRow{
		MessageID:        messageID,
		Model:            stats.Model,
		ProfileID:        stats.Profile,
		ContextWindow:    int64(stats.Window),
		UsageKnown:       boolToInt(usageKnown),
		PromptTokens:     int64(totals.PromptTokens),
		CompletionTokens: int64(totals.CompletionTokens),
		TotalTokens:      int64(totals.TotalTokens),
		CachedPrompt:     int64(totals.CachedPromptTokens),
		CacheWrite:       int64(totals.CacheWriteTokens),
		Reasoning:        int64(totals.ReasoningTokens),
		ModelMs:          stats.ModelTime().Milliseconds(),
		ToolMs:           stats.ToolTime().Milliseconds(),
		DecodeMs:         stats.DecodeTime().Milliseconds(),
		StepsJSON:        stepsJSON,
	}
	return row, nil
}

func restoreMessageStats(row messageStatsRow) (*convdomain.ReplyStats, error) {
	if row.ContextWindow < 0 {
		return nil, fmt.Errorf("context window %d is negative", row.ContextWindow)
	}
	if row.UsageKnown != 0 && row.UsageKnown != 1 {
		return nil, fmt.Errorf("usage_known %d is invalid", row.UsageKnown)
	}
	steps, err := decodeStatsSteps(row.StepsJSON)
	if err != nil {
		return nil, err
	}
	stats, err := convdomain.NewReplyStats(row.Model, row.ProfileID, int(row.ContextWindow), steps)
	if err != nil {
		return nil, err
	}
	totals, usageKnown := stats.Totals()
	if row.UsageKnown != boolToInt(usageKnown) ||
		row.PromptTokens != int64(totals.PromptTokens) ||
		row.CompletionTokens != int64(totals.CompletionTokens) ||
		row.TotalTokens != int64(totals.TotalTokens) ||
		row.CachedPrompt != int64(totals.CachedPromptTokens) ||
		row.CacheWrite != int64(totals.CacheWriteTokens) ||
		row.Reasoning != int64(totals.ReasoningTokens) ||
		row.ModelMs != stats.ModelTime().Milliseconds() ||
		row.ToolMs != stats.ToolTime().Milliseconds() ||
		row.DecodeMs != stats.DecodeTime().Milliseconds() {
		return nil, fmt.Errorf("stored message_stats totals do not match steps")
	}
	return stats, nil
}

func boolToInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

func loadMessageStats(
	ctx context.Context,
	q sqlx.QueryerContext,
	conversationID convdomain.ConversationID,
) (map[string]*convdomain.ReplyStats, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT ms.message_id, ms.model, ms.profile_id, ms.context_window,
		        ms.usage_known, ms.prompt_tokens, ms.completion_tokens, ms.total_tokens,
		        ms.cached_prompt_tokens, ms.cache_write_tokens, ms.reasoning_tokens,
		        ms.model_ms, ms.tool_ms, ms.decode_ms, ms.steps_json
		   FROM message_stats ms
		   JOIN messages m ON m.id = ms.message_id
		  WHERE m.conversation_id = ?`,
		string(conversationID),
	)
	if err != nil {
		return nil, fmt.Errorf("get conversation %s message_stats: %w", conversationID, err)
	}
	defer rows.Close()

	out := make(map[string]*convdomain.ReplyStats)
	for rows.Next() {
		var row messageStatsRow
		if err := rows.Scan(
			&row.MessageID,
			&row.Model,
			&row.ProfileID,
			&row.ContextWindow,
			&row.UsageKnown,
			&row.PromptTokens,
			&row.CompletionTokens,
			&row.TotalTokens,
			&row.CachedPrompt,
			&row.CacheWrite,
			&row.Reasoning,
			&row.ModelMs,
			&row.ToolMs,
			&row.DecodeMs,
			&row.StepsJSON,
		); err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("get conversation %s message_stats: %w", conversationID, ctx.Err())
			}
			return nil, fmt.Errorf("get conversation %s: %w: scan message_stats: %w", conversationID, ErrCorruptData, err)
		}
		stats, err := restoreMessageStats(row)
		if err != nil {
			return nil, fmt.Errorf("get conversation %s: %w: message stats %s: %w", conversationID, ErrCorruptData, row.MessageID, err)
		}
		out[row.MessageID] = stats
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get conversation %s message_stats: %w", conversationID, err)
	}
	return out, nil
}

const (
	// Keep each multi-row statement below SQLite's legacy 999 host-parameter
	// limit: 15 parameters per stats row (50 rows = 750).
	messageStatsUpsertBatchSize = 50
	// One parameter per message id (100 parameters).
	messageStatsDeleteBatchSize = 100
)

func syncMessageStats(ctx context.Context, tx *sqlx.Tx, c *convdomain.Conversation) error {
	retained := make(map[string]struct{})
	upserts := make([]messageStatsRow, 0)
	for _, m := range c.Messages() {
		stats := m.Stats()
		if stats == nil {
			continue
		}
		row, err := buildMessageStatsRow(string(m.ID()), stats)
		if err != nil {
			return fmt.Errorf("build message stats %s: %w", m.ID(), err)
		}
		retained[row.MessageID] = struct{}{}
		upserts = append(upserts, row)
	}

	for start := 0; start < len(upserts); start += messageStatsUpsertBatchSize {
		batch := upserts[start:min(start+messageStatsUpsertBatchSize, len(upserts))]
		if _, err := tx.NamedExecContext(ctx,
			`INSERT INTO message_stats (
			     message_id, model, profile_id, context_window, usage_known,
			     prompt_tokens, completion_tokens, total_tokens,
			     cached_prompt_tokens, cache_write_tokens, reasoning_tokens,
			     model_ms, tool_ms, decode_ms, steps_json
			 ) VALUES (
			     :message_id, :model, :profile_id, :context_window, :usage_known,
			     :prompt_tokens, :completion_tokens, :total_tokens,
			     :cached_prompt_tokens, :cache_write_tokens, :reasoning_tokens,
			     :model_ms, :tool_ms, :decode_ms, :steps_json
			 )
			 ON CONFLICT (message_id) DO UPDATE SET
			     model = excluded.model,
			     profile_id = excluded.profile_id,
			     context_window = excluded.context_window,
			     usage_known = excluded.usage_known,
			     prompt_tokens = excluded.prompt_tokens,
			     completion_tokens = excluded.completion_tokens,
			     total_tokens = excluded.total_tokens,
			     cached_prompt_tokens = excluded.cached_prompt_tokens,
			     cache_write_tokens = excluded.cache_write_tokens,
			     reasoning_tokens = excluded.reasoning_tokens,
			     model_ms = excluded.model_ms,
			     tool_ms = excluded.tool_ms,
			     decode_ms = excluded.decode_ms,
			     steps_json = excluded.steps_json
			 WHERE message_stats.model <> excluded.model
			    OR message_stats.profile_id <> excluded.profile_id
			    OR message_stats.context_window <> excluded.context_window
			    OR message_stats.usage_known <> excluded.usage_known
			    OR message_stats.prompt_tokens <> excluded.prompt_tokens
			    OR message_stats.completion_tokens <> excluded.completion_tokens
			    OR message_stats.total_tokens <> excluded.total_tokens
			    OR message_stats.cached_prompt_tokens <> excluded.cached_prompt_tokens
			    OR message_stats.cache_write_tokens <> excluded.cache_write_tokens
			    OR message_stats.reasoning_tokens <> excluded.reasoning_tokens
			    OR message_stats.model_ms <> excluded.model_ms
			    OR message_stats.tool_ms <> excluded.tool_ms
			    OR message_stats.decode_ms <> excluded.decode_ms
			    OR message_stats.steps_json <> excluded.steps_json`,
			batch,
		); err != nil {
			return fmt.Errorf("upsert message_stats: %w", err)
		}
	}

	var existing []string
	if err := sqlx.SelectContext(ctx, tx, &existing,
		`SELECT ms.message_id
		   FROM message_stats ms
		   JOIN messages m ON m.id = ms.message_id
		  WHERE m.conversation_id = ?`,
		string(c.ID()),
	); err != nil {
		return fmt.Errorf("delete orphan message_stats: %w", err)
	}
	stale := make([]string, 0, len(existing))
	for _, id := range existing {
		if _, ok := retained[id]; !ok {
			stale = append(stale, id)
		}
	}
	for start := 0; start < len(stale); start += messageStatsDeleteBatchSize {
		batch := stale[start:min(start+messageStatsDeleteBatchSize, len(stale))]
		query, args, err := sqlx.In(
			`DELETE FROM message_stats WHERE message_id IN (?)`,
			batch,
		)
		if err != nil {
			return fmt.Errorf("build delete orphan message_stats: %w", err)
		}
		if _, err := tx.ExecContext(ctx, tx.Rebind(query), args...); err != nil {
			return fmt.Errorf("delete orphan message_stats: %w", err)
		}
	}
	return nil
}
