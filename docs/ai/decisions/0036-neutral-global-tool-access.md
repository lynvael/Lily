# ADR-0036: Neutral Global Tool Access and Peer Tool Sources

Status: Accepted (2026-12-30); composition, access gating, peer-source and binding placement
moved from `internal/tools` to `internal/toolpool`, and the MCP UI global-switch compatibility
entry point plus MCP snapshot global flag removed by [ADR-0037](0037-toolpool-package.md)
(2026-12-30: access, generation and switch semantics unchanged)
Date: 2026-12-30
Deciders: owner
Author: Luno

## Context

Native desktop tools share the default-on global tool switch with MCP tools, but the switch,
its revocation generation and the combined tool registry still belonged to the MCP runtime and
its bootstrap adapter ([ADR-0029](0029-mcp-tools-and-system-instructions.md),
[ADR-0030](0030-mcp-supporting-runtime.md)). Any tool that is not an MCP tool would depend on
MCP ownership to be offered, gated or revoked, and future integrations would either route through
MCP or fork access logic. Tool composition would also stay in adapter code instead of the
standalone tools contract or the composition root ([ADR-0025](0025-standalone-tools.md),
[ADR-0031](0031-hybrid-composition-boundaries.md)). The owner approved moving neutral global
access into neutral owners, keeping MCP as one peer source and preserving existing persisted and
UI compatibility names.

## Decision

- **Neutral switch with the compatibility key.** The global tool switch persists in
  `settings.json` under the existing key `mcpEnabled`: a missing key loads as enabled, an
  explicit `false` is preserved, and no migration or key rename occurs. The settings API is
  named neutrally and change-tracked for tools, not MCP. MCP preferences keep only per-server
  switches, per-tool switches and trust fingerprints.
- **Settings owns the committed access snapshot and revocation generation.** The snapshot pairs
  the enabled flag with a process-local generation and is published atomically with the
  preferences only after a persisted save succeeds; reads are lock-free and fail closed before
  settings are loaded. The generation advances only when a committed save changes the effective
  switch value, in either direction; a same-value save or an unrelated settings save leaves it
  unchanged. A load that publishes a different value than the previously published one advances
  it too. The generation is never persisted: a restart starts fresh, which is safe because reply
  bindings never leave the process. Revocation is decided at commit, not by a peer runtime.
- **Tools composes generic peer sources behind opaque bindings.** `internal/tools` stays
  standard-library only and the conversation tool-executor port is unchanged. The composed
  registry wraps a base registry with ordered peer sources and an access provider. A peer source
  supplies a source id, definitions and lookup for its own local binding; it never sees the
  global generation, the access snapshot, other sources or UI. Offered definitions exist only
  while the snapshot is loaded and enabled. Each offered binding is an opaque composite of the
  access generation, the source id and the peer-local binding that consumers only echo back.
  Unbound lookup never resolves. Discovery grants a tool name to its first owner: base tools
  first, then peers in registration order; peer source ids must be non-empty, unique and not the
  reserved local source id, and invalid or duplicate sources are ignored deterministically.
  Bound lookup and execution re-resolve against the current snapshot and offered set: loaded and
  enabled, matching generation, name ownership, source id and peer-local lookup must all hold,
  or the tool is unavailable. Switching off revokes bindings; switching back on advances the
  generation again, so calls captured from an earlier reply stay dead even when the peer still
  offers the same local binding. Execution removes the registry wrapper and hands the peer its
  own local binding; the peer remains responsible for its trust, session, tool-switch and call
  checks at bound lookup and execution.
- **MCP is a peer adapter only.** `internal/mcp` keeps MCP server lifecycle, transports,
  trust/fingerprint revocation, per-server and per-tool switches, tool naming, instance bindings
  and call authorization, but no longer owns the global switch, a global generation or a global
  setter. It reads the neutral access snapshot alongside its MCP preferences and enforces both
  on definitions, bound lookup and calls. It applies the committed switch to running sessions
  only through a reconcile hook that starts or stops servers under its runtime/trust mutation
  lock; the hook never decides revocation. The `mcptools` adapter now only presents the runtime
  as a peer source (source id `mcp`) and maps definitions, results and metadata to the tools
  contract; its registry and executor are removed. The composed registry reaches conversation
  through a directed `toolsexecutor` adapter, added to the directed adapter list of
  [ADR-0031](0031-hybrid-composition-boundaries.md); `mcpui` is unchanged. The MCP production
  import allowlist stays as in ADR-0030, and `mcptools` imports only the standard library, MCP
  and tools.
