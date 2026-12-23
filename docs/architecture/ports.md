# Ports and contracts

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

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
    PromptTokens     int
    CompletionTokens int
    TotalTokens      int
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

// ChatModelFactory assembles an engine for an LLM profile. The owner of the
// instance is the calling turn: it closes the engine after the stream completes/is cancelled.
type ChatModelFactory interface {
    Build(ctx context.Context, profileID engines.ProfileID) (ChatModel, error)
}
```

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
    SendMessage(ctx context.Context, conversationID, text, directive string) (DialogueStream, error)
    RecordAssistantMessage(ctx context.Context, conversationID, text string) (messageID string, err error)
    // Messages returns up to the last limit messages in chronological order;
    // limit <= 0 only checks that the conversation exists.
    Messages(ctx context.Context, conversationID string, limit int) ([]DialogueMessage, error)
}
```

Semantics: identifiers are opaque strings; an invalid/unknown conversation ID maps to `ErrDialogueNotFound` (a sentinel of `voice/ports`, checked with `errors.Is`; the adapter wraps the conversation `ErrNotFound`/parse error). `SendMessage` accepts an optional transient `Directive` and streams `started`/`delta`/`done`/`failed`/`cancelled`/`conversation_created` events; `RecordAssistantMessage` records the arbiter retort (no user message); `Messages(ctx, id, 0)` is the existence check used by `EnableMic` (`limit <= 0` checks existence and returns no messages), while the arbiter asks for the last 12 messages (`limit` in chronological order, oldest first). `DialogueStream.Close()` requests cancellation and follows the `ReplyStream.Close()` non-blocking behavior described below.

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

`openai` STT (`adapters/stt/openai`): `Profile.Model` and `Endpoint` are required (empty → `ErrInvalidRequest`); `POST {endpoint}/audio/transcriptions` with multipart `file` (`audio.wav`, WAV 16 kHz mono PCM16), `model`, `response_format=json`; `language` is resolved as request `Language` → `Profile.Params.language` → omitted (the tag is trimmed, reduced to its primary subtag before `-`/`_` and lowercased; empty = auto/detect, field not sent); `prompt` (request `Prompt`) is forwarded only when non-empty after trim; the response `text` is trimmed and returned as `Transcript.Text`, and `Transcript.Language` is always `""` (the provider response does not carry a language). `voice/app` sends `Language: ""` and `Prompt: ""`, so the profile's `language` applies. Details — [engines.md](engines.md).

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

type SynthesizerFactory interface {
    Build(ctx context.Context, profileID engines.ProfileID) (Synthesizer, error)
}
```

The adapter must return unpacked PCM (request WAV in the first slice, not mp3); resampling to the playback device is done by the audio pipeline. Zero-valued request fields mean "take the default from the profile configuration" (engine-specific parameters are in `Profile.Params`); for `omnivoice` these are `instructions`/`language`/`response_format` etc. (see [engines.md](engines.md)). One synthesis — one `AudioClip`; size limits and the phrase queue are in `voice/app`. Streaming TTS is future: a separate `StreamingSynthesizer` interface with `AudioClipStream` (`Recv() (AudioChunk, error)` / `Close() error`).

Port sentinel errors (`voice/ports`, checked with `errors.Is`): `ErrInvalidRequest`, `ErrUnsupportedCapability`, plus the provider-error sentinels `ErrProviderUnavailable`, `ErrProviderUnauthorized`, `ErrRateLimited`, `ErrContextLengthExceeded`, `ErrNoActiveProfile` and `ErrDialogueNotFound` (Dialogue port); adapters map provider HTTP statuses/errors to these values.

Adapter parameters in the MVP:

- `openai` TTS (`adapters/tts/openai`): `Profile.Model` is required (empty → `ErrInvalidRequest`); `POST {endpoint}/audio/speech` with `model`, `input`, `response_format: "wav"`, `voice` = request `Voice` → `Profile.Params.voice` → default `alloy`, `instructions` from `Profile.Params.instructions` if set, `speed` forwarded if `Speed > 0`; `Speed` outside `[0.25, 4.0]` (when non-zero) → `ErrInvalidRequest` before any HTTP call. Response WAV → `AudioClip` (mono float32, rate from the WAV header).
- `omnivoice` (`adapters/tts/omnivoice`): `Profile.Endpoint` is the base URL **without** `/v1`; the adapter calls `POST {endpoint}/v1/audio/speech`. `response_format` is always `"wav"`; `pcm` is not supported in the first slice (the PCM sample rate is not verified) — requesting or configuring it → `ErrUnsupportedCapability`. Defaults: `instructions: "mita"`, `language: "ru"` (normalized to the lowercase primary subtag), `response_format: "wav"`; `voice` is free-form text (request `Voice` → `Profile.Params.voice` → `"mita"`), and the provider exposes no voice list. Optional profile params: `seed`, `num_step` (`steps` is accepted as an alias; `num_step` takes precedence and `steps` is not sent), `guidance_scale`, `t_shift`, `denoise`, `preprocess_prompt`, `chunk_duration`, `chunk_threshold`, `duration` (seconds, must be in `(0, 300]`, otherwise `ErrInvalidRequest`); `speed` is forwarded if > 0 and must be in `[0.25, 4.0]`. Contract — [engines.md](engines.md).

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
}
```

