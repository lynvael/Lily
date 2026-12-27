# ADR-0023: Move the Active Exchange on `create_conversation`

Status: Accepted (2026-12-27); implemented (2026-12-27)
Date: 2026-12-27
Deciders: owner

Relates to: [ADR-0006](0006-app-tools.md) (app tools and `create_conversation`), [ADR-0016](0016-dialogue-statistics.md) (append-only metering ledger), [ADR-0020](0020-per-message-statistics.md) (per-message attribution), [ADR-0022](0022-lively-chat-rendering.md) (tool-call cards, reply stream cancellation). Amends product decision 12; partially supersedes the exchange-ownership rule of ADR-0006 and adds an owner-accepted exception to the append-only rule of ADR-0016.

## Context

`create_conversation` creates an empty conversation while the active exchange continues in its origin; the UI selects the new conversation and stops showing the reply that triggered it.

The owner requires that the complete current exchange belongs to the newly created conversation, for text and voice; earlier messages stay in the origin, and an origin with zero remaining messages is deleted.

The tool executes during generation, between model rounds. The user messages and the streaming assistant message are already persisted, the generation holds a per-conversation lock and is registered in `Service.gens`, LLM/tool usage is accumulated until settlement while voice usage may already be recorded, and `ReplyStarted` was already delivered with the origin ID. Repository `Save` commits one aggregate at a time; SQLite supports a transaction, but the conversation port has no cross-conversation operation.

## Decision

Move the exchange atomically at successful tool execution, then continue the same generation in the destination conversation. The transaction commit is the ownership boundary: before commit the origin owns the exchange, after commit the destination owns it (including on cancellation, failure or restart).

### Owner-confirmed policies (2026-12-27)

1. The complete current exchange belongs to the newly created conversation for text and voice; earlier messages stay in the origin; an origin with zero remaining messages is deleted.
2. Repeated `create_conversation` in one reply: the first destination wins; later valid calls return its id and title.
3. A background generation does not steal focus from a user who navigated elsewhere.
4. The append-only ledger rule accepts one narrow exception: `usage_records.conversation_id` may change during the move transaction for the moved message IDs.

### 1. Exchange identity and domain transition

The generation retains the ordered `userMessageIDs` and `replyID` for its whole lifetime. A domain operation produces both resulting conversation states without mutating the live aggregate until persistence succeeds: it verifies that the exact ordered user IDs followed by `replyID` form the current exchange suffix of the origin, that the assistant reply is streaming and that the destination is new; it transfers the messages preserving IDs, order, timestamps, text, reasoning, tool-call records and internal state; it retains every preceding origin message regardless of role or status; and it marks the origin for deletion only if its resulting message count is zero (system messages count). The exchange is never inferred by scanning backward for user roles (ambiguous with voice batches and history). Existing title normalization, validation and default title, and manual `CreateConversation`, remain unchanged.

### 2. Tool execution and generation ownership

The built-in tool validates arguments and requests a generation-aware create-and-move operation coordinated by `generationRun`; a generic tool event must not authorize a transfer, and the registry stays service-scoped with `WithTools` shadowing. For a successful call the code persists and emits the running tool card as today, allocates a fresh destination ID and reserves its conversation lock, builds the candidate aggregates and runs the atomic repository operation. On commit it replaces the run's active aggregate and lock, re-keys the same `generation` entry in `s.gens` under `s.mu`, releases the origin lock, emits the committed move event as a critical stream event, and continues tool completion, further model rounds and terminal settlement against the destination. The completed `create_conversation` record and result are preferably included in the transfer transaction and the completed card is emitted after the move notification (this avoids recovering a committed creation as an unfinished tool on a crash between saves). The stream, reply ID, cancellation context, model, meter, transient tool messages and request budget stay the same; the model is not restarted and the current request history is not rebuilt. Generation cleanup references the current owner and lock. Repeated calls: one successful transfer per generation — subsequent valid calls return the first destination's id and title without another transfer or creation event; each call keeps its own card and metering step; failed attempts before a successful transfer may be retried.

### 3. Persistence and attribution

