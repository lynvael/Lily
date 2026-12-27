package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
	usageports "github.com/lynvael/Lily/internal/usage/ports"
)

var _ usageports.UsageRepository = (*UsageRepository)(nil)

// UsageRepository persists append-only metering records.
type UsageRepository struct {
	db *DB
}

// NewUsageRepository creates a usage repository over the shared database.
func NewUsageRepository(db *DB) *UsageRepository {
	return &UsageRepository{db: db}
}

type usageRow struct {
	ID                 string         `db:"id"`
	ConversationID     string         `db:"conversation_id"`
	MessageID          string         `db:"message_id"`
	SessionID          string         `db:"session_id"`
	Kind               string         `db:"kind"`
	ProfileID          string         `db:"profile_id"`
	Model              string         `db:"model"`
	Tool               string         `db:"tool"`
	Outcome            string         `db:"outcome"`
	OccurredAt         int64          `db:"occurred_at"`
	DurationMs         int64          `db:"duration_ms"`
	TTFTMs             sql.NullInt64  `db:"ttft_ms"`
	TokensKnown        int64          `db:"tokens_known"`
	PromptTokens       int64          `db:"prompt_tokens"`
	CompletionTokens   int64          `db:"completion_tokens"`
	TotalTokens        int64          `db:"total_tokens"`
	CachedPromptTokens int64          `db:"cached_prompt_tokens"`
	CacheWriteTokens   int64          `db:"cache_write_tokens"`
	ReasoningTokens    int64          `db:"reasoning_tokens"`
	AudioInMs          int64          `db:"audio_in_ms"`
	CharsIn            int64          `db:"chars_in"`
	AudioOutMs         int64          `db:"audio_out_ms"`
	PricingJSON        sql.NullString `db:"pricing_json"`
	CostMicros         sql.NullInt64  `db:"cost_micros"`
	DetailJSON         sql.NullString `db:"detail_json"`
}

// Keep the owner lookup below SQLite's legacy 999 host-parameter limit.
const usageOwnerLookupBatchSize = 100

// Append inserts records in one immediate transaction. Each known message id
// resolves to its message's current conversation owner inside that
// transaction, so a record appended after an exchange move follows the moved
// message; unattributed or unknown message ids keep the supplied conversation.
func (r *UsageRepository) Append(ctx context.Context, records []usagedomain.Record) error {
	if len(records) == 0 {
		return nil
	}
	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: begin append usage: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rows := make([]usageRow, 0, len(records))
	for _, rec := range records {
		row, err := toUsageRow(rec)
		if err != nil {
			return fmt.Errorf("sqlite: append usage: %w", err)
		}
		rows = append(rows, row)
	}
	if err := resolveUsageOwners(ctx, tx, rows); err != nil {
		return fmt.Errorf("sqlite: append usage: %w", err)
	}
	if _, err := tx.NamedExecContext(ctx,
		`INSERT INTO usage_records (
		     id, conversation_id, message_id, session_id, kind, profile_id, model, tool,
		     outcome, occurred_at, duration_ms, ttft_ms, tokens_known,
		     prompt_tokens, completion_tokens, total_tokens,
		     cached_prompt_tokens, cache_write_tokens, reasoning_tokens,
		     audio_in_ms, chars_in, audio_out_ms, pricing_json, cost_micros, detail_json
		 ) VALUES (
		     :id, :conversation_id, :message_id, :session_id, :kind, :profile_id, :model, :tool,
		     :outcome, :occurred_at, :duration_ms, :ttft_ms, :tokens_known,
		     :prompt_tokens, :completion_tokens, :total_tokens,
		     :cached_prompt_tokens, :cache_write_tokens, :reasoning_tokens,
		     :audio_in_ms, :chars_in, :audio_out_ms, :pricing_json, :cost_micros, :detail_json
		 )`,
		rows,
	); err != nil {
		return fmt.Errorf("sqlite: append usage: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: commit append usage: %w", err)
	}
	return nil
}