`voice/app` reads `BargeInEnabled` before deciding whether frames during `speaking` are processed (barge-in) or dropped (half-duplex fallback); a change applies to the next frame/speech decision and resets VAD/segmenter when mic is on. Initial volume: bootstrap reads `Settings.PlaybackVolume` from `settings/app` and passes it to `voice/app.Service` at construction (`AudioPreferences.PlaybackVolume` exposes the same setting value); `VoiceStatus.Volume` reflects the live in-memory volume, initialized from that startup value. After startup the live `SetVolume` value is authoritative (the UI persists `playbackVolume` via the debounced settings update, so a mid-debounce settings read must not overwrite the live volume); enabling the mic/opening a playback stream applies the current in-memory volume. `TTSVoice` is read before building each `SynthesizeRequest`: the returned non-empty string is mapped to `SynthesizeRequest.Voice`; an empty value leaves `Voice` empty so the adapter uses the profile/engine default. The pending queue lives in `voice/app` and is cleared on `DisableMic` ([ADR-0007](../decisions/0007-barge-in-arbiter.md)).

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

The port deliberately returns a probability rather than a "speech start/end" decision: thresholds, minimum duration and segment stitching are a domain/application rule, so they are tested without ONNX. Each `VoiceSession` calls `New(ctx)` once and owns the returned detector (`Close` on session stop); there is no shared singleton detector. `ort.SetSharedLibraryPath`/`ort.InitializeEnvironment` are called once in the composition root; the detector's `AdvancedSession` and `input`/`state`/`sr`/`output`/`stateN` tensors are per instance. The adapter package is built with the `cgo` build tag; without cgo the factory is not registered and `VoiceService` reports `available=false` ([ADR-0005](../decisions/0005-cgo-audio-build.md)). Silero details — [audio-pipeline.md](audio-pipeline.md).

### Interruption arbiter (optional)

```go
type ArbiterDecision string

const (
    ArbiterYield    ArbiterDecision = "yield"
    ArbiterContinue ArbiterDecision = "continue"
    ArbiterRetort   ArbiterDecision = "retort"
)

type ArbiterInput struct {
    Context      string // recent dialogue context (formatted)
    CurrentReply string // what Lily is generating/saying (partial or full text)
    UserPhrase   string // recognized user speech during speaking
}

type ArbiterResult struct {
    Decision ArbiterDecision
    Emotion  string // free-form tone hint for the colored response
    Style    string // free-form style directive for the colored response
    Retort   string // required when Decision == ArbiterRetort
}

// InterruptionArbiter is declared by the consumer (voice); implemented by an adapter
// over the LLM engine (adapters/arbiter/llm) in the composition root. A nil arbiter
// means "no arbiter configured" → immediate yield on any speech during speaking.
type InterruptionArbiter interface {
    Decide(ctx context.Context, in ArbiterInput) (ArbiterResult, error)
}
```

