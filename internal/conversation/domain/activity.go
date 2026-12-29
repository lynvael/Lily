package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	ActivityIndexVersion  = 1
	genericActivityID     = "generic"
	firstActivityRoundNum = 1
)

// ActivityKind classifies one entry of the reply activity index.
type ActivityKind string

const (
	ActivityKindReasoning  ActivityKind = "reasoning"
	ActivityKindCommentary ActivityKind = "commentary"
	ActivityKindFinal      ActivityKind = "final"
	ActivityKindAction     ActivityKind = "action"
	ActivityKindGeneric    ActivityKind = "generic"
)

// ActivitySource names the canonical message field a text range references.
type ActivitySource string

const (
	ActivitySourceText      ActivitySource = "text"
	ActivitySourceReasoning ActivitySource = "reasoning"
)

// ActivityBoundary is the technical outcome that closed one LLM round.
type ActivityBoundary string

const (
	ActivityBoundaryOpen      ActivityBoundary = "open"
	ActivityBoundaryToolCalls ActivityBoundary = "tool_calls"
	ActivityBoundaryCompleted ActivityBoundary = "completed"
	ActivityBoundaryFailed    ActivityBoundary = "failed"
	ActivityBoundaryCancelled ActivityBoundary = "cancelled"
	ActivityBoundaryUnknown   ActivityBoundary = "unknown"
)

// ActivityPlacement distinguishes content streamed in a round from actions
// executed at the round's tool-call boundary.
type ActivityPlacement string

const (
	ActivityPlacementRound        ActivityPlacement = "round"
	ActivityPlacementToolBoundary ActivityPlacement = "tool_boundary"
	ActivityPlacementUnknown      ActivityPlacement = "unknown"
)

// ActivityTiming holds only observed timing; nil fields are absent.
type ActivityTiming struct {
	Start    *time.Time
	End      *time.Time
	Duration *time.Duration
}

func (t ActivityTiming) clone() ActivityTiming {
	return ActivityTiming{
		Start:    cloneTimePtr(t.Start),
		End:      cloneTimePtr(t.End),
		Duration: cloneDurationPtr(t.Duration),
	}
}

// ActivityRange references canonical message text or reasoning by UTF-8 byte
// offsets; the payload itself stays in the canonical message fields.
type ActivityRange struct {
	Source ActivitySource
	Start  int
	End    int
}

func (r *ActivityRange) clone() *ActivityRange {
	if r == nil {
		return nil
	}
	out := *r
	return &out
}

// ActivityMetadata is the optional trusted semantic metadata slot. Values are
// an open vocabulary; unknown values fall back at presentation time.
type ActivityMetadata struct {
	Kind  string
	Label string
	Icon  string
	Group string
}

// ActivityUpdate carries the entries and rounds changed by one domain
// mutation; callers merge them by stable id/number.
type ActivityUpdate struct {
	MessageID MessageID
	Entries   []ActivityEntry
	Rounds    []ActivityRound
}

func (u ActivityUpdate) clone() ActivityUpdate {
	out := ActivityUpdate{MessageID: u.MessageID}
	if u.Entries != nil {
		out.Entries = make([]ActivityEntry, len(u.Entries))
		for i := range u.Entries {
			out.Entries[i] = u.Entries[i].clone()
		}
	}
	if u.Rounds != nil {
		out.Rounds = make([]ActivityRound, len(u.Rounds))
		for i := range u.Rounds {
			out.Rounds[i] = u.Rounds[i].clone()
		}
	}
	return out
}

func (m *ActivityMetadata) clone() *ActivityMetadata {
	if m == nil {
		return nil
	}
	out := *m
	return &out
}

// ActivityEntry is one ordered entry of the activity index. ID is the stable
// ID it references: a segment ID for text/reasoning entries or the existing
// ToolCallRecord ID for action entries.
type ActivityEntry struct {
	ID        string
	Kind      ActivityKind
	Round     int
	Placement ActivityPlacement
	Range     *ActivityRange
	Timing    ActivityTiming
	Metadata  *ActivityMetadata
}

