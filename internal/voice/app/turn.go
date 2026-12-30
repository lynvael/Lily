package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

type captureAttempt struct {
	interrupting  bool
	transcript    string
	preparation   ports.InterruptionPreparation
	hasArbiter    bool
	sttUsage      *sttUsageHold
	ctx           context.Context
	cancel        context.CancelFunc
	audioDuration time.Duration
	rms           float64
	peak          float64
	elapsed       time.Duration
}

type turnFailureKind int

const (
	turnFailureReply turnFailureKind = iota + 1
	turnFailurePlayback
)

type turnFailure struct {
	kind    turnFailureKind
	message string
	cause   error
}

type turnState struct {
	streamSettled   bool
	cancelRequested bool
	abandoned       bool
	ignoreEvents    bool
	deferredSend    *deferredSend

	terminalKind     ports.DialogueEventKind
	terminalReceived bool

	failure        *turnFailure
	failureApplied bool
	replyFailed    bool
	messageID      string

	accumulated      strings.Builder
	splitter         *SentenceSplitter
	speechSuppressed bool

	speechSignalled    bool
	speechFirstRound   bool
	speechBoundarySeen bool
	speechFed          bool
	speechText         strings.Builder
	sawAction          bool

	playback         *playbackRun
	playbackFinished bool
	speakingStarted  bool

	userMessageIDs  []string
	heldUsage       []pendingUtterance
	deferredPhrases []string
	deferredAck     chan struct{}
	admissionSeq    uint64
}

// voiceSendAttempt is one in-flight SendMessages call launched by voice.
// Loop-owned flags let an accepted text turn cancel stale attempts before they
// are admitted; the goroutine only holds the pointer and posts its result.
type voiceSendAttempt struct {
	cancel       context.CancelFunc
	items        []pendingUtterance
	accepted     bool
	stale        bool
	replyID      string
	userMessages []string
}

type playbackRun struct {
	ctx         context.Context
	cancel      context.CancelFunc
	phraseCh    chan string
	inputClosed bool
	stream      ports.PlaybackStream
	messageID   string
}

func (t *turnState) currentReplyText() string {
	if t == nil {
		return ""
	}
	if t.speechSignalled {
		return t.speechText.String()
	}
	return t.accumulated.String()
}

func eventHasAction(ev ports.DialogueEvent) bool {
	if ev.Kind == ports.DialogueToolCallEvent || ev.ToolCall != nil {
		return true
	}
	if ev.Speech != nil && ev.Speech.Signal == ports.SpeechSignalToolBoundary {
		return true
	}
	for _, entry := range ev.ActivityEntries {
		if entry.Kind == "action" {
			return true
		}
	}
	return false
}

func appendSpeechText(b *strings.Builder, text string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return
	}
	if b.Len() > 0 {
		existing := b.String()
		if !strings.HasSuffix(existing, " ") && !strings.HasSuffix(existing, "\n") {
			b.WriteString("\n")
		}
	}
	b.WriteString(trimmed)
}

func (s *Service) handleSpeechToolBoundary(turn *turnState, speech *ports.DialogueSpeech, ack chan struct{}) {
	closeAck := func() {
		if ack != nil {
			close(ack)
			ack = nil
		}
	}
	if turn == nil || speech == nil {
		closeAck()
		return
	}
	turn.speechSignalled = true
	turn.sawAction = true
	if turn.speechBoundarySeen || speech.Signal != ports.SpeechSignalToolBoundary {
		closeAck()
		return
	}
	turn.speechBoundarySeen = true
	turn.speechFirstRound = false
	if turn.speechSuppressed || turn.splitter == nil {
		closeAck()
		return
	}
	phrases := turn.splitter.Flush()
	if len(phrases) == 0 {
		closeAck()
		return
	}
	s.enqueuePhrases(turn, phrases, ack)
}

func (s *Service) handleSignalledDone(turn *turnState, ev ports.DialogueEvent, finalText string, ack chan struct{}) {
	closeAck := func() {
		if ack != nil {
			close(ack)
			ack = nil
		}
	}
	turn.speechSignalled = true
	speech := ev.Speech
	alreadyStreamed := true
	finalSpeechText := ""
	if speech != nil && speech.Signal == ports.SpeechSignalFinal {
		alreadyStreamed = speech.AlreadyStreamed
		finalSpeechText = speech.FinalText
	}
	var phrases []string
	if alreadyStreamed {
		phrases = append(phrases, turn.splitter.Flush()...)
		if len(phrases) == 0 && !turn.speechFed &&
			strings.TrimSpace(turn.speechText.String()) == "" {
			if strings.TrimSpace(finalSpeechText) != "" {
				phrases = append(phrases, turn.splitter.Write(finalSpeechText)...)
				phrases = append(phrases, turn.splitter.Flush()...)
				appendSpeechText(&turn.speechText, finalSpeechText)
			}
		}
	} else {
		phrases = append(phrases, turn.splitter.Flush()...)
		if strings.TrimSpace(finalSpeechText) != "" {
			phrases = append(phrases, turn.splitter.Write(finalSpeechText)...)
			phrases = append(phrases, turn.splitter.Flush()...)
			appendSpeechText(&turn.speechText, finalSpeechText)
		}
	}
	if len(phrases) == 0 && !turn.speakingStarted && !turn.sawAction {
		closeAck()
		s.logger.Warn("voice: reply is empty")
		s.abandonTurn(turn, "empty reply")
		return
	}
	if len(phrases) == 0 {
		closeAck()
		s.tryCloseTurnInput(turn)
		s.tryFinishSilentDone(turn)
		return
	}
	s.enqueuePhrases(turn, phrases, ack)
}

func (s *Service) tryFinishSilentDone(turn *turnState) bool {
	if turn == nil || s.turn != turn || turn.speechSuppressed {
		return false
	}
	if turn.failure != nil || turn.replyFailed || turn.cancelRequested || turn.abandoned || turn.failureApplied {
		return false
	}
	if turn.terminalKind != ports.DialogueDone || !turn.terminalReceived || !turn.streamSettled {
		return false
	}
	if turn.playback != nil || len(turn.deferredPhrases) > 0 || turn.deferredAck != nil {
		return false
	}
	switch s.session.State() {
	case domain.VoiceThinking:
		if err := s.session.ReplyFinished(s.clock()); err != nil {
			s.logger.Warn("voice: reply finished", "error", err)
			return false
		}
		s.discardDomainEvents()
	case domain.VoiceIdle, domain.VoiceListening:
	default:
		return false
	}
	s.completeTurn(turn)
	return true
}

func (s *Service) startSTT(
	seg domain.SpeechSegment,
	interrupting bool,
	preparation ports.InterruptionPreparation,
) {
	ctx, cancel := context.WithCancel(s.ctx)
	hasArbiter := interrupting && preparation != nil && preparation.Configured()
	rms, peak := segmentLevel(seg.Samples)
	attempt := &captureAttempt{
		interrupting:  interrupting,
		preparation:   preparation,
		hasArbiter:    hasArbiter,
		ctx:           ctx,
		cancel:        cancel,
		audioDuration: samplesDuration(int64(len(seg.Samples))),
		rms:           rms,
		peak:          peak,
	}
	s.attempt = attempt
	sessionID := string(s.session.ID())
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		start := time.Now()
		result := s.transcribe(ctx, seg)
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
	}()
}

type sttResult struct {
	transcript domain.Transcript
	profileID  engines.ProfileID
	err        error
}

