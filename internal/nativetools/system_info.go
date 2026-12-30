package nativetools

import (
	"context"
	"encoding/json"

	"github.com/lynvael/Lily/internal/tools"
)

type systemInfoTool struct {
	probe SystemProbe
}

func newSystemInfoTool(probe SystemProbe) *systemInfoTool {
	return &systemInfoTool{probe: probe}
}

func (t *systemInfoTool) definition() tools.Definition {
	return tools.Definition{
		Name: "system_info",
		Description: "Return safe system facts: operating system, architecture, CPU count, OS " +
			"version and total memory.",
		Parameters: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		Metadata:   nativeMetadata("System info", "cpu"),
	}
}

type systemInfoArguments struct{}

func (t *systemInfoTool) execute(ctx context.Context, raw string) (any, error) {
	var args systemInfoArguments
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	info, err := t.probe.Info(ctx)
	if err != nil {
		if cancelled(ctx, err) {
			return nil, errOperationCancelled
		}
		return nil, errSystemInfoFailed
	}
	return info, nil
}