Semantics: the arbiter is an optional fast LLM (System 1) profile configured by `arbiterProfileId` in `config.json` (references an `engines.llm[]` profile, validated on config load; empty/absent → nil, no arbiter). `voice/app` calls `Decide` with a short timeout (`WithArbiterTimeout`, default 1.5 s; the adapter also applies its own 1.5 s `WithTimeout`, so the smaller budget wins) and passes the last 12 messages of the conversation as `Context`, the accumulated reply text as `CurrentReply` and the transcript as `UserPhrase`. The adapter (`adapters/arbiter/llm`) sends a dedicated system prompt plus one user message with JSON `{"context","currentReply","userPhrase"}` (each trimmed and truncated to 4000 characters; temperature 0.2, top_p 1.0, max tokens 256, no tools), builds the model through `ChatModelFactory` per decision and closes it afterwards; the JSON response `{decision, emotion, style, retort}` is parsed strictly (caps: `emotion` 120, `style` 240, `retort` 400 characters; responses over 8 KiB rejected; `retort` without text is invalid; `yield` drops `emotion`/`style`/`retort`). `continue` keeps generation/playback and queues the user phrase with the `Emotion`/`Style` directive for the next turn; `yield`/`retort` cancel playback/TTS and the current generation (`retort` records and speaks the short in-character retort as plain text first — the TTS port has no tone fields — then processes the user phrase); any error, timeout, invalid JSON or invalid decision is treated as `yield` (immediate interruption). Details — [ADR-0007](../decisions/0007-barge-in-arbiter.md), [audio-pipeline.md](audio-pipeline.md).

### Audio I/O

```go
type CaptureRequest struct {
    SampleRate int // desired rate (e.g. the device's native one); 0 = 16000
    Channels   int // desired channel count; 1 = mono
}

type CaptureInfo struct {
    SampleRate int
    Channels   int
}

type AudioFrame struct {
    Samples    []float32 // interleaved when Channels > 1
    SampleRate int
    Channels   int
}

type CaptureStream interface {
    Info() CaptureInfo // actual device configuration
    // Read blocks until the next frame; Close unblocks Read.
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

The pipeline converts rate/channels itself: `voice/app` requests capture with a zero `CaptureRequest{}` (the `malgo` adapter defaults to 16 kHz mono, shared mode), reads the negotiated format from `CaptureStream.Info()`, and downmixes/resamples to 16 kHz mono in `internal/audio` from that `Info()` value. For playback, `PlaybackRequest` is only the **desired** format: `voice/app` requests **48 kHz / 2 channels** by default (`WithPlaybackFormat` overrides the request in bootstrap/tests); the adapter negotiates the actual device format and reports it from `PlaybackStream.Info()` (`malgo` takes `dev.SampleRate()`/`dev.PlaybackChannels()`, falling back to the requested values when the device reports zero, and sizes/validates its queue by the actual format). After `OpenPlayback`, `voice/app` reads and validates `Info()` (rate `8000..384000`, channels `>= 1`) and converts every mono `AudioClip` with `audio.ToPlayback` to the negotiated format before `PlaybackStream.Write`. See [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md).

Microphone semantics: the capture stream is opened by `EnableMic(conversationID)` and closed by `DisableMic()` (once while the mic is enabled, not per turn), always in shared mode (malgo/miniaudio WASAPI; exclusive mode is never requested, so other applications can still use the microphone). While mic is off capture is closed and voice barge-in is impossible; turning the mic off does not cancel the current LLM reply, TTS or playback. Frames are processed only in `listening`/`capturing` — and in `speaking` only when the `bargeIn` setting is enabled (barge-in, headphones-first) — otherwise they are discarded. `speaking` with `bargeIn=false` is the half-duplex fallback. VAD and segmenter are `Reset` when returning to `listening` and when toggling `bargeIn`; the audio device adapter does not know the state machine, `voice/app` decides whether a frame is processed or dropped. Details — [ADR-0007](../decisions/0007-barge-in-arbiter.md).

### Voice service API (UI boundary)

The UI controls the microphone and volume only through `internal/ui`'s thin `VoiceService` wrapper over `voice/app.Service`:

```go
// voice/app public API (shape is the reference for internal/ui)
type VoiceStatus struct {
    State      domain.VoiceState // idle/listening/capturing/transcribing/arbitrating/thinking/speaking
    Available  bool              // false without cgo/audio adapters (server/headless)
    MicEnabled bool              // microphone (capture/VAD) is on
    Volume     float64           // playback volume [0,1]
}

