# Domain model

Status: Current
Scope: legal states, transitions, invariants and transaction boundaries of `Turn`/`Reply`/`Message`
(the single dialogue), `Settings`, `ProfileCatalog`, `VoiceSession`, the continuous voice draft,
the append-only global usage ledger, the `Lily` entity, the permission contract and the root
channel contract, with their value objects and errors. Lifecycle contracts, tools, replay,
budgets and value formulas owned elsewhere are linked instead of repeated. Decisions:
[ADR-0028](../decisions/0028-one-lily-one-history.md),
[ADR-0039](../decisions/0039-continuous-voice-draft.md).

State is closed and changes go only through invariant-checking methods. Conversation has no domain
events: streaming deltas are transport events and persistence is explicit turn
begin/checkpoint/finalize. IDs use readable prefixes (`msg_`, `vs_`) plus UUIDv7 except usage
record IDs (`use_<uuidv7>` from stdlib `crypto/rand`, no uuid dependency). Lily uses
`ApplicationID = "lily"`. There is no `ConversationID` or `conv_` ID anywhere.

## Context `lily` (core)

Application-wide entity and channel-independent policies
([ADR-0024](../decisions/0024-one-lily-entity.md)). The entity is not a singleton: every
`NewLily()` returns a distinct instance with stable `ID() = ApplicationID`, and the composition
root creates one entity and consumer service per app lifetime. Construction requires non-nil
interruption settings, history and decision ports and a positive timeout (`ErrInvalidConfig`;
`ErrInvalidInput`/`ErrInvalidResponse`). The entity holds no persistence, events, history or
per-turn state.

**Effective system prompt**: with no non-blank instructions, trim the directive; if empty return
the base unchanged; else trim the base and return the trimmed directive when the base is empty,
otherwise `<trimmed base>\n\n<trimmed directive>`. With enabled instructions, trim the base
(omit when empty), append each non-blank trimmed instruction in order, then the trimmed directive
when present, separating parts with blank lines. Personality comes solely from the user's
`SystemPrompt`; instructions add user-defined rules without changing identity and never persist.

**Send composer**: sending returns the generation port's `SendUserMessages` with a pure per-turn
`ComposeSystemPrompt func(string) string` closure; concurrent turns are isolated by the shared
coordinator and conversation admission (one active reply; no conversation target). Before
creating the turn, the send snapshots enabled ordered instructions once (a read error fails the
send); changes apply from the next reply. Conversation applies the function to a copy of the
active profile under its admission lock; nil leaves it unchanged; instructions and directives
are never persisted. Directives are transient (none for typed turns; voice supplies the retort
directive).

