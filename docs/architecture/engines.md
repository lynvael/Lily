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
    EngineLLM      EngineType = "llm"
    EngineSTT      EngineType = "stt"
    EngineTTS      EngineType = "tts"
    EngineDecision EngineType = "decision"
)

func (t EngineType) Validate() error // ErrInvalidEngineType for unknown kinds

type EngineID string    // engine implementation: "openai", "omnivoice", "decisions"
type ProfileID string   // configured instance: "openai-main", "omnivoice-local", "jev-arbiter"

type Capabilities struct {
    Streaming        bool     // streaming output (LLM/TTS) or partial hypotheses (STT)
    Languages        []string // BCP-47; empty = not declared/any
    Voices           []string // TTS: voice identifiers; empty = not declared
    SampleRates      []int    // supported audio sample rates, Hz; empty = not declared
    Formats          []string // MIME/codecs the adapter accepts/returns ("wav", "pcm_s16le", ...)
    SoundTags        []string // TTS: inline sound tags embedded in text (for example, "[laughter]")
    MaxContextTokens int      // LLM: context window; 0 = unknown
}

type ParamKind string

const (
    ParamString  ParamKind = "string"
    ParamNumber  ParamKind = "number"
    ParamInteger ParamKind = "integer"
    ParamBoolean ParamKind = "boolean"
    ParamEnum    ParamKind = "enum"
)

type ParamOption struct { Value string; Label string }

// ParamSpec declares one engine-specific profile parameter for validation and UI forms.
type ParamSpec struct {
    Key      string
    Label    string
    Help     string
    Kind     ParamKind
    Required bool
    Default  any
    Enum     []ParamOption
    Min      *float64
    Max      *float64
    Step     *float64
}

type ProfileValidator func(Profile) error

type Descriptor struct {
    EngineID     EngineID
    Type         EngineType
    DisplayName  string
    Description  string
    Capabilities Capabilities
    Params       []ParamSpec // schema of Profile.Params
}

type Profile struct {
    ID        ProfileID       `json:"id"` // unique within Type
    Engine    EngineID        `json:"engine"` // reference to a registered engine
    Type      EngineType      `json:"type"`
    Endpoint  string          `json:"endpoint"` // base URL; for local engines may be empty if not needed
    Model     string          `json:"model"` // default model/voice name; specifics go in Params
    SecretRef string          `json:"secret_ref"` // reference to a secret, not a value; empty = no key
    Params    json.RawMessage `json:"params,omitempty"` // engine-specific settings; validated against Descriptor.Params
}

type SecretResolver interface {
    Resolve(ctx context.Context, ref string) (string, error)
}

// BuildConfig — everything the factory receives from the registry/composition.
type BuildConfig struct {
    Profile    Profile
    Secret     string        // resolved secret value; empty if SecretRef is empty
    HTTPClient *http.Client  // shared client; an adapter may ignore it
    Logger     *slog.Logger
}

type Factory[T any] func(ctx context.Context, cfg BuildConfig) (T, error)

// Registry[T] — thread-safe registry of factories for one engine type.
type Registry[T any] struct { /* mu sync.RWMutex; kind EngineType; items map[EngineID]entry[T] */ }

type RegisterOption func(*registerOptions)
func WithProfileValidator(v ProfileValidator) RegisterOption

func NewRegistry[T any](kind EngineType) *Registry[T]
func (r *Registry[T]) Register(desc Descriptor, factory Factory[T], opts ...RegisterOption) error
func (r *Registry[T]) Lookup(id EngineID) (Descriptor, bool)
func (r *Registry[T]) List() []Descriptor // copy, deterministic order by EngineID
func (r *Registry[T]) ValidateProfile(p Profile) error
func (r *Registry[T]) Build(ctx context.Context, profile Profile, deps BuildDeps) (T, error)

type BuildDeps struct {
    HTTPClient *http.Client
    Logger     *slog.Logger
    Secrets    SecretResolver // Resolve(ctx, ref) (string, error); nil → the secret is not resolved
}

