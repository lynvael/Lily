# Engines: Factory / Registry and profiles

Status: up to date (agreed 2026-12-23; updated 2026-12-24 for streaming TTS, decision context budget, derived secret references, two-state boolean params, shared provider HTTP helpers and timeout/stream-idle defaults, the `openai` LLM `context_window` param, sound tags hidden only in the chat display, optional profile price params and the `engines.Pricing` value type; updated 2026-12-25 for `logLevel` semantics — one shared recording level for stderr and the JSON Lines log file, editable in the Journal)
Date: 2026-12-25

STT, TTS (and LLM) engines are plugged in through a generic factory registry. A new provider = a new adapter + one registration line in the composition root; the registry and the domain do not change. Registration is explicit only, no `init()` magic.

## Package `internal/engines`

The package contains only types and a generic registry; it does not import contexts or adapters. It also owns the derived secret-reference naming policy (`Profile.SecretRef()`/`SecretRefFor` → `LILY_<TYPE>_<ID>`), the `SecretResolver` port resolved by `Registry.Build` (accepted policy, [ADR-0009](../decisions/0009-profiles-and-secrets.md), resolver wired in `bootstrap`), and — since [ADR-0016](../decisions/0016-dialogue-statistics.md) — the optional USD pricing value type and price-param schema helpers (`pricing.go`), shared with the `usage` context as `usage/domain.Pricing`.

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
    Formats          []string // MIME/codecs the adapter accepts/returns ("pcm", "wav", ...)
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
    ID       ProfileID       `json:"id"` // unique within Type
    Engine   EngineID        `json:"engine"` // reference to a registered engine
    Type     EngineType      `json:"type"`
    Endpoint string          `json:"endpoint"` // base URL; for local engines may be empty if not needed
    Model    string          `json:"model"` // default model/voice name; specifics go in Params
    Params   json.RawMessage `json:"params,omitempty"` // engine-specific settings; validated against Descriptor.Params
}

// SecretRef returns the derived secret reference for the profile.
func (p Profile) SecretRef() string { return SecretRefFor(p.Type, p.ID) }

// SecretRefFor derives a secret reference from the profile kind and id:
// LILY_<TYPE>_<ID>, uppercased with '-' replaced by '_'.
func SecretRefFor(kind EngineType, id ProfileID) string

type SecretResolver interface {
    Resolve(ctx context.Context, ref string) (string, error)
}

