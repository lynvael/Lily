# Lily — Architecture Overview

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

## Purpose

Lily is an application for communicating with AI: text and voice dialogue with pluggable LLM, STT, and TTS engines, with local VAD and external integrations (OpenCode, Discord). The product ships as a single Go module `github.com/lynvael/Lily` in two runtime modes: desktop on Wails v3 and headless/server without a window. The architectural shape is a modular monolith with DDD boundaries inside one process (see [0002](../decisions/0002-modular-monolith-ddd.md)).

This document describes only the context, components, flows, and constraints. Details on areas of responsibility are under these links:
- context boundaries and import rules — [contexts.md](contexts.md);
- aggregates, VOs, events, invariants — [domain-model.md](domain-model.md);
- Go ports and contracts — [ports.md](ports.md);
- engine Factory/Registry — [engines.md](engines.md);
- voice pipeline and Silero VAD — [audio-pipeline.md](audio-pipeline.md);
- storage (SQLite, schema, migrations) — [persistence.md](persistence.md);
- package tree and composition root — [project-structure.md](project-structure.md);
- integrations — [integrations/opencode.md](../integrations/opencode.md), [integrations/discord.md](../integrations/discord.md);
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
│ Discord API │◄───►│                        │◄───►│ OpenAI-compatible servers    │
│ text+voice  │     │         Lily           │     │ (LLM / STT)                  │
└─────────────┘     │  (modular monolith)    │     ├──────────────────────────────┤
┌─────────────┐     │                        │◄───►│ omnivoice.cpp TTS            │
│ OpenCode    │◄───►│                        │     │ POST /v1/audio/speech        │
│ HTTP API    │     │                        │     ├──────────────────────────────┤
└─────────────┘     └───┬────────────┬───────┘     │ mic / speakers (local)       │
                        │            │             └──────────────────────────────┘
                        │            └────────────► SQLite (history, bindings)
                        └─────────────────────────► ONNX Runtime (Silero VAD, local)