func (e ActivityEntry) clone() ActivityEntry {
	return ActivityEntry{
		ID:        e.ID,
		Kind:      e.Kind,
		Round:     e.Round,
		Placement: e.Placement,
		Range:     e.Range.clone(),
		Timing:    e.Timing.clone(),
		Metadata:  e.Metadata.clone(),
	}
}

// ActivityRound records one observed technical LLM round and its boundary.
type ActivityRound struct {
	Number   int
	Boundary ActivityBoundary
	Timing   ActivityTiming
}

func (r ActivityRound) clone() ActivityRound {
	return ActivityRound{
		Number:   r.Number,
		Boundary: r.Boundary,
		Timing:   r.Timing.clone(),
	}
}

// ActivityIndex is the versioned ordered activity index of one assistant
// message. A nil index means legacy/absent activity metadata.
type ActivityIndex struct {
	Version int
	Entries []ActivityEntry
	Rounds  []ActivityRound
}

// Clone returns a deep copy of the index.
func (a *ActivityIndex) Clone() *ActivityIndex {
	return cloneActivityIndex(a)
}

func cloneActivityIndex(a *ActivityIndex) *ActivityIndex {
	if a == nil {
		return nil
	}
	out := &ActivityIndex{Version: a.Version}
	if a.Entries != nil {
		out.Entries = make([]ActivityEntry, len(a.Entries))
		for i := range a.Entries {
			out.Entries[i] = a.Entries[i].clone()
		}
	}
	if a.Rounds != nil {
		out.Rounds = make([]ActivityRound, len(a.Rounds))
		for i := range a.Rounds {
			out.Rounds[i] = a.Rounds[i].clone()
		}
	}
	return out
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := *t
	return &v
}

func cloneDurationPtr(d *time.Duration) *time.Duration {
	if d == nil {
		return nil
	}
	v := *d
	return &v
}

// Activity returns a deep copy of the reply activity index (nil = legacy or
// not yet observed).
func (m Message) Activity() *ActivityIndex {
	return cloneActivityIndex(m.activity)
}

// ActivityText projects entries of one kind back onto canonical message data.
// Legacy messages without an index project nothing.
func (m Message) ActivityText(kind ActivityKind) string {
	if m.activity == nil {
		return ""
	}
	var out strings.Builder
	for _, entry := range m.activity.Entries {
		if entry.Kind != kind || entry.Range == nil {
			continue
		}
		var source string
		switch entry.Range.Source {
		case ActivitySourceText:
			source = m.content
		case ActivitySourceReasoning:
			source = m.reasoning
		default:
			continue
		}
		if entry.Range.Start < 0 || entry.Range.End > len(source) || entry.Range.Start > entry.Range.End {
			continue
		}
		out.WriteString(source[entry.Range.Start:entry.Range.End])
	}
	return out.String()
}

// FinalText projects the successful final reply text; failed, cancelled and
// legacy messages project nothing.
func (m Message) FinalText() string {
	return m.ActivityText(ActivityKindFinal)
}

// CommentaryText projects text that belongs to tool-bound rounds.
func (m Message) CommentaryText() string {
	return m.ActivityText(ActivityKindCommentary)
}

// StartAssistantRound opens the next technical LLM round, recording its round
// number and start time even when the round produces no activity.
func (c *Conversation) StartAssistantRound(id MessageID, now time.Time) error {
	msg, err := c.message(id)
	if err != nil {
		return err
	}
	if msg.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, id, msg.status)
	}
	index := msg.ensureActivity()
	if len(index.Rounds) > 0 && index.Rounds[len(index.Rounds)-1].Boundary == ActivityBoundaryOpen {
		return fmt.Errorf("%w: message %s already has an open activity round", ErrInvalidMessageState, id)
	}
	start := now
	index.Rounds = append(index.Rounds, ActivityRound{
		Number:   len(index.Rounds) + 1,
		Boundary: ActivityBoundaryOpen,
		Timing:   ActivityTiming{Start: &start},
	})
	update := ActivityUpdate{MessageID: id}
	recordActivityRoundUpdate(&update, &index.Rounds[len(index.Rounds)-1])
	c.recordActivityUpdate(update)
	msg.updatedAt = now
	c.touch(now)
	return nil
}

