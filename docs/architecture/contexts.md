# Bounded contexts and dependency map

Status: up to date (agreed 2026-12-23; updated 2026-12-24 for streaming TTS, decision context budget, derived secret references, import-rule enforcement, echo cancellation, user-facing noise suppression toggle/dB level, rotating file logging and voice diagnostics, the LLM chat-history budget, audio devices and the microphone level monitor)
Date: 2026-12-24

## Contexts

| Context | Package | Type | Responsibility |
|---|---|---|---|
| Conversation | `internal/conversation` | Core | Dialogues, messages, active reply generation, reply stream |
| Voice | `internal/voice` | Core | Voice session, speech segmentation, orchestration of STT/dialogue/TTS/playback; numeric-only Debug diagnostics for AEC, VAD and STT |
| Settings | `internal/settings` | Supporting | Model profile (system prompt, sampling), engine profile catalog (`ProfileCatalog`), selection of active LLM/STT/TTS/arbiter profiles, arbiter prompts, secret status/keyring operations, saving settings; domain defaults and partial patch merge live in `settings/app` |
| Integrations (planned) | `internal/integrations` (not created) | Supporting | Planned: binding external channels (Discord, future OpenCode tool) to dialogues; no code yet, only `channel_bindings` in the migration |
| Engine Registry | `internal/engines` | Generic | Registry and factories of LLM/STT/TTS/decision engines, descriptors, parameter schemas, capabilities, engine profiles |
| Platform | `internal/platform` | Generic | Scalar config (koanf: JSON + `.env`/env), secrets (`Keyring`/`Store`: env/.env/keyring + availability probe), logging (`slog` stderr logger + rotating `<configDir>/lily.log` debug sink), shared HTTP provider helper (`httpx`: safe snippets, client/logger defaults, request-error mapping); not domain, no context/engine imports |
| Vision (future) | `internal/vision` | Supporting | Screen/webcam capture and frame description by a vision model; absent in the MVP, see [features/vision.md](../features/vision.md) |

Drivers (Wails UI; Discord gateway/voice and the future OpenCode tool are planned) and outbound adapters (HTTP providers, ONNX, audio, SQLite, JSON files) live outside the contexts: `internal/ui`, `adapters/...`. Their structure is in [project-structure.md](project-structure.md), the storage schema is in [persistence.md](persistence.md).

## Ubiquitous language

Terms are used in code and documents without synonyms.

