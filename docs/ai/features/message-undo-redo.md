# Message undo/redo: revert user edits and rollbacks (future)

Status: Planned (not in MVP; design not started)
Scope: owner-accepted direction for message-level undo/redo of user edits and rollbacks,
current state and open questions.

## Proposal

Owner decision (item 43 in [product-decisions.md](../product-decisions.md)): message-level
undo/redo of user edits and rollbacks is a separate future feature. Per-message actions do not
include undo/redo: Copy exists, while Retry and Edit are planned.

## Current state

- The single dialogue stores turns and messages linearly; there is no edit, delete, rollback,
  conversation-removal or undo operation in the domain, services or UI bindings
  ([domain-model.md](../architecture/domain-model.md),
  [conversation-contracts.md](../architecture/conversation-contracts.md)).
- Chat has per-message Copy only; no retry, edit or undo controls
  ([chat.md](../design/chat.md#message-thread)).
- A failed send restores its text into the composer draft; a failed reply stays a failed message
  with a failure notice and session-only details, without `Retry` until message retry ships
  ([chat.md](../design/chat.md#sending-failures-and-retention)).
- Sends while a reply is active stay rejected or unavailable until a future queue exists (deferred,
  no timeline).

## Target behavior

- Message-level undo and redo: an edit to a user message or a rollback of the thread can be undone
  and redone step by step.
- Only the message layer is in scope; settings and profile changes are not.

## Open questions (owner)

- What counts as an undoable step: editing a user message, rolling back the thread to an earlier
  message, retrying a reply, or all of them?
- Is undo history persisted across restarts or session-only?
- How does undo interact with retried or streaming replies under the one-active-reply rule?
- Linear undo/redo stack or a branching edit history?
- What happens to append-only global usage records and message statistics for undone messages?
- UI affordance and placement: per-message action, composer shortcut, or both?
- Are voice turns undoable the same way as text turns?
- Does a rollback create new turns/messages or mutate stored rows, and how are retained-message
  invariants preserved?

## Architecture review

Implementation and architecture are decided later; an architecture review is pending because
undo/redo changes chat and conversation contracts, history and persistence. Russian localization
(47, [localization.md](localization.md)) is in the same position; message queueing stays deferred
without a timeline (old per-conversation items 42/59 are obsolete)
([product-decisions.md](../product-decisions.md)).

## References

- [product-decisions.md](../product-decisions.md) — items 43, 66
- [chat.md](../design/chat.md#message-thread);
  [conversation-contracts.md](../architecture/conversation-contracts.md);
  [domain-model.md](../architecture/domain-model.md);
  [persistence.md](../architecture/persistence.md);
  [statistics.md](../architecture/statistics.md);
  [ADR-0028](../decisions/0028-one-lily-one-history.md)
