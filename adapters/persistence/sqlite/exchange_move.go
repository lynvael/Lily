package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
)

var _ convports.ExchangeMover = (*ConversationRepository)(nil)

// One destination conversation parameter, one origin parameter and a batch of
// message ids, kept below SQLite's legacy 999 host-parameter limit.
const usageReattributeBatchSize = 100

type originMessageRef struct {
	ID   string `db:"id"`
	Role string `db:"role"`
}

// MoveExchange applies a validated exchange move in one immediate transaction:
// it verifies the persisted origin still owns the expected messages, inserts
// the destination header, reparents the moved rows in place, reattributes the
// usage records of moved messages, and finally updates or deletes the origin.
func (r *ConversationRepository) MoveExchange(ctx context.Context, move convdomain.ExchangeMove) error {
	origin := move.Origin()
	destination := move.Destination()
	if origin == nil || destination == nil {
		return errors.New("sqlite: move exchange: invalid exchange move")
	}
	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: move exchange %s -> %s: %w", origin.ID(), destination.ID(), err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := applyExchangeMove(ctx, tx, origin, destination, move.DeleteOrigin()); err != nil {
		return fmt.Errorf("sqlite: move exchange %s -> %s: %w", origin.ID(), destination.ID(), err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: commit move exchange %s -> %s: %w", origin.ID(), destination.ID(), err)
	}
	return nil
}

func applyExchangeMove(
	ctx context.Context,
	tx *sqlx.Tx,
	origin, destination *convdomain.Conversation,
	deleteOrigin bool,
) error {
	if err := verifyExchangeOrigin(ctx, tx, origin, destination); err != nil {
		return err
	}
	if err := ensureDestinationNew(ctx, tx, destination); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO conversations (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		string(destination.ID()),
		destination.Title(),
		destination.CreatedAt().UnixMilli(),
		destination.UpdatedAt().UnixMilli(),
	); err != nil {
		return fmt.Errorf("insert destination %s: %w", destination.ID(), err)
	}

	moved := destination.Messages()
	if err := reparentExchangeMessages(ctx, tx, origin.ID(), destination.ID(), moved); err != nil {
		return err
	}
	if err := syncMessageChildren(ctx, tx, destination.ID(), moved); err != nil {
		return fmt.Errorf("sync moved message children: %w", err)
	}
	if err := reattributeMovedUsage(ctx, tx, origin.ID(), destination.ID(), moved); err != nil {
		return err
	}
	return finishOriginMove(ctx, tx, origin, deleteOrigin)
}

// verifyExchangeOrigin checks that the persisted origin still holds exactly
// the retained messages followed by the moved exchange, including roles.
func verifyExchangeOrigin(
	ctx context.Context,
	tx *sqlx.Tx,
	origin, destination *convdomain.Conversation,
) error {
	var one int
	err := tx.GetContext(ctx, &one, `SELECT 1 FROM conversations WHERE id = ?`, string(origin.ID()))
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("origin %s: %w", origin.ID(), convports.ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("check origin %s: %w", origin.ID(), err)
	}

	var stored []originMessageRef
	if err := tx.SelectContext(ctx, &stored,
		`SELECT id, role FROM messages WHERE conversation_id = ? ORDER BY position`,
		string(origin.ID()),
	); err != nil {
		return fmt.Errorf("load origin %s messages: %w", origin.ID(), err)
	}

	retained := origin.Messages()
	moved := destination.Messages()
	expected := make([]originMessageRef, 0, len(retained)+len(moved))
	for _, m := range retained {
		expected = append(expected, originMessageRef{ID: string(m.ID()), Role: string(m.Role())})
	}
	for _, m := range moved {
		expected = append(expected, originMessageRef{ID: string(m.ID()), Role: string(m.Role())})
	}

	if len(stored) != len(expected) {
		return fmt.Errorf(
			"origin %s ownership mismatch: stored %d messages, expected %d: %w",
			origin.ID(),
			len(stored),
			len(expected),
			convports.ErrExchangeConflict,
		)
	}
	for i := range expected {
		if stored[i] != expected[i] {
			return fmt.Errorf(
				"origin %s ownership mismatch at position %d: stored %s/%s, expected %s/%s: %w",
				origin.ID(),
				i,
				stored[i].ID,
				stored[i].Role,
				expected[i].ID,
				expected[i].Role,
				convports.ErrExchangeConflict,
			)
		}
	}
	return nil
}

