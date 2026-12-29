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
)

type messageActivityRowSet struct {
	rounds  []messageActivityRoundRow
	entries []messageActivityEntryRow
}

type messageChildRows struct {
	toolCalls map[string][]messageToolCallRow
	activity  map[string]*messageActivityRowSet
}

func loadMessageChildren(
	ctx context.Context,
	q sqlx.QueryerContext,
	id convdomain.ConversationID,
) (*messageChildRows, error) {
	out := &messageChildRows{
		toolCalls: make(map[string][]messageToolCallRow),
		activity:  make(map[string]*messageActivityRowSet),
	}
	if err := loadToolCallRows(ctx, q, id, out.toolCalls); err != nil {
		return nil, err
	}
	if err := loadRoundRows(ctx, q, id, out.activity); err != nil {
		return nil, err
	}
	if err := loadEntryRows(ctx, q, id, out.activity); err != nil {
		return nil, err
	}
	return out, nil
}

func loadToolCallRows(
	ctx context.Context,
	q sqlx.QueryerContext,
	id convdomain.ConversationID,
	out map[string][]messageToolCallRow,
) error {
	rows, err := q.QueryContext(ctx,
		`SELECT tc.message_id, tc.position, tc.id, tc.name, tc.arguments, tc.result,
		        tc.status, tc.is_error, tc.duration_ms, tc.truncated
		   FROM message_tool_calls tc
		   JOIN messages m ON m.id = tc.message_id
		  WHERE m.conversation_id = ?
		  ORDER BY tc.message_id, tc.position`,
		string(id),
	)
	if err != nil {
		return fmt.Errorf("get conversation %s message_tool_calls: %w", id, err)
	}
	defer rows.Close()
	for rows.Next() {
		var row messageToolCallRow
		if err := rows.Scan(
			&row.MessageID,
			&row.Position,
			&row.ID,
			&row.Name,
			&row.Arguments,
			&row.Result,
			&row.Status,
			&row.IsError,
			&row.DurationMs,
			&row.Truncated,
		); err != nil {
			return wrapChildScanError(ctx, id, "message_tool_calls", err)
		}
		out[row.MessageID] = append(out[row.MessageID], row)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("get conversation %s message_tool_calls: %w", id, err)
	}
	return nil
}

func loadRoundRows(
	ctx context.Context,
	q sqlx.QueryerContext,
	id convdomain.ConversationID,
	out map[string]*messageActivityRowSet,
) error {
	rows, err := q.QueryContext(ctx,
		`SELECT r.message_id, r.round_number, r.boundary, r.started_at_ns, r.ended_at_ns, r.duration_ns
		   FROM message_activity_rounds r
		   JOIN messages m ON m.id = r.message_id
		  WHERE m.conversation_id = ?
		  ORDER BY r.message_id, r.round_number`,
		string(id),
	)
	if err != nil {
		return fmt.Errorf("get conversation %s message_activity_rounds: %w", id, err)
	}
	defer rows.Close()
	for rows.Next() {
		var row messageActivityRoundRow
		if err := rows.Scan(
			&row.MessageID,
			&row.RoundNumber,
			&row.Boundary,
			&row.StartedAtNs,
			&row.EndedAtNs,
			&row.DurationNs,
		); err != nil {
			return wrapChildScanError(ctx, id, "message_activity_rounds", err)
		}
		set := ensureActivityRows(out, row.MessageID)
		set.rounds = append(set.rounds, row)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("get conversation %s message_activity_rounds: %w", id, err)
	}
	return nil
}

