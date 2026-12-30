package sqlite

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
)

var _ convports.DialogueRepository = (*DialogueRepository)(nil)

// DialogueRepository persists the single dialogue and serves its read models.
type DialogueRepository struct {
	db *DB
}

// NewDialogueRepository creates a repository over the shared database.
func NewDialogueRepository(db *DB) *DialogueRepository {
	return &DialogueRepository{db: db}
}

type messageRow struct {
	Seq             int64          `db:"seq"`
	ID              string         `db:"id"`
	Role            string         `db:"role"`
	Content         string         `db:"content"`
	Status          string         `db:"status"`
	CreatedAt       int64          `db:"created_at"`
	UpdatedAt       int64          `db:"updated_at"`
	Reasoning       sql.NullString `db:"reasoning"`
	ActivityVersion sql.NullInt64  `db:"activity_version"`
}

const (
	selectMessageColumns = `SELECT seq, id, role, content, status, created_at, updated_at, reasoning, activity_version FROM messages`
	historyNewestSQL     = selectMessageColumns + ` ORDER BY seq DESC LIMIT ?`
	historyOlderSQL      = selectMessageColumns + ` WHERE seq < ? ORDER BY seq DESC LIMIT ?`
	historyNewerSQL      = selectMessageColumns + ` WHERE seq > ? ORDER BY seq ASC LIMIT ?`
	activeReplyStatusSQL = `SELECT status FROM messages WHERE id = ? AND role = 'assistant'`
	updateActiveReplySQL = `UPDATE messages
		    SET content = ?, reasoning = ?, status = ?, updated_at = ?, activity_version = ?
		  WHERE id = ? AND role = 'assistant' AND status IN ('pending', 'streaming')`
)

type preparedMessage struct {
	id              string
	role            string
	content         string
	status          string
	createdAt       int64
	updatedAt       int64
	reasoning       sql.NullString
	activityVersion sql.NullInt64
	toolCalls       []convdomain.ToolCallRecord
	activity        *convdomain.ActivityIndex
}

// BeginTurn atomically inserts the completed user message batch and the
// pending/streaming reply placeholder. Nothing is written when validation
// fails, a write fails, or another assistant reply is active.
func (r *DialogueRepository) BeginTurn(ctx context.Context, turn convdomain.Turn) error {
	prepared, err := prepareTurn(turn)
	if err != nil {
		return fmt.Errorf("sqlite: begin turn: %w", err)
	}
	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: begin turn: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := requireNoActiveReply(ctx, tx); err != nil {
		return fmt.Errorf("sqlite: begin turn: %w", err)
	}

	for _, msg := range prepared {
		if err := insertMessage(ctx, tx, msg); err != nil {
			return fmt.Errorf("sqlite: begin turn: %w", err)
		}
	}
	reply := prepared[len(prepared)-1]
	if err := syncMessageChildrenForReply(ctx, tx, reply.id, reply.toolCalls, reply.activity); err != nil {
		return fmt.Errorf("sqlite: begin turn: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: begin turn: commit: %w", err)
	}
	return nil
}

