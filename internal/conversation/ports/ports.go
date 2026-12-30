// Package ports declares the conversation context's outbound contracts:
// the LLM chat port, the profile and preference providers and the single
// dialogue repository. Adapters implement these interfaces; the context never
// imports adapters.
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
	// Binding identifies the concrete offered tool instance; Name stays the
	// stable tool id.
	Binding string
}

// ToolCall is a complete tool call requested by the model.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string // complete JSON arguments object
	Binding   string // instance binding captured from the reply's offered tools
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
	TextDelta      string
	ToolCalls      []ToolCallDelta
	FinishReason   FinishReason
	Usage          *TokenUsage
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
	RecordUsage(ctx context.Context, messageID domain.MessageID, entries []UsageEntry) error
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

// PageDirection selects the key set direction of a history page.
type PageDirection string

const (
	PageOlder PageDirection = "older"
	PageNewer PageDirection = "newer"

	DefaultHistoryLimit = 50
	MaxHistoryLimit     = 200
)

// HistoryPageQuery asks for one keyset page of dialogue messages. An empty
// cursor returns the newest page. Cursor strings are opaque to callers.
type HistoryPageQuery struct {
	Cursor    string
	Direction PageDirection
	Limit     int
}

// NormalizeHistoryPageQuery validates direction and bounds limit. An empty
// direction defaults to PageOlder; limit <= 0 uses DefaultHistoryLimit and
// oversize limits clamp to MaxHistoryLimit.
func NormalizeHistoryPageQuery(cursor string, direction PageDirection, limit int) (HistoryPageQuery, error) {
	if direction == "" {
		direction = PageOlder
	}
	if direction != PageOlder && direction != PageNewer {
		return HistoryPageQuery{}, errors.New("invalid page direction")
	}
	if limit <= 0 {
		limit = DefaultHistoryLimit
	}
	if limit > MaxHistoryLimit {
		limit = MaxHistoryLimit
	}
	return HistoryPageQuery{Cursor: cursor, Direction: direction, Limit: limit}, nil
}

// HistoryMessage pairs a stored message with its monotonic dialogue sequence
// number (the key for UI page cursors).
type HistoryMessage struct {
	Seq     int64
	Message domain.Message
}

// HistoryPage is one page of dialogue messages in chronological order.
// OlderCursor/NewerCursor are empty when no message exists in that direction.
type HistoryPage struct {
	Messages    []HistoryMessage
	OlderCursor string
	NewerCursor string
}

// DefaultContextGroupLimit is the suggested number of whole groups per
// lightweight context page.
const DefaultContextGroupLimit = 16

// ContextQuery controls one bounded backward page of the lightweight LLM
// context projection. BeforeSeq == 0 starts at the newest group; otherwise the
// reader returns groups strictly older than BeforeSeq. Limit bounds the number
// of whole groups returned.
type ContextQuery struct {
	PreserveThinking bool
	BeforeSeq        int64
	Limit            int
}

// ContextMessage is the lightweight history shape sent to the LLM.
type ContextMessage struct {
	Role      domain.Role
	Text      string
	Reasoning string // empty unless PreserveThinking and assistant
}

// ContextGroup is one whole context unit: consecutive user messages and the
// completed assistant messages that follow them; a leading assistant-only
// group is its own unit. Seq is the oldest message sequence number in the
// group and serves as the backward cursor. Messages are chronological.
type ContextGroup struct {
	Seq      int64
	Messages []ContextMessage
}

// ContextPage is one bounded page of whole context groups ordered newest group
// first. HasMore reports whether older groups exist.
type ContextPage struct {
	Groups  []ContextGroup
	HasMore bool
}

// RecentMessage is one raw dialogue message returned by the SQL tail used by
// the interruption arbiter.
type RecentMessage struct {
	Role domain.Role
	Text string
}

// DialogueRepository persists the single dialogue and serves its read models.
type DialogueRepository interface {
	// BeginTurn atomically inserts the completed user message batch and the
	// pending/streaming reply. It returns domain.ErrGenerationInProgress when
	// any assistant reply is active (pending or streaming).
	BeginTurn(ctx context.Context, turn domain.Turn) error
	// AppendUserMessages atomically inserts completed user messages in input
	// order without a reply. It returns domain.ErrGenerationInProgress when
	// any assistant reply is active (pending or streaming), and writes nothing
	// when validation or a write fails.
	AppendUserMessages(ctx context.Context, messages []domain.Message) error
	// CheckpointReply atomically persists the current reply's mutable state
	// (content, reasoning, tool calls, activity) without touching history or
	// stats. It applies only to the active reply and returns ErrStaleReply
	// when the reply is missing or terminal.
	CheckpointReply(ctx context.Context, reply domain.Reply) error
	// FinalizeReply atomically persists the terminal reply state together with
	// its stats snapshot. It applies only to the named reply and returns
	// ErrStaleReply when it belongs to another active reply.
	FinalizeReply(ctx context.Context, reply domain.Reply) error
	// RecoverInterrupted marks every pending or streaming assistant reply as
	// failed with updated_at = now and no stats.
	RecoverInterrupted(ctx context.Context, now time.Time) error
	// ReadHistory returns one keyset page by sequence; messages are
	// chronological ascending inside the page.
	ReadHistory(ctx context.Context, query HistoryPageQuery) (HistoryPage, error)
	// ContextGroups returns one bounded backward page of the lightweight LLM
	// context projection as whole groups, newest group first; only completed
	// user/assistant messages without artifacts/stats are read.
	ContextGroups(ctx context.Context, query ContextQuery) (ContextPage, error)
	// ReadTail returns up to the last limit raw messages in chronological
	// order using a single SQL tail query.
	ReadTail(ctx context.Context, limit int) ([]RecentMessage, error)
	// LatestAssistantStats returns the stats of the newest assistant message
	// that has a stats snapshot, or nil when none exists.
	LatestAssistantStats(ctx context.Context) (*domain.ReplyStats, error)
}

var (
	// ErrStaleReply marks a checkpoint/finalize for a reply that is not the
	// current active reply.
	ErrStaleReply = errors.New("stale reply")
	// ErrInvalidCursor marks a malformed or unusable page cursor.
	ErrInvalidCursor = errors.New("invalid cursor")
)
