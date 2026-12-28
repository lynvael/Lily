# Engines: registry, descriptors and validation

Status: Current
Scope: the generic engine factory registry in `internal/engines`: registry contract, descriptor
immutability, validation responsibilities, the pricing value type and extension rules.
Provider protocols and per-engine parameters are in [providers.md](providers.md); profile
storage, secrets and CRUD in [settings-contracts.md](settings-contracts.md); engine ports in
[ports.md](ports.md).

## Registry contract

STT, TTS, LLM and decision engines are plugged in through a generic factory registry. A new
provider is an adapter plus one registration line in the composition root; the registry and
domain stay unchanged. Registration is explicit only, no `init()` magic; a name switch,
`init()` registration and external plugins were rejected in
[ADR-0003 engine registry](../decisions/0003-engine-registry.md). `internal/engines` contains
only types and the registry and imports no context or adapter. It also owns the derived
secret-reference policy (`Profile.SecretRef()` / `SecretRefFor`), the `SecretResolver` port
resolved by `Registry.Build` (wired in bootstrap,
[ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)), and the optional
USD pricing value type and price-param helpers (`pricing.go`), shared with `usage` as
`usage/domain.Pricing`
([ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md)).

- `EngineType` values `EngineLLM = "llm"`, `EngineSTT = "stt"`, `EngineTTS = "tts"`,
  `EngineDecision = "decision"`; `Validate() error` returns `ErrInvalidEngineType` for unknown
  kinds. `EngineID string` names the implementation (`"openai"`, `"omnivoice"`, `"decisions"`);
  `ProfileID string` names a configured instance (`"openai-main"`, `"jev-arbiter"`); the
  decision registry is typed by `lily/ports.DecisionModel` and `engines` does not import lily.
- `Capabilities{Streaming bool, Languages []string, Voices []string, SampleRates []int,
  Formats []string, SoundTags []string, MaxContextTokens int}`: `Streaming` is streaming output
  for LLM/TTS or partial hypotheses for STT; `Languages` are BCP-47 (empty = not declared/any);
  `Voices` are TTS voice identifiers (empty = not declared); `SampleRates` are Hz (empty = not
  declared); `Formats` are MIME/codecs the adapter accepts or returns (`"pcm"`, `"wav"`, ...);
  `SoundTags` are TTS inline sound tags embedded in text (for example `"[laughter]"`);
  `MaxContextTokens` is the LLM context window (`0` = unknown).
- `ParamKind` values `string`, `number`, `integer`, `boolean`, `enum`;
  `ParamOption{Value, Label}`; `ParamSpec{Key, Label, Help, Kind, Required, Default any,
  Enum []ParamOption, Min, Max, Step *float64}` declares one engine-specific profile parameter
  for validation and schema-driven UI forms.
- `ProfileValidator func(Profile) error` carries engine-specific profile rules beyond the params
  schema; `ValidateEndpointAndModel(p Profile) error` is the shared non-blank endpoint/model
  rule.
- `Descriptor{EngineID, Type, DisplayName, Description, Capabilities, Params []ParamSpec}`
  describes a registered engine and the schema of `Profile.Params`.
- `Profile{ID, Engine, Type, Endpoint, Model string, Params json.RawMessage}` with JSON tags
  `id`/`engine`/`type`/`endpoint`/`model`/`params,omitempty`: `ID` is unique within `Type`,
  `Engine` references a registered engine, `Endpoint` is the base URL (may be empty for local
  engines), `Model` is the default model/voice name and specifics go in `Params`. Profiles have
  no `secret_ref` field; `Profile.SecretRef()` = `SecretRefFor(Type, ID)` derives
  `LILY_<TYPE>_<ID>` (uppercased, `-` replaced by `_`).
- `SecretResolver.Resolve(ctx, ref) (string, error)`;
  `BuildConfig{Profile, Secret string, HTTPClient *http.Client, Logger *slog.Logger}` — `Secret`
  is the resolved value, empty when the derived secret is missing or no resolver is configured;
  `HTTPClient` is the shared client (no default timeout) and an adapter may ignore it;
  `Factory[T any] func(ctx, BuildConfig) (T, error)`.
