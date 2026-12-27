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
| Composition root | `internal/bootstrap` | Desktop wiring only: config/logging/secrets, SQLite open/migrate, registries, settings, usage adapter, conversation service, recovery, cgo/!cgo voice backend, Wails app/services/events, Journal host, unified shutdown |
| Contexts | `internal/<context>/{domain,app,ports}` | `conversation`, `settings`, `usage`, `voice`; domain owns invariants, app owns use cases, ports are consumer-declared |
| Shared internals | `internal/engines`, `internal/ui`, `internal/audio`, `internal/platform` | Registry, descriptors, params, pricing; thin Wails services/DTOs; pure-Go DSP; config, atomicfile, httpx, secrets, logging |
| Adapters | `adapters/<kind>/<engine>` | `llm/openai`, `stt/openai`, `tts/openai`, `tts/omnivoice`, `decision/decisions`, `arbiter/decision`, `aec/speexdsp` (pure Go), `secrets/keyring`, `vad/sileroonnx` (cgo), `audio/malgo` (cgo), `persistence/sqlite`, `settings/file` |
| Frontend | `frontend/` | React + TypeScript + Wails bindings; internals and rules in [frontend.md](../standards/frontend.md) |
| Native and scaffold | `third_party/`, `assets/`, `build/`, `scripts/` | Vendored C source + bindings or provisioned binaries; embedded VAD model; Wails scaffold; `scripts/build.sh`, `scripts/fetch-onnxruntime.ps1` |
| Examples and manifests | root files | `config.example.json`, `integration.example.json`, `.env.example`; `go.mod`/`go.sum`, `Taskfile.yml`, lint/CI configs; `frontend/dist/.gitkeep` placeholder keeps `embed` working on a clean clone |

- `internal/voice/app` file split (implemented; no pending refactor): `service.go` — `Service`
  construction/options, public API, command loop, goroutine ownership; `event_buffer.go` —
  presentation event queue/spool policy (memory + spill bounds, priority eviction, FIFO refill,
  spool timeout, panic isolation, warning throttling, final drain); `capture.go` — enable/capture/VAD
  lifecycle and sequenced microphone intents; `monitor.go` — microphone level monitor (tap vs own
  stream, ticker/smoothing, `MicLevelSink`, `ErrMonitorSuperseded`); `turn.go`, `bargein.go`,
  `aec.go` — turn/playback (device fallback), synchronized turn owner retargeted on a committed
  exchange move, arbiter and echo-stage orchestration; `events.go`,
  `event_codec.go` — sink events and spool encoding; `segmenter.go`, `sentence.go` — speech and
  segment rules. Domain `VoiceSession` remains the state source of truth; `Service` delegates
  queue/spool and capture behavior unchanged.
- `third_party/speexdsp` is a committed Go package containing upstream SpeexDSP 1.2.1 C sources
  (`6 .c` + headers, BSD-3-Clause) and the cgo binding; `third_party/onnxruntime/` holds the
  gitignored provisioned DLL (details in [runtime.md](runtime.md#build-and-native-provisioning)).
- Planned placement: `internal/integrations/{domain,app,ports}`,
  `adapters/integrations/{opencode,discord}`, frontend `features/integrations`,
  `IntegrationService`; `ChannelBindingRepository` in `adapters/persistence/sqlite`
  (`binding_repository.go`). Not created; OpenCode is planned as an app tool/subagent, Discord as
  a voice/text integration.

## Composition root

`internal/bootstrap` + `cmd/lily/main.go` is the only place where all layers meet. It owns startup
and shutdown order (see [runtime.md](runtime.md#startup-and-shutdown)) and the concrete choices:

- Config, secret store, logging and the shared live recording level; SQLite open/migrate and
  repositories; the four engine registries and `engineCatalog`; `settings/app` load; the usage
  adapter implementing both `conversation/ports.UsageRecorder` and `voice/ports.UsageRecorder`;
  `conversation/app.Service`; startup recovery of interrupted generations; the voice backend
  (cgo build or `!cgo` unavailable fallback); Wails application, bound services, event registration
  and Journal window orchestration; one idempotent shutdown.
- `internal/ui` contains no business logic: bound services take primitives/DTOs, call app services,
  map results and forward `ReplyStream`/events to the frontend via Wails. Business logic, data
  and secrets live only in Go; the frontend owns presentation and local UI state.
- External dependencies cross ports, so tests can substitute fakes (including storage) at the same
  seam. `conversation/app.NewService` creates the single `ToolRegistry` (built-in
  `create_conversation` plus `WithTools` overlay, not per turn and not assembled in bootstrap;
  [ADR-0006 app tools](../decisions/0006-app-tools.md)). Engine factories resolve the current
  profile from `settings/app` on every build, so profile edits apply to the next reply/turn.
- Exchange moves need no bootstrap wiring beyond the existing `ConversationRepository` and
  dialogue adapter: `conversation/app` coordinates the move, `bootstrap` adapts `Dialogue` and
  `UsageRecorder` ([persistence.md](persistence.md), [voice-contracts.md](voice-contracts.md)).
- Voice invariants kept at the seam: each `VoiceSession` gets a fresh VAD detector from its factory
  (no singleton); an initialization failure logs and falls back to `unavailableVoiceBackend`
  (`available=false`; non-empty `SetMicIntent` returns `ErrUnavailable`, empty-ID Off is accepted)
  so chat stays usable; a construction failure logs `voice: arbiter disabled` and voice runs
  without an arbiter; ONNX Runtime is closed only after a successful voice `Stop`.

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
  `internal/<context>/ports` (or next to the consumer).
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
  [ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)
