package sqlite

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

const (
	// Keep each multi-row statement below SQLite's legacy 999 host-parameter
	// limit: 10 parameters per tool-call row (90 rows = 900).
	toolCallUpsertBatchSize = 90
	// 6 parameters per activity round row (150 rows = 900).
	activityRoundUpsertBatchSize = 150
	// 17 parameters per activity entry row (50 rows = 850).
	activityEntryUpsertBatchSize = 50
	// One rowid parameter per deletion (500).
	childDeleteBatchSize = 500
	// One message-id parameter per child lookup (200).
	messageChildQueryBatchSize = 200
)

type messageActivityRowSet struct {
	rounds  []messageActivityRoundRow
	entries []messageActivityEntryRow
}

type messageChildRows struct {
	toolCalls map[string][]messageToolCallRow
	activity  map[string]*messageActivityRowSet
}

func newMessageChildRows() *messageChildRows {
	return &messageChildRows{
		toolCalls: make(map[string][]messageToolCallRow),
		activity:  make(map[string]*messageActivityRowSet),
	}
}

// loadMessageChildrenByIDs loads child artifacts only for the requested message
// ids, in bounded parameter chunks and without per-message queries.
func loadMessageChildrenByIDs(
	ctx context.Context,
	q sqlx.QueryerContext,
	ids []string,
) (*messageChildRows, error) {
	out := newMessageChildRows()
	if len(ids) == 0 {
		return out, nil
	}
	for start := 0; start < len(ids); start += messageChildQueryBatchSize {
		batch := ids[start:min(start+messageChildQueryBatchSize, len(ids))]
		if err := loadToolCallRowsForIDs(ctx, q, batch, out.toolCalls); err != nil {
			return nil, err
		}
		if err := loadRoundRowsForIDs(ctx, q, batch, out.activity); err != nil {
			return nil, err
		}
		if err := loadEntryRowsForIDs(ctx, q, batch, out.activity); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func loadToolCallRowsForIDs(
	ctx context.Context,
	q sqlx.QueryerContext,
	ids []string,
	out map[string][]messageToolCallRow,
) error {
	query, args, err := sqlx.In(
		`SELECT message_id, position, id, name, arguments, result,
		        status, is_error, duration_ms, truncated
		   FROM message_tool_calls
		  WHERE message_id IN (?)
		  ORDER BY message_id, position`,
		ids,
	)
	if err != nil {
		return fmt.Errorf("build message_tool_calls lookup: %w", err)
	}
	var rows []messageToolCallRow
	if err := sqlx.SelectContext(ctx, q, &rows, query, args...); err != nil {
		return wrapChildQueryError(ctx, "message_tool_calls", err)
	}
	for _, row := range rows {
		out[row.MessageID] = append(out[row.MessageID], row)
	}
	return nil
}

func loadRoundRowsForIDs(
	ctx context.Context,
	q sqlx.QueryerContext,
	ids []string,
	out map[string]*messageActivityRowSet,
) error {
	query, args, err := sqlx.In(
		`SELECT message_id, round_number, boundary, started_at_ns, ended_at_ns, duration_ns
		   FROM message_activity_rounds
		  WHERE message_id IN (?)
		  ORDER BY message_id, round_number`,
		ids,
	)
	if err != nil {
		return fmt.Errorf("build message_activity_rounds lookup: %w", err)
	}
	var rows []messageActivityRoundRow
	if err := sqlx.SelectContext(ctx, q, &rows, query, args...); err != nil {
		return wrapChildQueryError(ctx, "message_activity_rounds", err)
	}
	for _, row := range rows {
		set := ensureActivityRows(out, row.MessageID)
		set.rounds = append(set.rounds, row)
	}
	return nil
}

func loadEntryRowsForIDs(
	ctx context.Context,
	q sqlx.QueryerContext,
	ids []string,
	out map[string]*messageActivityRowSet,
) error {
	query, args, err := sqlx.In(
		`SELECT message_id, position, entry_id, kind, placement,
		        round_number, range_source, range_start, range_end,
		        started_at_ns, ended_at_ns, duration_ns,
		        metadata_kind, metadata_label, metadata_icon, metadata_group,
		        tool_call_id
		   FROM message_activity_entries
		  WHERE message_id IN (?)
		  ORDER BY message_id, position`,
		ids,
	)
	if err != nil {
		return fmt.Errorf("build message_activity_entries lookup: %w", err)
	}
	var rows []messageActivityEntryRow
	if err := sqlx.SelectContext(ctx, q, &rows, query, args...); err != nil {
		return wrapChildQueryError(ctx, "message_activity_entries", err)
	}
	for _, row := range rows {
		set := ensureActivityRows(out, row.MessageID)
		set.entries = append(set.entries, row)
	}
	return nil
}

func wrapChildQueryError(ctx context.Context, table string, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", table, ctx.Err())
	}
	return fmt.Errorf("%w: read %s: %w", ErrCorruptData, table, err)
}

func ensureActivityRows(
	out map[string]*messageActivityRowSet,
	messageID string,
) *messageActivityRowSet {
	set := out[messageID]
	if set == nil {
		set = &messageActivityRowSet{}
		out[messageID] = set
	}
	return set
}

type childRowRef struct {
	RowID    int64 `db:"row_id"`
	KeyValue int64 `db:"key_value"`
}

// syncMessageChildrenForReply upserts changed tool-call and activity child rows
// for one assistant reply and prunes stale rows. It never touches other messages.
func syncMessageChildrenForReply(
	ctx context.Context,
	tx *sqlx.Tx,
	messageID string,
	calls []convdomain.ToolCallRecord,
	activity *convdomain.ActivityIndex,
) error {
	var toolRows []messageToolCallRow
	toolDesired := make(map[int64]struct{})
	if len(calls) > 0 {
		rows, err := buildToolCallRows(messageID, calls)
		if err != nil {
			return fmt.Errorf("message %s: %w", messageID, err)
		}
		toolRows = rows
		for _, row := range rows {
			toolDesired[row.Position] = struct{}{}
		}
	}
	var roundRows []messageActivityRoundRow
	var entryRows []messageActivityEntryRow
	roundDesired := make(map[int64]struct{})
	entryDesired := make(map[int64]struct{})
	if activity != nil {
		_, rounds, entries, err := buildActivityRows(messageID, activity)
		if err != nil {
			return fmt.Errorf("message %s: %w", messageID, err)
		}
		roundRows = rounds
		for _, row := range rounds {
			roundDesired[row.RoundNumber] = struct{}{}
		}
		entryRows = entries
		for _, row := range entries {
			entryDesired[row.Position] = struct{}{}
		}
	}

	if err := pruneMessageChildRows(ctx, tx, messageID,
		"message_activity_entries", "position", entryDesired); err != nil {
		return err
	}
	if err := pruneMessageChildRows(ctx, tx, messageID,
		"message_activity_rounds", "round_number", roundDesired); err != nil {
		return err
	}
	if err := pruneMessageChildRows(ctx, tx, messageID,
		"message_tool_calls", "position", toolDesired); err != nil {
		return err
	}
	if err := upsertActivityRoundRows(ctx, tx, roundRows); err != nil {
		return err
	}
	if err := upsertToolCallRows(ctx, tx, toolRows); err != nil {
		return err
	}
	return upsertActivityEntryRows(ctx, tx, entryRows)
}

func pruneMessageChildRows(
	ctx context.Context,
	tx *sqlx.Tx,
	messageID string,
	table string,
	keyColumn string,
	desired map[int64]struct{},
) error {
	query := fmt.Sprintf(
		`SELECT rowid AS row_id, %s AS key_value FROM %s WHERE message_id = ?`,
		keyColumn,
		table,
	)
	var existing []childRowRef
	if err := sqlx.SelectContext(ctx, tx, &existing, query, messageID); err != nil {
		return fmt.Errorf("load %s keys: %w", table, err)
	}
	stale := make([]int64, 0)
	for _, ref := range existing {
		if _, ok := desired[ref.KeyValue]; !ok {
			stale = append(stale, ref.RowID)
		}
	}
	for start := 0; start < len(stale); start += childDeleteBatchSize {
		batch := stale[start:min(start+childDeleteBatchSize, len(stale))]
		q, args, err := sqlx.In(fmt.Sprintf(`DELETE FROM %s WHERE rowid IN (?)`, table), batch)
		if err != nil {
			return fmt.Errorf("build delete stale %s: %w", table, err)
		}
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("delete stale %s: %w", table, err)
		}
	}
	return nil
}

