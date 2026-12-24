package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const maxTitleLength = 200

// Role of a conversation message participant.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleSystem    Role = "system"
	// RoleTool is a transient tool-result role in provider requests; it is
	// never stored in a Conversation.
	RoleTool Role = "tool"
)

// MessageStatus is the lifecycle state of a message.
type MessageStatus string

const (
	MessagePending   MessageStatus = "pending"
	MessageStreaming MessageStatus = "streaming"
	MessageCompleted MessageStatus = "completed"
	MessageFailed    MessageStatus = "failed"
	MessageCancelled MessageStatus = "cancelled"
)

// Message is an immutable-except-via-aggregate conversation message.
type Message struct {
	id        MessageID
	role      Role
	content   string
	status    MessageStatus
	createdAt time.Time
	updatedAt time.Time
	stats     *ReplyStats
}

func (m Message) ID() MessageID         { return m.id }
func (m Message) Role() Role            { return m.role }
func (m Message) Text() string          { return m.content }
func (m Message) Status() MessageStatus { return m.status }
func (m Message) CreatedAt() time.Time  { return m.createdAt }
func (m Message) UpdatedAt() time.Time  { return m.updatedAt }

// Stats returns a copy of the reply statistics snapshot (nil = unknown/legacy).
func (m Message) Stats() *ReplyStats { return cloneReplyStats(m.stats) }

// Conversation is the aggregate root: title plus an ordered, append-only
// message history with at most one active generation.
type Conversation struct {
	id        ConversationID
	title     string
	createdAt time.Time
	updatedAt time.Time
	messages  []Message
	events    []Event
}

func NewConversation(id ConversationID, title string, now time.Time) (*Conversation, error) {
	if err := id.Validate(); err != nil {
		return nil, err
	}
	normalized, err := normalizeTitle(title)
	if err != nil {
		return nil, err
	}
	c := &Conversation{
		id:        id,
		title:     normalized,
		createdAt: now,
		updatedAt: now,
	}
	c.events = append(c.events, ConversationCreated{
		ConversationID: id,
		Title:          normalized,
		OccurredAt:     now,
	})
	return c, nil
}

// RestoreConversation rebuilds an aggregate from persistence without
// producing events. It validates IDs, title, roles/statuses and the
// "at most one active generation" invariant.
func RestoreConversation(id ConversationID, title string, createdAt, updatedAt time.Time, messages []Message) (*Conversation, error) {
	if err := id.Validate(); err != nil {
		return nil, err
	}
	normalized, err := normalizeTitle(title)
	if err != nil {
		return nil, err
	}
	if err := validateActiveGeneration(messages); err != nil {
		return nil, err
	}
	return &Conversation{
		id:        id,
		title:     normalized,
		createdAt: createdAt,
		updatedAt: updatedAt,
		messages:  messages,
	}, nil
}

// RestoreMessage rebuilds a message from persistence without producing events.
func RestoreMessage(
	id MessageID,
	role Role,
	content string,
	status MessageStatus,
	createdAt, updatedAt time.Time,
	stats *ReplyStats,
) (Message, error) {
	if err := id.Validate(); err != nil {
		return Message{}, err
	}
	switch role {
	case RoleUser, RoleAssistant, RoleSystem:
	default:
		return Message{}, fmt.Errorf("domain: invalid role %q", role)
	}
	switch status {
	case MessagePending, MessageStreaming, MessageCompleted, MessageFailed, MessageCancelled:
	default:
		return Message{}, fmt.Errorf("domain: invalid message status %q", status)
	}
	if (status == MessagePending || status == MessageStreaming) && role != RoleAssistant {
		return Message{}, fmt.Errorf("domain: active generation requires assistant role, got %q", role)
	}
	if stats != nil {
		if role != RoleAssistant {
			return Message{}, fmt.Errorf("%w: stats are only allowed on assistant messages", ErrInvalidReplyStats)
		}
		if status != MessageCompleted && status != MessageFailed && status != MessageCancelled {
			return Message{}, fmt.Errorf("%w: stats are only allowed on terminal messages", ErrInvalidReplyStats)
		}
		if err := stats.Validate(); err != nil {
			return Message{}, err
		}
	}
	return Message{
		id:        id,
		role:      role,
		content:   content,
		status:    status,
		createdAt: createdAt,
		updatedAt: updatedAt,
		stats:     cloneReplyStats(stats),
	}, nil
}

