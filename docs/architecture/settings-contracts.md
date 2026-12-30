# Settings, profiles and secrets contracts

Status: Current
Scope: settings and profile persistence ports, validation and update semantics, reply preferences
consumed by other contexts, secret resolution precedence and derived names, keyring behavior and
the profile UI DTO boundary. Domain aggregates live in [domain-model.md](domain-model.md); engine
descriptors and registry validation in [engines.md](engines.md).

## Settings and profile storage ports

`settings/ports` declares: `SettingsStore` (`Load(ctx) (domain.Settings, error)`, `Save(ctx,
domain.Settings) error`); `ProfileStore` (`Load(ctx) (domain.ProfileCatalog, error)`, `Save(ctx,
domain.ProfileCatalog) error`); `EngineCatalog` (`List(ctx, kind engines.EngineType)
([]engines.Descriptor, error)`, `ValidateProfile(ctx, p engines.Profile) error`); `SecretSource`
constants `SecretSourceNone = "none"`, `SecretSourceEnv = "env"`, `SecretSourceKeyring =
"keyring"`, `SecretSourceDotEnv = "dotenv"`; `SecretStatus{Ref, HasSecret, Source,
KeyringStored, KeyringAvailable}`; `SecretStore` with `Status(ctx, ref) (SecretStatus, error)`,
`KeyringAvailable(ctx) bool`, `Set(ctx, ref, value) error`, `Delete(ctx, ref) error`; sentinels
`ErrSecretStoreUnavailable`, `ErrEmptySecret`, `ErrSecretTooLarge`.

`SettingsStore` (`settings.json`) and `ProfileStore` (`profiles.json` v1,
`{"version":1,"profiles":[...]}`) are implemented by `adapters/settings/file` with atomic writes
(shared `internal/platform/atomicfile.Write`: temp file + fsync + rename). `ProfileStore.Load`
returns an empty catalog when the file is missing and rejects invalid JSON, missing/unsupported
version, duplicate keys, derived-secret-reference collisions and invalid profiles; a legacy
`secret_ref` field in an older file is ignored on load and is not written on `Save`; `Save` writes
sorted by type then id without `secret_ref`. `EngineCatalog` is implemented in bootstrap by
`engineCatalog` over the four registries (`List` and `ValidateProfile` via
`Registry.ValidateProfile`, which checks type, registered engine, `ParamSpec` params and the
adapter validator).

`settings/app.Service` validates profile create/update through `EngineCatalog`, rejects deleting
a profile referenced by settings (`*ProfileInUseError`, `ErrProfileInUse`), and on a successful
delete best-effort removes the profile's derived keyring secret (`SecretRefFor(kind, id)`,
detached 2 s timeout, warning on failure; skipped when in use or when validation/save fails).
`KeyringAvailable` delegates to the secret store (nil store → `false`) and is exposed to the UI.
The service clears missing profile references on `Load` with warnings while preserving both voice
capability flags.

## Settings validation and update semantics

`Load` returns defaults when no settings file exists (the adapter creates `NewSettings`, which
materializes `DefaultGenerationParams`). `RestoreSettings` materializes defaults for an empty
`LLMProfile` with zero params and validates custom params/prompts, `playbackVolume`, `ttsVoice`,
`noiseSuppressionDb` 0..40, `ttsPhraseLimitRunes` 20..1000 and the opaque audio device IDs
(trimmed, ≤256 runes; longer → `ErrInvalidAudioDevice`). Legacy settings files missing
`noiseSuppression`/`noiseSuppressionDb` load as `true`/15 (pointer DTO fields); missing
`ttsPhraseLimitRunes` loads as 120; missing `preserveThinking` loads as `true`; missing `bargeIn`
loads as `true` (pointer DTO field; fresh settings default `true`); missing
`microphoneEnabled`/`lilyVoiceEnabled` load as `true` (pointer DTO fields); missing
`audioInputDevice`/`audioOutputDevice` load as `""`, while explicit `false`/`0` are preserved;
values outside 0..40 fail with `ErrInvalidNoiseSuppressionDb`, values outside 20..1000 fail with
`ErrInvalidTTSPhraseLimitRunes` (explicit out-of-range fails load, no silent clamp). There is no
`ErrSettingsNotFound` sentinel.