func (s *Service) transcribe(ctx context.Context, seg domain.SpeechSegment) sttResult {
	profileID, err := s.deps.Profiles.ActiveSTTProfile(ctx)
	if err != nil {
		return sttResult{err: err}
	}
	if profileID == "" {
		return sttResult{err: ports.ErrNoActiveProfile}
	}
	transcriber, err := s.deps.Transcribers.Build(ctx, profileID)
	if err != nil {
		return sttResult{profileID: profileID, err: fmt.Errorf("voice: build transcriber: %w", err)}
	}
	defer func() {
		if cErr := transcriber.Close(); cErr != nil {
			s.logger.Warn("voice: close transcriber", "error", cErr)
		}
	}()
	out, err := transcriber.Transcribe(ctx, ports.TranscribeRequest{
		Audio: ports.AudioSegment{
			Samples:    seg.Samples,
			SampleRate: segmentSampleRate,
		},
		Language: "",
	})
	if err != nil {
		return sttResult{profileID: profileID, err: fmt.Errorf("voice: transcribe: %w", err)}
	}
	transcript, err := domain.NewTranscript(out.Text, out.Language)
	if err != nil {
		return sttResult{profileID: profileID, err: err}
	}
	return sttResult{transcript: transcript, profileID: profileID}
}

func (s *Service) completeSTT(attempt *captureAttempt, result sttResult, usage *sttUsageHold) {
	if s.stopping || s.attempt != attempt {
		usage.release(s, "")
		return
	}
	s.attempt = nil
	if result.err != nil {
		usage.release(s, "")
		if s.session.State() != domain.VoiceTranscribing {
			return
		}
		if errors.Is(result.err, domain.ErrEmptyTranscript) {
			// No speech recognized is an expected outcome, not a failure.
			s.logger.Info("voice: empty transcript, no speech",
				"duration_ms", attempt.audioDuration.Milliseconds(),
				"rms", attempt.rms,
				"peak", attempt.peak,
				"interrupting", attempt.interrupting,
				"elapsed_ms", attempt.elapsed.Milliseconds(),
			)
			if err := s.session.NoSpeechDetected(s.clock()); err != nil {
				s.logger.Warn("voice: mark no speech detected", "error", err)
				return
			}
			s.discardDomainEvents()
			if !s.normalizeSuppressedSpeaking("") {
				s.emitState("")
				s.resetVADIfListening()
				s.settleSpeakingAfterBargeIn()
			}
			return
		}
		s.logger.Warn("voice: transcription failed",
			"error", result.err,
			"duration_ms", attempt.audioDuration.Milliseconds(),
			"rms", attempt.rms,
			"peak", attempt.peak,
			"interrupting", attempt.interrupting,
			"elapsed_ms", attempt.elapsed.Milliseconds(),
		)
		if err := s.session.TranscriptionFailed(s.clock()); err != nil {
			s.logger.Warn("voice: mark transcription failed", "error", err)
			return
		}
		s.discardDomainEvents()
		if !s.normalizeSuppressedSpeaking("transcription failed") {
			s.emitState("transcription failed")
			s.resetVADIfListening()
			s.settleSpeakingAfterBargeIn()
		}
		return
	}
	if s.session.State() != domain.VoiceTranscribing {
		usage.release(s, "")
		return
	}
	if err := s.session.TranscriptReady(result.transcript, attempt.hasArbiter, s.clock()); err != nil {
		s.logger.Warn("voice: transcript ready", "error", err)
		usage.release(s, "")
		return
	}
	s.discardDomainEvents()
	s.emitState("")
	text := result.transcript.Text
	switch s.session.State() {
	case domain.VoiceThinking:
		if attempt.interrupting {
			s.emitInterruption(domain.InterruptionYield, text)
			s.flushPendingAndSend([]pendingUtterance{{text: text, usage: usage}}, "")
		} else {
			s.sendVoiceTurn([]pendingUtterance{{text: text, usage: usage}}, "")
		}
	case domain.VoiceArbitrating:
		attempt.transcript = text
		attempt.sttUsage = usage
		s.startArbiter(attempt)
	default:
		s.logger.Warn("voice: unexpected state after transcript", "state", string(s.session.State()))
		usage.release(s, "")
	}
}

func (s *Service) sendVoiceTurn(items []pendingUtterance, directive string) {
	if s.stopping || len(items) == 0 {
		s.flushPendingUsages(items)
		return
	}
	texts := make([]string, len(items))
	for i, item := range items {
		texts[i] = item.text
	}
	sendCtx, cancel := context.WithCancel(s.ctx)
	attempt := &voiceSendAttempt{cancel: cancel, items: items}
	s.voiceSends = append(s.voiceSends, attempt)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		replyID, err := s.deps.Conversations.SendMessages(sendCtx, texts, directive)
		if !s.post(s.ctx, func() { s.completeSend(attempt, replyID, err) }) {
			s.flushPendingUsages(items)
		}
	}()
}

func (s *Service) removeVoiceSend(attempt *voiceSendAttempt) bool {
	for i, tracked := range s.voiceSends {
		if tracked != attempt {
			continue
		}
		s.voiceSends = append(s.voiceSends[:i], s.voiceSends[i+1:]...)
		if len(s.voiceSends) == 0 {
			s.voiceSends = nil
		}
		return true
	}
	return false
}

// cancelPendingVoiceSends aborts voice sends that have not been accepted as a
// turn. An accepted text turn takes priority; canceled attempts never reach
// dialogue admission and their held STT usage stays unattributed.
func (s *Service) cancelPendingVoiceSends() {
	kept := s.voiceSends[:0]
	for _, attempt := range s.voiceSends {
		if attempt.accepted || attempt.stale {
			if attempt.accepted {
				kept = append(kept, attempt)
			}
			continue
		}
		attempt.stale = true
		attempt.cancel()
		s.flushPendingUsages(attempt.items)
	}
	s.voiceSends = kept
}

func (s *Service) markVoiceSendAccepted(ev ports.DialogueEvent) {
	for i := len(s.voiceSends) - 1; i >= 0; i-- {
		attempt := s.voiceSends[i]
		if attempt.accepted || attempt.stale {
			continue
		}
		attempt.accepted = true
		attempt.replyID = ev.MessageID
		attempt.userMessages = append([]string(nil), ev.UserMessageIDs...)
		return
	}
}

// sentenceSplitterConfig resolves the splitter config for one reply: a static
// override wins, otherwise the live preference is read with fallback to default.
func (s *Service) sentenceSplitterConfig() SentenceSplitterConfig {
	if s.cfg.haveSplitCfg {
		return s.cfg.splitCfg
	}
	readCtx, cancel := context.WithTimeout(s.ctx, 2*time.Second)
	limit, err := s.deps.Preferences.TTSPhraseLimitRunes(readCtx)
	cancel()
	switch {
	case err != nil:
		s.logger.Warn("voice: read tts phrase limit preference, using default", "error", err)
		return DefaultSentenceSplitterConfig()
	case limit <= 0:
		s.logger.Warn("voice: tts phrase limit preference out of range, using default", "limit", limit)
		return DefaultSentenceSplitterConfig()
	default:
		return SentenceSplitterConfig{SoftLimitRunes: limit}
	}
}

func (s *Service) completeSend(attempt *voiceSendAttempt, replyID string, sendErr error) {
	tracked := s.removeVoiceSend(attempt)
	items := attempt.items
	if s.stopping {
		s.flushPendingUsages(items)
		return
	}
	if attempt.stale || !tracked {
		s.flushPendingUsages(items)
		return
	}
	if sendErr != nil {
		s.logger.Warn("voice: send message failed", "error", sendErr)
		s.flushPendingUsages(items)
		s.failSendTurn()
		return
	}
	if replyID == "" {
		replyID = attempt.replyID
	}
	if replyID == "" {
		s.logger.Warn("voice: send message returned empty reply id")
		s.flushPendingUsages(items)
		s.failSendTurn()
		return
	}
	var turn *turnState
	if s.turn != nil && s.turn.messageID == replyID {
		turn = s.turn
	} else if existing := s.turns[replyID]; existing != nil {
		turn = existing
		if s.turn == nil {
			s.turn = existing
		}
	} else if !attempt.accepted {
		turn = s.ensureTurn(replyID, 0)
	}
	if turn == nil {
		if attempt.accepted {
			for i, item := range items {
				messageID := ""
				if i < len(attempt.userMessages) {
					messageID = attempt.userMessages[i]
				}
				item.usage.release(s, messageID)
			}
			for _, item := range items {
				s.emitTranscript(item.text)
			}
			return
		}
		s.logger.Warn("voice: send completed while another turn is active")
		s.flushPendingUsages(items)
		return
	}
	turn.heldUsage = append(turn.heldUsage, items...)
	for _, item := range items {
		s.emitTranscript(item.text)
	}
	messageIDs := turn.userMessageIDs
	if len(messageIDs) == 0 && len(attempt.userMessages) > 0 {
		messageIDs = attempt.userMessages
	}
	if len(messageIDs) > 0 {
		s.bindTurnUsage(turn, messageIDs)
	}
}

