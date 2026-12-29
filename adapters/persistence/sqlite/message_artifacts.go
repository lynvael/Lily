package sqlite

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

const maxToolCallDurationMs = math.MaxInt64 / int64(time.Millisecond)

type messageToolCallRow struct {
	MessageID  string `db:"message_id"`
	Position   int64  `db:"position"`
	ID         string `db:"id"`
	Name       string `db:"name"`
	Arguments  string `db:"arguments"`
	Result     string `db:"result"`
	Status     string `db:"status"`
	IsError    int64  `db:"is_error"`
	DurationMs int64  `db:"duration_ms"`
	Truncated  int64  `db:"truncated"`
}

type messageActivityRoundRow struct {
	MessageID   string        `db:"message_id"`
	RoundNumber int64         `db:"round_number"`
	Boundary    string        `db:"boundary"`
	StartedAtNs sql.NullInt64 `db:"started_at_ns"`
	EndedAtNs   sql.NullInt64 `db:"ended_at_ns"`
	DurationNs  sql.NullInt64 `db:"duration_ns"`
}

type messageActivityEntryRow struct {
	MessageID     string         `db:"message_id"`
	Position      int64          `db:"position"`
	EntryID       string         `db:"entry_id"`
	Kind          string         `db:"kind"`
	Placement     string         `db:"placement"`
	RoundNumber   sql.NullInt64  `db:"round_number"`
	RangeSource   sql.NullString `db:"range_source"`
	RangeStart    sql.NullInt64  `db:"range_start"`
	RangeEnd      sql.NullInt64  `db:"range_end"`
	StartedAtNs   sql.NullInt64  `db:"started_at_ns"`
	EndedAtNs     sql.NullInt64  `db:"ended_at_ns"`
	DurationNs    sql.NullInt64  `db:"duration_ns"`
	MetadataKind  sql.NullString `db:"metadata_kind"`
	MetadataLabel sql.NullString `db:"metadata_label"`
	MetadataIcon  sql.NullString `db:"metadata_icon"`
	MetadataGroup sql.NullString `db:"metadata_group"`
	ToolCallID    sql.NullString `db:"tool_call_id"`
}

func activityVersionNull(index *convdomain.ActivityIndex) (sql.NullInt64, error) {
	if index == nil {
		return sql.NullInt64{}, nil
	}
	if index.Version < 1 {
		return sql.NullInt64{}, fmt.Errorf("invalid activity version %d", index.Version)
	}
	return sql.NullInt64{Int64: int64(index.Version), Valid: true}, nil
}

func buildToolCallRows(messageID string, calls []convdomain.ToolCallRecord) ([]messageToolCallRow, error) {
	rows := make([]messageToolCallRow, 0, len(calls))
	for i, call := range calls {
		if call.ID == "" {
			return nil, fmt.Errorf("tool call %d: empty id", i)
		}
		if call.Name == "" {
			return nil, fmt.Errorf("tool call %d: empty name", i)
		}
		if call.Duration < 0 {
			return nil, fmt.Errorf("tool call %s: negative duration %s", call.ID, call.Duration)
		}
		rows = append(rows, messageToolCallRow{
			MessageID:  messageID,
			Position:   int64(i),
			ID:         call.ID,
			Name:       call.Name,
			Arguments:  call.Arguments,
			Result:     call.Result,
			Status:     string(call.Status),
			IsError:    boolToInt(call.IsError),
			DurationMs: call.Duration.Milliseconds(),
			Truncated:  boolToInt(call.Truncated),
		})
	}
	return rows, nil
}

func restoreToolCallRow(row messageToolCallRow) (convdomain.ToolCallRecord, error) {
	status := convdomain.ToolCallStatus(row.Status)
	switch status {
	case convdomain.ToolCallRunning, convdomain.ToolCallCompleted,
		convdomain.ToolCallFailed, convdomain.ToolCallCancelled:
	default:
		return convdomain.ToolCallRecord{}, fmt.Errorf("unknown status %q", row.Status)
	}
	if row.ID == "" {
		return convdomain.ToolCallRecord{}, errors.New("id is empty")
	}
	if row.Name == "" {
		return convdomain.ToolCallRecord{}, errors.New("name is empty")
	}
	if row.IsError != 0 && row.IsError != 1 {
		return convdomain.ToolCallRecord{}, fmt.Errorf("is_error %d is invalid", row.IsError)
	}
	if row.Truncated != 0 && row.Truncated != 1 {
		return convdomain.ToolCallRecord{}, fmt.Errorf("truncated %d is invalid", row.Truncated)
	}
	if row.DurationMs < 0 || row.DurationMs > maxToolCallDurationMs {
		return convdomain.ToolCallRecord{}, fmt.Errorf("duration_ms %d is out of range", row.DurationMs)
	}
	return convdomain.ToolCallRecord{
		ID:        row.ID,
		Name:      row.Name,
		Arguments: row.Arguments,
		Result:    row.Result,
		Status:    status,
		IsError:   row.IsError == 1,
		Duration:  time.Duration(row.DurationMs) * time.Millisecond,
		Truncated: row.Truncated == 1,
	}, nil
}

