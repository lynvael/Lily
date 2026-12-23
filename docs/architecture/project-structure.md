# Project Structure

Status: implemented (desktop slice + voice pipeline); up to date (agreed 2026-12-23)
Date: 2026-12-23

The tree below is the actual layout of the Go backend and frontend. Dependency rules between packages — in [contexts.md](contexts.md); here only the physical structure, build entry points and boundaries. DB schema, indexes and migrations — in [persistence.md](persistence.md); frontend stack — in [frontend.md](../standards/frontend.md).

```
Lily/
├── assets.go                       # package lily; //go:embed all:frontend/dist (Assets) + assets/models/silero_vad.onnx (VADModel, materialized to disk for ORT)
├── assets_test.go                  # no build tag: embedded + committed VAD model size/sha256, runs in every CI job
├── cmd/
│   └── lily/
│       └── main.go                 # entry point: signal ctx → bootstrap.Run
├── internal/
│   ├── bootstrap/
│   │   ├── app.go                  # composition root (desktop; server mode — planned): startup/recovery, services, Wails app, events, unified shutdown
│   │   ├── dialogue.go             # adapter conversation/app.Service → voice/ports.Dialogue (ID parse, event/error mapping)
│   │   ├── voice.go                # shared voice wiring: STT/TTS registries, factories, settings adapters, unavailable backend
│   │   ├── voice_cgo.go            # //go:build cgo: ONNX Runtime init/close, sileroonnx factory, malgo, optional arbiter, Service + closer
│   │   └── voice_nocgo.go          # //go:build !cgo: unavailable voice backend stub (available=false)
│   ├── conversation/
│   │   ├── domain/                 # Conversation, Message, VO, events, errors
│   │   ├── app/                    # use cases, ReplyStream (stream.go), recovery.go (startup recovery), app tool loop + built-in create_conversation
│   │   └── ports/                  # ChatModel, ChatModelFactory, ConversationRepository, ProfileProvider (tool calls)
│   ├── settings/
│   │   ├── domain/                 # Settings (model profile, stt/tts profiles, playbackVolume, ttsVoice, bargeIn), events, defaults
│   │   ├── app/                    # loading/saving settings, validation, default_model.go (DefaultModelPatch / partial merge); value-copy updates committed after Save
│   │   └── ports/                  # SettingsStore
│   ├── engines/                    # generic Registry[T], Descriptor, Capabilities, Profile, errors
│   ├── platform/
│   │   ├── config/                 # koanf: JSON config + .env + env (see "Configuration and environment")
│   │   ├── secrets/                # SecretResolver: env/.env (future — OS keyring)
│   │   └── logging/                # log/slog setup
│   ├── ui/                         # chat_service.go, settings_service.go, voice_service.go, dto.go (thin presentation; VoiceEventSink)
│   ├── voice/
│   │   ├── domain/                 # VoiceSession state machine (mic/barge-in states, events, VOs, errors)
│   │   ├── app/                    # Service event loop + EventSink, event_codec.go (spool JSON envelope), segmenter.go, sentence.go, turn.go, bargein.go
│   │   └── ports/                  # dialogue.go (Dialogue port), spool.go (EventSpool), VAD factory, audio I/O (PlaybackInfo), STT/TTS + factories, arbiter, active profiles/preferences
│   ├── integrations/               # planned: domain/, app/, ports/ (Discord; OpenCode future tool) — not created
│   └── audio/                      # pure Go: downmix, resampling, framing, WAV encode/decode, ToPlayback
├── adapters/
│   ├── llm/openai/                 # ChatModel: OpenAI-compatible Chat Completions (SSE, tool calls)
│   ├── persistence/sqlite/         # db.go, migrations.go, migrations/00001_init.sql + 00002_voice_event_spool.sql, conversation_repository.go, event_spool.go (binding_repository planned)
│   ├── settings/file/              # SettingsStore: JSON file, atomic write
│   ├── stt/openai/                 # Transcriber (/audio/transcriptions, WAV 16k mono, json, language/prompt)
│   ├── tts/openai/                 # Synthesizer (/audio/speech, WAV, voice/instructions/speed)
│   ├── tts/omnivoice/              # Synthesizer (POST {endpoint}/v1/audio/speech, wav only)
│   ├── vad/sileroonnx/             # VoiceActivityDetectorFactory on onnxruntime_go (cgo; detector.go, model.go, onnxenv.go, doc.go, testdata/)
│   ├── arbiter/llm/                # InterruptionArbiter over the LLM profile (optional System 1 model), JSON decision
│   ├── audio/malgo/                # AudioInput/AudioOutput on gen2brain/malgo (cgo, shared mode; negotiated playback Info; adapter.go, queue.go, doc.go)
│   └── integrations/               # planned, not created: opencode/ (future app tool), discord/ (disgo voice/DAVE)
├── frontend/
│   ├── src/
│   │   ├── app/                    # App.tsx, AppSidebar.tsx, main.tsx (awaits initBackend, "Lily cannot start" error screen)
│   │   ├── features/chat/          # chat, streaming replies, generation cancellation, useReplyEvents.ts
│   │   ├── features/settings/      # default model, sampling, prompt, voice and speech card
│   │   ├── features/voice/         # MicButton.tsx, VoiceIndicator.tsx, useVoiceEvents.ts
│   │   ├── components/             # common/, ui/ (shadcn)
│   │   ├── stores/                 # Zustand: chatStore, settingsStore, voiceStore, uiStore
│   │   ├── lib/                    # backend.ts (initBackend/getBackend, lazy mock), wailsBackend.ts, mockBackend.ts, utils.ts
│   │   └── styles/                 # Tailwind (globals.css)
│   ├── bindings/                   # generated by wails3; .gitignore; do not edit manually (chatservice.js, settingsservice.js, voiceservice.js, models.js, events/index.js)
│   ├── dist/                       # vite build; .gitkeep — placeholder for embed (dist/* is ignored)
│   ├── eslint.config.js            # ESLint 10 flat config (@eslint/js, typescript-eslint, react-hooks, react-refresh, globals)
│   ├── index.html
│   ├── package.json / package-lock.json / vite.config.ts / tsconfig.json / components.json
│   └── public/                     # Vite static assets
├── build/                          # Wails scaffold (Taskfile, icons, packaging: NSIS, MSIX + msix/add-package-file.ps1, Dockerfile.cross); build/ios/app_options_default.go removed
├── scripts/
│   ├── build.sh                    # desktop build (Git Bash/MSYS2): wails3 task build -> bin/lily.exe + bin/onnxruntime.dll; flags --no-cgo, --skip-ort-fetch
│   └── fetch-onnxruntime.ps1       # downloads pinned onnxruntime-win-x64-1.31.1.zip (sha256), extracts only onnxruntime.dll
├── third_party/                    # native binaries, gitignored (not committed)
│   └── onnxruntime/win-x64/        # onnxruntime.dll fetched by `wails3 task fetch:onnxruntime` (provisioned; not committed)
├── assets/models/                  # committed: silero_vad.onnx (v6.3, 2,204,103 bytes, sha256 f6f4407b...e09b31) + checksum test/CI
├── config.example.json             # config example: engines.{llm,stt,tts} profiles, dbPath, logLevel, arbiterProfileId
├── .env.example                    # secrets/environment variables template (real .env gitignored)
├── docs/                           # this document package
├── go.mod / go.sum                 # module github.com/lynvael/Lily
├── Taskfile.yml                    # Wails tasks; fetch:onnxruntime provisions onnxruntime.dll (Windows)
├── .github/workflows/ci.yml        # CI: two Windows jobs — windows-nocgo (CGO_ENABLED=0) and windows-cgo (CGO_ENABLED=1) (ADR-0005)
├── .golangci.yml                   # linter; excludes ^build/ (vendored Wails scaffold)
├── .gitignore                      # ignore rules (.env, dist/*, bindings/, /build/bin/, etc.)
├── .gitattributes                  # git attributes
└── .editorconfig                   # editor settings
```

