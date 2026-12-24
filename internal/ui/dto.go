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
	EventVoiceMicLevel       = "voice.micLevel"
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

// Settings DTO returned by GetSettings.
type Settings struct {
	DefaultModel               ModelProfile `json:"defaultModel"`
	STTProfile                 string       `json:"sttProfile"`
	TTSProfile                 string       `json:"ttsProfile"`
	ArbiterProfileID           string       `json:"arbiterProfileId"`
	ArbiterSystemPrompt        string       `json:"arbiterSystemPrompt"`
	ArbiterDefaultPrompt       string       `json:"arbiterDefaultPrompt"`
	ArbiterRetortPrompt        string       `json:"arbiterRetortPrompt"`
	ArbiterRetortDefaultPrompt string       `json:"arbiterRetortDefaultPrompt"`
	PlaybackVolume             float64      `json:"playbackVolume"`
	TTSVoice                   string       `json:"ttsVoice"`
	BargeIn                    bool         `json:"bargeIn"`
	NoiseSuppression           bool         `json:"noiseSuppression"`
	NoiseSuppressionDb         int          `json:"noiseSuppressionDb"`
	AudioInputDevice           string       `json:"audioInputDevice"`
	AudioOutputDevice          string       `json:"audioOutputDevice"`
}

// ProfilesSnapshot is the profile catalog plus all registered engines.
// KeyringAvailable reports whether the OS keyring backend is reachable, even
// when no profiles exist yet.
type ProfilesSnapshot struct {
	Profiles         []EngineProfile    `json:"profiles"`
	Engines          []EngineDescriptor `json:"engines"`
	KeyringAvailable bool               `json:"keyringAvailable"`
}

// EngineProfile is a configured engine profile with derived secret metadata
// (never the secret value).
type EngineProfile struct {
	ID               string         `json:"id"`
	Type             string         `json:"type"`
	Engine           string         `json:"engine"`
	Endpoint         string         `json:"endpoint"`
	Model            string         `json:"model"`
	SecretRef        string         `json:"secretRef"`
	HasSecret        bool           `json:"hasSecret"`
	SecretSource     string         `json:"secretSource"`
	KeyringStored    bool           `json:"keyringStored"`
	KeyringAvailable bool           `json:"keyringAvailable"`
	Params           map[string]any `json:"params"`
}

// ProfileInput is the create/update profile request without derived fields.
type ProfileInput struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Engine   string         `json:"engine"`
	Endpoint string         `json:"endpoint"`
	Model    string         `json:"model"`
	Params   map[string]any `json:"params"`
}

// EngineCapabilities describes the static capabilities of a registered engine.
type EngineCapabilities struct {
	Streaming        bool     `json:"streaming"`
	Languages        []string `json:"languages"`
	Voices           []string `json:"voices"`
	SampleRates      []int    `json:"sampleRates"`
	Formats          []string `json:"formats"`
	SoundTags        []string `json:"soundTags"`
	MaxContextTokens int      `json:"maxContextTokens"`
}

// EngineDescriptor describes a registered engine and its parameter schema.
type EngineDescriptor struct {
	ID           string             `json:"id"`
	Type         string             `json:"type"`
	DisplayName  string             `json:"displayName"`
	Description  string             `json:"description"`
	Capabilities EngineCapabilities `json:"capabilities"`
	Params       []ParamSpec        `json:"params"`
}

// ParamSpec is the schema of one engine-specific profile parameter.
type ParamSpec struct {
	Key      string        `json:"key"`
	Label    string        `json:"label"`
	Help     string        `json:"help"`
	Kind     string        `json:"kind"`
	Required bool          `json:"required"`
	Default  any           `json:"default,omitempty"`
	Enum     []ParamOption `json:"enum,omitempty"`
	Min      *float64      `json:"min,omitempty"`
	Max      *float64      `json:"max,omitempty"`
	Step     *float64      `json:"step,omitempty"`
}

// ParamOption is one allowed value of an enum parameter.
type ParamOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// SecretStatus describes a secret reference without exposing its value.
type SecretStatus struct {
	Ref              string `json:"ref"`
	HasSecret        bool   `json:"hasSecret"`
	Source           string `json:"source"`
	KeyringStored    bool   `json:"keyringStored"`
	KeyringAvailable bool   `json:"keyringAvailable"`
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
}

// AudioDevice DTO is one local audio endpoint. ID is opaque; empty selects the
// system default.
type AudioDevice struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IsDefault bool   `json:"isDefault"`
}

// AudioDevices DTO returned by GetAudioDevices. Available reports whether the
// voice pipeline is available; Inputs and Outputs are always non-nil.
type AudioDevices struct {
	Available bool          `json:"available"`
	Inputs    []AudioDevice `json:"inputs"`
	Outputs   []AudioDevice `json:"outputs"`
}

// VoiceMicLevelPayload is the voice.micLevel event payload: normalized level in
// [0,1] and an optional error message.
type VoiceMicLevelPayload struct {
	Level float64 `json:"level"`
	Error string  `json:"error,omitempty"`
}
