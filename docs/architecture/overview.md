# Architecture overview

Status: Current
Scope: system context, principal flows and desktop-only runtime scope. Context boundaries and import
rules: [contexts.md](contexts.md). Domain states and invariants: [domain-model.md](domain-model.md).

## Purpose

Lily is an application for text and voice dialogue with AI: pluggable LLM, STT and TTS engines and
local VAD. The product is a single Go module `github.com/lynvael/Lily`; the runtime mode is desktop
on Wails v3. The architectural shape is a modular monolith with DDD boundaries inside one process
([ADR-0002 modular monolith](../decisions/0002-modular-monolith-ddd.md)); drivers and outbound
adapters live outside the bounded contexts.

External integrations (OpenCode, Discord) are planned, not implemented; `internal/integrations`
exists only as the root channel contract (`ChannelKind`, `ChannelRef{Kind, ExternalRef}`,
`ChannelResponder.SendText` outbound text). A headless/server mode (a Wails server build) is out
of scope — dropped by the owner on 2026-12-24. The build and CI contract
is CGO-only ([ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md)); `!cgo` stubs remain
for cross-platform unit tests only.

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

Outside the system are the model providers, the future OpenCode/Discord services and OS audio
devices. Locally Lily keeps its own state: SQLite for conversation history, per-reply statistics,
the append-only usage ledger and the voice event spool ([persistence.md](persistence.md)); JSON
files under `%APPDATA%\Lily` for settings, engine profiles and scalar config, plus the rotating
JSON Lines log `lily.log` ([runtime.md](runtime.md), [settings-contracts.md](settings-contracts.md));
secrets live in the OS keyring with `.env`/environment fallback, precedence
`process env > keyring > .env` ([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)).
Future vision (a vision model as the eyes of a text-only main LLM) is not being built
([features/vision.md](../features/vision.md)).

## Principal flows

Each flow summarizes coordination; the linked contract owns the details.

### Text chat

1. The UI calls a bound Wails service → `conversation/app.Service.SendMessage` (or
   `SendUserMessages`: separate user messages in order before one assistant reply). The service
   validates the active `ModelProfile` and builds the chat model before writing (profile through
   `ProfileProvider`; the factory resolves it from the catalog on every `Build`), appends the user
   message(s), begins the assistant reply placeholder and saves once.
2. Before streaming, the request is fitted to the model's context window (`context_window` profile
   param; absent or `<= 0` = no trimming): whole user-turn units newest → oldest, the transient
   tool-call/tool-result tail never trimmed, the output reserve clamps `max_tokens`, and
   `ErrContextBudgetExhausted` is returned before any model call when nothing fits
   ([ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)).
