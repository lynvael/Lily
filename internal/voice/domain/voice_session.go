package domain

import (
	"fmt"
	"time"
)

// VoiceState is the lifecycle state of the voice loop.
type VoiceState string

const (
	VoiceIdle         VoiceState = "idle"
	VoiceListening    VoiceState = "listening"
	VoiceCapturing    VoiceState = "capturing"
	VoiceTranscribing VoiceState = "transcribing"
	VoiceArbitrating  VoiceState = "arbitrating"
	VoiceThinking     VoiceState = "thinking"
	VoiceSpeaking     VoiceState = "speaking"
)

// Validate reports whether the state is one of the known voice states.
func (s VoiceState) Validate() error {
	switch s {
	case VoiceIdle, VoiceListening, VoiceCapturing, VoiceTranscribing, VoiceArbitrating, VoiceThinking, VoiceSpeaking:
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrInvalidVoiceState, s)
	}
}

// InterruptionDecision is the arbiter verdict on a barge-in phrase.
type InterruptionDecision string

const (
	InterruptionYield    InterruptionDecision = "yield"
	InterruptionContinue InterruptionDecision = "continue"
	InterruptionRetort   InterruptionDecision = "retort"
	InterruptionSilence  InterruptionDecision = "silence"
)

// Validate reports whether the decision is yield, continue, retort or silence.
func (d InterruptionDecision) Validate() error {
	switch d {
	case InterruptionYield, InterruptionContinue, InterruptionRetort, InterruptionSilence:
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrInvalidDecision, d)
	}
}

// VoiceSession is the aggregate root of the voice loop state machine.
type VoiceSession struct {
	id           VoiceSessionID
	state        VoiceState
	micEnabled   bool // only capture/transcription/sending speech; never cancels reply/TTS/playback
	interrupting bool // barge-in capture/arbitration started from speaking; the reply may still be active
	startedAt    time.Time
	segment      *SpeechSegment
	transcript   string
	events       []Event
}

// NewVoiceSession creates an idle session with the microphone off.
func NewVoiceSession(id VoiceSessionID, now time.Time) (*VoiceSession, error) {
	if err := id.Validate(); err != nil {
		return nil, err
	}
	v := &VoiceSession{
		id:        id,
		state:     VoiceIdle,
		startedAt: now,
	}
	v.events = append(v.events, VoiceSessionStarted{
		SessionID:  id,
		OccurredAt: now,
	})
	return v, nil
}

func (v *VoiceSession) ID() VoiceSessionID { return v.id }
func (v *VoiceSession) State() VoiceState  { return v.state }
func (v *VoiceSession) MicEnabled() bool   { return v.micEnabled }

// EnableMic turns the microphone on: idle moves to listening, thinking and
// speaking keep their state. It is a no-op while the mic is already on.
func (v *VoiceSession) EnableMic(now time.Time) error {
	if v.micEnabled {
		return nil
	}
	switch v.state {
	case VoiceIdle:
		v.state = VoiceListening
	case VoiceThinking, VoiceSpeaking:
	default:
		return v.invalidTransition("enable mic", VoiceListening)
	}
	v.micEnabled = true
	v.events = append(v.events, MicEnabled{SessionID: v.id, OccurredAt: now})
	return nil
}

// DisableMic turns the microphone off. It never cancels the current reply,
// TTS or playback: thinking and speaking keep their state, a normal capture
// or transcription is discarded to idle, and a barge-in attempt returns to
// speaking with the phrase discarded.
func (v *VoiceSession) DisableMic(now time.Time) error {
	if !v.micEnabled {
		return nil
	}
	v.micEnabled = false
	switch v.state {
	case VoiceListening:
		v.state = VoiceIdle
	case VoiceThinking, VoiceSpeaking, VoiceIdle:
	case VoiceCapturing, VoiceTranscribing, VoiceArbitrating:
		v.segment = nil
		if v.interrupting {
			v.interrupting = false
			v.state = VoiceSpeaking
		} else {
			v.state = VoiceIdle
		}
	}
	v.events = append(v.events, MicDisabled{SessionID: v.id, OccurredAt: now})
	return nil
}

