package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const maxTitleLength = 200

// Storage caps in bytes; stored text is clipped at a rune boundary.
const (
	MaxReasoningBytes    = 128 << 10
	MaxToolArgumentBytes = 16 << 10
	MaxToolResultBytes   = 16 << 10
)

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

// Message is an immutable-except-via-aggregate conversation message.
type Message struct {
	id               MessageID
	role             Role
	content          string
	status           MessageStatus
	createdAt        time.Time
	updatedAt        time.Time
	stats            *ReplyStats
	reasoning        string
	reasoningClipped bool
	toolCalls        []ToolCallRecord
	activity         *ActivityIndex
	activityRestored bool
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

// Conversation is the aggregate root: title plus an ordered, append-only
// message history with at most one active generation.
type Conversation struct {
	id              ConversationID
	title           string
	createdAt       time.Time
	updatedAt       time.Time
	messages        []Message
	events          []Event
	activityUpdates []ActivityUpdate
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
	seenIDs := make(map[string]struct{}, len(artifacts.ToolCalls))
	for i, call := range artifacts.ToolCalls {
		if call.ID == "" {
			return Message{}, fmt.Errorf("tool call %d: %w: id is empty", i, ErrInvalidMessageArtifacts)
		}
		if _, duplicate := seenIDs[call.ID]; duplicate {
			return Message{}, fmt.Errorf(
				"tool call %d: %w: duplicate id %q",
				i,
				ErrInvalidMessageArtifacts,
				call.ID,
			)
		}
		seenIDs[call.ID] = struct{}{}
		if err := validateToolCallRecord(call); err != nil {
			return Message{}, fmt.Errorf("tool call %d: %w", i, err)
		}
		if terminal && call.Status == ToolCallRunning {
			return Message{}, fmt.Errorf(
				"tool call %d: %w: running tool call on %s message",
				i,
				ErrInvalidToolCall,
				status,
			)
		}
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
		id:               id,
		role:             role,
		content:          content,
		status:           status,
		createdAt:        createdAt,
		updatedAt:        updatedAt,
		stats:            cloneReplyStats(stats),
		reasoning:        artifacts.Reasoning,
		toolCalls:        cloneToolCallRecords(artifacts.ToolCalls),
		activity:         cloneActivityIndex(artifacts.Activity),
		activityRestored: artifacts.Activity != nil,
	}, nil
}

func (c *Conversation) ID() ConversationID   { return c.id }
func (c *Conversation) Title() string        { return c.title }
func (c *Conversation) CreatedAt() time.Time { return c.createdAt }
func (c *Conversation) UpdatedAt() time.Time { return c.updatedAt }

// Messages returns copies of the messages, including their tool-call slices.
func (c *Conversation) Messages() []Message {
	out := make([]Message, len(c.messages))
	for i := range c.messages {
		out[i] = snapshotMessage(c.messages[i])
	}
	return out
}

// Message returns a copy of the message with the given id.
func (c *Conversation) Message(id MessageID) (Message, bool) {
	for i := range c.messages {
		if c.messages[i].id == id {
			return snapshotMessage(c.messages[i]), true
		}
	}
	return Message{}, false
}

func snapshotMessage(m Message) Message {
	m.toolCalls = cloneToolCallRecords(m.toolCalls)
	m.activity = cloneActivityIndex(m.activity)
	return m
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
	update := ActivityUpdate{MessageID: id}
	if _, err := msg.ensureOpenActivityRound(now, &update); err != nil {
		return err
	}
	start := len(msg.content)
	msg.content += delta
	msg.recordActivitySegment(
		ActivityKindCommentary,
		ActivitySourceText,
		start,
		len(msg.content),
		now,
		&update,
	)
	c.recordActivityUpdate(update)
	msg.updatedAt = now
	c.touch(now)
	return nil
}

// AppendAssistantReasoning accumulates streaming reasoning text and returns the
// fragment that was accepted into storage. Empty deltas are ignored; the first
// delta past MaxReasoningBytes clips at a rune boundary and latches clipping,
// so later deltas are rejected and cannot refill the clipped tail.
func (c *Conversation) AppendAssistantReasoning(id MessageID, delta string, now time.Time) (string, error) {
	if delta == "" {
		return "", nil
	}
	msg, err := c.message(id)
	if err != nil {
		return "", err
	}
	if msg.status != MessageStreaming {
		return "", fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, id, msg.status)
	}
	if msg.reasoningClipped {
		return "", nil
	}
	update := ActivityUpdate{MessageID: id}
	if _, err := msg.ensureOpenActivityRound(now, &update); err != nil {
		return "", err
	}
	start := len(msg.reasoning)
	accepted := delta
	if len(msg.reasoning)+len(delta) > MaxReasoningBytes {
		combined, _ := clipToBytes(msg.reasoning+delta, MaxReasoningBytes)
		accepted = combined[start:]
		msg.reasoning = combined
		msg.reasoningClipped = true
	} else {
		msg.reasoning += delta
	}
	if accepted != "" {
		msg.recordActivitySegment(
			ActivityKindReasoning,
			ActivitySourceReasoning,
			start,
			len(msg.reasoning),
			now,
			&update,
		)
	}
	c.recordActivityUpdate(update)
	msg.updatedAt = now
	c.touch(now)
	return accepted, nil
}

