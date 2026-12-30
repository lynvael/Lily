package app

import (
	"context"
	"errors"
	"math"
	"time"
	"unicode/utf8"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

const (
	maxDraftFragments     = 16
	draftDuckFactor       = 0.25
	draftTooManyFragments = "too many fragments"
	draftSTTFailed        = "transcription failed"
)

// ErrDraftActive reports DismissVoiceDraft while automatic submission is armed.
var ErrDraftActive = errors.New("voice: draft is active")

// ErrDraftDraining reports an early DismissVoiceDraft while accepted fragments
// are still draining.
var ErrDraftDraining = errors.New("voice: draft is draining")

type draftFragment struct {
	seg domain.SpeechSegment
}

type draftState struct {
	model         domain.Draft
	generation    uint64
	cfg           domain.DraftConfig
	cfgKnown      bool
	queue         []*draftFragment
	inFlight      *draftFragment
	usages        []*sttUsageHold
	arbiter       *captureAttempt
	prepared      ports.InterruptionPreparation
	preparedTaken bool
	interrupting  bool
}

func draftConfigFromPreferences(prefs ports.CapturePreferences) domain.DraftConfig {
	fragmentMs := prefs.FragmentSilenceMs
	sendMs := prefs.SendSilenceMs
	if fragmentMs <= 0 {
		fragmentMs = domain.DefaultDraftFragmentSilenceMs
	}
	if sendMs <= 0 {
		sendMs = domain.DefaultDraftSendSilenceMs
	}
	cfg := domain.DraftConfig{FragmentSilenceMs: fragmentMs, SendSilenceMs: sendMs}
	if cfg.Validate() != nil {
		return domain.DraftConfig{
			FragmentSilenceMs: domain.DefaultDraftFragmentSilenceMs,
			SendSilenceMs:     domain.DefaultDraftSendSilenceMs,
		}
	}
	return cfg
}

func (s *Service) draftEventLocked() VoiceDraftEvent {
	snap := s.draft.model.Snapshot()
	return VoiceDraftEvent{
		Version:          snap.Version,
		Status:           snap.Status,
		Text:             snap.Text,
		CountdownMs:      snap.CountdownMs,
		AutoSend:         snap.AutoSend,
		Recoverable:      snap.Recoverable,
		PendingFragments: snap.PendingFragments,
		Error:            snap.Error,
	}
}

func (s *Service) publishDraftConfig() {
	if s.capture == nil {
		return
	}
	if s.draft.model.Active() && s.draft.model.AutoSend() && !s.draft.model.Recoverable() && s.draft.cfgKnown {
		cfg := s.draft.cfg
		s.capture.draftCfg.Store(&cfg)
		return
	}
	s.capture.draftCfg.Store(nil)
}

func (s *Service) emitDraft() {
	event := s.draftEventLocked()
	s.statusMu.Lock()
	s.status.Draft = event
	s.statusMu.Unlock()
	if s.draftSink == nil {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			s.logger.Error("voice: draft sink panic", "panic", recovered)
		}
	}()
	s.draftSink.VoiceDraft(event)
}

// GetVoiceDraft returns the current read-only draft snapshot.
func (s *Service) GetVoiceDraft() VoiceDraftEvent {
	s.statusMu.RLock()
	defer s.statusMu.RUnlock()
	return s.status.Draft
}

// DismissVoiceDraft clears a drained recoverable draft retained after Stop or
// an STT error. An active draft returns ErrDraftActive and a draining draft
// returns ErrDraftDraining, both unchanged.
func (s *Service) DismissVoiceDraft(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	result := make(chan error, 1)
	if !s.post(ctx, func() { result <- s.handleDismissVoiceDraft() }) {
		if err := ctx.Err(); err != nil {
			return err
		}
		return ErrStopped
	}
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-s.stopped:
		return ErrStopped
	}
}

func (s *Service) handleDismissVoiceDraft() error {
	if s.stopping {
		return ErrStopped
	}
	if !s.draft.model.Active() {
		return nil
	}
	if !s.draft.model.Recoverable() {
		return ErrDraftActive
	}
	if s.draftHasUnresolvedSTT() {
		return ErrDraftDraining
	}
	s.cancelDraftWork()
	s.releaseDraftUsages()
	s.clearDraftModel()
	s.restoreDuck()
	s.settleSessionAfterDraftDismiss()
	return nil
}