`SettingsService` exposes `noiseSuppression`/`noiseSuppressionDb`, `ttsPhraseLimitRunes`,
`preserveThinking`, `microphoneEnabled`, `lilyVoiceEnabled`, `audioInputDevice`/
`audioOutputDevice` in the DTO and the immediate methods `UpdateNoiseSuppression(enabled)`,
`UpdateNoiseSuppressionDb(db)`, `UpdateTTSPhraseLimitRunes(runes)`,
`UpdatePreserveThinking(enabled)`, `UpdateMicrophoneEnabled(enabled)`,
`UpdateLilyVoiceEnabled(enabled)`, `SelectAudioInputDevice(id)`, `SelectAudioOutputDevice(id)`
alongside the other settings methods. Methods are immediate on the backend (no server-side
debounce): the frontend debounces settings edits by 300 ms before calling `SettingsService`, except
the two voice capability switches and the Chat composer global LLM profile selector, which flush
immediately through the existing serialized settings queue and grouped `UpdateDefaultModel` write
(no backend/API/schema change; the selector is a frontend presentation of the same default-model
update, [frontend.md](../standards/frontend.md)); volume is applied to playback immediately via
`VoiceService.SetVolume` while `playbackVolume` is persisted through the same debounced update;
noise suppression is applied live by the AEC capture-reader poll (~100 ms). The file store
serializes both capability booleans through pointer DTO fields without `omitempty`, so saved
settings always carry them. Profiles are saved immediately by `ProfilesService` (no debounce).
A reply or voice turn reads the active default model profile at turn start; there is no
profile-switch coordination API, so an already-running capture may produce a turn that reads the
old profile (accepted frontend race).

Engine profiles are **not** read by `platform/config` anymore: `config.json` is scalar only
(`dbPath`, `logLevel`), legacy keys are ignored
([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)). Partial
default-model updates use `settings/app.DefaultModelPatch` / `GenerationParamsPatch`
(`UpdateDefaultModelPatch`): the merge starts from `conversation/domain.DefaultGenerationParams()`,
a nil field takes the default, an explicit zero is preserved, and an explicit empty `Stop:
[]string{}` overrides the default; `ui.SettingsService` only maps its DTO to that patch — the
domain defaults and merge live in `settings/app`.

## Preferences consumed by other contexts

`ProfileProvider.ActiveModelProfile(ctx) (domain.ModelProfile, error)` and
`ReplyPreferences.PreserveThinking(ctx) (bool, error)` are declared by the consumer contexts
(`conversation/ports`, `voice/ports`) so those contexts do not import `settings`.
`ProfileProvider` and `ReplyPreferences` are implemented by the bootstrap
`settingsProfileProvider` over `settings/app` (the same struct satisfies both). `PreserveThinking`
reads the committed lock-free atomic snapshot from `settings/app.Service.PreserveThinkingSnapshot`
— so a reply never stalls behind a settings save — and only falls back to a bounded `Get` read
before the first load, with a 2 s bound; read errors wrap as
`bootstrap: preserve thinking preference: %w`. A nil or missing `ReplyPreferences` defaults to
`true` (preserve); the conversation context's read timing and replay semantics are in
[conversation-contracts.md](conversation-contracts.md) (the single-dialogue context is still
`conversation`). `preserveThinking` defaults to `true`
(legacy files missing it load as `true`, explicit `false` kept) and applies from the next reply.

