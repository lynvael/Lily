# Settings, profiles and secrets contracts

Status: Current
Scope: settings and profile persistence contracts, neutral tool access, MCP server configuration,
agent preferences and instructions, validation and update semantics, preferences consumed by
other contexts, secret resolution precedence and derived names, keyring behavior, and the
profile/tools/MCP/instruction UI boundaries. Domain aggregates live in [domain-model.md](domain-model.md); engine descriptors
and registry validation in [engines.md](engines.md); MCP trust and budget decisions in
[ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md).

## Settings and profile storage ports

Settings and profile storage are JSON files written atomically (temp file, fsync, rename), so a
failed write leaves the previous file intact. `settings.json` holds settings, including the
agent fields `toolsEnabled` (the neutral global tool switch for all offered tools, including
built-in native and MCP tools, persisted under the compatibility JSON key `mcpEnabled`),
`mcpServerEnabled`, `mcpToolEnabled`, `mcpTrust` and ordered
`instructions`. `profiles.json`
version 1 has the shape `{"version":1,"profiles":[...]}`; a missing file loads an empty profile
catalog. Profile load rejects invalid JSON, a missing or unsupported version, duplicate keys,
derived-secret-reference collisions and invalid profiles; a legacy `secret_ref` field is ignored on
load and not written on save. Save sorts profiles by type then id and omits `secret_ref`.

The settings ports declare settings store load/save, profile store load/save, an engine catalog
that lists descriptors and validates profiles, secret sources `none`, `env`, `keyring` and
`dotenv`, a secret status (reference, has-secret, source, keyring-stored, keyring-available) and a
secret store with status, keyring availability, set and delete operations. The secret store
sentinels are unavailable store, empty secret and secret too large. The directed `enginecatalog`
adapter implements the catalog over the four registries and validates type, registered engine,
parameter schema and adapter validator.

The settings service validates profile create and update through the engine catalog and rejects
deleting a profile referenced by settings with `ErrProfileInUse`. On a successful delete it
best-effort removes the profile's derived keyring secret (detached 2 s timeout, warning on
failure; skipped when the profile is in use or validation or save fails). Keyring availability
delegates to the secret store (nil store reports false) and reaches the UI. Loading settings
clears missing profile references with warnings while preserving both voice capability flags.

## Settings validation and update semantics

- A missing settings file loads defaults, which materialize default generation parameters.
  Validation covers custom generation parameters and prompts, playback volume, TTS voice, noise
  suppression level `0..40`, microphone speech-start sensitivity `-80..0` dBFS (integer; both
  endpoints literal, `0` full scale, `-80` floor), dictation pauses, TTS phrase limit `20..1000`
  runes and opaque audio device IDs (trimmed, at most 256 runes; longer fails with
  `ErrInvalidAudioDevice`). Dictation pauses are integer milliseconds: `fragmentSilenceMs`
  `1..10000` (default `200`, `ErrInvalidFragmentSilenceMs`) and `sendSilenceMs` `1..60000`
  (default `2500`, `ErrInvalidSendSilenceMs`), with `sendSilenceMs >= fragmentSilenceMs`; each
  update validates its range and the cross-field rule against the other committed value.
  Validation never silently clamps. There is no settings-not-found sentinel.
- Legacy settings defaults: missing `noiseSuppression` and `noiseSuppressionDb` load as `true` and
  `15`; missing `micSensitivityDb` loads as `-50` (fresh settings also default `-50`); missing
  dictation pauses load as `fragmentSilenceMs = 200` and `sendSilenceMs = 2500` (fresh settings
  also default those values); missing `ttsPhraseLimitRunes` loads as `120`; missing
  `preserveThinking` loads as `true`; missing `bargeIn` loads as `true` (fresh settings also
  default true); missing `microphoneEnabled` and `lilyVoiceEnabled` load as `true`; missing audio
  device IDs load as empty strings; missing `toolsEnabled` (or legacy `mcpEnabled`) loads as
  `true`; missing MCP server/tool switches load as enabled; missing MCP trust loads empty;
  missing instructions load empty. Explicit `false` and `0` are preserved. Out-of-range noise
  suppression, microphone sensitivity, dictation pauses and phrase limit fail load with their
  domain sentinels; there is no silent clamp. Both capability booleans and both dictation pauses
  are always written on save.
