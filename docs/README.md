# Lily documentation

Status: up to date (architecture agreed 2026-12-23; updated 2026-12-24: streaming PCM TTS, the decision-model context window budget, derived profile secret references, two-state boolean params, graceful shutdown, provider HTTP helper and timeout defaults, keyring availability/cleanup, audit-fix contracts, acoustic echo cancellation with vendored SpeexDSP and user-facing noise suppression toggle/dB level, allocation-controlled audio hot paths, enable-superseded handling, the voice/app internal split, rotating file logging with voice diagnostics, the CGO-only build/CI contract, the LLM context-window budget for chat history, audio device selection with a microphone level monitor and output volume, the tabbed settings UX/IA refresh and sound-tag hiding in the chat display; MVP implemented: text chat, settings with engine profiles and OS-keyring secrets, voice pipeline with AEC/noise suppression, decision-model arbiter, streaming TTS, context budgets, audio devices and mic monitor; integrations planned; server/headless mode dropped from scope 2026-12-24)
Date: 2026-12-24

Documentation language — English; code and identifiers — English. UI copy is English; Russian localization is planned as future i18n.
An index by areas of responsibility; the recommended reading order is at the end.
Working rules for the repository are in [../AGENTS.md](../AGENTS.md).
Owner decisions are in [product-decisions.md](product-decisions.md).

## Architecture

| Document | What it covers | Status |
|---|---|---|
| [overview.md](architecture/overview.md) | purpose, components (C4 L1), data flows (incl. audio devices and the mic monitor), constraints, runtime modes (desktop implemented; server/headless mode dropped from scope 2026-12-24), graceful shutdown, logging (stderr + rotating `lily.log` debug sink) | Up to date |
| [contexts.md](architecture/contexts.md) | bounded contexts, ubiquitous language, dependency map and import rules (voice ↔ conversation via `voice/ports.Dialogue`; enforced by `depguard` rules) | Up to date |
| [domain-model.md](architecture/domain-model.md) | aggregates, value objects, domain events (drained, no consumers yet), invariants (incl. finite generation params, audio device settings), startup recovery of interrupted replies | Up to date |
| [ports.md](architecture/ports.md) | Go port contracts: LLM (+ optional `ContextWindowReporter`), dialogue (batch `SendMessages`), STT, TTS (one-shot and optional streaming), decision model and optional `ContextWindowReporter`, arbitration, VAD, echo cancellation (`EchoCanceller`, `RenderReference`, `EchoCancellerFactory`), audio (negotiated playback, reference tap, capture frame ownership / `Write` non-retention, `AudioDeviceLister`/`DeviceID`, `voice.micLevel` and the mic monitor API), event spool, settings/profiles/secrets (`KeyringAvailable`, audio device settings), repositories, UI DTOs, provider timeout/stream-idle rules | Up to date |
| [engines.md](architecture/engines.md) | engine Factory/Registry (LLM/STT/TTS/decision; no `Lookup`), profiles in `profiles.json` (no `secret_ref`; derived `LILY_<TYPE>_<ID>` references), schema-driven params (two-state booleans, `openai` LLM `context_window`, omnivoice `response_format`/`speed`, decision `context_window`), capabilities, shared provider HTTP helper (`httpx`) with transport/client timeout and stream-idle defaults, explicit registration | Up to date |
| [audio-pipeline.md](architecture/audio-pipeline.md) | voice loop: capture (selected input device, no fallback) → acoustic echo cancellation (vendored SpeexDSP 1.2.1, reference ring/tap, alignment) → VAD → STT → dialogue → streaming/one-shot TTS → playback (selected output device with one default retry), hands-free barge-in with decision-model arbiter and context-window budget, microphone level monitor (`voice.micLevel`), events/spill, one `voice/app.Service` per session, numeric-only AEC/VAD/STT diagnostics and log file | Up to date (implemented) |
| [persistence.md](architecture/persistence.md) | SQLite storage: ports and adapters, schema, goose migrations (incl. event spool), PRAGMA, tests; JSON files for config/settings/profiles (settings incl. audio device fields; no `secret_ref`; derived refs); secrets in OS keyring under derived names (`env > keyring > .env`), availability probe and delete cleanup; channel bindings planned; accepted MVP trade-offs | Up to date |
| [project-structure.md](architecture/project-structure.md) | package tree (incl. `history_budget.go`, `voice/app/monitor.go`, audio device wiring, settings `AudioSettingsSection`/`soundTags.ts`), composition root, graceful shutdown (`shutdownWatcher`), logger wiring and rotating `lily.log`, build entry points, profiles/secrets wiring (derived refs, read-only key name; desktop implemented only; integrations planned; server mode dropped from scope 2026-12-24), vendored SpeexDSP and AEC packages, build tags | Up to date |

