# Settings, profiles and secrets contracts

Status: Current
Scope: settings and profile persistence contracts, validation and update semantics, reply
preferences consumed by other contexts, secret resolution precedence and derived names, keyring
behavior and the profile UI boundary. Domain aggregates live in
[domain-model.md](domain-model.md); engine descriptors and registry validation in
[engines.md](engines.md).

## Settings and profile storage ports

Settings and profile storage are JSON files written atomically (temp file, fsync, rename), so a
failed write leaves the previous file intact. `settings.json` holds settings. `profiles.json`
version 1 has the shape `{"version":1,"profiles":[...]}`; a missing file loads an empty profile
catalog. Profile load rejects invalid JSON, a missing or unsupported version, duplicate keys,
derived-secret-reference collisions and invalid profiles; a legacy `secret_ref` field is ignored on
load and not written on save. Save sorts profiles by type then id and omits `secret_ref`.

The settings ports declare settings store load/save, profile store load/save, an engine catalog
that lists descriptors and validates profiles, secret sources `none`, `env`, `keyring` and
`dotenv`, a secret status (reference, has-secret, source, keyring-stored, keyring-available) and a
secret store with status, keyring availability, set and delete operations. The secret store
sentinels are unavailable store, empty secret and secret too large. The engine catalog is
implemented over the four registries and validates type, registered engine, parameter schema and
adapter validator.

The settings service validates profile create and update through the engine catalog and rejects
deleting a profile referenced by settings with `ErrProfileInUse`. On a successful delete it
best-effort removes the profile's derived keyring secret (detached 2 s timeout, warning on
failure; skipped when the profile is in use or validation or save fails). Keyring availability
delegates to the secret store (nil store reports false) and reaches the UI. Loading settings
clears missing profile references with warnings while preserving both voice capability flags.

## Settings validation and update semantics

- A missing settings file loads defaults, which materialize default generation parameters.
  Validation covers custom generation parameters and prompts, playback volume, TTS voice, noise
  suppression level `0..40`, TTS phrase limit `20..1000` runes and opaque audio device IDs
  (trimmed, at most 256 runes; longer fails with `ErrInvalidAudioDevice`). There is no
  settings-not-found sentinel.
- Legacy settings defaults: missing `noiseSuppression` and `noiseSuppressionDb` load as `true` and
  `15`; missing `ttsPhraseLimitRunes` loads as `120`; missing `preserveThinking` loads as `true`;
  missing `bargeIn` loads as `true` (fresh settings also default true); missing
  `microphoneEnabled` and `lilyVoiceEnabled` load as `true`; missing audio device IDs load as
  empty strings. Explicit `false` and `0` are preserved. Out-of-range noise suppression and phrase
  limit fail load with their domain sentinels; there is no silent clamp. Both capability booleans
  are always written on save.
- Backend update methods are immediate, with no server-side debounce. The frontend debounces
  settings edits by 300 ms before calling the settings service, except the two voice capability
  switches and the chat composer global LLM profile selector, which flush immediately through the
  serialized settings queue and grouped default-model update. The selector is a frontend
  presentation of the same default-model update; there is no backend, API or schema change
  ([frontend.md](../standards/frontend.md)). Playback volume applies to playback immediately while
  being persisted through the debounced update. Noise suppression applies live through the echo
  capture-reader poll (about 100 ms). Profiles save immediately, without debounce.
- A reply or voice turn reads the active default model profile at turn start. There is no
  profile-switch coordination API, so an already-running capture may produce a turn that reads the
  previous profile; this is an accepted frontend race.
- `config.json` is scalar only (`dbPath`, `logLevel`); engine profiles are not read from it and
  legacy keys are ignored ([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)).
- Partial default-model updates merge over the default generation parameters: a nil field takes
  the default, an explicit zero is preserved, and an explicit empty stop list overrides the
  default. The UI only maps its DTO to this patch; defaults and merge rules belong to settings.