Add one purpose-specific operation to `conversation/ports.ConversationRepository`: `MoveExchange`, accepting the validated transition (not a general transaction callback or SQL handle). The SQLite adapter implements it in one immediate transaction: verify origin and expected exchange ownership; insert the fresh destination header without overwriting; reparent message rows to the destination and renumber positions from zero; persist the candidate assistant artifacts and synchronize resulting aggregate metadata; reattribute existing usage rows carrying moved message IDs; update the surviving origin or delete its header if empty; commit or roll back all. Destination rows are moved before origin rows are pruned; deleting and reinserting messages risks cascading `message_stats`. `message_stats` is keyed by message ID with no schema change; the terminal path writes final stats once against the destination; earlier replies and their stats are untouched.

Ledger exception (accepted by the owner): ADR-0016's append-only rule gets a narrow documented exception for ownership changes — only `usage_records.conversation_id` may change during this transaction, for matching origin and moved message IDs; record IDs, timestamps, quantities, prices, costs, outcomes and details are preserved; records are never duplicated. `UsageRepository.Append` resolves the current owner of each known message ID inside its own write transaction, falling back to the supplied conversation for unattributed or unknown message IDs; the shared SQLite writer serializes lookup and transfer. Unattributed records are left in the origin when it survives; if it is deleted the existing conversation cascade applies. No new dependency, infrastructure or schema migration.

### 4. Cancellation, deletion and recovery

Reserve the destination before publishing it; the origin stays locked during the transfer; never hold `s.mu` across database I/O, stream backpressure or blocking lock acquisition. Re-key `s.gens` atomically under `s.mu`, retaining the same generation object and terminal claim; the destination cannot accept a competing generation while this one runs. `CancelGeneration(destinationID)` cancels the moved generation. Prefer a message-ID-qualified cancellation path for the UI that validates the expected reply ID and resolves the active generation by that stable identity when ownership just changed; no permanent origin aliases are kept. `DeleteConversation` cancels or waits only for the generation owning its requested ID; lookup and cancellation are coordinated with the transfer boundary so that an origin delete observing a completed transfer does not cancel the destination. Deletion or cancellation winning before commit rolls back and settles in the origin; commit winning settles in the destination. A racing delete of an already auto-deleted origin is an idempotent success. Future rename must use the same conversation lock; the surviving origin keeps its title. Validation or confirmed rollback failures produce an error tool result in the origin. A commit error with uncertain outcome must be reconciled by destination ID and exchange ownership before a retry or an origin save; never blindly create another destination. After commit, failure to finish the model reply does not undo the transfer; detached terminal-save retry and `RecoverInterruptedGenerations` operate on the destination. A crash before commit leaves only the original exchange; after commit it leaves only the moved exchange with ordinary interrupted-reply recovery.

### 5. Reply and UI event contract

Keep `ReplyConversationCreated` and the Wails `conversation.created` event (an extension, not a second navigation event). Fields:

- `ConversationID`/`conversationId` — current owner on every reply event, destination on the move event.
- `MessageID`/`messageId` — stable assistant reply ID, including on the move event.
- `UserMessageIDs`/`userMessageIds` — ordered exchange user IDs on `ReplyStarted` and on the move event.
- `OriginConversationID`/`originConversationId`, `OriginDeleted`/`originDeleted`, `Title`/`title` — move event only.

For the text path the move event also carries an immutable exchange snapshot mapped to the existing `Message` DTOs, captured at the transfer boundary (not by a later async `GetConversation`). Expected ordering: `ReplyStarted` (origin); reasoning, deltas, tool running (origin); atomic transfer commits; `ReplyConversationCreated` (destination + origin metadata); tool completed, deltas, reasoning, `done`/`failed`/`cancelled` (destination). There is no second `ReplyStarted`; queued origin events retain their original ownership; the move event is critical in `replyStream`. `internal/ui.ChatService.pump` must stop unconditionally stamping events and cost lookups with its original `conversationID` parameter: use the event ownership, with the current stream owner as fallback for transport errors only.

### 6. Frontend behavior

