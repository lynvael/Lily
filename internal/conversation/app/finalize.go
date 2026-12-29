package app

import (
	"context"
	"fmt"
	"time"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

type completionSpeech struct {
	AlreadyStreamed bool
	Round           int
}

// finalize claims the reply's single terminal outcome before mutating the
// aggregate. A cancellation requested before the claim wins over the desired
// outcome; a claim made first makes later cancellation requests no-ops. The
// claimed decision drives both persistence and the terminal event.
func (s *Service) finalize(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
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
		s.finishCancelled(stream, conv, replyID, pendingFinals, stats, entries)
	case terminalFailed:
		s.finishFailed(stream, conv, replyID, pendingFinals, cause, stats, entries)
	default:
		s.finishCompleted(stream, conv, replyID, stats, entries, speech)
	}
}

func (s *Service) finishCompleted(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
	speech *completionSpeech,
) {
	if err := conv.CompleteAssistantReply(replyID, s.clock(), stats); err != nil {
		s.finishFailed(stream, conv, replyID, nil, err, nil, entries)
		return
	}
	if err := s.saveTerminal(stream, conv, "conversation: save completed reply"); err != nil {
		s.finalizePersistedFailure(stream, conv, replyID, nil, err, nil, entries, nil)
		return
	}
	done := ReplyEvent{
		Kind:      ReplyDone,
		MessageID: replyID,
		Text:      messageText(conv, replyID),
		Stats:     stats,
	}
	attachActivityUpdates(conv, &done)
	if speech != nil {
		done.Speech = &SpeechEvent{
			Signal:          SpeechFinal,
			Round:           speech.Round,
			FinalText:       messageFinalText(conv, replyID),
			AlreadyStreamed: speech.AlreadyStreamed,
		}
	}
	s.emitTerminal(stream, conv.ID(), done, entries)
}

func (s *Service) finishFailed(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	pendingFinals []int,
	cause error,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
) {
	if err := conv.FailAssistantReply(replyID, cause.Error(), s.clock(), stats); err != nil {
		s.logger.Warn("conversation: mark reply failed", "conversation", string(conv.ID()), "error", err)
		s.finalizePersistedFailure(stream, conv, replyID, pendingFinals, cause, stats, entries, nil)
		return
	}
	localFinal := toolCallRecords(conv, replyID, pendingFinals)
	if err := s.saveTerminal(stream, conv, "conversation: save failed reply"); err != nil {
		s.finalizePersistedFailure(stream, conv, replyID, pendingFinals, cause, stats, entries, localFinal)
		return
	}
	emitFinalToolCalls(stream, conv.ID(), replyID, localFinal)
	failed := ReplyEvent{
		Kind:      ReplyFailed,
		MessageID: replyID,
		Err:       cause,
		Stats:     stats,
	}
	attachActivityUpdates(conv, &failed)
	s.emitTerminal(stream, conv.ID(), failed, entries)
}

// finalizePersistedFailure fails the still-active reply in the persisted
// aggregate after the in-memory terminal state could not be saved. The caller
// still owns the per-conversation lock, so the snapshot is reconciled without
// racing other writers. localFinal carries the locally finalized tool-call
// snapshots and is emitted when reconciliation cannot provide a saved state.
func (s *Service) finalizePersistedFailure(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	pendingFinals []int,
	cause error,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
	localFinal []domain.ToolCallRecord,
) {
	conversationID := conv.ID()
	records, reconcileErr := s.reconciledFinalToolCalls(
		stream,
		conversationID,
		replyID,
		pendingFinals,
		localFinal,
		func(persisted *domain.Conversation) error {
			return persisted.FailAssistantReply(replyID, cause.Error(), s.clock(), stats)
		},
	)
	if reconcileErr != nil {
		s.logger.Warn("conversation: reconcile failed reply", "conversation", string(conversationID), "error", reconcileErr)
	}
	emitFinalToolCalls(stream, conversationID, replyID, records)
	failed := ReplyEvent{
		Kind:      ReplyFailed,
		MessageID: replyID,
		Err:       cause,
		Stats:     stats,
	}
	attachActivityUpdates(conv, &failed)
	s.emitTerminal(stream, conversationID, failed, entries)
}

func (s *Service) finishCancelled(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	pendingFinals []int,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
) {
	if err := conv.CancelAssistantReply(replyID, s.clock(), stats); err != nil {
		s.finishFailed(stream, conv, replyID, pendingFinals, err, nil, entries)
		return
	}
	localFinal := toolCallRecords(conv, replyID, pendingFinals)
	if err := s.saveTerminal(stream, conv, "conversation: save cancelled reply"); err != nil {
		records, reconcileErr := s.reconciledFinalToolCalls(
			stream,
			conv.ID(),
			replyID,
			pendingFinals,
			localFinal,
			func(persisted *domain.Conversation) error {
				return persisted.CancelAssistantReply(replyID, s.clock(), stats)
			},
		)
		if reconcileErr != nil {
			s.logger.Warn(
				"conversation: reconcile cancelled reply",
				"conversation",
				string(conv.ID()),
				"error",
				reconcileErr,
			)
			emitFinalToolCalls(stream, conv.ID(), replyID, records)
			failed := ReplyEvent{
				Kind:      ReplyFailed,
				MessageID: replyID,
				Err:       err,
				Stats:     stats,
			}
			attachActivityUpdates(conv, &failed)
			s.emitTerminal(stream, conv.ID(), failed, entries)
			return
		}
		emitFinalToolCalls(stream, conv.ID(), replyID, records)
	} else {
		emitFinalToolCalls(stream, conv.ID(), replyID, localFinal)
	}
	cancelled := ReplyEvent{
		Kind:      ReplyCancelled,
		MessageID: replyID,
		Stats:     stats,
	}
	attachActivityUpdates(conv, &cancelled)
	s.emitTerminal(stream, conv.ID(), cancelled, entries)
}

