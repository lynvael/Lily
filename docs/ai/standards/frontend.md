# Frontend

Status: Current
Scope: frontend architecture — stack, module boundaries (strict FSD, pages-first), Wails bindings and build, the
Go contract, backend selection and mock parity, security and verification. State ownership,
concurrency, retry and recovery: [frontend-state.md](frontend-state.md). Visible behaviour, copy
and accessibility: [ui-ux.md](../design/ui-ux.md) and the screen documents
([chat](../design/chat.md), [settings](../design/settings.md), [voice](../design/voice.md),
[statistics](../design/statistics.md), [journal](../design/journal.md)). Business logic, data and
secrets live in Go; the frontend is presentation and local UI state. Screens: chat, settings (with
voice controls) and the separate Journal window.

## Stack

- TypeScript + React 19; Zustand 5 stores without provider wrappers, owned by the slice that owns
  their state; shadcn/ui copied
  into UI primitives; Tailwind CSS v4 CSS-first (`@theme`, Vite plugin, no `tailwind.config.*`);
  Vite. Visual language: [ui-ux.md](../design/ui-ux.md).
- Toolchain: Node.js 26, npm with committed lockfile (no bun/pnpm without a need); ESLint 10 flat
  config (ignores build output, dependencies, generated bindings); pure-module tests on the Node
  test runner; Vitest planned, not installed. TypeScript 5.x, moving to the 7.x native compiler
  after a toolchain check.
- `@wailsio/runtime` is pinned to the Wails CLI in lockstep (3.1.0;
  [libraries.md](libraries.md)). Markdown uses GFM with fence-language highlighting, raw HTML
  skipped and a safe-link URL transform. Recharts lives only in the lazy statistics-panel chunk;
  the main bundle stays free of Recharts.

## Module boundaries (FSD, pages-first)

Strict Feature-Sliced Design, pages-first
([ADR-0032](../decisions/0032-frontend-fsd-pages-first.md)); this supersedes the earlier FSD-lite
decision ([product-decisions.md](../product-decisions.md)).

- **Layers, top to bottom:** `app → pages → widgets → features → entities → shared`. Dependencies
  may skip layers but must point down. Slices on the same layer cannot import one another, and
  consumers use a slice's public index, never its internals. A layer directory exists only when
  it has content.
  - **app:** both window entry points, page mounting and long-lived event subscriptions.
  - **pages:** Chat, Settings and Journal composition and screen-specific behavior.
  - **widgets:** substantial autonomous blocks (for example the voice panel).
  - **features:** distinct user capabilities, not individual buttons.
  - **entities:** reusable domain models, state and presentation.
  - **shared:** domain-independent UI and utilities, styles and backend infrastructure.
- **Slice layout:** keep related files together at the slice root until a segment such as `ui` or
  `model` improves navigation. Zustand state and selectors stay with their owning slice; no
  global store directory. Stores hold state and selectors, no business rules. UI primitives hold
  shadcn primitives only; custom components go in shared components or inside a feature or
  higher slice.
- **Enforcement:** `npm run lint` runs ESLint and Steiger over `src`. Steiger checks
  higher-layer imports, cross-slice imports and public API sidesteps. Cycles are not checked,
  and direct imports from `shared` are allowed. Dependency details: [libraries.md](libraries.md).
- **Invariants:** switching pages does not interrupt or duplicate reply or voice subscriptions;
  Go contracts, mock/Wails selection and parity, existing state lifetimes and the lazy
  statistics chunk (Recharts only there) stay unchanged.
- State rules: stores hold selectors and no business rules; settings persist only through Go,
  never `localStorage`. Browser storage keys are limited to `lily.theme`, `lily.journal.bounds`,
  `lily.micIntentSequence` and `lily.chat.activityExpansion` (reply activity expansion: IDs and
  state only, never text or payloads). Statistics panel state is session-only.
- Bindings are generated JavaScript modules with JSDoc, not TypeScript, and are not committed;
  TypeScript DTO types mirror them and are checked against the Go UI DTOs. Service modules attach
  through an import glob with masks for chat, settings, profiles, voice, usage, journal, MCP,
  tools and instructions services (voice, usage and journal have fallbacks; missing MCP, tools or
  instructions bindings throw an actionable error); without generated bindings the project still
  compiles.