func buildActivityRows(
	messageID string,
	index *convdomain.ActivityIndex,
) (sql.NullInt64, []messageActivityRoundRow, []messageActivityEntryRow, error) {
	version, err := activityVersionNull(index)
	if err != nil || index == nil {
		return version, nil, nil, err
	}
	rounds := make([]messageActivityRoundRow, 0, len(index.Rounds))
	for _, round := range index.Rounds {
		rounds = append(rounds, messageActivityRoundRow{
			MessageID:   messageID,
			RoundNumber: int64(round.Number),
			Boundary:    string(round.Boundary),
			StartedAtNs: observedTimeNs(round.Timing.Start),
			EndedAtNs:   observedTimeNs(round.Timing.End),
			DurationNs:  observedDurationNs(round.Timing.Duration),
		})
	}
	entries := make([]messageActivityEntryRow, 0, len(index.Entries))
	for i, entry := range index.Entries {
		row := messageActivityEntryRow{
			MessageID:   messageID,
			Position:    int64(i),
			EntryID:     entry.ID,
			Kind:        string(entry.Kind),
			Placement:   string(entry.Placement),
			StartedAtNs: observedTimeNs(entry.Timing.Start),
			EndedAtNs:   observedTimeNs(entry.Timing.End),
			DurationNs:  observedDurationNs(entry.Timing.Duration),
		}
		if entry.Round != 0 {
			row.RoundNumber = sql.NullInt64{Int64: int64(entry.Round), Valid: true}
		}
		if entry.Range != nil {
			row.RangeSource = sql.NullString{String: string(entry.Range.Source), Valid: true}
			row.RangeStart = sql.NullInt64{Int64: int64(entry.Range.Start), Valid: true}
			row.RangeEnd = sql.NullInt64{Int64: int64(entry.Range.End), Valid: true}
		}
		if entry.Metadata != nil {
			row.MetadataKind = sql.NullString{String: entry.Metadata.Kind, Valid: true}
			row.MetadataLabel = sql.NullString{String: entry.Metadata.Label, Valid: true}
			row.MetadataIcon = sql.NullString{String: entry.Metadata.Icon, Valid: true}
			row.MetadataGroup = sql.NullString{String: entry.Metadata.Group, Valid: true}
		}
		if entry.Kind == convdomain.ActivityKindAction {
			row.ToolCallID = sql.NullString{String: entry.ID, Valid: true}
		}
		entries = append(entries, row)
	}
	return version, rounds, entries, nil
}

func restoreActivityRoundRow(row messageActivityRoundRow) (convdomain.ActivityRound, error) {
	if row.RoundNumber < 1 {
		return convdomain.ActivityRound{}, fmt.Errorf("invalid round number %d", row.RoundNumber)
	}
	boundary, err := parseActivityBoundary(row.Boundary)
	if err != nil {
		return convdomain.ActivityRound{}, err
	}
	timing, err := restoreActivityTiming(row.StartedAtNs, row.EndedAtNs, row.DurationNs)
	if err != nil {
		return convdomain.ActivityRound{}, err
	}
	return convdomain.ActivityRound{
		Number:   int(row.RoundNumber),
		Boundary: boundary,
		Timing:   timing,
	}, nil
}

