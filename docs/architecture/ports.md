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

Consumers (the voice dialogue adapter, UI, future integrations) call the public API of
`conversation/app`; domain and repositories are not exposed outward. `voice/app` depends on
`voice/ports.Dialogue`, not on the conversation package.

## Port map

| Area | Ports (declared by the consumer) | Contract owner |
|---|---|---|
| LLM chat | `conversation/ports` `ChatModel`, `ChatStream`, `ChatModelFactory` | [conversation-contracts.md](conversation-contracts.md#llm-port) |
| Conversation storage | `conversation/ports` `ConversationRepository` (embeds `ExchangeMover`), `ConversationSummary` | [conversation-contracts.md](conversation-contracts.md#profile-and-repository-ports) |
| Reply profile/preferences | `conversation/ports` `ProfileProvider`, `ReplyPreferences` | [settings-contracts.md](settings-contracts.md#preferences-consumed-by-other-contexts) |
| Dialogue bridge | `voice/ports` `Dialogue`, `DialogueStream`, `DialogueEvent` | [conversation-contracts.md](conversation-contracts.md#dialogue-port) |
| Speech | `voice/ports` `Transcriber`/`TranscriberFactory`, `Synthesizer`/`StreamingSynthesizer`/`SynthesizerFactory` | [voice-contracts.md](voice-contracts.md#speech-ports) |
| Voice profiles and preferences | `voice/ports` `ActiveAudioProfiles`, `AudioPreferences` | [voice-contracts.md](voice-contracts.md#active-profiles-and-audio-preferences) |
| Voice activity | `voice/ports` `VoiceActivityDetector`/`VoiceActivityDetectorFactory` | [voice-contracts.md](voice-contracts.md#voice-activity-detection) |
| Echo cancellation | `voice/ports` `EchoCanceller`/`EchoCancellerFactory`, `RenderReference`, `EchoEvidence`, `ReferenceReader` | [voice-contracts.md](voice-contracts.md#echo-cancellation) |
| Decision and arbitration | `voice/ports` `DecisionModel`/`DecisionModelFactory`, `InterruptionArbiter` | [voice-contracts.md](voice-contracts.md#decision-model-and-interruption-arbiter) |
| Audio devices and mic monitor | `voice/ports` `AudioDeviceLister`, `MicLevelSink` | [voice-contracts.md](voice-contracts.md#audio-devices-and-microphone-monitor) |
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
| Channel bindings | `integrations/ports` `ChannelBindingRepository` (planned) | this document, [Planned integration boundaries](#planned-integration-boundaries) |

## Shared error semantics

Each port declares its own sentinel errors; callers check with `errors.Is`. Shared provider
sentinels (used by `conversation/ports`, `voice/ports` and adapter mapping):
`ErrProviderUnavailable`, `ErrProviderUnauthorized`, `ErrRateLimited`,
`ErrContextLengthExceeded`, `ErrInvalidRequest`, `ErrUnsupportedCapability`. Adapters map
provider HTTP statuses and errors to these values. Owner-specific sentinels are listed in the
topic documents (for example `ErrNoActiveProfile`, `ErrDialogueNotFound`, `ErrExchangeConflict`,
`ErrInvalidExchange`, `ErrInvalidDevice`, `ErrDeviceUnavailable`, `ErrInvalidDecisionResponse`,
`ErrDecisionRefused`, `ErrDecisionLowConfidence`; secret-store sentinels; journal errors).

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
  is not retried automatically (the planned OpenCode tool would use request ids for idempotency).
- `Close` releases engine resources, is idempotent, aborts the in-flight request and unblocks
  readers.
- Timeout defaults: one-shot `openai` STT/TTS and `omnivoice.Synthesize` (including the WAV
  fallback) 180 s (`WithTimeout(0)` disables); LLM whole-request timeout 0 by default with a 60 s
  stream idle timeout (`WithStreamIdleTimeout`, non-positive disables); `omnivoice` streaming PCM
  has no default whole-body cap (a caller-supplied client's `Timeout>0` is inherited; explicit
  positive `WithTimeout` caps the whole streamed body) and uses the same 60 s stream idle
  timeout; `decisions` runs on the shared transport and stays bounded by caller context (1200 ms
  decision stage inside the outer 3 s arbiter cap). A positive timeout clones a caller-supplied
  client, preserving its transport/redirect/jar without mutating it.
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
  speech and decision parameter contracts in [voice-contracts.md](voice-contracts.md) and
  [engines.md](engines.md); provider protocol reference in [providers.md](providers.md).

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

`integrations/ports` and its domain are planned, not implemented: `internal/integrations` and
`adapters/integrations` do not exist yet, and `adapters/persistence/sqlite` has no
`ChannelBindingRepository` (the `channel_bindings` table exists in migration `00001_init.sql`
only).

- Planned shape: `ChannelBindingRepository` with `GetByRef(ctx, channel, externalRef)`,
  `Save(ctx, b)` (immutable; re-binding = a new binding), `Delete(ctx, id)`,
  `ListByChannel(ctx, channel)`; sentinels `ErrBindingNotFound`, `ErrBindingExists`.
- When implemented, the adapter is `adapters/persistence/sqlite` (the same DB as conversations;
  `(channel, external_ref)` uniqueness — [persistence.md](persistence.md)). The channel's outgoing
  transport (Discord, future OpenCode tool) would be declared in `integrations/ports` as needed
  (for example `ChannelResponder`) and implemented by the integration adapter.
- Planned package types and invariants — [domain-model.md](domain-model.md).

## Verification and pending gates

- Port contracts are verified by adapter contract tests on `httptest` servers
  ([testing.md](../standards/testing.md)); the real-provider suite is manual only
  ([ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)).
- `integrations/ports` is planned and unimplemented; no consumer exists yet.
- Hardware and measurement gates owned elsewhere: barge-in `bargeIn` default `false` and the
  echo-dominance Shadow-only gate remain pending P3/P6 owner-hardware measurement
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
- Documentation rules: [documentation.md](../standards/documentation.md)
