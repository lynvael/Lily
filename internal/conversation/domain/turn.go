package domain

import (
	"fmt"
	"strings"
	"time"
)

// Turn is the atomic unit of one user-message batch and its assistant reply.
// Reply.ID is the stable reply ID used on every reply event and cancellation.
type Turn struct {
	UserMessages []Message
	Reply        Reply
}

// NewUserMessages validates the batch and builds completed user messages in order.
func NewUserMessages(userIDs []MessageID, texts []string, now time.Time) ([]Message, error) {
	if len(texts) == 0 {
		return nil, fmt.Errorf("%w: no user messages", ErrEmptyMessage)
	}
	if len(userIDs) != len(texts) {
		return nil, fmt.Errorf("domain: user message batch has %d ids for %d texts", len(userIDs), len(texts))
	}
	messages := make([]Message, 0, len(texts))
	seen := make(map[MessageID]struct{}, len(userIDs))
	for i, text := range texts {
		content := strings.TrimSpace(text)
		if content == "" {
			return nil, fmt.Errorf("%w: user message text is empty", ErrEmptyMessage)
		}
		id := userIDs[i]
		if err := id.Validate(); err != nil {
			return nil, err
		}
		if _, duplicate := seen[id]; duplicate {
			return nil, fmt.Errorf("domain: duplicate user message id %s", id)
		}
		seen[id] = struct{}{}
		messages = append(messages, Message{
			id:        id,
			role:      RoleUser,
			content:   content,
			status:    MessageCompleted,
			createdAt: now,
			updatedAt: now,
		})
	}
	return messages, nil
}

// NewTurn validates the batch, builds completed user messages in order and a
// pending assistant reply placeholder.
func NewTurn(userIDs []MessageID, replyID MessageID, texts []string, now time.Time) (*Turn, error) {
	userMessages, err := NewUserMessages(userIDs, texts, now)
	if err != nil {
		return nil, err
	}
	if err := replyID.Validate(); err != nil {
		return nil, err
	}
	for _, msg := range userMessages {
		if msg.id == replyID {
			return nil, fmt.Errorf("domain: reply id %s used as user message", replyID)
		}
	}
	reply, err := NewPendingReply(replyID, now)
	if err != nil {
		return nil, err
	}
	return &Turn{UserMessages: userMessages, Reply: *reply}, nil
}

// StartReplyStreaming moves the turn's pending reply into streaming state.
func (t *Turn) StartReplyStreaming(now time.Time) error {
	return t.Reply.StartStreaming(now)
}

// UserMessageIDs returns the user message IDs in order.
func (t Turn) UserMessageIDs() []MessageID {
	ids := make([]MessageID, len(t.UserMessages))
	for i, m := range t.UserMessages {
		ids[i] = m.id
	}
	return ids
}

// Clone returns a deep copy of the turn suitable for repository calls.
func (t Turn) Clone() Turn {
	out := Turn{UserMessages: make([]Message, len(t.UserMessages)), Reply: t.Reply.Clone()}
	for i := range t.UserMessages {
		out.UserMessages[i] = t.UserMessages[i].snapshot()
	}
	return out
}