// AppendUserMessages atomically inserts completed user messages in input order.
// Nothing is written when validation fails, a write fails, or an assistant
// reply is active.
func (r *DialogueRepository) AppendUserMessages(ctx context.Context, messages []convdomain.Message) error {
	prepared, err := prepareUserMessages(messages)
	if err != nil {
		return fmt.Errorf("sqlite: append user messages: %w", err)
	}
	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: append user messages: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := requireNoActiveReply(ctx, tx); err != nil {
		return fmt.Errorf("sqlite: append user messages: %w", err)
	}
	for _, msg := range prepared {
		if err := insertMessage(ctx, tx, msg); err != nil {
			return fmt.Errorf("sqlite: append user messages: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: append user messages: commit: %w", err)
	}
	return nil
}

func requireNoActiveReply(ctx context.Context, tx *sqlx.Tx) error {
	var activeID string
	err := tx.GetContext(ctx, &activeID,
		`SELECT id FROM messages WHERE role = 'assistant' AND status IN ('pending', 'streaming') LIMIT 1`,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return convdomain.ErrGenerationInProgress
}

func prepareTurn(turn convdomain.Turn) ([]preparedMessage, error) {
	if len(turn.UserMessages) == 0 {
		return nil, fmt.Errorf("%w: no user messages", convdomain.ErrEmptyMessage)
	}
	replyID := turn.Reply.ID()
	if err := replyID.Validate(); err != nil {
		return nil, err
	}
	replyStatus := turn.Reply.Status()
	if replyStatus != convdomain.MessagePending && replyStatus != convdomain.MessageStreaming {
		return nil, fmt.Errorf(
			"%w: reply %s in state %q, expected pending or streaming",
			convdomain.ErrInvalidMessageState,
			replyID,
			replyStatus,
		)
	}
	if turn.Reply.Stats() != nil {
		return nil, fmt.Errorf(
			"%w: stats are only allowed on terminal assistant messages",
			convdomain.ErrInvalidReplyStats,
		)
	}
	replyMessage := turn.Reply.Message()
	if replyMessage.Role() != convdomain.RoleAssistant {
		return nil, fmt.Errorf("%w: reply %s is not an assistant message", convdomain.ErrInvalidMessageState, replyID)
	}
	if err := validateMessageTimes(replyMessage.CreatedAt(), replyMessage.UpdatedAt()); err != nil {
		return nil, fmt.Errorf("reply %s: %w", replyID, err)
	}
	replyActivity := turn.Reply.Activity()
	replyVersion, err := activityVersionNull(replyActivity)
	if err != nil {
		return nil, fmt.Errorf("reply %s activity: %w", replyID, err)
	}
	reply := preparedMessage{
		id:              string(replyID),
		role:            string(replyMessage.Role()),
		content:         replyMessage.Text(),
		status:          string(replyStatus),
		createdAt:       replyMessage.CreatedAt().UnixMilli(),
		updatedAt:       replyMessage.UpdatedAt().UnixMilli(),
		reasoning:       nullableString(replyMessage.Reasoning()),
		activityVersion: replyVersion,
		toolCalls:       replyMessage.ToolCalls(),
		activity:        replyActivity,
	}

	users, err := prepareUserMessages(turn.UserMessages, reply.id)
	if err != nil {
		return nil, err
	}
	return append(users, reply), nil
}

func prepareUserMessages(messages []convdomain.Message, reserved ...string) ([]preparedMessage, error) {
	if len(messages) == 0 {
		return nil, fmt.Errorf("%w: no user messages", convdomain.ErrEmptyMessage)
	}
	seen := make(map[string]struct{}, len(messages)+len(reserved))
	for _, id := range reserved {
		seen[id] = struct{}{}
	}
	out := make([]preparedMessage, 0, len(messages))
	for _, msg := range messages {
		id := msg.ID()
		if err := id.Validate(); err != nil {
			return nil, err
		}
		key := string(id)
		if _, duplicate := seen[key]; duplicate {
			return nil, fmt.Errorf("duplicate message id %s", id)
		}
		seen[key] = struct{}{}
		if msg.Role() != convdomain.RoleUser {
			return nil, fmt.Errorf("%w: user message %s role %q, expected user", convdomain.ErrInvalidMessageState, id, msg.Role())
		}
		if msg.Status() != convdomain.MessageCompleted {
			return nil, fmt.Errorf("%w: user message %s status %q, expected completed", convdomain.ErrInvalidMessageState, id, msg.Status())
		}
		if strings.TrimSpace(msg.Text()) == "" {
			return nil, fmt.Errorf("%w: user message %s text is empty", convdomain.ErrEmptyMessage, id)
		}
		if msg.Stats() != nil || msg.Reasoning() != "" || len(msg.ToolCalls()) > 0 || msg.Activity() != nil {
			return nil, fmt.Errorf(
				"%w: user message %s carries assistant artifacts",
				convdomain.ErrInvalidMessageArtifacts,
				id,
			)
		}
		if err := validateMessageTimes(msg.CreatedAt(), msg.UpdatedAt()); err != nil {
			return nil, fmt.Errorf("user message %s: %w", id, err)
		}
		out = append(out, preparedMessage{
			id:        key,
			role:      string(msg.Role()),
			content:   msg.Text(),
			status:    string(msg.Status()),
			createdAt: msg.CreatedAt().UnixMilli(),
			updatedAt: msg.UpdatedAt().UnixMilli(),
		})
	}
	return out, nil
}

func validateMessageTimes(createdAt, updatedAt time.Time) error {
	if updatedAt.Before(createdAt) {
		return errors.New("updated_at before created_at")
	}
	return nil
}

func nullableString(value string) sql.NullString {
	if value == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: value, Valid: true}
}

func insertMessage(ctx context.Context, tx *sqlx.Tx, msg preparedMessage) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO messages (
		     id, role, content, status, created_at, updated_at, reasoning, activity_version
		 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		msg.id,
		msg.role,
		msg.content,
		msg.status,
		msg.createdAt,
		msg.updatedAt,
		msg.reasoning,
		msg.activityVersion,
	); err != nil {
		return fmt.Errorf("insert message %s: %w", msg.id, err)
	}
	return nil
}

