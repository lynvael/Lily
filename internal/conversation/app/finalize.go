package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

type completionSpeech struct {
	AlreadyStreamed bool
	Round           int
}

// finalize claims the reply's single terminal outcome before mutating it.
func (s *Service) finalize(
	stream *replyStream,
	reply *domain.Reply,
	replyID domain.MessageID,
	startedAt time.Time,
	desired terminalOutcome,
	pendingFinals []int,
	cause error,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
	speech *completionSpeech,
) {
	if s.beforeTerminalClaim != nil {
		s.beforeTerminalClaim()
	}
	outcome, claimed := stream.claim.claim(desired)
	if !claimed {
		return
	}
	switch outcome {
	case terminalCancelled:
		s.finishCancelled(stream, reply, replyID, startedAt, pendingFinals, stats, entries)
	case terminalFailed:
		s.finishFailed(stream, reply, replyID, startedAt, pendingFinals, cause, stats, entries)
	default:
		s.finishCompleted(stream, reply, replyID, startedAt, stats, entries, speech)
	}
}

func (s *Service) finishCompleted(
	stream *replyStream,
	reply *domain.Reply,
	replyID domain.MessageID,
	startedAt time.Time,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
	speech *completionSpeech,
) {
	if strings.TrimSpace(reply.Text()) == "" && len(reply.ToolCalls()) == 0 {
		s.finishFailed(stream, reply, replyID, startedAt, nil, errors.New("empty reply"), stats, entries)
		return
	}
	candidate := reply.Clone()
	if err := candidate.Complete(s.clock(), stats); err != nil {
		s.finishFailed(stream, reply, replyID, startedAt, nil, err, nil, entries)
		return
	}
	if err := s.store.FinalizeReply(context.WithoutCancel(stream.ctx), candidate); err != nil {
		s.logger.Warn("conversation: save completed reply", "error", err)
		s.finalizeFailedAfterSaveError(stream, reply, replyID, startedAt, err, entries)
		return
	}
	done := ReplyEvent{
		Kind:      ReplyDone,
		MessageID: replyID,
		Text:      candidate.Text(),
		Stats:     stats,
		CreatedAt: startedAt,
		UpdatedAt: candidate.UpdatedAt(),
	}
	attachActivityUpdates(&candidate, &done)
	if speech != nil {
		finalText := candidate.FinalText()
		if candidate.Activity() == nil {
			finalText = candidate.Text()
		}
		done.Speech = &SpeechEvent{
			Signal:          SpeechFinal,
			Round:           speech.Round,
			FinalText:       finalText,
			AlreadyStreamed: speech.AlreadyStreamed,
		}
	}
	s.emitTerminal(stream, done, entries)
}

func (s *Service) finishFailed(
	stream *replyStream,
	reply *domain.Reply,
	replyID domain.MessageID,
	startedAt time.Time,
	pendingFinals []int,
	cause error,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
) {
	candidate := reply.Clone()
	if err := candidate.Fail(cause.Error(), s.clock(), stats); err != nil {
		s.logger.Warn("conversation: mark reply failed", "error", err)
	}
	localFinal := toolCallRecords(&candidate, pendingFinals)
	if err := s.store.FinalizeReply(context.WithoutCancel(stream.ctx), candidate); err != nil {
		s.logger.Warn("conversation: save failed reply", "error", err)
		// One detached retry with the same terminal snapshot.
		_ = s.store.FinalizeReply(context.Background(), candidate)
	}
	emitFinalToolCalls(stream, replyID, localFinal)
	failed := ReplyEvent{
		Kind:      ReplyFailed,
		MessageID: replyID,
		Err:       cause,
		Stats:     stats,
		CreatedAt: startedAt,
		UpdatedAt: candidate.UpdatedAt(),
	}
	attachActivityUpdates(&candidate, &failed)
	s.emitTerminal(stream, failed, entries)
}

// finalizeFailedAfterSaveError persists a failed terminal state after the
// completion save failed, retrying once with fresh context.
func (s *Service) finalizeFailedAfterSaveError(
	stream *replyStream,
	reply *domain.Reply,
	replyID domain.MessageID,
	startedAt time.Time,
	saveErr error,
	entries []ports.UsageEntry,
) {
	candidate := reply.Clone()
	if err := candidate.Fail(saveErr.Error(), s.clock(), nil); err != nil {
		s.logger.Warn("conversation: mark reply failed after save error", "error", err)
	}
	if err := s.store.FinalizeReply(context.Background(), candidate); err != nil {
		s.logger.Warn("conversation: retry failed reply save", "error", err)
	}
	failed := ReplyEvent{
		Kind:      ReplyFailed,
		MessageID: replyID,
		Err:       saveErr,
		CreatedAt: startedAt,
		UpdatedAt: candidate.UpdatedAt(),
	}
	attachActivityUpdates(&candidate, &failed)
	s.emitTerminal(stream, failed, entries)
}

func (s *Service) finishCancelled(
	stream *replyStream,
	reply *domain.Reply,
	replyID domain.MessageID,
	startedAt time.Time,
	pendingFinals []int,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
) {
	candidate := reply.Clone()
	if err := candidate.Cancel(s.clock(), stats); err != nil {
		s.finishFailed(stream, reply, replyID, startedAt, pendingFinals, err, nil, entries)
		return
	}
	localFinal := toolCallRecords(&candidate, pendingFinals)
	if err := s.store.FinalizeReply(context.WithoutCancel(stream.ctx), candidate); err != nil {
		s.logger.Warn("conversation: save cancelled reply", "error", err)
		if retryErr := s.store.FinalizeReply(context.Background(), candidate); retryErr != nil {
			s.logger.Warn("conversation: retry cancelled reply save", "error", retryErr)
			emitFinalToolCalls(stream, replyID, localFinal)
			failed := ReplyEvent{
				Kind:      ReplyFailed,
				MessageID: replyID,
				Err:       err,
				Stats:     stats,
				CreatedAt: startedAt,
				UpdatedAt: candidate.UpdatedAt(),
			}
			attachActivityUpdates(&candidate, &failed)
			s.emitTerminal(stream, failed, entries)
			return
		}
	}
	emitFinalToolCalls(stream, replyID, localFinal)
	cancelled := ReplyEvent{
		Kind:      ReplyCancelled,
		MessageID: replyID,
		Stats:     stats,
		CreatedAt: startedAt,
		UpdatedAt: candidate.UpdatedAt(),
	}
	attachActivityUpdates(&candidate, &cancelled)
	s.emitTerminal(stream, cancelled, entries)
}

func (s *Service) emitTerminal(
	stream *replyStream,
	event ReplyEvent,
	entries []ports.UsageEntry,
) {
	s.recordUsage(event.MessageID, entries)
	stream.emitCritical(event)
}

const usageRecordTimeout = 2 * time.Second

func (s *Service) recordUsage(messageID domain.MessageID, entries []ports.UsageEntry) {
	if s.usage == nil || len(entries) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), usageRecordTimeout)
	defer cancel()
	if err := s.usage.RecordUsage(ctx, messageID, entries); err != nil {
		s.logger.Warn("usage: record reply", "message", string(messageID), "error", err)
	}
}
