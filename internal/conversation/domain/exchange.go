package domain

import (
	"fmt"
	"time"
)

// ExchangeMove is the validated transition that moves the current exchange
// (the ordered user messages of the active turn plus its streaming assistant
// reply) from an origin conversation to a fresh destination. It carries the
// two resulting conversation states; the aggregate it was planned from is not
// mutated.
type ExchangeMove struct {
	origin       *Conversation
	destination  *Conversation
	deleteOrigin bool
}

// PlanExchangeMove validates and plans moving the exchange named by
// userMessageIDs followed by replyID from c into the new destination. The
// exchange must be the exact suffix of c, every listed user id must name a
// user message, and the reply must be a streaming assistant message. The
// origin is marked for deletion when no message precedes the exchange.
// Adopting the result happens through Origin and Destination after
// persistence succeeds.
func (c *Conversation) PlanExchangeMove(
	destination *Conversation,
	userMessageIDs []MessageID,
	replyID MessageID,
	now time.Time,
) (ExchangeMove, error) {
	if destination == nil {
		return ExchangeMove{}, fmt.Errorf("%w: destination is nil", ErrInvalidExchange)
	}
	if destination.id == c.id {
		return ExchangeMove{}, fmt.Errorf("%w: destination %s is the origin", ErrInvalidExchange, destination.id)
	}
	if len(destination.messages) != 0 {
		return ExchangeMove{}, fmt.Errorf("%w: destination %s is not new", ErrInvalidExchange, destination.id)
	}
	if len(userMessageIDs) == 0 {
		return ExchangeMove{}, fmt.Errorf("%w: no user messages", ErrInvalidExchange)
	}
	if err := replyID.Validate(); err != nil {
		return ExchangeMove{}, fmt.Errorf("%w: reply id: %w", ErrInvalidExchange, err)
	}
	seen := make(map[MessageID]struct{}, len(userMessageIDs))
	for _, id := range userMessageIDs {
		if err := id.Validate(); err != nil {
			return ExchangeMove{}, fmt.Errorf("%w: user message id: %w", ErrInvalidExchange, err)
		}
		if id == replyID {
			return ExchangeMove{}, fmt.Errorf("%w: reply %s listed as a user message", ErrInvalidExchange, id)
		}
		if _, duplicate := seen[id]; duplicate {
			return ExchangeMove{}, fmt.Errorf("%w: duplicate user message %s", ErrInvalidExchange, id)
		}
		seen[id] = struct{}{}
	}

	exchangeLen := len(userMessageIDs) + 1
	if len(c.messages) < exchangeLen {
		return ExchangeMove{}, fmt.Errorf(
			"%w: origin %s has %d messages, exchange needs %d",
			ErrInvalidExchange,
			c.id,
			len(c.messages),
			exchangeLen,
		)
	}
	split := len(c.messages) - exchangeLen
	for i, id := range userMessageIDs {
		msg := c.messages[split+i]
		if msg.id != id || msg.role != RoleUser {
			return ExchangeMove{}, fmt.Errorf(
				"%w: %s is not the user message at position %d",
				ErrInvalidExchange,
				id,
				split+i,
			)
		}
	}
	reply := c.messages[len(c.messages)-1]
	if reply.id != replyID || reply.role != RoleAssistant {
		return ExchangeMove{}, fmt.Errorf("%w: %s is not the trailing assistant reply", ErrInvalidExchange, replyID)
	}
	if reply.status != MessageStreaming {
		return ExchangeMove{}, fmt.Errorf(
			"%w: reply %s in state %q, expected %s",
			ErrInvalidExchange,
			replyID,
			reply.status,
			MessageStreaming,
		)
	}

	retained := make([]Message, split)
	for i := range retained {
		retained[i] = cloneMessage(c.messages[i])
	}
	moved := make([]Message, exchangeLen)
	for i := range moved {
		moved[i] = cloneMessage(c.messages[split+i])
	}
	origin := c.cloneWithMessages(retained, now)
	newDestination := destination.cloneWithMessages(moved, now)
	return ExchangeMove{
		origin:       origin,
		destination:  newDestination,
		deleteOrigin: split == 0,
	}, nil
}

// Origin returns a copy of the origin conversation state after the move. When
// DeleteOrigin is true the origin has no messages left.
func (m ExchangeMove) Origin() *Conversation { return m.origin.clone() }

// Destination returns a copy of the destination conversation state after the
// move.
func (m ExchangeMove) Destination() *Conversation { return m.destination.clone() }

// FinishToolCall finalizes a running tool call on the destination candidate
// before the move is persisted, so the terminal card travels in the same
// transaction as the exchange.
func (m ExchangeMove) FinishToolCall(
	replyID MessageID,
	index int,
	result string,
	status ToolCallStatus,
	isError bool,
	duration time.Duration,
	truncated bool,
	now time.Time,
) error {
	if m.destination == nil {
		return fmt.Errorf("%w: destination is nil", ErrInvalidExchange)
	}
	return m.destination.FinishToolCall(replyID, index, result, status, isError, duration, truncated, now)
}

// DeleteOrigin reports whether the origin has no messages left after the move
// and must be deleted instead of updated.
func (m ExchangeMove) DeleteOrigin() bool { return m.deleteOrigin }

func cloneMessage(m Message) Message {
	m.stats = cloneReplyStats(m.stats)
	m.toolCalls = cloneToolCallRecords(m.toolCalls)
	m.activity = cloneActivityIndex(m.activity)
	return m
}

func (c *Conversation) clone() *Conversation {
	if c == nil {
		return nil
	}
	messages := make([]Message, len(c.messages))
	for i := range messages {
		messages[i] = cloneMessage(c.messages[i])
	}
	return c.cloneWithMessages(messages, c.updatedAt)
}

func (c *Conversation) cloneWithMessages(messages []Message, updatedAt time.Time) *Conversation {
	if c == nil {
		return nil
	}
	out := &Conversation{
		id:        c.id,
		title:     c.title,
		createdAt: c.createdAt,
		updatedAt: updatedAt,
		messages:  messages,
	}
	if len(c.events) > 0 {
		out.events = append([]Event(nil), c.events...)
	}
	if len(c.activityUpdates) > 0 {
		out.activityUpdates = make([]ActivityUpdate, len(c.activityUpdates))
		for i := range c.activityUpdates {
			out.activityUpdates[i] = c.activityUpdates[i].clone()
		}
	}
	return out
}
