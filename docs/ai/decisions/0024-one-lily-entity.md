# ADR-0024: One Lily Entity per Application

Status: Accepted (2026-12-28); implemented (2026-12-28)
Date: 2026-12-28
Deciders: owner

Relates to: [ADR-0002](0002-modular-monolith-ddd.md) (modular monolith, consumer-owned ports),
[ADR-0006](0006-app-tools.md) (app tools), [ADR-0007](0007-barge-in-arbiter.md) (barge-in
outcomes), [ADR-0009](0009-profiles-and-secrets.md) (decision profiles and secrets),
[ADR-0010](0010-decision-model-arbiter.md) (decision-model arbiter),
[ADR-0012](0012-decision-context-budget.md) (decision context budget),
[ADR-0023](0023-move-exchange-on-create-conversation.md) (atomic exchange move),
[ADR-0025](0025-standalone-tools.md) (standalone tools package and executor port), product decision
37 (persona comes from the user's prompt). Arbitration ownership and defaults move to Lily; the
earlier ADRs remain the historical rationale for outcomes, the decision model and its budget.

## Context

Lily is one assistant across all chats and, in the future, channels (Discord) and tools (OpenCode).
Before this decision the model profile and `SystemPrompt` lived in settings, conversations owned
history and active generation, and voice owned the audio session. Effective system instructions
were composed per turn inside `internal/conversation/app`. Nothing owned a single assistant
identity or channel-independent policy.

Adding channels, permissions, memory or emotions without one identity owner risks per-channel
personalities, identity forked by prompt or model edits, and cross-context cycles.

## Decision

### Owner-confirmed policies (2026-12-28)

1. One Lily domain entity per application, common to every chat and channel.
2. Personality is defined solely by the user's `SystemPrompt` in settings. Changing the prompt or
   model does not create a different identity.
3. Multiple Lily instances are not supported. The entity is not a global singleton; bootstrap owns
   the application lifetime and wires it.
4. Conversation histories and turn state stay separate per conversation, not on the entity.
5. Memory and emotions are deferred. If added later, the owner prefers them configurable.

### Target architecture and implemented state

- `internal/lily` is an independent Core context owning the Lily entity and channel-independent
  policies. Packages: `domain` (entity, prompt/instruction rules, defaults, interruption outcome
  resolution), `ports` (outbound contracts), `app` (consumer facade: common `SendMessages` entry),
  and `arbiter` (decision-model arbitration scenarios over the same Lily entity). Implemented:
  effective system instructions (settings `SystemPrompt` plus an optional transient directive)
  under the exact whitespace policy ([domain-model.md](../architecture/domain-model.md#context-lily-core));
  `SendMessages` used by text and voice; and interruption arbitration (`PrepareInterruption`/
  `ResolveInterruption`: settings snapshot, history, context budget, decision-model provider
  lifecycle, threshold, fallback classification, retort directive and built-in defaults).
  `lily/app.Service` delegates `PrepareInterruption`/`ResolveInterruption` to
  `internal/lily/arbiter.Arbiter` over the same entity, preserving its public API, types, options
  and error aliases (`DefaultDecisionTimeout` included). `arbiter` owns provider build/close,
  prompts (including the single built-in decision prompt), budget and the interruption scenario;
  defaults and outcome rules stay in `domain`. Outbound contracts live in `internal/lily/ports`:
  `Generation[Stream]`, `InterruptionSettingsProvider`, `History`,
  `DecisionModel`/`DecisionModelFactory`. Future channels use the same `SendMessages` entry.
- `internal/conversation` keeps generation, history, the atomic exchange move
  ([ADR-0023](0023-move-exchange-on-create-conversation.md)), streaming and cancellation. Send
  commands carry `ComposeSystemPrompt func(basePrompt string) string`; conversation applies it
  once under the conversation lock to a copy of the active `ModelProfile` for that turn only
  (after validation, model build and message save) and never persists it. It imports no Lily
  package; the stage-1 `conversation/ports.SystemInstructions` bridge was removed.
- `internal/voice` keeps audio capture, playback, the voice session, execution of interruption
  outcomes and usage recording. `voice/ports.Dialogue.SendMessages` routes through Lily
  `SendMessages` (via bootstrap `dialogueAdapter`) and `voice/ports.Interruption` (`Prepare` at
  speech onset, `Resolve` after STT) is bridged by `lilyInterruptionAdapter`. Voice owns no
  decision-model port, no arbiter adapter and no arbiter settings read (`AudioPreferences` has no
  arbiter config); its outer 3 s timeout includes history, while Lily's inner 1.2 s decision stage
  starts after history and covers model build, budget, call and close.
- The decision engine `adapters/decision/decisions` implements `lily/ports.DecisionModel` as a
  provider-protocol adapter only: it returns the parsed answer, `Threshold`, usage and raw
  snapshot. Lily validates the trimmed choice and `confidence < threshold`, classifies fallback
  (precedence `cancelled` → `timeout` → `low_confidence` → `refused` → `invalid_response` →
  `rate_limited` → `unauthorized` → `invalid_request` → `provider_error`) and computes one
  resolution for execution and usage. Defaults `DefaultDecisionSystemPrompt` and
  `DefaultRetortPrompt` and outcome rules live in `lily/domain` (defaults exposed to the UI by
  bootstrap). The old `adapters/arbiter/decision` adapter is removed. Voice records decision
  usage from the Lily result (profile, outcome, duration, tokens, detail).
- Tools and integrations are distinct roles, not mutually exclusive classifications. Tools split
  implemented: `internal/tools` is a standalone package (definitions, registry with built-in
  `create_conversation` and custom overlay, validation, execution) consumed by conversation
  through `conversation/ports.ToolExecutor` and bridged by bootstrap once per service; the
  create-conversation callback is bound only to the built-in tool per execution
  ([ADR-0025](0025-standalone-tools.md)). Integrations are contract only: `internal/integrations`
  declares the root channel contract `ChannelKind`, `ChannelRef{Kind, ExternalRef}` and
  `ChannelResponder.SendText` outbound text. No integration runtime, bindings, adapters,
  consumers, registry, permission wiring or voice exists; tool integration uses `tools.Tool`
  separately without importing `internal/integrations`. Discord is a planned future channel
  (future turns send through Lily `SendMessages`; outbound text via `ChannelResponder`); OpenCode
  is a planned model-invoked `tools.Tool`, not a channel or turn driver.
- Permissions are contracts only: `internal/permissions` declares `Scope`, `Action`, `Decision`,
  `Request` and `Authorizer`. No stub implementation, enforcement checks, bootstrap wiring, UI or
  storage exists.
- Lily imports no consumer context, adapter, platform, UI or bootstrap; its outbound ports are
  bridged in `internal/bootstrap/lily.go` (`newLilyService` creates the single
  `lily/app.Service[ReplyStream]` over one Lily entity per application lifetime, plus
  `lilyGenerationAdapter`, `lilyInterruptionSettings`, `lilyHistory` and the decision factory).
  Consumers reach it through `voice/ports.Dialogue`, `voice/ports.Interruption` and UI
  `ChatBackend` (`internal/bootstrap/chat_backend.go`), so no dependency cycles arise.
- Present state: `internal/lily/{domain,app,ports,arbiter}` holds the entity, prompt and
  interruption policies, outbound ports, facade and arbitration scenario; `internal/tools` holds
  the standalone tools package; `internal/integrations` holds only the root channel contract;
  `chatBackend` and `dialogueAdapter` send through Lily; `voice/app` requires
  `voice/ports.Interruption`, executes the returned decision and records usage; history and turn
  state remain in `conversation` and `voice`. Integration runtime/bindings/adapters/consumers/
  registry/voice, permission enforcement/wiring/UI/storage, memory and emotions do not exist yet.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| A — one application-wide entity | **Chosen.** One identity across chats and channels; personality stays a settings concern; no multiple instances. |
| B — one entity per channel or conversation | Rejected: splits identity, duplicates personality and history policy; owner ruled out multiple instances. |
| C — global singleton | Rejected: hides lifetime and dependencies, couples tests; bootstrap owns the lifetime instead. |
| D — identity in `Settings`/`ModelProfile` or `Conversation` | Rejected: prompt or model edits would fork identity, and one entity spans conversations and channels. |

## Consequences

- **Easier:** one home for identity, prompt and channel-independent interruption policy; prompt and
  model changes stay ordinary settings edits; text and voice share one `SendMessages` entry; tools
  live in standalone `internal/tools`; `conversation` only receives a composer function and
  `voice` only executes decisions and records usage.
- **Harder:** bootstrap bridges four Lily outbound ports plus the `Dialogue`, `Interruption` and UI
  `ChatBackend` adapters; `voice/app` now requires `Interruption`; decision-model configuration and
  arbitration live behind Lily's ports and bridge, with the `arbiter` package separating the
  interruption scenario from the consumer facade and domain rules.
- **Trade-offs accepted:** one entity per application only; no global singleton; memory, emotions
  and permissions enforcement are not implemented; histories and turn state remain owned by
  `conversation` and `voice`; Lily classifies fallback from `lily/ports` decision sentinels.
  Prompt behavior (including whitespace),
  interruption outcomes, budget, threshold comparison and fallback precedence are preserved by the
  move; voice records decision usage from Lily's result, with duration measuring Lily's decision
  stage (excluding history, including model build and close).

See [ADR-0002](0002-modular-monolith-ddd.md), [ADR-0006](0006-app-tools.md),
[ADR-0007](0007-barge-in-arbiter.md), [ADR-0009](0009-profiles-and-secrets.md),
[ADR-0010](0010-decision-model-arbiter.md), [ADR-0012](0012-decision-context-budget.md),
[ADR-0023](0023-move-exchange-on-create-conversation.md),
[barge-in.md](../architecture/barge-in.md), [contexts.md](../architecture/contexts.md),
[ports.md](../architecture/ports.md), [project-structure.md](../architecture/project-structure.md),
[domain-model.md](../architecture/domain-model.md),
[conversation-contracts.md](../architecture/conversation-contracts.md),
[voice-contracts.md](../architecture/voice-contracts.md),
[settings-contracts.md](../architecture/settings-contracts.md),
[providers.md](../architecture/providers.md), [runtime.md](../architecture/runtime.md),
[discord.md](../integrations/discord.md), [opencode.md](../integrations/opencode.md),
[product-decisions.md](../product-decisions.md).
