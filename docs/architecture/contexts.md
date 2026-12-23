# Bounded contexts and dependency map

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

## Contexts

| Context | Package | Type | Responsibility |
|---|---|---|---|
| Conversation | `internal/conversation` | Core | Dialogues, messages, active reply generation, reply stream |
| Voice | `internal/voice` | Core | Voice session, speech segmentation, orchestration of STT/dialogue/TTS/playback |
| Settings | `internal/settings` | Supporting | Model profile (system prompt, sampling), selection of active engine profiles, saving settings |
| Integrations | `internal/integrations` | Supporting | Binding external channels (Discord, OpenCode) to dialogues, mapping incoming/outgoing messages |
| Engine Registry | `internal/engines` | Generic | Registry and factories of LLM/STT/TTS engines, descriptors, capabilities, engine profiles |
| Platform | `internal/platform` | Generic | Config (koanf: JSON + `.env`/env), secrets (`SecretResolver`), logging; not domain |
| Vision (future) | `internal/vision` | Supporting | Screen/webcam capture and frame description by a vision model; absent in the MVP, see [features/vision.md](../features/vision.md) |

Drivers (Wails UI, Discord gateway/voice, OpenCode event subscriber) and outbound adapters (HTTP providers, ONNX, audio, SQLite, JSON files) live outside the contexts: `internal/ui`, `adapters/...`. Their structure is in [project-structure.md](project-structure.md), the storage schema is in [persistence.md](persistence.md).

## Ubiquitous language

Terms are used in code and documents without synonyms.

| Term | Meaning |
|---|---|
| `Conversation` | A dialogue of the user with AI: title, ordered message history, at most one active generation |
| `Message` | A dialogue message with a role (`user`/`assistant`/`system`), status, and text |
| `ModelProfile` | Main model profile: reference to an LLM engine profile, system prompt, `GenerationParams` |
| `GenerationParams` | Sampling parameters: temperature, top-p, top-k, max tokens, penalties, stop, seed |
| `Engine` | Implementation of a port (`ChatModel`/`Transcriber`/`Synthesizer`) registered under an `EngineID` |
| `EngineProfile` | Configured engine instance: `ProfileID`, engine, endpoint, model, secret ref, engine-specific params |
| `Capabilities` | Declared engine capabilities (streaming, languages, voices, sample rates, formats) |
| `SpeechSegment` | A speech fragment of 16 kHz mono selected by the VAD segmenter |
| `Transcript` | Recognized text of a segment |
| `VoiceSession` | A voice loop session with state (`idle`/`listening`/`capturing`/`transcribing`/`arbitrating`/`thinking`/`speaking`) and microphone flag |
| `App tool` | An application action exposed to the model via function calling (MVP: `create_conversation`); executed by `conversation/app` through a tool registry |
| `Barge-in` | User speech during `speaking` (mic on, `bargeIn` setting); decision `yield`/`continue`/`retort` via the optional arbiter |
| `Arbiter` | Optional fast LLM profile (`arbiterProfileId` in `config.json`) deciding whether a barge-in yields, continues or retorts |
| `ChannelBinding` | Link of an external channel (`discord`, `opencode`) to a Lily dialogue: `externalRef` — Discord channel/voice channel or OpenCode session ID |

## Classification

- **Core**: `conversation`, `voice` — product value and volatile rules live here (generation, voice loop).
- **Supporting**: `settings`, `integrations` — needed by the product but not its differentiator; they depend on the core language. `vision` — a future supporting context (not created in the MVP).
- **Generic**: `engines` (plugin/factory mechanics), `platform` (config/secrets/logs). Implementations of specific providers, VAD/audio, and storage are adapters, not contexts.

## Dependency map

```
                 ┌──────────────┐
                 │ conversation │ (core)
                 └──────▲───▲───┘
            app API     │   │  app API (conversation)
        ┌───────────────┘   └────────────────┐
   ┌────┴─────┐                        ┌─────┴────┐
   │  voice   │ (core)                 │ settings │ (supporting)
   └──────────┘                        └─────▲────┘
                                             │ domain VO (ModelProfile, GenerationParams)
                                        conversation/domain

  integrations ──app API──► conversation
       │
       └─► engines (IDs/types, via adapters)

  conversation/voice/settings/integrations ──► engines (value types only: EngineID, ProfileID, EngineType)
  adapters/* ──► consumer ports + consumer domain
  bootstrap  ──► all contexts, adapters, engines, ui (the single wiring point)
```

### Import rules