func (s *Service) failSendTurn() {
	if s.session.State() != domain.VoiceThinking {
		return
	}
	if err := s.session.ReplyFailed(s.clock()); err != nil {
		s.logger.Warn("voice: mark reply failed", "error", err)
		return
	}
	s.discardDomainEvents()
	s.emitState("failed to send message")
	s.resetVADIfListening()
	s.maybeStartPending()
}

// HandleReplyEvent delivers one shared reply-reader event to the voice
// service (text and STT turns alike). It blocks for backpressure when the
// reply needs playback phrases and the phrase queue is full.
func (s *Service) HandleReplyEvent(ev ports.DialogueEvent) {
	if s == nil {
		return
	}
	ack := make(chan struct{})
	if !s.post(s.ctx, func() { s.handleExternalReplyEvent(ev, ack) }) {
		return
	}
	select {
	case <-ack:
	case <-s.stopped:
	}
}

// HandleReplySettled reports that the shared reader reached EOF/error for
// replyID, so playback and deferred voice sends can settle.
func (s *Service) HandleReplySettled(replyID string, err error) {
	if s == nil {
		return
	}
	_ = s.post(s.ctx, func() {
		var turn *turnState
		if replyID != "" {
			turn = s.turns[replyID]
		}
		if turn == nil && replyID == "" {
			turn = s.turn
		}
		if turn == nil {
			return
		}
		s.handleReplySettled(turn, err)
		if turn != s.turn && replyID != "" {
			delete(s.turns, replyID)
		}
	})
}

// abortPendingVoiceInput cancels an in-flight capture, STT or arbitration
// attempt that has no accepted reply yet. A new accepted reply takes priority;
// late STT/arbiter callbacks observe the cleared attempt and cannot affect it.
func (s *Service) abortPendingVoiceInput() bool {
	switch s.session.State() {
	case domain.VoiceCapturing, domain.VoiceTranscribing, domain.VoiceArbitrating:
	default:
		return false
	}
	if s.attempt != nil {
		s.attempt.cancel()
		s.attempt.sttUsage.release(s, "")
		s.attempt = nil
	}
	s.captureBargeIn = false
	s.interruptionPreparation = nil
	if err := s.session.AbortPendingSpeech(s.clock()); err != nil {
		s.logger.Warn("voice: abort pending speech", "error", err)
		return false
	}
	s.discardDomainEvents()
	if s.capture != nil {
		if err := s.capture.resetVAD(); err != nil {
			s.logger.Warn("voice: reset vad after abort", "error", err)
		}
	}
	return true
}

func (s *Service) ensureTurn(replyID string, admissionSeq uint64) *turnState {
	if replyID == "" {
		return nil
	}
	if turn, ok := s.turns[replyID]; ok && turn != nil {
		if admissionSeq != 0 && turn.admissionSeq == 0 {
			turn.admissionSeq = admissionSeq
		}
		if s.turn == nil {
			s.turn = turn
		}
		return turn
	}
	if s.turn != nil {
		if s.turn.messageID == replyID {
			if admissionSeq != 0 && s.turn.admissionSeq == 0 {
				s.turn.admissionSeq = admissionSeq
			}
			s.turns[replyID] = s.turn
			return s.turn
		}
		superseded := admissionSeq != 0 && admissionSeq > s.turn.admissionSeq
		if !superseded &&
			!s.turn.terminalReceived && !s.turn.cancelRequested &&
			!s.turn.abandoned && s.turn.failure == nil {
			return nil
		}
		s.retireTurn(s.turn)
	}
	if s.abortPendingVoiceInput() {
		s.emitState("")
	}
	s.abortPendingSends()
	s.cancelPendingSilenceAppends()
	s.flushPendingUsages(s.pending)
	s.pending = nil
	speechSuppressed := !s.lilyVoiceEnabled() ||
		s.deps.Synthesizers == nil || s.deps.AudioOutput == nil
	var splitter *SentenceSplitter
	if !speechSuppressed {
		var err error
		splitter, err = NewSentenceSplitter(s.sentenceSplitterConfig())
		if err != nil {
			s.logger.Warn("voice: sentence splitter", "error", err)
			speechSuppressed = true
		}
	}
	turn := &turnState{
		messageID:        replyID,
		splitter:         splitter,
		speechSuppressed: speechSuppressed,
		admissionSeq:     admissionSeq,
	}
	s.turn = turn
	s.turns[replyID] = turn
	return turn
}

// retireTurn clears a terminal/cancelled turn before a new reply starts,
// detaching any residual playback without cancelling the new generation.
func (s *Service) retireTurn(turn *turnState) {
	if turn == nil {
		return
	}
	if s.turn == turn {
		s.turn = nil
	}
	s.closeDeferredAck(turn)
	s.detachPlayback(turn)
	s.flushTurnUsage(turn)
	s.abortPendingVoiceInput()
	switch s.session.State() {
	case domain.VoiceSpeaking:
		if err := s.session.PlaybackStopped(s.clock()); err == nil {
			s.discardDomainEvents()
			if err := s.session.ReplyFinished(s.clock()); err == nil {
				s.discardDomainEvents()
			}
		}
	case domain.VoiceThinking:
		if err := s.session.ReplyFinished(s.clock()); err == nil {
			s.discardDomainEvents()
		}
	case domain.VoiceIdle, domain.VoiceListening, domain.VoiceCapturing,
		domain.VoiceTranscribing, domain.VoiceArbitrating:
	}
	if s.playbackMessageID != "" {
		s.playbackMessageID = ""
	}
	s.emitState("")
	delete(s.turns, turn.messageID)
}

func (s *Service) handleExternalReplyEvent(ev ports.DialogueEvent, ack chan struct{}) {
	closeAck := func() {
		if ack != nil {
			close(ack)
			ack = nil
		}
	}
	if s.stopping {
		closeAck()
		return
	}
	if ev.AdmissionSeq != 0 {
		if ev.Kind == ports.DialogueStarted {
			if ev.AdmissionSeq < s.admissionSeq ||
				(ev.AdmissionSeq == s.admissionSeq &&
					(s.turn == nil || s.turn.messageID != ev.MessageID)) {
				closeAck()
				return
			}
		} else {
			if ev.AdmissionSeq != s.admissionSeq ||
				(s.turn != nil && s.turn.admissionSeq != 0 && s.turn.admissionSeq != ev.AdmissionSeq) {
				closeAck()
				return
			}
		}
	}
	var turn *turnState
	if ev.Kind == ports.DialogueStarted {
		if ev.MessageID == "" {
			closeAck()
			return
		}
		turn = s.ensureTurn(ev.MessageID, ev.AdmissionSeq)
		if turn == nil {
			closeAck()
			return
		}
		if ev.AdmissionSeq != 0 {
			s.admissionSeq = ev.AdmissionSeq
		}
		if ev.FromVoice {
			s.markVoiceSendAccepted(ev)
		} else {
			s.cancelPendingVoiceSends()
		}
	} else {
		if ev.MessageID != "" {
			turn = s.turns[ev.MessageID]
		}
		if turn == nil && s.turn != nil && (s.turn.messageID == ev.MessageID || ev.MessageID == "" || s.turn.messageID == "") {
			turn = s.turn
		}
	}
	if turn == nil {
		closeAck()
		return
	}
	s.handleReplyEvent(turn, ev, ack)
}

