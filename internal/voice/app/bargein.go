package app

import (
	"context"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func (s *Service) startArbiter(sttAttempt *captureAttempt) {
	transcriptText := sttAttempt.transcript
	preparation := sttAttempt.preparation
	sttUsage := sttAttempt.sttUsage
	sttAttempt.sttUsage = nil
	if preparation == nil || !preparation.Configured() {
		s.fallbackYield(transcriptText, sttUsage)
		return
	}
	currentReply := ""
	interruptedMessageID := ""
	if s.turn != nil {
		currentReply = s.turn.currentReplyText()
		interruptedMessageID = s.turn.messageID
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
		preparation:  preparation,
		hasArbiter:   true,
		sttUsage:     sttUsage,
		ctx:          arbCtx,
		cancel:       cancel,
	}
	s.attempt = attempt
	sessionID := string(s.session.ID())
	input := ports.InterruptionInput{
		CurrentReply: currentReply,
		UserPhrase:   transcriptText,
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		result := s.deps.Interruptions.Resolve(arbCtx, preparation, input)
		if result.Attempted {
			outcome := ports.UsageOutcomeOK
			if result.Failed {
				outcome = ports.UsageOutcomeFailed
			}
			s.recordDecisionUsage(ports.DecisionUsageEntry{
				Kind:        ports.UsageKindDecision,
				MessageID:   interruptedMessageID,
				SessionID:   sessionID,
				ProfileID:   result.ProfileID,
				Outcome:     outcome,
				Duration:    result.Duration,
				Tokens:      decisionTokens(result.Tokens),
				TokensKnown: result.Tokens != nil,
				Detail:      result.Detail,
			})
		}
		if !s.post(s.ctx, func() { s.completeArbiter(attempt, result) }) {
			sttUsage.release(s, "")
		}
	}()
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

func (s *Service) completeArbiter(attempt *captureAttempt, result ports.InterruptionResult) {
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
	decision := domain.InterruptionDecision(result.Decision)
	if result.Err != nil {
		s.logger.Warn("voice: arbiter failed, yielding", "error", result.Err)
	}
	if decision != domain.InterruptionSilence {
		s.emitInterruption(decision, attempt.transcript)
	}
	if dErr := s.session.InterruptionDecided(decision, s.clock()); dErr != nil {
		s.logger.Warn("voice: interruption decided", "error", dErr)
		usage.release(s, "")
		return
	}
	s.discardDomainEvents()
	switch decision {
	case domain.InterruptionYield:
		s.emitState("")
		s.flushPendingAndSend([]pendingUtterance{{text: attempt.transcript, usage: usage}}, "")
	case domain.InterruptionContinue:
		s.queuePending(pendingUtterance{text: attempt.transcript, usage: usage})
		if !s.normalizeSuppressedSpeaking("") {
			s.emitState("")
			s.settleSpeakingAfterBargeIn()
		}
	case domain.InterruptionRetort:
		s.emitState("")
		s.flushPendingAndSend(
			[]pendingUtterance{{text: attempt.transcript, usage: usage}},
			result.Directive,
		)
	case domain.InterruptionSilence:
		s.emitState("")
		s.flushPendingAndSilence(
			attempt.transcript,
			[]pendingUtterance{{text: attempt.transcript, usage: usage}},
		)
	}
}
