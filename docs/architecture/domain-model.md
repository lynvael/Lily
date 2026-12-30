# Domain model

Status: Current
Scope: legal states, transitions, invariants and transaction boundaries of `Turn`/`Reply`/`Message`
(the single dialogue), `Settings`, `ProfileCatalog`, `VoiceSession`, the append-only global usage
ledger, the `Lily` entity, the `internal/permissions` contract and the `internal/integrations`
root channel contract, with their value objects, events and errors. Reply lifecycle and tools:
[conversation-contracts.md](conversation-contracts.md); profile operations:
[settings-contracts.md](settings-contracts.md); ledger attribution and reporting:
[statistics.md](statistics.md); voice orchestration: [audio-pipeline.md](audio-pipeline.md).
Signatures live in code (`internal/*/domain`). Decision:
[ADR-0028](../decisions/0028-one-lily-one-history.md).

State is closed and changes go only through invariant-checking methods. Domain events were removed
with the conversation aggregate; streaming deltas are transport events and persistence is explicit
turn begin/checkpoint/finalize. IDs (`msg_`, `vs_` with UUIDv7; `NewMessageID()`/`NewVoiceSessionID`,
`ParseMessageID`/`Validate`) are uniform except usage record IDs: `use_<uuidv7>` from
`usage/domain.NewRecordID(now)` (stdlib `crypto/rand`, no uuid dependency). Lily uses
`ApplicationID = "lily"`. There is no `ConversationID` or `conv_` ID anywhere.

## Context `lily` (core)

Application-wide entity and channel-independent policies
([ADR-0024](../decisions/0024-one-lily-entity.md)): `lily/domain`, `lily/ports` (outbound
contracts), `lily/app` (consumer facade) and `lily/arbiter` (decision scenario over the same
entity). `NewLily()` returns a distinct `*Lily` with stable `ID() = ApplicationID`; not a
singleton. Bootstrap creates one entity and `lily/app.Service[Stream]` per app lifetime
(`newLilyService`); required non-nil interruption settings/history/decision ports and positive
timeout (`ErrInvalidConfig`; `ErrInvalidInput`/`ErrInvalidResponse`). Entity holds no
persistence, events, history or per-turn state.

**Effective system prompt**: pure `EffectiveSystemPrompt(base, directive)`: trim `directive`; if
empty return `base` unchanged; else trim `base`, return the trimmed directive if base is empty,
else `<trimmed base>\n\n<trimmed directive>`. Personality comes solely from the user's
`SystemPrompt`; changing prompt or model never changes identity.

**SendMessages**: `Service[Stream].SendMessages(ctx, SendMessagesCommand{Texts, Directive})
(Stream, error)` returns `lily/ports.Generation[Stream].SendUserMessages` with a pure per-turn
`ComposeSystemPrompt func(string) string` closure; concurrent turns are isolated by the shared
coordinator and conversation admission (one active reply; no conversation target).
`conversation/app` receives only that function and applies it to a copy of the active
`ModelProfile` before generation planning; nil = unchanged; never persisted. `Directive` is
transient (text none; voice retort directive).

