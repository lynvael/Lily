package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/voice/ports"
)

const usageRecordTimeout = 2 * time.Second

// pendingUtterance is one phrase queued for the next send together with the
// deferred STT usage entry awaiting its user message id.
type pendingUtterance struct {
	text   string
	usage  *sttUsageHold
	usages []*sttUsageHold
}

func (p pendingUtterance) release(s *Service, messageID string) {
	p.usage.release(s, messageID)
	for _, hold := range p.usages {
		hold.release(s, messageID)
	}
}

// sttUsageHold releases one deferred STT usage entry exactly once, either
// attributed to a user message id or unattributed when the id is unknown.
type sttUsageHold struct {
	once  sync.Once
	entry ports.SpeechUsageEntry
}

func newSTTUsageHold(entry ports.SpeechUsageEntry) *sttUsageHold {
	entry.MessageID = ""
	return &sttUsageHold{entry: entry}
}

func (h *sttUsageHold) release(s *Service, messageID string) {
	if h == nil {
		return
	}
	h.once.Do(func() {
		entry := h.entry
		entry.MessageID = messageID
		s.recordSpeechUsage(entry)
	})
}

// deferredSend is a batch waiting for the previous turn stream to settle
// before it is sent or appended; abort records held STT usage unattributed on
// shutdown.
type deferredSend struct {
	items      []pendingUtterance
	directive  string
	silence    bool
	transcript string
	done       bool
}

func (d *deferredSend) run(s *Service) {
	if d == nil || d.done {
		return
	}
	d.done = true
	if d.silence {
		s.startSilenceAppend(d.items, d.transcript)
		return
	}
	s.sendVoiceTurn(d.items, d.directive)
}

func (d *deferredSend) abort(s *Service) {
	if d == nil || d.done {
		return
	}
	d.done = true
	s.flushPendingUsages(d.items)
}

func (s *Service) flushPendingUsages(items []pendingUtterance) {
	for _, item := range items {
		item.release(s, "")
	}
}

func (s *Service) flushTurnUsage(turn *turnState) {
	if turn == nil || len(turn.heldUsage) == 0 {
		return
	}
	held := turn.heldUsage
	turn.heldUsage = nil
	s.flushPendingUsages(held)
}

func (s *Service) bindTurnUsage(turn *turnState, messageIDs []string) {
	if turn == nil || len(turn.heldUsage) == 0 {
		return
	}
	held := turn.heldUsage
	turn.heldUsage = nil
	for i, item := range held {
		messageID := ""
		if i < len(messageIDs) {
			messageID = messageIDs[i]
		}
		item.release(s, messageID)
	}
}

func (s *Service) trackPendingSend(plan *deferredSend) {
	if plan == nil {
		return
	}
	s.pendingSends = append(s.pendingSends, plan)
}

func (s *Service) runDeferredSend(plan *deferredSend) {
	if plan == nil {
		return
	}
	for i, tracked := range s.pendingSends {
		if tracked == plan {
			s.pendingSends = append(s.pendingSends[:i], s.pendingSends[i+1:]...)
			break
		}
	}
	plan.run(s)
}

func (s *Service) abortPendingSends() {
	plans := s.pendingSends
	s.pendingSends = nil
	for _, plan := range plans {
		plan.abort(s)
	}
}

func (s *Service) recordSpeechUsage(entry ports.SpeechUsageEntry) {
	recorder := s.deps.Usage
	if recorder == nil {
		return
	}
	s.wg.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), usageRecordTimeout)
		defer cancel()
		if err := recorder.RecordSpeechUsage(ctx, entry); err != nil {
			s.logger.Warn("voice: record speech usage", "kind", string(entry.Kind), "error", err)
		}
	})
}

func (s *Service) recordDecisionUsage(entry ports.DecisionUsageEntry) {
	recorder := s.deps.Usage
	if recorder == nil {
		return
	}
	s.wg.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), usageRecordTimeout)
		defer cancel()
		if err := recorder.RecordDecisionUsage(ctx, entry); err != nil {
			s.logger.Warn("voice: record decision usage", "error", err)
		}
	})
}

func speechOutcome(ctx context.Context, err error) ports.UsageOutcome {
	if err == nil {
		return ports.UsageOutcomeOK
	}
	if ctx != nil && ctx.Err() != nil {
		return ports.UsageOutcomeCancelled
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return ports.UsageOutcomeCancelled
	}
	return ports.UsageOutcomeFailed
}

// newTTSUsageEntry builds the attribution fields shared by every TTS branch;
// callers fill Outcome and the measured quantities.
func newTTSUsageEntry(
	messageID string,
	sessionID string,
	profileID engines.ProfileID,
) ports.SpeechUsageEntry {
	return ports.SpeechUsageEntry{
		Kind:      ports.UsageKindTTS,
		MessageID: messageID,
		SessionID: sessionID,
		ProfileID: profileID,
	}
}

func pcmDuration(samples, sampleRate int) time.Duration {
	if samples <= 0 || sampleRate <= 0 {
		return 0
	}
	return time.Duration(int64(samples) * int64(time.Second) / int64(sampleRate))
}
