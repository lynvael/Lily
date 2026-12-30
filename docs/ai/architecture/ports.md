# Ports and contracts

Status: Current
Scope: port map of the bounded contexts, shared cancellation and error semantics, adapter
obligations, functional-options rules and planned integration boundaries. Detailed contracts live
in the linked topic documents; exact signatures live in code. Single-dialogue decision:
[ADR-0028](../decisions/0028-one-lily-one-history.md).

## Port principle

The consumer declares the port in its own package; the adapter implements it and imports it.
Every I/O operation accepts a context; cancellation interrupts waiting and streaming and returns
the context error (or an error wrapping it). Domain types: [domain-model.md](domain-model.md);
context boundaries: [contexts.md](contexts.md); engine registry: [engines.md](engines.md).

The Lily service is the common turn entry: UI chat and voice send through it; it snapshots
ordered enabled instructions, hands a per-turn system-prompt composer to conversation's send
path and returns a reply stream. The `internal/turns` coordinator, consumed only inside the
bootstrap tree, is the single reply reader for both origins through narrow interfaces and
conversation stream/events and IDs (admission order for turns and user-message appends, voice
origin, subscriber dispatch, cancellation, retirement of residual speech). History and statistics
stay with conversation and
usage and are read directly by UI services; no queue exists. Consumers reach Lily through their
own ports, bridged in the composition root tree (bootstrap wiring and directed adapters);
Lily's outbound ports are consumed by its arbiter and delegated by its app. Lily imports no
consumer context; voice imports no conversation or Lily package and reads no arbiter settings or
models; decision adapters are protocol-only. Conversation requires its tool executor port,
bridged by the directed `toolsexecutor` adapter over the composition root's tool pool
(`toolpool.New`: the standalone base registry with the six native tools plus the `mcptools` MCP
source; the neutral settings-owned global tool switch gates all offered tools and reply bindings
are opaque source/generation/local bindings revalidated at dispatch). `internal/tools` is core
primitives, a static registry and `Execute` only; `internal/toolpool` owns the access snapshot
contract, source contract, registry, binding envelope, `ErrNotAvailable` and dispatch recheck and
imports only the standard library and `internal/tools`; it is consumed only inside the bootstrap
tree. `internal/nativetools` is a supporting adapter, not a port layer: it implements the built-in
tools over the standalone tools contract and is imported only by bootstrap wiring
([ADR-0035](../decisions/0035-native-desktop-tools.md)). `internal/toolprefs` is a neutral
coordination package consumed only by bootstrap wiring: it serializes the neutral tool switch
save and reconciles the MCP runtime after commit. The MCP
supporting runtime (`internal/mcp`) is not a context or port layer: it reads neutral tool access
and MCP preferences read-only and reconciles its runtime sessions; only bootstrap wiring and the
directed `mcptools`/`mcpui` adapters import it, adapting MCP as a tool-pool source and
snapshots to the UI backend
([ADR-0030](../decisions/0030-mcp-supporting-runtime.md),
[ADR-0031](../decisions/0031-hybrid-composition-boundaries.md),
[ADR-0036](../decisions/0036-neutral-global-tool-access.md)). There is no conversation target
or id and no conversation-creation tool or side effect. The channel contract is the root
contract only; tools are
separate (roles not exclusive); no integration runtime, binding, adapter, consumer, registry,
permission wiring or voice exists.

## Port map

