# Project structure

Status: Current
Scope: physical layout, composition root responsibilities, placement rules and where to add code.
Configuration, startup/shutdown and build constraints — [runtime.md](runtime.md); storage —
[persistence.md](persistence.md); frontend internals — [frontend.md](../standards/frontend.md);
context boundaries — [contexts.md](contexts.md). Inventories live in code. Single-dialogue
decisions: [ADR-0028](../decisions/0028-one-lily-one-history.md).

## Layout

Go module `github.com/lynvael/Lily`, desktop app on Wails v3; server/headless mode is out of scope
and there is no `server` build tag.

| Area | Placement | Responsibility |
|---|---|---|
| Entry and root package | `cmd/lily/main.go`, `assets.go` | `main` only signals → `bootstrap.Run`; root package embeds `frontend/dist` and `assets/models/silero_vad.onnx`; embed directives must be at repo root (embed cannot see parent directories) |
| Composition root | `internal/bootstrap` | Desktop wiring only: config/logging/secrets, SQLite, registries, settings, usage adapter, services/bridges (including `turnCoordinator`), recovery, voice backend, Wails app/services/events, Journal host, unified shutdown |
| Contexts | `internal/<context>/{domain,app,ports}` | `conversation`, `lily`, `settings`, `usage`, `voice`; domain invariants, app use cases, consumer-declared ports |
| Integration contract | `internal/integrations` | Root channel contract (`ChannelKind`, `ChannelRef`, `ChannelResponder.SendText`); no runtime or wiring |
| Permission contracts | `internal/permissions` | `Scope`, `Action`, `Decision`, `Request`, `Authorizer` only |
| Standalone tools | `internal/tools` | App tool definitions, registry (custom only; no built-in tool), validation, execution; stdlib-only ([ADR-0025](../decisions/0025-standalone-tools.md)) |
| Shared internals | `internal/engines`, `internal/ui`, `internal/audio`, `internal/platform` | Registry/params/pricing; Wails services/DTOs; pure-Go DSP; config, atomicfile, httpx, secrets, logs |
| Adapters | `adapters/<kind>/<engine>` | `llm/openai`, `stt/openai`, `tts/openai`, `tts/omnivoice`, `decision/decisions` (protocol for `lily/ports.DecisionModel`), `aec/speexdsp` (pure Go), `secrets/keyring`, `vad/sileroonnx` (cgo), `audio/malgo` (cgo), `persistence/sqlite`, `settings/file` |
| Frontend | `frontend/` | React + TypeScript + Wails bindings ([frontend.md](../standards/frontend.md)) |
| Native and scaffold | `third_party/`, `assets/`, `build/`, `scripts/` | Vendored C + bindings or provisioned binaries; VAD model; Wails scaffold; build scripts |
| Examples and manifests | root files | `*.example` files; Go/Task/lint/CI configs; `frontend/dist/.gitkeep` keeps `embed` working on a clone |

- `internal/tools` holds tool types, registry and executor, reached only through
  `conversation/ports.ToolExecutor[Event]`; bootstrap `tools.go` builds the registry once per
  service (`newToolExecutor(nil)` is an empty registry). There is no built-in tool, no
  `create_conversation` and no conversation callback. `internal/lily` splits
  `domain` (entity, prompt policy, outcome, defaults), `ports` (outbound contracts/sentinels),
  `app` (facade) and `arbiter` (decision scenario over the same entity; same context, not
  separate). `adapters/decision/decisions` is the only decision protocol adapter; no
  `adapters/arbiter`.
- `internal/bootstrap/turn_coordinator.go` is the single shared reply-stream reader for typed and
  STT turns: serializes admission, assigns `AdmissionSeq` and `FromVoice`, emits each event once
  to the UI sink and voice handler, retires previous-turn residual speech before the next turn
  barrier, handles panics/transport errors and settles voice. `chat_backend.go` and `dialogue.go`
  route UI and voice sends through Lily into this coordinator.
- `adapters/persistence/sqlite/dialogue_repository.go` owns the one-dialogue reads/writes and read
  models (`BeginTurn`, `CheckpointReply`, `FinalizeReply`, `RecoverInterrupted`, `ReadHistory`,
  `ContextGroups`, `ReadTail`, `LatestAssistantStats`); `errors.go` holds `ErrCorruptData` and
  `ErrIncompatibleSchema`; `000001_init.sql` is the only migration. No `conversation_repository.go`,
  `exchange_move.go` or `conversation_*` files exist.
