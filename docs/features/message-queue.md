# Message queue: send the next message while a reply streams (future)

Status: Planned (future/backlog; not in MVP; feature doc only; UX decided, architecture not started)
Scope: owner-accepted direction and decided display/behavior for a per-conversation queue of
messages sent while a reply streams, the current state and open questions. Implementation and
architecture are decided later.

## Proposal

Owner decision (2026-12-27, item 42 in [product-decisions.md](../product-decisions.md)): sending
the next message while a reply streams is allowed, and queued messages wait in a per-conversation
queue. Display and behavior are decided by item 59 (Luno, 2026-12-27); implementation and
architecture are decided later; an architecture review is pending.

## Current state

- While a reply streams, the chat composer is disabled: Send is disabled and the placeholder reads
  "Lily is typing — wait for the reply or stop generation" ([chat.md](../design/chat.md#composer)).
- One active generation per conversation; "Stop" cancels it
  ([ui-ux.md](../design/ui-ux.md#ux-principles)).
- Distinct from this feature: the decision-model arbiter `continue` outcome queues spoken phrases
  during barge-in ([barge-in.md](../architecture/barge-in.md)); the message queue is about user
  messages sent from the composer.

## Decided display and behavior (item 59)

- **Placement**: a compact queue strip above the composer, outside the message scroll area.
  Top-to-bottom order: message feed (with the streaming reply) → queue → composer (the Chat voice
  control sits inline in the composer control row, [voice.md](../design/voice.md#voice-panel); the
  old separate voice panel above the composer was removed by item 63); the queue strip is not
  implemented.
- **Rows**: each row has a one-line message preview and a keyboard-accessible `Remove from queue`
  button; one shared heading/label `Queued (N)`; bounded height with scrolling on overflow.
- **Order and sending**: FIFO, one message per reply. A message enters the history only when it is
  actually sent. Only removal — no edit or reorder in v1.
- **After a reply**: a successful reply automatically sends the next queued message. `Stop`,
  cancellation or an error pause the queue keeping the typed texts and showing a `Resume queue`
  action; retrying a failed reply does not resume the queue without user consent.
- **Navigation and lifetime**: switching chats or Settings does not affect the queue. Confirmed
  conversation deletion deletes its queue. Session-only storage in v1 (no auto-send after app
  restart).
- **Accessibility**: count changes and pause are announced with `aria-live="polite"`.
- **Rationale**: putting queued items in the feed makes unsent messages look like history and the
  growing reply pushes them; continuing after Stop devalues Stop; clearing loses typed text; pause
  solves both.

## Open questions (owner)

None; resolved by item 59 (2026-12-27).

## Architecture review

Implementation and architecture are decided later; an architecture review is pending. Sending
while a reply streams changes chat and `conversation/app` contracts (queue ownership, reply
lifecycle, events); queue interaction with voice turns and with the exchange move on
`create_conversation` ([ADR-0023](../decisions/0023-move-exchange-on-create-conversation.md)) is
left to that review. Message undo/redo (43) and Russian localization (47) are in the same position
([product-decisions.md](../product-decisions.md)).

## References

- [product-decisions.md](../product-decisions.md) — items 42, 59, 63
- [chat.md](../design/chat.md#composer); [ui-ux.md](../design/ui-ux.md#ux-principles);
  [conversation-contracts.md](../architecture/conversation-contracts.md);
  [barge-in.md](../architecture/barge-in.md)