func (c *Conversation) ID() ConversationID   { return c.id }
func (c *Conversation) Title() string        { return c.title }
func (c *Conversation) CreatedAt() time.Time { return c.createdAt }
func (c *Conversation) UpdatedAt() time.Time { return c.updatedAt }

// Messages returns a copy of the message slice.
func (c *Conversation) Messages() []Message {
	out := make([]Message, len(c.messages))
	copy(out, c.messages)
	return out
}

// Message returns a copy of the message with the given id.
func (c *Conversation) Message(id MessageID) (Message, bool) {
	for _, m := range c.messages {
		if m.id == id {
			return m, true
		}
	}
	return Message{}, false
}

func (c *Conversation) AppendUserMessage(id MessageID, text string, now time.Time) (Message, error) {
	content := strings.TrimSpace(text)
	if content == "" {
		return Message{}, fmt.Errorf("%w: user message text is empty", ErrEmptyMessage)
	}
	if err := id.Validate(); err != nil {
		return Message{}, err
	}
	msg := Message{
		id:        id,
		role:      RoleUser,
		content:   content,
		status:    MessageCompleted,
		createdAt: now,
		updatedAt: now,
	}
	c.messages = append(c.messages, msg)
	c.touch(now)
	c.events = append(c.events, UserMessageAdded{
		ConversationID: c.id,
		MessageID:      id,
		Text:           content,
		OccurredAt:     now,
	})
	return msg, nil
}

// AppendAssistantMessage records a completed assistant message without a user
// message or streaming generation; no generation may be active.
func (c *Conversation) AppendAssistantMessage(id MessageID, text string, now time.Time) (Message, error) {
	content := strings.TrimSpace(text)
	if content == "" {
		return Message{}, fmt.Errorf("%w: assistant message text is empty", ErrEmptyMessage)
	}
	if err := id.Validate(); err != nil {
		return Message{}, err
	}
	if c.hasActiveGeneration() {
		return Message{}, fmt.Errorf("%w: conversation %s already has an active reply", ErrGenerationInProgress, c.id)
	}
	msg := Message{
		id:        id,
		role:      RoleAssistant,
		content:   content,
		status:    MessageCompleted,
		createdAt: now,
		updatedAt: now,
	}
	c.messages = append(c.messages, msg)
	c.touch(now)
	c.events = append(c.events, AssistantReplyCompleted{
		ConversationID: c.id,
		MessageID:      id,
		Text:           content,
		OccurredAt:     now,
	})
	return msg, nil
}

// BeginAssistantReply creates the assistant reply placeholder in pending state.
func (c *Conversation) BeginAssistantReply(id MessageID, now time.Time) (Message, error) {
	if err := id.Validate(); err != nil {
		return Message{}, err
	}
	if c.hasActiveGeneration() {
		return Message{}, fmt.Errorf("%w: conversation %s already has an active reply", ErrGenerationInProgress, c.id)
	}
	msg := Message{
		id:        id,
		role:      RoleAssistant,
		status:    MessagePending,
		createdAt: now,
		updatedAt: now,
	}
	c.messages = append(c.messages, msg)
	c.touch(now)
	c.events = append(c.events, AssistantReplyStarted{
		ConversationID: c.id,
		MessageID:      id,
		OccurredAt:     now,
	})
	return msg, nil
}

// StartAssistantStreaming moves a pending reply into streaming state.
// It is a technical transition and produces no event.
func (c *Conversation) StartAssistantStreaming(id MessageID, now time.Time) error {
	msg, err := c.message(id)
	if err != nil {
		return err
	}
	if msg.status != MessagePending {
		return fmt.Errorf("%w: message %s in state %q, expected pending", ErrInvalidMessageState, id, msg.status)
	}
	msg.status = MessageStreaming
	msg.updatedAt = now
	c.touch(now)
	return nil
}

// AppendAssistantDelta accumulates a streaming delta. Empty deltas are ignored.
func (c *Conversation) AppendAssistantDelta(id MessageID, delta string, now time.Time) error {
	if delta == "" {
		return nil
	}
	msg, err := c.message(id)
	if err != nil {
		return err
	}
	if msg.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, id, msg.status)
	}
	msg.content += delta
	msg.updatedAt = now
	c.touch(now)
	return nil
}