func restoreActivityEntryRow(row messageActivityEntryRow) (convdomain.ActivityEntry, error) {
	if row.EntryID == "" {
		return convdomain.ActivityEntry{}, errors.New("entry id is empty")
	}
	kind, err := parseActivityKind(row.Kind)
	if err != nil {
		return convdomain.ActivityEntry{}, err
	}
	placement, err := parseActivityPlacement(row.Placement)
	if err != nil {
		return convdomain.ActivityEntry{}, err
	}
	entry := convdomain.ActivityEntry{
		ID:        row.EntryID,
		Kind:      kind,
		Placement: placement,
	}
	if row.RoundNumber.Valid {
		if row.RoundNumber.Int64 < 1 {
			return convdomain.ActivityEntry{}, fmt.Errorf("invalid round number %d", row.RoundNumber.Int64)
		}
		entry.Round = int(row.RoundNumber.Int64)
	}
	hasSource := row.RangeSource.Valid
	hasStart := row.RangeStart.Valid
	hasEnd := row.RangeEnd.Valid
	if hasSource || hasStart || hasEnd {
		if !hasSource || !hasStart || !hasEnd {
			return convdomain.ActivityEntry{}, errors.New("partial activity range")
		}
		source, err := parseActivitySource(row.RangeSource.String)
		if err != nil {
			return convdomain.ActivityEntry{}, err
		}
		if row.RangeStart.Int64 < 0 || row.RangeEnd.Int64 <= row.RangeStart.Int64 {
			return convdomain.ActivityEntry{}, fmt.Errorf(
				"invalid range [%d,%d)", row.RangeStart.Int64, row.RangeEnd.Int64,
			)
		}
		entry.Range = &convdomain.ActivityRange{
			Source: source,
			Start:  int(row.RangeStart.Int64),
			End:    int(row.RangeEnd.Int64),
		}
	}
	timing, err := restoreActivityTiming(row.StartedAtNs, row.EndedAtNs, row.DurationNs)
	if err != nil {
		return convdomain.ActivityEntry{}, err
	}
	entry.Timing = timing
	hasMetadata := row.MetadataKind.Valid || row.MetadataLabel.Valid ||
		row.MetadataIcon.Valid || row.MetadataGroup.Valid
	allMetadata := row.MetadataKind.Valid && row.MetadataLabel.Valid &&
		row.MetadataIcon.Valid && row.MetadataGroup.Valid
	if hasMetadata != allMetadata {
		return convdomain.ActivityEntry{}, errors.New("partial activity metadata")
	}
	if allMetadata {
		entry.Metadata = &convdomain.ActivityMetadata{
			Kind:  row.MetadataKind.String,
			Label: row.MetadataLabel.String,
			Icon:  row.MetadataIcon.String,
			Group: row.MetadataGroup.String,
		}
	}
	switch kind {
	case convdomain.ActivityKindAction:
		if !row.ToolCallID.Valid || row.ToolCallID.String != row.EntryID {
			return convdomain.ActivityEntry{}, errors.New("action entry tool_call_id mismatch")
		}
	default:
		if row.ToolCallID.Valid {
			return convdomain.ActivityEntry{}, errors.New("non-action entry has tool_call_id")
		}
	}
	return entry, nil
}

func restoreActivityTiming(
	startedAt, endedAt, duration sql.NullInt64,
) (convdomain.ActivityTiming, error) {
	var out convdomain.ActivityTiming
	if startedAt.Valid {
		start := time.Unix(0, startedAt.Int64).UTC()
		out.Start = &start
	}
	if endedAt.Valid {
		end := time.Unix(0, endedAt.Int64).UTC()
		out.End = &end
	}
	if duration.Valid {
		if duration.Int64 < 0 {
			return out, fmt.Errorf("negative duration_ns %d", duration.Int64)
		}
		d := time.Duration(duration.Int64)
		out.Duration = &d
	}
	if out.Start != nil && out.End != nil && out.End.Before(*out.Start) {
		return out, errors.New("activity timing ends before it starts")
	}
	return out, nil
}

func observedTimeNs(t *time.Time) sql.NullInt64 {
	if t == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: t.UTC().UnixNano(), Valid: true}
}

func observedDurationNs(d *time.Duration) sql.NullInt64 {
	if d == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*d), Valid: true}
}

func parseActivityKind(raw string) (convdomain.ActivityKind, error) {
	kind := convdomain.ActivityKind(raw)
	switch kind {
	case convdomain.ActivityKindReasoning,
		convdomain.ActivityKindCommentary,
		convdomain.ActivityKindFinal,
		convdomain.ActivityKindAction,
		convdomain.ActivityKindGeneric:
		return kind, nil
	default:
		return "", fmt.Errorf("invalid activity kind %q", raw)
	}
}

func parseActivityPlacement(raw string) (convdomain.ActivityPlacement, error) {
	placement := convdomain.ActivityPlacement(raw)
	switch placement {
	case convdomain.ActivityPlacementRound,
		convdomain.ActivityPlacementToolBoundary,
		convdomain.ActivityPlacementUnknown:
		return placement, nil
	default:
		return "", fmt.Errorf("invalid activity placement %q", raw)
	}
}

func parseActivityBoundary(raw string) (convdomain.ActivityBoundary, error) {
	boundary := convdomain.ActivityBoundary(raw)
	switch boundary {
	case convdomain.ActivityBoundaryOpen,
		convdomain.ActivityBoundaryToolCalls,
		convdomain.ActivityBoundaryCompleted,
		convdomain.ActivityBoundaryFailed,
		convdomain.ActivityBoundaryCancelled,
		convdomain.ActivityBoundaryUnknown:
		return boundary, nil
	default:
		return "", fmt.Errorf("invalid activity boundary %q", raw)
	}
}

func parseActivitySource(raw string) (convdomain.ActivitySource, error) {
	source := convdomain.ActivitySource(raw)
	switch source {
	case convdomain.ActivitySourceText, convdomain.ActivitySourceReasoning:
		return source, nil
	default:
		return "", fmt.Errorf("invalid activity source %q", raw)
	}
}
