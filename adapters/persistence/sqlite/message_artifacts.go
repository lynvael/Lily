package sqlite

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

// toolCallJSON is the persisted shape of one tool-call record.
type toolCallJSON struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Arguments  string `json:"arguments"`
	Result     string `json:"result"`
	Status     string `json:"status"`
	IsError    bool   `json:"isError"`
	DurationMs int64  `json:"durationMs"`
	Truncated  bool   `json:"truncated"`
}

// toolCallDecodeJSON uses pointers so absent fields are rejected; unknown
// fields are ignored for forward compatibility.
type toolCallDecodeJSON struct {
	ID         *string `json:"id"`
	Name       *string `json:"name"`
	Arguments  *string `json:"arguments"`
	Result     *string `json:"result"`
	Status     *string `json:"status"`
	IsError    bool    `json:"isError"`
	DurationMs *int64  `json:"durationMs"`
	Truncated  bool    `json:"truncated"`
}

// encodeToolCallsJSON stores NULL when there are no tool calls.
func encodeToolCallsJSON(calls []convdomain.ToolCallRecord) (sql.NullString, error) {
	if len(calls) == 0 {
		return sql.NullString{}, nil
	}
	rows := make([]toolCallJSON, 0, len(calls))
	for _, call := range calls {
		rows = append(rows, toolCallJSON{
			ID:         call.ID,
			Name:       call.Name,
			Arguments:  call.Arguments,
			Result:     call.Result,
			Status:     string(call.Status),
			IsError:    call.IsError,
			DurationMs: call.Duration.Milliseconds(),
			Truncated:  call.Truncated,
		})
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("encode tool calls: %w", err)
	}
	return sql.NullString{String: string(raw), Valid: true}, nil
}

func decodeToolCallsJSON(raw string) ([]convdomain.ToolCallRecord, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed[0] != '[' {
		return nil, errors.New("tool_calls_json is not a JSON array")
	}
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
		return nil, fmt.Errorf("decode tool_calls_json: %w", err)
	}
	calls := make([]convdomain.ToolCallRecord, 0, len(items))
	for i, item := range items {
		field := bytes.TrimSpace(item)
		if len(field) == 0 || field[0] != '{' {
			return nil, fmt.Errorf("tool call %d: not a JSON object", i)
		}
		var row toolCallDecodeJSON
		if err := json.Unmarshal(field, &row); err != nil {
			return nil, fmt.Errorf("tool call %d: %w", i, err)
		}
		call, err := restoreToolCall(row)
		if err != nil {
			return nil, fmt.Errorf("tool call %d: %w", i, err)
		}
		calls = append(calls, call)
	}
	return calls, nil
}

func restoreToolCall(row toolCallDecodeJSON) (convdomain.ToolCallRecord, error) {
	switch {
	case row.ID == nil:
		return convdomain.ToolCallRecord{}, errors.New("missing id")
	case row.Name == nil:
		return convdomain.ToolCallRecord{}, errors.New("missing name")
	case row.Arguments == nil:
		return convdomain.ToolCallRecord{}, errors.New("missing arguments")
	case row.Result == nil:
		return convdomain.ToolCallRecord{}, errors.New("missing result")
	case row.Status == nil:
		return convdomain.ToolCallRecord{}, errors.New("missing status")
	case row.DurationMs == nil:
		return convdomain.ToolCallRecord{}, errors.New("missing durationMs")
	}
	status := convdomain.ToolCallStatus(*row.Status)
	switch status {
	case convdomain.ToolCallRunning, convdomain.ToolCallCompleted,
		convdomain.ToolCallFailed, convdomain.ToolCallCancelled:
	default:
		return convdomain.ToolCallRecord{}, fmt.Errorf("unknown status %q", *row.Status)
	}
	if *row.Name == "" {
		return convdomain.ToolCallRecord{}, errors.New("name is empty")
	}
	if *row.DurationMs < 0 {
		return convdomain.ToolCallRecord{}, fmt.Errorf("durationMs %d is negative", *row.DurationMs)
	}
	if *row.DurationMs > math.MaxInt64/int64(time.Millisecond) {
		return convdomain.ToolCallRecord{}, fmt.Errorf("durationMs %d is out of range", *row.DurationMs)
	}
	return convdomain.ToolCallRecord{
		ID:        *row.ID,
		Name:      *row.Name,
		Arguments: *row.Arguments,
		Result:    *row.Result,
		Status:    status,
		IsError:   row.IsError,
		Duration:  time.Duration(*row.DurationMs) * time.Millisecond,
		Truncated: row.Truncated,
	}, nil
}