func (s *Service) EnableMic(ctx context.Context, conversationID string) error
func (s *Service) DisableMic(ctx context.Context) error
func (s *Service) GetVoiceStatus() VoiceStatus
func (s *Service) SetVolume(volume float64)

// Wails events (camelCase payloads from internal/ui)
// voice.state        { state, sessionId, conversationId, micEnabled, error? }
// voice.transcript   { conversationId, text }
// voice.interruption { sessionId, conversationId, decision, transcript, emotion?, style?, retort? }
// conversation.created { conversationId, title }  // emitted by the create_conversation app tool
// reply.delta / reply.done / reply.failed / reply.cancelled — emitted for voice turns too, with the same payloads as ChatService
```

Internally `voice/app.Service` publishes presentation events through `voice/app.EventSink` (`VoiceState`, `VoiceTranscript`, `VoiceConversationCreated`, `VoiceInterruption`, `VoiceReplyDelta`, `VoiceReplyDone`, `VoiceReplyFailed`, `VoiceReplyCancelled`; the `VoiceReply*` types are the internal UI-bridge contract, not domain events; `VoiceConversationCreated` is emitted for the `create_conversation` tool and mapped by `VoiceEventSink` to the same `conversation.created` event as `ChatService`). `internal/ui.VoiceEventSink` maps them to the Wails events above and to the `reply.*` events, reusing the `ChatService` payload DTOs (`conversationId`, `messageId`, plus `delta`/`text`/`error`). Events are delivered asynchronously through a bounded queue: memory holds the oldest FIFO prefix of up to 256 events, the tail spills to SQLite (`voice/ports.EventSpool`, up to 768 records, total cap 1024), and a panicking sink is isolated and logged. A new non-priority event over the cap is dropped; priority events (`VoiceStateEvent` and terminal reply events `VoiceReplyDone`/`Failed`/`Cancelled`) evict the oldest non-priority event (memory first, then spool, otherwise the oldest event overall), preserving FIFO order. With a `nil` spool the old memory-only fallback applies (256 events; the oldest `voice.state` is dropped first when full, otherwise the oldest event). Spool calls run with a 2 s timeout, errors/drops are warned with throttling (first and every 100th); the spool is cleared once at startup before the voice service is created (a failure is a warning). See [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md) and the EventSpool section below.

- `EnableMic(conversationID)` — the UI passes the ID of the currently open conversation (non-empty, existing; invalid/unknown → `ErrDialogueNotFound` — checked via `Dialogue.Messages(ctx, id, 0)`; new dialogues are created by the `create_conversation` app tool or manually via the UI "New conversation" action, not implicitly by the first speech segment). Opens capture/VAD (shared mode), sets `micEnabled=true`, and starts/reuses the voice session (`idle → listening` if idle). Does not cancel an already running reply/playback; if mic is enabled while Lily is `thinking`/`speaking`, the state is unchanged and capture is active for barge-in when `bargeIn=true`. Voice turns go into the given conversation as ordinary messages via `voice/ports.Dialogue` (adapter → `conversation/app`); the UI stays on the chat screen and consumes the usual `reply.*` events (emitted for voice turns as well). Calling `EnableMic` while mic is already enabled: the same `conversationID` is an idempotent no-op; a different `conversationID` switches the session target to the new conversation (the in-flight reply stays in the origin conversation and is not cancelled, an in-flight capture/STT/arbiter attempt is not cancelled, the pending utterance queue is cleared, VAD/segmenter are `Reset`, and `voice.state` is emitted with the new `conversationId`; subsequent turns use the new conversation). `voice.state`/`voice.transcript` events carry the target `conversationId`.
- `DisableMic()` — microphone off: closes capture, sets `micEnabled=false`, cancels an in-flight not-yet-sent capture/transcription (and an in-flight barge-in capture/arbitration attempt) and clears the pending utterance queue. Calling it while already disabled is a no-op. It never cancels the current LLM reply, TTS or playback and does not end the voice session: an active `thinking`/`speaking` turn continues, a barge-in `capturing`/`transcribing`/`arbitrating` capture/arbitration is cancelled and returns to `speaking` (Lily continues; the phrase is discarded), a normal `capturing`/`transcribing` goes to `idle`, `listening` goes to `idle`, and the session moves to `idle` when no turn/playback remains. Barge-in is impossible while mic is off. `Stop()` remains only as app-shutdown/hard teardown, not bound to the mic button.
- `GetVoiceStatus()` — state, availability, mic flag and volume; in a no-cgo/server build `available=false` and `EnableMic` returns an error (the UI hides/disables voice controls from this flag, not from a build flag). `Volume` is the live authoritative volume of `voice/app`; at construction the service reads the initial value through `AudioPreferences.PlaybackVolume` (an adapter over `settings/app`; the unavailable backend stub gets the same value via `readPlaybackVolume` in bootstrap; tests may pass `WithInitialVolume`), `SetVolume(v)` updates it live and applies it to the open `PlaybackStream`, and new playback streams use the current in-memory value rather than re-reading a possibly stale (debounced) setting.
- `SetVolume(v)` — applies the playback volume `[0,1]` immediately (`PlaybackStream.SetVolume`); the value is also persisted in settings via the debounced settings update (see [frontend.md](../standards/frontend.md), [domain-model.md](domain-model.md)).
- `voice.state` is emitted on every state change, mic toggle and conversation switch (`conversationId`); `voice.transcript` carries the recognized user text that was sent to the chat (mic on only) with its conversation; `voice.interruption` is emitted when a barge-in decision is made (`decision: yield|continue|retort`, user transcript, arbiter `emotion`/`style`/`retort` when present); `conversation.created` comes from the `create_conversation` app tool ([ADR-0006](../decisions/0006-app-tools.md)) and the UI selects the new conversation. When a tool creates a conversation during a voice turn, `voice/app` switches the session target to the new `conversationId` and emits `voice.state` with it; the current reply finishes in the origin conversation. All of these are presentation events from `internal/ui`/app, not domain events. Voice turns emit `reply.delta` per reply delta, `reply.done` when the reply stream completes (or for a retort with the recorded message ID), `reply.failed` on a reply/empty-reply failure (also when a playback failure happens before the stream's terminal event) and `reply.cancelled` when an interrupted reply is cancelled; the reply terminal is tied to the LLM stream, so a TTS/playback error after `reply.done` is reported only via the `voice.state` error.

`voice/app.Service` gives the UI control of the voice UX: microphone on/off (`EnableMic`/`DisableMic`), volume (`SetVolume`), barge-in decisions (`voice.interruption`), and the `VoiceSession` state stream (details — [audio-pipeline.md](audio-pipeline.md)). Wake-word remains a future separate trigger on top of `AudioInput`; streaming `StreamingTranscriber`/`StreamingSynthesizer` are future separate interfaces that do not change the current ports.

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

The payload is a JSON envelope `{"v":1,"kind":"...","data":{...}}` covering the 8 event types (`voice.state`, `voice.transcript`, `conversation.created`, `voice.interruption`, `reply.delta`, `reply.done`, `reply.failed`, `reply.cancelled`); unknown versions/kinds or missing data are rejected on decode and the record is dropped with a warning. The SQLite adapter is `adapters/persistence/sqlite` (`event_spool.go`, migration `00002_voice_event_spool.sql`, table `voice_event_spool(seq, priority, payload)` — [persistence.md](persistence.md)); policy and limits are in [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md).

## `settings/ports` — settings storage

```go
package ports

