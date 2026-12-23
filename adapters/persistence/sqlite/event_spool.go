package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lynvael/Lily/internal/voice/ports"
)

var _ ports.EventSpool = (*EventSpool)(nil)

// EventSpool persists voice presentation events beyond the in-memory queue in
// FIFO order, marking priority records so non-priority ones are evicted first.
type EventSpool struct {
	db *DB
}

// NewEventSpool creates an event spool over the shared database.
func NewEventSpool(db *DB) *EventSpool {
	return &EventSpool{db: db}
}

// Push appends a record at the tail of the spool.
func (s *EventSpool) Push(ctx context.Context, record ports.EventRecord) error {
	priority := 0
	if record.Priority {
		priority = 1
	}
	if _, err := s.db.sql.ExecContext(ctx,
		`INSERT INTO voice_event_spool (priority, payload) VALUES (?, ?)`,
		priority,
		record.Payload,
	); err != nil {
		return fmt.Errorf("sqlite: push voice event: %w", err)
	}
	return nil
}

// Pop removes and returns the oldest record, or ok=false when the spool is empty.
func (s *EventSpool) Pop(ctx context.Context) (ports.EventRecord, bool, error) {
	tx, err := s.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return ports.EventRecord{}, false, fmt.Errorf("sqlite: begin pop voice event: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var row struct {
		Seq      int64  `db:"seq"`
		Priority int64  `db:"priority"`
		Payload  []byte `db:"payload"`
	}
	err = tx.GetContext(ctx, &row,
		`SELECT seq, priority, payload FROM voice_event_spool ORDER BY seq LIMIT 1`,
	)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.Commit(); err != nil {
			return ports.EventRecord{}, false, fmt.Errorf("sqlite: commit pop voice event: %w", err)
		}
		return ports.EventRecord{}, false, nil
	}
	if err != nil {
		return ports.EventRecord{}, false, fmt.Errorf("sqlite: select voice event: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM voice_event_spool WHERE seq = ?`,
		row.Seq,
	); err != nil {
		return ports.EventRecord{}, false, fmt.Errorf("sqlite: delete voice event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ports.EventRecord{}, false, fmt.Errorf("sqlite: commit pop voice event: %w", err)
	}
	return ports.EventRecord{Priority: row.Priority != 0, Payload: row.Payload}, true, nil
}

// Len returns the number of queued records.
func (s *EventSpool) Len(ctx context.Context) (int, error) {
	var count int
	if err := s.db.sql.GetContext(ctx, &count, `SELECT COUNT(*) FROM voice_event_spool`); err != nil {
		return 0, fmt.Errorf("sqlite: count voice events: %w", err)
	}
	return count, nil
}

// EvictOldestNonPriority removes the oldest non-priority record and reports
// whether one was removed.
func (s *EventSpool) EvictOldestNonPriority(ctx context.Context) (bool, error) {
	result, err := s.db.sql.ExecContext(ctx,
		`DELETE FROM voice_event_spool
		  WHERE seq = (SELECT MIN(seq) FROM voice_event_spool WHERE priority = 0)`,
	)
	if err != nil {
		return false, fmt.Errorf("sqlite: evict non-priority voice event: %w", err)
	}
	removed, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("sqlite: evict non-priority voice event rows: %w", err)
	}
	return removed > 0, nil
}

// Clear removes all queued records.
func (s *EventSpool) Clear(ctx context.Context) error {
	if _, err := s.db.sql.ExecContext(ctx, `DELETE FROM voice_event_spool`); err != nil {
		return fmt.Errorf("sqlite: clear voice events: %w", err)
	}
	return nil
}
