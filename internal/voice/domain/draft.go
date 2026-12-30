package domain

import (
	"fmt"
	"strings"
)

const draftSampleRate = 16000

// DraftStatus is the UI-visible status of the continuous voice draft.
type DraftStatus string

const (
	DraftIdle         DraftStatus = "idle"
	DraftCapturing    DraftStatus = "capturing"
	DraftTranscribing DraftStatus = "transcribing"
	DraftRecoverable  DraftStatus = "recoverable"
)

// DraftConfig is the per-draft frozen silence configuration in milliseconds.
type DraftConfig struct {
	FragmentSilenceMs int
	SendSilenceMs     int
}

// Validate rejects non-positive delays or a send delay below the fragment delay.
func (c DraftConfig) Validate() error {
	if c.FragmentSilenceMs <= 0 {
		return fmt.Errorf("%w: fragment silence must be positive", ErrInvalidDraftConfig)
	}
	if c.SendSilenceMs <= 0 {
		return fmt.Errorf("%w: send silence must be positive", ErrInvalidDraftConfig)
	}
	if c.SendSilenceMs < c.FragmentSilenceMs {
		return fmt.Errorf("%w: send silence is below fragment silence", ErrInvalidDraftConfig)
	}
	return nil
}

func draftSamples(ms int) int64 {
	return int64(ms) * draftSampleRate / 1000
}

func samplesMillis(samples int64) int64 {
	return samples * 1000 / draftSampleRate
}

// DraftSnapshot is the read-only preview and countdown state.
type DraftSnapshot struct {
	Version          uint64
	Status           DraftStatus
	Text             string
	CountdownMs      int64
	AutoSend         bool
	Recoverable      bool
	PendingFragments int
	Error            string
}

// Draft is the domain state of one continuous voice draft. It is independent
// of the reply/session lifecycle: capture keeps filling it while STT, replies
// and playback are active.
type Draft struct {
	version      uint64
	revision     uint64
	active       bool
	config       DraftConfig
	speech       bool
	quietSamples int64
	sendDue      bool
	parts        []string
	pending      int
	autoSend     bool
	recoverable  bool
	errorMsg     string
}

// Snapshot returns the current read-only view.
func (d *Draft) Snapshot() DraftSnapshot {
	if d == nil {
		return DraftSnapshot{Status: DraftIdle}
	}
	snap := DraftSnapshot{
		Version:          d.version,
		Status:           d.status(),
		Text:             d.Text(),
		AutoSend:         d.autoSend,
		Recoverable:      d.recoverable,
		PendingFragments: d.pending,
		Error:            d.errorMsg,
	}
	if d.active && d.autoSend && !d.sendDue {
		remaining := max(int64(d.config.SendSilenceMs)-samplesMillis(d.quietSamples), 0)
		snap.CountdownMs = remaining
	}
	return snap
}

func (d *Draft) status() DraftStatus {
	if d == nil || !d.active {
		return DraftIdle
	}
	if d.recoverable || !d.autoSend {
		return DraftRecoverable
	}
	if d.sendDue {
		return DraftTranscribing
	}
	return DraftCapturing
}

func (d *Draft) Version() uint64   { return d.version }
func (d *Draft) Revision() uint64  { return d.revision }
func (d *Draft) Active() bool      { return d != nil && d.active }
func (d *Draft) AutoSend() bool    { return d != nil && d.autoSend }
func (d *Draft) Recoverable() bool { return d != nil && d.recoverable }
func (d *Draft) Pending() int      { return d.pending }
func (d *Draft) SendDue() bool     { return d != nil && d.sendDue }

// Text joins recognized fragments in speech order.
func (d *Draft) Text() string {
	if d == nil || len(d.parts) == 0 {
		return ""
	}
	return strings.Join(d.parts, " ")
}

// activate starts a new draft with frozen config, superseding any prior
// recoverable draft and resetting every field.
func (d *Draft) activate(cfg DraftConfig) {
	d.active = true
	d.config = cfg
	d.speech = true
	d.quietSamples = 0
	d.sendDue = false
	d.parts = nil
	d.pending = 0
	d.autoSend = true
	d.recoverable = false
	d.errorMsg = ""
	d.revision++
	d.version++
}

