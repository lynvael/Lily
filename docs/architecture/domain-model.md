# Domain model

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

The model is behavioral: aggregate state is closed, changes go only through methods that check invariants. The Go snippets below are a guide for implementation, not finished code. Domain events are facts of the past; they accumulate in the aggregate and are collected by the application (`PullEvents`); no message broker is introduced in the MVP. Streaming deltas are a transport event, not a domain one.

Identifiers: `ConversationID`, `MessageID`, `VoiceSessionID`, `BindingID` — string VOs with prefixes (`conv_`, `msg_`, `vs_`, `bind_`) and UUIDv7 inside; generation — `NewXxxID()` (in `conversation/domain` — `NewConversationID() (ConversationID, error)` and `NewMessageID() (MessageID, error)`), parsing/validation — `ParseConversationID`/`ParseMessageID` and `Validate()`. VOs are validated in the constructor.

## Context `conversation` (core)

### Value objects

```go
package domain

type ConversationID string
type MessageID string

type Role string

const (
    RoleUser      Role = "user"
    RoleAssistant Role = "assistant"
    RoleSystem    Role = "system"
)

type GenerationParams struct {
    Temperature      float64   // 0..2; default 0.7
    TopP             float64   // (0..1]; default 1
    TopK             int       // >= 0; 0 = not set
    MaxTokens        int       // > 0
    PresencePenalty  float64   // -2..2
    FrequencyPenalty float64   // -2..2
    Stop             []string  // up to 4 strings
    Seed             *int64
}

func DefaultGenerationParams() GenerationParams
func (p GenerationParams) Validate() error // ErrInvalidGenerationParams with a reason

type ModelProfile struct {
    LLMProfile   engines.ProfileID // reference to an EngineProfile of kind llm
    SystemPrompt string
    Params       GenerationParams
}

func (p ModelProfile) Validate() error // ErrInvalidModelProfile (empty LLMProfile) or ErrInvalidGenerationParams
```

`ModelProfile` belongs to the core domain language (`conversation/domain`), but is stored and edited by the `Settings` aggregate (see below and [contexts.md](contexts.md)).

### Aggregate `Conversation`

Root of the aggregate. Stores messages in full; persistence — SQLite via `ConversationRepository` (`adapters/persistence/sqlite`, schema and migrations — [persistence.md](persistence.md)); the whole aggregate is loaded into memory for operations and saved by the application after every change.

```go
type MessageStatus string

const (
    MessagePending   MessageStatus = "pending"
    MessageStreaming MessageStatus = "streaming"
    MessageCompleted MessageStatus = "completed"
    MessageFailed    MessageStatus = "failed"
    MessageCancelled MessageStatus = "cancelled"
)

type Message struct {
    id        MessageID
    role      Role
    content   string
    status    MessageStatus
    createdAt time.Time
    updatedAt time.Time
}

func (m Message) ID() MessageID
func (m Message) Role() Role
func (m Message) Text() string
func (m Message) Status() MessageStatus
func (m Message) CreatedAt() time.Time
func (m Message) UpdatedAt() time.Time

type Conversation struct {
    id        ConversationID
    title     string
    createdAt time.Time
    updatedAt time.Time
    messages  []Message
    events    []Event
}

func NewConversation(id ConversationID, title string, now time.Time) (*Conversation, error)
// RestoreConversation restores the aggregate from persistence: validates ID/title,
// roles/statuses, and the invariant "≤1 active generation"; emits no events (PullEvents is empty).
func RestoreConversation(id ConversationID, title string, createdAt, updatedAt time.Time, messages []Message) (*Conversation, error)
func RestoreMessage(id MessageID, role Role, content string, status MessageStatus, createdAt, updatedAt time.Time) (Message, error)
func (c *Conversation) ID() ConversationID
func (c *Conversation) Title() string
func (c *Conversation) CreatedAt() time.Time
func (c *Conversation) UpdatedAt() time.Time
func (c *Conversation) Messages() []Message // copy of the slice
// Message returns a copy of the message by ID; ok=false if the message is not found.
func (c *Conversation) Message(id MessageID) (Message, bool)

func (c *Conversation) AppendUserMessage(id MessageID, text string, now time.Time) (Message, error)
func (c *Conversation) BeginAssistantReply(id MessageID, now time.Time) (Message, error)
// StartAssistantStreaming moves pending → streaming; a technical transition with no event.
func (c *Conversation) StartAssistantStreaming(id MessageID, now time.Time) error
func (c *Conversation) AppendAssistantDelta(id MessageID, delta string, now time.Time) error
func (c *Conversation) CompleteAssistantReply(id MessageID, now time.Time) error
func (c *Conversation) FailAssistantReply(id MessageID, reason string, now time.Time) error
func (c *Conversation) CancelAssistantReply(id MessageID, now time.Time) error
func (c *Conversation) Rename(title string, now time.Time) error
func (c *Conversation) PullEvents() []Event
```

