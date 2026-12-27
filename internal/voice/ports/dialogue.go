package ports

import "context"

// DialogueEventKind classifies an event of a dialogue reply stream.
type DialogueEventKind string

const (
	DialogueStarted             DialogueEventKind = "started"
	DialogueDelta               DialogueEventKind = "delta"
	DialogueDone                DialogueEventKind = "done"
	DialogueFailed              DialogueEventKind = "failed"
	DialogueCancelled           DialogueEventKind = "cancelled"
	DialogueConversationCreated DialogueEventKind = "conversation_created"
)

// DialogueEvent is one event of a dialogue reply stream. ConversationID is
// the current owner of the reply on every event (the destination after a
// committed exchange move); queued events keep the owner they were emitted
// under.
type DialogueEvent struct {
	Kind                 DialogueEventKind
	MessageID            string
	UserMessageIDs       []string // set in DialogueStarted and DialogueConversationCreated
	Delta                string
	Text                 string // set in DialogueDone
	Err                  error  // set in DialogueFailed
	ConversationID       string // current owner; destination in DialogueConversationCreated
	Title                string // set in DialogueConversationCreated
	OriginConversationID string // set in DialogueConversationCreated
	OriginDeleted        bool   // set in DialogueConversationCreated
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