Voice capabilities are read through the same committed lock-free snapshot:
`settings/app.Service.VoiceCapabilitiesSnapshot() (microphoneEnabled, lilyVoiceEnabled, ok bool)`
is published on load and every successful commit together with `preserveThinking` and never takes
the writer lock. Bootstrap `settingsAudioProfiles` implements `AudioPreferences.MicrophoneEnabled`/
`LilyVoiceEnabled` from it and returns an error wrapping `settings/app.ErrNotLoaded` before the
first load; `voice/app` treats read errors and not-loaded as disabled (fail closed) and bounds
reads with a 2 s context. Bootstrap wraps the `ui.SettingsBackend` passed to
`ui.NewSettingsService`: after a successful `UpdateMicrophoneEnabled`/`UpdateLilyVoiceEnabled`
commit (writer lock already released) it synchronously calls the voice backend's
`ApplyVoicePreferences(ctx)`; an unavailable voice backend is a no-op, and reconcile errors are
logged (`bootstrap: reconcile voice preferences`) without failing persistence
([ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)).
Lily consumes settings through its own ports, bridged in bootstrap: `lilyInterruptionSettings`
implements `lily/ports.InterruptionSettingsProvider` over `settings/app.Get` and returns one
`InterruptionSettings` snapshot (`DecisionProfileID` from `arbiterProfileId`,
`DecisionInstructions` from `arbiterSystemPrompt`, `MainSystemPrompt` from
`defaultModel.systemPrompt`, `RetortPrompt` from `arbiterRetortPrompt`) at speech onset via
`PrepareInterruption`; a change applies from the next barge-in attempt. Voice reads no arbiter
settings (`AudioPreferences.ArbiterConfig` is removed). Stored `arbiterSystemPrompt`/
`arbiterRetortPrompt` remain trimmed ≤8000-rune settings; empty values are resolved inside Lily
to `lily/domain.DefaultDecisionSystemPrompt`/`DefaultRetortPrompt` (also exposed read-only to the
UI). Conversation replies receive their effective prompt through the per-turn composer created by
Lily `SendMessages`, applied under the service admission lock and never persisted
([ADR-0024](../decisions/0024-one-lily-entity.md), [barge-in.md](barge-in.md)).

## Secret resolution

`platform/secrets` defines `Keyring` (OS credential store port: `Get(ctx, ref) (string, error)`,
`Set(ctx, ref, value) error`, `Delete(ctx, ref) error`; missing entry → `ErrNotFound`, unavailable
backend → `ErrUnavailable`) and `Store` (`NewStore(envFile string, keyring Keyring, lookupEnv
func(string) (string, bool)) (*Store, error)`, `Resolve(ctx, ref) (string, error)`, `Status(ctx,
ref) (SecretStatus, error)`, `KeyringAvailable(ctx) bool`, `Set(ctx, ref, value) error`,
`Delete(ctx, ref) error`; sentinels `ErrNotFound`, `ErrUnavailable`, `ErrEmptySecret`,
`ErrSecretTooLarge`, `ErrInvalidSecretID`). `platform/secrets` imports neither `engines` nor any
context; bootstrap's `engineSecretResolver` adapts `Resolve` to `engines.SecretResolver` and
`secretStoreAdapter` adapts `Status`/`KeyringAvailable`/`Set`/`Delete` to
`settings/ports.SecretStore`.

`ref` is the secret name (environment-variable form matching `^[A-Za-z_][A-Za-z0-9_]{0,127}$`).
Engine profiles use derived refs `LILY_<TYPE>_<ID>` (`Profile.SecretRef()` /
`engines.SecretRefFor`); `SecretStatus`/`SetSecret`/`ClearSecret` remain ref-based and take that
derived name. Resolution precedence is `process env > keyring > .env`: `Store` reads `.env` and
environment and consults the keyring between them; empty values are treated as absent. `.env` is
gitignored (the repository only contains `.env.example`) and process environment stays as
fallback/override. A missing entry returns an error wrapping `ErrNotFound`;
`bootstrap.engineSecretResolver` maps that to `engines.ErrSecretNotFound`, which `Registry.Build`
treats as an empty secret (no `Authorization` header) — local/keyless engines work, remote
endpoints fail auth at the provider; other resolver errors wrap `ErrSecretResolve`. Old generic
names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) and old keyring entries are not migrated or read
for engine profiles.

