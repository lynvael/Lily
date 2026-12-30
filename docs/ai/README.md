# Lily documentation

Status: Current — desktop MVP implemented with one Lily dialogue, MCP tools and ordered system
instructions; OpenCode and Discord planned; server/headless mode out of scope.
Scope: catalog of every agent-facing document, its status and the onboarding reading order.

Working rules, commands and task routing: [AGENTS.md](../../AGENTS.md). Agents should follow that
routing and open the owning document directly; this catalog confirms what exists and where it
lives. Every fact has one owner per [documentation.md](standards/documentation.md).

## Architecture

Status: Current for all 17 documents.

| Document | Owns |
|---|---|
| [overview](architecture/overview.md) | System context, principal flows, desktop-only scope |
| [contexts](architecture/contexts.md) | Contexts, ubiquitous language, dependency rules, ownership |
| [domain-model](architecture/domain-model.md) | Aggregates, invariants, transaction boundaries |
| [ports](architecture/ports.md) | Port map, cancellation and error semantics, adapter obligations |
| [conversation-contracts](architecture/conversation-contracts.md) | Single dialogue, turn and reply streams, tools and bindings, prompt composition, artifacts, history and context budget |
| [voice-contracts](architecture/voice-contracts.md) | Voice interfaces, continuous draft and status API, buffer ownership, service API, event spool |
| [settings-contracts](architecture/settings-contracts.md) | Settings, profile, neutral tool access, MCP configuration and instruction validation, update semantics, secrets |
| [statistics](architecture/statistics.md) | Global ledger, attribution, pricing, per-message reporting |
| [journal](architecture/journal.md) | Logging contract, reader guarantees, Journal boundary |
| [engines](architecture/engines.md) | Engine registry, descriptors, validation, pricing |
| [providers](architecture/providers.md) | Adapter protocols, parameters, capabilities, timeouts, redaction |
| [audio-pipeline](architecture/audio-pipeline.md) | Voice lifecycle, segmentation, continuous draft, TTS, cancellation, recovery |
| [echo-cancellation](architecture/echo-cancellation.md) | Progressive hybrid AEC, alignment, suppression, hardware gates |
| [barge-in](architecture/barge-in.md) | Interruption during reply phases, arbiter budget, outcomes, fallback, prompts |
| [persistence](architecture/persistence.md) | Single-dialogue storage, transaction boundaries, compatibility guard |
| [project-structure](architecture/project-structure.md) | Placement principles, composition root, where code belongs, MCP supporting runtime |
| [runtime](architecture/runtime.md) | Configuration, MCP startup/reload/shutdown, startup and shutdown, build constraints |

## Engineering standards

Status: Current for all seven documents.

| Document | Owns |
|---|---|
| [documentation](standards/documentation.md) | Owned facts, when docs change, structure, writing rules |
| [libraries](standards/libraries.md) | Dependency policy, significant choices, native obligations |
| [testing](standards/testing.md) | Test levels, patterns, fakes, storage strategy, commands |
| [testing-voice](standards/testing-voice.md) | Voice fixtures, timing, allocations, hybrid contract, hardware gates |
| [testing-integration](standards/testing-integration.md) | Manual provider suite, safety, secret boundaries |
| [frontend](standards/frontend.md) | Module boundaries, bindings, Go contract, security |
| [frontend-state](standards/frontend-state.md) | State ownership, concurrency, stale rejection, retry, recovery |

## Design

Status: Current for all six documents.

| Document | Owns |
|---|---|
| [ui-ux](design/ui-ux.md) | Shared shell, theme, typography, motion, accessibility |
| [chat](design/chat.md) | Chat, Markdown, reply activity, composer, reply statistics |
| [settings](design/settings.md) | Tabs, auto-save feedback, parameter forms, write-only secrets |
| [voice](design/voice.md) | Microphone, playback, interruption feedback, suppression controls |
| [statistics](design/statistics.md) | Panel, layout modes, charts, message statistics |
| [journal](design/journal.md) | Window layout, filters, keyboard, accessibility, polling |

## Product decisions and roadmap

- [product-decisions.md](product-decisions.md) — Status: Current. Owner register: numbered
  decisions, dropped scope, process decisions and unresolved gates.
- [roadmap.md](roadmap.md) — Status: Current. Priority order of pending work; gates and acceptance
  stay with product decisions and the owning documents.

## Planned features and integrations

Status: Planned or deferred unless noted; no listed ordinary-turn feature is implemented.