| Term | Meaning |
|---|---|
| `Conversation` | A dialogue of the user with AI: title, ordered message history, at most one active generation |
| `Message` | A dialogue message with a role (`user`/`assistant`/`system`), status, and text |
| `ModelProfile` | Main model profile: reference to an LLM engine profile, system prompt, `GenerationParams` |
| `GenerationParams` | Sampling parameters: temperature, top-p, top-k, max tokens, penalties, stop, seed |
| `Engine` | Implementation of a port (`ChatModel`/`Transcriber`/`Synthesizer`/`DecisionModel`) registered under an `EngineID` |
| `EngineProfile` | Configured engine instance in the profile catalog: `ProfileID`, type (`llm`/`stt`/`tts`/`decision`), engine, endpoint, model, engine-specific params; no stored `secret_ref` — the reference is derived (`LILY_<TYPE>_<ID>`) from type and id and never stored |
| `ProfileCatalog` | Second aggregate of the `settings` context: profiles keyed by `(type, id)`, persisted in `profiles.json` v1 |
| `Capabilities` | Declared engine capabilities (streaming, languages, voices, sample rates, formats, sound tags, max context tokens) and `ParamSpec` parameter schema; surfaced to the UI as `EngineDescriptor.capabilities` (slices always emitted as `[]`) |
| `SpeechSegment` | A speech fragment of 16 kHz mono selected by the VAD segmenter |
| `Transcript` | Recognized text of a segment |
| `VoiceSession` | A voice loop session with state (`idle`/`listening`/`capturing`/`transcribing`/`arbitrating`/`thinking`/`speaking`) and microphone flag |
| `App tool` | An application action exposed to the model via function calling (MVP: `create_conversation`); executed by `conversation/app` through a tool registry |
| `Barge-in` | User speech during `speaking` (mic on, `bargeIn` setting); Lily's own voice is removed from capture by always-on echo cancellation; decision `yield`/`continue`/`retort` via the optional decision-model arbiter; outcomes become batch user messages and an ordinary reply |
| `Echo cancellation (AEC)` | Always-on linear voice-pipeline stage that removes Lily's playback reference from the microphone before VAD (vendored SpeexDSP 1.2.1; `voice/ports.EchoCanceller`, reference ring/tap); the user-facing noise suppression toggle + 0–40 dB ceiling adjusts the Speex preprocessor live while linear AEC stays active ([ADR-0013](../decisions/0013-echo-cancellation.md), product decision 24) |
| `Arbiter` | Optional decision-model call over the selected `decision` profile (`arbiterProfileId` in `settings.json`) deciding whether a barge-in yields, continues or retorts |
| `DecisionModel` | Port for one choice question (`POST {endpoint}/decisions`) returning choice/confidence/probabilities; optionally implements the explicit optional `ContextWindowReporter` (`ContextWindowTokens() int`); implemented by `adapters/decision/decisions` |
| `StreamingSynthesizer` | Optional `Synthesizer` extension (`SynthesizeStream` → `AudioClipStream` of `AudioChunk`s) streaming mono PCM chunks while generating; implemented by `omnivoice`, not required from one-shot adapters (`openai` TTS) ([ADR-0011](../decisions/0011-streaming-tts.md)) |
| `Context window budget` | Rule that trims a prompt/state to a model's `context_window` profile param: the decision-model arbiter budget (default 16384 tokens; reserves, shares, truncation — [ADR-0012](../decisions/0012-decision-context-budget.md)) and the chat-history budget in `conversation/app/history_budget.go` (unset = no trimming; whole-unit newest→oldest trimming, tool drop, `ErrContextBudgetExhausted` — [ADR-0014](../decisions/0014-llm-context-budget.md)); computed per request, not stored |
| `Audio device` | Opaque local input/output device ID stored in settings `audioInputDevice`/`audioOutputDevice` (`""` = system default); listed via `voice/ports.AudioDeviceLister` (`AudioDevice{ID, Name, IsDefault}`), passed as `DeviceID` on capture/playback requests; capture never falls back, playback retries once with the default ([ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md), product decision 26) |
| `Microphone level monitor` | Ephemeral `voice/app` capability (`StartMicMonitor`/`StopMicMonitor` in `monitor.go`) that taps the active capture or opens its own stream and emits smoothed levels as `voice.micLevel {level, error?}` through the optional `MicLevelSink`; never buffered or spooled ([ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md)) |
| `ChannelBinding` (planned) | Link of an external channel (`discord`, `opencode`) to a Lily dialogue: `externalRef` — Discord channel/voice channel or OpenCode session ID; domain/storage API not implemented yet |

## Classification

- **Core**: `conversation`, `voice` — product value and volatile rules live here (generation, voice loop).
- **Supporting**: `settings`, planned `integrations` — needed by the product but not its differentiator; they depend on the core language. `integrations` and `vision` are future contexts (not created in the MVP).
- **Generic**: `engines` (plugin/factory mechanics, param schemas), `platform` (scalar config/secrets/logs). Implementations of specific providers, VAD/audio, keyring, and storage are adapters, not contexts.

## Dependency map

