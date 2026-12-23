# Bounded contexts and dependency map

Status: up to date (agreed 2026-12-23; updated 2026-12-24 for streaming TTS and decision context budget)
Date: 2026-12-24

## Contexts

| Context | Package | Type | Responsibility |
|---|---|---|---|
| Conversation | `internal/conversation` | Core | Dialogues, messages, active reply generation, reply stream |
| Voice | `internal/voice` | Core | Voice session, speech segmentation, orchestration of STT/dialogue/TTS/playback |
| Settings | `internal/settings` | Supporting | Model profile (system prompt, sampling), engine profile catalog (`ProfileCatalog`), selection of active LLM/STT/TTS/arbiter profiles, arbiter prompts, secret status/keyring operations, saving settings; domain defaults and partial patch merge live in `settings/app` |
| Integrations (planned) | `internal/integrations` (not created) | Supporting | Planned: binding external channels (Discord, future OpenCode tool) to dialogues; no code yet, only `channel_bindings` in the migration |
| Engine Registry | `internal/engines` | Generic | Registry and factories of LLM/STT/TTS/decision engines, descriptors, parameter schemas, capabilities, engine profiles |
| Platform | `internal/platform` | Generic | Scalar config (koanf: JSON + `.env`/env), secrets (`Keyring`/`Store`: env/.env/keyring), logging; not domain |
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
| `Capabilities` | Declared engine capabilities (streaming, languages, voices, sample rates, formats) and `ParamSpec` parameter schema |
| `SpeechSegment` | A speech fragment of 16 kHz mono selected by the VAD segmenter |
| `Transcript` | Recognized text of a segment |
| `VoiceSession` | A voice loop session with state (`idle`/`listening`/`capturing`/`transcribing`/`arbitrating`/`thinking`/`speaking`) and microphone flag |
| `App tool` | An application action exposed to the model via function calling (MVP: `create_conversation`); executed by `conversation/app` through a tool registry |
| `Barge-in` | User speech during `speaking` (mic on, `bargeIn` setting); decision `yield`/`continue`/`retort` via the optional decision-model arbiter; outcomes become batch user messages and an ordinary reply |
| `Arbiter` | Optional decision-model call over the selected `decision` profile (`arbiterProfileId` in `settings.json`) deciding whether a barge-in yields, continues or retorts |
| `DecisionModel` | Port for one choice question (`POST {endpoint}/decisions`) returning choice/confidence/probabilities; may report its configured context window via `ContextWindowTokens() int`; implemented by `adapters/decision/decisions` |
| `StreamingSynthesizer` | Optional `Synthesizer` extension (`SynthesizeStream` → `AudioClipStream` of `AudioChunk`s) streaming mono PCM chunks while generating; implemented by `omnivoice`, not required from one-shot adapters (`openai` TTS) ([ADR-0011](../decisions/0011-streaming-tts.md)) |
| `Context window budget` | Arbiter rule that trims decision-model state to the `context_window` profile param (default 16384 tokens) using reserves, shares and truncation; computed by the arbiter, not stored ([ADR-0012](../decisions/0012-decision-context-budget.md)) |
| `ChannelBinding` (planned) | Link of an external channel (`discord`, `opencode`) to a Lily dialogue: `externalRef` — Discord channel/voice channel or OpenCode session ID; domain/storage API not implemented yet |

## Classification

- **Core**: `conversation`, `voice` — product value and volatile rules live here (generation, voice loop).
- **Supporting**: `settings`, planned `integrations` — needed by the product but not its differentiator; they depend on the core language. `integrations` and `vision` are future contexts (not created in the MVP).
- **Generic**: `engines` (plugin/factory mechanics, param schemas), `platform` (scalar config/secrets/logs). Implementations of specific providers, VAD/audio, keyring, and storage are adapters, not contexts.

## Dependency map

