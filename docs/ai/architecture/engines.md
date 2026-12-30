# Engines: registry, descriptors and validation

Status: Current
Scope: engine factory registry contract, descriptor and capability rules, profile validation, optional
USD pricing and extension rules. Provider protocols are in [providers.md](providers.md); profiles,
secrets and storage in [settings-contracts.md](settings-contracts.md); port contracts in
[ports.md](ports.md).

## Registry contract

STT, TTS, LLM and decision engines plug in through a generic factory registry parameterized by the
consumer port. A new provider is an adapter implementing that port plus one explicit registration
in the composition root; the registry and domain stay unchanged. Registration is explicit only: a
name switch, `init()` registration and external plugins were rejected
([ADR-0003 engine registry](../decisions/0003-engine-registry.md)). The engine core imports no
context or adapter, keeping the registry independent of consumers.

The engine core also owns the derived secret-reference policy (`LILY_<TYPE>_<ID>`, uppercase type
and id, `-` replaced by `_`), the secret resolver consulted during build (implemented by the
directed `enginesecrets` adapter and supplied by bootstrap wiring,
[ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)), and the optional USD
pricing snapshot shared with usage
([ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md)).

- `EngineType` kinds are `llm`, `stt`, `tts` and `decision`; an unknown kind is
  `ErrInvalidEngineType`. `EngineID` names an implementation; `ProfileID` names a configured
  instance and is unique within its type.
- `Capabilities` are static per engine. `Streaming` means streaming output for LLM/TTS or partial
  hypotheses for STT; `Languages` are BCP-47 (empty = not declared or any); `Voices` are TTS voice
  identifiers (empty = not declared); `SampleRates` are Hz (empty = not declared); `Formats` are
  accepted or returned MIME types and codecs (`pcm`, `wav`, ...); `SoundTags` are inline TTS sound
  tags; `MaxContextTokens` is the LLM context window (`0` = unknown).
- `ParamSpec` declares one engine parameter for validation and schema-driven UI forms. Kinds are
  `string`, `number`, `integer`, `boolean` and `enum`; a spec carries label, help, required,
  default, enum options and numeric min/max/step. A `ProfileValidator` adds engine rules beyond
  the schema; the shared endpoint/model rule requires a non-blank endpoint and model.
- A `Descriptor` describes a registered engine: identity, type, display name, description,
  capabilities and parameter schema.
- A `Profile` has an ID unique within its type, an engine reference to a registered engine, a base
  URL endpoint (may be empty for local engines), a default model or voice name, and engine
  specifics in params. Profiles have no stored secret reference; the derived name is canonical.
- Build input carries the profile, the resolved secret (empty when the derived secret is missing
  or no resolver is configured), a shared HTTP client (no default timeout; an adapter may ignore
  it) and a logger. The factory is called with a context per build.
- The registry is thread-safe. It registers a descriptor with a factory and optional validator,
  lists descriptors in deterministic engine-ID order, validates profiles and builds instances.
  There is no per-ID lookup: descriptors are read through the list and profiles validated through
  validation. Package sentinels are `ErrInvalidEngineType`, `ErrInvalidDescriptor`,
  `ErrKindMismatch`, `ErrDuplicateEngine`, `ErrUnknownEngine`, `ErrSecretNotFound`,
  `ErrSecretResolve`, `ErrEngineBuild` and `ErrInvalidProfileParams`.

## Descriptors, registration and build guarantees

- Descriptors are immutable: the registry stores a deep copy and list returns fresh copies,
  including capability slices, parameter specs, enum options and numeric min/max/step pointers.
  Nil stays nil and empty stays empty. Caller mutation cannot affect validation or listed schema.
- Registration rejects an empty engine ID, a wrong registry kind, a nil factory and duplicate
  engine IDs.
- Attached validators run after schema validation and must not re-run the schema; schema errors
  win.
- Build checks the profile type against the registry kind, finds the engine (unknown is
  `ErrUnknownEngine`) and resolves the derived secret reference. The factory runs outside the
  registry lock. A nil resolver or missing secret yields an empty secret: no `Authorization` header
  is sent, local and keyless engines work, and remote endpoints fail authentication at the
  provider. Other resolver errors wrap `ErrSecretResolve`; factory errors wrap `ErrEngineBuild`
  with engine and profile IDs.
- Build creates a new instance; the registry neither caches nor closes engines, and the caller owns
  `Close`. Built engines must be safe for concurrent calls after construction.
- The active engine is built per turn through the directed `enginefactory` factories, which
  resolve the profile catalog on every build so profile edits apply to the next build. The
  previous instance closes when its last stream completes or is cancelled; active streams keep
  running on the previous instance. Caching by profile ID is acceptable later only if it accounts
  for active uses.
- Active profile sources: the LLM profile provider; active STT/TTS audio profiles (none selected
  yields `ErrNoActiveProfile`); the decision profile snapshotted at speech onset.
