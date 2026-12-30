# ADR-0028: One Lily Dialogue with Turn-Based History and Global Usage

Status: Accepted (2026-12-30); implemented 2026-12-30 after final review PASS (3/3)
Date: 2026-12-30
Deciders: owner

Implementation note (2026-12-30): the integrated worktree implements this ADR end to end. The
development database file is `lily-dialogue.db` (default `<configDir>/lily-dialogue.db`); an
explicit process-environment or `.env` `LILY_DB_PATH` naming legacy `lily.db` fails closed, an
explicit legacy default config path redirects to the sibling `lily-dialogue.db`, and custom
`dbPath` values are preserved. The schema is one SQL-only Goose migration, `000001_init.sql`, with
no data transfer. History pages use `seq` keyset cursors (opaque base64url JSON, default 50,
maximum 200); the context reader reads completed user/assistant rows in bounded whole-turn groups
with the ADR-0014 budget; usage summary is global all-time with a paged detail view and per-message
attribution; one bootstrap turn coordinator serves typed and STT turns, marks voice origin and
admission order, retires previous speech before the new turn barrier, and only voice state,
transcript and interruption events may enter the spool. Automated Go, SQLite temporary-database,
fake-provider, frontend pure-module, build/lint, mock smoke and compile-only integration checks
are recorded in the owning verification sections; native desktop, real providers, audio hardware
and a user database remain unverified.

Owner clarification (2026-12-30): while generation is still active, new sends stay prohibited
(rejected/unavailable) until a queue is implemented for the single dialogue. A future queue is
deferred, not rejected forever; the historical per-conversation queue design (items 42/59) is
obsolete, and no timeline, architecture or display decision for a single-dialogue queue is made
here. Conversation auto-titles/rename remain withdrawn with the conversation object.

Relates to: [ADR-0006](0006-app-tools.md) (app tools and `create_conversation`),
[ADR-0007](0007-barge-in-arbiter.md) (barge-in), [ADR-0010](0010-decision-model-arbiter.md)
(decision-model arbiter), [ADR-0012](0012-decision-context-budget.md) (decision context budget),
[ADR-0014](0014-llm-context-budget.md) (LLM context budget), [ADR-0016](0016-dialogue-statistics.md)
(dialogue statistics and append-only ledger), [ADR-0020](0020-per-message-statistics.md)
(per-message statistics), [ADR-0022](0022-lively-chat-rendering.md) (chat rendering),
[ADR-0023](0023-move-exchange-on-create-conversation.md) (exchange move),
[ADR-0024](0024-one-lily-entity.md) (one Lily entity), [ADR-0025](0025-standalone-tools.md)
(standalone tools), [ADR-0026](0026-voice-capabilities-playback-suppression-and-metering.md)
(voice capabilities and playback), [ADR-0027](0027-reply-activity-and-provider-independent-tts.md)
(reply activity and speech policy), [opencode.md](../integrations/opencode.md),
[product-decisions.md](../product-decisions.md).
Supersedes [ADR-0023](0023-move-exchange-on-create-conversation.md) completely; supersedes the
`create_conversation` built-in and its create callback in [ADR-0006](0006-app-tools.md) and
[ADR-0025](0025-standalone-tools.md); supersedes the per-conversation history and attribution rules
of [ADR-0024](0024-one-lily-entity.md), [ADR-0016](0016-dialogue-statistics.md) and
[ADR-0020](0020-per-message-statistics.md) while keeping the one Lily entity and per-message detail.
Other owning documents were updated in the follow-up documentation pass after implementation
review.

## Context

Lily is a desktop assistant with one Lily entity per application
([ADR-0024](0024-one-lily-entity.md)), but its history, execution and accounting are organized
around conversations. `ConversationID` and the `Conversation` aggregate run through the domain,
ports, reply and dialogue events, voice targets, UI state, SQLite rows and ledger attribution. The
UI lists, creates, renames, selects and deletes conversations; `create_conversation` moves the
active exchange atomically ([ADR-0023](0023-move-exchange-on-create-conversation.md)); voice keeps a
session target and follows committed moves; usage rows are attributed and re-attributed per
conversation; each aggregate save rewrites the conversation history ([domain-model.md](../architecture/domain-model.md),
[conversation-contracts.md](../architecture/conversation-contracts.md),
[persistence.md](../architecture/persistence.md), [statistics.md](../architecture/statistics.md)).