func (s *Service) handleReplyEvent(turn *turnState, ev ports.DialogueEvent, ack chan struct{}) {
	closeAck := func() {
		if ack != nil {
			close(ack)
			ack = nil
		}
	}
	if turn == nil {
		closeAck()
		return
	}
	if turn.cancelRequested || turn.abandoned || turn.ignoreEvents || turn.failure != nil || turn.replyFailed {
		s.flushTurnUsage(turn)
		closeAck()
		return
	}
	if s.turns[ev.MessageID] != nil && s.turns[ev.MessageID] != turn && ev.MessageID != "" {
		s.flushTurnUsage(turn)
		closeAck()
		return
	}
	if s.turn != turn && s.turns[ev.MessageID] != turn {
		s.flushTurnUsage(turn)
		closeAck()
		return
	}
	if turn.terminalReceived {
		s.flushTurnUsage(turn)
		closeAck()
		return
	}
	if eventHasAction(ev) {
		turn.sawAction = true
	}
	switch ev.Kind {
	case ports.DialogueStarted:
		if ev.MessageID != "" {
			turn.messageID = ev.MessageID
		}
		if ev.Speech != nil {
			turn.speechSignalled = true
			if ev.Speech.Signal == ports.SpeechSignalFirstRound {
				turn.speechFirstRound = true
			}
		}
		if len(ev.UserMessageIDs) > 0 {
			turn.userMessageIDs = append([]string(nil), ev.UserMessageIDs...)
			if len(turn.heldUsage) > 0 {
				s.bindTurnUsage(turn, turn.userMessageIDs)
			}
		}
		closeAck()
	case ports.DialogueReasoning:
		if ev.MessageID != "" {
			turn.messageID = ev.MessageID
		}
		closeAck()
	case ports.DialogueToolCallEvent:
		if ev.MessageID != "" {
			turn.messageID = ev.MessageID
		}
		if ev.Speech != nil && ev.Speech.Signal == ports.SpeechSignalToolBoundary {
			s.handleSpeechToolBoundary(turn, ev.Speech, ack)
			return
		}
		if ev.Speech != nil {
			turn.speechSignalled = true
		}
		closeAck()
	case ports.DialogueDelta:
		if ev.MessageID != "" {
			turn.messageID = ev.MessageID
		}
		if ev.Delta == "" {
			closeAck()
			return
		}
		turn.accumulated.WriteString(ev.Delta)
		if turn.speechSignalled && turn.speechFirstRound {
			turn.speechText.WriteString(ev.Delta)
		}
		if turn.speechSuppressed {
			closeAck()
			return
		}
		if turn.speechSignalled && !turn.speechFirstRound {
			closeAck()
			return
		}
		if strings.TrimSpace(ev.Delta) != "" {
			turn.speechFed = true
		}
		phrases := turn.splitter.Write(ev.Delta)
		if len(phrases) == 0 {
			closeAck()
			return
		}
		s.enqueuePhrases(turn, phrases, ack)
	case ports.DialogueDone:
		if ev.MessageID != "" {
			turn.messageID = ev.MessageID
		}
		turn.terminalReceived = true
		turn.terminalKind = ports.DialogueDone
		if turn.speechSuppressed {
			if turn.accumulated.Len() == 0 && ev.Text != "" {
				turn.accumulated.WriteString(ev.Text)
			}
			finalText := ev.Text
			if finalText == "" {
				finalText = turn.accumulated.String()
			}
			closeAck()
			if strings.TrimSpace(finalText) == "" && !turn.sawAction {
				s.logger.Warn("voice: reply is empty")
				s.abandonTurn(turn, "empty reply")
				return
			}
			s.tryFinishSuppressedTurn(turn)
			return
		}
		if turn.speechSignalled || ev.Speech != nil {
			finalText := ev.Text
			if turn.accumulated.Len() == 0 && ev.Text != "" {
				turn.accumulated.WriteString(ev.Text)
			}
			if finalText == "" {
				finalText = turn.accumulated.String()
			}
			s.handleSignalledDone(turn, ev, finalText, ack)
			return
		}
		var phrases []string
		if turn.accumulated.Len() == 0 && ev.Text != "" {
			turn.accumulated.WriteString(ev.Text)
			phrases = append(phrases, turn.splitter.Write(ev.Text)...)
		}
		phrases = append(phrases, turn.splitter.Flush()...)
		if len(phrases) == 0 && !turn.speakingStarted && !turn.sawAction {
			closeAck()
			s.logger.Warn("voice: reply is empty")
			s.abandonTurn(turn, "empty reply")
			return
		}
		if len(phrases) == 0 {
			closeAck()
			s.tryCloseTurnInput(turn)
			s.tryFinishSilentDone(turn)
			return
		}
		s.enqueuePhrases(turn, phrases, ack)
	case ports.DialogueFailed:
		if ev.MessageID != "" {
			turn.messageID = ev.MessageID
		}
		turn.terminalReceived = true
		turn.terminalKind = ports.DialogueFailed
		closeAck()
		if ev.Err != nil {
			s.logger.Warn("voice: reply failed", "error", ev.Err)
		}
		s.failTurn(turn, turnFailure{kind: turnFailureReply, message: "reply failed", cause: ev.Err})
	case ports.DialogueCancelled:
		if ev.MessageID != "" {
			turn.messageID = ev.MessageID
		}
		turn.terminalReceived = true
		turn.terminalKind = ports.DialogueCancelled
		closeAck()
		s.logger.Warn("voice: reply cancelled unexpectedly")
		s.failTurn(turn, turnFailure{kind: turnFailureReply, message: "reply cancelled"})
	default:
		s.logger.Warn("voice: unknown dialogue event", "kind", ev.Kind)
		closeAck()
	}
}

type ensurePlaybackResult int

const (
	ensurePlaybackReady ensurePlaybackResult = iota + 1
	ensurePlaybackStale
	ensurePlaybackFailed
	ensurePlaybackStateError
)

func (s *Service) enqueuePhrases(turn *turnState, phrases []string, ack chan struct{}) {
	closeAck := func() {
		if ack != nil {
			close(ack)
			ack = nil
		}
	}
	if turn == nil || s.turn != turn || turn.cancelRequested || turn.abandoned || turn.failure != nil || turn.replyFailed || turn.speechSuppressed {
		closeAck()
		return
	}
	if len(phrases) == 0 {
		closeAck()
		s.tryCloseTurnInput(turn)
		return
	}
	if turn.playback == nil {
		result, cause := s.ensurePlayback(turn)
		switch result {
		case ensurePlaybackReady:
		case ensurePlaybackStale, ensurePlaybackFailed:
			closeAck()
			return
		case ensurePlaybackStateError:
			closeAck()
			s.failTurn(turn, turnFailure{kind: turnFailureReply, message: "failed to start speaking", cause: cause})
			return
		}
	}
	pb := turn.playback
	if pb == nil || pb.inputClosed {
		closeAck()
		return
	}
	for i, phrase := range phrases {
		select {
		case pb.phraseCh <- phrase:
		default:
			turn.deferredPhrases = append(turn.deferredPhrases, phrases[i:]...)
			if ack != nil {
				turn.deferredAck = ack
			}
			return
		}
	}
	closeAck()
	s.tryCloseTurnInput(turn)
}

func (s *Service) handlePhraseConsumed(turn *turnState, pb *playbackRun) {
	if s.turn != turn || turn.playback != pb || pb.inputClosed {
		return
	}
	if turn.cancelRequested || turn.abandoned || turn.failure != nil || turn.speechSuppressed {
		return
	}
	for len(turn.deferredPhrases) > 0 {
		phrase := turn.deferredPhrases[0]
		select {
		case pb.phraseCh <- phrase:
			turn.deferredPhrases = turn.deferredPhrases[1:]
		default:
			return
		}
	}
	if turn.deferredAck != nil {
		ack := turn.deferredAck
		turn.deferredAck = nil
		close(ack)
	}
	s.tryCloseTurnInput(turn)
}

