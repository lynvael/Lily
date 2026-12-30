package domain

import (
	"fmt"
	"time"
	"unicode/utf8"
)

// Reply is the assistant reply state of one Turn. MessageID is the stable
// reply ID across streaming events, cancellation and persistence.
type Reply struct {
	id               MessageID
	status           MessageStatus
	content          string
	reasoning        string
	reasoningClipped bool
	toolCalls        []ToolCallRecord
	activity         *ActivityIndex
	activityRestored bool
	stats            *ReplyStats
	createdAt        time.Time
	updatedAt        time.Time
	activityUpdates  []ActivityUpdate
}

func NewPendingReply(id MessageID, now time.Time) (*Reply, error) {
	if err := id.Validate(); err != nil {
		return nil, err
	}
	return &Reply{
		id:        id,
		status:    MessagePending,
		createdAt: now,
		updatedAt: now,
	}, nil
}

// RestoreReply rebuilds a reply state from persistence without events.
func RestoreReply(
	id MessageID,
	status MessageStatus,
	content string,
	createdAt, updatedAt time.Time,
	artifacts RestoredArtifacts,
	stats *ReplyStats,
) (*Reply, error) {
	if status != MessagePending && status != MessageStreaming &&
		status != MessageCompleted && status != MessageFailed && status != MessageCancelled {
		return nil, fmt.Errorf("domain: invalid message status %q", status)
	}
	msg, err := RestoreMessage(
		id,
		RoleAssistant,
		content,
		status,
		createdAt,
		updatedAt,
		artifacts,
		stats,
	)
	if err != nil {
		return nil, err
	}
	return &Reply{
		id:               msg.id,
		status:           msg.status,
		content:          msg.content,
		reasoning:        msg.reasoning,
		toolCalls:        cloneToolCallRecords(msg.toolCalls),
		activity:         cloneActivityIndex(msg.activity),
		activityRestored: msg.activity != nil,
		stats:            cloneReplyStats(msg.stats),
		createdAt:        msg.createdAt,
		updatedAt:        msg.updatedAt,
	}, nil
}

func (r Reply) ID() MessageID         { return r.id }
func (r Reply) Status() MessageStatus { return r.status }
func (r Reply) Text() string          { return r.content }
func (r Reply) Reasoning() string     { return r.reasoning }
func (r Reply) CreatedAt() time.Time  { return r.createdAt }
func (r Reply) UpdatedAt() time.Time  { return r.updatedAt }

// Stats returns a copy of the terminal statistics snapshot (nil = unknown).
func (r Reply) Stats() *ReplyStats { return cloneReplyStats(r.stats) }

// ToolCalls returns a copy of the tool-call records in call order.
func (r Reply) ToolCalls() []ToolCallRecord { return cloneToolCallRecords(r.toolCalls) }

// Activity returns a deep copy of the activity index (nil = none).
func (r Reply) Activity() *ActivityIndex { return cloneActivityIndex(r.activity) }

// ActivityText projects canonical content for entries of one kind.
func (r Reply) ActivityText(kind ActivityKind) string {
	return activityText(r.activity, r.content, r.reasoning, kind)
}

func (r Reply) FinalText() string      { return r.ActivityText(ActivityKindFinal) }
func (r Reply) CommentaryText() string { return r.ActivityText(ActivityKindCommentary) }
func (r Reply) Clone() Reply           { return r.snapshotReply() }

func (r Reply) Message() Message {
	return Message{
		id:        r.id,
		role:      RoleAssistant,
		content:   r.content,
		status:    r.status,
		createdAt: r.createdAt,
		updatedAt: r.updatedAt,
		stats:     cloneReplyStats(r.stats),
		reasoning: r.reasoning,
		toolCalls: cloneToolCallRecords(r.toolCalls),
		activity:  cloneActivityIndex(r.activity),
	}
}

func (r Reply) snapshotReply() Reply {
	r.toolCalls = cloneToolCallRecords(r.toolCalls)
	r.activity = cloneActivityIndex(r.activity)
	r.stats = cloneReplyStats(r.stats)
	if len(r.activityUpdates) > 0 {
		updates := make([]ActivityUpdate, len(r.activityUpdates))
		for i := range r.activityUpdates {
			updates[i] = r.activityUpdates[i].clone()
		}
		r.activityUpdates = updates
	}
	return r
}

// StartStreaming moves a pending reply into streaming state.
func (r *Reply) StartStreaming(now time.Time) error {
	if r.status != MessagePending {
		return fmt.Errorf("%w: message %s in state %q, expected pending", ErrInvalidMessageState, r.id, r.status)
	}
	r.status = MessageStreaming
	r.updatedAt = now
	return nil
}

