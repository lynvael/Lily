# Ports and contracts

Status: up to date (agreed 2026-12-23; updated 2026-12-24 for streaming TTS, decision context budget, derived secrets, audit-fix contracts, acoustic echo cancellation, provider timeout defaults, audio buffer ownership, the voice/app internal split, user-facing noise suppression toggle/dB level, the LLM context-window budget, audio device selection and the microphone level monitor, reply statistics and the `usage` metering ports; updated 2026-12-26 for `AudioPreferences.TTSPhraseLimitRunes`, [ADR-0018](../decisions/0018-tts-phrase-limit.md), per-message statistics — `DecisionAnswerSnapshot`/`Answer`, `SpeechUsageEntry.MessageID`/`DecisionDetail`, `DialogueEvent.UserMessageIDs`, `GetDialogueMessages`, [ADR-0020](../decisions/0020-per-message-statistics.md) — and the ADR-0019 echo-evidence port (`EchoEvidence`, `EchoOptions.Evidence`, `InvalidateEvidence`, `EchoRefActiveRMS`, `ReferenceReadStatus`, Shadow-only developer `EchoGateConfig`/`WithEchoGate`))
Date: 2026-12-26

Principle: the interface is declared by the **consumer** (in its own ports package), the adapter implements it and imports the port. All I/O operations accept `context.Context`; context cancellation must interrupt waiting/streaming and return `ctx.Err()` (or an error wrapping it). The signatures below are the reference for implementation. Domain types and invariants are in [domain-model.md](domain-model.md), the engine registry is in [engines.md](engines.md).

## `conversation/ports` — LLM

```go
package ports

import (
    "context"
    "encoding/json"
    "errors"
    "io"
    "time"

    "github.com/lynvael/Lily/internal/conversation/domain"
    "github.com/lynvael/Lily/internal/engines"
)

type ChatMessage struct {
    Role       domain.Role
    Content    string
    ToolCallID string     // tool result messages (RoleTool): ID of the call being answered
    Name       string     // optional tool-name metadata; not serialized in provider requests
    ToolCalls  []ToolCall // assistant message that requested tool calls
}

type ToolDefinition struct {
    Name        string
    Description string
    Parameters  json.RawMessage // JSON Schema object describing the arguments
}

type ToolCall struct {
    ID        string
    Name      string
    Arguments string // complete JSON arguments object
}

type ToolCallDelta struct {
    Index          int
    ID             string // set on the first fragment
    Name           string // set on the first fragment
    ArgumentsDelta string
}

type ChatRequest struct {
    SystemPrompt string
    Messages     []ChatMessage // conversation history without system; includes transient tool messages
    Params       domain.GenerationParams
    Tools        []ToolDefinition // empty = no tools are offered to the model
}

type FinishReason string

const (
    FinishStop          FinishReason = "stop"
    FinishLength        FinishReason = "length"
    FinishToolCalls     FinishReason = "tool_calls"
    FinishContentFilter FinishReason = "content_filter"
    FinishError         FinishReason = "error"
)

type TokenUsage struct {
    PromptTokens       int
    CompletionTokens   int
    TotalTokens        int
    CachedPromptTokens int // subset of prompt; 0 = not reported
    CacheWriteTokens   int // 0 = not reported
    ReasoningTokens    int // subset of completion; 0 = not reported
}

type ChatChunk struct {
    TextDelta    string         // may be empty
    ToolCalls    []ToolCallDelta // streamed tool-call fragments; empty for text chunks
    FinishReason FinishReason   // set only in the final chunk
    Usage        *TokenUsage    // if the provider returned usage
}

// ChatStream yields chunks as they arrive. On normal completion
// Recv returns io.EOF; after an error/cancellation — the corresponding error.
type ChatStream interface {
    Recv() (ChatChunk, error)
    Close() error
}

type ChatModel interface {
    // Stream opens a generation stream. An implementation may yield a single
    // chunk with the full text if the provider does not support streaming.
    Stream(ctx context.Context, req ChatRequest) (ChatStream, error)
    // Close releases engine resources (connection pool, local buffers).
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
    Kind        domain.UsageKind // llm | tool
    Tool        string
    Outcome     domain.UsageOutcome // ok | failed | cancelled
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

// ChatModelFactory assembles an engine for an LLM profile. The owner of the
// instance is the calling turn: it closes the engine after the stream completes/is cancelled.
type ChatModelFactory interface {
    Build(ctx context.Context, profileID engines.ProfileID) (ChatModel, error)
}
```

`ContextWindowReporter` is implemented by `adapters/llm/openai.OpenAI` (compile-time asserted; `Config.ContextWindow` → `ContextWindowTokens()`, `0` = unset). `conversation/app` type-asserts the built model: absent or `<= 0` means no trimming; otherwise `history_budget.go` trims the chat history to the window ([ADR-0014](../decisions/0014-llm-context-budget.md)). `ModelReporter` is implemented by the same adapter (`o.cfg.Model`); absent → empty model snapshot. `UsageRecorder` is declared by the consumer and implemented by the bootstrap `usageAdapter`; `WithUsageRecorder(rec)` sets it on `conversation/app.Service` (nil default). Note `UsageEntry` carries no profile id: the adapter resolves the active LLM profile at record time ([ADR-0016](../decisions/0016-dialogue-statistics.md) Implementation notes).

Port errors (sentinels, `errors.Is`): `ErrProviderUnavailable`, `ErrProviderUnauthorized`, `ErrRateLimited`, `ErrContextLengthExceeded`, `ErrInvalidRequest`, `ErrUnsupportedCapability`. The adapter must map provider HTTP statuses/errors to these values.

Tool calling: when `ChatRequest.Tools` is non-empty, the adapter sends the definitions in the provider's `tools` field (`type: "function"`, `function: {name, description, parameters}`; OpenAI-compatible `Chat Completions`, `tool_choice: "auto"`), emits `ChatChunk.ToolCalls` from streamed `delta.tool_calls` (`index`, `id`, `function.name`, `function.arguments` fragments), and finishes with `FinishToolCalls`; a `RoleTool` message is sent back with only `role`, `tool_call_id` and `content` (`ChatMessage.Name` is not serialized). A provider that does not support tools returns `ErrUnsupportedCapability`/`ErrInvalidRequest` instead of silently dropping them. The tool loop and app tools registry live in `conversation/app` (see the app API section and [ADR-0006](../decisions/0006-app-tools.md)).

## `conversation/ports` — profile and storage

```go
type ProfileProvider interface {
    ActiveModelProfile(ctx context.Context) (domain.ModelProfile, error)
}

type ConversationSummary struct {
    ID        domain.ConversationID
    Title     string
    UpdatedAt time.Time
}

type ConversationRepository interface {
    Get(ctx context.Context, id domain.ConversationID) (*domain.Conversation, error)
    Save(ctx context.Context, c *domain.Conversation) error
    Delete(ctx context.Context, id domain.ConversationID) error
    List(ctx context.Context) ([]ConversationSummary, error)
}

var ErrNotFound = errors.New("not found")
```

`ProfileProvider` is implemented by an adapter over `settings/app`; `ConversationRepository` — by `adapters/persistence/sqlite` (SQLite + goose migrations, schema and indexes — [persistence.md](persistence.md)), no alternatives are introduced for the future. Saving happens after every aggregate change in the application service. `List` returns summaries sorted by `UpdatedAt` (SQL details — in persistence.md).

## `voice/ports` — Dialogue

The narrow consumer-owned port from `voice/app` to the conversation context. `voice/app` depends on this port only; `internal/voice/**` imports no `internal/conversation/**` packages. The adapter `internal/bootstrap/dialogue.go` wraps `*conversation/app.Service` (event/error mapping, `ParseConversationID`) and is the only place that knows both sides.

```go
package ports

import "context"

type DialogueEventKind string

const (
    DialogueStarted             DialogueEventKind = "started"
    DialogueDelta               DialogueEventKind = "delta"
    DialogueDone                DialogueEventKind = "done"
    DialogueFailed              DialogueEventKind = "failed"
    DialogueCancelled           DialogueEventKind = "cancelled"
    DialogueConversationCreated DialogueEventKind = "conversation_created"
)

type DialogueEvent struct {
    Kind           DialogueEventKind
    MessageID      string
    UserMessageIDs []string // set in DialogueStarted, aligned with sent texts (ADR-0020)
    Delta          string
    Text           string // set in DialogueDone
    Err            error  // set in DialogueFailed
    ConversationID string // set in DialogueConversationCreated
    Title          string // set in DialogueConversationCreated
}

type DialogueStream interface {
    Recv() (DialogueEvent, error) // io.EOF after the terminal event
    Close() error                 // requests cancellation
}

type DialogueMessage struct {
    Role string // "user"/"assistant"/"system"
    Text string
}

type Dialogue interface {
    SendMessages(ctx context.Context, conversationID string, texts []string, directive string) (DialogueStream, error)
    // Messages returns up to the last limit messages in chronological order;
    // limit <= 0 only checks that the conversation exists.
    Messages(ctx context.Context, conversationID string, limit int) ([]DialogueMessage, error)
}
```

Semantics: identifiers are opaque strings; an invalid/unknown conversation ID maps to `ErrDialogueNotFound` (a sentinel of `voice/ports`, checked with `errors.Is`; the adapter wraps the conversation `ErrNotFound`/parse error). `SendMessages` calls `conversation/app.SendUserMessages` (the adapter maps it): all `texts` are appended in order as separate user messages, then one streaming reply is generated with the optional transient `Directive`, yielding `started`/`delta`/`done`/`failed`/`cancelled`/`conversation_created` events. `RecordAssistantMessage` was removed from the port: the arbiter retort is an ordinary reply ([ADR-0010](../decisions/0010-decision-model-arbiter.md)). `DialogueEvent.UserMessageIDs` on `DialogueStarted` carries the ids of the user messages created from that batch, aligned with the sent texts; the bootstrap adapter maps `conversation/app.ReplyEvent.UserMessageIDs` into it, and `voice/app` uses it to bind deferred STT usage to its user message ([ADR-0020](../decisions/0020-per-message-statistics.md)). `Messages(ctx, id, 0)` is the existence check used by microphone enable validation (`SetMicIntent`/`EnableMic`; `limit <= 0` checks existence and returns no messages), while the arbiter asks for the last 12 messages (`limit` in chronological order, oldest first). `DialogueStream.Close()` requests cancellation and follows the `ReplyStream.Close()` non-blocking behavior described below.

## `voice/ports` — STT, TTS, VAD, audio

### STT

```go
package ports

import (
    "context"
    "errors"
    "time"

    "github.com/lynvael/Lily/internal/engines"
)

// AudioSegment — input DTO of the STT port: a PCM buffer not tied to a session.
// The domain VO SpeechSegment (voice/domain) additionally stores StartedAt
// and is created in voice/app from AudioSegment and the session timeline.
type AudioSegment struct {
    Samples    []float32 // PCM float32 mono [-1,1], 16 kHz
    SampleRate int       // 16000
}

func (s AudioSegment) Duration() time.Duration

type TranscribeRequest struct {
    Audio    AudioSegment
    Language string // BCP-47 hint; "" = auto
    Prompt   string // optional vocabulary hint; "" = none
}

type Transcript struct {
    Text     string
    Language string // BCP-47 or ""
}

type Transcriber interface {
    Transcribe(ctx context.Context, req TranscribeRequest) (Transcript, error)
    Close() error
}

type TranscriberFactory interface {
    Build(ctx context.Context, profileID engines.ProfileID) (Transcriber, error)
}
```

`ports.Transcript` and `ports.AudioSegment` are port DTOs, while `domain.Transcript` and `domain.SpeechSegment` are aggregate VOs; they must not be mixed. The only place for mapping is `voice/app`: `ports.AudioSegment` → `domain.SpeechSegment` (adds `StartedAt` from the session timeline), `ports.Transcript` → `domain.Transcript` (VO validation); reverse conversions are not needed.

`openai` STT (`adapters/stt/openai`): `Profile.Model` and `Endpoint` are required (empty → `ErrInvalidRequest`); `POST {endpoint}/audio/transcriptions` with multipart `file` (`audio.wav`, WAV 16 kHz mono PCM16), `model`, `response_format=json`; `language` is resolved as request `Language` → `Profile.Params.language` → omitted (the tag is trimmed, reduced to its primary subtag before `-`/`_` and lowercased; empty = auto/detect, field not sent); `prompt` (request `Prompt`) is forwarded only when non-empty after trim; the response `text` is trimmed and returned as `Transcript.Text`, and `Transcript.Language` is always `""` (the provider response does not carry a language). An empty response text is passed through as an empty transcript; `voice/app` treats it as no speech (`NoSpeechDetected`), not a failure. `voice/app` sends `Language: ""` and `Prompt: ""`, so the profile's `language` applies. Details — [engines.md](engines.md).

MVP: one request per segment after VAD. Streaming STT (partial hypotheses) is future: add a separate `StreamingTranscriber` interface with `OpenStream(ctx) (TranscriptStream, error)`, without changing `Transcriber`.

### TTS

```go
type SynthesizeRequest struct {
    Text     string
    Voice    string  // "" = default voice from the profile
    Language string  // BCP-47; "" = auto/not set
    Speed    float64 // 0 = default; >0 — multiplier (1.0 = normal)
}

type AudioClip struct {
    Samples    []float32 // PCM float32 mono [-1,1]
    SampleRate int       // actual engine sample rate
    Channels   int       // always 1 in MVP
}

type Synthesizer interface {
    Synthesize(ctx context.Context, req SynthesizeRequest) (AudioClip, error)
    Close() error
}

// AudioChunk is one streamed synthesis chunk: mono float32 PCM in [-1,1].
// SampleRate may be set on each chunk and must stay constant for the stream.
type AudioChunk struct {
    Samples    []float32
    SampleRate int
}

// AudioClipStream delivers chunks in arrival order. Recv returns io.EOF after
// the last chunk and promptly when the context is canceled or Close is called;
// Close is idempotent, cancels the request and unblocks Recv; after Close Recv
// returns io.EOF, while a context-canceled stream returns the context error.
type AudioClipStream interface {
    Recv() (AudioChunk, error)
    Close() error
}

// StreamingSynthesizer is an optional Synthesizer extension that streams audio
// while it is generated.
type StreamingSynthesizer interface {
    Synthesizer
    SynthesizeStream(ctx context.Context, req SynthesizeRequest) (AudioClipStream, error)
}

type SynthesizerFactory interface {
    Build(ctx context.Context, profileID engines.ProfileID) (Synthesizer, error)
}
```

