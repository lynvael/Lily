// Package ports declares the usage context's repository contract; adapters
// implement it and the context never imports adapters.
package ports

import (
	"context"

	"github.com/lynvael/Lily/internal/usage/domain"
)

// UsageRepository stores append-only metering records.
type UsageRepository interface {
	Append(ctx context.Context, records []domain.Record) error
	ListByConversation(ctx context.Context, conversationID string) ([]domain.Record, error)
}
