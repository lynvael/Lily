// Package ui contains the Wails-bound services: a thin presentation layer
// that validates input shapes, calls application services and translates
// reply streams into Wails events. No business rules live here.
package ui

import "time"

// Wails event names for reply streaming, app tool side effects and voice.
const (
	EventReplyDelta          = "reply.delta"
	EventReplyReasoning      = "reply.reasoning"
	EventReplyTool           = "reply.tool"
	EventReplyActivity       = "reply.activity"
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
	ID        string            `json:"id"`
	Role      string            `json:"role"`
	Content   string            `json:"content"`
	Reasoning string            `json:"reasoning,omitempty"`
	ToolCalls []MessageToolCall `json:"toolCalls"`
	Status    string            `json:"status"`
	CreatedAt time.Time         `json:"createdAt"`
	UpdatedAt time.Time         `json:"updatedAt"`
	Stats     *MessageStats     `json:"stats"`
	Activity  *MessageActivity  `json:"activity,omitempty"`
}

// MessageActivity is the versioned ordered activity index of an assistant
// message. Entries reference canonical content/reasoning by UTF-8 byte offsets
// or tool-call records by ID; payload fields are never duplicated here.
type MessageActivity struct {
	Version int                    `json:"version"`
	Entries []MessageActivityEntry `json:"entries"`
	Rounds  []MessageActivityRound `json:"rounds"`
}

// MessageActivityEntry is one ordered activity entry. Range offsets are UTF-8
// byte offsets into content (source "text") or reasoning (source "reasoning").
type MessageActivityEntry struct {
	ID        string                   `json:"id"`
	Kind      string                   `json:"kind"`
	Round     int                      `json:"round"`
	Placement string                   `json:"placement"`
	Range     *MessageActivityRange    `json:"range,omitempty"`
	Timing    *MessageActivityTiming   `json:"timing,omitempty"`
	Metadata  *MessageActivityMetadata `json:"metadata,omitempty"`
}