The owner has settled the direction: Lily is one ongoing dialogue. Multiple chats, an archive
container, `create_conversation`, exchange moves and conversation-targeted voice exist only to
manage conversation containers; the single-user desktop app does not need them. Removing the
concept rather than hiding it frees the sidebar for future tasks and makes the current turn, not a
history aggregate, the natural unit of execution and durability.

## Decision

All rules below are accepted and implemented; the implementation note above records the chosen
concrete details and verification limits.

### One dialogue, no conversation container

- Lily has exactly one dialogue. Multiple conversations, conversation archiving and conversation
  create/delete/rename/select are removed; there is no conversation list.
- `ConversationID` and the `Conversation` aggregate are removed from domain, ports, services,
  events, UI DTOs, voice state and storage. The removal is not hidden behind the UI: a hidden
  conversation, a fixed sentinel `ConversationID`, an internal singleton conversation row or an
  alias keeping the old contract is also rejected.
- Conversation-scoped titles (manual rename and conversation auto-title) have no object and are
  withdrawn; titles for future tasks are a separate later decision. The sidebar container remains
  (see below).
- There is at most one active reply application-wide; text and voice share the same dialogue and
  the same reply stream.

### Turn replaces the history aggregate

- A **Turn** is one accepted batch of user messages plus exactly one assistant reply. A typed send
  contributes a single user message; an accepted STT input or barge-in batch contributes its
  phrases as ordered separate user messages, preserving existing batch semantics.
- **Atomic begin.** Creating the turn, its ordered user messages and the pending assistant reply
  commits in one transaction before any model call. Validation or model-build failure before
  acceptance writes nothing; a write failure leaves no partial turn.
- **Checkpoint current reply only.** While the reply is active, streaming checkpoints persist only
  the active reply (its text, reasoning, tool calls, activity index and status). Settled turns are
  not rewritten by later streaming; the full history is never re-saved on each delta.
- **Atomic final with stats.** The reply's terminal state together with its canonical artifacts and
  `ReplyStats` commits in one transaction; terminal state never diverges from its stored stats.
  Usage ledger recording stays a separate best-effort append.
- **Recovery.** Startup recovery treats an unfinished active reply as failed with the existing
  interrupted-by-restart outcome, keeping the accepted user batch and the stable reply ID. There is
  no conversation recovery and at most one recovered active reply.
- **Reply identity and cancellation.** The active reply is identified by its assistant message ID
  (`replyID`). Cancellation takes the expected `replyID`; a stale, unknown or already-terminal
  reply ID is a safe no-op and never cancels a newer reply. Cancellation and terminal completion
  still resolve through one terminal claim with one winner.
- **No queue in this step.** A new send is accepted only when no reply is active; there is no
  pending message queue. Sending while a reply is active is rejected or unavailable, not buffered.
  This prohibition stays until a queue is implemented for the single dialogue; a future queue is
  deferred, not rejected forever, and the historical per-conversation queue design is obsolete.
- **UI history reading.** The UI reads turns/messages in bounded pages ordered by a stable
  monotonic `seq` keyset, using an opaque string cursor and a bounded limit. Pages stay stable
  under concurrent appends (no skipped or duplicated rows), invalid cursors are rejected, and full
  history is never returned or loaded in one request. Exact cursor encoding and page limits belong
  to the updated contract documents.
- **Separate context reader.** A new turn's provider history and token-budget calculation go through
  a light, separate context reader that loads only the rows needed for the request and preserves
  the existing [ADR-0014](0014-llm-context-budget.md) budget rules (whole-unit trimming, newest
  unit must fit, no trimming when the window is unknown). The reader does not load the whole turn
  history or the dialogue aggregate. History is not memory: durable dialogue history and future
  memory are separate concepts, stores and policies.
