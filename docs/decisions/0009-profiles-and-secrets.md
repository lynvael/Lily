# ADR-0009: Engine Profiles in the App and OS Keyring Secrets

Status: Accepted (2026-12-23)
Date: 2026-12-23
Deciders: owner

## Context

Engine profiles (LLM, STT, TTS) lived in `config.json` next to scalar settings, and secrets lived in `.env` or process environment variables. The owner changed both:

- Profiles must be managed inside the application (create/edit/delete with validation and schema-driven parameter forms), not by hand-editing JSON. The UI must never see secret values — only their presence and source.
- Secrets must be stored in the OS keyring. `.env` and the environment stay as an explicit fallback/override, but the normal path is entering a key in the app.
- `config.json` must shrink to scalar runtime settings; engine profiles and the arbiter selection are not config-file data anymore. There is no migration from the legacy config.
- The same profile catalog must cover every engine kind, including the new `decision` profile type used by the barge-in arbiter ([ADR-0010](0010-decision-model-arbiter.md)).

## Decision

**Scalar `config.json` only.** `internal/platform/config` loads `Config{DBPath, LogLevel}` from `<configDir>/config.json` with `.env`/environment overrides (`LILY_DB_PATH`, `LILY_LOG_LEVEL`; precedence config JSON < `.env` < process environment). A missing config file is not an error. Unknown keys — including the legacy `engines.*` arrays and `arbiterProfileId` — are ignored; there is no migration and no warning-driven import. `config.example.json` contains only `dbPath` and `logLevel`. Empty `dbPath` resolves to `<configDir>/lily.db`.

**Profile catalog as a second `settings` aggregate.** `settings/domain/profile.go` declares `ProfileCatalog` separately from `Settings`; `EngineProfile` is an alias of `engines.Profile`. A catalog is keyed by `(type, id)`:

