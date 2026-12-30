# Bounded contexts and dependency map

Status: Current
Scope: context boundaries and classification, ubiquitous language, dependency rules and data
ownership. Storage mechanics: [persistence.md](persistence.md); aggregate invariants:
[domain-model.md](domain-model.md). Single-dialogue decision:
[ADR-0028](../decisions/0028-one-lily-one-history.md).

## Contexts

| Context | Type | Responsibility |
|---|---|---|
| Conversation | Core | The single dialogue: turns, messages, reply generation and streaming, paged history, context reader |
| Lily | Core | Application-wide assistant entity: shared send entry, per-turn prompt composition, interruption policy, outbound ports ([ADR-0024](../decisions/0024-one-lily-entity.md)) |
| Voice | Core | Voice session, continuous voice draft, segmentation, STT, dialogue and TTS orchestration, playback; numeric-only diagnostics |
| Settings | Supporting | Profiles and catalog, selected profiles, prompts, ordered instructions, neutral tool access, MCP preferences and trust, secret status; defaults and merging |
| Usage | Supporting | Global append-only usage ledger, pricing snapshots, cost, attribution, decision detail, aggregation; no text or audio |
| Tools | Standalone | Core app tool primitives, static registry, validation and execution; no built-in tools, no composition, no persistence ([ADR-0025](../decisions/0025-standalone-tools.md)) |
| Tool pool | Standalone package (not a context) | Generic access-gated composition of core tools with peer sources: access snapshot, source contract, registry, opaque binding envelope, dispatch recheck; imports only the standard library and tools; consumed only by bootstrap wiring and its adapters |
| Native tools | Supporting adapter (not a context) | Six built-in desktop tools over the tools contract, with OS side effects isolated in build-tagged platform files; imported only by bootstrap wiring ([ADR-0035](../decisions/0035-native-desktop-tools.md)) |
| MCP runtime | Supporting runtime (not a context) | MCP server sessions, transports, trust/fingerprint state, MCP-only tool authorization and calls; reads neutral tool access read-only and reconciles runtime sessions; imported only by bootstrap wiring and its mcptools/mcpui adapters ([ADR-0030](../decisions/0030-mcp-supporting-runtime.md)) |
| Tool preferences | Coordination package (not a context) | Neutral coordinator (standard library and settings/domain) serializing the neutral tool switch save with post-save MCP runtime reconciliation; consumed only by bootstrap wiring |
| Turns | Coordination package (not a context) | Application turn coordination over conversation stream/events and IDs; bootstrap connects UI/voice subscribers and the lily starter; no history, statistics or queue ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)) |
| Voice preferences | Coordination package (not a context) | Standard-library coordinator for the two voice capability writes and post-write voice reconciliation; consumed only by bootstrap wiring ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)) |
| Integrations | Supporting (contract) | Root channel contract only: channel kind, external reference, outbound text responder |
| Engine registry | Generic | Registry and factories, descriptors, parameter schemas, capabilities, pricing types |
| Platform | Generic | Configuration, atomic file writing, secrets, logging with shared level and reader, HTTP helpers; context-free |
| Vision (future) | Supporting | Screen and webcam capture and description; absent in the MVP ([vision.md](../features/vision.md)) |

Drivers (the UI; Discord and OpenCode are planned) and outbound adapters live outside the
contexts. Desktop support forms desktop adapters separate from cross-context bridges:
`internal/desktop/journal` owns the Journal backend and Wails window orchestration, and
`internal/desktop/events` forwards UI events to the Wails application once attached; only
bootstrap wiring imports them ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).
Permissions is a pure contract package, not a context. MCP is a standalone supporting
runtime package, not a bounded context: it has no domain aggregate, events, persistence or
consumer ports; only bootstrap wiring and its mcptools/mcpui adapters import it. Turns is a
standalone coordination package, not a bounded context: it coordinates turns through narrow
interfaces and conversation stream/events and IDs, imports no UI, voice or Wails, and is
imported only inside the bootstrap tree (bootstrap wiring and the directed lily starter).
`internal/voiceprefs` is a standard-library-only coordination package consumed only by
bootstrap wiring for voice capability writes and post-write reconciliation. `internal/toolprefs`
is a neutral coordination package consumed only by bootstrap wiring: it serializes the neutral
tool switch save and reconciles the MCP runtime after a successful save; it imports only the
standard library and `internal/settings/domain` and never the MCP runtime or tools registry
([ADR-0036](../decisions/0036-neutral-global-tool-access.md)). `internal/toolpool` is a generic
standalone composition package imported only inside the bootstrap tree (bootstrap wiring and its
adapters): it owns the access snapshot contract, peer source contract, registry, binding envelope,
`ErrNotAvailable` and dispatch recheck, and imports only the standard library and `internal/tools`;
the tools package never imports it
([ADR-0037](../decisions/0037-toolpool-package.md)).
`internal/nativetools`
is a supporting adapter, not a context: it implements the six built-in desktop tools against the
standalone tools contract and is consumed only by bootstrap wiring; production code there imports
only the standard library, `golang.org/x/sys` and `internal/tools`
([ADR-0035](../decisions/0035-native-desktop-tools.md)). Integrations holds
only the root channel contract; tool integrations use the tools mechanism separately and the
roles are not mutually exclusive. Structure: [project-structure.md](project-structure.md);
schema: [persistence.md](persistence.md).