func (c *Conversation) CompleteAssistantReply(id MessageID, now time.Time, stats *ReplyStats) error {
	msg, err := c.message(id)
	if err != nil {
		return err
	}
	if msg.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, id, msg.status)
	}
	if err := validateReplyStatsForMessage(msg.role, stats); err != nil {
		return err
	}
	msg.status = MessageCompleted
	msg.updatedAt = now
	msg.stats = cloneReplyStats(stats)
	c.touch(now)
	c.events = append(c.events, AssistantReplyCompleted{
		ConversationID: c.id,
		MessageID:      id,
		Text:           msg.content,
		OccurredAt:     now,
	})
	return nil
}

// FailAssistantReply fails an active reply (pending or streaming) and records
// the reason in the event.
func (c *Conversation) FailAssistantReply(id MessageID, reason string, now time.Time, stats *ReplyStats) error {
	msg, err := c.message(id)
	if err != nil {
		return err
	}
	if msg.status != MessagePending && msg.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected pending or streaming", ErrInvalidMessageState, id, msg.status)
	}
	if err := validateReplyStatsForMessage(msg.role, stats); err != nil {
		return err
	}
	msg.status = MessageFailed
	msg.updatedAt = now
	msg.stats = cloneReplyStats(stats)
	c.touch(now)
	c.events = append(c.events, AssistantReplyFailed{
		ConversationID: c.id,
		MessageID:      id,
		Reason:         reason,
		OccurredAt:     now,
	})
	return nil
}

func (c *Conversation) CancelAssistantReply(id MessageID, now time.Time, stats *ReplyStats) error {
	msg, err := c.message(id)
	if err != nil {
		return err
	}
	if msg.status != MessagePending && msg.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected pending or streaming", ErrInvalidMessageState, id, msg.status)
	}
	if err := validateReplyStatsForMessage(msg.role, stats); err != nil {
		return err
	}
	msg.status = MessageCancelled
	msg.updatedAt = now
	msg.stats = cloneReplyStats(stats)
	c.touch(now)
	c.events = append(c.events, AssistantReplyCancelled{
		ConversationID: c.id,
		MessageID:      id,
		OccurredAt:     now,
	})
	return nil
}

func validateReplyStatsForMessage(role Role, stats *ReplyStats) error {
	if stats == nil {
		return nil
	}
	if role != RoleAssistant {
		return fmt.Errorf("%w: stats are only allowed on assistant messages", ErrInvalidReplyStats)
	}
	return stats.Validate()
}

func (c *Conversation) Rename(title string, now time.Time) error {
	normalized, err := normalizeTitle(title)
	if err != nil {
		return err
	}
	c.title = normalized
	c.touch(now)
	return nil
}

// PullEvents returns accumulated events and clears them.
func (c *Conversation) PullEvents() []Event {
	if len(c.events) == 0 {
		return nil
	}
	out := c.events
	c.events = nil
	return out
}

func (c *Conversation) message(id MessageID) (*Message, error) {
	for i := range c.messages {
		if c.messages[i].id == id {
			return &c.messages[i], nil
		}
	}
	return nil, fmt.Errorf("%w: %s", ErrMessageNotFound, id)
}

func (c *Conversation) hasActiveGeneration() bool {
	for _, m := range c.messages {
		if m.status == MessagePending || m.status == MessageStreaming {
			return true
		}
	}
	return false
}

func (c *Conversation) touch(now time.Time) {
	c.updatedAt = now
}

func normalizeTitle(title string) (string, error) {
	normalized := strings.TrimSpace(title)
	if normalized == "" {
		return "", fmt.Errorf("%w: title is empty", ErrInvalidTitle)
	}
	if utf8.RuneCountInString(normalized) > maxTitleLength {
		return "", fmt.Errorf("%w: title longer than %d characters", ErrInvalidTitle, maxTitleLength)
	}
	return normalized, nil
}

func validateActiveGeneration(messages []Message) error {
	active := 0
	for _, m := range messages {
		if m.status == MessagePending || m.status == MessageStreaming {
			active++
		}
	}
	if active > 1 {
		return fmt.Errorf("%w: %d active generations", ErrGenerationInProgress, active)
	}
	return nil
}