- `Registry[T]` is a thread-safe factory registry for one engine type, constructed by
  `NewRegistry` for the engine kind: `Register(desc Descriptor, factory Factory[T], opts
  ...RegisterOption) error`, `List() []Descriptor` (deterministic order by `EngineID`),
  `ValidateProfile(p Profile) error`, `Build(ctx, profile Profile, deps BuildDeps) (T, error)`.
  `RegisterOption`/`WithProfileValidator(v)` attaches an engine-specific validator.
  `BuildDeps{HTTPClient, Logger, Secrets SecretResolver}` (nil `Secrets` = the secret is not
  resolved). `ValidateParams(specs []ParamSpec, raw json.RawMessage) error` returns
  `ErrInvalidProfileParams` errors. The registry has no per-ID `Lookup` method.
- Package errors: `ErrInvalidEngineType`, `ErrInvalidDescriptor`, `ErrKindMismatch`,
  `ErrDuplicateEngine`, `ErrUnknownEngine`, `ErrSecretNotFound`, `ErrSecretResolve`,
  `ErrEngineBuild`, `ErrInvalidProfileParams`.

## Registration, descriptors and build guarantees

- `Descriptor.Clone()` returns a deep copy: capability slices, params, enum options and the
  numeric `Min`/`Max`/`Step` pointers are copied; nil stays nil and empty stays empty.
- `Register` rejects an empty `desc.EngineID` (`ErrInvalidDescriptor`), `desc.Type` not equal to
  the registry kind (`ErrKindMismatch`), a nil factory (`ErrInvalidDescriptor`) and a duplicate
  engine ID (`ErrDuplicateEngine`). The registry stores a `Descriptor.Clone`, so later caller
  mutations do not affect validation or `List`; `List` returns fresh clones, so callers cannot
  mutate the registry schema.
- `WithProfileValidator` attaches rules (endpoint/model rules and adapter-specific rules) that
  run after the descriptor schema; attached validators must not re-run `ValidateParams`.
- `Build` checks `profile.Type == r.kind` (`ErrKindMismatch`), finds the factory by
  `profile.Engine` (`ErrUnknownEngine`), resolves `profile.SecretRef()` through
  `BuildDeps.Secrets`, and calls the factory outside the registry lock. A nil resolver or a
  missing secret (`ErrSecretNotFound`) yields an empty `BuildConfig.Secret` — no `Authorization`
  header, so local/keyless engines work and remote endpoints fail authentication at the
  provider. Any other resolver error wraps `ErrSecretResolve`. A factory error is wrapped into
  `ErrEngineBuild` with `EngineID` and `ProfileID`.
- `Build` creates a new instance; the registry neither caches nor closes engines. In the MVP the
  active engine is built per turn through the composition-root factory (`registryFactory` for
  `ChatModelFactory`, `TranscriberFactory`, `SynthesizerFactory`, `lily/ports.DecisionModelFactory`),
  which resolves the `engines.Profile` from the profile catalog (`settings/app.GetProfile`) on
  every `Build`, so profile edits apply to the next build. The old instance is closed when its
  last stream completes or is cancelled; active streams keep running on the previous instance.
  Active profile sources: `ProfileProvider` (LLM `ModelProfile`), `ActiveAudioProfiles`
  (STT/TTS `ProfileID`; none selected → `ErrNoActiveProfile`) and
  `lily/ports.InterruptionSettingsProvider` (decision profile snapshotted at speech onset by
  Lily via bootstrap `lilyInterruptionSettings` over `settings/app`). Caching by
  `ProfileID` that accounts for active uses is acceptable later for expensive initialization.
