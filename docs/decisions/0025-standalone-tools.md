# ADR-0025: Standalone Tools Package and Executor Port

Status: Accepted (2026-12-28); implemented (2026-12-28)
Date: 2026-12-28
Deciders: owner

Relates to: [ADR-0006](0006-app-tools.md) (app tools via LLM function calling; construction and
ownership narrowly amended here), [ADR-0023](0023-move-exchange-on-create-conversation.md)
(atomic exchange move; unchanged), [ADR-0024](0024-one-lily-entity.md) (tools and integrations
are distinct; tools split delivered).

## Context

ADR-0006 placed tool definitions, the `AppTool`/`ToolRegistry` interfaces, registry construction
and tool execution inside `conversation/app`; `conversation/app.NewService` built the registry
with `WithTools` as an overlay option. The LLM loop, tool-call artifacts, metering and the
atomic `create_conversation` exchange move belong to conversation, but tool definitions,
registry lookup, argument validation and generic execution are standalone concerns that should
not make conversation import a tools package or own its construction. ADR-0024 already separated
model-invoked tools from integrations; this ADR extracts the tools split without changing tool
semantics.

## Decision

- **Standalone package.** `internal/tools` owns `Definition`, `Call`, `Result[Event]`,
  `Tool[Event]`, `Registry[Event]` and `Execute`; it imports only the standard library and no
  context, engine, platform, permission, UI, adapter or bootstrap package. `NewRegistry` ignores
  nil/empty-name tools and keeps the first duplicate name; `NewDefaultRegistry(custom)` overlays
  the custom registry before the built-in `create_conversation` (custom shadows built-in in
  `Definitions` and `Lookup`).
- **Validation and execution.** `tools.Execute(ctx, registry, call, create)` resolves the tool
  first, requires complete JSON-object arguments (empty or non-object arguments are rejected),
  passes the call to the tool, and encodes unknown tools, invalid arguments, tool errors and
  empty error content as JSON error tool results. `Result[Event]{Content, IsError, Events}` is
  generic over the event type.
- **Consumer port.** `conversation/ports` declares `ToolDefinition`, `ToolCall`,
  `ToolResult[Event]`, `ToolCreateConversationFunc` and `ToolExecutor[Event]`
  (`Definitions() []ToolDefinition`; `Execute(ctx, ToolCall, ToolCreateConversationFunc)
  ToolResult[Event]`). Conversation production code must not import `internal/tools`;
  `conversation/app.NewService` takes the executor as a required constructor dependency and no
  longer has `WithTools`, `AppTool` or `ToolRegistry`.
- **Bootstrap ownership.** `internal/bootstrap/tools.go` adapts `tools.Registry[ReplyEvent]` to
  `conversation/ports.ToolExecutor[ReplyEvent]` via `toolExecutorAdapter`; `newToolExecutor(nil)`
  builds the default registry (built-in `create_conversation` plus the custom overlay hook for
  tests/future tools) once per conversation service and passes it to `conversation/app.NewService`.
- **Built-in-only per-execution callback.** Each generation passes its own
  `ToolCreateConversationFunc` to `ToolExecutor.Execute`. The bootstrap adapter translates it to
  `tools.CreateConversationFunc`; `tools.Execute` binds it only to the concrete built-in
  `create_conversation` tool. Custom tools (including a custom tool shadowing
  `create_conversation`) receive only `Execute(ctx, call)` and cannot trigger a conversation
  transfer. Concurrent generations receive isolated callbacks; each built-in call returns the
  committed result content, and repeated calls return the first destination content without a
  second transfer.
- **Conversation retains the LLM loop.** Conversation still owns the bounded tool-round loop,
  tool-call artifact lifecycle, event sanitization and emission (terminal tool events filtered),
  metering, cancellation and the atomic exchange move of ADR-0023. `create_conversation` still
  plans and commits the move through the generation's active callback; the standalone tools
  package never performs persistence or exchange moves.
- **Permissions remain unimplemented.** `internal/permissions` stays types/interfaces only; tools
  import no permissions package, and no permission checks, approval UI or wiring exist.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| Keep `AppTool`/`ToolRegistry` and `WithTools` in `conversation/app` (ADR-0006 status quo) | Rejected: mixes registry/validation/execution with generation ownership; blocks reuse by future tool/integration consumers. |
| Move the tool loop or `create_conversation` move into `internal/tools` | Rejected: would make tools depend on conversation aggregates, persistence and generation cancellation; ADR-0023 atomicity stays in conversation. |
| Inject a raw `tools.Registry` into `conversation/app` or keep `WithTools` | Rejected: conversation would import the tools package or duplicate its interfaces; the consumer-owned `ToolExecutor` port keeps the boundary testable. |
| Construct the registry per turn or in the UI/adapter layer | Rejected: definitions and registry are stable per service; bootstrap constructs the adapter once. |

## Consequences

- **Easier:** tool registry, validation and execution are independently testable and reusable;
  future tools implement `tools.Tool[Event]` without touching conversation; `conversation/app`
  depends only on its consumer port; bootstrap keeps one registry per service.
- **Harder:** `conversation/app.NewService` requires an explicit executor, tests and integration
  wiring supply a test/default adapter, and custom tool injection uses the standalone tools type
  at the composition root rather than `WithTools`.
- **Preserved:** ADR-0006 LLM port, tool-round semantics and `create_conversation` behavior;
  ADR-0023 exchange ownership and atomicity; conversation-only move authorization (custom tool
  events still cannot transfer).
- **Trade-offs accepted:** custom tools cannot receive the create-conversation callback; a
  shadowing custom `create_conversation` replaces the built-in and therefore does not transfer;
  permissions enforcement is deferred.

See [conversation-contracts.md](../architecture/conversation-contracts.md),
[ports.md](../architecture/ports.md), [contexts.md](../architecture/contexts.md),
[project-structure.md](../architecture/project-structure.md),
[runtime.md](../architecture/runtime.md), [domain-model.md](../architecture/domain-model.md),
[ADR-0006](0006-app-tools.md), [ADR-0023](0023-move-exchange-on-create-conversation.md),
[ADR-0024](0024-one-lily-entity.md).
