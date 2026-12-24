# Domain model

Status: up to date (agreed 2026-12-23; updated 2026-12-24 for streaming TTS, decision context budget, derived secret references, audit-fix notes, echo cancellation, user-facing noise suppression toggle/dB level, audio device settings and the microphone level monitor)
Date: 2026-12-24

The model is behavioral: aggregate state is closed, changes go only through methods that check invariants. The Go snippets below are a guide for implementation, not finished code. Domain events are facts of the past; they accumulate in the aggregate and are collected by the application (`PullEvents`); no message broker is introduced in the MVP. Currently application services drain the emitted events without external subscribers/consumers (the event mechanism is kept for future use; no outbox/broker) — an accepted trade-off for now. Streaming deltas are a transport event, not a domain one.

Identifiers: `ConversationID`, `MessageID`, `VoiceSessionID` are implemented string VOs with prefixes (`conv_`, `msg_`, `vs_`) and UUIDv7 inside (`github.com/google/uuid`); `BindingID` (`bind_`) is planned and absent from the MVP code (there is no `internal/integrations` yet). Generation — `NewXxxID()` (in `conversation/domain` — `NewConversationID() (ConversationID, error)` and `NewMessageID() (MessageID, error)`), parsing/validation — `ParseConversationID`/`ParseMessageID` and `Validate()`. VOs are validated in the constructor.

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
    RoleTool      Role = "tool" // transient tool-result role in provider requests; never stored in Conversation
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
func (p GenerationParams) Validate() error // ErrInvalidGenerationParams with a reason; rejects NaN/Inf floats

type ModelProfile struct {
    LLMProfile   engines.ProfileID // reference to an EngineProfile of kind llm
    SystemPrompt string
    Params       GenerationParams
}

func (p ModelProfile) Validate() error // ErrInvalidModelProfile (empty LLMProfile) or ErrInvalidGenerationParams
```

`ModelProfile` belongs to the core domain language (`conversation/domain`), but is stored and edited by the `Settings` aggregate (see below and [contexts.md](contexts.md)). `GenerationParams.Validate` also rejects non-finite floating-point values (`NaN`, `±Inf`) for temperature, top-p and penalties.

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
// AppendAssistantMessage records a completed assistant message without a user message
// or streaming generation (used for the voice arbiter retort / direct assistant inserts):
// text must be non-empty after trim (ErrEmptyMessage) and no generation may be active
// (ErrGenerationInProgress); emits AssistantReplyCompleted.
func (c *Conversation) AppendAssistantMessage(id MessageID, text string, now time.Time) (Message, error)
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
- The title after `strings.TrimSpace` is non-empty and no longer than 200 runes; `NewConversation` and `Rename` reject an empty/overlong title with `ErrInvalidTitle`. Substitution of the default title (for example, `"New conversation"`) is done by the application before calling the method, if needed.
- User text is non-empty after trim; the message is created immediately in `MessageCompleted`.
- `AppendAssistantMessage` creates an assistant message immediately in `MessageCompleted` from non-empty trimmed text (empty → `ErrEmptyMessage`), only when no generation is active (pending/streaming → `ErrGenerationInProgress`), and records `AssistantReplyCompleted`; the application exposes it as `conversation/app.RecordAssistantMessage(ctx, conversationID, text) (MessageID, error)` for direct assistant inserts. The voice arbiter's `retort` no longer uses it: a retort is a normal generated assistant reply ([ADR-0010](../decisions/0010-decision-model-arbiter.md)).
- A dialogue has at most one active generation: `BeginAssistantReply` returns `ErrGenerationInProgress` if there is a message in `MessagePending` or `MessageStreaming`. Only an assistant reply may be active (`RestoreMessage`/`RestoreConversation` also reject pending/streaming on a non-assistant message and more than one active generation).
- `BeginAssistantReply` creates an assistant message in `MessagePending` and records `AssistantReplyStarted`; `StartAssistantStreaming` moves `pending` → `streaming` with no domain event (a technical transition, allowed only from `pending`, otherwise `ErrInvalidMessageState`).
- `AppendAssistantDelta` is allowed only for a message in `MessageStreaming` and a non-empty delta; an empty delta is ignored; text accumulates.
- `CompleteAssistantReply` moves `streaming` → `completed` and records `AssistantReplyCompleted`; an empty final text is allowed (the model returned an empty reply), but `CompleteAssistantReply`/`FailAssistantReply`/`CancelAssistantReply` from `completed` are forbidden (`ErrInvalidMessageState`).
- `FailAssistantReply` (`pending` or `streaming` → `failed`) stores the reason in the event; `CancelAssistantReply` (`pending`/`streaming` → `cancelled`). Repeating the same transition is forbidden with a state error. `conversation/app.RecoverInterruptedGenerations` uses `FailAssistantReply` at startup: after migrations and before services/UI it marks assistant replies left `pending`/`streaming` by a previous process as `failed` with reason `"interrupted by restart"` (a list failure is returned as an error; a corrupt/unsaveable conversation is logged and skipped).
- Any change updates `updatedAt`; the message history is not reordered.
- `Messages()` and `Message(id)` return copies so that external code cannot mutate the aggregate.

Assistant message status transitions:

| From | Method | To | Event |
|---|---|---|---|
| — | `BeginAssistantReply` | `pending` | `AssistantReplyStarted` |
| `pending` | `StartAssistantStreaming` | `streaming` | — |
| `streaming` | `AppendAssistantDelta` | `streaming` | — |
| `streaming` | `CompleteAssistantReply` | `completed` | `AssistantReplyCompleted` |
| `pending`, `streaming` | `FailAssistantReply` | `failed` | `AssistantReplyFailed` |
| `pending`, `streaming` | `CancelAssistantReply` | `cancelled` | `AssistantReplyCancelled` |

A user message is created immediately in `completed`; `pending`/`streaming` occur only on assistant messages. Messages in `failed`/`cancelled`/`completed` never change again. `RoleTool` messages and assistant tool-call requests are transient in `conversation/app` during a single turn (provider protocol only) and are never stored in the `Conversation` aggregate; the tool loop, `AppTool` registry and `create_conversation` events are described in [ports.md](ports.md) and [ADR-0006](../decisions/0006-app-tools.md).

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

Two aggregates: `Settings` (selected profiles, arbiter prompts, voice preferences) and `ProfileCatalog` (engine profile catalog, in a separate file `profile.go`, [ADR-0009](../decisions/0009-profiles-and-secrets.md)).

```go
package domain

