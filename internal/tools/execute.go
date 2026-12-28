package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Execute resolves and runs one tool call from registry. Tool failures, unknown
// tools and invalid arguments are encoded as error results.
func Execute[Event any](
	ctx context.Context,
	registry Registry[Event],
	call Call,
	create CreateConversationFunc,
) Result[Event] {
	tool, ok := registry.Lookup(call.Name)
	if !ok {
		return errorResult[Event](fmt.Sprintf("unknown tool %q", call.Name))
	}
	if !isJSONObject(call.Arguments) {
		return errorResult[Event](fmt.Sprintf(
			"invalid arguments for tool %q: expected a JSON object",
			call.Name,
		))
	}
	var (
		result Result[Event]
		err    error
	)
	if builtin, ok := tool.(*createConversationTool[Event]); ok {
		result, err = builtin.call(ctx, call, create)
	} else {
		result, err = tool.Execute(ctx, call)
	}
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
// tools), so a create_conversation call with empty arguments becomes an error
// tool result instead of silently creating a conversation.
func isJSONObject(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") {
		return false
	}
	return json.Valid([]byte(trimmed))
}
