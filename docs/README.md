# Lily documentation

Status: Current — desktop MVP implemented with one Lily dialogue (`lily-dialogue.db`); integrations
planned; server/headless mode is out of scope (owner decision 2026-12-24).
Scope: catalog of every document with status; onboarding reading order.
Rules, commands and task routing: [AGENTS.md](../AGENTS.md).

## How to use this catalog

Agents: follow the task routing in [AGENTS.md](../AGENTS.md) and open the owning document
directly; this catalog confirms what exists and its status. Humans joining the project follow the
reading order at the end. Documents state their own status and scope; each fact has one owner
per [documentation.md](standards/documentation.md).

## Current architecture

Status: Current for all 17 documents.

| Document | Owns |
|---|---|
| [overview](architecture/overview.md) | System context, flows, desktop-only scope |
| [contexts](architecture/contexts.md) | Contexts, ubiquitous language, dependency rules, ownership |
| [domain-model](architecture/domain-model.md) | Aggregates, invariants, transaction boundaries |
| [ports](architecture/ports.md) | Port map, cancellation and error semantics, adapter obligations |
| [conversation-contracts](architecture/conversation-contracts.md) | Single dialogue, LLM port, turn/reply streams, tools, reasoning/tool artifacts, reply activity index, keyset history and context reader |
| [voice-contracts](architecture/voice-contracts.md) | Voice interfaces, buffer ownership, service API, event spool |
| [settings-contracts](architecture/settings-contracts.md) | Settings/profile validation, update semantics, secrets, keyring |
| [statistics](architecture/statistics.md) | Global ledger, per-message attribution, pricing, per-message report, paged usage DTOs |
| [journal](architecture/journal.md) | Logging contract, reader guarantees, `JournalService` boundary |
| [engines](architecture/engines.md) | Registry, descriptors, validation, pricing |
| [providers](architecture/providers.md) | Wire protocols, parameters, capabilities, timeouts, redaction |
| [audio-pipeline](architecture/audio-pipeline.md) | Voice lifecycle, segmentation, TTS, cancellation, recovery |
| [echo-cancellation](architecture/echo-cancellation.md) | Progressive Sparse→Speex hybrid, alignment, suppression, Shadow-only gate, hardware gates |
| [barge-in](architecture/barge-in.md) | `bargeIn` trigger, arbiter budget, outcomes, fallback, prompts |
| [persistence](architecture/persistence.md) | Single-dialogue storage, transaction boundaries, compatibility/migration guard, schema |
| [project-structure](architecture/project-structure.md) | Layout, composition root, where to add code |
| [runtime](architecture/runtime.md) | Configuration, startup/shutdown, build constraints, bindings |

## Engineering standards

Status: Current for all seven documents.

| Document | Owns |
|---|---|
| [documentation](standards/documentation.md) | Ownership, document structure, hard rules |
| [libraries](standards/libraries.md) | Dependency policy, choices, native obligations |
| [testing](standards/testing.md) | Levels, patterns, fakes, SQLite strategy, commands |
| [testing-voice](standards/testing-voice.md) | Fixtures, timing, allocations, hybrid contract, hardware verification (P3/P6 pending) |
| [testing-integration](standards/testing-integration.md) | Manual provider suite, safety, secret boundaries |
| [frontend](standards/frontend.md) | FSD-lite modules, bindings, Go contract, security |
| [frontend-state](standards/frontend-state.md) | State ownership, concurrency, stale rejection, retry, recovery |

## Design

Status: Current for all six documents.

| Document | Owns |
|---|---|
| [ui-ux](design/ui-ux.md) | Shared UX: shell, theme, typography, motion, accessibility |
| [chat](design/chat.md) | Chat, Markdown, reply activity, composer, reply stats |
| [settings](design/settings.md) | Tabs, auto-save feedback, parameter forms, write-only secrets |
| [voice](design/voice.md) | Mic, playback, interruption feedback, suppression controls |
| [statistics](design/statistics.md) | Panel, layout modes, resize, charts, Messages block |
| [journal](design/journal.md) | Window layout, filters, keyboard, accessibility, polling |

## Product decisions

[product-decisions.md](product-decisions.md) — Status: Current. Owner register: 66 numbered
decisions, dropped scope, process decisions, unresolved gates.

## Roadmap

[roadmap.md](roadmap.md) — Status: Current. Priority ordering of pending work; gates and acceptance
stay with [product-decisions.md](product-decisions.md) and the linked documents.

## Planned features and integrations

Status: Planned or deferred (see each document); none is implemented. Conversation auto-titles
are withdrawn by [ADR-0028](decisions/0028-one-lily-one-history.md): no conversation title object
exists. Message queue keeps its current no-queue behavior (new sends rejected/unavailable while a
reply is active); its old per-conversation design is obsolete and a future single-dialogue queue
is deferred without a timeline.

| Document | Owns |
|---|---|
| [vision](features/vision.md) | Screen and webcam visual input; not MVP |
| [name-trigger](features/name-trigger.md) | Name trigger; design not started |
| [silent-replies](features/silent-replies.md) | Silent-reply outcome; design not started |
| [message-queue](features/message-queue.md) | Deferred single-dialogue next-message queue; current no-queue behavior; old per-conversation design obsolete |
| [message-undo-redo](features/message-undo-redo.md) | Message-level undo/redo of edits and rollbacks; design not started |
| [localization](features/localization.md) | Russian UI localization (English UI is current); design not started |
| [small-model](features/small-model.md) | Auxiliary small-model setting; conversation auto-title policy withdrawn by ADR-0028 |
| [opencode](integrations/opencode.md) | OpenCode tool/subagent direction, protocol notes, risks |
| [discord](integrations/discord.md) | Discord text/voice mapping, permissions, limitations, security |