`Status` returns the declared `SecretStatus` (source `env|keyring|dotenv|none`) without the value; an unavailable keyring is not an error (`KeyringAvailable =
false`). `KeyringAvailable(ctx)` probes the backend with a valid reference (`LILY_KEYRING_PROBE`):
a missing probe entry (`ErrNotFound`) means the keyring is reachable; a nil backend,
`ErrUnavailable` or any other backend error reports `false`. `Set`/`Delete` operate on the keyring
only, reject whitespace-only values and values over 2048 bytes, and never echo the value. The app
never writes `.env` or environment variables (update the template `.env.example` when documenting
names). Secret values are not logged and do not end up in profiles on disk; the UI receives
statuses only. The keyring adapter is
`adapters/secrets/keyring` (Windows Credential Manager via `golang.org/x/sys/windows`;
non-Windows stub returns `ErrUnavailable`; smoke test `LILY_KEYRING_SMOKE=1`, skipped in CI)
([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)).

Bootstrap SecretStore adapter: `Status` returns no value; `KeyringAvailable` probes the keyring
(`true` on a reachable backend; unavailable/nil/error → `false`); `Set`/`Delete` touch only the
keyring and map unavailable/empty/too-large errors to the `settings/ports` sentinels.

## Profile UI boundary

`internal/ui.ProfilesService` is a thin bound service over `settings/app` for the profile catalog
and secret status. Secret values are write-only: no method returns a value. Methods:
`GetProfiles() (ProfilesSnapshot, error)`, `CreateProfile(input ProfileInput) (EngineProfile,
error)`, `UpdateProfile(input ProfileInput) (EngineProfile, error)`, `DeleteProfile(kind, id)
error`, `SetSecret(ref, value) (SecretStatus, error)`, `ClearSecret(ref) (SecretStatus, error)`.

DTOs: `ProfilesSnapshot{Profiles []EngineProfile, Engines []EngineDescriptor, KeyringAvailable
bool}` (snapshot-level keyring probe, independent of profiles); `EngineProfile{ID, Type, Engine,
Endpoint, Model, SecretRef (derived read-only: `LILY_<TYPE>_<ID>`), HasSecret, KeyringStored,
KeyringAvailable, SecretSource (env|keyring|dotenv|none), Params map[string]any}`;
`EngineCapabilities{Streaming bool, Languages []string, Voices []string, SampleRates []int,
Formats []string, SoundTags []string, MaxContextTokens int}`; `ProfileInput{ID, Type, Engine,
Endpoint, Model string; Params map[string]any}` (no secret ref); `EngineDescriptor{ID, Type,
DisplayName, Description, Capabilities EngineCapabilities, Params []ParamSpec}`; `ParamSpec{Key,
Label, Help, Kind string; Required bool; Default any; Enum []ParamOption; Min, Max, Step
*float64}`; `SecretStatus` (the port type above).

`GetProfiles` returns all profiles (each with derived secret status and read-only derived
`secretRef`), the snapshot-level `keyringAvailable` (probed with a 2 s timeout, so a fresh install
with zero profiles still knows keyring reachability), and all registered engine descriptors of the
four kinds. Every descriptor includes `EngineDescriptor.Capabilities` (streaming, languages,
voices, sample rates, formats, sound tags, max context tokens); slice fields are always emitted as
JSON arrays (`[]`, never `null`), and `soundTags` are surfaced to the UI there. If a per-profile
`SecretStatus` lookup fails, that profile's secret metadata degrades to empty (`secretRef`
preserved, source `none`, flags false) and the snapshot still succeeds; list/descriptor errors
still fail `GetProfiles`. `CreateProfile`/`UpdateProfile` accept `ProfileInput` with no secret
reference and return the saved profile with fresh status (a status failure there is an error);
`DeleteProfile` surfaces `ErrProfileInUse` for referenced profiles and then runs the settings-service
derived-keyring cleanup on success (see Settings and profile storage ports).
`SetSecret`/`ClearSecret` remain ref-based and take the derived key name (the profile UI shows it
read-only), returning the fresh status (`env`/`dotenv`/`keyring`/`none`, `keyringStored`,
`keyringAvailable`). DTOs never carry secret values
([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)).