// AppendDelta accumulates streaming text. Empty deltas are ignored.
func (r *Reply) AppendDelta(delta string, now time.Time) error {
	if delta == "" {
		return nil
	}
	if r.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, r.id, r.status)
	}
	update := ActivityUpdate{MessageID: r.id}
	if _, err := r.ensureOpenActivityRound(now, &update); err != nil {
		return err
	}
	start := len(r.content)
	r.content += delta
	r.recordActivitySegment(
		ActivityKindCommentary,
		ActivitySourceText,
		start,
		len(r.content),
		now,
		&update,
	)
	r.recordActivityUpdate(update)
	r.updatedAt = now
	return nil
}

// AppendReasoning accumulates reasoning text and returns the accepted fragment.
func (r *Reply) AppendReasoning(delta string, now time.Time) (string, error) {
	if delta == "" {
		return "", nil
	}
	if r.status != MessageStreaming {
		return "", fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, r.id, r.status)
	}
	if r.reasoningClipped {
		return "", nil
	}
	update := ActivityUpdate{MessageID: r.id}
	if _, err := r.ensureOpenActivityRound(now, &update); err != nil {
		return "", err
	}
	start := len(r.reasoning)
	accepted := delta
	if len(r.reasoning)+len(delta) > MaxReasoningBytes {
		combined, _ := clipToBytes(r.reasoning+delta, MaxReasoningBytes)
		accepted = combined[start:]
		r.reasoning = combined
		r.reasoningClipped = true
	} else {
		r.reasoning += delta
	}
	if accepted != "" {
		r.recordActivitySegment(
			ActivityKindReasoning,
			ActivitySourceReasoning,
			start,
			len(r.reasoning),
			now,
			&update,
		)
	}
	r.recordActivityUpdate(update)
	r.updatedAt = now
	return accepted, nil
}

// UniqueToolCallID returns a deterministic record ID not present in used.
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

func (r *Reply) StartToolCall(rec ToolCallRecord, now time.Time) (int, error) {
	return r.StartToolCallWithMetadata(rec, nil, now)
}

func (r *Reply) StartToolCallWithMetadata(
	rec ToolCallRecord,
	metadata *ActivityMetadata,
	now time.Time,
) (int, error) {
	if r.status != MessageStreaming {
		return 0, fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, r.id, r.status)
	}
	if rec.Name == "" {
		return 0, fmt.Errorf("%w: name is empty", ErrInvalidToolCall)
	}
	index := len(r.toolCalls)
	used := make([]string, 0, len(r.toolCalls))
	for _, existing := range r.toolCalls {
		used = append(used, existing.ID)
	}
	if r.activity != nil {
		for _, entry := range r.activity.Entries {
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
	r.toolCalls = append(r.toolCalls, rec)
	update := ActivityUpdate{MessageID: r.id}
	round := r.ensureToolActivityRound(now, &update)
	r.recordActivityAction(rec.ID, round, metadata, now, &update)
	r.recordActivityUpdate(update)
	r.updatedAt = now
	return index, nil
}

func (r *Reply) FinishToolCall(
	index int,
	result string,
	status ToolCallStatus,
	isError bool,
	duration time.Duration,
	truncated bool,
	now time.Time,
) error {
	if r.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, r.id, r.status)
	}
	if index < 0 || index >= len(r.toolCalls) {
		return fmt.Errorf("%w: index %d out of range [0,%d)", ErrInvalidToolCall, index, len(r.toolCalls))
	}
	switch status {
	case ToolCallCompleted, ToolCallFailed, ToolCallCancelled:
	default:
		return fmt.Errorf("%w: terminal status required, got %q", ErrInvalidToolCall, status)
	}
	if duration < 0 {
		return fmt.Errorf("%w: duration %s must be >= 0", ErrInvalidToolCall, duration)
	}
	rec := &r.toolCalls[index]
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
	update := ActivityUpdate{MessageID: r.id}
	r.finishActivityAction(rec.ID, now, duration, &update)
	r.recordActivityUpdate(update)
	r.updatedAt = now
	return nil
}

func (r *Reply) Complete(now time.Time, stats *ReplyStats) error {
	if r.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, r.id, r.status)
	}
	for _, call := range r.toolCalls {
		if call.Status == ToolCallRunning {
			return fmt.Errorf("%w: message %s has a running tool call", ErrInvalidToolCall, r.id)
		}
	}
	if err := validateReplyStatsForMessage(RoleAssistant, stats); err != nil {
		return err
	}
	update := ActivityUpdate{MessageID: r.id}
	if finalRound := r.closeOpenActivityRound(ActivityBoundaryCompleted, now, &update); finalRound != nil {
		r.promoteFinalActivity(finalRound.Number, &update)
	}
	r.recordActivityUpdate(update)
	r.status = MessageCompleted
	r.updatedAt = now
	r.stats = cloneReplyStats(stats)
	return nil
}

