package ports

import (
	"context"
	"time"
)

// DialogueEventKind classifies an event of a dialogue reply stream.
type DialogueEventKind string

// DialogueSpeech signal values mirror conversation speech-eligibility signals.
const (
	SpeechSignalFirstRound   = "first_round"
	SpeechSignalToolBoundary = "tool_boundary"
	SpeechSignalFinal        = "final"
)

const (
	DialogueStarted             DialogueEventKind = "started"
	DialogueDelta               DialogueEventKind = "delta"
	DialogueReasoning           DialogueEventKind = "reasoning"
	DialogueToolCallEvent       DialogueEventKind = "tool_call"
	DialogueDone                DialogueEventKind = "done"
	DialogueFailed              DialogueEventKind = "failed"
	DialogueCancelled           DialogueEventKind = "cancelled"
	DialogueConversationCreated DialogueEventKind = "conversation_created"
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

// DialogueEvent is one event of a dialogue reply stream. ConversationID is
// the current owner of the reply on every event (the destination after a
// committed exchange move); queued events keep the owner they were emitted
// under. ActivityEntries/ActivityRounds carry only changed activity entries
// and rounds; Speech carries explicit speech-eligibility signals.
type DialogueEvent struct {
	Kind                 DialogueEventKind
	MessageID            string
	UserMessageIDs       []string // set in DialogueStarted and DialogueConversationCreated
	Delta                string
	Reasoning            string // set in DialogueReasoning
	ToolCall             *DialogueToolCall
	Text                 string // set in DialogueDone
	Err                  error  // set in DialogueFailed
	ConversationID       string // current owner; destination in DialogueConversationCreated
	Title                string // set in DialogueConversationCreated
	OriginConversationID string // set in DialogueConversationCreated
	OriginDeleted        bool   // set in DialogueConversationCreated
	ActivityEntries      []DialogueActivityEntry
	ActivityRounds       []DialogueActivityRound
	Speech               *DialogueSpeech
}

// DialogueStream delivers events of one reply. Recv returns io.EOF after the
// terminal event; Close requests cancellation.
type DialogueStream interface {
	Recv() (DialogueEvent, error)
	Close() error
}

// DialogueMessage is a message of a dialogue as seen through the port.
type DialogueMessage struct {
	Role string
	Text string
}

// Dialogue is the consumer-owned port to the conversation context: sending
// one batch of user messages with a streaming reply and reading recent
// history. Identifiers are opaque strings.
type Dialogue interface {
	SendMessages(ctx context.Context, conversationID string, texts []string, directive string) (DialogueStream, error)
	// Messages returns up to the last limit messages in chronological order;
	// limit <= 0 only checks that the conversation exists.
	Messages(ctx context.Context, conversationID string, limit int) ([]DialogueMessage, error)
}