- `internal/voice/app` owns the voice service (implemented; no pending refactor): `service.go` holds
  `Service` construction/options, public API, command loop and goroutine ownership; `event_buffer.go`
  holds presentation queue/spool policy; sibling files own capture/VAD lifecycle, capability reads
  and reconciliation, the microphone monitor, turn/playback with interruption execution and
  reply-event handling, echo-stage orchestration and speech/segment rules (representative:
  `capture.go`, `monitor.go`, `turn.go`, `aec.go`, `segmenter.go`). Domain `VoiceSession` remains
  the state source of truth; `Service` delegates queue/spool and capture behavior unchanged.
  Contracts: [voice-contracts.md](voice-contracts.md).
- `third_party/speexdsp` is a committed Go package with upstream SpeexDSP 1.2.1 C sources
  (BSD-3-Clause) and cgo binding; `third_party/onnxruntime/` holds the gitignored provisioned DLL
  ([runtime.md](runtime.md#build-and-native-provisioning)).
- `internal/integrations/integrations.go` is the only integration code: root channel contract
  (`ChannelKind`, `ChannelRef`, `ChannelResponder.SendText`); no runtime, bindings, adapters,
  consumers, registry, permission wiring or voice. Discord is planned (turns via Lily, outbound
  via `ChannelResponder`); OpenCode is a planned model-invoked `tools.Tool` that owns its project
  selection; roles are not mutually exclusive.

## Composition root

`internal/bootstrap` + `cmd/lily/main.go` is the only place where all layers meet; it owns startup
and shutdown order ([runtime.md](runtime.md#startup-and-shutdown)) and concrete choices:

- Config, secrets, logging/live level; SQLite (`Open` validates existing files, `Migrate` applies
  the single schema); engine registries and `engineCatalog`; settings load; the `UsageRecorder`
  ports; conversation service; recovery; turn coordinator; voice backend (cgo or `!cgo`/sampling
  fallback); Wails app, bound services (settings backend wrapped to reconcile voice capabilities
  after successful writes), events and Journal orchestration; one idempotent shutdown.
- After recovery, `newLilyService` creates the single Lily entity and
  `lily/app.Service[ReplyStream]` per app lifetime; it feeds the turn coordinator, which feeds
  `newChatBackend`, `newDialogueAdapter` and the UI reply sink; UI defaults come from `lily/domain`
  ([ADR-0024](../decisions/0024-one-lily-entity.md)).
- `internal/ui` has no business logic: bound services take primitives/DTOs, call app services, map
  results and forward reply/voice events. Business logic, data and secrets live only in Go; the
  frontend owns presentation and local UI state. `ui.UsageService` receives the coordinator as its
  `HistoryReader`; `ChatService` receives `usageSvc` as message-cost backend.
- External dependencies cross ports so tests substitute fakes. `conversation/app.NewService`
  requires `ports.ToolExecutor[ReplyEvent]`; bootstrap builds `newToolExecutor(nil)` once per
  service (empty/custom registry only). Conversation keeps the LLM loop, artifacts, metering and
  cancellation; tools owns definitions/registry/validation/execution
  ([ADR-0006](../decisions/0006-app-tools.md),
  [ADR-0025](../decisions/0025-standalone-tools.md)). Engine factories resolve the profile via
  `settings/app` on every build. There are no exchange-move hooks.
- Voice seam invariants: each `VoiceSession` gets a fresh VAD detector (no singleton); a VAD init
  failure logs and builds the service without capture (`available=false`; mic/device/monitor
  unavailable) while still allowing text-reply TTS/playback if synthesizers and audio output are
  wired; without settings/conversations/interruptions/synthesizers or audio output it falls back
  to `unavailableVoiceBackend` (`available=false`; non-empty `SetMicIntent` → `ErrUnavailable`,
  empty Off accepted), keeping chat usable; `voice/app` requires `voice/ports.Interruption`
  (nil → `ErrInvalidOption`); ONNX Runtime closes only after a successful voice `Stop`.
  `attachCoordinatorVoice` connects the shared reader to the voice service for text and STT turns.

## Wails boundary

- Bound services live in `internal/ui`; Wails generates
  `frontend/bindings/github.com/lynvael/Lily/internal/ui/...` via `wails3 generate bindings` (also
  on `wails3 dev`/`build`), overwritten, never hand-edited, gitignored and regenerated in CI/build.
- Two HTML entries (`index.html`, `journal.html`) embed in `frontend/dist` and share the asset FS;
  server/headless serving is out of scope.
- `initBackend()` (`frontend/src/lib/backend.ts`, memoized) runs before rendering; the mock loads
  dynamically only in DEV or with `VITE_BACKEND=mock`, absent from production. A production build
  without bindings or mock shows the `Lily cannot start` screen hinting
  `wails3 generate bindings`; `getBackend()` throws before initialization
  ([frontend.md](../standards/frontend.md)).
- `internal/ui` defines event names and payloads; topic documents own them
  ([conversation-contracts.md](conversation-contracts.md),
  [voice-contracts.md](voice-contracts.md), [statistics.md](statistics.md), [journal.md](journal.md)).
  The Journal window adds no Wails events; it polls `JournalService`.

## Configuration and environment

Config lookup, precedence, file paths, database path/legacy guard, startup/shutdown order:
[runtime.md](runtime.md#configuration-and-environment). Storage/JSON mechanics:
[persistence.md](persistence.md); settings/profile validation:
[settings-contracts.md](settings-contracts.md); logging behavior: [journal.md](journal.md).

## Code placement rules

- New adapters go in `adapters/<kind>/<engine>`, never importing other adapters or `internal/ui`.
  Vendored upstream C and cgo bindings live in a committed `third_party/<name>/` Go package,
  separate from gitignored native binaries (`third_party/onnxruntime/`).
- New use cases go in `internal/<context>/app`; outside access is declared in
  `internal/<context>/ports` (or next to the consumer) and bridged in bootstrap; Lily reaches
  outside through `lily/ports`, never importing `internal/lily` directly
  ([contexts.md](contexts.md#import-rules)). Decision adapters implement
  `lily/ports.DecisionModel` only; arbitration lives in `internal/lily/arbiter` (delegated by
  `internal/lily/app`), defaults/outcome rules in `internal/lily/domain`.
- `internal/permissions` takes only permission types/interfaces; no enforcement, wiring, UI or
  storage ([domain-model.md](domain-model.md#permission-contract)); tools do not import it.
  `internal/integrations` stays a pure stdlib-only root channel contract; tool integrations use
  `tools.Tool` separately; no runtime, bindings, adapters, consumers, registry, permission wiring
  or voice without a separate contract.
- New tools implement `tools.Tool[Event]` in `internal/tools` or a custom `tools.Registry` passed
  to `newToolExecutor` in bootstrap; they do not import or live in `conversation/app` and receive no
  conversation callback. There is no built-in tool ([ADR-0025](../decisions/0025-standalone-tools.md)).
- Common pure algorithms (resampling, frame slicing, VAD segmentation by probabilities) live in
  `internal/audio` and `internal/voice/app`, avoid cgo and use table-driven tests.
- `cmd/` contains only `main.go`: no logic or adapter registration outside bootstrap.
- Tests live next to code (`*_test.go`); shared fixtures/fakes in `internal/<context>/...` or
  `adapters/<...>/testdata`; manual real-provider tests are
  `internal/bootstrap/*_integration_test.go` under the `integration` tag
  ([testing-integration.md](../standards/testing-integration.md),
  [testing.md](../standards/testing.md)). Frontend rules: [frontend.md](../standards/frontend.md);
  UI behavior: [ui-ux.md](../design/ui-ux.md) and topic design documents.

## Verification and pending gates

No pending structural gates. Known scaffold limitation: temporary non-working `build/ios` and
`build/android` overlay tasks (Windows-first; mobile unused; [runtime.md](runtime.md#build-and-native-provisioning));
`wails3 update build-assets` may overwrite `build/`, so repeat its `./cmd/lily` entry check.

## References

- [overview.md](overview.md), [contexts.md](contexts.md), [ports.md](ports.md),
  [runtime.md](runtime.md), [persistence.md](persistence.md),
  [frontend.md](../standards/frontend.md), [testing.md](../standards/testing.md)
- [ADR-0001 wails v3](../decisions/0001-wails-v3.md),
  [ADR-0002 modular monolith](../decisions/0002-modular-monolith-ddd.md),
  [ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md),
  [ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0025 standalone tools](../decisions/0025-standalone-tools.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
