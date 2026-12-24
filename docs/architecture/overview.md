# Lily — Architecture Overview

Status: up to date (agreed 2026-12-23; updated 2026-12-24 for streaming TTS, decision context budget, derived secret references, graceful shutdown, audit fixes and echo cancellation)
Date: 2026-12-24

## Purpose

Lily is an application for communicating with AI: text and voice dialogue with pluggable LLM, STT, and TTS engines, with local VAD. The product is a single Go module `github.com/lynvael/Lily`; the implemented runtime mode is desktop on Wails v3. A headless/server mode (Wails server build) and external integrations (OpenCode, Discord) are **planned, not implemented**. The architectural shape is a modular monolith with DDD boundaries inside one process (see [0002](../decisions/0002-modular-monolith-ddd.md)).

This document describes only the context, components, flows, and constraints. Details on areas of responsibility are under these links:
- context boundaries and import rules — [contexts.md](contexts.md);
- aggregates, VOs, events, invariants — [domain-model.md](domain-model.md);
- Go ports and contracts — [ports.md](ports.md);
- engine Factory/Registry — [engines.md](engines.md);
- voice pipeline and Silero VAD — [audio-pipeline.md](audio-pipeline.md);
- storage (SQLite, schema, migrations) — [persistence.md](persistence.md);
- package tree and composition root — [project-structure.md](project-structure.md);
- integrations (planned) — [integrations/opencode.md](../integrations/opencode.md), [integrations/discord.md](../integrations/discord.md);
- standards — [libraries.md](../standards/libraries.md), [testing.md](../standards/testing.md), [frontend.md](../standards/frontend.md);
- future "vision" feature (VLLM as the "eyes" of the main model) — [features/vision.md](../features/vision.md);
- accepted owner decisions — [product-decisions.md](../product-decisions.md).

## System context (C4 L1)

```
                 ┌──────────────────────────────┐
           user ─┤ Desktop UI (React, Wails v3) │
                 └──────────────┬───────────────┘
                                │ bindings / events
┌─────────────┐     ┌───────────▼────────────┐     ┌──────────────────────────────┐
│ Discord API │     │                        │◄───►│ OpenAI-compatible servers    │
│ (planned)   │     │         Lily           │     │ (LLM / STT)                  │
└─────────────┘     │  (modular monolith)    │     ├──────────────────────────────┤
┌─────────────┐     │                        │◄───►│ omnivoice.cpp TTS            │
│ OpenCode    │     │                        │     │ POST /v1/audio/speech        │
│ (planned)   │     │                        │     ├──────────────────────────────┤
└─────────────┘     └───┬────────────┬───────┘     │ mic / speakers (local)       │
                        │            │             └──────────────────────────────┘
                        │            └────────────► SQLite (history, event spool)
                        └─────────────────────────► ONNX Runtime (Silero VAD, local)
```

Outside the system remain the model providers themselves, the future OpenCode/Discord services, and OS audio devices. Lily stores its own configuration in JSON files under `%APPDATA%\Lily`: scalar `config.json` (`dbPath`/`logLevel`, env overrides via `.env`/environment), `settings.json` (settings aggregate) and `profiles.json` (versioned engine profile catalog, edited in the app; profiles store no `secret_ref` — the secret reference is derived from the profile type and id as `LILY_<TYPE>_<ID>`); dialogue history and the voice event spool live in SQLite (from the start, not an in-memory MVP; schema — [persistence.md](persistence.md)); the `channel_bindings` table exists in the schema, but the bindings repository/context are planned. Secrets live in the OS keyring (Windows Credential Manager; entered write-only per profile in the app) with `.env` (gitignored, `.env.example` in the repository) and environment variables as fallback/override: `process env > keyring > .env` ([ADR-0009](../decisions/0009-profiles-and-secrets.md)); old generic secret names and keyring entries are not migrated. Accepted decisions are collected in [product-decisions.md](../product-decisions.md).

In the future Lily works with the screen and a webcam: VLLM is the "eyes" of the main model, recognizing images/scenes for a text-only main LLM. It is not being built now and is recorded as a feature in [features/vision.md](../features/vision.md).

## Components

