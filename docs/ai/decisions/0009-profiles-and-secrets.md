# ADR-0009: Engine Profiles in the App and OS Keyring Secrets

Status: Accepted (2026-12-23); amended 2026-12-24 — derived secret references, keyring availability
probe and delete cleanup, per-profile status degradation, two-state boolean params, capabilities
DTO; amended 2026-12-30 — `config.json` also carries the MCP server section with plaintext
env/headers (MCP-only exception, [ADR-0029](0029-mcp-tools-and-system-instructions.md)); profile
secrets unchanged
Date: 2026-12-23
Amended: 2026-12-30
Deciders: owner

## Context

Engine profiles (LLM, STT, TTS) lived in `config.json` next to scalar settings, and secrets lived in `.env` or process environment variables. The owner changed both:

- Profiles must be managed inside the application (create/edit/delete with validation and schema-driven parameter forms), not by hand-editing JSON. The UI must never see secret values — only their presence and source.
- Secrets must be stored in the OS keyring. `.env` and the environment stay as an explicit fallback/override, but the normal path is entering a key in the app.
- `config.json` must shrink to scalar runtime settings; engine profiles and the arbiter
  selection are not config-file data anymore. There is no migration from the legacy config.
  (Amended 2026-12-30: the MCP server section is the only non-scalar config data;
  [ADR-0029](0029-mcp-tools-and-system-instructions.md).)
- The same profile catalog must cover every engine kind, including the new `decision` profile type used by the barge-in arbiter ([ADR-0010](0010-decision-model-arbiter.md)).
- Amendment (2026-12-24): profiles must not store or let the user edit a secret reference. The owner made the secret reference derived from the profile type and id, so each profile maps deterministically to one key name and the form no longer exposes a reference field.
- Amendment (2026-12-24, audit fixes): keyring reachability must be known even on a fresh install with zero profiles (snapshot-level `KeyringAvailable` probe); deleting a profile removes its derived keyring credential; a failed per-profile secret status must not fail the profile snapshot; boolean profile params are two-state (`unset = false`); the UI receives complete static engine capabilities including sound tags.
- Amendment (2026-12-24, audit fixes): `KeyringAvailable` is an explicit probe (`LILY_KEYRING_PROBE`; a missing probe entry means reachable, nil/unavailable/other error means unreachable) and `SecretStore` exposes it; after a successful catalog commit `DeleteProfile` best-effort deletes the derived keyring entry while `context.Canceled` from the caller does not abort the cleanup; `ProfilesService.GetProfiles` probes the keyring with a 2 s timeout and degrades a failed per-profile `SecretStatus` to empty metadata (source `none`, `secretRef` preserved); `EngineDescriptor` carries `capabilities` (`streaming`, `languages`, `voices`, `sampleRates`, `formats`, `soundTags`, `maxContextTokens`, slices always `[]`), so `SoundTags` are surfaced to the UI; `denoise`/`preprocess_prompt` are schema-default-`false` two-state booleans sent explicitly (`false`/`true`) in requests.

## Decision

**Scalar `config.json` plus MCP servers (amended 2026-12-30).** `internal/platform/config` loads
`Config{DBPath, LogLevel}` from `<configDir>/config.json` with `.env`/environment overrides
(`LILY_DB_PATH`, `LILY_LOG_LEVEL`; precedence config JSON < `.env` < process environment). A
missing config file is not an error. Unknown keys — including the legacy `engines.*` arrays and
`arbiterProfileId` — are ignored; there is no migration and no warning-driven import.
`config.example.json` contains only `dbPath` and `logLevel`. Empty `dbPath` resolves to
`<configDir>/lily.db`. Amendment: the same `config.json` may also hold the validated `mcpServers`
section for stdio and Streamable HTTP MCP servers; its plaintext env/headers are the only secret
exception and app paths still never write that section
([ADR-0029](0029-mcp-tools-and-system-instructions.md)). Engine profiles and profile secret
references stay out of `config.json`.

