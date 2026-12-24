// Package ports declares the conversation context's outbound contracts:
// the LLM chat port, the profile provider and the conversation repository.
// Adapters implement these interfaces; the context never imports adapters.
package ports

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
)

// ChatMessage is one message in a chat request.
type ChatMessage struct {
	Role       domain.Role
	Content    string
	ToolCallID string     // tool result messages (RoleTool): ID of the call being answered
	Name       string     // optional tool-name metadata; not serialized in provider requests
	ToolCalls  []ToolCall // assistant message that requested tool calls
}

// ToolDefinition describes an app tool offered to the model.
type ToolDefinition struct {
	Name        string
	Description string
	Parameters  json.RawMessage // JSON Schema object describing the arguments
}

// ToolCall is a complete tool call requested by the model.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string // complete JSON arguments object
}

// ToolCallDelta is one streamed fragment of a tool call.
type ToolCallDelta struct {
	Index          int
	ID             string // set on the first fragment
	Name           string // set on the first fragment
	ArgumentsDelta string
}

// ChatRequest is a chat completion request without engine-specific details.
type ChatRequest struct {
	SystemPrompt string
	Messages     []ChatMessage
	Params       domain.GenerationParams
	Tools        []ToolDefinition // empty = no tools are offered to the model
}

// FinishReason explains why generation stopped.
type FinishReason string

const (
	FinishStop          FinishReason = "stop"
	FinishLength        FinishReason = "length"
	FinishToolCalls     FinishReason = "tool_calls"
	FinishContentFilter FinishReason = "content_filter"
	FinishError         FinishReason = "error"
)

// TokenUsage reports token accounting when the provider returns it.
type TokenUsage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
}

// ChatChunk is one streamed chunk. TextDelta and ToolCalls may be empty;
// FinishReason is filled only in the terminating chunk.
type ChatChunk struct {
	TextDelta    string
	ToolCalls    []ToolCallDelta
	FinishReason FinishReason
	Usage        *TokenUsage
}

// ChatStream delivers chunks as they arrive. Recv returns io.EOF on normal
// completion and the corresponding error after failure or cancellation.
type ChatStream interface {
	Recv() (ChatChunk, error)
	Close() error
}

// ChatModel generates chat completions. Implementations must be safe for
// concurrent calls after construction.
type ChatModel interface {
	Stream(ctx context.Context, req ChatRequest) (ChatStream, error)
	Close() error
}

// ContextWindowReporter is an optional ChatModel extension that reports the
// model's input context window in tokens (0 = unknown/unset).
type ContextWindowReporter interface {
	ContextWindowTokens() int
}

// ChatModelFactory builds an engine instance for an LLM profile. The caller
// owns the instance and closes it after the stream completes or is cancelled.
type ChatModelFactory interface {
	Build(ctx context.Context, profileID engines.ProfileID) (ChatModel, error)
}

// ProfileProvider supplies the active model profile for a new turn.
type ProfileProvider interface {
	ActiveModelProfile(ctx context.Context) (domain.ModelProfile, error)
}

// ConversationSummary is a list projection of a conversation.
type ConversationSummary struct {
	ID        domain.ConversationID
	Title     string
	UpdatedAt time.Time
}

// ConversationRepository persists conversation aggregates.
type ConversationRepository interface {
	Get(ctx context.Context, id domain.ConversationID) (*domain.Conversation, error)
	Save(ctx context.Context, c *domain.Conversation) error
	Delete(ctx context.Context, id domain.ConversationID) error
	List(ctx context.Context) ([]ConversationSummary, error)
}

var ErrNotFound = errors.New("not found")
