# Bounded contexts and dependency map

Status: Current
Scope: context boundaries and classification, ubiquitous language, compile-time and runtime
dependency rules (including `depguard` enforcement) and data ownership. Storage mechanics:
[persistence.md](persistence.md); aggregate invariants: [domain-model.md](domain-model.md).

## Contexts

| Context | Package | Type | Responsibility |
|---|---|---|---|
| Conversation | `internal/conversation` | Core | Dialogues, messages, active reply generation, reply stream |
| Lily | `internal/lily` | Core | Application-wide entity and channel-independent policies: common `SendMessages` entry with per-turn prompt composer; interruption arbitration; outbound `lily/ports` ([ADR-0024](../decisions/0024-one-lily-entity.md)) |
| Voice | `internal/voice` | Core | Voice session, segmentation, STT/dialogue/TTS/playback orchestration; numeric-only Debug diagnostics |
| Settings | `internal/settings` | Supporting | Model profile, profile catalog, selected profiles, arbiter prompts, voice/reply preferences, secrets status/keyring; defaults and merge in `settings/app` |
| Usage | `internal/usage` | Supporting | `usage_records` ledger (append-only except move-time `conversation_id` re-attribution): call records with price snapshot, cost and `message_id` attribution, decision detail, per-message and dialogue aggregation; no message text or audio |
| Tools (standalone) | `internal/tools` | Standalone | App tool definitions, registry (built-in `create_conversation` + custom overlay), argument validation and execution; no context imports ([ADR-0025](../decisions/0025-standalone-tools.md)) |
| Integrations (contract only) | `internal/integrations` | Supporting (contract) | Root channel contract: `ChannelKind`, `ChannelRef`, `ChannelResponder.SendText` outbound; no runtime, bindings, adapters, consumers, registry, permissions or voice ([ADR-0024](../decisions/0024-one-lily-entity.md)) |
| Engine Registry | `internal/engines` | Generic | LLM/STT/TTS/decision registry and factories, descriptors, parameter schemas, capabilities |
| Platform | `internal/platform` | Generic | Config (`LogLevelSource`, atomic `WriteLogLevel`), atomic file writer, secrets, logging (stderr + rotating JSONL, shared level, `Reader`), `httpx`; no context/engine imports |
| Vision (future) | `internal/vision` | Supporting | Screen/webcam capture and frame description by a vision model; absent in the MVP ([features/vision.md](../features/vision.md)) |

Drivers (Wails UI; Discord gateway/voice and the OpenCode tool are planned) and outbound adapters
(HTTP providers, ONNX, audio, SQLite, JSON files) live outside the contexts: `internal/ui`,
`adapters/...`. `internal/permissions` is a pure contract package, not a context: `Scope`, `Action`,
`Decision`, `Request` and the `Authorizer` interface only; no enforcement, storage, UI or wiring
([ADR-0024](../decisions/0024-one-lily-entity.md)). `internal/integrations` is a pure root channel
contract package, not a runtime context: `ChannelKind`, `ChannelRef{Kind, ExternalRef}` and
`ChannelResponder.SendText` outbound text only. Tool integrations use `tools.Tool` separately
without importing this package; channel and tool roles are not mutually exclusive. No runtime,
bindings, adapters, consumers, registry, permission wiring or voice exists. Structure —
[project-structure.md](project-structure.md); storage schema — [persistence.md](persistence.md).

## Classification

- **Core**: `conversation`, `lily`, `voice` — product value and volatile rules (generation,
  identity/instruction and interruption policy, voice loop). `lily` has no persistence and imports
  no other context; its entity lives in memory for one application lifetime and its outbound
  contracts live in `lily/ports` (bridged by bootstrap).
- **Supporting**: `settings`, `usage` — not the differentiator. `settings` depends on the core
  language; `usage` is self-contained (string ids + `engines` pricing value types) and reached
  through consumer recorder ports. `integrations` exists only as the root channel contract package
  described above; `vision` is a future context not created in the MVP.
- **Generic**: `engines` (plugin/factory mechanics, param schemas, pricing value types), `platform`
  (scalar config/secrets/logs). Provider, VAD/audio, keyring and storage implementations are
  adapters, not contexts.
- **Standalone**: `tools` — app tool definitions, registry, validation and execution; imports
  only stdlib; reached through the consumer port `conversation/ports.ToolExecutor[Event]`,
  bridged once per service in bootstrap. Not a bounded context (no persistence or own ports).

## Ubiquitous language

Terms are used in code and documents without synonyms; details in the linked owner.