## Preferences consumed by other contexts

Consumer contexts declare their own preference ports so they do not import settings.
`ProfileProvider.ActiveModelProfile` and `ReplyPreferences.PreserveThinking` are implemented in the
composition root over settings. Preserve-thinking reads a committed lock-free atomic snapshot so a
reply never stalls behind a settings save; only before the first load does it fall back to a
bounded read with a 2 s bound, and read errors wrap as
`bootstrap: preserve thinking preference: %w`. A nil or missing reply-preferences implementation
defaults to true (preserve). Preserve thinking defaults to true, legacy files missing it load as
true, an explicit false is kept, and a change applies from the next reply. Conversation read
timing and replay semantics belong to
[conversation-contracts.md](conversation-contracts.md).

Voice capabilities read the same committed lock-free snapshot: microphone and Lily voice
switches are published on load and every successful commit together with preserve-thinking and
never take the writer lock. The bootstrap bridge reads them; before the first load it reports a
not-loaded error, and voice treats read errors and not-loaded as disabled (fail closed) and bounds
reads with a 2 s context. After a successful microphone or Lily voice switch commit, with the
writer lock already released, bootstrap synchronously asks the voice backend to reconcile
preferences; an unavailable voice backend is a no-op, and reconcile errors are logged without
failing persistence
([ADR-0026 voice capabilities, playback suppression and
metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)).

Lily consumes settings through its own interruption-settings port: at speech onset it snapshots
the decision profile id, decision instructions, main system prompt and retort prompt; a change
applies from the next barge-in attempt. Voice reads no arbiter settings. Stored arbiter prompts
are trimmed to at most 8000 runes; empty values resolve inside Lily to its defaults, which are
also exposed read-only to the UI. Conversation replies receive their effective prompt through the
per-turn composer created by Lily's send path, applied under the service admission lock and never
persisted ([ADR-0024 one Lily entity](../decisions/0024-one-lily-entity.md),
[barge-in.md](barge-in.md)).

## Secret resolution

The platform secret store separates the OS credential-store port (get, set, delete; a missing
entry is not-found and an unavailable backend is unavailable) from the store that resolves
references and reports status. The platform package imports neither engines nor any context;
bootstrap adapts it for engines and for settings.

A secret reference is a name in environment-variable form matching
`^[A-Za-z_][A-Za-z0-9_]{0,127}$`. Engine profiles use derived references `LILY_<TYPE>_<ID>`
(type `LLM`/`STT`/`TTS`/`DECISION`, id uppercased, `-` replaced by `_`); status, set and clear
stay reference-based and take that derived name. Resolution precedence is process environment,
then OS keyring, then `.env`; empty values count as absent. `.env` is gitignored and only
`.env.example` is tracked; process environment remains fallback and override.

A missing entry returns a not-found error; bootstrap maps it to the engine secret-not-found
sentinel, which build treats as an empty secret (no `Authorization` header): local and keyless
engines work, while remote endpoints fail authentication at the provider. Other resolver errors
wrap secret-resolve. Old generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) and old keyring
entries are not migrated or read for engine profiles.

Status reports the declared source (`env`, `keyring`, `dotenv` or `none`) without the value; an
unavailable keyring is not an error and reports keyring availability false. Keyring availability
probes the backend with a valid reference (`LILY_KEYRING_PROBE`): a missing probe entry means the
keyring is reachable; a nil backend, unavailable error or any other backend error reports false.
Set and delete touch only the keyring, reject whitespace-only values and values over 2048 bytes,
and never echo the value. The app never writes `.env` or environment variables; the template
`.env.example` is updated when names are documented. Secret values are never logged, never stored
in profiles on disk, and the UI receives statuses only. The keyring adapter uses Windows
Credential Manager; non-Windows is a stub returning unavailable, and its smoke test
(`LILY_KEYRING_SMOKE=1`) is manual and skipped in CI
([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)).