**Interruption policy**: `InterruptionDecision` (`yield`/`continue`/`retort`/`silence`).
Resolution order: non-empty caller fallback wins (yield with that fallback, no directive);
invalid choice yields `invalid_response`; valid yield/continue/silence keeps empty fallback and
directive; retort returns the trimmed retort prompt, else the default. The policy applies to a
voice draft resolved while a reply is active (`thinking` or `speaking`) with barge-in enabled;
an ordinary draft with no active reply sends directly. `silence` is for an explicit request to
stop talking and is not an ordinary-turn no-reply policy. Defaults are shared with settings UI. Settings snapshot,
history, budget and provider lifecycle belong to [barge-in.md](barge-in.md#interruption-policy);
resolution uses only the snapshot taken at speech onset, best-effort history (last 12 raw
messages; failure logs and omits context) and its bounded timeouts; the domain owns defaults and
outcome rules. Voice applies the outcome and records usage; it never reads settings or calls
models.

## Permission contract

The permissions package is pure (not a context): `Scope`, `Action`, `Decision` (`allow`/`deny`),
`Request` and `Authorizer { Authorize(ctx, Request) (Decision, error) }`. No enforcement, wiring,
UI or storage; future integrations request permission through it; nothing consumes it yet.

## Context `conversation` (core)

Domain states and invariants. Lifecycle, tool loop, stream and terminal semantics, replay,
activity, budgets and UI contract are owned by
[conversation-contracts.md](conversation-contracts.md); transactions by
[persistence.md](persistence.md).

### Value objects

`MessageID`; `Role` (`user`/`assistant`/`system`/`tool`; `tool` is a transient provider
tool-result role, never stored); `GenerationParams` (Temperature 0..2 default 0.7; TopP (0..1]
default 1; TopK >= 0, 0 = not set; MaxTokens > 0; presence/frequency penalties -2..2; Stop ≤ 4
strings; Seed `*int64`; defaults and `Validate()`, rejecting NaN/±Inf with
`ErrInvalidGenerationParams`); `ModelProfile` (LLM profile, system prompt, params; empty LLM
profile → `ErrInvalidModelProfile`, else generation-param validation).

### Turn and atomic begin

**User-message append**: `NewUserMessages` validates a non-empty batch with unique user IDs,
trims each text (empty → `ErrEmptyMessage`), and builds completed user messages in order without
a reply placeholder. It backs the barge-in `silence` path, which saves user messages only; no
turn, assistant message, generation or stream exists. Persistence inserts the whole batch
atomically and only when no assistant reply is active.

`Turn{UserMessages, Reply}` is the atomic unit of one accepted user batch plus exactly one
assistant reply; the reply ID is stable for events and cancellation. Creating a turn validates a
non-empty batch with unique user IDs different from the reply ID, trims each text (empty →
`ErrEmptyMessage`), and builds completed user messages in order plus one pending reply. Deep copy;
starting streams moves `pending` → `streaming`. Persistence commits the user batch and reply
together, checkpoints only the active reply (never history or stats), finalizes terminal state,
artifacts and stats atomically, and never rewrites a stored terminal reply; restore validates
state and emits nothing. There is no conversation aggregate, title, exchange move, list or
conversation-scoped state.

### Message, Reply and states

`Message` is an immutable stored dialogue message (identity, role, content, status, timestamps,
plus assistant-only optional stats, reasoning, tool calls and activity index); restore validates
all fields and getters return copies. Statuses: `pending`, `streaming`, `completed`, `failed`,
`cancelled`. `Reply` is the active assistant reply; it owns text and reasoning appends, activity
rounds, tool-call start and finish, terminal completion/failure/cancellation, projections and
cloning. `Complete` requires no running tool call and stores validated terminal stats; `Fail` and
`Cancel` accept pending or streaming and store stats; any other terminal transition fails with
`ErrInvalidMessageState`.

Status transitions (per reply):

| From | Method | To |
|---|---|---|
| — | `NewTurn` / `NewPendingReply` | `pending` |
| `pending` | `StartStreaming` | `streaming` |
| `streaming` | `AppendDelta`, `AppendReasoning`, `StartRound`, `EndRound`, `StartToolCall`, `FinishToolCall` | `streaming` |
| `streaming` | `Complete(now, stats)` | `completed` |
| `pending`, `streaming` | `Fail(reason, now, stats)` | `failed` |
| `pending`, `streaming` | `Cancel(now, stats)` | `cancelled` |

**Invariants**

- User messages are completed non-empty trimmed text with no assistant artifacts; IDs are unique
  within a turn and a reply ID cannot equal a user ID.
- At most one active reply application-wide: beginning a turn rejects while a `pending`/`streaming`
  assistant row exists (`ErrGenerationInProgress`), reinforced by a partial unique index;
  `pending`/`streaming` are assistant-only. `StartStreaming` moves `pending` → `streaming` only.
- Streaming appends are streaming-only and ignore empty input. Text adds a commentary range;
  reasoning adds a reasoning range and clips at the storage cap, latching clipping so later deltas
  are ignored without error. Storage caps, clipping and sticky truncation are in
  [conversation-contracts.md](conversation-contracts.md#assistant-artifacts-and-reasoning-replay).
- Tool calls: starting is streaming-only, appends `running`, returns the index, requires a name
  (`ErrInvalidToolCall`), clips arguments over the cap and sets sticky `Truncated`; optional
  trusted metadata is stored on the action entry. Finishing is streaming-only, sets
  `completed`/`failed`/`cancelled`; bad index, state or status or `Duration < 0` →
  `ErrInvalidToolCall`; result over the cap clips with sticky `Truncated`. Fail/cancel close
  running calls as failed (`IsError = true`) or cancelled (`false`). `Complete` rejects a running
  tool call; an empty final is allowed only if there were tool calls (a truly empty reply is
  failed by the app).
- Tool-call record IDs are unique: empty provider IDs synthesize `tc_<position>` (1-based skipping
  used IDs), collisions deduplicate as `<id>_2`, …; duration is process-local while active and
  persists as stored duration. Artifacts are assistant-only and immutable once terminal.
- `ReplyStats` is an immutable terminal assistant-only snapshot (restore rejects it earlier with
  `ErrInvalidReplyStats`); nil is valid for recovered or budget-failed replies. `Window >= 0`; at
  least one step; model steps `Duration > 0`; tool steps have a non-empty tool and `Duration >= 0`;
  `0 <= FirstOutput <= Duration`; tokens non-negative; unknown kind → `ErrInvalidReplyStats`.
  Presentation totals derive from reported model steps (total tokens = prompt + completion; a flag
  reports whether any step reported tokens); model and tool time sum step durations; decode time
  sums `Duration − FirstOutput` of model steps with known usage and positive completion, clamped
  ≥ 0; decode rate divides weighted completion tokens by decode time; TTFT is the first model
  step's `FirstOutput` when positive; tool-call summary counts by name in first-seen order; last
  step tokens use the last model step when its usage is known.
- Restore rejects artifacts on non-assistant roles, empty or duplicate tool-call IDs
  (`ErrInvalidMessageArtifacts`), running calls on terminal messages and invalid records
  (`ErrInvalidToolCall`). Activity (`ErrInvalidReplyActivity`): version ≥ 1; contiguous,
  quasi-ordered 1-based rounds with only the last open and never on a terminal message; unique
  entry IDs; non-generic entries reference ordered rounds; action entries have no range and
  reference a tool-call ID; text and reasoning ranges are UTF-8-aligned, non-empty and in bounds;
  timing ≥ 0 with end ≥ start. An unknown future version restores one generic fallback entry
  (saving keeps the version number but rewrites entries as that fallback, not lossless); invalid
  rows or kinds fail restore.
- Any change updates `updatedAt`; history order is the monotonic `seq`, never reordered.

Startup recovery runs once: every pending or streaming assistant reply becomes `failed`, keeping
its accepted user batch and stable ID, closing open activity rounds failed, failing running calls
with error and removing stats; recovery is transactional and its failure is fatal to startup.
`RoleTool` results and assistant tool-call provider messages are transient, never stored; the
tool loop stays in the conversation application layer
([ADR-0025](../decisions/0025-standalone-tools.md)).

### Domain errors

Sentinels wrapped with `%w` and checked with `errors.Is`: `ErrEmptyMessage`,
`ErrGenerationInProgress`, `ErrMessageNotFound`, `ErrInvalidMessageState`,
`ErrInvalidGenerationParams`, `ErrInvalidModelProfile`, `ErrContextBudgetExhausted`,
`ErrInvalidReplyStats`, `ErrInvalidToolCall`, `ErrInvalidMessageArtifacts`,
`ErrInvalidReplyActivity`.

## Context `settings` (supporting)

Two aggregates, `Settings` and `ProfileCatalog`
([ADR-0009](../decisions/0009-profiles-and-secrets.md)). Each `Settings` mutator takes `now`,
updates `updatedAt` and emits `SettingsUpdated{Field, OccurredAt}`; restore emits none. The
application saves a value copy before publishing; a save failure leaves state unchanged.
Validation, update, legacy-load semantics and compatibility are owned by
[settings-contracts.md](settings-contracts.md#settings-validation-and-update-semantics); the
service has no profile list, exposes read-only built-in prompts and applies updates immediately.

### Aggregate `Settings`

**Invariants**

- Defaults: empty selection and prompts, playback volume 1.0, TTS voice `""`, barge-in on,
  microphone and Lily voice capabilities on, noise suppression on at 15 dB, microphone
  speech-start sensitivity `-50` dBFS, dictation pauses `200` ms fragment and `2500` ms send, TTS
  phrase limit 120 runes, preserve thinking on, device
  IDs `""`, default generation parameters, neutral tool access enabled on with empty MCP
  server/tool/trust maps, and empty ordered instructions; a missing server or tool switch means
  enabled.
- Restore materializes default generation parameters for an empty profile with zero params;
  non-zero params or a non-empty profile validate. Out-of-range or cross-field-invalid values
  fail load without clamping:
  noise dB 0..40 (`ErrInvalidNoiseSuppressionDb`), microphone sensitivity `-80..0` dBFS
  (`ErrInvalidMicSensitivityDb`), fragment pause 1..10000 ms (`ErrInvalidFragmentSilenceMs`),
  send pause 1..60000 ms with send ≥ fragment (`ErrInvalidSendSilenceMs`), phrase limit 20..1000
  (`ErrInvalidTTSPhraseLimitRunes`), arbiter
  prompt ≤ 8000 runes (`ErrInvalidArbiterPrompt`), playback volume finite in `[0,1]`
  (`ErrInvalidPlaybackVolume`), TTS voice trimmed ≤ 100 runes (`ErrInvalidTTSVoice`), audio
  device trimmed opaque ID ≤ 256 runes (`ErrInvalidAudioDevice`).
- Agent settings validate through copy-returning getters: neutral tool access is a committed
  switch with a process-local generation; MCP preference maps ≤ 256 entries with
  trimmed UTF-8 identifiers ≤ 128 bytes (`ErrInvalidMCPPreference`); instructions are ≤ 64 unique
  entries with trimmed non-empty IDs ≤ 128 bytes, names 1–100 runes and content 1–16 KiB
  (`ErrInvalidInstruction`), update/delete require an existing ID (`ErrInstructionNotFound`),
  and reorder requires an exact permutation (`ErrInvalidInstructionOrder`). Details:
  [settings-contracts.md](settings-contracts.md#agent-preferences-and-instructions).
- Profile selection allows empty IDs; the application checks existence and type match (`decision`
  for the arbiter); an empty arbiter disables arbitration (immediate yield). Custom arbiter
  prompts replace defaults and never enter history.
- The user controls are noise suppression and its dB (owner decision 24), microphone
  speech-start sensitivity ([ADR-0038](../decisions/0038-manual-microphone-sensitivity.md)),
  dictation pauses, playback volume, TTS voice, barge-in, TTS phrase limit, preserve thinking,
  audio devices,
  agent MCP switches/trust and ordered instructions, and the independent microphone and Lily
  voice capabilities. Barge-in defaults on (saved off is honored as half-duplex); AEC has no off
  switch. Neutral tool access, instructions and MCP switches are snapshot per send/reply and
  never enter dialogue history. Read timing, legacy defaults and event effects:
  [settings-contracts.md](settings-contracts.md#preferences-consumed-by-other-contexts),
  [voice-contracts.md](voice-contracts.md#active-profiles-and-audio-preferences).
- `SettingsUpdated.Field` carries the changed field name.

### Aggregate `ProfileCatalog`

An engine profile is an `engines.Profile` alias without stored secret reference; its derived
secret reference is `LILY_<TYPE>_<ID>` (uppercased, `-` → `_`); profiles are keyed by `(type,
id)`, unique within type.

**Invariants:** trimmed ID matches `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`, engine non-empty, type one
of `llm`/`stt`/`tts`/`decision`, params normalize to a JSON object (`{}` when empty or null);
non-object JSON is rejected.
Add rejects duplicate keys (`ErrDuplicateProfile`) and catalog-wide derived-secret-reference
collisions (`ErrInvalidProfile`, e.g. `foo-bar` vs `foo_bar` or case variants); update and delete
require an existing key (`ErrProfileNotFound`) and update rejects collisions; getters return
copies. Legacy `secret_ref` is ignored on load and dropped on save. Engine registration and
parameter validation belong to [engines.md](engines.md) and settings validation; deleting a
referenced profile is forbidden. Persisted as `profiles.json` v1, never SQLite.

## Context `voice` (core)

### Value objects

`VoiceSessionID`; `SpeechSegment` (float32 mono PCM in [-1,1], 16000 Hz, `StartedAt` offset from
session start) with `Duration()`; `Transcript` (trimmed non-empty text, BCP-47 language or `""`).
Constructors reject empty buffers, any other sample rate (`ErrInvalidSegment`), empty transcribed
text (`ErrEmptyTranscript`) and copy audio. An empty STT transcript maps to `NoSpeechDetected`,
not `TranscriptionFailed`.

### Aggregate `VoiceSession`

The single voice session is target-free: no `ConversationID`, no target mapping, no conversation
switch, create or move. `SetMicIntent(sequence, enabled)` is the ordered microphone intent
(`EnableMic`/`DisableMic` are app wrappers). Voice turns go to the one dialogue through the voice
dialogue port ([conversation-contracts.md](conversation-contracts.md#dialogue-port)).

`VoiceState`: `idle`, `listening`, `capturing`, `transcribing`, `arbitrating`, `thinking`,
`speaking` (`Validate()` → `ErrInvalidVoiceState`). `InterruptionDecision`: `yield`, `continue`,
`retort`, `silence` (`Validate()` → `ErrInvalidDecision`). Fields: id, state, `micEnabled`,
`interrupting` (a barge-in attempt started from `speaking`; the reply may still be active),
`startedAt`, segment, transcript. A new session starts `idle` with mic off and emits
`VoiceSessionStarted`. The mic
target is `listening` when enabled else `idle`; the abort target is `speaking` while interrupting,
else the mic target. Methods take `now` and clear segment or interrupting as applicable.

| Method | From → To | Effect / event |
|---|---|---|
| `EnableMic` | `idle` → `listening`; `thinking`/`speaking` keep | sets `micEnabled`; idempotent while on; `MicEnabled` |
| `DisableMic` | `listening` → `idle`; `thinking`/`speaking` keep; capture/transcribe/arbitrate → `speaking` if `interrupting` else `idle` | clears `micEnabled`, segment, interrupting; only `MicDisabled` |
| `SpeechStarted` | `listening` → `capturing` | `SpeechStarted` |
| `SpeechEnded(seg)` | `capturing` → `transcribing` | validates and copies segment; `SpeechSegmentCaptured` |
| `SpeechDiscarded` | `capturing` → abort target | `SpeechDiscarded` |
| `TranscriptionFailed` | `transcribing` → abort target | `TranscriptionFailed` |
| `NoSpeechDetected` | `transcribing` → abort target | not a failure; `NoSpeechDetected` |
| `TranscriptReady(t, arbiterAvailable)` | `transcribing` → `thinking`; `arbitrating` if interrupting with arbiter; `thinking` + `InterruptionDecided{yield}` if interrupting without arbiter | validates transcript; `TranscriptReady` |
| `Interrupted` | `speaking` → `capturing` | requires `micEnabled`; sets `interrupting`; `BargeInDetected` |
| `InterruptionDecided(d)` | `arbitrating` → `thinking` (yield/retort/silence) or `speaking` (continue) | validates decision; clears `interrupting`; `InterruptionDecided` |
| `SpeakingStarted` | `thinking` → `speaking` | `SpeakingStarted` |
| `SpeakingFinished` | `speaking` → `micTarget` | `SpeakingFinished` |
| `SpeakingFailed` | `speaking` → `micTarget` | TTS/synthesis error; `SpeakingFailed` |
| `PlaybackStopped` | `speaking` → `thinking` | clears segment and interrupting; `PlaybackStopped` |
| `ReplyFinished` / `ReplyFailed` | `thinking` → `micTarget` | same-named event |
| `StartPendingTurn` | `listening` → `thinking` | `PendingTurnStarted` |
| `Stop` | any → `idle` | `micEnabled=false`, clears interrupting/segment/transcript; `idle` is a no-op without event; else `VoiceSessionStopped` |
| `AbortPendingSpeech` | `capturing`/`transcribing`/`arbitrating` → abort target | clears attempt state; no reply or playback cancel |
| `AbortInterruption` | `arbitrating` → abort target | cancels the in-flight arbitration without a decision; `SpeechDiscarded` |

**Invariants**

- Transitions strictly follow the table; invalid ones return `ErrInvalidStateTransition` with the
  pair. State-changing methods emit their event; every event carries `SessionID` and `OccurredAt`.
  `Stop` from `idle`, `EnableMic` while on and `DisableMic` while off are silent no-ops. `Stop` is
  app-shutdown teardown, not the mic button.
- `DisableMic` emits only `MicDisabled` even when discarding. `EnableMic` is allowed from `idle`,
  `thinking` and `speaking` (state kept); there is no conversation target or target-switch event.
- `SpeechEnded` requires a valid segment, kept until `TranscriptReady`, `TranscriptionFailed` or
  `NoSpeechDetected` (which clear it). `NoSpeechDetected` is not a failure; `arbiterAvailable`
  comes from the interruption preparation snapshot at draft speech onset.
- `Interrupted` is domain-valid only from `speaking` with the mic enabled; the barge-in policy
  check, active-turn requirement and thinking-phase arbitration belong to
  [barge-in.md](barge-in.md). Playback and
  TTS wait for the decision; `InterruptionDecided` is valid only from `arbitrating` and clears
  `interrupting`; Lily resolves policy errors, timeouts, low confidence, refusal or invalid
  results to `yield`, and voice applies the effective decision and directive. `silence` moves
  to `thinking` like `yield`; the user-only append and return to `listening`/`idle` are voice
  application behavior ([barge-in.md](barge-in.md#outcomes)).
- Microphone effects on capture, STT, pending barge-in drafts and playback are owned by
  [voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery),
  [audio-pipeline.md](audio-pipeline.md) and [barge-in.md](barge-in.md); the session state reflects
  the table above. The continuous voice draft is independent of the session states in the table.
  Audio is never stored; only voice presentation events may spill to the event
  spool ([audio-pipeline.md](audio-pipeline.md#memory-and-temporary-audio-spool),
  [voice-contracts.md](voice-contracts.md#event-spool)).
- Errors: `ErrInvalidStateTransition`, `ErrInvalidVoiceState`, `ErrInvalidDecision`,
  `ErrInvalidSegment`, `ErrEmptyTranscript`, `ErrInvalidDraftConfig`, `ErrDraftActive`,
  `ErrDraftDraining`.

### Voice draft state

The voice app owns one continuous `Draft` independently of the reply and `VoiceSession` state
([ADR-0039](../decisions/0039-continuous-voice-draft.md)); its service and event contract is
[voice-contracts.md](voice-contracts.md#continuous-voice-draft) and capture workflow
[audio-pipeline.md](audio-pipeline.md#continuous-voice-draft).

- `DraftConfig` carries positive millisecond fragment and send pauses with send ≥ fragment
  (`ErrInvalidDraftConfig`); the app freezes one config per draft.
- `DraftStatus` is `idle`, `capturing`, `transcribing` or `recoverable`. `autoSend` is armed in
  `capturing`/`transcribing`; the send deadline switches to `transcribing` with countdown zero
  and is frame-counted at 16 kHz (32 ms VAD frames). `recoverable` disables automatic submission,
  retains recognized text and never auto-sends; accepted fragments drain before dismissal.
- Recognized fragments are trimmed and joined by single spaces in speech order; the unit version
  strictly increases on emitted changes. `DismissRecoverable` clears only a recoverable draft
  (`ErrDraftActive` for active; the app adds `ErrDraftDraining` while accepted fragments drain).

## Context `usage` (supporting)

Append-only global ledger and pure cost and aggregation rules
([ADR-0016](../decisions/0016-dialogue-statistics.md)). It imports no context: opaque attribution
ids and engine pricing only. Consumers own their usage recorder ports; attribution, unpriced
versus free, snapshot and reporting semantics are owned by
[statistics.md](statistics.md#usage-attribution).

**Record invariants**: `Record` is immutable and append-only with no exception and no
conversation field. Kinds `llm`/`tool`/`decision`/`stt`/`tts`; outcomes `ok`/`failed`/`cancelled`;
pricing fields nil = unset, pointer to 0 = free; tokens 0 = not reported; decision detail only on
decision records. Validation requires a non-empty ID (`use_<uuidv7>`, generated when empty), known
kind and outcome, non-zero occurrence time, non-negative durations, tokens and quantities, a tool
name for tool records, finite non-negative pricing and cost, and valid decision detail
(effective/fallback enums, finite numbers, valid JSON). Creating a record clones and validates
pricing, sets total tokens to prompt plus completion and computes cost micros, dropping unpriced
pricing.

**Cost rules** (integer micro-USD, `1e6 micros = $1`, `math.Round`):

- `llm`/`decision`: requires known tokens and pricing; `uncached = max(0, prompt − cached −
  cacheWrite)`. Cost is nil when a component with positive tokens has no price: uncached input
  needs the input price, completion needs the output price; cached uses cached-input price else
  input price; cache write uses cache-write price else input price. Formula: `uncached·P_in +
  cached·P_cached + cacheWrite·P_write + completion·P_out` (per-1M prices yield micros). Total
  tokens is always prompt plus completion (provider total ignored).
- `stt`: `round(AudioInMs · P_perMinute · 1000 / 60)`, nil when `AudioInMs <= 0` or the price is
  unset. `tts`: `round(CharsIn · P_perMChar)`, nil when `CharsIn <= 0` or the price is unset.
- `tool`: never priced, excluded from priced/unpriced counts.
- Unpriced versus free, empty pricing and non-finite or overflow costs:
  [statistics.md](statistics.md#unpriced-versus-free-and-snapshot-consistency).

**Aggregation rules**: Overall counts every record; Profiles has one entry per distinct
`(kind, profileId, model)` among non-tool records (tool records count only in Overall; one engine
type per profile). Slices are non-nil; ordering is `(kind, profileId, model)` lexicographic.
Incompatible units are never summed: LLM and decision tokens are separate Overall rows (known flag
true only when at least one record reported tokens), audio and characters stay per kind, cost is
the only universal sum. Failed and cancelled calls count in counts, observed durations, reported
tokens and failure counters. Average TTFT uses records that reported one (overall LLM; profile
its own); decode rate uses records with known tokens, completion > 0, TTFT present and positive
decode window (`duration − TTFT`). There is no conversation-scoped summary or owner selection.
Per-message breakdown, report and UI contracts: [statistics.md](statistics.md).

## Integration contract (root only)

The root integrations contract declares only a channel kind, `ChannelRef{Kind, ExternalRef}` and
`ChannelResponder` (`SendText(ctx, channel, text) error`, outbound text only). No runtime,
binding type or repository, app or ports, adapter, consumer, registry, permission wiring or voice
exists; no `channel_bindings` table exists. Tool integration uses the standalone tools package
separately (roles are not mutually exclusive). Discord is a planned channel (turns via Lily's
send entry, outbound via the responder); OpenCode is a planned model-invoked tool that owns its
project selection (Lily has no project model).

## Compatibility

Restored messages may have nil stats, empty reasoning, nil tool calls and no activity index
(getters return copies or nil); an unknown future activity version decodes to a generic fallback
entry and is not preserved losslessly on rewrite; invalid stored rows or kinds fail restore.
After a terminal save failure, live UI state may differ from the restored snapshot;
reconciliation uses persisted state. Schema and legacy database guard:
[persistence.md](persistence.md#compatibility-and-legacy-guard). Legacy settings and profiles:
[settings-contracts.md](settings-contracts.md#compatibility). Usage detail and tool-record
compatibility: [statistics.md](statistics.md#compatibility).

## Verification and pending gates

Domain invariants are covered by unit tests on the domain packages; restore validation by
repository tests ([persistence.md](persistence.md#verification-and-pending-gates)); Lily prompt
and policy, composition-root bridges, tools and reply activity by automated checks
([testing.md](../standards/testing.md)). Pending gates belong to their owners: P3/P6 owner
hardware verification of the combined Sparse→Speex hybrid ([barge-in.md](barge-in.md),
[echo-cancellation.md](echo-cancellation.md)); the echo-dominance gate and its diagnostics were
removed (item 68); reply activity, speech, native desktop, real
providers, hardware and user database checks remain unverified
([conversation-contracts.md](conversation-contracts.md#verification-and-pending-gates)). No other
gate is open.

## References

- [contexts.md](contexts.md), [ports.md](ports.md),
  [conversation-contracts.md](conversation-contracts.md),
  [settings-contracts.md](settings-contracts.md), [statistics.md](statistics.md),
  [audio-pipeline.md](audio-pipeline.md), [persistence.md](persistence.md)
- [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0029 MCP tools and system instructions](../decisions/0029-mcp-tools-and-system-instructions.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0025 standalone tools package and executor port](../decisions/0025-standalone-tools.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0034 silence as a barge-in outcome](../decisions/0034-silence-barge-in-outcome.md)
  (integration contract: [discord.md](../integrations/discord.md),
  [opencode.md](../integrations/opencode.md))