- Capabilities are declared at registration; dynamic provider capabilities such as model lists are
  unsupported in the MVP. The UI mirrors descriptor capabilities with every slice field emitted as
  a JSON array (`[]`, never `null`), so sound tags reach the UI
  ([settings-contracts.md](settings-contracts.md#profile-ui-boundary)); hiding tags in chat
  belongs to [design/chat.md](../design/chat.md).
- One LLM port serves one or more adapters. OpenAI-compatible servers, local ones included, need
  no new engine: another profile with the `openai` engine and a different endpoint and model
  suffices. The directed `enginecatalog` adapter implements the settings engine catalog across
  all four registries.

## Validation responsibilities

Profile CRUD validation runs in settings through the engine catalog; the registry owns the single
schema check at validation and build time. Validation checks the type, the registered engine, the
parameter schema once, then the attached validator.

- Schema validation treats empty or null params as `{}` and rejects unknown keys, missing required
  keys, wrong kinds, out-of-range numbers (including non-finite values for number and integer) and
  values outside an enum with `ErrInvalidProfileParams`. Schema defaults are not validated.
- Standalone adapter profile validation keeps schema plus rules for direct callers, but the
  registry registers only the rules so the schema runs once.
- Boolean parameters are two-state: a JSON boolean only. A missing key and explicit `false` mean
  `unset = false`; there is no tri-state, pointer or server default. Adapters that send boolean
  request fields send them explicitly as `false` or `true`.
- Price parameters validate through the same schema rules and pricing parser; profile forms apply
  the same rules.

## Optional USD pricing

Profiles may carry an optional USD price snapshot: per million input, output, cached-input and
cache-write tokens, per audio minute, and per million input characters. Every price is optional
with no default. An absent price is unpriced (cost unknown, never `$0`); an explicit `0` means free
and yields a real priced estimate, for example for a local engine.

- Price parameter keys: `price_input_per_mtok`, `price_output_per_mtok`,
  `price_cached_input_per_mtok`, `price_cache_write_per_mtok`, `price_per_minute`,
  `price_per_mchar`.
- Dimensions by engine type: LLM input/output and cached input/cache write (the cached help reads
  "Optional; empty = same as input price."); decision input/output only; STT per audio minute; TTS
  per million input characters.
- All price parameters are optional numbers with minimum `0`. Prices are USD only for Overall
  sums; a currency label or display change is P2
  ([ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md)).
- Pricing parsing ignores unknown parameters, treats absent, null or empty params as an empty
  snapshot, requires a JSON object otherwise, and rejects negative, NaN or infinite values with
  `ErrInvalidProfileParams`. Old profiles without price keys stay valid and unpriced. Cost math and
  snapshot semantics belong to [statistics.md](statistics.md) and
  [domain-model.md](domain-model.md); the usage adapter resolves the snapshot at record time.

## Failure and cancellation

Registration, validation and build return the package sentinels; callers check with `errors.Is`.
Build runs the resolver and factory with the caller context outside the registry lock. Resolver
failures other than a missing secret surface as `ErrSecretResolve`; factory failures as
`ErrEngineBuild`. Adapter constructor validation errors (for example non-finite generation
parameters) wrap the port's invalid-request sentinel and then `ErrEngineBuild`. The registry never
closes engines; the caller that built an instance owns `Close`.

## Compatibility

- There is no per-ID lookup; descriptors are read through the list and profiles validated through
  validation.
- Profiles store no secret reference; legacy fields and old generic secret names are not migrated
  or read, and `config.json` ignores legacy engine keys
  ([settings-contracts.md](settings-contracts.md#compatibility)).
- Boolean parameters are two-state (`unset = false`), not tri-state; old profiles without price
  parameters stay valid and unpriced; an `openai` LLM profile without `context_window` means no
  trimming.
- `EngineType` currently has four kinds; a future kind such as vision adds a constant and a new
  registry through the same explicit mechanism ([features/vision.md](../features/vision.md)).
- Provider transport, body caps and error mapping for all adapters: [providers.md](providers.md).

## Extension rules

A new engine implements the consumer port in its adapter package, declares honest static
capabilities and parameter schema including the shared price specs for its engine type, and maps
provider failures to port sentinels following [providers.md](providers.md). It registers an
explicit factory and a rules-only profile validator so the schema runs once; descriptors, factories
and validators stay in the adapter package and the engine core imports none of them. Composition
root order: create registries, register adapters with validators, build the `enginecatalog`
adapter, pass `enginefactory` factories
to services. Adapter contract tests use local HTTP test servers and validator tests cover the
rules ([testing.md](../standards/testing.md)); `Close` releases resources and is idempotent.

## Verification and pending gates

Registry behavior is verified with fake adapters and no network: registration errors, clone
isolation, validation order, build secret mapping and concurrent calls. Adapter contract tests run
against local HTTP test servers; the real-provider suite is manual only
([ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)).
No pending gates in the registry itself.

## References

- [ADR-0003 engine registry](../decisions/0003-engine-registry.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md)
- [providers.md](providers.md), [settings-contracts.md](settings-contracts.md),
  [ports.md](ports.md), [domain-model.md](domain-model.md), [statistics.md](statistics.md),
  [contexts.md](contexts.md), [testing.md](../standards/testing.md)
