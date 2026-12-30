# Frontend

Status: Current
Scope: frontend architecture — stack, module boundaries (FSD-lite), Wails bindings and build, the
Go contract, backend selection and mock parity, security and verification. State ownership,
concurrency, retry and recovery: [frontend-state.md](frontend-state.md). Visible behaviour, copy
and accessibility: [ui-ux.md](../design/ui-ux.md) and the screen documents
([chat](../design/chat.md), [settings](../design/settings.md), [voice](../design/voice.md),
[statistics](../design/statistics.md), [journal](../design/journal.md)). Business logic, data and
secrets live in Go; the frontend is presentation and local UI state. Screens: chat, settings (with
voice controls) and the separate Journal window.

## Stack

- TypeScript + React 19; Zustand 5 per-feature stores without provider wrappers; shadcn/ui copied
  into `src/components/ui`; Tailwind CSS v4 CSS-first (`@theme`, Vite plugin, no
  `tailwind.config.*`); Vite. Visual language: [ui-ux.md](../design/ui-ux.md).
- Toolchain: Node.js 26, npm with committed `package-lock.json` (no bun/pnpm without a need); ESLint 10 flat config
  (`eslint.config.js`; ignores `dist`, `node_modules`, `bindings`); pure-module tests on the
  built-in Node runner (`npm test` → `node --test tests/`); Vitest planned, not installed.
  TypeScript 5.x, moving to the 7.x native compiler after a toolchain check. Installed ranges:
  `frontend/package.json` and its lockfile.
- `@wailsio/runtime` pinned to the Wails CLI in lockstep (3.1.0; [libraries.md](libraries.md));
  `cn` re-exported from `src/lib/utils.ts` for `@/lib/utils` imports. Markdown:
  `react-markdown` + `remark-gfm` + `rehype-highlight` (fence language only, raw HTML skipped, URL
  transform via `markdownUrlTransform`/`isSafeHref`). Recharts only in the lazy `StatsPanel` chunk;
  the main bundle stays free of Recharts.

## Module boundaries (FSD-lite)

`frontend/src/`: `app/` (entry, composition), `journal/` (second entry), `components/ui/`
(shadcn primitives only) with `components/common/` (shared presentational), `features/` (`chat`,
`journal`, `voice`, `settings`; `integrations` planned), `stores/` (Zustand slices and pure state
modules), `lib/` (backend DTO mirrors, backends, defaults, helper utilities), `styles/`, `tests/`;
shared `hooks/` are planned.

- Import direction: `app` → `features` → `components` → `components/ui`; `stores` and `lib` do
  not depend on `features` or `components`.
- **FSD-lite (owner decision):** the import model is kept and full FSD is not introduced.
  Cross-feature composition is allowed only through a feature's public `index.ts`. `App` composes
  one `VoicePanel` as Chat's inline control and Settings' `bottomPanel`. `components/ui` holds
  shadcn primitives only; custom components go in `components/common` or inside a feature.
- A store is a slice of feature state (selectors, no business rules); settings persist only
  through Go (`SettingsService`), never localStorage. Browser storage keys are limited to
  `lily.theme`, `lily.journal.bounds`, `lily.micIntentSequence` and `lily.chat.activityExpansion`
  (reply activity expansion: IDs and state only, never text or payloads).
- Bindings are generated JS modules with JSDoc, not TypeScript, and are not committed; TS DTO
  types mirror them in `src/lib/backend.ts` (checked against `internal/ui/dto.go`). Service
  modules attach via `import.meta.glob` in `src/lib/wailsBackend.ts` with masks for
  `chatservice`, `settingsservice`, `profilesservice`, `voiceservice`, `usageservice` and
  `journalservice` (`../../bindings/**/<name>.js`; voice, usage and journal optional); without
  generated bindings the project still compiles.
- Planned: `features/integrations`, `stores/integrationStore`, a `lib/wails/` wrapper layer and
  shared `hooks/`. State rules: [frontend-state.md](frontend-state.md).

## Wails bindings and build

- Scaffold: `wails3 init -t react` (v3.1.0; JS variant `react-js`; `react-ts` accepted as a
  legacy suffix); the template provides `frontend/` and a root Taskfile; `vite.config.ts` wires
  `wails("./bindings")` from `@wailsio/runtime/plugins/vite` only when bindings exist (the plugin
  fails the build without them).