- Reply activity index, artifact caps, clipping and speech classification remain attached to the
  assistant message as in [ADR-0027](0027-reply-activity-and-provider-independent-tts.md).

### Tools, agents and deferred scope

- Standalone lightweight tools remain model-invoked quick tools executed inside the active turn
  under the existing bounded tool loop ([ADR-0006](0006-app-tools.md),
  [ADR-0025](0025-standalone-tools.md)).
- `create_conversation`, its built-in registration, its per-execution create callback, exchange
  moves and every move/target event are removed. Tools receive no conversation or dialogue
  creation side effect; a generic tool event cannot create or move anything.
- External agents, such as the planned OpenCode integration, are optional and own their projects.
  Lily has no project or workspace model of its own; how an external agent's project is selected
  belongs to that agent's integration. The integration is not designed or implemented here.
- Tasks, integrations, memory and a new context policy are separate later decisions. This ADR keeps
  a full sidebar shell for future tasks without fictitious functions: no fake task or project
  entries, dead controls, placeholder counts or hidden conversation modes. Exact sidebar content
  is owned by the design documents after review.

### Voice, streaming, TTS and barge-in

- Typed text and accepted STT input feed one shared stream and turn path. Voice has no conversation
  target: `conversationID` is removed from mic intents, voice state, events, usage and target
  switching; mic enable/disable is target-free. A voice input cannot start a second reply while
  one is active (no queue), and voice turns no longer follow or propagate moves.
- When `lilyVoiceEnabled` is on, TTS applies to both text-originated and voice-originated replies,
  independent of microphone state. When it is off or unreadable, the existing fail-closed rule
  applies: no TTS provider, playback or TTS usage is created. Microphone on/off remains independent
  of reply, TTS and playback ([ADR-0026](0026-voice-capabilities-playback-suppression-and-metering.md)).
- The speech policy of [ADR-0027](0027-reply-activity-and-provider-independent-tts.md) is unchanged:
  first technical round streaming with tool-boundary flush, confirmed final text spoken once after
  successful completion, action-only success without extra speech, and decision `currentReply`
  limited to speech-eligible text.
- Barge-in is preserved: it requires `bargeIn` enabled and an active playback run; without a
  decision model valid STT yields; silent thinking creates no interruption point; `yield`,
  `continue` and `retort` batch outcomes apply to the single dialogue. Move and retarget race rules
  disappear with the move.
- An accepted typed text send whose previous reply is already terminal interrupts any residual
  TTS/playback of that reply as an interruption before the new turn speaks; the finished reply
  stays terminal and its stored result is unchanged. Explicit typed input is deliberate and does
  not consult the speech decision model. A rejected or stale send does not interrupt playback.

### Global usage

- Usage is global across the entire dialogue lifetime. Totals cover the whole ledger with no
  conversation scope, filter or attribution; `usage_records` has no conversation column/foreign key
  and no conversation cascade. The ledger stays append-only, so the move-time re-attribution
  exception disappears.
- Per-message attribution ([ADR-0020](0020-per-message-statistics.md)) stays: records keep their
  message IDs, kinds, profile/model snapshots, costs and decision details.
- Usage detail is paginated with a bounded stable keyset read (ordered by occurrence and ID, opaque
  cursor); the global summary is all-time. Retention, clear/delete and export are not decided here.

### Persistence and database

- The schema is recreated as one SQL-only Goose migration, `000001_init.sql`, replacing the
  incremental chain. It has no conversation tables, columns or keys and no conversation-scoped
  cascades; turns, messages, artifact/activity child tables, per-message stats, global usage and
  the voice event spool are shaped for the one-dialogue model with the existing SQLite invariants
  (`STRICT` tables, `CHECK` constraints, foreign keys, transactionality, embedded SQL, no runtime
  JSON codec for canonical artifacts).
- There is no upgrade or data transfer from the current database. The new code initializes a fresh
  database file; the existing database file is not modified, migrated, reset or deleted. Pointing
  the new schema at legacy data must fail closed without altering it. The new development database
  file has a distinct path/name chosen at implementation.