Implemented: Go — `conversation` (domain/app/ports, app tools, startup recovery), `settings` (partial default-model patch in `settings/app`), the `engines` registry, `platform` (config/secrets/logging), `audio`, `voice` (domain/app/ports, `Dialogue` and `EventSpool` ports), `ui` (`ChatService`, `SettingsService`, `VoiceService`, `VoiceEventSink`), adapters `llm/openai`, `persistence/sqlite` (`ConversationRepository`, `EventSpool`), `settings/file`, `stt/openai`, `tts/openai`, `tts/omnivoice`, `vad/sileroonnx`, `audio/malgo`, `arbiter/llm`; frontend — chat, settings (auto-save + voice section), voice controls, backend selection without mock in production (React/TS). Planned: `integrations` packages/adapters (Discord; OpenCode as a future app tool/subagent), `ChannelBindingRepository`, `features/integrations`, `IntegrationService` and server mode. `docs/README.md` — documentation index.

Root elements:
- `assets.go` — `package lily` with `//go:embed all:frontend/dist` (`Assets`) and `//go:embed assets/models/silero_vad.onnx` (`VADModel`); the directives must be located at the repository root, since Go does not allow `embed` from parent directories. In `bootstrap`, the embedded `lily.Assets` is passed to `application.AssetFileServerFS`; the Silero adapter reads `lily.VADModel` as the last-resort model source (materialized to a disk cache). `assets_test.go` verifies the embedded and committed model size/sha256 without cgo or ONNX Runtime (runs in both CI jobs).
- `config.example.json` — config example (schema and variables — in the "Configuration and environment" section); `.env.example` — secrets/variables template, the real `.env` is gitignored.
- `frontend/dist/.gitkeep` — placeholder for Go embed: `.gitignore` ignores `frontend/dist/*` except `.gitkeep`, so a clean clone builds; `vite build` recreates `dist` (the placeholder does not get in the way).
- `build/` — vendored Wails scaffold (Taskfiles, icons, NSIS/MSIX packaging, cross-compile Dockerfile); Windows build task copies the provisioned `onnxruntime.dll` to `bin/`; `build/ios/app_options_default.go` is removed (the unused file broke `go build ./...`), `.golangci.yml` excludes the `^build/` path from linting and formatting.
  - Vendored Taskfile/Dockerfile in `build/` call `go build` with the `./cmd/lily` package (entry point; the root `lily` package is a library with `assets.go`); this can be lost when updating the scaffold (`wails3 update build-assets`) — check after updating.
  - `build/ios` and `build/android` — overlay tasks still expecting `main` at the root, and temporarily non-working (Windows-first; mobile platforms are not used) — a known limitation.