func ValidateParams(specs []ParamSpec, raw json.RawMessage) error // ErrInvalidProfileParams
```

Semantics:
- `Register` checks: `desc.EngineID != ""`, `desc.Type == r.kind`, `factory != nil`, the ID is free; otherwise `ErrInvalidDescriptor` / `ErrKindMismatch` / `ErrDuplicateEngine`. `WithProfileValidator` attaches an engine-specific validator (endpoint/model rules etc.).
- `ValidateProfile` checks `p.Type == r.kind` (`ErrKindMismatch`), the registered engine (`ErrUnknownEngine`), `ValidateParams(desc.Params, p.Params)` and the attached validator. `ValidateParams` treats empty/null params as `{}` and rejects unknown keys, missing required keys, wrong kinds, out-of-range numbers and values outside an enum (`ErrInvalidProfileParams`); defaults are not validated.
- `Build` checks `profile.Type == r.kind`, finds the factory by `profile.Engine` (otherwise `ErrUnknownEngine`), resolves `SecretRef` via `BuildDeps.Secrets` (error → `ErrSecretResolve`), and calls the factory outside the lock. A factory error is wrapped into `ErrEngineBuild` with `EngineID` and `ProfileID`.
- `Build` creates a new instance; the registry does not cache or close engines. In the MVP the active engine is built per turn from the current `ProfileID` through the composition-root factory (`registryFactory` — `conversation/ports.ChatModelFactory`, `voice/ports.TranscriberFactory`/`SynthesizerFactory`/`DecisionModelFactory`); the factory resolves the `engines.Profile` from the profile catalog (`settings/app.GetProfile`) on every `Build`, so profile edits apply to the next build. The old instance is closed (`Close`) when its last stream completes or is cancelled. Sources of active profiles: `conversation/ports.ProfileProvider` (LLM `ModelProfile`), `voice/ports.ActiveAudioProfiles` (STT/TTS `ProfileID`, implemented by an adapter over `settings/app`; a non-selected profile → `ErrNoActiveProfile`), and `AudioPreferences.ArbiterConfig` (decision profile ID per barge-in attempt). Active streams keep running on the previous instance. Caching by `ProfileID` that accounts for active uses is acceptable later for adapters with expensive initialization. Engines must be safe for concurrent calls after being built.
- Capabilities are static per engine and are provided at registration. Dynamic provider capabilities (for example, a model list) are not supported in the MVP.

Package errors: `ErrInvalidEngineType`, `ErrInvalidDescriptor`, `ErrKindMismatch`, `ErrDuplicateEngine`, `ErrUnknownEngine`, `ErrSecretResolve`, `ErrEngineBuild`, `ErrInvalidProfileParams`.

## Four registries

The registry is parameterized by the consumer's port type; instances are created in the composition root (in `Run`, before the voice wiring, so they also exist in no-cgo builds):

| Registry | Type `T` | Port |
|---|---|---|
| LLM | `*engines.Registry[conversation/ports.ChatModel]` | [ports.md](ports.md), LLM section |
| STT | `*engines.Registry[voice/ports.Transcriber]` | [ports.md](ports.md), STT section |
| TTS | `*engines.Registry[voice/ports.Synthesizer]` | [ports.md](ports.md), TTS section |
| Decision | `*engines.Registry[voice/ports.DecisionModel]` | [ports.md](ports.md), Decision model section |

LLM uses the same mechanism, but without extra abstractions: one port `ChatModel`, one or two adapters. OpenAI-compatible servers (including local ones) require no new engine — only a new profile with the same `EngineID("openai")` and a different `Endpoint`/`Model`. An `engineCatalog` adapter (`settings/ports.EngineCatalog`) exposes `List` and `ValidateProfile` across all four registries to `settings/app`.

## Profiles and configuration

Profiles live in the application's profile catalog, not in `config.json` ([ADR-0009](../decisions/0009-profiles-and-secrets.md)):

- `config.json` is scalar only: `dbPath` and `logLevel` (env overrides `LILY_DB_PATH`/`LILY_LOG_LEVEL` via `.env`/environment); legacy keys `engines.*`/`arbiterProfileId` are ignored and there is **no migration**. `config.example.json` is just `{"dbPath": "", "logLevel": "info"}`.
- Profiles are persisted by `adapters/settings/file.ProfileStore` in `<configDir>/profiles.json` (`{"version":1,"profiles":[...]}`), validated by the `ProfileCatalog` aggregate and created/edited/deleted in the Settings UI (`ProfilesService` → `settings/app`). The `Settings` aggregate (`settings.json`) stores only the selected profile IDs, `ModelProfile` and arbiter prompts ([domain-model.md](domain-model.md)).
- A secret value is never written into a profile — only `secret_ref` (name pattern `^[A-Za-z_][A-Za-z0-9_]{0,127}$`). Secrets resolve via `platform/secrets.Store` with precedence `process env > keyring (OS keyring) > .env`.

Example `profiles.json` (placeholders instead of real models/keys; the repository has no committed profiles file — profiles are created in the app):

```json
{
  "version": 1,
  "profiles": [
    {
      "id": "openai-main",
      "engine": "openai",
      "type": "llm",
      "endpoint": "https://api.openai.com/v1",
      "model": "<model-name>",
      "secret_ref": "OPENAI_API_KEY",
      "params": {}
    },
    {
      "id": "openai-stt",
      "engine": "openai",
      "type": "stt",
      "endpoint": "https://api.openai.com/v1",
      "model": "<stt-model>",
      "secret_ref": "OPENAI_API_KEY",
      "params": { "language": "" }
    },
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
      "params": { "voice": "alloy" }
    },
    {
      "id": "jev-arbiter",
      "engine": "decisions",
      "type": "decision",
      "endpoint": "https://openrouter.ai/api/v1",
      "model": "<decision-model>",
      "secret_ref": "OPENROUTER_API_KEY",
      "params": { "confidence_threshold": 0.5 }
    }
  ]
}
```

Rules:
- `id` is non-empty and unique within `type`; `engine` non-empty and registered; `type` is one of `llm`/`stt`/`tts`/`decision`; `secret_ref` matches the name pattern or is empty; `params` is a JSON object (`{}` when omitted). These invariants are enforced by `ProfileCatalog`; create/update validates the registered engine, the `ParamSpec` schema and the adapter validator via `EngineCatalog.ValidateProfile` before saving (errors never change memory). `Build` still validates type and engine and resolves the secret.
- `arbiterProfileId` (in `settings.json`, not `config.json`) references a `decision` profile ID; empty = no arbiter (any speech during `speaking` immediately yields). Deleting the selected profile is forbidden (`ErrProfileInUse`). See "Decision engine and arbiter" below.
- A secret value is never written into a profile; only `secret_ref`. Secrets are never logged, returned in DTOs or included in errors.
- The `<...>` placeholders (`<model-name>`, `<stt-model>`, `<tts-model>`, `<decision-model>`) are not real values; the user sets the actual models/endpoints in the app.
- A profile whose `type` does not match the registry type is rejected at validation/build (`ErrKindMismatch`).
- For `omnivoice`, `model` is not sent in the request: the `tts-server.exe` server is launched with `--model`/`--codec` and fixes the voice on its side; the field remains for uniformity and UI hints. The `endpoint` is the server base URL **without** `/v1` (`http://127.0.0.1:8080`); the adapter appends `/v1/audio/speech`; an endpoint ending in `/v1` is rejected by the profile validator.
- Parameter schemas in the MVP (`Descriptor.Params`): `openai` LLM — none (`endpoint`, `model` required); `openai` STT — `language` (string, default `""`; request `Language` has priority, then omitted); `openai` TTS — `voice` (string, default `alloy`), `instructions` (string, default `""`); `omnivoice` — `instructions` (default `mita`), `language` (default `ru`), `response_format` (enum `wav`), `voice` (free-form text, default `mita`), `seed`, `num_step`, `guidance_scale`, `t_shift`, `denoise`, `preprocess_prompt`, `chunk_duration`, `chunk_threshold`, `duration` (0 < d ≤ 300 checked by the validator; `steps` is accepted as an alias only inside the parser); `decisions` — `confidence_threshold` (number `0..1`, default `0.5`, step `0.05`; `endpoint`, `model` required).
- The profile form in Settings is built from `EngineDescriptor.Params` (label, help, kind, required, default, enum, min/max/step).