// BuildConfig — everything the factory receives from the registry/composition.
type BuildConfig struct {
    Profile    Profile
    Secret     string        // resolved secret value; empty when the derived secret is missing or no resolver is configured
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

### Pricing value type and price params (`pricing.go`)

```go
const (
    PriceInputPerMTokKey       = "price_input_per_mtok"
    PriceOutputPerMTokKey      = "price_output_per_mtok"
    PriceCachedInputPerMTokKey = "price_cached_input_per_mtok"
    PriceCacheWritePerMTokKey  = "price_cache_write_per_mtok"
    PricePerMinuteKey          = "price_per_minute"
    PricePerMCharKey           = "price_per_mchar"
)

// Pricing is the optional USD price snapshot configured on an engine profile.
// A nil field means "not set" (unpriced), while a pointer to 0 means free.
type Pricing struct {
    InputPerMTok       *float64 `json:"price_input_per_mtok,omitempty"`
    OutputPerMTok      *float64 `json:"price_output_per_mtok,omitempty"`
    CachedInputPerMTok *float64 `json:"price_cached_input_per_mtok,omitempty"`
    CacheWritePerMTok  *float64 `json:"price_cache_write_per_mtok,omitempty"`
    PerMinute          *float64 `json:"price_per_minute,omitempty"`
    PerMChar           *float64 `json:"price_per_mchar,omitempty"`
}
func (p Pricing) IsEmpty() bool
func (p Pricing) Clone() Pricing

func TokenPriceSpecs() []ParamSpec        // input/output, USD per 1M tokens (llm, decision)
func CachedTokenPriceSpecs() []ParamSpec // cached input/cache write, USD per 1M tokens (llm only)
func AudioPriceSpecs() []ParamSpec       // per audio minute (stt)
func TextPriceSpecs() []ParamSpec        // per 1M input characters (tts)
func ParsePricing(raw json.RawMessage) (Pricing, error) // ErrInvalidProfileParams on malformed/negative/non-finite
```

- All price params are optional `number` specs with `Min: 0` (not required, no default): empty/absent → unpriced (cost unknown, never `$0`); explicit `0` → free (a real priced estimate, e.g. local `omnivoice` / local LLM). All prices are **USD** (single currency for Overall sums; a currency label/display change is P2 only, [ADR-0016](../decisions/0016-dialogue-statistics.md)).
- `ParsePricing` ignores unknown params (adapters' existing param structs ignore the price keys), treats absent/`null`/empty params as an empty `Pricing`, requires a JSON object otherwise, and rejects negative, NaN or infinite values (`ErrInvalidProfileParams`), so `ValidateParams` and `ProfileForm` validate the same rules automatically. Old profiles without price keys stay valid.
- Params per engine type (appended by each descriptor's `Params`): `openai` LLM — `TokenPriceSpecs()` + `CachedTokenPriceSpecs()` (`price_cached_input_per_mtok`, `price_cache_write_per_mtok` help "Optional; empty = same as input price."); `decisions` — `TokenPriceSpecs()` only (no cached/cache-write params); `openai` STT — `AudioPriceSpecs()` (`price_per_minute`, "Price (USD / audio minute)"); `openai` and `omnivoice` TTS — `TextPriceSpecs()` (`price_per_mchar`, "Price (USD / 1M input characters)"). Cost math and snapshot semantics live in `usage/domain` ([domain-model.md](domain-model.md)); the bootstrap usage adapter resolves the snapshot at record time via `engines.ParsePricing`.

Semantics:
- `Register` checks: `desc.EngineID != ""`, `desc.Type == r.kind`, `factory != nil`, the ID is free; otherwise `ErrInvalidDescriptor` / `ErrKindMismatch` / `ErrDuplicateEngine`. `WithProfileValidator` attaches an engine-specific validator (endpoint/model rules etc.).
- `ValidateProfile` checks `p.Type == r.kind` (`ErrKindMismatch`), the registered engine (`ErrUnknownEngine`), `ValidateParams(desc.Params, p.Params)` and the attached validator. `ValidateParams` treats empty/null params as `{}` and rejects unknown keys, missing required keys, wrong kinds, out-of-range numbers (including non-finite values for `number`/`integer`) and values outside an enum (`ErrInvalidProfileParams`); defaults are not validated. `ParamBoolean` is a two-state value: a JSON boolean only (`unset = false`; there is no tri-state/pointer and no "server default" for booleans). A missing boolean key and an explicit `false` mean the same thing; adapters that send boolean request fields send them explicitly as `false`/`true` (for example, `omnivoice` `denoise`/`preprocess_prompt`).
- `Build` checks `profile.Type == r.kind`, finds the factory by `profile.Engine` (otherwise `ErrUnknownEngine`), resolves the derived reference `profile.SecretRef()` through `BuildDeps.Secrets`, and calls the factory outside the lock. A nil resolver or a missing secret (`ErrSecretNotFound`) yields an empty `BuildConfig.Secret` (no `Authorization` header: local/keyless engines work, remote endpoints fail authentication at the provider); any other resolver error wraps `ErrSecretResolve`. A factory error is wrapped into `ErrEngineBuild` with `EngineID` and `ProfileID`.
- `Build` creates a new instance; the registry does not cache or close engines. In the MVP the active engine is built per turn from the current `ProfileID` through the composition-root factory (`registryFactory` — `conversation/ports.ChatModelFactory`, `voice/ports.TranscriberFactory`/`SynthesizerFactory`/`DecisionModelFactory`); the factory resolves the `engines.Profile` from the profile catalog (`settings/app.GetProfile`) on every `Build`, so profile edits apply to the next build. The old instance is closed (`Close`) when its last stream completes or is cancelled. Sources of active profiles: `conversation/ports.ProfileProvider` (LLM `ModelProfile`), `voice/ports.ActiveAudioProfiles` (STT/TTS `ProfileID`, implemented by an adapter over `settings/app`; a non-selected profile → `ErrNoActiveProfile`), and `AudioPreferences.ArbiterConfig` (decision profile ID per barge-in attempt). Active streams keep running on the previous instance. Caching by `ProfileID` that accounts for active uses is acceptable later for adapters with expensive initialization. Engines must be safe for concurrent calls after being built.
- Capabilities are static per engine and are provided at registration. Dynamic provider capabilities (for example, a model list) are not supported in the MVP. The `ui` profile service mirrors each `Descriptor.Capabilities` into the `EngineDescriptor.capabilities` DTO (`streaming`, `languages`, `voices`, `sampleRates`, `formats`, `soundTags`, `maxContextTokens`); slice fields are always emitted as JSON arrays (`[]`, never `null`), so `SoundTags` are surfaced to the UI through the DTO rather than only in adapter hints. The frontend uses `soundTags` only for the chat display filter (`features/chat/soundTags.ts`: known TTS tags are hidden in assistant bubbles, stored text/history/TTS input stay verbatim; product decision 28). The registry exposes descriptors through `List` (sorted by `EngineID`); there is no per-ID `Lookup` method on `Registry` anymore.

Package errors: `ErrInvalidEngineType`, `ErrInvalidDescriptor`, `ErrKindMismatch`, `ErrDuplicateEngine`, `ErrUnknownEngine`, `ErrSecretNotFound`, `ErrSecretResolve`, `ErrEngineBuild`, `ErrInvalidProfileParams`.

## Four registries

The registry is parameterized by the consumer's port type; instances are created in the composition root (in `Run`, before the voice wiring, so they also exist in `!cgo` stub compilations; CI builds CGO-only):

| Registry | Type `T` | Port |
|---|---|---|
| LLM | `*engines.Registry[conversation/ports.ChatModel]` | [ports.md](ports.md), LLM section |
| STT | `*engines.Registry[voice/ports.Transcriber]` | [ports.md](ports.md), STT section |
| TTS | `*engines.Registry[voice/ports.Synthesizer]` | [ports.md](ports.md), TTS section |
| Decision | `*engines.Registry[voice/ports.DecisionModel]` | [ports.md](ports.md), Decision model section |

LLM uses the same mechanism, but without extra abstractions: one port `ChatModel`, one or two adapters. OpenAI-compatible servers (including local ones) require no new engine — only a new profile with the same `EngineID("openai")` and a different `Endpoint`/`Model`. An `engineCatalog` adapter (`settings/ports.EngineCatalog`) exposes `List` and `ValidateProfile` across all four registries to `settings/app`.

## Profiles and configuration

Profiles live in the application's profile catalog, not in `config.json` ([ADR-0009](../decisions/0009-profiles-and-secrets.md)):

- `config.json` is scalar only: `dbPath` and `logLevel` (env overrides `LILY_DB_PATH`/`LILY_LOG_LEVEL` via `.env`/environment; precedence config JSON < `.env` < process environment). Legacy keys `engines.*`/`arbiterProfileId` are ignored and there is **no migration**. `config.example.json` is just `{"dbPath": "", "logLevel": "debug"}` (the fresh-install default is `debug`). `logLevel` is one shared recording level for **both** sinks: stderr (text) and the JSON Lines log file `<configDir>/lily.log` (25 MiB cap, one `.1` backup, path fixed — no new config keys or env vars). It is changed live from the Journal window (`JournalService.SetRecordingLevel` → `config.WriteLogLevel` + shared `logging.Level`; `.env`/process-env `LILY_LOG_LEVEL` locks the control). Profiles/secrets are not `logLevel`: engine profiles still live in `profiles.json` ([ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md)).
- Profiles are persisted by `adapters/settings/file.ProfileStore` in `<configDir>/profiles.json` (`{"version":1,"profiles":[...]}`), validated by the `ProfileCatalog` aggregate and created/edited/deleted in the Settings UI (`ProfilesService` → `settings/app`). The `Settings` aggregate (`settings.json`) stores only the selected profile IDs, `ModelProfile` and arbiter prompts ([domain-model.md](domain-model.md)).
- Secret references are **derived** from the profile type and id: `Profile.SecretRef()` = `SecretRefFor(Type, ID)` = `LILY_<TYPE>_<ID>` (type uppercased: `LLM`/`STT`/`TTS`/`DECISION`; id uppercased with `-` → `_`). Examples: `llm/openai-main` → `LILY_LLM_OPENAI_MAIN`, `stt/openai-stt` → `LILY_STT_OPENAI_STT`, `tts/openai-tts` → `LILY_TTS_OPENAI_TTS`, `tts/omnivoice-local` → `LILY_TTS_OMNIVOICE_LOCAL`, `decision/jev-arbiter` → `LILY_DECISION_JEV_ARBITER`. Profiles have no `secret_ref` field; `profiles.json` never writes one. Older files containing `secret_ref` still load (unknown field ignored) and the next save drops it — no migration. `ProfileCatalog` rejects derived-reference collisions (`foo-bar` vs `foo_bar`, case variants) with `ErrInvalidProfile`. A secret value is never written into a profile. Secrets resolve via `platform/secrets.Store` with precedence `process env > keyring (OS keyring) > .env`; a missing derived secret is not an error at build — the adapter receives an empty `Secret` and sends no `Authorization` header (old generic names such as `OPENAI_API_KEY`/`OPENROUTER_API_KEY` and old keyring entries are not used or migrated; users re-enter keys per profile or set the derived env/`.env` name).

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
      "params": { "context_window": 16384 }
    },
    {
      "id": "openai-stt",
      "engine": "openai",
      "type": "stt",
      "endpoint": "https://api.openai.com/v1",
      "model": "<stt-model>",
      "params": { "language": "" }
    },
    {
      "id": "omnivoice-local",
      "engine": "omnivoice",
      "type": "tts",
      "endpoint": "http://127.0.0.1:8080",
      "model": "",
      "params": {
        "instructions": "mita",
        "language": "ru",
        "response_format": "pcm"
      }
    },
    {
      "id": "openai-tts",
      "engine": "openai",
      "type": "tts",
      "endpoint": "https://api.openai.com/v1",
      "model": "<tts-model>",
      "params": { "voice": "alloy" }
    },
    {
      "id": "jev-arbiter",
      "engine": "decisions",
      "type": "decision",
      "endpoint": "https://openrouter.ai/api/v1",
      "model": "<decision-model>",
      "params": { "confidence_threshold": 0.5, "context_window": 16384 }
    }
  ]
}
```

Rules:
- `id` matches `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$` and is unique within `type`; `engine` non-empty and registered; `type` is one of `llm`/`stt`/`tts`/`decision`; `params` is a JSON object (`{}` when omitted). Profiles have no `secret_ref`: the reference is derived from `type`/`id` (`LILY_<TYPE>_<ID>`). These invariants are enforced by `ProfileCatalog`; `ProfileCatalog` also rejects derived-reference collisions across the catalog (`foo-bar` vs `foo_bar`, case variants) with `ErrInvalidProfile`. Create/update validates the registered engine, the `ParamSpec` schema and the adapter validator via `EngineCatalog.ValidateProfile` before saving (errors never change memory). `Build` still validates type and engine and resolves the derived secret.
- `arbiterProfileId` (in `settings.json`, not `config.json`) references a `decision` profile ID; empty = no arbiter (any speech during `speaking` immediately yields). Deleting the selected profile is forbidden (`ErrProfileInUse`). See "Decision engine and arbiter" below.
- A secret value is never written into a profile (the derived reference is not persisted either). Secrets are never logged, returned in DTOs or included in errors. The `ProfilesService` DTO `EngineProfile` exposes the derived `secretRef` read-only; `ProfileInput` (create/update) has no secret reference, and the profile form shows the derived key name read-only with a write-only key section per profile.
- A missing derived secret is allowed: `Registry.Build` receives `ErrSecretNotFound` as an empty `Secret`/no `Authorization` header (local/keyless engines work; remote endpoints fail auth at the provider); other resolver errors wrap `ErrSecretResolve`. Old `profiles.json` files with `secret_ref` load (field ignored) and save without it; old keys under generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) and old keyring entries are not migrated or read for profiles.
- The `<...>` placeholders (`<model-name>`, `<stt-model>`, `<tts-model>`, `<decision-model>`) are not real values; the user sets the actual models/endpoints in the app.
- A profile whose `type` does not match the registry type is rejected at validation/build (`ErrKindMismatch`).
- For `omnivoice`, `model` is not sent in the request: the `tts-server.exe` server is launched with `--model`/`--codec`; the voice is selected through `instructions` (default `mita`) or a server-registered cloned voice name in `voice`. The `model` field remains for uniformity and UI hints. The `endpoint` is the server base URL **without** `/v1` (`http://127.0.0.1:8080`); the adapter appends `/v1/audio/speech`; an endpoint ending in `/v1` is rejected by the profile validator.
- Parameter schemas in the MVP (`Descriptor.Params`): `openai` LLM — `context_window` (integer, range `1024..1 048 576`, step `1024`, schema `Default: 16384`, help "Model context window in tokens; the conversation history is trimmed to fit (leave empty for no trimming)."; the default is only the profile-form prefill — a profile whose params lack the key means no trimming; `endpoint`, `model` required) plus the price params (`TokenPriceSpecs` + `CachedTokenPriceSpecs`); `openai` STT — `language` (string, default `""`; request `Language` has priority, then omitted) plus `AudioPriceSpecs`; `openai` TTS — `voice` (string, default `alloy`), `instructions` (string, default `""`) plus `TextPriceSpecs`; `omnivoice` — `instructions` (string, default `mita`), `language` (string, default `ru`), `response_format` (enum `pcm`|`wav`, default `pcm`; help "PCM streams audio while it is generated, WAV returns a one-shot file; fork default is pcm"), `voice` (string, default `""`; server-registered cloned voice name; empty uses the server default and voice design through `instructions`, request `Voice` → profile `params.voice` → omitted), `speed` (number `0.25..4.0`, step `0.05`, optional, no default → server default; request `SynthesizeRequest.Speed > 0` wins over the profile; `duration` overrides speed on the server), `seed`, `num_step`, `guidance_scale`, `t_shift`, `denoise` (boolean, default `false`; plain two-state bool, unset = `false`, no tri-state), `preprocess_prompt` (boolean, default `false`; same two-state rule), `chunk_duration`, `chunk_threshold`, `duration` (0 < d ≤ 300 checked by the validator; `steps` is accepted as an alias only inside the parser) plus `TextPriceSpecs`; `decisions` — `confidence_threshold` (number `0..1`, default `0.5`, step `0.05`), `context_window` (integer `1024..131072`, default `16384`, step `1024`, help "Decision model context window in tokens; the arbiter trims its state to fit (default 16384)."; `endpoint`, `model` required) plus `TokenPriceSpecs` (input/output only). All price params are optional numbers, min 0, no default — see "Pricing value type and price params".
- The profile form in Settings is built from `EngineDescriptor.Params` (label, help, kind, required, default, enum, min/max/step); for a new profile `ProfileForm` prefills fields from the schema (`defaultsDraft`), while editing an existing profile keeps an absent stored numeric/integer value empty (`absentDraftValue`). `buildProfileParams` omits an empty number/integer field from the saved params, so clearing `context_window` saves a profile without the key ("no trimming") — the schema default `16384` is only a new-profile prefill; an empty enum keeps the schema default when one exists (or is omitted when it has none), and strings/booleans are always written (see [ADR-0014](../decisions/0014-llm-context-budget.md)).