**Interruption policy**: `InterruptionDecision` (`yield`/`continue`/`retort`),
`InterruptionInput`, `InterruptionResolution{Decision, Fallback, Directive}`.
`ResolveInterruption`: non-empty caller fallback wins → `yield` with that fallback and no
directive; invalid choice → `yield` with `invalid_response`; valid `yield`/`continue` keeps empty
fallback/directive; `retort` returns trimmed `RetortPrompt`, else `DefaultRetortPrompt`.
`DefaultDecisionSystemPrompt`/`DefaultRetortPrompt` are shared with settings UI. `lily/app.Service`
exposes `PrepareInterruption`/`ResolveInterruption`, delegating to one `lily/arbiter.Arbiter` over
the same entity (aliases, options, `DefaultDecisionTimeout` preserved); `arbiter` owns the
scenario, provider lifecycle, prompts and budget; `domain` owns defaults/outcome rules.
`PrepareInterruption` snapshots settings at speech onset (`Configured()` when the trimmed
profile ID is non-empty; failure wrapped); resolution uses only that snapshot, best-effort
history (last 12 raw messages via `RecentMessages`; failure logs, omits `context`), budget and
inner 1.2 s timeout after history (outer 3 s voice cap includes history), returning
`InterruptionResult` ([barge-in.md](barge-in.md#interruption-policy)). Voice executes and records
usage; never reads settings or calls models.

## Permission contract

`internal/permissions` is a pure package (not a context): `Scope`, `Action`, `Decision`
(`DecisionAllow`/`DecisionDeny` = `"allow"`/`"deny"`), `Request{Scope, Action, Resource}` and
`Authorizer { Authorize(ctx context.Context, request Request) (Decision, error) }`. No
enforcement, wiring, UI or storage; future integrations request permission through it; nothing
consumes it yet.

## Context `conversation` (core)

### Value objects

`MessageID`; `Role` (`user`/`assistant`/`system`/`tool`; `tool` is a transient tool-result role
in provider requests, never stored); `GenerationParams`: Temperature 0..2 (default 0.7), TopP
(0..1] (default 1), TopK >= 0 (0 = not set), MaxTokens > 0, PresencePenalty/FrequencyPenalty
-2..2, Stop (≤ 4 strings), Seed `*int64`, with `DefaultGenerationParams()` and `Validate()`
(`ErrInvalidGenerationParams` with reason; rejects NaN/±Inf).
`ModelProfile{LLMProfile engines.ProfileID, SystemPrompt, Params}` with `Validate()`
(`ErrInvalidModelProfile` on empty `LLMProfile`, else `ErrInvalidGenerationParams`).

### Turn and atomic begin

`Turn{UserMessages []Message, Reply Reply}` is the atomic unit of one accepted batch of user
messages plus exactly one assistant reply; its reply ID is the stable reply ID used by events and
cancellation. `NewTurn(userIDs, replyID, texts, now)` validates a non-empty batch, matching
unique user IDs different from the reply ID, trims each text (empty → `ErrEmptyMessage`), builds
completed user messages in order and a pending assistant reply (`NewPendingReply`). `Turn.Clone`
deep-copies; `StartReplyStreaming(now)` moves the pending reply to streaming.

Persistence boundaries: `DialogueRepository.BeginTurn` commits the completed user batch and
pending/streaming reply in one transaction; `CheckpointReply` persists only the active reply
(content, reasoning, tool calls, activity, status) without history/stats rewrites;
`FinalizeReply` commits the terminal reply, its artifacts and `ReplyStats` atomically; any
stored terminal reply is immutable. `RestoreReply`/`RestoreMessage` validate state and emit
nothing. There is no `Conversation` aggregate, conversation title, exchange move, conversation
list or conversation-scoped state.

### Message, Reply and artifacts

`Message` is an immutable stored dialogue message: `id`, `role`, `content`, `status`,
`createdAt`, `updatedAt`, and assistant-only optional `stats`, `reasoning`, tool calls and
`ActivityIndex` (`RestoreMessage` validates all of them). `MessageStatus`: `pending`, `streaming`,
`completed`, `failed`, `cancelled`; getters return copies (`Stats`, `Reasoning`, `ToolCalls`,
`Activity`).

`Reply` is the active assistant reply state of one Turn and its stable reply ID:
`NewPendingReply`, `RestoreReply`, `StartStreaming` (`pending` → `streaming`),
`AppendDelta` (streaming, non-empty, appends text and a commentary range), `AppendReasoning`
(streaming, clips at `MaxReasoningBytes` and latches clipping, returns accepted fragment),
`StartRound`/`EndRound` (open/close 1-based activity rounds; boundaries `tool_calls`, `completed`,
`failed`, `cancelled`), `StartToolCall`/`StartToolCallWithMetadata`, `FinishToolCall`, `Complete`,
`Fail`, `Cancel`, `Stats`, `ToolCalls`, `Activity`, `ActivityText`, `FinalText`, `CommentaryText`,
`Clone`. `Complete` requires no running tool call and stores validated terminal stats; `Fail` and
`Cancel` accept pending/streaming and store stats; terminal transitions from a terminal state
fail with `ErrInvalidMessageState`.

**Artifacts (assistant only)**: `ToolCallStatus` `running`/`completed`/`failed`/`cancelled`;
`ToolCallRecord` (ID, name, raw arguments/result, status, error flag, duration, `Truncated`);
`RestoredArtifacts` (reasoning, tool calls, optional `ActivityIndex`). Rune-boundary caps:
`MaxReasoningBytes = 128 KiB`, arguments/result 16 KiB each; reasoning clipping latches (later
deltas ignored); `Truncated` sticky (none for reasoning). Tool-call IDs are unique via
`UniqueToolCallID` (empty → `tc_<position>`, collision → `<id>_2`, …); duration is process-local
for active calls and persists as stored duration. `ActivityIndex` v1: ordered entries
(`reasoning`/`commentary`/`final`/`action`/`generic`, stable IDs, round, placement, optional
canonical UTF-8 byte range or tool-call reference, observed timing, optional trusted metadata) and
1-based rounds (`open`/`tool_calls`/`completed`/`failed`/`cancelled`/`unknown`); `Activity()`,
`FinalText()`, `CommentaryText()`, `ActivityText(kind)` return clones/projections; legacy index
nil. Text deltas record commentary; completion promotes the last round's commentary to final;
failed/cancelled replies have no final entry
([ADR-0022](../decisions/0022-lively-chat-rendering.md),
[ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)).

**Invariants**

- User messages are completed non-empty trimmed text; they carry no assistant artifacts; a
  reply ID cannot equal a user ID and IDs are unique within a turn.
- At most one active reply application-wide: `BeginTurn` rejects while a `pending`/`streaming`
  assistant row exists (`ErrGenerationInProgress`), reinforced by a partial unique index;
  `pending`/`streaming` are assistant-only. `StartStreaming` moves `pending` → `streaming` only.
- `AppendDelta`: streaming only; empty ignored; adds text/current round commentary range.
  `AppendReasoning`: streaming only; empty ignored; adds reasoning range; at cap the crossing
  delta clips at a rune boundary and later deltas are ignored (no error).
- Tool calls: `StartToolCall`/`StartToolCallWithMetadata` (streaming only) append `running`, return
  index, name required (`ErrInvalidToolCall`); arguments over the cap clip + `Truncated`;
  `StartToolCallWithMetadata` stores metadata on the action entry (ID = record ID, placement
  `tool_boundary`). `FinishToolCall` (streaming only) sets index to `completed`/`failed`/
  `cancelled`; bad index/state/status or `Duration < 0` → `ErrInvalidToolCall`; result over the
  cap clips + sticky `Truncated`. Fail/cancel close running calls as failed (`IsError = true`) or
  cancelled (`false`). `Complete` rejects a running tool call; empty final allowed only if there
  were tool calls (a truly empty reply is failed by the app).
- `ReplyStats` is terminal assistant-only (non-terminal `RestoreMessage`/validation rejects it,
  `ErrInvalidReplyStats`), immutable snapshot; nil is valid for recovered/budget-failed replies.
- Restore rejects artifacts on non-assistant roles, empty/duplicate tool-call IDs
  (`ErrInvalidMessageArtifacts`), running calls on terminal messages, invalid records
  (`ErrInvalidToolCall`). Activity (`ErrInvalidReplyActivity`): version ≥ 1; contiguous/quasi-
  ordered 1-based rounds, only last open and never on terminal; unique entry IDs; non-generic
  entries reference ordered rounds; action entries have no range and reference a tool-call ID;
  text/reasoning/commentary/final ranges UTF-8-aligned, non-empty, in bounds; timing ≥ 0, end ≥
  start. Unknown future version restores a generic fallback entry (saving keeps the version
  number, rewrites entries as fallback, not lossless); invalid rows/kinds fail restore.
- Any change updates `updatedAt`; history order is the monotonic `seq`, never reordered.

Status transitions (per reply):

| From | Method | To |
|---|---|---|
| — | `NewTurn` / `NewPendingReply` | `pending` |
| `pending` | `StartStreaming` | `streaming` |
| `streaming` | `AppendDelta`, `AppendReasoning`, `StartRound`, `EndRound`, `StartToolCall`, `FinishToolCall` | `streaming` |
| `streaming` | `Complete(now, stats)` | `completed` |
| `pending`, `streaming` | `Fail(reason, now, stats)` | `failed` |
| `pending`, `streaming` | `Cancel(now, stats)` | `cancelled` |

`RecoverInterrupted` runs once at startup (repository/app): every pending/streaming assistant
reply becomes `failed`, keeping its accepted user batch and stable ID; open activity rounds are
closed failed, running calls failed (`is_error=1`), stats removed. `RoleTool` results and
assistant tool-call provider messages are transient, never stored; tool loop stays in
`conversation/app`; tool ownership and executor bridge: [conversation-contracts.md](conversation-contracts.md),
[ADR-0025](../decisions/0025-standalone-tools.md).

### Reply statistics (`conversation/domain/stats.go`)

`UsageKind` (`llm`/`tool`), `UsageOutcome` (`ok`/`failed`/`cancelled`), `Usage` token subsets (0 =
not reported), `ReplyStepKind` (`model`/`tool`), `ReplyStep` (kind, tool, failed, duration,
`FirstOutput` = TTFT with 0 = not measured, usage, `UsageKnown`, finish reason), `ReplyStats`
(display model snapshot, LLM profile id snapshot, context window at request time with 0 = unknown,
ordered steps), `NewReplyStats`, `ValidateReplyStats`.

**Invariants**: `Window >= 0`; ≥ 1 step; model steps `Duration > 0`; tool steps non-empty name and
`Duration >= 0`; `0 <= FirstOutput <= Duration`; tokens non-negative; unknown kind →
`ErrInvalidReplyStats`; nil allowed. UI helpers: `Totals()` (reported model steps; `TotalTokens =
prompt + completion`; bool = at least one reported), `ModelTime()`, `ToolTime()`, `DecodeTime()` (Σ
`Duration − FirstOutput` of model steps with `UsageKnown` and `CompletionTokens > 0`, clamped ≥
0), `DecodeTokensPerSec()` (weighted completion tokens ÷ decode window), `TTFT()` (first model step
`FirstOutput` if > 0), `ToolCalls()` (by name in first-seen order: count, failed, total),
`LastStepTokens()` (last model step if usage known). Per-step data is stored.

### Domain errors

Sentinels wrapped with `fmt.Errorf("%w: ...", err)` and checked with `errors.Is`:
`ErrEmptyMessage`, `ErrGenerationInProgress`, `ErrMessageNotFound`, `ErrInvalidMessageState`,
`ErrInvalidGenerationParams`, `ErrInvalidModelProfile`, `ErrContextBudgetExhausted`,
`ErrInvalidReplyStats`, `ErrInvalidToolCall`, `ErrInvalidMessageArtifacts`,
`ErrInvalidReplyActivity`.

## Context `settings` (supporting)

Two aggregates: `Settings` and `ProfileCatalog` ([ADR-0009](../decisions/0009-profiles-and-secrets.md)).
Each `Settings` mutator takes `now`, updates `updatedAt`, emits `SettingsUpdated{Field,
OccurredAt}`; `RestoreSettings` emits none. `settings/app` saves a value copy before publishing; a
save failure leaves state unchanged.

### Aggregate `Settings`

**Invariants**

- `NewSettings`: empty selection/prompts, `playbackVolume` 1.0, `ttsVoice` `""`, `bargeIn` true,
  `microphoneEnabled`/`lilyVoiceEnabled` true, `noiseSuppression` true, `noiseSuppressionDb` 15,
  `ttsPhraseLimitRunes` 120 (20..1000), `preserveThinking` true, device IDs `""`, params from
  `DefaultGenerationParams()`.
- `RestoreSettings` materializes `DefaultGenerationParams()` for empty `LLMProfile` with zero
  params; non-zero params or non-empty profile validate (`ErrInvalidModelProfile`/
  `ErrInvalidGenerationParams`). Out-of-range values fail load without clamping: noise dB outside
  0..40 (`ErrInvalidNoiseSuppressionDb`), phrase limit outside 20..1000
  (`ErrInvalidTTSPhraseLimitRunes`), arbiter prompt > 8000 runes (`ErrInvalidArbiterPrompt`),
  invalid non-empty `defaultModel`, `playbackVolume` (`ErrInvalidPlaybackVolume`), `ttsVoice`
  (`ErrInvalidTTSVoice`). Legacy defaults (including missing arbiter prompts → `""`) and explicit
  `false`/`0`: [settings-contracts.md](settings-contracts.md#compatibility).
- `UpdateDefaultModel` validates the profile (`settings/app` checks existence).
  `UpdateDefaultModelPatch` merges from `DefaultGenerationParams()`: nil field = default, explicit
  zero preserved, empty `Stop: []string{}` overrides; merge in `settings/app`.
- Profile selection: empty ID allowed; `settings/app` checks existence and matching type
  (`decision` for arbiter); empty arbiter disables arbitration (immediate `yield`).
- Arbiter prompts trimmed ≤ 8000 runes; empty = `lily/domain` defaults resolved by Lily; custom
  values fully replace defaults and never enter history
  ([ADR-0010](../decisions/0010-decision-model-arbiter.md),
  [ADR-0024](../decisions/0024-one-lily-entity.md)).
- `UpdatePlaybackVolume`: finite `[0,1]`, same scale as `PlaybackStream.SetVolume` (UI 0–100%);
  immediate via `VoiceService.SetVolume`, persisted. `UpdateTTSVoice`: trimmed ≤ 100 runes; empty =
  engine/profile default. `UpdateBargeIn`: default true (fresh and legacy-missing); saved `false`
  honored (half-duplex; UI "Voice barge-in (hands-free)"); AEC always on, no flag/tuning
  ([barge-in.md](barge-in.md), [ADR-0013](../decisions/0013-echo-cancellation.md)).
- `UpdateNoiseSuppression` (true) and `UpdateNoiseSuppressionDb` (0..40, default 15) are the only
  user DSP controls (owner decision 24); off bypasses the Speex preprocessor while linear AEC
  runs; `db=15` maps to 15/40/15 ceilings (read timing:
  [voice-contracts.md](voice-contracts.md#active-profiles-and-audio-preferences)).
- `UpdateTTSPhraseLimitRunes`: 20..1000, default 120 (UI step 10); read once per reply via
  `AudioPreferences.TTSPhraseLimitRunes` (next-reply effect; read error/non-positive warns, falls
  back to 120) ([audio-pipeline.md](audio-pipeline.md),
  [ADR-0018](../decisions/0018-tts-phrase-limit.md)).
- `UpdatePreserveThinking`: default true, no validation; snapshot/replay/budget:
  [settings-contracts.md](settings-contracts.md#preferences-consumed-by-other-contexts),
  [conversation-contracts.md](conversation-contracts.md#assistant-artifacts-and-reasoning-replay).
- Audio devices: trimmed opaque ID ≤ 256 runes (`ErrInvalidAudioDevice`); empty = system default;
  format validated by adapter (`ErrInvalidDevice`); applied at next mic open or playback
  stream/reply, never interrupting current capture/playback. `UpdateMicrophoneEnabled`/
  `UpdateLilyVoiceEnabled`: independent capabilities, default true, no validation; lock-free,
  enforced by `voice/app`; legacy missing load true
  ([ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)).
- `SettingsUpdated.Field` carries the changed field name (constants in code).

`SettingsService` has no profile lists (from `ProfilesService.GetProfiles()`), read-only built-in
prompts and immediate updates; persisted as `settings.json` (details/read timing:
[settings-contracts.md](settings-contracts.md)).

### Aggregate `ProfileCatalog` (`settings/domain/profile.go`)

`EngineProfile` alias of `engines.Profile` (`ID`, `Engine`, `Type`, `Endpoint`, `Model`, `Params` —
no `secret_ref`); `SecretRef()` = `SecretRefFor(Type, ID)` → `LILY_<TYPE>_<ID>` (uppercased; id
`-` → `_`); keyed by `(Type, ID)`, unique within type.

**Invariants:** trimmed `id` matches `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`, `engine` non-empty;
`Type.Validate()` accepts `llm`, `stt`, `tts`, `decision`; `params` normalizes to a JSON object
(`{}` when empty/null, other JSON rejected); `Add` rejects duplicate `(type, id)`
(`ErrDuplicateProfile`) and derived-secret-reference collisions catalog-wide (`ErrInvalidProfile`,
e.g. `foo-bar` vs `foo_bar` or case variants); `Update`/`Delete` require an existing key
(`ErrProfileNotFound`) and `Update` rejects collisions; getters return copies. Legacy `secret_ref`
ignored on load, dropped on save. Errors: `ErrInvalidProfile`, `ErrDuplicateProfile`,
`ErrProfileNotFound` (`ErrInvalidSecretRef` only for secret operations with empty ref). Engine
registration, `ParamSpec` and adapter validation run in `settings/app` via
`settings/ports.EngineCatalog`. Persisted in `profiles.json` v1, never SQLite; deleting a
referenced profile is forbidden (`settings/app`).

## Context `voice` (core)

### Value objects

`VoiceSessionID`; `SpeechSegment` (float32 mono PCM in [-1,1], sample rate 16000, `StartedAt`
offset from session start) with `Duration()`; `Transcript` (trimmed non-empty text, language
BCP-47 or `""`). `NewSpeechSegment` rejects empty buffers and `sampleRate != 16000`
(`ErrInvalidSegment`) and copies audio; `NewTranscript` trims both fields, rejects empty text
(`ErrEmptyTranscript`). An empty STT transcript maps to `NoSpeechDetected`, not
`TranscriptionFailed`.

### Aggregate `VoiceSession`

The single voice session is target-free: it holds no `ConversationID` and no conversation target
mapping; `voice/app.Service.SetMicIntent(sequence, enabled)` is the ordered microphone intent
(`EnableMic()`/`DisableMic()` are app wrappers). Voice turns go to the one dialogue through
`voice/ports.Dialogue` (`SendMessages(texts, directive)`, `CancelReply(replyID)`); there is no
conversation switch, create or move (removed by ADR-0028).

`VoiceState`: `idle`, `listening`, `capturing`, `transcribing`, `arbitrating`, `thinking`,
`speaking` (`Validate()` → `ErrInvalidVoiceState`). `InterruptionDecision`: `yield`/`continue`/
`retort` (`Validate()` → `ErrInvalidDecision`). Fields: id, state, `micEnabled`, `interrupting`
(barge-in attempt started from `speaking`; reply may still be active), `startedAt`, `segment`,
`transcript`, `events`. `NewVoiceSession` starts `idle`, `micEnabled=false`, emits
`VoiceSessionStarted`. `micTarget()` is `listening` if mic enabled else `idle`; abort target is
`speaking` while `interrupting`, else `micTarget()`. Methods take `now` and clear
segment/interrupting as applicable.

| Method | From → To | Effect / event |
|---|---|---|
| `EnableMic` | `idle` → `listening`; `thinking`/`speaking` keep | sets `micEnabled`; idempotent while on; `MicEnabled` |
| `DisableMic` | `listening` → `idle`; `thinking`/`speaking` keep; capture/transcribe/arbitrate → `speaking` if `interrupting` else `idle` | clears `micEnabled`, segment, interrupting; only `MicDisabled` |
| `SpeechStarted` | `listening` → `capturing` | `SpeechStarted` |
| `SpeechEnded(seg)` | `capturing` → `transcribing` | validates/copies segment; `SpeechSegmentCaptured` |
| `SpeechDiscarded` | `capturing` → abort target | `SpeechDiscarded` |
| `TranscriptionFailed` | `transcribing` → abort target | `TranscriptionFailed` |
| `NoSpeechDetected` | `transcribing` → abort target | not a failure; `NoSpeechDetected` |
| `TranscriptReady(t, arbiterAvailable)` | `transcribing` → `thinking`; `arbitrating` if interrupting with arbiter; `thinking` + `InterruptionDecided{yield}` if interrupting without arbiter | validates transcript; `TranscriptReady` |
| `Interrupted` | `speaking` → `capturing` | requires `micEnabled`; sets `interrupting`; `BargeInDetected` |
| `InterruptionDecided(d)` | `arbitrating` → `thinking` (yield/retort) or `speaking` (continue) | validates decision; clears `interrupting`; `InterruptionDecided` |
| `SpeakingStarted` | `thinking` → `speaking` | `SpeakingStarted` |
| `SpeakingFinished` | `speaking` → `micTarget` | `SpeakingFinished` |
| `SpeakingFailed` | `speaking` → `micTarget` | TTS/synthesis error; `SpeakingFailed` |
| `PlaybackStopped` | `speaking` → `thinking` | clears segment/interrupting; `PlaybackStopped` |
| `ReplyFinished` / `ReplyFailed` | `thinking` → `micTarget` | same-named event |
| `StartPendingTurn` | `listening` → `thinking` | `PendingTurnStarted` |
| `Stop` | any → `idle` | `micEnabled=false`, clears interrupting/segment/transcript; `idle` no-op, no event; else `VoiceSessionStopped` |
| `AbortPendingSpeech` | `capturing`/`transcribing`/`arbitrating` → abort target | clears attempt state; no reply/playback cancel |

**Invariants**

- Transitions strictly follow the table; invalid ones return `ErrInvalidStateTransition` with the
  pair. State-changing methods emit their event (constructor: `VoiceSessionStarted`); `Stop` from
  `idle`, `EnableMic` while on and `DisableMic` while off are silent no-ops. `Stop` is
  app-shutdown teardown, not the mic button.
- **Microphone semantics**: `EnableMic`/`DisableMic` control only capture/VAD/STT/sending speech;
  mic on opens shared capture, mic off closes it and prevents barge-in. `DisableMic` never cancels
  the reply, TTS or playback: `thinking`/`speaking` keep state and reach `idle` when finished;
  capture/transcription/arbitration discard the segment/attempt → `idle`, or while `interrupting`
  cancel the barge-in attempt → `speaking`; cancels in-flight capture/STT/interruption and clears
  the pending queue. `DisableMic` emits only `MicDisabled` even when discarding. `EnableMic` is
  allowed from `idle`, `thinking`, `speaking` (state kept); there is no conversation target or
  target-switch event.
- Pending barge-in queue (`voice/app`): ≤ 4 utterances, overflow dropped with a warning; cleared on
  `DisableMic`, `yield`/`retort` and before a batch send. After `continue`, playback finish starts
  it via `StartPendingTurn` and sends pending texts as one `Dialogue.SendMessages(..., directive="")`
  batch. `yield`/`retort` send pending plus current phrase immediately (`Directive` empty for
  `yield`, effective retort prompt for `retort`). This is barge-in phrase batching, not a send
  queue: a new turn is accepted only when no reply is active.
- `SpeechEnded` requires a valid `SpeechSegment`, kept until `TranscriptReady`/
  `TranscriptionFailed`/`NoSpeechDetected` (which clear it). Aborting a barge-in capture
  (discard/fail/no-speech while `interrupting`) clears `interrupting` → `speaking` without
  cancelling reply/playback; otherwise `listening` (`idle` if mic off). `NoSpeechDetected` is not
  a failure; `arbiterAvailable` comes from the Lily `Interruption.Prepare` snapshot at speech
  onset.
- `Interrupted` is only from `speaking` with `micEnabled=true` (`voice/app` checks `bargeIn` via
  `voice/ports.AudioPreferences`; domain checks `micEnabled` only); `voice/app` enters barge-in
  only with an active turn and open playback run. Playback/TTS wait for the decision;
  active-turn reply/playback failures during capture/transcription/arbitration are deferred
  ([audio-pipeline.md](audio-pipeline.md), [barge-in.md](barge-in.md)). `InterruptionDecided`
  validates (`ErrInvalidDecision`), only from `arbitrating`, clearing `interrupting`; Lily
  resolves any policy error, timeout, low confidence, refusal or invalid result to `yield`; voice
  applies the effective decision and directive
  ([ADR-0010](../decisions/0010-decision-model-arbiter.md),
  [ADR-0024](../decisions/0024-one-lily-entity.md)).
- An empty LLM reply is `ReplyFailed` from `thinking` (`SpeakingStarted` never entered).
  `SpeakingFailed` abandons the turn and reports the error. `PlaybackStopped` is the
  message-scoped stop path: the turn stays alive in `thinking` while generation continues (no
  `reply.cancelled`). `ReplyFinished` ends a stopped or voice-suppressed reply once its terminal
  event and stream settlement are observed; barge-in normalizes suppressed turns without a false
  `speaking` state ([audio-pipeline.md](audio-pipeline.md),
  [ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)).
- `bargeIn=false` (explicit saved off) is half-duplex: frames during `speaking` are dropped while
  capture stays open; `bargeIn=true` (default) enables `speaking → capturing`. Sparse→Speex AEC
  is always on with the microphone in cgo builds
  ([ADR-0013](../decisions/0013-echo-cancellation.md)); wake-word is future, absent.
- Audio is never stored (bounded memory buffers; optional future Temp spool); only the voice
  presentation events `voice.state`/`voice.transcript`/`voice.interruption` may spill to SQLite
  `voice_event_spool`; reply events, live reasoning/tool/activity and mic levels bypass it
  ([ADR-0008](../decisions/0008-voice-playback-and-event-spool.md),
  [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)). Errors:
  `ErrInvalidStateTransition`, `ErrInvalidVoiceState`, `ErrInvalidDecision`, `ErrInvalidSegment`,
  `ErrEmptyTranscript`.

### Domain events (`voice/domain`)

All carry `SessionID` and `OccurredAt`: `VoiceSessionStarted`, `MicEnabled`, `MicDisabled`,
`SpeechStarted`, `SpeechSegmentCaptured` (`Segment`), `SpeechDiscarded`, `TranscriptReady`
(`Transcript`), `TranscriptionFailed`, `NoSpeechDetected`, `BargeInDetected`,
`InterruptionDecided` (`Decision`), `SpeakingStarted`, `SpeakingFinished`, `SpeakingFailed`,
`PlaybackStopped`, `ReplyFinished`, `ReplyFailed`, `PendingTurnStarted`, `VoiceSessionStopped`.

## Context `usage` (supporting)

Append-only global ledger and pure cost/aggregation rules
([ADR-0016](../decisions/0016-dialogue-statistics.md)); packages `usage/domain`, `usage/ports`
(`UsageRepository`), `usage/app` (`Service`). No other context import: opaque attribution ids and
`engines.Pricing` only. Consumers use their own `UsageRecorder` ports (bootstrap adapter); `ui`
reads summaries and per-message costs.

### Value objects and record

`Kind` (`llm`/`tool`/`decision`/`stt`/`tts`); `Outcome` (`ok`/`failed`/`cancelled`);
`Pricing = engines.Pricing` (nil field = unset, pointer to 0 = free); `TokenUsage` (0 = not
reported); `DecisionDetail` (provider answer metadata plus `effective`/`fallback` outcome).
`Record` is immutable and append-only with no exception; there is no conversation field. Attribution: `ID`
(`use_<uuidv7>`, assigned by `Service.Record` if empty); `MessageID` for all kinds (`llm`/`tool`/
`tts` → assistant reply, `stt` → user message, `decision` → interrupted assistant reply, `""` =
unattributed); `SessionID` for stt/tts/decision; `ProfileID`/`Model` snapshots (`""` for tool);
`Tool`; timestamps; duration; `TTFT` (`nil` when not measured); `Tokens`/`TokensKnown`
(llm/decision); audio in/out and characters (per kind); kept `Pricing` only when priced;
`CostMicros` (nil = unpriced; 0 with pricing = free); `Detail` on decision only.

`NewRecord` clones/validates pricing, sets `TotalTokens = prompt + completion`, computes
`CostMicros`, drops unpriced `Pricing`. `ValidateRecord` requires non-empty id, known
kind/outcome, non-zero `OccurredAt`, non-negative durations/tokens/quantities, `Tool` for tool
records, finite pricing ≥ 0, cost ≥ 0, and `Detail` only on decision records (valid effective/
fallback enums, finite numbers, valid JSON). `NewRecordID(now)` = `"use_"` + UUIDv7-like id from
stdlib `crypto/rand`.

**Cost rules** (integer micro-USD, `1e6 micros = $1`, `math.Round`):

- `llm`/`decision`: requires `TokensKnown` and pricing; `uncached = max(0, prompt − cached −
  cacheWrite)`. Cost is nil when a component with positive tokens has no price: uncached input
  needs `InputPerMTok`, completion needs `OutputPerMTok`; cached uses `CachedInputPerMTok` else
  `InputPerMTok`; cache write uses `CacheWritePerMTok` else `InputPerMTok`. Formula: `uncached·P_in
  + cached·P_cached + cacheWrite·P_write + completion·P_out` (prices per 1M tokens yield micros).
  `TotalTokens` is always `prompt + completion` (provider total ignored).
- `stt`: `round(AudioInMs · P_perMinute · 1000 / 60)`, nil when `AudioInMs <= 0` or `PerMinute`
  unset. `tts`: `round(CharsIn · P_perMChar)`, nil when `CharsIn <= 0` or `PerMChar` unset.
- `tool`: never priced, excluded from priced/unpriced counts.
- Unpriced versus free: absent price param → unpriced (nil); explicit `0` → free (`CostMicros`
  pointer to 0, counted as priced); all-empty `Pricing` is unpriced; non-finite/overflow costs are
  unpriced.

### Aggregation

`ModelRef{Kind, ProfileID, Model}`;
`CostSummary{CostMicros *int64 (nil when no billable call priced), PricedCalls, UnpricedCalls}`.
`OverallTotals` carries sorted non-tool `Models`, per-kind counts/failures/durations/quantities
(LLM and decision tokens separate with known flags; TTS/decode/TTFT timing), `FailedCalls`,
`CancelledCalls`, `Cost`. `ProfileTotals` (one `(kind, profileId, model)` snapshot; never tool)
mirrors these without the other-kind fields.
`Summary{Overall, Profiles []ProfileTotals}`; `Summarize(records []Record)`; there is no
conversation-scoped summary or owner selection.

**Aggregation rules**: `Overall` counts every record; `Profiles` has one entry per distinct
`(kind, profileId, model)` among non-tool records (tool records count only in Overall totals; one
engine type per profile). Empty slices are non-nil (`[]`); ordering is `(kind, profileId, model)`
lexicographic. Incompatible units are never summed: LLM and decision tokens are separate Overall
rows (known flag true only when at least one record reported tokens), audio/characters stay per
kind, cost is the only universal sum. Failed/cancelled calls count in counts, observed durations,
reported tokens and `FailedCalls` (plus per-kind failed counts). Average TTFT uses records that
reported one (overall LLM; profile its own); decode rate uses records with known tokens,
completion > 0, TTFT present and positive decode window (`DurationMs − TTFTMs`).

### Per-message cost, breakdown and reports

`CostBreakdown` (uncached input, cached-read input, cache-write input, completion output micros
including reasoning); `MessageCost{Micros, Breakdown}`; `MessageCosts(records) map[string]
MessageCost`. Sums priced `llm` records per non-empty `MessageID` into four components that
always add up to `Micros` (rounding residual added to the largest component or removed from the
largest positive ones). A message appears only when every `llm` record was priced (an unpriced
LLM step omits it; other kinds and empty `MessageID` ignored). `MessageUsagesForKnown(records,
knownMessageIDs)` builds the per-message report (`Messages`, `Unattributed`); `usage/ports`
exposes global `Summary`, `ListPage`, `ListByMessageIDs` and `ListUnattributed`; `usage/app`
provides `GlobalSummary`, `RecordsPage`, `MessageCosts`, `MessageUsageDetails` (one
`ListByMessageIDs` read per requested set). `Record` validates/computes (assigning `ID`/
`OccurredAt` when empty) and appends. Detailed contracts: [statistics.md](statistics.md).

## Integration contract (root only)

`internal/integrations/integrations.go` declares only: `ChannelKind string`;
`ChannelRef{Kind ChannelKind, ExternalRef string}`; `ChannelResponder`
(`SendText(ctx context.Context, channel ChannelRef, text string) error`, outbound text only). No
runtime, binding type/repository, `integrations/app`/`ports`, adapter, consumer, registry,
permission wiring or voice exists; no `channel_bindings` table exists in `000001_init.sql`. Tool
integration uses `tools.Tool` separately (roles are not mutually exclusive). Discord is a planned
channel (turns via Lily `SendMessages`, outbound via `ChannelResponder`); OpenCode a planned
model-invoked `tools.Tool` that owns its project selection (Lily has no project model).

## Compatibility

- Fresh single-dialogue schema only; old `lily.db` data is not migrated or opened
  ([persistence.md](persistence.md#compatibility-and-legacy-guard)). Restored messages may have
  nil stats, empty reasoning, nil tool calls, no activity index (getters return copies/nil) and
  unknown future activity versions decode to a generic fallback entry (saving keeps the version
  but rewrites entries; not lossless); invalid stored rows/kinds fail restore. After a terminal
  save failure, live UI activity/text may differ from the restored snapshot; reconciliation uses
  persisted state.
- Legacy settings/`profiles.json`: [settings-contracts.md](settings-contracts.md#compatibility).
  Usage rows within a fresh database may omit decision detail; `tool` records stay unpriced and
  excluded from profiles ([statistics.md](statistics.md#compatibility)).

## Verification and pending gates

- Invariants are enforced by `internal/*/domain` and covered by unit tests
  (`turn_reply_test.go`, `message_test.go`, `activity_test.go`, `toolcalls_test.go`,
  `voice_session_test.go`, `usage_test.go`, `settings/domain` tests); restore validation by
  repository tests ([persistence.md](persistence.md)); Lily prompt/facade/arbiter by
  `internal/lily/**/*_test.go`; bootstrap bridges by `internal/bootstrap/lily_test.go` and
  coordinator tests; tools by `internal/tools/*_test.go` and bootstrap tools tests; activity by
  `internal/conversation/domain/activity_test.go`, SQLite adapter tests and
  `internal/conversation/app/speech_signals_test.go`.
- Pending gates are owned elsewhere: P3/P6 hardware verification of the combined Sparse→Speex
  hybrid is pending and the echo-dominance gate stays Shadow-only and off under it
  ([barge-in.md](barge-in.md), [echo-cancellation.md](echo-cancellation.md)). Reply activity,
  speech, native desktop, real providers, hardware and user database checks remain unverified
  ([conversation-contracts.md](conversation-contracts.md#verification-and-pending-gates)). No
  other gate open.

## References

- [contexts.md](contexts.md), [ports.md](ports.md),
  [conversation-contracts.md](conversation-contracts.md),
  [settings-contracts.md](settings-contracts.md), [statistics.md](statistics.md),
  [audio-pipeline.md](audio-pipeline.md), [persistence.md](persistence.md)
- [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0025 standalone tools package and executor port](../decisions/0025-standalone-tools.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
  (integration contract: [discord.md](../integrations/discord.md),
  [opencode.md](../integrations/opencode.md))