func loadEntryRows(
	ctx context.Context,
	q sqlx.QueryerContext,
	id convdomain.ConversationID,
	out map[string]*messageActivityRowSet,
) error {
	rows, err := q.QueryContext(ctx,
		`SELECT e.message_id, e.position, e.entry_id, e.kind, e.placement,
		        e.round_number, e.range_source, e.range_start, e.range_end,
		        e.started_at_ns, e.ended_at_ns, e.duration_ns,
		        e.metadata_kind, e.metadata_label, e.metadata_icon, e.metadata_group,
		        e.tool_call_id
		   FROM message_activity_entries e
		   JOIN messages m ON m.id = e.message_id
		  WHERE m.conversation_id = ?
		  ORDER BY e.message_id, e.position`,
		string(id),
	)
	if err != nil {
		return fmt.Errorf("get conversation %s message_activity_entries: %w", id, err)
	}
	defer rows.Close()
	for rows.Next() {
		var row messageActivityEntryRow
		if err := rows.Scan(
			&row.MessageID,
			&row.Position,
			&row.EntryID,
			&row.Kind,
			&row.Placement,
			&row.RoundNumber,
			&row.RangeSource,
			&row.RangeStart,
			&row.RangeEnd,
			&row.StartedAtNs,
			&row.EndedAtNs,
			&row.DurationNs,
			&row.MetadataKind,
			&row.MetadataLabel,
			&row.MetadataIcon,
			&row.MetadataGroup,
			&row.ToolCallID,
		); err != nil {
			return wrapChildScanError(ctx, id, "message_activity_entries", err)
		}
		set := ensureActivityRows(out, row.MessageID)
		set.entries = append(set.entries, row)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("get conversation %s message_activity_entries: %w", id, err)
	}
	return nil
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

func wrapChildScanError(
	ctx context.Context,
	id convdomain.ConversationID,
	table string,
	err error,
) error {
	if ctx.Err() != nil {
		return fmt.Errorf("get conversation %s %s: %w", id, table, ctx.Err())
	}
	return fmt.Errorf("get conversation %s: %w: scan %s: %w", id, ErrCorruptData, table, err)
}

type toolCallKey struct {
	MessageID string
	Position  int64
}

type activityRoundKey struct {
	MessageID   string
	RoundNumber int64
}

type activityEntryKey struct {
	MessageID string
	Position  int64
}

type childRowRef struct {
	RowID     int64  `db:"row_id"`
	MessageID string `db:"message_id"`
	KeyValue  int64  `db:"key_value"`
}

// syncMessageChildren upserts changed tool-call and activity child rows for
// the messages in one conversation scope and prunes stale rows.
func syncMessageChildren(
	ctx context.Context,
	tx *sqlx.Tx,
	conversationID convdomain.ConversationID,
	messages []convdomain.Message,
) error {
	var toolRows []messageToolCallRow
	var roundRows []messageActivityRoundRow
	var entryRows []messageActivityEntryRow
	toolDesired := make(map[toolCallKey]struct{})
	roundDesired := make(map[activityRoundKey]struct{})
	entryDesired := make(map[activityEntryKey]struct{})

	for _, m := range messages {
		id := string(m.ID())
		calls := m.ToolCalls()
		if len(calls) > 0 {
			rows, err := buildToolCallRows(id, calls)
			if err != nil {
				return fmt.Errorf("message %s: %w", id, err)
			}
			toolRows = append(toolRows, rows...)
			for _, row := range rows {
				toolDesired[toolCallKey{MessageID: id, Position: row.Position}] = struct{}{}
			}
		}
		activity := m.Activity()
		if activity == nil {
			continue
		}
		_, rounds, entries, err := buildActivityRows(id, activity)
		if err != nil {
			return fmt.Errorf("message %s: %w", id, err)
		}
		roundRows = append(roundRows, rounds...)
		for _, row := range rounds {
			roundDesired[activityRoundKey{MessageID: id, RoundNumber: row.RoundNumber}] = struct{}{}
		}
		entryRows = append(entryRows, entries...)
		for _, row := range entries {
			entryDesired[activityEntryKey{MessageID: id, Position: row.Position}] = struct{}{}
		}
	}

	if err := pruneChildRows(ctx, tx, conversationID,
		"message_activity_entries", "position", childDeleteBatchSize,
		func(ref childRowRef) bool {
			_, ok := entryDesired[activityEntryKey{MessageID: ref.MessageID, Position: ref.KeyValue}]
			return !ok
		},
	); err != nil {
		return err
	}
	if err := pruneChildRows(ctx, tx, conversationID,
		"message_activity_rounds", "round_number", childDeleteBatchSize,
		func(ref childRowRef) bool {
			_, ok := roundDesired[activityRoundKey{MessageID: ref.MessageID, RoundNumber: ref.KeyValue}]
			return !ok
		},
	); err != nil {
		return err
	}
	if err := pruneChildRows(ctx, tx, conversationID,
		"message_tool_calls", "position", childDeleteBatchSize,
		func(ref childRowRef) bool {
			_, ok := toolDesired[toolCallKey{MessageID: ref.MessageID, Position: ref.KeyValue}]
			return !ok
		},
	); err != nil {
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

func pruneChildRows(
	ctx context.Context,
	tx *sqlx.Tx,
	conversationID convdomain.ConversationID,
	table string,
	keyColumn string,
	batchSize int,
	isStale func(childRowRef) bool,
) error {
	query := fmt.Sprintf(
		`SELECT c.rowid AS row_id, c.message_id AS message_id, c.%s AS key_value
		   FROM %s c
		   JOIN messages m ON m.id = c.message_id
		  WHERE m.conversation_id = ?`,
		keyColumn,
		table,
	)
	var existing []childRowRef
	if err := sqlx.SelectContext(ctx, tx, &existing, query, string(conversationID)); err != nil {
		return fmt.Errorf("load %s keys: %w", table, err)
	}
	stale := make([]int64, 0)
	for _, ref := range existing {
		if isStale(ref) {
			stale = append(stale, ref.RowID)
		}
	}
	deleteQuery := fmt.Sprintf(`DELETE FROM %s WHERE rowid IN (?)`, table)
	for start := 0; start < len(stale); start += batchSize {
		batch := stale[start:min(start+batchSize, len(stale))]
		q, args, err := sqlx.In(deleteQuery, batch)
		if err != nil {
			return fmt.Errorf("build delete stale %s: %w", table, err)
		}
		if _, err := tx.ExecContext(ctx, tx.Rebind(q), args...); err != nil {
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
