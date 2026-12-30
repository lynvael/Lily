# ADR-0037: Tool Pool Package and Removal of the MCP Global Switch Surface

Status: Accepted (2026-12-30); partially supersedes
[ADR-0036](0036-neutral-global-tool-access.md) (2026-12-30: composed registry, access gating and
peer-source bindings move to `internal/toolpool`; the MCP UI global-switch compatibility surface
and MCP snapshot global flag are removed; access, generation and switch semantics unchanged)
Date: 2026-12-30
Deciders: owner
Author: Luno

## Context

[ADR-0036](0036-neutral-global-tool-access.md) put generic peer-source composition, the access
provider and opaque bindings in the tools contract package, and kept an MCP-branded compatible
global switch entry point plus a global flag in MCP snapshots. That left the core tool contract
carrying access policy and composition concerns, and left MCP and its UI surface exposing a second
global switch API after the switch had become neutral. The owner approved separating the
composition layer and removing the MCP global switch surface, so tools stays a minimal contract
and MCP owns only MCP concerns.

## Decision

- **Core tools contract stays minimal.** `internal/tools` keeps definitions, semantic metadata,
  calls, results, tools, registries and execution validation, including the binding fields and the
  optional bound-lookup path used by the executor. It does not own the global access snapshot,
  access gating, peer sources, composite binding encoding or revalidation. It stays
  standard-library-only and does not import settings, runtimes or the pool.
- **New neutral `internal/toolpool` owns composition and gating.** It owns the committed access
  value and provider (`Access`, `AccessProvider`), the peer source contract (`Source`), the
  composed registry, opaque binding encoding and decoding, source and name ownership, bound-lookup
  and dispatch revalidation, and `ErrNotAvailable`. Its registry implements the tools registry
  contract and stays generic over the event type. It imports only the standard library and
  `internal/tools`; import lint enforces that purity and restricts consumers to bootstrap wiring
  and its adapters. ADR-0036 entry semantics are unchanged: fail closed before load or when
  disabled, first owner by name (local tools then registered sources), deterministic rejection of
  invalid or duplicate source ids, generation plus source plus local binding checked on every bound
  lookup and execution, unbound lookup never resolving, and stale bindings staying dead across
  off-and-on transitions.
- **Bootstrap wires the pool.** The composition root builds the native base registry, adapts the
  committed settings access snapshot to a fail-closed access provider, adapts MCP as a peer
  source, and constructs the pool from those three pieces. The composed registry still reaches
  conversation through the unchanged directed tool-executor adapter; bootstrap holds no gating or
  mapping rules beyond wiring ([ADR-0031](0031-hybrid-composition-boundaries.md)). The neutral
  switch coordinator and neutral UI tools service remain the only global-switch write and UI path.
- **MCP is a peer source adapter only.** The bootstrap-internal MCP tools adapter presents the MCP
  runtime as a `toolpool.Source` with source id `mcp` and maps definitions, results and metadata
  to the tools contract. It owns no registry, executor, gate or state. The MCP runtime keeps
  lifecycle, transports, trust, per-server and per-tool switches, names, instance bindings and
  call authorization; it reads the neutral access snapshot and enforces it on definitions, bound
  lookup and calls.
- **No MCP-branded global switch surface.** The MCP UI service exposes only MCP management: the
  MCP server and tool snapshot, reload, trust confirmation, reconnect, and per-server and
  per-tool switches. It no longer exposes the legacy global-switch entry point or a tools-backend
  hook, and MCP runtime and UI snapshots no longer carry a global enabled flag. The neutral tools
  UI service remains the sole API for reading and writing the global switch. The persisted
  compatibility key `mcpEnabled`, default-on behavior, committed-save generation and revocation
  semantics, and settings ownership of ADR-0036 are unchanged.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| Keep composition and gating in `internal/tools` | Rejected: the core contract consumed by executors and tool providers would own access policy, binding format and peer composition; a separate pool keeps tools minimal and reusable. |
| Put composition in bootstrap or in the MCP adapter | Rejected: generic gating and binding rules would live in the composition root or a single peer adapter, coupling future sources to MCP or bootstrap and violating ADR-0031. |
| Keep the MCP UI global-switch entry point, tools-backend hook and snapshot global flag for compatibility | Rejected: the frontend already uses only the neutral tools service and no caller remains; a second global-switch surface keeps MCP-branded ownership and risks divergence. |
| Merge pool composition and switch coordination into one package | Rejected: the pool is generic read-side composition over an injected snapshot, while coordination owns serialized writes, persistence and reconciliation; they differ in dependencies, consumers and tests. |

## Consequences

- Simpler: the tools contract stays core-only; access gating, source composition and binding
  rechecks have one neutral owner; MCP and its snapshots no longer carry global switch state, so
  MCP is decoupled from the global switch API; future tool sources reuse the pool without an MCP
  dependency.
- Accepted trade-offs: one extra package and contract indirection (`Access`, `AccessProvider`,
  `Source`, `Registry`, `ErrNotAvailable`) to learn and pass through; bootstrap wiring gains an
  explicit composition step with three inputs (native base, settings access provider, MCP source);
  the pool is a bootstrap-side generic package rather than a context and is consumed only within
  the bootstrap tree; removing the MCP UI global-switch entry point and snapshot flag is a Go API
  break for out-of-repo callers (none in this repository; the frontend uses only the neutral
  tools service); binding format stays opaque and internal to the pool, and each offer, bound
  lookup and dispatch still rechecks access and peer state.
- Unchanged: frontend behavior and contracts (the global switch still goes through the neutral
  tools service, MCP settings still use MCP-only management, and generated bindings only lose
  unused methods); persisted `mcpEnabled` key, defaults and compatibility; settings-owned
  generation and revocation semantics; native tool set, permissions and workspace rules; MCP
  trust, per-server and per-tool switches, runtime placement and import allowlist; conversation
  tool-executor port; strict composition root.
- Verification: pure Go tests for the pool cover fail-closed and disabled gating, local and source
  lookup, local-binding preservation and rechecks, invalid, stale and wrong-source bindings,
  deterministic collisions and malformed binding decoding; MCP integration tests exercise the MCP
  source through the pool; import-boundary lint enforces pool purity and consumer restrictions,
  adapter purity and tools purity; UI and frontend tests cover the neutral tools service and
  MCP-only snapshots. Live third-party MCP servers and manual desktop smoke remain the pending
  gates recorded in [ADR-0029](0029-mcp-tools-and-system-instructions.md) and
  [ADR-0035](0035-native-desktop-tools.md).

## References

- [ADR-0025](0025-standalone-tools.md), [ADR-0029](0029-mcp-tools-and-system-instructions.md),
  [ADR-0030](0030-mcp-supporting-runtime.md),
  [ADR-0031](0031-hybrid-composition-boundaries.md),
  [ADR-0035](0035-native-desktop-tools.md),
  [ADR-0036](0036-neutral-global-tool-access.md)
- [contexts.md](../architecture/contexts.md),
  [project-structure.md](../architecture/project-structure.md),
  [runtime.md](../architecture/runtime.md),
  [settings-contracts.md](../architecture/settings-contracts.md),
  [conversation-contracts.md](../architecture/conversation-contracts.md)
