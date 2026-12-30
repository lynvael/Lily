# Architecture overview

Status: Current
Scope: system context, principal flows and desktop-only runtime scope. Context boundaries and import
rules: [contexts.md](contexts.md). Domain states and invariants: [domain-model.md](domain-model.md).
Single-dialogue decision: [ADR-0028](../decisions/0028-one-lily-one-history.md).

## Purpose

Lily is a desktop application for text and voice dialogue with AI: pluggable LLM, STT and TTS
engines and local VAD. One Go module `github.com/lynvael/Lily` on Wails v3, a modular monolith
with DDD boundaries in one process
([ADR-0002 modular monolith](../decisions/0002-modular-monolith-ddd.md)); drivers and outbound
adapters live outside the bounded contexts. Lily has one dialogue and one sidebar shell; external
integrations (OpenCode, Discord) are planned, not implemented; `internal/integrations` holds only
the root channel contract
([domain-model.md](domain-model.md#integration-contract-root-only)).

## System context (C4 L1)

```text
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
                        │            └────────────► SQLite lily-dialogue.db
                        │                          (single dialogue, stats, spool)
                        └─────────────────────────► ONNX Runtime (Silero VAD, local)
```

Outside the system are model providers and OS audio devices. Local state: SQLite
`lily-dialogue.db` for the single dialogue history, global usage ledger and voice event spool
([persistence.md](persistence.md)); JSON under `%APPDATA%\Lily` for settings, profiles and scalar
config, plus rotating JSON Lines `lily.log`
([runtime.md](runtime.md), [settings-contracts.md](settings-contracts.md)); secrets in the OS
keyring with `.env`/environment fallback, precedence `process env > keyring > .env`
([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)). Future vision is not
being built ([features/vision.md](../features/vision.md)).

## Principal flows

### Text chat

1. UI → `ui.ChatService` → bootstrap `turnCoordinator.SendText` → Lily `SendMessages` →
   `conversation/app.SendMessage`: validate the active `ModelProfile` and build the chat model
   before writing; under admission reject if any reply is active (`ErrGenerationInProgress`, no
   queue); build one `domain.Turn` and `BeginTurn` atomically inserts the user message(s) plus
   pending reply. Validation/model-build/write failure leaves no turn
   ([conversation-contracts.md](conversation-contracts.md#sendmessages-use-case)).
2. Before streaming, the request budget is planned through the separate lightweight context
   reader (`ContextGroups`, completion-only bounded pages, whole groups newest → oldest; no whole
   history load; absent window = no trimming; `ErrContextBudgetExhausted` when nothing fits)
   ([conversation-contracts.md](conversation-contracts.md#chat-history-context-budget),
   [ADR-0014](../decisions/0014-llm-context-budget.md)).
3. `ReplyStarted` is emitted after the turn is committed; deltas stream as `reply.delta`;
   accepted reasoning as `reply.reasoning`; a versioned ordered activity index (`reply.activity`)
   drives the activity UI and speech-eligibility signals
   ([ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)). Streaming
   checkpoints update only the active reply row/children. One synchronized terminal claim decides
   completion, failure or cancellation; terminal state, artifacts and `ReplyStats` commit in one
   transaction; the `turnCoordinator` emits every event to the UI once and to the voice handler
   for both text and STT origins
   ([conversation-contracts.md](conversation-contracts.md#stream-emission-and-terminal-claim)).
4. App tools run in standalone `internal/tools` via `conversation/ports.ToolExecutor`; the
   default registry is empty (no built-in tool, no create/move side effect). `CancelReply` takes
   the expected `replyID`; stale/terminal IDs are no-ops. Startup `RecoverInterrupted` marks an
   unfinished active reply failed with `"interrupted by restart"`, keeping the accepted batch.
5. UI history is read through `ChatService.GetHistory(cursor, direction, limit)`: bounded `seq`
   keyset pages (opaque cursor, default 50, max 200, stable under appends, never full history);
   the newest page is reconciled on `reply.started` and terminal events.

### Voice loop

1. A sequenced, target-free mic intent (`VoiceService.SetMicIntent(sequence, enabled)`) drives
   one `voice/app.Service`; capture opens on `audioInputDevice` (read once per open) and never
   falls back to another microphone. When voice is unavailable (`available=false`) capture and
   device listing/monitor are unavailable, while text replies can still speak if TTS and audio
   output are wired.
2. Pipeline: always-on progressive Sparse→Speex AEC (no feature flag; noise suppression toggle
   and 0–40 dB ceiling are the only user DSP controls) → 16 kHz mono frames → Silero VAD (one
   detector per session) → STT → dialogue port → Lily `SendMessages` → shared reply stream →
   speech eligibility (first technical round streams and flushes at a tool boundary; later rounds
   speak only confirmed final text; [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md))
   → phrase split (`ttsPhraseLimitRunes`, default 120, sentence boundaries;
   [ADR-0018](../decisions/0018-tts-phrase-limit.md)) → TTS (`omnivoice` streams PCM by default) →
   playback on `audioOutputDevice` (explicit device failure retries once with the system default).
   TTS applies to both text and voice replies whenever `lilyVoiceEnabled` is on, independent of
   microphone state; off/unreadable is fail-closed (no TTS provider, playback or TTS usage).
   Contracts: [audio-pipeline.md](audio-pipeline.md),
   [echo-cancellation.md](echo-cancellation.md),
   [ADR-0013](../decisions/0013-echo-cancellation.md).
3. Barge-in is hands-free with `bargeIn` enabled (default on for fresh and legacy-missing
   settings; explicit saved `false` = half-duplex; item 64): a phrase during `speaking` is
   captured and transcribed; discarded speech, no speech detected or STT failure returns to
   `speaking` without cancelling the reply. A transcript yields immediately without a configured
   arbiter, otherwise Lily's optional policy (`arbiterProfileId`) arbitrates
   `yield`/`continue`/`retort` (failure, timeout, low confidence, refusal or invalid answer
   yields). Mic off stops only capture, transcription and sending speech, never the reply, TTS or
   playback. Accepted text and voice turns share one admission barrier: a new turn is rejected
   while a reply is active (no queue); an accepted typed send after a terminal reply retires
   residual playback before the new turn speaks; stale voice STT/sends/acks cannot affect the
   newer reply. Presentation events use a bounded queue (256 in memory + 768 in the SQLite spool,
   cleared at startup) and only `voice.state`/`voice.transcript`/`voice.interruption` can enter
   the spool; reply events, live reasoning/tool/activity and mic levels bypass it. Details —
   [barge-in.md](barge-in.md),
   [ADR-0007](../decisions/0007-barge-in-arbiter.md),
   [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md),
   [ADR-0010](../decisions/0010-decision-model-arbiter.md),
   [ADR-0024](../decisions/0024-one-lily-entity.md). Wake-word is future; voice settings are owned
   by [settings-contracts.md](settings-contracts.md).

### Global usage and statistics

1. `conversation/app` times model steps and tool executions and accumulates provider-reported
   token usage, never estimated from text ([engines.md](engines.md)). `ReplyStats` saves with the
   reply; `UsageEntry` records go through `UsageRecorder` detached (2 s context, best-effort)
   against the assistant message ID; terminal events carry `Stats`.
2. `voice/app` records STT requests, TTS phrases and attempted interruptions off the loop
   (detached 2 s; `Stop` flushes; attribution in [statistics.md](statistics.md) without any
   conversation id). `usage/app.Service` validates, computes micro-USD cost and appends in one
   transaction (absent price = unpriced, explicit `0` = free; per-message costs require every LLM
   step priced). The ledger is global and strictly append-only across the dialogue lifetime; no
   move-time re-attribution exists
   ([ADR-0016](../decisions/0016-dialogue-statistics.md),
   [ADR-0020](../decisions/0020-per-message-statistics.md)).
3. UI: `ChatService` maps `MessageStats` and per-page `MessageCosts`; `UsageService` serves
   global all-time `GetUsageSummary` and bounded `GetUsageMessages` detail over a history page
   ([statistics.md](statistics.md#per-message-report-and-ui-dtos),
   [design/statistics.md](../design/statistics.md)).

### Journal window

Sidebar `Journal` or `Ctrl+Shift+L` opens a separate named Wails window `"journal"`
(`/journal.html`; sizing in [design/journal.md](../design/journal.md)). Closing the main window
quits the app; closing the Journal does not. It polls `lily.log`/`lily.log.1` through
`JournalService` (no new Wails events) and shares the stderr/file recording level, locked by
`.env`/environment `LILY_LOG_LEVEL`. Contracts — [journal.md](journal.md);
[ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md).

### External integrations (contract only)

`internal/integrations` is the root channel contract (`ChannelKind`,
`ChannelRef{Kind, ExternalRef}`, `ChannelResponder.SendText`); no runtime, bindings, adapters,
consumers, registry, permission wiring or voice exists, and `go.mod` has none of `disgo`,
`golibdave`, `opus-go`, `testcontainers-go`.

- **OpenCode** — planned model-invoked `tools.Tool` subagent, not a channel or turn driver; owns
  its project selection and keeps its own session and dialogue window (Lily has no project model)
  ([integrations/opencode.md](../integrations/opencode.md)).
- **Discord** — planned channel (turns via Lily `SendMessages`, outbound via
  `ChannelResponder.SendText`), designed around `disgo` + `godave/golibdave` + `opus-go`; voice is
  design only; its server/headless mode was dropped (2026-12-24)
  ([integrations/discord.md](../integrations/discord.md)).

## Desktop-only runtime scope

Desktop is the only runtime mode (implemented, Wails v3 with CGO): window, embedded frontend, local
audio devices, all engines and settings. Server/headless mode is out of scope — dropped by the
owner on 2026-12-24: not implemented, no `server` build tag, and no second driver/runtime is
planned. Build and CI are CGO-only
([ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md)); `!cgo` stubs compile unit
tests and report voice unavailable. Toolchain, ONNX Runtime provisioning, packaging,
startup/shutdown order, database path and legacy guard are owned by [runtime.md](runtime.md);
code placement by [project-structure.md](project-structure.md).

## Verification and pending gates

- P3/P6 owner-hardware verification of the combined Sparse→Speex hybrid remains pending (item 64);
  `EchoGateEnforce` stays rejected and the echo-dominance gate stays Shadow-only and off under the
  hybrid ([echo-cancellation.md](echo-cancellation.md), [barge-in.md](barge-in.md),
  [testing-voice.md](../standards/testing-voice.md)).
- Flows are contract-tested at port boundaries ([testing.md](../standards/testing.md)); the
  real-provider suite is manual only
  ([ADR-0021](../decisions/0021-real-provider-integration-tests.md)). Single-dialogue, reply
  activity and speech eligibility have automated and mock/fake voice checks; real providers, audio
  hardware, native desktop shell and a live/user database are unverified
  ([conversation-contracts.md](conversation-contracts.md#verification-and-pending-gates),
  [persistence.md](persistence.md#verification-and-pending-gates),
  [audio-pipeline.md](audio-pipeline.md#verification-and-pending-gates)).

## References

- [contexts.md](contexts.md), [domain-model.md](domain-model.md), [ports.md](ports.md),
  [project-structure.md](project-structure.md), [runtime.md](runtime.md),
  [persistence.md](persistence.md), [engines.md](engines.md)
- Contracts: [conversation-contracts.md](conversation-contracts.md),
  [voice-contracts.md](voice-contracts.md), [settings-contracts.md](settings-contracts.md),
  [statistics.md](statistics.md), [journal.md](journal.md)
- [product-decisions.md](../product-decisions.md),
  [ADR-0002 modular monolith](../decisions/0002-modular-monolith-ddd.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
