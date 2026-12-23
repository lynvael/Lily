# Ports and contracts

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

Principle: the interface is declared by the **consumer** (in its own ports package), the adapter implements it and imports the port. All I/O operations accept `context.Context`; context cancellation must interrupt waiting/streaming and return `ctx.Err()` (or an error wrapping it). The signatures below are the reference for implementation. Domain types and invariants are in [domain-model.md](domain-model.md), the engine registry is in [engines.md](engines.md).

## `conversation/ports` — LLM

```go
package ports

import (
    "context"
    "errors"
    "io"
    "time"

    "github.com/lynvael/Lily/internal/conversation/domain"
    "github.com/lynvael/Lily/internal/engines"
)

type ChatMessage struct {
    Role    domain.Role
    Content string
}

type ChatRequest struct {
    SystemPrompt string
    Messages     []ChatMessage // conversation history without system
    Params       domain.GenerationParams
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
    TextDelta    string       // may be empty
    FinishReason FinishReason // set only in the final chunk
    Usage        *TokenUsage  // if the provider returned usage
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

The adapter must return unpacked PCM (request PCM/WAV from the provider, not mp3); resampling to the playback device is done by the audio pipeline. Zero-valued request fields mean "take the default from the profile configuration" (engine-specific parameters are in `Profile.Params`); for `omnivoice` these are `instructions`/`language`/`response_format` etc. (see [engines.md](engines.md)). One synthesis — one `AudioClip`; size limits and the phrase queue are in `voice/app`. Streaming TTS is future: a separate `StreamingSynthesizer` interface with `AudioClipStream` (`Recv() (AudioChunk, error)` / `Close() error`).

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

Semantics: an empty `ProfileID` = no engine selected → the implementation returns `ErrNoActiveProfile` (not an empty string with `nil`). Before a voice turn, `voice/app` gets the active `ProfileID`s through `ActiveAudioProfiles`, then calls `TranscriberFactory.Build(ctx, profileID)` / `SynthesizerFactory.Build(ctx, profileID)`; the factories assemble the engine strictly by the passed `ProfileID`. A profile change in settings applies to the next turn; on `ErrNoActiveProfile` the turn fails and the session returns to `listening`.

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
```

The port deliberately returns a probability rather than a "speech start/end" decision: thresholds, minimum duration and segment stitching are a domain/application rule, so they are tested without ONNX. Silero details — [audio-pipeline.md](audio-pipeline.md).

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

type PlaybackRequest struct {
    SampleRate int
    Channels   int
}