// StartSpeech starts a new draft (if none is active) or resets its quiet
// countdown when speech resumes.
func (d *Draft) StartSpeech(cfg DraftConfig) {
	if d == nil {
		return
	}
	if !d.active || d.recoverable || !d.autoSend {
		d.activate(cfg)
		return
	}
	if !d.speech || d.quietSamples > 0 {
		d.revision++
	}
	d.speech = true
	d.quietSamples = 0
	d.sendDue = false
	d.version++
}

// SpeechFrame records continued speech and resets the quiet countdown.
func (d *Draft) SpeechFrame() {
	if d == nil || !d.active || !d.autoSend || d.recoverable {
		return
	}
	if d.speech && d.quietSamples == 0 && !d.sendDue {
		return
	}
	d.revision++
	d.speech = true
	d.quietSamples = 0
	d.sendDue = false
	d.version++
}

// SilenceFrame records silence samples. It returns true once when the send
// deadline is reached for this speech end.
func (d *Draft) SilenceFrame(samples int64) bool {
	if d == nil || !d.active || samples <= 0 || !d.autoSend || d.recoverable || d.sendDue {
		return false
	}
	d.speech = false
	d.quietSamples += samples
	d.version++
	if d.quietSamples >= draftSamples(d.config.SendSilenceMs) {
		d.sendDue = true
		return true
	}
	return false
}

// QueueFragment records one accepted fragment waiting for recognition.
func (d *Draft) QueueFragment() bool {
	if d == nil || !d.active {
		return false
	}
	d.pending++
	d.revision++
	d.version++
	return true
}

// CompleteFragment appends one recognized fragment. Empty text still drains
// the pending slot.
func (d *Draft) CompleteFragment(text string) {
	if d == nil || !d.active {
		return
	}
	if d.pending > 0 {
		d.pending--
	}
	trimmed := strings.TrimSpace(text)
	if trimmed != "" {
		d.parts = append(d.parts, trimmed)
	}
	d.revision++
	d.version++
}

// FailFragment drains one failing accepted fragment and disables automatic
// submission, retaining already recognized fragments for recovery.
func (d *Draft) FailFragment(reason string) {
	if d == nil || !d.active {
		return
	}
	if d.pending > 0 {
		d.pending--
	}
	d.autoSend = false
	d.recoverable = true
	d.sendDue = false
	if reason != "" && d.errorMsg == "" {
		d.errorMsg = reason
	}
	d.revision++
	d.version++
}

// ClearDraft drops the current draft and returns to idle.
func (d *Draft) ClearDraft() {
	if d == nil || !d.active {
		return
	}
	*d = Draft{version: d.version + 1, revision: d.revision + 1}
}

// DisableAutoSend stops automatic submission, retains available text and
// enters the recoverable state. Stop uses a generic empty reason; fragment
// errors set a generic error label.
func (d *Draft) DisableAutoSend(reason string) {
	if d == nil || !d.active {
		return
	}
	if !d.autoSend && d.recoverable {
		if reason != "" && d.errorMsg == "" {
			d.errorMsg = reason
			d.version++
		} else if reason == "" && d.errorMsg == "" {
			d.version++
		}
		return
	}
	d.autoSend = false
	d.recoverable = true
	d.sendDue = false
	if reason != "" && d.errorMsg == "" {
		d.errorMsg = reason
	}
	d.revision++
	d.version++
}

// DismissRecoverable clears a drained recoverable draft. It rejects active
// drafts and recoverable drafts with pending fragments.
func (d *Draft) DismissRecoverable() (bool, error) {
	if d == nil || !d.active {
		return false, nil
	}
	if !d.recoverable {
		return false, fmt.Errorf("%w: draft is active", ErrDraftActive)
	}
	if d.pending > 0 {
		return false, fmt.Errorf("%w: pending fragments", ErrDraftDraining)
	}
	d.ClearDraft()
	return true, nil
}

// Empty reports whether a draft has no recognized text and no pending work.
func (d *Draft) Empty() bool {
	return d == nil || (d.Text() == "" && d.pending == 0)
}

// Default dictation delays used when a preference read is unavailable.
const (
	DefaultDraftFragmentSilenceMs = 200
	DefaultDraftSendSilenceMs     = 2500
)