| Area | Consumer ports | Contract owner |
|---|---|---|
| LLM chat | Conversation: chat model, chat stream, model factory | [conversation-contracts.md](conversation-contracts.md#llm-port) |
| Dialogue storage | Conversation: dialogue repository (begin, append user messages, checkpoint, finalize, recover, history, context groups, tail read, latest statistics) | [conversation-contracts.md](conversation-contracts.md#profile-and-repository-ports) |
| App tools | Conversation: tool executor and tool call/definition types | [conversation-contracts.md](conversation-contracts.md#public-conversation-api) |
| Reply profile and preferences | Conversation: profile provider, reply preferences | [settings-contracts.md](settings-contracts.md#preferences-consumed-by-other-contexts) |
| Lily generation and entry | Lily: generation port and send command carrying the prompt composer | [domain-model.md](domain-model.md#context-lily-core) |
| Lily interruption and instructions | Lily: interruption settings, history, decision model and factory, context window reporter, system instructions snapshot | [barge-in.md](barge-in.md), [providers.md](providers.md#decisions-typesafe-jev-protocol), [settings-contracts.md](settings-contracts.md#preferences-consumed-by-other-contexts) |
| Dialogue bridge | Voice: dialogue port (send, append user messages, cancel reply) and reply handling | [conversation-contracts.md](conversation-contracts.md#dialogue-port) |
| Speech | Voice: transcriber, synthesizer, streaming synthesizer and factories | [voice-contracts.md](voice-contracts.md#speech-ports) |
| Voice profiles and preferences | Voice: active audio profiles, audio preferences | [voice-contracts.md](voice-contracts.md#active-profiles-and-audio-preferences) |
| Voice activity | Voice: activity detector and factory | [voice-contracts.md](voice-contracts.md#voice-activity-detection) |
| Echo cancellation | Voice: echo canceller and factory, render reference, reference reader | [voice-contracts.md](voice-contracts.md#echo-cancellation) |
| Interruption policy bridge | Voice: interruption policy and preparation/input/result types | [voice-contracts.md](voice-contracts.md#interruption-port) |
| Audio devices and mic monitor | Voice: device lister, mic level sink; capture-owned level publisher | [voice-contracts.md](voice-contracts.md#audio-devices-and-microphone-monitor) |
| Audio I/O | Voice: audio input and output, capture and playback streams | [voice-contracts.md](voice-contracts.md#audio-io-and-frame-ownership) |
| Voice service boundary | Voice: app service API, event sink, event spool | [voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery) |
| Usage metering | Conversation and voice: usage recorder; usage: usage repository (append, summary, paged list, by message ids, unattributed) | [statistics.md](statistics.md), [voice-contracts.md](voice-contracts.md#voice-usage-entries) |
| Settings, profiles, secrets | Settings: settings store, profile store, engine catalog, secret store, tool access snapshot; platform secrets; MCP management backend | [settings-contracts.md](settings-contracts.md), [ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md) |
| Tool preferences | Tool preferences coordinator: neutral tool switch store and reconciler; UI tools backend (ToolsService) | [settings-contracts.md](settings-contracts.md#tools-mcp-and-instruction-ui-boundary) |
| Journal reads and level | Platform logging: reader, level; UI: journal backend and service | [journal.md](journal.md#journal-ui-service) |
| Chat and usage UI | UI: chat service, usage service (history reader), profiles, tools, MCP and instructions services | [conversation-contracts.md](conversation-contracts.md#chat-ui-contract), [statistics.md](statistics.md#per-message-report-and-ui-dtos), [settings-contracts.md](settings-contracts.md#profile-ui-boundary) |
| Journal and voice UI | UI: journal service, voice service | [journal.md](journal.md#journal-ui-service), [voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery) |
| Channel contract | Integrations: channel kind, channel reference, outbound text responder | [domain-model.md](domain-model.md#integration-contract-root-only), [Planned integration boundaries](#planned-integration-boundaries) |
| Permission contract | Permissions: authorizer and request types/interface only; no consumer | [domain-model.md](domain-model.md#permission-contract) |

## Shared error semantics

Each port declares sentinel errors checked by identity through wrapping. Shared provider
sentinels (unavailable, unauthorized, rate limited, context length exceeded, invalid request,
unsupported capability) are the common vocabulary; adapters map provider HTTP statuses and errors
to them. Lily's decision ports declare their own invalid-request, provider, invalid-response,
refusal and low-confidence sentinels; the arbiter adds invalid configuration, input and response
errors. Other owner-specific sentinels stay in their topic documents.

Errors wrap the operation and identifiers and never contain secrets or full user text in logs.
Provider HTTP adapters share one helper for snippets and status classification: snippets redact
secrets before truncation, cap output at 400 runes and error bodies at 4096 bytes (plus secret
length), and map 401/403, 429, 5xx, other non-2xx and transport errors with context cancellation
checked first; truncation never bypasses redaction. Shared defaults (timeouts, client cloning
without mutation, and a 60 s stream-idle reader that resets on progress, lets cancellation win,
reports idle timeout as provider unavailable, can be disabled by non-positive values and fails
closed after close) are specified in
[providers.md](providers.md#shared-http-helper-internalplatformhttpx).

## Adapter obligations

- Every I/O call accepts a context; HTTP requests use the context; inference calls check
  cancellation before and after work; audio loops terminate on close or cancellation.
- Retries live in adapters, only for idempotent GETs and minor network failures; LLM streaming is
  never retried automatically (a future OpenCode tool would use request ids).
- Closing releases engine resources, is idempotent, aborts in-flight requests and unblocks
  readers.
- Timeout and body-cap defaults: one-shot calls 180 s (zero disables); LLM whole-request timeout
  zero with a 60 s stream idle; streaming TTS unbounded unless the caller sets a timeout, with a
  60 s idle; response caps of 1 MiB for STT, 64 MiB for TTS and 64 KiB for decisions. A positive
  timeout clones a supplied client without mutating it. Per-adapter details:
  [providers.md](providers.md#per-adapter-timeout-semantics).
- Generation parameters reject non-finite values; constructors wrap validation failures as
  invalid-request errors.
- Dialogue storage: beginning a turn inserts the user batch and pending reply in one transaction
  and rejects an existing active reply; user-message-only append inserts the batch atomically
  without a reply and also rejects an active reply; checkpointing updates only the named active
  reply and
  returns stale-reply otherwise; finalizing writes terminal state, artifacts and statistics
  atomically only for the named active reply; recovery marks active replies failed
  transactionally; history and context reads use bounded keyset or group queries and never load
  whole history for a page or request ([conversation-contracts.md](conversation-contracts.md#profile-and-repository-ports),
  [persistence.md](persistence.md#repositories)). The usage repository is an append-only global
  ledger with no conversation owner or re-attribution
  ([statistics.md](statistics.md#ledger-repository-port)).
- Per-family rules: [conversation-contracts.md](conversation-contracts.md#llm-port),
  [voice-contracts.md](voice-contracts.md),
  [providers.md](providers.md#decisions-typesafe-jev-protocol), [engines.md](engines.md).

## Functional options

Optional dependencies and settings on adapter and service constructors use functional options
(the option mutates an unexported config); domain constructors and value objects take required
arguments. Options apply only in the constructor, which validates the configuration and builds
the client; options return no error; zero values have safe defaults; supplying an HTTP test client
suffices for tests; a zero timeout disables a one-shot default, and a positive timeout clones a
supplied client without mutation.

## Planned integration boundaries

The root channel contract is a channel kind, an external reference and an outbound text responder.
No runtime, binding domain or port, repository, adapter, consumer, registry, permission wiring or
voice exists; no channel-binding table exists in the single-dialogue schema. Future Discord
traffic uses Lily's send entry for turns and the channel responder for outbound text; OpenCode is
a planned model-invoked tool, not a channel or turn driver, and owns its project selection
(Lily has no project model). Tool integrations use the tools mechanism separately without
importing the channel contract; roles are not mutually exclusive. Permission contracts have only
types and an authorizer; nothing consumes them yet
([ADR-0024](../decisions/0024-one-lily-entity.md),
[ADR-0028](../decisions/0028-one-lily-one-history.md)).

## Verification and pending gates

- Port contracts are verified by adapter tests against local HTTP test servers
  ([testing.md](../standards/testing.md)); the real-provider suite is manual only
  ([ADR-0021](../decisions/0021-real-provider-integration-tests.md)). The channel contract and
  permission interfaces have no behavior. Lily entry, policy and bridges, turns coordination,
  tool preferences coordination, tool pool access/bindings, standalone and native tools and
  dialogue storage have automated coverage; real Windows native tool side effects remain
  unverified.
- Gate owned elsewhere: P3/P6 owner-hardware verification of the combined Sparse→Speex hybrid
  remains pending; the echo-dominance gate and its diagnostics were removed (item 68)
  ([echo-cancellation.md](echo-cancellation.md), [barge-in.md](barge-in.md),
  [testing-voice.md](../standards/testing-voice.md)).
- Non-CGO stubs exist for compilation and unit tests only; build and CI are CGO-only
  ([ADR-0005](../decisions/0005-cgo-audio-build.md)).

## References

- [contexts.md](contexts.md), [domain-model.md](domain-model.md),
  [conversation-contracts.md](conversation-contracts.md),
  [voice-contracts.md](voice-contracts.md), [settings-contracts.md](settings-contracts.md),
  [statistics.md](statistics.md), [journal.md](journal.md), [engines.md](engines.md),
  [providers.md](providers.md), [persistence.md](persistence.md)
- [ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0025 standalone tools package and executor port](../decisions/0025-standalone-tools.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0030 MCP supporting runtime](../decisions/0030-mcp-supporting-runtime.md),
  [ADR-0031 strict composition root](../decisions/0031-hybrid-composition-boundaries.md),
  [ADR-0035 native desktop tools](../decisions/0035-native-desktop-tools.md),
  [ADR-0036 neutral global tool access](../decisions/0036-neutral-global-tool-access.md),
  [ADR-0037 tool pool package](../decisions/0037-toolpool-package.md)
- [discord.md](../integrations/discord.md), [opencode.md](../integrations/opencode.md)