// cancelDraftWork cancels queued and in-flight draft work without releasing
// completed STT usage holds; callers decide whether the draft is kept.
func (s *Service) cancelDraftWork() {
	if s.draft.arbiter != nil {
		s.cancelDraftArbiterKeepDraft()
	}
	if s.attempt != nil && s.attempt.kind == attemptSTT && s.attempt.draftGen == s.draft.generation {
		s.attempt.cancel()
		s.attempt = nil
	}
	if s.draft.inFlight != nil {
		s.draft.inFlight = nil
	}
	s.draft.queue = nil
}

func (s *Service) releaseDraftUsages() {
	usages := s.draft.usages
	s.draft.usages = nil
	for _, hold := range usages {
		hold.release(s, "")
	}
}

func (s *Service) clearDraftModel() {
	s.draft.generation++
	s.draft.model.ClearDraft()
	s.draft.queue = nil
	s.draft.inFlight = nil
	s.draft.usages = nil
	s.draft.arbiter = nil
	s.draft.prepared = nil
	s.draft.preparedTaken = false
	s.draft.interrupting = false
	s.publishDraftConfig()
	s.emitDraft()
}

func (s *Service) takeDraftItem() (pendingUtterance, bool) {
	if !s.draft.model.Active() {
		return pendingUtterance{}, false
	}
	item := pendingUtterance{
		text:   s.draft.model.Text(),
		usages: append([]*sttUsageHold(nil), s.draft.usages...),
	}
	s.clearDraftModel()
	return item, true
}

func (s *Service) bargeInEnabled() bool {
	if s.capture == nil {
		return false
	}
	return s.capture.bargeIn.Load()
}

func (s *Service) activeDraftTurn() *turnState {
	turn := s.turn
	if turn == nil || turn.abandoned || turn.cancelRequested || turn.failureApplied {
		return nil
	}
	return turn
}

func (s *Service) startNewDraft(cfg domain.DraftConfig) {
	if s.draft.model.Active() {
		s.releaseDraftUsages()
	}
	s.cancelDraftWork()
	s.draft.generation++
	s.draft.cfg = cfg
	s.draft.cfgKnown = true
	s.draft.prepared = nil
	s.draft.preparedTaken = false
	s.draft.interrupting = false
	s.draft.model.StartSpeech(cfg)
}

func (s *Service) prepareInterruptionForDraft() ports.InterruptionPreparation {
	if s.draft.preparedTaken {
		return s.draft.prepared
	}
	s.draft.preparedTaken = true
	prep, err := s.deps.Interruptions.Prepare(s.ctx)
	if err != nil {
		s.logger.Warn("voice: read arbiter config", "error", err)
		s.draft.prepared = nil
		return nil
	}
	s.draft.prepared = prep
	return prep
}

func (s *Service) handleDraftSpeechStarted(p *capturePipeline, prefs ports.CapturePreferences, allowBargeIn bool) {
	if s.stopping || s.capture != p {
		return
	}
	state := s.session.State()
	if !allowBargeIn && s.hasActiveReply() {
		s.logger.Debug("voice: barge-in speech ignored", "reason", "barge-in disabled")
		return
	}
	if state == domain.VoiceIdle {
		return
	}
	if s.preserveRecoverableDraft() {
		s.logger.Debug("voice: speech deferred until recoverable draft is dismissed")
		return
	}
	// Renewed speech invalidates any pending arbitration decision but keeps
	// the draft text and accepted fragments.
	if s.draft.arbiter != nil {
		s.cancelDraftArbiterKeepDraft()
	}
	cfg := draftConfigFromPreferences(prefs)
	wasActive := s.draft.model.Active() && !s.draft.model.Recoverable() && s.draft.model.AutoSend()
	if !wasActive {
		s.startNewDraft(cfg)
	} else {
		s.draft.model.StartSpeech(cfg)
	}
	s.publishDraftConfig()
	// Session response-state transitions (draft status stays authoritative).
	switch state {
	case domain.VoiceListening:
		if s.turn == nil {
			if err := s.session.SpeechStarted(s.clock()); err != nil {
				s.logger.Warn("voice: speech started", "error", err)
			}
		}
	case domain.VoiceSpeaking:
		if s.turn != nil {
			if err := s.session.Interrupted(s.clock()); err != nil {
				s.logger.Warn("voice: barge-in interrupted", "error", err)
			} else {
				s.draft.interrupting = true
				s.prepareInterruptionForDraft()
			}
		}
	case domain.VoiceCapturing, domain.VoiceTranscribing, domain.VoiceArbitrating:
		// Already inside an active capture/arbitration.
	case domain.VoiceThinking:
		// Same interruption policy without changing the reply state.
	case domain.VoiceIdle:
	}
	if s.activeDraftTurn() != nil {
		s.prepareInterruptionForDraft()
	}
	if allowBargeIn && s.activeDraftTurn() != nil {
		s.setDuck(true)
	}
	s.emitDraft()
	s.discardDomainEvents()
	s.emitState("")
}