```
                 ┌──────────────┐
                 │ conversation │ (core)
                 └──────▲───▲───┘
   voice/ports.Dialogue │   │  settings/domain VO (ModelProfile,
   (adapter in bootstrap)│   │  GenerationParams; settings/app calls
   ┌────┴─────┐          │   └─────────────┐  conversation/app via ports/ProfileProvider)
   │  voice   │ (core)   │            ┌────┴─────┐
   └──────────┘          └────────────┤ settings │ (supporting)
                                      └──────────┘

  integrations (planned) ──app API──► conversation
       │
       └─► engines (IDs/types, via adapters)

  conversation/voice/settings ──► engines (value types only: EngineID, ProfileID, EngineType, ParamSpec)
  adapters/* ──► consumer ports + consumer domain
  bootstrap  ──► all contexts, adapters, engines, engines catalog adapter, ui; owns the dialogue adapter
```

### Import rules

1. **Domain knows nothing about infrastructure.** Packages `*/domain` import only the stdlib, `internal/engines` (engine identifiers/types) and — for supporting domains — core domains within the scope of rule 5 (`settings/domain`, planned `integrations/domain` → `conversation/domain`). Forbidden: `adapters/...`, `platform/...`, `net/http`, DB, Wails, `ui`, any external SDKs; core domains (`conversation/domain`, `voice/domain`) do not import supporting domains or the domains of other core contexts.
2. **App depends on its own domain and its own ports.** `*/app` imports `*/domain`, `*/ports` (where separated) and the stdlib. External packages only through ports declared by the consumer. In particular `voice/app` imports neither `conversation/app` nor `conversation/domain`; it depends on `voice/ports.Dialogue`.
3. **Ports are declared by the consumer.** `conversation/ports` contains `ChatModel`, `ChatModelFactory`, `ConversationRepository`, `ProfileProvider`; `voice/ports` — `Dialogue` (`DialogueStream`, `DialogueEvent`, `DialogueMessage`), `Transcriber`, `TranscriberFactory`, `Synthesizer`, `StreamingSynthesizer`/`AudioClipStream`/`AudioChunk` (optional streaming extension), `SynthesizerFactory`, `ActiveAudioProfiles`, `AudioPreferences`, `DecisionModel`, `DecisionModelFactory`, `InterruptionArbiter`, `VoiceActivityDetector`, `VoiceActivityDetectorFactory`, `AudioInput`, `AudioOutput` (`PlaybackInfo`), `EventSpool` (`EventRecord`); `settings/ports` — `SettingsStore`, `ProfileStore`, `EngineCatalog`, `SecretStore`; `platform/secrets` declares `Keyring` and `Store`; planned `integrations/ports` — `ChannelBindingRepository`. Adapters import a port and implement it: `ConversationRepository` and `EventSpool` — SQLite (`adapters/persistence/sqlite`), `SettingsStore`/`ProfileStore` — JSON files (`adapters/settings/file`), `Keyring` — Windows Credential Manager or a non-Windows unavailable stub (`adapters/secrets/keyring`), `Dialogue` — `internal/bootstrap/dialogue.go` over `conversation/app.Service` (the only adapter, because it lives in the composition root), `ChannelBindingRepository` — planned SQLite adapter.
4. **Cross-context calls go only through the provider's public app API, and the core contexts isolate them behind consumer ports.** Allowed: `voice/app` → `voice/ports.Dialogue` (the adapter in `bootstrap` maps it to `conversation/app.Service`: the conversation passed to `EnableMic(conversationID)`, switching target on `DialogueConversationCreated` from the `create_conversation` app tool, sending a batch of user texts via `SendMessages` with an optional transient `Directive`, reading recent messages via `Messages`); planned `integrations` → `conversation/app`; `adapters/*` and `ui` → public app services (`ProfilesService`/`SettingsService` → `settings/app`). The composition-root factories resolve engine profiles via `settings/app.GetProfile` on each `Build` (bootstrap adapter). Forbidden: calling another context's repository or manipulating its aggregates; `internal/voice/**` importing `internal/conversation/**`.
5. **Supporting may reference the core language.** `settings/domain` uses `conversation/domain.ModelProfile` and `GenerationParams`; planned `integrations/domain` would use `conversation/domain.ConversationID`. The reverse (core → supporting) is forbidden: `conversation` and `voice` do not import `settings` and `integrations`; the core gets the data it needs through its own ports (for example, `ProfileProvider`), implemented by an adapter in the composition root.
6. **Core contexts do not import each other's domain or app packages.** `voice` does not import `conversation/domain` or `conversation/app`; the interaction goes through `voice/ports.Dialogue` and the IDs/streams it returns. The adapter to `conversation/app` is created only in `internal/bootstrap` (`dialogue.go`).
7. **`engines` is the shared engine language.** It contains only value types and a generic registry with no dependencies on contexts (see [engines.md](engines.md)); it does not import `conversation`, `voice`, or adapters.
8. **`bootstrap` is the only place allowed to know everyone.** Only the composition root imports contexts, adapters, `engines`, and `ui` at the same time; `init()` for engine registration is forbidden. The `dialogueAdapter` (conversation/app → voice/ports.Dialogue) also lives only in `bootstrap`.
9. **`ui` and drivers contain no business rules.** Bound services validate the input shape, call app services, and translate UI events; adapters are only transport and mapping. `SettingsService` maps its DTO to `settings/app.DefaultModelPatch` and reads app DTOs, but domain defaults and partial-merge semantics live in `settings/app` (`UpdateDefaultModelPatch`), not in `ui`.
10. **Import cycles are forbidden.** If a cycle appears, the contract moves into a consumer port, not into a shared package.