func (s *Service) tryCloseTurnInput(turn *turnState) {
	if turn == nil || s.turn != turn || turn.terminalKind != ports.DialogueDone || !turn.terminalReceived || !turn.streamSettled {
		return
	}
	if turn.failure != nil || turn.replyFailed || turn.cancelRequested || turn.abandoned || turn.speechSuppressed {
		return
	}
	if len(turn.deferredPhrases) > 0 || turn.deferredAck != nil {
		return
	}
	if turn.playback == nil || turn.playback.inputClosed {
		return
	}
	turn.playback.inputClosed = true
	close(turn.playback.phraseCh)
}

func (s *Service) ensurePlayback(turn *turnState) (ensurePlaybackResult, error) {
	if turn == nil || s.turn != turn || turn.cancelRequested || turn.abandoned || turn.speechSuppressed {
		return ensurePlaybackStale, nil
	}
	if turn.failure != nil {
		if turn.failure.kind == turnFailurePlayback {
			return ensurePlaybackFailed, turn.failure.cause
		}
		return ensurePlaybackStale, nil
	}
	if turn.playback != nil {
		return ensurePlaybackReady, nil
	}
	if turn.playbackFinished {
		return ensurePlaybackStale, nil
	}
	s.abortPendingVoiceInput()
	var err error
	if s.session.State() == domain.VoiceThinking {
		err = s.session.SpeakingStarted(s.clock())
	} else {
		err = s.session.BeginSpeech(s.clock())
	}
	if err != nil {
		s.logger.Warn("voice: speaking started", "error", err)
		return ensurePlaybackStateError, err
	}
	s.discardDomainEvents()
	turn.speakingStarted = true
	s.startPlaybackWorker(turn, false)
	s.emitState("")
	return ensurePlaybackReady, nil
}

func (s *Service) startPlaybackWorker(turn *turnState, singlePhrase bool) *playbackRun {
	ctx, cancel := context.WithCancel(s.ctx)
	pb := &playbackRun{
		ctx:       ctx,
		cancel:    cancel,
		phraseCh:  make(chan string, s.cfg.phraseQueueCapacity),
		messageID: turn.messageID,
	}
	turn.playback = pb
	turn.playbackFinished = false
	if s.turn == turn && pb.messageID != "" {
		s.playbackMessageID = pb.messageID
	}
	s.wg.Add(1)
	go s.runPlaybackWorker(turn, pb)
	if singlePhrase {
		pb.inputClosed = true
	}
	return pb
}

func (s *Service) runPlaybackWorker(turn *turnState, pb *playbackRun) {
	defer s.wg.Done()
	var (
		synth     ports.Synthesizer
		stream    ports.PlaybackStream
		voice     string
		profileID engines.ProfileID
		info      ports.PlaybackInfo
	)
	sessionID := string(s.session.ID())
	cleanup := func() {
		if stream != nil {
			_ = stream.Close()
			stream = nil
		}
		if synth != nil {
			if err := synth.Close(); err != nil {
				s.logger.Warn("voice: close synthesizer", "error", err)
			}
			synth = nil
		}
	}
	defer cleanup()
	for {
		var (
			phrase string
			ok     bool
		)
		select {
		case <-pb.ctx.Done():
			return
		case phrase, ok = <-pb.phraseCh:
		}
		if !ok {
			if stream != nil {
				if err := stream.Drain(pb.ctx); err != nil {
					cleanup()
					s.postPlaybackError(turn, pb, err)
					return
				}
			}
			cleanup()
			s.postPlaybackDone(turn, pb)
			return
		}
		if pb.ctx.Err() != nil {
			return
		}
		chars := utf8.RuneCountInString(phrase)
		if !s.postWait(pb.ctx, func() { s.handlePhraseConsumed(turn, pb) }) {
			return
		}
		if pb.ctx.Err() != nil {
			return
		}
		if synth == nil {
			var err error
			synth, voice, profileID, err = s.buildSynthesizer(pb.ctx)
			if err != nil {
				if pb.ctx.Err() != nil {
					cleanup()
					return
				}
				entry := newTTSUsageEntry(
					pb.messageID,
					sessionID,
					profileID,
				)
				entry.Outcome = speechOutcome(pb.ctx, err)
				entry.CharsIn = chars
				s.recordSpeechUsage(entry)
				cleanup()
				s.postPlaybackError(turn, pb, err)
				return
			}
		}
		if pb.ctx.Err() != nil {
			return
		}
		req := ports.SynthesizeRequest{
			Text:     phrase,
			Voice:    voice,
			Language: "",
			Speed:    0,
		}
		if streamingSynth, ok := synth.(ports.StreamingSynthesizer); ok {
			var err error
			stream, info, err = s.playStreamingPhrase(
				pb.ctx,
				turn,
				pb,
				streamingSynth,
				req,
				stream,
				info,
				profileID,
			)
			if err != nil {
				cleanup()
				s.postPlaybackError(turn, pb, err)
				return
			}
			continue
		}
		if pb.ctx.Err() != nil {
			return
		}
		started := time.Now()
		clip, err := synth.Synthesize(pb.ctx, req)
		duration := time.Since(started)
		if err != nil {
			entry := newTTSUsageEntry(
				pb.messageID,
				sessionID,
				profileID,
			)
			entry.Outcome = speechOutcome(pb.ctx, err)
			entry.Duration = duration
			entry.CharsIn = chars
			s.recordSpeechUsage(entry)
			cleanup()
			s.postPlaybackError(turn, pb, err)
			return
		}
		entry := newTTSUsageEntry(
			pb.messageID,
			sessionID,
			profileID,
		)
		entry.Outcome = ports.UsageOutcomeOK
		entry.Duration = duration
		entry.TTFT = duration
		entry.TTFTKnown = true
		entry.CharsIn = chars
		entry.AudioOut = pcmDuration(len(clip.Samples), clip.SampleRate)
		s.recordSpeechUsage(entry)
		if clip.Channels != 0 && clip.Channels != 1 {
			cleanup()
			s.postPlaybackError(turn, pb, fmt.Errorf("voice: unexpected clip channels %d", clip.Channels))
			return
		}
		if clip.SampleRate < audio.MinSampleRate || clip.SampleRate > audio.MaxSampleRate {
			cleanup()
			s.postPlaybackError(
				turn,
				pb,
				fmt.Errorf("voice: clip sample rate %d: %w", clip.SampleRate, audio.ErrInvalidSampleRate),
			)
			return
		}
		if stream == nil {
			stream, err = s.openPlaybackStream(turn, pb)
			if err != nil {
				cleanup()
				s.postPlaybackError(turn, pb, err)
				return
			}
			info = stream.Info()
			if err := validatePlaybackInfo(info); err != nil {
				cleanup()
				s.postPlaybackError(turn, pb, err)
				return
			}
		}
		pcm, err := audio.ToPlayback(clip.Samples, clip.SampleRate, info.SampleRate, info.Channels)
		if err != nil {
			cleanup()
			s.postPlaybackError(turn, pb, err)
			return
		}
		if err := stream.Write(pb.ctx, pcm); err != nil {
			cleanup()
			s.postPlaybackError(turn, pb, err)
			return
		}
	}
}