```
compile-time dependencies:
  conversation/domain ──► stdlib, github.com/google/uuid, internal/engines (value types)
  voice/domain        ──► stdlib, github.com/google/uuid
  settings/domain     ──► stdlib, internal/engines, conversation/domain (ModelProfile, GenerationParams)
  voice/app           ──► voice/domain, voice/ports, internal/audio (shared pure package), stdlib
  conversation/app    ──► conversation/domain, conversation/ports, stdlib
  settings/app        ──► settings/domain, settings/ports, conversation/domain, internal/engines, stdlib
  engines             ──► stdlib only (no contexts, adapters, platform or ui)
  platform/*          ──► stdlib + libraries; no contexts, engines, adapters or ui
  adapters/*          ──► consumer ports + consumer domain + engines/platform helpers; never ui or bootstrap
  bootstrap           ──► all contexts, adapters, engines, ui; the only place that wires everything

runtime wiring owned by bootstrap (implementations of consumer ports):
  conversation/app ──conversation/ports.ProfileProvider──► settingsProfileProvider (bootstrap) ──► settings/app
  voice/app ──voice/ports.Dialogue──► dialogueAdapter (bootstrap) ──► conversation/app
  voice/app ──voice/ports.ActiveAudioProfiles / AudioPreferences──► settings/app adapters (bootstrap)
  registryFactory (bootstrap) resolves engines.Profile from settings/app.GetProfile on each Build
```

Note the direction: `ProfileProvider` is declared in `conversation/ports` and implemented by `bootstrap` over `settings/app`; `settings/app` does not call `conversation/app` (it uses `conversation/domain` value types only). Likewise `settings/domain` and `settings/app` reference `conversation/domain` (`ModelProfile`, `GenerationParams`) and `engines` value types, never the conversation app or its ports.

### Import rules

