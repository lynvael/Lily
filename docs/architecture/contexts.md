# Bounded contexts and dependency map

Status: Current
Scope: context boundaries and classification, ubiquitous language, compile-time and runtime
dependency rules (including `depguard` enforcement) and data ownership. Storage mechanics:
[persistence.md](persistence.md); aggregate invariants: [domain-model.md](domain-model.md).
Decision for the single dialogue: [ADR-0028](../decisions/0028-one-lily-one-history.md).

## Contexts

| Context | Package | Type | Responsibility |
|---|---|---|---|
| Conversation | `internal/conversation` | Core | The single dialogue: turns, messages, reply generation/stream, paged history and context reader |
| Lily | `internal/lily` | Core | Application-wide entity: shared `SendMessages` with per-turn prompt composer, interruption arbitration, outbound `lily/ports` ([ADR-0024](../decisions/0024-one-lily-entity.md)) |
| Voice | `internal/voice` | Core | Voice session, segmentation, STT/dialogue/TTS/playback orchestration; numeric-only Debug diagnostics |
| Settings | `internal/settings` | Supporting | Profiles and catalog, selected profiles, prompts, preferences, secrets status; defaults/merge in `settings/app` |
| Usage | `internal/usage` | Supporting | Global append-only `usage_records` ledger, pricing snapshot, cost, attribution, decision detail, aggregation; no text or audio |
| Tools | `internal/tools` | Standalone | App tool definitions, registry (custom only, no built-in tools), validation, execution; stdlib only ([ADR-0025](../decisions/0025-standalone-tools.md)) |
| Integrations | `internal/integrations` | Supporting (contract) | Root channel contract: `ChannelKind`, `ChannelRef`, `ChannelResponder.SendText`; no runtime or wiring ([ADR-0024](../decisions/0024-one-lily-entity.md)) |
| Engine Registry | `internal/engines` | Generic | Registry/factories, descriptors, parameter schemas, capabilities, pricing types |
| Platform | `internal/platform` | Generic | Config, atomic file writer, secrets, logging (shared level, `Reader`), `httpx`; context-free |
| Vision (future) | `internal/vision` | Supporting | Screen/webcam capture and description; absent in the MVP ([features/vision.md](../features/vision.md)) |

Drivers (`internal/ui`; Discord and OpenCode are planned) and outbound adapters (`adapters/...`)
live outside the contexts. `internal/permissions` is a pure contract package (`Scope`, `Action`,
`Decision`, `Request`, `Authorizer`), not a context. `internal/integrations` holds only the root
channel contract; tool integrations use `tools.Tool` separately and the roles are not mutually
exclusive. Structure — [project-structure.md](project-structure.md); schema —
[persistence.md](persistence.md).

## Classification

- **Core**: `conversation`, `lily`, `voice` — product value and volatile rules. `lily` has no
  persistence, imports no context, lives in memory for one application lifetime and exposes its
  outbound ports in `lily/ports`.
- **Supporting**: `settings`, `usage` — not the differentiator. `settings` depends on the core
  language; `usage` is self-contained (opaque ids + `engines` pricing types) behind consumer
  recorder ports. `integrations` is contract only; `vision` is future.
- **Generic**: `engines` (registry mechanics, schemas, pricing), `platform` (scalar config,
  secrets, logs). Provider, VAD/audio, keyring and storage implementations are adapters.
- **Standalone**: `tools` — stdlib only, no persistence or own ports, reached through
  `conversation/ports.ToolExecutor[Event]`, bridged once per service in bootstrap.

## Ubiquitous language

Terms are used in code and documents without synonyms; details in the linked owner.

