# Ports and contracts

Status: Current
Scope: port map of the bounded contexts, shared cancellation and error semantics, adapter
obligations, functional-options rules and planned integration boundaries. Detailed contracts live
in the linked topic documents; signatures live in code (`internal/*/ports`, `internal/*/app`).
Single-dialogue decisions: [ADR-0028](../decisions/0028-one-lily-one-history.md).

## Port principle

The **consumer** declares the interface in its own ports package; the adapter implements and
imports it. Every I/O operation accepts `context.Context`; cancellation interrupts
waiting/streaming and returns `ctx.Err()` (or an error wrapping it). Domain types:
[domain-model.md](domain-model.md); context boundaries/import rules: [contexts.md](contexts.md);
engine registry: [engines.md](engines.md).

`lily/app.Service[Stream]` is the common turn entry: UI chat and voice send through Lily
`SendMessages`, which hands a per-turn `ComposeSystemPrompt` to
`conversation/app.SendUserMessages` and returns `ReplyStream`; bootstrap's shared
`turnCoordinator` is the single reply reader for both origins (admission sequence, `FromVoice`
origin, UI/voice dispatch, cancellation and residual-speech retirement). Consumers reach Lily
through own ports (`voice/ports.Dialogue`/`Interruption`, `ui.ChatBackend`, conversation's
composer), bridged in bootstrap; Lily's outbound `lily/ports` (`Generation[Stream]`,
`InterruptionSettingsProvider`, `History`, `DecisionModel`/factory) are consumed by
`lily/arbiter` and delegated by `lily/app`. Lily imports no consumer context; `voice/app` imports
no conversation/Lily packages and reads no arbiter settings or models; decision adapters are
protocol-only. `conversation/app` requires `conversation/ports.ToolExecutor[ReplyEvent]`, bridged
over standalone `internal/tools` (empty registry by default; custom tools only). There is no
conversation target/ID and no built-in conversation tool. `internal/integrations` is the root
channel contract only; `tools.Tool` is separate (roles not exclusive); no integration runtime,
bindings, adapters, consumers, registry, permission wiring or voice exists.

## Port map

