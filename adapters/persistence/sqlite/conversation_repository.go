package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
)

// ErrCorruptData marks a stored row that cannot be restored into a valid domain aggregate.
var ErrCorruptData = errors.New("corrupt data")

var _ convports.ConversationRepository = (*ConversationRepository)(nil)

// ConversationRepository persists conversations and their messages.
type ConversationRepository struct {
	db *DB
}

// NewConversationRepository creates a repository over the shared database.
func NewConversationRepository(db *DB) *ConversationRepository {
	return &ConversationRepository{db: db}
}

type conversationRow struct {
	ID        string `db:"id"`
	Title     string `db:"title"`
	CreatedAt int64  `db:"created_at"`
	UpdatedAt int64  `db:"updated_at"`
}

type messageRow struct {
	ID            string         `db:"id"`
	Position      int64          `db:"position"`
	Role          string         `db:"role"`
	Content       string         `db:"content"`
	Status        string         `db:"status"`
	CreatedAt     int64          `db:"created_at"`
	UpdatedAt     int64          `db:"updated_at"`
	Reasoning     sql.NullString `db:"reasoning"`
	ToolCallsJSON sql.NullString `db:"tool_calls_json"`
}

type summaryRow struct {
	ID        string `db:"id"`
	Title     string `db:"title"`
	UpdatedAt int64  `db:"updated_at"`
}