1. **Domain knows nothing about infrastructure.** Packages `*/domain` import only the stdlib, `internal/engines` (engine identifiers/types) and — for supporting domains — core domains within the scope of rule 5 (`settings/domain`, `integrations/domain` → `conversation/domain`). Forbidden: `adapters/...`, `platform/...`, `net/http`, DB, Wails, `ui`, any external SDKs; core domains (`conversation/domain`, `voice/domain`) do not import supporting domains or the domains of other core contexts.
2. **App depends on its own domain and its own ports.** `*/app` imports `*/domain`, `*/ports` (where separated) and the stdlib. External packages only through ports declared by the consumer.
3. **Ports are declared by the consumer.** `conversation/ports` contains `ChatModel`, `ChatModelFactory`, `ConversationRepository`, `ProfileProvider`; `voice/ports` — `Transcriber`, `TranscriberFactory`, `Synthesizer`, `SynthesizerFactory`, `ActiveAudioProfiles`, `AudioPreferences`, `InterruptionArbiter`, `VoiceActivityDetector`, `VoiceActivityDetectorFactory`, `AudioInput`, `AudioOutput`; `settings/ports` — `SettingsStore`; `integrations/ports` — `ChannelBindingRepository`. Adapters import a port and implement it: `ConversationRepository` and `ChannelBindingRepository` — SQLite (`adapters/persistence/sqlite`), `SettingsStore` — a JSON file (`adapters/settings/file`).
4. **Cross-context calls go only through the provider's public app API.** Allowed: `voice/app` → `conversation/app` (use the conversation passed to `EnableMic(conversationID)`, switch target on `ReplyConversationCreated` from the `create_conversation` app tool, send text with an optional transient `Directive`, record the arbiter retort via `RecordAssistantMessage`, read `ReplyStream`); `integrations/app` → `conversation/app`; `adapters/*` and `ui` → public app services. Forbidden: calling another context's repository or manipulating its aggregates.
5. **Supporting may reference the core language.** `settings/domain` uses `conversation/domain.ModelProfile` and `GenerationParams`; `integrations/domain` uses `conversation/domain.ConversationID`. The reverse (core → supporting) is forbidden: `conversation` and `voice` do not import `settings` and `integrations`; the core gets the data it needs through its own ports (for example, `ProfileProvider`), implemented by an adapter in the composition root.
6. **Core contexts do not import each other's domain.** `voice` does not import `conversation/domain`; the interaction goes through `conversation/app` and the IDs/streams it returns.
7. **`engines` is the shared engine language.** It contains only value types and a generic registry with no dependencies on contexts (see [engines.md](engines.md)); it does not import `conversation`, `voice`, or adapters.
8. **`bootstrap` is the only place allowed to know everyone.** Only the composition root imports contexts, adapters, `engines`, and `ui` at the same time; `init()` for engine registration is forbidden.
9. **`ui` and drivers contain no business rules.** Bound services validate the input shape, call app services, and translate UI events; adapters are only transport and mapping.
10. **Import cycles are forbidden.** If a cycle appears, the contract moves into a consumer port, not into a shared package.

## What is stored where (data ownership)

| Data | Owner | Comment |
|---|---|---|
| `Conversation`, `Message` | `conversation` | Access only through `conversation/app` and `ConversationRepository`; storage — SQLite ([persistence.md](persistence.md)) |
| `Settings`, `ModelProfile`, `GenerationParams` | `settings` | `ModelProfile` is a VO of the `conversation` domain, persisted by the `Settings` aggregate together with STT/TTS profile IDs, `playbackVolume`, `ttsVoice` and `bargeIn`; persistence — a JSON file (`adapters/settings/file`) |
| `VoiceSession`, `SpeechSegment`, `Transcript` | `voice` | Audio is not persisted; the MVP uses bounded in-memory buffers, an optional future spool in Temp — [audio-pipeline.md](audio-pipeline.md) |
| App tool calls/results | `conversation` (turn-scoped) | Transient during a turn; tool definitions registry lives in `conversation/app`; not persisted in `Conversation`/SQLite ([ADR-0006](../decisions/0006-app-tools.md)) |
| `ChannelBinding` | `integrations` | Binding of an external channel to a `ConversationID`; storage — SQLite ([persistence.md](persistence.md)) |
| `EngineProfile` | `engines` (config) | Configuration data (koanf), not an aggregate; validated when the engine is built |

See [domain-model.md](domain-model.md), [ports.md](ports.md) and decisions [0002](../decisions/0002-modular-monolith-ddd.md), [0006](../decisions/0006-app-tools.md), [0007](../decisions/0007-barge-in-arbiter.md).