**Invariants and behavior**
- The title after `strings.TrimSpace` is non-empty and no longer than 200 characters; `NewConversation` and `Rename` reject an empty/overlong title with `ErrInvalidTitle`. Substitution of the default title (for example, `"New conversation"`) is done by the application before calling the method, if needed.
- User text is non-empty after trim; the message is created immediately in `MessageCompleted`.
- A dialogue has at most one active generation: `BeginAssistantReply` returns `ErrGenerationInProgress` if there is a message in `MessagePending` or `MessageStreaming`. Only an assistant reply may be active (`RestoreMessage`/`RestoreConversation` also reject pending/streaming on a non-assistant message and more than one active generation).
- `BeginAssistantReply` creates an assistant message in `MessagePending` and records `AssistantReplyStarted`; `StartAssistantStreaming` moves `pending` → `streaming` with no domain event (a technical transition, allowed only from `pending`, otherwise `ErrInvalidMessageState`).
- `AppendAssistantDelta` is allowed only for a message in `MessageStreaming` and a non-empty delta; an empty delta is ignored; text accumulates.
- `CompleteAssistantReply` moves `streaming` → `completed` and records `AssistantReplyCompleted`; an empty final text is allowed (the model returned an empty reply), but `CompleteAssistantReply`/`FailAssistantReply`/`CancelAssistantReply` from `completed` are forbidden (`ErrInvalidMessageState`).
- `FailAssistantReply` (`streaming` → `failed`) stores the reason in the event; `CancelAssistantReply` (`pending`/`streaming` → `cancelled`). Repeating the same transition is forbidden with a state error.
- Any change updates `updatedAt`; the message history is not reordered.
- `Messages()` and `Message(id)` return copies so that external code cannot mutate the aggregate.

Assistant message status transitions:

| From | Method | To | Event |
|---|---|---|---|
| — | `BeginAssistantReply` | `pending` | `AssistantReplyStarted` |
| `pending` | `StartAssistantStreaming` | `streaming` | — |
| `streaming` | `AppendAssistantDelta` | `streaming` | — |
| `streaming` | `CompleteAssistantReply` | `completed` | `AssistantReplyCompleted` |
| `streaming` | `FailAssistantReply` | `failed` | `AssistantReplyFailed` |
| `pending`, `streaming` | `CancelAssistantReply` | `cancelled` | `AssistantReplyCancelled` |

A user message is created immediately in `completed`; `pending`/`streaming` occur only on assistant messages. Messages in `failed`/`cancelled`/`completed` never change again.

### Domain events (`conversation/domain`)

```go
type Event interface{ isConversationEvent() }

type ConversationCreated struct {
    ConversationID ConversationID
    Title          string
    OccurredAt     time.Time
}

type UserMessageAdded struct {
    ConversationID ConversationID
    MessageID      MessageID
    Text           string
    OccurredAt     time.Time
}

type AssistantReplyStarted struct {
    ConversationID ConversationID
    MessageID      MessageID
    OccurredAt     time.Time
}

type AssistantReplyCompleted struct {
    ConversationID ConversationID
    MessageID      MessageID
    Text           string
    OccurredAt     time.Time
}

type AssistantReplyFailed struct {
    ConversationID ConversationID
    MessageID      MessageID
    Reason         string
    OccurredAt     time.Time
}

type AssistantReplyCancelled struct {
    ConversationID ConversationID
    MessageID      MessageID
    OccurredAt     time.Time
}
```

### Domain errors

`ErrInvalidTitle`, `ErrEmptyMessage`, `ErrGenerationInProgress`, `ErrMessageNotFound`, `ErrInvalidMessageState`, `ErrInvalidGenerationParams`, `ErrInvalidModelProfile` — sentinel errors of the `conversation/domain` package; wrapped via `fmt.Errorf("%w: ...", err)`. Consumers check with `errors.Is`. `ModelProfile.Validate` returns `ErrInvalidModelProfile` on an empty `LLMProfile` and passes through `ErrInvalidGenerationParams` from `GenerationParams.Validate`.

## Context `settings` (supporting)