- Planned: feature integrations, integration state, a Wails wrapper layer and shared hooks. State
  rules: [frontend-state.md](frontend-state.md).

## Wails bindings and build

- Scaffold: `wails3 init -t react` (v3.1.0; JS variant `react-js`; `react-ts` accepted as a
  legacy suffix); the template provides `frontend/` and a root Taskfile; Vite wires the Wails
  plugin only when bindings exist (the plugin fails the build without them).
- `wails3 dev` / `wails3 build` generate JavaScript bindings. Generated code is not edited or
  committed (ignored); CI and builds generate it in place.
- **Multi-entry build (Journal window):** the Vite input emits main and journal HTML entries from
  the same embedded distribution tree (shared modules and CSS). The journal entry applies the
  stored theme (`lily.theme`, dark unless `"light"`) inline before React mounts to avoid a flash.
- The frontend distribution is embedded in the Go binary; a committed `.gitkeep` keeps embedding
  working on a clean clone (build output is ignored except that file; the Vite build recreates
  it). Server/headless mode is out of scope.
- Production build runs the TypeScript check then the production Vite build. The dev port comes
  from Wails (`WAILS_VITE_PORT`, default 5173 — avoids the Windows excluded port range that
  commonly covers 9245; `127.0.0.1`, `strictPort`, same fallback in Vite config).

## Backend selection and mock parity

- `initBackend()` (memoized) and `getBackend()` live in the backend library; the main entry
  awaits initialization before rendering and on failure renders the "Lily cannot start" screen
  with the error text. `getBackend()` throws before initialization.
- Selection rules: `VITE_BACKEND=wails` without bindings → an error with the hint
  `wails3 generate bindings`; `VITE_BACKEND !== "mock"` with generated bindings → the Wails
  backend; dev mode or `VITE_BACKEND === "mock"` → the in-memory mock imported dynamically (a
  separate lazy chunk absent from the production build); production without bindings and without
  `VITE_BACKEND=mock` → an error with the same hint (no silent mock).