| Component | Responsibility | Document |
|---|---|---|
| Presentation (Wails services) | Thin bound services for the frontend (TypeScript + React): input validation, calling the application layer, forwarding events/streams to the UI | [project-structure.md](project-structure.md), [frontend.md](../standards/frontend.md) |
| Context `conversation` | Dialogues, messages, lifecycle of reply generation, app tools (`create_conversation`) | [domain-model.md](domain-model.md), [ADR-0006](../decisions/0006-app-tools.md) |
| Context `voice` | Voice session (mic flag, barge-in states), VAD segmentation, orchestration of STT → dialogue → TTS → playback, interruption arbitration; talks to `conversation` only through the consumer-owned `voice/ports.Dialogue` port | [audio-pipeline.md](audio-pipeline.md), [ports.md](ports.md), [ADR-0007](../decisions/0007-barge-in-arbiter.md) |
| Context `settings` | Main model profile (system prompt + sampling), engine profile catalog (LLM/STT/TTS/decision, schema-driven validation), selection of STT/TTS/arbiter profiles, arbiter prompts, secret status/keyring operations; domain defaults and partial merge live in `settings/app` | [domain-model.md](domain-model.md), [ADR-0009](../decisions/0009-profiles-and-secrets.md) |
| Context `integrations` (planned) | Binding external channels (Discord, OpenCode) to Lily dialogues — not implemented; only the `channel_bindings` table exists in the schema | [integrations/opencode.md](../integrations/opencode.md), [integrations/discord.md](../integrations/discord.md) |
| Context `vision` (future) | Screen/webcam capture and frame description by a vision model; absent in the MVP | [features/vision.md](../features/vision.md) |
| Engine Registry (generic) | Registration and construction of LLM/STT/TTS/decision engines by profiles, capabilities and parameter schemas | [engines.md](engines.md) |
| Adapters (outbound) | HTTP providers (LLM, STT, TTS, decision), arbiter over the decision model, ONNX VAD, audio I/O, SQLite (conversations + event spool), JSON settings/profiles, OS keyring; OpenCode/Discord adapters planned | [project-structure.md](project-structure.md) |
| Platform | Config (koanf, scalar JSON), secrets (env/.env/keyring with `KeyringAvailable` probe), shared HTTP provider helper (`httpx`: secret-safe error snippets, client/logger defaults, shared client/transport timeout defaults, stream idle timeout reader, request-error mapping), logging | [project-structure.md](project-structure.md) |

## Data flows

### Text chat
1. The UI calls a bound service → `conversation/app.Service.SendMessage`.
2. The service validates the active `ModelProfile` and builds the chat model **before** writing, appends the user message to the `Conversation` aggregate, begins the assistant reply placeholder and saves once; it obtains the active profile through the `ProfileProvider` port (implemented over `settings/app`), and the chat factory resolves the `engines.Profile` from the profile catalog on every `Build` and opens a `ChatModel.Stream` (OpenAI-compatible or another registered engine). `SendUserMessages` appends a batch of user texts as separate messages in order before one assistant reply; `Directive` (e.g. the retort directive) is appended to the system prompt for that turn only and never persisted.
3. Delta chunks go to the consumer (UI) via `ReplyStream`; on completion the aggregate records the finished reply and is saved to SQLite (`ConversationRepository`). One dialogue — one active generation; cancellation is done via `context.Context` and `ChatStream.Close`. `ReplyStream.Close()` makes `emit` non-blocking after close/cancel, so the generation settles and releases the conversation lock even if the caller stops reading; a caller that drains `Recv()` still receives the terminal event/`io.EOF`.
4. The model can call app tools (function calling). In the MVP the built-in tool is `create_conversation`: on `finish_reason=tool_calls` the app executes the tool, returns the tool result to the LLM (bounded loop), and streams `conversation.created {conversationId, title}` to the UI; tool messages are transient and not persisted. The tool registry is created once in `conversation/app.NewService` (built-in `create_conversation` + `WithTools` overlay); `ToolResult.Events` are emitted on the active reply stream (terminal kinds are filtered out with a warning). Details — [ADR-0006](../decisions/0006-app-tools.md).
5. LLM port and profile contracts — [ports.md](ports.md), [engines.md](engines.md).
6. On startup, after migrations and before services/UI, `conversation/app.RecoverInterruptedGenerations` marks assistant replies left `pending`/`streaming` by a previous process as `failed` with reason `"interrupted by restart"`; corrupt conversations are logged and skipped, a list failure is fatal.

