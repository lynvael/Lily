// Package ui contains the Wails-bound services: a thin presentation layer
// that validates input shapes, calls application services and translates
// reply streams into Wails events. No business rules live here.
package ui

import "time"

// Wails event names for reply streaming, app tool side effects and voice.
const (
	EventReplyDelta          = "reply.delta"
	EventReplyDone           = "reply.done"
	EventReplyFailed         = "reply.failed"
	EventReplyCancelled      = "reply.cancelled"
	EventConversationCreated = "conversation.created"
	EventVoiceState          = "voice.state"
	EventVoiceTranscript     = "voice.transcript"
	EventVoiceInterruption   = "voice.interruption"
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

// AudioProfile DTO: a configured STT/TTS profile without secrets.
type AudioProfile struct {
	ID       string `json:"id"`
	Model    string `json:"model"`
	Endpoint string `json:"endpoint"`
}

// Settings DTO returned by GetSettings.
type Settings struct {
	DefaultModel   ModelProfile   `json:"defaultModel"`
	STTProfile     string         `json:"sttProfile"`
	TTSProfile     string         `json:"ttsProfile"`
	PlaybackVolume float64        `json:"playbackVolume"`
	TTSVoice       string         `json:"ttsVoice"`
	BargeIn        bool           `json:"bargeIn"`
	LLMProfiles    []LLMProfile   `json:"llmProfiles"`
	STTProfiles    []AudioProfile `json:"sttProfiles"`
	TTSProfiles    []AudioProfile `json:"ttsProfiles"`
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

// VoiceStatus DTO returned by GetVoiceStatus.
type VoiceStatus struct {
	State      string  `json:"state"`
	Available  bool    `json:"available"`
	MicEnabled bool    `json:"micEnabled"`
	Volume     float64 `json:"volume"`
}

// VoiceStatePayload is the voice.state event payload.
type VoiceStatePayload struct {
	State          string `json:"state"`
	SessionID      string `json:"sessionId"`
	ConversationID string `json:"conversationId"`
	MicEnabled     bool   `json:"micEnabled"`
	Error          string `json:"error,omitempty"`
}

// VoiceTranscriptPayload is the voice.transcript event payload.
type VoiceTranscriptPayload struct {
	ConversationID string `json:"conversationId"`
	Text           string `json:"text"`
}

// VoiceInterruptionPayload is the voice.interruption event payload.
type VoiceInterruptionPayload struct {
	SessionID      string `json:"sessionId"`
	ConversationID string `json:"conversationId"`
	Decision       string `json:"decision"`
	Transcript     string `json:"transcript"`
	Emotion        string `json:"emotion,omitempty"`
	Style          string `json:"style,omitempty"`
	Retort         string `json:"retort,omitempty"`
}
