# Engines: Factory / Registry and profiles

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

STT, TTS (and LLM) engines are plugged in through a generic factory registry. A new provider = a new adapter + one registration line in the composition root; the registry and the domain do not change. Registration is explicit only, no `init()` magic.

## Package `internal/engines`

The package contains only types and a generic registry; it does not import contexts or adapters.

```go
package engines

type EngineType string

const (
    EngineLLM EngineType = "llm"
    EngineSTT EngineType = "stt"
    EngineTTS EngineType = "tts"
)

type EngineID string    // engine implementation: "openai", "omnivoice"
type ProfileID string   // configured instance: "openai-main", "omnivoice-local"

type Capabilities struct {
    Streaming        bool     // streaming output (LLM/TTS) or partial hypotheses (STT)
    Languages        []string // BCP-47; empty = not declared/any
    Voices           []string // TTS: voice identifiers; empty = not declared
    SampleRates      []int    // supported audio sample rates, Hz; empty = not declared
    Formats          []string // MIME/codecs the adapter accepts/returns ("wav", "pcm_s16le", ...)
    SoundTags        []string // TTS: inline sound tags embedded in text (for example, "[laughter]")
    MaxContextTokens int      // LLM: context window; 0 = unknown
}

type Descriptor struct {
    EngineID     EngineID
    Type         EngineType
    DisplayName  string
    Description  string
    Capabilities Capabilities
}

type Profile struct {
    ID        ProfileID       // unique within Type
    Engine    EngineID        // reference to a registered engine
    Type      EngineType
    Endpoint  string          // base URL; for local engines may be empty if not needed
    Model     string          // default model/voice name; specifics go in Params
    SecretRef string          // reference to a secret, not a value; empty = no key
    Params    json.RawMessage // engine-specific settings; the schema is defined by the adapter
}

type SecretResolver interface {
    Resolve(ctx context.Context, ref string) (string, error)
}

// BuildConfig — everything the factory receives from the registry/composition.
type BuildConfig struct {
    Profile   Profile
    Secret    string        // resolved secret value; empty if SecretRef is empty
    HTTPClient *http.Client // shared client; an adapter may ignore it
    Logger    *slog.Logger
}

type Factory[T any] func(ctx context.Context, cfg BuildConfig) (T, error)

// Registry[T] — thread-safe registry of factories for one engine type.
type Registry[T any] struct { /* mu sync.RWMutex; kind EngineType; items map[EngineID]entry[T] */ }

func NewRegistry[T any](kind EngineType) *Registry[T]
func (r *Registry[T]) Register(desc Descriptor, factory Factory[T]) error
func (r *Registry[T]) Lookup(id EngineID) (Descriptor, bool)
func (r *Registry[T]) List() []Descriptor // copy, deterministic order by EngineID
func (r *Registry[T]) Build(ctx context.Context, profile Profile, deps BuildDeps) (T, error)

type BuildDeps struct {
    HTTPClient *http.Client
    Logger     *slog.Logger
    Secrets    SecretResolver // Resolve(ctx, ref) (string, error); nil → the secret is not resolved
}
```

Semantics:
- `Register` checks: `desc.EngineID != ""`, `desc.Type == r.kind`, `factory != nil`, the ID is free; otherwise `ErrInvalidDescriptor` / `ErrKindMismatch` / `ErrDuplicateEngine`.
- `Build` checks `profile.Type == r.kind`, finds the factory by `profile.Engine` (otherwise `ErrUnknownEngine`), resolves `SecretRef` via `BuildDeps.Secrets` (error → `ErrSecretResolve`), and calls the factory outside the lock. A factory error is wrapped into `ErrEngineBuild` with `EngineID` and `ProfileID`.
- `Build` creates a new instance; the registry does not cache or close engines. In the MVP the active engine is built per turn from the current `ProfileID` through the application factory (`conversation/ports.ChatModelFactory`, `voice/ports.TranscriberFactory`/`SynthesizerFactory`), and the old instance is closed (`Close`) when its last stream completes or is cancelled. Sources of active profiles: `conversation/ports.ProfileProvider` (LLM `ModelProfile`) and `voice/ports.ActiveAudioProfiles` (STT/TTS `ProfileID`, implemented by an adapter over `settings/app`; a non-selected profile → `ErrNoActiveProfile`). A profile change in settings applies to the next turn; active streams keep running on the previous instance. Caching by `ProfileID` that accounts for active uses is acceptable later for adapters with expensive initialization. Engines must be safe for concurrent calls after being built.
- Capabilities are static per engine and are provided at registration. Dynamic provider capabilities (for example, a model list) are not supported in the MVP.

