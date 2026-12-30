package app

import (
	"context"

	"github.com/lynvael/Lily/internal/voice/domain"
)

type silenceAppendAttempt struct {
	cancel     context.CancelFunc
	items      []pendingUtterance
	transcript string
	stale      bool
}

func (s *Service) startSilenceAppend(items []pendingUtterance, transcript string) {
	if len(items) == 0 {
		return
	}
	if transcript == "" {
		transcript = items[len(items)-1].text
	}
	if s.stopping {
		s.flushPendingUsages(items)
		return
	}
	texts := make([]string, len(items))
	for i, item := range items {
		texts[i] = item.text
	}
	ctx, cancel := context.WithCancel(s.ctx)
	attempt := &silenceAppendAttempt{
		cancel:     cancel,
		items:      items,
		transcript: transcript,
	}
	s.silenceAppends = append(s.silenceAppends, attempt)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		ids, err := s.deps.Conversations.AppendUserMessages(ctx, texts)
		if !s.post(s.ctx, func() { s.completeSilenceAppend(attempt, ids, err) }) {
			s.finishSilenceAppendOffLoop(items, ids, err)
		}
	}()
}

func (s *Service) completeSilenceAppend(
	attempt *silenceAppendAttempt,
	ids []string,
	err error,
) {
	tracked := s.removeSilenceAppend(attempt)
	attempt.cancel()
	items := attempt.items
	if s.stopping {
		s.finishSilenceAppendOffLoop(items, ids, err)
		return
	}
	if err != nil {
		s.flushPendingUsages(items)
		if attempt.stale || !tracked {
			return
		}
		if s.turn != nil || s.session.State() != domain.VoiceThinking {
			return
		}
		s.logger.Warn("voice: save silence messages", "error", err)
		s.failSilenceAppend()
		return
	}
	bindPendingUsageIDs(s, items, ids)
	for _, item := range items {
		s.emitTranscript(item.text)
	}
	s.emitInterruption(domain.InterruptionSilence, attempt.transcript)
	if attempt.stale || !tracked {
		return
	}
	if s.turn != nil || s.session.State() != domain.VoiceThinking {
		return
	}
	if err := s.session.ReplyFinished(s.clock()); err != nil {
		s.logger.Warn("voice: reply finished after silence", "error", err)
		return
	}
	s.discardDomainEvents()
	s.emitState("")
	s.resetVADIfListening()
	s.maybeStartPending()
}

func (s *Service) finishSilenceAppendOffLoop(
	items []pendingUtterance,
	ids []string,
	err error,
) {
	if err == nil {
		bindPendingUsageIDs(s, items, ids)
		return
	}
	s.flushPendingUsages(items)
}

func bindPendingUsageIDs(s *Service, items []pendingUtterance, ids []string) {
	for i, item := range items {
		messageID := ""
		if i < len(ids) {
			messageID = ids[i]
		}
		item.usage.release(s, messageID)
	}
}

func (s *Service) failSilenceAppend() {
	if s.session.State() != domain.VoiceThinking {
		return
	}
	if err := s.session.ReplyFailed(s.clock()); err != nil {
		s.logger.Warn("voice: mark silence append failed", "error", err)
		return
	}
	s.discardDomainEvents()
	s.emitState("failed to save message")
	s.resetVADIfListening()
	s.maybeStartPending()
}

func (s *Service) removeSilenceAppend(attempt *silenceAppendAttempt) bool {
	for i, tracked := range s.silenceAppends {
		if tracked != attempt {
			continue
		}
		s.silenceAppends = append(s.silenceAppends[:i], s.silenceAppends[i+1:]...)
		if len(s.silenceAppends) == 0 {
			s.silenceAppends = nil
		}
		return true
	}
	return false
}

func (s *Service) cancelPendingSilenceAppends() {
	for _, attempt := range s.silenceAppends {
		if attempt.stale {
			continue
		}
		attempt.stale = true
		attempt.cancel()
	}
}