- **Neutral coordination owned outside the root.** `internal/toolprefs` is a standalone neutral
  coordinator consumed only by bootstrap wiring; it imports only the standard library and
  settings domain, never MCP, tools or bootstrap, and those limits are lint-enforced. Its narrow
  interfaces are a store (write the switch, read the committed snapshot) and a reconciler (apply
  the committed snapshot to a peer runtime). One lock serializes switch writes with post-save
  reconcile: a failed save leaves state unchanged and skips reconcile; after a successful save
  the coordinator reads the committed snapshot and reconciles while still holding the lock;
  reconcile errors are logged and never fail the committed save. Reads stay lock-free through
  the store and fail closed before load. Bootstrap wires the settings service and MCP manager
  into the coordinator, builds the composed registry from the native base registry, the settings
  access provider and the MCP peer source, passes it through `toolsexecutor` to conversation,
  registers the neutral UI tools service and supplies the coordinator as the MCP UI compatibility
  backend. The composition root only creates and wires.
- **Neutral UI with a compatibility delegate.** The tools UI service exposes neutral get/set of
  the global switch and returns the committed value; the frontend uses only this neutral service
  and its tools state. The MCP UI service keeps `SetMCPEnabled` solely as a compatibility entry
  point: it delegates to the neutral switch, then projects the MCP snapshot; a failed save
  returns the error without querying MCP, and a missing backend is an error. The MCP snapshot's
  global flag reflects the committed neutral switch.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| Keep the global switch and generation in the MCP runtime | Rejected: non-MCP tools would depend on MCP ownership to be offered or revoked, and every new peer would route through MCP or duplicate access logic. |
| Compose tools inside the bootstrap or MCP adapter registry | Rejected: keeps composition and gating in adapter code, couples the generic registry to MCP and breaks the strict composition root of ADR-0031. |
| Track the generation in the tools registry or in each peer | Rejected: revocation must advance atomically with the committed save in one owner; split generators can disagree and revive stale bindings, and the tools package would gain mutable state. |
| Rename the persisted key and UI method with a migration | Rejected: breaks existing `settings.json` files, generated callers and downgrade; the compatibility key and delegate keep the old surface working while internal naming is neutral. |
| Reconcile before saving or asynchronously after saving | Rejected: reconciling first couples persistence to runtime failure, and asynchronous reconcile reorders rapid toggles; a serialized post-save reconcile with the access gate already active at commit is simpler and deterministic. |

## Consequences

- Simpler: a new peer integration reuses the same gating, revocation and composition without
  changing settings or MCP; the switch and its generation have one owner; MCP is an ordinary
  peer; bootstrap remains wiring; MCP keeps its own trust and per-server/per-tool rules.
- Accepted trade-offs: generic peer sources and encoded bindings add indirection, and binding
  format becomes a registry concern that must stay opaque to consumers; every offer and dispatch
  rechecks the snapshot and re-resolves the binding; the generation is process-local and reset by
  restart (safe because bindings never cross a process); reconcile is best-effort and logged, so
  a peer runtime can briefly lag or outlive a committed switch while the access gate already
  denies offers, bound lookup and dispatch; compatibility names (`mcpEnabled`, `SetMCPEnabled`)
  stay MCP-branded although their meaning is neutral; each peer must still enforce its own trust
  and per-tool checks in bound lookup and execution.
- Unchanged: per-reply binding and next-reply application, trust, config and budget rules of
  ADR-0029; native desktop tool set, permissions, workspace and revocation behavior of
  [ADR-0035](0035-native-desktop-tools.md); MCP runtime placement and import allowlist of
  ADR-0030; strict composition root of ADR-0031; atomic settings persistence, defaults and
  missing-value compatibility.
- Verification: automated Go tests cover committed-only generation increments, coordinator
  serialization and reconcile failure handling, composed registry gating, source and name rules
  and stale bindings, MCP peer denial after switch-off and non-revival after switching back on,
  neutral UI service and compatibility delegation, and the persisted compatibility key. Frontend
  pure-module tests cover the neutral tools switch state. Live third-party MCP servers, native
  desktop UI smoke and real-provider tokenization remain manual or pending as recorded in
  ADR-0035 and [settings-contracts.md](../architecture/settings-contracts.md#verification-and-pending-gates).

## References

- [ADR-0025](0025-standalone-tools.md), [ADR-0029](0029-mcp-tools-and-system-instructions.md),
  [ADR-0030](0030-mcp-supporting-runtime.md), [ADR-0031](0031-hybrid-composition-boundaries.md),
  [ADR-0035](0035-native-desktop-tools.md)
- [contexts.md](../architecture/contexts.md), [conversation-contracts.md](../architecture/conversation-contracts.md),
  [settings-contracts.md](../architecture/settings-contracts.md),
  [project-structure.md](../architecture/project-structure.md),
  [runtime.md](../architecture/runtime.md), [product-decisions.md](../product-decisions.md) item 69