```go
package domain

import (
    "time"

    convdomain "github.com/lynvael/Lily/internal/conversation/domain"
    "github.com/lynvael/Lily/internal/engines"
)

type Settings struct {
    defaultModel convdomain.ModelProfile // ModelProfile from the conversation core domain
    sttProfile   engines.ProfileID       // active STT profile; "" = not selected
    ttsProfile   engines.ProfileID       // active TTS profile; "" = not selected
    updatedAt    time.Time
    events       []Event
}

func NewSettings(now time.Time) Settings
// RestoreSettings restores settings from persistence without events;
// an empty LLMProfile is allowed (no model selected yet), a non-empty one is validated.
func RestoreSettings(defaultModel convdomain.ModelProfile, stt, tts engines.ProfileID, updatedAt time.Time) (Settings, error)
func (s *Settings) DefaultModel() convdomain.ModelProfile
func (s *Settings) STTProfile() engines.ProfileID
func (s *Settings) TTSProfile() engines.ProfileID
func (s *Settings) UpdatedAt() time.Time
func (s *Settings) UpdateDefaultModel(p convdomain.ModelProfile, now time.Time) error
func (s *Settings) SelectSTTProfile(id engines.ProfileID, now time.Time) error
func (s *Settings) SelectTTSProfile(id engines.ProfileID, now time.Time) error
func (s *Settings) PullEvents() []Event
```