// EndAssistantRound closes the open technical round with boundary.
func (c *Conversation) EndAssistantRound(id MessageID, boundary ActivityBoundary, now time.Time) error {
	msg, err := c.message(id)
	if err != nil {
		return err
	}
	if msg.status != MessageStreaming {
		return fmt.Errorf("%w: message %s in state %q, expected streaming", ErrInvalidMessageState, id, msg.status)
	}
	switch boundary {
	case ActivityBoundaryToolCalls,
		ActivityBoundaryCompleted,
		ActivityBoundaryFailed,
		ActivityBoundaryCancelled:
	default:
		return fmt.Errorf("%w: invalid round boundary %q", ErrInvalidReplyActivity, boundary)
	}
	if msg.activity == nil || len(msg.activity.Rounds) == 0 ||
		msg.activity.Rounds[len(msg.activity.Rounds)-1].Boundary != ActivityBoundaryOpen {
		return fmt.Errorf("%w: message %s has no open activity round", ErrInvalidMessageState, id)
	}
	round := &msg.activity.Rounds[len(msg.activity.Rounds)-1]
	closeActivityTiming(&round.Timing, now)
	round.Boundary = boundary
	update := ActivityUpdate{MessageID: id}
	recordActivityRoundUpdate(&update, round)
	c.recordActivityUpdate(update)
	msg.updatedAt = now
	c.touch(now)
	return nil
}

func (m *Message) ensureActivity() *ActivityIndex {
	if m.activity == nil {
		m.activity = &ActivityIndex{
			Version: ActivityIndexVersion,
			Entries: []ActivityEntry{},
			Rounds:  []ActivityRound{},
		}
	}
	return m.activity
}

func (m *Message) ensureOpenActivityRound(now time.Time, update *ActivityUpdate) (*ActivityRound, error) {
	index := m.ensureActivity()
	if len(index.Rounds) == 0 {
		start := now
		index.Rounds = append(index.Rounds, ActivityRound{
			Number:   firstActivityRoundNum,
			Boundary: ActivityBoundaryOpen,
			Timing:   ActivityTiming{Start: &start},
		})
		round := &index.Rounds[0]
		recordActivityRoundUpdate(update, round)
		return round, nil
	}
	last := &index.Rounds[len(index.Rounds)-1]
	if last.Boundary == ActivityBoundaryOpen {
		return last, nil
	}
	return nil, fmt.Errorf("%w: message %s has no open activity round", ErrInvalidMessageState, m.id)
}

func (m *Message) ensureToolActivityRound(now time.Time, update *ActivityUpdate) int {
	index := m.ensureActivity()
	if len(index.Rounds) == 0 {
		start := now
		index.Rounds = append(index.Rounds, ActivityRound{
			Number:   firstActivityRoundNum,
			Boundary: ActivityBoundaryOpen,
			Timing:   ActivityTiming{Start: &start},
		})
		recordActivityRoundUpdate(update, &index.Rounds[0])
	}
	return index.Rounds[len(index.Rounds)-1].Number
}

func (m *Message) recordActivitySegment(
	kind ActivityKind,
	source ActivitySource,
	start, end int,
	now time.Time,
	update *ActivityUpdate,
) {
	index := m.activity
	if index == nil || len(index.Rounds) == 0 || end <= start {
		return
	}
	round := index.Rounds[len(index.Rounds)-1].Number
	if n := len(index.Entries); n > 0 {
		last := &index.Entries[n-1]
		coalescable := last.Kind == kind &&
			last.Round == round &&
			last.Placement == ActivityPlacementRound &&
			last.Range != nil &&
			last.Range.Source == source &&
			last.Range.End == start &&
			last.Metadata == nil
		if coalescable {
			last.Range.End = end
			extendActivityTiming(&last.Timing, now)
			recordActivityEntryUpdate(update, last)
			return
		}
	}
	index.Entries = append(index.Entries, ActivityEntry{
		ID:        nextActivitySegmentID(index),
		Kind:      kind,
		Round:     round,
		Placement: ActivityPlacementRound,
		Range:     &ActivityRange{Source: source, Start: start, End: end},
		Timing:    newActivityTiming(now),
	})
	recordActivityEntryUpdate(update, &index.Entries[len(index.Entries)-1])
}