`chatStore.handleConversationCreated` handles the transfer synchronously, before awaiting the sidebar reload or voice coordination. Active origin (the user has not started newer guarded navigation): invalidate obsolete history and selection requests; install destination ID, title and exchange snapshot in one transition; keep `streamingMessageId = messageId`; transfer `voiceTurnConversationId` when applicable; replace optimistic user messages with authoritative IDs; do not copy older origin messages or its context occupancy; guard against stale origin events for that reply ID and duplicate move notifications. Background generation (owner-approved policy): do not steal focus when the user deliberately navigated elsewhere — update sidebar membership and tombstones only. Tombstone an auto-deleted origin and remove it from the sidebar, failed-send retention and pending selection; do not call the ordinary delete workflow or shut down the mic; refresh the list and schedule terminal reconciliation through the existing single-fetch scheduler. A surviving origin keeps its sidebar entry; its next history load shows the earlier messages. A destination selected while streaming recovers `streamingMessageId` from a pending or streaming assistant in the snapshot. Keep the existing subscriptions and reducer; extend `backend.ts`, `wailsBackend.ts` and the mock together; `/tool` and `/new` transfer the exchange and retarget scheduled mock callbacks and cancellation; `/slow` stays navigation-free.

### 7. Voice behavior

Extend the consumer-owned `voice/ports.DialogueEvent`, `internal/bootstrap/dialogue.go`, `VoiceConversationCreatedEvent`, the event codec and `VoiceEventSink` with the move metadata. On a committed move, update the current turn ownership and the voice session target, then publish `VoiceConversationCreated` followed by `voice.state`; preserve newer explicit user navigation. Constraints: `turn.conversationID` is read by playback workers, so use a synchronized turn-owner reference or immutable worker snapshots with transactional ledger-owner resolution; process committed move notifications even while ordinary deltas are ignored during cancellation or draining; a deferred barge-in send must not target an auto-deleted origin; protect the move notification within the bounded voice event queue and spool; keep reasoning and individual tool events out of the voice bridge and playback pipeline; voice follows the new owner and uses `GetConversation` for authoritative artifacts, preserving the live prefix and optimistic batch until loaded and reconciling at terminal settlement. Manual navigation keeps its existing semantics.

### 8. Statistics

Continue the existing reply meter and terminal stats builder; record all model and tool steps, including pre-move steps, against the destination conversation ID and the unchanged assistant message ID. The destination context indicator reflects the actual last model request (including the origin history used by this turn); do not fabricate a smaller count; the next independent request uses the destination's own history; the surviving origin retains its preceding reply's occupancy.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| A — atomic transfer at tool success | **Chosen.** One commit defines the owner; the same generation continues in the destination; cancellation, deletion and recovery resolve against exactly one deterministic owner. |
| B — move at terminal settlement | Rejected: simpler during the tool loop, but leaves an empty or delayed destination, voice and Stop target the wrong owner, a crash loses the transfer unless a durable pending-move mechanism exists, and every terminal and retry path becomes transfer-aware. |
| C — virtual UI transfer persisted later | Rejected: UI and SQLite disagree, history reconciliation is unreliable, voice and usage need aliases, and crashes expose the defect. |
| D — separate commits | Rejected: partial states, lost messages, cascading stats deletion, stranded conversations and inconsistent usage attribution. |

## Consequences

- **Easier:** a model-created conversation is immediately meaningful, and the exchange has exactly one durable owner.
- **Harder:** `conversation/app`, the repository port and SQLite adapter, `ui.ChatService`, the voice bridge and the frontend store become transfer-aware; generation re-keying and lock handover are new; cancellation and voice delivery need explicit race tests.
- **Trade-offs accepted:** ownership transfer is a deliberate exception to single-aggregate persistence and immutable ledger attribution; the append-only ledger rule is relaxed only for `usage_records.conversation_id` on messages moved by `create_conversation`; no message copying, new generation, duplicate billing, unit-of-work framework or new persistence technology is introduced; a successful transfer never depends on the frontend receiving the event; existing historical conversations are not migrated.

See [ADR-0006](0006-app-tools.md), [ADR-0016](0016-dialogue-statistics.md), [ADR-0020](0020-per-message-statistics.md), [ADR-0022](0022-lively-chat-rendering.md), [conversation-contracts.md](../architecture/conversation-contracts.md), [domain-model.md](../architecture/domain-model.md), [ports.md](../architecture/ports.md), [persistence.md](../architecture/persistence.md), [statistics.md](../architecture/statistics.md), [audio-pipeline.md](../architecture/audio-pipeline.md), [frontend-state.md](../standards/frontend-state.md), [chat.md](../design/chat.md), [testing.md](../standards/testing.md), [product-decisions.md](../product-decisions.md).