// CheckpointReply atomically persists the active reply's mutable state without
// touching history or stats. A missing or terminal reply is ErrStaleReply.
func (r *DialogueRepository) CheckpointReply(ctx context.Context, reply convdomain.Reply) error {
	id := reply.ID()
	if err := id.Validate(); err != nil {
		return fmt.Errorf("sqlite: checkpoint reply: %w", err)
	}
	status := reply.Status()
	if status != convdomain.MessagePending && status != convdomain.MessageStreaming {
		return fmt.Errorf("sqlite: checkpoint reply %s: %w", id, convports.ErrStaleReply)
	}
	if reply.Stats() != nil {
		return fmt.Errorf(
			"sqlite: checkpoint reply %s: %w: stats are only allowed on terminal replies",
			id,
			convdomain.ErrInvalidReplyStats,
		)
	}
	msg := reply.Message()
	if err := validateMessageTimes(msg.CreatedAt(), msg.UpdatedAt()); err != nil {
		return fmt.Errorf("sqlite: checkpoint reply %s: %w", id, err)
	}
	activity := reply.Activity()
	activityVersion, err := activityVersionNull(activity)
	if err != nil {
		return fmt.Errorf("sqlite: checkpoint reply %s activity: %w", id, err)
	}

	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: checkpoint reply %s: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := requireActiveReply(ctx, tx, string(id)); err != nil {
		return fmt.Errorf("sqlite: checkpoint reply %s: %w", id, err)
	}
	result, err := tx.ExecContext(ctx, updateActiveReplySQL,
		msg.Text(),
		nullableString(msg.Reasoning()),
		string(status),
		msg.UpdatedAt().UnixMilli(),
		activityVersion,
		string(id),
	)
	if err != nil {
		return fmt.Errorf("sqlite: checkpoint reply %s: %w", id, err)
	}
	if err := requireSingleRow(result, id, convports.ErrStaleReply); err != nil {
		return fmt.Errorf("sqlite: checkpoint reply %s: %w", id, err)
	}
	if err := syncMessageChildrenForReply(ctx, tx, string(id), msg.ToolCalls(), activity); err != nil {
		return fmt.Errorf("sqlite: checkpoint reply %s: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: checkpoint reply %s: commit: %w", id, err)
	}
	return nil
}

// FinalizeReply atomically persists the terminal reply state and its stats
// snapshot. It applies only to the named active reply; a stale, missing or
// already-terminal reply is ErrStaleReply.
func (r *DialogueRepository) FinalizeReply(ctx context.Context, reply convdomain.Reply) error {
	id := reply.ID()
	if err := id.Validate(); err != nil {
		return fmt.Errorf("sqlite: finalize reply: %w", err)
	}
	status := reply.Status()
	switch status {
	case convdomain.MessageCompleted, convdomain.MessageFailed, convdomain.MessageCancelled:
	default:
		return fmt.Errorf(
			"%w: reply %s status %q is not terminal",
			convdomain.ErrInvalidMessageState,
			id,
			status,
		)
	}
	msg := reply.Message()
	if err := validateMessageTimes(msg.CreatedAt(), msg.UpdatedAt()); err != nil {
		return fmt.Errorf("sqlite: finalize reply %s: %w", id, err)
	}
	stats := reply.Stats()
	if stats != nil {
		if err := stats.Validate(); err != nil {
			return fmt.Errorf("sqlite: finalize reply %s: %w", id, err)
		}
	}
	activity := reply.Activity()
	activityVersion, err := activityVersionNull(activity)
	if err != nil {
		return fmt.Errorf("sqlite: finalize reply %s activity: %w", id, err)
	}
	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: finalize reply %s: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := requireActiveReply(ctx, tx, string(id)); err != nil {
		return fmt.Errorf("sqlite: finalize reply %s: %w", id, err)
	}
	result, err := tx.ExecContext(ctx, updateActiveReplySQL,
		msg.Text(),
		nullableString(msg.Reasoning()),
		string(status),
		msg.UpdatedAt().UnixMilli(),
		activityVersion,
		string(id),
	)
	if err != nil {
		return fmt.Errorf("sqlite: finalize reply %s: %w", id, err)
	}
	if err := requireSingleRow(result, id, convports.ErrStaleReply); err != nil {
		return fmt.Errorf("sqlite: finalize reply %s: %w", id, err)
	}
	if err := syncMessageChildrenForReply(ctx, tx, string(id), msg.ToolCalls(), activity); err != nil {
		return fmt.Errorf("sqlite: finalize reply %s: %w", id, err)
	}
	if err := saveMessageStats(ctx, tx, string(id), stats); err != nil {
		return fmt.Errorf("sqlite: finalize reply %s: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: finalize reply %s: commit: %w", id, err)
	}
	return nil
}