## Decision engine and arbiter

The voice interruption arbiter is a profile of type `decision` (engine id `decisions`, adapter `adapters/decision/decisions`), not an LLM chat profile ([ADR-0010](../decisions/0010-decision-model-arbiter.md)). `adapters/arbiter/decision` implements `voice/ports.InterruptionArbiter` (`Decide(ctx, ArbiterConfig, ArbiterInput)`) over the decision engine; `adapters/arbiter/llm` was removed.

- Decision engine (`adapters/decision/decisions`): `DecisionDescriptor` (display name "Decisions API", description "Decision model over a TypeSafe Jev /decisions choice API", `Streaming: false`, params `confidence_threshold` and `context_window` plus `TokenPriceSpecs`), `ValidateDecisionProfile` (params schema, non-empty endpoint and model), `NewDecisionModel` (`engines.Factory[ports.DecisionModel]`). The model implements the explicit optional `voice/ports.ContextWindowReporter` extension (`ContextWindowTokens() int`, compile-time asserted) returning the configured `context_window` (default 16384). `Decide` sends the TypeSafe Jev `POST {endpoint}/decisions` request (trailing slash trimmed): `{"model", "state", "questions": {"interruption_decision": {"type": "choice", "instructions": "<instructions>", "criteria": {"yield": null, "continue": null, "retort": null}}}}` — `questions` is an object keyed by question name and a question carries only `type`, `instructions` and `criteria` (no `key`/`question`/`options`; extra fields are a provider 400). A choice `criteria` object maps each option key to a description string or `null` (null is allowed when the option is self-explanatory); the provider accepts 2..255 option keys and the adapter validates at least two distinct non-empty options locally. `Authorization: Bearer <secret>` only when the secret is non-empty. Response `{"answers": {"interruption_decision": {"type": "choice", "choice": "yield", "confidence": 0.9, "probabilities": {"yield": 0.9}}}, "usage"?: {"input_tokens": N, "output_tokens": M}, "refusal"?, "id", "model", "provider"}`: `answers` is an object keyed by question name (the legacy array shape, empty `answers` or null `answers` are rejected with `ErrInvalidDecisionResponse`). An optional `usage` object is parsed before semantic validation and returned in `DecisionResult.Usage` even on refusal/low-confidence/invalid-answer errors (`nil` when missing, malformed, empty or all-null); Jev `input_tokens`/`output_tokens` map to prompt/completion and `TotalTokens = prompt + completion`, and OpenAI/Anthropic/DeepSeek shapes are normalized as well. The documented Jev success response has no `refusal` field; a non-empty `refusal` is still treated as `ErrDecisionRefused` when present. Body limited to 64 KiB; status mapping: 401/403 → `ErrProviderUnauthorized`, 429 → `ErrRateLimited`, 5xx/network/ctx → `ErrProviderUnavailable`, other non-2xx → `ErrInvalidRequest` (error snippet read up to 4096 bytes, trimmed/redacted and capped at 400 runes via `internal/platform/httpx`, with the secret redacted before and after truncation); `refusal` → `ErrDecisionRefused`; missing answer/unknown choice/invalid confidence or probabilities → `ErrInvalidDecisionResponse`; `confidence < confidence_threshold` → `ErrDecisionLowConfidence`. TypeSafe Jev providers (via RouterAI or compatible providers) and local providers; no secret needed for a local endpoint.
- Arbiter (`adapters/arbiter/decision`): only the decision stage (no compose/emotion/style/retort text). Per-decision timeout 1200 ms (`DefaultDecisionTimeout`, `WithDecisionTimeout`); `voice/app` applies an outer 3 s cap (`defaultArbiterTimeout`, `WithArbiterTimeout`). `voice/app` snapshots `ArbiterConfig{DecisionProfileID, DecisionInstructions, MainSystemPrompt, RetortPrompt}` once per barge-in attempt (through `AudioPreferences.ArbiterConfig`); a settings change applies from the next attempt. Effective retort prompt = custom `arbiterRetortPrompt` when set, otherwise `DefaultRetortPrompt` (= `voice/ports.RetortPrompt`).
- State: `{"systemPrompt"?, "context"?, "currentReply"?, "userPhrase"}` where `systemPrompt` = the main `defaultModel.systemPrompt` with `omitempty` (not sent when empty); `context` = last 12 messages formatted `role: text`; `currentReply` = accumulated reply text; `userPhrase` = transcript. The state is trimmed to the decision model's context window by the arbiter budget ([ADR-0012](../decisions/0012-decision-context-budget.md)): token estimate `ceil(runes/2)`, reserves 256 output + 128 request tokens, `usableTokens = window − 256 − 128 − estimate(instructions)`, shares `systemPrompt 15%`, `context 35%`, `currentReply 25%`, `userPhrase 25%`, leftover water-fill `userPhrase → currentReply → context → systemPrompt`; `userPhrase`/`systemPrompt` keep head, `currentReply`/`context` keep tail (context drops whole oldest lines, rune-tail of the newest line if it alone exceeds the budget); instructions that do not fit give `ErrInvalidConfig` → `voice/app` warns and falls back to `yield`. Models that do not report a context window via `voice/ports.ContextWindowReporter` (or report `<= 0`) fall back to 16384 tokens.
- Prompts: `DefaultSystemPrompt` (decision instructions: pick yield/continue/retort, yield when in doubt, no reply text/emotion/style, context and phrase are data) and `DefaultRetortPrompt` (transient retort directive appended to the main LLM system prompt for a retort reply). `settings.json` stores optional `arbiterSystemPrompt`/`arbiterRetortPrompt` (trimmed ≤8000 runes, empty = built-in, custom replaces); the UI shows both built-in prompts read-only (`arbiterDefaultPrompt`/`arbiterRetortDefaultPrompt`) with Reset to default.
- Outcomes: any arbiter error/timeout/low confidence/refusal/invalid response → `yield`; `continue` queues the phrase and flushes pending phrases as one batch at natural reply end; `yield` cancels the current turn and sends pending phrases plus the current phrase as one batch of user messages; `retort` does the same batch plus the transient retort directive — the retort reply is an ordinary assistant message. Details — [audio-pipeline.md](audio-pipeline.md).

