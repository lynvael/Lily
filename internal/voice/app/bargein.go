package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func (s *Service) startArbiter(sttAttempt *captureAttempt) {
	transcriptText := sttAttempt.transcript
	cfg := sttAttempt.arbiterConfig
	if strings.TrimSpace(string(cfg.DecisionProfileID)) == "" || s.arbiter == nil {
		s.fallbackYield(transcriptText)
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
		interrupting:  true,
		transcript:    transcriptText,
		arbiterConfig: cfg,
		hasArbiter:    true,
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
				SessionID:      sessionID,
				ProfileID:      cfg.DecisionProfileID,
				Outcome:        decisionOutcome(decErr),
				Duration:       time.Since(started),
				Tokens:         decisionTokens(result.Usage),
				TokensKnown:    result.Usage != nil,
			})
		}
		_ = s.post(s.ctx, func() { s.completeArbiter(attempt, result, decErr) })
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

func (s *Service) fallbackYield(transcriptText string) {
	if s.session.State() != domain.VoiceArbitrating {
		return
	}
	if err := s.session.InterruptionDecided(domain.InterruptionYield, s.clock()); err != nil {
		s.logger.Warn("voice: interruption decided", "error", err)
		return
	}
	s.discardDomainEvents()
	s.emitState("")
	s.emitInterruption(domain.InterruptionYield, transcriptText)
	s.flushPendingAndSend([]string{transcriptText}, "")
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
	decision := normalizeArbiterResult(result, err)
	if err != nil {
		s.logger.Warn("voice: arbiter failed, yielding", "error", err)
	}
	s.emitInterruption(decision, attempt.transcript)
	if dErr := s.session.InterruptionDecided(decision, s.clock()); dErr != nil {
		s.logger.Warn("voice: interruption decided", "error", dErr)
		return
	}
	s.discardDomainEvents()
	s.emitState("")
	switch decision {
	case domain.InterruptionYield:
		s.flushPendingAndSend([]string{attempt.transcript}, "")
	case domain.InterruptionContinue:
		s.queuePending(attempt.transcript)
		s.settleSpeakingAfterBargeIn()
	case domain.InterruptionRetort:
		retortPrompt := strings.TrimSpace(attempt.arbiterConfig.RetortPrompt)
		if retortPrompt == "" {
			retortPrompt = ports.RetortPrompt
		}
		s.flushPendingAndSend([]string{attempt.transcript}, retortPrompt)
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