### Deferred and open details

Not blocking the accepted direction; each is settled by its own follow-up before or during
implementation: exact table layout and indexes, the new development database file name and how the
app selects database paths for existing users, cursor encoding and page sizes, event/DTO renames,
sidebar layout and future task shape, usage retention/clear/export, channel-binding design for
future integrations, and the separate tasks, integrations, memory and context-policy decisions.
The product-decision register entry and affected items (including conversation tools and titles)
are updated in the follow-up documentation pass.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| Keep conversations with an archive | Rejected: the owner dropped multi-chat and archiving; the container, list and move complexity serve no single-user need. |
| Keep one hidden or fixed conversation internally | Rejected: a singleton row or sentinel ID leaks a fictional concept through ports, storage and events and keeps conversation-shaped code paths. |
| Hide conversation controls in the UI only | Rejected: the backend would still own conversations, IDs, moves and per-conversation usage; removal must be end to end. |
| Keep the full history aggregate and save it on every delta | Rejected: unbounded write amplification, lock and memory cost, and rewriting settled history; checkpointing the current reply bounds writes. |
| Append-only event log with replay for streaming | Rejected: adds replay, snapshot and compaction machinery for no gain over atomic begin, current-reply checkpoints and atomic final. |
| Offset pagination for history and usage | Rejected: concurrent appends shift offsets and duplicate or skip rows; a stable `seq` keyset with a string cursor is stable and bounded. |
| Load the whole history for context and trim in memory | Rejected: memory and query cost grow with the dialogue; a separate light reader preserves the ADR-0014 budget while reading only needed rows. |
| Treat history as memory | Rejected: durable dialogue history is not a memory system; memory needs its own policy and store later. |
| Queue a send while a reply is active | Deferred, not rejected forever: new sends remain rejected/unavailable while a reply is active until a future queue is implemented for the single dialogue; the old per-conversation queue design is obsolete. |
| Keep conversation-targeted voice and per-conversation usage | Rejected: both exist because of conversations; target-free voice and global usage follow from one dialogue. |
| Keep per-conversation ledger with a default bucket | Rejected: fake attribution and leftover foreign keys; global ledger with per-message IDs matches one dialogue. |
| Keep incremental migrations and migrate old data | Rejected: the broken contract is not worth a migration path; a fresh SQL-only `000001_init.sql` and a new database file are simpler and leave old data untouched. |
| Let residual playback finish over the new typed send | Rejected: old speech would collide with the new turn; an accepted typed send interrupts residual playback as barge-in. |

## Consequences

- **Easier:** one execution target, one active reply ID, one stream path; turns have clear atomic
  begin, checkpoint and final boundaries; settled history is immutable; global usage needs no
  attribution or move exception; voice has no target or move propagation; schema starts clean.
- **Harder:** every layer loses `ConversationID` at once, turn persistence and repository ports are
  redesigned, context reading becomes a separate query path, and frontend history and usage panels
  need bounded cursor pagination and paginated detail. Recovery, cancel races and atomic begin/final
  need explicit tests.
- **Trade-offs accepted:** no archive or multiple chats; no conversation title or rename; no send
  queue in this step (new sends are rejected while a reply is active; a future single-dialogue
  queue remains deferred without a timeline); no context policy change in this step; no upgrade of
  existing local databases; old
  database files are kept untouched and unavailable to the new schema; history and usage are global
  and unbounded until a later retention decision.
- **Risks to watch:** leftover `ConversationID` or singleton rows; chat/voice divergence into two
  reply paths; current-reply checkpoint or terminal/stats split on crash; stale cancel racing a
  newer reply; context reader drifting from the ADR-0014 budget; residual playback interrupted
  after it already started the next turn; cursor drift or malformed cursors; very large single
  dialogue and ledger growth; sidebar accidentally gaining mock features.

## Verification goals

