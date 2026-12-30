# Runtime: configuration, startup and build

Status: Current
Scope: configuration sources, precedence and file locations; startup and shutdown order and
fallbacks; build and CI constraints, native provisioning and Wails bindings. Storage belongs to
[persistence.md](persistence.md); placement to [project-structure.md](project-structure.md);
logging to [journal.md](journal.md); settings validation to
[settings-contracts.md](settings-contracts.md).

## Configuration and environment

| Variable | Purpose | Default |
|---|---|---|
| `LILY_CONFIG` | JSON config path | `<configDir>/config.json` (`%APPDATA%\Lily`) |
| `LILY_ENV_FILE` | `.env` path | `<configDir>/.env` if present, else `./.env`; missing is fine |
| `LILY_DB_PATH` | SQLite path; process env > `.env` > config file `dbPath`; an explicit env or `.env` path whose basename is legacy `lily.db` is rejected | `<configDir>/lily-dialogue.db` |
| `LILY_LOG_LEVEL` | shared `debug`/`info`/`warn`/`error`; `warning` maps to `warn`, unknown to `info`; env or `.env` overrides config and locks the Journal control | `debug` on a fresh install |
| `LILY_ONNXRUNTIME_PATH` | ONNX Runtime DLL file | next to the executable (working directory is not searched); provisioned under `third_party/onnxruntime/win-x64/` |
| `LILY_VAD_MODEL_PATH` | Silero VAD model file | `assets/models/silero_vad.onnx`; when absent, an embedded copy is materialized to a disk cache |
| `LILY_INTEGRATION_CONFIG` | tests only: manual real-provider suite ([ADR-0021](../decisions/0021-real-provider-integration-tests.md)) | walks upward to `local/integration.json`; tests skip when absent |

- Precedence is configuration JSON, then `.env`, then process environment. Other `.env` values
  stay secrets. `LILY_ONNXRUNTIME_PATH`, `LILY_VAD_MODEL_PATH`, `LILY_CONFIG` and `LILY_ENV_FILE`
  are process-environment only.
