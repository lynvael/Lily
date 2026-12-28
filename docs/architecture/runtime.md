# Runtime: configuration, startup and build

Status: Current
Scope: configuration sources, precedence and file locations; startup/shutdown order and fallbacks;
build/CI constraints, native provisioning and Wails bindings. Storage —
[persistence.md](persistence.md); placement — [project-structure.md](project-structure.md);
logging — [journal.md](journal.md); settings validation —
[settings-contracts.md](settings-contracts.md).

## Configuration and environment

Lookup: `internal/platform/config`, `internal/platform/secrets`, `internal/bootstrap`.

| Variable | Purpose | Default |
|---|---|---|
| `LILY_CONFIG` | JSON config path | `<configDir>/config.json` (`%APPDATA%\Lily`) |
| `LILY_ENV_FILE` | `.env` path | `<configDir>/.env` if present, else `./.env`; missing OK |
| `LILY_DB_PATH` | SQLite path | `<configDir>/lily.db` |
| `LILY_LOG_LEVEL` | shared level `debug`/`info`/`warn`/`error` (`warning`→`warn`; unknown→`info`); `.env`/env overrides config and locks Journal (`LogLevelSource`) | `debug` fresh install |
| `LILY_ONNXRUNTIME_PATH` | ONNX Runtime DLL **file** | next to executable (working dir not searched); provisioned in `third_party/onnxruntime/win-x64/` |
| `LILY_VAD_MODEL_PATH` | Silero VAD model file | `assets/models/silero_vad.onnx`; absent → embedded copy materialized to disk cache |
| `LILY_INTEGRATION_CONFIG` | tests only: manual real-provider suite ([ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)) | walks upward to `local/integration.json`; tests skip if absent |

- Precedence JSON < `.env` < process env. `config.Load()` inserts `.env` between JSON and env and
  maps `LILY_DB_PATH`/`LILY_LOG_LEVEL`; other `.env` values stay secrets. `LILY_ONNXRUNTIME_PATH`,
  `LILY_VAD_MODEL_PATH`, `LILY_CONFIG`, `LILY_ENV_FILE` are process-env only.
- Secrets: `process env > OS keyring > .env` (empty absent); engine profiles use derived refs
  `LILY_<TYPE>_<ID>` (`LLM`/`STT`/`TTS`/`DECISION`, id uppercased, `-` → `_`), store no `secret_ref`.
  Missing secret (`ErrNotFound`) → `engines.ErrSecretNotFound` → empty secret (no `Authorization`;
  local endpoints work, remote fail auth); other errors wrap `ErrSecretResolve`. `KeyringAvailable`
  probes `LILY_KEYRING_PROBE`; the app never writes `.env`/environment; old generic names/keyring
  entries are not migrated ([settings-contracts.md](settings-contracts.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)).
- `config.example.json` is scalar only (`dbPath`, `logLevel`; default `debug`); missing file is
  fine; unknown keys (`engines.*`, `arbiterProfileId`) are ignored without migration. Only in-app
  writer: `platform/config.WriteLogLevel` (Journal; key-preserving, atomic, `ErrLogLevelLocked`).
- Files in `%APPDATA%\Lily`: `config.json`, `settings.json`, `profiles.json` v1, `lily.log`/
  `lily.log.1` (JSON Lines, 25 MiB, one `.1` backup; fixed path, no env var/key), `lily.db`.
  `.env.example` shows derived names and planned integration names;
  `integration.example.json` is the placeholder for untracked `local/integration.json`.

## Startup and shutdown

1. **Entry.** `cmd/lily/main.go` uses `signal.NotifyContext(SIGINT, SIGTERM)` → `bootstrap.Run(ctx)`;
   `Run` returns `nil` when `ctx` is already canceled before startup (re-checked before Wails
   starts); `main` treats errors wrapping `context.Canceled` as clean exit, others exit non-zero.
2. **Config, secrets, logging.** `config.Load()`; `platform/secrets.NewStore(EnvFilePath(),
   keyring.New(), os.LookupEnv)` adapted for engines (`engineSecretResolver`) and settings
   (`secretStoreAdapter`); `platform/secrets` imports no contexts/engines. `logging.New(level)` gives
   stderr text + shared live level; `config.LogFilePath()` + `logging.NewWithFile` adds a JSON Lines
   sink on the same level ([journal.md](journal.md)). Path error → warning
   `bootstrap: resolve log file path`; open error → warning `bootstrap: open log file, using stderr
   only` (stderr-only); on success `slog.SetDefault(fileLogger)`. The deferred close runs after the
   shutdown defer (LIFO); close errors warn and restore stderr.
