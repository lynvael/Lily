# Frontend

Status: Current
Scope: frontend architecture — stack and ownership, `frontend/` module boundaries (FSD-lite), Wails
bindings and build, the contract with Go, backend selection and mock parity, security and
verification. State ownership, concurrency, retry and recovery: [frontend-state.md](frontend-state.md).
Visible behaviour, copy and accessibility: [ui-ux.md](../design/ui-ux.md) and the screen documents
([chat](../design/chat.md), [settings](../design/settings.md), [voice](../design/voice.md),
[statistics](../design/statistics.md), [journal](../design/journal.md)). Business logic, data and
secrets live in Go; the frontend is presentation and local UI state. Screens: chat, settings (with
the voice controls) and the separate Journal window.

## Stack

- TypeScript + React 19; Zustand 5 per-feature stores without provider wrappers; shadcn/ui
  primitives copied into `src/components/ui` (committed); Tailwind CSS v4 CSS-first (`@theme`,
  Vite plugin, no `tailwind.config.*`); Vite + `@vitejs/plugin-react`. Visual language,
  typography and motion: [ui-ux.md](../design/ui-ux.md).
- Toolchain: Node.js 26, npm with committed `package-lock.json` (no bun/pnpm without a need);
  ESLint 10 flat config (`eslint.config.js`; ignores `dist`, `node_modules`, `bindings`);
  pure-module tests on the built-in Node runner (`npm test` → `node --test tests/`); Vitest is
  planned, not installed. Installed ranges live in `frontend/package.json` and its lockfile;
  TypeScript is 5.x, moving to the 7.x native compiler after a toolchain check.
- `@wailsio/runtime` is pinned to the Wails CLI version in lockstep (3.1.0;
  [libraries.md](libraries.md)); `cn` is re-exported from `src/lib/utils.ts` so `@/lib/utils`
  imports keep working. Assistant Markdown: `react-markdown` + `remark-gfm` + `rehype-highlight`
  (`detect: false` — fence language only), raw HTML skipped, URL transform via
  `markdownUrlTransform`/`isSafeHref`. Recharts lives only in the lazy `StatsPanel` chunk
  (`React.lazy` in `ChatScreen.tsx`); the main bundle stays free of Recharts.

## Module boundaries (FSD-lite)

`frontend/src/`: `app/` (entry, screen composition/routing), `journal/` (second entry:
`initBackend` → `JournalApp` or `JournalUnavailable`), `components/` (`ui/` shadcn/Radix
primitives only, `common/` shared presentational: `ErrorNotice`, `GeneratingMarker`, `ThemeToggle`),
`features/` (`chat`, `journal`, `voice`, `settings`; `integrations` planned), `stores/` (Zustand
slices + pure state modules), `lib/` (`backend.ts` DTO mirrors and `initBackend`/`getBackend`,
`wailsBackend.ts`, `mockBackend.ts`, `defaults.ts` Go-mirror defaults and limits,
`uiFailure.ts` closed failure-operation copy map and bounded diagnostic extraction,
`conversationTitle.ts` title trim/1..200-rune validation shared with the mock, `openExternal.ts`,
`utils.ts`), `styles/` (Tailwind entry, theme tokens, font, motion, highlight.js tokens),
`tests/` (`node:test` for pure modules); shared `hooks/` are planned.
`features/chat/clipboard.ts` + `useCopyFeedback.ts` are the shared clipboard feedback helper
(`navigator.clipboard` with Wails `Clipboard.SetText` fallback) used by both code blocks and
per-message Copy. `components/common/ErrorNotice.tsx` is the shared error presentation used by
every screen; `stores/bannerError.ts` and `stores/replyFailures.ts` hold pure banner-ownership and
session reply-diagnostic helpers.

- Import direction: `app` → `features` → `components` → `components/ui`; `stores` and `lib` do
  not depend on `features` or `components`.