// playStreamingPhrase converts streamed mono chunks to the playback format
// and writes each converted chunk immediately (backpressured by Write),
// flushing the resampler tail after EOF.
func (s *Service) playStreamingPhrase(
	ctx context.Context,
	turn *turnState,
	pb *playbackRun,
	synth ports.StreamingSynthesizer,
	req ports.SynthesizeRequest,
	stream ports.PlaybackStream,
	info ports.PlaybackInfo,
	profileID engines.ProfileID,
) (streamOut ports.PlaybackStream, infoOut ports.PlaybackInfo, errOut error) {
	started := time.Now()
	chars := utf8.RuneCountInString(req.Text)
	sessionID := string(s.session.ID())
	var (
		ttft          time.Duration
		ttftKnown     bool
		audioOut      time.Duration
		gotFirstAudio bool
		attempted     bool
	)
	defer func() {
		if !attempted {
			return
		}
		entry := newTTSUsageEntry(
			pb.messageID,
			sessionID,
			profileID,
		)
		entry.Outcome = speechOutcome(ctx, errOut)
		entry.TTFT = ttft
		entry.TTFTKnown = ttftKnown
		entry.CharsIn = chars
		entry.AudioOut = audioOut
		s.recordSpeechUsage(entry)
	}()

	if ctx.Err() != nil {
		return stream, info, ctx.Err()
	}
	attempted = true
	clipStream, err := synth.SynthesizeStream(ctx, req)
	if err != nil {
		if clipStream != nil {
			if closeErr := clipStream.Close(); closeErr != nil {
				s.logger.Warn("voice: close synthesis stream", "error", closeErr)
			}
		}
		return stream, info, fmt.Errorf("voice: synthesize stream: %w", err)
	}
	if clipStream == nil {
		return stream, info, fmt.Errorf("voice: nil synthesis stream")
	}
	defer func() {
		if closeErr := clipStream.Close(); closeErr != nil {
			s.logger.Warn("voice: close synthesis stream", "error", closeErr)
		}
	}()

	var (
		converter *audio.PlaybackConverter
		chunkRate int
		pcmBuf    []float32
		opened    bool
		gotAudio  bool
	)
	for {
		chunk, recvErr := clipStream.Recv()
		if recvErr != nil {
			if errors.Is(recvErr, io.EOF) {
				break
			}
			if ctx.Err() != nil {
				return stream, info, ctx.Err()
			}
			if errors.Is(recvErr, context.Canceled) || errors.Is(recvErr, context.DeadlineExceeded) {
				return stream, info, recvErr
			}
			return stream, info, fmt.Errorf("voice: recv synthesis stream: %w", recvErr)
		}
		if len(chunk.Samples) == 0 {
			continue
		}
		if !gotFirstAudio {
			gotFirstAudio = true
			ttftKnown = true
			ttft = time.Since(started)
		}
		if chunk.SampleRate < audio.MinSampleRate || chunk.SampleRate > audio.MaxSampleRate {
			return stream, info, fmt.Errorf(
				"voice: stream sample rate %d: %w",
				chunk.SampleRate,
				audio.ErrInvalidSampleRate,
			)
		}
		audioOut += pcmDuration(len(chunk.Samples), chunk.SampleRate)
		if chunkRate == 0 {
			chunkRate = chunk.SampleRate
		} else if chunk.SampleRate != chunkRate {
			return stream, info, fmt.Errorf(
				"voice: stream sample rate changed from %d to %d",
				chunkRate,
				chunk.SampleRate,
			)
		}
		if !opened {
			if stream == nil {
				stream, err = s.openPlaybackStream(turn, pb)
				if err != nil {
					return stream, info, err
				}
				info = stream.Info()
				if err := validatePlaybackInfo(info); err != nil {
					return stream, info, err
				}
			}
			converter, err = audio.NewPlaybackConverter(chunkRate, info.SampleRate, info.Channels)
			if err != nil {
				return stream, info, err
			}
			opened = true
		}
		gotAudio = true
		pcmBuf, err = converter.Process(pcmBuf[:0], chunk.Samples)
		if err != nil {
			return stream, info, err
		}
		if len(pcmBuf) > 0 {
			if err := stream.Write(ctx, pcmBuf); err != nil {
				return stream, info, err
			}
		}
	}
	if !gotAudio {
		// No non-empty chunk would leave playback "speaking" silently.
		return stream, info, fmt.Errorf("voice: empty synthesis stream")
	}
	pcmBuf, err = converter.Flush(pcmBuf[:0])
	if err != nil {
		return stream, info, err
	}
	if len(pcmBuf) > 0 {
		if err := stream.Write(ctx, pcmBuf); err != nil {
			return stream, info, err
		}
	}
	return stream, info, nil
}

func (s *Service) buildSynthesizer(
	ctx context.Context,
) (ports.Synthesizer, string, engines.ProfileID, error) {
	profileID, err := s.deps.Profiles.ActiveTTSProfile(ctx)
	if err != nil {
		return nil, "", "", err
	}
	if profileID == "" {
		return nil, "", "", ports.ErrNoActiveProfile
	}
	synth, err := s.deps.Synthesizers.Build(ctx, profileID)
	if err != nil {
		return nil, "", profileID, fmt.Errorf("voice: build synthesizer: %w", err)
	}
	voice, err := s.deps.Preferences.TTSVoice(ctx)
	if err != nil {
		s.logger.Warn("voice: read tts voice preference, using default", "error", err)
		voice = ""
	}
	return synth, voice, profileID, nil
}

// isDeviceError reports whether a failed open was caused by the selected device
// (invalid ID or unavailable hardware) rather than by the requested format or
// another failure that a default-device retry would not fix.
func isDeviceError(err error) bool {
	return errors.Is(err, ports.ErrInvalidDevice) || errors.Is(err, ports.ErrDeviceUnavailable)
}

func validatePlaybackInfo(info ports.PlaybackInfo) error {
	if info.SampleRate < audio.MinSampleRate || info.SampleRate > audio.MaxSampleRate {
		return fmt.Errorf("voice: playback sample rate %d: %w", info.SampleRate, audio.ErrInvalidSampleRate)
	}
	if info.Channels < 1 {
		return fmt.Errorf("voice: playback channels %d: %w", info.Channels, audio.ErrInvalidChannels)
	}
	return nil
}

func (s *Service) openPlaybackStream(turn *turnState, pb *playbackRun) (ports.PlaybackStream, error) {
	// Known limitation: a playback stream opened before the mic is enabled
	// (DisableMic then EnableMic during speaking) keeps its original nil or
	// previous Reference; AEC gets no reference until the next playback stream
	// opens.
	ring := s.referenceRing.Load()
	deviceID, err := s.deps.Preferences.AudioOutputDevice(pb.ctx)
	if err != nil {
		s.logger.Warn("voice: read audio output device preference, using default", "error", err)
		deviceID = ""
	}
	request := ports.PlaybackRequest{
		SampleRate: s.cfg.playbackSampleRate,
		Channels:   s.cfg.playbackChannels,
		DeviceID:   deviceID,
	}
	if ring != nil {
		request.Reference = ring
	}
	stream, err := s.deps.AudioOutput.OpenPlayback(pb.ctx, request)
	if err != nil && deviceID != "" && isDeviceError(err) {
		// A selected output device may vanish between listing and playback:
		// fall back to the system default once instead of failing the turn.
		s.logger.Warn("voice: playback device unavailable, falling back to default", "device", deviceID, "error", err)
		request.DeviceID = ""
		stream, err = s.deps.AudioOutput.OpenPlayback(pb.ctx, request)
	}
	if err != nil {
		return nil, fmt.Errorf("voice: open playback: %w", err)
	}
	registered := s.postWait(pb.ctx, func() {
		if s.turn != turn || turn.playback != pb {
			return
		}
		pb.stream = stream
		volume := math.Float64frombits(s.volumeBits.Load())
		if err := stream.SetVolume(volume); err != nil {
			s.logger.Warn("voice: apply playback volume", "error", err)
		}
	})
	if !registered {
		_ = stream.Close()
		if err := pb.ctx.Err(); err != nil {
			return nil, err
		}
		return nil, ErrStopped
	}
	if ring != nil {
		if info := stream.Info(); validatePlaybackInfo(info) == nil {
			s.publishReferenceFormat(ring, info)
		}
	}
	return stream, nil
}

func (s *Service) postPlaybackError(turn *turnState, pb *playbackRun, err error) {
	if pb.ctx.Err() != nil {
		return
	}
	_ = s.post(s.ctx, func() { s.handlePlaybackError(turn, pb, err) })
}

func (s *Service) postPlaybackDone(turn *turnState, pb *playbackRun) {
	_ = s.post(s.ctx, func() { s.handlePlaybackDone(turn, pb) })
}

