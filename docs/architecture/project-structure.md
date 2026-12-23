# Project Structure

Status: implemented (desktop slice + voice pipeline); up to date (agreed 2026-12-23; updated 2026-12-24 for streaming TTS and decision context budget)
Date: 2026-12-24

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
│   │   ├── app.go                  # composition root (desktop; server mode — planned): startup/recovery, services, ProfilesService, Wails app, events, unified shutdown
│   │   ├── engines.go              # four registries (LLM/STT/TTS/decision) + validators, engineCatalog, registryFactory resolving profiles from settings/app on each Build
│   │   ├── secrets.go              # platform/secrets.Store wiring, engineSecretResolver (ErrSecretNotFound mapping), secretStoreAdapter (settings/ports.SecretStore), error mapping
│   │   ├── dialogue.go             # adapter conversation/app.Service → voice/ports.Dialogue (SendMessages batch, ID parse, event/error mapping)
│   │   ├── voice.go                # shared voice wiring: settings adapters (profiles + AudioPreferences incl. ArbiterConfig), unavailable backend
│   │   ├── voice_cgo.go            # //go:build cgo: ONNX Runtime init/close, sileroonnx factory, malgo, arbiter over decision factory, Service + closer
│   │   └── voice_nocgo.go          # //go:build !cgo: unavailable voice backend stub (available=false)
│   ├── conversation/
│   │   ├── domain/                 # Conversation, Message, VO, events, errors
│   │   ├── app/                    # use cases (SendMessage, SendUserMessages, RecordAssistantMessage), ReplyStream (stream.go), recovery.go, app tool loop + built-in create_conversation
│   │   └── ports/                  # ChatModel, ChatModelFactory, ConversationRepository, ProfileProvider (tool calls)
│   ├── settings/
│   │   ├── domain/                 # Settings (...), profile.go (ProfileCatalog, EngineProfile; ID rule, derived secret refs, collision checks), errors, defaults
│   │   ├── app/                    # loading/saving settings + profiles, validation, ProfileCatalog CRUD + in-use checks, secret operations, default_model.go (DefaultModelPatch); loaded eagerly in bootstrap
│   │   └── ports/                  # SettingsStore, ProfileStore, EngineCatalog, SecretStore/SecretStatus/SecretSource
│   ├── engines/                    # params.go (ParamKind/ParamSpec/ValidateParams/ProfileValidator), engine type incl. decision, Registry[T] with ValidateProfile, Descriptor, Capabilities, Profile, errors
│   ├── platform/
│   │   ├── config/                 # koanf: scalar JSON config (dbPath/logLevel) + .env + env (see "Configuration and environment")
│   │   ├── secrets/                # Keyring port + Store (Resolve/Status/Set/Delete; env > keyring > .env)
│   │   └── logging/                # log/slog setup
│   ├── ui/                         # chat_service.go, settings_service.go, profiles_service.go, voice_service.go, dto.go (thin presentation; VoiceEventSink)
│   ├── voice/
│   │   ├── domain/                 # VoiceSession state machine (mic/barge-in states, events, VOs, errors)
│   │   ├── app/                    # Service event loop + EventSink, event_codec.go (spool JSON envelope), segmenter.go, sentence.go, turn.go (streaming + one-shot playback), bargein.go (decision arbiter, pending queue, batch flush)
│   │   └── ports/                  # dialogue.go (Dialogue: SendMessages/Messages), spool.go (EventSpool), VAD factory, audio I/O (PlaybackInfo), STT/TTS + factories, DecisionModel/factory + RetortPrompt, InterruptionArbiter/ArbiterConfig, active profiles/preferences
│   ├── integrations/               # planned: domain/, app/, ports/ (Discord; OpenCode future tool) — not created
│   └── audio/                      # pure Go: downmix, resampling, framing, WAV encode/decode, ToPlayback, PlaybackConverter (streaming resample + upmix)
├── adapters/
│   ├── llm/openai/                 # ChatModel + profile.go (ValidateLLMProfile, no params); OpenAI-compatible Chat Completions (SSE, tool calls)
│   ├── persistence/sqlite/         # db.go, migrations.go, migrations/00001_init.sql + 00002_voice_event_spool.sql, conversation_repository.go, event_spool.go (binding_repository planned)
│   ├── settings/file/              # SettingsStore (settings.json), ProfileStore (profiles.json v1), atomic.go (temp+rename)
│   ├── stt/openai/                 # Transcriber + profile.go (language param, ValidateSTTProfile); /audio/transcriptions
│   ├── tts/openai/                 # Synthesizer + profile.go (voice/instructions, ValidateTTSProfile); /audio/speech
│   ├── tts/omnivoice/              # Synthesizer + StreamingSynthesizer + profile.go (params/defaults, duration/speed validator, ValidateProfile); POST {endpoint}/v1/audio/speech, streaming pcm (default) + one-shot pcm/wav
│   ├── decision/decisions/         # DecisionModel over POST {endpoint}/decisions (Descriptor, ValidateDecisionProfile, NewDecisionModel, confidence_threshold, context_window, ContextWindowTokens)
│   ├── arbiter/decision/           # InterruptionArbiter over DecisionModelFactory (only decision stage; DefaultSystemPrompt/DefaultRetortPrompt; 1200 ms timeout; context-window state budget)
│   ├── secrets/keyring/            # Windows Credential Manager (advapi32 via x/sys/windows) + !windows stub; smoke LILY_KEYRING_SMOKE=1
│   ├── vad/sileroonnx/             # VoiceActivityDetectorFactory on onnxruntime_go (cgo; detector.go, model.go, onnxenv.go, doc.go, testdata/)
│   ├── audio/malgo/                # AudioInput/AudioOutput on gen2brain/malgo (cgo, shared mode; negotiated playback Info; adapter.go, queue.go, doc.go)
│   └── integrations/               # planned, not created: opencode/ (future app tool), discord/ (disgo voice/DAVE)
├── frontend/
│   ├── src/
│   │   ├── app/                    # App.tsx, AppSidebar.tsx, main.tsx (awaits initBackend, "Lily cannot start" error screen)
│   │   ├── features/chat/          # chat, streaming replies, generation cancellation, useReplyEvents.ts
│   │   ├── features/settings/      # default model, sampling, prompt, voice and speech card, EngineProfilesCard.tsx, ProfileForm.tsx, profileParams.ts, profileSecrets.ts
│   │   ├── features/voice/         # MicButton.tsx, VoiceIndicator.tsx, useVoiceEvents.ts
│   │   ├── components/             # common/, ui/ (shadcn)
│   │   ├── stores/                 # Zustand: chatStore, settingsStore, profilesStore, voiceStore, uiStore
│   │   ├── lib/                    # backend.ts (initBackend/getBackend, lazy mock), wailsBackend.ts, mockBackend.ts, utils.ts
│   │   └── styles/                 # Tailwind (globals.css)
│   ├── bindings/                   # generated by wails3; .gitignore; do not edit manually (chatservice.js, settingsservice.js, profilesservice.js, voiceservice.js, models.js, events/index.js)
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
├── config.example.json             # scalar config example: dbPath, logLevel (profiles live in profiles.json created in the app)
├── .env.example                    # secrets/environment variables template and fallback (real .env gitignored)
├── docs/                           # this document package
├── go.mod / go.sum                 # module github.com/lynvael/Lily
├── Taskfile.yml                    # Wails tasks; fetch:onnxruntime provisions onnxruntime.dll (Windows)
├── .github/workflows/ci.yml        # CI: two Windows jobs — windows-nocgo (CGO_ENABLED=0) and windows-cgo (CGO_ENABLED=1) (ADR-0005)
├── .golangci.yml                   # linter; excludes ^build/ (vendored Wails scaffold)
├── .gitignore                      # ignore rules (.env, dist/*, bindings/, /build/bin/, etc.)
├── .gitattributes                  # git attributes
└── .editorconfig                   # editor settings
```

Implemented: Go — `conversation` (domain/app/ports, app tools, startup recovery, `SendUserMessages` batch), `settings` (profile catalog, profile CRUD/in-use checks, arbiter prompts, secret operations, partial default-model patch in `settings/app`), the `engines` registry with param schemas and four registries, `platform` (scalar config, secrets with keyring, logging), `audio` (incl. streaming `PlaybackConverter`), `voice` (domain/app/ports, `Dialogue` (`SendMessages`) and `EventSpool` ports, streaming PCM playback, decision-model arbiter with context-window budget and batch outcomes), `ui` (`ChatService`, `SettingsService`, `ProfilesService`, `VoiceService`, `VoiceEventSink`), adapters `llm/openai`, `persistence/sqlite` (`ConversationRepository`, `EventSpool`), `settings/file` (`settings.json` + `profiles.json`), `stt/openai`, `tts/openai`, `tts/omnivoice` (streaming), `decision/decisions` (`context_window`), `arbiter/decision`, `secrets/keyring`, `vad/sileroonnx`, `audio/malgo`; frontend — chat, settings (auto-save, voice section, engine profiles with schema forms and write-only secrets, arbiter/retort prompts), voice controls, backend selection without mock in production (React/TS). Planned: `integrations` packages/adapters (Discord; OpenCode as a future app tool/subagent), `ChannelBindingRepository`, `features/integrations`, `IntegrationService` and server mode. `docs/README.md` — documentation index.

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
2. `platform/config.Load()` reads the scalar JSON config (`dbPath`, `logLevel`) and env/.env overrides, then `newSecretStore()` (`bootstrap/secrets.go`) builds `platform/secrets.NewStore(config.EnvFilePath(), keyring.New(), os.LookupEnv)` — `Store` over env/keyring/`.env` (see "Configuration and environment"); logging is configured from `cfg.LogLevel`.
3. `adapters/persistence/sqlite.Open(ctx, cfg.DBPath)` opens SQLite **before** any registries/factories, then `db.Migrate(ctx)` applies embedded migrations (schema — [persistence.md](persistence.md)). A unified `shutdown` closure (idempotent via `sync.Once`) is installed with a `defer` right after `Open`, so error paths and `OnShutdown` use the same order. After migrations: `sqlite.NewConversationRepository(db)`; `prepareVoiceEventSpool` creates `sqlite.NewEventSpool(db)` and calls `Clear` once with a 2 s timeout (failure logged as a warning) — the spool is cleared before any voice service exists.
4. Registries (`bootstrap/engines.go`) are created in `Run` — for all four kinds and in both cgo and no-cgo builds: LLM (`openai`), STT (`openai`), TTS (`openai`, `omnivoice`), Decision (`decisions`), each registered with its factory and `WithProfileValidator`; explicit `Register` only, no `init()`. `buildDeps` (HTTP client, logger, `secretStore`) is built once; `engineCatalog` over the four registries implements `settings/ports.EngineCatalog`.
5. `settings/app.New` is assembled with `settings.json` (`adapters/settings/file.New`), `profiles.json` (`NewProfileStore`), the catalog and `secretStoreAdapter`; `settingsSvc.Load(ctx)` runs right after opening the DB and before services: it loads settings and profiles, clears missing profile references with a warning and best-effort saves them. `registryFactory` instances for ChatModel/Transcriber/Synthesizer/DecisionModel wrap the registries and resolve `settings/app.GetProfile` on every `Build` (profile changes apply to the next build). `conversation/app.NewService` receives `ConversationRepository`, `ChatModelFactory`, `ProfileProvider` (`settingsProfileProvider` over `settings/app`) and logger. `conversation/app.NewService` itself creates the single `ToolRegistry` (built-in `create_conversation` + `WithTools` overlay, [ADR-0006](../decisions/0006-app-tools.md)); the registry is not per-turn and is not assembled in bootstrap. Immediately after service creation (after migrations, before voice/UI) `chatSvc.RecoverInterruptedGenerations(ctx)` runs: a list failure aborts startup; corrupt/unsaveable conversations are logged and skipped.
6. Voice wiring (`newVoiceBackend`): with `cgo` (`voice_cgo.go`) `sileroonnx.Initialize("")` resolves the ONNX Runtime library path (explicit path → `LILY_ONNXRUNTIME_PATH` → `onnxruntime.dll` next to the executable; the working directory is not searched) and calls `ort.SetSharedLibraryPath` + `ort.InitializeEnvironment` once; then `sileroonnx.NewFactory()` (`VoiceActivityDetectorFactory`) and `malgo.New()` (`AudioInput`/`AudioOutput`) are created; the STT/TTS/decision registries and factories are the shared ones from `Run` (voice_cgo no longer creates registries). An arbiter is constructed from `deps.decisionModels` (`adapters/arbiter/decision.New`); a construction error logs `voice: arbiter disabled` and voice runs without an arbiter (empty `arbiterProfileId` → immediate yield at barge-in). Any initialization failure (ONNX Runtime missing, factory/service construction error) is logged and falls back to `unavailableVoiceBackend` (`available=false`, `EnableMic` returns `ErrUnavailable`) so chat keeps working; `CloseEnvironment` is called on construction failures. The `voiceCloser` (idempotent, `sync.Once`) stops the voice service and closes the ONNX Runtime environment only after a successful `Stop` (on a failed `Stop` it logs a warning and skips `CloseEnvironment`). Every `VoiceSession` gets a fresh detector from the factory (no shared singleton; [ADR-0005](../decisions/0005-cgo-audio-build.md)). Without `cgo` (`voice_nocgo.go`) `newVoiceBackend` returns the same unavailable stub. Discord/OpenCode integrations are planned.
   `voice/app.Service` receives `Conversations: &dialogueAdapter{service: chatSvc}` (implements `voice/ports.Dialogue`: `SendMessages`, `Messages`; `SendMessages` maps to `conversation/app.SendUserMessages`; `EnableMic(conversationID)` checks existence via `Messages(id, 0)`; `DialogueConversationCreated` switches the session target to the new `conversationId`), `Profiles`/`Preferences` (`settingsAudioProfiles` over `settings/app`, including `ArbiterConfig` — snapshot of `arbiterProfileId`, `arbiterSystemPrompt`, `defaultModel.systemPrompt` and the effective retort prompt: custom `arbiterRetortPrompt` or `DefaultRetortPrompt`), `TranscriberFactory`/`SynthesizerFactory` over the registries, `VoiceActivityDetectorFactory`, `AudioInput`/`AudioOutput`, `Spool` (`voiceSpool`), and options `WithLogger`, `WithEventSink(ui.NewVoiceEventSink(emitter))`, `WithArbiter(arbiter)`. At construction `voice/app.Service` reads the initial playback volume through `AudioPreferences.PlaybackVolume` (the unavailable stub gets it via `readPlaybackVolume` from `settings/app`). External dependencies are passed through ports; for tests, substitution with fakes (including storage) is possible here as well.
7. Mode:
   - **desktop** (implemented): a Wails application is created (`application.New(application.Options{Services: ..., Assets: ...})`), bound services from `internal/ui` (`ChatService`, `SettingsService`, `ProfilesService`, `VoiceService`) wrap the app services; `SettingsService` gets `WithArbiterDefaultPrompt(arbiterdecision.DefaultSystemPrompt)` and `WithArbiterRetortDefaultPrompt(arbiterdecision.DefaultRetortPrompt)`; `ProfilesService` exposes the profile catalog and secret status/actions. All event types are registered (`registerEvents`): `reply.delta/done/failed/cancelled`, `conversation.created`, `voice.state`, `voice.transcript`, `voice.interruption`; the window is created in bootstrap. `OnShutdown` calls the same unified `shutdown` closure.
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

- **Priority**: JSON config < `.env` < process environment variables. `config.Load()` connects `.env` (path from `EnvFilePath`) between JSON and env; from `.env`/env, `config` maps `LILY_DB_PATH` and `LILY_LOG_LEVEL` (`transformEnvKey`); the remaining `.env` variables are available as secrets. `LILY_ONNXRUNTIME_PATH` and `LILY_VAD_MODEL_PATH` are not part of `Config`: they are read directly from the **process environment** (`os.Getenv`) by the Silero adapter (the `.env` file values are not exported to the process environment), and `LILY_CONFIG`/`LILY_ENV_FILE` are read directly from the process environment as well. `platform/secrets.Store` resolves secrets with precedence `process env > OS keyring > .env` (empty values are absent). Engine profile secret references are derived from profile type/id: `LILY_<TYPE>_<ID>` (type `LLM`/`STT`/`TTS`/`DECISION`, id uppercased with `-` → `_`; e.g. `llm/openai-main` → `LILY_LLM_OPENAI_MAIN`, `decision/jev-arbiter` → `LILY_DECISION_JEV_ARBITER`); profiles store no `secret_ref`. `bootstrap.engineSecretResolver` maps a missing secret (`secrets.ErrNotFound`) to `engines.ErrSecretNotFound`, which `Registry.Build` turns into an empty secret (no `Authorization` header; local endpoints work, remote endpoints fail auth at the provider); other resolver errors wrap `ErrSecretResolve`. The UI receives status only (`env`/`dotenv`/`keyring`/`none`, `keyringStored`, `keyringAvailable`); `Status`/`SetSecret`/`ClearSecret` take the derived ref, and the profile DTO exposes it read-only. `Keyring.Set`/`Delete` touch only the keyring; the app never writes `.env` or environment variables.
- **`config.example.json`**: scalar fields only — `dbPath` (empty → `<configDir>/lily.db`) and `logLevel` (default `info`). A missing config file is not an error; unknown keys (including legacy `engines.*` and `arbiterProfileId`) are ignored — there is **no migration** ([ADR-0009](../decisions/0009-profiles-and-secrets.md)). Profiles are created in the app and stored in `profiles.json` (schema and example — [engines.md](engines.md)).
- **`.env.example`** (repository; real `.env` in `.gitignore`): examples of derived names `LILY_LLM_OPENAI_MAIN`, `LILY_STT_OPENAI_STT`, `LILY_TTS_OPENAI_TTS`, `LILY_TTS_OMNIVOICE_LOCAL`, `LILY_DECISION_JEV_ARBITER`, plus planned integration names `OPENCODE_PASSWORD`, `DISCORD_BOT_TOKEN`. The actual name is always `LILY_<TYPE>_<ID>` from the profile's type/id; profiles store no name and no value. Old generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) and old keyring entries are not used or migrated — users enter keys per profile in the app (keyring) or set the derived env/`.env` name. `.env`/env remain fallback/override sources; `LILY_DB_PATH`/`LILY_LOG_LEVEL` can also be set via `.env`/env (see priority above); `LILY_ONNXRUNTIME_PATH`/`LILY_VAD_MODEL_PATH` must be set in the process environment.
- **`settings.json`**: application settings (`Settings` — model profile, selected `sttProfile`/`ttsProfile`/`arbiterProfileId`, `arbiterSystemPrompt`/`arbiterRetortPrompt` (trimmed, ≤8000 runes, empty = built-in), `playbackVolume` [0,1] default `1.0`, `ttsVoice` default `""`, `bargeIn` default `false`) are written by `adapters/settings/file` to `configDir` (`%APPDATA%\Lily\settings.json`) separately from `config.json`; if the file is absent, default values are returned; older files without the new fields load them as empty.
- **`profiles.json`**: engine profile catalog, `{"version":1,"profiles":[...]}` (`id`, `engine`, `type`, `endpoint`, `model`, `params` — no `secret_ref`), written atomically by `adapters/settings/file.NewProfileStore` to `configDir` (`%APPDATA%\Lily\profiles.json`). A missing file yields an empty catalog; invalid JSON, missing/unsupported version, duplicate `(type, id)`, derived-reference collisions (`foo-bar` vs `foo_bar`, case variants) or invalid profiles are errors; secret values are never stored in profiles. An older file containing `secret_ref` still loads (unknown field ignored) and the next save writes it without (no migration). Not in SQLite.
- **SQLite**: the `lily.db` file is opened in bootstrap before registries/services; goose migrations (including `00002_voice_event_spool.sql`) are applied at startup, then the event spool is cleared, then `settingsSvc.Load`/registries/services are created, `RecoverInterruptedGenerations` runs before voice/UI; path and PRAGMA — [persistence.md](persistence.md).

## Wails bindings and frontend

- Stack: **TypeScript + React**, state — **Zustand**, components — **shadcn/ui**, styles — **Tailwind CSS**, lint — **ESLint 10 flat config** (`frontend/eslint.config.js`); versions, `frontend/` structure and rules — [frontend.md](../standards/frontend.md). Scaffold — `wails3 init -t react`.
- Bound services live in `internal/ui`; Wails generates modules under `frontend/bindings/github.com/lynvael/Lily/internal/ui/...` with the `wails3 generate bindings` command (also automatically on `wails3 dev` / `wails3 build`): `chatservice.js`, `settingsservice.js`, `profilesservice.js`, `voiceservice.js`, `models.js`, `events/index.js`. Generated files are overwritten on every generation: not edited by hand; not committed to git (added to `.gitignore`) and generated in CI/build.
- Backend selection: `initBackend()` in `frontend/src/lib/backend.ts` (memoized) runs in `main.tsx` before rendering; the mock is a dynamic `import("./mockBackend")` only when `import.meta.env.DEV || VITE_BACKEND === "mock"` (a separate lazy chunk, absent from the production bundle). Production without bindings and without `VITE_BACKEND=mock` shows the `Lily cannot start` screen with the hint to run `wails3 generate bindings`; `getBackend()` throws before initialization. See [frontend.md](../standards/frontend.md).
- `frontend/dist` is embedded into the binary via `embed.FS` in desktop mode (`application.AssetFileServerFS(assets)`); in the planned server mode the same assets would be served by the Wails server build.
- Contract with the backend (implemented): generated bindings + Wails events `reply.delta`/`reply.done`/`reply.failed`/`reply.cancelled` (text and voice turns), `conversation.created`, `voice.state`, `voice.transcript`, `voice.interruption`; `SettingsService` exposes `arbiterProfileId`, `arbiterSystemPrompt`, `arbiterDefaultPrompt`, `arbiterRetortPrompt`, `arbiterRetortDefaultPrompt`, `sttProfile`, `ttsProfile`, `playbackVolume`, `ttsVoice`, `bargeIn` (no profile lists; profile options come from `ProfilesService.GetProfiles()`), and immediate update methods `SelectSTTProfile`/`SelectTTSProfile`/`SelectArbiterProfile`/`UpdateArbiterSystemPrompt`/`UpdateArbiterRetortPrompt`/`UpdatePlaybackVolume`/`UpdateTTSVoice`/`UpdateBargeIn`/`UpdateDefaultModel` (mapping the DTO to `settings/app.DefaultModelPatch`); `ProfilesService` exposes `GetProfiles`/`CreateProfile`/`UpdateProfile`/`DeleteProfile`/`SetSecret`/`ClearSecret` with write-only secrets and status DTOs (`ProfilesSnapshot`, `EngineProfile`, `ProfileInput`, `EngineDescriptor`, `ParamSpec`, `SecretStatus`); `EngineProfile.secretRef` is the read-only derived key name (`LILY_<TYPE>_<ID>`) and `ProfileInput` has no secret reference (the profile form shows the derived name read-only; keys are entered per profile); `SetSecret`/`ClearSecret` take that ref. The UI auto-saves settings debounced by 300 ms (no Save button) and saves profile changes immediately; `VoiceService` wraps `voice/app.Service`: `EnableMic(conversationID)`, `DisableMic()`, `GetVoiceStatus() VoiceStatus` (`state`, `available`, `micEnabled`, `volume`), `SetVolume(v)`; `voice.state {state, sessionId, conversationId, micEnabled, error?}`, `voice.transcript {conversationId, text}`, `voice.interruption {sessionId, conversationId, decision, transcript, emotion?, style?, retort?}` (optional legacy fields empty); `conversation.created {conversationId, title}` comes from the `create_conversation` app tool and from voice (`VoiceConversationCreated` → the same event; [ADR-0006](../decisions/0006-app-tools.md), [ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0009](../decisions/0009-profiles-and-secrets.md), [ADR-0010](../decisions/0010-decision-model-arbiter.md), [ADR-0011](../decisions/0011-streaming-tts.md), [ADR-0012](../decisions/0012-decision-context-budget.md)). The event format is defined by `internal/ui`. Business logic, data and secrets — only in Go; the frontend — presentation and local UI state.

## Build tags and platforms

| Tag/condition | What it includes | Why |
|---|---|---|
| `server` (Wails) | Planned: Wails server build; no native window | headless deployment, future Discord bot |
| `cgo` | `adapters/vad/sileroonnx`, `adapters/audio/malgo`, `internal/bootstrap/voice_cgo.go` (voice wiring); planned: `adapters/integrations/discord` (golibdave/libdave) | ONNX Runtime and local audio require CGO; without cgo (`voice_nocgo.go`) these parts are absent and `VoiceStatus.available=false`, `VoiceService.EnableMic` returns an error. All four engine registries, the profile catalog/settings and the secret store are created in `Run` in both cgo and no-cgo builds |
| `integration` (tests) | Planned: integration tests with testcontainers (no such tests/files exist yet) | not run in regular `go test ./...`; SQLite tests do not belong here |

The target OS is currently **Windows** (desktop and server, where server is planned); Linux — later, when it matures; macOS is not a priority. The Wails desktop build uses CGO by default; the experimental purego backend Wails 3.1.0 is not the reference (see [0001](../decisions/0001-wails-v3.md)). On Windows, cgo needs MinGW-w64 (GCC; the CI image ships it, with MSYS2 as a fallback).

CI (`.github/workflows/ci.yml`, Windows) runs two jobs per [ADR-0005](../decisions/0005-cgo-audio-build.md): `windows-nocgo` (the baseline without a C compiler/ONNX Runtime: Wails bindings, frontend `npm ci` + `npm run build`, `npm run lint` after the frontend build, Go `golangci-lint`, `go build ./...`, `go test ./...` without `-race`) and `windows-cgo` (MinGW-w64 toolchain — the image's `C:\mingw64\bin`, falling back to MSYS2 `ucrt64`/`mingw64` — ONNX Runtime zip `onnxruntime-win-x64-1.31.1.zip` downloaded/extracted with a version-keyed cache and `LILY_ONNXRUNTIME_PATH` set, `CGO_ENABLED=1`, `go test -race ./...`, `go build ./...`, `golangci-lint` with cgo). Frontend lint is platform-independent and runs only in `windows-nocgo`. There are no packaging jobs in CI (they would need `makensis`/MakeAppx). Test matrix — [testing.md](../standards/testing.md).

Native artifacts are not committed to the repository — rules in `.gitignore`; provisioning is a manual/CI step and packaging ships the provisioned `onnxruntime.dll`:
- ONNX Runtime shared library **1.31.1** (on Windows — `onnxruntime.dll`, from `onnxruntime-win-x64-1.31.1.zip`; 1.32 is not compatible with `onnxruntime_go` v1.38.0 because its `ORT_API_VERSION` is 32). Provisioning: `wails3 task fetch:onnxruntime` (Windows) runs `scripts/fetch-onnxruntime.ps1`, which downloads the pinned release zip, verifies its pinned SHA-256, extracts only `onnxruntime.dll` (also verified) into `third_party/onnxruntime/win-x64/onnxruntime.dll` (gitignored; idempotent). `LILY_ONNXRUNTIME_PATH` is the path to the DLL **file** (explicit path → env → `onnxruntime.dll` next to the executable; the working directory is not searched); `ort.SetSharedLibraryPath` gets that file path; `ort.InitializeEnvironment` is called once in the composition root.
  - The Windows build task copies the provisioned `third_party/onnxruntime/win-x64/onnxruntime.dll` to `bin/onnxruntime.dll` (warning if missing).
  - Packaging requires the provisioned DLL (`wails3 task fetch:onnxruntime`, checked as a precondition by the NSIS and MSIX tasks). NSIS (`build/windows/nsis/project.nsi`) ships `onnxruntime.dll` next to the exe and deletes it on uninstall. MSIX (`build/windows/Taskfile.yml` + `build/windows/msix/add-package-file.ps1`) packs unsigned, injects the DLL with MakeAppx from the Windows SDK, then signs with `wails3 tool sign` when `CERT_PATH` is set. Cross-docker (`build/docker/Dockerfile.cross`) copies the DLL next to the exe for `windows/amd64` (warns for `arm64` or a missing DLL); after changing the Dockerfile run `wails3 task setup:docker` to rebuild the `wails-cross` image.
- The Silero VAD model `assets/models/silero_vad.onnx` (v6.3, 2,204,103 bytes, sha256 `f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31`) **is committed**; size/checksum are verified by a test and in CI. The model is embedded into the binary (`//go:embed`) and materialized to a disk cache file when `LILY_VAD_MODEL_PATH` is not set and the repository file is absent; cache materialization is serialized (concurrent callers share one valid file).
- Planned Discord voice libraries (not in `go.mod`, not committed): `disgo`, `godave/golibdave`, `kazzmir/opus-go`; `libdave` per `libdave/release.txt` (godave v0.3.0 — v1.1.0; `libdave_install.ps1` from godave; `libdave_install.sh` later).
- Secrets — in the OS keyring (Windows Credential Manager; entered write-only in the app), with `.env` (gitignored) and environment variables as fallback/override; only `.env.example` is in the repository.

## Code placement rules

- A new adapter always goes in `adapters/<kind>/<engine>`; it does not import other adapters or `internal/ui`.
- A new use case goes in `internal/<context>/app`; if it needs the outside world, a port is declared in `internal/<context>/ports` (or next to the consumer).
- Common pure algorithms (resampling, frame slicing, VAD segmentation by probabilities) — `internal/audio` and `internal/voice/app`; they do not depend on cgo and are tested with table-driven tests.
- `cmd/` contains only `main.go`; no business logic and no direct adapter registration outside `bootstrap`.
- Tests live next to the code (`*_test.go`); shared fixtures/fakes — `internal/<context>/...` or `adapters/<...>/testdata`. Approach — [testing.md](../standards/testing.md).