import (
    "context"

    "github.com/lynvael/Lily/internal/settings/domain"
)

type SettingsStore interface {
    Load(ctx context.Context) (domain.Settings, error)
    Save(ctx context.Context, s domain.Settings) error
}
```

`Load` returns defaults when no settings file exists (the adapter creates `NewSettings`, which materializes `DefaultGenerationParams`; `RestoreSettings` materializes defaults for an empty `LLMProfile` with zero params and validates custom params). There is no `ErrSettingsNotFound` sentinel. The MVP adapter is `adapters/settings/file` (JSON in the config directory, atomic write). Engine profiles (`engines.Profile`) are loaded by `platform/config` (koanf: JSON + `.env`/env) and passed to `settings/app`/the composition root. Partial default-model updates use `settings/app.DefaultModelPatch` / `GenerationParamsPatch` (`UpdateDefaultModelPatch`): the merge starts from `conversation/domain.DefaultGenerationParams()`, a nil field takes the default, an explicit zero is preserved, and an explicit empty `Stop: []string{}` overrides the default; `ui.SettingsService` only maps its DTO to that patch, the domain defaults and merge live in `settings/app`. Settings methods are immediate on the backend (no server-side debounce): the frontend debounces all settings edits by 300 ms before calling `SettingsService` (see [frontend.md](../standards/frontend.md)); volume is applied to playback immediately via `VoiceService.SetVolume` while `playbackVolume` is persisted through the same debounced settings update.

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

type SecretResolver interface {
    Resolve(ctx context.Context, ref string) (string, error)
}
```