// UniqueToolCallID returns a deterministic record ID not present in used. An
// empty id is synthesized as tc_<position>, skipping used IDs; a colliding id
// gets a numeric suffix.
func UniqueToolCallID(used []string, id string, position int) string {
	contains := func(candidate string) bool {
		for _, existing := range used {
			if existing == candidate {
				return true
			}
		}
		return false
	}
	if id == "" {
		for n := position; ; n++ {
			candidate := fmt.Sprintf("tc_%d", n)
			if !contains(candidate) {
				return candidate
			}
		}
	}
	if !contains(id) {
		return id
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s_%d", id, n)
		if !contains(candidate) {
			return candidate
		}
	}
}

// StartToolCall appends a running tool-call record to a streaming assistant
// message and returns its index. An empty ID is synthesized as tc_<n> from the
// 1-based position; colliding IDs are deduplicated. Arguments past
// MaxToolArgumentBytes are clipped at a rune boundary and mark the record
// truncated.
func (c *Conversation) StartToolCall(id MessageID, rec ToolCallRecord, now time.Time) (int, error) {
	return c.StartToolCallWithMetadata(id, rec, nil, now)
}

// StartToolCallWithMetadata appends a running tool-call record together with
// trusted semantic metadata on its activity entry. Existing callers that have
// no trusted metadata use StartToolCall.
func (c *Conversation) StartToolCallWithMetadata(
	id MessageID,
	rec ToolCallRecord,
	metadata *ActivityMetadata,
	now time.Time,
) (int, error) {
	msg, err := c.message(id)
	if err != nil {
		return 0, err
	}
	if msg.status != MessageStreaming {
		return 0, fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, id, msg.status)
	}
	if rec.Name == "" {
		return 0, fmt.Errorf("%w: name is empty", ErrInvalidToolCall)
	}
	index := len(msg.toolCalls)
	used := make([]string, 0, len(msg.toolCalls))
	for _, existing := range msg.toolCalls {
		used = append(used, existing.ID)
	}
	if msg.activity != nil {
		for _, entry := range msg.activity.Entries {
			used = append(used, entry.ID)
		}
	}
	rec.ID = UniqueToolCallID(used, rec.ID, index+1)
	arguments, clipped := clipToBytes(rec.Arguments, MaxToolArgumentBytes)
	rec.Arguments = arguments
	rec.Result = ""
	rec.Status = ToolCallRunning
	rec.IsError = false
	rec.Duration = 0
	rec.Truncated = clipped
	rec.startedAt = now
	msg.toolCalls = append(msg.toolCalls, rec)
	update := ActivityUpdate{MessageID: id}
	round := msg.ensureToolActivityRound(now, &update)
	msg.recordActivityAction(rec.ID, round, metadata, now, &update)
	c.recordActivityUpdate(update)
	msg.updatedAt = now
	c.touch(now)
	return index, nil
}

