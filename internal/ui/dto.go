// Package ui contains the Wails-bound services: a thin presentation layer
// that validates input shapes, calls application services and translates
// reply streams into Wails events. No business rules live here.
package ui

import "time"

// Wails event names for reply streaming and app tool side effects.
const (
	EventReplyDelta          = "reply.delta"
	EventReplyDone           = "reply.done"
	EventReplyFailed         = "reply.failed"
	EventReplyCancelled      = "reply.cancelled"
	EventConversationCreated = "conversation.created"
)

// EventEmitter publishes UI events; in production it is backed by
// application.App.Event.Emit.
type EventEmitter interface {
	Emit(name string, data any)
}

// Message DTO.
type Message struct {
	ID        string    `json:"id"`
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Conversation DTO.
type Conversation struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Messages  []Message `json:"messages"`
}

// ConversationSummary DTO.
type ConversationSummary struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// GenerationParams DTO mirrors conversation/domain.GenerationParams.
type GenerationParams struct {
	Temperature      float64  `json:"temperature"`
	TopP             float64  `json:"topP"`
	TopK             int      `json:"topK"`
	MaxTokens        int      `json:"maxTokens"`
	PresencePenalty  float64  `json:"presencePenalty"`
	FrequencyPenalty float64  `json:"frequencyPenalty"`
	Stop             []string `json:"stop"`
	Seed             *int64   `json:"seed"`
}

// ModelProfile DTO.
type ModelProfile struct {
	LLMProfileID string           `json:"llmProfileId"`
	SystemPrompt string           `json:"systemPrompt"`
	Params       GenerationParams `json:"params"`
}

// LLMProfile DTO: a configured LLM profile without secrets.
type LLMProfile struct {
	ID       string `json:"id"`
	Model    string `json:"model"`
	Endpoint string `json:"endpoint"`
}

// Settings DTO returned by GetSettings.
type Settings struct {
	DefaultModel ModelProfile `json:"defaultModel"`
	STTProfile   string       `json:"sttProfile"`
	TTSProfile   string       `json:"ttsProfile"`
	LLMProfiles  []LLMProfile `json:"llmProfiles"`
}

// UpdateParams is the input side of UpdateDefaultModel. A null or omitted
// field falls back to the backend default: temperature/topP/maxTokens take
// DefaultGenerationParams values, topK/penalties/stop/seed stay unset.
// Pointers make explicit zeros (e.g. temperature 0) expressible.
type UpdateParams struct {
	Temperature      *float64 `json:"temperature"`
	TopP             *float64 `json:"topP"`
	TopK             *int     `json:"topK"`
	MaxTokens        *int     `json:"maxTokens"`
	PresencePenalty  *float64 `json:"presencePenalty"`
	FrequencyPenalty *float64 `json:"frequencyPenalty"`
	Stop             []string `json:"stop"`
	Seed             *int64   `json:"seed"`
}

// UpdateDefaultModelArgs is the UpdateDefaultModel input.
type UpdateDefaultModelArgs struct {
	LLMProfileID string       `json:"llmProfileId"`
	SystemPrompt string       `json:"systemPrompt"`
	Params       UpdateParams `json:"params"`
}

// ReplyDeltaPayload is the reply.delta event payload.
type ReplyDeltaPayload struct {
	ConversationID string `json:"conversationId"`
	MessageID      string `json:"messageId"`
	Delta          string `json:"delta"`
}

// ReplyDonePayload is the reply.done event payload.
type ReplyDonePayload struct {
	ConversationID string `json:"conversationId"`
	MessageID      string `json:"messageId"`
	Text           string `json:"text"`
}

// ReplyFailedPayload is the reply.failed event payload.
type ReplyFailedPayload struct {
	ConversationID string `json:"conversationId"`
	MessageID      string `json:"messageId"`
	Error          string `json:"error"`
}

// ReplyCancelledPayload is the reply.cancelled event payload.
type ReplyCancelledPayload struct {
	ConversationID string `json:"conversationId"`
	MessageID      string `json:"messageId"`
}

// ConversationCreatedPayload is the conversation.created event payload.
type ConversationCreatedPayload struct {
	ConversationID string `json:"conversationId"`
	Title          string `json:"title"`
}
