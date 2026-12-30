# Small model: auxiliary LLM for small tasks (future; auto-titles withdrawn)

Status: Planned (not in MVP; conversation auto-title policy withdrawn by
[ADR-0028](../decisions/0028-one-lily-one-history.md), owner decision item 66)
Scope: the historical auxiliary small-model idea and the withdrawn auto-title policy; what would
need a new decision.

## Proposal and current state

Owner idea (item 51 in [product-decisions.md](../product-decisions.md)): a settings option to pick
an LLM model for auxiliary tasks such as auto-titling conversations. Item 62 decided a setting
shape and a conversation title policy. Both are withdrawn for conversations by item 66: Lily has
one dialogue and no conversation or title object; titles for future tasks need a separate later
decision. No small-model selector or auxiliary request exists.

- There is no conversation list, title, rename or auto-title; manual rename (item 56) and
  conversation auto-titles (items 51/62) are withdrawn.
- The sidebar keeps the full shell reserved for future tasks with no placeholder entries
  ([ui-ux.md](../design/ui-ux.md#application-shell-and-navigation)).
- No setting for auxiliary models exists; the Model tab holds one LLM profile, one system prompt
  and generation parameters ([settings.md](../design/settings.md#model-tab)).
- Memory, tasks, task titles and integrations are separate later decisions.

## Historical decided shape (withdrawn)

- Optional "Small model" selector under the main LLM profile, default Off, choosing from existing
  LLM profiles; a dedicated profile type and silent main-model use were rejected.
- Hint: "Used to generate conversation titles. May incur additional usage costs."
- One background request after the first completed exchange; a short title of at most 60
  characters in the first substantive user language; manual rename wins; fallback to a local
  truncated title; usage recorded with purpose "Conversation title".
- These rules have no object after item 66 and are not implemented. A future task-title feature
  must define its own task object, trigger, policy and cost attribution.

## Open questions (owner)

None for the withdrawn feature. A future task, title or auxiliary-model design would settle which
tasks have titles, whether the small model is user-selected or reused, and cost visibility and
storage; new dependencies need approval ([libraries.md](../standards/libraries.md)).

## References

- [product-decisions.md](../product-decisions.md) — items 51, 56, 62, 66
- [ADR-0028](../decisions/0028-one-lily-one-history.md)
- [chat.md](../design/chat.md); [settings.md](../design/settings.md#model-tab);
  [engines.md](../architecture/engines.md); [providers.md](../architecture/providers.md);
  [statistics.md](../architecture/statistics.md)
