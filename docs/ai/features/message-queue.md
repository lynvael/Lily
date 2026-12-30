# Message queue: send the next message while a reply streams (future, deferred)

Status: Planned/Deferred (not in MVP; no timeline; old per-conversation design obsolete) —
[ADR-0028](../decisions/0028-one-lily-one-history.md), owner decision item 66
Scope: deferred single-dialogue message queue; current prohibition while a reply is active;
obsolete per-conversation direction; open design questions.

## Current behavior

- Lily has one dialogue with at most one active reply. A typed send or voice turn is accepted only
  when no reply is active and is otherwise rejected or unavailable. There is no pending queue,
  queue strip, queued counter or resume action.
- The composer is disabled while a reply is active; `Stop` cancels the active reply
  ([chat.md](../design/chat.md#composer)).
- While generation is running, the prohibition on new sends stays until a queue is implemented.
  A future queue was not rejected forever; it is deferred for the single dialogue without a
  timeline. Display, storage, ownership and architecture are undecided.
- Barge-in `continue` still batches pending combined voice drafts (up to four) inside the voice
  policy; that is part of interruption handling, not a user-message send queue
  ([barge-in.md](../architecture/barge-in.md#outcomes)). The continuous voice draft only
  collects speech into the next single voice message and is not a send queue either
  ([ADR-0039](../decisions/0039-continuous-voice-draft.md)).
- History and usage are global across the one dialogue; there is no per-conversation queue or
  per-conversation delete cleanup.

## Historical per-conversation direction (obsolete)

Item 42 (accepted 2026-12-27) proposed allowing the next message while a reply streams, with
queued messages waiting in a per-conversation queue. Item 59 chose a compact queue strip above the
composer, FIFO one-message-per-reply, pause/resume after Stop or error, session-only storage and
per-conversation deletion. The per-conversation form is obsolete under item 66 and ADR-0028 and is
not implemented. A future single-dialogue queue must re-decide display, behavior and architecture;
no architecture review is scheduled.

## Open questions (future, owner)

- Whether a single-dialogue queue keeps the old queue-strip placement and pause/resume behavior,
  or uses another affordance.
- Queue ownership in the one-dialogue turn model, interaction with voice turns and barge-in,
  persistence/lifetime, and retention across restart.
- Limits, ordering, removal/editing, and interaction with future message undo/redo.

## References

- [product-decisions.md](../product-decisions.md) — items 42, 59, 66
- [ADR-0028](../decisions/0028-one-lily-one-history.md)
- [chat.md](../design/chat.md#composer); [barge-in.md](../architecture/barge-in.md)