| Term | Meaning |
|---|---|
| `Turn` | One accepted batch of user messages plus one assistant reply; atomic begin, current-reply checkpoints, atomic terminal final; the unit of execution and durability ([conversation-contracts.md](conversation-contracts.md)) |
| `Lily` | Application-wide assistant entity (`lily/domain.Lily`, `ApplicationID = "lily"`) and channel-independent policies; no history or turn state; not a singleton ([ADR-0024](../decisions/0024-one-lily-entity.md)) |
| `Reply ID` (`replyID`) | The active assistant message ID (`msg_` UUIDv7), stable across streaming events, persistence and cancellation; stale/terminal IDs are safe no-ops |
| `Lily SendMessages` | Shared text/voice turn entry (`lily/app.Service[Stream].SendMessages(Texts, Directive)`); builds the per-turn composer and calls `lily/ports.Generation[Stream].SendUserMessages` |
| `Turn coordinator` | Bootstrap's single reply reader for typed and STT turns: admission order, `FromVoice` origin, UI/voice dispatch, retirement of residual speech before the next turn barrier |
| `Effective system instructions` | `EffectiveSystemPrompt` whitespace policy, applied under conversation admission, never persisted ([domain-model.md](domain-model.md#context-lily-core)) |
| `Message` | Role (`user`/`assistant`/`system`), status, text; assistant-only reasoning, tool-call artifacts and activity index |
| `Dialogue history` | Bounded `seq` keyset pages of messages for UI/usage; not memory |
| `Context reader` | Separate lightweight query path returning bounded completed user/assistant groups for the provider request under the ADR-0014 budget; not memory |
| `ModelProfile` | LLM profile reference, system prompt, `GenerationParams` |
| `GenerationParams` | Sampling parameters: temperature, top-p, top-k, max tokens, penalties, stop, seed |
| `Engine` | Port implementation (`ChatModel`/`Transcriber`/`Synthesizer`/`DecisionModel`) under an `EngineID` |
| `EngineProfile` | Configured engine (`ProfileID`, type, engine, endpoint, model, params); no stored `secret_ref` (derived `LILY_<TYPE>_<ID>`) |
| `ProfileCatalog` | Profiles keyed by `(type, id)` in `profiles.json` v1 |
| `Capabilities` | Engine capabilities and `ParamSpec` schema |
| `SpeechSegment` | 16 kHz mono speech fragment selected by the VAD segmenter |
| `Transcript` | Recognized text of a segment |
| `VoiceSession` | Target-free voice state (`idle`/`listening`/`capturing`/`transcribing`/`arbitrating`/`thinking`/`speaking`) and mic flag |
| `App tool` | Model-invoked function-calling action defined, validated and executed in `internal/tools`; custom registry only, no built-in tool or conversation side effect ([ADR-0025](../decisions/0025-standalone-tools.md)) |
| `ToolExecutor[Event]` | `conversation/ports` consumer port (`Definitions`, `Execute(ctx, call)`), bridged over `tools.Registry` |
| `Barge-in` | User speech during `speaking` (mic on, `bargeIn`); always-on AEC; `yield`/`continue`/`retort` ([barge-in.md](barge-in.md)) |
| `Echo cancellation (AEC)` | Always-on progressive Sparse→Speex hybrid removing playback reference before VAD; noise suppression tunes the Speex preprocessor ([ADR-0013](../decisions/0013-echo-cancellation.md)) |
| `Arbiter` | Optional interruption policy owned by Lily (`lily/arbiter` over the same entity; `lily/app` delegates); voice executes and records usage ([barge-in.md](barge-in.md)) |
| `DecisionModel` | Choice-question port in `lily/ports` (`POST {endpoint}/decisions`); optional `ContextWindowReporter` ([providers.md](providers.md#decisions-typesafe-jev-protocol)) |
| `Generation[Stream]` | `lily/ports` outbound port bridged to `conversation/app.SendUserMessages` |
| `voice/ports.Interruption` | Voice port bridged to Lily: `Prepare` at speech onset, `Resolve` after STT ([voice-contracts.md](voice-contracts.md#interruption-port)) |
| `StreamingSynthesizer` | Optional `Synthesizer` extension (`SynthesizeStream`); implemented by `omnivoice` ([ADR-0011](../decisions/0011-streaming-tts.md)) |
| `Context window budget` | Trims to `context_window`: interruption budget (default 16384) and chat-history budget (unset = no trim; whole-group newest → oldest through the context reader) ([ADR-0012](../decisions/0012-decision-context-budget.md), [ADR-0014](../decisions/0014-llm-context-budget.md)) |
| `Audio device` | Opaque device ID (`""` = system default); capture never falls back, playback retries once with the default ([ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md)) |
| `Microphone level monitor` | Ephemeral `voice/app` capability emitting `voice.micLevel {level, error?}`; never buffered or spooled |
| `TTS phrase limit` | `ttsPhraseLimitRunes` (20..1000, default 120) read once per reply; sentence-boundary split, remainder flushed at reply end; read error falls back to 120 ([ADR-0018](../decisions/0018-tts-phrase-limit.md)) |
| `Reasoning replay` | `preserveThinking` (default `true`): stored reasoning replayed as `reasoning_content`; the round's own reasoning always goes back ([conversation-contracts.md](conversation-contracts.md#assistant-artifacts-and-reasoning-replay)) |
| `Message artifacts` | Assistant-only reasoning/tool-call records: 128 KiB reasoning and 16 KiB arguments/result caps, `Truncated`; statuses `running`/`completed`/`failed`/`cancelled`; reply activity uses shared `reply.*` events, never the voice spool |
| `Reply activity index` | Versioned ordered reply entries with canonical ranges or tool-call IDs, rounds, timing and trusted metadata; never replayed or budgeted ([ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)) |
| `Speech eligibility` | First technical round streams and flushes at tool boundary; later rounds speak only final text; action-only success adds no speech ([audio-pipeline.md](audio-pipeline.md#speech-eligibility-and-live-voice-activity)) |
| `Reply stats` | Snapshot on terminal assistant messages (`message_stats`): model/profile/window, ordered steps, totals; nil for recovered or budget-failed replies |
| `Usage record` / ledger | One call in global `usage_records` (kind, message/session attribution, profile/model, outcome, duration/TTFT, quantities, price snapshot, `cost_micros`, decision detail); strictly append-only |
| `Global usage` | All-time `Overall` plus one view per distinct `(kind, profileId, model)` snapshot across the whole dialogue; bounded paged detail; cost is the only universal sum |
| `Per-message statistics` | Ledger view grouped by `message_id` and `(kind, profileId, model)`; empty/unknown ids → `Unattributed` ([ADR-0020](../decisions/0020-per-message-statistics.md)) |
| `Decision detail` | Resolution's `effective` decision, `fallback` (`""` when applied) and answer snapshot (raw ≤ 64 KiB) in `detail_json` |
| `Pricing` | Optional USD snapshot (`engines.Pricing`): unset = unpriced, pointer to 0 = free |
| `Recording level` | Shared `log/slog` level from `config.json` `logLevel`; `.env`/environment `LILY_LOG_LEVEL` overrides and locks it (default `debug`) ([ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md)) |
| `Journal` | Separate Wails window (`"journal"`, `/journal.html`) viewing `lily.log`/`lily.log.1` by polling; recovers rotation; tolerates legacy text lines |
| `Channel contract` | `internal/integrations` root contract: `ChannelKind`, `ChannelRef{Kind, ExternalRef}`, `ChannelResponder.SendText(ctx, ChannelRef, text) error` outbound text only; no binding or implementation |
| `Permission contract` | `internal/permissions` `Scope`, `Action`, `Decision`, `Request`, `Authorizer` ([domain-model.md](domain-model.md#permission-contract)) |

## Dependency map

Compile-time direction:

- Domains import only stdlib, `github.com/google/uuid` (IDs in `conversation`/`voice`; `usage`
  uses `crypto/rand`), `internal/engines` identifiers/value types (`Pricing`, `ProfileID`) and
  `settings/domain` → `conversation/domain` value types; `lily/domain` is stdlib-only.
- Apps import their own domain/ports, stdlib, `engines.ProfileID` and pure utilities
  (`internal/audio` for `voice/app`); external services only through consumer ports.
- `tools`, `integrations`, `permissions` and `engines` are stdlib-only/context-free; `platform/*`
  is context-free and may use approved libraries (e.g. `koanf` in `config.go`);
  `adapters/*` import consumer ports/domain and engines/platform helpers, never `ui`, `bootstrap`,
  app packages or `tools`; `ui/*` maps app services/ports/value types; `bootstrap` wires all.

Runtime wiring owned by bootstrap:

- `conversation/app` → `DialogueRepository` (SQLite), `ChatModelFactory` → registry/settings,
  `ProfileProvider`/`ReplyPreferences` over `settings/app`, `ToolExecutor[ReplyEvent]` over
  `internal/tools` (empty registry or custom tools once per service).
- `lily/app` → `Generation[ReplyStream]` over `conversation/app.SendUserMessages`; `arbiter` reads
  settings via `InterruptionSettingsProvider`, history via `History` (last 12 raw messages from
  `conversation/app.RecentMessages`), decisions via `DecisionModelFactory` and the engine registry.
- `turnCoordinator` → Lily `SendMessages` for UI typed sends and voice `Dialogue.SendMessages`;
  it owns admission order, `FromVoice`, UI event sink and voice `HandleReplyEvent`/
  `HandleReplySettled`, and calls `RetireReplySpeech(previousID)` before the next turn barrier.
- `voice/app` → `Dialogue` (`SendMessages` → coordinator/Lily; `CancelReply` by reply ID),
  `Interruption` → Lily `PrepareInterruption`/`ResolveInterruption`, `ActiveAudioProfiles`/
  `AudioPreferences` → settings.
- `conversation/app` and `voice/app` → `UsageRecorder` → bootstrap usage adapter → `usage/app` →
  SQLite `UsageRepository`.
- `ui.ChatService` → `ChatBackend` (`SendMessage` → coordinator/Lily; history/cancel/latest stats
  → coordinator → `conversation/app`; costs → `usage/app`); `ui.UsageService` → `usage/app` +
  `HistoryReader` (coordinator → `conversation/app`); `ui.VoiceService` → `voice/app`;
  `ui.JournalService` → `journalAdapter` → `platform/logging` + config + window orchestrator.

Invariants at the seam: `ProfileProvider` is declared in `conversation/ports`; `settings/app`
never calls `conversation/app`; factories resolve profiles via `settings/app.GetProfile` on each
`Build`; bootstrap `newLilyService` creates one Lily entity and `lily/app.Service[ReplyStream]`
per application lifetime; `lily/app.Service` delegates interruption to one `lily/arbiter.Arbiter`
over the same entity; `SendMessages` builds a per-turn `ComposeSystemPrompt` closure applied by
`conversation/app` to a copy of the loaded `ModelProfile` for that turn only (never persisted).
Conversation keeps the LLM loop, artifacts, metering and cancellation; there is no conversation
aggregate, move or conversation target. `internal/integrations` stays a root channel contract:
future Discord traffic uses Lily `SendMessages` + `ChannelResponder.SendText`; OpenCode is a
planned `tools.Tool`; no permission checks exist.

### Import rules

1. **Domain purity.** `*/domain` imports only stdlib, `uuid` (IDs in `conversation`/`voice`),
   `internal/engines` identifiers/value types and, under rule 5, `conversation/domain`
   (`settings/domain` only); `lily/domain` and `usage/domain` import no context. Forbidden:
   `adapters/...`, `platform/...`, `internal/tools`, `internal/lily`, `net/http`, DB drivers/libs,
   Wails, `ui`, external SDKs. Core domains import neither supporting nor other core domains.
2. **App depends on its own domain and ports.** `*/app` imports `*/domain`, `*/ports` (where
   separate), stdlib and shared pure utilities (`internal/audio`, `engines.ProfileID`;
   `settings/app` may use `engines` value types). `lily/app` imports `lily/domain`,
   `lily/arbiter`, `lily/ports`, `engines.ProfileID`; `lily/arbiter` (same context) the same
   without `lily/app`; `lily/ports` imports stdlib, `ProfileID`, `encoding/json`/`context`.
   External services only through consumer ports. `voice/app` imports neither
   `conversation/app` nor `conversation/domain`; `lily/app` imports no other context, platform,
   adapter or UI; `settings/app` uses `conversation/domain` only, never `conversation/app` or
   `conversation/ports`. Only `engines.ProfileID` is allowed in core apps. `conversation/app` never
   imports Lily; it invokes the optional `ComposeSystemPrompt func(string) string` supplied on a
   send command. Conversation production code never imports `internal/tools`; it requires
   `ports.ToolExecutor[ReplyEvent]` (tests under `internal/conversation/**` may import tools for
   test executors).
3. **Ports are declared by the consumer.** Each context declares its ports in its own package;
   adapters import and implement them (port map — [ports.md](ports.md)): SQLite
   (`DialogueRepository`, `EventSpool`, `UsageRepository`), JSON files (`SettingsStore`,
   `ProfileStore`), keyring (`Keyring`; non-Windows unavailable stub), malgo (`cgo`/`!cgo` stub,
   audio I/O and device listing), `adapters/decision/decisions` (`lily/ports.DecisionModel`,
   protocol only). Bridge adapters (`Dialogue`, `Interruption`, `lilyGenerationAdapter`,
   `lilyInterruptionSettings`, `lilyHistory`, both `UsageRecorder` ports, `ToolExecutor`, UI
   `ChatBackend`, `turnCoordinator`) live only in `internal/bootstrap`. `platform/secrets` declares
   `Keyring`/`Store`, adapted in bootstrap to `engines.SecretResolver`/
   `settings/ports.SecretStore`. `internal/permissions` is a pure contract package;
   `internal/integrations` a pure root channel contract with no `domain`, `app` or `ports`
   packages.
4. **Cross-context calls go only through the provider's public app API, behind consumer ports.**
   Allowed: `voice/app` → `voice/ports.Dialogue` (`SendMessages` → coordinator/Lily with batch and
   optional transient `Directive`; reply events via shared reader; `CancelReply`) and
   `voice/ports.Interruption` (Lily `PrepareInterruption`/`ResolveInterruption`); Lily → its
   outbound ports (`Generation[Stream]`, `History` → `conversation/app.RecentMessages`,
   `InterruptionSettingsProvider` → `settings/app.Get`, `DecisionModelFactory` → decision
   registry); `conversation/app` receives only `ComposeSystemPrompt` and
   `ToolExecutor[ReplyEvent]`; future channels use Lily `SendMessages` and implement
   `integrations.ChannelResponder`; `adapters/*` and `ui` use public app services. Voice reads no
   interruption settings; `AudioPreferences` has no arbiter config. Forbidden: another context's
   repository or aggregates; `internal/voice/**` importing `internal/conversation/**`; any context
   importing `internal/lily/**` directly (adapters may import `lily/ports`); any production
   package importing `internal/tools` directly.
5. **Supporting may reference the core language.** `settings/domain` and `settings/app` use
   `conversation/domain.ModelProfile`/`GenerationParams` value types only; `integrations` imports
   stdlib only. `usage` uses opaque string attribution ids and `engines.Pricing` only. Reverse
   forbidden: `conversation` and `voice` do not import `settings`, `usage`, `tools` or
   `integrations`; they get data through `ProfileProvider`/`UsageRecorder`.
6. **Core contexts do not import each other's domain or app packages.** `voice` imports neither
   `conversation/domain` nor `conversation/app`; interaction uses `voice/ports.Dialogue` and
   `voice/ports.Interruption`. `conversation` and `voice` import no `internal/lily/**`;
   `conversation` accepts only the per-turn composer from Lily's `Generation` adapter. Adapters to
   `conversation/app` and `lily/app` exist only in `internal/bootstrap` (`chat_backend.go`,
   `dialogue.go`, `lily.go`, `turn_coordinator.go`).
7. **`engines` is the shared engine language.** Value types and a generic registry only, no
   context dependencies ([engines.md](engines.md)); it imports no context, platform, ui or adapter.
   It owns the derived secret policy (`Profile.SecretRef()`/`SecretRefFor` → `LILY_<TYPE>_<ID>`)
   and declares `SecretResolver`, resolved by `Registry.Build`
   ([ADR-0009](../decisions/0009-profiles-and-secrets.md)), wired in `bootstrap`. `platform/*`
   imports neither `engines` nor any context; bootstrap adapts `platform/secrets.Store` to both
   `engines.SecretResolver` and `settings/ports.SecretStore`.
8. **`bootstrap` is the only place allowed to know everyone.** Only the composition root imports
   contexts, adapters, `engines` and `ui` together; `init()` engine registration is forbidden;
   all bridge adapters, `settingsProfileProvider` and secret adapters live only in `bootstrap`.
   One Lily entity/service per application lifetime (`newLilyService`); one tools executor per
   conversation service (`newToolExecutor`); one turn coordinator per app lifetime.
9. **`ui` and drivers contain no business rules.** Bound services validate input shape, call app
   services and translate UI events; adapters only transport and map; `SettingsService` maps its
   DTO to `settings/app.DefaultModelPatch` (merge in `settings/app`). Accepted pragmatic
   deviation: `internal/ui` (non-test) imports the app services, ports and value types it wraps
   (`conversation`, `settings`, `voice/app`/ports, `usage` app/domain, `engines` value types);
   `chat_service.go` imports `conversation/app` for `ChatBackend`/`ReplyStream` and maps
   `usage/domain.MessageCost` into `MessageStats`; `usage_service.go` reaches history only through
   its `HistoryReader` (`GetUsageSummary` reads `usage/app` directly; `GetUsageMessages` reads one
   history page + ledger details); `dto.go` mirrors app event types; `VoiceService` treats
   `voice/app.ErrMonitorSuperseded` as success and passes target-free mic intents; no domain rules
   (cost arithmetic/aggregation in `usage/domain`). **Journal bridge:**
   `internal/ui/journal_service.go` declares its own `JournalBackend` and DTOs with `fmt`-wrapped
   errors, importing neither `platform/logging` nor `platform/config`; `journalAdapter` and
   `journal_window.go` live in `internal/bootstrap`; source/limit normalization is defensive in
   `ui` and enforced again by the reader.
10. **Import cycles are forbidden.** A cycle moves the contract into a consumer port, not a shared
    package. Lily declares outbound ports in `lily/ports` and imports no consumer context;
    consumers use their own ports (`voice/ports.Dialogue`, `voice/ports.Interruption`,
    `ui.ChatBackend`, conversation's composer function). `tools` is standalone behind
    `conversation/ports.ToolExecutor[Event]`; `internal/permissions` imports no context and future
    consumers use it through their own ports/interfaces.
11. **Enforcement.** Rules 1–10 are enforced by `depguard` in `.golangci.yml` (`domain-purity`,
    `conversation-domain-isolation`, `voice-domain-isolation`, `settings-domain-isolation`,
    `lily-purity`, `tools-purity`, `integrations-purity`, `permissions-purity`, `voice-boundaries`,
    `conversation-boundaries`, `conversation-tools-boundary`, `usage-boundaries`,
    `settings-app-boundaries`, `adapters-boundaries`, `audio-purity`, `engines-purity`,
    `platform-purity`) plus code review. Rules deny these imports: domains deny
    infrastructure/platform/Wails/net/http/DB; pure packages deny contexts and adapters;
    `lily-purity`, `usage-boundaries` and the voice/conversation/settings-app boundaries enforce
    the consumer-only paths; `conversation-tools-boundary` denies production
    `internal/conversation/**` `internal/tools` (`!$test`); `adapters-boundaries` denies `ui`,
    `bootstrap`, app packages and `tools`; `audio-purity` denies
    contexts/engine/platform/ui/bootstrap/adapters/tools in `internal/audio` (test-only
    `internal/audio/reference_contract_test.go` excluded, no production dependency);
    `engines-purity`/`platform-purity` keep both context-free; conversation/voice boundaries do
    not deny `internal/engines` (`engines.ProfileID` allowed per rule 2).

## What is stored where (data ownership)

| Data | Owner | Comment |
|---|---|---|
| Dialogue `Message` (artifacts + activity index), `ReplyStats` | `conversation` | `conversation/app` and `DialogueRepository` only; schema — [persistence.md](persistence.md) |
| Global usage ledger | `usage` | `usage_records` via `usage/ports.UsageRepository`; strictly append-only; written via `UsageRecorder` ports; read by `usage/app` |
| `Settings`, `ModelProfile`, `GenerationParams` | `settings` | `ModelProfile` is a `conversation`-domain VO persisted in `settings.json` with selected profiles, prompts, preferences, device IDs |
| `ProfileCatalog`, `EngineProfile` | `settings` | Profiles keyed by `(type, id)`, validated against the engine catalog; `profiles.json` v1, never SQLite ([ADR-0009](../decisions/0009-profiles-and-secrets.md)) |
| Secrets | `settings` (port), `platform/secrets` (store) | OS keyring or env/`.env` (`process env > keyring > .env`); derived refs `LILY_<TYPE>_<ID>` not stored and legacy names not migrated; independent `KeyringAvailable` probe; delete best-effort; UI sees status only |
| Retort directive | `settings` / `lily` | `arbiterRetortPrompt` in settings; blank resolved to `lily/domain.DefaultRetortPrompt`; one-turn transient `Directive` ([ADR-0010](../decisions/0010-decision-model-arbiter.md), [ADR-0024](../decisions/0024-one-lily-entity.md)) |
| Lily entity and policies | `lily` | In-memory, one entity/service per app lifetime; not persisted; no history/turn state; personality from `defaultModel.systemPrompt` |
| Voice state | `voice` | Audio never persisted (memory buffers, optional future Temp spool; mic levels ephemeral); only `voice.state`/`voice.transcript`/`voice.interruption` spill to `voice_event_spool` (1024 total, cleared at startup; [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md)); reply events and live reasoning/tool/activity bypass it |
| Log files, `config.json` | `platform` | Rotating JSONL log (25 MiB, one `.1` backup, shared level); `Reader` holds no handles and only `JournalService`/bootstrap read it; `config` writes only `logLevel` (atomic, key-preserving); no `ui`/context platform types |
| App tool calls/results | `conversation` | Stored on the assistant reply message, referenced by activity action entries; provider messages are turn-scoped |
| App tool definitions and registry | `tools` | Stateless custom registry only (empty by default; no built-in tool), built once per conversation service ([ADR-0025](../decisions/0025-standalone-tools.md)); no persistence |
| Channel bindings (future) | none yet | No table in `000001_init.sql`; no binding domain/port/repository; `internal/integrations` holds the root channel contract ([persistence.md](persistence.md)) |

## Verification and pending gates

- Import rules 1–10 are enforced by the `depguard` rules in rule 11 under `golangci-lint run` in
  CI; architecture review covers pragmatic exemptions. Lily prompt/facade and arbitration coverage
  lives in `internal/lily/**/*_test.go`; bootstrap bridges/coordinator in
  `internal/bootstrap/lily_test.go`, `turn_coordinator_test.go` and
  `turn_coordinator_voice_race_test.go`; standalone tools in `internal/tools/*_test.go`,
  `internal/bootstrap/tools_test.go` and conversation tool-loop tests.
  `internal/integrations` is contract only and has no behavior to verify yet. No pending gates.

## References

- [domain-model.md](domain-model.md), [ports.md](ports.md),
  [project-structure.md](project-structure.md), [persistence.md](persistence.md)
- [ADR-0002 modular monolith](../decisions/0002-modular-monolith-ddd.md),
  [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md),
  [ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md),
  [ADR-0018 TTS phrase limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0025 standalone tools package and executor port](../decisions/0025-standalone-tools.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
  (integration contract: [discord.md](../integrations/discord.md),
  [opencode.md](../integrations/opencode.md))