// FinishToolCall finalizes the running tool-call record at index with a terminal
// status. Results past MaxToolResultBytes are clipped at a rune boundary and
// mark the record truncated; a negative duration is rejected.
func (c *Conversation) FinishToolCall(
	id MessageID,
	index int,
	result string,
	status ToolCallStatus,
	isError bool,
	duration time.Duration,
	truncated bool,
	now time.Time,
) error {
	msg, err := c.message(id)
	if err != nil {
		return err
	}
	if msg.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, id, msg.status)
	}
	if index < 0 || index >= len(msg.toolCalls) {
		return fmt.Errorf("%w: index %d out of range [0,%d)", ErrInvalidToolCall, index, len(msg.toolCalls))
	}
	switch status {
	case ToolCallCompleted, ToolCallFailed, ToolCallCancelled:
	default:
		return fmt.Errorf("%w: terminal status required, got %q", ErrInvalidToolCall, status)
	}
	if duration < 0 {
		return fmt.Errorf("%w: duration %s must be >= 0", ErrInvalidToolCall, duration)
	}
	rec := &msg.toolCalls[index]
	if rec.Status != ToolCallRunning {
		return fmt.Errorf("%w: tool call %d in status %q, expected running", ErrInvalidToolCall, index, rec.Status)
	}
	clippedResult, clipped := clipToBytes(result, MaxToolResultBytes)
	rec.Result = clippedResult
	rec.Status = status
	rec.IsError = isError
	rec.Duration = duration
	rec.Truncated = rec.Truncated || truncated || clipped
	rec.startedAt = time.Time{}
	update := ActivityUpdate{MessageID: id}
	msg.finishActivityAction(rec.ID, now, duration, &update)
	c.recordActivityUpdate(update)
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
	for _, call := range msg.toolCalls {
		if call.Status == ToolCallRunning {
			return fmt.Errorf("%w: message %s has a running tool call", ErrInvalidToolCall, id)
		}
	}
	if err := validateReplyStatsForMessage(msg.role, stats); err != nil {
		return err
	}
	update := ActivityUpdate{MessageID: id}
	if finalRound := msg.closeOpenActivityRound(ActivityBoundaryCompleted, now, &update); finalRound != nil {
		msg.promoteFinalActivity(finalRound.Number, &update)
	}
	c.recordActivityUpdate(update)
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
	update := ActivityUpdate{MessageID: id}
	msg.closeOpenActivityRound(ActivityBoundaryFailed, now, &update)
	finalizeRunningToolCalls(msg, ToolCallFailed, now, &update)
	c.recordActivityUpdate(update)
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
	update := ActivityUpdate{MessageID: id}
	msg.closeOpenActivityRound(ActivityBoundaryCancelled, now, &update)
	finalizeRunningToolCalls(msg, ToolCallCancelled, now, &update)
	c.recordActivityUpdate(update)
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

// finalizeRunningToolCalls closes tool calls left running by a reply that
// failed or was cancelled; elapsed time is only known for calls started in
// this process.
func finalizeRunningToolCalls(msg *Message, status ToolCallStatus, now time.Time, update *ActivityUpdate) {
	failed := status == ToolCallFailed
	for i := range msg.toolCalls {
		rec := &msg.toolCalls[i]
		if rec.Status != ToolCallRunning {
			continue
		}
		rec.Status = status
		rec.IsError = failed
		if !rec.startedAt.IsZero() {
			elapsed := now.Sub(rec.startedAt)
			if elapsed < 0 {
				elapsed = 0
			}
			rec.Duration = elapsed
			msg.finishActivityAction(rec.ID, now, elapsed, update)
		}
		rec.startedAt = time.Time{}
	}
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

// PullActivityUpdates returns accumulated activity changes and clears them.
// Callers merge entries by stable ID and rounds by number.
func (c *Conversation) PullActivityUpdates() []ActivityUpdate {
	if len(c.activityUpdates) == 0 {
		return nil
	}
	out := make([]ActivityUpdate, len(c.activityUpdates))
	for i := range c.activityUpdates {
		out[i] = c.activityUpdates[i].clone()
	}
	c.activityUpdates = nil
	return out
}

func (c *Conversation) recordActivityUpdate(update ActivityUpdate) {
	if len(update.Entries) == 0 && len(update.Rounds) == 0 {
		return
	}
	c.activityUpdates = append(c.activityUpdates, update.clone())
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

// clipToBytes truncates s to at most limit bytes without splitting a UTF-8
// rune; the bool reports whether clipping happened.
func clipToBytes(s string, limit int) (string, bool) {
	if len(s) <= limit {
		return s, false
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

func cloneToolCallRecords(records []ToolCallRecord) []ToolCallRecord {
	if len(records) == 0 {
		return nil
	}
	out := make([]ToolCallRecord, len(records))
	copy(out, records)
	return out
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
