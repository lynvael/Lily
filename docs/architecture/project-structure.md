# Project structure

Status: Current
Scope: physical layout, composition root responsibilities, placement rules and where to add code.
Configuration, startup/shutdown and build constraints — [runtime.md](runtime.md); storage —
[persistence.md](persistence.md); frontend internals — [frontend.md](../standards/frontend.md);
context boundaries — [contexts.md](contexts.md). Inventories live in code.

## Layout

Go module `github.com/lynvael/Lily`, desktop app on Wails v3; server/headless mode is out of scope
and there is no `server` build tag.

| Area | Placement | Responsibility |
|---|---|---|
| Entry and root package | `cmd/lily/main.go`, `assets.go` | `main` only signals → `bootstrap.Run`; root `lily` package holds `//go:embed all:frontend/dist` (`Assets`) and `assets/models/silero_vad.onnx` (`VADModel`); directives must be at the repository root (embed cannot see parent directories) |
| Composition root | `internal/bootstrap` | Desktop wiring only: config/logging/secrets, SQLite open/migrate, registries, settings, usage adapter, conversation and Lily services/bridges, recovery, cgo/!cgo voice backend, Wails app/services/events, Journal host, unified shutdown |
| Contexts | `internal/<context>/{domain,app,ports}` | `conversation`, `lily`, `settings`, `usage`, `voice`; domain owns invariants, app owns use cases, ports are consumer-declared/outbound contracts (`lily/ports` holds its outbound port types) |
| Integration contract | `internal/integrations` | Root channel contract only: `ChannelKind`, `ChannelRef{Kind, ExternalRef}`, `ChannelResponder.SendText` outbound text; no runtime, bindings, adapters, consumers, registry, permission wiring or voice |
| Permission contracts | `internal/permissions` | Types `Scope`, `Action`, `Decision`, `Request` and `Authorizer` interface only; no enforcement, wiring, UI or storage |
| Standalone tools | `internal/tools` | App tool definitions, registry (built-in `create_conversation` + custom overlay), argument validation and execution; stdlib-only; no context imports ([ADR-0025](../decisions/0025-standalone-tools.md)) |
| Shared internals | `internal/engines`, `internal/ui`, `internal/audio`, `internal/platform` | Registry, descriptors, params, pricing; thin Wails services/DTOs; pure-Go DSP; config, atomicfile, httpx, secrets, logging |
| Adapters | `adapters/<kind>/<engine>` | `llm/openai`, `stt/openai`, `tts/openai`, `tts/omnivoice`, `decision/decisions` (protocol for `lily/ports.DecisionModel`), `aec/speexdsp` (pure Go), `secrets/keyring`, `vad/sileroonnx` (cgo), `audio/malgo` (cgo), `persistence/sqlite`, `settings/file` |
| Frontend | `frontend/` | React + TypeScript + Wails bindings; internals and rules in [frontend.md](../standards/frontend.md) |
| Native and scaffold | `third_party/`, `assets/`, `build/`, `scripts/` | Vendored C source + bindings or provisioned binaries; embedded VAD model; Wails scaffold; `scripts/build.sh`, `scripts/fetch-onnxruntime.ps1` |
| Examples and manifests | root files | `config.example.json`, `integration.example.json`, `.env.example`; `go.mod`/`go.sum`, `Taskfile.yml`, lint/CI configs; `frontend/dist/.gitkeep` placeholder keeps `embed` working on a clean clone |

- `internal/tools` layout: `tools.go` — `Definition` (optional trusted `SemanticMetadata`),
  `Call`, `Result[Event]`, `Tool[Event]`,
  `Registry[Event]`, `NewRegistry`, `NewDefaultRegistry` (custom overlay shadows built-in);
  `execute.go` — lookup/JSON-object validation/execution and error tool results;
  `create_conversation.go` — the stateless built-in definition, title argument parsing and
  built-in-only `CreateConversationFunc` callback. Conversation talks to it only through
  `conversation/ports.ToolExecutor[Event]`; bootstrap `tools.go` (`toolExecutorAdapter` /
  `newToolExecutor`) builds the registry once per service and translates definitions/calls/results.