Package errors: `ErrInvalidDescriptor`, `ErrKindMismatch`, `ErrDuplicateEngine`, `ErrUnknownEngine`, `ErrSecretResolve`, `ErrEngineBuild`.

## Three registries

The registry is parameterized by the consumer's port type; instances are created in the composition root:

| Registry | Type `T` | Port |
|---|---|---|
| LLM | `*engines.Registry[conversation/ports.ChatModel]` | [ports.md](ports.md), LLM section |
| STT | `*engines.Registry[voice/ports.Transcriber]` | [ports.md](ports.md), STT section |
| TTS | `*engines.Registry[voice/ports.Synthesizer]` | [ports.md](ports.md), TTS section |

LLM uses the same mechanism, but without extra abstractions: one port `ChatModel`, one or two adapters. OpenAI-compatible servers (including local ones) require no new engine — only a new profile with the same `EngineID("openai")` and a different `Endpoint`/`Model`.

## Profiles and configuration

Profiles are configuration data: loading/validation — `internal/platform/config` via koanf (a JSON file in the user config directory + `.env`/environment variables). The `Settings` aggregate stores only the selected `ProfileID`s and `ModelProfile` (see [domain-model.md](domain-model.md)); the JSON settings file is written by `adapters/settings/file`. Secret values are never written into profiles — only `secret_ref` (`SecretResolver` reads env/`.env`).

The snippet below is an **excerpt** of `config.example.json` (`engines` and `arbiterProfileId`; the full file also has scalar `dbPath` and `logLevel` with empty/`info` defaults):

```json
{
  "engines": {
    "llm": [
      {
        "id": "openai-main",
        "engine": "openai",
        "type": "llm",
        "endpoint": "https://api.openai.com/v1",
        "model": "<model-name>",
        "secret_ref": "OPENAI_API_KEY",
        "params": {}
      }
    ],
    "stt": [
      {
        "id": "openai-stt",
        "engine": "openai",
        "type": "stt",
        "endpoint": "https://api.openai.com/v1",
        "model": "<stt-model>",
        "secret_ref": "OPENAI_API_KEY",
        "params": {
          "language": ""
        }
      }
    ],
    "tts": [
      {
        "id": "omnivoice-local",
        "engine": "omnivoice",
        "type": "tts",
        "endpoint": "http://127.0.0.1:8080",
        "model": "",
        "secret_ref": "",
        "params": {
          "instructions": "mita",
          "language": "ru",
          "voice": "mita",
          "response_format": "wav"
        }
      },
      {
        "id": "openai-tts",
        "engine": "openai",
        "type": "tts",
        "endpoint": "https://api.openai.com/v1",
        "model": "<tts-model>",
        "secret_ref": "OPENAI_API_KEY",
        "params": {
          "voice": "alloy"
        }
      }
    ]
  },
  "arbiterProfileId": ""
}
```

Rules:
- `id` is unique within `type`; `engine` must be registered by the time of build. Validation at config load — structure and uniqueness; the semantics of `params` are validated by the factory (for it they are `json.RawMessage`).
- `arbiterProfileId` (top-level scalar, optional, default `""` = no arbiter): references an `engines.llm[]` profile `id` used as the optional voice interruption arbiter (System 1 / fast model; [ADR-0007](../decisions/0007-barge-in-arbiter.md)). It is not a separate engine type or registry: the arbiter adapter builds the configured LLM profile through the same LLM registry/factory (`ChatModelFactory.Build(ctx, profileID)`). An unknown non-empty id is a config error at load/startup; empty/absent disables arbitration → any user speech during `speaking` immediately yields. A missing/unusable profile at arbiter call time falls back to immediate yield.
- A secret value is never written into a profile; only `secret_ref`. Secrets are forbidden in logs.
- The `<...>` placeholders in the example (`<model-name>`, `<stt-model>`, `<tts-model>`) are not real values; the user sets the actual models/ports (the repository `config.example.json` uses the same placeholders).
- A profile whose `type` does not match the registry type is rejected at build (`ErrKindMismatch`).
- For `omnivoice`, `model` is not sent in the request: the `tts-server.exe` server is launched with `--model`/`--codec` and fixes the voice on its side; the field remains for uniformity and UI hints. The `endpoint` is the server base URL **without** `/v1` (`http://127.0.0.1:8080`); the adapter appends `/v1/audio/speech`.
- STT/TTS profile `params` in the MVP: `openai` STT — `language` (optional BCP-47; empty = auto/not sent; request `Language` has priority over it, then omitted); `openai` TTS — `voice` (default `alloy`), `instructions` (optional); `omnivoice` — `instructions` (default `mita`), `language` (default `ru`), `response_format` (only `wav`), `voice` (free-form text, default `mita`), plus optional `seed`, `num_step`/`steps`, `guidance_scale`, `t_shift`, `denoise`, `preprocess_prompt`, `chunk_duration`, `chunk_threshold`, `duration`.
- The example `config.example.json` in the repository carries one example profile per STT/TTS engine (with placeholders instead of real models/keys) and an empty `arbiterProfileId`; profiles are edited by the user in the JSON config.