| Term | Meaning |
|---|---|
| `Conversation` | A dialogue: title, ordered messages, at most one active generation |
| `Lily` | One application-wide assistant entity (`lily/domain.Lily`, stable `ApplicationID = "lily"`) and channel-independent policies; no history or turn state; not a singleton ([ADR-0024](../decisions/0024-one-lily-entity.md)) |
| `Lily SendMessages` | Common turn entry (`lily/app.Service[Stream].SendMessages(ConversationID, Texts, Directive)`) for text UI and voice; builds a pure per-turn prompt composer and calls `lily/ports.Generation[Stream].SendUserMessages` |
| `Effective system instructions` | `EffectiveSystemPrompt`: blank trimmed directive returns base unchanged; else trim both, blank base yields directive, else `base + "\n\n" + directive`; applied under conversation lock, never persisted ([domain-model.md](domain-model.md#context-lily-core)) |
| `Message` | Role (`user`/`assistant`/`system`), status, text; assistant-only reasoning, tool-call artifacts and reply activity index |
| `ModelProfile` | Main model profile: LLM profile reference, system prompt, `GenerationParams` |
| `GenerationParams` | Sampling parameters: temperature, top-p, top-k, max tokens, penalties, stop, seed |
| `Engine` | Port implementation (`ChatModel`/`Transcriber`/`Synthesizer`/`DecisionModel`) under an `EngineID` |
| `EngineProfile` | Configured engine: `ProfileID`, type (`llm`/`stt`/`tts`/`decision`), engine, endpoint, model, params; no stored `secret_ref` (derived `LILY_<TYPE>_<ID>`) |
| `ProfileCatalog` | Second `settings` aggregate: profiles keyed by `(type, id)`, in `profiles.json` v1 |
| `Capabilities` | Engine capabilities (streaming, languages, voices, sample rates, formats, sound tags, max context tokens) and `ParamSpec` schema |
| `SpeechSegment` | Speech fragment of 16 kHz mono selected by the VAD segmenter |
| `Transcript` | Recognized text of a segment |
| `VoiceSession` | Voice loop session with state (`idle`/`listening`/`capturing`/`transcribing`/`arbitrating`/`thinking`/`speaking`) and mic flag |
| `App tool` | Function-calling action (MVP: `create_conversation`); defined, validated and executed in `internal/tools`; conversation calls `ports.ToolExecutor`; create callback built-in only ([ADR-0025](../decisions/0025-standalone-tools.md)) |
| `ToolExecutor[Event]` | `conversation/ports` consumer port: `Definitions()`; `Execute(ctx, call, create) ToolResult[Event]`; bridged in bootstrap over `tools.Registry` |
| `Exchange move` | Atomic move of the current exchange (ordered turn user messages + streaming assistant reply with artifacts) from an origin to a new conversation at successful `create_conversation`; earlier origin messages stay, an empty origin is deleted ([ADR-0023](../decisions/0023-move-exchange-on-create-conversation.md)) |
| `Barge-in` | User speech during `speaking` (mic on, `bargeIn`); always-on AEC removes Lily's voice; `yield`/`continue`/`retort` ([barge-in.md](barge-in.md)) |
| `Echo cancellation (AEC)` | Always-on linear stage removing Lily's playback reference before VAD (vendored SpeexDSP 1.2.1); noise suppression tunes the preprocessor ([ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)) |
| `Arbiter` | Optional decision-model interruption policy owned by Lily (`lily/arbiter` scenario over the same entity: snapshot, history/budget, model call, threshold, fallback; defaults/rules in `lily/domain`; `lily/app` delegates); voice executes and records usage ([barge-in.md](barge-in.md)) |
| `DecisionModel` | Choice-question port declared in `lily/ports` (`POST {endpoint}/decisions`); optional `ContextWindowReporter`; `adapters/decision/decisions` speaks the provider protocol only ([providers.md](providers.md#decisions-typesafe-jev-protocol)) |
| `Generation[Stream]` | `lily/ports` outbound generation port (`SendUserMessages(ctx, SendUserMessagesCommand) (Stream, error)`) bridged by bootstrap to `conversation/app.Service.SendUserMessages` with conversation's `ReplyStream` type |
| `voice/ports.Interruption` | Voice port bridged to Lily: `Prepare` at speech onset, `Resolve` after STT returning decision, directive, fallback and usage payload ([voice-contracts.md](voice-contracts.md#interruption-port)) |
| `StreamingSynthesizer` | Optional `Synthesizer` extension (`SynthesizeStream` → `AudioClipStream` of `AudioChunk`s); implemented by `omnivoice` ([ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md)) |
| `Context window budget` | Trims prompt/state to `context_window`: Lily interruption budget (default 16384) and chat-history budget (unset = no trim; whole-unit newest→oldest) ([ADR-0012](../decisions/0012-decision-context-budget.md), [ADR-0014](../decisions/0014-llm-context-budget.md)) |
| `Audio device` | Opaque input/output device ID (`""` = system default); capture never falls back, playback retries once with the default ([ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md)) |
| `Microphone level monitor` | Ephemeral `voice/app` capability emitting `voice.micLevel {level, error?}` (automatic capture publisher plus explicit monitor); never buffered or spooled |
| `TTS phrase limit` | `ttsPhraseLimitRunes` (20..1000, default 120) read once per reply; sentence-boundary split, remainder flushed at reply end; read error falls back to 120 ([ADR-0018 TTS phrase limit](../decisions/0018-tts-phrase-limit.md)) |
| `Reasoning replay` | `preserveThinking` (default `true`): stored assistant reasoning replayed as `reasoning_content`; the round's own reasoning always goes back ([conversation-contracts.md](conversation-contracts.md#assistant-artifacts-and-reasoning-replay)) |
| `Message artifacts` | Assistant-only reasoning and tool-call records on the message: caps 128 KiB reasoning, 16 KiB arguments/result, `Truncated`; statuses `running`/`completed`/`failed`/`cancelled`; live voice UI delivery uses an out-of-band sink, never the voice event spool |
| `Reply activity index` | Versioned ordered reply entries referencing canonical ranges or tool-call IDs, with rounds, timing and trusted metadata; never replayed or budgeted; drives the compact activity UI ([ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)) |
| `Speech eligibility` | First technical round streams and flushes at tool boundary; later rounds speak only final text; action-only success adds no speech; `currentReply` is speech-eligible only ([audio-pipeline.md](audio-pipeline.md#speech-eligibility-and-live-voice-activity)) |
| `Reply stats` | Snapshot on a terminal assistant message (`message_stats`): model/profile/window, ordered model/tool steps, derived totals; nil for legacy or budget-failed replies |
| `Usage record` / metering ledger | One call in `usage_records` (kind, attribution ids, profile/model snapshot, outcome, duration/TTFT, quantities, price snapshot, `cost_micros`, optional decision detail); append-only except `conversation_id` re-attribution during an exchange move ([statistics.md](statistics.md)) |
| `Dialogue statistics` | Dialogue `Overall` plus one view per distinct `(kind, profileId, model)` snapshot (`usage/domain.Summarize`); cost is the only universal sum |
| `Per-message statistics` | Ledger view grouped by `message_id` and `(kind, profileId, model)`; unknown/empty ids → `Unattributed` ([ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md)) |
| `Decision detail` | Lily interruption resolution's `effective` decision, `fallback` reason (`""` when applied) and answer snapshot (raw ≤ 64 KiB) recorded by voice in `detail_json` |
| `Pricing` | Optional USD price snapshot (`engines.Pricing`): unset field = unpriced, pointer to 0 = free |
| `Recording level` | One shared `log/slog` level for file and stderr from `config.json` `logLevel` with `.env`/env `LILY_LOG_LEVEL` overrides (default `debug`); locked when set by `env`/`dotenv` ([ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md)) |
| `Journal` | Separate Wails window (`"journal"`, `/journal.html`) viewing `lily.log`/`lily.log.1` via `JournalService` polling; recovers rotation; tolerates legacy text lines |
| `ChannelKind` / `ChannelRef` | `internal/integrations` root contract: `ChannelKind string`; `ChannelRef{Kind ChannelKind, ExternalRef string}` identifies an external channel destination; no binding, storage or runtime exists |
| `ChannelResponder` | `internal/integrations` root contract: `SendText(ctx, ChannelRef, text) error` outbound text only; tool integrations use `tools.Tool` separately; roles not mutually exclusive; no implementation, adapter, consumer, registry, permission wiring or voice exists |
| `Permission contract` | `internal/permissions` types `Scope`, `Action`, `Decision`, `Request` and `Authorizer` interface; interfaces only, no enforcement, wiring, UI or storage ([domain-model.md](domain-model.md#permission-contract)) |

## Dependency map

```text
compile-time dependencies:
  conversation/domain ──► stdlib, github.com/google/uuid, internal/engines (value types)
  lily/domain         ──► stdlib only
  lily/ports          ──► stdlib, internal/engines (ProfileID)
  voice/domain        ──► stdlib, github.com/google/uuid
  settings/domain     ──► stdlib, internal/engines, conversation/domain (ModelProfile, GenerationParams)
  usage/domain        ──► stdlib, internal/engines (Pricing value type) only
  lily/app            ──► lily/domain, lily/arbiter, lily/ports, internal/engines (ProfileID), stdlib
  lily/arbiter        ──► lily/domain, lily/ports, internal/engines (ProfileID), stdlib
  usage/app           ──► usage/domain, usage/ports, stdlib
  usage/ports         ──► usage/domain, stdlib
  voice/app           ──► voice/domain, voice/ports, internal/audio (pure), internal/engines (ProfileID), stdlib
  conversation/app    ──► conversation/domain, conversation/ports, internal/engines (ProfileID), stdlib
  settings/app        ──► settings/domain, settings/ports, conversation/domain, internal/engines, stdlib
  tools               ──► stdlib only (standalone; no contexts, engines, permissions, platform, ui, bootstrap or adapters)
  integrations        ──► stdlib only (pure root channel contract; no contexts, tools, engines, audio, permissions, platform, ui, bootstrap or adapters)
  permissions         ──► stdlib only (types and interfaces; no contexts)
  engines             ──► stdlib only (no contexts, adapters, platform or ui)
  platform/*          ──► stdlib + libraries; no contexts, engines, adapters or ui
  adapters/*          ──► consumer ports + consumer domain + engines/platform helpers; never ui or bootstrap
    (adapters/decision/decisions imports lily/ports.DecisionModel, not lily/app)
  ui/*                ──► app services/ports/value types + stdlib (thin mapping)
  bootstrap           ──► all contexts, adapters, engines, ui; the only place that wires everything

runtime wiring owned by bootstrap (consumer-port implementations):
  conversation/app ──ProfileProvider, ReplyPreferences──► settingsProfileProvider ──► settings/app
  conversation/app ──ToolExecutor[ReplyEvent]──► toolExecutorAdapter ──► tools registry
    (newToolExecutor constructs built-in + custom overlay once per service)
  lily/app ──Generation[ReplyStream]──► lilyGenerationAdapter ──► conversation/app (per-turn composer)
  lily/app ──delegates interruption──► lily/arbiter (same Lily entity)
  lily/arbiter ──InterruptionSettingsProvider──► lilyInterruptionSettings ──► settings/app
  lily/arbiter ──History──► lilyHistory ──► conversation/app (last 12 raw messages)
  lily/arbiter ──DecisionModelFactory──► registryFactory[lily/ports.DecisionModel] ──► engines registry
    (profile resolved via settings/app.GetProfile on each Build)
  voice/app ──Dialogue──► dialogueAdapter: SendMessages ──► lily/app SendMessages;
    Messages ──► conversation/app
  voice/app ──Interruption──► lilyInterruptionAdapter ──► lily/app Prepare/ResolveInterruption
  conversation/app, voice/app ──UsageRecorder──► usageAdapter ──► usage/app ──► UsageRepository (sqlite)
  voice/app ──ActiveAudioProfiles, AudioPreferences──► settings/app adapters
  ui.ChatService ──ChatBackend──► chatBackend: SendMessage ──► lily/app SendMessages;
    other methods ──► conversation/app; WithMessageCosts ──► usage/app.Service;
    ui.UsageService ──► usage/app.Service (+ ConversationReader ──► conversation/app)
  ui.JournalService ──JournalBackend──► journalAdapter ──► platform/logging + config + window orchestrator
  registryFactory resolves engines.Profile via settings/app.GetProfile on each Build
```

`ProfileProvider` is declared in `conversation/ports` and implemented by `bootstrap` over
`settings/app`; `settings/app` does not call `conversation/app` (it uses `conversation/domain` value
types only). `settings/domain` and `settings/app` reference `conversation/domain` and `engines`
value types, never the conversation app or its ports. `lily` declares outbound ports in
`lily/ports` (`Generation[Stream]`, `InterruptionSettingsProvider`, `History`, `DecisionModel`,
`DecisionModelFactory`); bootstrap `newLilyService` creates one `lilyapp.Service[ReplyStream]`
over one Lily entity per application lifetime and bridges those ports to `conversation/app`,
`settings/app` and the decision engine registry. `internal/integrations` stays a root channel
contract only: future Discord channel traffic would use Lily `SendMessages` for turns and implement
`ChannelResponder.SendText` for outbound text; OpenCode is planned as a `tools.Tool` (not a channel
or turn driver); nothing wires these roles yet and no permission checks exist. Inside the Lily
context, `app.Service` constructs
one `lily/arbiter.Arbiter` over the same entity and delegates `PrepareInterruption`/
`ResolveInterruption` to it (preserving app types, options, error aliases and
`DefaultDecisionTimeout`); `arbiter` owns the interruption scenario (settings/history ports,
provider lifecycle, prompts, budget, threshold/fallback classification), while `lily/domain`
owns defaults and outcome rules. Its `SendMessages` builds a pure per-turn
`ComposeSystemPrompt` closure from `EffectiveSystemPrompt`; `conversation/app` applies it under
the conversation lock to a copy of the loaded `ModelProfile` for that turn only (never persisted).
`voice/ports.Interruption` and `voice/ports.Dialogue` adapters plus the UI `ChatBackend` bridge live
only in bootstrap. The stage-1 `conversation/ports.SystemInstructions` port and its bootstrap
adapter were removed. `conversation/ports.ToolExecutor[ReplyEvent]` is bridged by
`internal/bootstrap/tools.go` (`toolExecutorAdapter`) over standalone `internal/tools`;
`newToolExecutor(nil)` builds the default registry (built-in `create_conversation` plus optional
custom overlay) once per conversation service. Conversation retains the LLM loop, artifacts,
metering, cancellation and ADR-0023 exchange move; tools validation/execution is stateless.

### Import rules

1. **Domain purity.** `*/domain` imports only the stdlib, `github.com/google/uuid` (IDs in
   `conversation/domain` and `voice/domain`; `usage/domain` uses stdlib `crypto/rand`),
   `internal/engines` (identifiers/value types, `Pricing`) and, under rule 5, the core domain it
   references (`settings/domain` → `conversation/domain`; `usage/domain` none; `lily/domain`
   stdlib only). Forbidden: `adapters/...`, `platform/...`,
   `internal/tools`, `internal/lily`, `net/http`, DB drivers and libraries, Wails, `ui`, other
   external SDKs. Core domains
   (`conversation/domain`, `lily/domain`, `voice/domain`) import neither supporting domains nor each
   other.
2. **App depends on its own domain and ports.** `*/app` imports `*/domain`, `*/ports` (where
   separated), the stdlib and shared pure utilities (`internal/audio` for `voice/app`;
   `internal/engines` value types for `settings/app`; `engines.ProfileID` for `conversation/app`
   and `voice/app`). `lily/app` imports `lily/domain`, `lily/arbiter`, `lily/ports`,
   `engines.ProfileID` and the stdlib; `lily/arbiter` is a package inside the same Lily context
   and imports `lily/domain`, `lily/ports`, `engines.ProfileID` and the stdlib; `lily/ports`
   imports the stdlib, `internal/engines` (`ProfileID`) and `encoding/json`/`context`. External
   services only
   through consumer-declared ports. `voice/app` imports neither `conversation/app` nor
   `conversation/domain` (it depends on `voice/ports.Dialogue` and `voice/ports.Interruption`);
   `lily/app` imports no other context, platform, adapter or UI package; `settings/app` may use
   `conversation/domain` but not `conversation/app` or `conversation/ports`. `engines.ProfileID` is
   a pure string value type allowed in core app types and ports (reply stats, factories, audio
   profiles, Lily history/interruption settings); no other `engines` value is imported by core
   apps. `conversation/app` never imports Lily; it only invokes the optional
   `ComposeSystemPrompt func(string) string` supplied on a send command. Conversation production
   code never imports `internal/tools`; it calls the required `ports.ToolExecutor[ReplyEvent]`
   constructor dependency (conversation tests may import tools for test executors).
3. **Ports are declared by the consumer.** Each context declares its ports in its own ports
   package; adapters import the port and implement it (port map — [ports.md](ports.md)). SQLite
   (`adapters/persistence/sqlite`): `ConversationRepository`, `EventSpool`, `UsageRepository`;
   JSON files (`adapters/settings/file`): `SettingsStore`, `ProfileStore`; keyring
   (`adapters/secrets/keyring`, non-Windows unavailable stub): `Keyring`; malgo (`cgo`, `!cgo`
   stub): audio I/O and device listing; `adapters/decision/decisions`: `lily/ports.DecisionModel`
   (provider protocol only). Composition-root wiring adapters: `Dialogue`
   (`internal/bootstrap/dialogue.go`: `SendMessages` over `lily/app.Service`, `Messages` over
   `conversation/app.Service`), `Interruption` (`internal/bootstrap/lily.go`:
   `lilyInterruptionAdapter` over `lily/app.Service`), `lilyGenerationAdapter`,
   `lilyInterruptionSettings` and `lilyHistory` (`internal/bootstrap/lily.go`), both
   `UsageRecorder` ports (`internal/bootstrap/usage_adapter.go` over `usage/app.Service` and
   `settings/app`), `ToolExecutor` (`internal/bootstrap/tools.go`: `toolExecutorAdapter` over
   `internal/tools` registry), and UI `ChatBackend` (`internal/bootstrap/chat_backend.go`:
   `SendMessage` over Lily, other methods over `conversation/app`).
   `platform/secrets` declares `Keyring` and `Store`, adapted by bootstrap to
   `engines.SecretResolver` and `settings/ports.SecretStore`.
   `internal/permissions` is a pure contract package (not a context): `Scope`, `Action`,
   `Decision`, `Request`, `Authorizer`; interfaces only, no implementation, wiring, UI or storage.
   `internal/integrations` is a root channel contract package only (`ChannelKind`, `ChannelRef`,
   `ChannelResponder.SendText` outbound text); there is no `integrations/domain`, `app`, `ports`
   package, no bindings/repository, adapters, consumers, registry, permission wiring or voice yet.
4. **Cross-context calls go only through the provider's public app API, behind consumer ports.**
   Allowed: `voice/app` → `voice/ports.Dialogue` (bootstrap adapter: `SendMessages` calls Lily
   `SendMessages` with the batch and optional transient `Directive`; `Messages` reads
   `conversation/app`; committed exchange-move notifications from `create_conversation`;
   `SetMicIntent`/`EnableMic` targets); `voice/app` → `voice/ports.Interruption` (bootstrap
   `lilyInterruptionAdapter` over Lily `PrepareInterruption`/`ResolveInterruption`); Lily → its
   outbound ports (`Generation[Stream]` bridged to `conversation/app.SendUserMessages`,
   `History` bridged to `conversation/app.GetConversation`,
   `InterruptionSettingsProvider` bridged to `settings/app.Get`, `DecisionModelFactory` bridged to
   the decision engine registry); `conversation/app` receives only a `ComposeSystemPrompt`
   function from the caller and a `ToolExecutor[ReplyEvent]` (bootstrap adapter over standalone
   `internal/tools`; the per-execution `ToolCreateConversationFunc` is passed only to the
   built-in `create_conversation` tool); future channel integrations would send turns through
   `lily/app.SendMessages` and send outbound text through an implementation of
   `integrations.ChannelResponder`; tool integrations use `tools.Tool` separately (roles not
   mutually exclusive; no runtime, bindings, adapters, consumers, registry, permission wiring or
   voice exists); `adapters/decision/decisions` implements `lily/ports.DecisionModel`;
   `adapters/*` and `ui` → public app services (`ProfilesService`/`SettingsService` →
   `settings/app`). Composition-root factories resolve engine profiles via
   `settings/app.GetProfile` on each `Build`. Voice does not read interruption settings directly;
   `AudioPreferences` has no arbiter config. Forbidden: another context's repository or
   aggregates; `internal/voice/**` importing `internal/conversation/**`; any context importing
   `internal/lily/**` directly (`lily/ports` may be imported by adapters implementing its ports);
   any production package importing `internal/tools` directly (tests under
   `internal/conversation/**` are exempt via `conversation-tools-boundary`).
5. **Supporting may reference the core language.** `settings/domain` and `settings/app` use
   `conversation/domain.ModelProfile`/`GenerationParams` value types only; `integrations` is a
   root channel contract package that currently imports stdlib only and defines no core-language
   types. `usage` needs no core language: opaque string attribution ids and `engines` pricing
   value types, no other context import. Reverse forbidden: `conversation` and `voice` do not
   import `settings`, `usage`, `tools` or `integrations`; the core gets data through its own ports
   (`ProfileProvider`, `UsageRecorder`), implemented by bootstrap adapters.
6. **Core contexts do not import each other's domain or app packages.** `voice` imports neither
   `conversation/domain` nor `conversation/app`; interaction goes through `voice/ports.Dialogue`
   and `voice/ports.Interruption` with their IDs/streams. `conversation` and `voice` import no
   `internal/lily/**` package; `conversation` accepts only the per-turn prompt composer function
   handed in by Lily's `Generation` adapter, and `voice` reaches Lily only through bootstrap
   adapters over `Dialogue.SendMessages` and `Interruption`. The adapters to `conversation/app`
   and `lily/app` exist only in `internal/bootstrap` (`chat_backend.go`, `dialogue.go`,
   `lily.go`).
7. **`engines` is the shared engine language.** Value types and a generic registry only, no
   context dependencies ([engines.md](engines.md)); it imports no `conversation`, `voice`,
   `settings`, `platform`, `ui` or adapters. It owns the derived secret-reference policy
   (`Profile.SecretRef()`/`SecretRefFor` → `LILY_<TYPE>_<ID>`) and declares `SecretResolver`,
   resolved by `Registry.Build` — accepted policy
   ([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)) without a context
   dependency; the resolver is wired in `bootstrap`. `platform/*` imports neither `engines` nor
   any context (`platform/secrets.Store` is adapted by bootstrap to both `engines.SecretResolver`
   and `settings/ports.SecretStore`).
8. **`bootstrap` is the only place allowed to know everyone.** Only the composition root imports
   contexts, adapters, `engines` and `ui` together; `init()` for engine registration is forbidden;
   `chatBackend`, `dialogueAdapter`, `lilyInterruptionAdapter`, `lilyGenerationAdapter`,
   `lilyInterruptionSettings`, `lilyHistory`, `toolExecutorAdapter`, `settingsProfileProvider`
   and the secret adapters live only in `bootstrap`. Bootstrap creates one Lily entity/service
   per application lifetime (`newLilyService`) and one tools executor per conversation service
   (`newToolExecutor`).
9. **`ui` and drivers contain no business rules.** Bound services validate input shape, call app
   services and translate UI events; adapters only transport and map. `SettingsService` maps its
   DTO to `settings/app.DefaultModelPatch`; domain defaults and partial merge stay in
   `settings/app` (`UpdateDefaultModelPatch`). Accepted pragmatic deviation: `internal/ui`
   (non-test) imports the app services, ports and value types it wraps — `conversation`
   app/domain/ports, `settings` app/domain/ports, `voice` app/ports, `usage` app/domain and
   `engines` value types; `chat_service.go` imports `conversation/app` for `ChatBackend` and
   `ReplyStream` and maps `usage/domain.MessageCost` into `MessageStats`, while `usage_service.go`
   reaches the conversation only through its own `ConversationReader` set to `chatSvc`
   (`GetDialogueUsage` reads the summary straight from `usage/app`; only `GetDialogueMessages`
   reads the conversation through that reader) and imports `conversation/domain`, not
   `conversation/app`; `dto.go` payloads
   mirror app event types; `VoiceService` treats `voice/app.ErrEnableSuperseded`/
   `ErrMonitorSuperseded` as success. Bound methods still take/return primitives and DTOs; no
   domain rules live in `ui` (cost arithmetic and aggregation in `usage/domain`); revisit if the
   UI boundary needs stricter isolation. **Journal bridge:** `internal/ui/journal_service.go`
   declares its own `JournalBackend` interface and DTOs with `fmt`-wrapped errors and imports
   neither `platform/logging` nor `platform/config`; `journalAdapter` lives in
   `internal/bootstrap/journal_adapter.go` (the only place knowing `platform`, `ui` and Wails
   together), mapping `logging.Reader`, `logging.Level`, `config.LogLevelSource`/`WriteLogLevel`
   and the window opener; window orchestration (`journal_window.go`) is in bootstrap; source/limit
   normalization is defensive in `ui` and enforced again by the reader.
10. **Import cycles are forbidden.** A cycle moves the contract into a consumer port, not a shared
    package. `lily` imports no consumer context: it declares outbound ports in `lily/ports`
    (`Generation[Stream]`, `InterruptionSettingsProvider`, `History`, `DecisionModel`/factory)
    bridged only by bootstrap, while consumers reach Lily through their own ports
    (`voice/ports.Dialogue`, `voice/ports.Interruption`, `ui.ChatBackend`, and conversation's
    plain composer function). `tools` is standalone and imports no context; conversation reaches
    it through its consumer port `conversation/ports.ToolExecutor[Event]`, bridged only by
    bootstrap. `internal/permissions` declares contracts and imports no context; future consumers
    must use it through their own ports/interfaces rather than importing consumer contexts.
11. **Enforcement.** Rules 1–10 are enforced by `depguard` rules in `.golangci.yml` (`domain-purity`,
    `conversation-domain-isolation`, `voice-domain-isolation`, `settings-domain-isolation`,
    `lily-purity`, `tools-purity`, `integrations-purity`, `permissions-purity`,
    `voice-boundaries`, `conversation-boundaries`, `conversation-tools-boundary`,
    `usage-boundaries`, `settings-app-boundaries`, `adapters-boundaries`, `audio-purity`,
    `engines-purity`, `platform-purity`) plus code review:
    domain packages cannot import adapters/platform/ui/Wails/net/http/database libs or
    `internal/tools` (`usage/domain` may import `internal/engines` value types only;
    `lily/domain` stdlib only); domain-isolation rules deny other core/supporting domains,
    `internal/lily` and `internal/tools` where applicable;
    `lily-purity` denies `internal/lily/**` importing `conversation`, `voice`, `settings`,
    `usage`, `tools`, `adapters`, `platform`, `ui`, `bootstrap`; `tools-purity` denies
    `internal/tools/**` importing any context (`conversation`, `voice`, `lily`, `settings`,
    `usage`), `engines`, `audio`, `permissions`, `platform`, `ui`, `bootstrap`, `adapters`;
    `integrations-purity` denies `internal/integrations/**` importing contexts (`conversation`,
    `voice`, `settings`, `usage`, `lily`), `tools`, `engines`, `audio`, `permissions`, `platform`,
    `ui`, `bootstrap`, `adapters` (pure root contract, stdlib only);
    `permissions-purity` denies `internal/permissions/**` importing contexts, `engines`, `tools`,
    `platform`, `ui`, `bootstrap`, `adapters`;
    core and settings-app boundaries are denied and also deny `internal/lily`; production
    `internal/conversation/**` is denied `internal/tools` by `conversation-tools-boundary`
    (`!$test`; tests may import tools for fakes) and `conversation/app` uses its
    `ports.ToolExecutor` instead;
    `usage-boundaries` denies `internal/usage/**` importing `conversation`, `voice`, `lily`,
    `tools`, `settings`, `platform`, `ui`, `bootstrap`, `adapters` (stdlib + `engines` only);
    `conversation-boundaries`/`voice-boundaries` also deny `internal/usage` (the ledger is reached
    only through `UsageRecorder` ports) and deny `internal/lily` (the conversation receives a
    per-turn prompt composer through the Lily generation port; `adapters/*` may import
    `lily/ports` but never `lily/app`); `voice-boundaries` and `settings-app-boundaries` deny
    `internal/tools`; `adapters-boundaries` denies
    `adapters/*` importing `ui`, `bootstrap`, `conversation/app`, `settings/app`, `voice/app`,
    `lily/app`, `tools`; `audio-purity` denies
    `internal/audio` importing `conversation`, `voice`, `lily`, `tools`, `settings`, `engines`,
    `platform`, `ui`, `bootstrap`, `adapters` (narrow exclusion for the test-only
    `internal/audio/reference_contract_test.go`, no production dependency); `engines` and
    `platform` stay context-free and deny `internal/lily` and `internal/tools`; the
    conversation/voice boundary rules do not deny `internal/engines`, matching rule 2 (core apps
    may use `engines` value types such as `engines.ProfileID`).

## What is stored where (data ownership)

| Data | Owner | Comment |
|---|---|---|
| Conversation, Message (artifacts + activity index), ReplyStats | `conversation` | `conversation/app` and `ConversationRepository` only (moves via `ExchangeMover`); SQLite `messages` keeps migration 5 `reasoning`, migration 6 adds nullable `activity_version` and migrates/drops v5 `tool_calls_json` into strict `message_tool_calls` plus `message_activity_rounds`/`message_activity_entries` — [persistence.md](persistence.md) |
| Usage ledger | `usage` | `usage_records` via `usage/ports.UsageRepository` (SQLite; `detail_json` decision detail); append-only except `conversation_id` re-attribution during an exchange move (lookup and move serialized by the single writer); written through `UsageRecorder` ports; read by `usage/app` (`UsageService`, `ChatService` costs) |
| `Settings`, `ModelProfile`, `GenerationParams` | `settings` | `ModelProfile` is a `conversation`-domain VO persisted by `Settings` with selected profiles, prompts, preferences and device IDs; `settings.json` (`adapters/settings/file`) |
| `ProfileCatalog`, `EngineProfile` | `settings` | Profiles (`llm`/`stt`/`tts`/`decision`) keyed by `(type, id)`, validated against the engine catalog; `profiles.json` v1, never SQLite ([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)) |
| Secrets | `settings` (port), `platform/secrets` (store) | OS keyring or env/`.env` fallback (`process env > keyring > .env`); derived refs `LILY_<TYPE>_<ID>` (not stored; old names not migrated); `KeyringAvailable` independent probe; delete best-effort removes the credential; UI sees status only |
| Retort directive | `settings` / `lily` | `arbiterRetortPrompt` in settings; blank resolved to `lily/domain.DefaultRetortPrompt`; returned as one-turn `Directive`, never stored ([ADR-0010](../decisions/0010-decision-model-arbiter.md), [ADR-0024](../decisions/0024-one-lily-entity.md)) |
| Lily entity and policies | `lily` | In-memory, one entity/service per app lifetime (bootstrap-created); not persisted; no history/turn state; personality from settings `defaultModel.systemPrompt`; prompt/interruption policies in `lily/domain` ([ADR-0024](../decisions/0024-one-lily-entity.md)) |
| Voice state | `voice` | Audio not persisted (memory buffers; optional future Temp spool; mic levels ephemeral); events spill to `voice_event_spool` (1024, cleared at startup; [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md)); live reasoning/tool/activity bypass it |
| Log files, `config.json` | `platform` | `platform/logging` owns the rotating JSONL log (25 MiB, one `.1` backup, shared level); `Reader` holds no handles; `JournalService`/bootstrap only read it; `config` writes only `logLevel` (atomic, key-preserving); no `ui`/context imports platform types |
| App tool calls/results | `conversation` | Streaming assistant message holds calls/results/status/error/duration/truncation, referenced by activity action entries; provider messages are turn-scoped; completed `create_conversation` commits in the ADR-0023 move transaction |
| App tool definitions and registry | `tools` | Stateless built-in `create_conversation` (`SemanticMetadata`) plus custom overlay; bootstrap `newToolExecutor` builds it once per conversation service ([ADR-0025 standalone tools](../decisions/0025-standalone-tools.md)); no persistence or ownership |
| Channel bindings (future) | none yet | `channel_bindings` table exists in migration 1; no binding domain/port/repository and no runtime uses it; `internal/integrations` holds only the root channel contract ([persistence.md](persistence.md)) |

## Verification and pending gates

- Import rules 1–10 are enforced by the `depguard` rules in rule 11 and run by `golangci-lint run`
  in CI; architecture review covers the pragmatic exemptions. Lily prompt/facade behavior is
  covered by `internal/lily/domain/lily_test.go` and `internal/lily/app/service_test.go`; the
  arbitration scenario, budget and fallback by `internal/lily/arbiter/*_test.go`; bootstrap
  bridges by `internal/bootstrap/lily_test.go`. Standalone tools registry, validation, execution
  and built-in callback binding are covered by `internal/tools/*_test.go`, `internal/bootstrap/tools_test.go`
  and conversation tool-loop tests. `internal/integrations` is a root channel contract only
  (no runtime, bindings, adapters, consumers, registry, permission wiring or voice) and has no
  behavior to verify yet. No pending gates.

## References

- [domain-model.md](domain-model.md), [ports.md](ports.md), [project-structure.md](project-structure.md),
  [persistence.md](persistence.md)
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
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0025 standalone tools package and executor port](../decisions/0025-standalone-tools.md)
  (integration contract: [integrations/discord.md](../integrations/discord.md),
  [integrations/opencode.md](../integrations/opencode.md))