func (s *Service) draftHasUnresolvedSTT() bool {
	return s.draft.model.Pending() > 0 || s.draft.inFlight != nil || len(s.draft.queue) > 0
}

func (s *Service) handleDraftSpeechFrame(p *capturePipeline) {
	if s.stopping || s.capture != p {
		return
	}
	if !s.draft.model.Active() || !s.draft.model.AutoSend() || s.draft.model.Recoverable() {
		return
	}
	if s.draft.arbiter != nil {
		s.cancelDraftArbiterKeepDraft()
	}
	before := s.draft.model.Version()
	s.draft.model.SpeechFrame()
	if s.draft.model.Version() != before {
		s.emitDraft()
	}
}

func (s *Service) handleDraftSilenceFrame(p *capturePipeline, samples int64) {
	if s.stopping || s.capture != p {
		return
	}
	if !s.draft.model.Active() || !s.draft.model.AutoSend() || s.draft.model.Recoverable() {
		return
	}
	before := s.draft.model.Version()
	due := s.draft.model.SilenceFrame(samples)
	if s.draft.model.Version() != before {
		s.emitDraft()
	}
	if due {
		s.tryResolveDraft()
	}
}

func (s *Service) enqueueDraftFragment(seg domain.SpeechSegment) {
	if s.stopping {
		return
	}
	if !s.draft.model.Active() {
		cfg := s.draft.cfg
		if !s.draft.cfgKnown {
			cfg = draftConfigFromPreferences(ports.CapturePreferences{})
		}
		s.startNewDraft(cfg)
	}
	if s.draft.model.Recoverable() || !s.draft.model.AutoSend() {
		return
	}
	if s.draft.model.Pending() >= maxDraftFragments {
		s.logger.Warn("voice: draft fragment queue full")
		if !s.draft.model.Recoverable() {
			s.draft.model.DisableAutoSend(draftTooManyFragments)
			s.releaseDraftUsages()
			s.restoreDuck()
			s.publishDraftConfig()
			s.emitDraft()
			s.settleSessionAfterDraftError(draftTooManyFragments)
			s.startNextDraftFragment()
		}
		return
	}
	frag := &draftFragment{seg: seg}
	s.draft.queue = append(s.draft.queue, frag)
	s.draft.model.QueueFragment()
	s.emitDraft()
	s.startNextDraftFragment()
}

func (s *Service) startNextDraftFragment() bool {
	if s.stopping || s.draft.inFlight != nil || len(s.draft.queue) == 0 {
		return false
	}
	frag := s.draft.queue[0]
	s.draft.queue = s.draft.queue[1:]
	s.draft.inFlight = frag
	s.startDraftSTT(frag)
	return true
}

func (s *Service) startDraftSTT(frag *draftFragment) {
	ctx, cancel := context.WithCancel(s.ctx)
	rms, peak := segmentLevel(frag.seg.Samples)
	attempt := &captureAttempt{
		kind:          attemptSTT,
		ctx:           ctx,
		cancel:        cancel,
		draftGen:      s.draft.generation,
		fragment:      frag,
		audioDuration: samplesDuration(int64(len(frag.seg.Samples))),
		rms:           rms,
		peak:          peak,
	}
	s.attempt = attempt
	sessionID := string(s.session.ID())
	s.wg.Go(func() {
		defer cancel()
		start := time.Now()
		result := s.transcribe(ctx, frag.seg)
		attempt.elapsed = time.Since(start)
		attrs := []any{
			"interrupting", attempt.interrupting,
			"audio_duration_ms", attempt.audioDuration.Milliseconds(),
			"rms", attempt.rms,
			"peak", attempt.peak,
			"elapsed_ms", attempt.elapsed.Milliseconds(),
			"ok", result.err == nil,
		}
		if result.err != nil {
			attrs = append(attrs,
				"error", result.err,
				"empty", errors.Is(result.err, domain.ErrEmptyTranscript),
			)
		} else {
			attrs = append(attrs,
				"text_len", utf8.RuneCountInString(result.transcript.Text),
				"has_arbiter", attempt.hasArbiter,
			)
		}
		s.logger.Debug("voice: stt result", attrs...)
		sttOutcome := ports.UsageOutcomeOK
		if result.err != nil && !errors.Is(result.err, domain.ErrEmptyTranscript) {
			sttOutcome = ports.UsageOutcomeFailed
		}
		entry := ports.SpeechUsageEntry{
			Kind:      ports.UsageKindSTT,
			SessionID: sessionID,
			ProfileID: result.profileID,
			Outcome:   sttOutcome,
			Duration:  attempt.elapsed,
			AudioIn:   attempt.audioDuration,
		}
		if result.err != nil {
			s.recordSpeechUsage(entry)
			_ = s.post(s.ctx, func() { s.completeSTT(attempt, result, nil) })
			return
		}
		hold := newSTTUsageHold(entry)
		if !s.post(s.ctx, func() { s.completeSTT(attempt, result, hold) }) {
			hold.release(s, "")
		}
	})
}