func (r *Reply) Fail(reason string, now time.Time, stats *ReplyStats) error {
	_ = reason
	if r.status != MessagePending && r.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected pending or streaming", ErrInvalidMessageState, r.id, r.status)
	}
	if err := validateReplyStatsForMessage(RoleAssistant, stats); err != nil {
		return err
	}
	update := ActivityUpdate{MessageID: r.id}
	r.closeOpenActivityRound(ActivityBoundaryFailed, now, &update)
	r.finalizeRunningToolCalls(ToolCallFailed, now, &update)
	r.recordActivityUpdate(update)
	r.status = MessageFailed
	r.updatedAt = now
	r.stats = cloneReplyStats(stats)
	return nil
}

func (r *Reply) Cancel(now time.Time, stats *ReplyStats) error {
	if r.status != MessagePending && r.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected pending or streaming", ErrInvalidMessageState, r.id, r.status)
	}
	if err := validateReplyStatsForMessage(RoleAssistant, stats); err != nil {
		return err
	}
	update := ActivityUpdate{MessageID: r.id}
	r.closeOpenActivityRound(ActivityBoundaryCancelled, now, &update)
	r.finalizeRunningToolCalls(ToolCallCancelled, now, &update)
	r.recordActivityUpdate(update)
	r.status = MessageCancelled
	r.updatedAt = now
	r.stats = cloneReplyStats(stats)
	return nil
}

// StartRound opens the next technical LLM round.
func (r *Reply) StartRound(now time.Time) error {
	if r.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, r.id, r.status)
	}
	index := r.ensureActivity()
	if len(index.Rounds) > 0 && index.Rounds[len(index.Rounds)-1].Boundary == ActivityBoundaryOpen {
		return fmt.Errorf("%w: message %s already has an open activity round", ErrInvalidMessageState, r.id)
	}
	start := now
	index.Rounds = append(index.Rounds, ActivityRound{
		Number:   len(index.Rounds) + 1,
		Boundary: ActivityBoundaryOpen,
		Timing:   ActivityTiming{Start: &start},
	})
	update := ActivityUpdate{MessageID: r.id}
	recordActivityRoundUpdate(&update, &index.Rounds[len(index.Rounds)-1])
	r.recordActivityUpdate(update)
	r.updatedAt = now
	return nil
}

// EndRound closes the open technical round with boundary.
func (r *Reply) EndRound(boundary ActivityBoundary, now time.Time) error {
	if r.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, r.id, r.status)
	}
	switch boundary {
	case ActivityBoundaryToolCalls,
		ActivityBoundaryCompleted,
		ActivityBoundaryFailed,
		ActivityBoundaryCancelled:
	default:
		return fmt.Errorf("%w: invalid round boundary %q", ErrInvalidReplyActivity, boundary)
	}
	if r.activity == nil || len(r.activity.Rounds) == 0 ||
		r.activity.Rounds[len(r.activity.Rounds)-1].Boundary != ActivityBoundaryOpen {
		return fmt.Errorf("%w: message %s has no open activity round", ErrInvalidMessageState, r.id)
	}
	round := &r.activity.Rounds[len(r.activity.Rounds)-1]
	closeActivityTiming(&round.Timing, now)
	round.Boundary = boundary
	update := ActivityUpdate{MessageID: r.id}
	recordActivityRoundUpdate(&update, round)
	r.recordActivityUpdate(update)
	r.updatedAt = now
	return nil
}

// PullActivityUpdates returns accumulated activity changes and clears them.
func (r *Reply) PullActivityUpdates() []ActivityUpdate {
	if len(r.activityUpdates) == 0 {
		return nil
	}
	out := make([]ActivityUpdate, len(r.activityUpdates))
	for i := range r.activityUpdates {
		out[i] = r.activityUpdates[i].clone()
	}
	r.activityUpdates = nil
	return out
}

func (r *Reply) recordActivityUpdate(update ActivityUpdate) {
	if len(update.Entries) == 0 && len(update.Rounds) == 0 {
		return
	}
	r.activityUpdates = append(r.activityUpdates, update.clone())
}

func (r *Reply) finalizeRunningToolCalls(status ToolCallStatus, now time.Time, update *ActivityUpdate) {
	failed := status == ToolCallFailed
	for i := range r.toolCalls {
		rec := &r.toolCalls[i]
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
			r.finishActivityAction(rec.ID, now, elapsed, update)
		}
		rec.startedAt = time.Time{}
	}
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