## Features

| Document | What it covers | Status |
|---|---|---|
| [vision.md](features/vision.md) | VLLM as the "eyes" of the text-only main LLM: screen and webcam; not MVP | Future / backlog |

## Integrations

| Document | What it covers | Status |
|---|---|---|
| [opencode.md](integrations/opencode.md) | OpenCode as a future app tool/subagent with its own dialogue window (claudian-like); OpenCode HTTP API patterns for the future adapter | Planned (not implemented) |
| [discord.md](integrations/discord.md) | Discord bot planned (its assumed server/headless host was dropped from scope 2026-12-24): text and voice (disgo + golibdave/libdave + opus-go), allowlist, Windows-first | Planned (not implemented) |

## Standards

| Document | What it covers | Status |
|---|---|---|
| [libraries.md](standards/libraries.md) | chosen Go dependencies (in `go.mod`), vendored C dependency (SpeexDSP 1.2.1, BSD-3, static cgo) and planned dependencies (not added yet), the "minimum dependencies" principle (`golang.org/x/sys` direct for the Windows keyring) | Up to date |
| [testing.md](standards/testing.md) | test pyramid, table-driven tests (single-scenario plain tests allowed), testify, SQLite tests, profiles/secrets/decision/arbiter tests, streaming PCM/playback-converter tests, context-budget tests (decision and LLM chat history), httpx/body-limit/redaction tests, provider timeout/stream-idle tests, allocation-regression tests (malgo/queue/aligner/converter), graceful-shutdown tests, event contract test, AEC adapter/app/bootstrap tests, audio device/mic monitor tests, enable-superseded tests, rotating file logging and `segmentLevel` diagnostics tests, keyring smoke/probe, planned testcontainers integration tag | Up to date |
| [frontend.md](standards/frontend.md) | TypeScript + React frontend: Zustand, Tailwind, shadcn/ui (incl. tabs/collapsible), Wails bindings/events (`ProfilesService`, `voice.micLevel`), settings auto-save in a tabbed Settings screen (Model/Audio/Voice/Engine profiles), context-window row and `maxTokens` limit, audio device selects + mic meter + output volume, engine profiles/schema params (bool switches, enum Default/Not set), derived read-only key names (also in create mode), write-only secrets per profile, capabilities DTO, snapshot keyring availability, profile delete clears keyring, descriptor-missing guard, voice UX (hands-free barge-in toggle), sound tags hidden in chat display only, ESLint 10 flat config; tests planned | Up to date |

## Design

| Document | What it covers | Status |
|---|---|---|
| [ui-ux.md](design/ui-ux.md) | UI/UX design: principles, screens (chat incl. hidden sound tags, tabbed settings with context-window row, Audio tab with device selects/mic meter/output volume, Voice tab with speech/interaction cards and advanced prompts `Collapsible`, engine profiles, secrets), startup error screen, states, interaction patterns; implemented MVP and planned integrations | Up to date |

## Decisions (ADRs)