The adapter must return unpacked PCM (mono float32) — one-shot `AudioClip` or streamed `AudioChunk`s; resampling to the playback device is done by the audio pipeline. Zero-valued request fields mean "take the default from the profile configuration" (engine-specific parameters are in `Profile.Params`); for `omnivoice` these are `instructions`/`language`/`response_format`/`speed` etc. (see [engines.md](engines.md)). One-shot synthesis returns one `AudioClip`; streaming is the optional `StreamingSynthesizer` extension (`SynthesizeStream` → `AudioClipStream`); non-streaming adapters (`openai` TTS) stay on the one-shot path, and `voice/app` type-asserts the built synthesizer. Streaming PCM has no total-size cap in the adapter by default; it is bounded by cancellation, the 60 s stream idle timeout that resets on progress, and an optional explicit positive `WithTimeout`; bounded queues, size limits and the phrase queue are in `voice/app` ([ADR-0011](../decisions/0011-streaming-tts.md)).

Port sentinel errors (`voice/ports`, checked with `errors.Is`): `ErrInvalidRequest`, `ErrUnsupportedCapability`, plus the provider-error sentinels `ErrProviderUnavailable`, `ErrProviderUnauthorized`, `ErrRateLimited`, `ErrContextLengthExceeded`, `ErrNoActiveProfile`, `ErrDialogueNotFound` (Dialogue port), `ErrInvalidDevice`/`ErrDeviceUnavailable` (audio devices) and the decision sentinels `ErrInvalidDecisionResponse`, `ErrDecisionRefused`, `ErrDecisionLowConfidence`; adapters map provider HTTP statuses/errors to these values.

Adapter parameters in the MVP:

- `openai` TTS (`adapters/tts/openai`): `Profile.Model` is required (empty → `ErrInvalidRequest`); `POST {endpoint}/audio/speech` with `model`, `input`, `response_format: "wav"`, `voice` = request `Voice` → `Profile.Params.voice` → default `alloy`, `instructions` from `Profile.Params.instructions` if set, `speed` forwarded if `Speed > 0`; `Speed` outside `[0.25, 4.0]` (when non-zero) → `ErrInvalidRequest` before any HTTP call. Response WAV → `AudioClip` (mono float32, rate from the WAV header).
- `omnivoice` (`adapters/tts/omnivoice`): `Profile.Endpoint` is the base URL **without** `/v1`; the adapter calls `POST {endpoint}/v1/audio/speech`. `response_format` is `pcm` (default) or `wav`; other values → `ErrUnsupportedCapability`. `pcm` is chunked s16le 24 kHz mono streamed in real time; the adapter implements `StreamingSynthesizer` (`SynthesizeStream` streams PCM incrementally with odd-byte carry; `Close`/context cancel aborts the HTTP request and unblocks `Recv`; one-shot `Synthesize` also decodes `pcm` with a 64 MiB body limit and odd-length error). `wav` is one-shot RIFF decoded by `Synthesize` (rate from the header); `SynthesizeStream` wraps it as one chunk. Defaults: `instructions: "mita"`, `language: "ru"` (normalized to the lowercase primary subtag), `response_format: "pcm"`; `voice` is optional — empty by default and omitted from the request; when set it is a server-registered cloned voice name (request `Voice` → `Profile.Params.voice` → omitted; `instructions`, default `"mita"`, drives voice design/selection), and the provider exposes no voice list. Optional profile params: `speed` (number `0.25..4.0`, step `0.05`, no default = server default; request `SynthesizeRequest.Speed > 0` wins over the profile; `duration` overrides speed on the server), `seed`, `num_step` (`steps` is accepted as an alias; `num_step` takes precedence and `steps` is not sent), `guidance_scale`, `t_shift`, `denoise` (boolean, default `false`), `preprocess_prompt` (boolean, default `false`), `chunk_duration`, `chunk_threshold`, `duration` (seconds, must be in `(0, 300]`, otherwise `ErrInvalidRequest`). `denoise`/`preprocess_prompt` are plain two-state booleans (unset = `false`, no tri-state) and are always sent explicitly as `false`/`true` in the request. `speed` outside `[0.25, 4.0]` (when non-zero) → `ErrInvalidRequest` before any HTTP call. One-shot responses are capped at 64 MiB (`openai` TTS also 64 MiB; `openai` STT 1 MiB) with an explicit error naming the limit. Capabilities: `Streaming: true`, `Formats: ["pcm", "wav"]`, `SampleRates: [24000]`, `SoundTags` (the 13 tags; surfaced to the UI through `EngineDescriptor.capabilities.soundTags`). Contract — [engines.md](engines.md), [ADR-0011](../decisions/0011-streaming-tts.md).

### Decision model

```go
// Decision option keys used by decision models and the interruption arbiter.
const (
    DecisionKeyYield    = "yield"
    DecisionKeyContinue = "continue"
    DecisionKeyRetort   = "retort"
)

type DecisionQuestion struct {
    Key     string
    Prompt  string
    Options []string
}

type DecisionRequest struct {
    State    json.RawMessage // JSON object with the model state
    Question DecisionQuestion
}

type DecisionTokenUsage struct {
    PromptTokens       int
    CompletionTokens   int
    TotalTokens        int
    CachedPromptTokens int // subset of prompt; 0 = not reported
    CacheWriteTokens   int // 0 = not reported
    ReasoningTokens    int // subset of completion; 0 = not reported
}

// DecisionAnswerSnapshot is the parsed provider answer of one decision call.
// RawResponse is a copy of the raw 2xx response body; Answer stays nil when no
// body was read or JSON parsing failed.
type DecisionAnswerSnapshot struct {
    QuestionKey   string
    Choice        string
    Confidence    *float64
    Threshold     *float64
    Probabilities map[string]float64
    Refusal       string
    ResponseID    string
    Model         string
    Provider      string
    RawResponse   json.RawMessage
}

type DecisionResult struct {
    Key           string
    Choice        string
    Confidence    float64
    Probabilities map[string]float64
    Usage         *DecisionTokenUsage    // optional provider usage; nil = unknown
    Answer        *DecisionAnswerSnapshot // non-nil whenever a body was read and parsed (incl. partial/invalid answers reported with an error)
}

// DecisionModel answers one decision question per call. Implementations must
// be safe for concurrent calls after construction.
type DecisionModel interface {
    Decide(ctx context.Context, req DecisionRequest) (DecisionResult, error)
    Close() error
}

// ContextWindowReporter is an optional DecisionModel extension that reports
// the model's input context window in tokens.
type ContextWindowReporter interface {
    ContextWindowTokens() int
}

// DecisionModelFactory builds a decision model for a decision profile. The
// caller owns the instance and closes it after the call completes.
type DecisionModelFactory interface {
    Build(ctx context.Context, profileID engines.ProfileID) (DecisionModel, error)
}
```

The adapter is `adapters/decision/decisions` (engine id `decisions`, type `decision`): it speaks the TypeSafe Jev `POST {endpoint}/decisions` choice API (via RouterAI or compatible providers). Request: `{"model", "state", "questions": {"<question name>": {"type": "choice", "instructions": "<question prompt>", "criteria": {"<optionKey>": null, ...}}}}` — `questions` is an object keyed by question name (not an array), and a question object carries only `type`, `instructions` and `criteria` (no `key`/`question`/`options`; extra fields are rejected by the provider with 400). A choice question's `criteria` is an object mapping each option key to a description string or `null` (null is allowed when the option is self-explanatory; the adapter sends `null` descriptions for `yield`/`continue`/`retort`); the provider allows 2..255 option keys and the adapter validates at least two distinct non-empty options locally before the call. `Authorization: Bearer <secret>` only when the profile's secret is non-empty. Response: `{"answers": {"<question name>": {"type": "choice", "choice": "<optionKey>", "confidence": 0..1, "probabilities": {"<option>": p}}}, "usage"?: {"input_tokens", "output_tokens"}, "refusal"?, "id", "model", "provider"}` — `answers` is an object keyed by question name; the legacy array shape is rejected with `ErrInvalidDecisionResponse` (as are empty or null `answers`). `usage` is optional: parsed before semantic validation into `DecisionTokenUsage` — Jev `input_tokens`/`output_tokens` (prompt = input, completion = output, `TotalTokens = prompt + completion`) plus OpenAI/Anthropic/DeepSeek shapes normalized; returned in `DecisionResult.Usage` even alongside refusal/low-confidence/invalid-answer errors; missing, malformed, empty or all-null → `nil`. The documented Jev success response has no `refusal` field; the adapter still treats a non-empty `refusal` as `ErrDecisionRefused` when a provider sends one. `DecisionResult.Answer` carries the parsed answer snapshot (question key, choice, confidence, configured threshold, probabilities, refusal, `id`/`model`/`provider`, raw response body copy) and is non-nil whenever a response body was read and JSON-parsed — including partial answers, refusal, low confidence and invalid/unknown choices returned with an error; nil when no body was read or JSON parsing failed ([ADR-0020](../decisions/0020-per-message-statistics.md)). Response body limited to 64 KiB; 401/403 → `ErrProviderUnauthorized`, 429 → `ErrRateLimited`, 5xx/network/context → `ErrProviderUnavailable`, other non-2xx → `ErrInvalidRequest` (error snippet capped at 400 runes from a 4096-byte read, secret redacted before and after truncation via `internal/platform/httpx`); refusal → `ErrDecisionRefused`; missing/invalid answer → `ErrInvalidDecisionResponse`; `confidence < confidence_threshold` → `ErrDecisionLowConfidence`. `DecisionModel` implements the explicit optional `ContextWindowReporter` (`ContextWindowTokens() int`, compile-time asserted) returning the configured `context_window` (default 16384) for the arbiter budget; the arbiter type-asserts the interface and falls back to 16384 if unavailable or `<= 0`. Profile params: `confidence_threshold` (number `0..1`, default `0.5`, step `0.05`), `context_window` (integer `1024..131072`, default `16384`, step `1024`, validated by `ParamSpec`); `endpoint` and `model` are required. Request validation requires a non-empty key/prompt, at least two distinct non-empty options and a JSON-object `state` ([ADR-0010](../decisions/0010-decision-model-arbiter.md), [ADR-0012](../decisions/0012-decision-context-budget.md)).

### Usage reporting

```go
type UsageKind string // stt | tts | decision
type UsageOutcome string // ok | failed | cancelled

// SpeechUsageEntry is one metered STT or TTS call. MessageID is the user
// message for STT and the assistant reply for TTS; "" = unattributed.
type SpeechUsageEntry struct {
    Kind           UsageKind
    ConversationID string
    MessageID      string
    SessionID      string
    ProfileID      engines.ProfileID
    Outcome        UsageOutcome
    Duration       time.Duration // one-shot TTS / STT wall time
    TTFT           time.Duration // streaming TTS first audio / one-shot TTS duration
    TTFTKnown      bool
    AudioIn        time.Duration // STT input audio duration
    CharsIn        int           // TTS input runes
    AudioOut       time.Duration // TTS produced audio duration
}

// DecisionDetail is the applied interruption decision with the provider answer
// snapshot for one arbiter call. Fallback is "" only when the model decision
// was applied; otherwise it names the fallback reason.
type DecisionDetail struct {
    QuestionKey   string
    ModelChoice   string
    Confidence    *float64
    Threshold     *float64
    Probabilities map[string]float64
    Refusal       string
    ResponseID    string
    Model         string
    Provider      string
    Effective     string          // applied decision: yield|continue|retort
    Fallback      string          // "" | low_confidence | refused | invalid_response | provider_error | rate_limited | unauthorized | invalid_request | timeout | cancelled
    Response      json.RawMessage // raw provider response body
}

// DecisionUsageEntry is one metered decision-model (arbiter) call. MessageID
// is the interrupted assistant reply; "" = unattributed.
type DecisionUsageEntry struct {
    Kind           UsageKind
    ConversationID string
    MessageID      string
    SessionID      string
    ProfileID      engines.ProfileID
    Outcome        UsageOutcome
    Duration       time.Duration
    Tokens         DecisionTokenUsage
    TokensKnown    bool
    Detail         *DecisionDetail
}

// UsageRecorder appends voice-path engine usage to the metering ledger.
// A nil recorder is a no-op.
type UsageRecorder interface {
    RecordSpeechUsage(ctx context.Context, entry SpeechUsageEntry) error
    RecordDecisionUsage(ctx context.Context, entry DecisionUsageEntry) error
}
```

