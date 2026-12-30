# Small model: auxiliary LLM for small tasks (future; conversation auto-titles withdrawn)

Status: Planned (future/backlog; not in MVP; conversation auto-title setting/policy withdrawn by
[ADR-0028](../decisions/0028-one-lily-one-history.md), owner decision item 66, 2026-12-30)
Scope: historical auxiliary small-model idea and the withdrawn conversation auto-title policy;
current state and what would need a new decision.

## Proposal

Owner idea (2026-12-27, item 51 in [product-decisions.md](../product-decisions.md)): a settings
option to pick an LLM model for auxiliary tasks such as auto-titling conversations. Item 62
(Luno, 2026-12-27) decided a setting shape and a conversation title policy. Both are superseded
for conversation titles by item 66: Lily has one dialogue and no conversation/title object;
titles for future tasks are a separate later decision. No small-model selector or auxiliary
request exists.

## Current state

- There is no conversation list, title, rename, auto-title or `create_conversation`; manual
  rename (item 56) and conversation auto-titles (51/62) are withdrawn by item 66.
- The sidebar keeps a full shell reserved for future tasks with no placeholder entries
  ([ui-ux.md](../design/ui-ux.md#application-shell-and-navigation)).
- No setting for auxiliary models exists; the Model tab holds one LLM profile, one system prompt
  and the generation parameters ([settings.md](../design/settings.md#model-tab)).
- Memory, tasks, future task titles and integrations are separate later decisions; no task object
  or title policy is designed.

## Historical decided shape (withdrawn for conversations)

- Optional `Small model` selector under the main LLM profile, default `Off`, options existing `llm`
  profiles; dedicated profile type and silent main-model use rejected.
- Hint `Used to generate conversation titles. May incur additional usage costs.`
- One background request after the first completed exchange; short title ≤ 60 characters in the
  first substantive user language; manual rename won; fallback to a local truncated title; usage
  recorded with purpose `Conversation title`.
- These rules have no object after item 66 and are not implemented. Any future task-title
  feature must define its own task object, trigger, policy and cost attribution.

## Open questions (owner)

No active questions for the withdrawn feature. A future task/title or auxiliary-model design
would settle: what tasks have titles, whether the small model is user-selected or reused, cost
visibility and storage; new dependencies need approval
([libraries.md](../standards/libraries.md)).

## References

- [product-decisions.md](../product-decisions.md) — items 51, 56, 62, 66
- [ADR-0028](../decisions/0028-one-lily-one-history.md)
- [chat.md](../design/chat.md); [settings.md](../design/settings.md#model-tab);
  [engines.md](../architecture/engines.md); [providers.md](../architecture/providers.md);
  [statistics.md](../architecture/statistics.md)