## Adapters and capabilities

| `EngineID` | Type | Status | Note |
|---|---|---|---|
| `openai` | LLM | selected | OpenAI-compatible Chat Completions, SSE streaming; the base URL is configurable per profile; `tools` (function calling) + streamed `delta.tool_calls` ([ADR-0006](../decisions/0006-app-tools.md)); optional `context_window` param reported via `conversation/ports.ContextWindowReporter` (0 = unset = no trimming; never sent in the request body; [ADR-0014](../decisions/0014-llm-context-budget.md)); requests `stream_options.include_usage` with one fallback retry when rejected, parses OpenAI/Anthropic/DeepSeek usage details and exposes `ModelName()` via `conversation/ports.ModelReporter`; optional price params |
| `openai` | STT | selected | OpenAI-compatible `/audio/transcriptions`; `model` required; language priority request → `params.language` → omitted; optional `prompt`; `response_format=json`; multipart WAV 16 kHz mono; `Transcript.Language=""` |
| `openai` | TTS | selected | OpenAI-compatible `/audio/speech`; `model` required; `response_format: "wav"`; `voice` from request/`params.voice`/default `alloy`; `params.instructions` if set; `speed` ∈ [0.25, 4.0] else `ErrInvalidRequest`; returns an `AudioClip` |
| `omnivoice` | TTS | selected | `omnivoice.cpp` TTS server, `POST {endpoint}/v1/audio/speech` (endpoint without `/v1`); `pcm` default (streaming s16le 24 kHz) or one-shot `wav`; optional `speed`; optional `voice` (server-registered cloned voice name; empty by default, omitted); its own fields and defaults; implements `StreamingSynthesizer` |
| `decisions` | Decision | selected | TypeSafe Jev `POST {endpoint}/decisions` choice API (object-keyed `questions` with `type`/`instructions`/`criteria`, object-keyed `answers`); `interruption_decision` question (`yield`/`continue`/`retort`, criteria descriptions `null`); Jev `usage` input/output tokens parsed; `confidence_threshold` and `context_window` params; optional Bearer secret |