func ensureDestinationNew(ctx context.Context, tx *sqlx.Tx, destination *convdomain.Conversation) error {
	var one int
	err := tx.GetContext(ctx, &one, `SELECT 1 FROM conversations WHERE id = ?`, string(destination.ID()))
	if err == nil {
		return fmt.Errorf("destination %s already exists: %w", destination.ID(), convports.ErrExchangeConflict)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check destination %s: %w", destination.ID(), err)
	}
	return nil
}

// reparentExchangeMessages moves the existing message rows to the destination,
// renumbers them from zero and writes the candidate message state. Rows are
// updated in place so message_stats keyed by message id stays attached.
func reparentExchangeMessages(
	ctx context.Context,
	tx *sqlx.Tx,
	originID, destinationID convdomain.ConversationID,
	messages []convdomain.Message,
) error {
	for i, m := range messages {
		var reasoning sql.NullString
		if text := m.Reasoning(); text != "" {
			reasoning = sql.NullString{String: text, Valid: true}
		}
		activityVersion, err := activityVersionNull(m.Activity())
		if err != nil {
			return fmt.Errorf("message %s activity: %w", m.ID(), err)
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE messages
			    SET conversation_id = ?, position = ?, role = ?, content = ?, status = ?,
			        created_at = ?, updated_at = ?, reasoning = ?, activity_version = ?
			  WHERE id = ? AND conversation_id = ?`,
			string(destinationID),
			int64(i),
			string(m.Role()),
			m.Text(),
			string(m.Status()),
			m.CreatedAt().UnixMilli(),
			m.UpdatedAt().UnixMilli(),
			reasoning,
			activityVersion,
			string(m.ID()),
			string(originID),
		)
		if err != nil {
			return fmt.Errorf("reparent message %s: %w", m.ID(), err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("reparent message %s: %w", m.ID(), err)
		}
		if n != 1 {
			return fmt.Errorf("reparent message %s affected %d rows: %w", m.ID(), n, convports.ErrExchangeConflict)
		}
	}
	return nil
}

// reattributeMovedUsage changes only conversation_id on ledger rows carrying
// moved message ids; every other recorded field is preserved.
func reattributeMovedUsage(
	ctx context.Context,
	tx *sqlx.Tx,
	originID, destinationID convdomain.ConversationID,
	messages []convdomain.Message,
) error {
	ids := make([]string, 0, len(messages))
	for _, m := range messages {
		ids = append(ids, string(m.ID()))
	}
	for start := 0; start < len(ids); start += usageReattributeBatchSize {
		batch := ids[start:min(start+usageReattributeBatchSize, len(ids))]
		query, args, err := sqlx.In(
			`UPDATE usage_records
			    SET conversation_id = ?
			  WHERE conversation_id = ? AND message_id IN (?)`,
			string(destinationID),
			string(originID),
			batch,
		)
		if err != nil {
			return fmt.Errorf("build reattribute usage: %w", err)
		}
		if _, err := tx.ExecContext(ctx, tx.Rebind(query), args...); err != nil {
			return fmt.Errorf("reattribute usage: %w", err)
		}
	}
	return nil
}

func finishOriginMove(
	ctx context.Context,
	tx *sqlx.Tx,
	origin *convdomain.Conversation,
	deleteOrigin bool,
) error {
	if deleteOrigin {
		res, err := tx.ExecContext(ctx, `DELETE FROM conversations WHERE id = ?`, string(origin.ID()))
		if err != nil {
			return fmt.Errorf("delete origin %s: %w", origin.ID(), err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("delete origin %s: %w", origin.ID(), err)
		}
		if n != 1 {
			return fmt.Errorf("delete origin %s affected %d rows: %w", origin.ID(), n, convports.ErrExchangeConflict)
		}
		return nil
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE conversations SET title = ?, updated_at = ? WHERE id = ?`,
		origin.Title(),
		origin.UpdatedAt().UnixMilli(),
		string(origin.ID()),
	)
	if err != nil {
		return fmt.Errorf("update origin %s: %w", origin.ID(), err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update origin %s: %w", origin.ID(), err)
	}
	if n != 1 {
		return fmt.Errorf("update origin %s affected %d rows: %w", origin.ID(), n, convports.ErrExchangeConflict)
	}
	return nil
}
