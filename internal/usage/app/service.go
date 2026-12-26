// Package app implements usage ledger use cases: recording metered calls,
// computing per-message costs and summarizing a dialogue.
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

// DialogueSummary aggregates all records of one dialogue.
func (s *Service) DialogueSummary(ctx context.Context, conversationID string) (domain.DialogueSummary, error) {
	records, err := s.repo.ListByConversation(ctx, conversationID)
	if err != nil {
		return domain.DialogueSummary{}, fmt.Errorf("usage: summary %s: %w", conversationID, err)
	}
	return domain.Summarize(records), nil
}

// MessageCosts returns priced LLM cost estimates and breakdowns by message id.
func (s *Service) MessageCosts(ctx context.Context, conversationID string) (map[string]domain.MessageCost, error) {
	records, err := s.repo.ListByConversation(ctx, conversationID)
	if err != nil {
		return nil, fmt.Errorf("usage: message costs %s: %w", conversationID, err)
	}
	return domain.MessageCosts(records), nil
}

// MessageUsageDetails is the per-message report and cost breakdown of one
// dialogue taken from the same ledger read.
type MessageUsageDetails struct {
	Report domain.MessageUsageReport
	Costs  map[string]domain.MessageCost
}

// MessageUsageDetails returns the per-message report (records whose message id
// is not among knownMessageIDs are folded into Unattributed) and the cost
// breakdown computed from one ledger read.
func (s *Service) MessageUsageDetails(
	ctx context.Context,
	conversationID string,
	knownMessageIDs []string,
) (MessageUsageDetails, error) {
	records, err := s.messageUsageRecords(ctx, conversationID)
	if err != nil {
		return MessageUsageDetails{}, err
	}
	return MessageUsageDetails{
		Report: domain.MessageUsagesForConversation(records, knownMessageIDs),
		Costs:  domain.MessageCosts(records),
	}, nil
}

func (s *Service) messageUsageRecords(ctx context.Context, conversationID string) ([]domain.Record, error) {
	records, err := s.repo.ListByConversation(ctx, conversationID)
	if err != nil {
		return nil, fmt.Errorf("usage: message usages %s: %w", conversationID, err)
	}
	return records, nil
}