- **FSD-lite (owner decision):** the import model is kept as is and full FSD is not introduced.
  Cross-feature composition is allowed only through a feature's public `index.ts` (currently
  `features/settings` imports `useVoiceMicLevelEvents` from `../voice` — 1 import; `app` composes
  `VoicePanel`). `features/voice` exposes `VoicePanel`, `VoiceLevelMeter`,
  `VoiceDashedLevelMeter`, `useVoiceMicLevelEvents` and `useVoiceEvents`; the deleted
  `MicButton`/`VoiceIndicator` are replaced by the panel, and
  `voicePanelMode.ts`/`useVoiceMicLevel.ts`/`VoiceLevelMeter.tsx`/`VoiceDashedLevelMeter.tsx` hold
  the voice control rules and metering (Chat inline action pill with dashed meter; Settings
  `bottomPanel` toggle with solid meter; no Chat compact measurement). `features/chat` exposes
  `llmProfileSelector.ts`/`useLlmProfileSelector.tsx` for the composer global LLM profile selector;
  `stores/profileSwitch.ts` holds its pure switch/cleanup rules. `App` composes one `VoicePanel` as
  `voiceControl` (Chat → `ChatScreen` → `Composer` inline control row) and `bottomPanel`
  (Settings). `stores/voiceLifecycle.ts` holds the pure voice lifecycle rules.
  `components/ui` holds shadcn primitives only; custom components go in `components/common` or
  inside a feature.
- A store is a slice of feature state (selectors, no business rules). Settings are persisted only
  through Go (`SettingsService`), not localStorage. Browser storage keys are limited to
  `lily.theme`, `lily.journal.bounds`, `lily.micIntentSequence` and
  `lily.chat.activityExpansion` (reply activity summary/group/entry expansion: IDs and state only,
  never text or payloads).
- Bindings are generated JS modules with JSDoc, not TypeScript, and are not committed, so TS DTO
  types are mirrored in `src/lib/backend.ts` (checked against `internal/ui/dto.go`). Service
  modules attach dynamically via `import.meta.glob` in `src/lib/wailsBackend.ts` with masks for
  `chatservice`, `settingsservice`, `profilesservice`, `voiceservice`, `usageservice` and
  `journalservice` (`../../bindings/**/<name>.js`; voice, usage and journal optional) — without
  generated bindings the project still compiles.
- Planned: `features/integrations`, `stores/integrationStore`, a `lib/wails/` wrapper layer and
  shared `hooks/` (event subscriptions currently live in `features/chat/useReplyEvents.ts` and
  `features/voice/useVoiceEvents.ts`). State rules: [frontend-state.md](frontend-state.md).

## Wails bindings and build

- Scaffold: `wails3 init -t react` (v3.1.0; JS variant `react-js`; `react-ts` accepted as a
  legacy suffix); the template provides `frontend/` and a root Taskfile; `vite.config.ts` wires
  `wails("./bindings")` from `@wailsio/runtime/plugins/vite`.
- `wails3 dev` / `wails3 build` build the frontend and generate bindings into
  `frontend/bindings/github.com/lynvael/Lily/internal/ui/...`: JS modules with JSDoc for each
  bound service plus `models.js` and `events/index.js`. Generated code is not edited or committed
  (`.gitignore`); CI and builds generate it in place.
- **Multi-entry build (Journal window):** `vite.config.ts` declares `build.rollupOptions.input` as
  `{ main: index.html, journal: journal.html }`, emitting `dist/index.html` and `dist/journal.html`
  from the same embedded `frontend/dist` FS (both entries share modules and CSS). `journal.html`
  applies the stored theme (`lily.theme`, dark unless `"light"`) inline before React mounts to
  avoid a flash.
- `frontend/dist` is embedded via `//go:embed all:frontend/dist` in root `assets.go` (`package
  lily`); `frontend/dist/.gitkeep` keeps `embed` working on a clean clone (`.gitignore` ignores
  `frontend/dist/*` except `.gitkeep`). Server/headless mode is out of scope.
- Production frontend build: `tsc && vite build --mode production`. The dev port comes from Wails
  (`WAILS_VITE_PORT`, default 5173 — avoids the Windows excluded port range that commonly covers
  9245; `strictPort`, also the `vite.config.ts` fallback).

## Backend selection and mock parity

- `initBackend(): Promise<Backend>` (memoized) and `getBackend()` live in `src/lib/backend.ts`;
  `main.tsx` awaits `initBackend()` before rendering and on failure renders the `Lily cannot start`
  screen with the error text. `getBackend()` throws before initialization.
- Selection rules: `VITE_BACKEND=wails` without bindings → an error with the hint
  `wails3 generate bindings`; `VITE_BACKEND !== "mock"` with generated bindings → the Wails
  backend; `import.meta.env.DEV` or `VITE_BACKEND === "mock"` → the in-memory mock imported
  dynamically (`await import("./mockBackend")`, a separate lazy chunk absent from the production
  build); production without bindings and without `VITE_BACKEND=mock` → an error with the same
  hint (no silent mock).