## Optional arbiter profile (LLM)

The voice interruption arbiter is not a new engine type: it is an optional LLM profile configured by the top-level `arbiterProfileId` in `config.json` (see the example above; empty/absent = disabled). The composition root builds `adapters/arbiter/llm` over the existing LLM registry/`ChatModelFactory` and the configured `engines.ProfileID`; it implements `voice/ports.InterruptionArbiter` (`Decide(ctx, ArbiterInput) (ArbiterResult, error)` — [ports.md](ports.md)).

- Model: a fast/cheap LLM profile (System 1); a separate dedicated system prompt is built into the adapter (decide `yield | continue | retort`, keep it short, return strict JSON with `decision`, `emotion`, `style`, `retort?`).
- Request: non-streaming semantics over `ChatModel.Stream` (chunks collected until finish), no tools; one user message with JSON `{"context", "currentReply", "userPhrase"}` (each field truncated to 4000 characters; `voice/app` passes the last 12 messages as `context`, accumulated reply text as `currentReply`, transcript as `userPhrase`); temperature 0.2, top_p 1.0, max tokens 256; the model is built per decision through `ChatModelFactory` and closed afterwards.
- Response: strict JSON `{decision, emotion, style, retort?}` (caps: `emotion` 120, `style` 240, `retort` 400 characters; responses over 8 KiB rejected); `retort` is required for `decision: retort`. Any transport/provider error, timeout (default 1.5 s — both `voice/app` `WithArbiterTimeout` and the adapter `WithTimeout`, the smaller budget wins), invalid JSON or invalid decision falls back to immediate `yield`.
- Semantics of the decisions and the pending queue/directives — [audio-pipeline.md](audio-pipeline.md); decision rationale — [ADR-0007](../decisions/0007-barge-in-arbiter.md).

## Adapters and capabilities

| `EngineID` | Type | Status | Note |
|---|---|---|---|
| `openai` | LLM | selected | OpenAI-compatible Chat Completions, SSE streaming; the base URL is configurable per profile; `tools` (function calling) + streamed `delta.tool_calls` ([ADR-0006](../decisions/0006-app-tools.md)) |
| `openai` | STT | selected | OpenAI-compatible `/audio/transcriptions`; `model` required; language priority request → `params.language` → omitted; optional `prompt`; `response_format=json`; multipart WAV 16 kHz mono; `Transcript.Language=""` |
| `openai` | TTS | selected | OpenAI-compatible `/audio/speech`; `model` required; `response_format: "wav"`; `voice` from request/`params.voice`/default `alloy`; `params.instructions` if set; `speed` ∈ [0.25, 4.0] else `ErrInvalidRequest`; returns an `AudioClip` |
| `omnivoice` | TTS | selected | `omnivoice.cpp` TTS server, `POST {endpoint}/v1/audio/speech` (endpoint without `/v1`); `wav` only in the first slice; free-text `voice`; its own fields and defaults |

`omnivoice` is a **separate adapter** `adapters/tts/omnivoice` (`EngineID("omnivoice")`), not an `openai` profile: it has its own request schema (`instructions`, `seed`, `response_format`, `num_step`, ...), its own defaults (`instructions: "mita"`, `language: "ru"`) and inline sound tags. `omnivoice.cpp` has no STT server — the engine is registered only in the TTS registry.

### Adapter `openai` (LLM) — tool calling

The `openai` LLM adapter supports OpenAI-compatible function calling for app tools ([ADR-0006](../decisions/0006-app-tools.md)):