| ADR | Decision | Status |
|---|---|---|
| [0001-wails-v3.md](decisions/0001-wails-v3.md) | Wails v3 as the desktop shell (server/headless mode dropped from scope 2026-12-24) | Accepted (amended 2026-12-24) |
| [0002-modular-monolith-ddd.md](decisions/0002-modular-monolith-ddd.md) | modular monolith with DDD boundaries | Accepted |
| [0003-engine-registry.md](decisions/0003-engine-registry.md) | Factory/Registry for STT/TTS/LLM | Accepted |
| [0004-audio-vad-onnx.md](decisions/0004-audio-vad-onnx.md) | local VAD: Silero VAD in ONNX Runtime | Accepted |
| [0005-cgo-audio-build.md](decisions/0005-cgo-audio-build.md) | cgo audio/VAD/AEC boundary, per-session ONNX Runtime, model/DLL provisioning and packaging, CGO-only single CI job (`windows-cgo`; `windows-nocgo` removed) | Accepted (amended 2026-12-24: vendored SpeexDSP, CGO-only contract, server/headless mode dropped from scope) |
| [0006-app-tools.md](decisions/0006-app-tools.md) | app tools via LLM function calling (`create_conversation`), single tool registry in `conversation/app` | Accepted |
| [0007-barge-in-arbiter.md](decisions/0007-barge-in-arbiter.md) | barge-in with optional arbiter (headphones-first, replaced by hands-free AEC in ADR-0013); arbiter source, prompts and outcome semantics superseded by ADR-0010 | Accepted (partially superseded; amended by ADR-0013) |
| [0008-voice-playback-and-event-spool.md](decisions/0008-voice-playback-and-event-spool.md) | negotiated playback (`PlaybackStream.Info()`) and persistent voice event spool (256 memory + 768 SQLite) | Accepted |
| [0009-profiles-and-secrets.md](decisions/0009-profiles-and-secrets.md) | engine profiles in the app (`profiles.json` v1; no `secret_ref` — derived `LILY_<TYPE>_<ID>` references with collision checks), schema-driven params (two-state booleans), OS keyring secrets (env > keyring > `.env`), keyring availability probe, delete keyring cleanup, capabilities DTO, scalar `config.json` without legacy migration | Accepted (amended 2026-12-24: derived secret refs, availability probe/cleanup, booleans, capabilities) |
| [0010-decision-model-arbiter.md](decisions/0010-decision-model-arbiter.md) | `decision` profile type over a `/decisions` choice API, optional decision-model arbiter, configurable decision/retort prompts, batch user messages, `yield`/`continue`/`retort` semantics, legacy interruption fields removed, event contract test | Accepted (state limits superseded by ADR-0012) |
| [0011-streaming-tts.md](decisions/0011-streaming-tts.md) | streaming TTS is mandatory: `pcm` default (chunked s16le 24 kHz real-time stream), optional `StreamingSynthesizer` port extension, incremental `PlaybackConverter` playback, `omnivoice` `speed` param; provider timeout defaults (180 s one-shot, 60 s stream idle, optional `WithTimeout`) | Accepted (amended 2026-12-24: provider timeout defaults) |
| [0012-decision-context-budget.md](decisions/0012-decision-context-budget.md) | decision-model `context_window` profile param, optional `ContextWindowReporter` port, arbiter state budget (reserves, shares, water-fill, truncation directions, `ErrInvalidConfig` fallback to yield) | Accepted |
| [0013-echo-cancellation.md](decisions/0013-echo-cancellation.md) | acoustic echo cancellation: vendored SpeexDSP 1.2.1 compiled statically via cgo (no Go module/DLL), MDF + preprocessor, NCC alignment/calibration, reference ring/tap, always-on linear AEC with the mic, `bargeIn` stays the user barge-in toggle (default false until the hardware smoke gate); user-facing noise suppression toggle + 0–40 dB ceiling slider live-applied to the preprocessor (item 24; toggle off leaves linear AEC active); amends ADR-0007 | Accepted (amended 2026-12-24: noise suppression controls; P6 hardware smoke pending) |
| [0014-llm-context-budget.md](decisions/0014-llm-context-budget.md) | LLM `context_window` profile param (schema default 16384 is a new-profile prefill only; empty numeric field omitted on save; absent = no trimming), optional `conversation/ports.ContextWindowReporter`, chat-history budget in `conversation/app/history_budget.go` (`ceil(runes/2)` estimate, reserves, output reserve, whole-unit newest→oldest trimming, tool drop then `ErrContextBudgetExhausted`, `max_tokens` clamp), UI read-only window row and `maxTokens <= window/4` validation (item 25) | Accepted (implemented 2026-12-24; amended 2026-12-24: empty numeric field omitted on save) |
| [0015-audio-devices-and-mic-monitor.md](decisions/0015-audio-devices-and-mic-monitor.md) | audio device selection: `audioInputDevice`/`audioOutputDevice` settings, `AudioDeviceLister` port over malgo, `DeviceID` on capture/playback requests, no silent capture fallback vs one playback fallback retry, apply timing (input next `EnableMic`, output next reply), single-loop mic level monitor (`voice.micLevel`, ephemeral, ~10 Hz) in `voice/app/monitor.go`, capture `Read` error turns the mic off (item 26) | Accepted (implemented 2026-12-24) |

