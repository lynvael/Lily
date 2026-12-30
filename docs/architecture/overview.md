# Architecture overview

Status: Current
Scope: system context, principal flows and desktop-only runtime scope. Context boundaries and import
rules: [contexts.md](contexts.md). Domain states and invariants: [domain-model.md](domain-model.md).

## Purpose

Lily is a desktop application for text and voice dialogue with AI: pluggable LLM, STT and TTS
engines and local VAD. One Go module `github.com/lynvael/Lily` on Wails v3, a modular monolith
with DDD boundaries in one process
([ADR-0002 modular monolith](../decisions/0002-modular-monolith-ddd.md)); drivers and outbound
adapters live outside the bounded contexts. External integrations (OpenCode, Discord) are planned,
not implemented; `internal/integrations` holds only the root channel contract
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
                        │            └────────────► SQLite (history, statistics, event spool)
                        └─────────────────────────► ONNX Runtime (Silero VAD, local)
```

Outside the system are model providers and OS audio devices. Local state: SQLite for history,
statistics, the append-only usage ledger and the voice event spool
([persistence.md](persistence.md)); JSON under `%APPDATA%\Lily` for settings, profiles and scalar
config, plus rotating JSON Lines `lily.log`
([runtime.md](runtime.md), [settings-contracts.md](settings-contracts.md)); secrets in the OS
keyring with `.env`/environment fallback, precedence `process env > keyring > .env`
([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)). Future vision is not
being built ([features/vision.md](../features/vision.md)).

## Principal flows

### Text chat

1. UI → `conversation/app.Service.SendMessage` (or `SendUserMessages`: separate user messages in
   order before one assistant reply): validate the active `ModelProfile` and build the chat model
   before writing, append the message(s), begin the assistant placeholder, save once
   ([conversation-contracts.md](conversation-contracts.md#sendmessages-use-case)).
2. Before streaming, the request is fitted to the model's context window (`context_window`; absent
   or `<= 0` = no trimming): whole user-turn units newest → oldest, the transient
   tool-call/tool-result tail never trimmed, `ErrContextBudgetExhausted` when nothing fits
   ([conversation-contracts.md](conversation-contracts.md#chat-history-context-budget),
   [ADR-0014](../decisions/0014-llm-context-budget.md)).
3. Deltas stream as `ReplyDelta`; accepted reasoning fragments as `reply.reasoning`; a versioned
   ordered activity index (`reply.activity`) drives the activity UI and speech-eligibility signals
   ([ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)). One dialogue has
   one active generation; one synchronized terminal claim decides completion, failure or
   cancellation
   ([conversation-contracts.md](conversation-contracts.md#stream-emission-and-terminal-claim)).
4. App tools run in standalone `internal/tools` via `conversation/ports.ToolExecutor`. A successful
   `create_conversation` call atomically moves the current exchange to a new conversation in one
   SQLite transaction, streams `conversation.created` and continues the same reply there
   ([ADR-0023](../decisions/0023-move-exchange-on-create-conversation.md),
   [ADR-0025](../decisions/0025-standalone-tools.md)). Startup `RecoverInterruptedGenerations`
   marks stuck `pending`/`streaming` replies `failed` with `"interrupted by restart"`.

### Voice loop

1. A sequenced mic intent (`VoiceService.SetMicIntent`) targets one `voice/app.Service`; capture
   opens on `audioInputDevice` (read once per open) and never falls back to another microphone.
2. Pipeline: always-on linear AEC (vendored SpeexDSP; noise suppression toggle and 0–40 dB ceiling
   are the only user DSP controls) → 16 kHz mono frames → Silero VAD (one detector per session) →
   STT → dialogue port → Lily `SendMessages` → streaming reply → speech eligibility (first
   technical round streams and flushes at a tool boundary; later rounds speak only confirmed final
   text; [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)) → phrase
   split (`ttsPhraseLimitRunes`, default 120, sentence boundaries;
   [ADR-0018](../decisions/0018-tts-phrase-limit.md)) → TTS (`omnivoice` streams PCM by default) →
   playback on `audioOutputDevice` (explicit device failure retries once with the system default).
   Contracts: [audio-pipeline.md](audio-pipeline.md),
   [echo-cancellation.md](echo-cancellation.md),
   [ADR-0013](../decisions/0013-echo-cancellation.md).
3. Barge-in is hands-free with `bargeIn` enabled (default on for fresh and legacy-missing
   settings; explicit saved `false` = half-duplex fallback; item 64): a phrase during `speaking` is
   captured and transcribed; discarded speech, no speech detected or STT failure returns to
   `speaking` without cancelling the reply. A transcript yields immediately without a configured
   arbiter, otherwise Lily's optional policy (`arbiterProfileId`) arbitrates
   `yield`/`continue`/`retort` (failure, timeout, low confidence, refusal or invalid answer
   yields). Mic off stops only capture, transcription and sending speech, never the reply, TTS or
   playback. Presentation events use a bounded queue (256 in memory + 768 in the SQLite spool,
   cleared at startup); live reasoning, tool snapshots and activity bypass it. Details —
   [barge-in.md](barge-in.md),
   [ADR-0007](../decisions/0007-barge-in-arbiter.md),
   [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md),
   [ADR-0010](../decisions/0010-decision-model-arbiter.md),
   [ADR-0024](../decisions/0024-one-lily-entity.md). Wake-word is future; voice settings are owned
   by [settings-contracts.md](settings-contracts.md).

### Dialogue statistics and metering

1. `conversation/app` times model steps and tool executions and accumulates provider-reported
   token usage, never estimated from text ([engines.md](engines.md)). `ReplyStats` saves with the
   reply; `UsageEntry` records go through `UsageRecorder` detached (2 s context, best-effort);
   terminal events carry `Stats`.
2. `voice/app` records STT requests, TTS phrases and attempted interruptions off the loop
   (detached 2 s; `Stop` flushes; attribution in [statistics.md](statistics.md)).
   `usage/app.Service` validates, computes micro-USD cost and appends in one transaction (absent
   price = unpriced, explicit `0` = free; per-message costs require every LLM step priced); a move
   re-attributes moved records and records reply steps at the destination
   ([ADR-0016](../decisions/0016-dialogue-statistics.md),
   [ADR-0020](../decisions/0020-per-message-statistics.md)).
3. UI: `ChatService` maps `MessageStats` and `MessageCosts`; `UsageService` serves
   `GetDialogueUsage` and `GetDialogueMessages`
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

- **OpenCode** — planned model-invoked `tools.Tool` subagent, not a channel or turn driver; keeps
  its own session and dialogue window ([integrations/opencode.md](../integrations/opencode.md)).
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
startup/shutdown order and logging sinks are owned by [runtime.md](runtime.md); code placement by
[project-structure.md](project-structure.md).

## Verification and pending gates

- P3/P6 owner-hardware verification of the combined Sparse→Speex hybrid remains pending (item 64);
  `EchoGateEnforce` stays rejected and the echo-dominance gate stays Shadow-only and off under the
  hybrid ([echo-cancellation.md](echo-cancellation.md), [barge-in.md](barge-in.md),
  [testing-voice.md](../standards/testing-voice.md)).
- Flows are contract-tested at port boundaries ([testing.md](../standards/testing.md)); the
  real-provider suite is manual only
  ([ADR-0021](../decisions/0021-real-provider-integration-tests.md)). Reply activity and speech
  eligibility (item 65) have automated and mock/fake voice checks; real providers, audio hardware,
  native desktop shell and a live database are unverified
  ([conversation-contracts.md](conversation-contracts.md#verification-and-pending-gates),
  [audio-pipeline.md](audio-pipeline.md#verification-and-pending-gates)).

## References

- [contexts.md](contexts.md), [domain-model.md](domain-model.md), [ports.md](ports.md),
  [project-structure.md](project-structure.md), [runtime.md](runtime.md),
  [persistence.md](persistence.md), [engines.md](engines.md)
- Contracts: [conversation-contracts.md](conversation-contracts.md),
  [voice-contracts.md](voice-contracts.md), [settings-contracts.md](settings-contracts.md),
  [statistics.md](statistics.md), [journal.md](journal.md)
- [product-decisions.md](../product-decisions.md),
  [ADR-0002 modular monolith](../decisions/0002-modular-monolith-ddd.md)
