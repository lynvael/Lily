# Message queue: send the next message while a reply streams (future, deferred)

Status: Planned/Deferred (future/backlog; not in MVP; no timeline; old per-conversation design
obsolete) — [ADR-0028](../decisions/0028-one-lily-one-history.md), owner decision item 66 (2026-12-30)
Scope: deferred single-dialogue message queue; current prohibition while a reply is active;
historical per-conversation direction; open design questions.

## Current behavior (item 66)

- Lily has one dialogue with at most one active reply; a new typed send or voice turn is accepted
  only when no reply is active and is otherwise rejected/unavailable. There is no pending message
  queue, queue strip, `Queued (N)` heading or `Resume queue` action.
- The composer is disabled while a reply is active; `Stop` cancels the active reply
  ([chat.md](../design/chat.md#composer)).
- Owner clarification (2026-12-30): while generation is still running, the prohibition on new
  sends stays until a queue is implemented. A future queue was **not rejected forever**; it is
  deferred for the single dialogue without a timeline. Exact display, storage, ownership and
  architecture are undecided.
- Barge-in `continue` still batches pending spoken phrases in `voice/app` (max 4), which is part of
  the interruption policy, not a user-message send queue ([barge-in.md](../architecture/barge-in.md#outcomes)).
- History/usage are global across the one dialogue; there is no per-conversation queue or
  per-conversation delete cleanup.

## Historical per-conversation direction (obsolete)

Item 42 (accepted 2026-12-27) proposed allowing the next message while a reply streams with
queued messages waiting in a per-conversation queue; item 59 decided a compact queue strip above
the composer, FIFO one-message-per-reply, pause/resume after Stop/error, session-only storage and
per-conversation deletion. The per-conversation form is obsolete under item 66/ADR-0028 and is
not implemented. A future single-dialogue queue must re-decide the display/behavior and
architecture for the one-dialogue model; no architecture review is scheduled now.

## Open questions (future, owner)

- Whether a single-dialogue queue keeps the old queue-strip placement and pause/resume behavior,
  or uses another affordance.
- Queue ownership in the one-dialogue turn/coordinator model, interaction with voice turns and
  barge-in, persistence/lifetime, and retention across restart.
- Limits, ordering, removal/editing, and interaction with future message undo/redo.

## References

- [product-decisions.md](../product-decisions.md) — items 42, 59, 66
- [ADR-0028](../decisions/0028-one-lily-one-history.md)
- [chat.md](../design/chat.md#composer); [barge-in.md](../architecture/barge-in.md)