import (
    "time"

    convdomain "github.com/lynvael/Lily/internal/conversation/domain"
    "github.com/lynvael/Lily/internal/engines"
)

type Settings struct {
    defaultModel        convdomain.ModelProfile // ModelProfile from the conversation core domain
    sttProfile          engines.ProfileID       // active STT profile; "" = not selected
    ttsProfile          engines.ProfileID       // active TTS profile; "" = not selected
    arbiterProfileID    engines.ProfileID       // active decision profile for the arbiter; "" = no arbiter
    arbiterSystemPrompt string                  // custom decision prompt; "" = built-in default
    arbiterRetortPrompt string                  // custom retort directive; "" = built-in default
    playbackVolume      float64                 // [0,1]; default 1.0 (100%)
    ttsVoice            string                  // free text; "" = engine/profile default
    bargeIn             bool                    // voice barge-in during speaking (hands-free with AEC); default false
    noiseSuppression    bool                    // AEC preprocessor noise/residual-echo suppression; default true
    noiseSuppressionDb  int                     // maximum suppression ceiling in dB (0..40); default 15
    audioInputDevice    string                  // opaque capture device ID; "" = system default
    audioOutputDevice   string                  // opaque playback device ID; "" = system default
    updatedAt           time.Time
    events              []Event
}

