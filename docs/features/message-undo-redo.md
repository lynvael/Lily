# Message undo/redo: revert user edits and rollbacks (future)

Status: Planned (future/backlog; not in MVP; feature doc only; design not started)
Scope: owner-accepted direction for message-level undo/redo of user edits and rollbacks, the
current state and open questions. Implementation and architecture are decided later.

## Proposal

Owner decision (2026-12-27, item 43 in [product-decisions.md](../product-decisions.md)):
message-level undo/redo of user edits and rollbacks is a separate future feature, feature doc
only for now. The per-message actions (item 43) are separate and do not include undo/redo: Copy is
implemented, Retry and Edit are planned.

## Current state

- The single dialogue stores turns/messages linearly without any edit, delete, rollback or undo
  operation: none exists in the domain, app service or Wails bindings; there is no conversation
  delete either ([domain-model.md](../architecture/domain-model.md),
  [conversation-contracts.md](../architecture/conversation-contracts.md)).
- The chat UI has per-message Copy only; no retry, edit or undo controls
  ([chat.md](../design/chat.md#message-thread)).
- A failed send restores its text into the single composer draft
  ([chat.md](../design/chat.md#sending-failures-and-retention)); a failed reply stays a failed
  message with its own failure notice under the bubble (explanation + session-only `Details`, no
  `Retry` until message retry ships with item 43).
- Send while a reply is active is rejected/unavailable until a future single-dialogue queue is
  implemented (deferred, no timeline; old per-conversation queue is obsolete).

## Target behavior (rough)

- Message-level undo and redo: an edit to a user message or a rollback of the thread can be undone
  and redone step by step.
- Only the message layer is in scope: settings and profile changes are not.

## Open questions (owner)

- What counts as an undoable step: editing a user message, rolling back the thread to an earlier
  message, retrying a reply, or all of them?
- Is the undo history persisted across restarts, or session-only?
- How does undo interact with retried or streaming replies under the one-active-reply rule?
- Linear undo/redo stack or a branching edit history?
- What happens to append-only global usage records and message statistics for undone messages?
- UI affordance and placement: a per-message action, a composer shortcut, or both?
- Are voice turns undoable the same way as text turns?
- Does a rollback create a new turn/messages or mutate stored rows, and how are retained-message
  invariants preserved?

## Architecture review

Implementation and architecture are decided later; an architecture review is pending.
Message undo/redo changes chat and `conversation/app` contracts (message mutation or a new
undo/rollback model, history, persistence). Russian localization (47,
[localization.md](localization.md)) is in the same position; message queueing for the single
dialogue remains deferred without a timeline (old per-conversation items 42/59 are obsolete)
([product-decisions.md](../product-decisions.md)).

## References

- [product-decisions.md](../product-decisions.md) — items 43, 66
- [chat.md](../design/chat.md#message-thread);
  [conversation-contracts.md](../architecture/conversation-contracts.md);
  [domain-model.md](../architecture/domain-model.md);
  [persistence.md](../architecture/persistence.md);
  [statistics.md](../architecture/statistics.md);
  [ADR-0028](../decisions/0028-one-lily-one-history.md)
