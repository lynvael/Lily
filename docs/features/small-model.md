# Small model: auxiliary LLM for small tasks (future)

Status: Planned (future/backlog; not in MVP; shape and title policy decided, implementation and
architecture not started)
Scope: owner idea and decided shape for a "small model" settings option that picks an LLM profile
for auxiliary tasks such as conversation auto-titling; current state and open questions.

## Proposal

Owner idea (2026-12-27, item 51 in [product-decisions.md](../product-decisions.md)): a settings
option to pick an LLM model for auxiliary tasks such as auto-titling conversations. Not built and
not in the MVP. Manual conversation rename is implemented separately (item 56); auto-titles stay
future. Item 62 (Luno, 2026-12-27) decides the setting's shape and the title policy below.

## Current state

- Conversations get the fixed title "New conversation" when created
  ([chat.md](../design/chat.md#conversation-list)).
- `Conversation.Rename(title, now)` exists in the domain
  (`internal/conversation/domain/conversation.go`) and is exposed by
  `conversation/app.Service.RenameConversation` and `ui.ChatService.RenameConversation`; the
  sidebar inline editor and `chatStore.renameConversation` provide manual rename
  ([chat.md](../design/chat.md#conversation-list)).
- The model creates conversations through the `create_conversation` app tool
  ([ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0023](../decisions/0023-move-exchange-on-create-conversation.md)); no automatic title
  generation exists.
- No setting for auxiliary models exists; the Model tab holds one LLM profile, one system prompt
  and the default generation parameters ([settings.md](../design/settings.md#model-tab)).

## Decided setting and title policy (item 62)

- **Setting**: one optional selector `Small model` in Settings → Model, under the main LLM
  profile. Default `Off`. Options are existing `llm` profiles, including the main one if
  consciously chosen. A dedicated new profile type is rejected; silent use of the main model is
  rejected (hidden costs).
- **Hint**: `Used to generate conversation titles. May incur additional usage costs.` Choosing
  another provider is visible (the first exchange content will be sent to it).
- **Scope now**: only conversation auto-titles. No other auxiliary tasks or separate selectors are
  designed ahead.
- **Trigger and title**: one background request after the first successfully completed exchange
  (not blocking the next reply). Short title without quotes, Markdown or explanations; up to 60
  characters; in the language of the first substantive user message, independent of UI language.
  Only for conversations that still carry the automatic title.
- **Rename wins**: manual rename always wins permanently, including when a request is already in
  flight; explicit titles from `create_conversation` are never overwritten.
- **Fallbacks**: feature off → stays `New conversation`. Enabled but generation failed → locally
  truncated first user message; no modal, no repeat paid requests, no silent fallback to the main
  model.
- **Costs**: recorded against the actually used profile, in overall statistics, with the
  distinguishable purpose `Conversation title`; not added to a specific reply's statistics or
  context occupancy.
- **Manual rename**: implemented separately (item 56); it does not wait for the small model.

## Open questions (owner)

None; resolved by item 62 (2026-12-27). Implementation-left, not decided: backend storage of the
auxiliary profile link, protection of manual titles from late results, background execution and
ledger purpose classification. Architecture review is pending.

## References

- [product-decisions.md](../product-decisions.md) — items 51, 56, 62
- [chat.md](../design/chat.md#conversation-list); [settings.md](../design/settings.md#model-tab);
  [engines.md](../architecture/engines.md); [providers.md](../architecture/providers.md);
  [statistics.md](../architecture/statistics.md)
