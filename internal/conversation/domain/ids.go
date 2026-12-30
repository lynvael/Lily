package domain

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const messageIDPrefix = "msg_"

// MessageID identifies a message and doubles as the stable reply ID: "msg_"
// prefix + UUIDv7.
type MessageID string

func NewMessageID() (MessageID, error) {
	u, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("domain: new message id: %w", err)
	}
	return MessageID(messageIDPrefix + u.String()), nil
}

func ParseMessageID(s string) (MessageID, error) {
	id := MessageID(s)
	if err := id.Validate(); err != nil {
		return "", err
	}
	return id, nil
}

func (id MessageID) Validate() error {
	value := string(id)
	if !strings.HasPrefix(value, messageIDPrefix) {
		return fmt.Errorf("domain: invalid id %q: missing prefix %q", value, messageIDPrefix)
	}
	if _, err := uuid.Parse(value[len(messageIDPrefix):]); err != nil {
		return fmt.Errorf("domain: invalid id %q: %w", value, err)
	}
	return nil
}
