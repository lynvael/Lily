# Lily documentation

Status: up to date (architecture agreed 2026-12-23; MVP implemented: text chat, settings, voice pipeline)
Date: 2026-12-23

Documentation language — English; code and identifiers — English. UI copy is English; Russian localization is planned as future i18n.
An index by areas of responsibility; the recommended reading order is at the end.
Working rules for the repository are in [../AGENTS.md](../AGENTS.md).
Owner decisions are in [product-decisions.md](product-decisions.md).

## Architecture

| Document | What it covers | Status |
|---|---|---|
| [overview.md](architecture/overview.md) | purpose, components (C4 L1), data flows, constraints | Up to date |
| [contexts.md](architecture/contexts.md) | bounded contexts, ubiquitous language, dependency map and import rules | Up to date |
| [domain-model.md](architecture/domain-model.md) | aggregates, value objects, domain events, invariants | Up to date |
| [ports.md](architecture/ports.md) | Go port contracts: LLM, STT, TTS, VAD, audio, repositories | Up to date |
| [engines.md](architecture/engines.md) | engine Factory/Registry, profiles, capabilities, explicit registration | Up to date |
| [audio-pipeline.md](architecture/audio-pipeline.md) | voice loop: capture → VAD → STT → LLM → TTS → playback, barge-in/arbiter, events | Up to date (implemented) |
| [persistence.md](architecture/persistence.md) | SQLite storage: ports and adapters, schema, goose migrations, PRAGMA, tests | Up to date |
| [project-structure.md](architecture/project-structure.md) | package tree, composition root, build entry points (desktop implemented; server planned; integrations planned) | Up to date |

## Features

| Document | What it covers | Status |
|---|---|---|
| [vision.md](features/vision.md) | VLLM as the "eyes" of the text-only main LLM: screen and webcam; not MVP | Future / backlog |

## Integrations

| Document | What it covers | Status |
|---|---|---|
| [opencode.md](integrations/opencode.md) | Lily as a client of the OpenCode HTTP API: sessions, event stream, API limitations | Up to date |
| [discord.md](integrations/discord.md) | Discord bot in server mode: text and voice (disgo + golibdave/libdave + opus-go), allowlist, Windows-first | Up to date |

## Standards

| Document | What it covers | Status |
|---|---|---|
| [libraries.md](standards/libraries.md) | chosen dependencies and versions, the "minimum dependencies" principle | Up to date |
| [testing.md](standards/testing.md) | test pyramid, table-driven tests, testify, testcontainers under the `integration` tag | Up to date |
| [frontend.md](standards/frontend.md) | TypeScript + React frontend: Zustand, Tailwind, shadcn/ui, Wails bindings/events, settings auto-save, voice UX; planned integrations/i18n | Up to date |

## Design

| Document | What it covers | Status |
|---|---|---|
| [ui-ux.md](design/ui-ux.md) | UI/UX design: principles, screens (chat, settings, voice controls), states, interaction patterns; implemented MVP and planned integrations | Up to date |

## Decisions (ADRs)

| ADR | Decision | Status |
|---|---|---|
| [0001-wails-v3.md](decisions/0001-wails-v3.md) | Wails v3 as the desktop and server shell | Accepted |
| [0002-modular-monolith-ddd.md](decisions/0002-modular-monolith-ddd.md) | modular monolith with DDD boundaries | Accepted |
| [0003-engine-registry.md](decisions/0003-engine-registry.md) | Factory/Registry for STT/TTS/LLM | Accepted |
| [0004-audio-vad-onnx.md](decisions/0004-audio-vad-onnx.md) | local VAD: Silero VAD in ONNX Runtime | Accepted |
| [0005-cgo-audio-build.md](decisions/0005-cgo-audio-build.md) | cgo audio/VAD boundary, per-session ONNX Runtime, model/DLL provisioning, two CI jobs | Accepted |
| [0006-app-tools.md](decisions/0006-app-tools.md) | app tools via LLM function calling (`create_conversation`) | Accepted |
| [0007-barge-in-arbiter.md](decisions/0007-barge-in-arbiter.md) | barge-in with optional LLM arbiter (headphones-first) | Accepted |

## Product decisions

| Document | What it covers | Status |
|---|---|---|
| [product-decisions.md](product-decisions.md) | 13 owner decisions (2026-12-23) and what is left for the future | Up to date |

## Reading order

1. [overview](architecture/overview.md) — system context
2. [contexts](architecture/contexts.md) — boundaries and dependencies
3. [domain-model](architecture/domain-model.md) — aggregates and invariants
4. [ports](architecture/ports.md) — contracts
5. [engines](architecture/engines.md) — engine registry
6. [audio-pipeline](architecture/audio-pipeline.md) — voice loop
7. [persistence](architecture/persistence.md) — SQLite: schema and migrations
8. [project-structure](architecture/project-structure.md) — package tree
9. Standards: [libraries](standards/libraries.md), [testing](standards/testing.md), [frontend](standards/frontend.md), [ui-ux](design/ui-ux.md)
10. Integrations: [opencode](integrations/opencode.md), [discord](integrations/discord.md)
11. Decisions: [ADR-0001](decisions/0001-wails-v3.md), [ADR-0002](decisions/0002-modular-monolith-ddd.md), [ADR-0003](decisions/0003-engine-registry.md), [ADR-0004](decisions/0004-audio-vad-onnx.md), [ADR-0005](decisions/0005-cgo-audio-build.md), [ADR-0006](decisions/0006-app-tools.md), [ADR-0007](decisions/0007-barge-in-arbiter.md)
12. [product-decisions](product-decisions.md) — owner decisions and future items
13. [vision](features/vision.md) — the future "vision" feature (not MVP)