- Mock parity policy: the mock mirrors Wails DTOs, validation and edge behaviour, does not
  persist data and is never in a production bundle. Its scenarios and seeds are owned by the design
  documents ([chat.md](../design/chat.md#browser-mock-mode),
  [statistics.md](../design/statistics.md#browser-mock-parity),
  [journal.md](../design/journal.md#browser-mock-flags)); contract points kept here:
  - mirrors the profile catalog (descriptors, schemas, full capabilities including LLM context
    window and sound tags, derived secret refs with collision checks, keyring/secret statuses,
    decision profiles and arbiter prompts, preserve-reasoning, capabilities defaulting true),
    settings validation including microphone sensitivity and dictation pauses, fake audio devices,
    automatic capture levels from one emitter (no duplicate ticker) with input dBFS and
    raw/processed source, continuous voice draft preview/countdown/recovery, stop
    playback, seeded one-dialogue artifacts/activity/statistics with
    paging past one history page (running tools only during a mock stream), and capability
    updates stopping mock capture or playback;
  - mirrors MCP snapshots (safe descriptions with key names and sanitized URLs, trust states,
    connection simulation, server/tool switches and manual reload errors), the independent
    neutral tools switch (separate load/save failure flags; the mock global switch gates MCP
    runtime and availability; the MCP snapshot carries no global switch) and
    ordered instructions CRUD/limits/order without persisting data;
  - ordered target-free `setMicIntent(sequence, enabled)` requires a positive safe-integer
    sequence, returns `false` at or below the high-water mark or when superseded, treats
    `enabled=false` as Off, and updates mock voice state and events; no conversation id exists;
    microphone-on is rejected when the microphone is disabled and monitor start when disabled;
  - `/slow` stays navigation-free; `/tool`, `/think`, `/tags`, `/fail` are ordinary
    single-dialogue triggers; `/new` and `create_conversation` are removed with conversations
    ([ADR-0028](../decisions/0028-one-lily-one-history.md)).
- Mock failure flags are set through `localStorage` values persisted as `1` (one value is
  described inline):

| Flag | Simulated failure or behaviour |
|---|---|
| `lily.chat.mockSendError=1` | send rejects (failed-send draft restore) |
| `lily.chat.mockHistoryError=1` | history read rejects |
| `lily.chat.mockFailPartial=1` | `/fail` streams partial text before failing |
| `lily.voice.mockStatusError=1` | voice status read fails |
| `lily.voice.mockStateError=1` | voice state reports an error |
| `lily.voice.mockDevicesError=1` | audio device list fails |
| `lily.voice.mockMonitorError=1` | microphone monitor start fails |
| `lily.voice.mockVolumeError=1` | live volume update fails |
| `lily.voice.mockStopPlaybackError=1` | stop playback fails |
| `lily.settings.mockLoadError=1` | settings load fails |
| `lily.settings.mockRefreshError=1` | post-write settings refresh fails |
| `lily.settings.mockSaveError=1` | capability save and selector writes fail |
| `lily.mcp.mockLoadError=1` | MCP snapshot read fails |
| `lily.mcp.mockActionError=1` | MCP mutations reject |
| `lily.mcp.mockReloadError=1` | manual MCP reload returns a reload error |
| `lily.mcp.mockConnectError=1` | connecting MCP servers end in error |
| `lily.tools.mockLoadError=1` | tools switch read fails |
| `lily.tools.mockSaveError=1` | tools switch save fails |
| `lily.instructions.mockLoadError=1` | instruction list read fails |
| `lily.instructions.mockSaveError=1` | instruction mutations reject |
| `lily.stats.mockSummaryError=1` | usage summary read fails |
| `lily.stats.mockMessagesError=1` | usage messages read fails |
| `lily.startup.mockInitError=1` | backend init fails (value `long` for an oversized diagnostic) |
| `lily.journal.mockEnvLock=1` | recording level is locked by environment |
| `lily.journal.mockNoFile=1` | journal reads fail with no-such-file |
| `lily.journal.mockInitError=1` | journal info fails |
| `lily.journal.mockReadError=1` | journal tail/since reads fail |
| `lily.journal.mockLocationError=1` | open-location fails |
| `lily.journal.mockRestartRequired=1` | level is saved but not live |
| `lily.journal.mockLevelError=1` | recording-level write fails |
| `lily.journal.mockRotateEvery=<n>` | rotate after n synthetic appends |
| `lily.journal.mockRotateOnce=1` | force one rotation on the next append |
| `lily.journal.mockOverflow=1` | append one over-buffer-sized record once (paused overflow) |

## Contract with Go

Bound services in the Go UI package are a thin presentation adapter
([project-structure.md](../architecture/project-structure.md)): methods take primitives/DTOs and
return DTOs/errors; domain types are not exposed ([ports.md](../architecture/ports.md)). Go
remains authoritative for validation: frontend validation, including Zod schemas via `zod/mini`
([ADR-0033](../decisions/0033-frontend-zod-validation.md)), never bypasses Go validation or
suppresses backend errors. Payload
fields are camelCase from the Go DTO JSON tags.

| Service | Scope |
|---|---|
| `ChatService` | Send, streamed reply, cancel by `replyID`, paged history; `reply.*`; stats, reasoning, tool calls, activity, `HistoryPage.context` |
| `UsageService` | Global all-time summary and paged per-message detail ([statistics.md](../architecture/statistics.md)) |
| `SettingsService` | Settings DTO and immediate updates (no server-side debounce; capability updates reconcile voice through the `voiceprefs` coordinator); the composer selector reuses `UpdateDefaultModel` |
| `ProfilesService` | Profile CRUD, descriptors/capabilities, read-only derived `secretRef`, write-only secrets, `keyringAvailable` |
| `ToolsService` | Committed neutral global tool switch (`GetToolsEnabled`, `SetToolsEnabled` returning the committed bool); peer reconcile never fails the save |
| `MCPService` | Safe MCP snapshot, manual reload, trust confirmation with fingerprint, reconnect, server/tool switches; no global switch, global flag or legacy setter; no env/header values or URL query/credentials |
| `InstructionsService` | Ordered system instruction list, create/update/delete/reorder with backend validation and updated list returns |
| `VoiceService` | Target-free mic intent, status (`available`, `playbackMessageId`, `draft`), `GetVoiceDraft`/`DismissVoiceDraft`, volume, `StopPlayback`, devices, monitor; `voice.*` including ephemeral `voice.draft` |
| `JournalService` | Open, info, tail/since reads, recording level, reveal; no events — the window polls |
| `IntegrationService` (planned) | Discord connection, channel bindings, status; OpenCode is a future separate window/app tool |

- `SendMessage(text)` returns the assistant `replyID` immediately; chunks and terminal state
  arrive as events: `reply.started`, `reply.delta`, `reply.reasoning`, `reply.tool`,
  `reply.activity`, `reply.done`, `reply.failed`, `reply.cancelled` (voice turns use the same
  events). Paged history returns one bounded `seq` keyset page with opaque cursors and context.
  Payloads: [conversation-contracts.md](../architecture/conversation-contracts.md),
  [voice-contracts.md](../architecture/voice-contracts.md); reducer:
  [frontend-state.md](frontend-state.md#reply-event-reducer). There is no rename/get/list
  conversation contract, delete or `conversation.created`; no reply or voice payload carries a
  conversation id.
- Legacy normalization: message reasoning omits when empty and tool calls stay an array; optional
  activity (`version, entries, rounds`) is absent on legacy messages, version-≥1 indexes drop
  malformed entries/rounds, and unknown future versions pass through to the view fallback.
- Voice events: `voice.state` (including `playbackMessageId`), `voice.transcript`,
  `voice.interruption`, `voice.micLevel` (ephemeral: normalized pre-cancellation `level` `[0,1]`,
  optional highest final-input `inputDbfs` in dBFS `-80..0` absent when no frame arrived, and
  `processed` true after AEC or false for raw/preview input), and `voice.draft` (versioned,
  ephemeral read-only draft preview, countdown, pending fragments and generic error); no
  conversation id. `emotion`/`style`/`retort` are removed from the Go event and DTO; a Go
  contract test pins event kinds and payload fields against the DTOs and the spool codec
  allowlist (voice state/transcript/interruption only; `voice.draft` rejected from the spool).
  Subscription lifetime, draft version/snapshot guards and meter-only `voice.micLevel` handling:
  [frontend-state.md](frontend-state.md#wails-event-synchronization).
- Cancellation is a bound method, never local emulation; the UI reflects the terminal event.
  `CancelReply(replyID)` resolves the active generation by stable reply ID; stale/finished IDs
  are no-ops. Microphone off (`SetMicIntent(sequence, false)`) is not cancellation; the voice
  session has no user-facing Stop ([voice-contracts.md](../architecture/voice-contracts.md)).
- Settings normalization fills missing fields from older bindings (`bargeIn` missing or
  non-boolean → `true`; `noiseSuppression`/`noiseSuppressionDb` `true`/15, `micSensitivityDb`
  missing/non-finite → `-50`, `fragmentSilenceMs`/`sendSilenceMs` missing or non-finite →
  `200`/`2500`, `ttsPhraseLimitRunes`
  120, `preserveThinking` true, `microphoneEnabled`/`lilyVoiceEnabled` true, audio device IDs
  `""`). Capability writes flush immediately and patch committed values on success. Dictation
  pause validation covers bounds and send ≥ fragment in the Audio tab; valid edits use the
  debounced settings queue. Profile
  options and schemas come from the profiles service (no profile lists in the settings DTO).
  Default-model updates return void (Go merges the partial), so the UI re-reads settings after
  saving; Model and Advanced send one grouped default-model update (profile id, system prompt,
  params with nullable per-field params) and the composer selector swaps only the profile id
  through the same immediate-flush queue. Semantics:
  [settings-contracts.md](../architecture/settings-contracts.md); retry and concurrent edits:
  [frontend-state.md](frontend-state.md#settings-draft-and-autosave).
- Profiles: capability normalization fills missing/legacy capabilities so older bindings load;
  secret values are write-only and never returned; create/update take profile input without a
  secret reference ([settings-contracts.md](../architecture/settings-contracts.md#profile-ui-boundary)).
- Tools, MCP and instructions: the tools switch returns the committed bool and the frontend store
  fails closed until loaded; MCP snapshot arrays normalize to `[]`, missing booleans use UI
  defaults (server/tool enabled true, trusted/active/available false), safe descriptions keep
  only command/args/env key names/sanitized URL/header key names; instruction lists normalize to
  `[]`. Missing tools/MCP/instructions bindings throw an actionable error naming
  `wails3 generate bindings`
  ([settings-contracts.md](../architecture/settings-contracts.md#tools-mcp-and-instruction-ui-boundary)).
- Usage and Journal normalize missing/legacy fields (stats → `null`, arrays → `[]`; journal lock
  reason is only environment or dotenv, editable defaults to unlocked, `appliesLive` true,
  `restartRequired` false; numbers non-negative, default next offset and rotated flag). Usage
  uses global summary and paged message calls (old per-conversation usage calls removed); missing
  usage/journal bindings or methods throw an actionable error naming `wails3 generate bindings`.
- Voice wrapper: missing voice bindings map to `{available: false, inputs: [], outputs: []}`,
  empty `playbackMessageId`, idle draft, no-op monitor start/stop, stop playback and draft
  dismissal, and `false` from
  `setMicIntent`; a module without `SetMicIntent` throws an actionable bindings error. Status
  fields normalize to `""`; device fields default `id`/`name`/`isDefault`; draft fields normalize
  to the idle snapshot. In an unsupported
  `!cgo` build (builds are CGO-only) voice is unavailable; controls hide or disable from backend
  status, not a frontend build flag ([voice-contracts.md](../architecture/voice-contracts.md)).
- Not implemented in the frontend: i18n (English copy; Russian accepted, item 47,
  [localization](../features/localization.md)), Discord UI, the OpenCode integration backend (the
  Integrations tab shows only an honest not-connected/not-available status) and the future
  OpenCode window, streaming STT partials, Vitest and component tests. Streaming TTS is a backend capability
  ([ADR-0011](../decisions/0011-streaming-tts.md)) with no UI control; linear echo cancellation
  is always on with the microphone ([ADR-0013](../decisions/0013-echo-cancellation.md)), no off
  switch.

## Journal window (implemented)

The Journal is a **separate** Wails window with its own HTML/JavaScript entries in the journal
feature. UX, copy, states, keyboard, accessibility and polling behaviour are owned by
[design/journal.md](../design/journal.md); decisions by
[ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md); the binding/DTO contract by
[architecture/journal.md](../architecture/journal.md#journal-ui-service).

- Parsing is tolerant and lossless: a line is a record only when it is a non-array JSON object
  with a recognized level (`debug`, `info`, `warn`, `warning`→`warn`, `error`, case-insensitive);
  everything else is raw and never dropped. Reserved attribute keys `time`/`level`/`msg`/`source`
  are skipped; attribute values are stringified; nanosecond timestamps truncate to milliseconds.
- The stream controller owns tail load, backfill, sliced parsing with idle yields, single-flight
  polling, rotation reset and paused buffering — rules:
  [frontend-state.md](frontend-state.md#journal-stream-controller). Window bounds persist in
  `lily.journal.bounds` (min 640×420, default 1040×720, clamped to screen); copy uses
  `navigator.clipboard` with `@wailsio/runtime` clipboard fallback.

## Security and frontend rules

- Secrets (API keys) are not stored in the frontend: neither in `localStorage` nor in the bundle.
  The UI knows only presence, source (env/`.env`/keyring/none) and keyring availability; values
  are write-only and reach the OS keyring through Go (precedence `process env > keyring > .env`).
  Keys use the read-only derived name `LILY_<TYPE>_<ID>`; old generic names
  (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) are not used or migrated; deleting a profile clears
  its derived keyring entry in Go; the snapshot-level `keyringAvailable` probe is authoritative
  for secret status ([ADR-0009](../decisions/0009-profiles-and-secrets.md),
  [product-decisions.md](../product-decisions.md)). MCP server env/header values are plaintext
  in backend `config.json` only; the frontend receives key names, a sanitized URL and the
  fingerprint, never values or URL query/credentials
  ([ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md)).
- No direct network calls to providers from the browser: all I/O goes through bindings and events.
- Assistant Markdown is untrusted: raw HTML is skipped; links are clickable only when the
  safe-link check allows `http(s)://` or `mailto:` with no control characters or whitespace
  (else plain text) and open externally through the platform browser opener (`window.open` with
  `noopener,noreferrer` fallback in mock/dev or on failure, also on middle-click). Remote images
  are never fetched (inline `[image: <alt>]` chip, source in title); headings render as paragraphs
  so assistant content cannot hijack the document outline; highlighting uses only the fence
  language. TTS sound tags are hidden in the chat display only; stored text, history, `reply.*`
  payloads and TTS input remain verbatim ([chat.md](../design/chat.md#sound-tags)).
- Bound-method errors and `failed` events reach the user without unhandled promise rejections
  through the shared failure policy and `ErrorNotice`: a closed operation set maps to English
  explanation + action copy, never guessing causes from provider text; diagnostics keep only the
  original message string (no objects, stacks or metadata), capped at 2048 code points; native
  Details appears only for a real diagnostic, Retry/Dismiss are caller-owned, and `role="none"`
  avoids duplicate announcements inside live regions. Retry availability follows the operation
  and retry policy in [frontend-state.md](frontend-state.md#errors-and-diagnostics). There is no
  conversation-list or conversation mutation operation. Cancellation is an explicit action, not a
  timeout.
- No i18n yet: UI copy is English; Russian localization is accepted and planned (item 47,
  [localization](../features/localization.md)). Accessibility baseline and per-screen rules:
  [ui-ux.md](../design/ui-ux.md) and the design documents.

## Tests and checks

Mandatory gates: TypeScript check (`tsc --noEmit`), `npm run lint` (ESLint flat config and
Steiger FSD boundary check) and `vite build`. Frontend tests use the built-in Node runner over
pure modules only; there is no
DOM/React environment and no Vitest installed yet. Vitest and component tests are **planned**
(policy: [testing.md](testing.md)). CI builds, lints and tests the frontend in the single Windows
CGO-only job `windows-cgo` (`npm ci`, `npm run build`, `npm run lint`, `npm test` on Node 26,
after bindings generation and alongside Go build/test/lint); `npm run typecheck` exists but CI
relies on `npm run build` running the TypeScript check.

```bash
npm run typecheck
npm run lint        # eslint . && steiger ./src; lint:fix applies ESLint fixes
npm run build       # tsc && vite build --mode production
npm test            # node --test tests/ (pure modules; runs in CI)
```

Vitest and a browser runner are planned, not installed.

## Future

Wake-word, streaming STT (separate port interface; the current STT pipeline is one request per
segment), a TTS voice picker (free-text `ttsVoice` in the MVP; list when a provider exposes
voices), i18n (accepted, item 47, [localization](../features/localization.md)), Discord UI
(feature integrations), OpenCode as a future app tool/subagent with its own separate dialogue
window (not an in-chat screen), Vitest/component tests, Journal extras not in the MVP (regex
search, structured attribute filters, log export or clear), and moving to TypeScript 7 after a
toolchain check.

## References

- [frontend-state.md](frontend-state.md) — state ownership, concurrency, retry and recovery
- [project-structure.md](../architecture/project-structure.md) — `frontend/`, bindings, build
  entry points; [runtime.md](../architecture/runtime.md) — build prerequisites and runtime setup
- [ports.md](../architecture/ports.md); [statistics.md](../architecture/statistics.md);
  [journal.md](../architecture/journal.md);
  [voice-contracts.md](../architecture/voice-contracts.md);
  [settings-contracts.md](../architecture/settings-contracts.md)
- [ui-ux.md](../design/ui-ux.md), [chat.md](../design/chat.md),
  [settings.md](../design/settings.md), [voice.md](../design/voice.md),
  [statistics.md](../design/statistics.md), [journal.md](../design/journal.md)
- ADRs: [0005 cgo audio build](../decisions/0005-cgo-audio-build.md),
  [0006 app tools](../decisions/0006-app-tools.md),
  [0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md),
  [0019 echo-dominance gate (historical, withdrawn)](../decisions/0019-echo-dominance-gate.md),
  [0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md),
  [0026 voice capabilities, playback suppression and conversational metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [0032 pages-first strict FSD](../decisions/0032-frontend-fsd-pages-first.md),
  [0033 Zod validation](../decisions/0033-frontend-zod-validation.md),
  [0038 manual microphone sensitivity](../decisions/0038-manual-microphone-sensitivity.md),
  [0039 continuous voice draft](../decisions/0039-continuous-voice-draft.md)