func resolveUsageOwners(ctx context.Context, tx *sqlx.Tx, rows []usageRow) error {
	messageIDs := make([]string, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if row.MessageID == "" {
			continue
		}
		if _, ok := seen[row.MessageID]; ok {
			continue
		}
		seen[row.MessageID] = struct{}{}
		messageIDs = append(messageIDs, row.MessageID)
	}
	if len(messageIDs) == 0 {
		return nil
	}

	owners := make(map[string]string, len(messageIDs))
	for start := 0; start < len(messageIDs); start += usageOwnerLookupBatchSize {
		batch := messageIDs[start:min(start+usageOwnerLookupBatchSize, len(messageIDs))]
		query, args, err := sqlx.In(`SELECT id, conversation_id FROM messages WHERE id IN (?)`, batch)
		if err != nil {
			return fmt.Errorf("build usage owner lookup: %w", err)
		}
		var found []struct {
			ID             string `db:"id"`
			ConversationID string `db:"conversation_id"`
		}
		if err := sqlx.SelectContext(ctx, tx, &found, tx.Rebind(query), args...); err != nil {
			return fmt.Errorf("lookup usage owners: %w", err)
		}
		for _, row := range found {
			owners[row.ID] = row.ConversationID
		}
	}
	for i := range rows {
		if owner, ok := owners[rows[i].MessageID]; ok {
			rows[i].ConversationID = owner
		}
	}
	return nil
}

func toUsageRow(rec usagedomain.Record) (usageRow, error) {
	row := usageRow{
		ID:                 rec.ID,
		ConversationID:     rec.ConversationID,
		MessageID:          rec.MessageID,
		SessionID:          rec.SessionID,
		Kind:               string(rec.Kind),
		ProfileID:          rec.ProfileID,
		Model:              rec.Model,
		Tool:               rec.Tool,
		Outcome:            string(rec.Outcome),
		OccurredAt:         rec.OccurredAt.UnixMilli(),
		DurationMs:         rec.DurationMs,
		TokensKnown:        boolToInt(rec.TokensKnown),
		PromptTokens:       int64(rec.Tokens.PromptTokens),
		CompletionTokens:   int64(rec.Tokens.CompletionTokens),
		TotalTokens:        int64(rec.Tokens.TotalTokens),
		CachedPromptTokens: int64(rec.Tokens.CachedPromptTokens),
		CacheWriteTokens:   int64(rec.Tokens.CacheWriteTokens),
		ReasoningTokens:    int64(rec.Tokens.ReasoningTokens),
		AudioInMs:          rec.AudioInMs,
		CharsIn:            int64(rec.CharsIn),
		AudioOutMs:         rec.AudioOutMs,
	}
	if rec.TTFTMs != nil {
		row.TTFTMs = sql.NullInt64{Int64: *rec.TTFTMs, Valid: true}
	}
	if rec.Pricing != nil {
		raw, err := json.Marshal(rec.Pricing)
		if err != nil {
			return usageRow{}, fmt.Errorf("encode pricing %s: %w", rec.ID, err)
		}
		row.PricingJSON = sql.NullString{String: string(raw), Valid: true}
	}
	if rec.CostMicros != nil {
		row.CostMicros = sql.NullInt64{Int64: *rec.CostMicros, Valid: true}
	}
	if rec.Detail != nil {
		raw, err := json.Marshal(rec.Detail)
		if err != nil {
			return usageRow{}, fmt.Errorf("encode decision detail %s: %w", rec.ID, err)
		}
		row.DetailJSON = sql.NullString{String: string(raw), Valid: true}
	}
	return row, nil
}