3. **Storage and settings.** `sqlite.Open(ctx, cfg.DBPath)` then `db.Migrate(ctx)` before registries;
   idempotent `shutdown` (`sync.Once`) deferred right after `Open` (error paths and `OnShutdown`
   share one order). Then repositories, `usageapp.NewService`, event-spool `Clear` once (2 s timeout,
   failure warning) before any voice service. `settings/app.New` over file stores, `engineCatalog`,
   `secretStoreAdapter`; `settingsSvc.Load(ctx)` after DB open, before services (clears missing
   profile refs with warnings, best-effort saves).
4. **Registries and services.** Four registries (LLM/STT/TTS/Decision: `openai`, `openai`,
   `openai`/`omnivoice`, `decisions`) are built in `Run` in every compilation, registered explicitly (no `init()`); profiles resolve on every `Build`
   ([engines.md](engines.md)). `newUsageAdapter` implements both recorder ports (profile → model +
   `engines.Pricing` snapshot; missing profile/parse error → unpriced with log;
   [statistics.md](statistics.md)). `conversation/app.NewService` (repository, model factory,
   `settingsProfileProvider`, `newToolExecutor(nil)` executor, logger,
   usage/reply-preference options) receives the `conversation/ports.ToolExecutor[ReplyEvent]`
   bridge built once per service in `internal/bootstrap/tools.go`; `toolExecutorAdapter` wraps
   the standalone `internal/tools` default registry (built-in `create_conversation` + custom
   overlay; not per turn) ([ADR-0006 app tools](../decisions/0006-app-tools.md),
   [ADR-0025 standalone tools](../decisions/0025-standalone-tools.md)). Immediately
   after, before voice/UI,
   `chatSvc.RecoverInterruptedGenerations(ctx)` runs: list failure aborts startup; corrupt or
   unsaveable conversations are skipped with a log. Then `newLilyService` creates the single
   `lily/app.Service[ReplyStream]` over one Lily entity for the application lifetime (the app
   service constructs the `lily/arbiter` interruption scenario over the same entity and delegates
   to it) with bridges: `lilyGenerationAdapter` (`conversation/app.SendUserMessages`),
   `lilyInterruptionSettings` (`settings/app.Get` snapshot), `lilyHistory`
   (`conversation/app.GetConversation`, last 12 messages) and the decision factory
   (`registryFactory[lily/ports.DecisionModel]`). Lily errors abort startup (`bootstrap: lily`).
   `newChatBackend` routes UI chat `SendMessage` through Lily; `newDialogueAdapter` routes voice
   `SendMessages` through Lily and `Messages` directly to conversation; `newLilyInterruption`
   implements `voice/ports.Interruption` over Lily `PrepareInterruption`/`ResolveInterruption`.
   UI settings defaults come from `lily/domain.DefaultDecisionSystemPrompt` and `DefaultRetortPrompt`
   ([ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md)).
5. **Voice wiring (`newVoiceBackend`).** cgo: `sileroonnx.Initialize("")` resolves ONNX Runtime
   (explicit → `LILY_ONNXRUNTIME_PATH` → next to executable) and initializes it once; VAD, `malgo`
   audio/devices and shared STT/TTS factories are created; the decision registry/factory is owned
   by Lily service wiring; `Echo: aecspeexdsp.NewFactory()` enables AEC in cgo builds;
   `AudioDevices: malgo`; voice receives `Conversations: newDialogueAdapter(chatSvc, lilySvc)` and
   `Interruptions: newLilyInterruption(lilySvc)`. Any init failure
   (missing ONNX Runtime, factory/service error) is logged and falls back to
   `unavailableVoiceBackend` (`available=false`; non-empty `SetMicIntent` → `ErrUnavailable`; empty
   Off accepted). `CloseEnvironment` runs on construction failure. Idempotent
   `voiceCloser` stops voice and closes ONNX Runtime only after a successful `Stop` (failed `Stop`
   warns, skips close). Each `VoiceSession` gets a fresh detector
   ([ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md)); the `!cgo` stub returns the same unavailable
   stub.