## Profile UI boundary

The profile service is a thin bound boundary over settings for the profile catalog and secret
status. Secret values are write-only: no operation returns a value. Operations cover reading the
snapshot, creating and updating profiles, deleting a profile, and setting or clearing a secret by
reference.

- The snapshot carries profiles, registered engine descriptors for all four kinds, and one
  snapshot-level keyring-availability probe (2 s timeout), so a fresh install with zero profiles
  still knows keyring reachability.
- A profile DTO carries identity, type, engine, endpoint, model, the derived read-only secret
  reference, has-secret, keyring-stored, keyring-available, secret source (`env`, `keyring`,
  `dotenv` or `none`) and parameters. Profile input has no secret reference.
- An engine descriptor carries identity, type, display name, description, capabilities and
  parameter specs; capabilities include streaming, languages, voices, sample rates, formats,
  sound tags and max context tokens.
- Every slice field in capabilities is emitted as a JSON array (`[]`, never `null`), and sound
  tags are surfaced there. Descriptor list errors fail the snapshot.
- If a per-profile secret status lookup fails, that profile's secret metadata degrades to empty
  (reference preserved, source `none`, flags false) and the snapshot still succeeds.
- Create and update return the saved profile with fresh status; a status failure there is an
  error. Delete surfaces profile-in-use for referenced profiles and then runs the derived-keyring
  cleanup described above. Set and clear take the derived reference, shown read-only by the
  profile UI, and return fresh status. DTOs never carry secret values.

## Failure and cancellation

- Validation failures wrap the domain sentinels (invalid noise suppression, invalid phrase limit,
  invalid audio device, profile in use, profile validation through the engine catalog); callers
  check with `errors.Is`.
- Secret operations never include the value in errors, statuses or logs; set and delete errors map
  to unavailable store, empty secret and secret too large.
- Derived-keyring cleanup on profile delete is best-effort and never blocks or fails the request.
- Preserve-thinking never blocks on a settings save; the pre-load fallback read is bounded to 2 s.
  Voice capability snapshot reads never block on a save; before the first load they return
  not-loaded and voice fails closed. A reconcile error after a settings commit is logged and never
  fails the settings write.
- Settings and profile saves are atomic; a failed write leaves the previous file intact.

## Compatibility

- Legacy settings files: missing noise suppression and level load as true and 15; missing TTS
  phrase limit as 120; missing preserve-thinking as true; missing voice capability switches as
  true; missing audio device IDs as empty strings. Explicit false and zero are preserved; explicit
  out-of-range values fail load with no silent clamp. Both capability booleans are always written
  on save.
- `profiles.json` remains version 1; legacy `secret_ref` is ignored on load and omitted on save;
  save sorts profiles by type then id.
- `config.json` is scalar only (`dbPath`, `logLevel`); legacy engine-profile keys are ignored.
- Old generic secret names and old keyring entries are not migrated or read for engine profiles;
  derived references are canonical.
- The app never writes `.env` or environment variables; `.env.example` is the tracked template.

## Verification and pending gates

- Automated coverage exercises settings and profile validation through the engine catalog and
  registry, atomic storage, defaults, legacy restore, explicit false, pointer serialization,
  lock-free snapshots, update methods, keyring cleanup, not-loaded fail-closed reads, post-write
  voice reconcile, and frontend-only profile switching
  ([testing.md](../standards/testing.md), [frontend-state.md](../standards/frontend-state.md)).
- Keyring smoke testing (`LILY_KEYRING_SMOKE=1`) is manual and skipped in CI; non-Windows keyring
  is a stub returning unavailable.
- No other pending gates.

## References

- [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0018 TTS phrase limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0026 voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)
- [domain-model.md](domain-model.md), [engines.md](engines.md),
  [persistence.md](persistence.md), [conversation-contracts.md](conversation-contracts.md),
  [voice-contracts.md](voice-contracts.md), [ports.md](ports.md)
