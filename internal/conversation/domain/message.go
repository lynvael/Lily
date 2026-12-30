package domain

import (
	"fmt"
	"time"
)

// Storage caps in bytes; stored text is clipped at a rune boundary.
const (
	MaxReasoningBytes    = 128 << 10
	MaxToolArgumentBytes = 16 << 10
	MaxToolResultBytes   = 16 << 10
)

// Role of a dialogue message participant.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleSystem    Role = "system"
	// RoleTool is a transient tool-result role in provider requests; it is
	// never stored in the dialogue.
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

// ToolCallStatus is the lifecycle state of one recorded tool call.
type ToolCallStatus string

const (
	ToolCallRunning   ToolCallStatus = "running"
	ToolCallCompleted ToolCallStatus = "completed"
	ToolCallFailed    ToolCallStatus = "failed"
	ToolCallCancelled ToolCallStatus = "cancelled"
)

// ToolCallRecord is one tool call requested by the model during an assistant
// reply, in call order.
type ToolCallRecord struct {
	ID        string
	Name      string
	Arguments string // raw JSON arguments text
	Result    string // raw tool result; empty while running
	Status    ToolCallStatus
	IsError   bool
	Duration  time.Duration
	Truncated bool // arguments and/or result were clipped for storage

	// startedAt measures elapsed time when an active call is finalized without
	// a reported duration; zero after restore or once finished.
	startedAt time.Time
}

// RestoredArtifacts groups the optional assistant artifacts restored with a
// message: reasoning text, ordered tool-call records and the activity index.
type RestoredArtifacts struct {
	Reasoning string
	ToolCalls []ToolCallRecord
	Activity  *ActivityIndex
}

// Message is an immutable stored dialogue message. Assistant messages carry
// optional reasoning, tool-call artifacts, activity index and terminal stats.
type Message struct {
	id        MessageID
	role      Role
	content   string
	status    MessageStatus
	createdAt time.Time
	updatedAt time.Time
	stats     *ReplyStats
	reasoning string
	toolCalls []ToolCallRecord
	activity  *ActivityIndex
}

func (m Message) ID() MessageID         { return m.id }
func (m Message) Role() Role            { return m.role }
func (m Message) Text() string          { return m.content }
func (m Message) Status() MessageStatus { return m.status }
func (m Message) CreatedAt() time.Time  { return m.createdAt }
func (m Message) UpdatedAt() time.Time  { return m.updatedAt }

// Stats returns a copy of the reply statistics snapshot (nil = unknown/legacy).
func (m Message) Stats() *ReplyStats { return cloneReplyStats(m.stats) }

// Reasoning returns the assistant reasoning text (empty = none).
func (m Message) Reasoning() string { return m.reasoning }

// ToolCalls returns a copy of the tool-call records in call order (nil = none).
func (m Message) ToolCalls() []ToolCallRecord { return cloneToolCallRecords(m.toolCalls) }

// RestoreMessage rebuilds a stored message from persistence without producing
// events. It validates IDs, roles/statuses and assistant artifacts.
func RestoreMessage(
	id MessageID,
	role Role,
	content string,
	status MessageStatus,
	createdAt, updatedAt time.Time,
	artifacts RestoredArtifacts,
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
	hasArtifacts := artifacts.Reasoning != "" || len(artifacts.ToolCalls) > 0 || artifacts.Activity != nil
	if hasArtifacts && role != RoleAssistant {
		return Message{}, fmt.Errorf(
			"%w: reasoning, tool calls and activity are only allowed on assistant messages",
			ErrInvalidMessageArtifacts,
		)
	}
	terminal := status == MessageCompleted || status == MessageFailed || status == MessageCancelled
	if err := validateToolCallRecords(artifacts.ToolCalls, terminal, status); err != nil {
		return Message{}, err
	}
	if artifacts.Activity != nil {
		if err := validateActivityIndex(
			artifacts.Activity,
			content,
			artifacts.Reasoning,
			artifacts.ToolCalls,
			status,
		); err != nil {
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
		reasoning: artifacts.Reasoning,
		toolCalls: cloneToolCallRecords(artifacts.ToolCalls),
		activity:  cloneActivityIndex(artifacts.Activity),
	}, nil
}

func validateToolCallRecords(calls []ToolCallRecord, terminal bool, status MessageStatus) error {
	seenIDs := make(map[string]struct{}, len(calls))
	for i, call := range calls {
		if call.ID == "" {
			return fmt.Errorf("tool call %d: %w: id is empty", i, ErrInvalidMessageArtifacts)
		}
		if _, duplicate := seenIDs[call.ID]; duplicate {
			return fmt.Errorf(
				"tool call %d: %w: duplicate id %q",
				i,
				ErrInvalidMessageArtifacts,
				call.ID,
			)
		}
		seenIDs[call.ID] = struct{}{}
		if err := validateToolCallRecord(call); err != nil {
			return fmt.Errorf("tool call %d: %w", i, err)
		}
		if terminal && call.Status == ToolCallRunning {
			return fmt.Errorf(
				"tool call %d: %w: running tool call on %s message",
				i,
				ErrInvalidToolCall,
				status,
			)
		}
	}
	return nil
}

func validateToolCallRecord(rec ToolCallRecord) error {
	switch rec.Status {
	case ToolCallRunning, ToolCallCompleted, ToolCallFailed, ToolCallCancelled:
	default:
		return fmt.Errorf("%w: unknown status %q", ErrInvalidToolCall, rec.Status)
	}
	if rec.Name == "" {
		return fmt.Errorf("%w: name is empty", ErrInvalidToolCall)
	}
	if rec.Duration < 0 {
		return fmt.Errorf("%w: duration %s must be >= 0", ErrInvalidToolCall, rec.Duration)
	}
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

func cloneToolCallRecords(records []ToolCallRecord) []ToolCallRecord {
	if len(records) == 0 {
		return nil
	}
	out := make([]ToolCallRecord, len(records))
	copy(out, records)
	return out
}

func (m Message) snapshot() Message {
	m.toolCalls = cloneToolCallRecords(m.toolCalls)
	m.activity = cloneActivityIndex(m.activity)
	return m
}