**Profile catalog as a second `settings` aggregate.** `settings/domain/profile.go` declares `ProfileCatalog` separately from `Settings`; `EngineProfile` is an alias of `engines.Profile`. A catalog is keyed by `(type, id)`:

- `id` matches `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$` and is unique within a type; `engine` is non-empty; `type` must pass `engines.EngineType.Validate()` (`llm`, `stt`, `tts`, `decision`); `params` is normalized to a JSON object (`{}` when empty/null), anything else is rejected.
- **Derived secret references (amendment 2026-12-24).** `engines.Profile` has no `secret_ref` field. The secret reference is computed as `Profile.SecretRef()` = `engines.SecretRefFor(Type, ID)` = `LILY_<TYPE>_<ID>`: the type uppercased (`LLM`, `STT`, `TTS`, `DECISION`) and the id uppercased with `-` replaced by `_`. Examples: `llm/openai-main` → `LILY_LLM_OPENAI_MAIN`, `stt/openai-stt` → `LILY_STT_OPENAI_STT`, `tts/omnivoice-local` → `LILY_TTS_OMNIVOICE_LOCAL`, `decision/jev-arbiter` → `LILY_DECISION_JEV_ARBITER`. The derived name matches the platform secret-name pattern (`^[A-Za-z_][A-Za-z0-9_]{0,127}$`) because the id is restricted.
- `Add`/`Update` reject derived secret-reference collisions across the whole catalog (for example `foo-bar` vs `foo_bar`, or case variants of an id that normalize to the same name) with `ErrInvalidProfile`; duplicate `(type, id)` → `ErrDuplicateProfile`.
- Validation errors: `ErrInvalidProfile`, `ErrDuplicateProfile`, `ErrProfileNotFound` (`ErrInvalidSecretRef` remains for secret operations with an empty ref).
- `RestoreProfileCatalog` rebuilds and validates a catalog from persisted profiles; `Profiles()`, `List(kind)`, `Get(kind, id)`, `Add`, `Update`, `Delete`. Copies are returned to callers.

