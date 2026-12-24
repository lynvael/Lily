package app

import (
	"context"
	"fmt"

	"github.com/lynvael/Lily/internal/conversation/domain"
)

// interruptedReplyReason is stored on replies failed by startup recovery.
const interruptedReplyReason = "interrupted by restart"

// RecoverInterruptedGenerations marks assistant replies left pending or
// streaming by a previous process as failed so new generations can start. It
// is intended to run once at startup, before requests are accepted. A list
// failure is returned; a corrupt or unsaveable conversation is logged and
// skipped.
func (s *Service) RecoverInterruptedGenerations(ctx context.Context) error {
	if !s.begin() {
		return fmt.Errorf("conversation: recover interrupted replies: %w", ErrStopped)
	}
	defer s.end()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("conversation: recover interrupted replies: %w", err)
	}

	summaries, err := s.store.List(ctx)
	if err != nil {
		return fmt.Errorf("conversation: recover interrupted replies: %w", err)
	}
	for _, summary := range summaries {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("conversation: recover interrupted replies: %w", err)
		}
		if err := s.recoverConversation(ctx, summary.ID); err != nil {
			s.logger.Warn(
				"conversation: recover interrupted reply",
				"conversation", string(summary.ID),
				"error", err,
			)
		}
	}
	return nil
}

func (s *Service) recoverConversation(ctx context.Context, id domain.ConversationID) error {
	lock := s.lockConversation(id)
	defer s.unlockConversation(id, lock)

	conv, err := s.store.Get(ctx, id)
	if err != nil {
		return err
	}
	changed := false
	for _, m := range conv.Messages() {
		if m.Status() != domain.MessagePending && m.Status() != domain.MessageStreaming {
			continue
		}
		if err := conv.FailAssistantReply(m.ID(), interruptedReplyReason, s.clock(), nil); err != nil {
			return err
		}
		changed = true
	}
	if !changed {
		return nil
	}
	if err := s.store.Save(ctx, conv); err != nil {
		return err
	}
	s.drainEvents(conv)
	return nil
}