func (s *Service) handlePlaybackError(turn *turnState, pb *playbackRun, err error) {
	if s.stopping || s.turn != turn || turn.playback != pb {
		return
	}
	s.logger.Warn("voice: playback failed", "error", err)
	s.failTurn(turn, turnFailure{
		kind:    turnFailurePlayback,
		message: "speech synthesis failed",
		cause:   err,
	})
}

func (s *Service) handlePlaybackDone(turn *turnState, pb *playbackRun) {
	if s.stopping || s.turn != turn || turn.playback != pb {
		return
	}
	turn.playbackFinished = true
	idChanged := s.detachPlayback(turn)
	if turn.failure != nil {
		switch s.session.State() {
		case domain.VoiceSpeaking:
			s.applyTurnFailure(turn, *turn.failure)
		case domain.VoiceCapturing, domain.VoiceTranscribing, domain.VoiceArbitrating:
			if idChanged {
				s.emitState("")
			}
			return
		default:
			s.applyTurnFailure(turn, *turn.failure)
		}
		return
	}
	switch s.session.State() {
	case domain.VoiceSpeaking:
		s.finishSpeaking(turn)
	case domain.VoiceCapturing, domain.VoiceTranscribing, domain.VoiceArbitrating:
		// Barge-in is in flight; decide after the interruption decision.
		if idChanged {
			s.emitState("")
		}
	default:
		if s.turn == turn {
			s.turn = nil
		}
		if idChanged {
			s.emitState("")
		}
	}
}

func (s *Service) finishSpeaking(turn *turnState) {
	if s.session.State() != domain.VoiceSpeaking {
		return
	}
	if err := s.session.SpeakingFinished(s.clock()); err != nil {
		s.logger.Warn("voice: speaking finished", "error", err)
		return
	}
	s.discardDomainEvents()
	s.completeTurn(turn)
}

func (s *Service) completeTurn(turn *turnState) {
	if s.turn == turn {
		s.turn = nil
	}
	if turn != nil {
		s.closeDeferredAck(turn)
		delete(s.turns, turn.messageID)
	}
	if s.playbackMessageID != "" {
		s.playbackMessageID = ""
	}
	s.emitState("")
	s.resetVADIfListening()
	s.maybeStartPending()
}

// detachPlayback cancels and closes the turn's playback worker and clears the
// published playback identity when it belongs to this turn. It reports whether
// the published identity changed.
func (s *Service) detachPlayback(turn *turnState) bool {
	if turn == nil || turn.playback == nil {
		return false
	}
	pb := turn.playback
	turn.playback = nil
	idChanged := false
	if s.playbackMessageID != "" &&
		(s.turn == turn || (pb.messageID != "" && s.playbackMessageID == pb.messageID)) {
		s.playbackMessageID = ""
		idChanged = true
	}
	pb.cancel()
	if pb.stream != nil {
		_ = pb.stream.Close()
		pb.stream = nil
	}
	return idChanged
}

func (s *Service) cancelPlayback(turn *turnState) {
	if s.detachPlayback(turn) && !s.stopping {
		s.emitState("")
	}
}

// suppressTurnPlayback silences one turn without cancelling its generation.
func (s *Service) suppressTurnPlayback(turn *turnState) {
	if turn == nil || s.turn != turn || turn.speechSuppressed {
		return
	}
	turn.speechSuppressed = true
	idChanged := s.detachPlayback(turn)
	turn.splitter = nil
	s.closeDeferredAck(turn)
	transitioned := false
	if s.session.State() == domain.VoiceSpeaking {
		if err := s.session.PlaybackStopped(s.clock()); err != nil {
			s.logger.Warn("voice: playback stopped", "error", err)
		} else {
			s.discardDomainEvents()
			transitioned = true
		}
	}
	if turn.terminalKind == ports.DialogueDone && turn.terminalReceived && turn.streamSettled {
		if s.tryFinishSuppressedTurn(turn) {
			return
		}
	}
	if idChanged || transitioned {
		s.emitState("")
	}
}

// tryFinishSuppressedTurn completes a suppressed turn once its terminal event
// and stream settlement are both observed.
func (s *Service) tryFinishSuppressedTurn(turn *turnState) bool {
	if turn == nil || s.turn != turn || !turn.speechSuppressed {
		return false
	}
	if turn.failure != nil || turn.replyFailed || turn.cancelRequested || turn.abandoned || turn.failureApplied {
		return false
	}
	if turn.terminalKind != ports.DialogueDone || !turn.terminalReceived || !turn.streamSettled {
		return false
	}
	switch s.session.State() {
	case domain.VoiceThinking:
		if err := s.session.ReplyFinished(s.clock()); err != nil {
			s.logger.Warn("voice: reply finished", "error", err)
			return false
		}
		s.discardDomainEvents()
	case domain.VoiceIdle, domain.VoiceListening:
	default:
		return false
	}
	s.completeTurn(turn)
	return true
}

// normalizeSuppressedSpeaking converts a suppressed turn that returned to
// speaking after a barge-in path into thinking (or finishes it) without
// publishing a false speaking state.
func (s *Service) normalizeSuppressedSpeaking(errMsg string) bool {
	if s.session.State() != domain.VoiceSpeaking {
		return false
	}
	turn := s.turn
	if turn == nil || !turn.speechSuppressed {
		return false
	}
	if turn.failure != nil {
		s.applyTurnFailure(turn, *turn.failure)
		return true
	}
	if err := s.session.PlaybackStopped(s.clock()); err != nil {
		s.logger.Warn("voice: playback stopped", "error", err)
		return false
	}
	s.discardDomainEvents()
	if s.tryFinishSuppressedTurn(turn) {
		return true
	}
	s.emitState(errMsg)
	return true
}

func (s *Service) closeDeferredAck(turn *turnState) {
	if turn == nil {
		return
	}
	turn.deferredPhrases = nil
	if turn.deferredAck != nil {
		ack := turn.deferredAck
		turn.deferredAck = nil
		close(ack)
	}
}

func (s *Service) abandonTurn(turn *turnState, errMsg string) {
	s.failTurn(turn, turnFailure{kind: turnFailureReply, message: errMsg})
}

// failTurn records a reply or playback failure. During barge-in
// (capturing/transcribing/arbitrating) the failure is deferred so the turn and
// its playback stay alive until the interruption decision; otherwise it is
// applied immediately.
func (s *Service) failTurn(turn *turnState, fail turnFailure) {
	if s.stopping || turn == nil || turn.failureApplied {
		return
	}
	if turn.failure == nil {
		f := fail
		turn.failure = &f
	}
	stored := *turn.failure
	switch s.session.State() {
	case domain.VoiceCapturing, domain.VoiceTranscribing, domain.VoiceArbitrating:
		if fail.kind == turnFailureReply {
			turn.replyFailed = true
			turn.ignoreEvents = true
			s.flushTurnUsage(turn)
			s.cancelReplyGeneration(turn)
		} else {
			s.closeDeferredAck(turn)
			s.cancelPlayback(turn)
		}
		return
	case domain.VoiceThinking, domain.VoiceSpeaking, domain.VoiceListening, domain.VoiceIdle:
		s.applyTurnFailure(turn, stored)
	}
}

func (s *Service) applyTurnFailure(turn *turnState, failure turnFailure) {
	if turn == nil || turn.failureApplied {
		return
	}
	turn.failureApplied = true
	turn.abandoned = true
	turn.ignoreEvents = true
	s.flushTurnUsage(turn)
	if s.turn == turn {
		s.turn = nil
	}
	s.closeDeferredAck(turn)
	s.detachPlayback(turn)
	s.cancelReplyGeneration(turn)
	delete(s.turns, turn.messageID)
	switch s.session.State() {
	case domain.VoiceThinking:
		if err := s.session.ReplyFailed(s.clock()); err != nil {
			s.logger.Warn("voice: mark reply failed", "error", err)
		}
	case domain.VoiceSpeaking:
		if err := s.session.SpeakingFailed(s.clock()); err != nil {
			s.logger.Warn("voice: mark speaking failed", "error", err)
		}
	case domain.VoiceListening, domain.VoiceIdle:
		// No failure transition exists from these states; cleanup and report.
	case domain.VoiceCapturing, domain.VoiceTranscribing, domain.VoiceArbitrating:
		s.logger.Warn("voice: failure applied during barge-in", "state", string(s.session.State()))
		return
	}
	s.discardDomainEvents()
	if failure.kind == turnFailurePlayback {
		s.emitState(failure.message)
	} else {
		// Reply-owned failures already surface through the shared reply events.
		s.emitState("")
	}
	s.resetVADIfListening()
	s.maybeStartPending()
}