**Persistence: `profiles.json` v1.** Profiles are stored by `adapters/settings/file` (`NewProfileStore`) in `<configDir>/profiles.json` (`%APPDATA%\Lily\profiles.json`):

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
      "params": {}
    }
  ]
}
```

- A missing file yields an empty catalog (the file is not created until the first save).
- No `secret_ref` is written to `profiles.json`; the derived reference is not persisted. Older `profiles.json` files that contain `secret_ref` still load (the unknown JSON field is ignored) and the next Save writes the catalog without it — there is no migration.
- Load errors: invalid JSON, missing or unsupported `version`, duplicate `(type, id)`, derived-reference collisions, invalid profile fields. Save writes atomically (temp file in the same directory, then rename) and sorts profiles by type then id.

**Application service.** `settings/app.Service` owns one mutex, the `Settings` aggregate and the catalog:

- `Load(ctx)` (called by bootstrap after the DB is open and before services are created) loads settings and profiles, clears references to missing profiles with warnings (default model, STT, TTS, arbiter) and best-effort saves the cleaned settings.
- CRUD: `CreateProfile`/`UpdateProfile`/`DeleteProfile` (with `ListProfiles`/`GetProfile`/`ListEngines`) validate against the engine catalog (`ports.EngineCatalog`, implemented in bootstrap over the four registries via `Registry.ValidateProfile`) before saving; validation or save errors never change the in-memory state.
- Deleting a profile referenced by `defaultModel.llmProfile`, `sttProfile`, `ttsProfile` or `arbiterProfileId` fails with `*ProfileInUseError` wrapping `ErrProfileInUse`; `UsedBy` lists the settings fields.
- After a successful `DeleteProfile` catalog commit, `settings/app.Service` best-effort deletes the profile's derived keyring secret (`engines.SecretRefFor(kind, id)`) on a detached 2 s timeout (`secretCleanupTimeout`, `context.WithoutCancel`); a failure is logged as a warning and does not fail the delete. Cleanup is skipped on validation, in-use or save errors and when no secret store is configured. `KeyringAvailable(ctx)` delegates to the secret store (nil store → `false`).
- `SelectSTTProfile`/`SelectTTSProfile`/`SelectArbiterProfile` require a non-empty ID to exist in the catalog with the matching type (the arbiter requires a `decision` profile); empty clears the selection. `UpdateArbiterSystemPrompt`/`UpdateArbiterRetortPrompt` store the trimmed prompts.
- Secret operations delegate to `ports.SecretStore`: `SecretStatus`, `SetSecret`, `ClearSecret` (with nil store → `ErrSecretStoreUnavailable`). `ProfileLookup`/`WithProfileLookup` are removed; bootstrap factories resolve the profile via `settings/app.GetProfile` on every `Build`, so profile edits apply to the next message, voice turn or barge-in attempt without a restart.
- Secret resolution on engine build: `Registry.Build` resolves the derived reference `profile.SecretRef()` through `BuildDeps.Secrets`. A missing secret (`engines.ErrSecretNotFound`, mapped from `secrets.ErrNotFound` by `bootstrap.engineSecretResolver`) or a nil resolver yields an empty `BuildConfig.Secret` — no `Authorization` header is sent, so local/keyless engines work and remote endpoints fail authentication at the provider. Any other resolver error wraps `ErrSecretResolve`.

**Schema-driven engine params.** `internal/engines` adds `ParamKind` (`string`, `number`, `integer`, `boolean`, `enum`), `ParamSpec` (`key`, `label`, `help`, `kind`, `required`, `default`, `enum`, `min`, `max`, `step`), `Descriptor.Params`, `ValidateParams`, `Registry.ValidateProfile`, `WithProfileValidator` and `ErrInvalidProfileParams`. `ValidateParams` treats empty/null params as `{}`, rejects unknown keys, missing required keys and type/range/enum violations; numeric values must be finite (NaN/Inf rejected). `ParamBoolean` is two-state: a JSON boolean only, unset = `false`, no tri-state and no server default; adapters that send boolean fields send them explicitly (`false`/`true`). Each adapter registers a validator: `openai` LLM (`context_window` integer `1024..1 048 576`, default `16384`, step `1024`, added by [ADR-0014](0014-llm-context-budget.md); endpoint/model required), `openai` STT (`language`; endpoint/model required), `openai` TTS (`voice` default `alloy`, `instructions`; endpoint/model required), `omnivoice` TTS (fields and defaults as in [engines.md](../architecture/engines.md), endpoint without `/v1`, `duration` in `(0, 300]`; `denoise`/`preprocess_prompt` schema default `false` and explicit in requests; see item 22 of [product-decisions.md](../product-decisions.md)), `decisions` (endpoint/model required, `confidence_threshold` number `0..1`, default `0.5`, step `0.05`; later also `context_window` integer `1024..131072`, default `16384`, [ADR-0012](0012-decision-context-budget.md)). The UI builds profile forms from the descriptors: a boolean `Switch` defaults to `false` (no unset) and sends an explicit boolean; an optional enum's empty option shows `Default (<value>)` when the schema has a default or `Not set` otherwise.

**Settings fields.** `Settings` gains `arbiterProfileId` (decision profile; empty = no arbiter), `arbiterSystemPrompt` and `arbiterRetortPrompt`. Both prompts are trimmed, limited to 8000 runes (`ErrInvalidArbiterPrompt`) and are empty by default (built-in defaults); older `settings.json` files without the fields load as empty. `NewSettings` and `RestoreSettings` carry the new fields; persistence is `settings.json` in the config directory.

**Secrets: OS keyring with env/`.env` fallback.** `internal/platform/secrets` declares the `Keyring` port and `Store`:

- `NewStore(envFile, keyring, lookupEnv)`; `Resolve`, `Status`, `KeyringAvailable`, `Set`, `Delete`.
- Precedence `process env > keyring > .env`; empty values are treated as absent. A missing entry returns an error wrapping `ErrNotFound`.
- Engine secret references are the derived `LILY_<TYPE>_<ID>` names. `SecretStatus`/`SetSecret`/`ClearSecret` remain ref-based: the ref is the derived key name (for example `LILY_LLM_OPENAI_MAIN`), and the profile UI shows it read-only. Old generic names such as `OPENAI_API_KEY` or `OPENROUTER_API_KEY` and old keyring entries under them are not migrated and are not read for engine profiles; users re-enter the key per profile (keyring target `Lily/<derived ref>`) or set the derived environment/`.env` name.
- `Status` reports `HasSecret`, `Source` (`env`/`keyring`/`dotenv`/`none`), `KeyringStored` and `KeyringAvailable` without the value; an unavailable keyring is not an error (`KeyringAvailable=false`).
- `KeyringAvailable(ctx) bool` probes the keyring independently of profiles by reading a fixed valid ref (`LILY_KEYRING_PROBE`): `ErrNotFound` means the backend is reachable (`true`); a nil backend, `ErrUnavailable` or any other error reports `false`. The probe does not create or modify entries.
- `Set`/`Delete` operate on the keyring only; refs must match the secret-name regex; values must be non-whitespace and at most 2048 bytes (`ErrEmptySecret`, `ErrSecretTooLarge`, `ErrInvalidSecretID`). Secret values never appear in logs, errors or DTOs.
- Windows adapter `adapters/secrets/keyring`: Windows Credential Manager through `golang.org/x/sys/windows` (promoted from indirect to direct) with `advapi32` `CredWriteW`/`CredReadW`/`CredDeleteW`/`CredFree`; target name `Lily/<ref>`, `CRED_TYPE_GENERIC`, `CRED_PERSIST_LOCAL_MACHINE`, username `Lily`, UTF-8 blob; missing entry → `secrets.ErrNotFound`, any other failure → `secrets.ErrUnavailable`. `go-keyring` is not added. On non-Windows platforms the backend stub returns `ErrUnavailable`. A manual smoke test runs only with `LILY_KEYRING_SMOKE=1` (skipped in CI).
- `settings/ports.SecretStore` exposes `Status`/`KeyringAvailable`/`Set`/`Delete` with `ErrSecretStoreUnavailable`, `ErrEmptySecret`, `ErrSecretTooLarge`. `platform/secrets` imports neither contexts nor `engines`; bootstrap adapts the platform `Store` to both `engines.SecretResolver` (`engineSecretResolver`) and `settings/ports.SecretStore` (`secretStoreAdapter`). When the keyring is unavailable, profiles still resolve keys from env/`.env`; the UI shows the notice and disables keyring set/clear. Deleting a profile best-effort removes its derived keyring entry (`settings/app.Service.DeleteProfile`; detached 2 s timeout, warning on failure).
- `.env` and process environment remain fallback/override sources; the app never writes `.env`
  or environment variables. Profile secret rules are unchanged by the MCP plaintext exception
  ([ADR-0029](0029-mcp-tools-and-system-instructions.md)).

**UI contract.** A new bound service `ProfilesService` (`internal/ui/profiles_service.go`) provides `GetProfiles`, `CreateProfile`, `UpdateProfile`, `DeleteProfile`, `SetSecret`, `ClearSecret`. DTOs: `ProfilesSnapshot{profiles, engines, keyringAvailable}` (the snapshot-level keyring probe is independent of profiles and is filled with a 2 s timeout, so a fresh install with zero profiles still knows reachability), `EngineProfile` (fields plus the read-only derived `secretRef`, `hasSecret`, `secretSource`, `keyringStored`, `keyringAvailable`), `ProfileInput` (no secret reference: `id`, `type`, `engine`, `endpoint`, `model`, `params`), `EngineDescriptor` with `capabilities: EngineCapabilities{streaming, languages, voices, sampleRates, formats, soundTags, maxContextTokens}` (slice fields always emitted as `[]`, never `null`), `ParamSpec`, `ParamOption`, `SecretStatus`. A per-profile `SecretStatus` failure in `GetProfiles` degrades that profile to empty metadata (`secretRef` kept, source `none`, flags false) instead of failing the snapshot; list/descriptor errors still fail it. `CreateProfile`/`UpdateProfile` derive the secret reference from `type`/`id`; `DeleteProfile` best-effort clears the derived keyring entry; `SecretStatus`/`SetSecret`/`ClearSecret` remain ref-based (the ref is the derived key name). Secret values are write-only: `SetSecret` takes a value, every response returns only status. `SettingsService` DTO no longer carries profile lists; it adds `arbiterProfileId`, `arbiterSystemPrompt`, `arbiterDefaultPrompt`, `arbiterRetortPrompt`, `arbiterRetortDefaultPrompt` and methods `SelectArbiterProfile`, `UpdateArbiterSystemPrompt`, `UpdateArbiterRetortPrompt`.

**UI.** Settings gets an "Engine profiles" card grouped by LLM/STT/TTS/Decision with create/edit/delete (inline confirm) and "in use" errors, schema-driven parameter forms, a read-only derived key name in both create and edit modes (computed from type/id as they are typed; the profile form shows a key section once the derived name is valid and has no secret-reference input), and a write-only API key section per profile showing the source (env/`.env`/keyring/none), with Set/Replace/Clear, external-source override warnings and a keyring-unavailable notice derived from the snapshot-level `keyringAvailable` (works with zero profiles). Deleting a profile clears its derived keyring credential through Go. If a profile's engine has no registered descriptor in the snapshot, the form keeps its existing params, shows an inline error and disables saving. The arbiter selector lists only decision profiles. Both arbiter prompts show a read-only built-in preview, a custom textarea and "Reset to default". Values are written immediately by the profile service; settings edits keep the 300 ms auto-save debounce.

## Alternatives considered

- **Keep profiles in `config.json` and let the UI rewrite the file** — rejected: koanf round-trips lose formatting and unknown keys, one file mixes runtime scalars with mutable catalog data, and a versioned JSON schema with strict validation is simpler separately.
- **Migrate legacy `engines.*`/`arbiterProfileId` from `config.json` into `profiles.json`** — rejected: the layout is new, the old config has no `decision` profiles, and a silent one-time migration would keep stale credentials/model references alive; legacy keys are ignored and profiles are recreated in the app.
- **Use `github.com/zalando/go-keyring`** — rejected: another dependency for three Win32 calls; `golang.org/x/sys/windows` is already in the module graph and maps missing/unavailable errors explicitly.
- **Store secrets in a plaintext file in the app data directory** — rejected for engine profiles:
  OS keyring is the owner's requirement; `.env` remains the explicit fallback for scripting/CI.
  MCP server env/headers are a separate, bounded exception in `config.json`
  ([ADR-0029](0029-mcp-tools-and-system-instructions.md)).
- **Store profiles in SQLite** — rejected: profiles and settings are configuration next to `config.json`; SQLite holds history and the voice event spool.
- **Validate params only when an engine is built** — rejected: the UI must prevent invalid profiles and show schema fields; `Registry.ValidateProfile` validates at create/update and still validates at build.
- **Editable `secret_ref` per profile** — replaced (2026-12-24): a free-text reference allowed typos, shared keys across profiles and drift between the profile id and its key name; the derived `LILY_<TYPE>_<ID>` reference makes the association deterministic, removes the field from profiles and the form, and rejects catalog collisions.
- **Derive keyring availability only from per-profile statuses** — rejected: on a fresh install with zero profiles there is no status to read, so the UI could not tell the user the keyring is unavailable before they create a profile; a snapshot-level probe (`KeyringAvailable`, 2 s timeout in `ProfilesService`) answers independently of profiles. A failed per-profile status degrades to empty metadata so one bad credential read cannot hide the whole catalog.
- **Leave keyring credentials behind on profile delete** — rejected: the derived key name is deterministic (`LILY_<TYPE>_<ID>`), so a recreated profile with the same id would silently inherit the old key; best-effort cleanup after a successful commit keeps the catalog and keyring consistent (cleanup failures are logged and do not fail the delete).
- **Automatically migrate old secret names/keyring entries** — rejected: generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) cannot be mapped unambiguously to profile ids and guessing which key belongs to which profile is unsafe; old entries stay untouched and are not read for engine profiles — users re-enter keys per profile or set the derived env/`.env` name.

## Consequences

- Simpler: `config.json` holds runtime scalars plus the optional MCP server section; profiles
  are created and validated in the app; secret references are derived from the profile type/id
  (`LILY_<TYPE>_<ID>`) with no editable field or persisted `secret_ref`; keys are write-only and
  stored in the OS keyring; profile changes apply on the next build without restart; deleting a
  profile removes its derived keyring key; keyring reachability is known even with zero profiles;
  boolean params have one obvious meaning (`false`); the UI receives full static capabilities
  including sound tags.
- More complex: a `ProfileCatalog` aggregate with its own JSON store and atomic write; four registries + `engineCatalog`; schema specs and validators per adapter; `Keyring`/`Store`/`SecretStore` layers and DTOs; `ProfilesService` and the Settings UI; keyring availability handling (probe + degradation); profile-delete keyring cleanup; ID-pattern validation and derived-reference collision checks; resolver mapping of a missing secret to an empty value; capability DTO mapping with non-null arrays.
- Risks: there is no migration from legacy config or from old `secret_ref` values/keys (existing users recreate profiles and re-enter keys under the derived names); renaming or deleting a profile changes/removes its derived name, so a key must be entered again for a new id — deleting a profile permanently removes its keyring key (env/`.env` entries with the derived name remain untouched); the ID pattern (`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`) and collision rule restrict ids; a missing secret is not an error at build — a remote provider fails authentication at request time; keyring APIs differ per OS (only Windows is implemented, other platforms report unavailable until a backend is added); the keyring probe performs a credential read per `GetProfiles` (bounded by the 2 s timeout); env/`.env` can override a key stored in the keyring (the UI warns and shows the effective source); a profile whose engine descriptor is missing cannot be saved from the UI until its engine is registered again; two JSON files must be handled consistently.
- Tests: profile store round-trip/empty/missing/invalid/atomic save, legacy `secret_ref` load and drop on save, `ProfileCatalog` validation/CRUD/ID pattern/derived-reference collisions, `engines.SecretRefFor` derivation and legacy field ignore, settings app profile CRUD/in-use/selection/secrets delegation/cleanup on load/`KeyringAvailable` delegation/delete keyring cleanup, registry build resolving the derived ref (missing secret → empty secret, nil resolver, resolver error → `ErrSecretResolve`), secrets precedence/status/set/delete/errors/no-leak and `KeyringAvailable` probe (missing = reachable, nil/unavailable/other error = false), keyring Windows smoke (`LILY_KEYRING_SMOKE=1`) and non-Windows stub, `ValidateParams`/`Registry.ValidateProfile` (including non-boolean values, `unset = false`, NaN/Inf), adapter profile validators, explicit boolean request fields, `ProfilesService` DTOs (read-only derived `secretRef`, no `ProfileInput` secret field, no secret values, write-only, capabilities with array fields, snapshot `keyringAvailable`, degraded secret status, `DeleteProfile`), UI settings DTO, bootstrap wiring ([testing.md](../standards/testing.md)).

See [ADR-0010](0010-decision-model-arbiter.md),
[ADR-0029](0029-mcp-tools-and-system-instructions.md), [engines.md](../architecture/engines.md),
[ports.md](../architecture/ports.md), [persistence.md](../architecture/persistence.md),
[project-structure.md](../architecture/project-structure.md),
[frontend.md](../standards/frontend.md), [ui-ux.md](../design/ui-ux.md),
[product-decisions.md](../product-decisions.md).
