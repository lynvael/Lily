package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func (s *Service) startArbiter(sttAttempt *captureAttempt) {
	transcriptText := sttAttempt.transcript
	cfg := sttAttempt.arbiterConfig
	sttUsage := sttAttempt.sttUsage
	sttAttempt.sttUsage = nil
	if strings.TrimSpace(string(cfg.DecisionProfileID)) == "" || s.arbiter == nil {
		s.fallbackYield(transcriptText, sttUsage)
		return
	}
	convID := s.conversationID
	currentReply := ""
	interruptedMessageID := ""
	if s.turn != nil {
		convID = s.turn.owner.current()
		currentReply = s.turn.accumulated.String()
		interruptedMessageID = s.turn.messageID
	}
	baseCtx, baseCancel := context.WithCancel(s.ctx)
	arbCtx, timeoutCancel := context.WithTimeout(baseCtx, s.cfg.arbiterTimeout)
	cancel := func() {
		timeoutCancel()
		baseCancel()
	}
	attempt := &captureAttempt{
		interrupting:  true,
		transcript:    transcriptText,
		arbiterConfig: cfg,
		hasArbiter:    true,
		sttUsage:      sttUsage,
		ctx:           arbCtx,
		cancel:        cancel,
	}
	s.attempt = attempt
	arbiter := s.arbiter
	sessionID := string(s.session.ID())
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		contextText := ""
		messages, err := s.deps.Conversations.Messages(arbCtx, convID, arbiterContextMessages)
		if err != nil {
			if arbCtx.Err() == nil {
				s.logger.Warn("voice: arbiter context conversation", "error", err)
			}
		} else {
			contextText = formatConversationContext(messages)
		}
		var (
			result ports.ArbiterResult
			decErr error
		)
		if err := arbCtx.Err(); err != nil {
			decErr = err
		} else {
			started := time.Now()
			result, decErr = arbiter.Decide(arbCtx, cfg, ports.ArbiterInput{
				Context:      contextText,
				CurrentReply: currentReply,
				UserPhrase:   transcriptText,
			})
			s.recordDecisionUsage(ports.DecisionUsageEntry{
				Kind:           ports.UsageKindDecision,
				ConversationID: convID,
				MessageID:      interruptedMessageID,
				SessionID:      sessionID,
				ProfileID:      cfg.DecisionProfileID,
				Outcome:        decisionOutcome(decErr),
				Duration:       time.Since(started),
				Tokens:         decisionTokens(result.Usage),
				TokensKnown:    result.Usage != nil,
				Detail:         buildDecisionDetail(result, decErr),
			})
		}
		if !s.post(s.ctx, func() { s.completeArbiter(attempt, result, decErr) }) {
			sttUsage.release(s, "")
		}
	}()
}

func decisionOutcome(err error) ports.UsageOutcome {
	if err == nil {
		return ports.UsageOutcomeOK
	}
	return ports.UsageOutcomeFailed
}

func decisionTokens(usage *ports.DecisionTokenUsage) ports.DecisionTokenUsage {
	if usage == nil {
		return ports.DecisionTokenUsage{}
	}
	return *usage
}

func (s *Service) fallbackYield(transcriptText string, usage *sttUsageHold) {
	if s.session.State() != domain.VoiceArbitrating {
		usage.release(s, "")
		return
	}
	if err := s.session.InterruptionDecided(domain.InterruptionYield, s.clock()); err != nil {
		s.logger.Warn("voice: interruption decided", "error", err)
		usage.release(s, "")
		return
	}
	s.discardDomainEvents()
	s.emitState("")
	s.emitInterruption(domain.InterruptionYield, transcriptText)
	s.flushPendingAndSend([]pendingUtterance{{text: transcriptText, usage: usage}}, "")
}

func (s *Service) completeArbiter(attempt *captureAttempt, result ports.ArbiterResult, err error) {
	usage := attempt.sttUsage
	if s.stopping || s.attempt != attempt {
		usage.release(s, "")
		return
	}
	s.attempt = nil
	attempt.cancel()
	if s.session.State() != domain.VoiceArbitrating {
		usage.release(s, "")
		return
	}
	decision := normalizeArbiterResult(result, err)
	if err != nil {
		s.logger.Warn("voice: arbiter failed, yielding", "error", err)
	}
	s.emitInterruption(decision, attempt.transcript)
	if dErr := s.session.InterruptionDecided(decision, s.clock()); dErr != nil {
		s.logger.Warn("voice: interruption decided", "error", dErr)
		usage.release(s, "")
		return
	}
	s.discardDomainEvents()
	s.emitState("")
	switch decision {
	case domain.InterruptionYield:
		s.flushPendingAndSend([]pendingUtterance{{text: attempt.transcript, usage: usage}}, "")
	case domain.InterruptionContinue:
		s.queuePending(pendingUtterance{text: attempt.transcript, usage: usage})
		s.settleSpeakingAfterBargeIn()
	case domain.InterruptionRetort:
		retortPrompt := strings.TrimSpace(attempt.arbiterConfig.RetortPrompt)
		if retortPrompt == "" {
			retortPrompt = ports.RetortPrompt
		}
		s.flushPendingAndSend([]pendingUtterance{{text: attempt.transcript, usage: usage}}, retortPrompt)
	}
}

func buildDecisionDetail(result ports.ArbiterResult, err error) *ports.DecisionDetail {
	detail := &ports.DecisionDetail{
		Effective: string(normalizeArbiterResult(result, err)),
		Fallback:  decisionFallbackCode(result, err),
	}
	answer := result.Answer
	if answer == nil {
		return detail
	}
	detail.QuestionKey = answer.QuestionKey
	detail.ModelChoice = answer.Choice
	detail.Confidence = answer.Confidence
	detail.Threshold = answer.Threshold
	detail.Probabilities = answer.Probabilities
	detail.Refusal = answer.Refusal
	detail.ResponseID = answer.ResponseID
	detail.Model = answer.Model
	detail.Provider = answer.Provider
	detail.Response = answer.RawResponse
	return detail
}

func decisionFallbackCode(result ports.ArbiterResult, err error) string {
	if err == nil {
		if dErr := domain.InterruptionDecision(result.Decision).Validate(); dErr != nil {
			return "invalid_response"
		}
		return ""
	}
	return decisionFallback(err)
}

func decisionFallback(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, ports.ErrDecisionLowConfidence):
		return "low_confidence"
	case errors.Is(err, ports.ErrDecisionRefused):
		return "refused"
	case errors.Is(err, ports.ErrInvalidDecisionResponse):
		return "invalid_response"
	case errors.Is(err, ports.ErrRateLimited):
		return "rate_limited"
	case errors.Is(err, ports.ErrProviderUnauthorized):
		return "unauthorized"
	case errors.Is(err, ports.ErrInvalidRequest):
		return "invalid_request"
	default:
		return "provider_error"
	}
}

func normalizeArbiterResult(result ports.ArbiterResult, err error) domain.InterruptionDecision {
	if err != nil {
		return domain.InterruptionYield
	}
	decision := domain.InterruptionDecision(result.Decision)
	if dErr := decision.Validate(); dErr != nil {
		return domain.InterruptionYield
	}
	return decision
}

const arbiterContextMessages = 12

func formatConversationContext(messages []ports.DialogueMessage) string {
	lines := make([]string, 0, len(messages))
	for _, message := range messages {
		text := strings.TrimSpace(message.Text)
		if text == "" {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s: %s", message.Role, text))
	}
	return strings.Join(lines, "\n")
}
