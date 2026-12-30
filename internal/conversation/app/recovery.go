package app

import (
	"context"
	"fmt"
)

// RecoverInterrupted marks assistant replies left pending or streaming by a
// previous process as failed so new generations can start.
func (s *Service) RecoverInterrupted(ctx context.Context) error {
	if !s.begin() {
		return fmt.Errorf("conversation: recover interrupted replies: %w", ErrStopped)
	}
	defer s.end()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("conversation: recover interrupted replies: %w", err)
	}
	if err := s.store.RecoverInterrupted(ctx, s.clock()); err != nil {
		return fmt.Errorf("conversation: recover interrupted replies: %w", err)
	}
	return nil
}