`omnivoice` is a **separate adapter** `adapters/tts/omnivoice` (`EngineID("omnivoice")`), not an `openai` profile: it has its own request schema (`instructions`, `seed`, `response_format`, `speed`, `num_step`, ...), its own defaults (`instructions: "mita"`, `language: "ru"`, `response_format: "pcm"`) and inline sound tags. `omnivoice.cpp` has no STT server — the engine is registered only in the TTS registry.

### Provider HTTP helper, transport defaults and error mapping

All five HTTP provider adapters (`openai` LLM/STT/TTS, `omnivoice` TTS, `decisions` DecisionModel) share `internal/platform/httpx` (generic, no contexts/ports imports):

- `SafeSnippet(raw, secret)` trims, redacts the secret, caps at `MaxSnippetRunes` (400 runes) and redacts again after truncation; `ErrorSnippet(resp, secret)` reads at most `MaxErrorSnippetBytes` (4096 bytes) from the error body, closes it and returns `SafeSnippet`. Secrets never leak through a truncated snippet.
- `ClientWithTimeout` clones a client with `Timeout` set while preserving `Transport`/`CheckRedirect`/`Jar` (non-positive leaves the client's own timeout untouched; never mutates the supplied client); `OrDefaultClient`/`OrDefaultLogger` supply defaults; `RequestError` maps transport failures to `ErrProviderUnavailable`, with context cancellation/`ctx.Err()` taking precedence.
- **Shared client/transport defaults.** `NewClient()` returns `*http.Client` with `Timeout=0` and a transport from `NewTransport()`; `NewTransport()` clones `http.DefaultTransport` (preserving `Proxy`) with `DefaultDialTimeout=10s`, `DefaultKeepAlive=30s`, `DefaultTLSHandshakeTimeout=10s`, `DefaultResponseHeaderTimeout=60s`, `DefaultIdleConnTimeout=90s`. Bootstrap sets `BuildDeps.HTTPClient = httpx.NewClient()`, shared by all provider adapters (including `decisions`, whose calls remain bounded by the caller context — 1200 ms decision timeout inside the 3 s arbiter cap). `DefaultRequestTimeout=180s` is the one-shot request default; `DefaultStreamIdleTimeout=60s` is the streamed-body idle default.
- **Stream idle timeout.** `IdleTimeoutReader` wraps a streamed body and arms a fresh timer per `Read`; progress resets the idle window, `Close` stops the timer/closes the body and is idempotent, and concurrent `Read`/`Close` are safe. An idle expiry cancels the request and returns an error wrapping `ErrIdleTimeout` (`httpx: idle timeout`); parent context cancellation takes precedence. A non-positive timeout disables the timer; after `Close`, `Read` returns `io.ErrClosedPipe`.
- **Per-adapter timeout semantics.**
  - `openai` LLM: no whole-request `Timeout` by default; positive `WithTimeout(d)` opts into a whole-request/stream cap (`0` disables). SSE reads use `WithStreamIdleTimeout(d)` (default 60 s; non-positive disables); each chunk resets the idle timer, idle expiry cancels the request and returns an error wrapping `ErrProviderUnavailable` and `httpx.ErrIdleTimeout`; parent cancellation keeps precedence; `Close` cancels the stream request and body.
  - `openai` STT and TTS (one-shot): whole-request timeout default 180 s (`httpx.DefaultRequestTimeout`); `WithTimeout(d)` overrides for positive `d`, `WithTimeout(0)` disables the adapter default (a caller-supplied client's own `Timeout` is not mutated). A positive timeout clones a supplied `http.Client` preserving its transport/redirect/jar.
  - `omnivoice`: one-shot `Synthesize` (including the WAV fallback from `SynthesizeStream`) defaults to 180 s (`WithTimeout(0)` disables); streaming PCM uses a separate `streamClient` with no default whole-body cap — a caller-supplied `http.Client` with its own `Timeout>0` is inherited by `streamClient`, and an explicit positive `WithTimeout(d)` caps the whole streamed body too. `WithStreamIdleTimeout(d)` bounds the gap between streaming PCM reads (default 60 s; non-positive disables); active chunks reset the timer, idle expiry returns `ErrProviderUnavailable` wrapping `httpx.ErrIdleTimeout`, and context/`Close` abort the request and unblock `Recv`.
  - `decisions`: unchanged request behavior on the shared transport; bounded by caller context (decision stage 1200 ms, outer arbiter cap 3 s).
- Response body caps are explicit: `openai` STT 1 MiB, `openai` TTS and `omnivoice` 64 MiB, `decisions` 64 KiB (each returns a typed error mentioning the limit). Streaming PCM has no total-size cap by default; it is bounded by cancellation, the 60 s stream idle timeout that resets on progress, and an optional explicit positive `WithTimeout` that caps the whole streamed body.
- `GenerationParams` rejects NaN/Inf for its float fields; the LLM adapter `New` wraps validation errors as `ports.ErrInvalidRequest`. `internal/platform/secrets` does not import `engines`; bootstrap adapters (`engineSecretResolver`, `secretStoreAdapter`) wire it to `engines.SecretResolver` and `settings/ports.SecretStore`.

### Adapter `openai` (LLM) — tool calling, context window

The `openai` LLM adapter supports OpenAI-compatible function calling for app tools ([ADR-0006](../decisions/0006-app-tools.md)):

- **Context window**: `LLMDescriptor().Params` declares `context_window` (see the params rule above; schema `Default: 16384` is only the form prefill). `NewChatModel` parses it from `BuildConfig.Profile.Params` (`parseContextWindow`): the key absent or `null` → `0`; malformed params JSON or a non-integer value → error wrapping `conversation/ports.ErrInvalidRequest` (so `Registry.Build` wraps it as `ErrEngineBuild`). The value lands in `Config.ContextWindow`, and `*OpenAI` implements the explicit optional `conversation/ports.ContextWindowReporter` (`ContextWindowTokens() int`, compile-time asserted; `0` = unset) for the chat-history budget in `conversation/app` ([ADR-0014](../decisions/0014-llm-context-budget.md)). `context_window` is a local profile param only and is never serialized into the request body.
- `Stream` has no whole-request timeout by default (positive `WithTimeout(d)` opts in; `0` disables) and uses a 60 s stream idle timeout (`WithStreamIdleTimeout`, non-positive disables) that resets on every SSE read; streamed-tool and normal replies share this behavior.
- **Usage reporting**: `buildRequestBody` adds `stream_options: {"include_usage": true}`. If the provider rejects it with HTTP 400 whose body mentions `stream_options`/`include_usage` (or an unknown parameter), the adapter retries once without `stream_options`, sets an instance flag `usageUnsupported` (no further requests include it for that instance), and Debug-logs. `usageDTO` parses `prompt_tokens`/`completion_tokens`/`total_tokens`, `input_tokens`/`output_tokens` + `cache_read_input_tokens`/`cache_creation_input_tokens` (normalized to `PromptTokens = input + cacheRead + cacheWrite`), DeepSeek `prompt_cache_hit_tokens`/`prompt_cache_miss_tokens` (folded into prompt/cached), `prompt_tokens_details.cached_tokens` and `completion_tokens_details.reasoning_tokens`; `TotalTokens` is always prompt + completion. A `usage` object with no recognized non-null field (`usage:{}`/all null) yields `nil`; a usage chunk after the finish chunk (`choices: []`) is kept by `streamRound` (last non-nil usage). `ModelName()` returns `Config.Model`.
- When `ChatRequest.Tools` is non-empty, the request carries `tools: [{type: "function", function: {name, description, parameters}}]` and `tool_choice: "auto"`; when empty, no tool fields are sent.
- Streaming `delta.tool_calls[]` (`index`, `id`, `function.name`, `function.arguments` fragments) is mapped to `ChatChunk.ToolCalls []ToolCallDelta` as it arrives; the final chunk carries `FinishReason: "tool_calls"`. `conversation/app` accumulates arguments by index.
- A `RoleTool` message is serialized as `{"role": "tool", "tool_call_id": "...", "content": "..."}`; an assistant message with `ToolCalls` carries `tool_calls` with JSON arguments.
- Providers/endpoints that reject tools surface `ErrUnsupportedCapability`/`ErrInvalidRequest`; the adapter does not silently drop tool definitions. Shared LLM error mapping — [ports.md](ports.md).

### Adapter `openai` (STT/TTS)

The `openai` STT and TTS adapters share one provider but have separate ports (`Transcriber`/`Synthesizer`) and independent profiles (`type: "stt"`/`"tts"`). `Profile.Model` is required for both: an empty `model` → `ErrInvalidRequest` at build/request time. The base endpoint is OpenAI-compatible with `/v1` (for example `https://api.openai.com/v1`); the adapter appends `/audio/transcriptions` or `/audio/speech`.

- **STT** (`adapters/stt/openai`): multipart `POST {endpoint}/audio/transcriptions` with `file` (`audio.wav`, WAV 16 kHz mono), `model`, `response_format=json`; `language` is resolved as request `Language` → `Profile.Params.language` → omitted (the tag is trimmed, reduced to its primary subtag before `-`/`_` and lowercased; empty = auto, field omitted); `prompt` (request `Prompt`) is forwarded only when non-empty after trim. Response JSON `text` is trimmed → `Transcript.Text`; `Transcript.Language` is always `""` (the response has no language). Whole-request timeout defaults to 180 s (`WithTimeout(d)` positive overrides, `0` disables). Mapping/contract — [ports.md](ports.md).
- **TTS** (`adapters/tts/openai`): JSON `POST {endpoint}/audio/speech` with `model`, `input`, `response_format: "wav"`, `voice` = request `Voice` → `Profile.Params.voice` → default `"alloy"`; `instructions` from `Profile.Params.instructions` when set; `speed` = request `Speed` when > 0 — outside the range 0.25–4.0 → `ErrInvalidRequest` before the HTTP call (zero = provider default, not sent). Response WAV is decoded into `AudioClip` (mono float32; sample rate from the WAV header). Whole-request timeout defaults to 180 s (`WithTimeout(d)` positive overrides, `0` disables).

### Adapter `omnivoice` (TTS)

The contract is fixed against the local `omnivoice-lora` repository (README dated 2026-12-23; the GGUF server `tts-server.exe` from `build/windows-x64/{vulkan,cuda}`), the model — `omnivoice-mita-base-Q8_0.gguf` + the mandatory `omnivoice-mita-tokenizer-F32.gguf`.

- **Starting the server** (outside Lily, manually/by script):
  `tts-server.exe --model models_gguf\omnivoice-mita-base-Q8_0.gguf --codec models_gguf\omnivoice-mita-tokenizer-F32.gguf --host 127.0.0.1 --port 8080`
  (the Vulkan package by default; the CUDA package needs an NVIDIA driver and VC++ Redistributable x64; `--device CPU` if there is no GPU). The server is local, no authorization is needed (no derived secret is configured for the `omnivoice-local` profile, so the adapter sends no `Authorization` header).
- **Endpoint**: the profile `endpoint` is the base URL **without** `/v1` (for example `http://127.0.0.1:8080`); the adapter calls `POST {endpoint}/v1/audio/speech`, `Content-Type: application/json`. The JSON response is not used — the response body contains audio in the chosen `response_format`:
  - `pcm` (default): chunked s16le PCM, 24 kHz mono, streamed in real time while generating. The adapter implements `ports.StreamingSynthesizer`; `SynthesizeStream` reads chunks incrementally and carries a trailing odd byte across reads (an odd final byte at EOF → `ErrProviderUnavailable`); closing the stream or canceling its context aborts the HTTP request (client disconnect stops synthesis on the server) and unblocks `Recv`. Streaming PCM has no total-size cap by default; its separate `streamClient` adds no whole-body timeout (a caller-supplied client's own `Timeout>0` is inherited), an explicit positive `WithTimeout` caps the whole streamed body, and the 60 s stream idle timeout (`WithStreamIdleTimeout`, non-positive disables) bounds the gap between progress reads — idle expiry returns `ErrProviderUnavailable` wrapping `httpx.ErrIdleTimeout`. One-shot `Synthesize` (including the WAV fallback from `SynthesizeStream`) defaults to a 180 s whole-request timeout (`WithTimeout(0)` disables) and supports `pcm` (s16le decode, odd payload length → error, response body limited to 64 MiB).
  - `wav`: one-shot RIFF; `Synthesize` decodes it with `audio.DecodeWAV` (mono float32, rate from the WAV header). There is no streaming WAV wire format, so `SynthesizeStream` wraps one `Synthesize` call as a single-chunk stream.
  - Any other `response_format` (for example `mp3`) → `ErrUnsupportedCapability`. HTTP/network errors are mapped to port sentinel errors (`ErrProviderUnavailable`, `ErrInvalidRequest`, `ErrUnsupportedCapability`, ...).
- **Request fields:**

  | Field | Required | Meaning / Lily default |
  |---|---|---|
  | `input` | yes | Text to synthesize; inline sound tags may be embedded (see below) |
  | `language` | no | Language; profile default `ru` |
  | `instructions` | no | Voice instruction; profile default `mita` (Mita's LoRA adapter) |
  | `voice` | no | Server-registered cloned voice name; empty by default and omitted from the request; request `Voice` wins over profile `params.voice`; `instructions` (default `mita`) selects the voice by design |
  | `seed` | no | Generation seed; by default not sent (non-deterministic) |
  | `response_format` | no | `pcm` (default; streaming s16le 24 kHz mono) or `wav` (one-shot RIFF); others → `ErrUnsupportedCapability` |
  | `speed` | no | `0.25–4.0`, >1 faster; unset = server default; request `Speed > 0` wins over the profile |
  | `duration` | no | Seconds in `(0, 300]` (other values → `ErrInvalidRequest`); exact one-shot output, overrides `speed` on the server |
  | `num_step` / `steps` | no | Number of synthesis steps; `steps` is accepted as an alias, `num_step` wins and `steps` is not sent |
  | `guidance_scale`, `t_shift`, temperatures | no | Sampler |
  | `denoise`, `preprocess_prompt` | no | Plain booleans (`default: false`, schema default `false`); always sent explicitly as `false`/`true`; absent = `false`, no tri-state or server default |
  | `chunk_duration`, `chunk_threshold` | no | Chunking of long text |

  Unknown fields are ignored by the server. Fields not set in `SynthesizeRequest` are taken from `Profile.Params` (json), then from the adapter defaults; the profile defaults: `instructions: "mita"`, `language: "ru"`, `response_format: "pcm"`, `voice: ""` (omitted from the request; `instructions` selects the voice), `speed` — unset (server default), `seed` and sampler — unset (server defaults), `denoise`/`preprocess_prompt` — `false` (always serialized as explicit `false`/`true`). `speed` from the profile is validated into `0.25..4.0` (NaN/Inf/non-positive → `ErrInvalidRequest`); `duration` must be in `(0, 300]`.
- **Sound tags**: 13 inline tags of nonverbal sounds in square brackets, exact lowercase spelling, work in any language, placed at the start of a phrase or at the place of the sound; they are not passed via `instructions`: `[laughter]`, `[sigh]`, `[confirmation-en]`, `[question-en]`, `[question-ah]`, `[question-oh]`, `[question-ei]`, `[question-yi]`, `[surprise-ah]`, `[surprise-oh]`, `[surprise-wa]`, `[surprise-yo]`, `[dissatisfaction-hnn]`. Tags add a vocal sound but do not change the emotion of the whole phrase; there are no `[happy]`/`[angry]` emotions. The adapter passes the text as is (the tags are part of `input`), publishes this list in `Capabilities.SoundTags` and surfaces it to the UI through the `EngineDescriptor.capabilities.soundTags` DTO; the chat display hides these tags in assistant bubbles only (product decision 28), while stored text and TTS input keep them.
- **Capabilities**: `Streaming: true`, `Languages: ["ru"]` (the tags work in any language, but the LoRA is trained on Mita's Russian corpus), `Voices: []` (not declared: the provider exposes no voice list; `voice` is an optional server-registered cloned voice name, empty by default and omitted), `Formats: ["pcm", "wav"]`, `SampleRates: [24000]`, `SoundTags` — the 13 tags above. `AudioClip.SampleRate` / `AudioChunk.SampleRate` is 24000; resampling — `internal/audio`.
- **Adapter boundaries**: request/response DTOs, raw PCM s16le decode and streaming chunk reader (odd-byte carry, cancellation), WAV parsing, mapping of `SynthesizeRequest` (`Text`→`input`, `Language`, `Speed`, `Voice`) to API fields; `Close()` is idempotent (HTTP client without long-lived connections); contract tests — `httptest.NewServer` with WAV and PCM fixtures and chunked streaming responses; see [ADR-0011](../decisions/0011-streaming-tts.md).

## Registration in the composition root

Registration is done explicitly in `internal/bootstrap/engines.go`, called from `Run` after migrations and before services (registries exist in `!cgo` compilations too; CI builds CGO-only); order: create registries → register adapters with validators → build `engineCatalog` → pass factories to app services (active engines are built per turn by profiles resolved from the profile catalog).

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
2. Add `Descriptor()` with honest capabilities, `Params []engines.ParamSpec` (append the shared price specs for the engine type: `TokenPriceSpecs`/`CachedTokenPriceSpecs` for LLM, `TokenPriceSpecs` for decision, `AudioPriceSpecs` for STT, `TextPriceSpecs` for TTS) and a factory `func(ctx, engines.BuildConfig) (Port, error)` with Functional Options for optional dependencies; add `Validate...Profile` and register it with `WithProfileValidator`.
3. Map provider errors to port sentinel errors ([ports.md](ports.md)).
4. Register in the corresponding registry constructor in `internal/bootstrap/engines.go` (composition root); add the engine to the documentation/example schema.
5. Contract tests of the adapter on an httptest server ([testing.md](../standards/testing.md)) and profile validator tests.
6. Verify that `Close()` releases resources and is idempotent.

The pattern decision — [ADR-0003](../decisions/0003-engine-registry.md); app tools — [ADR-0006](../decisions/0006-app-tools.md); profiles/secrets — [ADR-0009](../decisions/0009-profiles-and-secrets.md); barge-in/arbiter — [ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0010](../decisions/0010-decision-model-arbiter.md), [ADR-0012](../decisions/0012-decision-context-budget.md); streaming TTS — [ADR-0011](../decisions/0011-streaming-tts.md); LLM context-window budget — [ADR-0014](../decisions/0014-llm-context-budget.md); pricing params and dialog statistics — [ADR-0016](../decisions/0016-dialogue-statistics.md); the `omnivoice` contract — [product-decisions.md](../product-decisions.md) (item 6, refined by items 11, 20 and 30); voice STT/TTS parameters and adapter details — [ports.md](ports.md); the future vision engine — [features/vision.md](../features/vision.md).
