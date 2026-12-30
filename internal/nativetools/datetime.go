package nativetools

import (
	"context"
	"encoding/json"
	"time"

	"github.com/lynvael/Lily/internal/tools"
)

type datetimeTool struct {
	clock func() time.Time
}

func newDatetimeTool(clock func() time.Time) *datetimeTool {
	return &datetimeTool{clock: clock}
}

func (t *datetimeTool) definition() tools.Definition {
	return tools.Definition{
		Name:        "datetime",
		Description: "Return the current local and UTC date and time, time zone, weekday and Unix timestamp.",
		Parameters:  json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		Metadata:    nativeMetadata("Current time", "clock"),
	}
}

type datetimeArguments struct{}

type datetimeResult struct {
	Local    string `json:"local"`
	UTC      string `json:"utc"`
	Timezone string `json:"timezone"`
	Weekday  string `json:"weekday"`
	Unix     int64  `json:"unix"`
}

func (t *datetimeTool) execute(_ context.Context, raw string) (any, error) {
	var args datetimeArguments
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	now := t.clock()
	zone, _ := now.Zone()
	if zone == "" {
		zone = "Local"
	}
	return datetimeResult{
		Local:    now.Format(time.RFC3339),
		UTC:      now.UTC().Format(time.RFC3339),
		Timezone: zone,
		Weekday:  now.Weekday().String(),
		Unix:     now.Unix(),
	}, nil
}