// Get loads a conversation aggregate and its messages in a single read snapshot.
func (r *ConversationRepository) Get(ctx context.Context, id convdomain.ConversationID) (*convdomain.Conversation, error) {
	tx, err := r.db.sql.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("sqlite: begin get conversation %s: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()

	conv, err := getConversation(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("sqlite: commit get conversation %s: %w", id, err)
	}
	return conv, nil
}

func getConversation(ctx context.Context, q sqlx.QueryerContext, id convdomain.ConversationID) (*convdomain.Conversation, error) {
	var row conversationRow
	err := sqlx.GetContext(ctx, q, &row,
		`SELECT id, title, created_at, updated_at FROM conversations WHERE id = ?`,
		string(id),
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("sqlite: get conversation %s: %w", id, convports.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("sqlite: get conversation %s: %w", id, err)
	}

	convCreatedAt := time.UnixMilli(row.CreatedAt).UTC()
	convUpdatedAt := time.UnixMilli(row.UpdatedAt).UTC()
	if convUpdatedAt.Before(convCreatedAt) {
		return nil, fmt.Errorf("sqlite: get conversation %s: %w: updated_at before created_at", id, ErrCorruptData)
	}

	messageRows, err := loadMessageRows(ctx, q, id)
	if err != nil {
		return nil, err
	}

	statsByMessage, err := loadMessageStats(ctx, q, id)
	if err != nil {
		return nil, fmt.Errorf("sqlite: %w", err)
	}

	messages := make([]convdomain.Message, 0, len(messageRows))
	for _, m := range messageRows {
		msg, err := restoreMessage(m, statsByMessage[m.ID])
		if err != nil {
			return nil, fmt.Errorf("sqlite: get conversation %s: %w: message %s: %w", id, ErrCorruptData, m.ID, err)
		}
		messages = append(messages, msg)
	}

	conv, err := convdomain.RestoreConversation(
		convdomain.ConversationID(row.ID),
		row.Title,
		convCreatedAt,
		convUpdatedAt,
		messages,
	)
	if err != nil {
		return nil, fmt.Errorf("sqlite: get conversation %s: %w: %w", id, ErrCorruptData, err)
	}
	return conv, nil
}

func loadMessageRows(
	ctx context.Context,
	q sqlx.QueryerContext,
	id convdomain.ConversationID,
) (messageRows []messageRow, retErr error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, position, role, content, status, created_at, updated_at, reasoning, tool_calls_json
		   FROM messages
		  WHERE conversation_id = ?
		  ORDER BY position`,
		string(id),
	)
	if err != nil {
		return nil, fmt.Errorf("sqlite: get conversation %s messages: %w", id, err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && retErr == nil {
			messageRows = nil
			retErr = fmt.Errorf("sqlite: get conversation %s messages: %w", id, closeErr)
		}
	}()

	messageRows = make([]messageRow, 0)
	for rows.Next() {
		var m messageRow
		if err := rows.Scan(&m.ID, &m.Position, &m.Role, &m.Content, &m.Status, &m.CreatedAt, &m.UpdatedAt, &m.Reasoning, &m.ToolCallsJSON); err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("sqlite: get conversation %s messages: %w", id, ctx.Err())
			}
			return nil, fmt.Errorf("sqlite: get conversation %s: %w: scan message: %w", id, ErrCorruptData, err)
		}
		messageRows = append(messageRows, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: get conversation %s messages: %w", id, err)
	}
	return messageRows, nil
}

func restoreMessage(m messageRow, stats *convdomain.ReplyStats) (convdomain.Message, error) {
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
	if m.ToolCallsJSON.Valid {
		calls, err := decodeToolCallsJSON(m.ToolCallsJSON.String)
		if err != nil {
			return convdomain.Message{}, err
		}
		artifacts.ToolCalls = calls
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

// Save upserts the conversation and its messages in one immediate transaction,
// removing message rows that are no longer part of the aggregate.
func (r *ConversationRepository) Save(ctx context.Context, c *convdomain.Conversation) error {
	if c == nil {
		return errors.New("sqlite: save conversation: nil conversation")
	}
	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: begin save conversation %s: %w", c.ID(), err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := upsertConversation(ctx, tx, c); err != nil {
		return fmt.Errorf("sqlite: save conversation %s: %w", c.ID(), err)
	}
	if err := syncMessages(ctx, tx, c); err != nil {
		return fmt.Errorf("sqlite: save conversation %s: %w", c.ID(), err)
	}
	if err := syncMessageStats(ctx, tx, c); err != nil {
		return fmt.Errorf("sqlite: save conversation %s: %w", c.ID(), err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: commit save conversation %s: %w", c.ID(), err)
	}
	return nil
}

func upsertConversation(ctx context.Context, tx *sqlx.Tx, c *convdomain.Conversation) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO conversations (id, title, created_at, updated_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT (id) DO UPDATE SET
		     title      = excluded.title,
		     updated_at = excluded.updated_at
		 WHERE conversations.title      <> excluded.title
		    OR conversations.updated_at <> excluded.updated_at`,
		string(c.ID()),
		c.Title(),
		c.CreatedAt().UnixMilli(),
		c.UpdatedAt().UnixMilli(),
	)
	return err
}

type messageUpsert struct {
	ID             string         `db:"id"`
	ConversationID string         `db:"conversation_id"`
	Position       int64          `db:"position"`
	Role           string         `db:"role"`
	Content        string         `db:"content"`
	Status         string         `db:"status"`
	CreatedAt      int64          `db:"created_at"`
	UpdatedAt      int64          `db:"updated_at"`
	Reasoning      sql.NullString `db:"reasoning"`
	ToolCallsJSON  sql.NullString `db:"tool_calls_json"`
}

const (
	// Keep each multi-row statement below SQLite's legacy 999 host-parameter
	// limit: 10 parameters per message row (99 rows = 990).
	messageUpsertBatchSize = 99
	// One conversation parameter plus one per message id (101 parameters).
	messageDeleteBatchSize = 100
)

func syncMessages(ctx context.Context, tx *sqlx.Tx, c *convdomain.Conversation) error {
	messages := c.Messages()
	retained := make(map[string]struct{}, len(messages))
	upserts := make([]messageUpsert, 0, len(messages))
	for i, m := range messages {
		id := string(m.ID())
		retained[id] = struct{}{}
		var reasoning sql.NullString
		if text := m.Reasoning(); text != "" {
			reasoning = sql.NullString{String: text, Valid: true}
		}
		toolCallsJSON, err := encodeToolCallsJSON(m.ToolCalls())
		if err != nil {
			return fmt.Errorf("encode message %s tool calls: %w", id, err)
		}
		upserts = append(upserts, messageUpsert{
			ID:             id,
			ConversationID: string(c.ID()),
			Position:       int64(i),
			Role:           string(m.Role()),
			Content:        m.Text(),
			Status:         string(m.Status()),
			CreatedAt:      m.CreatedAt().UnixMilli(),
			UpdatedAt:      m.UpdatedAt().UnixMilli(),
			Reasoning:      reasoning,
			ToolCallsJSON:  toolCallsJSON,
		})
	}

	for start := 0; start < len(upserts); start += messageUpsertBatchSize {
		batch := upserts[start:min(start+messageUpsertBatchSize, len(upserts))]
		if _, err := tx.NamedExecContext(ctx,
			`INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, reasoning, tool_calls_json)
			 VALUES (:id, :conversation_id, :position, :role, :content, :status, :created_at, :updated_at, :reasoning, :tool_calls_json)
			 ON CONFLICT (id) DO UPDATE SET
			     conversation_id = excluded.conversation_id,
			     position        = excluded.position,
			     content         = excluded.content,
			     status          = excluded.status,
			     created_at      = excluded.created_at,
			     updated_at      = excluded.updated_at,
			     reasoning       = excluded.reasoning,
			     tool_calls_json = excluded.tool_calls_json
			 WHERE messages.conversation_id <> excluded.conversation_id
			    OR messages.position        <> excluded.position
			    OR messages.content         <> excluded.content
			    OR messages.status          <> excluded.status
			    OR messages.created_at      <> excluded.created_at
			    OR messages.updated_at      <> excluded.updated_at
			    OR messages.reasoning       IS NOT excluded.reasoning
			    OR messages.tool_calls_json IS NOT excluded.tool_calls_json`,
			batch,
		); err != nil {
			return fmt.Errorf("upsert messages: %w", err)
		}
	}

	var existing []string
	if err := sqlx.SelectContext(ctx, tx, &existing,
		`SELECT id FROM messages WHERE conversation_id = ?`,
		string(c.ID()),
	); err != nil {
		return fmt.Errorf("delete missing messages: %w", err)
	}
	stale := make([]string, 0, len(existing))
	for _, id := range existing {
		if _, ok := retained[id]; !ok {
			stale = append(stale, id)
		}
	}
	for start := 0; start < len(stale); start += messageDeleteBatchSize {
		batch := stale[start:min(start+messageDeleteBatchSize, len(stale))]
		query, args, err := sqlx.In(
			`DELETE FROM messages WHERE conversation_id = ? AND id IN (?)`,
			string(c.ID()),
			batch,
		)
		if err != nil {
			return fmt.Errorf("build delete missing messages: %w", err)
		}
		if _, err := tx.ExecContext(ctx, tx.Rebind(query), args...); err != nil {
			return fmt.Errorf("delete missing messages: %w", err)
		}
	}
	return nil
}

// Delete removes a conversation; messages and channel bindings cascade.
func (r *ConversationRepository) Delete(ctx context.Context, id convdomain.ConversationID) error {
	res, err := r.db.sql.ExecContext(ctx, `DELETE FROM conversations WHERE id = ?`, string(id))
	if err != nil {
		return fmt.Errorf("sqlite: delete conversation %s: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: delete conversation %s: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("sqlite: delete conversation %s: %w", id, convports.ErrNotFound)
	}
	return nil
}

// List returns conversation summaries ordered by most recently updated first.
func (r *ConversationRepository) List(ctx context.Context) ([]convports.ConversationSummary, error) {
	var rows []summaryRow
	if err := r.db.sql.SelectContext(ctx, &rows,
		`SELECT id, title, updated_at FROM conversations ORDER BY updated_at DESC, id DESC`,
	); err != nil {
		return nil, fmt.Errorf("sqlite: list conversations: %w", err)
	}
	summaries := make([]convports.ConversationSummary, 0, len(rows))
	for _, row := range rows {
		summaries = append(summaries, convports.ConversationSummary{
			ID:        convdomain.ConversationID(row.ID),
			Title:     row.Title,
			UpdatedAt: time.UnixMilli(row.UpdatedAt).UTC(),
		})
	}
	return summaries, nil
}