`ref` is the secret name (for example, an environment variable name). In the MVP — an implementation over environment variables and the `.env` file (gitignored; the repository only contains `.env.example`), loaded via koanf parsers/dotenv + providers/env: `SecretResolver` reads `.env` and env, with environment variables taking priority. Future: OS keyring (one line in the context — same interface, different adapter). Secret values are not logged and do not end up in profiles on disk. The interface structurally matches `engines.SecretResolver` (declared by the consumer in [engines.md](engines.md)); the `platform/secrets` adapter satisfies both.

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
    Kind         ReplyEventKind
    MessageID    domain.MessageID
    Delta        string
    Text         string // set in ReplyDone
    Err          error  // set in ReplyFailed
    ConversationID domain.ConversationID // set in ReplyConversationCreated
    Title        string                  // set in ReplyConversationCreated
}

type ReplyStream interface {
    Recv() (ReplyEvent, error) // io.EOF after the terminal event
    Close() error              // requests cancellation; does not wait for settlement
}

type SendMessageCommand struct {
    ConversationID domain.ConversationID
    Text           string
    Directive      string // optional transient style directive (e.g. from the voice arbiter); not persisted
}

type Service struct { /* ... */ }

func NewService(store ports.ConversationRepository, chat ports.ChatModelFactory, profiles ports.ProfileProvider, opts ...Option) *Service
func (s *Service) CreateConversation(ctx context.Context, title string) (domain.Conversation, error)
func (s *Service) SendMessage(ctx context.Context, cmd SendMessageCommand) (ReplyStream, error)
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

`SendMessage` validates the active profile and builds the chat model **before** writing (a missing/empty `ModelProfile` or build failure returns an error without persisting anything): it appends the user message, begins the assistant reply placeholder (`pending` → `streaming`) and saves the aggregate **once** in one transaction, then returns a `ReplyStream`. While the stream is being read, the service translates `ChatChunk.TextDelta` into `ReplyDelta`, and on completion records `complete/fail/cancel` in the aggregate and saves it. `Close()` requests cancellation. The stream contract (rewritten with a mutex + event queue + broadcast): while the stream is open and its context is not cancelled, `emit` blocks when the queue (buffer 8) is full (backpressure) and preserves full event order; after `Close()` or context cancellation `emit` never blocks — non-terminal events are dropped when the queue is full, terminal events are preserved (replacing the oldest queued event if needed); `Recv()` drains the queue and then returns `io.EOF`. Therefore draining the old `ReplyStream` is no longer required to release the per-conversation lock; `voice/app` still drains to the terminal event/`io.EOF` to observe settlement and order terminal events before `SendMessage`/`RecordAssistantMessage`. `RecordAssistantMessage` is the direct-assistant-message API (no `ChatModel` generation, no user message): it validates non-empty text, respects the "≤1 active generation" invariant (`ErrGenerationInProgress` if a generation is still active) and records a completed assistant message; `voice/app` uses it for the arbiter's `retort` after cancelling the previous generation. When the model returns `FinishToolCalls`, the service runs the tool loop: it accumulates `ChatChunk.ToolCalls` by index, executes the calls through the registry (unknown tool / invalid arguments / tool error → error tool result returned to the model), appends the transient assistant tool-call message and tool-result messages to the request, and calls `ChatModel.Stream` again (max 4 rounds; exceeding → `ReplyFailed`). When a tool succeeds its `ToolResult.Events` are emitted on the active stream; terminal kinds (`done`/`failed`/`cancelled`) in `ToolResult.Events` are filtered out and logged with a warning. Text streamed in a tool-call round stays a visible part of the same assistant message: deltas are emitted as `ReplyDelta` and saved as they arrive, the round's text is also carried in the transient assistant tool-call message's `Content` alongside `ToolCalls`, and the assistant message is completed once with all its streamed text (`ReplyDone` carries that concatenated text). Only the assistant tool-call message and the tool-result messages in the follow-up requests are transient — they are not persisted in the aggregate or SQLite. A stream that ends with accumulated tool-call fragments but without `FinishToolCalls`, or `FinishToolCalls` with no calls, moves the reply to `ReplyFailed` (the message becomes `failed`) instead of completing and silently dropping the calls. The built-in `create_conversation` tool creates a dialogue via the normal path and returns `ReplyConversationCreated` in `ToolResult.Events` (emitted on the active stream as soon as it is executed; UI event `conversation.created {conversationId, title}`). `Directive` is prepended/appended to the effective system prompt for that turn only and is never stored in `Conversation`. `CancelGeneration` cancels the active generation (terminal event still delivered on the stream); the UI driver decides on its own how to deliver `ReplyEvent` to the frontend (Wails events). `Shutdown` stops accepting new operations, cancels active generations and waits for in-flight work; `RecoverInterruptedGenerations` runs once at startup after migrations: it lists conversations, moves `pending`/`streaming` assistant messages to `failed` with reason `"interrupted by restart"` and saves them; a list failure is fatal (returned), while errors on individual/corrupt conversations are logged and skipped. The `voice/app` dialogue adapter consumes `ReplyConversationCreated` to switch the voice session's `conversationId`.