- `wails3 dev` / `wails3 build` generate JS bindings (JSDoc modules per bound service, `models.js`,
  `events/index.js`) under `frontend/bindings/github.com/lynvael/Lily/internal/ui/...`. Generated
  code is not edited or committed (`.gitignore`); CI and builds generate it in place.
- **Multi-entry build (Journal window):** Vite input `{ main: index.html, journal: journal.html }`
  emits `dist/index.html` and `dist/journal.html` from the same embedded `frontend/dist` FS
  (shared modules and CSS). `journal.html` applies the stored theme (`lily.theme`, dark unless
  `"light"`) inline before React mounts to avoid a flash.
- `frontend/dist` is embedded via `//go:embed all:frontend/dist` in root `assets.go` (`package
  lily`); `frontend/dist/.gitkeep` keeps `embed` working on a clean clone (gitignored except
  `.gitkeep`; the Vite build recreates it). Server/headless mode is out of scope.
- Production build: `tsc && vite build --mode production`. The dev port comes from Wails
  (`WAILS_VITE_PORT`, default 5173 — avoids the Windows excluded port range that commonly covers
  9245; `127.0.0.1`, `strictPort`, same fallback in `vite.config.ts`).

## Backend selection and mock parity

- `initBackend(): Promise<Backend>` (memoized) and `getBackend()` live in `src/lib/backend.ts`;
  `main.tsx` awaits `initBackend()` before rendering and on failure renders the `Lily cannot start`
  screen with the error text. `getBackend()` throws before initialization.
- Selection rules: `VITE_BACKEND=wails` without bindings → an error with the hint
  `wails3 generate bindings`; `VITE_BACKEND !== "mock"` with generated bindings → the Wails
  backend; `import.meta.env.DEV` or `VITE_BACKEND === "mock"` → the in-memory mock imported
  dynamically (a separate lazy chunk absent from the production build); production without
  bindings and without `VITE_BACKEND=mock` → an error with the same hint (no silent mock).
