package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type boundRegistry[Event any] interface {
	LookupBound(name, binding string) (Tool[Event], bool)
}

// Execute resolves and runs one tool call from registry. Tool failures, unknown
// tools and invalid arguments are encoded as error results.
func Execute[Event any](
	ctx context.Context,
	registry Registry[Event],
	call Call,
) Result[Event] {
	var (
		tool Tool[Event]
		ok   bool
	)
	if bound, supported := registry.(boundRegistry[Event]); supported {
		tool, ok = bound.LookupBound(call.Name, call.Binding)
	} else {
		tool, ok = registry.Lookup(call.Name)
	}
	if !ok {
		return errorResult[Event](fmt.Sprintf("unknown tool %q", call.Name))
	}
	if !isJSONObject(call.Arguments) {
		return errorResult[Event](fmt.Sprintf(
			"invalid arguments for tool %q: expected a JSON object",
			call.Name,
		))
	}
	result, err := tool.Execute(ctx, call)
	if err != nil {
		return errorResult[Event](fmt.Sprintf("tool %q failed: %v", call.Name, err))
	}
	if result.IsError && result.Content == "" {
		result.Content = encodeToolError(fmt.Sprintf("tool %q failed", call.Name))
	}
	return result
}

func errorResult[Event any](message string) Result[Event] {
	return Result[Event]{
		Content: encodeToolError(message),
		IsError: true,
	}
}

func encodeToolError(message string) string {
	data, err := json.Marshal(struct {
		Error string `json:"error"`
	}{Error: message})
	if err != nil {
		return message
	}
	return string(data)
}

// isJSONObject validates tool arguments before execution. An empty string is
// rejected too: arguments must be a complete JSON object ("{}" for no-arg
// tools).
func isJSONObject(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") {
		return false
	}
	return json.Valid([]byte(trimmed))
}