## Composition root

The only place where all layers meet is `internal/bootstrap` + `cmd/lily/main.go`. Actual initialization and closing order:

1. `main.go` creates a signal context (SIGINT/SIGTERM) and calls `bootstrap.Run(ctx)`; flag parsing and explicit mode selection are planned (server mode is planned).
2. `platform/config.Load()` reads the JSON config and env overrides, then `platform/secrets.New(config.EnvFilePath())` creates a `SecretResolver` over env/`.env` (see "Configuration and environment"); logging is configured from `cfg.LogLevel`.
3. `adapters/persistence/sqlite.Open(ctx, cfg.DBPath)` opens SQLite **before** any registries/factories, then `db.Migrate(ctx)` applies embedded migrations (schema — [persistence.md](persistence.md)). A unified `shutdown` closure (idempotent via `sync.Once`) is installed with a `defer` right after `Open`, so error paths and `OnShutdown` use the same order. After migrations: `sqlite.NewConversationRepository(db)`; `prepareVoiceEventSpool` creates `sqlite.NewEventSpool(db)` and calls `Clear` once with a 2 s timeout (failure logged as a warning) — the spool is cleared before any voice service exists.
4. The LLM registry is created (`engines.NewRegistry[ports.ChatModel](engines.EngineLLM)`) and the `openai` adapter is registered — explicit `Register` only, no `init()`; `buildDeps` (HTTP client, logger, resolver) and `registryChatFactory` over the registry/profiles are created without building instances at startup. The STT registry (`openai` STT) and TTS registry (`openai` TTS, `omnivoice`) are created later by the cgo voice wiring (`newSTTRegistry`/`newTTSRegistry` in `bootstrap/voice.go`, called from `voice_cgo.go`). `adapters/settings/file` is created (`settings.json` in the config directory).
5. `settings/app` is assembled (settings source with `ProfileLookup` from config); `conversation/app.NewService` receives `ConversationRepository`, `ChatModelFactory` (`registryChatFactory`), `ProfileProvider` (`settingsProfileProvider` over `settings/app`) and logger. `conversation/app.NewService` itself creates the single `ToolRegistry` (built-in `create_conversation` + `WithTools` overlay, [ADR-0006](../decisions/0006-app-tools.md)); the registry is not per-turn and is not assembled in bootstrap. Immediately after service creation (after migrations, before voice/UI) `chatSvc.RecoverInterruptedGenerations(ctx)` runs: a list failure aborts startup; corrupt/unsaveable conversations are logged and skipped.
6. Voice wiring (`newVoiceBackend`): with `cgo` (`voice_cgo.go`) `sileroonnx.Initialize("")` resolves the ONNX Runtime library path (explicit path → `LILY_ONNXRUNTIME_PATH` → `onnxruntime.dll` next to the executable; the working directory is not searched) and calls `ort.SetSharedLibraryPath` + `ort.InitializeEnvironment` once; then `sileroonnx.NewFactory()` (`VoiceActivityDetectorFactory`), the STT/TTS registries and `malgo.New()` (`AudioInput`/`AudioOutput`) are created. Any initialization failure (ONNX Runtime missing, factory/registry error, service construction error) is logged and falls back to `unavailableVoiceBackend` (`available=false`, `EnableMic` returns `ErrUnavailable`) so chat keeps working; `CloseEnvironment` is called on construction failures. The `voiceCloser` (idempotent, `sync.Once`) stops the voice service and closes the ONNX Runtime environment only after a successful `Stop` (on a failed `Stop` it logs a warning and skips `CloseEnvironment`). Every `VoiceSession` gets a fresh detector from the factory (no shared singleton; [ADR-0005](../decisions/0005-cgo-audio-build.md)). Without `cgo` (`voice_nocgo.go`) `newVoiceBackend` returns the same unavailable stub. Discord/OpenCode integrations are planned.
   `voice/app.Service` receives `Conversations: &dialogueAdapter{service: chatSvc}` (implements `voice/ports.Dialogue`: `SendMessage`, `RecordAssistantMessage`, `Messages`; `EnableMic(conversationID)` checks existence via `Messages(id, 0)`; `DialogueConversationCreated` switches the session target to the new `conversationId`), `Profiles`/`Preferences` (`settingsAudioProfiles` over `settings/app`), `TranscriberFactory`/`SynthesizerFactory` over the registries, `VoiceActivityDetectorFactory`, `AudioInput`/`AudioOutput`, `Spool` (`voiceSpool`), and options `WithLogger`, `WithEventSink(ui.NewVoiceEventSink(emitter))`, and — only when `arbiterProfileId` is non-empty — `adapters/arbiter/llm` `InterruptionArbiter` built through the same LLM registry/factory; an arbiter construction error logs `voice: arbiter disabled` and continues without an arbiter; empty `arbiterProfileId` → no arbiter (immediate yield; [ADR-0007](../decisions/0007-barge-in-arbiter.md)). At construction `voice/app.Service` reads the initial playback volume through `AudioPreferences.PlaybackVolume` (the unavailable stub gets it via `readPlaybackVolume` from `settings/app`). External dependencies are passed through ports; for tests, substitution with fakes (including storage) is possible here as well.