1. **Domain knows nothing about infrastructure.** Packages `*/domain` import only the stdlib, `github.com/google/uuid` (ID generation in `conversation/domain` and `voice/domain`), `internal/engines` (engine identifiers/value types) and — for supporting domains within the scope of rule 5 — the core domain they reference (`settings/domain`, planned `integrations/domain` → `conversation/domain`). Forbidden: `adapters/...`, `platform/...`, `net/http`, DB drivers/libraries, Wails, `ui`, any other external SDKs; core domains (`conversation/domain`, `voice/domain`) do not import supporting domains or the other core domain.
2. **App depends on its own domain and its own ports.** `*/app` imports `*/domain`, `*/ports` (where separated), the stdlib and shared pure utility packages (`internal/audio` for `voice/app`; `internal/engines` value types and `conversation/domain` value types for `settings/app`). External services are reached only through ports declared by the consumer. In particular `voice/app` imports neither `conversation/app` nor `conversation/domain`; it depends on `voice/ports.Dialogue`. `settings/app` may use `conversation/domain` but not `conversation/app` or `conversation/ports`.
3. **Ports are declared by the consumer.** `conversation/ports` contains `ChatModel`, optional `ContextWindowReporter` (`ContextWindowTokens() int`), `ChatModelFactory`, `ConversationRepository`, `ProfileProvider`; `voice/ports` — `Dialogue` (`DialogueStream`, `DialogueEvent`, `DialogueMessage`), `Transcriber`, `TranscriberFactory`, `Synthesizer`, `StreamingSynthesizer`/`AudioClipStream`/`AudioChunk` (optional streaming extension), `SynthesizerFactory`, `ActiveAudioProfiles`, `AudioPreferences`, `DecisionModel`, `ContextWindowReporter` (optional), `DecisionModelFactory`, `InterruptionArbiter`, `VoiceActivityDetector`, `VoiceActivityDetectorFactory`, `AudioInput`, `AudioOutput` (`PlaybackInfo`, `DeviceID`), `AudioDeviceLister` (`AudioDevice`/`AudioDevices`), `EventSpool` (`EventRecord`), `EchoCanceller`/`EchoCancellerFactory`; `settings/ports` — `SettingsStore`, `ProfileStore`, `EngineCatalog`, `SecretStore` (with `KeyringAvailable`); `platform/secrets` declares `Keyring` and `Store`; planned `integrations/ports` — `ChannelBindingRepository`. Adapters import a port and implement it: `ConversationRepository` and `EventSpool` — SQLite (`adapters/persistence/sqlite`), `SettingsStore`/`ProfileStore` — JSON files (`adapters/settings/file`), `Keyring` — Windows Credential Manager or a non-Windows unavailable stub (`adapters/secrets/keyring`), `Dialogue` — `internal/bootstrap/dialogue.go` over `conversation/app.Service` (the only adapter, because it lives in the composition root), `AudioInput`/`AudioOutput`/`AudioDeviceLister` — malgo (`cgo`) with an unavailable stub in `!cgo`, `ChannelBindingRepository` — planned SQLite adapter.
4. **Cross-context calls go only through the provider's public app API, and the core contexts isolate them behind consumer ports.** Allowed: `voice/app` → `voice/ports.Dialogue` (the adapter in `bootstrap` maps it to `conversation/app.Service`: the conversation passed to `EnableMic(conversationID)`, switching target on `DialogueConversationCreated` from the `create_conversation` app tool, sending a batch of user texts via `SendMessages` with an optional transient `Directive`, reading recent messages via `Messages`); planned `integrations` → `conversation/app`; `adapters/*` and `ui` → public app services (`ProfilesService`/`SettingsService` → `settings/app`). The composition-root factories resolve engine profiles via `settings/app.GetProfile` on each `Build` (bootstrap adapter). Forbidden: calling another context's repository or manipulating its aggregates; `internal/voice/**` importing `internal/conversation/**`.
5. **Supporting may reference the core language.** `settings/domain` and `settings/app` use `conversation/domain.ModelProfile` and `GenerationParams` (value types only); planned `integrations/domain` would use `conversation/domain.ConversationID`. The reverse (core → supporting) is forbidden: `conversation` and `voice` do not import `settings` and `integrations`; the core gets the data it needs through its own ports (for example, `ProfileProvider`), implemented by an adapter in the composition root.
6. **Core contexts do not import each other's domain or app packages.** `voice` does not import `conversation/domain` or `conversation/app`; the interaction goes through `voice/ports.Dialogue` and the IDs/streams it returns. The adapter to `conversation/app` is created only in `internal/bootstrap` (`dialogue.go`).
7. **`engines` is the shared engine language.** It contains only value types and a generic registry with no dependencies on contexts (see [engines.md](engines.md)); it does not import `conversation`, `voice`, `settings`, `platform`, `ui` or adapters. `platform/*` likewise does not import `engines` or any context (`platform/secrets.Store` is adapted by bootstrap to both `engines.SecretResolver` and `settings/ports.SecretStore`).
8. **`bootstrap` is the only place allowed to know everyone.** Only the composition root imports contexts, adapters, `engines`, and `ui` at the same time; `init()` for engine registration is forbidden. The `dialogueAdapter` (conversation/app → voice/ports.Dialogue) and the `settingsProfileProvider`/secret adapters also live only in `bootstrap`.
9. **`ui` and drivers contain no business rules.** Bound services validate the input shape, call app services, and translate UI events; adapters are only transport and mapping. `SettingsService` maps its DTO to `settings/app.DefaultModelPatch` and reads app DTOs, but domain defaults and partial-merge semantics live in `settings/app` (`UpdateDefaultModelPatch`), not in `ui`. Documented pragmatic deviation: `internal/ui` currently imports `conversation/domain` (and uses `settings/domain`/`engines` value types) in its backend interfaces/DTO conversion (`ChatBackend`, `SettingsBackend`, `ProfilesBackend`) even though bound methods accept/return primitives and DTOs; this is allowed as a thin presentation bridge and should be revisited if the UI boundary needs stricter isolation.
10. **Import cycles are forbidden.** If a cycle appears, the contract moves into a consumer port, not into a shared package.
11. **Enforcement.** Rules 1–10 are enforced by `depguard` rules in `.golangci.yml` (`domain-purity`, `conversation-domain-isolation`, `voice-domain-isolation`, `settings-domain-isolation`, `voice-boundaries`, `conversation-boundaries`, `settings-app-boundaries`, `adapters-boundaries`, `engines-purity`, `platform-purity`) plus code review: domain packages cannot import adapters/platform/ui/Wails/net/http/database libs; core boundaries and settings-app boundaries are denied; adapters cannot import `ui`/`bootstrap`; `engines` and `platform` stay context-free.

