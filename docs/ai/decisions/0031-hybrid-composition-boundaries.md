# ADR-0031: Strict Composition Root, Directed Adapters, Desktop Packages, Turns and Voice Preferences

Status: Accepted (2026-12-30); implemented (2026-12-30)
Date: 2026-12-30
Deciders: owner

## Context

`internal/bootstrap` is the composition root: it creates contexts, adapters, the engine registry
and UI services and owns lifecycle order. It also carried implementation that is not wiring:
bridge adapters, the Journal backend with its Wails window, the Wails event emitter, the turn
coordinator, and voice capability write reconciliation. The root package therefore mixed wiring
and lifecycle with mapping, desktop mechanics and coordination.

The owner finalized a strict composition root between the extremes of keeping everything in the
root and moving all bridges outward: bootstrap keeps only creation, wiring and lifecycle, while
boundary code lives in narrow directed adapters, desktop packages and standalone coordination
packages.

## Decision

### Strict composition root

- `internal/bootstrap` owns creation, wiring and lifecycle only: construction of contexts,
  adapters, engine registries and UI services, registration, lifecycle order and assembly of the
  packages below. Only it knows every context, adapter and UI package
  ([contexts.md](../architecture/contexts.md#import-rules) rule 8).
- Mapping bodies, desktop adapters, turn coordination and voice preference coordination do not
  live in the root.

### Directed narrow adapters under `internal/bootstrap/internal`

- Narrow technical adapters live in `internal/bootstrap/internal/<direction>`, one package per
  direction: `dialogue`, `usage`, `lily`, `mcptools`, `mcpui`, `conversationprefs`, `audioprefs`,
  `enginesecrets`, `settingssecrets`, `enginecatalog`, `enginefactory` and `chatui`. Each maps
  one consumer port or UI contract to its provider and holds no business rules, state ownership or
  lifecycle; `chatui` carries the UI chat backend and UI reply-event subscriber.
- There is no shared package across directions; a common bridge or helper package is forbidden.
  Each adapter has a strict import allowlist, may not import the bootstrap root or sibling
  adapter packages, and is imported only by bootstrap wiring.
- MCP runtime constraints of [ADR-0030](0030-mcp-supporting-runtime.md) stay in force:
  `internal/mcp` keeps its production import allowlist and imports no context, adapter, tools, UI,
  engines or bootstrap. Only bootstrap wiring and the `mcptools` and `mcpui` adapters import it;
  every other production package, including the other directed adapters, is forbidden.

### Desktop packages

- `internal/desktop/journal` owns the Journal backend over platform logging and configuration
  (info, tail, incremental reads, recording level, reveal, window open) and the Journal Wails
  window orchestration (create, focus/reopen, bounds, close tracking). Its production imports are
  limited to the standard library, Wails, `internal/ui`, `internal/platform/logging` and
  `internal/platform/config`; only bootstrap wiring imports it
  ([journal.md](../architecture/journal.md#journal-ui-service),
  [ADR-0017](0017-journal-window-and-jsonl-log.md)). This placement supersedes ADR-0017's
  bootstrap placement; behavior is unchanged.
- `internal/desktop/events` forwards UI events to the Wails application once attached; its
  production imports are limited to the standard library and Wails, and only bootstrap wiring
  imports it.

### `internal/turns`

- `internal/turns` owns application-level turn coordination: admission order, single active
  reply, voice origin, starting a turn through Lily's send entry via the directed `lily` starter
  adapter, reading the conversation reply stream and events and IDs, event fan-out and
  cancellation, and retiring residual speech before the next turn.
- It talks to the rest only through narrow interfaces and the conversation stream/event
  contract. It does not import or know UI, Voice or Wails; UI event sinks and voice handlers are
  subscribers connected by bootstrap, and the turns package imports only the standard library
  and conversation stream/events and domain IDs.
- It owns neither history nor statistics: dialogue history and context reads stay with
  conversation and persistence and UI reads them directly; usage and statistics stay with usage
  and its consumers and UI reads them directly.
- It is a standalone coordination package, not a bounded context: no domain aggregate, domain
  events or persistence. No message queue is introduced; a send while a reply is active stays
  rejected or unavailable ([ADR-0028](0028-one-lily-one-history.md)).

### Voice preference coordination and unavailable voice backend

- `internal/voiceprefs` is a standard-library-only coordinator consumed only by bootstrap
  wiring. It writes the two voice capability switches through narrow interfaces and, after a
  successful write with the settings lock already released, synchronously asks the voice backend
  to reconcile; reconcile errors are only logged and never fail persistence. The UI settings
  backend is decorated so only those two capability writes delegate to the coordinator. This
  placement supersedes the bootstrap wrapper placement of
  [ADR-0026](0026-voice-capabilities-playback-suppression-and-metering.md); behavior is unchanged.
- The unavailable voice backend lives in `internal/voice/app` without UI or settings imports;
  bootstrap wires it as a no-op reconciler.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| Keep everything in `internal/bootstrap` | Rejected: the root keeps implementing mapping, desktop and coordination logic, burying wiring review in implementation and blocking independent tests or replacement. |
| Move all bridges outward next to contexts or into a shared adapter area | Rejected: breaks the rule that only the composition root knows everyone; bridges would import several contexts and UI, risking cycles and a second wiring hub. |
| One shared bootstrap-internal bridge package | Rejected: recreates the root pile under another name and couples unrelated directions; separate narrow packages keep each direction isolated. |
| Put turn coordination inside conversation, UI or voice | Rejected: turns coordinate those parts; conversation and voice must not know UI, and UI contains no coordination rules. |

## Consequences

- Simpler: the root stays wiring and lifecycle; direct-adapter, desktop and coordination packages
  are isolated and testable; bootstrap-internal adapters cannot leak to other consumers.
- Accepted trade-off: more packages and wiring boilerplate; turns declares subscriber interfaces
  instead of referencing UI and voice, bootstrap-internal adapters are reusable only inside the
  bootstrap tree by design, and voice preference writes pass through a small stdlib coordinator
  and UI decorator.
- Unchanged: context boundaries, consumer-declared ports, [ADR-0028](0028-one-lily-one-history.md)
  turn behavior, [ADR-0026](0026-voice-capabilities-playback-suppression-and-metering.md) voice
  capability semantics, [ADR-0030](0030-mcp-supporting-runtime.md) MCP runtime rules and the
  Journal contracts.

## References

- [ADR-0017](0017-journal-window-and-jsonl-log.md), [ADR-0026](0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0028](0028-one-lily-one-history.md), [ADR-0030](0030-mcp-supporting-runtime.md)
- [contexts.md](../architecture/contexts.md), [project-structure.md](../architecture/project-structure.md),
  [journal.md](../architecture/journal.md), [runtime.md](../architecture/runtime.md),
  [settings-contracts.md](../architecture/settings-contracts.md),
  [voice-contracts.md](../architecture/voice-contracts.md)