## Classification

- **Core**: conversation, Lily, voice — product value and volatile rules. Lily has no
  persistence, imports no context, lives in memory for one application lifetime and exposes its
  outbound ports in its own ports package.
- **Supporting**: settings and usage — not the differentiator. Settings depends on the core
  language and owns neutral tool access alongside MCP preferences; usage is self-contained
  (opaque ids and engine pricing types) behind consumer recorder ports. Integrations is contract
  only; vision is future.
- **Generic**: engine registry mechanics and platform concerns. Provider, VAD/audio, keyring and
  storage implementations are adapters.
- **Standalone**: tools — standard library only, no persistence or own ports, reached through the
  conversation's tool executor port and bridged once per service in the composition root. The
  package is core primitives, a static registry and `Execute` only and contains no built-in tools.
- **Standalone composition package**: tool pool (`internal/toolpool`) — generic access-gated
  composition of core tools with peer sources; imports only the standard library and
  `internal/tools` and is consumed only inside the bootstrap tree.
- **Supporting adapter**: native tools (`internal/nativetools`) — the built-in desktop tool set
  over the standalone tools contract, consumed only by bootstrap wiring; OS access stays out of
  conversation and no second execution or authorization path exists
  ([ADR-0035](../decisions/0035-native-desktop-tools.md)).
- **Supporting runtime**: MCP — a standalone supporting runtime package, not a bounded context or
  DDD layer set; it owns MCP server lifecycle, transports, trust state and MCP-only tool
  definitions/calls without a domain aggregate, events, persistence or consumer ports. It reads
  the neutral tool access snapshot read-only and reconciles runtime sessions; production code
  imports only the standard library, the MCP SDK, platform/config and settings/domain; only
  bootstrap wiring and its mcptools/mcpui adapters import it
  ([ADR-0030](../decisions/0030-mcp-supporting-runtime.md)).
- **Coordination packages**: turns, voiceprefs and toolprefs — standalone packages outside
  contexts and port layers; turns imports only the standard library and conversation
  stream/events/IDs, voiceprefs only the standard library, toolprefs only the standard library
  and settings/domain, and all are consumed only through bootstrap wiring (turns also by the
  directed lily starter).

## Ubiquitous language

Terms are used in code and documents without synonyms; details in the linked owner.