// completeSTT consumes one sequential fragment STT result into the draft.
func (s *Service) completeSTT(attempt *captureAttempt, result sttResult, usage *sttUsageHold) {
	if s.stopping || s.attempt != attempt {
		usage.release(s, "")
		return
	}
	s.attempt = nil
	if attempt.kind != attemptSTT || attempt.fragment == nil ||
		!s.draft.model.Active() || attempt.draftGen != s.draft.generation ||
		s.draft.inFlight != attempt.fragment {
		usage.release(s, "")
		return
	}
	s.draft.inFlight = nil
	if result.err != nil {
		usage.release(s, "")
		if errors.Is(result.err, domain.ErrEmptyTranscript) {
			s.logger.Info("voice: empty transcript, no speech",
				"duration_ms", attempt.audioDuration.Milliseconds(),
				"rms", attempt.rms,
				"peak", attempt.peak,
				"elapsed_ms", attempt.elapsed.Milliseconds(),
			)
			s.draft.model.CompleteFragment("")
			s.restoreDuck()
			s.emitDraft()
			if s.draft.model.Empty() && !s.draft.model.Recoverable() && s.draft.model.Pending() == 0 &&
				len(s.draft.queue) == 0 && s.draft.inFlight == nil {
				s.finishEmptyDraft()
				return
			}
			if !s.startNextDraftFragment() {
				s.tryResolveDraft()
			}
			return
		}
		s.logger.Warn("voice: transcription failed",
			"error", result.err,
			"duration_ms", attempt.audioDuration.Milliseconds(),
			"rms", attempt.rms,
			"peak", attempt.peak,
			"elapsed_ms", attempt.elapsed.Milliseconds(),
		)
		wasRecoverable := s.draft.model.Recoverable()
		s.draft.model.FailFragment(draftSTTFailed)
		s.releaseDraftUsages()
		s.restoreDuck()
		s.publishDraftConfig()
		s.emitDraft()
		if !wasRecoverable {
			s.settleSessionAfterDraftError(draftSTTFailed)
		}
		s.startNextDraftFragment()
		return
	}
	text := result.transcript.Text
	if usage != nil {
		s.draft.usages = append(s.draft.usages, usage)
	}
	s.draft.model.CompleteFragment(text)
	if s.draft.model.Recoverable() {
		s.releaseDraftUsages()
	}
	s.emitDraft()
	if !s.startNextDraftFragment() {
		s.tryResolveDraft()
	}
}

func (s *Service) finishEmptyDraft() {
	if !s.draft.model.Active() {
		return
	}
	s.clearDraftModel()
	s.settleSessionAfterDraftEmpty()
}

func (s *Service) settleSessionAfterDraftEmpty() {
	state := s.session.State()
	transitioned := false
	switch state {
	case domain.VoiceCapturing:
		if err := s.session.SpeechDiscarded(s.clock()); err == nil {
			transitioned = true
		} else {
			s.logger.Warn("voice: speech discarded", "error", err)
		}
	case domain.VoiceTranscribing:
		if err := s.session.NoSpeechDetected(s.clock()); err == nil {
			transitioned = true
		} else {
			s.logger.Warn("voice: mark no speech detected", "error", err)
		}
	case domain.VoiceArbitrating:
		if err := s.session.AbortInterruption(s.clock()); err == nil {
			transitioned = true
		} else {
			s.logger.Warn("voice: abort interruption", "error", err)
		}
	case domain.VoiceListening, domain.VoiceThinking, domain.VoiceSpeaking, domain.VoiceIdle:
	}
	if transitioned {
		s.discardDomainEvents()
	}
	if !s.normalizeSuppressedSpeaking("") {
		s.emitState("")
		s.resetVADIfListening()
		s.settleSpeakingAfterBargeIn()
	}
}