type PlaybackStream interface {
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

The pipeline converts rate/channels itself: capture yields the native rate, resampling to 16 kHz mono happens in `internal/audio`; before playback PCM is converted to `PlaybackRequest`. `voice/app.Service` gives the UI control of the voice UX: microphone on/off (`Start`/`Stop` → `VoiceSession.Start`/`Stop`), volume (`SetVolume`), and the `VoiceSession` state stream (details — [audio-pipeline.md](audio-pipeline.md)). Future groundwork: barge-in — a separate capture context during `speaking` and an `Interrupted` method; wake-word — a separate trigger on top of `AudioInput`; streaming `StreamingTranscriber`/`StreamingSynthesizer` — separate interfaces that do not change the current ports.

## `settings/ports` — settings storage

```go
package ports

import (
    "context"
    "errors"

    "github.com/lynvael/Lily/internal/settings/domain"
)

type SettingsStore interface {
    Load(ctx context.Context) (domain.Settings, error)
    Save(ctx context.Context, s domain.Settings) error
}

var ErrSettingsNotFound = errors.New("settings not found") // Load returns defaults provided by the adapter/application
```

The MVP adapter is `adapters/settings/file` (JSON in the config directory, atomic write). Engine profiles (`engines.Profile`) are loaded by `platform/config` (koanf: JSON + `.env`/env) and passed to `settings/app`/the composition root.

## `integrations/ports` — channel bindings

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

The implementation is `adapters/persistence/sqlite` (the same DB as conversations; the `(channel, external_ref)` uniqueness — [persistence.md](persistence.md)); SQL execution and the `ListByChannel` order are described there as well. The channel's outgoing transport (Discord, OpenCode) is declared in `integrations/ports` as needed (for example, `ChannelResponder`) and implemented by the integration adapter.

## Platform ports

```go
package secrets

type SecretResolver interface {
    Resolve(ctx context.Context, ref string) (string, error)
}
```

`ref` is the secret name (for example, an environment variable name). In the MVP — an implementation over environment variables and the `.env` file (gitignored; the repository only contains `.env.example`), loaded via koanf parsers/dotenv + providers/env: `SecretResolver` reads `.env` and env, with environment variables taking priority. Future: OS keyring (one line in the context — same interface, different adapter). Secret values are not logged and do not end up in profiles on disk. The interface structurally matches `engines.SecretResolver` (declared by the consumer in [engines.md](engines.md)); the `platform/secrets` adapter satisfies both.

## Cross-context contracts (app API)

Consumers (voice, integrations, UI) call the public API of `conversation/app`; domain and repositories are not exposed outward.

```go
package app

type ReplyEventKind string

const (
    ReplyStarted ReplyEventKind = "started"
    ReplyDelta   ReplyEventKind = "delta"
    ReplyDone    ReplyEventKind = "done"
    ReplyFailed  ReplyEventKind = "failed"
    ReplyCancelled ReplyEventKind = "cancelled"
)

type ReplyEvent struct {
    Kind      ReplyEventKind
    MessageID domain.MessageID
    Delta     string
    Text      string // set in ReplyDone
    Err       error  // set in ReplyFailed
}

type ReplyStream interface {
    Recv() (ReplyEvent, error) // io.EOF after the terminal event
    Close() error              // cancels generation
}

type SendMessageCommand struct {
    ConversationID domain.ConversationID
    Text           string
}

type Service struct { /* ... */ }

func NewService(store ports.ConversationRepository, chat ports.ChatModelFactory, profiles ports.ProfileProvider, opts ...Option) *Service
func (s *Service) CreateConversation(ctx context.Context, title string) (domain.Conversation, error)
func (s *Service) SendMessage(ctx context.Context, cmd SendMessageCommand) (ReplyStream, error)
func (s *Service) GetConversation(ctx context.Context, id domain.ConversationID) (domain.Conversation, error)
func (s *Service) ListConversations(ctx context.Context) ([]ports.ConversationSummary, error)
func (s *Service) CancelGeneration(ctx context.Context, id domain.ConversationID) error

// External turn — the answer is generated not by ChatModel but by an external system
// (OpenCode bridge): app only routes messages through the aggregate invariants.
type BeginExternalTurnCommand struct {
    ConversationID domain.ConversationID
    UserText       string
}

type ExternalTurn interface {
    MessageID() domain.MessageID
    AppendDelta(delta string) error
    Complete(text string) error
    Fail(reason string) error
    Cancel() error
}

func (s *Service) BeginExternalTurn(ctx context.Context, cmd BeginExternalTurnCommand) (ExternalTurn, error)
```

`SendMessage` creates a reply "placeholder" (assistant `pending`) and returns a `ReplyStream`; while the stream is being read, the service translates `ChatChunk.TextDelta` into `ReplyDelta`, and on completion records `complete/fail/cancel` in the aggregate and saves it. `Close` on the stream cancels the generation context. The UI driver decides on its own how to deliver `ReplyEvent` to the frontend (Wails events). Similarly, `voice/app` and `integrations/app` provide their own public services by the same rules.

Switching the active engine: `SendMessage` gets the current `ModelProfile` through `ProfileProvider`, builds the engine `chat.Build(ctx, profile.LLMProfile)` for that turn and opens `Stream`. The `ReplyStream` owns the instance: on a terminal event, error or `Close` it closes the `ChatStream` and calls `ChatModel.Close()`. Therefore the active turn keeps running on the old instance, while a profile change in settings applies to the next turn; the old engine is closed when its last stream finishes/is cancelled. The same principle applies to `TranscriberFactory`/`SynthesizerFactory` in `voice/app`: the `ProfileID` is taken from `voice/ports.ActiveAudioProfiles` on a voice turn (see the "Active STT/TTS profiles" section).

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
- Retries are not inside ports but in the adapter, only for idempotent GETs/minor network failures; LLM streaming and the prompt in OpenCode are not retried automatically (idempotency is via request IDs, see integrations).
- Errors are wrapped with context (`op`, `id`) and contain no secrets and no full user text in logs.