6. **Desktop mode.** After the pre-start cancellation check (`ctx.Err() != nil` logs
   `bootstrap: shutdown requested before application start`, returns `nil`), Wails starts via
   `application.New` with services, `Assets: lily.Assets`, `Logger: slog.New(slog.DiscardHandler)`,
   `DisableDefaultSignalHandler: true`. Wails' logger is discarded (Debug/Info embed binding
   args/results — user text, Journal polling amplification — plus request noise; accepted
   trade-off: Wails warnings/errors are silent too). Bound `internal/ui` services: Chat,
   Settings, Profiles, Voice, Usage, Journal. `shutdownWatcher` (`bootstrap/shutdown.go`, a
   `ServiceStartup`) forwards cancellation to `App.Quit` once the platform exists (no nil-platform
   race). Journal reader/host/adapter/service are wired before `application.New`; afterwards
   bootstrap creates the main window (`1200×800`, `Lily`) whose closing hook quits the app once
   (`sync.Once`) even while the Journal is open. All events are registered; the Journal adds none.
   `OnShutdown` uses the unified closure; `wailsApp.Run()` blocks. Server/headless is out of scope:
   no server tag.
7. **Shutdown.** Idempotent `shutdown` (`sync.Once`): voice `Stop` (final event drain) →
   `conversation/app.Shutdown` (stops new work, cancels active generations, waits for in-flight
   work) → `db.Close`; separate 5 s timeouts for voice and conversations; errors joined and logged
   as a warning. Runs from `OnShutdown` and the `defer` in `Run` (including early returns).
   `voiceCloser` closes ONNX Runtime only after a successful `Stop`; the log-file closer is deferred
   after the shutdown defer (LIFO), so shutdown warnings precede close.

## Build and native provisioning

| Tag/condition | Includes | Why |
|---|---|---|
| `server` | Not used; server/headless dropped 2026-12-24 | no `server` tag or headless runtime |
| `cgo` | sileroonnx, malgo, speexdsp cgo binding, `bootstrap/voice_cgo.go`; planned discord adapter | **CGO-only contract**: ONNX Runtime, audio, SpeexDSP need CGO |
| `integration` | `internal/bootstrap/*_integration_test.go`; `integration && cgo` for voice pipeline; manual, config `local/integration.json`/`LILY_INTEGRATION_CONFIG` | never in CI; SQLite tests not here ([testing-integration.md](../standards/testing-integration.md)) |

- **Tags and platforms.** `!cgo` stubs (`voice_nocgo.go`, speexdsp `nocgo.go`) only compile for
  unit tests: voice absent, `available=false`, non-empty `SetMicIntent` errors, empty-ID Off
  accepted, canceller `ErrUnavailable`; `CGO_ENABLED=0` is unsupported. `adapters/aec/speexdsp`,
  `internal/audio`, `internal/voice/app` are pure Go; registries/catalog/secret store are built in
  `Run` in every compilation. Windows first; Linux later; macOS not a priority. Wails v3 needs Go
  ≥ 1.26 (`go.mod` 1.27.5); module `github.com/lynvael/Lily`; desktop CGO by default (purego not
  the reference, [ADR-0001 wails v3](../decisions/0001-wails-v3.md)); MinGW-w64 GCC for cgo.
- **Commands.** `go build ./...`; `go test ./...`; `go test -race ./...`; `golangci-lint run`
  (`^build/` excluded); `cd frontend && npm run build` (`tsc && vite build`), `npm run lint`,
  `npm test` (`node --test tests/`); `scripts/build.sh` (Git Bash/MSYS2: always `CGO_ENABLED=1`,
  needs gcc/MinGW, `wails3 task build` → `bin/lily.exe` + `bin/onnxruntime.dll`; `--no-cgo` rejected
  exit 2; `--skip-ort-fetch` warns and continues without DLL — voice unavailable unless provided).
- **Bindings and entries.** `wails3 generate bindings ./...` (`generate:bindings`; also on dev/build)
  writes `frontend/bindings/github.com/lynvael/Lily/internal/ui/...`; overwritten, never hand-edited,
  gitignored, regenerated in CI/build. A frontend build is needed before the first run/UI build;
  Go commands work on a clean clone because `frontend/dist/.gitkeep` satisfies `embed`. Vite builds
  `index.html` and `journal.html` (two entries), both embedded in `frontend/dist`, desktop-only.
  Production without bindings or `VITE_BACKEND=mock` shows `Lily cannot start` (hint: generate
  bindings); `getBackend()` throws before `initBackend()`.