func (m *Message) recordActivityAction(
	recID string,
	round int,
	metadata *ActivityMetadata,
	now time.Time,
	update *ActivityUpdate,
) {
	index := m.ensureActivity()
	start := now
	index.Entries = append(index.Entries, ActivityEntry{
		ID:        recID,
		Kind:      ActivityKindAction,
		Round:     round,
		Placement: ActivityPlacementToolBoundary,
		Timing:    ActivityTiming{Start: &start},
		Metadata:  metadata.clone(),
	})
	recordActivityEntryUpdate(update, &index.Entries[len(index.Entries)-1])
}

func (m *Message) finishActivityAction(
	recID string,
	now time.Time,
	duration time.Duration,
	update *ActivityUpdate,
) {
	if m.activity == nil {
		return
	}
	for i := len(m.activity.Entries) - 1; i >= 0; i-- {
		entry := &m.activity.Entries[i]
		if entry.Kind != ActivityKindAction || entry.ID != recID {
			continue
		}
		end := now
		if entry.Timing.Start != nil && end.Before(*entry.Timing.Start) {
			end = *entry.Timing.Start
		}
		observed := duration
		if observed < 0 {
			observed = 0
		}
		entry.Timing.End = &end
		entry.Timing.Duration = &observed
		recordActivityEntryUpdate(update, entry)
		return
	}
}

func (m *Message) closeOpenActivityRound(
	boundary ActivityBoundary,
	now time.Time,
	update *ActivityUpdate,
) *ActivityRound {
	if m.activity == nil || len(m.activity.Rounds) == 0 {
		return nil
	}
	round := &m.activity.Rounds[len(m.activity.Rounds)-1]
	if round.Boundary != ActivityBoundaryOpen {
		return nil
	}
	if !m.activityRestored {
		closeActivityTiming(&round.Timing, now)
	}
	round.Boundary = boundary
	recordActivityRoundUpdate(update, round)
	return round
}

func (m *Message) promoteFinalActivity(round int, update *ActivityUpdate) {
	if m.activity == nil {
		return
	}
	for i := range m.activity.Entries {
		entry := &m.activity.Entries[i]
		isRoundText := entry.Round == round &&
			entry.Placement == ActivityPlacementRound &&
			entry.Kind == ActivityKindCommentary
		if isRoundText {
			entry.Kind = ActivityKindFinal
			recordActivityEntryUpdate(update, entry)
		}
	}
}

func recordActivityEntryUpdate(update *ActivityUpdate, entry *ActivityEntry) {
	if update == nil || entry == nil {
		return
	}
	update.Entries = append(update.Entries, entry.clone())
}

func recordActivityRoundUpdate(update *ActivityUpdate, round *ActivityRound) {
	if update == nil || round == nil {
		return
	}
	update.Rounds = append(update.Rounds, round.clone())
}

func nextActivitySegmentID(index *ActivityIndex) string {
	used := make(map[string]struct{}, len(index.Entries))
	for _, entry := range index.Entries {
		used[entry.ID] = struct{}{}
	}
	for n := 1; ; n++ {
		candidate := fmt.Sprintf("seg_%d", n)
		if _, exists := used[candidate]; !exists {
			return candidate
		}
	}
}

func newActivityTiming(now time.Time) ActivityTiming {
	start := now
	end := now
	zero := time.Duration(0)
	return ActivityTiming{Start: &start, End: &end, Duration: &zero}
}

func extendActivityTiming(timing *ActivityTiming, now time.Time) {
	if timing.Start == nil {
		start := now
		timing.Start = &start
	}
	if now.Before(*timing.Start) {
		now = *timing.Start
	}
	end := now
	duration := end.Sub(*timing.Start)
	if duration < 0 {
		duration = 0
	}
	timing.End = &end
	timing.Duration = &duration
}

func closeActivityTiming(timing *ActivityTiming, now time.Time) {
	if timing.Start == nil {
		end := now
		timing.End = &end
		return
	}
	if now.Before(*timing.Start) {
		now = *timing.Start
	}
	end := now
	duration := end.Sub(*timing.Start)
	if duration < 0 {
		duration = 0
	}
	timing.End = &end
	timing.Duration = &duration
}