// SpeechStarted moves the session from listening to capturing.
func (v *VoiceSession) SpeechStarted(now time.Time) error {
	if v.state != VoiceListening {
		return v.invalidTransition("speech started", VoiceCapturing)
	}
	v.state = VoiceCapturing
	v.segment = nil
	v.events = append(v.events, SpeechStarted{SessionID: v.id, OccurredAt: now})
	return nil
}

// SpeechEnded stores a validated copy of the segment and moves the session
// from capturing to transcribing.
func (v *VoiceSession) SpeechEnded(seg SpeechSegment, now time.Time) error {
	if v.state != VoiceCapturing {
		return v.invalidTransition("speech ended", VoiceTranscribing)
	}
	normalized, err := NewSpeechSegment(seg.Samples, seg.SampleRate, seg.StartedAt)
	if err != nil {
		return err
	}
	v.segment = &normalized
	v.state = VoiceTranscribing
	v.events = append(v.events, SpeechSegmentCaptured{
		SessionID:  v.id,
		Segment:    normalized,
		OccurredAt: now,
	})
	return nil
}

// SpeechDiscarded aborts the current capture: a barge-in attempt returns to
// speaking, a normal capture returns to listening (or idle if mic is off).
func (v *VoiceSession) SpeechDiscarded(now time.Time) error {
	if v.state != VoiceCapturing {
		return v.invalidTransition("speech discarded", v.abortTarget())
	}
	v.state = v.abortTarget()
	v.interrupting = false
	v.segment = nil
	v.events = append(v.events, SpeechDiscarded{SessionID: v.id, OccurredAt: now})
	return nil
}

// TranscriptReady consumes the recognized text. A normal capture moves to
// thinking; a barge-in capture moves to arbitrating when an arbiter is
// available or does an immediate yield to thinking without one.
func (v *VoiceSession) TranscriptReady(t Transcript, arbiterAvailable bool, now time.Time) error {
	if v.state != VoiceTranscribing {
		return v.invalidTransition("transcript ready", transcriptTarget(v.interrupting, arbiterAvailable))
	}
	normalized, err := NewTranscript(t.Text, t.Language)
	if err != nil {
		return err
	}
	v.transcript = normalized.Text
	v.segment = nil
	v.events = append(v.events, TranscriptReady{
		SessionID:  v.id,
		Transcript: normalized,
		OccurredAt: now,
	})
	switch {
	case !v.interrupting:
		v.state = VoiceThinking
	case arbiterAvailable:
		v.state = VoiceArbitrating
	default:
		v.interrupting = false
		v.state = VoiceThinking
		v.events = append(v.events, InterruptionDecided{
			SessionID:  v.id,
			Decision:   InterruptionYield,
			OccurredAt: now,
		})
	}
	return nil
}

// TranscriptionFailed aborts a failed transcription: a barge-in attempt
// returns to speaking, a normal capture returns to listening (or idle if mic
// is off).
func (v *VoiceSession) TranscriptionFailed(now time.Time) error {
	if v.state != VoiceTranscribing {
		return v.invalidTransition("transcription failed", v.abortTarget())
	}
	v.state = v.abortTarget()
	v.interrupting = false
	v.segment = nil
	v.events = append(v.events, TranscriptionFailed{SessionID: v.id, OccurredAt: now})
	return nil
}

// NoSpeechDetected aborts a transcription that recognized no speech: a
// barge-in attempt returns to speaking, a normal capture returns to listening
// (or idle if mic is off). It is not a failure.
func (v *VoiceSession) NoSpeechDetected(now time.Time) error {
	if v.state != VoiceTranscribing {
		return v.invalidTransition("no speech detected", v.abortTarget())
	}
	v.state = v.abortTarget()
	v.interrupting = false
	v.segment = nil
	v.events = append(v.events, NoSpeechDetected{SessionID: v.id, OccurredAt: now})
	return nil
}

