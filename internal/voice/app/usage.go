package app

import (
	"context"
	"errors"
	"time"

	"github.com/lynvael/Lily/internal/voice/ports"
)

const usageRecordTimeout = 2 * time.Second

func (s *Service) recordSpeechUsage(entry ports.SpeechUsageEntry) {
	recorder := s.deps.Usage
	if recorder == nil {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), usageRecordTimeout)
		defer cancel()
		if err := recorder.RecordSpeechUsage(ctx, entry); err != nil {
			s.logger.Warn("voice: record speech usage", "kind", string(entry.Kind), "error", err)
		}
	}()
}

func (s *Service) recordDecisionUsage(entry ports.DecisionUsageEntry) {
	recorder := s.deps.Usage
	if recorder == nil {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), usageRecordTimeout)
		defer cancel()
		if err := recorder.RecordDecisionUsage(ctx, entry); err != nil {
			s.logger.Warn("voice: record decision usage", "error", err)
		}
	}()
}

func speechOutcome(ctx context.Context, err error) ports.UsageOutcome {
	if err == nil {
		return ports.UsageOutcomeOK
	}
	if ctx != nil && ctx.Err() != nil {
		return ports.UsageOutcomeCancelled
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return ports.UsageOutcomeCancelled
	}
	return ports.UsageOutcomeFailed
}

func pcmDuration(samples, sampleRate int) time.Duration {
	if samples <= 0 || sampleRate <= 0 {
		return 0
	}
	return time.Duration(int64(samples) * int64(time.Second) / int64(sampleRate))
}