func NewSettings(now time.Time) Settings
// RestoreSettings restores settings from persistence without events;
// an empty LLMProfile is allowed (no model selected yet), a non-empty one is validated;
// prompts are trimmed and limited to 8000 runes (old files without them load as "");
// playbackVolume must be in [0,1], ttsVoice is trimmed, noiseSuppressionDb must be 0..40
// and audio device IDs are trimmed and limited to 256 runes (old files without them load as "").
func RestoreSettings(defaultModel convdomain.ModelProfile, stt, tts, arbiter engines.ProfileID, arbiterSystemPrompt, arbiterRetortPrompt string, playbackVolume float64, ttsVoice string, bargeIn bool, noiseSuppression bool, noiseSuppressionDb int, audioInputDevice string, audioOutputDevice string, updatedAt time.Time) (Settings, error)
func (s *Settings) DefaultModel() convdomain.ModelProfile
func (s *Settings) STTProfile() engines.ProfileID
func (s *Settings) TTSProfile() engines.ProfileID
func (s *Settings) ArbiterProfile() engines.ProfileID
func (s *Settings) ArbiterSystemPrompt() string
func (s *Settings) ArbiterRetortPrompt() string
func (s *Settings) PlaybackVolume() float64
func (s *Settings) TTSVoice() string
func (s *Settings) BargeIn() bool
func (s *Settings) NoiseSuppression() bool
func (s *Settings) NoiseSuppressionDb() int
func (s *Settings) AudioInputDevice() string
func (s *Settings) AudioOutputDevice() string
func (s *Settings) UpdatedAt() time.Time
func (s *Settings) UpdateDefaultModel(p convdomain.ModelProfile, now time.Time) error
func (s *Settings) SelectSTTProfile(id engines.ProfileID, now time.Time) error
func (s *Settings) SelectTTSProfile(id engines.ProfileID, now time.Time) error
func (s *Settings) SelectArbiterProfile(id engines.ProfileID, now time.Time) error
func (s *Settings) UpdateArbiterSystemPrompt(prompt string, now time.Time) error
func (s *Settings) UpdateArbiterRetortPrompt(prompt string, now time.Time) error
func (s *Settings) UpdatePlaybackVolume(volume float64, now time.Time) error
func (s *Settings) UpdateTTSVoice(voice string, now time.Time) error
func (s *Settings) UpdateBargeIn(enabled bool, now time.Time) error
func (s *Settings) UpdateNoiseSuppression(enabled bool, now time.Time) error
func (s *Settings) UpdateNoiseSuppressionDb(db int, now time.Time) error
func (s *Settings) SelectAudioInputDevice(id string, now time.Time) error
func (s *Settings) SelectAudioOutputDevice(id string, now time.Time) error
func (s *Settings) PullEvents() []Event
```

**Invariants**
- `NewSettings` creates empty settings (`defaultModel.LLMProfile == ""`, `defaultModel.Params` materialized from `conversation/domain.DefaultGenerationParams()`, STT/TTS/arbiter profiles not selected, both arbiter prompts `""`, `playbackVolume == 1.0`, `ttsVoice == ""`, `bargeIn == false`, `noiseSuppression == true`, `noiseSuppressionDb == 15`, `audioInputDevice == ""`, `audioOutputDevice == ""`).
- `RestoreSettings`: for an empty `LLMProfile` with zero-valued params (older settings files) it materializes `DefaultGenerationParams()`; non-zero params or a non-empty profile are validated. Arbiter prompts are trimmed and longer than 8000 runes → `ErrInvalidArbiterPrompt`; `noiseSuppressionDb` outside `[0,40]` → `ErrInvalidNoiseSuppressionDb`; audio device IDs are trimmed and longer than 256 runes → `ErrInvalidAudioDevice`. Legacy `settings.json` files missing the noise suppression fields load as `true`/`15` via pointer DTO fields in `adapters/settings/file`, and files missing the audio device keys load them as `""`, while explicit `false`/`0` are preserved; older files without the prompt fields load them as empty. `settings/app` changes are applied to a value copy and committed (saved) before publishing; a save failure leaves the service state unchanged.
- `UpdateDefaultModel` validates `ModelProfile` (`ErrInvalidModelProfile` on an empty `LLMProfile`, `ErrInvalidGenerationParams` on invalid sampling parameters); the existence of the LLM profile is checked by the application layer (`settings/app` via the profile catalog). `settings/app` exposes the partial update `UpdateDefaultModelPatch(DefaultModelPatch{LLMProfile, SystemPrompt, Params GenerationParamsPatch})`: the merge starts from `conversation/domain.DefaultGenerationParams()`, a nil patch field takes the default, an explicit zero is preserved, and an explicit empty `Stop: []string{}` overrides the default; `ui.SettingsService` maps its DTO to that patch and owns no domain defaults.
- `SelectSTTProfile`/`SelectTTSProfile`/`SelectArbiterProfile` allow an empty ID (engine off/not selected); the existence of a non-empty ID and the matching profile type (`decision` for `arbiterProfileId`) are checked by the application layer against the profile catalog, not by the aggregate. Selecting an empty arbiter profile disables arbitration (immediate `yield`).
- `UpdateArbiterSystemPrompt`/`UpdateArbiterRetortPrompt` store trimmed text up to 8000 runes (`ErrInvalidArbiterPrompt`); empty restores the built-in default; a custom value fully replaces the default. The prompts are settings, never part of the conversation history ([ADR-0010](../decisions/0010-decision-model-arbiter.md)).
- `UpdatePlaybackVolume` accepts only a finite value in `[0,1]` (otherwise `ErrInvalidPlaybackVolume`); the scale is the same as `PlaybackStream.SetVolume` — the UI slider 0–100% maps to `[0,1]`. The volume applies to current playback immediately via `VoiceService.SetVolume`; the aggregate persists the value.
- `UpdateTTSVoice` stores the trimmed free-form text (empty = engine/profile default); longer than 100 runes → `ErrInvalidTTSVoice`. There is no voice list from the provider in the MVP (free-text field in settings; later replaced by a list when a provider exposes one).
- `UpdateBargeIn` toggles voice barge-in during `speaking` (default `false`: half-duplex fallback until the manual hardware smoke gate; the UI labels it "Voice barge-in (hands-free)" and explains that turning it off gives half-duplex). Linear echo cancellation is always on with the microphone and has no off switch or tuning setting; the noise suppression controls below adjust only the Speex preprocessor ([ADR-0013](../decisions/0013-echo-cancellation.md)). `voice/app` reads the current value through its consumer port (`voice/ports.AudioPreferences`, implemented over `settings/app`); a change applies to the next frame/speech decision, and toggling resets VAD/segmenter when mic is on (it does not reset AEC). `bargeIn=false` drops frames during `speaking`; `bargeIn=true` enables barge-in ([ADR-0007](../decisions/0007-barge-in-arbiter.md)).
- `UpdateNoiseSuppression` toggles preprocessor noise and residual-echo suppression (default `true`) and `UpdateNoiseSuppressionDb` sets the maximum attenuation ceiling in dB (integer 0..40, default 15; out of range → `ErrInvalidNoiseSuppressionDb`). These are the only user DSP controls (owner decision 24); toggling off bypasses the Speex preprocessor suppression while linear AEC keeps running, and `db=15` maps to the tuned 15/40/15 ceilings. `voice/app` reads the preference from `AudioPreferences.NoiseSuppression` once when the canceller is created and polls it every ~100 ms while the mic is on; changes apply live to the preprocessor without resetting AEC (details — [audio-pipeline.md](audio-pipeline.md), [ports.md](ports.md)).
- `RestoreSettings` emits no events (`PullEvents()` is empty); an invalid non-empty `defaultModel`, invalid prompts, out-of-range `playbackVolume`, invalid `ttsVoice`, `noiseSuppressionDb` outside 0..40 or audio device IDs over 256 runes is rejected.
- Events: `SettingsUpdated{Field, OccurredAt}`; `Field` values — `FieldDefaultModel = "defaultModel"`, `FieldSTTProfile = "sttProfile"`, `FieldTTSProfile = "ttsProfile"`, `FieldArbiterProfile = "arbiterProfileId"`, `FieldArbiterSystemPrompt = "arbiterSystemPrompt"`, `FieldArbiterRetortPrompt = "arbiterRetortPrompt"`, `FieldPlaybackVolume = "playbackVolume"`, `FieldTTSVoice = "ttsVoice"`, `FieldBargeIn = "bargeIn"`, `FieldNoiseSuppression = "noiseSuppression"`, `FieldNoiseSuppressionDb = "noiseSuppressionDb"`, `FieldAudioInputDevice = "audioInputDevice"`, `FieldAudioOutputDevice = "audioOutputDevice"`.
- `SelectAudioInputDevice`/`SelectAudioOutputDevice` store the trimmed opaque device ID (`normalizeAudioDevice`, ≤256 runes → `ErrInvalidAudioDevice`); empty selects the system default. The aggregate does not parse or validate the ID format; the audio adapter does (`ErrInvalidDevice`). Changes apply to the next `EnableMic` (input) and the next playback stream/reply (output) via `voice/ports.AudioPreferences`; a change never interrupts current capture or playback.
- `SettingsService` DTO no longer carries profile lists; it exposes `arbiterProfileId`, `arbiterSystemPrompt`, `arbiterDefaultPrompt` (read-only built-in), `arbiterRetortPrompt`, `arbiterRetortDefaultPrompt` (read-only built-in), `playbackVolume`, `ttsVoice`, `bargeIn`, `noiseSuppression`, `noiseSuppressionDb`, `audioInputDevice`, `audioOutputDevice`, and immediate update methods (`SelectArbiterProfile`, `UpdateArbiterSystemPrompt`, `UpdateArbiterRetortPrompt`, `UpdatePlaybackVolume`, `UpdateTTSVoice`, `UpdateBargeIn`, `UpdateNoiseSuppression`, `UpdateNoiseSuppressionDb`, `SelectAudioInputDevice`, `SelectAudioOutputDevice`). The 300 ms debounce of all settings edits lives on the frontend, not in the aggregate or the service; `playbackVolume` is applied to playback immediately while persisted through the debounced settings save; noise suppression applies on the next ~100 ms poll while the mic is on.
- The `Settings` aggregate is saved as `settings.json` (`adapters/settings/file`, path — [project-structure.md](project-structure.md#configuration-and-environment)).

### Aggregate `ProfileCatalog` (`settings/domain/profile.go`)

`EngineProfile` is an alias of `engines.Profile` (`ID`, `Engine`, `Type`, `Endpoint`, `Model`, `Params` — no `secret_ref` field; `SecretRef()` = `SecretRefFor(Type, ID)` derives `LILY_<TYPE>_<ID>` from the type and id; type uppercased, id uppercased with `-` → `_`). `ProfileCatalog` is keyed by `(Type, ID)`; a profile ID is unique within its type.

```go
type EngineProfile = engines.Profile