- `id` is non-empty and unique within a type; `engine` is non-empty; `type` must pass `engines.EngineType.Validate()` (`llm`, `stt`, `tts`, `decision`); `secret_ref` is empty or matches `^[A-Za-z_][A-Za-z0-9_]{0,127}$`; `params` is normalized to a JSON object (`{}` when empty/null), anything else is rejected.
- Validation errors: `ErrInvalidProfile`, `ErrInvalidSecretRef`, `ErrDuplicateProfile`, `ErrProfileNotFound`.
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
      "secret_ref": "OPENAI_API_KEY",
      "params": {}
    }
  ]
}
```

- A missing file yields an empty catalog (the file is not created until the first save).
- Load errors: invalid JSON, missing or unsupported `version`, duplicate `(type, id)`, invalid profile fields. Save writes atomically (temp file in the same directory, then rename) and sorts profiles by type then id.

**Application service.** `settings/app.Service` owns one mutex, the `Settings` aggregate and the catalog:

- `Load(ctx)` (called by bootstrap after the DB is open and before services are created) loads settings and profiles, clears references to missing profiles with warnings (default model, STT, TTS, arbiter) and best-effort saves the cleaned settings.
- CRUD: `CreateProfile`/`UpdateProfile`/`DeleteProfile` (with `ListProfiles`/`GetProfile`/`ListEngines`) validate against the engine catalog (`ports.EngineCatalog`, implemented in bootstrap over the four registries via `Registry.ValidateProfile`) before saving; validation or save errors never change the in-memory state.
- Deleting a profile referenced by `defaultModel.llmProfile`, `sttProfile`, `ttsProfile` or `arbiterProfileId` fails with `*ProfileInUseError` wrapping `ErrProfileInUse`; `UsedBy` lists the settings fields.
- `SelectSTTProfile`/`SelectTTSProfile`/`SelectArbiterProfile` require a non-empty ID to exist in the catalog with the matching type (the arbiter requires a `decision` profile); empty clears the selection. `UpdateArbiterSystemPrompt`/`UpdateArbiterRetortPrompt` store the trimmed prompts.
- Secret operations delegate to `ports.SecretStore`: `SecretStatus`, `SetSecret`, `ClearSecret` (with nil store → `ErrSecretStoreUnavailable`). `ProfileLookup`/`WithProfileLookup` are removed; bootstrap factories resolve the profile via `settings/app.GetProfile` on every `Build`, so profile edits apply to the next message, voice turn or barge-in attempt without a restart.

**Schema-driven engine params.** `internal/engines` adds `ParamKind` (`string`, `number`, `integer`, `boolean`, `enum`), `ParamSpec` (`key`, `label`, `help`, `kind`, `required`, `default`, `enum`, `min`, `max`, `step`), `Descriptor.Params`, `ValidateParams`, `Registry.ValidateProfile`, `WithProfileValidator` and `ErrInvalidProfileParams`. `ValidateParams` treats empty/null params as `{}`, rejects unknown keys, missing required keys and type/range/enum violations. Each adapter registers a validator: `openai` LLM (no params; endpoint/model required), `openai` STT (`language`; endpoint/model required), `openai` TTS (`voice` default `alloy`, `instructions`; endpoint/model required), `omnivoice` TTS (fields and defaults as in [engines.md](../architecture/engines.md), endpoint without `/v1`, `duration` in `(0, 300]`), `decisions` (endpoint/model required, `confidence_threshold` number `0..1`, default `0.5`, step `0.05`). The UI builds profile forms from the descriptors.

**Settings fields.** `Settings` gains `arbiterProfileId` (decision profile; empty = no arbiter), `arbiterSystemPrompt` and `arbiterRetortPrompt`. Both prompts are trimmed, limited to 8000 runes (`ErrInvalidArbiterPrompt`) and are empty by default (built-in defaults); older `settings.json` files without the fields load as empty. `NewSettings` and `RestoreSettings` carry the new fields; persistence is `settings.json` in the config directory.

**Secrets: OS keyring with env/`.env` fallback.** `internal/platform/secrets` declares the `Keyring` port and `Store`:

- `NewStore(envFile, keyring, lookupEnv)`; `Resolve`, `Status`, `Set`, `Delete`.
- Precedence `process env > keyring > .env`; empty values are treated as absent. A missing entry returns an error wrapping `ErrNotFound`.
- `Status` reports `HasSecret`, `Source` (`env`/`keyring`/`dotenv`/`none`), `KeyringStored` and `KeyringAvailable` without the value; an unavailable keyring is not an error (`KeyringAvailable=false`).
- `Set`/`Delete` operate on the keyring only; refs must match the secret-name regex; values must be non-whitespace and at most 2048 bytes (`ErrEmptySecret`, `ErrSecretTooLarge`, `ErrInvalidSecretID`). Secret values never appear in logs, errors or DTOs.
- Windows adapter `adapters/secrets/keyring`: Windows Credential Manager through `golang.org/x/sys/windows` (promoted from indirect to direct) with `advapi32` `CredWriteW`/`CredReadW`/`CredDeleteW`/`CredFree`; target name `Lily/<ref>`, `CRED_TYPE_GENERIC`, `CRED_PERSIST_LOCAL_MACHINE`, username `Lily`, UTF-8 blob; missing entry → `secrets.ErrNotFound`, any other failure → `secrets.ErrUnavailable`. `go-keyring` is not added. On non-Windows platforms the backend stub returns `ErrUnavailable`. A manual smoke test runs only with `LILY_KEYRING_SMOKE=1` (skipped in CI).
- `settings/ports.SecretStore` exposes `Status`/`Set`/`Delete` with `ErrSecretStoreUnavailable`, `ErrEmptySecret`, `ErrSecretTooLarge`. Bootstrap adapts `platform/secrets.Store` to it. When the keyring is unavailable, profiles still resolve keys from env/`.env`; the UI shows the notice and disables keyring set/clear.
- `.env` and process environment remain fallback/override sources; the app never writes `.env` or environment variables.

**UI contract.** A new bound service `ProfilesService` (`internal/ui/profiles_service.go`) provides `GetProfiles`, `CreateProfile`, `UpdateProfile`, `DeleteProfile`, `SetSecret`, `ClearSecret`. DTOs: `ProfilesSnapshot{profiles, engines}`, `EngineProfile` (fields plus derived `hasSecret`, `secretSource`, `keyringStored`, `keyringAvailable`), `ProfileInput`, `EngineDescriptor`, `ParamSpec`, `ParamOption`, `SecretStatus`. Secret values are write-only: `SetSecret` takes a value, every response returns only status. `SettingsService` DTO no longer carries profile lists; it adds `arbiterProfileId`, `arbiterSystemPrompt`, `arbiterDefaultPrompt`, `arbiterRetortPrompt`, `arbiterRetortDefaultPrompt` and methods `SelectArbiterProfile`, `UpdateArbiterSystemPrompt`, `UpdateArbiterRetortPrompt`.

**UI.** Settings gets an "Engine profiles" card grouped by LLM/STT/TTS/Decision with create/edit/delete (inline confirm) and "in use" errors, schema-driven parameter forms, and a write-only API key section showing the source (env/`.env`/keyring/none), with Set/Replace/Clear, external-source override warnings and a keyring-unavailable notice. The arbiter selector lists only decision profiles. Both arbiter prompts show a read-only built-in preview, a custom textarea and "Reset to default". Values are written immediately by the profile service; settings edits keep the 300 ms auto-save debounce.

## Alternatives considered

- **Keep profiles in `config.json` and let the UI rewrite the file** — rejected: koanf round-trips lose formatting and unknown keys, one file mixes runtime scalars with mutable catalog data, and a versioned JSON schema with strict validation is simpler separately.
- **Migrate legacy `engines.*`/`arbiterProfileId` from `config.json` into `profiles.json`** — rejected: the layout is new, the old config has no `decision` profiles, and a silent one-time migration would keep stale credentials/model references alive; legacy keys are ignored and profiles are recreated in the app.
- **Use `github.com/zalando/go-keyring`** — rejected: another dependency for three Win32 calls; `golang.org/x/sys/windows` is already in the module graph and maps missing/unavailable errors explicitly.
- **Store secrets in a plaintext file in the app data directory** — rejected: OS keyring is the owner's requirement; `.env` remains the explicit fallback for scripting/CI.
- **Store profiles in SQLite** — rejected: profiles and settings are configuration next to `config.json`; SQLite holds history and the voice event spool.
- **Validate params only when an engine is built** — rejected: the UI must prevent invalid profiles and show schema fields; `Registry.ValidateProfile` validates at create/update and still validates at build.

## Consequences

- Simpler: `config.json` is two scalars; profiles are created and validated in the app; keys are write-only and stored in the OS keyring; profile changes apply on the next build without restart.
- More complex: a `ProfileCatalog` aggregate with its own JSON store and atomic write; four registries + `engineCatalog`; schema specs and validators per adapter; `Keyring`/`Store`/`SecretStore` layers and DTOs; `ProfilesService` and the Settings UI; keyring availability handling.
- Risks: there is no migration from legacy config (existing users recreate profiles); keyring APIs differ per OS (only Windows is implemented, other platforms report unavailable until a backend is added); env/`.env` can override a key stored in the keyring (the UI warns and shows the effective source); two JSON files must be handled consistently.
- Tests: profile store round-trip/empty/missing/invalid/atomic save, `ProfileCatalog` validation and CRUD, settings app profile CRUD/in-use/selection/secrets delegation/cleanup on load, secrets precedence/status/set/delete/errors/no-leak, keyring Windows smoke (`LILY_KEYRING_SMOKE=1`) and non-Windows stub, `ValidateParams`/`Registry.ValidateProfile`, adapter profile validators, `ProfilesService` DTOs (no secret values, write-only), UI settings DTO, bootstrap wiring ([testing.md](../standards/testing.md)).

See [ADR-0010](0010-decision-model-arbiter.md), [engines.md](../architecture/engines.md), [ports.md](../architecture/ports.md), [persistence.md](../architecture/persistence.md), [project-structure.md](../architecture/project-structure.md), [frontend.md](../standards/frontend.md), [ui-ux.md](../design/ui-ux.md), [product-decisions.md](../product-decisions.md).