3. Deltas stream as `ReplyDelta`; reasoning fragments stream as `reply.reasoning` (accepted
   fragment only) and are stored on the assistant message. The reply keeps a versioned ordered
   activity index (rounds, commentary/action entries, observed timing, trusted tool metadata;
   `reply.activity`) that drives the compact activity UI and speech-eligibility signals; it is
   presentation metadata and never replayed or budgeted
   ([ADR-0027 reply activity](../decisions/0027-reply-activity-and-provider-independent-tts.md)).
   One dialogue has one active generation;
   one synchronized terminal claim decides completion, failure or cancellation
   ([conversation-contracts.md](conversation-contracts.md#stream-emission-and-terminal-claim)).
4. App tools (function calling): definitions, registry, validation and execution live in
   standalone `internal/tools`; the built-in MVP tool is `create_conversation`, invoked by
   `conversation/app` through `conversation/ports.ToolExecutor` (bootstrap bridge) in a bounded
   loop and recorded on the assistant message. A successful call atomically moves the
   current exchange (turn user messages + streaming reply) from the origin to a new conversation in
   one SQLite transaction, streams `conversation.created` with the move metadata, and continues the
   same reply in the destination; earlier origin messages stay and an empty origin is deleted
   ([ADR-0006 app tools](../decisions/0006-app-tools.md),
   [ADR-0025 standalone tools](../decisions/0025-standalone-tools.md),
   [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md));
   transient provider protocol messages are never persisted.
5. Startup: after migrations and before services/UI, `RecoverInterruptedGenerations` marks
   replies left `pending`/`streaming` by a previous process as `failed` with reason
   `"interrupted by restart"`; corrupt conversations are logged and skipped, a list failure is
   fatal.

### Voice loop

1. The user turns the microphone on with a sequenced intent
   (`VoiceService.SetMicIntent(sequence, conversationID)`; empty ID turns it off); one
   `voice/app.Service` instance owns one voice session. New conversations come from the
   `create_conversation` tool or the UI action. Capture opens on `audioInputDevice` (empty = system
   default, read once per microphone open); an open failure is reported and never falls back to
   another microphone.
2. Capture runs through always-on linear acoustic echo cancellation (vendored SpeexDSP; the noise
   suppression toggle and 0–40 dB ceiling are the only user DSP controls), resamples to 16 kHz
   mono frames, then Silero VAD (ONNX, one detector per session) segments speech → STT → the
   dialogue port → Lily shared `SendMessages` entry (per-turn prompt composer) → streaming LLM
   reply (tools and history budget) → speech eligibility (first technical round streams and
   flushes at a tool boundary with playback open; later rounds speak only the confirmed final text
   after successful completion; [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md))
   → phrase splitting
   (`ttsPhraseLimitRunes`, default 120, sentence boundaries only; remainder flushed at reply end;
   [ADR-0018 TTS phrase limit](../decisions/0018-tts-phrase-limit.md)) → TTS (`omnivoice` streams
   PCM by default, one-shot WAV optional) → playback on `audioOutputDevice` (converted to the
   negotiated format; an explicit device failure retries once with the system default). The UI
   stays on chat and consumes the usual `reply.*` events and live voice reply activity; a
   `conversation.created` exchange move
   follows the destination (turn ownership and, unless the user navigated elsewhere, the voice
   target). Details — [audio-pipeline.md](audio-pipeline.md),
   [echo-cancellation.md](echo-cancellation.md),
   [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md).
3. Barge-in is in the MVP and hands-free with `bargeIn` enabled (default on for fresh and
   legacy-missing settings; explicit saved `false` = half-duplex fallback where frames during
   `speaking` are dropped; item 64).
   With it on and the mic on, a phrase during `speaking` is transcribed and yields immediately or
   goes through Lily's optional decision-model interruption policy (`arbiterProfileId`):
   `yield`/`continue`/`retort`, where Lily resolves failure, timeout, low confidence, refusal or
   an invalid answer to `yield`; voice executes the outcome and records usage. Mic off
   only stops capture, transcription and sending speech; it never cancels the current reply, TTS or
   playback. Presentation events use a bounded queue (256 in memory + up to 768 in the SQLite
   spool, cleared at startup; priority for `voice.state`, committed move notifications and terminal
   reply events); live reasoning, tool snapshots and activity bypass the spool through an
   out-of-band sink. Details —
   [barge-in.md](barge-in.md); decisions —
   [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
   [ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md),
   [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
   [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md). MVP voice
   settings: playback volume, `bargeIn`, noise suppression toggle + dB ceiling, speech phrase
   limit, free-text TTS voice, arbiter prompts (snapshotted by Lily); wake-word is future.

### Dialogue statistics and metering

1. During a reply `conversation/app` times model steps (TTFT: request start → first non-empty
   text or tool call; duration: stream end) and tool executions, and accumulates provider-reported
   token usage (the OpenAI adapter requests `stream_options.include_usage` with one retry without
   it if rejected; usage is never estimated from text — [engines.md](engines.md)). At the terminal
   transition one `ReplyStats` snapshot saves with the reply in the same SQLite transaction;
   model/tool `UsageEntry` records go through `UsageRecorder` detached with a 2 s context,
   best-effort; terminal events carry `Stats` (no new event kind).
2. `voice/app` records one entry per STT request, TTS phrase and attempted Lily interruption
   resolution off the loop (detached 2 s context; `Stop` flushes); Lily resolves decision,
   duration, tokens and detail, voice records them. Records carry attribution: TTS → assistant
   reply, decision → interrupted assistant reply plus decision detail, STT → user message via a
   deferred
   hold released unattributed on any drop, error, cancellation, overflow, `DisableMic`, `Stop` or
   aborted send. The bootstrap `usageAdapter` resolves model name and USD price snapshot;
   `usage/app.Service` validates, computes micro-USD cost and appends in one transaction (absent
   price = unpriced, explicit `0` = free; per-message costs require every LLM step priced). A
   committed exchange move re-attributes existing records of moved message IDs to the destination
   and records all reply steps there ([ADR-0023](../decisions/0023-move-exchange-on-create-conversation.md)).
3. UI: `ChatService` maps reply stats to `MessageStats` and ledger costs from `MessageCosts`;
   `UsageService` serves `GetDialogueUsage` and `GetDialogueMessages` (Messages block, one ledger
   read; two ledger reads in total). Contracts — [statistics.md](statistics.md),
   [conversation-contracts.md](conversation-contracts.md#chat-ui-contract); presentation —
   [design/statistics.md](../design/statistics.md);
   [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
   [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md).

### Journal window

The main window opens the Journal through the sidebar `Journal` item or `Ctrl+Shift+L`: a separate
named Wails window `"journal"` (`/journal.html`, default 1040×720, minimum 640×420, clamped to the
primary work area, restored and focused when already open). Closing the main window quits the app
even while the Journal is open; closing the Journal does not quit. It reads the rotating JSON Lines
`lily.log`/`lily.log.1` through `JournalService` with polling updates (no new Wails events) and
offers the shared recording level for both stderr and file, persisted in `config.json` and locked
when `.env` or the environment sets `LILY_LOG_LEVEL`. Contracts — [journal.md](journal.md); window
UX — [design/journal.md](../design/journal.md);
[ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md).

### External integrations (contract only; not implemented)

`internal/integrations` contains only the root channel contract: `ChannelKind`,
`ChannelRef{Kind, ExternalRef}` and `ChannelResponder.SendText` outbound text. No integration
runtime, channel bindings, adapters, consumers, registry, permission wiring or voice exists;
`go.mod` has none of `disgo`, `golibdave`, `opus-go`, `testcontainers-go`. Tool integration uses
`tools.Tool` separately (roles are not mutually exclusive).

- **OpenCode** — planned model-invoked `tools.Tool` subagent invoked by Lily's main model; not a
  channel or external-turn driver. OpenCode keeps its own session and shows its own dialogue in a
  separate window, and Lily does not build its own agent harness. The former external-turn driver
  API (`BeginExternalTurn`/`ExternalTurn`) was removed. See
  [integrations/opencode.md](../integrations/opencode.md).
- **Discord** — planned future channel (turns via Lily `SendMessages`, outbound text via
  `ChannelResponder.SendText`), designed around `disgo` + `godave/golibdave` (DAVE E2EE) +
  `opus-go`; voice is planned design only and no voice integration exists. The bot was designed
  for a server/headless mode, which the owner dropped from scope on 2026-12-24; the integration
  remains planned, not implemented. See [integrations/discord.md](../integrations/discord.md).

## Desktop-only runtime scope

Desktop is the only runtime mode (implemented, Wails v3 with CGO): window, embedded frontend, local
microphone and speakers, all engines and settings; no Discord/OpenCode yet. Server/headless mode is
out of scope — not implemented, no `server` build tag exists, and no second driver/runtime is
planned. `CGO_ENABLED=0` is not a supported build contract; `!cgo` stubs keep packages compiling for
cross-platform unit tests and report the voice backend unavailable
([ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md)).

Toolchain and build constraints, ONNX Runtime provisioning and resolution, packaging, startup and
shutdown order, and logging sinks are owned by [runtime.md](runtime.md); code placement is owned by
[project-structure.md](project-structure.md).

## Verification and pending gates

- Progressive Sparse→Speex hybrid AEC runs in normal Lily and `bargeIn` defaults on for fresh and
  legacy-missing settings (explicit saved `false` honored; item 64); P3/P6 owner-hardware
  verification remains pending before hardware acceptance and `EchoGateEnforce` stays rejected. The
  echo-dominance gate is Shadow-only and stays off under the hybrid (evidence unsupported/zero;
  valid mixed evidence open) ([echo-cancellation.md](echo-cancellation.md),
  [barge-in.md](barge-in.md), [testing-voice.md](../standards/testing-voice.md)).
- Flows above are contract-tested at the port boundaries ([testing.md](../standards/testing.md));
  the real-provider suite is manual only
  ([ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)).
- Reply activity and speech eligibility (item 65) are covered by automated tests and mock/fake
  voice checks; real providers, audio hardware, the native desktop shell and a live database are
  unverified ([conversation-contracts.md](conversation-contracts.md#verification-and-pending-gates),
  [audio-pipeline.md](audio-pipeline.md#verification-and-pending-gates)).
- Integration contract only: no runtime implementation, no pending gate.

## References

- [contexts.md](contexts.md), [domain-model.md](domain-model.md), [ports.md](ports.md)
- Contracts: [conversation-contracts.md](conversation-contracts.md),
  [voice-contracts.md](voice-contracts.md), [settings-contracts.md](settings-contracts.md),
  [statistics.md](statistics.md), [journal.md](journal.md)
- [runtime.md](runtime.md), [persistence.md](persistence.md),
  [project-structure.md](project-structure.md), [engines.md](engines.md)
- [product-decisions.md](../product-decisions.md),
  [ADR-0002 modular monolith](../decisions/0002-modular-monolith-ddd.md)