- Database path policy: the default is `<configDir>/lily-dialogue.db`; an explicit `config.json`
  `dbPath` equal to the legacy default `<configDir>/lily.db` is redirected to the sibling
  `lily-dialogue.db`; other custom config paths are preserved; an explicit process-env or `.env`
  `LILY_DB_PATH` naming `lily.db` anywhere fails closed with the legacy-path error. The legacy
  file is never opened, migrated or modified
  ([persistence.md](persistence.md#database-path-and-legacy-guard)).
- Secrets resolve as process environment, then OS keyring, then `.env`; empty values are absent.
  Engine profiles use derived names `LILY_<TYPE>_<ID>` (`LLM`/`STT`/`TTS`/`DECISION`) and store
  no secret reference. A missing secret becomes an empty secret (no `Authorization`; local
  endpoints work, remote endpoints fail authentication); other errors wrap secret-resolve. The
  app never writes `.env` or environment variables; old generic names and keyring entries are not
  migrated ([settings-contracts.md](settings-contracts.md),
  [ADR-0009](../decisions/0009-profiles-and-secrets.md)).
- `config.example.json` lists the scalar keys (`dbPath`, `logLevel`; default level `debug`);
  `config.json` may additionally carry the optional `mcpServers` section (stdio and Streamable
  HTTP `type: "http"`; schema, limits and the plaintext env/headers exception in
  [settings-contracts.md](settings-contracts.md#mcp-server-configuration)). A missing file or
  missing section is fine; unknown keys such as old engine settings are ignored without
  migration. MCP server definitions are hand-edited and read fresh only on startup and manual
  reload; no environment variable or `.env` key overrides them. The only in-app writer is the
  Journal log-level update: key-preserving, atomic, refused with a locked error when the level is
  environment-controlled, and it preserves `mcpServers` verbatim.
- Files in `%APPDATA%\Lily`: `config.json`, `settings.json` (including the global tool switch,
  MCP switches/trust and instructions), `profiles.json` version 1, `lily.log` and `lily.log.1`
  (JSON Lines, 25 MiB, one backup, fixed path, no environment variable), and `lily-dialogue.db`,
  plus the `workspace/` directory created at startup (0700) as the only root for `read_file` and
  `list_directory`; when creation fails those tools stay unavailable without fallback
  ([ADR-0035](../decisions/0035-native-desktop-tools.md)). The legacy database
  remains untouched and is never opened. `.env.example` shows derived and planned integration
  names; `integration.example.json` is the placeholder for the untracked `local/integration.json`.

## Startup and shutdown

1. **Entry.** The executable handles SIGINT and SIGTERM through a cancellation context into
   bootstrap. Startup returns success when the context is already cancelled before startup
   (re-checked before Wails starts); errors wrapping context cancellation are clean exits, all
   others exit non-zero.
2. **Config, secrets, logging.** Load configuration and build the secret store from the resolved
   `.env` path, OS keyring and process lookup, adapted for engines and settings by the directed
   `enginesecrets` and `settingssecrets` adapters; the platform secret package imports no
   contexts or engines. Logging initializes stderr text and the shared
   live level, then adds a JSON Lines file sink on the same level
   ([journal.md](journal.md)). A path resolution error warns; an open error warns and stays
   stderr-only; on success the file logger becomes the default. The log file closes after the
   runtime shutdown (reverse defer order); close errors warn and restore stderr.
3. **Storage and settings.** SQLite open validates an existing non-empty file read-only before
   any write or journal change, so legacy or incompatible schemas fail first; migrations
   validate the schema before applying the single initial migration, before registries are built.
   One idempotent shutdown is deferred right after open, shared by error paths and normal
   shutdown. Settings load after the database opens, before services: missing profile references
   are cleared with warnings and best-effort saves. The event spool is cleared once with a 2 s
   timeout (failure only warns) before any voice service starts.
4. **Registries, MCP and services.** All four registries are built in every compilation with
   explicit registration, no `init()`; profiles resolve on every build through the directed
   `enginefactory` factories and the `enginecatalog` adapter validates the settings catalog
   ([engines.md](engines.md)). The directed `usage` adapter implements both recorder ports,
   resolving model and pricing snapshot from the profile (a missing profile or parse error is
   logged and the record stays unpriced; [statistics.md](statistics.md)). The composition root
   creates `<configDir>/workspace` (0700) and builds the base tools registry once with the six
   native tools (`internal/nativetools`; native tool names are reserved when naming MCP tools;
   file tools stay unavailable without fallback if workspace creation fails). The MCP supporting
   runtime (`internal/mcp`) is constructed by the composition root from the same `config.json`
   and settings and starts before conversation: startup loads `mcpServers`, reports per-server
   configuration problems without aborting (a file-level parse error already fails scalar config
   loading), and connects only trusted, enabled valid servers asynchronously; untrusted, disabled
   and invalid entries never start. The runtime reads committed neutral tool access and MCP
   preferences read-only; it owns MCP-only server/tool switches, trust and runtime
   reconciliation. The composition root owns the runtime's lifecycle, wires the directed
   `mcptools` MCP source adapter and `mcpui` UI backend adapter, and constructs
   `internal/toolprefs` over settings and the MCP runtime so neutral tool switch saves are
   serialized and reconciled after commit; only bootstrap wiring and those two adapters import
   the runtime ([ADR-0030](../decisions/0030-mcp-supporting-runtime.md),
   [ADR-0035](../decisions/0035-native-desktop-tools.md)). The tool pool (`toolpool.New`)
   combines the base native registry with the MCP source (`mcptools.NewSource`) and a lock-free
   access provider over settings tool access that fails closed before load; `internal/toolpool`
   owns the access snapshot contract, source contract, registry, binding envelope and dispatch
   recheck; conversation receives the tool executor through the directed `toolsexecutor` bridge
   (not per turn; the neutral settings-owned default-on global switch gates all offered tools;
   native tools have no per-tool permissions; [ADR-0025](../decisions/0025-standalone-tools.md),
   [ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md),
   [ADR-0035](../decisions/0035-native-desktop-tools.md)). UI `ToolsService` wraps the
   tool-preferences coordinator; `MCPService` exposes MCP management only, with no global switch
   or legacy setter
   ([ADR-0036](../decisions/0036-neutral-global-tool-access.md),
   [ADR-0037](../decisions/0037-toolpool-package.md)). Immediately after
   conversation, before voice and UI, interrupted reply recovery runs: an error aborts startup;
   unfinished pending or streaming assistant replies are marked failed with their accepted batch
   kept. One Lily service is created for the application lifetime over the single Lily entity,
   constructing the interruption scenario over the same entity and delegating to it, with
   directed `lily` bridges for generation, interruption settings snapshot, recent history (last
   12 raw messages), the decision factory and the ordered instructions snapshot; Lily errors
   abort startup. The `internal/turns` coordinator becomes the single reply reader for text and
   voice; bootstrap attaches the `chatui` UI subscriber and the directed `dialogue` voice
   subscriber and the directed `lily` starter. UI chat sends and cancellation route through it,
   while dialogue history and chat message costs read conversation and usage directly
   ([ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
   [ADR-0031 strict composition root](../decisions/0031-hybrid-composition-boundaries.md)).
   UI settings defaults come from Lily's domain defaults.
5. **Voice wiring.** With CGO, ONNX Runtime resolves (explicit path, then environment variable,
   then next to the executable) and initializes once; VAD, audio devices and shared speech
   factories are created; the decision registry and factory stay owned by Lily; the integrated
   hybrid echo canceller is always enabled. A VAD or ONNX initialization failure logs capture
   unavailable and still constructs voice without VAD: availability false, microphone capture,
   device listing and monitor unavailable, while text replies can still synthesize and play
   through TTS and audio output when wired and Lily voice is enabled. If required output
   dependencies (settings, conversations, interruptions, synthesizers or audio output) are
   missing or construction fails, voice falls back to the unavailable backend in
   `internal/voice/app` (no UI or settings imports): availability false, non-empty microphone
   intent fails as unavailable, empty Off is accepted, and chat keeps working. Environment
   cleanup runs on construction failure. A closer stops voice and closes ONNX Runtime only after a
   successful stop; a failed stop warns and skips the close. Each voice session gets a fresh
   detector. The non-CGO stub returns the same unavailable backend. Voice capability writes go
   through the `internal/voiceprefs` coordinator, which reconciles voice synchronously after a
   successful settings write with the settings lock released and logs reconcile errors only;
   the unavailable backend is a no-op reconciler
   ([ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md),
   [ADR-0031 strict composition root](../decisions/0031-hybrid-composition-boundaries.md)).
6. **Desktop mode.** After the pre-start cancellation check (which logs shutdown requested before
   application start and returns success), Wails starts with the bound services, embedded assets,
   a discarding logger and default signal handling disabled. Wails' logger is discarded on
   purpose: its debug and info records embed binding arguments and results (user text) and
   Journal polling would amplify returned rows into megabytes, besides request noise; the
   accepted trade-off is that Wails warnings and errors are silent too. Bound services are chat,
   settings, profiles, instructions, tools, MCP, voice, usage and Journal. A shutdown watcher forwards
   cancellation to the
   application once the platform exists, avoiding a nil-platform race. Journal reader, host,
   desktop Journal adapter and service are wired before the Wails application is created, and
   the `internal/desktop/events` emitter is created before Wails and attached once the
   application exists; afterwards bootstrap creates the main window (1200×800, titled Lily)
   whose closing hook quits the app once even while the Journal is open. All events are
   registered; the Journal adds none. Shutdown uses the unified closure, and the Wails run call
   blocks until exit. Server and headless mode are out of scope; there is no server build tag.
7. **Shutdown.** One idempotent closure stops voice (final event drain), then stops conversation
   work (refusing new work, cancelling active generations, waiting for in-flight work), then
   closes MCP sessions (cancelling connections, bounded timeout), then closes the database. Voice,
   conversation and MCP each get separate 5 s timeouts; errors are joined and logged as a
   warning. The closure runs from the Wails shutdown hook and from the deferred
   return path, including early returns. ONNX Runtime closes only after a successful voice stop;
   the log-file closer is deferred after the shutdown defer (reverse order), so shutdown warnings
   precede the close.

## Build and native provisioning

| Tag or condition | Includes | Why |
|---|---|---|
| `server` | not used; server/headless mode dropped 2026-12-24 | no server tag or headless runtime |
| `cgo` | Silero ONNX, malgo, SpeexDSP cgo binding, desktop voice wiring; planned Discord adapter | CGO-only contract: ONNX Runtime, audio and SpeexDSP need CGO |
| `integration` | manual real-provider tests; `integration` with `cgo` for the voice pipeline; config `local/integration.json` or `LILY_INTEGRATION_CONFIG` | never in CI; SQLite tests are not here ([testing-integration.md](../standards/testing-integration.md)) |

- **Platforms and stubs.** Non-CGO stubs compile only for unit tests: voice is absent,
  availability false, non-empty microphone intent errors, empty-ID Off is accepted, cancellation
  reports unavailable. Native tools compile on all platforms: Windows uses Win32 clipboard and
  allowlisted launcher calls with a system probe; non-Windows returns unavailable clipboard and
  launcher and a minimal system probe. `CGO_ENABLED=0` is unsupported. Windows is first, Linux
  later, macOS not a priority. Wails v3 needs Go ≥ 1.26 (module declares 1.27.5); the module path
  is `github.com/lynvael/Lily`. Desktop is CGO by default; purego is not the reference
  ([ADR-0001 wails v3](../decisions/0001-wails-v3.md)). CGO uses MinGW-w64 GCC.
- **Commands.** `go build ./...`, `go test ./...`, `go test -race ./...`, `golangci-lint run`
  (`build/` excluded; `.golangci.yml` enables `unparam` and `modernize` alongside the standard
  and additional checks, so unused parameters and non-modern Go idioms fail lint); in `frontend`:
  `npm run build` (type-check and Vite build), `npm run lint`
  and `npm test` (pure Node tests). The build script (Git Bash or MSYS2) always sets
  `CGO_ENABLED=1`, needs GCC/MinGW and runs the Wails task build to produce `bin/lily.exe` and
  `bin/onnxruntime.dll`; it rejects `--no-cgo` with exit 2, and `--skip-ort-fetch` warns and
  continues without the DLL (voice unavailable unless provided separately).
- **Bindings and entries.** Wails bindings are generated into `frontend/bindings/...`, are
  overwritten, never hand-edited, gitignored and regenerated in CI and by dev/build. A frontend
  build is needed before the first run or UI build; Go commands work on a clean clone because a
  kept placeholder in `frontend/dist` satisfies embedding. Vite builds two HTML entries,
  `index.html` and `journal.html`, both embedded and desktop-only. A production build without
  bindings or the mock shows the "Lily cannot start" screen with a hint to generate bindings;
  backend access throws before backend initialization.
- **Vendored build scaffold.** Taskfiles, icons, packaging and the cross Dockerfile are vendored;
  the Windows build task copies the provisioned DLL to `bin/` (warning if missing). Vendored
  Taskfile and Dockerfile invoke `go build ./cmd/lily` because the root package is a library with
  the embed directives; this can be lost on a Wails build-asset update and must be rechecked. iOS
  app options were removed; iOS and Android overlay tasks are temporarily non-working (known
  limitation).
- **Native binaries.** Native binaries are not committed (gitignored); provisioning is manual or
  in CI, and packaging ships the DLL. The only committed native source is `third_party/speexdsp/`:
  six upstream C files plus headers under BSD-3-Clause, built statically through cgo with no
  prebuilt library, DLL, build script or Go module. ONNX Runtime is pinned to **1.31.1** (1.32 is
  incompatible with the Go binding). The ONNX Runtime fetch task downloads the pinned zip,
  verifies its SHA-256 and extracts only the verified DLL into gitignored
  `third_party/onnxruntime/win-x64/` (idempotent). Resolution is explicit path, then the
  environment variable (DLL file), then next to the executable; the working directory is never
  searched; the shared library path is set to the file and the environment initializes once.
  Packaging needs the provisioned DLL: NSIS ships and uninstalls it; MSIX injects it past MakeAppx
  with the optional `wails3 tool sign` using `CERT_PATH`; the cross Dockerfile covers
  `windows/amd64` and warns on `arm64` or missing DLL; after a scaffold change, `wails3 task
  setup:docker` must be rerun.
- **VAD model and assets.** `assets/models/silero_vad.onnx` version 6.3, 2,204,103 bytes, SHA-256
  `f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31` is committed; its size and
  checksum are verified by test and CI without CGO or ONNX. The root package embeds the frontend
  distribution and the model, because embed directives must live at the repository root.
  Silero uses the embedded model as last resort and materializes a serialized disk cache when the
  environment path is unset and the repository file is absent.
- **Planned Discord libraries** (not in the module): `disgo`, `godave/golibdave`,
  `kazzmir/opus-go`; `libdave` per its release notes matching the godave range v0.3.0 to v1.1.0;
  install scripts come later.
- **CI.** One Windows job, `windows-cgo` (timeout 30 min), follows the CGO-only contract
  ([ADR-0005](../decisions/0005-cgo-audio-build.md)): Go from the module, MinGW-w64 GCC with MSYS2
  fallback and a loud failure without GCC, Wails CLI v3.1.0, generated bindings, Node 26 frontend
  install/build/lint/test, cached ONNX Runtime 1.31.1 with the fetch script, then with
  `CGO_ENABLED=1`, `CC=gcc` and the ONNX Runtime DLL path: `go build ./...`,
  `go test -race -timeout 10m ./...` and golangci-lint with CGO. The no-CGO Windows job was
  removed; there are no packaging jobs; a Linux job returns later. Test levels belong to
  [testing.md](../standards/testing.md).

## Verification and pending gates

The CGO-only contract is enforced by the Windows CI job and by the asset checksum check.
Automated build, test, race and lint checks run in CI; native desktop packaging, real providers,
audio hardware and a user database remain unverified. The manual real-provider suite awaits local
configuration ([testing-integration.md](../standards/testing-integration.md)); the Windows
keyring smoke test is manual; hardware gates belong to [echo-cancellation.md](echo-cancellation.md)
and [barge-in.md](barge-in.md). MCP runtime startup/reload/shutdown and transport behavior are
covered by automated runtime and bootstrap tests with local HTTP and helper-process servers;
native tool bounds, workspace containment, the tool pool access gate, source/name rules and
dispatch revocation, tool-preferences save/reconcile serialization, MCP read-only
access/runtime reconcile and ToolsService committed bool are covered with fake platform
side effects; real Windows clipboard, allowlisted launch and system
probe behavior, real third-party MCP servers and native desktop smoke remain pending
([settings-contracts.md](settings-contracts.md#verification-and-pending-gates),
[conversation-contracts.md](conversation-contracts.md#verification-and-pending-gates)). Related
pending verification: [persistence.md](persistence.md#verification-and-pending-gates).

## References

- [ADR-0001 wails v3](../decisions/0001-wails-v3.md),
  [ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0029 MCP tools and system instructions](../decisions/0029-mcp-tools-and-system-instructions.md),
  [ADR-0030 MCP supporting runtime](../decisions/0030-mcp-supporting-runtime.md),
  [ADR-0031 strict composition root](../decisions/0031-hybrid-composition-boundaries.md),
  [ADR-0035 native desktop tools](../decisions/0035-native-desktop-tools.md),
  [ADR-0036 neutral global tool access](../decisions/0036-neutral-global-tool-access.md),
  [ADR-0037 tool pool package](../decisions/0037-toolpool-package.md)
- [project-structure.md](project-structure.md), [persistence.md](persistence.md),
  [journal.md](journal.md), [settings-contracts.md](settings-contracts.md),
  [engines.md](engines.md)
