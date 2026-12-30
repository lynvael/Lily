# Architecture overview

Status: Current
Scope: system context, principal flows and desktop-only runtime scope. Context boundaries and
import rules: [contexts.md](contexts.md). Domain states and invariants:
[domain-model.md](domain-model.md). Single-dialogue decision:
[ADR-0028](../decisions/0028-one-lily-one-history.md).

## Purpose

Lily is a desktop application for text and voice dialogue with AI: pluggable LLM, STT and TTS
engines and local voice activity detection. It is one Go module on Wails v3, a modular monolith
with DDD boundaries in one process ([ADR-0002 modular monolith](../decisions/0002-modular-monolith-ddd.md));
drivers and outbound adapters live outside the bounded contexts. Lily has one dialogue and one
sidebar shell. OpenCode and Discord integrations are planned, not implemented; the only
integration artifact is the root channel contract
([domain-model.md](domain-model.md#integration-contract-root-only)).

## System context

```text
                 ┌──────────────────────────────┐
           user ─┤ Desktop UI (React, Wails v3) │
                 └──────────────┬───────────────┘
                                │ bindings / events
┌─────────────┐     ┌───────────▼────────────┐     ┌──────────────────────────────┐
│ Discord API │     │                        │◄───►│ OpenAI-compatible servers    │
│ (planned)   │     │         Lily           │     │ (LLM / STT)                  │
└─────────────┘     │  (modular monolith)    │     ├──────────────────────────────┤
┌─────────────┐     │                        │◄───►│ OpenAI-compatible TTS        │
│ OpenCode    │     │                        │     │                              │
│ (planned)   │     │                        │     ├──────────────────────────────┤
└─────────────┘     └───┬────────────┬───────┘     │ mic / speakers (local)       │
                        │            │             └──────────────────────────────┘
                        │            └────────────► SQLite (single dialogue, usage, spool)
                        │
                        └─────────────────────────► ONNX Runtime (local VAD)
```

Model providers and OS audio devices are outside the system. Local state: one SQLite database for
the dialogue history, global usage ledger and voice event spool ([persistence.md](persistence.md));
JSON files for settings, profiles and configuration (scalars plus hand-edited MCP server
definitions), plus a rotating JSON Lines log
([runtime.md](runtime.md), [settings-contracts.md](settings-contracts.md)); secrets in the OS
keyring with environment and `.env` fallback, precedence process environment > keyring > `.env`
([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)); MCP env/headers are
the sole plaintext config exception ([ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md)).
Vision is future scope ([features/vision.md](../features/vision.md)).

## Principal flows

### Text chat

- A send validates the active model profile and builds the chat model before writing anything. A
  new turn is rejected while any reply is active (no queue); an accepted turn inserts the user
  message and pending reply atomically, so validation or write failure leaves no turn
  ([conversation-contracts.md](conversation-contracts.md#sendmessages-use-case)).
- The request budget is planned before streaming through a bounded context reader: whole groups
  newest to oldest, no full-history load, no trimming when no window is configured, and an
  explicit budget-exhausted error when nothing fits
  ([conversation-contracts.md](conversation-contracts.md#chat-history-context-budget),
  [ADR-0014](../decisions/0014-llm-context-budget.md)).
- After the turn commits, reply events stream to the UI: text deltas, accepted reasoning and a
  versioned activity index that also drives speech eligibility
  ([ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)). Streaming
  checkpoints update only the active reply. One synchronized terminal claim decides completion,
  failure or cancellation; terminal state, artifacts and reply statistics commit in one
  transaction, emitted once to the UI and once to the voice handler for both text and voice
  origins ([conversation-contracts.md](conversation-contracts.md#stream-emission-and-terminal-claim)).
- Tools run through a standalone executor port. Bootstrap registers six built-in native tools
  (`datetime`, `read_file`, `list_directory`, `open_application`, `clipboard`, `system_info`)
  alongside configured MCP servers. Native tools run with the user's rights without elevation and
  have no per-tool permissions; the neutral settings-owned default-on global tool switch gates
  all offered tools, and the tool pool binds local and source tools behind opaque
  source/generation/local bindings rechecked before dispatch. File tools
  are confined to `<configDir>/workspace` with secret-like names excluded and no fallback
  directory; `open_application` launches only fixed trusted application IDs with no
  model-supplied paths, commands or arguments; clipboard access is plain text on demand on
  Windows only; tool arguments and results, including clipboard text and workspace content, can
  reach the model provider and persist locally in conversation history
  ([ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md),
  [ADR-0035](../decisions/0035-native-desktop-tools.md)). Configured MCP servers add
  model-invoked tools only after explicit fingerprint trust and under the neutral global switch
  and per-server/per-tool MCP switches.
  Text and voice replies share one prompt: base system prompt, ordered enabled instructions and
  any transient directive. Cancellation targets a specific reply and ignores stale or terminal
  IDs. Startup recovery marks an unfinished reply failed as interrupted, keeping the accepted
  user batch.
- History is read in bounded keyset pages (default 50, maximum 200) with an opaque cursor that
  stays stable under appends; the newest page reconciles on reply start and terminal events.

### Voice loop

- A sequenced, target-free microphone intent drives one voice service. Capture opens on the
  configured input device and never silently falls back to another microphone. When voice is
  unavailable, capture, device listing and monitoring are unavailable, while text replies can
  still speak if TTS and audio output are wired.
- Pipeline: always-on progressive echo cancellation (no feature flag; the noise suppression
  toggle and level are the only AEC preprocessor controls; speech-start sensitivity gates starts
  by frame RMS without altering the audio path,
  [ADR-0038](../decisions/0038-manual-microphone-sensitivity.md)) → local activity detection → STT → dialogue → shared
  reply stream → speech eligibility (the first technical round streams and flushes at a tool
  boundary; later rounds speak only confirmed final text;
  [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)) → phrase split
  (default 120 runes at sentence boundaries; [ADR-0018](../decisions/0018-tts-phrase-limit.md)) →
  TTS (streaming PCM by default) → playback (an explicit output-device failure retries once on the
  system default). When voice output is enabled, TTS applies to text and voice replies
  regardless of microphone state; an off or unreadable setting fails closed without TTS provider,
  playback or TTS usage. Contracts: [audio-pipeline.md](audio-pipeline.md),
  [echo-cancellation.md](echo-cancellation.md),
  [ADR-0013](../decisions/0013-echo-cancellation.md).
- Voice capture builds one Go-owned continuous draft independently of the reply
  ([ADR-0039](../decisions/0039-continuous-voice-draft.md)): a fragment is queued after the
  fragment pause (default 200 ms) and the combined draft sends after the send pause (default
  2500 ms), both frozen per draft; slow STT waits without restarting the countdown, fragments
  stay bounded FIFO (16) and join in speech order, and the composer shows a read-only preview
  with a countdown beside the voice control. Stop, dictation errors, FIFO overflow or turning
  barge-in off mid-interruption disable auto-send and retain accepted text for manual recovery;
  Go never auto-sends recoverable text. Details:
  [audio-pipeline.md](audio-pipeline.md#continuous-voice-draft),
  [voice-contracts.md](voice-contracts.md#continuous-voice-draft).
- Barge-in is hands-free with the barge-in setting on (default on for fresh and legacy-missing
  settings; an explicit saved off keeps half-duplex and drops frames while any reply is active,
  including thinking; item 64). A draft resolved during an active reply is arbitrated under the
  same policy in thinking and speaking; speech onset ducks playback to 25% of the user volume.
  Without a configured arbiter a ready draft yields immediately; otherwise the optional
  arbiter chooses yield, continue, retort or silence (an explicit request to stop talking),
  and failure, timeout, low confidence, refusal or an invalid answer yields. Silence cancels and
  drains the current reply like yield, appends pending queued drafts plus the current combined
  draft as user messages without a reply or TTS, and reconciles the UI after commit. Microphone
  off stops capture and auto-send (retaining accepted text as a recoverable draft) without
  cancelling the reply, TTS or playback.
- Text and voice turns share one admission barrier. An accepted typed send after a terminal reply
  retires residual playback before the new turn speaks; stale voice results cannot affect a newer
  reply, and a recoverable voice draft survives typed turns until dismissed. Presentation events
  use a bounded queue (256 in memory plus 768 in the SQLite spool,
  cleared at startup); only state, transcript and interruption events may enter the spool, while
  reply events, live artifacts, levels and draft updates bypass it. Details: [barge-in.md](barge-in.md),
  [ADR-0007](../decisions/0007-barge-in-arbiter.md),
  [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md),
  [ADR-0010](../decisions/0010-decision-model-arbiter.md),
  [ADR-0024](../decisions/0024-one-lily-entity.md),
  [ADR-0039](../decisions/0039-continuous-voice-draft.md). Wake-word is future; settings are owned
  by [settings-contracts.md](settings-contracts.md).

### Global usage and statistics

- Conversation handling times model steps and tool executions and records provider-reported token
  usage, never estimated from text ([engines.md](engines.md)). Reply statistics save with the
  reply; usage entries are recorded detached and best-effort against the assistant message.
- Voice handling records STT requests, TTS phrases and attempted interruptions off the loop,
  flushed on stop and attributed without any conversation identity
  ([statistics.md](statistics.md)).
- Usage service validates, computes cost in micro-units and appends in one transaction. Absent
  price means unpriced, explicit zero means free, and per-message cost requires every model step
  priced. The ledger is global and strictly append-only across the dialogue lifetime; no
  re-attribution on move exists ([ADR-0016](../decisions/0016-dialogue-statistics.md),
  [ADR-0020](../decisions/0020-per-message-statistics.md)).
- The UI reads reply statistics with history pages and requests the global summary plus bounded
  per-message detail over a history page
  ([statistics.md](statistics.md#per-message-report-and-ui-dtos), [design/statistics.md](../design/statistics.md)).

### Journal window

The Journal opens in a separate named window. Closing the main window quits the application;
closing the Journal does not. It polls the log files through its own service rather than new
events and shares the recording level, which environment or `.env` can lock. Contracts:
[journal.md](journal.md); [design/journal.md](../design/journal.md);
[ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md).

### External integrations (contract only)

The only integration artifact is the root channel contract: a channel kind, an external reference
and a responder that sends text. No runtime, bindings, adapters, registry, permission wiring or
voice exists, and no integration dependencies are in `go.mod`.

- **OpenCode** — planned model-invoked tool or subagent, not a channel or turn driver; it owns
  project selection and keeps its own session and dialogue window because Lily has no project
  model ([integrations/opencode.md](../integrations/opencode.md)).
- **Discord** — planned channel: turns go through Lily's send path and outbound text through the
  channel responder; designed around `disgo`, `libdave`, `opus-go` and voice design only; its
  server/headless mode was dropped ([integrations/discord.md](../integrations/discord.md)).

## Desktop-only runtime scope

Desktop is the only runtime mode: window, embedded frontend, local audio devices, all engines and
settings. Server/headless mode was dropped by the owner and is out of scope: not implemented, no
server build tag, and no second driver or runtime planned. Build and CI are CGO-only
([ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md)); non-CGO stubs exist only to
compile unit tests and report voice unavailable. Toolchain, ONNX Runtime provisioning, packaging,
startup and shutdown, database path and legacy guard are owned by [runtime.md](runtime.md); code
placement by [project-structure.md](project-structure.md).

## Verification and pending gates

- P3/P6 owner-hardware verification of the combined Sparse→Speex hybrid remains pending (item 64),
  including the echo-only criterion (no VAD speech start, no STT request); the echo-dominance
  gate and its diagnostics were removed (item 68)
  ([echo-cancellation.md](echo-cancellation.md), [barge-in.md](barge-in.md),
  [testing-voice.md](../standards/testing-voice.md)).
- Flows are contract-tested at port boundaries ([testing.md](../standards/testing.md)); the
  real-provider suite is manual only
  ([ADR-0021](../decisions/0021-real-provider-integration-tests.md)). Automated and fake voice
  checks cover single-dialogue, activity and speech eligibility; real providers, audio hardware,
  the native desktop shell and a live user database remain unverified
  ([conversation-contracts.md](conversation-contracts.md#verification-and-pending-gates),
  [persistence.md](persistence.md#verification-and-pending-gates),
  [audio-pipeline.md](audio-pipeline.md#verification-and-pending-gates)). Native tool bounds,
  workspace containment and the tool pool access gate/revocation are covered with fake
  platform side effects; real Windows clipboard, allowlisted launch and system probe behavior
  remain unverified
  ([ADR-0035](../decisions/0035-native-desktop-tools.md)).

## References

- [contexts.md](contexts.md), [domain-model.md](domain-model.md), [ports.md](ports.md),
  [project-structure.md](project-structure.md), [runtime.md](runtime.md),
  [persistence.md](persistence.md), [engines.md](engines.md)
- Contracts: [conversation-contracts.md](conversation-contracts.md),
  [voice-contracts.md](voice-contracts.md), [settings-contracts.md](settings-contracts.md),
  [statistics.md](statistics.md), [journal.md](journal.md)
- [product-decisions.md](../product-decisions.md),
  [ADR-0002 modular monolith](../decisions/0002-modular-monolith-ddd.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0029 MCP tools and system instructions](../decisions/0029-mcp-tools-and-system-instructions.md),
  [ADR-0035 native desktop tools](../decisions/0035-native-desktop-tools.md),
  [ADR-0038 manual microphone sensitivity](../decisions/0038-manual-microphone-sensitivity.md)