func upsertToolCallRows(ctx context.Context, tx *sqlx.Tx, rows []messageToolCallRow) error {
	for start := 0; start < len(rows); start += toolCallUpsertBatchSize {
		batch := rows[start:min(start+toolCallUpsertBatchSize, len(rows))]
		if _, err := tx.NamedExecContext(ctx,
			`INSERT INTO message_tool_calls (
			     message_id, position, id, name, arguments, result,
			     status, is_error, duration_ms, truncated
			 ) VALUES (
			     :message_id, :position, :id, :name, :arguments, :result,
			     :status, :is_error, :duration_ms, :truncated
			 )
			 ON CONFLICT (message_id, position) DO UPDATE SET
			     id = excluded.id,
			     name = excluded.name,
			     arguments = excluded.arguments,
			     result = excluded.result,
			     status = excluded.status,
			     is_error = excluded.is_error,
			     duration_ms = excluded.duration_ms,
			     truncated = excluded.truncated
			 WHERE message_tool_calls.id IS NOT excluded.id
			    OR message_tool_calls.name IS NOT excluded.name
			    OR message_tool_calls.arguments IS NOT excluded.arguments
			    OR message_tool_calls.result IS NOT excluded.result
			    OR message_tool_calls.status IS NOT excluded.status
			    OR message_tool_calls.is_error IS NOT excluded.is_error
			    OR message_tool_calls.duration_ms IS NOT excluded.duration_ms
			    OR message_tool_calls.truncated IS NOT excluded.truncated`,
			batch,
		); err != nil {
			return fmt.Errorf("upsert message_tool_calls: %w", err)
		}
	}
	return nil
}