## Architecture decision records

| ADR | Title | Status |
|---|---|---|
| [0001](decisions/0001-wails-v3.md) | Wails v3 desktop shell | Accepted (amended) |
| [0002](decisions/0002-modular-monolith-ddd.md) | Modular monolith with DDD boundaries | Accepted |
| [0003](decisions/0003-engine-registry.md) | Factory/registry for STT, TTS, LLM | Accepted |
| [0004](decisions/0004-audio-vad-onnx.md) | Silero VAD on ONNX Runtime | Accepted |
| [0005](decisions/0005-cgo-audio-build.md) | CGO audio/VAD boundary, ONNX Runtime provisioning | Accepted (amended) |
| [0006](decisions/0006-app-tools.md) | App tools via LLM function calling | Accepted (partially superseded by ADR-0023 and ADR-0025; `create_conversation` superseded by ADR-0028) |
| [0007](decisions/0007-barge-in-arbiter.md) | Barge-in with optional arbiter | Accepted (partially superseded; amended by ADR-0013 and item 64) |
| [0008](decisions/0008-voice-playback-and-event-spool.md) | Negotiated playback, persistent event spool | Accepted |
| [0009](decisions/0009-profiles-and-secrets.md) | Engine profiles in the app, keyring secrets | Accepted (amended) |
| [0010](decisions/0010-decision-model-arbiter.md) | Decision-model arbiter, barge-in outcomes | Accepted (amended) |
| [0011](decisions/0011-streaming-tts.md) | Streaming TTS (PCM), incremental playback | Accepted (amended) |
| [0012](decisions/0012-decision-context-budget.md) | Decision-model context window budget | Accepted (amended) |
| [0013](decisions/0013-echo-cancellation.md) | Acoustic echo cancellation with SpeexDSP | Accepted (amended; Sparse→Speex hybrid; P3/P6 pending) |
| [0014](decisions/0014-llm-context-budget.md) | LLM context window budget for chat history | Accepted (amended; context reader clarified by ADR-0028) |
| [0015](decisions/0015-audio-devices-and-mic-monitor.md) | Audio device selection, mic level monitor | Accepted |
| [0016](decisions/0016-dialogue-statistics.md) | Dialogue statistics: metrics, ledger, cost, UI | Accepted (amended; global usage and fresh schema supersede per-conversation parts via ADR-0028) |
| [0017](decisions/0017-journal-window-and-jsonl-log.md) | Journal window, shared log level, JSON Lines log | Accepted (amended) |
| [0018](decisions/0018-tts-phrase-limit.md) | TTS phrase length limit | Accepted |
| [0019](decisions/0019-echo-dominance-gate.md) | Echo-dominance gate before VAD | Accepted (Shadow-only; P3/P6 pending; hybrid evidence unsupported) |
| [0020](decisions/0020-per-message-statistics.md) | Per-message statistics in the statistics panel | Accepted (amended; per-message attribution retained without conversations by ADR-0028) |
| [0021](decisions/0021-real-provider-integration-tests.md) | Real-provider integration test suite | Accepted |
| [0022](decisions/0022-lively-chat-rendering.md) | Lively chat rendering | Accepted (amended by ADR-0027) |
| [0023](decisions/0023-move-exchange-on-create-conversation.md) | Move the active exchange on create_conversation | Superseded by ADR-0028 (historical) |
| [0024](decisions/0024-one-lily-entity.md) | One Lily entity per application | Accepted (amended; per-conversation history parts superseded by ADR-0028) |
| [0025](decisions/0025-standalone-tools.md) | Standalone tools package and executor port | Accepted (implemented; `create_conversation` superseded by ADR-0028) |
| [0026](decisions/0026-voice-capabilities-playback-suppression-and-metering.md) | Independent voice capabilities, playback suppression and conversational metering | Accepted (implemented; conversation targeting removed by ADR-0028) |
| [0027](decisions/0027-reply-activity-and-provider-independent-tts.md) | Reply activity index, compact action UI, provider-independent TTS | Accepted (implemented; deferred direction and open questions unchanged) |
| [0028](decisions/0028-one-lily-one-history.md) | One Lily dialogue, turn history, shared streams and global usage | Accepted (implemented; supersedes ADR-0023 and related per-conversation parts) |

ADR-0019 is Shadow-only developer instrumentation: off by default, no muting, `EchoGateEnforce`
rejected. P3/P6 owner-hardware verification pending — not hardware acceptance; progressive
Sparse→Speex hybrid AEC runs in normal Lily and `bargeIn` defaults on for fresh and missing
settings, explicit saved `false` honored (product decision 64).

## Onboarding reading order

1. [overview](architecture/overview.md) → [contexts](architecture/contexts.md) →
   [domain-model](architecture/domain-model.md) → [ports](architecture/ports.md)
2. Relevant workflow document from the list above, e.g.
   [audio-pipeline](architecture/audio-pipeline.md)
3. [persistence](architecture/persistence.md) → [project-structure](architecture/project-structure.md)
4. Relevant engineering standards from the list above
5. Relevant ADRs and [product-decisions](product-decisions.md)