- Built engines must be safe for concurrent calls after construction.
- Capabilities are static per engine and provided at registration; dynamic provider capabilities
  (for example a model list) are not supported in the MVP. The UI profile service mirrors each
  `Descriptor.Capabilities` into `EngineDescriptor.capabilities` with slice fields always emitted
  as JSON arrays (`[]`, never `null`), so `SoundTags` reach the UI through the DTO
  ([settings-contracts.md](settings-contracts.md#profile-ui-boundary)); the chat display filter
  belongs to [design/chat.md](../design/chat.md). Per-engine capability values are in
  [providers.md](providers.md#capabilities).

## Registry instances

The registry is parameterized by the consumer's port type. Instances are created in the
composition root (`Run`, after migrations and before services, before the voice wiring, so they
also exist in `!cgo` stub compilations; CI builds CGO-only):

| Registry | Type `T` | Port contract |
|---|---|---|
| LLM | `*engines.Registry[conversation/ports.ChatModel]` | [conversation-contracts.md](conversation-contracts.md#llm-port) |
| STT | `*engines.Registry[voice/ports.Transcriber]` | [voice-contracts.md](voice-contracts.md#speech-ports) |
| TTS | `*engines.Registry[voice/ports.Synthesizer]` | [voice-contracts.md](voice-contracts.md#speech-ports) |
| Decision | `*engines.Registry[lily/ports.DecisionModel]` | [providers.md](providers.md#decisions-typesafe-jev-protocol), [barge-in.md](barge-in.md) |

LLM uses the same mechanism: one port `ChatModel`, one or two adapters; OpenAI-compatible
servers (including local) need no new engine, only another profile with `EngineID("openai")`
and a different `Endpoint`/`Model`. A bootstrap `engineCatalog`
adapter implements `settings/ports.EngineCatalog` (`List`, `ValidateProfile`) across all four
registries for `settings/app`.

## Validation responsibilities

Profile validity is enforced with a single schema check at build/validation time; profile CRUD
validation lives in `settings/app` through `EngineCatalog`:

- `Registry.ValidateProfile` checks `p.Type == r.kind` (`ErrKindMismatch`), the registered
  engine (`ErrUnknownEngine`), runs `ValidateParams(desc.Params, p.Params)` once, then the
  attached `ProfileValidator`. Schema errors win over extra errors.
- Standalone adapters keep `Validate...Profile` (schema + rules) for direct callers; the
  registry registers only `Validate...ProfileRules` through `WithProfileValidator`, so the
  schema runs once.
- `ValidateParams` treats empty or null params as `{}` and rejects unknown keys, missing required
  keys, wrong kinds, out-of-range numbers (including non-finite values for `number`/`integer`)
  and values outside an enum (`ErrInvalidProfileParams`); schema defaults are not validated.
- `ParamBoolean` is two-state: a JSON boolean only. A missing boolean key and an explicit
  `false` mean the same thing (`unset = false`); there is no tri-state/pointer and no "server
  default" for booleans. Adapters that send boolean request fields send them explicitly as
  `false`/`true` (for example `omnivoice` `denoise`/`preprocess_prompt`).
- Price params validate through `ValidateParams` (min 0, finite values) and `ParsePricing`;
  `ValidateParams`, `ParsePricing` and the profile form apply the same rules.

Profile catalog invariants, create/update validation through `EngineCatalog` before saving and
profile forms built from `EngineDescriptor.Params` are in
[settings-contracts.md](settings-contracts.md) and
[frontend.md](../standards/frontend.md).

## Pricing value type and price params

`Pricing` is the optional USD price snapshot configured on an engine profile: `InputPerMTok`,
`OutputPerMTok`, `CachedInputPerMTok`, `CacheWritePerMTok`, `PerMinute`, `PerMChar` are
`*float64` with matching JSON keys and `omitempty`; a nil field means "not set" (unpriced), a
pointer to `0` means free. Methods: `IsEmpty() bool`, `Clone() Pricing`.

Param keys: `price_input_per_mtok`, `price_output_per_mtok`, `price_cached_input_per_mtok`,
`price_cache_write_per_mtok`, `price_per_minute`, `price_per_mchar`. Spec helpers:
`TokenPriceSpecs()` (input/output, USD per 1M tokens — LLM and decision),
`CachedTokenPriceSpecs()` (cached input/cache write, USD per 1M tokens — LLM only; help
"Optional; empty = same as input price."), `AudioPriceSpecs()` (per audio minute — STT; "Price
(USD / audio minute)"), `TextPriceSpecs()` (per 1M input characters — TTS; "Price (USD / 1M
input characters)"). Descriptor params per engine type append: `openai` LLM token + cached
specs; `decisions` token specs only (no cached/cache-write params); `openai` STT audio specs;
`openai` and `omnivoice` TTS text specs.

- All price params are optional `number` specs with `Min: 0` (not required, no default):
  absent/empty → unpriced (cost unknown, never `$0`); explicit `0` → free (a real priced
  estimate, for example local `omnivoice` or a local LLM). Prices are USD only for Overall sums;
  a currency label or display change is P2
  ([ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md)).
- `ParsePricing` ignores unknown params (adapter param structs ignore the price keys), treats
  absent/null/empty params as an empty `Pricing`, requires a JSON object otherwise, and rejects
  negative, NaN or infinite values (`ErrInvalidProfileParams`). Old profiles without price keys
  stay valid.
- Cost math and snapshot semantics are in [statistics.md](statistics.md) and
  [domain-model.md](domain-model.md); the bootstrap usage adapter resolves the snapshot at
  record time via `engines.ParsePricing`.

## Failure and cancellation

- `Register`, `ValidateProfile` and `Build` return the package sentinels above; callers check
  with `errors.Is`. `Build` runs the resolver and the factory with the caller context outside
  the registry lock; resolver failures other than a missing secret surface as
  `ErrSecretResolve`, factory failures as `ErrEngineBuild`.
- Adapter constructor validation errors (for example non-finite `GenerationParams`) are wrapped
  as the adapter port's `ErrInvalidRequest` and then as `ErrEngineBuild`. The registry never
  closes engines; the caller that built an instance owns `Close`.

## Compatibility

- No per-ID `Lookup` method; descriptors are read through `List` and profiles validated
  through `ValidateProfile`.
- Profiles have no `secret_ref` field; the derived name is canonical, legacy fields and old
  generic secret names are not migrated or read, and `config.json` ignores legacy engine-profile
  keys ([settings-contracts.md](settings-contracts.md#compatibility)).
- `ParamBoolean` is two-state (`unset = false`), not tri-state; old profiles without price params
  stay valid and are unpriced; an `openai` LLM profile without `context_window` means no
  trimming.
- `EngineType` currently has four kinds (`llm`/`stt`/`tts`/`decision`); a future kind such as
  vision adds a constant and a new registry through the same explicit mechanism
  ([features/vision.md](../features/vision.md)).
- Provider transport, body caps and error mapping for all adapters: [providers.md](providers.md).

## Extension checklist

1. Implement the consumer port (`conversation/ports.ChatModel`, `voice/ports.Transcriber`/
   `Synthesizer`, `lily/ports.DecisionModel`) in `adapters/<kind>/<engine>`.
2. Add `Descriptor()` with honest static capabilities, `Params []engines.ParamSpec` (append the
   shared price specs for the engine type: `TokenPriceSpecs`/`CachedTokenPriceSpecs` for LLM,
   `TokenPriceSpecs` for decision, `AudioPriceSpecs` for STT, `TextPriceSpecs` for TTS) and a
   factory `func(ctx, engines.BuildConfig) (Port, error)` with functional options. Add
   `Validate...Profile` (schema + rules) and `Validate...ProfileRules` (rules only) and register
   the rules with `WithProfileValidator`.
3. Map provider failures to port sentinel errors and follow the transport rules in
   [providers.md](providers.md).
4. Register in the matching registry constructor in `internal/bootstrap/engines.go` and add the
   engine to the documentation and example schema. Composition-root order: create registries →
   register adapters with validators → build `engineCatalog` → pass factories to app services.
   Descriptors, factories and validators live in the adapter package (`profile.go` holds params
   and rules); `engines` does not import them.
5. Add adapter contract tests on an `httptest` server and profile validator tests
   ([testing.md](../standards/testing.md)).
6. Verify that `Close()` releases resources and is idempotent.

## Verification and pending gates

- Registry behavior is verified with fake adapters and no network: registration errors, clone
  isolation, validation order, build secret mapping and concurrent calls.
- Adapter contract tests run against `httptest` servers; the real-provider integration suite is
  manual only under
  [ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md).
- No pending gates in the registry itself.

## References

- [ADR-0003 engine registry](../decisions/0003-engine-registry.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md)
- [providers.md](providers.md), [settings-contracts.md](settings-contracts.md),
  [ports.md](ports.md), [domain-model.md](domain-model.md), [statistics.md](statistics.md),
  [contexts.md](contexts.md), [testing.md](../standards/testing.md)