## What is stored where (data ownership)

| Data | Owner | Comment |
|---|---|---|
| `Conversation`, `Message` | `conversation` | Access only through `conversation/app` and `ConversationRepository`; storage — SQLite ([persistence.md](persistence.md)) |
| `Settings`, `ModelProfile`, `GenerationParams` | `settings` | `ModelProfile` is a VO of the `conversation` domain, persisted by the `Settings` aggregate together with `sttProfile`, `ttsProfile`, `arbiterProfileId`, `arbiterSystemPrompt`, `arbiterRetortPrompt`, `playbackVolume`, `ttsVoice`, `bargeIn`, `noiseSuppression`, `noiseSuppressionDb`, `audioInputDevice` and `audioOutputDevice`; persistence — `settings.json` (`adapters/settings/file`) |
| `ProfileCatalog`, `EngineProfile` | `settings` | Profiles (`llm`/`stt`/`tts`/`decision`) keyed by `(type, id)`, validated against the engine catalog; persistence — `profiles.json` v1 (`adapters/settings/file`), never SQLite ([ADR-0009](../decisions/0009-profiles-and-secrets.md)) |
| Secrets | `settings` (port), `platform/secrets` (store) | Values live in the OS keyring (Windows Credential Manager) or env/`.env` fallback; precedence `process env > keyring > .env`; engine profile refs are derived `LILY_<TYPE>_<ID>` (not stored in profiles; missing derived secret → empty secret/no auth, old names not migrated); `KeyringAvailable` probes the backend independently of profiles; successful profile deletion best-effort removes its derived keyring credential; UI gets status only |
| Retort directive | `settings` / `voice` | `arbiterRetortPrompt` setting (empty = `voice/ports.RetortPrompt`); the directive is transient and never stored in `Conversation` ([ADR-0010](../decisions/0010-decision-model-arbiter.md)) |
| `VoiceSession`, `SpeechSegment`, `Transcript` | `voice` | Audio is not persisted; bounded in-memory buffers, an optional future audio spool in Temp — [audio-pipeline.md](audio-pipeline.md). Microphone level samples (`voice.micLevel`) are ephemeral and never buffered or spooled. Presentation events can spill to SQLite `voice_event_spool` (bounded 1024, cleared at startup; [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md)) |
| App tool calls/results | `conversation` (turn-scoped) | Transient during a turn; the tool registry is created once in `conversation/app.NewService` (built-in `create_conversation` + `WithTools` overlay); not persisted in `Conversation`/SQLite ([ADR-0006](../decisions/0006-app-tools.md)) |
| `ChannelBinding` (planned) | `integrations` (planned) | Planned binding of an external channel to a `ConversationID`; the `channel_bindings` table exists in SQLite migration 1, but the domain/repository are not implemented yet ([persistence.md](persistence.md)) |

See [domain-model.md](domain-model.md), [ports.md](ports.md) and decisions [0002](../decisions/0002-modular-monolith-ddd.md), [0006](../decisions/0006-app-tools.md), [0007](../decisions/0007-barge-in-arbiter.md), [0008](../decisions/0008-voice-playback-and-event-spool.md), [0009](../decisions/0009-profiles-and-secrets.md), [0010](../decisions/0010-decision-model-arbiter.md), [0011](../decisions/0011-streaming-tts.md), [0012](../decisions/0012-decision-context-budget.md), [0013](../decisions/0013-echo-cancellation.md), [0014](../decisions/0014-llm-context-budget.md), [0015](../decisions/0015-audio-devices-and-mic-monitor.md).