// reconciledFinalToolCalls reconciles a terminal state against the persisted
// aggregate and returns the final tool-call snapshots to emit, falling back
// to the locally finalized records when reconciliation fails.
func (s *Service) reconciledFinalToolCalls(
	stream *replyStream,
	conversationID domain.ConversationID,
	replyID domain.MessageID,
	pendingFinals []int,
	localFinal []domain.ToolCallRecord,
	transition func(*domain.Conversation) error,
) ([]domain.ToolCallRecord, error) {
	persisted, err := s.reconcilePersistedTerminal(stream, conversationID, transition)
	if err != nil {
		return localFinal, err
	}
	return toolCallRecords(persisted, replyID, pendingFinals), nil
}

// saveTerminal persists the local terminal state and drains its domain events;
// a failure is logged and left to the caller to reconcile.
func (s *Service) saveTerminal(stream *replyStream, conv *domain.Conversation, warnMsg string) error {
	err := s.store.Save(context.WithoutCancel(stream.ctx), conv)
	s.drainEvents(conv)
	if err != nil {
		s.logger.Warn(warnMsg, "conversation", string(conv.ID()), "error", err)
	}
	return err
}

// emitTerminal records usage and publishes the single terminal event.
func (s *Service) emitTerminal(
	stream *replyStream,
	conversationID domain.ConversationID,
	event ReplyEvent,
	entries []ports.UsageEntry,
) {
	event.ConversationID = conversationID
	s.recordUsage(conversationID, event.MessageID, entries)
	stream.emitCritical(event)
}

// finishUnpersisted claims the terminal outcome and publishes the matching
// terminal event without saving either conversation: an exchange commit could
// not be reconciled, so writing the origin could overwrite the persisted owner.
func (s *Service) finishUnpersisted(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	pendingFinals []int,
	cause error,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
) {
	if s.beforeTerminalClaim != nil {
		s.beforeTerminalClaim()
	}
	outcome, claimed := stream.claim.claim(terminalFailed)
	if !claimed {
		return
	}
	localFinal := toolCallRecords(conv, replyID, pendingFinals)
	switch outcome {
	case terminalCancelled:
		if err := conv.CancelAssistantReply(replyID, s.clock(), stats); err == nil {
			localFinal = toolCallRecords(conv, replyID, pendingFinals)
		}
		emitFinalToolCalls(stream, conv.ID(), replyID, localFinal)
		cancelled := ReplyEvent{
			Kind:      ReplyCancelled,
			MessageID: replyID,
			Stats:     stats,
		}
		attachActivityUpdates(conv, &cancelled)
		s.emitTerminal(stream, conv.ID(), cancelled, entries)
	default:
		if err := conv.FailAssistantReply(replyID, cause.Error(), s.clock(), stats); err == nil {
			localFinal = toolCallRecords(conv, replyID, pendingFinals)
		}
		emitFinalToolCalls(stream, conv.ID(), replyID, localFinal)
		failed := ReplyEvent{
			Kind:      ReplyFailed,
			MessageID: replyID,
			Err:       cause,
			Stats:     stats,
		}
		attachActivityUpdates(conv, &failed)
		s.emitTerminal(stream, conv.ID(), failed, entries)
	}
}

func (s *Service) reconcilePersistedTerminal(
	stream *replyStream,
	conversationID domain.ConversationID,
	transition func(*domain.Conversation) error,
) (*domain.Conversation, error) {
	ctx := context.WithoutCancel(stream.ctx)
	persisted, err := s.store.Get(ctx, conversationID)
	if err != nil {
		return nil, fmt.Errorf("load persisted conversation: %w", err)
	}
	if err := transition(persisted); err != nil {
		return nil, fmt.Errorf("apply persisted terminal state: %w", err)
	}
	if err := s.store.Save(ctx, persisted); err != nil {
		return nil, fmt.Errorf("save persisted terminal state: %w", err)
	}
	s.drainEvents(persisted)
	return persisted, nil
}

func messageFinalText(conv *domain.Conversation, id domain.MessageID) string {
	if msg, ok := conv.Message(id); ok {
		if msg.Activity() == nil {
			return msg.Text()
		}
		return msg.FinalText()
	}
	return ""
}

const usageRecordTimeout = 2 * time.Second

func (s *Service) recordUsage(
	conversationID domain.ConversationID,
	messageID domain.MessageID,
	entries []ports.UsageEntry,
) {
	if s.usage == nil || len(entries) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), usageRecordTimeout)
	defer cancel()
	if err := s.usage.RecordUsage(ctx, conversationID, messageID, entries); err != nil {
		s.logger.Warn(
			"usage: record reply",
			"conversation", string(conversationID),
			"message", string(messageID),
			"error", err,
		)
	}
}