Implemented and checked with automated evidence on 2026-12-30: no conversation concept remains in
public contracts, events, DTOs, storage or schema; turn atomicity, current-reply checkpoints,
atomic terminal+stats, single active reply, stale/terminal reply-ID cancels and one-winner terminal
claim are tested; bounded `seq` keyset history pages and lightweight context groups with the
ADR-0014 budget are tested; text and STT share one coordinator/stream path; TTS speaks both origins
when enabled regardless of microphone; accepted typed sends retire residual playback while
rejected sends do not; global all-time usage plus bounded detail and per-message attribution are
tested in temporary SQLite and with fake providers; exactly one SQL-only `000001_init.sql` creates
a fresh database, legacy/default-path and incompatible-schema guards reject without modifying the
file, and the old database is never opened or migrated.

Remaining unverified: native desktop builds and Wails runtime, real providers, audio hardware
(P3/P6 hardware gates remain separate pending owner gates), and a user database. Manual single-dialogue
UI/voice checks cover the remaining presentation flow.

Original acceptance goals, preserved for reference:
- No conversation concept remains in public contracts, events, DTOs, logs where IDs are exposed,
  storage or schema: no `ConversationID`, no singleton conversation row or alias, no archive, no
  create/rename/delete/auto-title path, no `create_conversation` tool or exchange move, no voice
  target in mic/state/events.
- Turn atomicity: failed validation/build/write leaves no turn; begin commits batch plus pending
  reply once; streaming updates touch only the active reply; terminal state and stats commit
  together; restart recovery marks only the unfinished reply failed and keeps the batch; one active
  reply maximum; stale and terminal reply-ID cancels are no-ops; cancel/terminal has one winner.
- UI history reads are bounded keyset pages on `seq` with string cursors, stable under appends,
  reject invalid cursors and never load full history; the context reader returns the same budgeted
  request as ADR-0014 semantics using only required rows and is unrelated to memory.
- Text and STT use one stream path; TTS speaks both origins when enabled regardless of mic and is
  absent when disabled; ADR-0027 speech policy behavior is unchanged; barge-in invariants hold;
  accepted typed send after a terminal reply stops residual playback, while rejected/stale sends do
  not; explicit typed sends do not call the speech decision model.
- Usage totals are global all-time with paginated detail and per-message attribution; ledger is
  append-only with no conversation column or move re-attribution.
- Exactly one SQL-only Goose `000001_init.sql` creates a fresh database; old database files stay
  byte-for-byte untouched and incompatible legacy data fails closed.
- Voice and UI manual checks for the single-dialogue flow, including paging, recovery and the
  sidebar without fictitious entries.

## References

- [ADR-0006](0006-app-tools.md), [ADR-0007](0007-barge-in-arbiter.md),
  [ADR-0010](0010-decision-model-arbiter.md), [ADR-0012](0012-decision-context-budget.md),
  [ADR-0014](0014-llm-context-budget.md), [ADR-0016](0016-dialogue-statistics.md),
  [ADR-0020](0020-per-message-statistics.md), [ADR-0022](0022-lively-chat-rendering.md),
  [ADR-0023](0023-move-exchange-on-create-conversation.md), [ADR-0024](0024-one-lily-entity.md),
  [ADR-0025](0025-standalone-tools.md),
  [ADR-0026](0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027](0027-reply-activity-and-provider-independent-tts.md)
- [domain-model.md](../architecture/domain-model.md),
  [conversation-contracts.md](../architecture/conversation-contracts.md),
  [contexts.md](../architecture/contexts.md), [persistence.md](../architecture/persistence.md),
  [statistics.md](../architecture/statistics.md), [barge-in.md](../architecture/barge-in.md),
  [voice-contracts.md](../architecture/voice-contracts.md),
  [audio-pipeline.md](../architecture/audio-pipeline.md), [design/chat.md](../design/chat.md),
  [design/voice.md](../design/voice.md), [design/statistics.md](../design/statistics.md),
  [frontend-state.md](../standards/frontend-state.md), [testing.md](../standards/testing.md),
  [opencode.md](../integrations/opencode.md), [product-decisions.md](../product-decisions.md)