7. Mode:
   - **desktop** (implemented): a Wails application is created (`application.New(application.Options{Services: ..., Assets: ...})`), bound services from `internal/ui` (`ChatService`, `SettingsService`, `VoiceService`) wrap the app services and all event types are registered (`registerEvents`): `reply.delta/done/failed/cancelled`, `conversation.created`, `voice.state`, `voice.transcript`, `voice.interruption`; the window is created in bootstrap. `OnShutdown` calls the same unified `shutdown` closure.
   - **server** (planned, not implemented): Wails server build (`go build -tags server`) or a headless runner; local audio adapters are not registered (build tag `!cgo`/`server`), microphone voice input is unavailable (`VoiceStatus.available=false`; `VoiceService.EnableMic` returns an error); planned Discord voice would use the integration's network transport (needs `cgo` + `libdave`).
8. Closing: one idempotent `shutdown` (`sync.Once`) runs **voice `Stop`** (final event drain) → **`conversation/app.Shutdown`** (stops new operations, cancels active generations, waits for in-flight work) → **`db.Close()`**, with separate 5 s timeouts for voice and conversations; errors are joined and logged as a warning. It runs from `OnShutdown` and from the `defer` in `Run` (including early error returns); `voiceCloser` closes ONNX Runtime only after a successful `Stop`.

`internal/ui` contains no business logic: bound service methods accept primitives/DTOs, call app services and translate `ReplyStream`/events to the frontend via Wails events. Actual shape (reference):