- When `ChatRequest.Tools` is non-empty, the request carries `tools: [{type: "function", function: {name, description, parameters}}]` and `tool_choice: "auto"`; when empty, no tool fields are sent.
- Streaming `delta.tool_calls[]` (`index`, `id`, `function.name`, `function.arguments` fragments) is mapped to `ChatChunk.ToolCalls []ToolCallDelta` as it arrives; the final chunk carries `FinishReason: "tool_calls"`. `conversation/app` accumulates arguments by index.
- A `RoleTool` message is serialized as `{"role": "tool", "tool_call_id": "...", "content": "..."}`; an assistant message with `ToolCalls` carries `tool_calls` with JSON arguments.
- Providers/endpoints that reject tools surface `ErrUnsupportedCapability`/`ErrInvalidRequest`; the adapter does not silently drop tool definitions. Shared LLM error mapping — [ports.md](ports.md).

### Adapter `openai` (STT/TTS)

The `openai` STT and TTS adapters share one provider but have separate ports (`Transcriber`/`Synthesizer`) and independent profiles (`type: "stt"`/`"tts"`). `Profile.Model` is required for both: an empty `model` → `ErrInvalidRequest` at build/request time. The base endpoint is OpenAI-compatible with `/v1` (for example `https://api.openai.com/v1`); the adapter appends `/audio/transcriptions` or `/audio/speech`.

- **STT** (`adapters/stt/openai`): multipart `POST {endpoint}/audio/transcriptions` with `file` (`audio.wav`, WAV 16 kHz mono), `model`, `response_format=json`; `language` is resolved as request `Language` → `Profile.Params.language` → omitted (the tag is trimmed, reduced to its primary subtag before `-`/`_` and lowercased; empty = auto, field omitted); `prompt` (request `Prompt`) is forwarded only when non-empty after trim. Response JSON `text` is trimmed → `Transcript.Text`; `Transcript.Language` is always `""` (the response has no language). Mapping/contract — [ports.md](ports.md).
- **TTS** (`adapters/tts/openai`): JSON `POST {endpoint}/audio/speech` with `model`, `input`, `response_format: "wav"`, `voice` = request `Voice` → `Profile.Params.voice` → default `"alloy"`; `instructions` from `Profile.Params.instructions` when set; `speed` = request `Speed` when > 0 — outside the range 0.25–4.0 → `ErrInvalidRequest` before the HTTP call (zero = provider default, not sent). Response WAV is decoded into `AudioClip` (mono float32; sample rate from the WAV header).

### Adapter `omnivoice` (TTS)

The contract is fixed against the local `omnivoice-lora` repository (README dated 2026-12-23; the GGUF server `tts-server.exe` from `build/windows-x64/{vulkan,cuda}`), the model — `omnivoice-mita-base-Q8_0.gguf` + the mandatory `omnivoice-mita-tokenizer-F32.gguf`.

- **Starting the server** (outside Lily, manually/by script):
  `tts-server.exe --model models_gguf\omnivoice-mita-base-Q8_0.gguf --codec models_gguf\omnivoice-mita-tokenizer-F32.gguf --host 127.0.0.1 --port 8080`
  (the Vulkan package by default; the CUDA package needs an NVIDIA driver and VC++ Redistributable x64; `--device CPU` if there is no GPU). The server is local, no authorization is needed (`secret_ref` is empty).
