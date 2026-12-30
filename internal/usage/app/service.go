// Package app implements usage ledger use cases: recording metered calls,
// reading per-message costs and paginated message usage details, and computing
// the global all-time summary.
package app

import (
	"context"
	"fmt"
	"time"

	"github.com/lynvael/Lily/internal/usage/domain"
	"github.com/lynvael/Lily/internal/usage/ports"
)

// Option configures a Service.
type Option func(*Service)

// WithClock overrides the clock used for record ids and missing timestamps.
func WithClock(clock func() time.Time) Option {
	return func(s *Service) {
		if clock != nil {
			s.clock = clock
		}
	}
}

// Service writes and reads metering records.
type Service struct {
	repo  ports.UsageRepository
	clock func() time.Time
}

// NewService builds the usage service over a repository.
func NewService(repo ports.UsageRepository, opts ...Option) *Service {
	s := &Service{repo: repo, clock: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Record validates records (computing their cost snapshots) and appends them.
func (s *Service) Record(ctx context.Context, records []domain.Record) error {
	if len(records) == 0 {
		return nil
	}
	now := s.clock().UTC()
	normalized := make([]domain.Record, 0, len(records))
	for _, rec := range records {
		if rec.ID == "" {
			id, err := domain.NewRecordID(now)
			if err != nil {
				return fmt.Errorf("usage: record: %w", err)
			}
			rec.ID = id
		}
		if rec.OccurredAt.IsZero() {
			rec.OccurredAt = now
		}
		validated, err := domain.NewRecord(rec)
		if err != nil {
			return fmt.Errorf("usage: record: %w", err)
		}
		normalized = append(normalized, validated)
	}
	if err := s.repo.Append(ctx, normalized); err != nil {
		return fmt.Errorf("usage: record: %w", err)
	}
	return nil
}

// GlobalSummary is the all-time summary plus the detail of unattributed
// records (empty or unknown message ids).
type GlobalSummary struct {
	Summary      domain.Summary
	Unattributed []domain.MessageKindUsage
}

// GlobalSummary reads the all-time aggregated summary and unattributed groups.
func (s *Service) GlobalSummary(ctx context.Context) (GlobalSummary, error) {
	summary, err := s.repo.Summary(ctx)
	if err != nil {
		return GlobalSummary{}, fmt.Errorf("usage: summary: %w", err)
	}
	unattributedRecords, err := s.repo.ListUnattributed(ctx)
	if err != nil {
		return GlobalSummary{}, fmt.Errorf("usage: unattributed: %w", err)
	}
	return GlobalSummary{
		Summary:      summary,
		Unattributed: domain.UnattributedMessageUsages(unattributedRecords),
	}, nil
}

// RecordsPage is one bounded keyset page of ledger records ordered by
// (occurred_at, id); NextCursor is empty when no later record exists.
type RecordsPage struct {
	Records    []domain.Record
	NextCursor string
}

// RecordsPage returns one bounded keyset page of ledger records ordered by
// (occurred_at, id). limit <= 0 uses the default and is clamped to the max.
func (s *Service) RecordsPage(ctx context.Context, cursor string, limit int) (RecordsPage, error) {
	if limit <= 0 {
		limit = ports.DefaultPageLimit
	}
	if limit > ports.MaxPageLimit {
		limit = ports.MaxPageLimit
	}
	page, err := s.repo.ListPage(ctx, ports.PageQuery{Cursor: cursor, Limit: limit})
	if err != nil {
		return RecordsPage{}, fmt.Errorf("usage: records page: %w", err)
	}
	if page.Records == nil {
		page.Records = []domain.Record{}
	}
	return RecordsPage{Records: page.Records, NextCursor: page.NextCursor}, nil
}

// MessageCosts returns priced LLM cost estimates and breakdowns for the
// requested message ids without reading the full ledger.
func (s *Service) MessageCosts(
	ctx context.Context,
	messageIDs []string,
) (map[string]domain.MessageCost, error) {
	if len(messageIDs) == 0 {
		return map[string]domain.MessageCost{}, nil
	}
	records, err := s.repo.ListByMessageIDs(ctx, messageIDs)
	if err != nil {
		return nil, fmt.Errorf("usage: message costs: %w", err)
	}
	return domain.MessageCosts(records), nil
}

// MessageUsageDetails is the per-message report and cost breakdown for the
// requested message ids taken from one ledger read.
type MessageUsageDetails struct {
	Report domain.MessageUsageReport
	Costs  map[string]domain.MessageCost
}

// MessageUsageDetails returns the per-message report and costs for exactly the
// requested message ids; it never reads the full ledger.
func (s *Service) MessageUsageDetails(
	ctx context.Context,
	messageIDs []string,
) (MessageUsageDetails, error) {
	if len(messageIDs) == 0 {
		return MessageUsageDetails{
			Report: domain.MessageUsageReport{
				Messages:     []domain.MessageUsage{},
				Unattributed: []domain.MessageKindUsage{},
			},
			Costs: map[string]domain.MessageCost{},
		}, nil
	}
	records, err := s.repo.ListByMessageIDs(ctx, messageIDs)
	if err != nil {
		return MessageUsageDetails{}, fmt.Errorf("usage: message usages: %w", err)
	}
	return MessageUsageDetails{
		Report: domain.MessageUsagesForKnown(records, messageIDs),
		Costs:  domain.MessageCosts(records),
	}, nil
}