- Mock parity policy: `mockBackend.ts` (browser development without Go) mirrors the Wails backend's
  DTOs, validation and edge behaviour, does not persist data and is never in a production bundle.
  Visible mock behaviour: [chat.md](../design/chat.md#browser-mock-mode),
  [statistics.md](../design/statistics.md#browser-mock-parity),
  [journal.md](../design/journal.md#browser-mock-flags). Mock contract points:
  - profile catalog with engine descriptors, schemas and full capabilities (incl. `context_window`
    on the LLM profile and the `omnivoice` sound tags), derived secret refs with collision
    checks, snapshot `keyringAvailable` and secret statuses, decision profiles and arbiter
    prompts, `preserveThinking` (`DEFAULT_PRESERVE_THINKING` = true, validated update),
    `microphoneEnabled`/`lilyVoiceEnabled` (`DEFAULT_MICROPHONE_ENABLED`/
    `DEFAULT_LILY_VOICE_ENABLED` = true, validated updates; turning microphone off stops mock
    capture, turning Lily's voice off stops mock playback), settings validation mirrors; the seed
    profile catalog also includes a second LLM profile `openai-fast` (`gpt-4.1-mini`, 16384-token
    context window) beside default `openai-main` so the composer profile selector can be
    smoke-tested;
  - fake audio devices, validated device selects, automatic capture levels plus a simulated ~100 ms
    mic-level monitor (single emitter, no duplicate ticker; the Chat `VoiceDashedLevelMeter` reacts
    to the same levels), capability enforcement (`setMicIntent`
    rejects a microphone-on request when the microphone is disabled; monitor start rejects when
    disabled), `stopPlayback(messageId)` with `lily.voice.mockStopPlaybackError=1`, and ordered
    `setMicIntent` (positive safe-integer sequence, `false` at or below the high-water
    mark or when superseded, empty conversation ID = Off, unknown conversation rejected);
  - seeded history with persisted reasoning/tool-call artifacts (completed, failed, truncated;
    running only while a mock stream is active) and an activity index (two rounds, grouped
    conversation actions, failed/truncated calls, final), deterministic reply stats,
    per-conversation usage records, per-message statistics (seeded groups, live voice attribution,
    decision detail + raw response JSON, an unattributed record); live mock replies emit
    `reply.activity` updates for reasoning/text deltas, round boundaries, tool actions (with
    `create_conversation` metadata) and completion final promotion, and cancellation/failure
    closes the open action/round;
  - `/tool` and `/new` perform the same exchange move as `create_conversation` (reparented
    messages, usage re-attribution, `conversation.created` move metadata + snapshot, retargeted
    scheduled callbacks, cancellation and voice target); `/slow` stays navigation-free
    ([ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md));
  - `renameConversation` shares `validateConversationTitle` (trimmed 1..200 runes), rejects an
    unknown conversation and updates `updatedAt`, matching `ChatService.RenameConversation`;
  - failure flags (localStorage): chat `lily.chat.mockSendError=1` (send reject),
    `lily.chat.mockListError=1` (list reject), `lily.chat.mockHistoryError=1` (history reject),
    `lily.chat.mockFailPartial=1` (`/fail` partial stream); voice `lily.voice.mockStatusError=1`,
    `lily.voice.mockStateError=1`, `lily.voice.mockDevicesError=1`, `lily.voice.mockMonitorError=1`,
    `lily.voice.mockVolumeError=1`, `lily.voice.mockStopPlaybackError=1`; settings
    `lily.settings.mockLoadError=1`, `lily.settings.mockRefreshError=1`,
    `lily.settings.mockSaveError=1` (also covers voice capability writes and composer profile
    selector writes); statistics
    `lily.stats.mockSummaryError=1`, `lily.stats.mockMessagesError=1`; Journal flags in
    [journal.md](../design/journal.md#browser-mock-flags); startup
    `lily.startup.mockInitError=1` (value `long` for an oversized diagnostic) in `lib/backend.ts`.

## Contract with Go

Bound services in `internal/ui` are a thin presentation adapter
([project-structure.md](../architecture/project-structure.md)): methods take primitives/DTOs and
return DTOs/errors; domain types are not exposed ([ports.md](../architecture/ports.md)). Payload
fields are camelCase from the JSON tags of `internal/ui/dto.go`.

| Service | Frontend scope |
|---|---|
| `ChatService` | Send, streamed reply, `CancelGeneration`/`CancelReply`, history, `RenameConversation`; events `reply.*` (incl. `reply.activity`), `conversation.created`; `Message.stats`/`reasoning`/`toolCalls`/`activity`; `Conversation.context` |
| `UsageService` | `GetDialogueUsage`, `GetDialogueMessages` ([statistics.md](../architecture/statistics.md)) |
| `SettingsService` | Settings DTO (incl. `microphoneEnabled`/`lilyVoiceEnabled`) and immediate update methods `UpdateMicrophoneEnabled`/`UpdateLilyVoiceEnabled` (no server-side debounce; capability writes also reconcile voice in bootstrap); the Chat composer LLM profile selector uses the existing `UpdateDefaultModel` method (no new binding) |
| `ProfilesService` | Profile CRUD, descriptors with capabilities, derived read-only `secretRef`, write-only secret status/set/clear, snapshot `keyringAvailable` |
| `VoiceService` | Mic intent, status (`conversationId`, `playbackMessageId`), volume, `StopPlayback`, device list and monitor calls; events `voice.*` |
| `JournalService` | Open, info, tail/since reads, recording level, reveal; no events — the window polls |
| `IntegrationService` (planned) | Discord connection, channel bindings, status; OpenCode is a future separate window/app tool |

- `SendMessage(conversationID, text)` immediately returns the assistant `messageId`; chunks and
  terminal state come as events. Streamed reply events: `reply.delta`, `reply.reasoning`,
  `reply.tool`, `reply.activity`, `reply.done`, `reply.failed`, `reply.cancelled` for text and
  voice turns; payloads and DTOs: [conversation-contracts.md](../architecture/conversation-contracts.md)
  and [voice-contracts.md](../architecture/voice-contracts.md). The frontend mirrors
  `ReplyEventDTO` variants `reasoning`, `tool` and `activity` in `src/lib/backend.ts`;
  `wailsBackend.onReplyEvent` subscribes `reply.reasoning`, `reply.tool` and `reply.activity`,
  routes them to the same handler, normalizes `MessageToolCall` and activity entries/rounds, and
  drops empty activity events (`entries` and `rounds` both empty). Voice turns deliver the same
  live reasoning/tool/activity events through the out-of-band voice sink. Reducer:
  [frontend-state.md](frontend-state.md#reply-event-reducer).
- `RenameConversation(id, title)` trims and validates 1..200 runes in the backend and updates
  `updatedAt`; the frontend validates locally first and surfaces backend rejects in the chat
  `ErrorBanner`. `wailsBackend.renameConversation` throws
  `ChatService.RenameConversation is missing from generated bindings: run wails3 generate bindings`
  when an older binding set lacks the method.
- `Message.reasoning` (omitted when empty) and `Message.toolCalls` (always an array) are mirrored;
  `wailsBackend` normalizes legacy/missing values to `""`/`[]` and `getConversation` normalizes.
  `Message.activity` (optional `MessageActivity{version, entries, rounds}`) is absent for legacy
  messages; `wailsBackend` normalizes version-≥1 indexes, drops malformed entries/rounds and
  preserves unknown future versions for the view's fallback, and `getConversation` normalizes the
  same way. `preserveThinking` is mirrored (`updatePreserveThinking(enabled)`); a missing field
  defaults to `true` in `normalizeSettings`.
- `conversation.created` is the exchange-move notification from `create_conversation`:
  `{conversationId, title, messageId?, userMessageIds?, originConversationId?, originDeleted?,
  messages?}`; `messages` is the text-path exchange snapshot (`Message` DTOs, assistant streaming,
  completed tool card) and is absent on the voice path. The frontend moves the active origin to the
  destination synchronously before reloading the list or coordinating voice; a legacy event
  without move metadata (for example a custom tool's sanitized event) selects the new conversation.
  Rules:
  [frontend-state.md](frontend-state.md#wails-event-synchronization); contract:
  [conversation-contracts.md](../architecture/conversation-contracts.md#chat-ui-contract),
  [voice-contracts.md](../architecture/voice-contracts.md#voice-service-api-and-event-delivery).
- Voice events: `voice.state` (incl. `playbackMessageId`), `voice.transcript`,
  `voice.interruption`, `voice.micLevel` (normalized `[0,1]`, ephemeral). Legacy
  `emotion`/`style`/`retort` fields were removed from the Go event and DTO and
  `internal/voice/app/event_contract_test.go` pins event kinds and payload fields against
  `internal/ui/dto.go`. Subscription uses `Events.On` from `@wailsio/runtime` with unsubscribe in
  `useEffect`; `useReplyEvents` and `useVoiceEvents` (`voice.state`/`transcript`/`interruption`)
  run once at `App` level so a reply survives screen switches. `voice.micLevel` is subscribed only
  in the small meter components (`features/voice/useVoiceMicLevel.ts`, shared ref-counted
  `useVoiceMicLevelEvents` used by the Chat dashed meter, the Settings panel meter and the Audio-tab
  meter), never at `App` level
  or by the whole panel; the last subscriber unsubscribes and resets `micLevel`/`monitorError`.
  `voice.transcript` adds an optimistic user message (`temp_voice_` id, dedupe) reconciled on the
  terminal voice-turn `reply.*` event; the voice target follows guarded navigation
  ([frontend-state.md](frontend-state.md#voice-store-guards)).
- Cancellation is a bound method, not local emulation; the UI reflects the terminal event, not its
  own assumption. `CancelReply(conversationID, messageID)` resolves the active generation by the
  stable reply ID across an exchange move (Stop uses it when `streamingMessageId` is known);
  `CancelGeneration(conversationID)` is unchanged. Microphone off (empty-ID `SetMicIntent`) is not
  cancellation; the voice session has no user-facing Stop. Microphone semantics:
  [voice-contracts.md](../architecture/voice-contracts.md).
- Settings: `wailsBackend.normalizeSettings` fills missing `noiseSuppression`/`noiseSuppressionDb`
  from older generated bindings with `true`/15, missing `ttsPhraseLimitRunes` with 120, missing
  `preserveThinking` with `true`, missing `microphoneEnabled`/`lilyVoiceEnabled` with `true`, and
  missing audio device IDs with `""`. `updateMicrophoneEnabled`/`updateLilyVoiceEnabled` map to
  `UpdateMicrophoneEnabled`/`UpdateLilyVoiceEnabled`; the store flushes both immediately and
  patches committed capability values on a successful write. Profile options and
  schemas come from `ProfilesService.GetProfiles()` (no profile lists in the settings DTO).
  `UpdateDefaultModel` returns `void` (the partial merge lives in
  `settings/app.UpdateDefaultModelPatch`), so the UI re-reads `GetSettings()` after saving.
  Model and Advanced edits build one default-model group (`llmProfileId`, `systemPrompt`, `params`)
  with nullable per-field params and send one grouped `UpdateDefaultModel` call; the Chat composer
  LLM profile selector swaps only `llmProfileId` on the effective default-model args and flushes
  that structured write immediately through the same serialized queue (optimistic pending state,
  no new API); the client validates
  generation params and custom prompts (Advanced) and `ttsVoice` (Voice), surfaces the Max tokens
  quarter-window cue on Model linked to Advanced, and accepts an empty LLM profile on a fresh
  install. Custom arbiter prompts are trimmed, ≤8000 runes, empty = built-in. Validation, defaults
  and update semantics: [settings-contracts.md](../architecture/settings-contracts.md); retry and
  concurrent edits: [frontend-state.md](frontend-state.md#settings-draft-and-autosave).
- Profiles: `normalizeCapabilities` fills missing/legacy capabilities so older bindings still
  load; secret values are write-only and never returned; `CreateProfile`/`UpdateProfile` take
  `ProfileInput` without a secret reference
  ([settings-contracts.md](../architecture/settings-contracts.md#profile-ui-boundary)).
- Usage and Journal: `wailsBackend` normalizes missing/legacy fields (`normalizeMessageStats`,
  `normalizeDialogueUsage`, missing stats → `null`, missing arrays → `[]`; `normalizeJournalInfo`
  level-locked reason only `"env"|"dotenv"`, `levelEditable` default
  `levelLockedReason === ""`, `appliesLive` default `true`, `restartRequired` default `false`;
  non-negative numbers, default `nextOffset`, `rotated`). Missing `usageservice` or
  `journalservice` bindings or methods throw an actionable error naming
  `wails3 generate bindings`.
- Voice wrapper: `wailsBackend` maps missing voice bindings to `{available: false, inputs: [],
  outputs: []}` with empty `conversationId`/`playbackMessageId`, no-ops for monitor start/stop and
  `stopPlayback`, and `false` for `setMicIntent`; when the module exists without `SetMicIntent` it
  throws `VoiceService.SetMicIntent is missing from generated bindings: run wails3 generate
  bindings`; `GetVoiceStatus`/`voice.state` normalize missing status fields
  (`conversationId`/`playbackMessageId` default `""`), and device fields are normalized
  (`id`/`name`/`isDefault` defaults).
- In an unsupported `!cgo` compilation (builds are CGO-only) voice is unavailable; voice controls
  are hidden or disabled from backend status, not a frontend build flag
  ([voice-contracts.md](../architecture/voice-contracts.md)).
- Not implemented in the frontend: i18n (UI copy is English; Russian localization accepted —
  item 47, [localization](../features/localization.md)), Discord UI
  (`features/integrations`), the future OpenCode window, streaming STT partials, Vitest and
  component tests. Streaming TTS is a backend capability
  ([ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md)) with no UI control; linear echo
  cancellation is always on with the microphone
  ([ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)), no off switch.

## Journal window (implemented)

The Journal is a **separate** Wails window: entry `frontend/journal.html` →
`src/journal/main.tsx` (second Vite entry), logic in `features/journal/`. UX, copy, states,
keyboard, accessibility and polling behaviour are owned by [journal.md](../design/journal.md);
decisions by [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md);
the binding/DTO contract by [architecture/journal.md](../architecture/journal.md#journal-ui-service).

- Pure modules (no React/backend access; future Vitest surface): `journalParse.ts` — a line is a
  record only when it is a non-array JSON object with a recognized level (`debug`, `info`, `warn`,
  `warning`→`warn`, `error`, case-insensitive); everything else is raw and never dropped;
  `SKIPPED_ATTR_KEYS` = `time`/`level`/`msg`/`source`; attribute values stringified; nanosecond
  timestamps truncated to ms. `journalFormat.ts` — level names/labels/help/chip classes, source
  labels, Show options, size/count/attr formatting, pretty JSON, show filter and search
  predicate, truncation helpers. `journalRows.ts` — `buildJournalRows(items, show, query)` filters
  by show + search, keeps rotation items, inserts a day separator only when more than one local
  date is shown. `journalVirtual.ts` — `JOURNAL_ROW_HEIGHT` 28, `JOURNAL_OVERSCAN_ROWS` 10,
  `computeVirtualWindow`, `revealRowScrollTop`. `journalBounds.ts` — `lily.journal.bounds`, min
  640×420, default 1040×720, clamp to screen, validate/store. `journalCopy.ts` —
  `navigator.clipboard` with `@wailsio/runtime` `Clipboard.SetText` fallback.
- `journalStream.ts` (`JournalStream` + `useJournalStream(source)`): tail load, backfill, sliced
  parsing with idle yields, single-flight polling, rotation reset and paused buffering
  ([frontend-state.md](frontend-state.md#journal-stream-controller)).
- Components (`features/journal`): `JournalApp` root with header, controls, list, detail, footer
  and `JournalUnavailable` full-window fallback; `useVirtualWindow`, `useJournalWindowBounds`,
  `openJournalWindow`.

## Security and frontend rules

- Secrets (API keys) are not stored in the frontend: neither in localStorage nor in the bundle.
  The UI knows only presence, source (env/`.env`/keyring/none) and keyring availability; values
  are write-only (`SetSecret`) and reach the OS keyring through Go (precedence
  `process env > keyring > .env`). Keys use the read-only derived name `LILY_<TYPE>_<ID>`; old
  generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) are not used or migrated; deleting a
  profile clears its derived keyring entry in Go; the snapshot-level
  `ProfilesSnapshot.keyringAvailable` probe is authoritative in `resolveSecretStatus`
  ([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [product-decisions.md](../product-decisions.md)).
- No direct network calls to providers from the browser: all I/O goes through bindings and events.
- Assistant Markdown is untrusted: raw HTML is skipped (`skipHtml`); links are clickable only when
  `isSafeHref` allows `http(s)://` or `mailto:` with no control characters or whitespace (else
  plain text) and open through `openExternal` (`lib/openExternal.ts`: Wails `Browser.OpenURL`,
  `window.open(..., "_blank", "noopener,noreferrer")` fallback in mock/dev or on failure, also on
  middle-click). Remote images are never fetched (inline `[image: <alt>]` chip, source in
  `title`); headings render as paragraphs so assistant content cannot hijack the document
  outline; highlighting uses only the fence language. TTS sound tags are hidden in the chat
  display only; stored text, history, `reply.*` payloads and TTS input remain verbatim
  ([chat.md](../design/chat.md#sound-tags)).
- Errors of bound methods and `failed` events are shown to the user without unhandled promise
  rejections through the shared policy (`lib/uiFailure.ts`, `components/common/ErrorNotice.tsx`):
  a closed `FailureOperation` set maps to English explanation + action copy, never guessing a cause
  from provider text; optional diagnostics keep only the original message string (no objects,
  stacks or metadata), capped at 2048 code points; `ErrorNotice` shows explanation/action plus a
  native `Details` `<pre>` only when such a diagnostic exists, with caller-owned `Retry`/`Dismiss`
  and `role="none"` inside ancestor live regions to avoid duplicate announcements. Retry repeats
  only the failed read/retryable operation; mutations, sends, cancel, voice runtime errors, voice
  stop-playback errors (`voice.stopPlayback`, "Could not stop Lily's speech." / "Try again from
  the voice controls.", dismiss only) and startup have no Retry. Profile surfaces: `profiles.load`
  has reload-only Retry (including the
  local reload-after-save error, which never resubmits the save); `profiles.save` and
  `profiles.delete` have no Retry button because Save/Create or Delete remains; secret set/clear
  Retry only while the input/key still allows a meaningful repeat; client/field validation stays
  inline. Statistics retries keep their `ErrorNotice` mounted with `Retrying…`/`aria-busy`; Journal
  open-location ignores stale responses after a source change or newer attempt. Failed reply
  notices store session-only diagnostics keyed by message id and have no fake Retry until item 43.
  Journal log records stay verbatim. Cancellation is an explicit action, not a timeout.
- No i18n yet: UI copy is English; Russian localization is accepted and planned (item 47,
  [localization](../features/localization.md)). Accessibility baseline
  and per-screen rules: [ui-ux.md](../design/ui-ux.md) and the design documents.

## Tests and checks

Mandatory gates: `tsc --noEmit`, `npm run lint` (`eslint .`, flat config) and `vite build`.
Frontend tests use the built-in Node runner (`npm test` → `node --test tests/`) over pure modules
only: `settingsSave`, `settingsDraft`, `defaultModelGroup`, `settingsValidation`, `profileDialog`,
`profileSwitch`, `llmProfileSelector`, `statsResource`, `replyEvent`, `chatVoiceCoordinator`,
`chatMove`, `chatDrafts`,
`backgroundGeneration`, `conversationRename`, `bannerError`, `replyFailures`, `uiFailure`,
`journalFormat`, `voiceLifecycle`, `voicePanelMode`, `messageActivity`, `activityExpansion`,
`activityEvents`, `activityView` and `replyActivity` (which also covers `activityModel`)
(`frontend/tests/`; `conversationRename` also covers `lib/conversationTitle.ts`). No DOM/React
environment and no Vitest in `package.json`/lock yet; Vitest and component tests are **planned**
(policy: [testing.md](testing.md)). Pure modules ready for
future tests: `statsFormat.ts`, `statsSeries.ts`, `statsTheme.ts`, the Journal pure modules,
`markdownStream.ts`, `lib/openExternal.ts`, `useThrottledValue.ts`. CI builds, lints and tests
the frontend in the single Windows CGO-only job `windows-cgo` (`npm ci`, `npm run build`,
`npm run lint`, `npm test` on Node 26, after bindings generation and alongside Go
build/test/lint); `npm run typecheck` exists but CI relies on `npm run build` running `tsc`.

```bash
npm run typecheck
npm run lint
npm run lint:fix
npm run build       # tsc && vite build --mode production
npm test            # node --test tests/ (pure modules; runs in CI)
```

Vitest and a browser runner are planned, not installed.

## Future

Wake-word, streaming STT (separate port interface; the current STT pipeline is one request per
segment), a TTS voice picker (free-text `ttsVoice` in the MVP; list when a provider exposes
voices), i18n (accepted, item 47, [localization](../features/localization.md)), Discord UI
(`IntegrationService`, `features/integrations`), OpenCode as a future
app tool/subagent with its own separate dialogue window (not an in-chat screen), Vitest/component
tests, Journal extras not in the MVP (regex search, structured attribute filters, log export or
clear), and moving to TypeScript 7 after a toolchain check.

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