| Area | Ports (consumer-declared) | Contract owner |
|---|---|---|
| LLM chat | `conversation/ports` `ChatModel`, `ChatStream`, `ChatModelFactory` | [conversation-contracts.md](conversation-contracts.md#llm-port) |
| Dialogue storage | `conversation/ports` `DialogueRepository` (`BeginTurn`, `CheckpointReply`, `FinalizeReply`, `RecoverInterrupted`, `ReadHistory`, `ContextGroups`, `ReadTail`, `LatestAssistantStats`) | [conversation-contracts.md](conversation-contracts.md#profile-and-repository-ports) |
| App tools | `conversation/ports` `ToolExecutor[Event]` and tool call/definition types | [conversation-contracts.md](conversation-contracts.md#public-conversation-api) |
| Reply profile/preferences | `conversation/ports` `ProfileProvider`, `ReplyPreferences` | [settings-contracts.md](settings-contracts.md#preferences-consumed-by-other-contexts) |
| Lily generation/entry | `lily/ports` `Generation[Stream]`, `SendUserMessagesCommand`; send commands carry `ComposeSystemPrompt` | [domain-model.md](domain-model.md#context-lily-core) |
| Lily interruption | `lily/ports` `InterruptionSettingsProvider`, `History`, `DecisionModel`, `ContextWindowReporter`, `DecisionModelFactory` | [barge-in.md](barge-in.md), [providers.md](providers.md#decisions-typesafe-jev-protocol) |
| Dialogue bridge | `voice/ports` `Dialogue` (`SendMessages`, `CancelReply`), `DialogueEvent`, `ReplyHandler` | [conversation-contracts.md](conversation-contracts.md#dialogue-port) |
| Speech | `voice/ports` `Transcriber(Factory)`, `Synthesizer`/`StreamingSynthesizer`/`SynthesizerFactory` | [voice-contracts.md](voice-contracts.md#speech-ports) |
| Voice profiles/preferences | `voice/ports` `ActiveAudioProfiles`, `AudioPreferences` | [voice-contracts.md](voice-contracts.md#active-profiles-and-audio-preferences) |
| Voice activity | `voice/ports` `VoiceActivityDetector(Factory)` | [voice-contracts.md](voice-contracts.md#voice-activity-detection) |
| Echo cancellation | `voice/ports` `EchoCanceller(Factory)`, `RenderReference`, `EchoEvidence`, `ReferenceReader` | [voice-contracts.md](voice-contracts.md#echo-cancellation) |
| Interruption policy bridge | `voice/ports` `Interruption`, `InterruptionPreparation`, `InterruptionInput`, `InterruptionResult`, `ArbiterDecision` | [voice-contracts.md](voice-contracts.md#interruption-port) |
| Audio devices/mic monitor | `voice/ports` `AudioDeviceLister`, `MicLevelSink`; capture-owned level publisher in `voice/app` | [voice-contracts.md](voice-contracts.md#audio-devices-and-microphone-monitor) |
| Audio I/O | `voice/ports` `AudioInput`, `AudioOutput`, `CaptureStream`, `PlaybackStream` | [voice-contracts.md](voice-contracts.md#audio-io-and-frame-ownership) |
| Voice service boundary | `voice/app` API, `EventSink`, `EventSpool` | [voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery) |
| Usage metering | `conversation/ports`/`voice/ports` `UsageRecorder`; `usage/ports` `UsageRepository` (`Append`, `Summary`, `ListPage`, `ListByMessageIDs`, `ListUnattributed`); usage entry types | [statistics.md](statistics.md), [voice-contracts.md](voice-contracts.md#voice-usage-entries) |
| Settings, profiles, secrets | `settings/ports` `SettingsStore`, `ProfileStore`, `EngineCatalog`, `SecretStore`; `platform/secrets` | [settings-contracts.md](settings-contracts.md) |
| Journal reads/level | `platform/logging` `Reader`, `Level`; `ui` `JournalBackend`/`JournalService` | [journal.md](journal.md#journal-ui-service) |
| Chat and usage UI | `ui` `ChatService`, `UsageService` (`HistoryReader`), `ProfilesService` | [conversation-contracts.md](conversation-contracts.md#chat-ui-contract), [statistics.md](statistics.md#per-message-report-and-ui-dtos), [settings-contracts.md](settings-contracts.md#profile-ui-boundary) |
| Journal and voice UI | `ui` `JournalService`, `VoiceService` | [journal.md](journal.md#journal-ui-service), [voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery) |
| Channel contract | `internal/integrations` `ChannelKind`, `ChannelRef`, `ChannelResponder` (outbound text only) | [domain-model.md](domain-model.md#integration-contract-root-only), [Planned integration boundaries](#planned-integration-boundaries) |
| Permission contract | `internal/permissions` `Authorizer`, `Request` (types/interface only; no consumer) | [domain-model.md](domain-model.md#permission-contract) |

## Shared error semantics

Each port declares sentinel errors checked with `errors.Is`. Shared provider sentinels
(`conversation/ports`, `voice/ports`, adapter mapping): `ErrProviderUnavailable`,
`ErrProviderUnauthorized`, `ErrRateLimited`, `ErrContextLengthExceeded`, `ErrInvalidRequest`,
`ErrUnsupportedCapability`; adapters map provider HTTP statuses/errors to them. `lily/ports`
declares decision sentinels `ErrInvalidRequest`, `ErrProviderUnavailable`,
`ErrProviderUnauthorized`, `ErrRateLimited`, `ErrInvalidDecisionResponse`, `ErrDecisionRefused`,
`ErrDecisionLowConfidence`; `lily/arbiter` defines `ErrInvalidConfig`, `ErrInvalidInput`,
`ErrInvalidResponse`, aliased by `lily/app`. Other owner-specific sentinels live in topic
documents (`conversation/ports.ErrStaleReply`/`ErrInvalidCursor`, `usage/ports.ErrInvalidCursor`,
`sqlite.ErrIncompatibleSchema`/`ErrCorruptData`, `voice/app` `ErrUnavailable`/`ErrStopped`/
`ErrInvalidMicSequence`/`ErrMicrophoneDisabled`/`ErrMonitorSuperseded`/`ErrEnableSuperseded`,
`config.ErrLegacyDBPath`).

Errors wrap context (`op`, `id`) and never contain secrets or full user text in logs. Provider
HTTP adapters share `internal/platform/httpx`: snippets (`SafeSnippet`, `ReadErrorSnippet`,
`ErrorSnippet`) redact secrets before truncation, cap output at 400 runes and error bodies at 4096
bytes (plus secret length), and `ClassifyStatus`/`StatusError`/`RequestError` map 401/403, 429,
5xx, other non-2xx and transport errors with context cancellation first; redaction is never
bypassed by truncation. Shared client/transport defaults, `ClientWithTimeout` cloning and
`IdleTimeoutReader` (60 s stream-idle default, reset on progress, parent cancellation wins, expiry
wraps `ErrProviderUnavailable` + `httpx.ErrIdleTimeout`, non-positive disables, after `Close`
reads return `io.ErrClosedPipe`) are specified in
[providers.md](providers.md#shared-http-helper-internalplatformhttpx).

## Adapter obligations

- Every I/O call accepts `ctx`; adapters use `http.NewRequestWithContext`; ONNX calls check
  `ctx.Err()` before and after a frame; audio loops terminate on `Close`/`ctx.Done()`.
- Retries live in the adapter, only for idempotent GETs and minor network failures; LLM streaming
  is not retried automatically (a future OpenCode `tools.Tool` would use request ids).
- `Close` releases engine resources, is idempotent, aborts in-flight requests, unblocks readers.
- Adapter timeout/body-cap defaults: one-shot 180 s (`WithTimeout(0)` disables); LLM whole-request
  timeout 0 with 60 s stream idle; `omnivoice` streaming PCM unbounded by default (caller
  `Timeout>0` inherited) with 60 s idle; response caps STT 1 MiB, TTS 64 MiB, decisions 64 KiB;
  positive timeouts clone a supplied client without mutation. Per-adapter table:
  [providers.md](providers.md#per-adapter-timeout-semantics).
- `GenerationParams` rejects NaN/Inf; the LLM adapter wraps constructor validation errors as
  `ports.ErrInvalidRequest`.
- `DialogueRepository` obligations: `BeginTurn` inserts the user batch and pending reply in one
  transaction and rejects an existing active reply (`ErrGenerationInProgress`);
  `CheckpointReply` updates only the named active reply's mutable row/children and returns
  `ErrStaleReply` otherwise; `FinalizeReply` writes terminal state+artifacts+stats atomically only
  for the named active reply (`ErrStaleReply` otherwise); `RecoverInterrupted` marks all active
  replies failed transactionally; `ReadHistory` and `ContextGroups` use bounded keyset/group reads
  and never load whole history for a page/request
  ([conversation-contracts.md](conversation-contracts.md#profile-and-repository-ports),
  [persistence.md](persistence.md#repositories)). `UsageRepository` is append-only global ledger;
  `Append`/`Summary`/`ListPage`/`ListByMessageIDs`/`ListUnattributed` have no conversation owner
  or re-attribution ([statistics.md](statistics.md#ledger-repository-port)).
- Per-family rules: [conversation-contracts.md](conversation-contracts.md#llm-port),
  [voice-contracts.md](voice-contracts.md),
  [providers.md](providers.md#decisions-typesafe-jev-protocol), [engines.md](engines.md).

## Functional options

Optional dependencies/settings on adapter and service constructors use functional options
(`type Option func(*config)` over an unexported `config`); domain constructors and value objects
take required arguments. Options apply only in the constructor, which validates config and builds
the client; `Option` returns no error (validation in constructor); zero values have safe defaults;
`WithHTTPClient(server.Client())` suffices for tests; `WithTimeout(0)` disables a one-shot default
and a positive timeout clones a supplied client without mutation. Provider options:
`WithHTTPClient`, `WithLogger`, `WithTimeout`, `WithStreamIdleTimeout`.

## Planned integration boundaries

`internal/integrations/integrations.go` is the root channel contract (`ChannelKind`,
`ChannelRef`, `ChannelResponder.SendText` outbound text); no runtime, binding
domain/port/repository, `integrations/app`/`ports`, adapter, consumer, registry, permission wiring
or voice exists; no `channel_bindings` table exists in the single-dialogue schema. Future Discord
traffic would use Lily `SendMessages` for turns and `ChannelResponder` for outbound text; OpenCode
is a planned model-invoked `tools.Tool`, not a channel or turn driver, and owns its project
selection (Lily has no project/workspace model). Tool integration uses `tools.Tool` separately
without importing this package; roles are not mutually exclusive. `internal/permissions` has only
types and `Authorizer`; nothing consumes it yet
([ADR-0024](../decisions/0024-one-lily-entity.md),
[ADR-0028](../decisions/0028-one-lily-one-history.md)).

## Verification and pending gates

- Port contracts are verified by adapter tests on `httptest` servers
  ([testing.md](../standards/testing.md)); the real-provider suite is manual only
  ([ADR-0021](../decisions/0021-real-provider-integration-tests.md)). `internal/integrations` is
  contract only and `internal/permissions` interfaces only. Lily entry, policy and bridges are
  covered by `internal/lily/**/*_test.go`, `internal/bootstrap/lily_test.go` and coordinator tests
  (`turn_coordinator_test.go`, `turn_coordinator_voice_race_test.go`); tools by
  `internal/tools/*_test.go` and bootstrap tools tests; dialogue repository/storage by
  `adapters/persistence/sqlite/dialogue_*_test.go`.
- Gate owned elsewhere: P3/P6 owner-hardware verification of the combined Sparse→Speex hybrid
  remains pending; the echo-dominance gate stays Shadow-only and off under the hybrid
  ([echo-cancellation.md](echo-cancellation.md), [barge-in.md](barge-in.md),
  [testing-voice.md](../standards/testing-voice.md)).
- `!cgo` stubs serve compilation/unit tests only; build/CI is CGO-only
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
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
- [discord.md](../integrations/discord.md), [opencode.md](../integrations/opencode.md)
