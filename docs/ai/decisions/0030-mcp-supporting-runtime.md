# ADR-0030: MCP as a Supporting Runtime

Status: Accepted (2026-12-30); implemented (2026-12-30); ownership of the global switch, access
generation and combined tool registry partially superseded by
[ADR-0036](0036-neutral-global-tool-access.md) (2026-12-30: neutral access and generic tools
composition; MCP remains a peer source and runtime)
Date: 2026-12-30
Deciders: owner

## Context

MCP server management combines configuration loading, stdio and Streamable HTTP transports,
session lifecycle, trust/fingerprint revocation, tool discovery and bound tool calls. It is
driven by settings preferences and consumed by the chat tool loop and the Tools settings screen.

Leaving this logic in composition-root wiring mixes infrastructure with adapters and lifecycle
wiring. Modelling it as a bounded context would invent domain aggregates, events, persistence and
consumer ports that MCP does not have: its job is runtime mechanics over configuration and
settings, not a business domain. The owner chose a standalone supporting runtime package.

## Decision

- **Standalone supporting runtime.** `internal/mcp` is a supporting runtime, not a bounded
  context: it owns MCP server lifecycle, transports, trust and revocation state, tool names,
  offered tool bindings, tool calls, result truncation and safe runtime errors. It has no domain
  aggregate, domain events, persistence or consumer-port layer of its own. It consumes validated
  MCP server definitions from `internal/platform/config` and MCP preferences/trust through a
  narrow settings interface over `internal/settings/domain`.
- **Strict production dependencies.** Production code in `internal/mcp` may import only the Go
  standard library, the MCP SDK, `internal/platform/config` and `internal/settings/domain`. It
  must not import contexts, adapters, `internal/tools`, UI, bootstrap, engines or other platform
  packages. Import-boundary lint rules enforce this allowlist in CI.
- **Bootstrap-only consumption and ownership.** In production, only the composition root
  (`internal/bootstrap`) imports `internal/mcp`. Bootstrap owns runtime construction, start/close
  lifecycle and wiring, the combined tool registry (custom tools + MCP tools), the tools adapter
  mapping runtime definitions/results/bindings into the standalone tools contract, and the UI
  backend adapter mapping snapshots to safe UI DTOs. No other production package imports the
  runtime; import-boundary lint rules enforce this consumer restriction.
- **Unchanged contracts.** MCP configuration, trust, switches, tool binding/revocation and budget
  rules remain owned by [ADR-0029](0029-mcp-tools-and-system-instructions.md),
  [settings-contracts.md](../architecture/settings-contracts.md#mcp-server-configuration),
  [conversation-contracts.md](../architecture/conversation-contracts.md#reply-lifecycle-and-tool-loop)
  and [runtime.md](../architecture/runtime.md#startup-and-shutdown). This ADR records placement
  and dependency direction only.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| Bounded DDD context with domain, app and ports packages | Rejected: no business domain, aggregate, events, persistence or consumer ports exist; the package is runtime mechanics over config, settings and external transports. |
| Keep MCP implementation inside `internal/bootstrap` | Rejected: composition root should own wiring, lifecycle order and adapters, not MCP transports, trust state and tool authorization; keeping code there blocks isolated runtime tests and blurs the composition-root rule. |
| Treat MCP as a leaf adapter behind a consumer port | Rejected: MCP is not a single protocol adapter with one consumer port; it serves both the tool executor bridge and the UI backend with settings-driven trust and authorization state. |
| Import the runtime directly from conversation, tools or UI | Rejected: conversation and UI would depend on MCP mechanics; tools stays standard-library-only and UI sees only safe DTOs through bootstrap. |

## Consequences

- Simpler: MCP transports, trust, tool binding and lifecycle are isolated and independently
  testable; the composition root remains wiring and adapters; tools stays a pure standalone
  package; UI receives only safe snapshot DTOs.
- Accepted trade-off: the runtime is a package-level supporting runtime without a context port
  abstraction, so its exported API is intended only for bootstrap. Adding another production
  consumer requires revisiting the dependency rule and lint allowlist.
- Verification: import-boundary lint in CI enforces the production allowlist and bootstrap-only
  consumption; runtime and bootstrap integration tests cover trust, reload, revocation, tool
  binding and dispatch denial ([testing.md](../standards/testing.md)). Live third-party MCP
  servers and native desktop smoke remain pending as recorded in ADR-0029.

See [ADR-0029](0029-mcp-tools-and-system-instructions.md),
[contexts.md](../architecture/contexts.md), [project-structure.md](../architecture/project-structure.md),
[ports.md](../architecture/ports.md), [runtime.md](../architecture/runtime.md),
[product-decisions.md](../product-decisions.md) item 67.
