package domain

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const (
	conversationIDPrefix = "conv_"
	messageIDPrefix      = "msg_"
)

// ConversationID identifies a conversation: "conv_" prefix + UUIDv7.
type ConversationID string

// MessageID identifies a message: "msg_" prefix + UUIDv7.
type MessageID string

func NewConversationID() (ConversationID, error) {
	u, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("domain: new conversation id: %w", err)
	}
	return ConversationID(conversationIDPrefix + u.String()), nil
}

func NewMessageID() (MessageID, error) {
	u, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("domain: new message id: %w", err)
	}
	return MessageID(messageIDPrefix + u.String()), nil
}

func ParseConversationID(s string) (ConversationID, error) {
	id := ConversationID(s)
	if err := id.Validate(); err != nil {
		return "", err
	}
	return id, nil
}

func ParseMessageID(s string) (MessageID, error) {
	id := MessageID(s)
	if err := id.Validate(); err != nil {
		return "", err
	}
	return id, nil
}

func (id ConversationID) Validate() error {
	return validateID(string(id), conversationIDPrefix)
}

func (id MessageID) Validate() error {
	return validateID(string(id), messageIDPrefix)
}

func validateID(value, prefix string) error {
	if !strings.HasPrefix(value, prefix) {
		return fmt.Errorf("domain: invalid id %q: missing prefix %q", value, prefix)
	}
	if _, err := uuid.Parse(value[len(prefix):]); err != nil {
		return fmt.Errorf("domain: invalid id %q: %w", value, err)
	}
	return nil
}