- `internal/lily` layout: `domain/lily.go` — Lily entity, prompt policy, interruption outcome
  resolution, default prompts and defaults; `ports/{ports,interruption,errors}.go` — outbound
  contracts (`Generation[Stream]`, history, interruption settings, decision model, sentinels);
  `app/{service,interruption,errors}.go` — consumer facade: common `SendMessages` entry,
  interruption delegation to `arbiter`, error aliases; `arbiter/{arbiter,interruption,budget,
  prompts}.go` — decision-model arbitration scenario over the same entity: provider lifecycle,
  prompts, budget, history/settings ports, threshold/fallback classification. `arbiter` is part
  of the Lily context, not a separate context. `adapters/decision/decisions` is the only decision
  protocol adapter; there is no `adapters/arbiter`.
- `internal/voice/app` file split (implemented; no pending refactor): `service.go` — `Service`
  construction/options, public API, command loop, goroutine ownership; `event_buffer.go` —
  presentation event queue/spool policy (memory + spill bounds, priority eviction, FIFO refill,
  spool timeout, panic isolation, warning throttling, final drain); `capture.go` — enable/capture/VAD
  lifecycle and sequenced microphone intents; `preferences.go` — voice capability reads
  (`ErrMicrophoneDisabled`, fail-closed) and `ApplyVoicePreferences` reconciliation;
  `monitor.go` — microphone level publisher/monitor (capture-owned automatic publisher vs
  own-stream monitor, ticker/smoothing, `MicLevelSink`, `ErrMonitorSuperseded`, `hasLevelSource`);
  `turn.go`, `bargein.go`, `aec.go` — turn/playback (device fallback, message-scoped
  `StopPlayback`, `speechSuppressed` silent turns, `playbackMessageID`, speech eligibility and
  live activity delivery), synchronized turn owner
  retargeted on a committed exchange move, interruption execution (Lily resolves outcomes) and
  echo-stage orchestration;
  `events.go`, `event_codec.go` — sink events, out-of-band `LiveReplySink` events and spool
  encoding; `segmenter.go`, `sentence.go` —
  speech and segment rules. Domain `VoiceSession` remains the state source of truth; `Service`
  delegates queue/spool and capture behavior unchanged.
