package ports

import "context"

// ToolResult is the outcome of one app tool execution returned to the model.
type ToolResult[Event any] struct {
	Content string // returned to the model as the tool message content (JSON by convention)
	IsError bool
	// Events are emitted on the active reply stream when the tool succeeds.
	Events []Event
}

// ToolCreateConversationFunc asks the active generation to create and move the
// exchange for the built-in create_conversation tool and returns the committed
// result content.
type ToolCreateConversationFunc func(ctx context.Context, title string) (string, error)

// ToolExecutor lists app tool definitions and executes tool calls.
type ToolExecutor[Event any] interface {
	Definitions() []ToolDefinition
	Execute(
		ctx context.Context,
		call ToolCall,
		create ToolCreateConversationFunc,
	) ToolResult[Event]
}