## What is stored where (data ownership)

| Data | Owner | Comment |
|---|---|---|
| `Conversation`, `Message` | `conversation` | Access only through `conversation/app` and `ConversationRepository`; storage — SQLite ([persistence.md](persistence.md)) |
| `Settings`, `ModelProfile`, `GenerationParams` | `settings` | `ModelProfile` is a VO of the `conversation` domain, persisted by the `Settings` aggregate together with `sttProfile`, `ttsProfile`, `arbiterProfileId`, `arbiterSystemPrompt`, `arbiterRetortPrompt`, `playbackVolume`, `ttsVoice` and `bargeIn`; persistence — `settings.json` (`adapters/settings/file`) |
| `ProfileCatalog`, `EngineProfile` | `settings` | Profiles (`llm`/`stt`/`tts`/`decision`) keyed by `(type, id)`, validated against the engine catalog; persistence — `profiles.json` v1 (`adapters/settings/file`), never SQLite ([ADR-0009](../decisions/0009-profiles-and-secrets.md)) |
| Secrets | `settings` (port), `platform/secrets` (store) | Values live in the OS keyring (Windows Credential Manager) or env/`.env` fallback; precedence `process env > keyring > .env`; engine profile refs are derived `LILY_<TYPE>_<ID>` (not stored in profiles; missing derived secret → empty secret/no auth, old names not migrated); UI gets status only |
| Retort directive | `settings` / `voice` | `arbiterRetortPrompt` setting (empty = `voice/ports.RetortPrompt`); the directive is transient and never stored in `Conversation` ([ADR-0010](../decisions/0010-decision-model-arbiter.md)) |
| `VoiceSession`, `SpeechSegment`, `Transcript` | `voice` | Audio is not persisted; bounded in-memory buffers, an optional future audio spool in Temp — [audio-pipeline.md](audio-pipeline.md). Presentation events can spill to SQLite `voice_event_spool` (bounded 1024, cleared at startup; [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md)) |
| App tool calls/results | `conversation` (turn-scoped) | Transient during a turn; the tool registry is created once in `conversation/app.NewService` (built-in `create_conversation` + `WithTools` overlay); not persisted in `Conversation`/SQLite ([ADR-0006](../decisions/0006-app-tools.md)) |
| `ChannelBinding` (planned) | `integrations` (planned) | Planned binding of an external channel to a `ConversationID`; the `channel_bindings` table exists in SQLite migration 1, but the domain/repository are not implemented yet ([persistence.md](persistence.md)) |

See [domain-model.md](domain-model.md), [ports.md](ports.md) and decisions [0002](../decisions/0002-modular-monolith-ddd.md), [0006](../decisions/0006-app-tools.md), [0007](../decisions/0007-barge-in-arbiter.md), [0008](../decisions/0008-voice-playback-and-event-spool.md), [0009](../decisions/0009-profiles-and-secrets.md), [0010](../decisions/0010-decision-model-arbiter.md), [0011](../decisions/0011-streaming-tts.md), [0012](../decisions/0012-decision-context-budget.md).