- `third_party/speexdsp` is a committed Go package containing upstream SpeexDSP 1.2.1 C sources
  (`6 .c` + headers, BSD-3-Clause) and the cgo binding; `third_party/onnxruntime/` holds the
  gitignored provisioned DLL (details in [runtime.md](runtime.md#build-and-native-provisioning)).
- `internal/integrations/integrations.go` is the only integration code: a root channel contract
  with `ChannelKind`, `ChannelRef{Kind, ExternalRef}` and `ChannelResponder.SendText` outbound
  text. There is no integration runtime, binding domain/port/repository, `integrations/app` or
  `integrations/ports`, adapter, consumer, registry, permission wiring or voice yet. Discord is a
  planned channel (future turns via Lily `SendMessages`, outbound text via `ChannelResponder`);
  OpenCode is a planned model-invoked `tools.Tool` (not a channel or turn driver); both roles are
  possible and not mutually exclusive. Other future placement remains undecided/not created.

## Composition root

`internal/bootstrap` + `cmd/lily/main.go` is the only place where all layers meet. It owns startup
and shutdown order (see [runtime.md](runtime.md#startup-and-shutdown)) and the concrete choices:

- Config, secret store, logging and the shared live recording level; SQLite open/migrate and
  repositories; the four engine registries and `engineCatalog`; `settings/app` load; the usage
  adapter implementing both `conversation/ports.UsageRecorder` and `voice/ports.UsageRecorder`;
  `conversation/app.Service`; startup recovery of interrupted generations; the voice backend
  (cgo build or `!cgo` unavailable fallback); Wails application, bound services (the settings
  backend is wrapped to reconcile voice capabilities after successful writes), event registration
  and Journal window orchestration; one idempotent shutdown. After recovery, `newLilyService`
  (`internal/bootstrap/lily.go`) creates the single Lily entity and `lily/app.Service[ReplyStream]`
  for one application lifetime with bridged ports `lilyGenerationAdapter` (conversation `SendUserMessages`),
  `lilyInterruptionSettings` (settings snapshot), `lilyHistory` (conversation `GetConversation`)
  and the decision factory. Bootstrap passes it to `newChatBackend` (UI chat sends through Lily),
  `newDialogueAdapter` (voice `SendMessages` through Lily, `Messages` direct) and
  `newLilyInterruption` (`voice/ports.Interruption`); UI settings defaults come from
  `lily/domain` ([ADR-0024](../decisions/0024-one-lily-entity.md)).
- `internal/ui` contains no business logic: bound services take primitives/DTOs, call app services,
  map results and forward `ReplyStream`/events to the frontend via Wails. Business logic, data
  and secrets live only in Go; the frontend owns presentation and local UI state.
- External dependencies cross ports, so tests can substitute fakes (including storage) at the same
  seam. `conversation/app.NewService` takes `ports.ToolExecutor[ReplyEvent]` as a required
  dependency; bootstrap constructs `newToolExecutor(nil)` once per service (`internal/bootstrap/tools.go`,
  `toolExecutorAdapter` over `tools.NewDefaultRegistry`: built-in `create_conversation` plus the
  custom overlay hook). Conversation retains the LLM tool loop, artifacts, metering,
  cancellation and ADR-0023 exchange move; tools owns definitions, registry, validation and
  execution ([ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0025](../decisions/0025-standalone-tools.md)). Engine factories resolve the current profile
  from `settings/app` on every build, so profile edits apply to the next reply/turn.
- Exchange moves need no bootstrap wiring beyond the existing `ConversationRepository` and
  dialogue adapter: `conversation/app` coordinates the move, `bootstrap` adapts `Dialogue` and
  `UsageRecorder` ([persistence.md](persistence.md), [voice-contracts.md](voice-contracts.md)).
- Voice invariants kept at the seam: each `VoiceSession` gets a fresh VAD detector from its factory
  (no singleton); an initialization failure logs and falls back to `unavailableVoiceBackend`
  (`available=false`; non-empty `SetMicIntent` returns `ErrUnavailable`, empty-ID Off is accepted)
  so chat stays usable; `voice/app` requires the bridged `voice/ports.Interruption` policy
  (nil dependency → `ErrInvalidOption`); ONNX Runtime is closed only after a successful voice
  `Stop`.

## Wails boundary

- Bound services live in `internal/ui`. Wails generates modules under
  `frontend/bindings/github.com/lynvael/Lily/internal/ui/...` via `wails3 generate bindings` (also
  on `wails3 dev`/`wails3 build`); generated files are overwritten, never edited by hand, gitignored
  and regenerated in CI/build.
- The frontend builds two HTML entries (`index.html`, `journal.html`; Vite `rollupOptions.input`
  `{main, journal}`); both embed in `frontend/dist` and are served from the same embedded asset FS
  (`application.AssetFileServerFS(lily.Assets)`). Server/headless serving is out of scope.
- `initBackend()` (`frontend/src/lib/backend.ts`, memoized) runs in `main.tsx` before rendering; the
  mock is a dynamic import only for DEV or `VITE_BACKEND=mock` and is absent from production. A
  production build without bindings or `VITE_BACKEND=mock` shows the `Lily cannot start` screen
  hinting `wails3 generate bindings`; `getBackend()` throws before initialization. Backend selection
  and bindings again: [frontend.md](../standards/frontend.md).
- Event names and payload contracts are defined by `internal/ui` and owned by topic documents
  ([conversation-contracts.md](conversation-contracts.md),
  [voice-contracts.md](voice-contracts.md), [statistics.md](statistics.md), [journal.md](journal.md)).
  The `Journal` window adds no Wails events; it uses `JournalService` polling.

## Configuration and environment

Configuration lookup (environment variables, precedence, file paths, `config.json`,
`settings.json`, `profiles.json`, `lily.log`, SQLite startup) and startup/shutdown order are owned
by [runtime.md](runtime.md#configuration-and-environment). Storage and JSON write mechanics —
[persistence.md](persistence.md); settings/profile validation —
[settings-contracts.md](settings-contracts.md); logging level/file behaviour —
[journal.md](journal.md).

## Code placement rules

- A new adapter goes in `adapters/<kind>/<engine>`; it does not import other adapters or
  `internal/ui`. Vendored upstream C sources and their cgo binding live in a committed
  `third_party/<name>/` Go package (for example `third_party/speexdsp`), separate from gitignored
  native binaries (`third_party/onnxruntime/`).
- A new use case goes in `internal/<context>/app`; if it needs the outside world, declare a port in
  `internal/<context>/ports` (or next to the consumer). Cross-context consumers reach Lily through
  consumer-declared ports bridged in bootstrap (`voice/ports.Dialogue`, `voice/ports.Interruption`,
  `ui.ChatBackend`); Lily reaches the outside through its own `lily/ports` bridged in bootstrap
  (`Generation[Stream]`, `History`, `InterruptionSettingsProvider`, `DecisionModelFactory`), never
  by importing `internal/lily` directly ([contexts.md](contexts.md#import-rules)). Decision-model
  adapters implement `lily/ports.DecisionModel` and stay protocol-only; the interruption
  arbitration scenario belongs in `internal/lily/arbiter`, delegated by `internal/lily/app`;
  defaults and outcome rules stay in `internal/lily/domain`.
- `internal/permissions` is a pure contract package: add only permission types/interfaces there;
  no enforcement, bootstrap wiring, UI or storage exists yet ([domain-model.md](domain-model.md#permission-contract)).
  Tools do not import permissions and no permission checks exist.
- `internal/integrations` is a pure root channel contract package: keep it stdlib-only; tool
  integrations use `tools.Tool` separately (both roles possible); do not add runtime, bindings,
  adapters, consumers, registry, permission wiring or voice without a separate contract.
- A new tool implements `tools.Tool[Event]` in `internal/tools` or a custom `tools.Registry`
  passed to `newToolExecutor` in bootstrap; it does not import or live in `conversation/app`.
  Only the built-in `create_conversation` receives the per-execution create callback; custom
  tools (including a shadowing custom `create_conversation`) receive no callback ([ADR-0025](../decisions/0025-standalone-tools.md)).
- Common pure algorithms (resampling, frame slicing, VAD segmentation by probabilities) live in
  `internal/audio` and `internal/voice/app`; they avoid cgo and use table-driven tests.
- `cmd/` contains only `main.go`: no business logic and no adapter registration outside
  `bootstrap`.
- Tests live next to the code (`*_test.go`); shared fixtures/fakes live in
  `internal/<context>/...` or `adapters/<...>/testdata`; manual real-provider tests are
  `internal/bootstrap/*_integration_test.go` under the `integration` tag
  ([testing-integration.md](../standards/testing-integration.md)). Approach:
  [testing.md](../standards/testing.md).
- Frontend directories, import rules and build conventions: [frontend.md](../standards/frontend.md);
  UI behaviour: [ui-ux.md](../design/ui-ux.md) and the topic design documents.

## Verification and pending gates

No pending structural gates. The only known scaffold limitation is the temporary non-working
`build/ios` and `build/android` overlay tasks (Windows-first; mobile platforms are unused), recorded
in [runtime.md](runtime.md#build-and-native-provisioning); the generic `build/` scaffold may be
overwritten by `wails3 update build-assets` and needs its `./cmd/lily` entry check repeated.

## References

- [overview.md](overview.md), [contexts.md](contexts.md), [ports.md](ports.md),
  [runtime.md](runtime.md), [persistence.md](persistence.md),
  [frontend.md](../standards/frontend.md), [testing.md](../standards/testing.md)
- [ADR-0001 wails v3](../decisions/0001-wails-v3.md),
  [ADR-0002 modular monolith](../decisions/0002-modular-monolith-ddd.md),
  [ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md),
  [ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0025 standalone tools package and executor port](../decisions/0025-standalone-tools.md),
  [discord.md](../integrations/discord.md), [opencode.md](../integrations/opencode.md)