func requireActiveReply(ctx context.Context, tx *sqlx.Tx, id string) error {
	var status string
	err := tx.GetContext(ctx, &status, activeReplyStatusSQL, id)
	if errors.Is(err, sql.ErrNoRows) {
		return convports.ErrStaleReply
	}
	if err != nil {
		return err
	}
	if status != string(convdomain.MessagePending) && status != string(convdomain.MessageStreaming) {
		return convports.ErrStaleReply
	}
	return nil
}

func requireSingleRow(result sql.Result, id convdomain.MessageID, sentinel error) error {
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("reply %s rows affected: %w", id, err)
	}
	if affected != 1 {
		return sentinel
	}
	return nil
}

// RecoverInterrupted marks every pending/streaming assistant reply failed at
// now, removes any stats, closes open activity rounds/actions and fails running
// tool calls in one transaction.
func (r *DialogueRepository) RecoverInterrupted(ctx context.Context, now time.Time) error {
	nowMs := now.UTC().UnixMilli()
	nowNs := now.UTC().UnixNano()
	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: recover interrupted: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var active []struct {
		ID string `db:"id"`
	}
	if err := sqlx.SelectContext(ctx, tx, &active,
		`SELECT id FROM messages WHERE role = 'assistant' AND status IN ('pending', 'streaming') ORDER BY seq`,
	); err != nil {
		return fmt.Errorf("sqlite: recover interrupted: %w", err)
	}
	if len(active) == 0 {
		return nil
	}
	for _, row := range active {
		if _, err := tx.ExecContext(ctx,
			`UPDATE message_activity_entries
			    SET ended_at_ns = CASE
			            WHEN started_at_ns IS NOT NULL AND started_at_ns > ? THEN started_at_ns
			            ELSE ?
			        END,
			        duration_ns = CASE
			            WHEN started_at_ns IS NOT NULL THEN
			                (CASE WHEN started_at_ns > ? THEN started_at_ns ELSE ? END) - started_at_ns
			            ELSE duration_ns
			        END
			  WHERE message_id = ?
			    AND kind = 'action'
			    AND ended_at_ns IS NULL
			    AND EXISTS (
			            SELECT 1 FROM message_tool_calls tc
			             WHERE tc.message_id = message_activity_entries.message_id
			               AND tc.id = message_activity_entries.tool_call_id
			               AND tc.status = 'running'
			        )`,
			nowNs, nowNs, nowNs, nowNs, row.ID,
		); err != nil {
			return fmt.Errorf("sqlite: recover interrupted activity entries %s: %w", row.ID, err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE message_activity_rounds
			    SET boundary = 'failed',
			        ended_at_ns = CASE
			            WHEN started_at_ns IS NOT NULL AND started_at_ns > ? THEN started_at_ns
			            ELSE ?
			        END,
			        duration_ns = CASE
			            WHEN started_at_ns IS NOT NULL THEN
			                (CASE WHEN started_at_ns > ? THEN started_at_ns ELSE ? END) - started_at_ns
			            ELSE duration_ns
			        END
			  WHERE message_id = ? AND boundary = 'open'`,
			nowNs, nowNs, nowNs, nowNs, row.ID,
		); err != nil {
			return fmt.Errorf("sqlite: recover interrupted activity rounds %s: %w", row.ID, err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE message_tool_calls
			    SET status = 'failed', is_error = 1
			  WHERE message_id = ? AND status = 'running'`,
			row.ID,
		); err != nil {
			return fmt.Errorf("sqlite: recover interrupted tool calls %s: %w", row.ID, err)
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM message_stats WHERE message_id = ?`, row.ID,
		); err != nil {
			return fmt.Errorf("sqlite: recover interrupted stats %s: %w", row.ID, err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE messages
			    SET status = 'failed', updated_at = ?
			  WHERE id = ? AND role = 'assistant' AND status IN ('pending', 'streaming')`,
			nowMs, row.ID,
		); err != nil {
			return fmt.Errorf("sqlite: recover interrupted message %s: %w", row.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: recover interrupted: commit: %w", err)
	}
	return nil
}

// ReadHistory returns one keyset page by sequence; messages are chronological
// ascending inside the page.
func (r *DialogueRepository) ReadHistory(ctx context.Context, query convports.HistoryPageQuery) (convports.HistoryPage, error) {
	normalized, err := convports.NormalizeHistoryPageQuery(query.Cursor, query.Direction, query.Limit)
	if err != nil {
		return convports.HistoryPage{}, fmt.Errorf("sqlite: read history: %w", err)
	}
	tx, err := r.db.sql.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return convports.HistoryPage{}, fmt.Errorf("sqlite: read history: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	page, err := readHistoryTx(ctx, tx, normalized)
	if err != nil {
		return convports.HistoryPage{}, err
	}
	if err := tx.Commit(); err != nil {
		return convports.HistoryPage{}, fmt.Errorf("sqlite: read history: commit: %w", err)
	}
	return page, nil
}

func readHistoryTx(
	ctx context.Context,
	tx *sqlx.Tx,
	query convports.HistoryPageQuery,
) (convports.HistoryPage, error) {
	rows, err := loadHistoryRows(ctx, tx, query)
	if err != nil {
		return convports.HistoryPage{}, err
	}
	messages, err := restoreMessagesForRows(ctx, tx, rows)
	if err != nil {
		return convports.HistoryPage{}, err
	}
	out := convports.HistoryPage{
		Messages: make([]convports.HistoryMessage, 0, len(rows)),
	}
	for i, row := range rows {
		out.Messages = append(out.Messages, convports.HistoryMessage{
			Seq:     row.Seq,
			Message: messages[i],
		})
	}
	if len(rows) > 0 {
		older, err := seqExists(ctx, tx, `SELECT EXISTS(SELECT 1 FROM messages WHERE seq < ?)`, rows[0].Seq)
		if err != nil {
			return convports.HistoryPage{}, fmt.Errorf("sqlite: read history older cursor: %w", err)
		}
		newer, err := seqExists(ctx, tx, `SELECT EXISTS(SELECT 1 FROM messages WHERE seq > ?)`, rows[len(rows)-1].Seq)
		if err != nil {
			return convports.HistoryPage{}, fmt.Errorf("sqlite: read history newer cursor: %w", err)
		}
		if older {
			out.OlderCursor = encodeSeqCursor(rows[0].Seq)
		}
		if newer {
			out.NewerCursor = encodeSeqCursor(rows[len(rows)-1].Seq)
		}
	}
	return out, nil
}

func loadHistoryRows(
	ctx context.Context,
	tx *sqlx.Tx,
	query convports.HistoryPageQuery,
) ([]messageRow, error) {
	var rows []messageRow
	switch {
	case query.Cursor == "":
		if err := sqlx.SelectContext(ctx, tx, &rows, historyNewestSQL, query.Limit); err != nil {
			return nil, fmt.Errorf("sqlite: read history: %w", err)
		}
		reverseMessageRows(rows)
	case query.Direction == convports.PageNewer:
		seq, err := decodeSeqCursor(query.Cursor)
		if err != nil {
			return nil, fmt.Errorf("sqlite: read history: %w", err)
		}
		if err := sqlx.SelectContext(ctx, tx, &rows, historyNewerSQL, seq, query.Limit); err != nil {
			return nil, fmt.Errorf("sqlite: read history: %w", err)
		}
	default:
		seq, err := decodeSeqCursor(query.Cursor)
		if err != nil {
			return nil, fmt.Errorf("sqlite: read history: %w", err)
		}
		if err := sqlx.SelectContext(ctx, tx, &rows, historyOlderSQL, seq, query.Limit); err != nil {
			return nil, fmt.Errorf("sqlite: read history: %w", err)
		}
		reverseMessageRows(rows)
	}
	if rows == nil {
		rows = []messageRow{}
	}
	return rows, nil
}

func reverseMessageRows(rows []messageRow) {
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
}

func seqExists(ctx context.Context, q sqlx.QueryerContext, query string, seq int64) (bool, error) {
	var exists int
	if err := sqlx.GetContext(ctx, q, &exists, query, seq); err != nil {
		return false, err
	}
	return exists != 0, nil
}

func restoreMessagesForRows(
	ctx context.Context,
	q sqlx.QueryerContext,
	rows []messageRow,
) ([]convdomain.Message, error) {
	if len(rows) == 0 {
		return []convdomain.Message{}, nil
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	statsByID, err := loadMessageStatsByIDs(ctx, q, ids)
	if err != nil {
		return nil, fmt.Errorf("sqlite: read history: %w", err)
	}
	children, err := loadMessageChildrenByIDs(ctx, q, ids)
	if err != nil {
		return nil, fmt.Errorf("sqlite: read history: %w", err)
	}
	messages := make([]convdomain.Message, 0, len(rows))
	for _, row := range rows {
		var activityRows *messageActivityRowSet
		if children != nil {
			activityRows = children.activity[row.ID]
		}
		var toolRows []messageToolCallRow
		if children != nil {
			toolRows = children.toolCalls[row.ID]
		}
		msg, err := restoreMessage(row, statsByID[row.ID], toolRows, activityRows)
		if err != nil {
			return nil, fmt.Errorf("sqlite: read history: %w: message %s: %w", ErrCorruptData, row.ID, err)
		}
		messages = append(messages, msg)
	}
	return messages, nil
}

func restoreMessage(
	m messageRow,
	stats *convdomain.ReplyStats,
	toolRows []messageToolCallRow,
	activityRows *messageActivityRowSet,
) (convdomain.Message, error) {
	role, err := parseRole(m.Role)
	if err != nil {
		return convdomain.Message{}, err
	}
	status, err := parseStatus(m.Status)
	if err != nil {
		return convdomain.Message{}, err
	}
	createdAt := time.UnixMilli(m.CreatedAt).UTC()
	updatedAt := time.UnixMilli(m.UpdatedAt).UTC()
	if updatedAt.Before(createdAt) {
		return convdomain.Message{}, errors.New("updated_at before created_at")
	}
	artifacts := convdomain.RestoredArtifacts{Reasoning: m.Reasoning.String}
	if len(toolRows) > 0 {
		calls := make([]convdomain.ToolCallRecord, 0, len(toolRows))
		for i, row := range toolRows {
			if row.Position != int64(i) {
				return convdomain.Message{}, fmt.Errorf(
					"tool call %s position %d is out of sequence",
					row.ID,
					row.Position,
				)
			}
			call, err := restoreToolCallRow(row)
			if err != nil {
				return convdomain.Message{}, fmt.Errorf("tool call %s: %w", row.ID, err)
			}
			calls = append(calls, call)
		}
		artifacts.ToolCalls = calls
	}
	hasActivityRows := activityRows != nil && (len(activityRows.rounds) > 0 || len(activityRows.entries) > 0)
	if m.ActivityVersion.Valid {
		version := m.ActivityVersion.Int64
		if version < 1 {
			return convdomain.Message{}, fmt.Errorf("invalid activity version %d", version)
		}
		if version != int64(convdomain.ActivityIndexVersion) {
			artifacts.Activity = &convdomain.ActivityIndex{
				Version: int(version),
				Entries: []convdomain.ActivityEntry{{
					ID:        "generic",
					Kind:      convdomain.ActivityKindGeneric,
					Placement: convdomain.ActivityPlacementUnknown,
				}},
				Rounds: []convdomain.ActivityRound{},
			}
		} else {
			rounds := make([]convdomain.ActivityRound, 0)
			entries := make([]convdomain.ActivityEntry, 0)
			if activityRows != nil {
				rounds = make([]convdomain.ActivityRound, 0, len(activityRows.rounds))
				for _, row := range activityRows.rounds {
					round, err := restoreActivityRoundRow(row)
					if err != nil {
						return convdomain.Message{}, fmt.Errorf("activity round %d: %w", row.RoundNumber, err)
					}
					rounds = append(rounds, round)
				}
				entries = make([]convdomain.ActivityEntry, 0, len(activityRows.entries))
				for i, row := range activityRows.entries {
					if row.Position != int64(i) {
						return convdomain.Message{}, fmt.Errorf(
							"activity entry %s position %d is out of sequence",
							row.EntryID,
							row.Position,
						)
					}
					entry, err := restoreActivityEntryRow(row)
					if err != nil {
						return convdomain.Message{}, fmt.Errorf("activity entry %s: %w", row.EntryID, err)
					}
					entries = append(entries, entry)
				}
			}
			artifacts.Activity = &convdomain.ActivityIndex{
				Version: int(version),
				Entries: entries,
				Rounds:  rounds,
			}
		}
	} else if hasActivityRows {
		return convdomain.Message{}, errors.New("activity rows without activity_version")
	}
	msg, err := convdomain.RestoreMessage(
		convdomain.MessageID(m.ID),
		role,
		m.Content,
		status,
		createdAt,
		updatedAt,
		artifacts,
		stats,
	)
	if err != nil {
		return convdomain.Message{}, err
	}
	return msg, nil
}

func parseRole(s string) (convdomain.Role, error) {
	role := convdomain.Role(s)
	switch role {
	case convdomain.RoleUser, convdomain.RoleAssistant, convdomain.RoleSystem:
		return role, nil
	default:
		return "", fmt.Errorf("unknown role %q", s)
	}
}

func parseStatus(s string) (convdomain.MessageStatus, error) {
	status := convdomain.MessageStatus(s)
	switch status {
	case convdomain.MessagePending,
		convdomain.MessageStreaming,
		convdomain.MessageCompleted,
		convdomain.MessageFailed,
		convdomain.MessageCancelled:
		return status, nil
	default:
		return "", fmt.Errorf("unknown status %q", s)
	}
}

const (
	contextSelectBase = `SELECT seq, role, content, reasoning FROM messages
	                      WHERE role IN ('user', 'assistant') AND status = 'completed'`
	contextNewestSQL = contextSelectBase + ` ORDER BY seq DESC`
	contextBeforeSQL = contextSelectBase + ` AND seq < ? ORDER BY seq DESC`
)

type contextRow struct {
	Seq       int64          `db:"seq"`
	Role      string         `db:"role"`
	Content   string         `db:"content"`
	Reasoning sql.NullString `db:"reasoning"`
}

// ContextGroups returns one bounded backward page of whole LLM context groups,
// newest group first. Only completed user/assistant content and reasoning are
// read; artifacts and stats are never touched.
func (r *DialogueRepository) ContextGroups(ctx context.Context, query convports.ContextQuery) (convports.ContextPage, error) {
	limit := query.Limit
	if limit <= 0 {
		limit = convports.DefaultContextGroupLimit
	}
	sqlText := contextNewestSQL
	var args []any
	if query.BeforeSeq != 0 {
		sqlText = contextBeforeSQL
		args = append(args, query.BeforeSeq)
	}
	rows, err := r.db.sql.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return convports.ContextPage{}, fmt.Errorf("sqlite: context groups: %w", err)
	}
	defer rows.Close()

	groupsRev := make([]convports.ContextGroup, 0, limit)
	current := make([]contextRow, 0)
	youngerRole := convdomain.Role("")
	hasMore := false
	for rows.Next() {
		var row contextRow
		if err := rows.Scan(&row.Seq, &row.Role, &row.Content, &row.Reasoning); err != nil {
			if ctx.Err() != nil {
				return convports.ContextPage{}, fmt.Errorf("sqlite: context groups: %w", ctx.Err())
			}
			return convports.ContextPage{}, fmt.Errorf("sqlite: context groups: %w: scan row: %w", ErrCorruptData, err)
		}
		role := convdomain.Role(row.Role)
		if len(current) > 0 && role == convdomain.RoleAssistant && youngerRole == convdomain.RoleUser {
			groupsRev = append(groupsRev, buildContextGroup(current, query.PreserveThinking))
			if len(groupsRev) == limit {
				hasMore = true
				break
			}
			current = current[:0]
		}
		current = append(current, row)
		youngerRole = role
	}
	if err := rows.Err(); err != nil {
		if ctx.Err() != nil {
			return convports.ContextPage{}, fmt.Errorf("sqlite: context groups: %w", ctx.Err())
		}
		return convports.ContextPage{}, fmt.Errorf("sqlite: context groups: %w", err)
	}
	if !hasMore && len(current) > 0 {
		if len(groupsRev) >= limit {
			hasMore = true
		} else {
			groupsRev = append(groupsRev, buildContextGroup(current, query.PreserveThinking))
		}
	}
	if err := rows.Close(); err != nil {
		return convports.ContextPage{}, fmt.Errorf("sqlite: context groups: close: %w", err)
	}
	return convports.ContextPage{Groups: groupsRev, HasMore: hasMore}, nil
}

func buildContextGroup(rows []contextRow, preserveThinking bool) convports.ContextGroup {
	group := convports.ContextGroup{
		Seq:      rows[len(rows)-1].Seq,
		Messages: make([]convports.ContextMessage, 0, len(rows)),
	}
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		msg := convports.ContextMessage{
			Role: convdomain.Role(row.Role),
			Text: row.Content,
		}
		if preserveThinking && msg.Role == convdomain.RoleAssistant {
			msg.Reasoning = row.Reasoning.String
		}
		group.Messages = append(group.Messages, msg)
	}
	return group
}

// ReadTail returns up to the last limit raw messages in chronological order
// using a single SQL tail query.
func (r *DialogueRepository) ReadTail(ctx context.Context, limit int) ([]convports.RecentMessage, error) {
	out := make([]convports.RecentMessage, 0)
	if limit <= 0 {
		return out, nil
	}
	rows, err := r.db.sql.QueryContext(ctx,
		`SELECT role, content FROM messages ORDER BY seq DESC LIMIT ?`, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("sqlite: read tail: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var msg convports.RecentMessage
		if err := rows.Scan(&msg.Role, &msg.Text); err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("sqlite: read tail: %w", ctx.Err())
			}
			return nil, fmt.Errorf("sqlite: read tail: %w: scan row: %w", ErrCorruptData, err)
		}
		out = append(out, msg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: read tail: %w", err)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

const latestAssistantStatsSQL = `SELECT ms.message_id, ms.model, ms.profile_id, ms.context_window,
       ms.usage_known, ms.prompt_tokens, ms.completion_tokens, ms.total_tokens,
       ms.cached_prompt_tokens, ms.cache_write_tokens, ms.reasoning_tokens,
       ms.model_ms, ms.tool_ms, ms.decode_ms, ms.steps_json
  FROM messages m
  JOIN message_stats ms ON ms.message_id = m.id
 WHERE m.role = 'assistant'
 ORDER BY m.seq DESC
 LIMIT 1`

// LatestAssistantStats returns the stats snapshot of the newest assistant
// message that has one, or nil when none exists.
func (r *DialogueRepository) LatestAssistantStats(ctx context.Context) (*convdomain.ReplyStats, error) {
	var row messageStatsRow
	err := sqlx.GetContext(ctx, r.db.sql, &row, latestAssistantStatsSQL)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("sqlite: latest assistant stats: %w", err)
	}
	stats, err := restoreMessageStats(row)
	if err != nil {
		return nil, fmt.Errorf("sqlite: latest assistant stats: %w: %w", ErrCorruptData, err)
	}
	return stats, nil
}

type seqCursorPayload struct {
	Version int   `json:"v"`
	Seq     int64 `json:"seq"`
}

func encodeSeqCursor(seq int64) string {
	raw, _ := json.Marshal(seqCursorPayload{Version: 1, Seq: seq})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeSeqCursor(cursor string) (int64, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, fmt.Errorf("%w: malformed history cursor", convports.ErrInvalidCursor)
	}
	var payload seqCursorPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return 0, fmt.Errorf("%w: malformed history cursor", convports.ErrInvalidCursor)
	}
	if payload.Version != 1 || payload.Seq < 1 || encodeSeqCursor(payload.Seq) != cursor {
		return 0, fmt.Errorf("%w: malformed history cursor", convports.ErrInvalidCursor)
	}
	return payload.Seq, nil
}