func (s *Service) settleSessionAfterDraftError(errMsg string) {
	s.restoreDuck()
	state := s.session.State()
	transitioned := false
	switch state {
	case domain.VoiceCapturing:
		if err := s.session.SpeechDiscarded(s.clock()); err == nil {
			transitioned = true
		} else {
			s.logger.Warn("voice: speech discarded", "error", err)
		}
	case domain.VoiceTranscribing:
		if err := s.session.TranscriptionFailed(s.clock()); err == nil {
			transitioned = true
		} else {
			s.logger.Warn("voice: mark transcription failed", "error", err)
		}
	case domain.VoiceArbitrating:
		if err := s.session.AbortInterruption(s.clock()); err == nil {
			transitioned = true
		} else {
			s.logger.Warn("voice: abort interruption", "error", err)
		}
	case domain.VoiceListening, domain.VoiceThinking, domain.VoiceSpeaking, domain.VoiceIdle:
	}
	if transitioned {
		s.discardDomainEvents()
	}
	if !s.normalizeSuppressedSpeaking(errMsg) {
		s.emitState(errMsg)
		s.resetVADIfListening()
		s.settleSpeakingAfterBargeIn()
	}
}

func (s *Service) settleSessionAfterDraftDismiss() {
	s.restoreDuck()
	state := s.session.State()
	transitioned := false
	switch state {
	case domain.VoiceCapturing:
		if err := s.session.SpeechDiscarded(s.clock()); err == nil {
			transitioned = true
		} else {
			s.logger.Warn("voice: speech discarded", "error", err)
		}
	case domain.VoiceTranscribing:
		if err := s.session.NoSpeechDetected(s.clock()); err == nil {
			transitioned = true
		} else {
			s.logger.Warn("voice: no speech detected", "error", err)
		}
	case domain.VoiceArbitrating:
		if err := s.session.AbortInterruption(s.clock()); err == nil {
			transitioned = true
		} else {
			s.logger.Warn("voice: abort interruption", "error", err)
		}
	case domain.VoiceListening, domain.VoiceThinking, domain.VoiceSpeaking, domain.VoiceIdle:
	}
	if transitioned {
		s.discardDomainEvents()
		if !s.normalizeSuppressedSpeaking("") {
			s.emitState("")
			s.settleSpeakingAfterBargeIn()
		}
	}
	if s.capture != nil {
		if err := s.capture.resetVAD(); err != nil {
			s.logger.Warn("voice: reset vad after draft dismiss", "error", err)
		}
	}
}

func (s *Service) tryResolveDraft() {
	if s.stopping {
		return
	}
	if !s.draft.model.Active() || !s.draft.model.AutoSend() || s.draft.model.Recoverable() {
		return
	}
	if !s.draft.model.SendDue() || s.draft.model.Pending() > 0 || s.draft.inFlight != nil {
		return
	}
	if s.draft.arbiter != nil {
		return
	}
	text := s.draft.model.Text()
	if text == "" {
		s.finishEmptyDraft()
		return
	}
	turn := s.activeDraftTurn()
	if turn == nil {
		item, ok := s.takeDraftItem()
		if !ok || item.text == "" {
			return
		}
		s.restoreDuck()
		s.sendDraftOrdinary(item)
		return
	}
	if !s.bargeInEnabled() {
		item, ok := s.takeDraftItem()
		if !ok || item.text == "" {
			return
		}
		s.restoreDuck()
		s.queuePending(item)
		s.emitState("")
		return
	}
	prep := s.prepareInterruptionForDraft()
	if prep == nil || !prep.Configured() {
		if s.session.State() == domain.VoiceTranscribing && s.draft.interrupting {
			tr, err := domain.NewTranscript(text, "")
			if err == nil {
				if err := s.session.TranscriptReady(tr, false, s.clock()); err == nil {
					s.discardDomainEvents()
				}
			}
		}
		item, ok := s.takeDraftItem()
		if !ok || item.text == "" {
			return
		}
		s.applyDraftDecisionResult(
			domain.InterruptionYield,
			"",
			item,
			nil,
		)
		return
	}
	// Transition the legacy barge-in response state to arbitrating when the
	// draft began during speaking capture.
	if s.session.State() == domain.VoiceTranscribing && s.draft.interrupting {
		tr, err := domain.NewTranscript(text, "")
		if err == nil {
			if err := s.session.TranscriptReady(tr, true, s.clock()); err == nil {
				s.discardDomainEvents()
				s.emitState("")
			}
		}
	}
	s.startDraftArbiter(turn, prep, text)
}