| Term | Meaning |
|---|---|
| Turn | One accepted batch of user messages plus one assistant reply; atomic begin, active-reply checkpoints, atomic terminal final; the unit of execution and durability ([conversation-contracts.md](conversation-contracts.md)) |
| User-message append | Atomic user-only insert of completed messages without a reply, turn or events; used by barge-in `silence` ([barge-in.md](barge-in.md#outcomes)) |
| Lily | Application-wide assistant entity and channel-independent policies; no history or turn state; not a singleton ([ADR-0024](../decisions/0024-one-lily-entity.md)) |
| Reply id | The active assistant message id; stable across streaming, persistence and cancellation; stale or terminal ids are safe no-ops |
| Lily send entry | Shared text and voice turn entry: builds the per-turn composer and delegates generation to an outbound port |
| Turn coordinator | The `internal/turns` single reply reader for typed and STT turns: admission order for turns and user-message appends, voice origin, subscriber fan-out and settlement, cancellation and retirement of residual speech before the next turn; UI and voice attach as bootstrap-connected subscribers |
| Effective system instructions | Base prompt plus ordered enabled instructions and transient directive, composed under admission, never persisted ([domain-model.md](domain-model.md#context-lily-core), [ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md)) |
| Message | Role, status and text; assistant-only reasoning, tool-call artifacts and activity index |
| Dialogue history | Bounded keyset pages of messages for UI and usage; not memory |
| Context reader | Separate lightweight query path returning bounded completed user/assistant groups for a provider request under the context budget; not memory |
| Model profile | LLM profile reference, system prompt and generation parameters |
| Engine profile | Configured engine: id, type, engine, endpoint, model, parameters; no stored secret reference (derived per type and id) |
| Engine | Port implementation for chat, transcription, synthesis or decisions under an engine id |
| Speech segment / transcript | 16 kHz mono speech fragment selected by the segmenter and its recognized text |
| Voice session | Target-free voice response state (idle, listening, capturing, transcribing, arbitrating, thinking, speaking) and microphone flag |
| Voice draft | Go-owned continuous dictation independent of the reply: read-only preview, countdown, fragment order and manual recovery ([ADR-0039](../decisions/0039-continuous-voice-draft.md)) |
| App tool | Model-invoked function-calling action offered through the standalone tools contract: a built-in native tool or a trusted MCP server tool; no conversation side effect ([ADR-0025](../decisions/0025-standalone-tools.md), [ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md), [ADR-0035](../decisions/0035-native-desktop-tools.md)) |
| Native tool | Built-in first-party app tool (`datetime`, `read_file`, `list_directory`, `open_application`, `clipboard`, `system_info`) running with the user's rights without elevation, gated by the neutral global tool switch with no per-tool permissions ([ADR-0035](../decisions/0035-native-desktop-tools.md)) |
| Tool access | Neutral committed global tool switch (`toolsEnabled`, default on, persisted under the compatibility JSON key `mcpEnabled`) plus a process-local generation advanced on committed transitions; owned by settings, read lock-free by the tool pool and MCP runtime ([settings-contracts.md](settings-contracts.md#agent-preferences-and-instructions)) |
| Tool pool | Generic standalone registry composing core tools and peer sources behind access-gated opaque source/generation/local bindings with dispatch revalidation and `ErrNotAvailable` ([conversation-contracts.md](conversation-contracts.md#reply-lifecycle-and-tool-loop)) |
| MCP server | User-configured stdio or Streamable HTTP server in `config.json`, not started until its exact fingerprint is trusted; its output is untrusted tool content ([settings-contracts.md](settings-contracts.md#mcp-server-configuration)) |
| MCP runtime | Standalone supporting runtime package (`internal/mcp`, not a bounded context) owning MCP sessions, transports, trust/authorization snapshots and MCP-only tool calls; reads neutral tool access read-only and reconciles runtime sessions; consumed only by bootstrap wiring and its mcptools/mcpui adapters ([ADR-0030](../decisions/0030-mcp-supporting-runtime.md)) |
| System instruction | Ordered named toggleable rule in settings appended after the base system prompt and before the transient directive; never persisted in dialogue |
| Barge-in | User speech during an active reply, thinking or speaking (microphone on, barge-in enabled); always-on echo cancellation; yield, continue, retort or silence ([barge-in.md](barge-in.md)) |
| Echo cancellation | Always-on progressive Sparse→Speex hybrid removing the playback reference before activity detection; noise suppression tunes the Speex preprocessor ([ADR-0013](../decisions/0013-echo-cancellation.md)) |
| Arbiter | Optional interruption policy owned by Lily; voice executes and records usage ([barge-in.md](barge-in.md)) |
| Decision model | Optional choice-question port owned by Lily ([providers.md](providers.md#decisions-typesafe-jev-protocol)) |
| Context window budget | Trims to the model window: interruption budget (default 16384) and chat-history budget (unset means no trim; whole groups newest to oldest through the context reader) ([ADR-0012](../decisions/0012-decision-context-budget.md), [ADR-0014](../decisions/0014-llm-context-budget.md)) |
| Audio device | Opaque device id (empty is the system default); capture never falls back, playback retries once on the default ([ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md)) |
| Microphone level monitor | Ephemeral level events with optional final-input dBFS and processed/raw source; never buffered or spooled |
| TTS phrase limit | Rune-based phrase limit 20 to 1000, default 120, read once per reply; sentence-boundary split, remainder flushed at reply end; read error falls back to 120 ([ADR-0018](../decisions/0018-tts-phrase-limit.md)) |
| Reasoning replay | When preserved (default on, configurable): stored reasoning is replayed to the model; the current round's reasoning always goes back ([conversation-contracts.md](conversation-contracts.md#assistant-artifacts-and-reasoning-replay)) |
| Message artifacts | Assistant-only reasoning and tool-call records with size caps and truncation flags; running, completed, failed or cancelled; reply activity uses reply events, never the voice spool |
| Reply activity index | Versioned ordered reply entries with ranges or call ids, rounds, timing and trusted metadata; never replayed or budgeted ([ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)) |
| Speech eligibility | The first technical round streams and flushes at a tool boundary; later rounds speak only final text; action-only success adds no speech ([audio-pipeline.md](audio-pipeline.md#speech-eligibility-and-live-voice-activity)) |
| Reply statistics | Snapshot on terminal assistant messages: model, profile, window, ordered steps, totals; absent for recovered or budget-failed replies |
| Usage record and ledger | One call in the global ledger: kind, message attribution, profile and model, outcome, duration, quantities, price snapshot, cost, decision detail; strictly append-only |
| Global usage | All-time total plus one view per distinct kind, profile and model across the dialogue; bounded paged detail; cost is the only universal sum |
| Per-message statistics | Ledger view grouped by message and kind/profile/model; empty or unknown ids are unattributed ([ADR-0020](../decisions/0020-per-message-statistics.md)) |
| Decision detail | Effective decision, fallback marker when applied, and a bounded raw answer snapshot |
| Pricing | Optional USD snapshot: unset means unpriced, explicit zero means free |
| Recording level | Shared log level from configuration; environment or `.env` overrides and locks it (fresh-install default debug) ([ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md)) |
| Journal | Separate window viewing active and backup log files by polling; recovers rotation and tolerates legacy text lines |
| Channel contract | Root contract: channel kind, external reference, outbound text responder only; no binding or implementation |
| Permission contract | Pure permission types and authorizer interface; no checks implemented |

## Dependency map

### Compile-time direction

- Domains import only the standard library, ID generation and engine identifiers and value types;
  settings domain may reference conversation domain value types; Lily domain is standard-library
  only.
- Apps import their own domain and ports, the standard library, engine profile ids and shared
  pure utilities; external services only through consumer ports.
- Tools, integrations, permissions and the engine registry are context-free; platform packages are
  context-free and may use approved libraries; outbound adapters import consumer ports, domain
  types and engine/platform helpers, never UI, composition root, app packages or tools; the
  Journal desktop adapter implements the UI-declared Journal backend contract over platform
  logging/configuration, `internal/ui` contract types and Wails, and `internal/desktop/events`
  forwards UI events to Wails ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md));
  UI maps app services and value types; the composition root wires everything.
- Directed technical adapters live under `internal/bootstrap/internal/<direction>`: `dialogue`,
  `usage`, `lily`, `mcptools`, `mcpui`, `toolsexecutor`, `conversationprefs`, `audioprefs`,
  `enginesecrets`, `settingssecrets`, `enginecatalog`, `enginefactory` and `chatui`. One package
  per direction with no shared bridge package; each has a strict import allowlist, may not import
  the bootstrap root or sibling adapter packages, and is imported only by bootstrap wiring;
  `mcptools` is the MCP source adapter for `internal/toolpool`, `toolsexecutor` adapts the tool
  pool registry to conversation's tool-executor port, and `chatui` carries the UI chat backend and
  UI reply-event subscriber ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).
- Desktop adapters have their own allowlists: `internal/desktop/journal` uses the standard
  library, `internal/platform/logging`, `internal/platform/config`, `internal/ui` and Wails;
  `internal/desktop/events` uses the standard library and Wails only. Both are imported only by
  bootstrap wiring.
- Turns is a standalone coordination package: production code imports only the standard library
  and conversation app stream/events and domain IDs; it imports no UI, voice, Lily, Wails,
  bootstrap or other contexts and is consumed only inside the bootstrap tree (bootstrap wiring
  and the directed lily starter) ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).
- `internal/voiceprefs` is a standard-library-only coordinator imported only by bootstrap wiring:
  it writes voice capability settings through narrow interfaces and synchronously reconciles
  voice after a successful write ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).
- `internal/toolprefs` is a neutral coordinator imported only by bootstrap wiring: it imports
  only the standard library and settings/domain, serializes the neutral tool switch save through
  narrow interfaces, and asks the MCP runtime to reconcile after a successful save.
- `internal/toolpool` is a generic standalone composition package imported only inside the
  bootstrap tree (bootstrap wiring and its adapters): production code imports only the standard
  library and `internal/tools`; it must not import contexts, MCP, adapters, UI or bootstrap, and
  `internal/tools` must not import it.
- The MCP runtime is a supporting runtime: production code imports only the standard library,
  MCP SDK, platform/config and settings/domain; any context, adapter, tools, UI or bootstrap
  import is forbidden. It reads the neutral tool access snapshot and MCP preferences read-only
  and reconciles runtime sessions. Only bootstrap wiring and its `mcptools` and `mcpui` adapters
  import it, adapting MCP as a generic peer source and snapshots to UI DTOs
  ([ADR-0030](../decisions/0030-mcp-supporting-runtime.md),
  [ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).

### Runtime wiring owned by the composition root

- Conversation uses its dialogue repository, the directed `enginefactory` chat model factory
  resolved through settings and the engine registry, the directed `conversationprefs` profile and
  reply-preference provider, and the directed `toolsexecutor` executor over the composition
  root's tool pool (`toolpool.New(base native tools, settings access provider,
  mcptools.NewSource(mcpManager))`): the base standalone registry with the six native tools plus
  the `mcptools` MCP source, behind an access provider that reads the committed settings tool
  access lock-free and fails closed before load. Discovery is local-first then sources in
  registration order; opaque source/generation/local bindings are revalidated before dispatch.
  `enginecatalog` implements the settings engine catalog.
- The composition root creates `<configDir>/workspace` (0700) and builds the base tools registry
  once with the native tool set; if workspace creation fails, `read_file` and `list_directory`
  stay unavailable and never fall back to another directory. Native tools need no trust
  confirmation and have no per-tool permissions ([ADR-0035](../decisions/0035-native-desktop-tools.md)).
- Lily delegates generation to conversation's send path; it snapshots ordered enabled
  instructions from settings; the arbiter reads interruption settings, recent history (last 12
  raw messages) and decisions through settings and the engine registry.
- The composition root constructs and owns the lifecycle of the MCP supporting runtime
  (`internal/mcp`), wires it with config/settings, adapts it as the tool-pool MCP source
  (`mcptools`) and UI backend adapter (`mcpui`), and wires `internal/toolprefs` over settings and
  the MCP runtime so neutral tool switch saves are serialized and reconciled after commit. MCP
  reads neutral tool access read-only and owns MCP server/tool switches and trust. Runtime
  constraints stay as in ADR-0030; only bootstrap wiring and those two adapters import it
  ([ADR-0030](../decisions/0030-mcp-supporting-runtime.md),
  [ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).
- The `internal/turns` coordinator routes typed and voice sends through the directed `lily`
  starter adapter over Lily's send entry; it reads the conversation reply stream/events and IDs,
  owns admission order, voice origin, subscriber fan-out, settlement and cancellation, and
  retires residual speech before the next turn. Bootstrap connects the UI reply-event subscriber
  and the directed `dialogue` voice subscriber; turns imports no UI, voice or Wails. No message
  queue exists: a send while a reply is active is rejected or unavailable
  ([ADR-0028](../decisions/0028-one-lily-one-history.md)).
- Voice uses the directed `dialogue` adapter to the turns coordinator, the directed `lily`
  interruption bridge, the directed `audioprefs` adapter for active audio profiles and audio
  preferences, and the directed `enginefactory` factories.
- Conversation and voice record usage through the directed `usage` adapter to the usage service
  and SQLite.
- UI chat services use the directed `chatui` backend and subscriber: sends and cancellation go
  through the turns coordinator, while dialogue history and per-message statistics are read
  directly from conversation and usage. UI services also bridge to voice, the directed `mcpui`
  adapter and the Journal service; `internal/desktop/journal` owns the Journal backend and Wails
  window orchestration, and `internal/desktop/events` owns Wails event forwarding after the
  application is attached ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).
- The UI settings backend is decorated so only the two voice capability writes delegate to the
  `internal/voiceprefs` coordinator; all other settings calls go to settings directly. The
  coordinator writes settings and, after a successful write with the settings lock released,
  synchronously asks the voice backend to reconcile; reconcile errors are only logged and never
  fail persistence. The unavailable backend lives in `internal/voice/app` without UI or settings
  imports and is a no-op reconciler.
- UI `ToolsService` wraps the `internal/toolprefs` coordinator for the neutral global switch;
  `MCPService` exposes MCP management only, with no global switch, global flag or legacy setter.
  The frontend Tools store uses `ToolsService`
  independently of the MCP store; a successful Tools save triggers a separate MCP snapshot
  refresh whose failure never fails the Tools save.

Invariants at the seam: profile providers are declared by consumers; settings never calls
conversation; factories resolve profiles through settings on each build; one Lily entity and
service exist per application lifetime; the prompt composer is applied to a copy of the loaded
profile for one turn only and never persisted. Conversation keeps the LLM loop, artifacts,
metering and cancellation; there is no conversation aggregate, move or conversation target. The
channel contract stays a root contract; future Discord traffic uses Lily's send entry and the
channel responder; OpenCode is a planned tool; no permission checks exist.

### Import rules

1. **Domain purity.** Domains import only the standard library, ID generation, engine identifiers
   and value types and, under rule 5, conversation domain value types (settings domain only);
   Lily and usage domains import no context. Domains never import adapters, platform, tools,
   Lily, HTTP or network packages, database drivers, Wails, UI or external SDKs. Core domains do
   not import supporting or other core domains.
2. **Apps depend on their own domain and ports.** Apps import their own domain and ports, the
   standard library and shared pure utilities; external services only through consumer ports.
   Voice app imports neither conversation app nor conversation domain and owns the unavailable
   voice backend without UI or settings imports; Lily app imports no other context, platform,
   adapter or UI; settings app uses conversation domain value types only, never conversation app
   or ports. Only engine profile ids are shared into core apps. Conversation app never imports
   Lily and invokes only the per-turn composer supplied on a send. Conversation production code
   never imports tools; it requires its tool executor port (tests may import tools for test
   executors).
3. **Ports are declared by the consumer.** Each context declares its ports in its own package;
   outbound adapters import and implement them ([ports.md](ports.md)). Cross-context bridge
   adapters live only in the composition root tree: bootstrap wiring and its narrow directed
   adapter packages under `internal/bootstrap/internal/<direction>` (`dialogue`, `usage`, `lily`,
   `mcptools`, `mcpui`, `toolsexecutor`, `conversationprefs`, `audioprefs`, `enginesecrets`,
   `settingssecrets`, `enginecatalog`, `enginefactory`, `chatui`), one per direction with no
   shared bridge package.
   Each directed adapter has a strict import allowlist, may not import the bootstrap root or
   sibling adapter packages, and is imported only by bootstrap wiring
   ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)). `internal/desktop/journal`
   implements the UI-declared Journal backend contract and `internal/desktop/events` forwards UI
   events to Wails, separate from cross-context bridges. Platform secrets declare the keyring and
   secret store, adapted by the directed `enginesecrets` and `settingssecrets` adapters to the
   engine secret resolver and settings secret store. Permissions and the root channel contract
   are pure contract packages without domain, app or port packages.
4. **Cross-context calls go only through the provider's public app API, behind consumer ports.**
   Voice reaches Lily only through its dialogue and interruption ports; Lily reaches conversation
   only through outbound generation and history ports, settings through its settings port, and
   decision models through the decision registry; conversation receives only the prompt composer
   and tool executor; future channels use Lily's send entry and implement the channel responder;
   adapters and UI use public app services. Voice reads no interruption settings. Forbidden:
   another context's repository or aggregates; voice importing conversation; any context importing
   Lily directly (adapters may import Lily ports); any production package outside bootstrap
   wiring and its tools adapters (`internal/nativetools`, `internal/toolpool`,
   `internal/bootstrap/internal/mcptools`, `internal/bootstrap/internal/toolsexecutor`) importing
   tools directly.
5. **Supporting may reference the core language.** Settings domain and app use only conversation
   domain value types (model profile, generation parameters); integrations import the standard
   library only; usage uses opaque string attribution ids and engine pricing only. Reverse
   forbidden: conversation and voice never import settings, usage, tools or integrations; they
   get data through consumer ports.
6. **Core contexts do not import each other's domain or app packages.** Voice imports neither
   conversation domain nor app; interaction uses voice consumer ports. Conversation and voice
   import no Lily package; conversation accepts only the per-turn composer from Lily's generation
   adapter. Adapters to conversation and Lily live only in the composition root tree (bootstrap
   wiring and directed adapters).
7. **The engine registry is the shared engine language.** Value types and a generic registry
   only, no context dependencies ([engines.md](engines.md)); it imports no context, platform, UI or
   adapter. It owns the derived secret-reference policy (type and id determine the reference) and
   declares the secret resolver; platform packages import neither the registry nor any context;
   the directed `enginesecrets` and `settingssecrets` adapters adapt the platform secret store to
   both.
8. **The composition root is the only place allowed to know everyone.** Only the composition root
   imports contexts, adapters, the engine registry and UI together; registration in `init()`
   functions is forbidden; all cross-context bridge adapters live only in its tree: bootstrap
   wiring and the directed adapters under `internal/bootstrap/internal/<direction>`. The desktop
   adapters `internal/desktop/journal` and `internal/desktop/events` are imported only by
   bootstrap wiring, as are `internal/voiceprefs`, `internal/toolprefs` and
   `internal/nativetools`; `internal/toolpool` is imported only inside the bootstrap tree
   (bootstrap wiring and its adapters). The `internal/turns`
   coordination package is imported only inside the bootstrap tree (bootstrap wiring and the
   directed lily starter); it
   imports only the standard library and conversation stream/events and IDs, never UI, voice,
   Lily, Wails or bootstrap ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)). One
   Lily entity per application lifetime, one tools executor per conversation service, one turn
   coordinator per app lifetime, one tool-preferences coordinator per app lifetime.
9. **UI and drivers contain no business rules.** Bound services validate input shape, call app
   services and translate UI events; adapters only transport and map. Accepted pragmatic
   deviation: UI imports the app services, ports and value types it wraps and maps usage costs
   into message statistics; usage history is reached only through its history reader; event
   mappings mirror app event types; the voice service treats superseded monitors as success and
   passes target-free microphone intents; no domain rules (cost arithmetic stays in usage). The
   Journal service declares its own backend contract and data objects without importing platform
   logging or configuration; the desktop layer owns its backend and Wails window orchestration
   and the composition root wires it
   ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)); source and limit
   normalization is defensive in UI and enforced again by the reader.
10. **Import cycles are forbidden.** A cycle moves the contract into a consumer port, not a shared
    package. Lily declares outbound ports and imports no consumer context; consumers use their
    own ports. Tools are standalone behind the conversation tool executor port; the tool pool
    composes core tools with peer sources (the MCP adapter is one source), the native tools
    adapter implements the same contract and is imported only by bootstrap wiring, and the
    toolsexecutor bridge adapts the tool pool registry to the conversation port; permissions
    imports no context and future consumers reach it through their own ports.
11. **MCP runtime is a supporting runtime, not a context.** Production code in `internal/mcp`
    imports only the standard library, the MCP SDK, platform/config and settings/domain; it must
    not import contexts, adapters, tools, UI, bootstrap, engines or other platform packages.
    It reads the neutral tool access and MCP preference snapshots read-only and owns MCP-only
    authorization and runtime reconciliation. Only bootstrap wiring and the `mcptools` and
    `mcpui` adapters under
    `internal/bootstrap/internal` import `internal/mcp`; every other production package is
    forbidden, including the other directed adapters. The composition root owns runtime
    construction and lifecycle, wiring, the tool pool and those adapters
    ([ADR-0030](../decisions/0030-mcp-supporting-runtime.md),
    [ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).
12. **Enforcement.** Rules 1–11 are enforced by import-boundary linter rules in CI plus code
    review. The rules deny infrastructure, platform, network, database and UI imports in domains;
    context and adapter imports in pure packages; disallowed context-to-context paths for Lily,
    usage, voice, conversation and settings; tools in production conversation code; UI and
    composition root in outbound adapters; context and adapter imports in shared audio utilities;
    MCP-runtime production imports outside its allowlist and MCP-runtime use outside bootstrap
    wiring and the mcptools/mcpui adapters; production imports in directed adapters outside each
    direction's strict allowlist, imports by those adapters of the bootstrap root or sibling
    adapters, and use of directed adapters outside bootstrap wiring; production imports in
    `internal/turns` outside the standard library, conversation app and conversation domain and
    its use outside the bootstrap tree; production imports in `internal/desktop/journal` outside
    its allowlist (standard library, Wails, `internal/ui`, `internal/platform/logging`,
    `internal/platform/config`) and its use outside bootstrap wiring; production imports in
    `internal/desktop/events` outside the standard library and Wails and its use outside bootstrap
    wiring; production imports in `internal/voiceprefs` outside the standard library and its use
    outside bootstrap wiring; production imports in `internal/toolprefs` outside the standard
    library and `internal/settings/domain` and its use outside bootstrap wiring; production
    imports in `internal/toolpool` outside the standard library and `internal/tools` and its use
    outside the bootstrap tree; production imports in `internal/tools` of `internal/toolpool`;
    production imports in `internal/nativetools` outside the standard library, `internal/tools`
    and `golang.org/x/sys` and its use outside bootstrap wiring; and keep the engine registry and
    platform packages context-free.

## What is stored where (data ownership)

| Data | Owner | Constraint |
|---|---|---|
| Dialogue messages (with artifacts and activity index) and reply statistics | Conversation | Written only through conversation's dialogue repository and app; schema in [persistence.md](persistence.md) |
| Global usage ledger | Usage | Strictly append-only; written through recorder ports, read by usage app |
| Settings, model profile, generation parameters, selected profiles, prompts, ordered instructions, neutral tool switch, MCP switches/trust, preferences, device ids | Settings | Persisted as JSON settings (neutral tool switch under compatibility key `mcpEnabled`); its access generation is process-local, not persisted; model profile is a conversation-domain value object persisted by settings |
| Engine profile catalog | Settings | Profiles keyed by type and id, validated against the engine catalog; stored in profiles JSON, never SQLite ([ADR-0009](../decisions/0009-profiles-and-secrets.md)) |
| MCP server definitions | Platform config | Hand-edited `mcpServers` in `config.json`; plaintext env/headers are the sole secret exception; UI sees key names only ([ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md)) |
| Secrets | Settings / platform secrets | OS keyring or env/`.env` fallback (`env > keyring > .env`); derived refs not stored; legacy names not migrated; availability probed; delete best-effort; UI sees status only; MCP env/headers are the plaintext config exception |
| Retort directive | Settings / Lily | Configured retort prompt; blank resolves to Lily's default; passed as a one-turn transient directive ([ADR-0010](../decisions/0010-decision-model-arbiter.md), [ADR-0024](../decisions/0024-one-lily-entity.md)) |
| Lily entity and policies | Lily | In-memory, one per application lifetime; not persisted; no history or turn state; personality comes from the model system prompt |
| Voice state | Voice | Audio and draft text never persisted (bounded memory buffers; optional future temp spool; levels and draft preview are ephemeral); only state, transcript and interruption events spill to the event spool (1024 total, cleared at startup; [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md)); reply events, live artifacts, levels and `voice.draft` bypass it |
| Log files and configuration | Platform | JSON Lines log (25 MiB, one backup, shared level); reader used only by the Journal desktop adapter and bootstrap; config writes only log level, atomically, preserving `mcpServers`; UI sees no platform types |
| App tool calls and results | Conversation | Stored on the assistant reply message (arguments and results clipped at 16 KiB with a truncation flag) and referenced by activity entries; provider messages are turn-scoped; built-in clipboard text and workspace content can persist here locally ([ADR-0035](../decisions/0035-native-desktop-tools.md)) |
| App tool definitions and registry | Tools / Tool pool | `internal/tools` is a stateless core registry with no built-in tools; `internal/toolpool` composes the base registry with peer sources behind opaque bindings. Bootstrap builds the base registry once per conversation service with the six native tools and wires the MCP source into the tool pool ([ADR-0025](../decisions/0025-standalone-tools.md), [ADR-0035](../decisions/0035-native-desktop-tools.md)); no persistence |
| Native tool workspace | Platform config | `<configDir>/workspace` created at startup (0700), the only root for `read_file` and `list_directory`; no fallback directory when unavailable; secret-like names excluded ([ADR-0035](../decisions/0035-native-desktop-tools.md)) |
| MCP sessions, trust cache and authorization snapshots | MCP runtime | In-memory per application lifetime (connections, revocation cache, reload/error state); no persistence; config and trust re-read through platform/config and settings; neutral tool access and MCP preferences are read-only snapshots |
| Channel bindings (future) | None yet | No table, domain, port or repository exists; only the root channel contract |

## Verification and pending gates

- Import rules 1–11 are enforced by the import-boundary rules in CI lint and code review,
  including MCP runtime production purity and consumption only by bootstrap wiring and the
  `mcptools`/`mcpui` adapters ([ADR-0030](../decisions/0030-mcp-supporting-runtime.md)), and
  directed-adapter, turns, voiceprefs, toolprefs, native-tools and desktop allowlists with
  bootstrap-only imports ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md),
  [ADR-0035](../decisions/0035-native-desktop-tools.md)); architecture review covers pragmatic
  exemptions. Automated tests cover the Lily entry and policy, directed adapters, turns
  coordinator, voiceprefs and toolprefs coordinators, MCP runtime configuration/trust/bindings
  and read-only access/runtime reconcile, the standalone tools and the native tools adapter
  (bounds, workspace containment and fake platform side effects) plus the tool pool access gate,
  source and name rules, opaque bindings and dispatch revocation, and ToolsService committed bool;
  real Windows clipboard, application launch and system probe behavior and native desktop UI
  smoke remain unverified; the channel contract has no behavior to verify yet.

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
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0029 MCP tools and system instructions](../decisions/0029-mcp-tools-and-system-instructions.md),
  [ADR-0030 MCP supporting runtime](../decisions/0030-mcp-supporting-runtime.md),
  [ADR-0031 strict composition root](../decisions/0031-hybrid-composition-boundaries.md),
  [ADR-0035 native desktop tools](../decisions/0035-native-desktop-tools.md),
  [ADR-0036 neutral global tool access](../decisions/0036-neutral-global-tool-access.md),
  [ADR-0037 tool pool package](../decisions/0037-toolpool-package.md)
  (integration contract: [discord.md](../integrations/discord.md),
  [opencode.md](../integrations/opencode.md))
