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
        "model": "whisper-1",
        "secret_ref": "OPENAI_API_KEY",
        "params": {}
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
        "params": {}
      }
    ]
  }
}
```

Rules:
- `id` is unique within `type`; `engine` must be registered by the time of build. Validation at config load — structure and uniqueness; the semantics of `params` are validated by the factory (for it they are `json.RawMessage`).
- A secret value is never written into a profile; only `secret_ref`. Secrets are forbidden in logs.
- The `<...>` placeholders in the example are not real values; the user sets the actual models/ports.
- A profile whose `type` does not match the registry type is rejected at build (`ErrKindMismatch`).
- For `omnivoice`, `model` is not sent in the request: the `tts-server.exe` server is launched with `--model`/`--codec` and fixes the voice on its side; the field remains for uniformity and UI hints.

## Adapters and capabilities

| `EngineID` | Type | Status | Note |
|---|---|---|---|
| `openai` | LLM | selected | OpenAI-compatible Chat Completions, SSE streaming; the base URL is configurable per profile |
| `openai` | STT | selected | OpenAI-compatible `/audio/transcriptions`, multipart WAV 16 kHz mono |
| `openai` | TTS | selected | OpenAI-compatible `/audio/speech`; the adapter requests PCM/WAV and returns an `AudioClip` |
| `omnivoice` | TTS | selected | `omnivoice.cpp` TTS server, `POST /v1/audio/speech`; a separate adapter (its own set of fields and defaults) |

`omnivoice` is a **separate adapter** `adapters/tts/omnivoice` (`EngineID("omnivoice")`), not an `openai` profile: it has its own request schema (`instructions`, `seed`, `response_format`, `num_step`, ...), its own defaults (`instructions: "mita"`, `language: "ru"`) and inline sound tags. `omnivoice.cpp` has no STT server — the engine is registered only in the TTS registry.

### Adapter `omnivoice` (TTS)

The contract is fixed against the local `omnivoice-lora` repository (README dated 2026-12-23; the GGUF server `tts-server.exe` from `build/windows-x64/{vulkan,cuda}`), the model — `omnivoice-mita-base-Q8_0.gguf` + the mandatory `omnivoice-mita-tokenizer-F32.gguf`.

- **Starting the server** (outside Lily, manually/by script):
  `tts-server.exe --model models_gguf\omnivoice-mita-base-Q8_0.gguf --codec models_gguf\omnivoice-mita-tokenizer-F32.gguf --host 127.0.0.1 --port 8080`
  (the Vulkan package by default; the CUDA package needs an NVIDIA driver and VC++ Redistributable x64; `--device CPU` if there is no GPU). The server is local, no authorization is needed (`secret_ref` is empty).
- **Endpoint**: `POST {endpoint}/v1/audio/speech`, `Content-Type: application/json`; the JSON response is not used — the response body contains audio in the chosen `response_format` (`wav` or `pcm`). The adapter requests `wav` by default (self-describing header) or `pcm` (raw PCM); the result is unpacked into an `AudioClip` (mono float32, the rate comes from the WAV header/response). HTTP/network errors are mapped to port sentinel errors (`ErrProviderUnavailable`, `ErrInvalidRequest`, `ErrUnsupportedCapability`, ...).
- **Request fields:**

  | Field | Required | Meaning / Lily default |
  |---|---|---|
  | `input` | yes | Text to synthesize; inline sound tags may be embedded (see below) |
  | `language` | no | Language; profile default `ru` |
  | `instructions` | no | Voice instruction; profile default `mita` (Mita's LoRA adapter) |
  | `voice` | no | Voice name (if set in the profile/request); otherwise not sent |
  | `seed` | no | Generation seed; by default not sent (non-deterministic) |
  | `response_format` | no | `wav` (Lily default) or `pcm` |
  | `speed` | no | 0.25–4.0, >1 faster; 0/not set = server default; forwarded from `SynthesizeRequest.Speed` |
  | `duration` | no | Seconds, ≤ 300; exact one-shot output, overrides `speed` |
  | `num_step` / `steps` | no | Number of synthesis steps |
  | `guidance_scale`, `t_shift`, temperatures | no | Sampler |
  | `denoise`, `preprocess_prompt` | no | Prompt processing |
  | `chunk_duration`, `chunk_threshold` | no | Chunking of long text |

  Unknown fields are ignored by the server. Fields not set in `SynthesizeRequest` are taken from `Profile.Params` (json), then from the adapter defaults; the profile defaults: `instructions: "mita"`, `language: "ru"`, `response_format: "wav"`, `seed` and sampler — not set (server defaults).
- **Sound tags**: 13 inline tags of nonverbal sounds in square brackets, exact lowercase spelling, work in any language, placed at the start of a phrase or at the place of the sound; they are not passed via `instructions`: `[laughter]`, `[sigh]`, `[confirmation-en]`, `[question-en]`, `[question-ah]`, `[question-oh]`, `[question-ei]`, `[question-yi]`, `[surprise-ah]`, `[surprise-oh]`, `[surprise-wa]`, `[surprise-yo]`, `[dissatisfaction-hnn]`. Tags add a vocal sound but do not change the emotion of the whole phrase; there are no `[happy]`/`[angry]` emotions. The adapter passes the text as is (the tags are part of `input`), and publishes this list in `Capabilities.SoundTags` for the UI/hints.
- **Capabilities**: `Streaming: false`, `Languages: ["ru"]` (the tags work in any language, but the LoRA is trained on Mita's Russian corpus), `Voices: ["mita"]` (corresponds to `instructions: "mita"`; we do not declare an empty voice list), `Formats: ["wav", "pcm"]`, `SoundTags` — the 13 tags above. `SampleRates` are not declared (the adapter determines the rate from the WAV response/PCM contract and returns `AudioClip.SampleRate`; resampling — `internal/audio`).
- **Adapter boundaries**: request/response DTOs, WAV/PCM parsing, mapping of `SynthesizeRequest` (`Text`→`input`, `Language`, `Speed`, `Voice`) to API fields; `Close()` is idempotent (HTTP client without long-lived connections); contract tests — `httptest.NewServer` with recorded WAV/PCM fixtures.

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

The pattern decision — [ADR-0003](../decisions/0003-engine-registry.md); the `omnivoice` contract — [product-decisions.md](../product-decisions.md) (item 6); the future vision engine — [features/vision.md](../features/vision.md).