// MessageActivityRange is a canonical payload reference.
type MessageActivityRange struct {
	Source string `json:"source"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
}

// MessageActivityTiming holds observed timing; absent fields are unknown.
type MessageActivityTiming struct {
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	EndedAt    *time.Time `json:"endedAt,omitempty"`
	DurationMs *int64     `json:"durationMs,omitempty"`
}

// MessageActivityMetadata is trusted open-vocabulary semantic metadata; its
// values are not validated against a closed set.
type MessageActivityMetadata struct {
	Kind  string `json:"kind,omitempty"`
	Label string `json:"label,omitempty"`
	Icon  string `json:"icon,omitempty"`
	Group string `json:"group,omitempty"`
}

// MessageActivityRound is one observed technical round and its boundary.
type MessageActivityRound struct {
	Number   int                    `json:"number"`
	Boundary string                 `json:"boundary"`
	Timing   *MessageActivityTiming `json:"timing,omitempty"`
}

// MessageToolCall is one recorded tool call of an assistant message.
type MessageToolCall struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Arguments  string `json:"arguments"`
	Result     string `json:"result,omitempty"`
	Status     string `json:"status"`
	IsError    bool   `json:"isError,omitempty"`
	DurationMs int64  `json:"durationMs"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// Conversation DTO.
type Conversation struct {
	ID        string            `json:"id"`
	Title     string            `json:"title"`
	CreatedAt time.Time         `json:"createdAt"`
	UpdatedAt time.Time         `json:"updatedAt"`
	Messages  []Message         `json:"messages"`
	Context   *ContextOccupancy `json:"context"`
}

// ContextOccupancy is the compact context-window occupancy of the latest
// assistant reply: used tokens (prompt + completion of its last model step)
// and the stored context window (0 = window unset).
type ContextOccupancy struct {
	UsedTokens   int `json:"usedTokens"`
	WindowTokens int `json:"windowTokens"`
}

// TokenStats is provider-reported token accounting. CachedPrompt, CacheWrite
// and Reasoning are subsets; 0 means not reported.
type TokenStats struct {
	Prompt       int `json:"prompt"`
	Completion   int `json:"completion"`
	Total        int `json:"total"`
	CachedPrompt int `json:"cachedPrompt"`
	CacheWrite   int `json:"cacheWrite"`
	Reasoning    int `json:"reasoning"`
}

// ReplyStepStats is one metered model or tool step of an assistant reply.
type ReplyStepStats struct {
	Kind       string      `json:"kind"`
	Tool       string      `json:"tool,omitempty"`
	Failed     bool        `json:"failed,omitempty"`
	DurationMs int64       `json:"durationMs"`
	TTFTMs     *int64      `json:"ttftMs,omitempty"`
	Tokens     *TokenStats `json:"tokens,omitempty"`
}

// ToolCallStats aggregates tool steps by tool name.
type ToolCallStats struct {
	Name    string `json:"name"`
	Count   int    `json:"count"`
	Failed  int    `json:"failed"`
	TotalMs int64  `json:"totalMs"`
}

// CostBreakdown splits a priced message's estimated cost into micro-USD
// components. Present whenever costMicros is present.
type CostBreakdown struct {
	InputMicros      *int64 `json:"inputMicros,omitempty"`
	CachedMicros     *int64 `json:"cachedMicros,omitempty"`
	CacheWriteMicros *int64 `json:"cacheWriteMicros,omitempty"`
	OutputMicros     *int64 `json:"outputMicros,omitempty"`
}

// MessageStats is the per-reply statistics snapshot attached to assistant
// messages and terminal reply events. Pointer fields omit unknown values.
type MessageStats struct {
	Model                 string           `json:"model"`
	ProfileID             string           `json:"profileId"`
	Tokens                *TokenStats      `json:"tokens,omitempty"`
	CostMicros            *int64           `json:"costMicros,omitempty"`
	CostBreakdown         *CostBreakdown   `json:"costBreakdown,omitempty"`
	TTFTMs                *int64           `json:"ttftMs,omitempty"`
	ModelMs               int64            `json:"modelMs"`
	ToolMs                int64            `json:"toolMs"`
	DecodeMs              int64            `json:"decodeMs"`
	WallMs                int64            `json:"wallMs"`
	DecodeTokensPerSecond *float64         `json:"decodeTokensPerSecond,omitempty"`
	ContextWindow         int              `json:"contextWindow"`
	ContextTokens         *int64           `json:"contextTokens,omitempty"`
	Steps                 []ReplyStepStats `json:"steps"`
	ToolCalls             []ToolCallStats  `json:"toolCalls"`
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
	MicrophoneEnabled          bool         `json:"microphoneEnabled"`
	LilyVoiceEnabled           bool         `json:"lilyVoiceEnabled"`
	NoiseSuppression           bool         `json:"noiseSuppression"`
	NoiseSuppressionDb         int          `json:"noiseSuppressionDb"`
	TTSPhraseLimitRunes        int          `json:"ttsPhraseLimitRunes"`
	PreserveThinking           bool         `json:"preserveThinking"`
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

// ReplyReasoningPayload is the reply.reasoning event payload.
type ReplyReasoningPayload struct {
	ConversationID string `json:"conversationId"`
	MessageID      string `json:"messageId"`
	Delta          string `json:"delta"`
}

// ReplyToolCallPayload is the reply.tool event payload: one running or final
// snapshot of a recorded tool call.
type ReplyToolCallPayload struct {
	ConversationID string          `json:"conversationId"`
	MessageID      string          `json:"messageId"`
	Call           MessageToolCall `json:"call"`
}

// ReplyActivityPayload is the reply.activity event payload: only changed
// entries/rounds of one message, upserted by stable ID/number.
type ReplyActivityPayload struct {
	ConversationID string                 `json:"conversationId"`
	MessageID      string                 `json:"messageId"`
	Entries        []MessageActivityEntry `json:"entries,omitempty"`
	Rounds         []MessageActivityRound `json:"rounds,omitempty"`
}

// ReplyDonePayload is the reply.done event payload.
type ReplyDonePayload struct {
	ConversationID string        `json:"conversationId"`
	MessageID      string        `json:"messageId"`
	Text           string        `json:"text"`
	Stats          *MessageStats `json:"stats,omitempty"`
}

// ReplyFailedPayload is the reply.failed event payload.
type ReplyFailedPayload struct {
	ConversationID string        `json:"conversationId"`
	MessageID      string        `json:"messageId"`
	Error          string        `json:"error"`
	Stats          *MessageStats `json:"stats,omitempty"`
}

// ReplyCancelledPayload is the reply.cancelled event payload.
type ReplyCancelledPayload struct {
	ConversationID string        `json:"conversationId"`
	MessageID      string        `json:"messageId"`
	Stats          *MessageStats `json:"stats,omitempty"`
}

// ConversationCreatedPayload is the conversation.created event payload. For
// the text path it is the exchange move notification: ConversationID is the
// destination that now owns the exchange, OriginConversationID the previous
// owner, Messages the exchange snapshot committed at the transfer boundary,
// and MessageID/UserMessageIDs the stable reply and exchange identifiers.
type ConversationCreatedPayload struct {
	ConversationID       string    `json:"conversationId"`
	Title                string    `json:"title"`
	MessageID            string    `json:"messageId,omitempty"`
	UserMessageIDs       []string  `json:"userMessageIds,omitempty"`
	OriginConversationID string    `json:"originConversationId,omitempty"`
	OriginDeleted        bool      `json:"originDeleted,omitempty"`
	Messages             []Message `json:"messages,omitempty"`
}

// VoiceStatus DTO returned by GetVoiceStatus.
type VoiceStatus struct {
	State             string  `json:"state"`
	Available         bool    `json:"available"`
	MicEnabled        bool    `json:"micEnabled"`
	Volume            float64 `json:"volume"`
	ConversationID    string  `json:"conversationId"`
	PlaybackMessageID string  `json:"playbackMessageId"`
}

// VoiceStatePayload is the voice.state event payload.
type VoiceStatePayload struct {
	State             string `json:"state"`
	SessionID         string `json:"sessionId"`
	ConversationID    string `json:"conversationId"`
	MicEnabled        bool   `json:"micEnabled"`
	PlaybackMessageID string `json:"playbackMessageId"`
	Error             string `json:"error,omitempty"`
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

// JournalBounds is the requested journal window geometry; zero or negative
// dimensions use the default size and zero position centers the window.
type JournalBounds struct {
	Width  int `json:"width"`
	Height int `json:"height"`
	X      int `json:"x"`
	Y      int `json:"y"`
}

// JournalInfo describes the log files and the recording level.
type JournalInfo struct {
	LogPath           string `json:"logPath"`
	BackupPath        string `json:"backupPath"`
	FileSizeBytes     int64  `json:"fileSizeBytes"`
	MaxFileSizeBytes  int64  `json:"maxFileSizeBytes"`
	BackupAvailable   bool   `json:"backupAvailable"`
	RecordingLevel    string `json:"recordingLevel"`
	LevelEditable     bool   `json:"levelEditable"`
	LevelLockedReason string `json:"levelLockedReason"`
	AppliesLive       bool   `json:"appliesLive"`
	RestartRequired   bool   `json:"restartRequired"`
}

// JournalTailRequest asks for the last lines of the current log or its backup.
type JournalTailRequest struct {
	Source   string `json:"source"`
	MaxLines int    `json:"maxLines"`
	MaxBytes int64  `json:"maxBytes"`
}

// JournalTail is the tail of a log source with the offset of the next unread
// byte. Lines is always non-nil.
type JournalTail struct {
	Source        string   `json:"source"`
	Generation    string   `json:"generation"`
	FileSizeBytes int64    `json:"fileSizeBytes"`
	Truncated     bool     `json:"truncated"`
	Lines         []string `json:"lines"`
	NextOffset    int64    `json:"nextOffset"`
}

// JournalSinceRequest asks for new complete lines after an offset.
type JournalSinceRequest struct {
	Source      string `json:"source"`
	OffsetBytes int64  `json:"offsetBytes"`
	Generation  string `json:"generation"`
	MaxBytes    int64  `json:"maxBytes"`
}

// JournalBatch is an incremental read result. Lines is always non-nil.
type JournalBatch struct {
	Generation    string   `json:"generation"`
	FileSizeBytes int64    `json:"fileSizeBytes"`
	Lines         []string `json:"lines"`
	NextOffset    int64    `json:"nextOffset"`
	Rotated       bool     `json:"rotated"`
}

// RecordingLevelResult reports a persisted and live-applied level change.
type RecordingLevelResult struct {
	RecordingLevel string `json:"recordingLevel"`
	Persisted      bool   `json:"persisted"`
	AppliedLive    bool   `json:"appliedLive"`
}

// CostSummary aggregates estimated USD cost (micro-USD) over billable calls.
type CostSummary struct {
	CostMicros    *int64 `json:"costMicros,omitempty"`
	PricedCalls   int    `json:"pricedCalls"`
	UnpricedCalls int    `json:"unpricedCalls"`
}

// ModelRef identifies one metered model snapshot.
type ModelRef struct {
	Kind      string `json:"kind"`
	ProfileID string `json:"profileId"`
	Model     string `json:"model"`
}

// DialogueUsage is returned by GetDialogueUsage: Overall plus one entry per
// metered (kind, profileId, model) snapshot present in the dialogue.
type DialogueUsage struct {
	Overall  OverallUsage   `json:"overall"`
	Profiles []ProfileUsage `json:"profiles"`
}

// OverallUsage aggregates all records of a dialogue. Tokens, audio and
// characters stay per kind; cost is the only universal sum.
type OverallUsage struct {
	Models                []ModelRef  `json:"models"`
	LLMTokens             TokenStats  `json:"llmTokens"`
	LLMTokensKnown        bool        `json:"llmTokensKnown"`
	LLMCalls              int         `json:"llmCalls"`
	DecodeTokensPerSecond *float64    `json:"decodeTokensPerSecond,omitempty"`
	AvgTtftMs             *float64    `json:"avgTtftMs,omitempty"`
	LLMMs                 int64       `json:"llmMs"`
	DecisionCalls         int         `json:"decisionCalls"`
	DecisionTokens        TokenStats  `json:"decisionTokens"`
	DecisionTokensKnown   bool        `json:"decisionTokensKnown"`
	DecisionMs            int64       `json:"decisionMs"`
	ToolCalls             int         `json:"toolCalls"`
	ToolFailed            int         `json:"toolFailed"`
	ToolMs                int64       `json:"toolMs"`
	STTRequests           int         `json:"sttRequests"`
	STTFailed             int         `json:"sttFailed"`
	STTMs                 int64       `json:"sttMs"`
	AudioInMs             int64       `json:"audioInMs"`
	TTSPhrases            int         `json:"ttsPhrases"`
	TTSFailed             int         `json:"ttsFailed"`
	TTSMs                 int64       `json:"ttsMs"`
	CharsIn               int         `json:"charsIn"`
	AudioOutMs            int64       `json:"audioOutMs"`
	TTFTTtsMs             *float64    `json:"ttftTtsMs,omitempty"`
	FailedCalls           int         `json:"failedCalls"`
	CancelledCalls        int         `json:"cancelledCalls"`
	Cost                  CostSummary `json:"cost"`
}

// ProfileUsage aggregates one (kind, profileId, model) snapshot of a dialogue.
type ProfileUsage struct {
	Kind                  string      `json:"kind"`
	ProfileID             string      `json:"profileId"`
	Model                 string      `json:"model"`
	Calls                 int         `json:"calls"`
	FailedCalls           int         `json:"failedCalls"`
	CancelledCalls        int         `json:"cancelledCalls"`
	Tokens                TokenStats  `json:"tokens"`
	TokensKnown           bool        `json:"tokensKnown"`
	DecodeTokensPerSecond *float64    `json:"decodeTokensPerSecond,omitempty"`
	AvgTtftMs             *float64    `json:"avgTtftMs,omitempty"`
	TimeMs                int64       `json:"timeMs"`
	AudioInMs             int64       `json:"audioInMs"`
	CharsIn               int         `json:"charsIn"`
	AudioOutMs            int64       `json:"audioOutMs"`
	Cost                  CostSummary `json:"cost"`
}

// DialogueMessages is returned by GetDialogueMessages: metered usage grouped
// per conversation message plus the unattributed bucket. Both slices are
// always non-nil.
type DialogueMessages struct {
	Messages     []DialogueMessage  `json:"messages"`
	Unattributed []MessageKindUsage `json:"unattributed"`
}

// DialogueMessage is one conversation message with its metered usage groups
// and, for replies with stats, the reply statistics snapshot.
type DialogueMessage struct {
	MessageID string             `json:"messageId"`
	Role      string             `json:"role"`
	Status    string             `json:"status"`
	CreatedAt time.Time          `json:"createdAt"`
	Text      string             `json:"text"`
	Reply     *MessageStats      `json:"reply,omitempty"`
	Groups    []MessageKindUsage `json:"groups"`
}

// MessageKindUsage aggregates one (kind, profileId, model) group of a message
// or of the unattributed bucket (tool records excluded).
type MessageKindUsage struct {
	Kind           string         `json:"kind"`
	ProfileID      string         `json:"profileId"`
	Model          string         `json:"model"`
	Calls          int            `json:"calls"`
	FailedCalls    int            `json:"failedCalls"`
	CancelledCalls int            `json:"cancelledCalls"`
	Tokens         TokenStats     `json:"tokens"`
	TokensKnown    bool           `json:"tokensKnown"`
	TimeMs         int64          `json:"timeMs"`
	AudioInMs      int64          `json:"audioInMs"`
	CharsIn        int            `json:"charsIn"`
	AudioOutMs     int64          `json:"audioOutMs"`
	AvgTtftMs      *float64       `json:"avgTtftMs,omitempty"`
	Cost           CostSummary    `json:"cost"`
	Decisions      []DecisionCall `json:"decisions,omitempty"`
}

// DecisionCall is one arbiter decision-model call inside a decision group.
type DecisionCall struct {
	RecordID    string          `json:"recordId"`
	OccurredAt  time.Time       `json:"occurredAt"`
	Outcome     string          `json:"outcome"`
	DurationMs  int64           `json:"durationMs"`
	Tokens      TokenStats      `json:"tokens"`
	TokensKnown bool            `json:"tokensKnown"`
	CostMicros  *int64          `json:"costMicros,omitempty"`
	Detail      *DecisionDetail `json:"detail,omitempty"`
}

// DecisionDetail is the stored provider answer snapshot of one decision call;
// ResponseJSON is the raw compact provider JSON response.
type DecisionDetail struct {
	QuestionKey   string             `json:"questionKey"`
	ModelChoice   string             `json:"modelChoice,omitempty"`
	Confidence    *float64           `json:"confidence,omitempty"`
	Threshold     *float64           `json:"threshold,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Refusal       string             `json:"refusal,omitempty"`
	ResponseID    string             `json:"responseId,omitempty"`
	Model         string             `json:"model,omitempty"`
	Provider      string             `json:"provider,omitempty"`
	Effective     string             `json:"effective"`
	Fallback      string             `json:"fallback,omitempty"`
	ResponseJSON  string             `json:"responseJson,omitempty"`
}
