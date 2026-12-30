package ports

import (
	"context"
	"time"
)

// DialogueEventKind classifies an event delivered by the shared reply reader
// for text and STT turns alike.
type DialogueEventKind string

// DialogueSpeech signal values mirror conversation speech-eligibility signals.
const (
	SpeechSignalFirstRound   = "first_round"
	SpeechSignalToolBoundary = "tool_boundary"
	SpeechSignalFinal        = "final"
)

const (
	DialogueStarted       DialogueEventKind = "started"
	DialogueDelta         DialogueEventKind = "delta"
	DialogueReasoning     DialogueEventKind = "reasoning"
	DialogueToolCallEvent DialogueEventKind = "tool_call"
	DialogueDone          DialogueEventKind = "done"
	DialogueFailed        DialogueEventKind = "failed"
	DialogueCancelled     DialogueEventKind = "cancelled"
)

// DialogueToolCall is one tool-call snapshot of a reply for the voice UI path.
type DialogueToolCall struct {
	ID         string
	Name       string
	Arguments  string
	Result     string
	Status     string
	IsError    bool
	DurationMs int64
	Truncated  bool
}

// DialogueActivityRange references canonical text/reasoning by UTF-8 bytes.
type DialogueActivityRange struct {
	Source string
	Start  int
	End    int
}

// DialogueActivityTiming holds observed timing; nil fields are absent.
type DialogueActivityTiming struct {
	StartedAt  *time.Time
	EndedAt    *time.Time
	DurationMs *int64
}

// DialogueActivityMetadata is trusted open-vocabulary tool metadata.
type DialogueActivityMetadata struct {
	Kind  string
	Label string
	Icon  string
	Group string
}

// DialogueActivityEntry is one changed activity entry (upsert by ID).
type DialogueActivityEntry struct {
	ID        string
	Kind      string
	Round     int
	Placement string
	Range     *DialogueActivityRange
	Timing    *DialogueActivityTiming
	Metadata  *DialogueActivityMetadata
}

// DialogueActivityRound is one changed technical round (upsert by Number).
type DialogueActivityRound struct {
	Number   int
	Boundary string
	Timing   *DialogueActivityTiming
}

// DialogueSpeech carries explicit reply-structure signals for speech
// eligibility: the first technical round, the first tool-call boundary and the
// confirmed final text after successful completion.
type DialogueSpeech struct {
	Signal            string
	Round             int
	FirstRoundHadText bool
	FinalText         string
	AlreadyStreamed   bool
}

// DialogueEvent is one reply event delivered to voice for TTS/playback and
// voice state. ActivityEntries/ActivityRounds carry only changed activity
// entries and rounds; Speech carries explicit speech-eligibility signals.
type DialogueEvent struct {
	Kind            DialogueEventKind
	MessageID       string
	UserMessageIDs  []string // set in DialogueStarted
	Delta           string
	Reasoning       string // set in DialogueReasoning
	ToolCall        *DialogueToolCall
	Text            string // set in DialogueDone
	Err             error  // set in DialogueFailed
	ActivityEntries []DialogueActivityEntry
	ActivityRounds  []DialogueActivityRound
	Speech          *DialogueSpeech
	// FromVoice marks events of a turn accepted for the voice service's own
	// SendMessages request; text-originated turns leave it false.
	FromVoice bool
	// AdmissionSeq orders accepted turns from the shared reply reader. Zero
	// means the producer does not provide turn ordering.
	AdmissionSeq uint64
}

// Dialogue is the consumer-owned port to the single dialogue: sending one
// batch of user messages through Lily, appending user messages without a
// reply and cancelling an active reply by its stable reply ID. Reply events
// arrive through the shared reader.
type Dialogue interface {
	SendMessages(ctx context.Context, texts []string, directive string) (replyID string, err error)
	AppendUserMessages(ctx context.Context, texts []string) (messageIDs []string, err error)
	CancelReply(ctx context.Context, replyID string) error
}

// ReplyHandler is implemented by the voice service and called by the shared
// reply reader for every turn the voice pipeline should speak or reflect in
// its state (text and STT turns alike).
type ReplyHandler interface {
	HandleReplyEvent(event DialogueEvent)
}