// AbortPendingSpeech abandons an in-flight capture, transcription or
// arbitration and returns to the microphone target (listening with the mic
// on, idle with it off). A new accepted reply takes over, so even a barge-in
// attempt does not return to speaking.
func (v *VoiceSession) AbortPendingSpeech(now time.Time) error {
	switch v.state {
	case VoiceCapturing, VoiceTranscribing, VoiceArbitrating:
		v.state = v.micTarget()
		v.interrupting = false
		v.segment = nil
		v.transcript = ""
		v.events = append(v.events, SpeechDiscarded{SessionID: v.id, OccurredAt: now})
		return nil
	default:
		return v.invalidTransition("abort pending speech", v.micTarget())
	}
}

// AbortInterruption cancels an in-flight arbitration without applying a
// decision, returning to the reply when interrupting or to the mic target.
func (v *VoiceSession) AbortInterruption(now time.Time) error {
	if v.state != VoiceArbitrating {
		return v.invalidTransition("abort interruption", v.abortTarget())
	}
	v.state = v.abortTarget()
	v.interrupting = false
	v.segment = nil
	v.transcript = ""
	v.events = append(v.events, SpeechDiscarded{SessionID: v.id, OccurredAt: now})
	return nil
}

// Interrupted starts a barge-in capture from speaking. The domain requires
// only an enabled mic; voice/app checks the bargeIn setting.
func (v *VoiceSession) Interrupted(now time.Time) error {
	if v.state != VoiceSpeaking {
		return v.invalidTransition("interrupted", VoiceCapturing)
	}
	if !v.micEnabled {
		return fmt.Errorf(
			"%w: interrupted: %s -> %s: microphone is disabled",
			ErrInvalidStateTransition, v.state, VoiceCapturing,
		)
	}
	v.state = VoiceCapturing
	v.interrupting = true
	v.segment = nil
	v.events = append(v.events, BargeInDetected{SessionID: v.id, OccurredAt: now})
	return nil
}

// InterruptionDecided applies the arbiter verdict: yield, retort and silence
// stop the current reply and move to thinking, continue keeps speaking.
// It is allowed only from arbitrating.
func (v *VoiceSession) InterruptionDecided(d InterruptionDecision, now time.Time) error {
	if err := d.Validate(); err != nil {
		return err
	}
	if v.state != VoiceArbitrating {
		return v.invalidTransition("interruption decided", decisionTarget(d))
	}
	v.interrupting = false
	v.state = decisionTarget(d)
	v.events = append(v.events, InterruptionDecided{
		SessionID:  v.id,
		Decision:   d,
		OccurredAt: now,
	})
	return nil
}

// SpeakingStarted moves the session from thinking to speaking.
func (v *VoiceSession) SpeakingStarted(now time.Time) error {
	if v.state != VoiceThinking {
		return v.invalidTransition("speaking started", VoiceSpeaking)
	}
	v.state = VoiceSpeaking
	v.events = append(v.events, SpeakingStarted{SessionID: v.id, OccurredAt: now})
	return nil
}

// BeginSpeech starts playback for a reply that did not pass through voice
// thinking/listening, such as a typed text turn spoken by TTS. It is allowed
// from idle or listening and also from thinking (equivalent to
// SpeakingStarted).
func (v *VoiceSession) BeginSpeech(now time.Time) error {
	switch v.state {
	case VoiceThinking:
		return v.SpeakingStarted(now)
	case VoiceIdle, VoiceListening:
		v.state = VoiceSpeaking
		v.segment = nil
		v.interrupting = false
		v.events = append(v.events, SpeakingStarted{SessionID: v.id, OccurredAt: now})
		return nil
	default:
		return v.invalidTransition("begin speech", VoiceSpeaking)
	}
}

// SpeakingFinished ends playback normally: the session goes to listening if
// the mic is on, otherwise to idle.
func (v *VoiceSession) SpeakingFinished(now time.Time) error {
	if v.state != VoiceSpeaking {
		return v.invalidTransition("speaking finished", v.micTarget())
	}
	v.state = v.micTarget()
	v.segment = nil
	v.interrupting = false
	v.events = append(v.events, SpeakingFinished{SessionID: v.id, OccurredAt: now})
	return nil
}