Switching the active engine: `SendMessage` gets the current `ModelProfile` through `ProfileProvider`, builds the engine `chat.Build(ctx, profile.LLMProfile)` for that turn and opens `Stream`. The `ReplyStream` owns the instance: on a terminal event, error or `Close` it closes the `ChatStream` and calls `ChatModel.Close()`. Therefore the active turn keeps running on the old instance, while a profile change in settings applies to the next turn; the old engine is closed when its last stream finishes/is cancelled. The same principle applies to `TranscriberFactory`/`SynthesizerFactory` in `voice/app`: the `ProfileID` is taken from `voice/ports.ActiveAudioProfiles` on a voice turn (see the "Active STT/TTS profiles" section). The tool registry is created once in `conversation/app.NewService` (built-in `create_conversation` + `WithTools` overlay), not per turn and not in the composition root.

## Functional Options

Used for adapter and service constructors when there are optional dependencies/settings; domain constructors and VOs take required arguments explicitly.

```go
type Option func(*config)

type config struct {
    httpClient *http.Client
    logger     *slog.Logger
    timeout    time.Duration
}

func WithHTTPClient(c *http.Client) Option { return func(cfg *config) { cfg.httpClient = c } }
func WithLogger(l *slog.Logger) Option     { return func(cfg *config) { cfg.logger = l } }
func WithTimeout(d time.Duration) Option   { return func(cfg *config) { cfg.timeout = d } }

func NewOpenAI(cfg OpenAIConfig, opts ...Option) (*OpenAI, error) {
    c := config{httpClient: http.DefaultClient, logger: slog.Default(), timeout: 30 * time.Second}
    for _, opt := range opts {
        opt(&c)
    }
    // validate cfg, build the client
}
```

Rules: options are applied only in the constructor; zero values have safe defaults; `Option` does not return an error (validation happens in the constructor); `WithHTTPClient(server.Client())` is enough for tests.

## Cancellations, timeouts, errors

- Every I/O call accepts `ctx`; adapters pass it through to `http.NewRequestWithContext`, ONNX calls check `ctx.Err()` before/after a frame, audio loops terminate on `Close`/`ctx.Done()`.
- Retries are not inside ports but in the adapter, only for idempotent GETs/minor network failures; LLM streaming is not retried automatically (the planned OpenCode tool would use request IDs for idempotency).
- Errors are wrapped with context (`op`, `id`) and contain no secrets and no full user text in logs.
