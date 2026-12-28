package domain

import "time"

// Event is a voice domain fact. Events accumulate in the aggregate and are
// pulled by the application layer; there is no message broker in the MVP.
type Event interface {
	isVoiceEvent()
}

type VoiceSessionStarted struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type MicEnabled struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type MicDisabled struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type SpeechStarted struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type SpeechSegmentCaptured struct {
	SessionID  VoiceSessionID
	Segment    SpeechSegment
	OccurredAt time.Time
}

type SpeechDiscarded struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type TranscriptReady struct {
	SessionID  VoiceSessionID
	Transcript Transcript
	OccurredAt time.Time
}

type TranscriptionFailed struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type NoSpeechDetected struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type BargeInDetected struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type InterruptionDecided struct {
	SessionID  VoiceSessionID
	Decision   InterruptionDecision
	OccurredAt time.Time
}

type SpeakingStarted struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type SpeakingFinished struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type SpeakingFailed struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type PlaybackStopped struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type ReplyFinished struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type ReplyFailed struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type PendingTurnStarted struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

type VoiceSessionStopped struct {
	SessionID  VoiceSessionID
	OccurredAt time.Time
}

func (VoiceSessionStarted) isVoiceEvent()   {}
func (MicEnabled) isVoiceEvent()            {}
func (MicDisabled) isVoiceEvent()           {}
func (SpeechStarted) isVoiceEvent()         {}
func (SpeechSegmentCaptured) isVoiceEvent() {}
func (SpeechDiscarded) isVoiceEvent()       {}
func (TranscriptReady) isVoiceEvent()       {}
func (TranscriptionFailed) isVoiceEvent()   {}
func (NoSpeechDetected) isVoiceEvent()      {}
func (BargeInDetected) isVoiceEvent()       {}
func (InterruptionDecided) isVoiceEvent()   {}
func (SpeakingStarted) isVoiceEvent()       {}
func (SpeakingFinished) isVoiceEvent()      {}
func (SpeakingFailed) isVoiceEvent()        {}
func (PlaybackStopped) isVoiceEvent()       {}
func (ReplyFinished) isVoiceEvent()         {}
func (ReplyFailed) isVoiceEvent()           {}
func (PendingTurnStarted) isVoiceEvent()    {}
func (VoiceSessionStopped) isVoiceEvent()   {}