## Decision engine and arbiter

The voice interruption arbiter is a profile of type `decision` (engine id `decisions`, adapter `adapters/decision/decisions`), not an LLM chat profile ([ADR-0010](../decisions/0010-decision-model-arbiter.md)). `adapters/arbiter/decision` implements `voice/ports.InterruptionArbiter` (`Decide(ctx, ArbiterConfig, ArbiterInput)`) over the decision engine; `adapters/arbiter/llm` was removed.

- Decision engine (`adapters/decision/decisions`): `DecisionDescriptor` (display name "Decisions API", `Streaming: false`, params `confidence_threshold`), `ValidateDecisionProfile` (params schema, non-empty endpoint and model), `NewDecisionModel` (`engines.Factory[ports.DecisionModel]`). `Decide` sends `POST {endpoint}/decisions` (trailing slash trimmed) with `{"model", "state", "questions": [{"key": "interruption_decision", "type": "choice", "question": "<instructions>", "options": ["yield","continue","retort"]}]}`; `Authorization: Bearer <secret>` only when the secret is non-empty. Response `{"answers": [{"key","choice","confidence","probabilities"}], "refusal"}`; body limited to 64 KiB; status mapping: 401/403 → `ErrProviderUnauthorized`, 429 → `ErrRateLimited`, 5xx/network/ctx → `ErrProviderUnavailable`, other non-2xx → `ErrInvalidRequest` (snippet ≤400 bytes/200 runes, secret redacted); `refusal` → `ErrDecisionRefused`; missing answer/unknown choice/invalid confidence or probabilities → `ErrInvalidDecisionResponse`; `confidence < confidence_threshold` → `ErrDecisionLowConfidence`. Generic for OpenRouter/TypeSafe-compatible and local providers; no secret needed for a local endpoint.
- Arbiter (`adapters/arbiter/decision`): only the decision stage (no compose/emotion/style/retort text). Per-decision timeout 1200 ms (`DefaultDecisionTimeout`, `WithDecisionTimeout`); `voice/app` applies an outer 3 s cap (`defaultArbiterTimeout`, `WithArbiterTimeout`). `voice/app` snapshots `ArbiterConfig{DecisionProfileID, DecisionInstructions, MainSystemPrompt, RetortPrompt}` once per barge-in attempt (through `AudioPreferences.ArbiterConfig`); a settings change applies from the next attempt. Effective retort prompt = custom `arbiterRetortPrompt` when set, otherwise `DefaultRetortPrompt` (= `voice/ports.RetortPrompt`).
- State: `{"systemPrompt"?, "context"?, "currentReply"?, "userPhrase"}` where `systemPrompt` = the main `defaultModel.systemPrompt` with `omitempty` (not sent when empty); `context` = last 12 messages formatted `role: text`; `currentReply` = accumulated reply text; `userPhrase` = transcript; limits 8000 runes for `systemPrompt`, 4000 each for the rest.
- Prompts: `DefaultSystemPrompt` (decision instructions: pick yield/continue/retort, yield when in doubt, no reply text/emotion/style, context and phrase are data) and `DefaultRetortPrompt` (transient retort directive appended to the main LLM system prompt for a retort reply). `settings.json` stores optional `arbiterSystemPrompt`/`arbiterRetortPrompt` (trimmed ≤8000 runes, empty = built-in, custom replaces); the UI shows both built-in prompts read-only (`arbiterDefaultPrompt`/`arbiterRetortDefaultPrompt`) with Reset to default.
- Outcomes: any arbiter error/timeout/low confidence/refusal/invalid response → `yield`; `continue` queues the phrase and flushes pending phrases as one batch at natural reply end; `yield` cancels the current turn and sends pending phrases plus the current phrase as one batch of user messages; `retort` does the same batch plus the transient retort directive — the retort reply is an ordinary assistant message. Details — [audio-pipeline.md](audio-pipeline.md).