// ListByConversation returns the dialogue's records ordered by occurrence
// time and id. The result is always non-nil.
func (r *UsageRepository) ListByConversation(
	ctx context.Context,
	conversationID string,
) ([]usagedomain.Record, error) {
	tx, err := r.db.sql.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("sqlite: begin list usage %s: %w", conversationID, err)
	}
	defer func() { _ = tx.Rollback() }()

	var rows []usageRow
	if err := sqlx.SelectContext(ctx, tx, &rows,
		`SELECT id, conversation_id, message_id, session_id, kind, profile_id, model, tool,
		        outcome, occurred_at, duration_ms, ttft_ms, tokens_known,
		        prompt_tokens, completion_tokens, total_tokens,
		        cached_prompt_tokens, cache_write_tokens, reasoning_tokens,
		        audio_in_ms, chars_in, audio_out_ms, pricing_json, cost_micros, detail_json
		   FROM usage_records
		  WHERE conversation_id = ?
		  ORDER BY occurred_at, id`,
		conversationID,
	); err != nil {
		return nil, fmt.Errorf("sqlite: list usage %s: %w", conversationID, err)
	}
	records := make([]usagedomain.Record, 0, len(rows))
	for _, row := range rows {
		rec, err := fromUsageRow(row)
		if err != nil {
			return nil, fmt.Errorf("sqlite: list usage %s: %w: %w", conversationID, ErrCorruptData, err)
		}
		records = append(records, rec)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("sqlite: commit list usage %s: %w", conversationID, err)
	}
	return records, nil
}

func fromUsageRow(row usageRow) (usagedomain.Record, error) {
	if row.TokensKnown != 0 && row.TokensKnown != 1 {
		return usagedomain.Record{}, fmt.Errorf("tokens_known %d is invalid", row.TokensKnown)
	}
	rec := usagedomain.Record{
		ID:             row.ID,
		ConversationID: row.ConversationID,
		MessageID:      row.MessageID,
		SessionID:      row.SessionID,
		Kind:           usagedomain.Kind(row.Kind),
		ProfileID:      row.ProfileID,
		Model:          row.Model,
		Tool:           row.Tool,
		Outcome:        usagedomain.Outcome(row.Outcome),
		OccurredAt:     time.UnixMilli(row.OccurredAt).UTC(),
		DurationMs:     row.DurationMs,
		TokensKnown:    row.TokensKnown == 1,
		Tokens: usagedomain.TokenUsage{
			PromptTokens:       int(row.PromptTokens),
			CompletionTokens:   int(row.CompletionTokens),
			TotalTokens:        int(row.TotalTokens),
			CachedPromptTokens: int(row.CachedPromptTokens),
			CacheWriteTokens:   int(row.CacheWriteTokens),
			ReasoningTokens:    int(row.ReasoningTokens),
		},
		AudioInMs:  row.AudioInMs,
		CharsIn:    int(row.CharsIn),
		AudioOutMs: row.AudioOutMs,
	}
	if rec.Tokens.TotalTokens != rec.Tokens.PromptTokens+rec.Tokens.CompletionTokens {
		return usagedomain.Record{}, fmt.Errorf("total_tokens does not match prompt + completion")
	}
	if row.TTFTMs.Valid {
		ttft := row.TTFTMs.Int64
		rec.TTFTMs = &ttft
	}
	if row.PricingJSON.Valid {
		var pricing usagedomain.Pricing
		if err := json.Unmarshal([]byte(row.PricingJSON.String), &pricing); err != nil {
			return usagedomain.Record{}, fmt.Errorf("decode pricing: %w", err)
		}
		rec.Pricing = &pricing
	}
	if row.CostMicros.Valid {
		cost := row.CostMicros.Int64
		rec.CostMicros = &cost
	}
	if row.DetailJSON.Valid {
		var detail usagedomain.DecisionDetail
		if err := json.Unmarshal([]byte(row.DetailJSON.String), &detail); err != nil {
			return usagedomain.Record{}, fmt.Errorf("decode decision detail: %w", err)
		}
		rec.Detail = &detail
	}
	if err := usagedomain.ValidateRecord(rec); err != nil {
		return usagedomain.Record{}, err
	}
	return rec, nil
}