func (s *Service) cancelAbandonedTurn(turn *turnState) {
	if turn == nil {
		return
	}
	if s.turn == turn {
		s.turn = nil
	}
	turn.abandoned = true
	turn.ignoreEvents = true
	s.flushTurnUsage(turn)
	s.closeDeferredAck(turn)
	s.cancelPlayback(turn)
	s.cancelReplyGeneration(turn)
	delete(s.turns, turn.messageID)
}

func (s *Service) cancelReplyGeneration(turn *turnState) {
	if turn == nil || turn.messageID == "" {
		return
	}
	if err := s.deps.Conversations.CancelReply(context.Background(), turn.messageID); err != nil {
		s.logger.Debug("voice: cancel reply generation", "message", turn.messageID, "error", err)
	}
}

func (s *Service) settleSpeakingAfterBargeIn() {
	if s.session.State() != domain.VoiceSpeaking {
		return
	}
	turn := s.turn
	if turn != nil && turn.speechSuppressed {
		s.normalizeSuppressedSpeaking("")
		return
	}
	if turn == nil {
		s.finishSpeaking(nil)
		return
	}
	if turn.failure != nil {
		s.applyTurnFailure(turn, *turn.failure)
		return
	}
	if turn.playbackFinished && turn.playback == nil {
		s.finishSpeaking(turn)
	}
}

func (s *Service) handleReplySettled(turn *turnState, err error) {
	if turn == nil || turn.streamSettled {
		return
	}
	turn.streamSettled = true
	s.flushTurnUsage(turn)
	if turn.cancelRequested {
		s.closeDeferredAck(turn)
		if s.turn == turn {
			s.turn = nil
		}
		plan := turn.deferredSend
		turn.deferredSend = nil
		if plan != nil {
			if s.stopping {
				s.abortPendingSends()
			} else {
				s.runDeferredSend(plan)
			}
		}
		return
	}
	if err != nil && !errors.Is(err, io.EOF) && !turn.abandoned && !s.stopping {
		s.logger.Warn("voice: reply stream error", "error", err)
		if turn.failure == nil {
			s.failTurn(turn, turnFailure{kind: turnFailureReply, message: "reply failed", cause: err})
		} else if s.turn == turn && s.session.State() == domain.VoiceSpeaking {
			s.applyTurnFailure(turn, *turn.failure)
		}
		return
	}
	if turn.failure != nil {
		if s.turn == turn && s.session.State() == domain.VoiceSpeaking {
			s.applyTurnFailure(turn, *turn.failure)
		}
		return
	}
	if turn.abandoned || s.turn != turn {
		return
	}
	if turn.replyFailed {
		return
	}
	if !turn.terminalReceived {
		s.logger.Warn("voice: reply stream ended without terminal event")
		s.abandonTurn(turn, "reply failed")
		return
	}
	if turn.terminalKind == ports.DialogueDone && turn.terminalReceived {
		if turn.speechSuppressed {
			if s.session.State() == domain.VoiceSpeaking {
				s.normalizeSuppressedSpeaking("")
				return
			}
			s.tryFinishSuppressedTurn(turn)
			return
		}
		s.tryCloseTurnInput(turn)
		s.tryFinishSilentDone(turn)
	}
}

func (s *Service) cancelCurrentTurn(plan *deferredSend) {
	turn := s.turn
	if turn == nil {
		plan.run(s)
		return
	}
	s.turn = nil
	turn.cancelRequested = true
	turn.ignoreEvents = true
	s.flushTurnUsage(turn)
	s.closeDeferredAck(turn)
	s.cancelPlayback(turn)
	s.cancelReplyGeneration(turn)
	if turn.messageID == "" || turn.streamSettled {
		delete(s.turns, turn.messageID)
		plan.run(s)
		return
	}
	turn.deferredSend = plan
	s.trackPendingSend(plan)
}

func (s *Service) flushPendingAndSend(extra []pendingUtterance, directive string) {
	items := s.takePendingBatch(extra)
	if len(items) == 0 {
		return
	}
	s.cancelCurrentTurn(&deferredSend{items: items, directive: directive})
}

func (s *Service) flushPendingAndSilence(transcript string, extra []pendingUtterance) {
	items := s.takePendingBatch(extra)
	if len(items) == 0 {
		return
	}
	s.cancelCurrentTurn(&deferredSend{items: items, silence: true, transcript: transcript})
}

func (s *Service) takePendingBatch(extra []pendingUtterance) []pendingUtterance {
	items := make([]pendingUtterance, 0, len(s.pending)+len(extra))
	items = append(items, s.pending...)
	items = append(items, extra...)
	s.pending = nil
	return items
}

func (s *Service) maybeStartPending() {
	if s.stopping || s.session.State() != domain.VoiceListening || len(s.pending) == 0 {
		return
	}
	if s.turn != nil {
		return
	}
	items := append([]pendingUtterance(nil), s.pending...)
	if err := s.session.StartPendingTurn(s.clock()); err != nil {
		s.logger.Warn("voice: start pending turn", "error", err)
		return
	}
	s.pending = nil
	s.discardDomainEvents()
	s.emitState("")
	s.sendVoiceTurn(items, "")
}

func (s *Service) queuePending(item pendingUtterance) {
	if len(s.pending) >= maxPendingUtterances {
		s.logger.Warn("voice: pending utterance queue full, dropping phrase")
		item.usage.release(s, "")
		return
	}
	s.pending = append(s.pending, item)
}

func (s *Service) cancelTurn() {
	if s.turn != nil {
		s.cancelAbandonedTurn(s.turn)
	}
}

// RetireReplySpeech silences residual playback and releases any deferred
// phrase ack of replyID when a newer accepted turn takes over. It does not
// cancel the reply generation or change a stored terminal result.
func (s *Service) RetireReplySpeech(ctx context.Context, replyID string) {
	if s == nil || replyID == "" {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	_ = s.runSync(ctx, func() { s.retireReplySpeech(replyID) })
}

func (s *Service) retireReplySpeech(replyID string) {
	if s.stopping || replyID == "" {
		return
	}
	turn := s.turns[replyID]
	if turn == nil || turn.messageID != replyID {
		if s.turn != nil && s.turn.messageID == replyID {
			turn = s.turn
		}
	}
	if turn == nil {
		return
	}
	if turn.speechSuppressed {
		turn.splitter = nil
		s.closeDeferredAck(turn)
		if idChanged := s.detachPlayback(turn); idChanged && !s.stopping {
			s.emitState("")
		}
		return
	}
	if s.turn == turn {
		s.suppressTurnPlayback(turn)
		s.closeDeferredAck(turn)
		return
	}
	turn.speechSuppressed = true
	turn.splitter = nil
	s.closeDeferredAck(turn)
	if idChanged := s.detachPlayback(turn); idChanged && !s.stopping {
		s.emitState("")
	}
}

// StopPlayback silences the matching assistant reply without cancelling its
// generation. Empty, mismatched, stale or already-stopped ids are a no-op.
func (s *Service) StopPlayback(ctx context.Context, messageID string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if !s.runSync(ctx, func() { s.handleStopPlayback(messageID) }) {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) handleStopPlayback(messageID string) {
	if s.stopping || messageID == "" {
		return
	}
	turn := s.turn
	if turn == nil || turn.messageID != messageID || turn.speechSuppressed {
		return
	}
	s.suppressTurnPlayback(turn)
}