- **Endpoint**: the profile `endpoint` is the base URL **without** `/v1` (for example `http://127.0.0.1:8080`); the adapter calls `POST {endpoint}/v1/audio/speech`, `Content-Type: application/json`. The JSON response is not used — the response body contains audio in the chosen `response_format`. In the first slice only `wav` is supported (self-describing header): the `pcm` format is not supported because the raw PCM sample rate is not verified — configuring or requesting `pcm` returns `ErrUnsupportedCapability`. The result is unpacked into an `AudioClip` (mono float32; the rate comes from the WAV header). HTTP/network errors are mapped to port sentinel errors (`ErrProviderUnavailable`, `ErrInvalidRequest`, `ErrUnsupportedCapability`, ...).
- **Request fields:**

  | Field | Required | Meaning / Lily default |
  |---|---|---|
  | `input` | yes | Text to synthesize; inline sound tags may be embedded (see below) |
  | `language` | no | Language; profile default `ru` |
  | `instructions` | no | Voice instruction; profile default `mita` (Mita's LoRA adapter) |
  | `voice` | no | Free-form voice name/text (if set in the profile/request); default `mita` when neither request nor profile sets it |
  | `seed` | no | Generation seed; by default not sent (non-deterministic) |
  | `response_format` | no | `wav` only in the first slice (`pcm` unsupported: `ErrUnsupportedCapability`) |
  | `speed` | no | 0.25–4.0, >1 faster; 0/not set = server default; forwarded from `SynthesizeRequest.Speed` |
  | `duration` | no | Seconds in `(0, 300]` (other values → `ErrInvalidRequest`); exact one-shot output, overrides `speed` |
  | `num_step` / `steps` | no | Number of synthesis steps; `steps` is accepted as an alias, `num_step` wins and `steps` is not sent |
  | `guidance_scale`, `t_shift`, temperatures | no | Sampler |
  | `denoise`, `preprocess_prompt` | no | Prompt processing |
  | `chunk_duration`, `chunk_threshold` | no | Chunking of long text |

  Unknown fields are ignored by the server. Fields not set in `SynthesizeRequest` are taken from `Profile.Params` (json), then from the adapter defaults; the profile defaults: `instructions: "mita"`, `language: "ru"`, `response_format: "wav"`, `voice: "mita"`, `seed` and sampler — not set (server defaults).
- **Sound tags**: 13 inline tags of nonverbal sounds in square brackets, exact lowercase spelling, work in any language, placed at the start of a phrase or at the place of the sound; they are not passed via `instructions`: `[laughter]`, `[sigh]`, `[confirmation-en]`, `[question-en]`, `[question-ah]`, `[question-oh]`, `[question-ei]`, `[question-yi]`, `[surprise-ah]`, `[surprise-oh]`, `[surprise-wa]`, `[surprise-yo]`, `[dissatisfaction-hnn]`. Tags add a vocal sound but do not change the emotion of the whole phrase; there are no `[happy]`/`[angry]` emotions. The adapter passes the text as is (the tags are part of `input`), and publishes this list in `Capabilities.SoundTags` for the UI/hints.
- **Capabilities**: `Streaming: false`, `Languages: ["ru"]` (the tags work in any language, but the LoRA is trained on Mita's Russian corpus), `Voices: []` (not declared: the provider exposes no voice list; `voice` is free-form text, default `mita`), `Formats: ["wav"]`, `SoundTags` — the 13 tags above. `SampleRates` are not declared (the adapter determines the rate from the WAV response and returns `AudioClip.SampleRate`; resampling — `internal/audio`).
- **Adapter boundaries**: request/response DTOs, WAV parsing, mapping of `SynthesizeRequest` (`Text`→`input`, `Language`, `Speed`, `Voice`) to API fields; `Close()` is idempotent (HTTP client without long-lived connections); contract tests — `httptest.NewServer` with recorded WAV fixtures.

## Registration in the composition root

Registration is done explicitly in `internal/bootstrap` after the config is loaded; order: create registries → register adapters → pass factories to app services (active engines are built per turn by profiles).

```go
func registerEngines(llm *engines.Registry[conversationports.ChatModel],
    stt *engines.Registry[voiceports.Transcriber],
    tts *engines.Registry[voiceports.Synthesizer],
) error {
    if err := llm.Register(openai.LLMDescriptor(), openai.NewChatModel); err != nil {
        return err
    }
    if err := stt.Register(openai.STTDescriptor(), openai.NewTranscriber); err != nil {
        return err
    }
    if err := tts.Register(openai.TTSDescriptor(), openai.NewSynthesizer); err != nil {
        return err
    }
    if err := tts.Register(omnivoice.TTSDescriptor(), omnivoice.NewSynthesizer); err != nil {
        return err
    }
    return nil
}
```

Descriptor and factory live in the adapter package (`adapters/llm/openai`, `adapters/stt/openai`, `adapters/tts/openai`, `adapters/tts/omnivoice`); `engines` does not import them. The registry is tested with fake adapters without a network.

## Engine addition checklist

1. Implement the consumer port (`ChatModel`/`Transcriber`/`Synthesizer`) in `adapters/<kind>/<engine>`.
2. Add `Descriptor()` with honest capabilities and a factory `func(ctx, engines.BuildConfig) (Port, error)` with Functional Options for optional dependencies.
3. Map provider errors to port sentinel errors ([ports.md](ports.md)).
4. Register in `registerEngines` (composition root); add an example profile to the documentation/config schema.
5. Contract tests of the adapter on an httptest server ([testing.md](../standards/testing.md)).
6. Verify that `Close()` releases resources and is idempotent.

The pattern decision — [ADR-0003](../decisions/0003-engine-registry.md); app tools — [ADR-0006](../decisions/0006-app-tools.md); barge-in/arbiter — [ADR-0007](../decisions/0007-barge-in-arbiter.md); the `omnivoice` contract — [product-decisions.md](../product-decisions.md) (item 6, refined by item 11); voice STT/TTS parameters and adapter details — [ports.md](ports.md); the future vision engine — [features/vision.md](../features/vision.md).
