package sqlite

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/jmoiron/sqlx"

	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
	usageports "github.com/lynvael/Lily/internal/usage/ports"
)

var _ usageports.UsageRepository = (*UsageRepository)(nil)

// UsageRepository persists append-only metering records for the single dialogue.
type UsageRepository struct {
	db *DB
}

// NewUsageRepository creates a usage repository over the shared database.
func NewUsageRepository(db *DB) *UsageRepository {
	return &UsageRepository{db: db}
}

type usageRow struct {
	ID                 string         `db:"id"`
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

const (
	usageSelectColumns = `id, message_id, session_id, kind, profile_id, model, tool,
       outcome, occurred_at, duration_ms, ttft_ms, tokens_known,
       prompt_tokens, completion_tokens, total_tokens,
       cached_prompt_tokens, cache_write_tokens, reasoning_tokens,
       audio_in_ms, chars_in, audio_out_ms, pricing_json, cost_micros, detail_json`
	// 24 parameters per row; 40 rows stay below SQLite's legacy 999 limit.
	usageInsertBatchSize = 40
	// One message id parameter per lookup (500 parameters).
	usageMessageLookupBatchSize = 500

	usagePageOldestSQL = `SELECT ` + usageSelectColumns + ` FROM usage_records ORDER BY occurred_at, id LIMIT ?`
	usagePageAfterSQL  = `SELECT ` + usageSelectColumns + `
  FROM usage_records
 WHERE (occurred_at, id) > (?, ?)
 ORDER BY occurred_at, id LIMIT ?`
	usageUnattributedSQL = `SELECT ur.id, ur.message_id, ur.session_id, ur.kind, ur.profile_id, ur.model, ur.tool,
       ur.outcome, ur.occurred_at, ur.duration_ms, ur.ttft_ms, ur.tokens_known,
       ur.prompt_tokens, ur.completion_tokens, ur.total_tokens,
       ur.cached_prompt_tokens, ur.cache_write_tokens, ur.reasoning_tokens,
       ur.audio_in_ms, ur.chars_in, ur.audio_out_ms, ur.pricing_json, ur.cost_micros, ur.detail_json
  FROM usage_records ur
  LEFT JOIN messages m ON m.id = ur.message_id
 WHERE ur.message_id = '' OR m.id IS NULL
 ORDER BY ur.occurred_at, ur.id`
)

// Append inserts records in one immediate transaction; an empty batch is a no-op.
func (r *UsageRepository) Append(ctx context.Context, records []usagedomain.Record) error {
	if len(records) == 0 {
		return nil
	}
	rows := make([]usageRow, 0, len(records))
	for _, rec := range records {
		row, err := toUsageRow(rec)
		if err != nil {
			return fmt.Errorf("sqlite: append usage: %w", err)
		}
		rows = append(rows, row)
	}
	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: begin append usage: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for start := 0; start < len(rows); start += usageInsertBatchSize {
		batch := rows[start:min(start+usageInsertBatchSize, len(rows))]
		if _, err := tx.NamedExecContext(ctx,
			`INSERT INTO usage_records (
			     id, message_id, session_id, kind, profile_id, model, tool,
			     outcome, occurred_at, duration_ms, ttft_ms, tokens_known,
			     prompt_tokens, completion_tokens, total_tokens,
			     cached_prompt_tokens, cache_write_tokens, reasoning_tokens,
			     audio_in_ms, chars_in, audio_out_ms, pricing_json, cost_micros, detail_json
			 ) VALUES (
			     :id, :message_id, :session_id, :kind, :profile_id, :model, :tool,
			     :outcome, :occurred_at, :duration_ms, :ttft_ms, :tokens_known,
			     :prompt_tokens, :completion_tokens, :total_tokens,
			     :cached_prompt_tokens, :cache_write_tokens, :reasoning_tokens,
			     :audio_in_ms, :chars_in, :audio_out_ms, :pricing_json, :cost_micros, :detail_json
			 )`,
			batch,
		); err != nil {
			return fmt.Errorf("sqlite: append usage: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: commit append usage: %w", err)
	}
	return nil
}

func toUsageRow(rec usagedomain.Record) (usageRow, error) {
	if err := usagedomain.ValidateRecord(rec); err != nil {
		return usageRow{}, err
	}
	if rec.Tokens.TotalTokens != rec.Tokens.PromptTokens+rec.Tokens.CompletionTokens {
		return usageRow{}, fmt.Errorf("%w: total_tokens does not match prompt + completion", usagedomain.ErrInvalidRecord)
	}
	row := usageRow{
		ID:                 rec.ID,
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

func fromUsageRow(row usageRow) (usagedomain.Record, error) {
	if row.TokensKnown != 0 && row.TokensKnown != 1 {
		return usagedomain.Record{}, fmt.Errorf("tokens_known %d is invalid", row.TokensKnown)
	}
	rec := usagedomain.Record{
		ID:          row.ID,
		MessageID:   row.MessageID,
		SessionID:   row.SessionID,
		Kind:        usagedomain.Kind(row.Kind),
		ProfileID:   row.ProfileID,
		Model:       row.Model,
		Tool:        row.Tool,
		Outcome:     usagedomain.Outcome(row.Outcome),
		OccurredAt:  time.UnixMilli(row.OccurredAt).UTC(),
		DurationMs:  row.DurationMs,
		TokensKnown: row.TokensKnown == 1,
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

// Summary returns the global all-time overall and per-profile view over the
// whole ledger, validating every stored row before aggregation.
func (r *UsageRepository) Summary(ctx context.Context) (usagedomain.Summary, error) {
	tx, err := r.db.sql.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return usagedomain.Summary{}, fmt.Errorf("sqlite: usage summary: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var rows []usageRow
	if err := sqlx.SelectContext(ctx, tx, &rows,
		`SELECT `+usageSelectColumns+` FROM usage_records`); err != nil {
		return usagedomain.Summary{}, fmt.Errorf("sqlite: usage summary: %w", err)
	}
	records := make([]usagedomain.Record, 0, len(rows))
	for _, row := range rows {
		rec, err := fromUsageRow(row)
		if err != nil {
			return usagedomain.Summary{}, fmt.Errorf("sqlite: usage summary: %w: record %s: %w", ErrCorruptData, row.ID, err)
		}
		records = append(records, rec)
	}
	if err := tx.Commit(); err != nil {
		return usagedomain.Summary{}, fmt.Errorf("sqlite: usage summary: commit: %w", err)
	}
	return usagedomain.Summarize(records), nil
}

type usageCursorPayload struct {
	Version    int    `json:"v"`
	OccurredAt int64  `json:"at"`
	ID         string `json:"id"`
}

func encodeUsageCursor(occurredAtUnixMilli int64, id string) string {
	raw, _ := json.Marshal(usageCursorPayload{
		Version:    1,
		OccurredAt: occurredAtUnixMilli,
		ID:         id,
	})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeUsageCursor(cursor string) (int64, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, "", fmt.Errorf("%w: malformed usage cursor", usageports.ErrInvalidCursor)
	}
	var payload usageCursorPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return 0, "", fmt.Errorf("%w: malformed usage cursor", usageports.ErrInvalidCursor)
	}
	if payload.Version != 1 || payload.ID == "" ||
		encodeUsageCursor(payload.OccurredAt, payload.ID) != cursor {
		return 0, "", fmt.Errorf("%w: malformed usage cursor", usageports.ErrInvalidCursor)
	}
	return payload.OccurredAt, payload.ID, nil
}

// ListPage returns one ascending keyset page ordered by (occurred_at, id).
func (r *UsageRepository) ListPage(ctx context.Context, query usageports.PageQuery) (usageports.Page, error) {
	limit := query.Limit
	if limit <= 0 {
		limit = usageports.DefaultPageLimit
	}
	if limit > usageports.MaxPageLimit {
		limit = usageports.MaxPageLimit
	}
	var (
		rows []usageRow
		err  error
	)
	tx, err := r.db.sql.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return usageports.Page{}, fmt.Errorf("sqlite: list usage page: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if query.Cursor == "" {
		err = sqlx.SelectContext(ctx, tx, &rows, usagePageOldestSQL, limit+1)
	} else {
		occurredAt, id, decodeErr := decodeUsageCursor(query.Cursor)
		if decodeErr != nil {
			return usageports.Page{}, fmt.Errorf("sqlite: list usage page: %w", decodeErr)
		}
		err = sqlx.SelectContext(ctx, tx, &rows, usagePageAfterSQL, occurredAt, id, limit+1)
	}
	if err != nil {
		return usageports.Page{}, fmt.Errorf("sqlite: list usage page: %w", err)
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	page := usageports.Page{Records: make([]usagedomain.Record, 0, len(rows))}
	for _, row := range rows {
		rec, err := fromUsageRow(row)
		if err != nil {
			return usageports.Page{}, fmt.Errorf("sqlite: list usage page: %w: record %s: %w", ErrCorruptData, row.ID, err)
		}
		page.Records = append(page.Records, rec)
	}
	if hasMore && len(page.Records) > 0 {
		last := page.Records[len(page.Records)-1]
		page.NextCursor = encodeUsageCursor(last.OccurredAt.UnixMilli(), last.ID)
	}
	if err := tx.Commit(); err != nil {
		return usageports.Page{}, fmt.Errorf("sqlite: list usage page: commit: %w", err)
	}
	return page, nil
}

// ListByMessageIDs returns only records attributed to the requested message
// ids, ordered by (occurred_at, id), without reading the full ledger.
func (r *UsageRepository) ListByMessageIDs(ctx context.Context, messageIDs []string) ([]usagedomain.Record, error) {
	ids := make([]string, 0, len(messageIDs))
	seen := make(map[string]struct{}, len(messageIDs))
	for _, id := range messageIDs {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	out := make([]usagedomain.Record, 0)
	if len(ids) == 0 {
		return out, nil
	}
	tx, err := r.db.sql.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("sqlite: list usage by message ids: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for start := 0; start < len(ids); start += usageMessageLookupBatchSize {
		batch := ids[start:min(start+usageMessageLookupBatchSize, len(ids))]
		query, args, err := sqlx.In(
			`SELECT `+usageSelectColumns+` FROM usage_records WHERE message_id IN (?)`,
			batch,
		)
		if err != nil {
			return nil, fmt.Errorf("sqlite: list usage by message ids: build lookup: %w", err)
		}
		var rows []usageRow
		if err := sqlx.SelectContext(ctx, tx, &rows, query, args...); err != nil {
			return nil, fmt.Errorf("sqlite: list usage by message ids: %w", err)
		}
		for _, row := range rows {
			rec, err := fromUsageRow(row)
			if err != nil {
				return nil, fmt.Errorf("sqlite: list usage by message ids: %w: record %s: %w", ErrCorruptData, row.ID, err)
			}
			out = append(out, rec)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		leftMs, rightMs := out[i].OccurredAt.UnixMilli(), out[j].OccurredAt.UnixMilli()
		if leftMs != rightMs {
			return leftMs < rightMs
		}
		return out[i].ID < out[j].ID
	})
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("sqlite: list usage by message ids: commit: %w", err)
	}
	return out, nil
}

// ListUnattributed returns records whose message id is empty or does not
// identify an existing message, ordered by (occurred_at, id).
func (r *UsageRepository) ListUnattributed(ctx context.Context) ([]usagedomain.Record, error) {
	tx, err := r.db.sql.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("sqlite: list unattributed usage: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var rows []usageRow
	if err := sqlx.SelectContext(ctx, tx, &rows, usageUnattributedSQL); err != nil {
		return nil, fmt.Errorf("sqlite: list unattributed usage: %w", err)
	}
	out := make([]usagedomain.Record, 0, len(rows))
	for _, row := range rows {
		rec, err := fromUsageRow(row)
		if err != nil {
			return nil, fmt.Errorf("sqlite: list unattributed usage: %w: record %s: %w", ErrCorruptData, row.ID, err)
		}
		out = append(out, rec)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("sqlite: list unattributed usage: commit: %w", err)
	}
	return out, nil
}