## Failure and cancellation

- Validation failures wrap the domain sentinels (`ErrInvalidNoiseSuppressionDb`,
  `ErrInvalidTTSPhraseLimitRunes`, `ErrInvalidAudioDevice`, `ErrProfileInUse`, profile
  validation errors through `EngineCatalog`); callers check with `errors.Is`.
- Secret operations never include the value in errors, statuses or logs; `Set`/`Delete` errors map
  to `ErrSecretStoreUnavailable`, `ErrEmptySecret`, `ErrSecretTooLarge`.
- Derived-keyring cleanup on profile delete is best-effort and never blocks or fails the request
  (see Settings and profile storage ports).
- `PreserveThinking` never blocks on a settings save (lock-free snapshot); the fallback read before
  the first load is bounded to 2 s. Voice capability snapshot reads also never block on a save;
  before the first load they return `ErrNotLoaded` and voice fails closed. A voice reconcile error
  after a settings commit is logged and never fails the settings write.
- `Load`/`Save` of `settings.json` and `profiles.json` use atomic writes (temp file + fsync +
  rename); a failed write leaves the previous file intact.

## Compatibility

- Legacy settings files: missing `noiseSuppression`/`noiseSuppressionDb` → `true`/15, missing
  `ttsPhraseLimitRunes` → 120, missing `preserveThinking` → `true`, missing
  `microphoneEnabled`/`lilyVoiceEnabled` → `true`, missing audio device IDs → `""`; explicit
  `false`/`0` preserved; explicit out-of-range values fail load with no silent clamp. Both
  capability booleans are always written on save.
- `profiles.json` remains v1; legacy `secret_ref` is ignored on load and omitted on save; `Save`
  sorts profiles by type then id.
- `config.json` is scalar only (`dbPath`, `logLevel`); legacy engine-profile keys are ignored.
- Old generic secret names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) and old keyring entries are
  not migrated or read for engine profiles; derived refs `LILY_<TYPE>_<ID>` are canonical.
- The app never writes `.env` or environment variables; `.env.example` is the tracked template.

## Verification and pending gates

- Profile and settings validation path: `EngineCatalog` via `Registry.ValidateProfile`; tests in
  `internal/settings` and adapter tests ([testing.md](../standards/testing.md)).
- Keyring smoke test (`LILY_KEYRING_SMOKE=1`) is manual and skipped in CI; non-Windows keyring is
  a stub returning `ErrUnavailable`.
- Voice capabilities: domain/app/UI/bootstrap tests cover defaults, legacy restore, explicit
  `false`, pointer DTO serialization, lock-free snapshot, update methods, cleanup preservation,
  `ErrNotLoaded`, fail-closed reads and post-write voice reconcile
  (`internal/settings`, `adapters/settings/file`, `internal/ui`, `internal/bootstrap`,
  `frontend/tests/settingsDraft.test.ts`, `settingsSave.test.ts`).
- Frontend-only profile switching (`frontend/tests/profileSwitch.test.ts`,
  `llmProfileSelector.test.ts`) needs no backend contract change.
- No other pending gates.

## References

- [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0018 TTS phrase limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0026 voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)
- [domain-model.md](domain-model.md), [engines.md](engines.md),
  [persistence.md](persistence.md), [conversation-contracts.md](conversation-contracts.md),
  [voice-contracts.md](voice-contracts.md), [ports.md](ports.md)