func validateActivityIndex(
	index *ActivityIndex,
	content string,
	reasoning string,
	calls []ToolCallRecord,
	status MessageStatus,
) error {
	if index.Version < 1 {
		return fmt.Errorf("%w: invalid version %d", ErrInvalidReplyActivity, index.Version)
	}
	rounds := make(map[int]struct{}, len(index.Rounds))
	prevRound := 0
	for i, round := range index.Rounds {
		if round.Number < 1 {
			return fmt.Errorf("%w: round %d has invalid number %d", ErrInvalidReplyActivity, i, round.Number)
		}
		if _, duplicate := rounds[round.Number]; duplicate {
			return fmt.Errorf("%w: duplicate round %d", ErrInvalidReplyActivity, round.Number)
		}
		if index.Version == ActivityIndexVersion && round.Number != prevRound+1 {
			return fmt.Errorf(
				"%w: round %d is out of sequence after %d",
				ErrInvalidReplyActivity,
				round.Number,
				prevRound,
			)
		}
		if index.Version != ActivityIndexVersion && round.Number <= prevRound {
			return fmt.Errorf("%w: rounds are not ordered", ErrInvalidReplyActivity)
		}
		if err := validateActivityBoundary(round, i == len(index.Rounds)-1, status); err != nil {
			return err
		}
		if err := validateActivityTiming(round.Timing, "round"); err != nil {
			return err
		}
		rounds[round.Number] = struct{}{}
		prevRound = round.Number
	}

	toolIDs := make(map[string]struct{}, len(calls))
	for _, call := range calls {
		toolIDs[call.ID] = struct{}{}
	}
	seenIDs := make(map[string]struct{}, len(index.Entries))
	prevEntryRound := 0
	for i, entry := range index.Entries {
		if entry.ID == "" {
			return fmt.Errorf("%w: entry %d has empty id", ErrInvalidReplyActivity, i)
		}
		if _, duplicate := seenIDs[entry.ID]; duplicate {
			return fmt.Errorf("%w: duplicate entry id %q", ErrInvalidReplyActivity, entry.ID)
		}
		seenIDs[entry.ID] = struct{}{}
		if entry.Round < 0 {
			return fmt.Errorf("%w: entry %q has negative round %d", ErrInvalidReplyActivity, entry.ID, entry.Round)
		}
		if index.Version == ActivityIndexVersion && entry.Kind != ActivityKindGeneric && entry.Round < 1 {
			return fmt.Errorf("%w: entry %q has unobserved round", ErrInvalidReplyActivity, entry.ID)
		}
		if entry.Round > 0 {
			if _, exists := rounds[entry.Round]; !exists {
				return fmt.Errorf("%w: entry %q references unknown round %d", ErrInvalidReplyActivity, entry.ID, entry.Round)
			}
			if index.Version == ActivityIndexVersion && entry.Round < prevEntryRound {
				return fmt.Errorf("%w: entry %q is out of round order", ErrInvalidReplyActivity, entry.ID)
			}
			prevEntryRound = entry.Round
		}
		if err := validateActivityEntry(entry, content, reasoning, toolIDs); err != nil {
			return fmt.Errorf("entry %d: %w", i, err)
		}
		if err := validateActivityTiming(entry.Timing, "entry"); err != nil {
			return fmt.Errorf("entry %d: %w", i, err)
		}
	}
	return nil
}

func validateActivityBoundary(round ActivityRound, isLast bool, status MessageStatus) error {
	switch round.Boundary {
	case ActivityBoundaryOpen:
		if !isLast {
			return fmt.Errorf("%w: round %d is open before the last round", ErrInvalidReplyActivity, round.Number)
		}
		if status == MessageCompleted || status == MessageFailed || status == MessageCancelled {
			return fmt.Errorf("%w: round %d is open on terminal message", ErrInvalidReplyActivity, round.Number)
		}
	case ActivityBoundaryToolCalls,
		ActivityBoundaryCompleted,
		ActivityBoundaryFailed,
		ActivityBoundaryCancelled,
		ActivityBoundaryUnknown:
	default:
		return fmt.Errorf("%w: round %d has invalid boundary %q", ErrInvalidReplyActivity, round.Number, round.Boundary)
	}
	return nil
}