| Document | Owns |
|---|---|
| [vision](features/vision.md) | Screen and webcam visual input; not MVP |
| [name-trigger](features/name-trigger.md) | Answer when called by name; design not started |
| [silent-replies](features/silent-replies.md) | Ordinary-turn silent-reply outcome; design not started (barge-in `silence` is current, ADR-0034) |
| [message-queue](features/message-queue.md) | Deferred single-dialogue queue; current no-queue behavior |
| [message-undo-redo](features/message-undo-redo.md) | Message-level undo/redo; design not started |
| [localization](features/localization.md) | Russian UI localization; English UI current |
| [small-model](features/small-model.md) | Auxiliary small-model setting; auto-titles withdrawn by ADR-0028 |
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
| [0009](decisions/0009-profiles-and-secrets.md) | Engine profiles in the app, keyring secrets | Accepted (amended; `config.json` also holds MCP servers, profile secrets unchanged) |
| [0010](decisions/0010-decision-model-arbiter.md) | Decision-model arbiter, barge-in outcomes | Accepted (amended) |
| [0011](decisions/0011-streaming-tts.md) | Streaming TTS (PCM), incremental playback | Accepted (amended) |
| [0012](decisions/0012-decision-context-budget.md) | Decision-model context window budget | Accepted (amended) |
| [0013](decisions/0013-echo-cancellation.md) | Acoustic echo cancellation with SpeexDSP | Accepted (amended; Sparse→Speex hybrid; P3/P6 pending) |
| [0014](decisions/0014-llm-context-budget.md) | LLM context window budget for chat history | Accepted (amended; context reader clarified by ADR-0028; instructions included, tools never dropped by ADR-0029) |
| [0015](decisions/0015-audio-devices-and-mic-monitor.md) | Audio device selection, mic level monitor | Accepted |
| [0016](decisions/0016-dialogue-statistics.md) | Dialogue statistics: metrics, ledger, cost, UI | Accepted (amended; global usage and fresh schema supersede per-conversation parts via ADR-0028) |
| [0017](decisions/0017-journal-window-and-jsonl-log.md) | Journal window, shared log level, JSON Lines log | Accepted (amended; Journal backend and window orchestration placement partially superseded by ADR-0031) |
| [0018](decisions/0018-tts-phrase-limit.md) | TTS phrase length limit | Accepted |
| [0019](decisions/0019-echo-dominance-gate.md) | Echo-dominance gate before VAD | Withdrawn (removed by item 68; historical) |
| [0020](decisions/0020-per-message-statistics.md) | Per-message statistics in the statistics panel | Accepted (amended; per-message attribution retained without conversations by ADR-0028) |
| [0021](decisions/0021-real-provider-integration-tests.md) | Real-provider integration test suite | Accepted |
| [0022](decisions/0022-lively-chat-rendering.md) | Lively chat rendering | Accepted (amended by ADR-0027) |
| [0023](decisions/0023-move-exchange-on-create-conversation.md) | Move the active exchange on create_conversation | Superseded by ADR-0028 (historical) |
| [0024](decisions/0024-one-lily-entity.md) | One Lily entity per application | Accepted (amended; per-conversation history parts superseded by ADR-0028) |
| [0025](decisions/0025-standalone-tools.md) | Standalone tools package and executor port | Accepted (implemented; `create_conversation` superseded by ADR-0028) |
| [0026](decisions/0026-voice-capabilities-playback-suppression-and-metering.md) | Independent voice capabilities, playback suppression and conversational metering | Accepted (implemented; conversation targeting removed by ADR-0028; reconcile placement partially superseded by ADR-0031) |
| [0027](decisions/0027-reply-activity-and-provider-independent-tts.md) | Reply activity index, compact action UI, provider-independent TTS | Accepted (implemented; MCP metadata by ADR-0029; deferred direction and open questions unchanged) |
| [0028](decisions/0028-one-lily-one-history.md) | One Lily dialogue, turn history, shared streams and global usage | Accepted (implemented; supersedes ADR-0023 and related per-conversation parts) |
| [0029](decisions/0029-mcp-tools-and-system-instructions.md) | MCP tools, trust and ordered system instructions | Accepted (implemented; amends ADR-0009, ADR-0014, ADR-0027; placement amended by ADR-0030; global switch/generation/registry ownership partially superseded by ADR-0036) |
| [0030](decisions/0030-mcp-supporting-runtime.md) | MCP as a supporting runtime | Accepted (implemented; `internal/mcp` is a supporting runtime, not a context; global switch/generation/registry ownership partially superseded by ADR-0036) |
| [0031](decisions/0031-hybrid-composition-boundaries.md) | Strict composition root, directed adapters, desktop packages, turns and voice preferences | Accepted (implemented; supersedes ADR-0017 placement; strict root final) |
| [0032](decisions/0032-frontend-fsd-pages-first.md) | Pages-first strict FSD frontend | Accepted (2026-12-30); phased |
| [0033](decisions/0033-frontend-zod-validation.md) | Zod for frontend validation | Accepted (2026-12-30); phased |
| [0034](decisions/0034-silence-barge-in-outcome.md) | Silence as a barge-in outcome | Accepted (2026-12-30) |
| [0035](decisions/0035-native-desktop-tools.md) | Native desktop tools under the global tool switch | Accepted (2026-12-30) |
| [0036](decisions/0036-neutral-global-tool-access.md) | Neutral global tool access and peer tool sources | Accepted (2026-12-30); composition, access gating, peer sources and binding placement moved to ADR-0037, and MCP UI global-switch compatibility entry point plus MCP snapshot global flag removed by ADR-0037 |
| [0037](decisions/0037-toolpool-package.md) | Tool pool package and removal of the MCP global switch surface | Accepted (2026-12-30); partially supersedes ADR-0036 |
| [0038](decisions/0038-manual-microphone-sensitivity.md) | Manual microphone sensitivity for speech start | Accepted (2026-12-30) |
| [0039](decisions/0039-continuous-voice-draft.md) | Continuous voice draft and interruption during replies | Accepted (2026-12-30) |

Echo cancellation and interruption policy: the echo-dominance gate and its diagnostics were
removed (item 68; ADR-0019 is historical); P3/P6 owner-hardware verification of the combined
Sparse→Speex hybrid is pending, not hardware acceptance, and the echo-only criterion (no VAD
speech start, no STT request) remains. Barge-in defaults on for fresh and legacy-missing
settings; an explicit saved `false` is honored (decision 64).

## Onboarding reading order

1. [overview](architecture/overview.md) → [contexts](architecture/contexts.md) →
   [domain-model](architecture/domain-model.md) → [ports](architecture/ports.md)
2. Relevant workflow document, for example [audio-pipeline](architecture/audio-pipeline.md)
3. [persistence](architecture/persistence.md) → [project-structure](architecture/project-structure.md)
4. Relevant engineering standards
5. Relevant ADRs and [product-decisions](product-decisions.md)
