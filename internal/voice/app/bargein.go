package app

import (
	"context"
	"fmt"
	"strings"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func (s *Service) startArbiter(transcriptText string) {
	if s.arbiter == nil {
		// The session only enters arbitrating when constructed WithArbiter(true);
		// a missing arbiter still degrades deterministically to yield.
		if err := s.session.InterruptionDecided(domain.InterruptionYield, s.clock()); err == nil {
			s.discardDomainEvents()
			s.emitState("")
			s.emitInterruption(domain.InterruptionYield, transcriptText, "", "", "")
			s.yieldToPhrase(transcriptText, "")
		}
		return
	}
	convID := s.conversationID
	currentReply := ""
	if s.turn != nil {
		convID = s.turn.conversationID
		currentReply = s.turn.accumulated.String()
	}
	baseCtx, baseCancel := context.WithCancel(s.ctx)
	arbCtx, timeoutCancel := context.WithTimeout(baseCtx, s.cfg.arbiterTimeout)
	cancel := func() {
		timeoutCancel()
		baseCancel()
	}
	attempt := &captureAttempt{
		interrupting: true,
		transcript:   transcriptText,
		ctx:          arbCtx,
		cancel:       cancel,
	}
	s.attempt = attempt
	arbiter := s.arbiter
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		contextText := ""
		conv, err := s.deps.Conversations.GetConversation(arbCtx, convdomain.ConversationID(convID))
		if err != nil {
			if arbCtx.Err() == nil {
				s.logger.Warn("voice: arbiter context conversation", "error", err)
			}
		} else {
			contextText = formatConversationContext(conv)
		}
		var (
			result ports.ArbiterResult
			decErr error
		)
		if err := arbCtx.Err(); err != nil {
			decErr = err
		} else {
			result, decErr = arbiter.Decide(arbCtx, ports.ArbiterInput{
				Context:      contextText,
				CurrentReply: currentReply,
				UserPhrase:   transcriptText,
			})
		}
		_ = s.post(s.ctx, func() { s.completeArbiter(attempt, result, decErr) })
	}()
}

func (s *Service) completeArbiter(attempt *captureAttempt, result ports.ArbiterResult, err error) {
	if s.stopping || s.attempt != attempt {
		return
	}
	s.attempt = nil
	attempt.cancel()
	if s.session.State() != domain.VoiceArbitrating {
		return
	}
	decision, emotion, style, retort := normalizeArbiterResult(result, err)
	if err != nil {
		s.logger.Warn("voice: arbiter failed, yielding", "error", err)
	}
	s.emitInterruption(decision, attempt.transcript, emotion, style, retort)
	if dErr := s.session.InterruptionDecided(decision, s.clock()); dErr != nil {
		s.logger.Warn("voice: interruption decided", "error", dErr)
		return
	}
	s.discardDomainEvents()
	s.emitState("")
	switch decision {
	case domain.InterruptionYield:
		s.yieldToPhrase(attempt.transcript, "")
	case domain.InterruptionContinue:
		s.queuePending(attempt.transcript, directiveFrom(emotion, style))
		s.settleSpeakingAfterBargeIn()
	case domain.InterruptionRetort:
		s.queuePending(attempt.transcript, directiveFrom(emotion, style))
		convID := s.conversationID
		if s.turn != nil {
			convID = s.turn.conversationID
		}
		s.cancelCurrentTurn(func() { s.startRetort(convID, retort) })
	}
}

func normalizeArbiterResult(result ports.ArbiterResult, err error) (domain.InterruptionDecision, string, string, string) {
	if err != nil {
		return domain.InterruptionYield, "", "", ""
	}
	decision := domain.InterruptionDecision(result.Decision)
	if dErr := decision.Validate(); dErr != nil {
		return domain.InterruptionYield, "", "", ""
	}
	emotion := strings.TrimSpace(result.Emotion)
	style := strings.TrimSpace(result.Style)
	retort := strings.TrimSpace(result.Retort)
	switch decision {
	case domain.InterruptionContinue:
		return decision, emotion, style, ""
	case domain.InterruptionRetort:
		if retort == "" {
			return domain.InterruptionYield, "", "", ""
		}
		return decision, emotion, style, retort
	default:
		return domain.InterruptionYield, "", "", ""
	}
}

func formatConversationContext(conv convdomain.Conversation) string {
	messages := conv.Messages()
	const maxMessages = 12
	start := len(messages) - maxMessages
	if start < 0 {
		start = 0
	}
	lines := make([]string, 0, len(messages)-start)
	for _, message := range messages[start:] {
		text := strings.TrimSpace(message.Text())
		if text == "" {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s: %s", message.Role(), text))
	}
	return strings.Join(lines, "\n")
}

func (s *Service) startRetort(convID, retortText string) {
	if s.stopping {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		messageID, err := s.deps.Conversations.RecordAssistantMessage(s.ctx, convdomain.ConversationID(convID), retortText)
		if !s.post(s.ctx, func() { s.completeRetortRecorded(convID, retortText, string(messageID), err) }) {
			return
		}
	}()
}

func (s *Service) completeRetortRecorded(convID, retortText, messageID string, err error) {
	if s.stopping {
		return
	}
	if err != nil {
		s.logger.Warn("voice: record retort failed", "error", err)
		// No assistant message was recorded, so the terminal failure carries an
		// empty MessageID; emitReplyFailed keeps one-terminal-per-message rules.
		failed := &turnState{conversationID: convID}
		s.emitReplyFailed(failed, "", err.Error())
		if s.session.State() == domain.VoiceSpeaking {
			if fErr := s.session.SpeakingFailed(s.clock()); fErr != nil {
				s.logger.Warn("voice: mark speaking failed", "error", fErr)
				return
			}
			s.discardDomainEvents()
			s.emitStateError("failed to record retort")
			s.resetVADIfListening()
			s.maybeStartPending()
		}
		return
	}
	if s.session.State() != domain.VoiceSpeaking || s.turn != nil {
		return
	}
	// TTS port has no emotion/style fields: emotion/style go to the
	// voice.interruption event and the next phrase's Directive; the retort
	// itself is spoken as plain text through the shared TTS/playback path.
	turn := &turnState{
		conversationID:  convID,
		streamSettled:   true,
		speakingStarted: true,
		messageID:       messageID,
	}
	s.turn = turn
	s.emitReplyDone(turn, messageID, retortText)
	pb := s.startPlaybackWorker(turn, true)
	pb.phraseCh <- retortText
	close(pb.phraseCh)
}