```go
type ChatBackend interface { /* conversation/app methods */ }

type ChatService struct {
    chat    ChatBackend
    emitter EventEmitter
}

func (s *ChatService) SendMessage(conversationID string, text string) (string, error) { /* ... */ }
```

## Configuration and environment

Configuration data is looked up as follows (`internal/platform/config`, `internal/platform/secrets`, `internal/bootstrap`):

| Variable | Purpose | Default value |
|---|---|---|
| `LILY_CONFIG` | path to the JSON config | Windows: `%APPDATA%\Lily\config.json` (`os.UserConfigDir()/Lily/config.json`); Linux later |
| `LILY_ENV_FILE` | path to `.env` | `<configDir>/.env` if it exists, otherwise `./.env`; a missing file is acceptable |
| `LILY_DB_PATH` | path to SQLite | `<configDir>/lily.db` (`%APPDATA%\Lily\lily.db` on Windows) |
| `LILY_LOG_LEVEL` | `log/slog` level: `debug`/`info`/`warn`/`error` (unknown value → `info`) | `info` |
| `LILY_ONNXRUNTIME_PATH` | path to the ONNX Runtime shared library **file** (`onnxruntime.dll`) | `onnxruntime.dll` next to the binary (application directory); the working directory is never searched; dev/provisioned file — `third_party/onnxruntime/win-x64/onnxruntime.dll` (fetched by `wails3 task fetch:onnxruntime`; the Windows build task copies it to `bin/onnxruntime.dll`) |
| `LILY_VAD_MODEL_PATH` | path to the Silero VAD model file | `assets/models/silero_vad.onnx`; if absent, the embedded copy is materialized to a disk cache file |

- **Priority**: JSON config < `.env` < process environment variables. `config.Load()` connects `.env` (path from `EnvFilePath`) between JSON and env; from `.env`/env, `config` maps `LILY_DB_PATH` and `LILY_LOG_LEVEL` (`transformEnvKey`); the remaining `.env` variables are available as secrets. `LILY_ONNXRUNTIME_PATH` and `LILY_VAD_MODEL_PATH` are not part of `Config`: they are read directly from the **process environment** (`os.Getenv`) by the Silero adapter (the `.env` file values are not exported to the process environment), and `LILY_CONFIG`/`LILY_ENV_FILE` are read directly from the process environment as well. `SecretResolver` reads `.env` (the same `EnvFilePath`) and gives precedence to process environment variables over the file; an unknown/empty `secret_ref` is an error.
- **`config.example.json`**: `engines.llm` / `engines.stt` / `engines.tts` — arrays of profiles (`id`, `engine`, `type`, `endpoint`, `model`, `secret_ref`, `params`); `dbPath`, `logLevel`, `arbiterProfileId` — scalar fields. Empty `dbPath` → default path. On load, the following are validated: non-empty `id` and `engine`, `type` matching the section, `id` uniqueness within the section, and a non-empty `arbiterProfileId` must reference an existing `engines.llm[]` profile (empty = no arbiter; unknown id → config error); a missing config file is not an error (empty profiles, default paths). The example contains one LLM profile `openai-main` (`engine: "openai"`, `secret_ref: "OPENAI_API_KEY"`), an STT profile `openai-stt` (`endpoint` with `/v1`, `model`, `params.language`), TTS profiles `omnivoice-local` (`endpoint` without `/v1`, `params.instructions/language/voice/response_format`) and `openai-tts` (`params.voice`), and an empty `arbiterProfileId`. The example profiles are documented in [engines.md](engines.md).
- **`.env.example`** (repository; real `.env` in `.gitignore`): examples of secret names `OPENAI_API_KEY`, `OPENCODE_PASSWORD`, `DISCORD_BOT_TOKEN`; the profile stores only the name (`secret_ref`), not the value. `LILY_DB_PATH`/`LILY_LOG_LEVEL` can also be set via `.env`/env (see priority above); `LILY_ONNXRUNTIME_PATH`/`LILY_VAD_MODEL_PATH` must be set in the process environment.
- **`settings.json`**: application settings (`Settings` — model profile, selected STT/TTS profiles, `playbackVolume` [0,1] default `1.0`, `ttsVoice` default `""`, `bargeIn` default `false`) are written by `adapters/settings/file` to `configDir` (`%APPDATA%\Lily\settings.json`) separately from `config.json`; if the file is absent, default values are returned.
- **SQLite**: the `lily.db` file is opened in bootstrap before registries/services; goose migrations (including `00002_voice_event_spool.sql`) are applied at startup, then the event spool is cleared, then `RecoverInterruptedGenerations` runs before voice/UI; path and PRAGMA — [persistence.md](persistence.md).