func validateActivityEntry(
	entry ActivityEntry,
	content string,
	reasoning string,
	toolIDs map[string]struct{},
) error {
	switch entry.Kind {
	case ActivityKindReasoning:
		return validateActivityRange(entry, reasoning, ActivitySourceReasoning, ActivityPlacementRound)
	case ActivityKindCommentary, ActivityKindFinal:
		return validateActivityRange(entry, content, ActivitySourceText, ActivityPlacementRound)
	case ActivityKindAction:
		if entry.Range != nil {
			return fmt.Errorf("%w: action entry %q must not carry a range", ErrInvalidReplyActivity, entry.ID)
		}
		if entry.Placement != ActivityPlacementToolBoundary {
			return fmt.Errorf(
				"%w: action entry %q has placement %q",
				ErrInvalidReplyActivity,
				entry.ID,
				entry.Placement,
			)
		}
		if _, exists := toolIDs[entry.ID]; !exists {
			return fmt.Errorf("%w: action entry %q has no tool call record", ErrInvalidReplyActivity, entry.ID)
		}
	case ActivityKindGeneric:
		if entry.Range == nil {
			return nil
		}
		switch entry.Range.Source {
		case ActivitySourceText:
			return validateActivityRange(entry, content, ActivitySourceText, entry.Placement)
		case ActivitySourceReasoning:
			return validateActivityRange(entry, reasoning, ActivitySourceReasoning, entry.Placement)
		default:
			return fmt.Errorf("%w: entry %q has invalid source %q", ErrInvalidReplyActivity, entry.ID, entry.Range.Source)
		}
	default:
		return fmt.Errorf("%w: entry %q has invalid kind %q", ErrInvalidReplyActivity, entry.ID, entry.Kind)
	}
	return nil
}

func validateActivityRange(
	entry ActivityEntry,
	source string,
	want ActivitySource,
	wantPlacement ActivityPlacement,
) error {
	if entry.Range == nil {
		return fmt.Errorf("%w: entry %q has no range", ErrInvalidReplyActivity, entry.ID)
	}
	if entry.Range.Source != want {
		return fmt.Errorf(
			"%w: entry %q kind %q has source %q, expected %q",
			ErrInvalidReplyActivity,
			entry.ID,
			entry.Kind,
			entry.Range.Source,
			want,
		)
	}
	if entry.Placement != wantPlacement {
		return fmt.Errorf(
			"%w: entry %q kind %q has placement %q, expected %q",
			ErrInvalidReplyActivity,
			entry.ID,
			entry.Kind,
			entry.Placement,
			wantPlacement,
		)
	}
	if !utf8.ValidString(source) {
		return fmt.Errorf("%w: canonical %s is not valid UTF-8", ErrInvalidReplyActivity, want)
	}
	start, end := entry.Range.Start, entry.Range.End
	if start < 0 || end > len(source) || start >= end {
		return fmt.Errorf(
			"%w: entry %q range [%d,%d) is outside canonical %s",
			ErrInvalidReplyActivity,
			entry.ID,
			start,
			end,
			want,
		)
	}
	if !isUTF8Boundary(source, start) || !isUTF8Boundary(source, end) {
		return fmt.Errorf(
			"%w: entry %q range [%d,%d) is not UTF-8 aligned",
			ErrInvalidReplyActivity,
			entry.ID,
			start,
			end,
		)
	}
	return nil
}

func isUTF8Boundary(s string, pos int) bool {
	if pos < 0 || pos > len(s) {
		return false
	}
	if pos == 0 || pos == len(s) {
		return true
	}
	return utf8.RuneStart(s[pos])
}

func validateActivityTiming(timing ActivityTiming, label string) error {
	if timing.Duration != nil && *timing.Duration < 0 {
		return fmt.Errorf("%w: %s has negative duration", ErrInvalidReplyActivity, label)
	}
	if timing.Start != nil && timing.End != nil && timing.End.Before(*timing.Start) {
		return fmt.Errorf("%w: %s ends before it starts", ErrInvalidReplyActivity, label)
	}
	return nil
}