func upsertActivityRoundRows(ctx context.Context, tx *sqlx.Tx, rows []messageActivityRoundRow) error {
	for start := 0; start < len(rows); start += activityRoundUpsertBatchSize {
		batch := rows[start:min(start+activityRoundUpsertBatchSize, len(rows))]
		if _, err := tx.NamedExecContext(ctx,
			`INSERT INTO message_activity_rounds (
			     message_id, round_number, boundary, started_at_ns, ended_at_ns, duration_ns
			 ) VALUES (
			     :message_id, :round_number, :boundary, :started_at_ns, :ended_at_ns, :duration_ns
			 )
			 ON CONFLICT (message_id, round_number) DO UPDATE SET
			     boundary = excluded.boundary,
			     started_at_ns = excluded.started_at_ns,
			     ended_at_ns = excluded.ended_at_ns,
			     duration_ns = excluded.duration_ns
			 WHERE message_activity_rounds.boundary IS NOT excluded.boundary
			    OR message_activity_rounds.started_at_ns IS NOT excluded.started_at_ns
			    OR message_activity_rounds.ended_at_ns IS NOT excluded.ended_at_ns
			    OR message_activity_rounds.duration_ns IS NOT excluded.duration_ns`,
			batch,
		); err != nil {
			return fmt.Errorf("upsert message_activity_rounds: %w", err)
		}
	}
	return nil
}

func upsertActivityEntryRows(ctx context.Context, tx *sqlx.Tx, rows []messageActivityEntryRow) error {
	for start := 0; start < len(rows); start += activityEntryUpsertBatchSize {
		batch := rows[start:min(start+activityEntryUpsertBatchSize, len(rows))]
		if _, err := tx.NamedExecContext(ctx,
			`INSERT INTO message_activity_entries (
			     message_id, position, entry_id, kind, placement, round_number,
			     range_source, range_start, range_end,
			     started_at_ns, ended_at_ns, duration_ns,
			     metadata_kind, metadata_label, metadata_icon, metadata_group,
			     tool_call_id
			 ) VALUES (
			     :message_id, :position, :entry_id, :kind, :placement, :round_number,
			     :range_source, :range_start, :range_end,
			     :started_at_ns, :ended_at_ns, :duration_ns,
			     :metadata_kind, :metadata_label, :metadata_icon, :metadata_group,
			     :tool_call_id
			 )
			 ON CONFLICT (message_id, position) DO UPDATE SET
			     entry_id = excluded.entry_id,
			     kind = excluded.kind,
			     placement = excluded.placement,
			     round_number = excluded.round_number,
			     range_source = excluded.range_source,
			     range_start = excluded.range_start,
			     range_end = excluded.range_end,
			     started_at_ns = excluded.started_at_ns,
			     ended_at_ns = excluded.ended_at_ns,
			     duration_ns = excluded.duration_ns,
			     metadata_kind = excluded.metadata_kind,
			     metadata_label = excluded.metadata_label,
			     metadata_icon = excluded.metadata_icon,
			     metadata_group = excluded.metadata_group,
			     tool_call_id = excluded.tool_call_id
			 WHERE message_activity_entries.entry_id IS NOT excluded.entry_id
			    OR message_activity_entries.kind IS NOT excluded.kind
			    OR message_activity_entries.placement IS NOT excluded.placement
			    OR message_activity_entries.round_number IS NOT excluded.round_number
			    OR message_activity_entries.range_source IS NOT excluded.range_source
			    OR message_activity_entries.range_start IS NOT excluded.range_start
			    OR message_activity_entries.range_end IS NOT excluded.range_end
			    OR message_activity_entries.started_at_ns IS NOT excluded.started_at_ns
			    OR message_activity_entries.ended_at_ns IS NOT excluded.ended_at_ns
			    OR message_activity_entries.duration_ns IS NOT excluded.duration_ns
			    OR message_activity_entries.metadata_kind IS NOT excluded.metadata_kind
			    OR message_activity_entries.metadata_label IS NOT excluded.metadata_label
			    OR message_activity_entries.metadata_icon IS NOT excluded.metadata_icon
			    OR message_activity_entries.metadata_group IS NOT excluded.metadata_group
			    OR message_activity_entries.tool_call_id IS NOT excluded.tool_call_id`,
			batch,
		); err != nil {
			return fmt.Errorf("upsert message_activity_entries: %w", err)
		}
	}
	return nil
}