`voice/app.Dependencies.Usage` (or `WithUsageRecorder`) holds the recorder; nil disables recording. Calls are made off the loop in goroutines tracked by `Service.wg` with a detached 2 s context (warn-log on error; `Stop` waits for pending records). STT: one entry per transcription attempt including empty transcripts (`ok`) and failures; `ConversationID` is the session target captured at call start, `ProfileID` the resolved STT profile, `AudioIn` the segment duration. TTS: one entry per phrase; one-shot `Duration = TTFT` and `AudioOut` from the clip; streaming records `TTFT` = first non-empty audio chunk (playback-paced total duration is not stored as synthesis duration), `CharsIn` = phrase rune count, cancelled/failed outcomes keep observed data; `ConversationID` = `turn.conversationID` (origin reply's conversation). Decision: one entry per `arbiter.Decide` call with `DecisionProfileID`; tokens known only when the provider returned usage (parsed by `adapters/decision/decisions` before semantic validation and returned in `DecisionResult.Usage`/`ArbiterResult.Usage` even on refusal/low-confidence/invalid-response errors; an empty or all-null `usage` object counts as not reported). The bootstrap adapter maps entries to `usage/domain.Record`, resolving the profile model + price snapshot via `settings/app.GetProfile` + `engines.ParsePricing`; profile missing → unpriced ([ADR-0016](../decisions/0016-dialogue-statistics.md)). Per-message attribution ([ADR-0020](../decisions/0020-per-message-statistics.md)): TTS entries carry the assistant reply id; decision entries carry the interrupted assistant reply id (empty when no turn is active) and `Detail` built from `ArbiterResult.Answer` + the applied decision/fallback; STT entries are recorded immediately unattributed for failures, while a successful non-empty transcript's entry is held (`sttUsageHold`, released exactly once) and bound to the i-th `DialogueEvent.UserMessageIDs` entry on `DialogueStarted`; any drop/error/cancel/pending-queue overflow/`DisableMic`/`Stop`/aborted deferred send releases it unattributed.

### Active STT/TTS profiles

```go
var ErrNoActiveProfile = errors.New("voice: no active audio profile")

// ActiveAudioProfiles is declared by the consumer (voice); implemented by an adapter
// over settings/app in the composition root — voice does not import settings.
type ActiveAudioProfiles interface {
    ActiveSTTProfile(ctx context.Context) (engines.ProfileID, error)
    ActiveTTSProfile(ctx context.Context) (engines.ProfileID, error)
}
```

Semantics: an empty `ProfileID` = no engine selected → the implementation returns `ErrNoActiveProfile` (not an empty string with `nil`). Before a voice turn, `voice/app` gets the active `ProfileID`s through `ActiveAudioProfiles`, then calls `TranscriberFactory.Build(ctx, profileID)` / `SynthesizerFactory.Build(ctx, profileID)`; the factories assemble the engine strictly by the passed `ProfileID`. A profile change in settings applies to the next turn; on `ErrNoActiveProfile` the turn fails and the session returns to `listening` (or `idle` if mic is off).

### Audio preferences

```go
// AudioPreferences is declared by the consumer (voice); implemented by an adapter
// over settings/app in the composition root — voice does not import settings.
type AudioPreferences interface {
    BargeInEnabled(ctx context.Context) (bool, error) // barge-in during speaking (default false)
    PlaybackVolume(ctx context.Context) (float64, error) // startup volume [0,1]; live SetVolume wins
    TTSVoice(ctx context.Context) (string, error)       // "" = engine/profile default
    TTSPhraseLimitRunes(ctx context.Context) (int, error) // TTS phrase split soft limit in runes (default 120)
    NoiseSuppression(ctx context.Context) (NoiseSuppression, error) // preprocessor toggle + 0..40 dB ceiling
    AudioInputDevice(ctx context.Context) (string, error)  // opaque device ID; "" = system default
    AudioOutputDevice(ctx context.Context) (string, error) // opaque device ID; "" = system default
    ArbiterConfig(ctx context.Context) (ArbiterConfig, error) // settings snapshot per barge-in attempt
}
```

`AudioInputDevice` is read in `openCapture` (once per microphone open); `AudioOutputDevice` is read in `openPlaybackStream` (once per playback stream/reply). A preference read error logs a warning and uses the default (`""`); the bootstrap adapter `settingsAudioProfiles` maps both from `Settings.AudioInputDevice()`/`AudioOutputDevice()`.

`voice/app` reads `BargeInEnabled` before deciding whether frames during `speaking` are processed (barge-in) or dropped (half-duplex fallback); a change applies to the next frame/speech decision and resets VAD/segmenter when mic is on (it does not reset AEC). Initial volume: bootstrap reads `Settings.PlaybackVolume` from `settings/app` and passes it to `voice/app.Service` at construction (`AudioPreferences.PlaybackVolume` exposes the same setting value); `VoiceStatus.Volume` reflects the live in-memory volume, initialized from that startup value. After startup the live `SetVolume` value is authoritative (the UI persists `playbackVolume` via the debounced settings update, so a mid-debounce settings read must not overwrite the live volume); enabling the mic/opening a playback stream applies the current in-memory volume. `TTSVoice` is read once per turn when the synthesizer is built (not per `SynthesizeRequest`): the returned non-empty string is mapped to `SynthesizeRequest.Voice`; an empty value leaves `Voice` empty so the adapter uses the profile/engine default. `TTSPhraseLimitRunes` (mapped by bootstrap `settingsAudioProfiles` from `Settings.TTSPhraseLimitRunes()`) is read once per reply when `completeSend` creates the turn's `SentenceSplitter` (context bounded to 2 s), so a settings change applies from the next reply and an in-flight reply keeps its splitter; a read error or non-positive value logs a warning and falls back to `DefaultSentenceSplitterConfig()` (120). `WithSentenceSplitterConfig` is a static override that skips this read (tests/advanced use) ([ADR-0018](../decisions/0018-tts-phrase-limit.md)). `NoiseSuppression` (mapped by bootstrap `settingsAudioProfiles` from `Settings.NoiseSuppression()`/`NoiseSuppressionDb()`): `voice/app.newEchoStage` reads it once when the canceller is created (fallback `{Enabled: true, Db: 15}` with a warning on read error) and passes it as `EchoOptions.Suppression`; `captureEchoStage` then polls it every 10 echo frames (~100 ms) on the capture-reader goroutine, calls `EchoCanceller.SetNoiseSuppression` only when the enabled flag or dB changed, keeps the previous configuration on a read error (warning logged once until a successful read), stays quiet on context cancellation, is safe when disabled/closed/bypassed and adds no per-frame allocations. `ArbiterConfig` is read once when a barge-in capture starts (`arbiterProfileId`, `arbiterSystemPrompt`, `defaultModel.systemPrompt` as `MainSystemPrompt`, and the effective retort prompt: custom `arbiterRetortPrompt` or `arbiterdecision.DefaultRetortPrompt`); a settings change applies from the next barge-in attempt. The pending queue lives in `voice/app` and is cleared on `DisableMic` ([ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0010](../decisions/0010-decision-model-arbiter.md)). One `voice/app.Service` instance owns one voice session by design; future integrations (for example Discord per voice channel) create one Service instance per channel/session rather than sharing a session.

### Audio devices and microphone level monitor

```go
// AudioDevice is one local audio endpoint reported by AudioDeviceLister. ID is
// an opaque adapter-defined identifier; empty means the system default.
type AudioDevice struct {
    ID        string
    Name      string
    IsDefault bool
}

// AudioDevices lists available input (capture) and output (playback) devices.
type AudioDevices struct {
    Inputs  []AudioDevice
    Outputs []AudioDevice
}

// AudioDeviceLister enumerates local audio devices.
type AudioDeviceLister interface {
    ListAudioDevices(ctx context.Context) (AudioDevices, error)
}

var (
    ErrInvalidDevice     = errors.New("voice: invalid audio device")     // malformed/unknown adapter device ID
    ErrDeviceUnavailable = errors.New("voice: audio device unavailable") // device enumeration/open failed for an explicit device
)

// VoiceMicLevelEvent is an ephemeral microphone level sample: normalized level
// in [0,1] and an optional error message. Never buffered or spooled.
type VoiceMicLevelEvent struct {
    Level float64 `json:"level"`
    Error string  `json:"error,omitempty"`
}

// MicLevelSink receives ephemeral microphone level samples out of band (at the
// monitor tick rate); implementations may be called concurrently and must not
// call back into Service synchronously.
type MicLevelSink interface {
    VoiceMicLevel(event VoiceMicLevelEvent)
}
```

Semantics: `voice/app.Dependencies.AudioDevices` holds the lister (bootstrap passes the malgo adapter in cgo builds); nil makes `ListAudioDevices` fail with `ErrDeviceUnavailable`, and an `!cgo`/unavailable service returns `ErrUnavailable`. `voice/app.Service.ListAudioDevices(ctx)` runs off the command loop and needs no active session. The `malgo` adapter lists devices over its own `ma.InitContext` + `Context.Devices(Capture|Playback)` (hex ID from `DeviceID.String()`, `Name()`, `IsDefault != 0`), cleans the context up, and wraps init/`Devices` errors as `ErrDeviceUnavailable`; explicit device IDs are parsed with `ma.ParseDeviceID` (invalid → `ErrInvalidDevice`) and passed through `SubConfig.DeviceID` (pointer with `runtime.KeepAlive` after `ma.InitDevice`; explicit-device init failure wraps `ErrDeviceUnavailable` with the device ID).

The monitor is owned by `voice/app.Service` (`monitor.go`): `StartMicMonitor(ctx, deviceID)` (returns once the monitor is ready; a superseded start returns `ErrMonitorSuperseded`) and `StopMicMonitor(ctx)` (idempotent; emits a final `voice.micLevel {level: 0}`). When the mic is enabled (`capture != nil && session.MicEnabled()`) the monitor taps the active capture stream and reads the level computed from each downmixed frame **before AEC** (`captureLevelBits`, reset on capture change); otherwise it opens its own 16 kHz mono capture stream on `deviceID` (empty = system default) for its lifetime. Applying a microphone-on intent (`SetMicIntent`/`EnableMic`) hands an own-stream monitor over to tapping; turning the mic off (`SetMicIntent` with empty ID/`DisableMic`) reopens the monitor's own stream on its stored device; stale read errors are ignored via a run-identity check. Level mapping: RMS (`segmentLevel`, floor `1e-7`) → dBFS clamped to `[-60, 0]` → normalized `[0, 1]` (`(db + 60) / 60`) → smoothed per tick (attack `0.6` on rise, release `0.15` on fall). Ticker interval defaults to `100 ms` (`WithMicLevelInterval`, must be positive or `NewService` returns `ErrInvalidOption`). Events go to the optional `MicLevelSink` asserted from `WithEventSink` (`ui.VoiceEventSink` implements it; `nil` drops them), bypassing the event buffer, spool and replay queue; the Wails event is `voice.micLevel {level, error?}` (`VoiceMicLevelPayload`). An own-stream read error logs a warning, ends the monitor and emits `voice.micLevel` with `error` (`microphone is unavailable: <cause>`); context cancellation is quiet. Under `!cgo` the unavailable backend returns empty lists and `available=false` (`GetAudioDevices`), rejects `StartMicMonitor` with `ErrUnavailable` and accepts `StopMicMonitor` as a no-op.

### VAD

```go
type VoiceActivityDetector interface {
    // FrameSize — number of samples in one frame at 16 kHz (Silero: 512).
    FrameSize() int
    // ProcessFrame returns the speech probability [0,1] for the next frame.
    // Frames are fed sequentially; the internal state (context/state) is kept by the adapter.
    ProcessFrame(ctx context.Context, frame []float32) (speechProb float64, err error)
    Reset() error
    Close() error
}

// VoiceActivityDetectorFactory creates an independent detector with its own
// ONNX Runtime session and tensors for one VoiceSession. Sessions do not share
// detector state or a lock; only the ORT environment is process-wide.
type VoiceActivityDetectorFactory interface {
    New(ctx context.Context) (VoiceActivityDetector, error)
}
```

The port deliberately returns a probability rather than a "speech start/end" decision: thresholds, minimum duration and segment stitching are a domain/application rule, so they are tested without ONNX. Each `VoiceSession` calls `New(ctx)` once and owns the returned detector (`Close` on session stop); there is no shared singleton detector. `ort.SetSharedLibraryPath`/`ort.InitializeEnvironment` are called once in the composition root; the detector's `AdvancedSession` and `input`/`state`/`sr`/`output`/`stateN` tensors are per instance. The adapter package is built with the `cgo` build tag; in `!cgo` stubs the factory is not registered and `VoiceService` reports `available=false` (the project build/CI contract is CGO-only; `!cgo` is for compilation/unit tests only) ([ADR-0005](../decisions/0005-cgo-audio-build.md)). Silero details — [audio-pipeline.md](audio-pipeline.md).

### Echo cancellation

```go
// Echo cancellation works on mono 48 kHz audio in 10 ms frames.
const (
    EchoSampleRate   = 48000
    EchoFrameSize    = 480
    EchoRefActiveRMS = 1e-4 // reference frame RMS above which a frame counts as active playback (~-80 dBFS)
)

// RenderReference receives the playback samples that are sent to the device:
// post-volume, interleaved in the stream's negotiated PlaybackInfo format.
// It is called from the playback device callback and must be non-blocking,
// allocation-free and panic-free; the producer drops old samples rather than
// waiting, so the callback never stalls on a slow consumer.
type RenderReference interface {
    PushRender(samples []float32)
}

// NoiseSuppression is the user-facing preprocessor suppression preference:
// Enabled is the master switch (off bypasses denoise and residual echo
// suppression, leaving linear AEC active) and Db is the maximum suppression
// ceiling in dB (0..40).
type NoiseSuppression struct {
    Enabled bool
    Db      int
}

// EchoOptions configures one EchoCanceller.
type EchoOptions struct {
    // LatencyHint is the expected reference-to-mic delay (playback device
    // latency plus acoustic path) used as the starting alignment until
    // calibration measures the real lag. 0 = unknown.
    LatencyHint time.Duration
    // Suppression is the optional initial preprocessor suppression; nil uses
    // the factory's configured defaults.
    Suppression *NoiseSuppression
    // Evidence requests per-frame echo evidence from Process. False (the
    // production default) returns the zero evidence without computing it.
    Evidence bool
}

// EchoStats is the canceller's current alignment report for logging.
type EchoStats struct {
    Lag          time.Duration // latest measured reference-to-mic delay (hint until calibrated; may vary on re-checks)
    Shift        time.Duration // anchored reference delay applied before the adaptive filter (moves only on realignments)
    Correlation  float64       // normalized correlation of the latest accepted calibration (matching Lag)
    Calibrated   bool          // at least one correlation calibration succeeded
    Realignments int           // reference shift changes applied by calibration
}

// EchoEvidence is the per-frame echo evidence returned alongside Process.
// The zero value means "no evidence" and must never gate a frame. Supported
// separates an unsupported or stale measurement from a genuinely low
// Coherence: when Supported is false the caller must pass the frame. Fresh
// separates a newly measured rolling observation from a held value: a held
// Coherence may remain Supported but must never authorize a gate.
type EchoEvidence struct {
    RefActive      bool    // reference frame active (EchoRefActiveRMS), not underrun/stale silence
    Supported      bool    // Coherence from a complete continuous window under the current alignment and confirmed lag
    Fresh          bool    // Coherence was measured on this Process call (held values are not fresh)
    LagConfirmed   bool    // aligned echo delay is trusted for this frame (post-gap confirmation)
    Coherence      float64 // 0..1 energy-normalized correlation of cleaned output vs delayed raw reference
    CleanRMS       float64 // RMS level of the cleaned output frame
    WindowSamples  int     // configured evidence window (zero when evidence is disabled)
    IntervalFrames int     // configured update cadence (zero when evidence is disabled)
}

// EchoCanceller removes the far-end reference echo from microphone frames in
// place. mic and ref are mono 48 kHz slices of EchoFrameSize samples; Process
// writes the cleaned signal to mic and returns per-frame echo evidence. On a
// returned error the evidence is zero and the frame is unreliable: the caller
// may Reset and retry once, then bypass. Panics (frame length mismatch, Process
// after Close) are programmer errors and are not recovered by callers.
//
// One owner goroutine calls Process, Reset, Stats and Close; the type is not
// safe for concurrent use.
type EchoCanceller interface {
    Process(mic, ref []float32) (EchoEvidence, error)
    // InvalidateEvidence clears the rolling echo-evidence window and marks the
    // currently aligned lag untrusted (if calibration had completed) without
    // changing alignment, the adaptive filter or suppression.
    InvalidateEvidence()
    // Reset clears the adaptive filter and calibration history while keeping
    // the current alignment as the starting point and preserving the latest
    // noise suppression configuration.
    Reset()
    // SetNoiseSuppression applies the suppression preference live to the
    // preprocessor; it is a no-op when the engine has no preprocessor, and
    // subsequent Reset calls keep this configuration.
    SetNoiseSuppression(config NoiseSuppression)
    Stats() EchoStats
    // Close releases native resources; it is idempotent and Process panics
    // after Close.
    Close()
}

// EchoCancellerFactory creates one canceller per voice session; each has its
// own adaptive filter and alignment state.
type EchoCancellerFactory interface {
    New(ctx context.Context, opts EchoOptions) (EchoCanceller, error)
}
```

Semantics: `voice/app.Dependencies.Echo` is an optional `EchoCancellerFactory`; `nil` bypasses AEC and keeps the legacy capture path. Bootstrap `voice_cgo.go` passes `speexdsp.NewFactory()` (`adapters/aec/speexdsp`, See [ADR-0013](../decisions/0013-echo-cancellation.md)). One canceller is created per mic session on the capture-reader goroutine, which is the only caller of `Process`/`Reset`/`Stats`/`SetNoiseSuppression`/`Close`; the playback callback reaches only `RenderReference.PushRender` on the reference ring. With AEC active `voice/app` requests 48 kHz mono capture and runs the echo stage before 16 kHz resampling/framing; the reference ring is created per mic session, attached to `PlaybackRequest.Reference` in `openPlaybackStream` (nil when bypassed/inactive), and the reader is rebuilt on every newly published negotiated `PlaybackInfo` generation. A `Process` error is handled by the caller: restore the frame, `Reset` once per failing-frame episode (cleared after a successful frame), retry the same frame, then close and bypass on a persistent error; a factory error warns once and bypasses. `LatencyHint` is always 0 today (malgo exposes no device latency).

**Reference continuity** (`internal/audio/reference.go`): `ReferenceRing.ReadTracked(dst, align) (n int, skipped uint64)` reports samples skipped because the producer overwrote them (even when `dst` is filled); legacy `Read` delegates to it. `ReferenceReader.ReadWithStatus(dst) ReferenceReadStatus` returns `{UnderrunSamples, DroppedSamples, LookaheadSamples, Discontinuous}`; the first read, any partial underrun, a producer overwrite and a playback-format generation change are `Discontinuous`, while missing trailing resampler lookahead (`LookaheadSamples`, input the output does not depend on) is benign. The legacy `Read` path stays sample/resampler bit-exact and gaps never reset the resampler.

**Echo evidence and the Shadow-only gate** ([ADR-0019](../decisions/0019-echo-dominance-gate.md)): `EchoOptions.Evidence` opts in to per-frame evidence (false is the production default; the adapter allocates evidence buffers only when requested and returns zero evidence otherwise). `adapters/aec/speexdsp/evidence.go` computes rolling coherence of the cleaned output against the raw reference delayed by the measured lag (`refLag`) plus the preprocessor WOLA output delay (one 480-sample echo frame when `Preprocess` is attached), with defaults `WithEvidenceWindow(250 ms)` / `WithEvidenceInterval(10 ms)` (both 10–1000 ms developer options). `Supported` requires calibrated alignment, a complete continuous active-reference window and no reset/realignment/calibration change; `Fresh` is true only on frames that compute coherence; after a reference gap, lag confirmation needs at least a full aligner window plus max-lag search of post-gap processed samples (~1.3 s of processed audio, counted per processed frame rather than active-reference samples) and a read-only `anchorCorrelation` at the anchored lag passing the minimum correlation; it is retried per processed frame without resetting filter or shift, so it can take longer or never succeed; `third_party/speexdsp` C sources are untouched. `voice/app` configures the gate only via the developer option `WithEchoGate(EchoGateConfig{Mode: EchoGateShadow, ...})` on `NewService` (temporary edit in `internal/bootstrap/voice_cgo.go` for measurement; no env/config/settings/UI key): `EchoGateMode` is `EchoGateOff` (zero default) or `EchoGateShadow`; `EchoGateEnforce` is rejected with a validation error matching both `ErrInvalidEchoGateConfig` and `ErrEchoGateEnforceDisabled` via `errors.Is` (neither sentinel wraps the other); Shadow requires explicit `CoherenceThreshold` in `(0,1]` and `CoherenceReleaseThreshold` in `(0, threshold)` plus optional `SilenceFloorRMS`/`OnsetFrames`/`HoldFrames`. Shadow never mutates frames (`gated=false`, `gated_frames=0`); reference discontinuities/generation changes reset gate state and call `InvalidateEvidence()`. Debug logs: `voice: aec gate configured` once and `voice: aec gate` per 100 processed frames + final partial window are Shadow-only; `voice: aec levels` always includes `echo_coherence`/`echo_supported`/`echo_fresh`/`echo_lag_confirmed`/`echo_ref_active`/`gated`/`gate_engaged` (zero/false when Off, populated in Shadow). P3/P6 hardware measurement is pending, `bargeIn` stays default `false`.

Suppression semantics: `NoiseSuppression` is the only user-facing DSP control (Settings `noiseSuppression` bool default `true` and `noiseSuppressionDb` integer 0..40 dB default 15, validated by the Settings aggregate — `ErrInvalidNoiseSuppressionDb` out of range; legacy `settings.json` missing fields load as `true`/15 while explicit `false`/`0` are preserved; owner decision 24). `EchoOptions.Suppression` is the optional initial preference (nil uses the factory defaults, which are `Enabled: true, Db: 15`, i.e. tuned 15/40/15 ceilings). SpeexDSP mapping in `adapters/aec/speexdsp`: toggle off → `SPEEX_PREPROCESS_SET_DENOISE=0` (preprocessor suppression gains zeroed; linear AEC still runs); toggle on → `denoise=1`, `SPEEX_PREPROCESS_SET_NOISE_SUPPRESS = db` (maximum attenuation ceiling; Speex estimates background noise adaptively internally, so there is no separate Auto control), inactive residual echo `SPEEX_PREPROCESS_SET_ECHO_SUPPRESS = db + 25` dB and active/double-talk `SPEEX_PREPROCESS_SET_ECHO_SUPPRESS_ACTIVE = db`; db is clamped 0..40 at the adapter; disabled configs keep the mapped ceilings so re-enable restores them. The `third_party/speexdsp` Go binding's `Config.NoiseSuppressDB` sets the initial ctl, `Engine.SetSuppression(...)` updates the live ctls and stores the current suppression so `Reset` rebuilds the preprocessor with the latest values (`Engine.Suppression()` exposes it for tests; the `!cgo` stub stores/no-ops; upstream C is untouched). The adapter Factory defaults `NoiseSuppressDB=15` and still supports `WithNoiseSuppress`/`WithEchoSuppress`/`WithDenoise`/`WithPreprocess`; `New` applies a non-nil initial preference and `Canceller.SetNoiseSuppression` applies live (no-op without a preprocessor). `voice/app` wiring and polling are described under `AudioPreferences` above; toggling does not reset AEC. Details, alignment, tuning and limitations — [audio-pipeline.md](audio-pipeline.md).

### Interruption arbiter (optional)

```go
type ArbiterDecision string

const (
    ArbiterYield    ArbiterDecision = "yield"
    ArbiterContinue ArbiterDecision = "continue"
    ArbiterRetort   ArbiterDecision = "retort"
)

// ArbiterConfig is the settings snapshot used for one barge-in attempt.
type ArbiterConfig struct {
    DecisionProfileID    engines.ProfileID // "" = no arbiter
    DecisionInstructions string            // "" = built-in decision prompt
    MainSystemPrompt     string            // main LLM system prompt for state
    RetortPrompt         string            // effective retort directive (custom or built-in)
}

// RetortPrompt is the fixed transient directive for retort replies: it is
// appended to the main system prompt for that reply only and never persisted.
const RetortPrompt = `The user interrupted you while you were speaking. Respond in character with a short, emotional, annoyed or cheeky comeback that fits the conversation context.`

type ArbiterInput struct {
    Context      string // recent dialogue context (formatted)
    CurrentReply string // what Lily is generating/saying (partial or full text)
    UserPhrase   string // recognized user speech during speaking
}

type ArbiterResult struct {
    Decision ArbiterDecision
    Usage    *DecisionTokenUsage     // optional provider usage; nil = unknown; propagated with decision errors
    Answer   *DecisionAnswerSnapshot // model response snapshot; propagated through all returns incl. errors; nil when no body was read
}

// InterruptionArbiter is declared by the consumer (voice); implemented by
// adapters/arbiter/decision over a DecisionModelFactory in the composition root.
// A nil arbiter means no arbiter → immediate yield on any speech during speaking.
type InterruptionArbiter interface {
    Decide(ctx context.Context, cfg ArbiterConfig, in ArbiterInput) (ArbiterResult, error)
}
```

Semantics: the arbiter is optional — `arbiterProfileId` in `settings.json` references a `decision` profile from the profile catalog ([ADR-0009](../decisions/0009-profiles-and-secrets.md)); empty means no arbiter (immediate yield). `voice/app` snapshots `ArbiterConfig` at barge-in start and calls `Decide` under the outer timeout `defaultArbiterTimeout = 3 s` (`WithArbiterTimeout`); the adapter has a 1200 ms decision-stage timeout (`DefaultDecisionTimeout`, `WithDecisionTimeout`) inside it. The adapter (`adapters/arbiter/decision`) builds a `DecisionModel` through `DecisionModelFactory` per decision and closes it afterwards; the state is a JSON object `{systemPrompt?, context?, currentReply?, userPhrase}` with `systemPrompt` = the main model's system prompt and `omitempty` (not sent when empty; the main LLM has no default system prompt), trimmed to the model's context window by the arbiter budget ([ADR-0012](../decisions/0012-decision-context-budget.md)): fallback window 16384 tokens when the model does not implement `ContextWindowReporter` or reports `<= 0`; reserves 256 output + 128 request tokens; estimate `ceil(runes/2)`; `usableTokens = window − 256 − 128 − estimate(instructions)`; shares `systemPrompt 15%`, `context 35%`, `currentReply 25%`, `userPhrase 25%`; leftover water-fill `userPhrase → currentReply → context → systemPrompt`; `userPhrase`/`systemPrompt` keep head, `currentReply` keeps tail, `context` keeps tail by dropping whole oldest lines (rune-tail of the newest line if it alone exceeds the budget); `usableTokens <= 0` → error wrapping `ErrInvalidConfig` (fallback to `yield`). The question is `key: "interruption_decision"`, `type: "choice"`, `question` = `DecisionInstructions` or `DefaultSystemPrompt`, `options: ["yield","continue","retort"]`. Outcome semantics ([ADR-0010](../decisions/0010-decision-model-arbiter.md)): `yield` cancels playback/TTS and the current generation and sends pending phrases plus the current phrase as one batch of separate user messages (ordinary reply, no instruction); `continue` keeps generation/playback and queues the phrase, flushing all pending phrases as one batch when the reply finishes naturally; `retort` behaves like `yield` plus the transient retort directive (`ArbiterConfig.RetortPrompt`, fallback `ports.RetortPrompt`) appended to the main LLM system prompt for that reply, which is an ordinary assistant message. Any decision error, timeout, low confidence, refusal or invalid response is treated as `yield`, and `ArbiterResult.Answer` is propagated through all arbiter returns including errors; invalid-response conditions wrap `voiceports.ErrInvalidDecisionResponse` (alongside the arbiter's own `ErrInvalidResponse`) so `voice/app` classifies the fallback reason (`cancelled` → `timeout` → `low_confidence` → `refused` → `invalid_response` → `rate_limited` → `unauthorized` → `invalid_request` → `provider_error`). Legacy `emotion`/`style`/`retort` fields were removed from the result and from the `voice.interruption` event payload (the payload is unchanged by ADR-0020). Details — [audio-pipeline.md](audio-pipeline.md).

### Audio I/O

```go
type CaptureRequest struct {
    SampleRate int    // desired rate (e.g. the device's native one); 0 = 16000
    Channels   int    // desired channel count; 1 = mono
    DeviceID   string // adapter device ID; "" = system default
}

type CaptureInfo struct {
    SampleRate int
    Channels   int
}

type AudioFrame struct {
    Samples    []float32 // interleaved when Channels > 1; owned by the caller only until the next Read or Close
    SampleRate int
    Channels   int
}

type CaptureStream interface {
    Info() CaptureInfo // actual device configuration
    // Read blocks until the next frame; Close unblocks Read. The returned
    // frame's Samples is valid only until the next Read or Close (adapters may
    // recycle the backing array). Read is single-consumer; concurrent Read
    // calls on the same stream are not supported.
    Read(ctx context.Context) (AudioFrame, error)
    Close() error
}

type AudioInput interface {
    OpenCapture(ctx context.Context, req CaptureRequest) (CaptureStream, error)
}

// PlaybackRequest is the desired playback format. An adapter may negotiate a
// different actual format, reported by PlaybackStream.Info.
type PlaybackRequest struct {
    SampleRate int
    Channels   int
    // DeviceID is the adapter device ID; "" = system default.
    DeviceID string
    // Reference, when non-nil, receives the post-volume interleaved samples
    // actually sent to the device (echo reference tap).
    Reference RenderReference
}

// PlaybackInfo is the actual format of a PlaybackStream: Write accepts
// interleaved float32 samples at this sample rate and channel count.
type PlaybackInfo struct {
    SampleRate int
    Channels   int
}

type PlaybackStream interface {
    // Info returns the negotiated format in which Write accepts samples.
    // Write must always receive interleaved float32 samples in this format.
    Info() PlaybackInfo
    // Write blocks when the buffer overflows (backpressure) while the queue is playing.
    // Write must not retain samples past its return; callers may reuse the slice.
    Write(ctx context.Context, samples []float32) error
    // SetVolume sets the volume [0,1]; applied to subsequent and already buffered samples
    // at the adapter's discretion. Volume control is part of the MVP voice UX.
    SetVolume(volume float64) error
    // Drain waits until the written buffer has finished playing.
    Drain(ctx context.Context) error
    Close() error
}

type AudioOutput interface {
    OpenPlayback(ctx context.Context, req PlaybackRequest) (PlaybackStream, error)
}
```

The pipeline converts rate/channels itself: `voice/app` requests capture with `{SampleRate: 48000, Channels: 1, DeviceID}` when an echo canceller factory is configured and with a zero `CaptureRequest{DeviceID}` otherwise (the `malgo` adapter defaults to 16 kHz mono, shared mode), reads the negotiated format from `CaptureStream.Info()`, and downmixes/resamples in `internal/audio` from that `Info()` value (AEC runs at 48 kHz before the 16 kHz resample/framer). `CaptureStream.Read` is single-consumer; the returned `AudioFrame.Samples` belongs to the caller only until the next `Read` or `Close`, after which the adapter may recycle it (callers finish consuming or copy before calling `Read` again). For playback, `PlaybackRequest` is only the **desired** format: `voice/app` requests **48 kHz / 2 channels** by default (`WithPlaybackFormat` overrides the request in bootstrap/tests); the adapter negotiates the actual device format and reports it from `PlaybackStream.Info()` (`malgo` takes `dev.SampleRate()`/`dev.PlaybackChannels()`, falling back to the requested values when the device reports zero, and sizes/validates its queue by the actual format). `PlaybackRequest.Reference` is an optional `RenderReference` tap: the malgo playback callback pushes the post-volume, post-zero-pad interleaved samples actually sent to the device after `queue.read(dst)`; the callback contract is non-blocking, allocation-free and panic-free (the `audio.ReferenceRing` producer drops old samples instead of waiting). `PlaybackStream.Write` must not retain the passed samples after it returns; callers may reuse the slice. After `OpenPlayback`, `voice/app` reads and validates `Info()` (rate `8000..384000`, channels `>= 1`) and converts every mono `AudioClip` with `audio.ToPlayback` to the negotiated format before `PlaybackStream.Write`; streamed mono chunks are converted incrementally with `audio.PlaybackConverter` (streaming resampler + upmix per phrase, `Flush` emits the resampler tail at EOF) and written chunk by chunk. Device selection: `DeviceID` comes from `AudioPreferences.AudioInputDevice` (read in `openCapture`; an open error propagates — no fallback to another microphone) or `AudioPreferences.AudioOutputDevice` (read in `openPlaybackStream`; when non-empty and the open fails with `ErrInvalidDevice`/`ErrDeviceUnavailable`, one retry with `DeviceID: ""` and a warning `voice: playback device unavailable, falling back to default`). A capture `Read` error after the mic is on fails the read loop and calls `disableMic("microphone is unavailable: <cause>")`: the mic is turned off and the final `voice.state` carries the error. See [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md), [ADR-0011](../decisions/0011-streaming-tts.md), [ADR-0013](../decisions/0013-echo-cancellation.md), [ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md).

Microphone semantics: the capture stream is opened by a microphone-on intent (`SetMicIntent` with a conversation ID, or `EnableMic(conversationID)`) and closed by a microphone-off intent (`SetMicIntent` with empty ID, or `DisableMic()`) (once while the mic is enabled, not per turn), always in shared mode (malgo/miniaudio WASAPI; exclusive mode is never requested, so other applications can still use the microphone). While mic is off capture is closed and voice barge-in is impossible; turning the mic off does not cancel the current LLM reply, TTS or playback. With AEC active (always in cgo builds while the mic is on) Lily's own voice is cancelled from the capture before VAD; AEC is independent of the state machine and of `bargeIn`; the noise suppression toggle and dB ceiling adjust the preprocessor live without resetting the canceller. Frames are processed only in `listening`/`capturing` — and in `speaking` only when the `bargeIn` setting is enabled — otherwise they are discarded. `speaking` with `bargeIn=false` (default until the manual hardware smoke gate) is the half-duplex fallback. VAD and segmenter are `Reset` when returning to `listening` and when toggling `bargeIn`; the audio device adapter does not know the state machine, `voice/app` decides whether a frame is processed or dropped. Details — [ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0013](../decisions/0013-echo-cancellation.md).

### Voice service API (UI boundary)

The UI controls the microphone, volume, audio devices and the microphone level monitor only through `internal/ui`'s thin `VoiceService` wrapper over `voice/app.Service` (linear AEC is always on with no off switch; `bargeIn` is the hands-free barge-in toggle, default `false` until the hardware smoke gate; noise suppression toggle + 0–40 dB level are Settings fields applied live by `voice/app` polling):

```go
// voice/app public API (shape is the reference for internal/ui)
type VoiceStatus struct {
    State      domain.VoiceState // idle/listening/capturing/transcribing/arbitrating/thinking/speaking
    Available  bool              // false in !cgo stubs (not a supported build contract; server mode out of scope)
    MicEnabled bool              // microphone (capture/VAD) is on
    Volume     float64           // playback volume [0,1]
}

func (s *Service) SetMicIntent(ctx context.Context, sequence int64, conversationID string) (bool, error) // UI path; empty ID = Off
func (s *Service) EnableMic(ctx context.Context, conversationID string) error   // retained app API (not bound to Wails)
func (s *Service) DisableMic(ctx context.Context) error                        // retained app API (not bound to Wails)
func (s *Service) GetVoiceStatus() VoiceStatus
func (s *Service) SetVolume(volume float64)
func (s *Service) ListAudioDevices(ctx context.Context) (ports.AudioDevices, error)
func (s *Service) StartMicMonitor(ctx context.Context, deviceID string) error
func (s *Service) StopMicMonitor(ctx context.Context) error

// Wails events (camelCase payloads from internal/ui)
// voice.state        { state, sessionId, conversationId, micEnabled, error? }
// voice.transcript   { conversationId, text }
// voice.interruption { sessionId, conversationId, decision, transcript }
// voice.micLevel     { level, error? }   // ephemeral level sample; never buffered or spooled
// conversation.created { conversationId, title }  // emitted by the create_conversation app tool
// reply.delta / reply.done / reply.failed / reply.cancelled — emitted for voice turns too, with the same payloads as ChatService
```

`ui.VoiceService` wraps these calls: `SetMicIntent(sequence, conversationID) (bool, error)` delegates to `voice/app.Service.SetMicIntent` and wraps errors as `ui: set mic intent: %w` (the boolean is passed through: `true` applied, `false` stale/superseded without error); `GetAudioDevices()` returns `AudioDevices{available, inputs, outputs}` with `AudioDevice{id, name, isDefault}` (when voice is unavailable: `available=false` with empty non-nil lists and no error); `StartMicMonitor(deviceID)` treats `voice/app.ErrMonitorSuperseded` as success and wraps other errors as `ui: start mic monitor: %w`; `StopMicMonitor()` wraps errors as `ui: stop mic monitor: %w`. `ui.VoiceEventSink` implements both `voice/app.EventSink` and `voice/app.MicLevelSink`, mapping `VoiceMicLevelEvent` to the Wails event `voice.micLevel` (`VoiceMicLevelPayload{level, error?}`; payload DTO in `internal/ui/dto.go`).

Internally `voice/app` delegates presentation event queue/spool policy to `eventBuffer` (`event_buffer.go`) and enable/capture lifecycle to `capture.go` (`enableState`/`capturePipeline`); `Service` (`service.go`) keeps the public API and command loop. Behavior and ports are unchanged. `voice/app.Service` publishes presentation events through `voice/app.EventSink` (`VoiceState`, `VoiceTranscript`, `VoiceConversationCreated`, `VoiceInterruption`, `VoiceReplyDelta`, `VoiceReplyDone`, `VoiceReplyFailed`, `VoiceReplyCancelled`; the `VoiceReply*` types are the internal UI-bridge contract, not domain events; `VoiceConversationCreated` is emitted for the `create_conversation` tool and mapped by `VoiceEventSink` to the same `conversation.created` event as `ChatService`). `internal/ui.VoiceEventSink` maps them to the Wails events above and to the `reply.*` events, reusing the `ChatService` payload DTOs (`conversationId`, `messageId`, plus `delta`/`text`/`error`). Events are delivered asynchronously through a bounded queue: memory holds the oldest FIFO prefix of up to 256 events, the tail spills to SQLite (`voice/ports.EventSpool`, up to 768 records, total cap 1024), and a panicking sink is isolated and logged. A new non-priority event over the cap is dropped; priority events (`VoiceStateEvent` and terminal reply events `VoiceReplyDone`/`Failed`/`Cancelled`) evict the oldest non-priority event (memory first, then spool, otherwise the oldest event overall), preserving FIFO order. With a `nil` spool the old memory-only fallback applies (256 events; the oldest `voice.state` is dropped first when full, otherwise the oldest event). Spool calls run with a 2 s timeout, errors/drops are warned with throttling (first and every 100th); the spool is cleared once at startup before the voice service is created (a failure is a warning). See [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md) and the EventSpool section below.

- `SetMicIntent(sequence, conversationID)` — the Wails UI path for microphone on/off/switch (sequence is a positive ordering token; `sequence <= 0` → `ErrInvalidMicSequence`). An empty `conversationID` is microphone off; any non-empty ID is microphone on for that conversation (must exist: whitespace-only → `ErrInvalidConversationID`, unavailable voice → `ErrUnavailable`, unknown ID → wrapped `ErrDialogueNotFound`, checked via `Dialogue.Messages(ctx, id, 0)`; capture open errors propagate). Ordering: the highest sequence accepted on the command loop wins; older, reused or out-of-order sequences return `(false, nil)` without affecting the mic. Accepting a newer sequence fences every earlier validation and cancels a pending capture open before any slow validation or device work runs, and the loop fences again before applying the enable, so a superseded enable returns `(false, nil)` (`ErrEnableSuperseded` is mapped to `false`, not surfaced). A newer intent keeps the fence even when it later fails validation or capture open. Validation and capture open run off the command loop, so other commands are not blocked while the device opens. It returns `(true, nil)` only when the intent was applied. Microphone on opens capture/VAD (shared mode), sets `micEnabled=true`, and starts/reuses the voice session (`idle → listening` if idle); if mic is enabled while Lily is `thinking`/`speaking`, the state is unchanged and capture is active for barge-in when `bargeIn=true`. It does not cancel an already running reply/playback. Voice turns go into the target conversation as ordinary messages via `voice/ports.Dialogue` (adapter → `conversation/app`); the UI stays on the chat screen and consumes the usual `reply.*` events (emitted for voice turns as well). Enabling while mic is already enabled: the same `conversationID` is an idempotent no-op (`true`); a different `conversationID` switches the session target (the in-flight reply stays in the origin conversation and is not cancelled, an in-flight capture/STT/arbiter attempt is not cancelled, the pending utterance queue is cleared, VAD/segmenter are `Reset`, and `voice.state` is emitted with the new `conversationId`; subsequent turns use the new conversation). `EnableMic(conversationID)` remains as the app-level wrapper (existing app tests/internal callers; not bound to Wails); it performs the same validation and open flow and returns `voice/app.ErrEnableSuperseded` when a concurrent open is superseded (while stopping, `ErrStopped` wins). `voice.state`/`voice.transcript` events carry the target `conversationId`.
- Microphone off (empty `conversationID` intent) — applied synchronously on the command loop, returns `(true, nil)` when accepted (even if already off; stopping → `ErrStopped`): closes capture, sets `micEnabled=false`, cancels an in-flight not-yet-sent capture/transcription (and an in-flight barge-in capture/arbitration attempt) and clears the pending utterance queue. It never cancels the current LLM reply, TTS or playback and does not end the voice session: an active `thinking`/`speaking` turn continues, a barge-in `capturing`/`transcribing`/`arbitrating` capture/arbitration is cancelled and returns to `speaking` (Lily continues; the phrase is discarded), a normal `capturing`/`transcribing` goes to `idle`, `listening` goes to `idle`, and the session moves to `idle` when no turn/playback remains. Barge-in is impossible while mic is off. `DisableMic()` remains as the app-level wrapper (not bound to Wails). `Stop()` remains only as app-shutdown/hard teardown, not bound to the mic button.
- `GetVoiceStatus()` — state, availability, mic flag and volume; in an unsupported `!cgo` compilation (build/CI contract is CGO-only; server mode out of scope) `available=false`, a microphone-on `SetMicIntent` returns an error and empty-ID Off is accepted as applied (the UI hides/disables voice controls from this flag, not from a build flag). `Volume` is the live authoritative volume of `voice/app`; at construction the service reads the initial value through `AudioPreferences.PlaybackVolume` (an adapter over `settings/app`; the unavailable backend stub gets the same value via `readPlaybackVolume` in bootstrap; tests may pass `WithInitialVolume`), `SetVolume(v)` updates it live and applies it to the open `PlaybackStream`, and new playback streams use the current in-memory value rather than re-reading a possibly stale (debounced) setting.
- `SetVolume(v)` — applies the playback volume `[0,1]` immediately (`PlaybackStream.SetVolume`); the value is also persisted in settings via the debounced settings update (see [frontend.md](../standards/frontend.md), [domain-model.md](domain-model.md)).
- `voice.state` is emitted on every state change, mic toggle and conversation switch (`conversationId`); `voice.transcript` carries the recognized user text that was sent to the chat (mic on only) with its conversation; `voice.interruption` is emitted when a barge-in decision is made with payload `{sessionId, conversationId, decision: yield|continue|retort, transcript}` (legacy `emotion`/`style`/`retort` fields are removed from the payload and DTO); `conversation.created` comes from the `create_conversation` app tool ([ADR-0006](../decisions/0006-app-tools.md)) and the UI selects the new conversation. A contract test (`internal/voice/app/event_contract_test.go`) parses `internal/ui/dto.go` and asserts that event kinds and payload JSON field sets match the voice event structs. When a tool creates a conversation during a voice turn, `voice/app` switches the session target to the new `conversationId` and emits `voice.state` with it; the current reply finishes in the origin conversation. All of these are presentation events from `internal/ui`/app, not domain events. Voice turns emit `reply.delta` per reply delta, `reply.done` when the reply stream completes, `reply.failed` on a reply/empty-reply failure (also when a playback failure happens before the stream's terminal event) and `reply.cancelled` when an interrupted reply is cancelled; a retort reply uses the same ordinary `reply.*` stream (no special retort `done`). The reply terminal is tied to the LLM stream, so a TTS/playback error after `reply.done` is reported only via the `voice.state` error.

`voice/app.Service` gives the UI control of the voice UX: sequenced microphone on/off/switch intents (`SetMicIntent`; `EnableMic`/`DisableMic` retained as app-level wrappers), volume (`SetVolume`), barge-in decisions (`voice.interruption`), and the `VoiceSession` state stream (details — [audio-pipeline.md](audio-pipeline.md)). Wake-word remains a future separate trigger on top of `AudioInput`; streaming TTS is implemented as the optional `StreamingSynthesizer` extension, while streaming STT (`StreamingTranscriber`) is future and does not change the current ports.

### Event spool

```go
// EventRecord is one serialized voice event stored in the spool. Priority
// records are protected from eviction while non-priority records remain.
type EventRecord struct {
    Priority bool
    Payload  []byte
}

// EventSpool is a thread-safe persistent FIFO of serialized voice events.
type EventSpool interface {
    Push(ctx context.Context, record EventRecord) error
    Pop(ctx context.Context) (record EventRecord, ok bool, err error)
    Len(ctx context.Context) (int, error)
    // EvictOldestNonPriority removes the oldest non-priority record.
    EvictOldestNonPriority(ctx context.Context) (bool, error)
    Clear(ctx context.Context) error
}
```

The payload is a JSON envelope `{"v":1,"kind":"...","data":{...}}` covering the 8 event types (`voice.state`, `voice.transcript`, `conversation.created`, `voice.interruption`, `reply.delta`, `reply.done`, `reply.failed`, `reply.cancelled`); unknown versions/kinds or missing data are rejected on decode and the record is dropped with a warning. `voice.micLevel` is ephemeral and never enters this spool (it goes through `MicLevelSink` only). The SQLite adapter is `adapters/persistence/sqlite` (`event_spool.go`, migration `00002_voice_event_spool.sql`, table `voice_event_spool(seq, priority, payload)` — [persistence.md](persistence.md)); policy and limits are in [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md).

## `settings/ports` — settings, profiles and secrets

```go
package ports

import (
    "context"
    "errors"

    "github.com/lynvael/Lily/internal/engines"
    "github.com/lynvael/Lily/internal/settings/domain"
)

type SettingsStore interface {
    Load(ctx context.Context) (domain.Settings, error)
    Save(ctx context.Context, s domain.Settings) error
}

type ProfileStore interface {
    Load(ctx context.Context) (domain.ProfileCatalog, error)
    Save(ctx context.Context, c domain.ProfileCatalog) error
}

type EngineCatalog interface {
    List(ctx context.Context, kind engines.EngineType) ([]engines.Descriptor, error)
    ValidateProfile(ctx context.Context, p engines.Profile) error
}

type SecretSource string
const (
    SecretSourceNone    SecretSource = "none"
    SecretSourceEnv     SecretSource = "env"
    SecretSourceKeyring SecretSource = "keyring"
    SecretSourceDotEnv  SecretSource = "dotenv"
)

type SecretStatus struct {
    Ref              string
    HasSecret        bool
    Source           SecretSource
    KeyringStored    bool
    KeyringAvailable bool
}

type SecretStore interface {
    Status(ctx context.Context, ref string) (SecretStatus, error)
    KeyringAvailable(ctx context.Context) bool
    Set(ctx context.Context, ref, value string) error
    Delete(ctx context.Context, ref string) error
}

var (
    ErrSecretStoreUnavailable = errors.New("settings: secret store unavailable")
    ErrEmptySecret            = errors.New("settings: empty secret value")
    ErrSecretTooLarge         = errors.New("settings: secret too large")
)
```

`SettingsStore` (`settings.json`) and `ProfileStore` (`profiles.json` v1, `{"version":1,"profiles":[...]}`) are implemented by `adapters/settings/file` with atomic writes (temp file + rename). `ProfileStore.Load` returns an empty catalog when the file is missing and rejects invalid JSON, missing/unsupported version, duplicate keys, derived-secret-reference collisions and invalid profiles; a legacy `secret_ref` field in an older file is ignored on load and is not written on Save; `Save` writes sorted by type then id without `secret_ref`. `EngineCatalog` is implemented in bootstrap by `engineCatalog` over the four registries (`List` and `ValidateProfile` via `Registry.ValidateProfile`, which checks type, registered engine, `ParamSpec` params and the adapter validator). `SecretStore` is adapted from `platform/secrets.Store` in bootstrap; `Status` returns no value; `KeyringAvailable` probes the keyring (`true` on a reachable backend; unavailable/nil/error → `false`); `Set`/`Delete` touch only the keyring and map unavailable/empty/too-large errors. `settings/app.Service` validates profile create/update through `EngineCatalog`, rejects deleting a profile referenced by settings (`*ProfileInUseError`, `ErrProfileInUse`), and on a successful delete best-effort removes the profile's derived keyring secret (`SecretRefFor(kind, id)`, detached 2 s timeout, warning on failure; skipped when in use or when validation/save fails). `KeyringAvailable` on the service delegates to the secret store (nil store → `false`) and is exposed to the UI. The service also clears missing profile references on `Load` with warnings.

`Load` returns defaults when no settings file exists (the adapter creates `NewSettings`, which materializes `DefaultGenerationParams`; `RestoreSettings` materializes defaults for an empty `LLMProfile` with zero params and validates custom params/prompts, `playbackVolume`, `ttsVoice`, `noiseSuppressionDb` 0..40, `ttsPhraseLimitRunes` 20..1000 and the opaque audio device IDs (trimmed, ≤256 runes; longer → `ErrInvalidAudioDevice`)). Legacy settings files missing `noiseSuppression`/`noiseSuppressionDb` load as `true`/15 (pointer DTO fields), missing `ttsPhraseLimitRunes` loads as 120, and missing `audioInputDevice`/`audioOutputDevice` load as `""`, while explicit `false`/`0` are preserved; values outside 0..40 fail with `ErrInvalidNoiseSuppressionDb`, values outside 20..1000 fail with `ErrInvalidTTSPhraseLimitRunes` (explicit out-of-range fails load, no silent clamp). There is no `ErrSettingsNotFound` sentinel. `SettingsService` exposes `noiseSuppression`/`noiseSuppressionDb`, `ttsPhraseLimitRunes`, `audioInputDevice`/`audioOutputDevice` in the DTO and the immediate methods `UpdateNoiseSuppression(enabled)`, `UpdateNoiseSuppressionDb(db)`, `UpdateTTSPhraseLimitRunes(runes)`, `SelectAudioInputDevice(id)`, `SelectAudioOutputDevice(id)` alongside the other settings methods (no server-side debounce; the frontend debounces all settings edits by 300 ms). Engine profiles are **not** read by `platform/config` anymore: `config.json` is scalar only (`dbPath`, `logLevel`), legacy keys are ignored ([ADR-0009](../decisions/0009-profiles-and-secrets.md)). Partial default-model updates use `settings/app.DefaultModelPatch` / `GenerationParamsPatch` (`UpdateDefaultModelPatch`): the merge starts from `conversation/domain.DefaultGenerationParams()`, a nil field takes the default, an explicit zero is preserved, and an explicit empty `Stop: []string{}` overrides the default; `ui.SettingsService` only maps its DTO to that patch, the domain defaults and merge live in `settings/app`. Settings methods are immediate on the backend (no server-side debounce): the frontend debounces all settings edits by 300 ms before calling `SettingsService` (see [frontend.md](../standards/frontend.md)); volume is applied to playback immediately via `VoiceService.SetVolume` while `playbackVolume` is persisted through the same debounced settings update; noise suppression is applied live by the AEC capture-reader poll (~100 ms). Profiles are saved immediately by `ProfilesService` (no debounce).

## `usage/ports` — metering ledger

```go
package ports

import "github.com/lynvael/Lily/internal/usage/domain"

type UsageRepository interface {
    Append(ctx context.Context, records []domain.Record) error
    ListByConversation(ctx context.Context, conversationID string) ([]domain.Record, error)
}
```

Implemented by `adapters/persistence/sqlite.UsageRepository` (table `usage_records`; schema and semantics — [persistence.md](persistence.md)). `Append` inserts a batch in one immediate transaction (no-op for an empty slice; rows are never updated); `ListByConversation` runs in a read-only transaction and returns records ordered by `occurred_at, id` (always a non-nil slice). Invalid/unknown enum values, bad `tokens_known`, inconsistent `total_tokens`, bad pricing JSON or invalid records wrap `sqlite.ErrCorruptData`; context cancellation propagates `ctx.Err()`. The repository has no sentinel not-found (an empty result is valid). `usage/app.Service` (`Record(ctx, []domain.Record)` validates/costs records, assigning `use_<uuidv7>` IDs and `OccurredAt` when empty and calling `Append` in one batch; `DialogueSummary(ctx, conversationID)` → `domain.Summarize`; `MessageCosts(ctx, conversationID)` → `domain.MessageCosts`; `MessageUsagesForConversation(ctx, conversationID, knownMessageIDs)` → `domain.MessageUsagesForConversation` (per-message report grouped by `message_id` and `(kind, profileId, model)`, tool records excluded, empty/unknown message ids folded into `Unattributed`; `MessageUsageReport`/`MessageUsage`/`MessageKindUsage`/`DecisionCall` in `usage/domain`, same aggregation math as `Summarize`); `WithClock` option) is consumed by the bootstrap recorder adapter and by `ui.UsageService`/`ui.ChatService`. Ledger `Record` gains `Detail *DecisionDetail` (only valid on `kind=decision`; effective/fallback enum, finite numbers, valid JSON response; values stored verbatim) ([ADR-0020](../decisions/0020-per-message-statistics.md)).

## `integrations/ports` — channel bindings (planned)

This port and its domain are planned, not implemented: `internal/integrations` and `adapters/integrations` do not exist yet, and `adapters/persistence/sqlite` has no `ChannelBindingRepository` (the `channel_bindings` table exists in migration `00001_init.sql` only).

```go
package ports

import (
    "context"

    "github.com/lynvael/Lily/internal/integrations/domain"
)

type ChannelBindingRepository interface {
    GetByRef(ctx context.Context, channel domain.ChannelKind, externalRef string) (*domain.ChannelBinding, error)
    Save(ctx context.Context, b *domain.ChannelBinding) error
    Delete(ctx context.Context, id domain.BindingID) error
    ListByChannel(ctx context.Context, channel domain.ChannelKind) ([]domain.ChannelBinding, error)
}

var (
    ErrBindingNotFound = errors.New("binding not found")
    ErrBindingExists   = errors.New("channel binding already exists")
)
```

When implemented, the plan is `adapters/persistence/sqlite` (the same DB as conversations; the `(channel, external_ref)` uniqueness — [persistence.md](persistence.md)). The channel's outgoing transport (Discord, future OpenCode tool) would be declared in `integrations/ports` as needed (for example, `ChannelResponder`) and implemented by the integration adapter.

## Platform ports

```go
package secrets

// Keyring is the OS credential store port. Missing entries are reported with
// ErrNotFound; an unavailable backend is reported with ErrUnavailable.
type Keyring interface {
    Get(ctx context.Context, ref string) (string, error)
    Set(ctx context.Context, ref, value string) error
    Delete(ctx context.Context, ref string) error
}

// Store resolves secrets and reports their status.
// Precedence: process environment > keyring > .env file; empty values are absent.
type Store struct{ /* file, keyring, lookupEnv */ }

func NewStore(envFile string, keyring Keyring, lookupEnv func(string) (string, bool)) (*Store, error)
func (s *Store) Resolve(ctx context.Context, ref string) (string, error)
func (s *Store) Status(ctx context.Context, ref string) (SecretStatus, error)
func (s *Store) KeyringAvailable(ctx context.Context) bool
func (s *Store) Set(ctx context.Context, ref, value string) error
func (s *Store) Delete(ctx context.Context, ref string) error

var (
    ErrNotFound        = errors.New("secrets: not found")
    ErrUnavailable     = errors.New("secrets: keyring unavailable")
    ErrEmptySecret     = errors.New("secrets: empty secret value")
    ErrSecretTooLarge  = errors.New("secrets: secret too large")
    ErrInvalidSecretID = errors.New("secrets: invalid secret ref")
)
```

Platform logging/config helpers consumed only by bootstrap (not ports): `logging.NewWithFile(level, path, opts...) (*slog.Logger, *Level, io.Closer, error)` returns one logger writing text to stderr and JSON Lines to the rotating file, a shared `*logging.Level` handle (`Set`/`String`; `CanonicalLevel`, `ErrInvalidLevel`) and a closer; `logging.NewReader(path)` returns a `*Reader` (`Stat`/`Tail`/`Since`/`Path`/`LogPath`/`BackupPath`) with transient retries and generation tokens; `config.Load()` reports `LogLevelSource` (`default`/`config`/`dotenv`/`env`) and `config.WriteLogLevel(level)` updates only `logLevel` in `config.json` (atomic, mutex; `ErrInvalidLogLevel`, `ErrLogLevelLocked`). Logging format/limits and the Journal contract — [ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md).

`ref` is the secret name (for example, an environment variable name matching `^[A-Za-z_][A-Za-z0-9_]{0,127}$`). Engine profiles use derived refs `LILY_<TYPE>_<ID>` (`Profile.SecretRef()` / `engines.SecretRefFor`); `SecretStatus`/`SetSecret`/`ClearSecret` remain ref-based and take that derived name. `.env` (gitignored; the repository only contains `.env.example`) and process environment stay as fallback/override; `Store` reads `.env` and env and consults the keyring between env and `.env`: `process env > keyring > .env`, empty values are treated as absent. A missing entry returns an error wrapping `ErrNotFound`; `bootstrap.engineSecretResolver` maps that to `engines.ErrSecretNotFound`, which `Registry.Build` treats as an empty secret (no `Authorization` header) — local/keyless engines work, remote endpoints fail auth at the provider; other resolver errors wrap `ErrSecretResolve`. Old generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) and old keyring entries are not migrated or read for engine profiles. `Status` returns `SecretStatus{Ref, HasSecret, Source: env|keyring|dotenv|none, KeyringStored, KeyringAvailable}` without the value; an unavailable keyring is not an error (`KeyringAvailable=false`). `KeyringAvailable(ctx)` probes the backend with a valid reference (`LILY_KEYRING_PROBE`): a missing probe entry (`ErrNotFound`) means the keyring is reachable; a nil backend, `ErrUnavailable` or any other backend error reports `false`. `Set`/`Delete` operate on the keyring only, reject whitespace-only values and values over 2048 bytes, and never echo the value. The app never writes `.env` or environment variables (update the template `.env.example` when documenting names). Secret values are not logged and do not end up in profiles on disk; the UI receives statuses only. `internal/platform/secrets` does not import `engines` or any context: bootstrap's `engineSecretResolver` adapts `Resolve` to `engines.SecretResolver`, and `secretStoreAdapter` adapts `Status`/`KeyringAvailable`/`Set`/`Delete` to `settings/ports.SecretStore`. When a profile is deleted, `settings/app` best-effort deletes its derived keyring credential (2 s detached timeout, warning on failure). The keyring adapter is `adapters/secrets/keyring` (Windows Credential Manager via `golang.org/x/sys/windows`; non-Windows stub returns `ErrUnavailable`; smoke test `LILY_KEYRING_SMOKE=1`, skipped in CI) ([ADR-0009](../decisions/0009-profiles-and-secrets.md)).

## Cross-context contracts (app API)

Consumers (the voice dialogue adapter, UI, future integrations) call the public API of `conversation/app`; domain and repositories are not exposed outward. `voice/app` itself depends on `voice/ports.Dialogue`, not on this package (see the `voice/ports` — Dialogue section above).

```go
package app

type ReplyEventKind string

const (
    ReplyStarted              ReplyEventKind = "started"
    ReplyDelta                ReplyEventKind = "delta"
    ReplyDone                 ReplyEventKind = "done"
    ReplyFailed               ReplyEventKind = "failed"
    ReplyCancelled            ReplyEventKind = "cancelled"
    ReplyConversationCreated  ReplyEventKind = "conversation_created"
)

type ReplyEvent struct {
    Kind           ReplyEventKind
    MessageID      domain.MessageID
    UserMessageIDs []domain.MessageID // set in ReplyStarted, aligned with sent texts
    Delta          string
    Text           string // set in ReplyDone
    Err            error  // set in ReplyFailed
    Stats          *domain.ReplyStats // set in ReplyDone / ReplyFailed / ReplyCancelled (nil when none)
    ConversationID domain.ConversationID // set in ReplyConversationCreated
    Title          string                // set in ReplyConversationCreated
}

type ReplyStream interface {
    Recv() (ReplyEvent, error) // io.EOF after the terminal event
    Close() error              // requests cancellation; does not wait for settlement
}

type SendMessageCommand struct {
    ConversationID domain.ConversationID
    Text           string
    Directive      string // optional transient directive (e.g. the retort prompt); not persisted
}

type SendUserMessagesCommand struct {
    ConversationID domain.ConversationID
    Texts          []string
    Directive      string // optional transient directive; not persisted
}

type Service struct { /* ... */ }

func NewService(store ports.ConversationRepository, chat ports.ChatModelFactory, profiles ports.ProfileProvider, opts ...Option) *Service
// Options include WithLogger, WithTools, WithClock and WithUsageRecorder(ports.UsageRecorder) (nil = no ledger writes).
func (s *Service) CreateConversation(ctx context.Context, title string) (domain.Conversation, error)
func (s *Service) SendMessage(ctx context.Context, cmd SendMessageCommand) (ReplyStream, error)
func (s *Service) SendUserMessages(ctx context.Context, cmd SendUserMessagesCommand) (ReplyStream, error)
func (s *Service) RecordAssistantMessage(ctx context.Context, conversationID domain.ConversationID, text string) (domain.MessageID, error)
func (s *Service) GetConversation(ctx context.Context, id domain.ConversationID) (domain.Conversation, error)
func (s *Service) ListConversations(ctx context.Context) ([]ports.ConversationSummary, error)
func (s *Service) DeleteConversation(ctx context.Context, id domain.ConversationID) error
func (s *Service) CancelGeneration(ctx context.Context, id domain.ConversationID) error
func (s *Service) Shutdown(ctx context.Context) error
func (s *Service) RecoverInterruptedGenerations(ctx context.Context) error

// App tools: the registry is built once in NewService from the built-in
// create_conversation and an optional WithTools overlay (custom tools can
// shadow built-ins). Definitions are passed to the model each turn;
// execution is bounded to max 4 tool rounds per user message.
type AppTool interface {
    Definition() ports.ToolDefinition
    Execute(ctx context.Context, call ports.ToolCall) (ToolResult, error)
}

type ToolResult struct {
    Content string       // returned to the model as the tool message content (JSON by convention)
    IsError bool
    Events  []ReplyEvent // emitted on the active reply stream when the tool succeeds
}

type ToolRegistry interface {
    Definitions() []ports.ToolDefinition
    Lookup(name string) (AppTool, bool)
}
```

`SendMessage` and `SendUserMessages` share the same use case: they validate the active profile and build the chat model **before** writing (a missing/empty `ModelProfile` or build failure returns an error without persisting anything). `SendUserMessages` first validates every text in `Texts` (empty batch or any blank text → `ErrEmptyMessage`, no mutation), then appends each text as a separate `AppendUserMessage` in order, begins the assistant reply placeholder (`pending` → `streaming`) and saves the aggregate **once** in one transaction, then returns a `ReplyStream`; `SendMessage` is the single-text form. While the stream is being read, the service translates `ChatChunk.TextDelta` into `ReplyDelta`; each `streamRound` measures the model step (duration, TTFT to the first non-empty `TextDelta`/`ToolCalls`, usage from `ChatChunk.Usage`, finish reason, failed) and each `executeTool` measures the tool step; at the terminal transition it builds one `domain.ReplyStats` (model name from `ports.ModelReporter`, LLM profile id, captured context window, ordered steps; `nil` when the budget fails before any model call or on restart recovery) and passes it to `CompleteAssistantReply`/`FailAssistantReply`/`CancelAssistantReply` together with the reply's `[]ports.UsageEntry` (model step + per-tool steps) so `message_stats` saves in the same transaction; then it calls `UsageRecorder.RecordUsage` in a detached 2 s context (best-effort: a recorder error logs `usage: record reply` and does not fail the reply). Terminal `ReplyEvent`s carry the same `Stats` pointer; `ReplyStarted` carries `UserMessageIDs` (the user messages appended for that turn, aligned with the sent texts; mapped to `voice/ports.DialogueEvent.UserMessageIDs` by the dialogue adapter so `voice/app` can attribute STT usage — [ADR-0020](../decisions/0020-per-message-statistics.md)); `ReplyStream.Close()` requests cancellation. The stream contract (rewritten with a mutex + event queue + broadcast): while the stream is open and its context is not cancelled, `emit` blocks when the queue (buffer 8) is full (backpressure) and preserves full event order; after `Close()` or context cancellation `emit` never blocks — non-terminal events are dropped when the queue is full, terminal events are preserved (replacing the oldest queued event if needed); `Recv()` drains the queue and then returns `io.EOF`. Therefore draining the old `ReplyStream` is no longer required to release the per-conversation lock; `voice/app` still drains to the terminal event/`io.EOF` to observe settlement and order terminal events before `SendMessages` for the next batch. `RecordAssistantMessage` is the direct-assistant-message API (no `ChatModel` generation, no user message): it validates non-empty text, respects the "≤1 active generation" invariant (`ErrGenerationInProgress` if a generation is still active) and records a completed assistant message; `voice/app` no longer uses it — a retort is an ordinary generated reply ([ADR-0010](../decisions/0010-decision-model-arbiter.md)). When the model returns `FinishToolCalls`, the service runs the tool loop: it accumulates `ChatChunk.ToolCalls` by index, executes the calls through the registry (unknown tool / invalid arguments / tool error → error tool result returned to the model), appends the transient assistant tool-call message and tool-result messages to the request, and calls `ChatModel.Stream` again (max 4 rounds; exceeding → `ReplyFailed`). When a tool succeeds its `ToolResult.Events` are emitted on the active stream; terminal kinds (`done`/`failed`/`cancelled`) in `ToolResult.Events` are filtered out and logged with a warning. Text streamed in a tool-call round stays a visible part of the same assistant message: deltas are emitted as `ReplyDelta` and saved as they arrive, the round's text is also carried in the transient assistant tool-call message's `Content` alongside `ToolCalls`, and the assistant message is completed once with all its streamed text (`ReplyDone` carries that concatenated text). Only the assistant tool-call message and the tool-result messages in the follow-up requests are transient — they are not persisted in the aggregate or SQLite. A stream that ends with accumulated tool-call fragments but without `FinishToolCalls`, or `FinishToolCalls` with no calls, moves the reply to `ReplyFailed` (the message becomes `failed`) instead of completing and silently dropping the calls. The built-in `create_conversation` tool creates a dialogue via the normal path and returns `ReplyConversationCreated` in `ToolResult.Events` (emitted on the active stream as soon as it is executed; UI event `conversation.created {conversationId, title}`). `Directive` is appended to the base system prompt for that turn only and is never stored in `Conversation`. `CancelGeneration` cancels the active generation (terminal event still delivered on the stream); the UI driver decides on its own how to deliver `ReplyEvent` to the frontend (Wails events). `Shutdown` stops accepting new operations, cancels active generations and waits for in-flight work; `RecoverInterruptedGenerations` runs once at startup after migrations: it lists conversations, moves `pending`/`streaming` assistant messages to `failed` with reason `"interrupted by restart"` and saves them; a list failure is fatal (returned), while errors on individual/corrupt conversations are logged and skipped. The `voice/app` dialogue adapter consumes `ReplyConversationCreated` to switch the voice session's `conversationId`.

Terminal settlement is persisted under `context.WithoutCancel(stream.ctx)`. If that `Save` fails, the service logs a warning and makes **one** detached-from-cancellation retry against a fresh persisted aggregate (`store.Get` → the same terminal transition → `Save`) while still holding the per-conversation lock — one attempt, not a time-bounded wait. A completion whose save fails is retried as a failure (`FailAssistantReply`, `stats = nil`) and emits `ReplyFailed` with the save error; when the retry succeeds the reply is persisted `failed` and the conversation is usable again without a restart. A failed reply and a cancelled reply also retry their terminal transition the same way; `ReplyCancelled` is emitted only when the cancel is persisted, otherwise the service emits `ReplyFailed`. An in-memory `CompleteAssistantReply`/`FailAssistantReply`/`CancelAssistantReply` error goes through the same failure path. Usage entries for the reply are recorded once per terminal path regardless of persistence outcome. If the retry also fails, the service still emits the terminal event and logs a warning; the persisted reply stays `pending`/`streaming` until startup `RecoverInterruptedGenerations` marks it `failed` (`"interrupted by restart"`). Tests: `service_test.go` (`TestSendMessageCompleteSaveFailureAllowsNextSend`, `TestSendMessageFailureSaveFailureReconcilesPersistedFailure`, `TestSendMessageCancelSaveFailureReconcilesCancellation`, `TestSendMessageCancelSaveFailureReportsFailure`).

Switching the active engine: `SendMessage`/`SendUserMessages` get the current `ModelProfile` through `ProfileProvider`, and the composition-root `ChatModelFactory` resolves the profile from the profile catalog (`settings/app.GetProfile`) on every `Build` before building the engine and opening `Stream`. The `ReplyStream` owns the instance: on a terminal event, error or `Close` it closes the `ChatStream` and calls `ChatModel.Close()`. Therefore the active turn keeps running on the old instance, while a profile edit in the app applies to the next turn; the old engine is closed when its last stream finishes/is cancelled. The same principle applies to `TranscriberFactory`/`SynthesizerFactory` in `voice/app` (`ProfileID` from `voice/ports.ActiveAudioProfiles`) and to `DecisionModelFactory` in the arbiter; a profile change applies to the next build. The tool registry is created once in `conversation/app.NewService` (built-in `create_conversation` + `WithTools` overlay), not per turn and not in the composition root.

## `ui` — chat statistics and usage service

`internal/ui.ChatService` maps reply stats into the `MessageStats` DTO (on `Message` in `GetConversation` and on the three terminal reply payloads). `NewChatService(chat, emitter, opts...)` accepts `WithMessageCosts(MessageCostsBackend)` (`MessageCosts(ctx, conversationID) (map[string]usage/domain.MessageCost, error)`; bootstrap passes `usage/app.Service`): costs are read from the ledger per conversation and attached as `costMicros` + `costBreakdown`; a lookup failure logs a warning and leaves cost unset. `Conversation.context *ContextOccupancy{usedTokens, windowTokens}` is derived from the last assistant message with stats.

```go
type MessageStats struct {
    Model, ProfileID string
    Tokens           *TokenStats     // nil when no model step reported usage
    CostMicros       *int64          // nil = unpriced
    CostBreakdown    *CostBreakdown  // inputMicros/cachedMicros/cacheWriteMicros/outputMicros; all four non-nil with CostMicros
    TTFTMs           *int64
    ModelMs, ToolMs, DecodeMs, WallMs int64
    DecodeTokensPerSecond *float64
    ContextWindow    int
    ContextTokens    *int64
    Steps            []ReplyStepStats
    ToolCalls        []ToolCallStats
}
type TokenStats struct { Prompt, Completion, Total, CachedPrompt, CacheWrite, Reasoning int }
type ReplyStepStats struct { Kind, Tool string; Failed bool; DurationMs int64; TTFTMs *int64; Tokens *TokenStats }
type ToolCallStats struct { Name string; Count, Failed int; TotalMs int64 }
type CostBreakdown struct { InputMicros, CachedMicros, CacheWriteMicros, OutputMicros *int64 }

type UsageBackend interface {
    DialogueSummary(ctx context.Context, conversationID string) (usagedomain.DialogueSummary, error)
    MessageUsagesForConversation(ctx context.Context, conversationID string, knownMessageIDs []string) (usagedomain.MessageUsageReport, error)
    MessageCosts(ctx context.Context, conversationID string) (map[string]usagedomain.MessageCost, error)
}
type ConversationReader interface {
    GetConversation(ctx context.Context, id domain.ConversationID) (domain.Conversation, error)
}
type UsageOption func(*UsageService)
func WithConversationReader(reader ConversationReader) UsageOption
type UsageService struct { /* usage UsageBackend; conversations ConversationReader */ }
func NewUsageService(usage UsageBackend, opts ...UsageOption) *UsageService
func (s *UsageService) GetDialogueUsage(conversationID string) (DialogueUsage, error)
func (s *UsageService) GetDialogueMessages(conversationID string) (DialogueMessages, error)

type DialogueMessages struct {
    Messages     []DialogueMessage  `json:"messages"`     // conversation order (chronological)
    Unattributed []MessageKindUsage `json:"unattributed"` // records without a known message id
}
type DialogueMessage struct {
    MessageID string
    Role      string
    Status    string
    CreatedAt time.Time
    Text      string
    Reply     *MessageStats      `json:"reply,omitempty"`
    Groups    []MessageKindUsage `json:"groups"`
}
type MessageKindUsage struct {
    Kind, ProfileID, Model   string
    Calls, FailedCalls, CancelledCalls int
    Tokens                   TokenStats
    TokensKnown              bool
    TimeMs, AudioInMs        int64
    CharsIn                  int
    AudioOutMs               int64
    AvgTtftMs                *float64
    Cost                     CostSummary
    Decisions                []DecisionCall `json:"decisions,omitempty"`
}
type DecisionCall struct {
    RecordID    string
    OccurredAt  time.Time
    Outcome     string
    DurationMs  int64
    Tokens      TokenStats
    TokensKnown bool
    CostMicros  *int64
    Detail      *DecisionDetail `json:"detail,omitempty"`
}
type DecisionDetail struct {
    QuestionKey, ModelChoice         string
    Confidence, Threshold            *float64
    Probabilities                    map[string]float64
    Refusal, ResponseID, Model       string
    Provider, Effective, Fallback    string
    ResponseJSON                     string `json:"responseJson,omitempty"` // compact raw provider JSON
}
```

`GetDialogueUsage` parses the conversation id (`conversation/domain.ParseConversationID`; invalid id → wrapped `ui: get dialogue usage: …`), reads the summary from `usage/app`, and maps it to `DialogueUsage{overall OverallUsage, profiles []ProfileUsage}` (slices non-nil; unknown numbers pointer/`omitempty`; `CostSummary{costMicros *int64, pricedCalls, unpricedCalls}`; `OverallUsage` has separate LLM and decision token rows, per-kind counts/time/quantities, `models []ModelRef`, `cost`; `ProfileUsage` is single-kind with `calls/failedCalls/cancelledCalls`, tokens/known, decode rate, avg TTFT, time, audio in, chars/audio out, cost). Registered as a bound Wails service in bootstrap; the frontend mirror is `getDialogueUsage(conversationId)` with `usageservice.js` in the `import.meta.glob` masks (missing bindings throw an actionable error to run `wails3 generate bindings`).

`GetDialogueMessages` ([ADR-0020](../decisions/0020-per-message-statistics.md)) requires the optional `ConversationReader` (`WithConversationReader(chatSvc)` wired in `internal/bootstrap/app.go`; nil → error "conversation reader unavailable"). It parses the conversation id, reads the aggregate, passes its message ids as `knownMessageIDs` to `MessageUsagesForConversation`, loads per-message costs (`MessageCosts`; a lookup failure logs a warning and leaves cost unset, same as `ChatService`), and maps each message with reply stats or metered groups (messages with neither are omitted) in conversation order; `Reply` uses the shared `toMessageStats`/`loadMessageCosts` helpers for parity with `ChatService`; `ResponseJSON` is the raw provider response string. The frontend mirror is `getDialogueMessages(conversationId)`; `wailsBackend.ts` normalizes the payload and throws an actionable `wails3 generate bindings` error when `UsageService.GetDialogueMessages` is missing from stale bindings.

## `ui` — journal service contract

`internal/ui.JournalService` is a thin bound service over the `JournalBackend` interface; `ui` declares the interface and DTOs and does not import `platform/logging` or `platform/config` — `internal/bootstrap/journal_adapter.go` implements it over `logging.Reader`, the shared `logging.Level`, `config.LogLevelSource`/`config.WriteLogLevel` and the window opener (`internal/bootstrap/journal_window.go`). `Source` is `current` (`lily.log`) or `previous` (`lily.log.1`); invalid sources are rejected.

```go
type JournalBackend interface {
    OpenJournal(bounds *JournalBounds) error
    GetJournalInfo() (JournalInfo, error)
    ReadJournalTail(req JournalTailRequest) (JournalTail, error)
    ReadJournalSince(req JournalSinceRequest) (JournalBatch, error)
    SetRecordingLevel(level string) (RecordingLevelResult, error)
    OpenJournalLocation(source string) error
}

func NewJournalService(backend JournalBackend) *JournalService
func (s *JournalService) OpenJournal(bounds *JournalBounds) error
func (s *JournalService) GetJournalInfo() (JournalInfo, error)
func (s *JournalService) ReadJournalTail(req JournalTailRequest) (JournalTail, error)
func (s *JournalService) ReadJournalSince(req JournalSinceRequest) (JournalBatch, error)
func (s *JournalService) SetRecordingLevel(level string) (RecordingLevelResult, error)
func (s *JournalService) OpenJournalLocation(source string) error

type JournalBounds struct{ Width, Height, X, Y int } // zero size = default 1040×720; zero x/y = centered
type JournalInfo struct {
    LogPath, BackupPath           string
    FileSizeBytes, MaxFileSizeBytes int64
    BackupAvailable               bool
    RecordingLevel               string // canonical debug|info|warn|error
    LevelEditable                bool
    LevelLockedReason            string // "" | "env" | "dotenv"
    AppliesLive                  bool   // true in production
    RestartRequired              bool   // false in production
}
type JournalTailRequest struct{ Source string; MaxLines int; MaxBytes int64 }
type JournalTail struct {
    Source string
    Generation string // opaque file identity token
    FileSizeBytes int64
    Truncated bool
    Lines []string // always non-nil
    NextOffset int64
}
type JournalSinceRequest struct{ Source string; OffsetBytes int64; Generation string; MaxBytes int64 }
type JournalBatch struct {
    Generation string
    FileSizeBytes int64
    Lines []string // always non-nil
    NextOffset int64
    Rotated bool
}
type RecordingLevelResult struct{ RecordingLevel string; Persisted, AppliedLive bool }
```

Normalization (UI and reader both enforce): source must be `current`/`previous`; tail defaults 1000 lines / 1 MiB (max 5000 lines / 1 MiB); since default 256 KiB (max 1 MiB); negative offset → 0; nil `lines` → `[]`. Errors are wrapped with the operation (`ui: open journal: …`, `ui: read journal tail: …`, `ui: set recording level: …`). `SetRecordingLevel` canonicalizes the level (`warning` → `warn`), refuses when the level is locked by env/`.env` (`config.ErrLogLevelLocked`), persists first (`config.WriteLogLevel`) and then applies via the shared `logging.Level` handle — a persist failure leaves the running level unchanged — and returns `{recordingLevel, persisted: true, appliedLive: true}`. `OpenJournalLocation` reveals the file in Explorer on Windows (missing file or non-Windows → error). The frontend mirror is `getBackend().openJournal`/`getJournalInfo`/`readJournalTail`/`readJournalSince`/`setRecordingLevel`/`openJournalLocation` with the optional `journalservice.js` `import.meta.glob` mask (missing bindings throw an actionable error to run `wails3 generate bindings`; `normalizeJournalInfo` etc. fill missing/legacy fields). The window orchestration types (`journalWindowOrchestrator`, `wailsJournalHost`, `journalWindowHandle`, `journalWindowOpener`, `journalMainWindow`) live in `internal/bootstrap/journal_window.go` and are not UI ports. Platform logging/config types (`logging.Level`, `logging.Reader`, `config.WriteLogLevel`) are concrete `platform` APIs consumed only by bootstrap — see [ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md).

## `ui` — profile service contract

`internal/ui.ProfilesService` is a thin bound service over `settings/app` for the profile catalog and secret status. Secret values are write-only: no method returns a value.

```go
type ProfilesService struct { /* backend settings/app */ }

func (s *ProfilesService) GetProfiles() (ProfilesSnapshot, error)
func (s *ProfilesService) CreateProfile(input ProfileInput) (EngineProfile, error)
func (s *ProfilesService) UpdateProfile(input ProfileInput) (EngineProfile, error)
func (s *ProfilesService) DeleteProfile(kind string, id string) error
func (s *ProfilesService) SetSecret(ref string, value string) (SecretStatus, error)
func (s *ProfilesService) ClearSecret(ref string) (SecretStatus, error)

type ProfilesSnapshot struct {
    Profiles []EngineProfile
    Engines []EngineDescriptor
    KeyringAvailable bool // snapshot-level keyring probe (independent of profiles)
}
type EngineProfile struct {
    ID, Type, Engine, Endpoint, Model string
    SecretRef                         string // derived read-only: LILY_<TYPE>_<ID>
    HasSecret, KeyringStored, KeyringAvailable bool
    SecretSource                      string // env|keyring|dotenv|none
    Params                            map[string]any
}
type EngineCapabilities struct {
    Streaming        bool
    Languages        []string
    Voices           []string
    SampleRates      []int
    Formats          []string
    SoundTags        []string
    MaxContextTokens int
}
type ProfileInput struct { ID, Type, Engine, Endpoint, Model string; Params map[string]any } // no secret ref
type EngineDescriptor struct { ID, Type, DisplayName, Description string; Capabilities EngineCapabilities; Params []ParamSpec }
type ParamSpec struct { Key, Label, Help, Kind string; Required bool; Default any; Enum []ParamOption; Min, Max, Step *float64 }
type SecretStatus struct { Ref string; HasSecret bool; Source string; KeyringStored, KeyringAvailable bool }
```

`GetProfiles` returns all profiles (each with derived secret status and read-only derived `secretRef` = `LILY_<TYPE>_<ID>`), the snapshot-level `keyringAvailable` (probed via `ProfilesService` with a 2 s timeout, so a fresh install with zero profiles still knows keyring reachability), and all registered engine descriptors of the four kinds. Every descriptor includes `EngineDescriptor.Capabilities` (streaming, languages, voices, sample rates, formats, sound tags, max context tokens); slice fields are always emitted as JSON arrays (`[]`, never `null`), and `soundTags` are surfaced to the UI there. If a per-profile `SecretStatus` lookup fails, that profile's secret metadata degrades to empty (`secretRef` preserved, source `none`, flags false) and the snapshot still succeeds; list/descriptor errors still fail `GetProfiles`. `CreateProfile`/`UpdateProfile` accept `ProfileInput` with no secret reference and return the saved profile with fresh status (a status failure there is an error); `DeleteProfile` surfaces `ErrProfileInUse` for referenced profiles, and after a successful catalog commit `settings/app` best-effort deletes the derived keyring credential (`SecretRefFor(kind, id)`, detached 2 s timeout, warning on failure; no deletion on in-use/validation/save errors). `SetSecret`/`ClearSecret` remain ref-based and take the derived key name (the profile UI shows it read-only), returning the fresh status (`env`/`dotenv`/`keyring`/`none`, `keyringStored`, `keyringAvailable`). DTOs never carry secret values ([ADR-0009](../decisions/0009-profiles-and-secrets.md)).

## Functional Options

Used for adapter and service constructors when there are optional dependencies/settings; domain constructors and VOs take required arguments explicitly.

```go
type Option func(*config)

type config struct {
    httpClient        *http.Client
    logger            *slog.Logger
    timeout           time.Duration
    streamIdleTimeout time.Duration
}

func WithHTTPClient(c *http.Client) Option          { return func(cfg *config) { cfg.httpClient = c } }
func WithLogger(l *slog.Logger) Option              { return func(cfg *config) { cfg.logger = l } }
func WithTimeout(d time.Duration) Option            { return func(cfg *config) { cfg.timeout = d } }
func WithStreamIdleTimeout(d time.Duration) Option  { return func(cfg *config) { cfg.streamIdleTimeout = d } }

func NewOpenAI(cfg OpenAIConfig, opts ...Option) (*OpenAI, error) {
    c := config{
        httpClient:        httpx.NewClient(), // shared transport defaults; Timeout=0
        logger:            httpx.OrDefaultLogger(nil),
        timeout:           httpx.DefaultRequestTimeout,        // 180 s for one-shot adapters
        streamIdleTimeout: httpx.DefaultStreamIdleTimeout,     // 60 s idle window
    }
    for _, opt := range opts {
        opt(&c)
    }
    // validate cfg, clone/build the client with c.timeout
}
```

Rules: options are applied only in the constructor; zero values have safe defaults; `Option` does not return an error (validation happens in the constructor); `WithHTTPClient(server.Client())` is enough for tests. Timeout defaults are adapter-specific: one-shot STT/TTS/`omnivoice.Synthesize` default to 180 s (`WithTimeout(0)` disables); the LLM default whole-request timeout is 0 (positive `WithTimeout` opts in); streaming PCM has no default whole-body cap and uses a 60 s stream idle timeout (`WithStreamIdleTimeout`, non-positive disables); a positive `WithTimeout` also caps the whole streamed body in `omnivoice`. A positive timeout clones a caller-supplied client, preserving its transport/redirect/jar without mutating it.

## Cancellations, timeouts, errors

- Every I/O call accepts `ctx`; adapters pass it through to `http.NewRequestWithContext`, ONNX calls check `ctx.Err()` before/after a frame, audio loops terminate on `Close`/`ctx.Done()`.
- Retries are not inside ports but in the adapter, only for idempotent GETs/minor network failures; LLM streaming is not retried automatically (the planned OpenCode tool would use request IDs for idempotency).
- Provider HTTP adapters share `internal/platform/httpx`: `SafeSnippet` trims, redacts the secret before truncation, caps at 400 runes and redacts again after truncation; `ErrorSnippet` reads at most 4096 bytes from the error body, closes it and returns `SafeSnippet`; `ClientWithTimeout` clones a client with `Timeout` set preserving its transport/redirect/jar (non-positive leaves the client's own timeout untouched); `RequestError` maps transport errors to the provider-unavailable sentinel with context cancellation taking precedence; `NewClient`/`NewTransport` provide the shared client/transport defaults (dial 10 s, keep-alive 30 s, TLS handshake 10 s, response header 60 s, idle connection 90 s; `Timeout=0`, preserving `http.DefaultTransport` Proxy); `IdleTimeoutReader`/`ErrIdleTimeout` implement per-read stream idle timers (60 s default, reset on progress, stopped by `Close`, concurrent-safe; parent cancellation wins). A provider error snippet never leaks an auth secret or exceeds 400 runes.
- Timeout defaults: one-shot `openai` STT/TTS and `omnivoice.Synthesize` (including WAV fallback) 180 s (`WithTimeout(0)` disables); LLM whole-request timeout 0 by default with a 60 s stream idle timeout (`WithStreamIdleTimeout`, non-positive disables; idle expiry cancels the request and returns `ErrProviderUnavailable` wrapping `httpx.ErrIdleTimeout`); `omnivoice` streaming PCM has no default whole-body cap (caller-supplied client `Timeout>0` is inherited; explicit positive `WithTimeout` caps the whole streamed body) and uses the same 60 s stream idle timeout; `decisions` runs on the shared transport and remains bounded by caller context (1200 ms / outer 3 s). `Close` aborts the request and unblocks readers.
- Response body caps: `openai` STT 1 MiB, `openai` TTS/`omnivoice` 64 MiB, `decisions` 64 KiB. Streaming PCM has no total cap by default; bounded by cancellation, the stream idle timeout, and optional explicit `WithTimeout`. `GenerationParams` rejects NaN/Inf float values; the LLM adapter wraps constructor validation errors as `ports.ErrInvalidRequest`.
- Errors are wrapped with context (`op`, `id`) and contain no secrets and no full user text in logs.