- Backend update methods are immediate, with no server-side debounce. `UpdateFragmentSilenceMs`
  and `UpdateSendSilenceMs` reject non-integer/out-of-range values and cross-field violations
  (`fragmentSilenceMs > sendSilenceMs` or `sendSilenceMs < fragmentSilenceMs`). The frontend
  debounces settings edits by 300 ms before calling the settings service, except the two voice
  capability switches and the chat composer global LLM profile selector, which flush immediately
  through the serialized settings queue and grouped default-model update. The selector is a
  frontend presentation of the same default-model update; there is no backend, API or schema
  change ([frontend.md](../standards/frontend.md)). Playback volume applies to playback
  immediately while being persisted through the debounced update. Noise suppression applies live
  through the echo capture-reader poll (about 100 ms). Speech-start sensitivity applies live to
  the next speech-start decision from committed capture preferences without restarting capture or
  resetting VAD/segmenter. Dictation pauses apply to the next draft and are frozen for the active
  draft. Profiles save immediately, without debounce.
- A reply or voice turn reads the active default model profile at turn start. There is no
  profile-switch coordination API, so an already-running capture may produce a turn that reads the
  previous profile; this is an accepted frontend race.
- `config.json` holds the scalar keys `dbPath` and `logLevel` plus the optional `mcpServers`
  section; engine profiles and profile secrets are not read from it and legacy keys are ignored
  ([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md)).
- Partial default-model updates merge over the default generation parameters: a nil field takes
  the default, an explicit zero is preserved, and an explicit empty stop list overrides the
  default. The UI only maps its DTO to this patch; defaults and merge rules belong to settings.

## MCP server configuration

`config.json` keeps its path and scalar loading; its optional `mcpServers` object is read and
validated separately. A missing file or missing/null section means no servers; a missing file is
not an error. A file-level size/read/parse error or a non-object `mcpServers` value is a manual
reload error (a parse error also fails scalar loading at startup). Per-server validation failures
are reported on that server entry and never block other servers. At most 32 servers are allowed; server IDs match `^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`.
Unknown server fields, `secretRef` and OAuth fields are rejected. Only the Journal log-level
writer touches the file; it preserves `mcpServers` verbatim, and the app never writes server
definitions.

- **stdio servers** (`type: "stdio"`) require a trimmed non-empty command (bound size, no NUL),
  at most 64 args (each bounded, no NUL), and optional `env` (at most 64 entries; keys match
  `^[A-Za-z_][A-Za-z0-9_]*$` within a byte bound; values bounded, no NUL). They reject `url`
  and `headers`. Command resolution and the child environment boundary are owned by
  [ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md): commands run with user
  permissions, are not sandboxed, and inherit an allowlist of the parent environment including
  an unpinned parent `PATH` plus configured env.
- **HTTP servers** (`type: "http"`) use Streamable HTTP with a normalized `url` (https, or http
  only for `localhost`/loopback hosts; no URL credentials or fragment; bounded size; default
  port removed; empty path `/`) and optional `headers` (at most 64 entries; valid token names;
  bounded values without CR/LF or control characters except tab, trimmed; case-insensitive
  duplicates and transport-managed headers rejected). They reject `command`, `args` and `env`.