### Voice loop
1. The user turns the microphone on (`VoiceService.EnableMic(conversationID)` uses the currently open conversation; new conversations come from the model's `create_conversation` tool or the UI "New conversation" action). With the mic on, capture is requested with `{48000,1}` when echo cancellation is active (cgo builds, `speexdsp.NewFactory()`; zero `CaptureRequest{}` = adapter default 16 kHz mono when bypassed), in shared mode; the adapter reports the negotiated format in `Info()` and the pipeline downmixes/resamples from it. With AEC it runs resample to 48 kHz → 480-sample frames → SpeexDSP MDF + preprocessor with the playback reference from the lock-free `ReferenceRing` (tapped post-volume in the malgo callback) and NCC alignment → 16 kHz mono; then frames of 512 samples → Silero VAD (ONNX, a fresh detector per session from `VoiceActivityDetectorFactory`) → speech segmentation. Without AEC the path is unchanged. The capture stream stays open while the mic is enabled, in shared mode.
2. Segment → STT (`Transcriber`) → text → the dialogue port (`voice/ports.Dialogue`, adapted to `conversation/app.Service` in `internal/bootstrap/dialogue.go`; ordinary messages in the current conversation; UI stays on chat and consumes `reply.*` events emitted by the voice bridge for voice turns too, and `conversation.created` switches the voice session target to a tool-created conversation) → streaming LLM reply (with app tools) → splitting into phrases → TTS (`Synthesizer`; `omnivoice` via `POST /v1/audio/speech`, streaming `pcm` by default with one-shot `wav` optional; streamed chunks are written to playback incrementally through `audio.PlaybackConverter`) → playback queue (requests 48 kHz stereo as the desired format; opens playback, reads the negotiated `PlaybackStream.Info()` and converts every clip/chunk to it). One `voice/app.Service` instance owns one voice session by design; future integrations (for example, Discord per voice channel) create one Service instance per channel/session.
3. Barge-in is in the MVP and hands-free: echo cancellation is always on with the microphone (vendored SpeexDSP 1.2.1 compiled statically via cgo; [ADR-0013](../decisions/0013-echo-cancellation.md)), so it works with speakers or headphones; while mic is on and `bargeIn` is enabled (default off until the manual hardware smoke gate = half-duplex fallback), capture/VAD stay active during `speaking`. A user phrase during `speaking` is transcribed and either immediately yields (cancel playback/TTS and the current generation; process pending phrases plus this phrase as one batch of separate user messages) or — with the optional decision-model arbiter (`arbiterProfileId` in `settings.json`, referencing a `decision` profile) — `yield`, `continue` (finish the reply; queue the phrase and send all pending phrases as one batch on natural end) or `retort` (same cancel/batch as yield plus a transient retort directive appended to the main LLM system prompt; the answer is an ordinary assistant reply); decision failure/timeout/low confidence/refusal = yield. Mic off only stops capture/transcription/sending speech and never cancels the current reply/TTS/playback. Volume (`playbackVolume`), barge-in (`bargeIn`), free-text TTS voice (`ttsVoice`) and the arbiter prompts (`arbiterSystemPrompt`/`arbiterRetortPrompt`) are in the MVP; wake-word is future. Presentation events are delivered through a bounded queue (256 in memory + up to 768 in the SQLite spool, total 1024; priority for `voice.state` and terminal reply events; cleared at startup). Details, buffering, and backpressure — [audio-pipeline.md](audio-pipeline.md); decisions — [ADR-0005](../decisions/0005-cgo-audio-build.md), [ADR-0006](../decisions/0006-app-tools.md), [ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md), [ADR-0009](../decisions/0009-profiles-and-secrets.md), [ADR-0010](../decisions/0010-decision-model-arbiter.md), [ADR-0013](../decisions/0013-echo-cancellation.md).

### External integrations (planned; not implemented)

No integration code, packages (`internal/integrations`, `adapters/integrations`) or integration dependencies exist in the repository yet; `go.mod` does not contain `disgo`, `golibdave`, `opus-go` or `testcontainers-go`.

- **OpenCode** — a future **app tool/subagent** invoked by Lily's main model for tasks. OpenCode keeps its own session and shows its own dialogue in a separate window (like claudian for Obsidian); Lily does not build its own agent harness. The former external-turn driver API (`BeginExternalTurn`/`ExternalTurn`) was removed. The HTTP/SSE API patterns verified against the claudian reference remain research for the future tool. See [integrations/opencode.md](../integrations/opencode.md).
- **Discord** — planned **text + voice** integration (without voice the integration makes no sense), designed around `disgo` + `godave/golibdave` (DAVE E2EE) + `opus-go` (Opus, pure Go). Incoming messages and voice segments would be mapped to a Lily dialogue and replies/speech sent back; the bot would live in the planned server/headless mode. See [integrations/discord.md](../integrations/discord.md).

## Runtime modes

| Mode | Build/run | What is available |
|---|---|---|
| Desktop (implemented) | Wails v3, CGO (default) | Window, embedded frontend, local microphone/speakers, all engines and settings; no Discord/OpenCode yet |
| Server / headless (planned, not implemented) | Planned Wails server build/headless runner (the final `server` build tag/guard is an owner decision pending; builds follow the CGO-only contract) | HTTP serving without a GUI window, engines over HTTP; local audio capture from a device is not assumed (`VoiceStatus.available=false`, `VoiceService.EnableMic` errors). Discord/OpenCode are also planned, not built |

Both modes will use the same composition root and the same application layer; they will differ only in the registered drivers/adapters and in the presence of a UI. The project build/CI contract is CGO-only (`CGO_ENABLED=1`; [ADR-0005](../decisions/0005-cgo-audio-build.md)). The code keeps `!cgo` stubs so packages still compile without cgo for cross-platform unit tests and report `available=false`, but `CGO_ENABLED=0` is not a supported build contract. In Wails v3.1.0 the experimental CGO-free (purego) backend for macOS/Linux is not used as the primary one: CGO is mandatory for ONNX Runtime and audio (see [0001](../decisions/0001-wails-v3.md), [0005](../decisions/0005-cgo-audio-build.md)).

Graceful shutdown: `cmd/lily/main.go` owns SIGINT/SIGTERM with `signal.NotifyContext`; Wails' default signal handler is disabled (`DisableDefaultSignalHandler: true`) and the bootstrap `shutdownWatcher` forwards context cancellation to `App.Quit` once the platform application exists (`ServiceStartup`), so pre-start cancellation returns cleanly and there is no nil-platform race. `main` treats `context.Canceled` as a clean exit. The idempotent shutdown order is voice `Stop` (final event drain) → `conversation/app.Shutdown` → `db.Close`; voice and conversations each get a 5 s timeout and errors are joined and logged.

## Platform constraints and cgo

The current target OS is **Windows** (desktop implemented; server planned). Linux — later, when it matures; macOS is not a priority. Details on versions and builds — [libraries.md](../standards/libraries.md).

- **Go**: Wails v3 requires Go ≥ 1.26 (`go.mod` — 1.27.5).
- **CGO is mandatory** for every supported build and for: Wails desktop (by default), `gen2brain/malgo` (miniaudio; on Windows requires no external libraries, on Linux — `-ldl`; devices are opened in shared mode, never exclusive), `yalue/onnxruntime_go` (needs a C compiler, on Windows — MinGW), vendored SpeexDSP (`third_party/speexdsp`, static cgo). Planned Discord voice would additionally require `godave`/`libdave` (CGO binding; not in `go.mod` yet). The cgo boundary is `//go:build cgo` on the adapters; the `!cgo` stubs keep packages compiling without cgo for cross-platform unit tests only (`CGO_ENABLED=0` is not a supported build contract).
- **ONNX Runtime shared library** (1.31.1; 1.32 has `ORT_API_VERSION` 32 and is incompatible with `onnxruntime_go` v1.38.0) is not committed to the repository: the release zip `onnxruntime-win-x64-1.31.1.zip` is fetched (`wails3 task fetch:onnxruntime` → `scripts/fetch-onnxruntime.ps1`, pinned SHA-256) and only `onnxruntime.dll` is extracted to `third_party/onnxruntime/win-x64/onnxruntime.dll` (gitignored). Resolution is explicit path → `LILY_ONNXRUNTIME_PATH` (the path to the DLL **file**) → `onnxruntime.dll` next to the executable; the working directory is never searched. It is set via `ort.SetSharedLibraryPath`; `ort.InitializeEnvironment` is called once in the composition root. The Windows build task copies the provisioned DLL to `bin/onnxruntime.dll` (warning if missing); packaging ships it next to the executable — NSIS installs `onnxruntime.dll` and removes it on uninstall; MSIX injects it with MakeAppx via `build/windows/msix/add-package-file.ps1` (Windows SDK) and signs with `wails3 tool sign` when `CERT_PATH` is set; `build/docker/Dockerfile.cross` copies it next to the exe for windows/amd64 (warning for arm64/missing). Packaging requires a provisioned `third_party/onnxruntime/win-x64/onnxruntime.dll` (`wails3 task fetch:onnxruntime`); CI currently has no packaging jobs (they would need `makensis`/MakeAppx); after a Dockerfile change run `wails3 task setup:docker` to rebuild the `wails-cross` image. The Silero VAD model is committed at `assets/models/silero_vad.onnx` (2,204,103 bytes, sha256 `f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31`), embedded and materialized to disk when needed; path override — `LILY_VAD_MODEL_PATH`. Each `VoiceSession` gets its own detector/ONNX session from `VoiceActivityDetectorFactory`.
- **Windows-first**: MinGW-w64 for cgo; `onnxruntime.dll`; Discord voice libraries (planned, not in `go.mod`: `disgo`, `godave/golibdave` + `libdave` per `libdave/release.txt` v0.3.0 — v1.1.0, `libdave_install.ps1`). Linux later: GTK4/WebKitGTK, ALSA/PulseAudio, `libdave_install.sh`. CI runs one Windows job `windows-cgo` under the CGO-only contract per [ADR-0005](../decisions/0005-cgo-audio-build.md), [testing.md](../standards/testing.md): MinGW-w64 (image `C:\mingw64\bin`, MSYS2 fallback), Wails bindings, Node 26 frontend build + lint, ONNX Runtime cache/fetch, `CGO_ENABLED=1`, `go build ./...`, `go test -race -timeout 10m ./...`, golangci-lint v2.16.0. The former `windows-nocgo` job was removed; a Linux job returns when the project moves to Linux.

## MVP and future boundaries

| In the MVP | Outside the MVP (future / planned) |
|---|---|
| Text chat via an OpenAI-compatible LLM with app tools (`create_conversation`); startup recovery of interrupted replies; single tool registry in `conversation/app` | "Vision" feature: VLLM as the "eyes" of the text-only main model (screen, webcam) — [features/vision.md](../features/vision.md) |
| Voice loop with always-on acoustic echo cancellation (SpeexDSP 1.2.1, cgo), Silero VAD, OpenAI-compatible STT/TTS, `omnivoice` TTS (streaming PCM, one-shot WAV optional), mic on/off (transcription-only semantics), negotiated playback format, voice event spool (SQLite) | Wake-word, streaming STT; `bargeIn` default stays off until the AEC hardware smoke gate |
| Barge-in in the MVP: optional decision-model arbiter (`arbiterProfileId`), `yield`/`continue`/`retort` with batch user messages and a main-LLM retort; volume, barge-in toggle, free-text TTS voice, decision/retort prompts | Voice picker (provider voice list), additional voice settings |
| Settings (system prompt, sampling with partial patch/domain defaults, STT/TTS/arbiter profile selects, playback volume, TTS voice, barge-in, arbiter prompts; auto-save 300 ms); engine profiles in the app (`profiles.json`, schema-driven params, `ProfilesService`); history and voice event spool in SQLite | Channel bindings API/repository (`channel_bindings` table reserved); server/headless mode; OpenCode/Discord integrations; temporary **audio** spool in Temp (optional; by default — memory with bounded buffers) |
| Secrets in the OS keyring with `.env`/env fallback (`process env > keyring > .env`); scalar `config.json` | i18n, frontend tests (Vitest planned), Linux desktop, macOS; non-Windows keyring backends |

Accepted decisions and their consequences — [product-decisions.md](../product-decisions.md). Profiles/secrets — [ADR-0009](../decisions/0009-profiles-and-secrets.md); decision-model arbiter — [ADR-0010](../decisions/0010-decision-model-arbiter.md); streaming TTS — [ADR-0011](../decisions/0011-streaming-tts.md); decision context-window budget — [ADR-0012](../decisions/0012-decision-context-budget.md); echo cancellation — [ADR-0013](../decisions/0013-echo-cancellation.md).
