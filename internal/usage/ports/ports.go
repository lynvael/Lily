// Package ports declares the usage context's repository contract; adapters
// implement it and the context never imports adapters.
package ports

import (
	"context"
	"errors"

	"github.com/lynvael/Lily/internal/usage/domain"
)

const (
	DefaultPageLimit = 50
	MaxPageLimit     = 200
)

// PageQuery asks for one keyset page of ledger records ordered by
// (occurred_at, id). Cursor strings are opaque and select records after the
// cursor; an empty cursor starts from the oldest record.
type PageQuery struct {
	Cursor string
	Limit  int
}

// Page is one ascending keyset page of ledger records. NextCursor is empty
// when no later record exists.
type Page struct {
	Records    []domain.Record
	NextCursor string
}

// ErrInvalidCursor marks a malformed or unusable usage page cursor.
var ErrInvalidCursor = errors.New("usage: invalid cursor")

// UsageRepository stores append-only metering records for the single dialogue.
type UsageRepository interface {
	// Append inserts a batch in one immediate transaction; an empty batch is
	// a no-op.
	Append(ctx context.Context, records []domain.Record) error
	// Summary returns the aggregated all-time overall and per-profile view.
	Summary(ctx context.Context) (domain.Summary, error)
	// ListPage returns one bounded keyset page ordered by occurred_at, id.
	ListPage(ctx context.Context, query PageQuery) (Page, error)
	// ListByMessageIDs returns only the records attributed to the requested
	// message ids, ordered by occurred_at, id (no full-ledger read).
	ListByMessageIDs(ctx context.Context, messageIDs []string) ([]domain.Record, error)
	// ListUnattributed returns records whose message id is empty or does not
	// identify an existing message, ordered by occurred_at, id.
	ListUnattributed(ctx context.Context) ([]domain.Record, error)
}