## Wails bindings and frontend

- Stack: **TypeScript + React**, state — **Zustand**, components — **shadcn/ui**, styles — **Tailwind CSS**, lint — **ESLint 10 flat config** (`frontend/eslint.config.js`); versions, `frontend/` structure and rules — [frontend.md](../standards/frontend.md). Scaffold — `wails3 init -t react`.
- Bound services live in `internal/ui`; Wails generates modules under `frontend/bindings/github.com/lynvael/Lily/internal/ui/...` with the `wails3 generate bindings` command (also automatically on `wails3 dev` / `wails3 build`): `chatservice.js`, `settingsservice.js`, `voiceservice.js`, `models.js`, `events/index.js`. Generated files are overwritten on every generation: not edited by hand; not committed to git (added to `.gitignore`) and generated in CI/build.
- Backend selection: `initBackend()` in `frontend/src/lib/backend.ts` (memoized) runs in `main.tsx` before rendering; the mock is a dynamic `import("./mockBackend")` only when `import.meta.env.DEV || VITE_BACKEND === "mock"` (a separate lazy chunk, absent from the production bundle). Production without bindings and without `VITE_BACKEND=mock` shows the `Lily cannot start` screen with the hint to run `wails3 generate bindings`; `getBackend()` throws before initialization. See [frontend.md](../standards/frontend.md).
- `frontend/dist` is embedded into the binary via `embed.FS` in desktop mode (`application.AssetFileServerFS(assets)`); in the planned server mode the same assets would be served by the Wails server build.
- Contract with the backend (implemented): generated bindings + Wails events `reply.delta`/`reply.done`/`reply.failed`/`reply.cancelled` (text and voice turns), `conversation.created`, `voice.state`, `voice.transcript`, `voice.interruption`; `SettingsService` exposes `playbackVolume`/`ttsVoice`/`bargeIn`, the profile lists `sttProfiles`/`ttsProfiles` and immediate update methods (mapping `UpdateDefaultModel` DTO to `settings/app.DefaultModelPatch`), and the UI auto-saves debounced by 300 ms (no Save button); `VoiceService` wraps `voice/app.Service`: `EnableMic(conversationID)`, `DisableMic()`, `GetVoiceStatus() VoiceStatus` (`state`, `available`, `micEnabled`, `volume`), `SetVolume(v)`; `voice.state {state, sessionId, conversationId, micEnabled, error?}`, `voice.transcript {conversationId, text}`, `voice.interruption {sessionId, conversationId, decision, transcript, emotion?, style?, retort?}`; `conversation.created {conversationId, title}` comes from the `create_conversation` app tool and from voice (`VoiceConversationCreated` → the same event; [ADR-0006](../decisions/0006-app-tools.md), [ADR-0007](../decisions/0007-barge-in-arbiter.md)). The event format is defined by `internal/ui`. Business logic, data and secrets — only in Go; the frontend — presentation and local UI state.

## Build tags and platforms

| Tag/condition | What it includes | Why |
|---|---|---|
| `server` (Wails) | Planned: Wails server build; no native window | headless deployment, future Discord bot |
| `cgo` | `adapters/vad/sileroonnx`, `adapters/audio/malgo`, `internal/bootstrap/voice_cgo.go` (voice wiring); planned: `adapters/integrations/discord` (golibdave/libdave) | ONNX Runtime and local audio require CGO; without cgo (`voice_nocgo.go`) these parts are absent and `VoiceStatus.available=false`, `VoiceService.EnableMic` returns an error |
| `integration` (tests) | Planned: integration tests with testcontainers (no such tests/files exist yet) | not run in regular `go test ./...`; SQLite tests do not belong here |

The target OS is currently **Windows** (desktop and server, where server is planned); Linux — later, when it matures; macOS is not a priority. The Wails desktop build uses CGO by default; the experimental purego backend Wails 3.1.0 is not the reference (see [0001](../decisions/0001-wails-v3.md)). On Windows, cgo needs MinGW-w64 (GCC; the CI image ships it, with MSYS2 as a fallback).