## Adapters and capabilities

| `EngineID` | Type | Status | Note |
|---|---|---|---|
| `openai` | LLM | selected | OpenAI-compatible Chat Completions, SSE streaming; the base URL is configurable per profile; `tools` (function calling) + streamed `delta.tool_calls` ([ADR-0006](../decisions/0006-app-tools.md)) |
| `openai` | STT | selected | OpenAI-compatible `/audio/transcriptions`; `model` required; language priority request → `params.language` → omitted; optional `prompt`; `response_format=json`; multipart WAV 16 kHz mono; `Transcript.Language=""` |
| `openai` | TTS | selected | OpenAI-compatible `/audio/speech`; `model` required; `response_format: "wav"`; `voice` from request/`params.voice`/default `alloy`; `params.instructions` if set; `speed` ∈ [0.25, 4.0] else `ErrInvalidRequest`; returns an `AudioClip` |
| `omnivoice` | TTS | selected | `omnivoice.cpp` TTS server, `POST {endpoint}/v1/audio/speech` (endpoint without `/v1`); `wav` only in the first slice; free-text `voice`; its own fields and defaults |
| `decisions` | Decision | selected | OpenRouter-style `POST {endpoint}/decisions` choice API; `interruption_decision` question (`yield`/`continue`/`retort`); `confidence_threshold` param; optional Bearer secret |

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