## Product decisions

| Document | What it covers | Status |
|---|---|---|
| [product-decisions.md](product-decisions.md) | 28 owner decisions (2026-12-24; incl. OpenCode as a future subagent/tool, the final-audit decisions, profiles/secrets in the app, the decision-model arbiter, the scalar config, mandatory streaming TTS, derived profile secret references, two-state boolean params, always-on echo cancellation and user-facing noise suppression toggle/dB level, LLM context-window budget, audio device selection with microphone level monitor and output volume, settings UX/IA refresh, sound-tag hiding in the chat display) and what is left for the future | Up to date |

## Reading order

1. [overview](architecture/overview.md) — system context
2. [contexts](architecture/contexts.md) — boundaries and dependencies
3. [domain-model](architecture/domain-model.md) — aggregates and invariants
4. [ports](architecture/ports.md) — contracts
5. [engines](architecture/engines.md) — engine registry
6. [audio-pipeline](architecture/audio-pipeline.md) — voice loop
7. [persistence](architecture/persistence.md) — SQLite: schema and migrations
8. [project-structure](architecture/project-structure.md) — package tree and composition root
9. Standards: [libraries](standards/libraries.md), [testing](standards/testing.md), [frontend](standards/frontend.md), [ui-ux](design/ui-ux.md)
10. Integrations (planned): [opencode](integrations/opencode.md), [discord](integrations/discord.md)
11. Decisions: [ADR-0001](decisions/0001-wails-v3.md), [ADR-0002](decisions/0002-modular-monolith-ddd.md), [ADR-0003](decisions/0003-engine-registry.md), [ADR-0004](decisions/0004-audio-vad-onnx.md), [ADR-0005](decisions/0005-cgo-audio-build.md), [ADR-0006](decisions/0006-app-tools.md), [ADR-0007](decisions/0007-barge-in-arbiter.md), [ADR-0008](decisions/0008-voice-playback-and-event-spool.md), [ADR-0009](decisions/0009-profiles-and-secrets.md), [ADR-0010](decisions/0010-decision-model-arbiter.md), [ADR-0011](decisions/0011-streaming-tts.md), [ADR-0012](decisions/0012-decision-context-budget.md), [ADR-0013](decisions/0013-echo-cancellation.md), [ADR-0014](decisions/0014-llm-context-budget.md), [ADR-0015](decisions/0015-audio-devices-and-mic-monitor.md)
12. [product-decisions](product-decisions.md) — owner decisions and future items
13. [vision](features/vision.md) — the future "vision" feature (not MVP)