CI (`.github/workflows/ci.yml`, Windows) runs two jobs per [ADR-0005](../decisions/0005-cgo-audio-build.md): `windows-nocgo` (the baseline without a C compiler/ONNX Runtime: Wails bindings, frontend `npm ci` + `npm run build`, `npm run lint` after the frontend build, Go `golangci-lint`, `go build ./...`, `go test ./...` without `-race`) and `windows-cgo` (MinGW-w64 toolchain — the image's `C:\mingw64\bin`, falling back to MSYS2 `ucrt64`/`mingw64` — ONNX Runtime zip `onnxruntime-win-x64-1.31.1.zip` downloaded/extracted with a version-keyed cache and `LILY_ONNXRUNTIME_PATH` set, `CGO_ENABLED=1`, `go test -race ./...`, `go build ./...`, `golangci-lint` with cgo). Frontend lint is platform-independent and runs only in `windows-nocgo`. There are no packaging jobs in CI (they would need `makensis`/MakeAppx). Test matrix — [testing.md](../standards/testing.md).

Native artifacts are not committed to the repository — rules in `.gitignore`; provisioning is a manual/CI step and packaging ships the provisioned `onnxruntime.dll`:
- ONNX Runtime shared library **1.31.1** (on Windows — `onnxruntime.dll`, from `onnxruntime-win-x64-1.31.1.zip`; 1.32 is not compatible with `onnxruntime_go` v1.38.0 because its `ORT_API_VERSION` is 32). Provisioning: `wails3 task fetch:onnxruntime` (Windows) runs `scripts/fetch-onnxruntime.ps1`, which downloads the pinned release zip, verifies its pinned SHA-256, extracts only `onnxruntime.dll` (also verified) into `third_party/onnxruntime/win-x64/onnxruntime.dll` (gitignored; idempotent). `LILY_ONNXRUNTIME_PATH` is the path to the DLL **file** (explicit path → env → `onnxruntime.dll` next to the executable; the working directory is not searched); `ort.SetSharedLibraryPath` gets that file path; `ort.InitializeEnvironment` is called once in the composition root.
  - The Windows build task copies the provisioned `third_party/onnxruntime/win-x64/onnxruntime.dll` to `bin/onnxruntime.dll` (warning if missing).
  - Packaging requires the provisioned DLL (`wails3 task fetch:onnxruntime`, checked as a precondition by the NSIS and MSIX tasks). NSIS (`build/windows/nsis/project.nsi`) ships `onnxruntime.dll` next to the exe and deletes it on uninstall. MSIX (`build/windows/Taskfile.yml` + `build/windows/msix/add-package-file.ps1`) packs unsigned, injects the DLL with MakeAppx from the Windows SDK, then signs with `wails3 tool sign` when `CERT_PATH` is set. Cross-docker (`build/docker/Dockerfile.cross`) copies the DLL next to the exe for `windows/amd64` (warns for `arm64` or a missing DLL); after changing the Dockerfile run `wails3 task setup:docker` to rebuild the `wails-cross` image.
- The Silero VAD model `assets/models/silero_vad.onnx` (v6.3, 2,204,103 bytes, sha256 `f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31`) **is committed**; size/checksum are verified by a test and in CI. The model is embedded into the binary (`//go:embed`) and materialized to a disk cache file when `LILY_VAD_MODEL_PATH` is not set and the repository file is absent; cache materialization is serialized (concurrent callers share one valid file).
- Planned Discord voice libraries (not in `go.mod`, not committed): `disgo`, `godave/golibdave`, `kazzmir/opus-go`; `libdave` per `libdave/release.txt` (godave v0.3.0 — v1.1.0; `libdave_install.ps1` from godave; `libdave_install.sh` later).
- Secrets — in `.env` (gitignored) and environment variables; only `.env.example` is in the repository.

## Code placement rules

- A new adapter always goes in `adapters/<kind>/<engine>`; it does not import other adapters or `internal/ui`.
- A new use case goes in `internal/<context>/app`; if it needs the outside world, a port is declared in `internal/<context>/ports` (or next to the consumer).
- Common pure algorithms (resampling, frame slicing, VAD segmentation by probabilities) — `internal/audio` and `internal/voice/app`; they do not depend on cgo and are tested with table-driven tests.
- `cmd/` contains only `main.go`; no business logic and no direct adapter registration outside `bootstrap`.
- Tests live next to the code (`*_test.go`); shared fixtures/fakes — `internal/<context>/...` or `adapters/<...>/testdata`. Approach — [testing.md](../standards/testing.md).