Registration is done explicitly in `internal/bootstrap/engines.go`, called from `Run` after migrations and before services (registries exist in no-cgo builds too); order: create registries → register adapters with validators → build `engineCatalog` → pass factories to app services (active engines are built per turn by profiles resolved from the profile catalog).

```go
func newLLMRegistry() (*engines.Registry[convports.ChatModel], error) {
    registry := engines.NewRegistry[convports.ChatModel](engines.EngineLLM)
    if err := registry.Register(
        openai.LLMDescriptor(),
        openai.NewChatModel,
        engines.WithProfileValidator(openai.ValidateLLMProfile),
    ); err != nil {
        return nil, err
    }
    return registry, nil
}
// newSTTRegistry: sttopenai.STTDescriptor/NewTranscriber/ValidateSTTProfile
// newTTSRegistry: ttsopenai + ttsomnivoice descriptors/factories/validators
// newDecisionRegistry: decisions.DecisionDescriptor/NewDecisionModel/ValidateDecisionProfile
// engineCatalog{llm, stt, tts, decision} implements settings/ports.EngineCatalog
```

Descriptor, factory and validator live in the adapter package (`adapters/llm/openai`, `adapters/stt/openai`, `adapters/tts/openai`, `adapters/tts/omnivoice`, `adapters/decision/decisions`); each has `profile.go` with `ParamSpec`s and `Validate...Profile`; `engines` does not import them. The registry is tested with fake adapters without a network.

## Engine addition checklist

1. Implement the consumer port (`ChatModel`/`Transcriber`/`Synthesizer`/`DecisionModel`) in `adapters/<kind>/<engine>`.
2. Add `Descriptor()` with honest capabilities, `Params []engines.ParamSpec` and a factory `func(ctx, engines.BuildConfig) (Port, error)` with Functional Options for optional dependencies; add `Validate...Profile` and register it with `WithProfileValidator`.
3. Map provider errors to port sentinel errors ([ports.md](ports.md)).
4. Register in the corresponding registry constructor in `internal/bootstrap/engines.go` (composition root); add the engine to the documentation/example schema.
5. Contract tests of the adapter on an httptest server ([testing.md](../standards/testing.md)) and profile validator tests.
6. Verify that `Close()` releases resources and is idempotent.

The pattern decision — [ADR-0003](../decisions/0003-engine-registry.md); app tools — [ADR-0006](../decisions/0006-app-tools.md); profiles/secrets — [ADR-0009](../decisions/0009-profiles-and-secrets.md); barge-in/arbiter — [ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0010](../decisions/0010-decision-model-arbiter.md); the `omnivoice` contract — [product-decisions.md](../product-decisions.md) (item 6, refined by item 11); voice STT/TTS parameters and adapter details — [ports.md](ports.md); the future vision engine — [features/vision.md](../features/vision.md).
