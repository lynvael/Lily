# Lily documentation

Status: up to date (architecture agreed 2026-12-23; updated 2026-12-24: streaming PCM TTS, the decision-model context window budget and derived profile secret references; MVP implemented: text chat, settings with engine profiles and OS-keyring secrets, voice pipeline with decision-model arbiter and streaming TTS; server mode and integrations planned)
Date: 2026-12-24

Documentation language — English; code and identifiers — English. UI copy is English; Russian localization is planned as future i18n.
An index by areas of responsibility; the recommended reading order is at the end.
Working rules for the repository are in [../AGENTS.md](../AGENTS.md).
Owner decisions are in [product-decisions.md](product-decisions.md).

## Architecture

| Document | What it covers | Status |
|---|---|---|
| [overview.md](architecture/overview.md) | purpose, components (C4 L1), data flows, constraints, runtime modes (desktop implemented; server planned) | Up to date |
| [contexts.md](architecture/contexts.md) | bounded contexts, ubiquitous language, dependency map and import rules (voice ↔ conversation via `voice/ports.Dialogue`) | Up to date |
| [domain-model.md](architecture/domain-model.md) | aggregates, value objects, domain events, invariants, startup recovery of interrupted replies | Up to date |
| [ports.md](architecture/ports.md) | Go port contracts: LLM, dialogue (batch `SendMessages`), STT, TTS (one-shot and optional streaming), decision model, arbitration, VAD, audio (negotiated playback), event spool, settings/profiles/secrets, repositories | Up to date |
| [engines.md](architecture/engines.md) | engine Factory/Registry (LLM/STT/TTS/decision), profiles in `profiles.json` (no `secret_ref`; derived `LILY_<TYPE>_<ID>` references), schema-driven params (incl. omnivoice `response_format`/`speed` and decision `context_window`), capabilities, explicit registration | Up to date |
| [audio-pipeline.md](architecture/audio-pipeline.md) | voice loop: capture → VAD → STT → dialogue → streaming/one-shot TTS → playback, barge-in with decision-model arbiter and context-window budget, events and spill | Up to date (implemented) |
| [persistence.md](architecture/persistence.md) | SQLite storage: ports and adapters, schema, goose migrations (incl. event spool), PRAGMA, tests; JSON files for config/settings/profiles (no `secret_ref`; derived refs); secrets in OS keyring under derived names (`env > keyring > .env`); channel bindings planned | Up to date |
| [project-structure.md](architecture/project-structure.md) | package tree, composition root, startup/shutdown order, build entry points, profiles/secrets wiring (derived refs, read-only key name; desktop implemented; server planned; integrations planned) | Up to date |

## Features

| Document | What it covers | Status |
|---|---|---|
| [vision.md](features/vision.md) | VLLM as the "eyes" of the text-only main LLM: screen and webcam; not MVP | Future / backlog |

## Integrations

| Document | What it covers | Status |
|---|---|---|
| [opencode.md](integrations/opencode.md) | OpenCode as a future app tool/subagent with its own dialogue window (claudian-like); OpenCode HTTP API patterns for the future adapter | Planned (not implemented) |
| [discord.md](integrations/discord.md) | Discord bot in planned server mode: text and voice (disgo + golibdave/libdave + opus-go), allowlist, Windows-first | Planned (not implemented) |

## Standards

| Document | What it covers | Status |
|---|---|---|
| [libraries.md](standards/libraries.md) | chosen Go dependencies (in `go.mod`) and planned dependencies (not added yet), the "minimum dependencies" principle (`golang.org/x/sys` direct for the Windows keyring) | Up to date |
| [testing.md](standards/testing.md) | test pyramid, table-driven tests, testify, SQLite tests, profiles/secrets/decision/arbiter tests, streaming PCM/playback-converter tests, context-budget tests, keyring smoke, planned testcontainers integration tag | Up to date |
| [frontend.md](standards/frontend.md) | TypeScript + React frontend: Zustand, Tailwind, shadcn/ui, Wails bindings/events (`ProfilesService`), settings auto-save, engine profiles/schema params, derived read-only key names, write-only secrets per profile, voice UX, ESLint 10 flat config; tests planned | Up to date |

## Design

