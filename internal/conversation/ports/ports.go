// Package ports declares the conversation context's outbound contracts:
// the LLM chat port, the profile and preference providers and the conversation
// repository. Adapters implement these interfaces; the context never imports
// adapters.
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
	// ReasoningContent is assistant only; replayed to the provider as
	// reasoning_content when history replay is enabled.
	ReasoningContent string
}

// ToolDefinition describes an app tool offered to the model.
type ToolDefinition struct {
	Name        string
	Description string
	Parameters  json.RawMessage // JSON Schema object describing the arguments
	// Metadata is optional trusted semantic metadata declared by the tool
	// registration; provider arguments/results never supply it.
	Metadata *domain.ActivityMetadata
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
	PromptTokens       int
	CompletionTokens   int
	TotalTokens        int
	CachedPromptTokens int // subset of prompt; 0 = not reported
	CacheWriteTokens   int // 0 = not reported
	ReasoningTokens    int // subset of completion; 0 = not reported
}

// ChatChunk is one streamed chunk. TextDelta, ReasoningDelta and ToolCalls may
// be empty; FinishReason is filled only in the terminating chunk.
type ChatChunk struct {
	TextDelta    string
	ToolCalls    []ToolCallDelta
	FinishReason FinishReason
	Usage        *TokenUsage
	// ReasoningDelta carries a reasoning_content/reasoning fragment when the
	// provider sends one.
	ReasoningDelta string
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

// ModelReporter is an optional ChatModel extension exposing the display model
// name recorded in reply statistics.
type ModelReporter interface {
	ModelName() string
}

// UsageEntry is one metered call of a reply (a model step or a tool step).
type UsageEntry struct {
	Kind        domain.UsageKind
	Tool        string
	Outcome     domain.UsageOutcome
	Duration    time.Duration
	TTFT        time.Duration // 0 when not measured
	Tokens      TokenUsage
	TokensKnown bool
}

// UsageRecorder appends a reply's engine/tool usage to the metering ledger.
// A nil recorder is a no-op.
type UsageRecorder interface {
	RecordUsage(
		ctx context.Context,
		conversationID domain.ConversationID,
		messageID domain.MessageID,
		entries []UsageEntry,
	) error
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

// ReplyPreferences exposes settings that shape how a reply is built without
// importing settings. A nil or missing implementation defaults PreserveThinking
// to true.
type ReplyPreferences interface {
	PreserveThinking(ctx context.Context) (bool, error)
}

// ConversationSummary is a list projection of a conversation.
type ConversationSummary struct {
	ID        domain.ConversationID
	Title     string
	UpdatedAt time.Time
}

// ExchangeMover applies a validated exchange move atomically across the origin
// and destination conversation headers and their message rows in one
// transaction. It is composed into ConversationRepository and can also be
// requested on its own by code that only moves exchanges.
type ExchangeMover interface {
	MoveExchange(ctx context.Context, move domain.ExchangeMove) error
}

// ConversationRepository persists conversation aggregates and applies exchange
// moves.
type ConversationRepository interface {
	ExchangeMover
	Get(ctx context.Context, id domain.ConversationID) (*domain.Conversation, error)
	Save(ctx context.Context, c *domain.Conversation) error
	Delete(ctx context.Context, id domain.ConversationID) error
	List(ctx context.Context) ([]ConversationSummary, error)
}

var ErrNotFound = errors.New("not found")

// ErrExchangeConflict marks a persisted state that does not match the
// exchange move's expected ownership or an occupied destination id.
var ErrExchangeConflict = errors.New("exchange conflict")
