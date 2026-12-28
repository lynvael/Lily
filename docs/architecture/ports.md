# Ports and contracts

Status: Current
Scope: port map of the bounded contexts, shared cancellation and error semantics, adapter
obligations, functional-options rules and planned integration boundaries. Detailed contracts live
in the topic documents linked from the port map; signatures live in code (`internal/*/ports`,
`internal/*/app`).

## Port principle

The interface is declared by the **consumer** (in its own ports package); the adapter implements
it and imports the port. All I/O operations accept `context.Context`; context cancellation must
interrupt waiting/streaming and return `ctx.Err()` (or an error wrapping it). The contract
documents define what each port guarantees, who implements it and the edge cases. Domain types and
invariants are in [domain-model.md](domain-model.md), context boundaries in
[contexts.md](contexts.md), the engine registry in [engines.md](engines.md).

`lily/app.Service[Stream]` is the common turn entry: UI chat and voice send through Lily
`SendMessages`, which passes a per-turn `ComposeSystemPrompt` function to
`conversation/app.SendUserMessages` and returns the conversation `ReplyStream`. Consumers
(`voice/app`, UI, future integrations) reach Lily through their own ports (`voice/ports.Dialogue`,
`voice/ports.Interruption`, `ui.ChatBackend`, conversation's composer function) bridged in
bootstrap; Lily declares outbound ports in `lily/ports` (`Generation[Stream]`,
`InterruptionSettingsProvider`, `History`, `DecisionModel`/`DecisionModelFactory`); `lily/arbiter`
consumes the interruption settings/history/decision ports and `lily/app` delegates to it. Lily
imports no consumer context. `voice/app` depends on `voice/ports.Dialogue` and `voice/ports.Interruption`,
not on conversation or Lily packages; it no longer reads arbiter settings or invokes decision
models. Decision-model types live in `lily/ports`; `adapters/decision/decisions` implements the
provider protocol only. `conversation/app` receives its required
`conversation/ports.ToolExecutor[ReplyEvent]` constructor dependency; bootstrap
`toolExecutorAdapter` implements it over a standalone `internal/tools` registry constructed once
per service (`newToolExecutor`), so conversation imports no tools package. `internal/integrations`
contains only the root channel contract: `ChannelKind`, `ChannelRef{Kind, ExternalRef}` and
`ChannelResponder.SendText(ctx, ChannelRef, text) error` for outbound text. Tool integration uses
`tools.Tool` separately (roles are not mutually exclusive); there is no integration runtime,
bindings, adapter, consumer, registry, permission wiring or voice yet.

## Port map

| Area | Ports (declared by the consumer) | Contract owner |
|---|---|---|
| LLM chat | `conversation/ports` `ChatModel`, `ChatStream`, `ChatModelFactory` | [conversation-contracts.md](conversation-contracts.md#llm-port) |
| Conversation storage | `conversation/ports` `ConversationRepository` (embeds `ExchangeMover`), `ConversationSummary` | [conversation-contracts.md](conversation-contracts.md#profile-and-repository-ports) |
| App tools | `conversation/ports` `ToolExecutor[Event]`, `ToolDefinition`, `ToolCall`, `ToolResult[Event]`, `ToolCreateConversationFunc` | [conversation-contracts.md](conversation-contracts.md#public-conversation-api) |
| Reply profile/preferences | `conversation/ports` `ProfileProvider`, `ReplyPreferences` | [settings-contracts.md](settings-contracts.md#preferences-consumed-by-other-contexts) |
| Lily generation/entry | `lily/ports` `Generation[Stream]`, `SendUserMessagesCommand`; `conversation/app` send commands carry `ComposeSystemPrompt` | [domain-model.md](domain-model.md#context-lily-core), [conversation-contracts.md](conversation-contracts.md#public-conversation-api) |
| Lily interruption | `lily/ports` `InterruptionSettingsProvider`, `History`, `DecisionModel`, `ContextWindowReporter`, `DecisionModelFactory` | [barge-in.md](barge-in.md), [providers.md](providers.md#decisions-typesafe-jev-protocol) |
| Dialogue bridge | `voice/ports` `Dialogue`, `DialogueStream`, `DialogueEvent` | [conversation-contracts.md](conversation-contracts.md#dialogue-port) |
| Speech | `voice/ports` `Transcriber`/`TranscriberFactory`, `Synthesizer`/`StreamingSynthesizer`/`SynthesizerFactory` | [voice-contracts.md](voice-contracts.md#speech-ports) |
| Voice profiles and preferences | `voice/ports` `ActiveAudioProfiles`, `AudioPreferences` | [voice-contracts.md](voice-contracts.md#active-profiles-and-audio-preferences) |
| Voice activity | `voice/ports` `VoiceActivityDetector`/`VoiceActivityDetectorFactory` | [voice-contracts.md](voice-contracts.md#voice-activity-detection) |
| Echo cancellation | `voice/ports` `EchoCanceller`/`EchoCancellerFactory`, `RenderReference`, `EchoEvidence`, `ReferenceReader` | [voice-contracts.md](voice-contracts.md#echo-cancellation) |
| Interruption policy bridge | `voice/ports` `Interruption`, `InterruptionPreparation`, `InterruptionInput`, `InterruptionResult`, `ArbiterDecision` | [voice-contracts.md](voice-contracts.md#interruption-port), [barge-in.md](barge-in.md) |
| Audio devices and mic monitor | `voice/ports` `AudioDeviceLister`, `MicLevelSink`; capture-owned level publisher in `voice/app` | [voice-contracts.md](voice-contracts.md#audio-devices-and-microphone-monitor) |
| Audio I/O | `voice/ports` `AudioInput`, `AudioOutput`, `CaptureStream`, `PlaybackStream` | [voice-contracts.md](voice-contracts.md#audio-io-and-frame-ownership) |
| Voice service boundary | `voice/app` API, `EventSink`, `EventSpool` | [voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery) |
| Usage metering | `conversation/ports`/`voice/ports` `UsageRecorder`, `usage/ports` `UsageRepository` | [statistics.md](statistics.md) |
| Tracked usage entries | `voice/ports` `SpeechUsageEntry`, `DecisionUsageEntry`; `conversation/ports` `UsageEntry` | [voice-contracts.md](voice-contracts.md#voice-usage-entries), [statistics.md](statistics.md) |
| Settings, profiles, secrets | `settings/ports` `SettingsStore`, `ProfileStore`, `EngineCatalog`, `SecretStore`; `platform/secrets` | [settings-contracts.md](settings-contracts.md) |
| Journal reads and level | `platform/logging` `Reader`, `Level`; `ui` `JournalBackend`/`JournalService` | [journal.md](journal.md) |
| Chat UI service | `ui` `ChatService` | [conversation-contracts.md](conversation-contracts.md#chat-ui-contract) |
| Usage service | `ui` `UsageService` | [statistics.md](statistics.md#per-message-report-and-ui-dtos) |
| Profile service | `ui` `ProfilesService` | [settings-contracts.md](settings-contracts.md#profile-ui-boundary) |
| Journal service | `ui` `JournalService` | [journal.md](journal.md#journal-ui-service) |
| Voice service | `ui` `VoiceService` | [voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery) |
| Channel outbound contract | `internal/integrations` `ChannelKind`, `ChannelRef`, `ChannelResponder` (root package; outbound text only) | [domain-model.md](domain-model.md#integration-contract-root-only), [Planned integration boundaries](#planned-integration-boundaries) |
| Permissions (future contract) | `internal/permissions` `Authorizer`, `Request` (types and interface only; no consumer yet) | [domain-model.md](domain-model.md#permission-contract) |

## Shared error semantics

Each port declares its own sentinel errors; callers check with `errors.Is`. Shared provider
sentinels (used by `conversation/ports`, `voice/ports` and adapter mapping):
`ErrProviderUnavailable`, `ErrProviderUnauthorized`, `ErrRateLimited`,
`ErrContextLengthExceeded`, `ErrInvalidRequest`, `ErrUnsupportedCapability`. Adapters map
provider HTTP statuses and errors to these values. `lily/ports` declares its own decision
sentinels (`ErrInvalidRequest`, `ErrProviderUnavailable`, `ErrProviderUnauthorized`,
`ErrRateLimited`, `ErrInvalidDecisionResponse`, `ErrDecisionRefused`,
`ErrDecisionLowConfidence`); `lily/arbiter` defines `ErrInvalidConfig`, `ErrInvalidInput`,
`ErrInvalidResponse`, re-exported as aliases by `lily/app`. Owner-specific sentinels are listed in
the topic documents (for example
`ErrNoActiveProfile`, `ErrDialogueNotFound`, `ErrExchangeConflict`, `ErrInvalidExchange`,
`ErrInvalidDevice`, `ErrDeviceUnavailable`; secret-store sentinels; journal errors).

Errors are wrapped with context (`op`, `id`); error text contains no secrets and no full user text
in logs. Provider HTTP adapters share `internal/platform/httpx`:

- `SafeSnippet` trims, redacts the secret before truncation, caps at 400 runes and redacts again
  after truncation. `ReadErrorSnippet` reads at most 4096 bytes plus the secret length from an
  error body and returns `SafeSnippet` plus any read error without closing the reader;
  `ErrorSnippet` does the same for a response body and closes it. `ClassifyStatus` classifies a
  status (401/403 unauthorized, 429 rate limited, 5xx provider unavailable, otherwise invalid
  request) and `StatusError` formats the matching adapter sentinel with status and snippet.
  `RequestError` maps transport errors to the provider-unavailable sentinel with context
  cancellation taking precedence. A provider error snippet never leaks an auth secret or exceeds
  400 runes.
- `NewClient`/`NewTransport` provide the shared client and transport defaults: `Timeout=0`, dial
  10 s, keep-alive 30 s, TLS handshake 10 s, response header 60 s, idle connection 90 s; it clones
  `http.DefaultTransport` (preserving `Proxy`). `ClientWithTimeout` clones a client with `Timeout`
  set, preserving its transport/redirect/jar without mutating it (non-positive leaves the
  client's own timeout untouched). The composition root passes the shared `httpx.NewClient()`
  through `engines.BuildConfig.HTTPClient`; nil falls back to `httpx.OrDefaultClient` /
  `httpx.OrDefaultLogger`.
- `IdleTimeoutReader`/`ErrIdleTimeout` implement per-read stream idle timers (60 s default, reset
  on progress, stopped by `Close`, concurrent-safe; parent cancellation wins). An idle expiry
  cancels the request and returns an error wrapping `ErrProviderUnavailable` and
  `httpx.ErrIdleTimeout`. A non-positive timeout disables the timer; after `Close` `Read` returns
  `io.ErrClosedPipe`.

## Adapter obligations

- Every I/O call accepts `ctx`; adapters pass it to `http.NewRequestWithContext`; ONNX calls check
  `ctx.Err()` before and after a frame; audio loops terminate on `Close`/`ctx.Done()`.
- Retries live in the adapter, only for idempotent GETs and minor network failures; LLM streaming
  is not retried automatically (the planned OpenCode `tools.Tool` would use request ids for
  idempotency).
- `Close` releases engine resources, is idempotent, aborts the in-flight request and unblocks
  readers.
- Timeout defaults: one-shot `openai` STT/TTS and `omnivoice.Synthesize` (including the WAV
  fallback) 180 s (`WithTimeout(0)` disables); LLM whole-request timeout 0 by default with a 60 s
  stream idle timeout (`WithStreamIdleTimeout`, non-positive disables); `omnivoice` streaming PCM
  has no default whole-body cap (a caller-supplied client's `Timeout>0` is inherited; explicit
  positive `WithTimeout` caps the whole streamed body) and uses the same 60 s stream idle
  timeout; `decisions` runs on the shared transport and stays bounded by caller context: Lily's
  1200 ms decision stage starts after history and sits inside voice's outer 3 s cap which includes
  history. A positive timeout clones a caller-supplied client, preserving its
  transport/redirect/jar without mutating it.
- Response body caps: `openai` STT 1 MiB; `openai` TTS and `omnivoice` 64 MiB; `decisions`
  64 KiB (each returns an error naming the limit). Streaming PCM has no total-size cap by
  default; it is bounded by cancellation, the stream idle timeout and an optional explicit
  positive `WithTimeout`.
- `GenerationParams` rejects NaN/Inf float values; the LLM adapter wraps constructor validation
  errors as `ports.ErrInvalidRequest`.
- `ConversationRepository.MoveExchange(ctx, move domain.ExchangeMove) error` applies one validated
  exchange move atomically across the origin and destination headers and their message rows in one
  immediate transaction; `ports.ErrExchangeConflict` marks an ownership mismatch or an occupied
  destination ID. Contract: [conversation-contracts.md](conversation-contracts.md#profile-and-repository-ports);
  storage mechanics: [persistence.md](persistence.md#repositories). `UsageRepository.Append`
  resolves each known message ID to its current conversation owner inside its own write
  transaction ([statistics.md](statistics.md#ledger-repository-port)).
- Per-family adapter obligations are in the topic documents: conversation tool calling and
  reasoning wire rules in [conversation-contracts.md](conversation-contracts.md#llm-port),
  speech parameter contracts in [voice-contracts.md](voice-contracts.md), decision port types in
  `lily/ports` with provider protocol in [providers.md](providers.md#decisions-typesafe-jev-protocol);
  engine registry and params in [engines.md](engines.md).

## Functional options

Used for adapter and service constructors when there are optional dependencies/settings; domain
constructors and value objects take required arguments explicitly.

- Shape: an unexported `config` struct (`httpClient`, `logger`, `timeout`, `streamIdleTimeout`
  for the provider adapters) and `type Option func(*config)`; options such as `WithHTTPClient`,
  `WithLogger`, `WithTimeout`, `WithStreamIdleTimeout` are applied only in the constructor; the
  constructor validates its config and clones/builds the client with `c.timeout`.
- Rules: options are applied only in the constructor; zero values have safe defaults; `Option`
  does not return an error (validation happens in the constructor); `WithHTTPClient(server.Client())`
  is enough for tests.
- Timeout defaults are adapter-specific (see [Adapter obligations](#adapter-obligations));
  `WithTimeout(0)` disables an adapter's one-shot default; a positive timeout clones a
  caller-supplied client, preserving its transport/redirect/jar without mutating it.

## Planned integration boundaries

`internal/integrations/integrations.go` exists as a root channel contract only:
`ChannelKind string`, `ChannelRef{Kind ChannelKind, ExternalRef string}`, and
`ChannelResponder` (`SendText(ctx context.Context, channel ChannelRef, text string) error`).
`ChannelResponder.SendText` is outbound text only. No integration runtime, bindings,
`ChannelBinding` domain/port/repository, `integrations/app` or `integrations/ports` package,
adapters, consumers, registry, permission wiring or voice exists yet; the `channel_bindings` table
exists in migration `00001_init.sql` only. Future Discord channel traffic would use Lily
`SendMessages` for turns and an implementation of `ChannelResponder` for outbound text; OpenCode
is planned as a model-invoked `tools.Tool`, not a channel or turn driver. Tool integration uses
`tools.Tool` separately without importing `internal/integrations`, and the two roles are not
mutually exclusive.

- Permission contracts exist in `internal/permissions` as types and an `Authorizer` interface only
  (`Scope`, `Action`, `Decision`, `Request`); there is no enforcement, bootstrap wiring, UI or
  storage, no permission wiring in `internal/integrations`, and no integration consumes it yet
  ([ADR-0024](../decisions/0024-one-lily-entity.md)).

## Verification and pending gates

- Port contracts are verified by adapter contract tests on `httptest` servers
  ([testing.md](../standards/testing.md)); the real-provider suite is manual only
  ([ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)).
- `internal/integrations` is a root channel contract only (`ChannelKind`, `ChannelRef`,
  `ChannelResponder.SendText` outbound text); no runtime, bindings, adapters, consumers, registry,
  permission wiring or voice exists, so there is no behavior to verify yet.
- Lily common send entry, prompt/interruption policy and bootstrap bridges are covered by
  `internal/lily/domain/lily_test.go`, `internal/lily/app/service_test.go`,
  `internal/lily/arbiter/{arbiter,interruption,budget,fallback}_test.go` and
  `internal/bootstrap/lily_test.go`. Standalone tools registry/validation/execution and the
  built-in-only create callback are covered by `internal/tools/*_test.go` and
  `internal/bootstrap/tools_test.go`; conversation tool-loop tests use a test executor.
  `internal/permissions` is interfaces only and has no behavior to verify yet.
- Hardware and measurement gates owned elsewhere: P3/P6 owner-hardware verification of the
  combined Sparse→Speex hybrid remains pending before hardware acceptance; `bargeIn` defaults on
  for fresh and missing settings (explicit saved `false` honored) and the echo-dominance gate stays
  Shadow-only and off under the hybrid (evidence unsupported/zero)
  ([echo-cancellation.md](echo-cancellation.md), [barge-in.md](barge-in.md)); voice testing
  strategy — [testing-voice.md](../standards/testing-voice.md).
- `!cgo` stubs exist for cross-platform compilation and unit tests only; the supported build/CI
  contract is CGO-only ([ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md)).

## References

- Context boundaries and import rules: [contexts.md](contexts.md)
- Domain types and invariants: [domain-model.md](domain-model.md)
- Contracts: [conversation-contracts.md](conversation-contracts.md),
  [voice-contracts.md](voice-contracts.md), [settings-contracts.md](settings-contracts.md),
  [statistics.md](statistics.md), [journal.md](journal.md)
- Engine registry: [engines.md](engines.md); provider protocols: [providers.md](providers.md)
- Persistence: [persistence.md](persistence.md)
- [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0025 standalone tools package and executor port](../decisions/0025-standalone-tools.md)
- Integration design notes: [discord.md](../integrations/discord.md),
  [opencode.md](../integrations/opencode.md)
- Documentation rules: [documentation.md](../standards/documentation.md)