| Document | What it covers | Status |
|---|---|---|
| [ui-ux.md](design/ui-ux.md) | UI/UX design: principles, screens (chat, settings inc. engine profiles, secrets and arbiter prompts, voice controls), startup error screen, states, interaction patterns; implemented MVP and planned integrations | Up to date |

## Decisions (ADRs)

| ADR | Decision | Status |
|---|---|---|
| [0001-wails-v3.md](decisions/0001-wails-v3.md) | Wails v3 as the desktop and server shell | Accepted |
| [0002-modular-monolith-ddd.md](decisions/0002-modular-monolith-ddd.md) | modular monolith with DDD boundaries | Accepted |
| [0003-engine-registry.md](decisions/0003-engine-registry.md) | Factory/Registry for STT/TTS/LLM | Accepted |
| [0004-audio-vad-onnx.md](decisions/0004-audio-vad-onnx.md) | local VAD: Silero VAD in ONNX Runtime | Accepted |
| [0005-cgo-audio-build.md](decisions/0005-cgo-audio-build.md) | cgo audio/VAD boundary, per-session ONNX Runtime, model/DLL provisioning and packaging, two CI jobs | Accepted |
| [0006-app-tools.md](decisions/0006-app-tools.md) | app tools via LLM function calling (`create_conversation`), single tool registry in `conversation/app` | Accepted |
| [0007-barge-in-arbiter.md](decisions/0007-barge-in-arbiter.md) | barge-in with optional arbiter (headphones-first); arbiter source, prompts and outcome semantics superseded by ADR-0010 | Accepted (partially superseded) |
| [0008-voice-playback-and-event-spool.md](decisions/0008-voice-playback-and-event-spool.md) | negotiated playback (`PlaybackStream.Info()`) and persistent voice event spool (256 memory + 768 SQLite) | Accepted |
| [0009-profiles-and-secrets.md](decisions/0009-profiles-and-secrets.md) | engine profiles in the app (`profiles.json` v1; no `secret_ref` — derived `LILY_<TYPE>_<ID>` references with collision checks), schema-driven params, OS keyring secrets (env > keyring > `.env`), scalar `config.json` without legacy migration | Accepted (amended 2026-12-24: derived secret refs) |
| [0010-decision-model-arbiter.md](decisions/0010-decision-model-arbiter.md) | `decision` profile type over a `/decisions` choice API, optional decision-model arbiter, configurable decision/retort prompts, batch user messages and `yield`/`continue`/`retort` semantics | Accepted (state limits superseded by ADR-0012) |
| [0011-streaming-tts.md](decisions/0011-streaming-tts.md) | streaming TTS is mandatory: `pcm` default (chunked s16le 24 kHz real-time stream), optional `StreamingSynthesizer` port extension, incremental `PlaybackConverter` playback, `omnivoice` `speed` param | Accepted |
| [0012-decision-context-budget.md](decisions/0012-decision-context-budget.md) | decision-model `context_window` profile param and arbiter state budget (reserves, shares, water-fill, truncation directions, `ErrInvalidConfig` fallback to yield) | Accepted |

## Product decisions

| Document | What it covers | Status |
|---|---|---|
| [product-decisions.md](product-decisions.md) | 21 owner decisions (2026-12-24; incl. OpenCode as a future subagent/tool, the final-audit decisions, profiles/secrets in the app, the decision-model arbiter, the scalar config, mandatory streaming TTS and derived profile secret references) and what is left for the future | Up to date |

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
11. Decisions: [ADR-0001](decisions/0001-wails-v3.md), [ADR-0002](decisions/0002-modular-monolith-ddd.md), [ADR-0003](decisions/0003-engine-registry.md), [ADR-0004](decisions/0004-audio-vad-onnx.md), [ADR-0005](decisions/0005-cgo-audio-build.md), [ADR-0006](decisions/0006-app-tools.md), [ADR-0007](decisions/0007-barge-in-arbiter.md), [ADR-0008](decisions/0008-voice-playback-and-event-spool.md), [ADR-0009](decisions/0009-profiles-and-secrets.md), [ADR-0010](decisions/0010-decision-model-arbiter.md), [ADR-0011](decisions/0011-streaming-tts.md), [ADR-0012](decisions/0012-decision-context-budget.md)
12. [product-decisions](product-decisions.md) — owner decisions and future items
13. [vision](features/vision.md) — the future "vision" feature (not MVP)