func NewEngineProfile(p engines.Profile) (EngineProfile, error) // trims text fields, normalizes params
func ValidateEngineProfile(p EngineProfile) error
func NewProfileCatalog() ProfileCatalog
func RestoreProfileCatalog(profiles []engines.Profile) (ProfileCatalog, error)
func (c ProfileCatalog) Profiles() []engines.Profile
func (c ProfileCatalog) List(kind engines.EngineType) []engines.Profile
func (c ProfileCatalog) Get(kind engines.EngineType, id engines.ProfileID) (engines.Profile, bool)
func (c *ProfileCatalog) Add(p engines.Profile) (engines.Profile, error)
func (c *ProfileCatalog) Update(p engines.Profile) (engines.Profile, error)
func (c *ProfileCatalog) Delete(kind engines.EngineType, id engines.ProfileID) (engines.Profile, error)
```

**Invariants**: trimmed `id` matches `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$` and `engine` is non-empty; `Type.Validate()` accepts `llm`, `stt`, `tts`, `decision`; `params` is normalized to a JSON object (`{}` when empty/null), any other JSON is rejected; `Add` rejects duplicate `(type, id)` (`ErrDuplicateProfile`) and derived-secret-reference collisions across the whole catalog (`ErrInvalidProfile`; for example `foo-bar` vs `foo_bar`, or case variants that normalize to the same `LILY_<TYPE>_<ID>` name); `Update`/`Delete` require an existing key (`ErrProfileNotFound`) and `Update` also rejects collisions with other profiles; `Profiles()`/`List()`/`Get()` return copies. Profiles have no `secret_ref`: the reference is derived (`Profile.SecretRef()` = `LILY_<TYPE>_<ID>`) and never persisted; a legacy `secret_ref` field in `profiles.json` is ignored on load and dropped on save. Errors: `ErrInvalidProfile`, `ErrDuplicateProfile`, `ErrProfileNotFound` (`ErrInvalidSecretRef` is raised only for secret operations with an empty ref). Validation beyond shape (registered engine, `ParamSpec` schema and adapter validator) runs in `settings/app` via `settings/ports.EngineCatalog`. Profiles are persisted by `adapters/settings/file.ProfileStore` in `profiles.json` v1, not in SQLite.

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

`NewSpeechSegment` rejects an empty buffer and `sampleRate != 16000` (`ErrInvalidSegment`); audio is copied. `NewTranscript` trims both `text` and `language` (`strings.TrimSpace`) and rejects empty text after trim (`ErrEmptyTranscript`); `language` may be empty. `voice/app` maps an empty STT transcript to `NoSpeechDetected` (no speech), not `TranscriptionFailed`.

### Aggregate `VoiceSession`

State of the voice loop. The aggregate does not hold a reference to the dialogue (`ConversationID`): `voice/app.Service.EnableMic(conversationID)` receives the ID of the currently open conversation from the UI, and `voice/app` keeps the `VoiceSessionID → ConversationID` mapping so that the domain does not depend on `conversation/domain` and the user sees voice turns as normal messages in that conversation. `voice/app` reaches the conversation context only through `voice/ports.Dialogue` (the adapter over `conversation/app` lives in `internal/bootstrap/dialogue.go`); `internal/voice/**` imports no `internal/conversation/**` packages. New conversations are created by the `create_conversation` app tool (text and voice; [ADR-0006](../decisions/0006-app-tools.md)); when `conversation.created`/`DialogueConversationCreated` arrives during a voice turn, `voice/app` emits `VoiceConversationCreated` and switches the session target to the new `conversationId` (the current reply finishes in the origin conversation).

```go
type VoiceState string

const (
    VoiceIdle         VoiceState = "idle"
    VoiceListening    VoiceState = "listening"
    VoiceCapturing    VoiceState = "capturing"
    VoiceTranscribing VoiceState = "transcribing"
    VoiceArbitrating  VoiceState = "arbitrating"
    VoiceThinking     VoiceState = "thinking"
    VoiceSpeaking     VoiceState = "speaking"
)

func (s VoiceState) Validate() error // ErrInvalidVoiceState for an unknown/empty state

type InterruptionDecision string

const (
    InterruptionYield    InterruptionDecision = "yield"
    InterruptionContinue InterruptionDecision = "continue"
    InterruptionRetort   InterruptionDecision = "retort"
)

func (d InterruptionDecision) Validate() error // ErrInvalidDecision for an unknown/empty decision

type VoiceSession struct {
    id           VoiceSessionID
    state        VoiceState
    micEnabled   bool // microphone on/off: only capture/transcription/sending speech; never cancels a reply/playback
    interrupting bool // barge-in capture/arbitration started from speaking; the current reply may still be active
    startedAt    time.Time
    segment      *SpeechSegment // current segment during the transcribing/thinking stages
    transcript   string         // last recognized text
    events       []Event
}

func NewVoiceSession(id VoiceSessionID, now time.Time) (*VoiceSession, error) // state idle, micEnabled=false; emits VoiceSessionStarted
func (v *VoiceSession) ID() VoiceSessionID
func (v *VoiceSession) State() VoiceState
func (v *VoiceSession) MicEnabled() bool

func (v *VoiceSession) EnableMic(now time.Time) error                         // micEnabled=true; idle → listening; thinking/speaking keep state
func (v *VoiceSession) DisableMic(now time.Time) error                        // micEnabled=false; never cancels reply/TTS/playback
func (v *VoiceSession) SpeechStarted(now time.Time) error                     // listening → capturing
func (v *VoiceSession) SpeechEnded(seg SpeechSegment, now time.Time) error    // capturing → transcribing
func (v *VoiceSession) SpeechDiscarded(now time.Time) error                   // capturing → listening; barge-in abort → speaking (clears interrupting)
func (v *VoiceSession) TranscriptReady(t Transcript, arbiterAvailable bool, now time.Time) error // transcribing → thinking (normal / barge-in without arbiter = yield) | arbitrating (barge-in with arbiter)
func (v *VoiceSession) TranscriptionFailed(now time.Time) error               // transcribing → listening (or idle if mic off), or speaking when interrupting=true
func (v *VoiceSession) NoSpeechDetected(now time.Time) error                  // transcribing → listening (or idle if mic off), or speaking when interrupting=true (not a failure)
func (v *VoiceSession) Interrupted(now time.Time) error                       // speaking → capturing (barge-in: micEnabled && bargeIn)
func (v *VoiceSession) InterruptionDecided(d InterruptionDecision, now time.Time) error // arbitrating → thinking (yield/retort) | speaking (continue)
func (v *VoiceSession) SpeakingStarted(now time.Time) error                   // thinking → speaking
func (v *VoiceSession) SpeakingFinished(now time.Time) error                  // speaking → listening if micEnabled else idle
func (v *VoiceSession) SpeakingFailed(now time.Time) error                    // speaking → listening if micEnabled else idle (TTS/synthesis error)
func (v *VoiceSession) ReplyFailed(now time.Time) error                       // thinking → listening if micEnabled else idle
func (v *VoiceSession) StartPendingTurn(now time.Time) error                  // listening → thinking (queued utterance after continue/retort)
func (v *VoiceSession) Stop(now time.Time) error                              // hard teardown: any → idle (app shutdown, not the mic button)
func (v *VoiceSession) PullEvents() []Event
```

**Invariants**
- All transitions strictly follow the table above; an invalid transition returns `ErrInvalidStateTransition` with the pair of states. `Stop` from `idle` is a no-op with no event and no error; `Stop`/`VoiceSessionStopped` is a terminal teardown (app shutdown), not the microphone button.
- `DisableMic` emits only `MicDisabled` — even when it discards an unsent segment or transcription (`SpeechDiscarded`/`TranscriptionFailed`/`NoSpeechDetected` are not emitted for it); every successful method emits its own event (constructor: `VoiceSessionStarted`); `TranscriptReady` on a barge-in capture without an arbiter also emits `InterruptionDecided{Decision: yield}`.
- **Microphone semantics**: `EnableMic`/`DisableMic` control only capture/VAD/transcription/sending speech to chat. Mic on opens capture (shared mode) and makes speech processing active; mic off closes capture and makes barge-in impossible. `DisableMic` never cancels the current LLM reply, TTS or playback: from `thinking`/`speaking` the state is unchanged with `micEnabled=false` and the session moves to `idle` when the reply/playback finishes; from `listening` it goes to `idle`; from `capturing`/`transcribing` with `interrupting=false` (a normal phrase not yet sent to chat) it discards the segment/hypothesis and goes to `idle`; from `capturing`/`transcribing`/`arbitrating` with `interrupting=true` it cancels the barge-in capture/arbitration, clears `interrupting` and returns to `speaking` (the current reply/playback continues; the phrase is discarded). The pending utterance queue lives in `voice/app` and is cleared on `DisableMic`. `EnableMic` is allowed from `idle` (`→ listening`), from `thinking`/`speaking` (state unchanged, micEnabled=true; capture active for barge-in when the setting allows) and is idempotent while mic is already on; `DisableMic` while already off is a no-op. At the domain level `EnableMic` only sets the flag/state; the `conversationID` target is held by `voice/app`: calling it again with the same `conversationID` is an idempotent no-op, while a different `conversationID` switches the target (the in-flight reply stays in the origin conversation and is not cancelled, an in-flight capture/STT/arbiter attempt is not cancelled, the pending queue is cleared, VAD/segmenter are `Reset`, `voice.state` is emitted with the new `conversationId`). `DisableMic` also cancels an in-flight capture/STT/arbiter attempt (`voice/app` cancels the attempt and closes capture; the session performs the transition described above) and clears the pending queue.
- `StartPendingTurn` (`listening → thinking`) starts the queued `continue` batch and emits `PendingTurnStarted`. The pending queue is bounded in `voice/app` (at most 4 utterances; further ones are dropped with a warning); it is cleared on `DisableMic` and on a conversation switch.
- `SpeechEnded` accepts only a valid `SpeechSegment` and keeps it until `TranscriptReady`/`TranscriptionFailed`/`NoSpeechDetected`; `TranscriptReady` and `NoSpeechDetected` clear the segment. `NoSpeechDetected` is not a failure: it mirrors the `TranscriptionFailed` transitions (allowed only from `transcribing`) and emits `NoSpeechDetected`. Aborting a barge-in capture (`SpeechDiscarded`/`TranscriptionFailed`/`NoSpeechDetected` while `interrupting=true`) clears `interrupting` and returns to `speaking` without cancelling the current reply/playback; otherwise `SpeechDiscarded`/`TranscriptionFailed`/`NoSpeechDetected` returns to `listening` (or `idle` if mic is off).
- `TranscriptReady` is allowed only from `transcribing` and with a valid `Transcript`. For a normal capture it goes `transcribing → thinking`. For a barge-in capture (`interrupting=true`): with `arbiterAvailable=false` (no decision profile) it performs immediate `yield` (`transcribing → thinking`, emits `InterruptionDecided{Decision: yield}`); with `arbiterAvailable=true` it goes `transcribing → arbitrating`. The per-attempt arbiter availability is passed by `voice/app` from the settings snapshot taken at barge-in start.
- `Interrupted` is allowed only from `speaking` when `micEnabled=true` and the `bargeIn` setting is enabled (`voice/app` checks the setting via `voice/ports.AudioPreferences`; the domain only requires `micEnabled`); in addition `voice/app` enters a barge-in capture only when an active turn with an open playback run exists, so speech in `speaking` without one (e.g. the gap between a retort decision and its playback) is ignored. It sets `interrupting=true`, emits `BargeInDetected`; playback/TTS are not cancelled until the decision. A reply or playback failure of the active turn detected while in `capturing`/`transcribing`/`arbitrating` is deferred by `voice/app` until the decision is applied (the turn/playback stay alive while the barge-in attempt is in flight).
- `InterruptionDecided` validates the decision with `d.Validate()` (`ErrInvalidDecision`) and is allowed only from `arbitrating`: `yield` → `thinking` (cancel playback/TTS and current LLM generation; send pending phrases plus the current phrase as one batch of separate user messages); `continue` → `speaking` (keep generation and playback; the phrase is queued in `voice/app` and all pending phrases are sent as one batch when the reply finishes naturally); `retort` → `thinking` (same cancel and batch as `yield`, plus the transient retort directive appended to the main LLM system prompt; the answer is an ordinary assistant reply). `interrupting` is cleared. An arbiter error/timeout/low confidence/refusal/invalid result is handled as `yield` ([ADR-0010](../decisions/0010-decision-model-arbiter.md)).
- An empty LLM reply (no phrases to voice) is `ReplyFailed` from `thinking` → `listening` (or `idle` if mic off) with the `ReplyFailed` event; `SpeakingStarted` is never entered for it.
- `SpeakingFailed` is the failure of TTS/synthesis during `speaking`: `speaking → listening` (or `idle` if mic off) with the `SpeakingFailed` event; the error is reported to the UI and the turn is abandoned. `SpeakingFinished` is the normal end of playback; with `micEnabled=false` it goes to `idle`.
- After `continue`, when playback finishes (`SpeakingFinished` → `listening` if mic on) `voice/app` starts the queued batch via `StartPendingTurn` (`listening → thinking`) and sends all pending texts as one batch of separate user messages via `Dialogue.SendMessages(..., directive="")`; if mic was turned off, the queue is cleared. `yield` and `retort` do not use a pending turn: they cancel the current turn and immediately send pending phrases plus the current phrase as one batch (`Directive` empty for `yield`, the effective retort prompt for `retort`).
- `bargeIn=false` (default) is the half-duplex fallback: frames during `speaking` are dropped while the capture stream stays open for the enabled mic. `bargeIn=true` enables `speaking → capturing` barge-in (`Interrupted`); acoustic echo cancellation is always on with the microphone in cgo builds and removes Lily's own playback from the capture before VAD ([ADR-0013](../decisions/0013-echo-cancellation.md)). Wake-word remains a future trigger for enabling a session and is absent in the MVP.
- Audio is not stored at all: segments and clips live in bounded in-memory buffers; a temporary **audio** spool in the Temp folder when memory is short is an optional future mechanism ([audio-pipeline.md](audio-pipeline.md)). Presentation events are separate: they can spill to SQLite `voice_event_spool` (see [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md)).
- Domain errors (`voice/domain`): `ErrInvalidStateTransition`, `ErrInvalidVoiceState`, `ErrInvalidDecision`, `ErrInvalidSegment`, `ErrEmptyTranscript`; `VoiceState.Validate()` returns `ErrInvalidVoiceState` and `InterruptionDecision.Validate()` returns `ErrInvalidDecision`.

### Domain events (`voice/domain`)

`VoiceSessionStarted{SessionID, OccurredAt}`, `MicEnabled{SessionID, OccurredAt}`, `MicDisabled{SessionID, OccurredAt}`, `SpeechStarted{SessionID, OccurredAt}`, `SpeechSegmentCaptured{SessionID, Segment, OccurredAt}`, `SpeechDiscarded{SessionID, OccurredAt}`, `TranscriptReady{SessionID, Transcript, OccurredAt}`, `TranscriptionFailed{SessionID, OccurredAt}`, `NoSpeechDetected{SessionID, OccurredAt}`, `BargeInDetected{SessionID, OccurredAt}`, `InterruptionDecided{SessionID, Decision, OccurredAt}`, `SpeakingStarted{SessionID, OccurredAt}`, `SpeakingFinished{SessionID, OccurredAt}`, `SpeakingFailed{SessionID, OccurredAt}`, `ReplyFailed{SessionID, OccurredAt}`, `PendingTurnStarted{SessionID, OccurredAt}`, `VoiceSessionStopped{SessionID, OccurredAt}`.

### Voice UX (boundaries)

The reference is OpenAI's voice mode. MVP: Mic on/off (`voice/app.Service.EnableMic(conversationID)`/`DisableMic` → `VoiceSession.EnableMic`/`DisableMic`), playback volume control (`playbackVolume` setting, applied via `VoiceService.SetVolume`), microphone/speaker selection (`audioInputDevice`/`audioOutputDevice` settings → capture/playback `DeviceID`) with a microphone level monitor (`StartMicMonitor`/`StopMicMonitor` in `voice/app/monitor.go`, ephemeral `voice.micLevel`; app-level, not part of the aggregates), optional hands-free barge-in (`bargeIn` setting, default off = half-duplex fallback; optional decision-model arbiter; always-on linear echo cancellation, [ADR-0013](../decisions/0013-echo-cancellation.md); noise suppression toggle + 0–40 dB ceiling setting, default on/15) and free-text `ttsVoice`. Voice turns are ordinary messages in the conversation passed to `EnableMic`; the UI stays on the chat screen consuming `reply.*` events (voice/app publishes them through its EventSink → `internal/ui` with the same payloads as text turns), and `conversation.created` from the model's `create_conversation` tool selects the new conversation (including the voice session target). Mic off does not cancel the current reply/TTS/playback and does not end the session. Playback uses the one-shot `AudioClip` path or, when the built synthesizer implements the optional `StreamingSynthesizer` port, streamed PCM chunks converted per phrase by `audio.PlaybackConverter` ([ADR-0011](../decisions/0011-streaming-tts.md): streamed chunks are played incrementally, chunk rate stays constant, empty stream fails the turn). Barge-in outcomes become batch user messages; a retort is an ordinary assistant reply generated by the main LLM with a transient directive; the arbiter trims its state to the decision profile's `context_window` (budget and truncation — [ADR-0012](../decisions/0012-decision-context-budget.md)); the chat history is trimmed to the LLM profile's `context_window` in `conversation/app/history_budget.go` ([ADR-0014](../decisions/0014-llm-context-budget.md)). The aggregates (`VoiceSession`, `Settings`, `ProfileCatalog`) are unchanged by streaming, budgeting and the monitor: they are app/adapter behavior (the monitor's level is not stored in the domain). UI event/contract details — [ports.md](ports.md) ("Voice service API"), [frontend.md](../standards/frontend.md). Target future feature: wake-word (an alternative trigger for enabling a session). Pipeline, interruption decisions and cancellation details — [audio-pipeline.md](audio-pipeline.md), [ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0010](../decisions/0010-decision-model-arbiter.md), [ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md).

## Context `integrations` (supporting, planned — not implemented)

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

**Invariants**: `channel` is one of the known values, `externalRef` is non-empty after trim, `conversationID` is non-empty. The pair `(channel, externalRef)` is unique within the repository; a binding is immutable (rebinding = a new binding). Events: `ChannelBound`, `ChannelUnbound`. Planned storage — SQLite via `ChannelBindingRepository` (`adapters/persistence/sqlite`, [persistence.md](persistence.md)); the table `channel_bindings` exists in migration 1, but this package and the repository are not created yet.

## Summary of invariants and transaction boundaries

| Aggregate | Consistency boundary | Key invariant |
|---|---|---|
| `Conversation` | one dialogue | ≤ 1 active generation; valid message status transitions |
| `VoiceSession` | one voice session | strict state machine (incl. `interrupting`/`arbitrating`); microphone flag never cancels reply/TTS/playback; segment only 16 kHz mono |
| `Settings` | application settings | valid `ModelProfile`; selected profiles exist in the catalog with the right type (checked in app); prompts trimmed ≤8000 runes; `playbackVolume` ∈ [0,1]; `ttsVoice` free text (trimmed, ≤100 runes); `bargeIn` bool (default false); `noiseSuppression` bool (default true); `noiseSuppressionDb` integer 0..40 (default 15); `audioInputDevice`/`audioOutputDevice` opaque trimmed strings ≤256 runes (default `""` = system default) |
| `ProfileCatalog` | engine profile catalog | unique `(type, id)`; valid type (`llm`/`stt`/`tts`/`decision`), id pattern `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`, non-empty engine, derived-secret-reference collisions rejected (no stored `secret_ref`), params JSON object; deleting a referenced profile forbidden (checked in app) |
| `ChannelBinding` (planned) | one binding | uniqueness of `(channel, externalRef)`, immutability |

Repositories and ports — in [ports.md](ports.md); engine registration — in [engines.md](engines.md). Decisions: [ADR-0009](../decisions/0009-profiles-and-secrets.md) (profiles/secrets), [ADR-0012](../decisions/0012-decision-context-budget.md) (decision budget), [ADR-0013](../decisions/0013-echo-cancellation.md) (AEC), [ADR-0014](../decisions/0014-llm-context-budget.md) (LLM chat-history budget), [ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md) (audio devices and microphone monitor).