// PlaybackStopped silences playback while the reply continues generating: the
// session goes from speaking to thinking.
func (v *VoiceSession) PlaybackStopped(now time.Time) error {
	if v.state != VoiceSpeaking {
		return v.invalidTransition("playback stopped", VoiceThinking)
	}
	v.state = VoiceThinking
	v.segment = nil
	v.interrupting = false
	v.events = append(v.events, PlaybackStopped{SessionID: v.id, OccurredAt: now})
	return nil
}

// ReplyFinished ends a silent or stopped reply: the session goes to listening
// if the mic is on, otherwise to idle.
func (v *VoiceSession) ReplyFinished(now time.Time) error {
	if v.state != VoiceThinking {
		return v.invalidTransition("reply finished", v.micTarget())
	}
	v.state = v.micTarget()
	v.segment = nil
	v.interrupting = false
	v.events = append(v.events, ReplyFinished{SessionID: v.id, OccurredAt: now})
	return nil
}

// SpeakingFailed aborts playback on a TTS or synthesis error: the session
// goes to listening if the mic is on, otherwise to idle.
func (v *VoiceSession) SpeakingFailed(now time.Time) error {
	if v.state != VoiceSpeaking {
		return v.invalidTransition("speaking failed", v.micTarget())
	}
	v.state = v.micTarget()
	v.segment = nil
	v.interrupting = false
	v.events = append(v.events, SpeakingFailed{SessionID: v.id, OccurredAt: now})
	return nil
}

// ReplyFailed ends a failed or empty reply: the session goes to listening if
// the mic is on, otherwise to idle.
func (v *VoiceSession) ReplyFailed(now time.Time) error {
	if v.state != VoiceThinking {
		return v.invalidTransition("reply failed", v.micTarget())
	}
	v.state = v.micTarget()
	v.segment = nil
	v.interrupting = false
	v.events = append(v.events, ReplyFailed{SessionID: v.id, OccurredAt: now})
	return nil
}

// StartPendingTurn starts a queued utterance after continue/retort.
func (v *VoiceSession) StartPendingTurn(now time.Time) error {
	if v.state != VoiceListening {
		return v.invalidTransition("start pending turn", VoiceThinking)
	}
	v.state = VoiceThinking
	v.segment = nil
	v.events = append(v.events, PendingTurnStarted{SessionID: v.id, OccurredAt: now})
	return nil
}

// Stop is the hard teardown for app shutdown: any state goes to idle with
// the mic off. Stopping an idle session is a no-op with no event.
func (v *VoiceSession) Stop(now time.Time) error {
	if v.state == VoiceIdle {
		return nil
	}
	v.state = VoiceIdle
	v.micEnabled = false
	v.interrupting = false
	v.segment = nil
	v.transcript = ""
	v.events = append(v.events, VoiceSessionStopped{SessionID: v.id, OccurredAt: now})
	return nil
}

// PullEvents returns accumulated events and clears them.
func (v *VoiceSession) PullEvents() []Event {
	if len(v.events) == 0 {
		return nil
	}
	out := v.events
	v.events = nil
	return out
}

func (v *VoiceSession) invalidTransition(op string, to VoiceState) error {
	return fmt.Errorf("%w: %s: %s -> %s", ErrInvalidStateTransition, op, v.state, to)
}

func (v *VoiceSession) micTarget() VoiceState {
	if v.micEnabled {
		return VoiceListening
	}
	return VoiceIdle
}

func (v *VoiceSession) abortTarget() VoiceState {
	if v.interrupting {
		return VoiceSpeaking
	}
	return v.micTarget()
}

func transcriptTarget(interrupting, arbiterAvailable bool) VoiceState {
	if interrupting && arbiterAvailable {
		return VoiceArbitrating
	}
	return VoiceThinking
}

func decisionTarget(d InterruptionDecision) VoiceState {
	if d == InterruptionContinue {
		return VoiceSpeaking
	}
	return VoiceThinking
}
