# Project structure

Status: Current
Scope: stable placement principles and their reasons: where responsibilities belong, the single
composition-root rule, ownership of state and adapters, native source versus provisioned
artifacts, and the UI boundary. Context boundaries, dependency direction and import rules belong
to [contexts.md](contexts.md); runtime wiring, startup and shutdown, build constraints, native
provisioning and generated bindings belong to [runtime.md](runtime.md); storage belongs to
[persistence.md](persistence.md); frontend internals belong to
[frontend.md](../standards/frontend.md). This document states principles, not the current
directory tree or file inventory; code shows that.

## Placement principles

### One composition root and a thin entry

The executable entry only translates process signals into a composition-root run; it contains no
logic and registers no adapters. The composition root is the only place where contexts, adapters,
the engine registry and the UI meet, and the only place allowed to know concrete choices, bridge
adapters and lifecycle order. Everything else reaches other parts through declared ports.

Why: dependency inversion becomes concrete in one reviewable place; tests substitute fakes at
those ports; adapters stay replaceable; and there is one lifecycle instead of hidden initialization
side effects. Runtime order and seam invariants are owned by
[runtime.md](runtime.md#startup-and-shutdown) and
[contexts.md](contexts.md#runtime-wiring-owned-by-the-composition-root).

### Dependency direction follows ownership

Each context owns its domain invariants, use cases and consumer-declared ports. Outside code
reaches a context only through those ports or the provider's public app API, and cross-context
bridges live only in the composition root tree: bootstrap wiring and its directed adapters under
`internal/bootstrap/internal/<direction>`. If a dependency would point the wrong way, the
contract moves into a consumer port rather than a shared package.

Why: arrows point inward toward invariants, dependency cycles stay forbidden, and infrastructure
choices do not leak into domain rules. Allowed edges, forbidden imports and enforcement belong to
[contexts.md](contexts.md#import-rules).

### Adapters are leaves; shared algorithms stay pure

Outbound adapters implement consumer ports and never import other adapters or the UI. Shared pure
algorithms such as resampling, frame slicing and probability-based voice segmentation live in
pure code, avoid CGO and use table-driven tests.

Directed technical adapters under `internal/bootstrap/internal/<direction>` bridge one consumer
contract each, with one package per direction and no shared bridge package. The directions are
`dialogue`, `usage`, `lily`, `mcptools`, `mcpui`, `toolsexecutor`, `conversationprefs`,
`audioprefs`, `enginesecrets`, `settingssecrets`, `enginecatalog`, `enginefactory` and `chatui`;
`mcptools` is the MCP source adapter for `internal/toolpool`, `toolsexecutor` adapts the tool
pool registry to conversation's tool-executor port, and `chatui`
carries the UI chat backend and UI reply-event subscriber. They have strict import allowlists,
may not import the bootstrap root or sibling adapter packages, and are imported only by
bootstrap wiring ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).

The desktop layer is separate from outbound context adapters: `internal/desktop/journal`
implements the Journal backend over platform logging/configuration and its Wails window
orchestration with its own import allowlist, while `internal/desktop/events` forwards UI events
to the Wails application once attached, importing only the standard library and Wails; only the
composition root imports and wires them
([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).

Why: leaves can be swapped and tested independently without pulling infrastructure into each
other; pure algorithms run without audio hardware, native libraries or a build tag, so they are
testable everywhere and reusable by several adapters.

Committed upstream native source travels as a Go package with its own binding, never as a
prebuilt library or downloaded artifact; provisioned runtime binaries stay outside version
control and follow their own provisioning path. Why: source remains reviewable and reproducible
from the toolchain, while binary availability, packaging and pinning are environment concerns
with their own verification ([runtime.md](runtime.md#build-and-native-provisioning)).

### Lily stays one context and one entity

Lily keeps its domain rules (entity, prompt policy, outcome and defaults), outbound ports, app
facade and interruption arbiter inside one context; the arbiter is a scenario over the same
entity, not a separate context. Decision adapters implement only Lily's decision port as protocol
adapters and there are no arbiter-specific adapters; arbitration stays in the arbiter, delegated
by the app, and defaults stay in the domain.

Why: one Lily entity exists per application lifetime
([ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md)). A protocol-only
decision adapter keeps the model technology replaceable without duplicating the entity or
splitting the context, and arbitration policy has one owner ([barge-in.md](barge-in.md)).

### Standalone tools never live inside conversation

The `internal/tools` package owns core app tool primitives, a static registry, JSON argument
validation and `Execute`, reached only through the conversation tool-executor port. The package
contains no built-in tools and no access or composition logic. `internal/toolpool` is a generic
standalone composition package that owns the access snapshot contract, peer source contract,
registry, opaque source/generation/local binding envelope, `ErrNotAvailable` and dispatch
recheck; it imports only the standard library and `internal/tools`, knows no peer runtime, and is
consumed only inside the bootstrap tree (bootstrap wiring and its adapters). Built-in
native tools live in `internal/nativetools`, a supporting adapter consumed only by bootstrap
wiring that implements the tools contract and imports only
`internal/tools`, the standard library and `golang.org/x/sys`; OS side effects are isolated in
build-tagged platform files behind clipboard, launcher and system-probe interfaces with
non-Windows stubs and test fakes
([ADR-0035](../decisions/0035-native-desktop-tools.md)). The composition root creates
`<configDir>/workspace` (file tools stay unavailable without fallback if creation fails), builds
the base registry once per conversation service with the six native tools, and wires
`toolpool.New(base native tools, settings access provider, mcptools.NewSource(mcpManager))`;
`mcptools` is only the MCP source adapter, and `toolsexecutor` bridges the tool pool registry to
conversation. There is no `create_conversation`
tool and no conversation callback. Conversation keeps the LLM loop,
artifacts, metering and cancellation; tools do not live in or import the conversation app.

Why: the conversation loop must not know how tools are implemented or stored, and tools must not
be able to call back into conversation state. This separation lets tools be added or replaced
without editing conversation rules
([ADR-0006 app tools](../decisions/0006-app-tools.md),
[ADR-0025 standalone tools](../decisions/0025-standalone-tools.md),
[ADR-0035 native desktop tools](../decisions/0035-native-desktop-tools.md)).

### MCP is a supporting runtime, not a bounded context

`internal/mcp` is a standalone supporting runtime package, not a DDD context: it owns MCP server
sessions, transports, trust/fingerprint state, tool names/bindings and tool calls, without a
domain aggregate, events, persistence or its own consumer ports. Production code there imports
only the standard library, the MCP SDK, `internal/platform/config` and
`internal/settings/domain`; it never imports contexts, adapters, tools, UI or bootstrap. Runtime
constraints stay as in [ADR-0030](../decisions/0030-mcp-supporting-runtime.md): only bootstrap
wiring and the `mcptools` and `mcpui` adapters under `internal/bootstrap/internal` import it;
the composition root owns construction and lifecycle, wiring, the tool pool and
those adapters ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)). MCP reads the
neutral tool access snapshot read-only, owns MCP-only server/tool switches and trust, and
reconciles runtime sessions after committed switch changes; it never writes the global switch.
Trust, security and contract rules live in
[ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md) and
[settings-contracts.md](settings-contracts.md#mcp-server-configuration).

Why: external process/network transports and trust state stay isolated and independently
testable without inventing DDD ceremony, while the composition root keeps wiring and translation
to standalone tools and safe UI DTOs in one place.

### Turn coordination is a standalone package

`internal/turns` coordinates application turns without becoming a context: it uses narrow
interfaces over conversation's reply stream/events and message IDs, starts turns through the
directed `lily` starter adapter and cancels through conversation, and fans events and settlement
out to narrow subscribers. Bootstrap wiring attaches the UI reply-event subscriber and the
directed `dialogue` voice subscriber; `internal/turns` imports no UI, voice, Lily, Wails or
bootstrap ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)). It owns no history
or statistics: dialogue history and per-message statistics stay with conversation and usage,
which UI services read directly, and it adds no queue — a send while a reply is active stays
rejected or unavailable ([ADR-0028](../decisions/0028-one-lily-one-history.md)).

Why: turn admission and stream fan-out stay independent of UI, voice and Wails, while
conversation and usage keep their own durable read models.

### Voice preference writes stay outside UI, settings and voice contexts

`internal/voiceprefs` is a standard-library-only coordinator consumed only by bootstrap wiring.
The UI settings backend is decorated so only the two voice capability writes delegate to it; all
other settings calls go to settings directly. The coordinator writes through narrow settings
interfaces and, after a successful write with the settings lock already released, synchronously
asks the voice backend to reconcile preferences. Reconcile errors are logged only and never fail
persistence; the unavailable voice backend, owned by `internal/voice/app` without UI or settings
imports, is a no-op reconciler ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).

Why: settings commit semantics stay independent of runtime reconciliation and Wails, while UI,
settings and voice keep their own package boundaries.

### Tool preference writes stay outside UI, settings and MCP runtime

`internal/toolprefs` is a neutral coordinator consumed only by bootstrap wiring; it imports only
the standard library and `internal/settings/domain`. The UI `ToolsService` wraps it for the
neutral global switch; `SetToolsEnabled` serializes the settings save and post-save peer
reconciliation, returns the committed bool, and logs reconcile errors without failing the save.
The MCP runtime is the reconciler through a narrow interface and reads the committed tool access
snapshot read-only; `MCPService` exposes MCP management only, with no global switch or legacy
setter ([ADR-0036](../decisions/0036-neutral-global-tool-access.md),
[ADR-0037](../decisions/0037-toolpool-package.md)).

Why: the global tool switch belongs to settings and is independent of MCP ownership, while the
MCP runtime keeps its lifecycle and reconciliation behind a narrow interface without the tools
package depending on MCP or UI.

### Deferred capabilities stay contract-only

Permission support is only types and interfaces: no enforcement, wiring, UI or storage, and tools
do not import it; built-in native tools have no per-tool permissions and are gated by the global
tool switch. The integration surface is only the root channel contract (channel kind,
external reference, outbound text responder), standard-library only, with no runtime, bindings,
adapters, consumers, registry, permission wiring or voice. Tool integrations use the standalone
tool mechanism separately.

Why: unbuilt capabilities stay explicit seams without adding coupling, pretending enforcement
exists, or committing to a runtime early. Planned roles differ: Discord is a channel that will
send turns through Lily and outbound text through the responder; OpenCode is a model-invoked tool
that owns its project selection; roles are not mutually exclusive
([domain-model.md](domain-model.md#permission-contract),
[integrations/discord.md](../integrations/discord.md),
[integrations/opencode.md](../integrations/opencode.md)).

### State has one owning layer

Dialogue storage belongs to one persistence adapter that owns single-dialogue reads, writes and
read models with a single initial migration. There are no per-conversation repositories or
exchange-move hooks because the product has one Lily dialogue
([ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
[persistence.md](persistence.md)).

The voice application owns service lifecycle and goroutine ownership, presentation queue and
spool policy, capture and voice activity lifecycle, capability reads and reconciliation, the
microphone monitor, playback and interruption execution, reply-event handling, echo orchestration
and speech segmentation rules; the `VoiceSession` domain entity remains the state source of truth.
The unavailable voice backend lives in `internal/voice/app` without UI or settings imports. Turn
coordination is owned by `internal/turns` behind narrow interfaces, with UI and voice as
bootstrap-connected subscribers; history and statistics remain with conversation and usage.

Why: orchestration can change or be tested without moving invariants out of the domain, and each
runtime resource has one owner to avoid duplicated lifecycle state. Seam constraints stay with
the voice contracts: a fresh voice activity detector per session (no singleton), a required
interruption port, native runtime shutdown only after a successful voice stop, and one shared
reply reader connected to voice for text and speech-recognition turns
([voice-contracts.md](voice-contracts.md)); startup fallbacks belong to
[runtime.md](runtime.md#startup-and-shutdown).

### The UI boundary contains no business rules

Bound UI services are thin: they take primitives and DTOs, call app services, map results and
forward reply and voice events. Business logic, data and secrets live only in Go; the frontend
owns presentation and local UI state. The UI boundary defines event names and payloads and its
`EventEmitter` contract; `internal/desktop/events` implements Wails event forwarding, while
topic documents own payload meaning and the Journal window adds no events and polls its service.
The Journal backend over platform logging/configuration and the Wails window orchestration form
a desktop adapter in `internal/desktop/journal`, separate from cross-context bridges; the
composition root is the only package that imports and wires both desktop packages
([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).

Why: secrets and domain rules never cross into browser code, and backend behavior stays testable
without a DOM or browser test runner. Generated Wails bindings are disposable build artifacts:
overwritten, never hand-edited, gitignored and regenerated by development builds and CI.
Frontend initialization, mock selection and missing-binding behavior belong to
[frontend.md](../standards/frontend.md); binding generation and the desktop window boundary belong
to [runtime.md](runtime.md#build-and-native-provisioning).

### Tests follow code ownership

Tests live next to the code they verify; shared fixtures and fakes stay with their owning context
or adapter; manual real-provider tests use the integration build tag and local configuration.
Why: tests move with the code they describe, fixtures do not become a cross-context dependency,
and the real-provider suite stays out of CI
([testing.md](../standards/testing.md),
[testing-integration.md](../standards/testing-integration.md)).

## Verification and pending gates

No pending structural gates. Known mobile overlay-task and build-scaffold limitations are owned
by [runtime.md](runtime.md#build-and-native-provisioning).

## References

- [overview.md](overview.md), [contexts.md](contexts.md), [ports.md](ports.md),
  [runtime.md](runtime.md), [persistence.md](persistence.md),
  [frontend.md](../standards/frontend.md), [testing.md](../standards/testing.md)
- [ADR-0001 wails v3](../decisions/0001-wails-v3.md),
  [ADR-0002 modular monolith](../decisions/0002-modular-monolith-ddd.md),
  [ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md),
  [ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0025 standalone tools](../decisions/0025-standalone-tools.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0029 MCP tools and system instructions](../decisions/0029-mcp-tools-and-system-instructions.md),
  [ADR-0030 MCP supporting runtime](../decisions/0030-mcp-supporting-runtime.md),
  [ADR-0031 strict composition root](../decisions/0031-hybrid-composition-boundaries.md),
  [ADR-0035 native desktop tools](../decisions/0035-native-desktop-tools.md),
  [ADR-0036 neutral global tool access](../decisions/0036-neutral-global-tool-access.md),
  [ADR-0037 tool pool package](../decisions/0037-toolpool-package.md)
