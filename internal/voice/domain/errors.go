package domain

import "errors"

var (
	ErrInvalidStateTransition = errors.New("domain: invalid state transition")
	ErrInvalidVoiceState      = errors.New("domain: invalid voice state")
	ErrInvalidDecision        = errors.New("domain: invalid interruption decision")
	ErrInvalidSegment         = errors.New("domain: invalid speech segment")
	ErrEmptyTranscript        = errors.New("domain: empty transcript")
	ErrInvalidDraftConfig     = errors.New("domain: invalid draft config")
	ErrDraftActive            = errors.New("domain: draft is active")
	ErrDraftDraining          = errors.New("domain: draft is draining")
)