- Mock parity policy: `mockBackend.ts` mirrors Wails DTOs, validation and edge behaviour, does not
  persist data and is never in a production bundle. Its scenarios and seeds are owned by the design
  documents ([chat.md](../design/chat.md#browser-mock-mode),
  [statistics.md](../design/statistics.md#browser-mock-parity),
  [journal.md](../design/journal.md#browser-mock-flags)); contract points kept here:
  - mirrors the profile catalog (descriptors, schemas, full capabilities incl. LLM context window
    and sound tags, derived secret refs with collision checks, keyring/secret statuses, decision
    profiles and arbiter prompts, `preserveThinking`, capabilities defaulting true), settings
    validation, fake audio devices, automatic capture levels from one emitter (no duplicate
    ticker), `stopPlayback(messageId)`, seeded artifacts/activity/statistics (running tools only
    during a mock stream), and capability updates stopping mock capture or playback;
  - ordered `setMicIntent` requires a positive safe-integer sequence, returns `false` at or below
    the high-water mark or when superseded, treats an empty conversation ID as Off and rejects an
    unknown conversation, updating mock voice state and events; microphone-on is rejected when
    the microphone is disabled and monitor start when disabled;
  - `/slow` stays navigation-free; `/tool`, `/new` and `create_conversation` perform the same
    exchange move ([ADR-0023](../decisions/0023-move-exchange-on-create-conversation.md));
  - failure flags (localStorage): chat `lily.chat.mockSendError=1`, `lily.chat.mockListError=1`,
    `lily.chat.mockHistoryError=1`, `lily.chat.mockFailPartial=1` (`/fail` partial stream); voice
    `lily.voice.mockStatusError=1`, `lily.voice.mockStateError=1`, `lily.voice.mockDevicesError=1`,
    `lily.voice.mockMonitorError=1`, `lily.voice.mockVolumeError=1`, `lily.voice.mockStopPlaybackError=1`;
    settings `lily.settings.mockLoadError=1`, `lily.settings.mockRefreshError=1`,
    `lily.settings.mockSaveError=1` (also covers voice capability and profile-selector writes);
    statistics `lily.stats.mockSummaryError=1`, `lily.stats.mockMessagesError=1`; Journal flags in
    [journal.md](../design/journal.md#browser-mock-flags); startup `lily.startup.mockInitError=1`
    (value `long` for an oversized diagnostic) in `lib/backend.ts`.

## Contract with Go

Bound services in `internal/ui` are a thin presentation adapter
([project-structure.md](../architecture/project-structure.md)): methods take primitives/DTOs and
return DTOs/errors; domain types are not exposed ([ports.md](../architecture/ports.md)). Payload
fields are camelCase from the JSON tags of `internal/ui/dto.go`.

| Service | Scope |
|---|---|
| `ChatService` | Send, streamed reply, cancel, history, rename; `reply.*`, `conversation.created`; stats, reasoning, tool calls, activity, `Conversation.context` |
| `UsageService` | `GetDialogueUsage`/`GetDialogueMessages` ([statistics.md](../architecture/statistics.md)) |
| `SettingsService` | Settings DTO and immediate updates (no server-side debounce; `UpdateMicrophoneEnabled`/`UpdateLilyVoiceEnabled` reconcile voice in bootstrap); the composer selector reuses `UpdateDefaultModel` |
| `ProfilesService` | Profile CRUD, descriptors/capabilities, read-only derived `secretRef`, write-only secrets, `keyringAvailable` |
| `VoiceService` | Mic intent, status (`conversationId`, `playbackMessageId`), volume, `StopPlayback`, devices, monitor; `voice.*` |
| `JournalService` | Open, info, tail/since reads, recording level, reveal; no events — the window polls |
| `IntegrationService` (planned) | Discord connection, channel bindings, status; OpenCode is a future separate window/app tool |

- `SendMessage(conversationID, text)` returns the assistant `messageId` immediately; chunks and
  terminal state arrive as events: `reply.delta`, `reply.reasoning`, `reply.tool`,
  `reply.activity`, `reply.done`, `reply.failed`, `reply.cancelled` (voice turns use the same
  events, with live updates through the out-of-band voice sink). Payloads:
  [conversation-contracts.md](../architecture/conversation-contracts.md),
  [voice-contracts.md](../architecture/voice-contracts.md). Reducer:
  [frontend-state.md](frontend-state.md#reply-event-reducer).
- `RenameConversation(id, title)` validates trimmed 1..200 runes in Go and updates `updatedAt`;
  the frontend validates locally first and surfaces rejects in the chat `ErrorBanner`. An older
  binding set without the method throws
  `ChatService.RenameConversation is missing from generated bindings: run wails3 generate bindings`.
- `Message.reasoning` (omitted when empty) and `Message.toolCalls` (always an array) normalize
  legacy/missing values to `""`/`[]`; optional `Message.activity`
  (`MessageActivity{version, entries, rounds}`) is absent on legacy messages, version-≥1 indexes
  drop malformed entries/rounds, and unknown future versions pass through to the view fallback.
  `updatePreserveThinking(enabled)` mirrors `preserveThinking`; missing defaults to `true` in
  `normalizeSettings`.
- `conversation.created` carries `{conversationId, title, messageId?, userMessageIds?,
  originConversationId?, originDeleted?, messages?}`; `messages` is the text-path exchange
  snapshot (assistant streaming, completed tool card) and absent on the voice path; a legacy event
  without move metadata selects the new conversation. Move ordering:
  [frontend-state.md](frontend-state.md#wails-event-synchronization); contract:
  [conversation-contracts.md](../architecture/conversation-contracts.md#chat-ui-contract),
  [voice-contracts.md](../architecture/voice-contracts.md#voice-service-api-and-event-delivery).
- Voice events: `voice.state` (incl. `playbackMessageId`), `voice.transcript`,
  `voice.interruption`, `voice.micLevel` (normalized `[0,1]`, ephemeral). `emotion`/`style`/`retort`
  are removed from the Go event and DTO; `internal/voice/app/event_contract_test.go` pins event
  kinds and payload fields against `internal/ui/dto.go`. Subscription lifetime, app-level hooks
  and meter-only `voice.micLevel` handling:
  [frontend-state.md](frontend-state.md#wails-event-synchronization).
- Cancellation is a bound method, never local emulation; the UI reflects the terminal event.
  `CancelReply(conversationID, messageID)` resolves the active generation by stable reply ID
  across an exchange move (Stop uses it when `streamingMessageId` is known);
  `CancelGeneration(conversationID)` is unchanged. Microphone off (empty-ID `SetMicIntent`) is not
  cancellation; the voice session has no user-facing Stop
  ([voice-contracts.md](../architecture/voice-contracts.md)).
- Settings: `normalizeSettings` fills missing fields from older bindings (`bargeIn` missing or
  non-boolean → `DEFAULT_BARGE_IN` (`true`); `noiseSuppression`/`noiseSuppressionDb` `true`/15,
  `ttsPhraseLimitRunes` 120, `preserveThinking` true, `microphoneEnabled`/`lilyVoiceEnabled`
  true, audio device IDs `""`); capability writes flush immediately and patch committed values on
  success. Profile options and schemas come from
  `ProfilesService.GetProfiles()` (no profile lists in the settings DTO). `UpdateDefaultModel`
  returns `void` (Go merges the partial), so
  the UI re-reads `GetSettings()` after saving; Model and Advanced send one grouped default-model
  update (`llmProfileId`, `systemPrompt`, `params` with nullable per-field params) and the
  composer selector swaps only `llmProfileId` through the same immediate-flush queue. Semantics:
  [settings-contracts.md](../architecture/settings-contracts.md); retry and concurrent edits:
  [frontend-state.md](frontend-state.md#settings-draft-and-autosave).
- Profiles: `normalizeCapabilities` fills missing/legacy capabilities so older bindings load;
  secret values are write-only and never returned; `CreateProfile`/`UpdateProfile` take
  `ProfileInput` without a secret reference
  ([settings-contracts.md](../architecture/settings-contracts.md#profile-ui-boundary)).
- Usage and Journal: missing/legacy fields normalize (stats → `null`, arrays → `[]`;
  `JournalInfo.levelLockedReason` is only `"env"|"dotenv"`, `levelEditable` defaults to
  `levelLockedReason === ""`, `appliesLive` true, `restartRequired` false; numbers non-negative,
  default `nextOffset`, `rotated`). Missing `usageservice`/`journalservice` bindings or methods
  throw an actionable error naming `wails3 generate bindings`.
- Voice wrapper: missing voice bindings map to `{available: false, inputs: [], outputs: []}`,
  empty `conversationId`/`playbackMessageId`, no-op monitor start/stop and `stopPlayback`, and
  `false` from `setMicIntent`; a module without `SetMicIntent` throws
  `VoiceService.SetMicIntent is missing from generated bindings: run wails3 generate bindings`.
  Status fields normalize to `""`; device fields default `id`/`name`/`isDefault`. In an
  unsupported `!cgo` build (builds are CGO-only) voice is unavailable; controls hide or disable
  from backend status, not a frontend build flag ([voice-contracts.md](../architecture/voice-contracts.md)).
- Not implemented in the frontend: i18n (English copy; Russian accepted, item 47,
  [localization](../features/localization.md)), Discord UI (`features/integrations`), the future
  OpenCode window, streaming STT partials, Vitest and component tests. Streaming TTS is a backend
  capability ([ADR-0011](../decisions/0011-streaming-tts.md)) with no UI control; linear echo
  cancellation is always on with the microphone
  ([ADR-0013](../decisions/0013-echo-cancellation.md)), no off switch.

## Journal window (implemented)

The Journal is a **separate** Wails window: entry `frontend/journal.html` → `src/journal/main.tsx`
(second Vite entry), logic in `features/journal/`. UX, copy, states, keyboard, accessibility and
polling behaviour are owned by [journal.md](../design/journal.md); decisions by
[ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md); the binding/DTO contract by
[architecture/journal.md](../architecture/journal.md#journal-ui-service).

- Parsing is tolerant and lossless: a line is a record only when it is a non-array JSON object with
  a recognized level (`debug`, `info`, `warn`, `warning`→`warn`, `error`, case-insensitive);
  everything else is raw and never dropped. Reserved attribute keys `time`/`level`/`msg`/`source`
  are skipped; attribute values are stringified; nanosecond timestamps truncate to milliseconds.
- `JournalStream`/`useJournalStream(source)` own tail load, backfill, sliced parsing with idle
  yields, single-flight polling, rotation reset and paused buffering — rules:
  [frontend-state.md](frontend-state.md#journal-stream-controller). Window bounds persist in
  `lily.journal.bounds` (min 640×420, default 1040×720, clamped to screen); copy uses
  `navigator.clipboard` with `@wailsio/runtime` `Clipboard.SetText` fallback.

## Security and frontend rules

- Secrets (API keys) are not stored in the frontend: neither in localStorage nor in the bundle.
  The UI knows only presence, source (env/`.env`/keyring/none) and keyring availability; values
  are write-only (`SetSecret`) and reach the OS keyring through Go (precedence
  `process env > keyring > .env`). Keys use the read-only derived name `LILY_<TYPE>_<ID>`; old
  generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) are not used or migrated; deleting a
  profile clears its derived keyring entry in Go; the snapshot-level
  `ProfilesSnapshot.keyringAvailable` probe is authoritative in `resolveSecretStatus`
  ([ADR-0009](../decisions/0009-profiles-and-secrets.md),
  [product-decisions.md](../product-decisions.md)).
- No direct network calls to providers from the browser: all I/O goes through bindings and events.
- Assistant Markdown is untrusted: raw HTML is skipped (`skipHtml`); links are clickable only when
  `isSafeHref` allows `http(s)://` or `mailto:` with no control characters or whitespace (else
  plain text) and open through `openExternal` (Wails `Browser.OpenURL`, with
  `window.open(..., "_blank", "noopener,noreferrer")` fallback in mock/dev or on failure, also on
  middle-click). Remote images are never fetched (inline `[image: <alt>]` chip, source in
  `title`); headings render as paragraphs so assistant content cannot hijack the document
  outline; highlighting uses only the fence language. TTS sound tags are hidden in the chat
  display only; stored text, history, `reply.*` payloads and TTS input remain verbatim
  ([chat.md](../design/chat.md#sound-tags)).
- Bound-method errors and `failed` events reach the user without unhandled promise rejections
  through the shared policy (`lib/uiFailure.ts`, `components/common/ErrorNotice.tsx`): a closed
  operation set maps to English explanation + action copy, never guessing causes from provider
  text; diagnostics keep only the original message string (no objects, stacks or metadata),
  capped at 2048 code points; native `Details` appears only for a real diagnostic, `Retry`/
  `Dismiss` are caller-owned, and `role="none"` avoids duplicate announcements inside live
  regions. Retry availability follows the operation and retry policy in
  [frontend-state.md](frontend-state.md#errors-and-diagnostics): retryable reads and operations
  may offer it, including settings failed fields and refresh, composer profile-selector retries
  and secret set/clear while the input or stored key permits a meaningful repeat; conversation
  mutations, sends and cancel, profile save/delete, voice runtime, voice stop-playback,
  failed-reply notices until item 43 and startup have none. Cancellation is an explicit action,
  not a timeout.
- No i18n yet: UI copy is English; Russian localization is accepted and planned (item 47,
  [localization](../features/localization.md)). Accessibility baseline and per-screen rules:
  [ui-ux.md](../design/ui-ux.md) and the design documents.

## Tests and checks

Mandatory gates: `tsc --noEmit`, `npm run lint` (`eslint .`, flat config) and `vite build`.
Frontend tests use the built-in Node runner (`npm test` → `node --test tests/`) over pure modules
only (`frontend/tests/`); there is no DOM/React environment and no Vitest in
`package.json`/lock yet. Vitest and component tests are **planned**
(policy: [testing.md](testing.md)). CI builds, lints and tests the frontend in the single Windows
CGO-only job `windows-cgo` (`npm ci`, `npm run build`, `npm run lint`, `npm test` on Node 26,
after bindings generation and alongside Go build/test/lint); `npm run typecheck` exists but CI
relies on `npm run build` running `tsc`.

```bash
npm run typecheck
npm run lint        # eslint .; lint:fix applies fixes
npm run build       # tsc && vite build --mode production
npm test            # node --test tests/ (pure modules; runs in CI)
```

Vitest and a browser runner are planned, not installed.

## Future

Wake-word, streaming STT (separate port interface; the current STT pipeline is one request per
segment), a TTS voice picker (free-text `ttsVoice` in the MVP; list when a provider exposes
voices), i18n (accepted, item 47, [localization](../features/localization.md)), Discord UI
(`IntegrationService`, `features/integrations`), OpenCode as a future app tool/subagent with its
own separate dialogue window (not an in-chat screen), Vitest/component tests, Journal extras not
in the MVP (regex search, structured attribute filters, log export or clear), and moving to
TypeScript 7 after a toolchain check.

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
  [0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md),
  [0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md),
  [0026 voice capabilities, playback suppression and conversational metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md)