- **Vendored `build/` scaffold.** Taskfiles, icons, packaging, cross Dockerfile; the Windows build
  task copies the provisioned DLL to `bin/` (warning if missing); vendored Taskfile/Dockerfile call
  `go build ./cmd/lily` (root `lily` is a library with `assets.go`) — can be lost on
  `wails3 update build-assets`; `build/ios/app_options_default.go` removed; `build/ios`/
  `build/android` overlay tasks temporarily non-working (known limitation).
- **Native binaries.** Not committed (`.gitignore`); provisioning is manual/CI; packaging ships the
  DLL. Only committed native source: `third_party/speexdsp/` (six upstream `.c` + headers,
  BSD-3-Clause), static via cgo, no prebuilt lib/DLL/build script/Go module. ONNX Runtime **1.31.1**
  (`onnxruntime-win-x64-1.31.1.zip`; 1.32 is incompatible with `onnxruntime_go` v1.38.0). `wails3 task fetch:onnxruntime` →
  `scripts/fetch-onnxruntime.ps1` downloads the pinned zip, verifies SHA-256, extracts only the
  verified DLL into `third_party/onnxruntime/win-x64/` (gitignored, idempotent).
  Resolution: explicit → `LILY_ONNXRUNTIME_PATH` (DLL file) → next to the executable; working dir
  never searched; `ort.SetSharedLibraryPath` gets the file; `ort.InitializeEnvironment` once.
  Packaging (needs the provisioned DLL): NSIS ships/uninstalls it; MSIX
  (`build/windows/Taskfile.yml` + `add-package-file.ps1`) injects via MakeAppx, optional
  `wails3 tool sign` with `CERT_PATH`; cross Dockerfile covers `windows/amd64` (warns
  `arm64`/missing); after a change run `wails3 task setup:docker`.
- **VAD model and assets.** `assets/models/silero_vad.onnx` (v6.3, 2,204,103 bytes, sha256
  `f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31`) is committed; size/checksum
  verified by test and CI. `assets.go` embeds `all:frontend/dist` (`Assets`) and the model
  (`VADModel`), directives at repository root; bootstrap passes `Assets` to
  `application.AssetFileServerFS`; Silero uses `VADModel` as last resort and materializes a
  serialized disk cache when `LILY_VAD_MODEL_PATH` is unset and the repo file is absent;
  `assets_test.go` verifies it without cgo/ONNX.
- **Planned Discord libraries** (not in `go.mod`): `disgo`, `godave/golibdave`, `kazzmir/opus-go`;
  `libdave` per `libdave/release.txt` (godave v0.3.0 — v1.1.0; install scripts later).
- **CI** (`.github/workflows/ci.yml`): one Windows job `windows-cgo` (`Build & test (Windows, cgo)`,
  timeout 30 min) under [ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md): Go from `go.mod`,
  MinGW-w64 GCC (image `C:\mingw64\bin`, MSYS2 fallback, fail loudly without `gcc.exe`), Wails CLI
  v3.1.0, `wails3 generate bindings ./...`, Node 26 frontend `npm ci`/`build`/`lint`/`test`, ONNX
  Runtime `1.31.1` cache + fetch script, then `CGO_ENABLED=1`, `CC=gcc`,
  `LILY_ONNXRUNTIME_PATH=third_party\onnxruntime\win-x64\onnxruntime.dll`: `go build ./...`,
  `go test -race -timeout 10m ./...`, golangci-lint v2.16.0 with cgo. `windows-nocgo` removed; no
  packaging jobs; Linux job returns later; tests — [testing.md](../standards/testing.md).

## Verification and pending gates

CGO-only contract ([ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md)) enforced by `windows-cgo` and
the `assets_test.go` checksum test. Manual real-provider suite awaits local config
([testing-integration.md](../standards/testing-integration.md)); Windows keyring smoke is manual;
hardware gates: [echo-cancellation.md](echo-cancellation.md), [barge-in.md](barge-in.md).

## References

- [ADR-0001 wails v3](../decisions/0001-wails-v3.md), [ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md);
