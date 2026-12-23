package domain

import "time"

// Event is a domain fact. Events accumulate in aggregates and are pulled
// by the application layer; there is no message broker in the MVP.
type Event interface {
	isConversationEvent()
}

type ConversationCreated struct {
	ConversationID ConversationID
	Title          string
	OccurredAt     time.Time
}

type UserMessageAdded struct {
	ConversationID ConversationID
	MessageID      MessageID
	Text           string
	OccurredAt     time.Time
}

type AssistantReplyStarted struct {
	ConversationID ConversationID
	MessageID      MessageID
	OccurredAt     time.Time
}

type AssistantReplyCompleted struct {
	ConversationID ConversationID
	MessageID      MessageID
	Text           string
	OccurredAt     time.Time
}

type AssistantReplyFailed struct {
	ConversationID ConversationID
	MessageID      MessageID
	Reason         string
	OccurredAt     time.Time
}

type AssistantReplyCancelled struct {
	ConversationID ConversationID
	MessageID      MessageID
	OccurredAt     time.Time
}

func (ConversationCreated) isConversationEvent()     {}
func (UserMessageAdded) isConversationEvent()        {}
func (AssistantReplyStarted) isConversationEvent()   {}
func (AssistantReplyCompleted) isConversationEvent() {}
func (AssistantReplyFailed) isConversationEvent()    {}
func (AssistantReplyCancelled) isConversationEvent() {}