func (s *Service) startDraftArbiter(turn *turnState, prep ports.InterruptionPreparation, text string) {
	baseCtx, baseCancel := context.WithCancel(s.ctx)
	arbCtx, timeoutCancel := context.WithTimeout(baseCtx, s.cfg.arbiterTimeout)
	cancel := func() {
		timeoutCancel()
		baseCancel()
	}
	usages := append([]*sttUsageHold(nil), s.draft.usages...)
	attempt := &captureAttempt{
		kind:          attemptArbiter,
		interrupting:  true,
		transcript:    text,
		preparation:   prep,
		hasArbiter:    true,
		usages:        usages,
		ctx:           arbCtx,
		cancel:        cancel,
		draftGen:      s.draft.generation,
		draftRevision: s.draft.model.Revision(),
		replyID:       turn.messageID,
	}
	s.attempt = attempt
	s.draft.arbiter = attempt
	sessionID := string(s.session.ID())
	input := ports.InterruptionInput{
		CurrentReply: turn.currentReplyText(),
		UserPhrase:   text,
	}
	s.wg.Go(func() {
		defer cancel()
		result := s.deps.Interruptions.Resolve(arbCtx, prep, input)
		if result.Attempted {
			outcome := ports.UsageOutcomeOK
			if result.Failed {
				outcome = ports.UsageOutcomeFailed
			}
			s.recordDecisionUsage(ports.DecisionUsageEntry{
				Kind:        ports.UsageKindDecision,
				MessageID:   attempt.replyID,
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
			if s.draft.arbiter == attempt {
				s.releaseUsageList(attempt.usages)
			}
		}
	})
}

func (s *Service) releaseUsageList(usages []*sttUsageHold) {
	for _, hold := range usages {
		hold.release(s, "")
	}
}

func (s *Service) cancelDraftArbiterKeepDraft() {
	attempt := s.draft.arbiter
	if attempt == nil {
		return
	}
	s.draft.arbiter = nil
	if s.attempt == attempt {
		s.attempt = nil
	}
	attempt.cancel()
}

// completeArbiter applies a decision only when the draft revision and reply
// identity still match the attempt; stale decisions are discarded.
func (s *Service) completeArbiter(attempt *captureAttempt, result ports.InterruptionResult) {
	if s.stopping || s.attempt != attempt {
		return
	}
	s.attempt = nil
	if s.draft.arbiter == attempt {
		s.draft.arbiter = nil
	}
	attempt.cancel()
	if !s.draft.model.Active() || s.draft.generation != attempt.draftGen {
		s.releaseUsageList(attempt.usages)
		return
	}
	if s.draft.model.Revision() != attempt.draftRevision {
		// Renewed speech invalidated this decision; keep the draft and wait
		// for the new combined draft to become ready.
		return
	}
	turn := s.activeDraftTurn()
	if turn == nil || turn.messageID != attempt.replyID {
		// Reply identity changed or finished naturally: discard the stale
		// decision and reconsider the combined draft against current state.
		s.draft.prepared = nil
		s.draft.preparedTaken = false
		s.tryResolveDraft()
		return
	}
	decision := domain.InterruptionDecision(result.Decision)
	if result.Err != nil {
		s.logger.Warn("voice: arbiter failed, yielding", "error", result.Err)
	}
	if decision != domain.InterruptionSilence {
		s.emitInterruption(decision, attempt.transcript)
	}
	item, ok := s.takeDraftItem()
	if !ok {
		s.releaseUsageList(attempt.usages)
		return
	}
	s.applyDraftDecisionTransition(decision, item, result)
}

func (s *Service) applyDraftDecisionResult(
	decision domain.InterruptionDecision,
	directive string,
	item pendingUtterance,
	result *ports.InterruptionResult,
) {
	if decision != domain.InterruptionSilence {
		s.emitInterruption(decision, item.text)
	}
	outcome := ports.InterruptionResult{
		Decision:  ports.ArbiterDecision(decision),
		Directive: directive,
	}
	if result != nil {
		outcome = *result
	}
	s.applyDraftDecisionTransition(decision, item, outcome)
}

// applyDraftDecisionTransition applies one interruption outcome and clears the
// draft before sending, queueing or appending the combined message.
func (s *Service) applyDraftDecisionTransition(
	decision domain.InterruptionDecision,
	item pendingUtterance,
	result ports.InterruptionResult,
) {
	state := s.session.State()
	s.restoreDuck()
	switch state {
	case domain.VoiceArbitrating:
		if err := s.session.InterruptionDecided(decision, s.clock()); err != nil {
			s.logger.Warn("voice: interruption decided", "error", err)
			s.releaseUsageList(item.usages)
			return
		}
		s.discardDomainEvents()
	case domain.VoiceSpeaking:
		if decision != domain.InterruptionContinue {
			if err := s.session.PlaybackStopped(s.clock()); err != nil {
				s.logger.Warn("voice: playback stopped", "error", err)
			}
			s.discardDomainEvents()
		}
	case domain.VoiceListening:
		if decision != domain.InterruptionContinue {
			if err := s.session.StartPendingTurn(s.clock()); err != nil {
				s.logger.Warn("voice: start pending turn after decision", "error", err)
			} else {
				s.discardDomainEvents()
			}
		}
	case domain.VoiceCapturing, domain.VoiceTranscribing:
		// Resolution paths leave these states before applying a decision.
	case domain.VoiceThinking, domain.VoiceIdle:
	}
	switch decision {
	case domain.InterruptionYield:
		s.emitState("")
		s.flushPendingAndSend([]pendingUtterance{item}, "")
	case domain.InterruptionContinue:
		s.queuePending(item)
		s.restoreDuck()
		if !s.normalizeSuppressedSpeaking("") {
			s.emitState("")
			s.settleSpeakingAfterBargeIn()
		}
	case domain.InterruptionRetort:
		s.emitState("")
		s.flushPendingAndSend([]pendingUtterance{item}, result.Directive)
	case domain.InterruptionSilence:
		s.emitState("")
		s.flushPendingAndSilence(item.text, []pendingUtterance{item})
	}
}

func (s *Service) sendDraftOrdinary(item pendingUtterance) {
	if item.text == "" {
		if len(item.usages) > 0 {
			s.releaseUsageList(item.usages)
		}
		return
	}
	tr, err := domain.NewTranscript(item.text, "")
	if err != nil {
		s.releaseUsageList(item.usages)
		return
	}
	transitioned := false
	switch s.session.State() {
	case domain.VoiceTranscribing:
		if err := s.session.TranscriptReady(tr, false, s.clock()); err == nil {
			s.discardDomainEvents()
			transitioned = true
		} else {
			s.logger.Warn("voice: transcript ready", "error", err)
		}
	case domain.VoiceListening:
		if err := s.session.StartPendingTurn(s.clock()); err == nil {
			s.discardDomainEvents()
			transitioned = true
		} else {
			s.logger.Warn("voice: start pending turn", "error", err)
		}
	case domain.VoiceArbitrating:
		if err := s.session.AbortInterruption(s.clock()); err == nil {
			s.discardDomainEvents()
			transitioned = true
			if s.session.State() == domain.VoiceListening {
				if err := s.session.StartPendingTurn(s.clock()); err == nil {
					s.discardDomainEvents()
				}
			} else if s.session.State() == domain.VoiceSpeaking {
				if err := s.session.PlaybackStopped(s.clock()); err == nil {
					s.discardDomainEvents()
				}
			}
		}
	case domain.VoiceSpeaking:
		if err := s.session.PlaybackStopped(s.clock()); err == nil {
			s.discardDomainEvents()
			transitioned = true
		}
	case domain.VoiceThinking:
	case domain.VoiceIdle, domain.VoiceCapturing:
	}
	if transitioned {
		s.emitState("")
	}
	s.sendVoiceTurn([]pendingUtterance{item}, "")
}

// handleBargeInDisabled ends an in-flight interruption when the user turns
// barge-in off: accepted draft fragments are retained as recoverable without
// automatic submission, STT continues draining, playback is restored and the
// response state is left intact. Ordinary dictation is untouched.
func (s *Service) handleBargeInDisabled(p *capturePipeline) {
	if s.stopping || s.capture != p || !s.hasActiveReply() {
		return
	}
	state := s.session.State()
	interruptingState := state == domain.VoiceCapturing ||
		state == domain.VoiceTranscribing ||
		state == domain.VoiceArbitrating
	if !s.draft.model.Active() && !interruptingState {
		return
	}
	if s.draft.arbiter != nil {
		s.cancelDraftArbiterKeepDraft()
	}
	if s.draft.model.Active() {
		switch {
		case s.draft.model.Recoverable():
			// Already recovered; ensure playback/state settle below.
		case s.draft.model.Empty() && s.draft.inFlight == nil && len(s.draft.queue) == 0:
			s.clearDraftModel()
		default:
			s.draft.model.DisableAutoSend("")
			s.releaseDraftUsages()
			s.publishDraftConfig()
			s.emitDraft()
			s.startNextDraftFragment()
		}
	}
	s.restoreDuck()
	transitioned := false
	switch state {
	case domain.VoiceCapturing:
		if err := s.session.SpeechDiscarded(s.clock()); err == nil {
			transitioned = true
		} else {
			s.logger.Warn("voice: speech discarded", "error", err)
		}
	case domain.VoiceTranscribing:
		if err := s.session.NoSpeechDetected(s.clock()); err == nil {
			transitioned = true
		} else {
			s.logger.Warn("voice: no speech detected", "error", err)
		}
	case domain.VoiceArbitrating:
		if err := s.session.AbortInterruption(s.clock()); err == nil {
			transitioned = true
		} else {
			s.logger.Warn("voice: abort interruption", "error", err)
		}
	case domain.VoiceListening, domain.VoiceThinking, domain.VoiceSpeaking, domain.VoiceIdle:
	}
	if transitioned {
		s.discardDomainEvents()
		if !s.normalizeSuppressedSpeaking("") {
			s.emitState("")
			s.resetVADIfListening()
			s.settleSpeakingAfterBargeIn()
		}
		return
	}
	s.settleSpeakingAfterBargeIn()
}

func (s *Service) stopDraftOnDisable() {
	if s.draft.arbiter != nil {
		s.cancelDraftArbiterKeepDraft()
	}
	s.restoreDuck()
	if !s.draft.model.Active() {
		return
	}
	if s.draft.model.Recoverable() || !s.draft.model.AutoSend() {
		s.emitDraft()
		return
	}
	if s.draft.model.Empty() && s.draft.inFlight == nil && len(s.draft.queue) == 0 {
		s.clearDraftModel()
		return
	}
	s.draft.model.DisableAutoSend("")
	s.releaseDraftUsages()
	s.publishDraftConfig()
	s.emitDraft()
	s.startNextDraftFragment()
}

func (s *Service) abortDraftForTypedTurn() bool {
	if s.preserveRecoverableDraft() {
		return false
	}
	if !s.draft.model.Active() && s.draft.arbiter == nil && s.attempt == nil {
		return false
	}
	changed := true
	s.cancelDraftWork()
	s.releaseDraftUsages()
	if s.attempt != nil {
		s.attempt.cancel()
		s.attempt = nil
	}
	if s.draft.model.Active() {
		s.clearDraftModel()
	} else {
		s.emitDraft()
	}
	s.restoreDuck()
	return changed
}

// preserveRecoverableDraft reports a recoverable draft (including accepted
// fragments still draining through STT) that survives typed turns until
// explicit dismissal or a new draft.
func (s *Service) preserveRecoverableDraft() bool {
	return s.draft.model.Active() && s.draft.model.Recoverable()
}

// ---- playback ducking ----

func (s *Service) effectiveVolume() float64 {
	volume := math.Float64frombits(s.volumeBits.Load())
	if s.duckActive {
		return volume * draftDuckFactor
	}
	return volume
}

func (s *Service) setDuck(active bool) {
	if s.duckActive == active {
		return
	}
	s.duckActive = active
	s.applyPlaybackVolume()
}

func (s *Service) restoreDuck() {
	if !s.duckActive {
		return
	}
	s.duckActive = false
	s.applyPlaybackVolume()
}

func (s *Service) applyPlaybackVolume() {
	if s.turn == nil || s.turn.playback == nil || s.turn.playback.stream == nil {
		return
	}
	if err := s.turn.playback.stream.SetVolume(s.effectiveVolume()); err != nil {
		s.logger.Warn("voice: apply playback volume", "error", err)
	}
}