- **Fingerprint and trust.** The SHA-256 fingerprint covers normalized type, command, args, env
  values, URL and header values; unrelated configuration keys such as `logLevel` are excluded.
  A server never starts until the saved trust map holds its exact current fingerprint. Any
  configuration change, including env/header values, revokes trust, stops the old session and
  removes its tools; the new version needs fresh confirmation. Trust revocation removes the
  saved entry; if that save fails, the in-memory revocation keeps the server denied until restart
  and the failure is surfaced. Manual reload keeps working servers on invalid input; lifecycle
  and startup rules are in [runtime.md](runtime.md#startup-and-shutdown), dispatch denial in
  [conversation-contracts.md](conversation-contracts.md#reply-lifecycle-and-tool-loop).
- **Plaintext exception and safe display.** MCP `env` and `headers` values are stored plaintext
  in `config.json` only — the single exception to the profile secret rule. Validation errors,
  runtime errors, logs and UI snapshots never expose those values or URL credentials/query
  values: the UI receives only command, args, env/header key names, a sanitized URL and the
  fingerprint; errors are redacted and bounded. Profile secrets keep the rules in
  [Secret resolution](#secret-resolution).

## Agent preferences and instructions

- Tool access: the neutral global switch `toolsEnabled` defaults to `true` and gates all offered
  tools, including built-in native and MCP tools. Its process-local `Generation` starts at 0 and
  advances only on committed transitions of the switch (a successful save that changes the value,
  or a reload that changes it); no-op and failed saves leave the switch and generation unchanged.
  The committed snapshot is published lock-free; before the first load it reports not loaded and
  consumers fail closed.
- MCP switches: per-server and per-tool maps apply to MCP tools only (native tools have no
  per-tool switch or permission setting) and store explicit `true`/`false`; a missing server or
  tool entry means enabled. Maps are bounded to 256 entries; keys and trust
  fingerprints are trimmed UTF-8 identifiers (≤128 bytes), trust maps server IDs to
  fingerprints; violations fail restore with `ErrInvalidMCPPreference`.
- Instructions are an ordered list of at most 64 named entries with unique IDs: trimmed name
  1–100 runes, trimmed content 1–16384 UTF-8 bytes and an enabled flag; ID is a trimmed
  non-empty UTF-8 identifier ≤128 bytes. Validation returns `ErrInvalidInstruction`; updating or
  deleting an unknown ID returns `ErrInstructionNotFound`; reordering requires an exact
  permutation of the existing IDs or returns `ErrInvalidInstructionOrder`.
- Mutations are immediate and atomic through the settings aggregate: the create/update/delete/
  reorder, global tool switch and MCP switch/trust methods validate, save and publish; a failed
  save leaves the previous state and published snapshot intact. Successful load and commits
  publish lock-free committed snapshots for consumers (`preserveThinking`, voice capabilities,
  tool access, MCP preferences and instructions).

## Preferences consumed by other contexts

Consumer contexts declare their own preference ports so they do not import settings.
`ProfileProvider.ActiveModelProfile` and `ReplyPreferences.PreserveThinking` are implemented by
the directed `conversationprefs` adapter over settings. Preserve-thinking reads a committed
lock-free atomic snapshot so a reply never stalls behind a settings save; only before the first
load does it fall back to a bounded read with a 2 s bound, and read errors wrap as
`bootstrap: preserve thinking preference: %w`. A nil or missing reply-preferences implementation
defaults to true (preserve). Preserve thinking defaults to true, legacy files missing it load as
true, an explicit false is kept, and a change applies from the next reply. Conversation read
timing and replay semantics belong to
[conversation-contracts.md](conversation-contracts.md).

Tool access is read from the same committed lock-free snapshot. Before the first load it reports
not loaded and the tool pool offers and executes no tools (fail closed). The UI
tools backend is the standard-library `internal/toolprefs` coordinator, consumed only by
bootstrap wiring: it serializes neutral switch saves and, after each successful settings save,
asks the MCP runtime to reconcile; reconcile errors are logged and never fail the save. The MCP
runtime reads the neutral access snapshot and MCP preferences read-only, owns per-server/per-tool
switches and trust, reconciles its runtime sessions on `ReconcileTools` and MCP changes, and
never writes the global switch. Switching the global switch off revokes reply bindings and stops
MCP sessions; switching it back on creates a new generation that does not revive calls captured
from an earlier reply; native tools need no trust confirmation. Tool execution and binding rules
live in
[conversation-contracts.md](conversation-contracts.md#reply-lifecycle-and-tool-loop);
decisions:
[ADR-0036 neutral global tool access](../decisions/0036-neutral-global-tool-access.md),
[ADR-0037 tool pool package](../decisions/0037-toolpool-package.md).

Ordered enabled instructions are read through Lily's system-instructions port once per send
before any message is written. The directed `lily` adapter reads the snapshot; before the first
load it falls back to a settings read, and a read error fails the send without writing. Only enabled instructions are passed; ordering,
trimming and prompt composition belong to
[domain-model.md](domain-model.md#context-lily-core) and
[conversation-contracts.md](conversation-contracts.md#sendmessages-use-case). Changes apply
from the next reply and are never stored in dialogue.

Voice capabilities and capture preferences read the same committed lock-free snapshot: microphone
and Lily voice switches, barge-in, speech-start sensitivity and both dictation pauses are
published on load and every successful commit together with preserve-thinking and never take the
writer lock. The directed `audioprefs` adapter reads them; before the first load it reports a
not-loaded error, and voice treats capability read errors and not-loaded as disabled (fail
closed). Capture preference read errors keep the last known barge-in, sensitivity and dictation
pauses; before the first successful read voice uses barge-in off, sensitivity `-50` and dictation
pauses `200`/`2500`. Reads are bounded by a 2 s context where a settings read can block. The two voice capability writes from the UI settings backend
are delegated through a UI decorator to the standard-library `internal/voiceprefs` coordinator;
all other settings writes go to settings directly. After a successful microphone or Lily voice
switch commit, with the writer lock already released, the coordinator synchronously asks the
voice backend to reconcile preferences; the unavailable voice backend in `internal/voice/app`
(no UI or settings imports) is a no-op, and reconcile errors are logged without failing
persistence
([ADR-0026 voice capabilities, playback suppression and
metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
[ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).

Lily consumes settings through its own interruption-settings port: at draft speech onset it
snapshots the decision profile id, decision instructions, main system prompt and retort prompt;
a change applies from the next draft. Voice reads no arbiter settings. Stored arbiter prompts
are trimmed to at most 8000 runes; empty values resolve inside Lily to its defaults, which are
also exposed read-only to the UI. Conversation replies receive their effective prompt through the
per-turn composer created by Lily's send path, applied under the service admission lock and never
persisted ([ADR-0024 one Lily entity](../decisions/0024-one-lily-entity.md),
[barge-in.md](barge-in.md)).

## Secret resolution

The platform secret store separates the OS credential-store port (get, set, delete; a missing
entry is not-found and an unavailable backend is unavailable) from the store that resolves
references and reports status. The platform package imports neither engines nor any context; the
directed `enginesecrets` and `settingssecrets` adapters adapt it for engines and for settings.

A secret reference is a name in environment-variable form matching
`^[A-Za-z_][A-Za-z0-9_]{0,127}$`. Engine profiles use derived references `LILY_<TYPE>_<ID>`
(type `LLM`/`STT`/`TTS`/`DECISION`, id uppercased, `-` replaced by `_`); status, set and clear
stay reference-based and take that derived name. Resolution precedence is process environment,
then OS keyring, then `.env`; empty values count as absent. `.env` is gitignored and only
`.env.example` is tracked; process environment remains fallback and override.

A missing entry returns a not-found error; `enginesecrets` maps it to the engine secret-not-found
sentinel, which build treats as an empty secret (no `Authorization` header): local and keyless
engines work, while remote endpoints fail authentication at the provider. Other resolver errors
wrap secret-resolve. Old generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) and old keyring
entries are not migrated or read for engine profiles. Profile secrets are unchanged by MCP: the
plaintext MCP `env`/`headers` values exist only in `config.json` and never enter keyring,
profiles, logs or the UI ([ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md)).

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

## Tools, MCP and instruction UI boundary

`ToolsService` is a thin bound boundary over the neutral tools backend (`internal/toolprefs`
coordinator): `GetToolsEnabled` returns the committed bool and fails before load; `SetToolsEnabled`
persists and returns the committed bool. Peer reconcile failures never fail the save and are
logged by the coordinator. The Tools tab uses this service independently of the MCP snapshot.

`MCPService` is a thin bound boundary over the MCP backend (the directed `mcpui` adapter over the
MCP supporting runtime): read snapshot, manual reload, confirm trust with ID and fingerprint,
reconnect, and set server/tool switches. It owns no global switch, exposes no legacy setter and
the snapshot carries no global flag
([ADR-0037](../decisions/0037-toolpool-package.md)). The snapshot
carries the last reload/revocation error and servers sorted by ID with type,
status (`invalid`, `untrusted`, `disabled`, `connecting`, `connected`, `error`; future statuses
remain readable as text), enabled, trusted, active, fingerprint, safe description (command,
args, env key names, sanitized URL, header key names; slice fields always `[]`), safe sanitized
error text and tools (ID, name, optional title/description, enabled, available). Env/header
values and URL credentials/query/fragment never cross the boundary. Input shape errors wrap
`ErrInvalidMCPRequest`; stale trust fingerprints and unknown servers/missing valid config are
rejected. `ReloadMCP` returns the snapshot with a reload error for configuration/revocation
problems rather than hiding working servers.

`InstructionsService` is a thin bound boundary over settings instructions: list, create, update,
delete and reorder, returning the updated ordered list after each mutation. DTOs carry ID, name,
content and enabled only; IDs are server-generated. Update/delete/update with a blank ID wrap
`ErrInvalidInstructionRequest`; validation, missing-ID and ordering errors come from the settings
aggregate. No operation returns secret or agent-file content beyond the ordered instructions.

## Failure and cancellation

- Validation failures wrap the domain sentinels (invalid noise suppression, invalid microphone
  sensitivity, invalid phrase limit, invalid audio device, profile in use, profile validation
  through the engine catalog); callers check with `errors.Is`.
- Secret operations never include the value in errors, statuses or logs; set and delete errors map
  to unavailable store, empty secret and secret too large.
- Derived-keyring cleanup on profile delete is best-effort and never blocks or fails the request.
- Preserve-thinking never blocks on a settings save; the pre-load fallback read is bounded to 2 s.
  Voice capability snapshot reads never block on a save; before the first load they return
  not-loaded and voice fails closed. A reconcile error after a settings commit is logged by the
  voice-preferences coordinator and never fails the settings write. Tool switch reads fail closed
  before load; a reconcile error after a committed tool switch save is logged by the
  tool-preferences coordinator and never fails the settings write.
- Settings and profile saves are atomic; a failed write leaves the previous file intact.
- MCP configuration validation and runtime errors never contain env/header values or URL query
  secrets; errors are redacted and bounded. Manual reload preserves working servers on invalid
  input. A failed trust-revocation save leaves the server denied in memory until restart and
  surfaces the error.
- Instruction validation returns the settings sentinels; a failed save leaves committed settings
  and snapshots unchanged.

## Compatibility

- Legacy settings files: missing noise suppression and level load as true and 15; missing
  microphone sensitivity as `-50`; missing dictation pauses as `fragmentSilenceMs = 200` and
  `sendSilenceMs = 2500`; missing TTS phrase limit as 120; missing preserve-thinking as true;
  missing voice capability switches as true; missing audio device IDs as empty strings. Explicit
  false and zero are preserved; explicit out-of-range or cross-field-invalid values fail load with
  no silent clamp. Both capability booleans and both dictation pauses are always written on save.
- `profiles.json` remains version 1; legacy `secret_ref` is ignored on load and omitted on save;
  save sorts profiles by type then id.
- `config.json` holds `dbPath`, `logLevel` and optional `mcpServers`; legacy engine-profile
  keys are ignored, and a missing `mcpServers` section means no servers.
- Missing tool access, MCP switches/trust and instructions in older `settings.json` files load
  with their defaults (global tool switch enabled, missing server/tool switches enabled, no
  trust, empty instructions); the global switch keeps the compatibility JSON key `mcpEnabled`.
- Old generic secret names and old keyring entries are not migrated or read for engine profiles;
  derived references are canonical. MCP plaintext env/headers are not secret-store entries.
- The app never writes `.env` or environment variables; `.env.example` is the tracked template.

## Verification and pending gates

- Automated coverage exercises settings and profile validation through the engine catalog and
  registry, atomic storage, defaults, legacy restore, explicit false and zero, dictation pause
  bounds, cross-field validation and next-draft freezing, pointer serialization, lock-free
  snapshots including capture preferences, update methods, neutral tool access generation commit
  semantics, keyring
  cleanup, not-loaded fail-closed reads, post-write voice reconcile, tool-preferences save
  serialization and reconcile-failure isolation, tool pool access gate, opaque source bindings
  and dispatch revocation, MCP read-only access/runtime reconcile, and frontend-only profile
  switching; MCP
  configuration validation/redaction, trust/fingerprint persistence, reload/revocation, MCP
  preference and instruction limits, built-in tool catalog presentation, ToolsService committed
  bool, and MCP/instruction UI service mapping
  ([testing.md](../standards/testing.md), [frontend-state.md](../standards/frontend-state.md)).
- Real third-party MCP servers (stdio and remote HTTP), real Windows clipboard/application
  launch/system probe behavior, native desktop UI smoke and real-provider tokenization remain
  manual/unverified; live server behavior, encoding and latency cannot be proven by local
  fixtures. The evidence required is a smoke run against representative servers and a live UI
  review; the consequence of drift is server-specific connection/tool failures or token-estimate
  differences handled at runtime.
- Keyring smoke testing (`LILY_KEYRING_SMOKE=1`) is manual and skipped in CI; non-Windows keyring
  is a stub returning unavailable.

## References

- [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0018 TTS phrase limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0026 voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0029 MCP tools and system instructions](../decisions/0029-mcp-tools-and-system-instructions.md),
  [ADR-0030 MCP supporting runtime](../decisions/0030-mcp-supporting-runtime.md),
  [ADR-0031 strict composition boundaries](../decisions/0031-hybrid-composition-boundaries.md),
  [ADR-0035 native desktop tools](../decisions/0035-native-desktop-tools.md),
  [ADR-0036 neutral global tool access](../decisions/0036-neutral-global-tool-access.md),
  [ADR-0037 tool pool package](../decisions/0037-toolpool-package.md),
  [ADR-0038 manual microphone sensitivity](../decisions/0038-manual-microphone-sensitivity.md),
  [ADR-0039 continuous voice draft](../decisions/0039-continuous-voice-draft.md)
- [domain-model.md](domain-model.md), [engines.md](engines.md),
  [persistence.md](persistence.md), [conversation-contracts.md](conversation-contracts.md),
  [voice-contracts.md](voice-contracts.md), [ports.md](ports.md)