**Invariants**
- `NewSettings` creates empty settings (`defaultModel.LLMProfile == ""`, STT/TTS profiles not selected).
- `UpdateDefaultModel` validates `ModelProfile` (`ErrInvalidModelProfile` on an empty `LLMProfile`, `ErrInvalidGenerationParams` on invalid sampling parameters); the existence of the LLM profile is checked by the application layer (`settings/app` via `ProfileLookup`).
- `SelectSTTProfile`/`SelectTTSProfile` allow an empty ID (engine off/not selected); the existence of a non-empty ID is checked by the application layer against the configuration (`engines`), not by the aggregate.
- `RestoreSettings` emits no events (`PullEvents()` is empty); an invalid non-empty `defaultModel` is rejected.
- Events: `SettingsUpdated{Field, OccurredAt}`; `Field` values — `FieldDefaultModel = "defaultModel"`, `FieldSTTProfile = "sttProfile"`, `FieldTTSProfile = "ttsProfile"`.
- Engine profiles (`engines.Profile`) are configuration data (koanf), not part of the `Settings` aggregate (see [engines.md](engines.md)). The `Settings` aggregate is saved as a JSON file (`adapters/settings/file`, path — [project-structure.md](project-structure.md#configuration-and-environment)).

## Context `voice` (core)

### Value objects

```go
package domain

type VoiceSessionID string

type SpeechSegment struct {
    Samples    []float32 // PCM float32, mono, normalized to [-1, 1]
    SampleRate int       // must be 16000
    StartedAt  time.Duration // offset from the start of the session
}

func NewSpeechSegment(samples []float32, sampleRate int, startedAt time.Duration) (SpeechSegment, error)
func (s SpeechSegment) Duration() time.Duration

type Transcript struct {
    Text       string // trimmed, non-empty
    Language   string // BCP-47 or ""
}

func NewTranscript(text, language string) (Transcript, error)
```

`NewSpeechSegment` rejects an empty buffer and `sampleRate != 16000` (`ErrInvalidSegment`); audio is copied. `NewTranscript` rejects empty text after trim (`ErrEmptyTranscript`).

### Aggregate `VoiceSession`

State of the voice loop. The aggregate does not hold a reference to the dialogue (`ConversationID`): the `VoiceSessionID → ConversationID` mapping is kept by the `voice/app` application so that the domain does not depend on `conversation/domain`.

```go
type VoiceState string

const (
    VoiceIdle         VoiceState = "idle"
    VoiceListening    VoiceState = "listening"
    VoiceCapturing    VoiceState = "capturing"
    VoiceTranscribing VoiceState = "transcribing"
    VoiceThinking     VoiceState = "thinking"
    VoiceSpeaking     VoiceState = "speaking"
)

type VoiceSession struct {
    id          VoiceSessionID
    state       VoiceState
    startedAt   time.Time
    segment     *SpeechSegment // current segment during the transcribing/thinking stages
    transcript  string         // last recognized text
    events      []Event
}

func NewVoiceSession(id VoiceSessionID, now time.Time) (*VoiceSession, error) // state idle
func (v *VoiceSession) ID() VoiceSessionID
func (v *VoiceSession) State() VoiceState

func (v *VoiceSession) Start(now time.Time) error                        // idle → listening
func (v *VoiceSession) SpeechStarted(now time.Time) error                // listening → capturing
func (v *VoiceSession) SpeechEnded(seg SpeechSegment, now time.Time) error // capturing → transcribing
func (v *VoiceSession) SpeechDiscarded(now time.Time) error              // capturing → listening
func (v *VoiceSession) TranscriptReady(t Transcript, now time.Time) error // transcribing → thinking
func (v *VoiceSession) TranscriptionFailed(now time.Time) error          // transcribing → listening
func (v *VoiceSession) SpeakingStarted(now time.Time) error              // thinking → speaking
func (v *VoiceSession) SpeakingFinished(now time.Time) error             // speaking → listening
func (v *VoiceSession) ReplyFailed(now time.Time) error                  // thinking → listening
func (v *VoiceSession) Stop(now time.Time) error                         // any → idle
func (v *VoiceSession) PullEvents() []Event
```

**Invariants**
- All transitions strictly follow the table above; an invalid transition returns `ErrInvalidStateTransition` with the pair of states. `Stop` from `idle` is a no-op with no event and no error.
- `Start` is called when the microphone is enabled by a button in the UI (MVP voice UX), `Stop` — when it is disabled; playback volume is a setting of the application/audio adapter and is not part of the `VoiceSession` state.
- `SpeechEnded` accepts only a valid `SpeechSegment` and keeps it until `TranscriptReady`/`TranscriptionFailed`; `TranscriptReady` clears the segment.
- `TranscriptReady` is allowed only from `transcribing` and with a valid `Transcript`.
- The default mode is half-duplex: during `speaking` capture is paused. The MVP has no `speaking → capturing` transition: for future barge-in, add a method `Interrupted(now)` (`speaking → capturing`) and cancellation of the LLM/TTS/playback contexts in `voice/app`; the current table does not contain it. Wake-word is a future trigger for `Start`/session start and is absent in the MVP (more in [audio-pipeline.md](audio-pipeline.md)).
- `Stop` from any state (except `idle`) → `idle`, clears the segment and emits `VoiceSessionStopped`.
- Audio is not stored at all: segments and clips live in bounded in-memory buffers; a temporary spool in the Temp folder when memory is short is an optional future mechanism ([audio-pipeline.md](audio-pipeline.md)).

### Domain events (`voice/domain`)

`VoiceSessionStarted{SessionID, OccurredAt}`, `SpeechStarted{SessionID, OccurredAt}`, `SpeechSegmentCaptured{SessionID, Segment, OccurredAt}`, `TranscriptReady{SessionID, Transcript, OccurredAt}`, `SpeakingStarted{SessionID, OccurredAt}`, `SpeakingFinished{SessionID, OccurredAt}`, `VoiceSessionStopped{SessionID, OccurredAt}`.

### Voice UX (boundaries)

The reference is OpenAI's voice mode. MVP: mic on/off button (`voice/app.Service.Start`/`Stop` → `VoiceSession.Start`/`Stop`), playback volume control, half-duplex by default. Target future features: barge-in (the user's voice during `speaking` cancels the LLM/TTS/playback and moves the session `speaking → capturing` via `Interrupted`) and wake-word (an alternative trigger for starting a session). Pipeline and cancellation details — [audio-pipeline.md](audio-pipeline.md).

## Context `integrations` (supporting)

```go
package domain

import (
    "time"

    convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

type BindingID string

type ChannelKind string

const (
    ChannelDiscord  ChannelKind = "discord"
    ChannelOpenCode ChannelKind = "opencode"
)

type ChannelBinding struct {
    id             BindingID
    channel        ChannelKind
    externalRef    string                   // Discord: channel/user key; OpenCode: session ID
    conversationID convdomain.ConversationID // ID type of the conversation core domain
    createdAt      time.Time
    events         []Event
}

func NewChannelBinding(id BindingID, channel ChannelKind, externalRef string, convID convdomain.ConversationID, now time.Time) (*ChannelBinding, error)
// RestoreChannelBinding restores a binding from persistence without domain events.
func RestoreChannelBinding(id BindingID, channel ChannelKind, externalRef string, convID convdomain.ConversationID, createdAt time.Time) (*ChannelBinding, error)
func (b *ChannelBinding) ID() BindingID
func (b *ChannelBinding) Channel() ChannelKind
func (b *ChannelBinding) ExternalRef() string
func (b *ChannelBinding) ConversationID() convdomain.ConversationID
func (b *ChannelBinding) CreatedAt() time.Time
func (b *ChannelBinding) PullEvents() []Event
```

**Invariants**: `channel` is one of the known values, `externalRef` is non-empty after trim, `conversationID` is non-empty. The pair `(channel, externalRef)` is unique within the repository; a binding is immutable (rebinding = a new binding). Events: `ChannelBound`, `ChannelUnbound`. Storage — SQLite via `ChannelBindingRepository` (`adapters/persistence/sqlite`, [persistence.md](persistence.md)).

## Summary of invariants and transaction boundaries

| Aggregate | Consistency boundary | Key invariant |
|---|---|---|
| `Conversation` | one dialogue | ≤ 1 active generation; valid message status transitions |
| `VoiceSession` | one voice session | strict state machine; segment only 16 kHz mono |
| `Settings` | application settings | valid `ModelProfile`; selected profiles exist (checked in app) |
| `ChannelBinding` | one binding | uniqueness of `(channel, externalRef)`, immutability |

Repositories and ports — in [ports.md](ports.md); engine registration — in [engines.md](engines.md).