```

Outside the system remain the model providers themselves, the OpenCode server, Discord, and OS audio devices. Lily stores its own configuration (JSON + `.env`/environment variables via koanf), dialogue history, and channel bindings in SQLite (from the start, not an in-memory MVP; schema — [persistence.md](persistence.md)). Secrets in the MVP live in `.env` (gitignored, `.env.example` in the repository) and environment variables; OS keyring — future. Accepted decisions are collected in [product-decisions.md](../product-decisions.md).

In the future Lily works with the screen and a webcam: VLLM is the "eyes" of the main model, recognizing images/scenes for a text-only main LLM. It is not being built now and is recorded as a feature in [features/vision.md](../features/vision.md).

## Components

| Component | Responsibility | Document |
|---|---|---|
| Presentation (Wails services) | Thin bound services for the frontend (TypeScript + React): input validation, calling the application layer, forwarding events/streams to the UI | [project-structure.md](project-structure.md), [frontend.md](../standards/frontend.md) |
| Context `conversation` | Dialogues, messages, lifecycle of reply generation | [domain-model.md](domain-model.md) |
| Context `voice` | Voice session, VAD segmentation, orchestration of STT → dialogue → TTS → playback, voice UX of the session | [audio-pipeline.md](audio-pipeline.md) |
| Context `settings` | Main model profile (system prompt + sampling), selection of STT/TTS profiles | [domain-model.md](domain-model.md) |
| Context `integrations` | Binding external channels (Discord, OpenCode) to Lily dialogues | [integrations/opencode.md](../integrations/opencode.md), [integrations/discord.md](../integrations/discord.md) |
| Context `vision` (future) | Screen/webcam capture and frame description by a vision model; absent in the MVP | [features/vision.md](../features/vision.md) |
| Engine Registry (generic) | Registration and construction of LLM/STT/TTS engines by profiles, capabilities | [engines.md](engines.md) |
| Adapters (outbound) | HTTP providers, ONNX VAD, audio I/O, OpenCode, Discord (text+voice), SQLite, JSON settings | [project-structure.md](project-structure.md) |
| Platform | Config (koanf), secrets (env/.env), logging | [project-structure.md](project-structure.md) |

## Data flows

### Text chat
1. The UI calls a bound service → `conversation/app.Service.SendMessage`.
2. The service appends the user message to the `Conversation` aggregate, obtains the active profile through the `ProfileProvider` port and opens a `ChatModel.Stream` (OpenAI-compatible or another registered engine).
3. Delta chunks go to the consumer (UI) via `ReplyStream`; on completion the aggregate records the finished reply and is saved to SQLite (`ConversationRepository`). One dialogue — one active generation; cancellation is done via `context.Context` and `ChatStream.Close`.
4. LLM port and profile contracts — [ports.md](ports.md), [engines.md](engines.md).

### Voice loop
1. The user turns on the microphone with a button in the UI; capture runs at the native rate → resampling to 16 kHz mono → frames of 512 samples → Silero VAD (ONNX) → speech segmentation.
2. Segment → STT (`Transcriber`) → text → the same `conversation/app.Service` → streaming LLM reply → splitting into phrases → TTS (`Synthesizer`, including `omnivoice` via `POST /v1/audio/speech`) → playback queue.
3. The MVP works in half-duplex: capture is paused during playback (by default). The mic on/off button and volume control are in the MVP; barge-in and wake-word are target future features. The reference for voice UX is OpenAI's voice mode. Details, buffering, and backpressure — [audio-pipeline.md](audio-pipeline.md).

### External integrations
- **OpenCode** — a bridge to the OpenCode agent session via its HTTP API: OpenCode session ↔ Lily dialogue; the prompt goes to `/api/session/{id}/prompt`, the reply is assembled from SSE events at `/api/event`. OpenCode is not an LLM engine of Lily (its own agent, models, tools). Client patterns were verified against the claudian reference. See [integrations/opencode.md](../integrations/opencode.md).
- **Discord** — text and voice (without voice the integration makes no sense): library `disgo` v0.21.0 + `godave/golibdave` (DAVE E2EE) + `opus-go` (Opus, pure Go). Incoming messages and voice segments are mapped to a Lily dialogue, the reply and synthesized speech are sent back. The bot lives in server/headless mode. See [integrations/discord.md](../integrations/discord.md).

## Runtime modes

| Mode | Build/run | What is available |
|---|---|---|
| Desktop | Wails v3, CGO (default) | Window, embedded frontend, local microphone/speakers, all engines and settings, Discord (optionally) |
| Server / headless | Wails server build: `go build -tags server` | HTTP serving of the application without a GUI window, Discord (text+voice), OpenCode integrations, engines over HTTP; local audio capture from a device is not assumed |

Both modes use the same composition root and the same application layer; they differ only in the registered drivers/adapters and in the presence of a UI. CGO adapters (VAD, audio, Discord voice/DAVE) must not break the server-mode build: their registration is isolated by the `cgo` build tag. Local voice input (microphone) is not registered in server mode; the VAD adapter (`vad/sileroonnx`) is built under the `cgo` tag and is used by the Discord voice pipeline. Discord voice in server mode works through Discord's network voice transport, not through local devices. In Wails v3.1.0 the experimental CGO-free (purego) backend for macOS/Linux is not used as the primary one: CGO remains mandatory for ONNX Runtime and audio (see [0001](../decisions/0001-wails-v3.md)).

## Platform constraints and cgo

The current target OS is **Windows** (desktop and server). Linux — later, when it matures; macOS is not a priority. Details on versions and builds — [libraries.md](../standards/libraries.md).

- **Go**: Wails v3 requires Go ≥ 1.26 (`go.mod` — 1.27.5).
- **CGO is mandatory** for: Wails desktop (by default), `gen2brain/malgo` (miniaudio; on Windows requires no external libraries, on Linux — `-ldl`), `yalue/onnxruntime_go` (needs a C compiler, on Windows — MinGW), Discord voice via `godave`/`libdave` (CGO binding). Opus (`kazzmir/opus-go`) is pure Go, no cgo.
- **ONNX Runtime shared library** (1.31.x) is not committed to the repository: it is shipped/downloaded per platform (`onnxruntime.dll` on Windows); the path is set via `ort.SetSharedLibraryPath`. The Silero VAD model (~2.2 MB) may live in `assets/models/` with a pinned version and checksum.
- **Windows-first**: MinGW for cgo; `onnxruntime.dll`; for Discord voice — `libdave` (version from `libdave/release.txt` godave v0.3.0 — v1.1.0; installed by the `libdave_install.ps1` script from the godave repository). Linux later: GTK4/WebKitGTK, ALSA/PulseAudio, `libdave_install.sh`.

## MVP and future boundaries

| In the MVP | Outside the MVP (future) |
|---|---|
| Text chat via an OpenAI-compatible LLM | "Vision" feature: VLLM as the "eyes" of the text-only main model (screen, webcam) — [features/vision.md](../features/vision.md) |
| Voice half-duplex loop with Silero VAD, OpenAI-compatible STT/TTS, and `omnivoice` TTS | Barge-in (speech interruption), wake-word |
| Voice UX: mic on/off button, volume control | Additional voice settings and voice mode scenarios |
| Settings (system prompt, sampling, STT/TTS profiles); history and bindings in SQLite | Temporary audio spool in Temp when memory is short (optional; by default — memory with bounded buffers) |
| OpenCode integration (HTTP/SSE) and Discord (text + voice, DAVE) | OS keyring for secrets, i18n, frontend tests beyond the basic ones |
| Secrets from `.env`/env via koanf; koanf config | Linux desktop, macOS |

Accepted decisions and their consequences — [product-decisions.md](../product-decisions.md).
