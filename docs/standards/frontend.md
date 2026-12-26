# Frontend

Status: up to date (agreed 2026-12-23; updated 2026-12-24 for streaming TTS notes, capabilities/keyring DTOs, profile form robustness, removed legacy interruption fields, user-facing noise suppression toggle/dB level controls, the tabbed Settings screen, LLM context-window row/validation, audio device selects + microphone level meter + output volume, sound tags hidden in the chat display only, the dialogue-statistics UI — per-message stats, context-occupancy ring, right statistics panel — and the stats-panel UI revamp: shadcn Charts + Recharts (`^3.11.3`, lazy-loaded `StatsPanel` chunk) and a resizable session-only panel width; updated 2026-12-25 for the Journal window — second Vite entry, polling client, mock flags, entry points, bounds/theme sync; updated 2026-12-26 for the Settings → Voice phrase length limit slider and `ttsPhraseLimitRunes`, [ADR-0018](../decisions/0018-tts-phrase-limit.md), and for the statistics panel Messages block (`StatsMessagesBlock.tsx`, `getDialogueMessages`, decision JSON), [ADR-0020](../decisions/0020-per-message-statistics.md))
Date: 2026-12-26

Owner decision: **TypeScript + React**; state — **Zustand**, components — **shadcn/ui**,
styles — **Tailwind CSS**. The frontend is presentation and local UI state; business logic, data
and secrets live in Go. The contract with the backend: generated Wails bindings + events; the physical
structure and build entry points — [project-structure.md](../architecture/project-structure.md).

Versions checked 2026-12-23: npm packages — via `https://registry.npmjs.org/<pkg>/latest`,
the Wails template — from the sources of tag `v3.1.0` (<https://github.com/wailsapp/wails/tree/v3.1.0>);
actual installed ranges — `frontend/package.json` and `frontend/package-lock.json`.

## Stack and versions

| Package | Version (in `frontend/package.json`) | Note |
|---|---|---|
| Node.js | 26 (installed) | covers the engines of all packages below |
| npm | bundled with Node | package manager: the default, no extra setup, `PACKAGE_MANAGER` in the Wails Taskfile is already `npm`; we do not bring in bun/pnpm without a need; `package-lock.json` is committed |
| React / react-dom | `^19.3.1` | shadcn/ui and Zustand 5 support React 19; types — `@types/react ^19.3.4`, `@types/react-dom ^19.3.0` |
| TypeScript | `~5.9.3` | template major 5.x (latest registry is 7.x native compiler); moving to 7.x — after checking toolchain compatibility |
| Vite, @vitejs/plugin-react | `^8.4.5`, `^6.4.0` | |
| Tailwind CSS, @tailwindcss/vite | `^4.3.5`, `^4.3.5` | v4: CSS-first (`@import "tailwindcss"`, `@theme`), `tailwind.config.*` not needed; a Vite plugin instead of the PostCSS chain |
| shadcn (CLI) | 4.24.1 (latest) | `npx shadcn@latest init` / `add`; components are copied into `src/components/ui` and committed (including Charts `chart.tsx`, MIT); compatible with Tailwind v4 |
| Zustand | `^5.1.1` | per-feature stores, without provider wrappers |
| cn | `^0.5.2` | className merge helper; re-exported from `src/lib/utils.ts` (`export { cn } from "cn"`) so shadcn/ui components generated with the `@/lib/utils` alias keep working |
| recharts | `^3.11.3` (lock: `3.11.3`, MIT) | chart primitives for the statistics panel (paired with the copied shadcn `components/ui/chart.tsx`); peer `react-is@19` resolves; imported only by `features/chat/StatsCharts.tsx`/`StatsActivityCard.tsx`, which live in the lazy `StatsPanel` chunk (`React.lazy` in `ChatScreen.tsx`) — the main bundle stays free of Recharts |
| @wailsio/runtime | `3.1.0` | pinned by the generator in lockstep with the Wails CLI (v3.1.0 — [libraries.md](libraries.md)) |
| ESLint | `^10.17.0` | flat config (`eslint.config.js`): `@eslint/js ^10.0.1`, `typescript-eslint ^8.77.0`, `eslint-plugin-react-hooks ^7.1.1`, `eslint-plugin-react-refresh ^0.5.8`, `globals ^17.15.1`; ignores `dist`, `node_modules`, `bindings`; scripts `lint` (`eslint .`) and `lint:fix` |
| Vitest | **planned** (not installed) | no `vitest` in `package.json`/lock and no frontend test files; pure store/util logic only when added |

## Wails v3: template and build

- Scaffold — `wails3 init -t react`: in v3.1.0 the TypeScript template is called `react`
  ("React + Vite (TypeScript)"); `react-ts` is accepted as a legacy suffix, the JS variant — `react-js`.
- The template creates `frontend/` (`index.html`, `src/`, `vite.config.ts`, `tsconfig.json`) and a Taskfile
  in the root; `vite.config.ts` wires the `wails("./bindings")` plugin from `@wailsio/runtime/plugins/vite`.
- `wails3 dev` / `wails3 build` build the frontend and generate bindings into
  `frontend/bindings/github.com/lynvael/Lily/internal/ui/...`: JS modules with JSDoc
  (`chatservice.js`, `settingsservice.js`, `profilesservice.js`, `voiceservice.js`,
  `usageservice.js`, `journalservice.js`, `models.js`, `events/index.js`). We do not edit or commit
  generated code (`.gitignore`); in CI/builds it is generated in place.
- **Multi-entry build (Journal window):** `vite.config.ts` declares `build.rollupOptions.input` as
  `{ main: index.html, journal: journal.html }`, so the build emits `dist/index.html` and
  `dist/journal.html` (the Wails journal window loads `/journal.html` from the same embedded
  `frontend/dist` FS); both entries share modules and CSS. `journal.html` applies the stored theme
  (`lily.theme`, dark unless `"light"`) inline before React mounts to avoid a flash.
- `frontend/dist` (the `vite build` output) is embedded into the binary via `embed.FS` in the root
  `assets.go` (`package lily`, `//go:embed all:frontend/dist`); server/headless mode is out of scope
  (dropped 2026-12-24). `frontend/dist/.gitkeep` is a placeholder for embed on a clean clone: `.gitignore`
  ignores `frontend/dist/*` except `.gitkeep`; Vite recreates `dist` on build.
- Production frontend build: `tsc && vite build --mode production` (template scripts); the dev port
  is set by Wails (`WAILS_VITE_PORT`, default 5173 — avoids the Windows excluded port range that
  commonly covers 9245 — `strictPort`, also the fallback in `frontend/vite.config.ts`).
- The mock backend is a lazy dynamic-import chunk and is absent from the production build; see
  "Backend selection" below.

## `frontend/` structure

```
frontend/
├── src/
│   ├── app/                  # entry point, screen composition/routing
│   ├── journal/              # second entry point: main.tsx (Journal window: initBackend → JournalApp or JournalUnavailable)
│   ├── components/
│   │   ├── ui/               # shadcn/ui primitives (copied by CLI, committed; incl. chart.tsx — shadcn Charts over Recharts)
│   │   └── common/           # shared presentational components
│   ├── features/
│   │   ├── chat/             # chat: messages (soundTags.ts hides known TTS tags in assistant bubbles; MessageStats.tsx incl. exported MessageStatsDetail; ContextIndicator.tsx; StatsPanel.tsx + StatsPanelFallback.tsx + useStatsPanelLayout.ts + stats components incl. StatsMessagesBlock.tsx; statsFormat.ts, statsSeries.ts, statsTheme.ts), input, cancelling generation
│   │   ├── journal/          # Journal window: JournalApp/View/Header/Controls/List/Detail/Footer/Unavailable; journalParse.ts, journalFormat.ts, journalRows.ts, journalVirtual.ts, journalStream.ts, journalBounds.ts, journalCopy.ts; useJournalStream.ts, useVirtualWindow.ts, useJournalWindowBounds.ts, openJournalWindow.ts
│   │   ├── voice/            # voice: microphone button, state indicator
│   │   ├── settings/         # model profile + context-window row, sampling, prompt, AudioSettingsSection (devices, mic meter, output volume), voice controls (barge-in, noise suppression toggle + dB slider, phrase length limit slider, arbiter prompts Collapsible) in a tabbed SettingsScreen
│   │   └── integrations/     # planned: Discord connection/bindings/status (OpenCode is a separate future window)
│   ├── stores/               # Zustand: chatStore, voiceStore, settingsStore, profilesStore, uiStore (screen/theme + session-only stats panel state and width), integrationStore (planned)
│   ├── lib/
│   │   └── wails/            # typed wrappers over bindings and events
│   ├── hooks/                # shared hooks (event subscriptions, etc.)
│   └── styles/               # Tailwind entry point (globals.css), theme tokens (incl. --warning/--warning-foreground)
├── bindings/                 # generated by wails3; do not edit, do not commit
├── dist/                     # Vite build; embedded into the binary
├── eslint.config.js          # ESLint 10 flat config
├── index.html
├── journal.html              # second Vite entry for the Journal window
├── package.json / package-lock.json
├── vite.config.ts
└── tsconfig.json
```

In practice, the implemented frontend contains `features/chat` (incl. `MessageBubble.tsx`,
`soundTags.ts`, `MessageStats.tsx`, `ContextIndicator.tsx`, `StatsPanel.tsx`, `StatsCharts.tsx`,
`StatsCommon.tsx`, `StatsBreakdownCards.tsx`, `StatsActivityCard.tsx`, `StatsListCards.tsx`,
`StatsMessagesBlock.tsx`, `StatsOverallView.tsx`, `StatsProfileView.tsx`, `StatsResizeHandle.tsx`,
`StatsPanelFallback.tsx`, `useStatsPanelLayout.ts`, `statsFormat.ts`,
`statsSeries.ts`, `statsTheme.ts`),
`features/journal` (the Journal window components and pure/controller modules listed below),
`features/settings` (incl. `SettingsScreen.tsx`, `AudioSettingsSection.tsx`,
`EngineProfilesCard.tsx`, `ProfileForm.tsx`, `profileParams.ts`, `profileSecrets.ts`, `sampling.ts`),
`features/voice`, `stores/chatStore|settingsStore|profilesStore|voiceStore|uiStore`,
`lib/backend.ts|wailsBackend.ts|mockBackend.ts`, `src/journal/main.tsx`, `journal.html`;
`components/ui` holds the shadcn primitives
including `tabs.tsx`, `collapsible.tsx` (Radix) and `chart.tsx` (shadcn Charts over Recharts).
`features/integrations`,
`stores/integrationStore` and a separate `lib/wails/`/`hooks/` layer are planned (the current code
keeps backend wrappers in `lib/` and event subscriptions in feature hooks such as
`features/chat/useReplyEvents.ts` and `features/voice/useVoiceEvents.ts`).

Rules:

- Import direction: `app` → `features` → `components` → `components/ui`; `stores` and `lib`
  do not depend on `features`/`components`.
- Bindings are generated as JS modules with JSDoc and are not committed, so TS DTO types are currently
  mirrored manually in `src/lib/backend.ts` (checked against `internal/ui/dto.go`), and service modules
  are connected dynamically via `import.meta.glob` in `src/lib/wailsBackend.ts` using the masks
  `../../bindings/**/chatservice.js`, `../../bindings/**/settingsservice.js`,
  `../../bindings/**/profilesservice.js`, `../../bindings/**/voiceservice.js` (voice module
  optional), `../../bindings/**/usageservice.js` (usage module optional) and
  `../../bindings/**/journalservice.js` (journal module optional) — without generated bindings the
  project still compiles. Events are subscribed via `Events.On` from `@wailsio/runtime`.
- **Backend selection** — `initBackend(): Promise<Backend>` (memoized) and `getBackend()` in
  `src/lib/backend.ts`; `main.tsx` awaits `initBackend()` before rendering and on failure renders the
  `Lily cannot start` screen with the error text. Rules: `VITE_BACKEND=wails` without bindings → an
  error with the hint `wails3 generate bindings`; `VITE_BACKEND !== "mock"` with generated bindings →
  the Wails backend; `import.meta.env.DEV` or `VITE_BACKEND === "mock"` → the in-memory mock imported
  dynamically (`await import("./mockBackend")`, a separate lazy chunk; not present in the production
  bundle); production without bindings and without `VITE_BACKEND=mock` → an error with the same
  `wails3 generate bindings` hint (no silent mock). `getBackend()` throws if called before
  initialization. The mock (`mockBackend.ts`, browser development without Go) has canned replies and
  demo triggers `/fail`, `/slow`, `/new`, `/tags` (a reply with TTS sound tags, including a split
  tag), an in-memory profile catalog with engine descriptors/schemas and
  full capabilities (incl. `context_window` on the LLM profile and the `omnivoice` sound tags),
  derived secret refs with collision checks, a snapshot `keyringAvailable` flag,
  secret statuses (a `keyringSecrets` set), decision profiles and arbiter prompts, fake audio
  devices (`inputs`/`outputs`), validated `selectAudioInputDevice`/`selectAudioOutputDevice` and a
  simulated ~100 ms mic level monitor (start/stop, device existence check); deterministic fake
  reply stats (`/fail` partial time without usage, `/slow` with a tool step, `/tags` priced LLM with
  cache write/reasoning), per-conversation derived usage records (LLM + tool + STT + TTS +
  decision, including unpriced cases) returned by `getDialogueUsage`, and per-message statistics
  returned by `getDialogueMessages` (seeded per-message groups, live voice attribution of
  STT/TTS/decision records to messages, a decision call with parsed detail + raw response JSON,
  an unattributed record); it does not persist
  data and is never used in a production bundle.
- A store is a slice of feature state (selectors, no business rules); settings are persisted only
  through Go (`SettingsService`), not in localStorage. Settings edits are auto-saved after a 300 ms
  debounce (`SETTINGS_SAVE_DEBOUNCE_MS` in `settingsStore.ts`): there is no Save button; pending
  edits flush on leaving the settings screen/`beforeunload`; saves are serialized (one batch at a
  time, latest value wins), a failed batch is retried together with the next edit or by "Retry",
  and invalid values are not sent (`Fix invalid fields to save`); Saving…/Saved statuses remain;
  backend methods stay immediate.
- `components/ui` — shadcn primitives only; custom components go in `components/common`
  or inside a feature.

## Contract with Go

Bound services in `internal/ui` (a thin presentation adapter — [project-structure.md](../architecture/project-structure.md)):

**Implemented:**

| Service | UI scenarios |
|---|---|
| `ChatService` | sending a message, streamed reply, cancelling generation, conversation history; events `reply.*` (terminal payloads carry optional `stats`) and `conversation.created` (app tools); `Message.stats` (incl. `costMicros`/`costBreakdown` from the ledger) and `Conversation.context` |
| `UsageService` | dialogue usage summary `GetDialogueUsage(conversationId)` → `DialogueUsage{overall, profiles}` (Overall + per-profile aggregates for the right statistics panel); per-message statistics `GetDialogueMessages(conversationId)` → `DialogueMessages{messages, unattributed}` (message text + reply stats + per-kind usage groups + decision details; missing binding throws an actionable `wails3 generate bindings` error) |
| `SettingsService` | default LLM model profile (system prompt, sampling), STT/TTS/arbiter profile selects (`sttProfile`/`ttsProfile`/`arbiterProfileId`), arbiter prompts (custom + read-only built-in previews), audio input/output device IDs (`audioInputDevice`/`audioOutputDevice`, empty = system default), playback volume, TTS voice, voice barge-in toggle, noise suppression toggle + 0–40 dB level slider, phrase length limit slider (`ttsPhraseLimitRunes`, 20–1000, step 10, default 120); auto-save debounce (no Save button) |
| `ProfilesService` | engine profile catalog (LLM/STT/TTS/decision) CRUD, schema-driven parameter forms (incl. optional USD price params), read-only derived key name (`LILY_<TYPE>_<ID>`), write-only secret status/set/clear per profile, engine capabilities DTO (incl. sound tags) and snapshot keyring availability; profile deletion clears the derived keyring entry |
| `VoiceService` | sequenced microphone on/off/switch (`SetMicIntent(sequence, conversationID)`, empty ID = Off; transcription-only semantics), voice session state, barge-in decisions, volume, audio device listing (`GetAudioDevices`), microphone level monitor (`StartMicMonitor`/`StopMicMonitor`, ephemeral `voice.micLevel`) |
| `JournalService` | separate Journal window: `OpenJournal(bounds?)` (idempotent, restores+focuses), `GetJournalInfo` (paths, size/cap, backup availability, recording level, editable/locked reason, live flags), `ReadJournalTail`/`ReadJournalSince` (raw lines + generation/offset/rotated/truncated), `SetRecordingLevel(level)` (persist + live apply, env lock error), `OpenJournalLocation(source)` (reveal in Explorer); no Wails events — the window polls |

**Planned (not implemented):**

| Service | UI scenarios |
|---|---|
| `IntegrationService` | Discord connection, channel bindings, status; OpenCode is a future separate dialogue window/app tool (not an in-chat integration screen) |
| Streaming STT, wake-word, voice picker | separate future interfaces/screens — see "Future" |

Not implemented in the frontend: i18n (UI copy is English), Discord UI (`features/integrations`), the future OpenCode separate window, streaming STT partial results, Vitest tests. `features/voice`, `stores/voiceStore`, `VoiceService` bindings, the tabbed settings screen (Model with the context-window row and validation, Audio with device selects/mic meter/output volume, Voice with the speech/interaction cards and the collapsed advanced prompts, Engine profiles), the profiles/secrets UI, sound-tag hiding in `features/chat`, the chat statistics components, the Journal window (`features/journal`, second entry `journal.html`) and the startup error screen are implemented. Streaming TTS is a backend capability (`StreamingSynthesizer`, [ADR-0011](../decisions/0011-streaming-tts.md)) and needs no separate UI control; linear echo cancellation is always on with the microphone (SpeexDSP, [ADR-0013](../decisions/0013-echo-cancellation.md)) and has no off switch, while its preprocessor noise suppression is user-configurable via the two voice settings controls.

- Methods take primitives/DTOs and return DTOs/errors; domain types are not exposed outward
  (contracts — [ports.md](../architecture/ports.md)).
- Streamed replies — via Wails events `reply.delta`, `reply.done`, `reply.failed`,
  `reply.cancelled` for text and voice turns. Payload fields — camelCase from the JSON tags of
  `internal/ui/dto.go`: `conversationId`, `messageId`, plus `delta` / `text` / `error`, and an
  optional `stats` (`MessageStats`) on the three terminal events (omitted when nil);
  `SendMessage(conversationID, text)` immediately returns the `messageId` of the assistant
  message, and further chunks and the terminal state come as events. `conversation.created
  {conversationId, title}` comes from the `create_conversation` app tool: the UI starts selecting
  the new conversation before refreshing the list (`chatStore.handleConversationCreated`:
  `selectConversation(event.conversationId)`, then awaits `loadConversations()` and the selection)
  so a `voice.state` event for it cannot retarget back to the origin; this works for text and
  voice (`voice/app` also switches its session target and emits `voice.state` with the new
  `conversationId`). Voice events:
  `voice.state {state, sessionId, conversationId, micEnabled, error?}`, `voice.transcript
  {conversationId, text}`, `voice.interruption {sessionId, conversationId, decision, transcript}`,
  `voice.micLevel {level, error?}` (ephemeral microphone level sample: normalized `[0,1]`,
  `error` omitted when empty; never spooled — camelCase; legacy `emotion`/`style`/`retort` fields
  were removed from the Go event and DTO, and `internal/voice/app/event_contract_test.go` pins the
  event kinds and payload fields against `internal/ui/dto.go`). In the UI — the
  `src/lib/wailsBackend.ts` wrapper and
  `Events.On` from `@wailsio/runtime` with unsubscribe in `useEffect`; `useReplyEvents` and
  `useVoiceEvents` (which also subscribes `voice.micLevel` → `voiceStore.applyMicLevel`) are
  called once at `App` level. `voice.transcript` adds an optimistic user
  message to the active conversation (`chatStore.applyVoiceTranscript`, `temp_voice_` id, dedupe)
  and reconciles it when the voice-turn `reply.*` terminal event arrives; while the mic is on the
  voice target follows the active conversation through guarded navigation in `chatStore`.
- `VoiceService` (thin wrapper over `voice/app.Service`): `SetMicIntent(sequence int64,
  conversationID string) (bool, error)` is the bound microphone on/off/switch method — the UI
  passes a positive monotonically increasing sequence and the ID of the currently open
  conversation (which must exist — new conversations come from the `create_conversation` app
  tool or the "New conversation" button, not implicitly from the first speech segment; empty ID
  = Off, whitespace/unknown ID → error). It returns `true` only when the intent was applied and
  `false` (without error) when it was stale/superseded; validation or capture errors are wrapped
  as `ui: set mic intent: %w`. The app-level `EnableMic(conversationID)`/`DisableMic()` methods
  remain on `voice/app.Service` for existing app tests/internal callers and are not bound to
  Wails. Also: `GetVoiceStatus() VoiceStatus` (`state`, `available`, `micEnabled`, `volume`),
  `SetVolume(v float64)` (0..1), `GetAudioDevices() (AudioDevices, error)` (`{available, inputs,
  outputs}` with `AudioDevice {id, name, isDefault}` items; when voice is unavailable returns
  `available=false` with empty, non-nil lists and no error), `StartMicMonitor(deviceID string)`
  (empty = system default; `voice/app.ErrMonitorSuperseded` is treated as success; other errors
  are wrapped as `ui: start mic monitor: %w`) and `StopMicMonitor()` (idempotent; wrapped as
  `ui: stop mic monitor: %w`). In an unsupported `!cgo` compilation (builds are CGO-only)
  `StartMicMonitor` returns `ErrUnavailable`, a microphone-on `SetMicIntent` returns an error and
  empty-ID Off is accepted; `StopMicMonitor` succeeds.
  `wailsBackend` maps missing voice bindings to `{available: false, inputs: [], outputs: []}` for
  devices, no-ops for monitor start/stop, and `false` for `setMicIntent`; when the voice module
  exists but lacks `SetMicIntent` it throws `VoiceService.SetMicIntent is missing from generated
  bindings: run wails3 generate bindings`; device fields are normalized (`id`/`name`/`isDefault`
  defaults). `mockBackend.setMicIntent` validates a positive safe-integer sequence, returns
  `false` for sequences at or below the high-water mark and for superseded attempts, treats empty
  conversation ID as Off, rejects an unknown conversation, and updates the mock voice state and
  events.
  Mic semantics: a microphone-on intent opens capture and makes speech transcription/sending
  active (including during `speaking` for barge-in when the `bargeIn` setting is on); an empty-ID
  intent is **microphone off only** — it stops capture/transcription/sending speech and clears
  pending utterances, and never cancels Lily's current LLM reply, TTS or playback and never ends
  the session (state continues to `idle` when the reply finishes). `Stop` is not bound to the mic
  button. Voice turns are ordinary messages in that conversation: the UI stays on the chat
  screen and consumes `reply.*` events as for text. In an unsupported `!cgo` compilation (builds are CGO-only)
  `available=false` and a microphone-on intent returns an error (controls hidden/disabled from the status, not from a build
  flag). `state` includes `arbitrating` while the optional arbiter is deciding a barge-in.
  Enabling while already enabled: same `conversationID` → idempotent no-op (`true`); different
  `conversationID` → switches the session target (the in-flight reply stays in the origin
  conversation and is not cancelled, an in-flight capture/STT/arbiter attempt is not cancelled,
  the pending queue is cleared, VAD/segmenter are reset, `voice.state` is emitted with the new
  `conversationId`); Off while already off is accepted as applied. Newer sequences fence older
  validations and pending capture opens on the command loop and again before application;
  superseded intents return `false` (no `ErrEnableSuperseded` reaches the UI), and an intent
  whose capture open fails returns the error.
- `voiceStore` and `chatStore` guards: `voiceStore` keeps the actual `micEnabled`/`conversationId`
  (from `GetVoiceStatus`/`voice.state`) separate from the logical `micDesired`/
  `desiredConversationId` (true while the user wants the mic on, including while an open is
  pending). Intent sequences come from `nextMicIntentSequence()` (positive safe high-water
  persisted in `localStorage` `lily.micIntentSequence`, floored by `Date.now() * 1000` so a
  renderer reload still exceeds the backend's last accepted sequence). A `false` ack or error
  reconciles the desired state to the actual reported state and surfaces the error; a settled
  `voice.state` event with an error and `micEnabled=false` clears the desired on state (capture
  auto-off). `MicButton` treats `micDesired || micEnabled` as on, so Off stays reachable while an
  enable is pending, and a pending disable keeps it disabled via `busy`.
  `chatStore.selectConversation` calls `voiceStore.guardConversationTarget(id)` before switching:
  when a guard promise is needed it sets `pendingConversationId` (the `ConversationList` row shows
  a `Loader2` spinner, `aria-busy`, and sr-only "Switching…"), awaits the guard and commits only
  if this selection is still current and the guard resolved `true`; `guardConversationTarget`
  returns `null` when the switch is already safe or a promise that waits for/requests the
  authoritative intent ack (Off when mic is desired off, enable/re-target when desired on).
  Startup auto-selection of the first conversation passes `skipVoiceSync: true` (unless a voice
  intent is in flight) so a status-only `micEnabled` does not retarget the mic; deleting a
  pending target invalidates that selection and re-guards the active conversation (or turns the
  mic off when none is active), and deleting the active conversation turns the mic off before
  clearing the thread.
  History reads are guarded too: `messagesLoaded` distinguishes a loaded (possibly empty)
  conversation from an unloaded/failed one, `historyError` renders an alert + Retry in
  `MessageList` (`retryLoadMessages`), `Composer` disables input/send until history is loaded
  (placeholders "Loading conversation…" / "Conversation history failed to load — retry to
  send"), and `sendMessage` is a no-op before `messagesLoaded`. Loads track a request sequence
  and `liveMessagesVersion` so a stale snapshot never overwrites optimistic sends, deltas or
  terminal events; a terminal voice reconciliation arriving while the initial load is in flight
  is deferred until that load settles.
- `SettingsService`: `GetSettings()` returns `defaultModel { llmProfileId, systemPrompt, params }`,
  `sttProfile`, `ttsProfile`, `arbiterProfileId`, `arbiterSystemPrompt`, `arbiterDefaultPrompt`
  (read-only built-in), `arbiterRetortPrompt`, `arbiterRetortDefaultPrompt` (read-only built-in),
  `playbackVolume` (0..1), `ttsVoice` (free text), `bargeIn` (bool, default false),
  `noiseSuppression` (bool, default true), `noiseSuppressionDb` (integer 0..40 dB, default 15),
  `ttsPhraseLimitRunes` (integer 20..1000 runes, default 120),
  `audioInputDevice` and `audioOutputDevice` (opaque device IDs, `""` = system default).
  `wailsBackend.normalizeSettings` fills missing `noiseSuppression`/`noiseSuppressionDb` from
  older generated bindings with `true`/15, missing `ttsPhraseLimitRunes` with 120 and missing
  `audioInputDevice`/`audioOutputDevice` with
  `""`. There are no
  profile lists in the DTO anymore: profile options and schemas come from
  `ProfilesService.GetProfiles()`. `UpdateDefaultModel(args)` returns `void` (`Promise<void>`) —
  `SettingsService` only maps the DTO to `settings/app.DefaultModelPatch`; the domain merge lives in
  `settings/app.UpdateDefaultModelPatch` (starts from `DefaultGenerationParams()`, nil/omitted
  fields → backend default, explicit `0` preserved, `Stop: []` overrides the default), so the UI
  re-reads `GetSettings()` after saving because the backend normalizes/merges `params`; an empty
  `sttProfile`/`ttsProfile`/`arbiterProfileId` means "not selected" (arbiter empty = immediate
  yield); there are also `SelectSTTProfile(id)`, `SelectTTSProfile(id)`,
  `SelectArbiterProfile(id)` (decision profiles only), `UpdateArbiterSystemPrompt(prompt)`,
  `UpdateArbiterRetortPrompt(prompt)` (trimmed, ≤8000 runes, empty = built-in), `UpdatePlaybackVolume(v)`,
  `UpdateTTSVoice(voice)`, `UpdateBargeIn(enabled)`, `UpdateNoiseSuppression(enabled)`,
  `UpdateNoiseSuppressionDb(db)`, `UpdateTTSPhraseLimitRunes(runes)`, `SelectAudioInputDevice(id)`,
  `SelectAudioOutputDevice(id)` —
  all return `void` (`Promise<void>`). Backend
  methods are immediate (no server-side debounce). The frontend debounces **all** settings changes
  by 300 ms after the last edit (no Save button; Saving…/Saved statuses and a Retry button on error
  remain; invalid values are not saved and show an error under the field/footer; leaving Settings
  or `beforeunload` flushes pending edits). The Settings screen is tabbed — Model / Audio / Voice /
  Engine profiles — with a sticky footer status on every tab and a `max-w-4xl` column; the Engine
  profiles tab stays mounted (`forceMount`, `hidden`) so profile form drafts survive tab switches;
  Model and Voice tab triggers show an error dot while invalid (`TabErrorDot`, sr-only "(has
  validation errors)"). Model tab: LLM profile select (empty hint "No profiles configured — "
  + link "open Engine profiles"), a read-only "Context window" row built from the selected LLM
  profile's `params.context_window` (`N tokens` or "Not set — conversation history is not trimmed",
  with an "Open Engine profiles" link), system prompt, generation params in a 2-column grid.
  `validateParamsDraft(draft, contextWindow)` adds the rule `maxTokens <= floor(contextWindow/4)`
  using `DEFAULT_MAX_TOKENS = 2048` when the Max tokens field is empty; the message is
  `At most N (a quarter of the W-token context window)` and blocks saving. Voice tab: Speech card
  (STT/TTS selects with "None (not selected)" and empty-profile link hints, free-text TTS voice,
  phrase length limit slider `ttsPhraseLimitRunes`) and Interaction card (barge-in, noise
  suppression + dB slider, decision model select,
  `Collapsible` "Decision and retort prompts (advanced)" — collapsed by default with both built-in
  prompts read-only, custom textareas and Reset to default). Audio tab:
  `AudioSettingsSection` (see "Voice UX" below).
  Playback volume (Audio tab) applies to playback immediately via
  `VoiceService.SetVolume` while `playbackVolume` is persisted through the debounced settings
  update. `ttsVoice` is a free-text field (empty = engine/profile default; max 100 characters);
  there is no voice list from the provider in the MVP — a picker replaces it when a provider
  exposes a voice endpoint. The Speech card also has the phrase length limit `Slider`
  (`ttsPhraseLimitRunes`: min `MIN_TTS_PHRASE_LIMIT_RUNES` 20, max `MAX_TTS_PHRASE_LIMIT_RUNES`
  1000, step `TTS_PHRASE_LIMIT_STEP_RUNES` 10, default `DEFAULT_TTS_PHRASE_LIMIT_RUNES` 120, label
  "Phrase length limit", live readout `<N> characters`, hint "Soft limit: Lily waits until at
  least this many characters of a reply are buffered, then speaks up to the next sentence
  boundary. Lower speaks sooner in shorter phrases; higher gives longer phrases with more delay.
  Applies from the next reply."); the hint is linked via `aria-describedby` and the shared
  `Slider` primitive forwards `aria-describedby` to its Thumb; changes auto-save with the same
  300 ms debounce and apply from the next voice reply (an in-flight reply keeps its splitter);
  the mock validates an integer 20..1000 ("Phrase length limit must be an integer between 20 and
  1000 characters") and `normalizeSettings` defaults a missing value to 120. `bargeIn` is a "Voice barge-in (hands-free)" toggle (default off
  until the manual hardware smoke gate; off = half-duplex fallback): hint "Lets you interrupt Lily
  while she is speaking — works with speakers or headphones. Lily cancels her own voice from the
  microphone; turn off for half-duplex if she still interrupts herself. A headset's hardware mute
  switch isn't visible to Lily, so barge-in cannot work while muted.". Linear echo cancellation is
  always on with the microphone ([ADR-0013](../decisions/0013-echo-cancellation.md)) and has no
  switch. The voice card also exposes the only user DSP controls: a `Switch` "Noise suppression"
  (`noiseSuppression`, default on) with hint "Suppresses background noise and Lily's residual echo
  from the microphone." and a `Slider` "Noise suppression level" (`noiseSuppressionDb`, min 0, max
  40, step 1, showing `<db> dB`, default 15, disabled when the toggle is off) with hint "Maximum
  attenuation 0–40 dB; higher values suppress more but may make interrupting harder.". Turning it
  off leaves linear AEC running (only preprocessor suppression is bypassed; Speex estimates the
  noise floor adaptively, so there is no separate Auto control); `db=15` preserves the tuned
  15/40/15 behavior; changes are auto-saved with the same 300 ms debounce and applied live on the
  backend's next ~100 ms poll. The mock applies both fields and rejects `noiseSuppressionDb` that
  is not a finite integer in 0..40 ("Noise suppression level must be an integer between 0 and 40
  dB"). When `bargeIn` is off, frames during `speaking` are dropped; when on, barge-in can interrupt Lily
  (optionally via the decision-model arbiter selected in Settings — only `decision` profiles are
  listed; helper text explains empty = yield immediately).
  The two arbiter prompts show the built-in text read-only (`<pre>`), a custom textarea and a
  "Reset to default" button; helper texts explain that the outcome keys stay fixed and that the
  retort prompt is transient and used only for retort replies.
- `ProfilesService` (`profilesservice.js`): `GetProfiles()` returns `{profiles, engines,
  keyringAvailable}` — `EngineProfile { id, type, engine, endpoint, model, secretRef, hasSecret,
  secretSource, keyringStored, keyringAvailable, params }` and engine descriptors `{ id, type,
  displayName, description, capabilities, params: ParamSpec[] }` of all four kinds
  (LLM/STT/TTS/decision); `secretRef` is **read-only and derived** from `type`/`id`
  (`LILY_<TYPE>_<ID>`; the profile DTO exposes it, profiles store no `secret_ref`).
  `EngineDescriptor.capabilities` is `EngineCapabilities { streaming, languages, voices,
  sampleRates, formats, soundTags, maxContextTokens }`; Go always emits slice fields as JSON arrays
  (`[]`, never `null`) and `wailsBackend.ts` normalizes missing/legacy capabilities (`normalizeCapabilities`)
  so older bindings still load; `soundTags` are surfaced to the UI through this DTO.
  `ProfilesSnapshot.keyringAvailable` is the snapshot-level keyring probe (independent of profiles,
  so it is meaningful on a fresh install with zero profiles); a failed per-profile secret status in
  Go degrades that profile to source `none`/no flags instead of failing the snapshot.
  `CreateProfile`/`UpdateProfile(input: ProfileInput)` take
  `{ id, type, engine, endpoint, model, params }` — **no secret reference field** — and return the
  saved profile with fresh derived secret status; `DeleteProfile(kind, id)` surfaces the backend
  "profile in use" error and, on success, the backend best-effort deletes the profile's derived
  keyring credential; `SetSecret(ref, value)` and `ClearSecret(ref)` remain ref-based (the ref
  is the derived key name) and return `SecretStatus { ref, hasSecret, source, keyringStored,
  keyringAvailable }`. Secret values are write-only and never returned. Settings → "Engine profiles"
  tab groups profiles by type (inline create/edit/delete with a confirm step), renders a
  schema-driven `ProfileForm` (`profileParams.ts`: string/number/integer/boolean/enum controls,
  defaults from the schema, client validation for required/number/integer/min/max/enum — no
  `step` check, `step` only sets the number input attribute; params built as JSON); booleans use a `Switch` defaulting to `false` (no unset/tri-state) and `buildProfileParams`
  always emits an explicit `true`/`false`; an optional enum's empty option is labeled `Default
  (<value>)` when the schema has a default and `Not set` otherwise. For the `openai` LLM engine
  the schema carries `context_window` (integer, default `16384`): `ProfileForm` prefills it only
  for a new profile (`defaultsDraft`); an existing profile whose params lack the key shows the
  numeric field empty (`draftFromProfileParams`/`absentDraftValue`), and `buildProfileParams`
  omits an empty number/integer field from saved params, so clearing the field saves a profile
  without `context_window` — "no trimming", matching the field help (see `internal/ui` and
  [ADR-0014](../decisions/0014-llm-context-budget.md)).
  The form computes the derived
  key name read-only as type and id are entered and shows the key section in create mode too
  (`deriveSecretRef(type, id)`; no Secret reference input), and when the selected engine has no
  registered descriptor in the snapshot it keeps the existing params, shows an inline error and
  disables Save (`descriptorUnavailable`). A per-profile key section (`profileSecrets.ts`)
  provides source label (`From environment`, `From .env`, `Stored in keyring`, `Not set`),
  Set/Replace/Clear for the derived ref, warnings when env/`.env` overrides the keyring and when
  the keyring is unavailable (`resolveSecretStatus` treats the snapshot-level `keyringAvailable`
  as authoritative and falls back to aggregating profile flags for older bindings), plus an inline
  confirm for deletion. `profilesStore` keeps the snapshot, caches secret statuses and reloads
  after mutations; list rows show a `Key: env|.env|keyring|none` badge with a
  `Key <ref>: <source label> (stored in keyring)` tooltip when the key is in the keyring.
  `EngineProfilesCard` stays mounted while another tab is active (`forceMount`, `hidden`) so
  profile drafts and secret inputs survive tab switches.
- `UsageService` (`usageservice.js`): `GetDialogueUsage(conversationId)` returns
  `DialogueUsage { overall, profiles }` mirroring `internal/ui/dto.go` (`OverallUsage` with
  `models []ModelRef`, `llmTokens`/`decisionTokens` + known flags, decode rate, avg TTFT,
  per-kind calls/times/quantities, `failedCalls`/`cancelledCalls`, `cost CostSummary`;
  `ProfileUsage` single-kind with `kind/profileId/model/calls/failedCalls/cancelledCalls`,
  `tokens`/`tokensKnown`, `decodeTokensPerSecond?`, `avgTtftMs?`, `timeMs`, `audioInMs`,
  `charsIn`, `audioOutMs`, `cost`; `CostSummary { costMicros?, pricedCalls, unpricedCalls }`).
  `wailsBackend.ts` normalizes missing/legacy fields (`normalizeMessageStats`,
  `normalizeDialogueUsage`, etc.; missing stats → `null`, missing arrays → `[]`) and throws an
  actionable error when the `usageservice` bindings are missing or lack `GetDialogueUsage`
  (`usageService bindings not found … run wails3 generate bindings`).
- Cancellation — a bound method call (`CancelGeneration`), not a local emulation; the UI reflects the
  terminal event, not its own assumption. Microphone off (empty-ID `SetMicIntent`) is not
  cancellation (the reply/playback continues); the voice session has no user-facing Stop.
- In an unsupported `!cgo` compilation (builds are CGO-only) voice is unavailable (no audio adapters registered in the stub): voice controls are hidden or
  disabled based on the backend status (`available=false`), not on a frontend build flag.

### Chat statistics (implemented)

Grounded in [ADR-0016](../decisions/0016-dialogue-statistics.md) (incl. its 2026-12-24 Amendment for the charts/resize revamp), [ADR-0020](../decisions/0020-per-message-statistics.md) (Messages block, decision detail), [ui-ux.md](../design/ui-ux.md) §3 and [libraries.md](libraries.md) ("Frontend chart dependency"); all components live in `features/chat` and derive/format through the pure modules `statsFormat.ts`, `statsSeries.ts` and `statsTheme.ts`:

- **Formatting, series & theme helpers** (`statsFormat.ts`/`statsSeries.ts`/`statsTheme.ts`; no React/store access; display-only rounding, storage integer micro-USD/ms; unknown → `—` or hidden, never `0`): `statsFormat.ts` — `formatTokens` (`840`, `512`, `1.2k`, `12.4k`, `1.2M`), `formatDurationMs` (`850 ms`, `2.1 s`, `1m 12s`), `formatSpeed` (`42.3 tok/s`), `formatPercent` (`16%`), `formatPercentPrecise` (configurable decimals, trailing zeros trimmed: `97.46%`, `12.5%`), `formatUsd`/`formatCost` (`$0.0042` under $1 with half-up rounding, `<$0.0001` below half a ten-thousandth, `$1.23` otherwise; `~$…` estimate prefix), `formatCostSummary` (`Not priced` when `costMicros` absent), `formatCostBreakdown` (`Input … · Output … · Cached … · Cache write …`, present fields only), `formatUnpricedNote` (`N billable call(s) not priced`), `formatKindLabel`/`formatModelRef`/`formatProfileModel` (`LLM · openai-main · gpt-4o-mini`, `openai-main · gpt-4o-mini`), `formatMessageMeta`, `formatMessageDateTime` (local `YYYY-MM-DD HH:mm:ss`; `—` for empty, raw string for unparseable), `formatPrettyJson` (`JSON.stringify(JSON.parse(raw), null, 2)`, raw fallback when unparseable), `formatDecisionCallMeta` (`recordId · occurredAt · outcome · duration · tokens · cost · Effective: … · Fallback: …`), `contextRatio`, `modelStepCount`, `toolCallCount`, `hasDialogueUsage`, `profileKey` (stable JSON of kind/profileId/model), `countWithOutcomes`, `outcomeNote`, `callsLabel`, `splitTokenBuckets` (non-double-counting uncached/cached/cache-write/output composition), `cacheHitRatio`, `timeSplitRows` (only kinds with calls); `statsSeries.ts` — `replySeries(messages, ordinals?)` (per-reply point per assistant message with stats: `ordinal`, profile/model, status, tokens, cost, context tokens/window, wall ms, decode tok/s; messages without stats skipped; `ordinals` is an assistant message id → 1-based assistant-reply index map over **all** assistant messages, including stats-less ones, so `Reply #N` is the true assistant-reply ordinal; without the map it counts assistant messages in the passed array; `StatsOverallView` builds the map from all assistant message ids and passes the stats-bearing messages) and `aggregateToolUsage(messages)` (per-tool count/failed/time from message `toolCalls` only); `statsTheme.ts` — `Tone = 1..6 | "neutral" | "danger"`, `TONE_BG`/`TONE_STROKE`/`TONE_TEXT` (`bg-/stroke-/text-chart-N`, `muted`/`destructive`) and `TONE_CSS` (`var(--chart-N)`, `var(--muted)`, `var(--destructive)`), `kindTone`/`kindIcon`/`replyTone`/`timeRowTone` (fixed kind mapping: llm→1/`Cpu`, stt→2/`Mic`, tts→3/`Volume2`, decision→4/`GitBranch`, tool→5/`Wrench`).
- **Per-message stats** (`MessageStats.tsx`, rendered from `MessageBubble.tsx` in a `group/msg` container after the bubble and any failed/cancelled caption, only for assistant messages with `stats != null` and status `completed`/`failed`/`cancelled`): trigger is a ghost `<button>` with `aria-expanded`/`aria-controls` (id from `useId`), chevron `aria-hidden`, visible on hover/focus-within/touch (`opacity-0 group-hover/msg:opacity-100 group-focus-within/msg:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100`, forced visible when expanded), still in the tab order. Collapsed line = `formatMessageMeta`: priced cost `~$…` (when `costMicros` present), prompt `in`/completion `out` (when tokens reported), decode speed (when computable), wall time always, tool count when > 0, joined with `·`. Expanded inline panel (`rounded-lg border bg-background/60 p-2.5`, `<dl>` 2-column grid) sections: **Tokens** (Input; `of which cached` (+ hit %) indented, only when cached > 0; Cache write indented, only when > 0; Output; `of which reasoning` indented, only when > 0; Total; footer `Token usage not reported by the provider.` when no tokens), **Cost** (`Estimated cost (USD)` → `~$…` or `Not priced`; breakdown line as footer when `costBreakdown` exists), **Speed** (Time to first token, Decode speed, Decode time — shown only when tokens known and `decodeMs > 0`, else `—`; Model calls = model step count), **Time** (Model, Tools, Other = `max(0, wall − model − tool)`, Total (wall)), **Tools** (only when `toolCalls.length > 0`: each name with `N call(s) · duration` and `· N failed` when > 0), **Context** (window set: `used / window tokens (N%)` + thin muted bar, or `—` when tokens unknown; window 0 → `Window not set`), **Model** (profile · model when present). Component-local `expanded` state (not persisted). The detail body is exported as `MessageStatsDetail({stats, className, sectionHeadingLevel = "h3" | "h4" | "h5" | "h6", framed = true})` and reused by the Messages block (`framed={false}`, `sectionHeadingLevel="h6"`) so the wording and sections stay identical; `MessageStats` keeps its wrapper (ghost trigger with `aria-expanded`/`aria-controls`, framed detail).
- **Context-occupancy indicator** (`ContextIndicator.tsx`, placed in `Composer.tsx` between the `Textarea` and the Send button → `MicButton | Textarea | ContextIndicator | Send`): reads `chatStore.context` (`{usedTokens, windowTokens}` from `Conversation.context` or the last terminal reply stats; `contextAfterTerminal` clears it when a terminal event's stats have no reported context tokens). Hidden when `context` is null or `usedTokens` is not a finite non-negative number. Shows a 14 px SVG ring (radius 8, background circle + arc `used/window`, `text-muted-foreground`, `text-destructive` at ratio ≥ 0.9, `aria-hidden`) only when `windowTokens > 0`, followed by `formatTokens(usedTokens)` in `tabular-nums`; it is a ghost `<button>` whose `aria-label`/`title` read `Context: 20.4k of 128k tokens, 16%. Open statistics` (window unset: `Context: 20.4k tokens (window not set). Open statistics`; while streaming: appends `Updates when the reply finishes.` and dims to `opacity-70`), click opens the right panel via `openStatsPanel(STATS_OVERALL_SELECTION)`; hover accent + `focus-visible` ring.
- **Right statistics panel** (`StatsPanel.tsx`, lazily mounted by `ChatScreen.tsx`): `ChatScreen.tsx` imports it with `React.lazy(() => import("./StatsPanel"))` and renders it inside `<Suspense fallback={<StatsPanelFallback layout={...} overlayTop={...} />}>` only while `uiStore.statsPanelOpen` (default false, session-only, never in localStorage). `ChatScreen` owns the layout: `useStatsPanelLayout(containerRef)` measures the chat container in a `useLayoutEffect` (first paint already uses the right mode) plus a `ResizeObserver`, ignores zero/hidden measurements, and passes the resolved `layout` (`mode`/`width`/`minWidth`/`maxWidth`) to both `StatsPanel` and `StatsPanelFallback.tsx` (panel-shaped spinner + sr-only `Loading statistics…`, same classes). `ChatScreen` also measures the header height (`useLayoutEffect` + `ResizeObserver` on the header) for the overlay top offset. Recharts and the panel components live only in this lazy chunk — the main bundle does not import Recharts (bundle check at the revamp: main ~159 kB gzip, stats chunk ~140.64 kB gzip). Layout: `ChatScreen` is `relative flex h-full min-h-0` with the chat column `flex min-w-0 flex-1 flex-col`; the panel is `<aside id="stats-panel" aria-label="Dialogue statistics">` with inline `width` (`flex min-h-0 min-w-0 flex-col border-l`, `bg-card/40` in normal/shrink, `bg-card` in overlay) and `relative h-full shrink-0` in normal/shrink or, in overlay mode, `absolute right-0 bottom-0 z-30 shadow-xl` with inline `top: headerHeight` (below the chat header so the toggle stays visible; the header is `relative z-40 bg-background` while overlaying and the chat body `<div>` gets `inert={overlay}`); `key={activeConversationId ?? "none"}` remounts per conversation. **Layout modes** (`useStatsPanelLayout.ts`, shared by panel and fallback): with `available = containerWidth − STATS_PANEL_MIN_CHAT_WIDTH (360 px)` — **normal** when unmeasured or `available ≥ 320` (container ≥ 680 px): width = `min(clamp(statsPanelWidth), max(1, min(640, floor(available))))`, min = min(320, max), and the stored width is tightened to the capped max when it exceeds it — only while the panel is open (closed panel never rewrites the user's width when the window shrinks); **shrink** when `available` is 200–319 (container 560–679 px): panel width = `min(preferred, floor(available))` (max 200–319, panel shrinks toward available width so the chat keeps 360 px) and the stored preference is left untouched; **overlay** when `available < 200` (container < 560 px): the panel overlays the chat below the header, width = `min(preferred, min(640, containerWidth))` (min = min(320, max)) and the stored preference is not tightened. `statsPanelWidth` in the store is only tightened in normal mode, with a real positive measurement, **while the panel is open** (`useStatsPanelLayout(containerRef, open)`); a closed panel never rewrites the stored width when the window shrinks. Header toggle button in the chat header next to `VoiceIndicator`/`StreamingIndicator` (lucide `ChartColumn`, ghost icon `Button`, `aria-label="Toggle dialogue statistics"`, `aria-expanded`, `aria-controls="stats-panel"`, title "Dialogue statistics") keeps a ref for focus restoration. Sticky panel header: `h2` "Dialogue statistics" + close `X` (`aria-label`/`title` "Close statistics") + scope `Select` (`aria-label="Statistics scope"`, trigger ref for focus restoration). `uiStore` holds `statsPanelOpen`, `statsPanelSelection` (default `STATS_OVERALL_SELECTION = "overall"`, reset to Overall on conversation switch; `openStatsPanel(selection?)`, `closeStatsPanel`, `toggleStatsPanel`, `setStatsPanelSelection`) and `statsPanelWidth` (default `STATS_PANEL_DEFAULT_WIDTH = 360`; session-only, not persisted; `setStatsPanelWidth` clamps to 320..640). **Resize** (`StatsResizeHandle.tsx`): 6 px (`w-1.5`) handle on the panel's left edge (`absolute inset-y-0 left-0 z-20`, `col-resize`, visible line on hover/focus/drag), `role="separator"`, `aria-orientation="vertical"`, `aria-label="Resize statistics panel"`, `aria-valuemin`/`aria-valuemax`/`aria-valuenow` (mode-resolved bounds), `aria-valuetext="<width> pixels"`, `tabIndex={0}`, `title="Drag to resize · double-click to reset"`. Pointer drag uses pointer capture (`setPointerCapture`; drag left widens) with `user-select: none` and `col-resize` cursor on `document.body` restored on release/cancel/lost capture/unmount; keyboard ArrowLeft widens / ArrowRight narrows by 16 px (Shift: 32), Home → min, End → max (preventDefault); double-click resets toward 360 within the mode bounds; resize callbacks fire only when the clamped value changes. **Focus restoration**: profile selection is autofocus-gated by `autoFocusBack` — `StatsPanel` sets it true only on user-initiated selection (scope selector changed to a profile, or a profile row clicked) and false on back, so resolving a stored selection after async load does not steal focus; `ProfileView` focuses its "All statistics" back button when `autoFocusBack`; going back to Overall moves focus to the scope selector trigger (`StatsPanel` effect on effective selection change); closing the panel moves focus to the chat-header toggle (`ChatScreen` effect); when overlay mode turns on and focus was inside the chat body (or on `document.body`), focus moves to the chat-header toggle so the toggle stays reachable while the body is `inert`. Scope `Select` lists **Overall** first then one entry per `ProfileUsage` (`formatModelRef`, value = `profileKey` JSON of kind/profileId/model); a vanished profile selection falls back to Overall. Data: `getBackend().getDialogueUsage(conversationId)` and `getBackend().getDialogueMessages(conversationId)` (its own message state and request sequence guard) on mount/conversation change; while open a 500 ms debounced refresh on terminal `reply.*` events of the active conversation and on `voice.state` transitions to `listening`/`idle` (only when the event's conversation matches the active one); stale responses ignored via a request sequence counter. States: loading `Loading statistics…` (`role="status"`, spinner), error text (`role="alert"`) + outline `Retry`, no conversation `No conversation selected.`, empty (`hasDialogueUsage` false) `No usage recorded for this dialogue yet.`. `messages`/`messagesLoading`/`messagesError`/`onMessagesRetry` are passed to both `OverallView` and `ProfileView`, which render `StatsMessagesBlock` (Overall last; profile view after the cost footnotes, filtered by the selected `(kind, profileId, model)`).
  - **Charts** — Recharts through the copied shadcn Charts component `components/ui/chart.tsx` (`ChartContainer` + `ChartConfig`, `ChartTooltip`/`ChartTooltipContent`, `ChartLegend`/`ChartLegendContent`, `ChartStyle`; MIT, committed in the repo): renderers in `StatsCharts.tsx` — `ContextRing` (`RadialBarChart`, 52 px, inner 72%/outer 100%, `PolarAngleAxis` 0–100, muted track + value arc, centered `%`/`—` in an `aria-hidden` span), `StackedShareBar` (single-row vertical-layout stacked `BarChart` with hidden axes, `ChartTooltipContent` with a label/value formatter; a zero total renders a muted `role="img"` track), `ContextSparkline` (`AreaChart`, hidden axes, `connectNulls={false}`, `dot` shown only when the series has gaps — `{ r: 2 }` dots so isolated known points stay visible, `activeDot` r 2.5 on hover; custom tooltip "Reply N" + tokens or "Context not reported" for gaps; Y domain `[min, max]`/`[min, min+1]` when flat); `StatsActivityCard.tsx` uses a `BarChart` with a custom bar shape (`BarShapeProps`). `ShareSegment.displayValue` lets a segment's tooltip show the true value when the bar is clamped: the context occupancy "Used" segment is clamped to the window for the bar while its tooltip and the bar's `aria-label` report the actual used tokens, so > 100% occupancy stays honest. CSS `MiniBar` remains for list-row share affordances. Series colors come from `statsTheme.TONE_CSS` (`var(--chart-1..6)`, `var(--muted)`, `var(--destructive)`), resolving to the `--chart-1..6` tokens in `styles/globals.css` (`:root` light, `.dark` overrides, mapped in `@theme inline` as `--color-chart-N`), passed through `ChartConfig` and `var(--color-<key>)` fills; animations are off (`isAnimationActive={false}`). **Chart accessibility**: `role="img"` and a descriptive `aria-label` sit directly on each Recharts SVG (`RadialBarChart`/`AreaChart`/`BarChart`), with `accessibilityLayer={false}` explicitly — no `role="application"` and no extra keyboard tab stop on the chart, and no `aria-hidden` wrapper around the SVG; the ring's center label span is `aria-hidden` (the SVG `aria-label` and adjacent text carry the value); semantic legend/stat rows and summary text (`Peak … · Last …`, `Per-reply <metric> · …`, header totals) carry the data, and tooltips are pointer-hover details. `ContextSparkline`'s `ariaLabel` summarises first/latest value with reply ordinals, the trend (rising/falling/flat), the window when set, and "X of Y shown replies plotted" with any missing count; when gaps exist the card adds the caption "Plotted X of Y replies with context data; unreported replies are gaps, not bridged." Numeric legend/stat rows repeat the chart values; decorative glyphs/dots are `aria-hidden`.
  - **Overall view** (`StatsOverallView.tsx`; cards in `StatsCommon.tsx`, `StatsBreakdownCards.tsx`, `StatsActivityCard.tsx`, `StatsListCards.tsx`; only groups/tiles with data render): *Context hero* (when context is known from `chatStore.context` or the last reply with reported context tokens: 52 px `ContextRing` with `%` center angle or `—`, `used / window` `formatTokens`, `· N% used` or `tokens · Window not set`, `Cache hit xx.xx%` with `Zap`, caption "Last reply context occupancy"/"Tokens used in the last reply", and the `StackedShareBar` Used/Free — when the last reply's used tokens exceed the window, the Used bar is clamped to the window while its tooltip/`aria-label` show the actual used count via `ShareSegment.displayValue`; ring tone destructive at ≥ 90%); **KPI tiles** (`KpiGrid`, `grid-cols-[repeat(auto-fit,minmax(min(140px,100%),1fr))]` so tiles never overflow a narrow (shrink/overlay) panel, icon + label + value + optional unit/sub): Estimated cost (`~$…`/`Not priced`, unpriced note or "from engine profile prices"), LLM tokens (total, `in … · out …` or "not reported by provider"), Decode speed (`N.N` + `tok/s`), Avg TTFT, LLM calls (+ model time) — each tile only when its value/calls exist; *Estimated cost* card (priced total in the header; `StackedShareBar` by priced profile; rows with share %/USD; unpriced calls excluded and noted; footnote `Estimated from prices in Engine profiles (USD). Subscriptions and local endpoints may not bill per token.`; hidden when nothing is priced); *Tokens (LLM)* card (`TokenComposition`: stacked bar + legend rows for Uncached input / Cached input / Cache write / Output with shares and values, non-zero parts only, reasoning sub-row under Output, cache hit in the header, footnote "Reasoning tokens are included in output.", or "Token usage not reported by the provider." / "No token usage recorded."); *Time split* card (non-zero kinds only: LLM model, Tools, STT, TTS first audio, Decision — stacked bar + legend rows with shares); *Outcomes* card (only when failed/cancelled > 0: Failed/Cancelled calls bar + rows); *Activity* card (only with replies with stats; per-reply histogram over the last 48 replies — the *visible window*: the `Peak … · Last …` summary, metric availability, kind legend and context sparkline all use the last-48 window; the SVG `aria-label` states the metric, window ("N replies with stats"/"Last n of N replies with stats"), peak, last, and how many values are not reported; metric toggle Tokens/Cost/Speed shown only for metrics that have data — segmented buttons `role="group"` + `aria-pressed`; header "Per-reply <metric> · N replies with stats"/"Last n of N replies with stats" (counts are stats-bearing replies) and `Peak … · Last …`; custom tooltip with reply # (assistant-reply ordinal; see `statsSeries.ts`), non-completed status, tokens (total and in/out or "not reported"), cost (`not priced` when absent), decode speed when present, wall time and profile · model; unknown-metric bars render a muted stub and the legend adds "<metric> not reported"; kind legend when more than one kind; a *Context across replies* `ContextSparkline` section (heading adds `(last 48)` when truncated; right side latest tokens `/ window` when set; inner sparkline `dot` shown as 2 px dots (r 2) whenever the series has gaps) when ≥ 2 replies in the window reported context tokens, with gaps unbridged and the "Plotted X of Y replies with context data; unreported replies are gaps, not bridged." caption when some are unreported); *Profiles* card (rows are full-width buttons with `aria-pressed` selecting the profile view; active row highlighted; share mode cost → tokens → calls; right value USD/tokens/calls, share `MiniBar` + %, detail line with calls/outcomes/tokens; deleted/snapshot profiles still listed; falls back to a *Models* list of distinct `formatModelRef` entries when `profiles` is empty); *Tools* card (per-tool rows from `aggregateToolUsage` over message stats with calls, share `MiniBar`, time and failed count; falls back to overall Calls/Failed/Time when no message-level rows); *Speech to text* / *Text to speech* cards (when requests/phrases > 0: requests with failed count, audio input, time; phrases with failed count, characters, audio produced, first-audio latency); *Decision model* card (calls, tokens total or `—`, time; footer "Cost included in the total."). **Profile view** (`StatsProfileView.tsx`): "All statistics" back button (`ArrowLeft`) returning to Overall and receiving focus when `autoFocusBack` is set (user-initiated profile selection only, never on async-resolved stored selection), kind glyph + `formatKindLabel` heading and `formatProfileModel` (or `—`), kind-appropriate KPI tiles (`KpiGrid`: calls/requests/phrases with outcome note; tokens + `in/out`, decode speed, Avg TTFT, Time for `llm`/`decision`; Audio input/Time for `stt`; Characters/Audio produced/First-audio latency/Time for `tts`; Estimated cost + unpriced note or "from engine profile prices"), a *Tokens* `TokenComposition` card with cache hit header and reasoning footnote for `llm`/`decision`, and the estimate/unpriced footnotes.
- **Messages block** (`StatsMessagesBlock.tsx`, [ADR-0020](../decisions/0020-per-message-statistics.md)): `SectionCard` "Messages" (`MessageSquare` icon, header count "N message(s)" once `messages !== null`). Rows are built from `messages.messages`: each message is kept when at least one group (after scope filtering) or reply section matches — `buildSections` attaches the message's `reply` (`MessageStats`) to the matching `llm` group (same `profileId`/`model`) and adds a reply-only section when no ledger group matches; a profile scope keeps only groups with the exact `(kind, profileId, model)` and a reply only when the scope is that `llm` profile. Each row is a `StatAccordion`: `<h4>` wrapping a `<button type="button">` with `aria-expanded`/`aria-controls` (body id from `useId`, only while open), rotating `ChevronDown` (`aria-hidden`), header left = message id (`font-mono text-[11px]`, truncated, `title` = full id, `—` when empty) and right = `<time dateTime>` `formatMessageDateTime(createdAt)`; open body `role="region"` `aria-label="Message <id> statistics"` with the message text (`messageDisplayText`: assistant text passed through `hideSoundTags` with tags from `useProfilesStore` snapshot; raw text restored when stripping leaves it blank; failed/cancelled in muted style; "No text." when blank) and one `<section>` per group (`h5` with `KindGlyph` tone + `formatModelRef`). Per-kind body: `llm` → `MessageStatsDetail` (`framed={false}`, `sectionHeadingLevel="h6"`) when reply present, else `LlmCompact` (Calls, Tokens total/in/out or `—`, Avg TTFT, Time, Estimated cost, unpriced footnote, "Reply detail not recorded."); `stt` → `SttRows` (Requests, Audio input, Time, Estimated cost); `tts` → `TtsRows` (Phrases, Characters, Audio produced, First-audio latency, Time, Estimated cost); `decision` → `DecisionCalls` list of `DecisionCallItem` (`formatDecisionCallMeta` line, `DecisionDetailSummary` with Model choice / Confidence vs threshold / Probabilities / Refusal / Model / Provider / Response ID, then the pretty raw JSON in `<pre>` (`formatPrettyJson`) or "No provider response recorded for this call."), group totals only when no per-call records. Unattributed groups render under `Unattributed calls (N)` (`N` = sum of calls) with the same accordions (header kind glyph + `formatModelRef` + outcome count). Only the accordion list is wrapped in a bounded scrollable sub-panel (`max-h-80 min-w-0 overflow-y-auto overscroll-contain rounded-md border bg-background/40 p-1.5 pr-2`, ~320 px max height; padding keeps focus-visible rings visible), so expanded accordions (including decision JSON) scroll inside it while the card header, loading/error/empty states and the Unattributed section stay outside. Open ids live in component-local `Set<string>` state (`message:<id>`, `unattributed:<kind>:<profileId>:<model>`), not persisted. States: loading "Loading messages…" (spinner `role="status"`) while `messages === null`, error `role="alert"` + outline `Retry`, empty "No messages with statistics in this scope yet." (computed from the loaded payload). No new dependency; ships in the lazy `StatsPanel` chunk.
- **Chart dependency & chunking**: `recharts` `^3.11.3` (MIT, lock `3.11.3`; peer `react-is@19` resolves; in `frontend/package.json`/lock) plus the copied shadcn Charts `components/ui/chart.tsx` (MIT) are the only chart dependency; because only the lazy `StatsPanel` chunk imports them, the main bundle stays free of Recharts. No modal, no separate screen; no live token counters/tok-s while streaming (the context indicator keeps the previous value dimmed; the panel ring shows last completed values); unknown values are hidden, `—`, or a muted "not reported" stub — never 0; tokens/audio/characters are never summed across kinds (cost is the only universal sum); costs are labelled estimates with unpriced calls excluded and noted; chart animations are off.
- **Accessibility**: trigger, ring, header toggle, close, profile rows, back button, message accordion buttons and metric toggle are real buttons with visible `focus-visible` rings; `aria-expanded`/`aria-controls` on the meta trigger, header toggle and message accordions (open body `role="region"` with an accessible label; headers are `<h4>`, groups `<h5>`, detail `<h6>`); `aria-label` + `title` on the ring; profile rows expose `aria-pressed`; charts put `role="img"` + a descriptive `aria-label` directly on the Recharts SVG (`RadialBarChart`/`AreaChart`/`BarChart`) with `accessibilityLayer={false}` (no `role="application"`, no chart tab stop, no `aria-hidden` wrapper around the SVG); the ring center label span is `aria-hidden`, semantic rows/summary/caption text carry the values, and the sparkline label includes first/latest value, trend, window, plotted count and gaps (gaps are `connectNulls={false}` and dots appear when the series has gaps); the resize handle is a focusable `role="separator"` (`aria-orientation="vertical"`, `aria-valuemin/max/now`, `aria-valuetext="<width> pixels"`); focus restoration: user-initiated profile selection → "All statistics" back button (`autoFocusBack` prop gates it; async-resolved stored selection never steals focus), back → scope trigger, panel close → chat-header toggle; in overlay mode the chat body is `inert`, the header stays above the panel (`z-40`), and focus inside the body/`body` moves to the header toggle when overlay turns on; section headings are real `h3`/`h2`; loading is `role="status"`, errors are `role="alert"`, numbers are not `aria-live`; the panel is DOM-only when open.

### Journal window (implemented)

Grounded in [ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md), [ui-ux.md](../design/ui-ux.md) ("Journal window (implemented)") and product decision 33. The Journal is a **separate** Wails window, not a route of the main app: no router, no `uiStore` screen value; its entry point is `frontend/journal.html` → `src/journal/main.tsx` (second Vite entry; see "Wails v3: template and build"). Everything lives in `features/journal/`:

- **Entry and shell**: `main.tsx` awaits `initBackend()` and renders `JournalApp`, or `JournalUnavailable` ("Journal unavailable" + error + `Retry` reloading the page + "The main Lily window is still usable.") when backend initialization fails. `JournalApp` applies `lily.theme` (dark unless `"light"`) and follows `storage` events for the theme key (no toggle); calls `useJournalWindowBounds()`; loads `getJournalInfo()` on mount and on window `focus`, with a "Loading journal…" `role="status"` screen on first load and a full-window `JournalUnavailable` if the first call fails. After a successful info load it passes `info` to `JournalView` and updates the displayed level when `onRecordingLevelSaved` fires. The **main window** opens it from the sidebar `Journal` item (below a divider; `aria-label="Open journal window"`, title "Journal — open log viewer (Ctrl+Shift+L)", `ScrollText` + `AppWindow` icons, inline error under the button "Could not open the journal window: …") and the global `Ctrl+Shift+L` shortcut in `App.tsx` (ignores repeats, requires Ctrl+Shift without Alt/Meta, `event.code === "KeyL"`, calls `openJournalWindow()` and swallows errors there). `openJournalWindow(bounds?)` passes explicit bounds or the remembered `readJournalBounds()` to `openJournal`; `readJournalBounds()` returns `undefined` when nothing valid is stored, otherwise clamped `{width, height, x, y}`.
- **Wails wrapper** (`wailsBackend.ts`): optional `import.meta.glob` mask `../../bindings/**/journalservice.js`; `journalCall` throws the actionable "JournalService bindings not found in frontend/bindings: run `wails3 generate bindings`" (or `JournalService.<Method> is missing …`) when the module or method is absent. Wrappers call `OpenJournal(bounds ?? null)`, `GetJournalInfo`, `ReadJournalTail`, `ReadJournalSince`, `SetRecordingLevel`, `OpenJournalLocation` and normalize responses (`normalizeJournalInfo` — source/level fallbacks, `levelLockedReason` only `"env"|"dotenv"`, `levelEditable` defaulting to `levelLockedReason === ""`, `appliesLive` default true, `restartRequired` default false; `normalizeJournalTail`/`normalizeJournalBatch` — non-negative numbers, string arrays, default `nextOffset`, `rotated` flag; `normalizeRecordingLevelResult`). `backend.ts` mirrors the DTOs (`JournalSource`, `RecordingLevel`, `JournalBounds`, `JournalInfo`, `JournalTailRequest`, `JournalTail`, `JournalSinceRequest`, `JournalBatch`, `RecordingLevelResult`) and the six `Backend` methods `openJournal`, `getJournalInfo`, `readJournalTail`, `readJournalSince`, `setRecordingLevel`, `openJournalLocation`.
- **Pure modules (future Vitest surface; no React, no backend access)**: `journalParse.ts` — `parseJournalLine`: a line is a `record` only when it parses as a non-array JSON object with a recognized `level` (`debug`/`info`/`warn`/`warning`→`warn`/`error`, case-insensitive); everything else is `raw` (never dropped). `SKIPPED_ATTR_KEYS` = `time`, `level`, `msg`, `source`; attributes keep insertion order, values stringified (`null` → `"null"`, objects/arrays `JSON.stringify`); `msg` non-string is stringified; `parseJournalTime` truncates nanoseconds to milliseconds before `new Date` (display resolution is ms); `localDateKey` (`YYYY-MM-DD` local), `formatRowClock` (`HH:MM:SS.mmm`), `formatDetailTime` (`YYYY-MM-DD HH:MM:SS.mmm`, falls back to the raw string). `journalFormat.ts` — `JOURNAL_LEVEL_VALUES`/`NAMES` (Debug/Info/Warn/Error)/`LABELS` (`DEBUG`/`INFO`/`WARN`/`ERROR`)/`HELP` (per-level reword of "Records … to lily.log and stderr."), `JOURNAL_LEVEL_CHIP_CLASSES` (solid opaque chips: debug/raw neutral `border-border bg-muted text-muted-foreground`, info secondary `border-border bg-secondary text-secondary-foreground`, warn `border-warning bg-warning text-warning-foreground`, error `border-destructive bg-destructive text-destructive-foreground`), `JOURNAL_SOURCE_LABELS` (`Current log (lily.log)` / `Previous log (lily.log.1)`), `JOURNAL_SHOW_OPTIONS` (`All levels (Debug)`, `Info and above`, `Warn and above`, `Error only`), `formatJournalSizeLine` ("X of Y" + " — rotates soon" at ≥ 95% of the cap), `formatCount` (locale-independent thousands separators), `formatRecordCounts` ("N shown of M records"), `formatTotalRecords`, `formatAttrs` (`key=value` space-joined), `prettyRecordJson`/`detailTextForLine`, `detailHeaderTime`/`detailHeaderMessage`, `passesShowFilter` (raw lines pass only `all`; records by rank ≥ filter), `formatShowHint`, `matchesSearch` (lowercase substring over the raw line), `middleTruncate` (head + `…` + tail), `formatClockTime`, `formatSavedNextStartNote`. `journalRows.ts` — `buildJournalRows(items, show, query)`: filters lines by show + search, keeps rotation items, inserts a day separator `── YYYY-MM-DD ──` only when more than one local date is among the shown records, assigns 1-based `optionIndex`; returns `rows`, `selectableCount`, `shownLineCount`, `totalLineCount`. `journalVirtual.ts` — `JOURNAL_ROW_HEIGHT = 28`, `JOURNAL_OVERSCAN_ROWS = 10`, `computeVirtualWindow` (start/end index, spacer offsets, total height), `revealRowScrollTop` (least-movement scroll to show a row). `journalBounds.ts` — `JOURNAL_BOUNDS_STORAGE_KEY = "lily.journal.bounds"`, min 640×420, default 1040×720, `clampJournalBounds` (screen `availWidth`/`availHeight` limits when available), `readJournalBounds` (validates four finite numbers, returns `undefined` on bad data), `writeJournalBounds` (clamped; storage errors ignored). `journalCopy.ts` — `copyTextToClipboard`: `navigator.clipboard.writeText`, falling back to `@wailsio/runtime` `Clipboard.SetText`.
- **Streaming/polling client** (`journalStream.ts`, framework-agnostic `JournalStream`; React binding `useJournalStream(source)` creates one controller per source and disposes it on unmount/source switch): constants `JOURNAL_TAIL_MAX_LINES = 1000`, `JOURNAL_TAIL_MAX_BYTES = 1 MiB`, `JOURNAL_BACKFILL_CHUNK_BYTES`/`JOURNAL_LIVE_CHUNK_BYTES = 256 KiB`, `JOURNAL_POLL_INTERVAL_MS = 750`, `JOURNAL_SNAPSHOT_POLL_INTERVAL_MS = 1500`, `JOURNAL_POLL_MAX_BACKOFF_MS = 4000`, `JOURNAL_PAUSE_MAX_LINES = 5000`, `JOURNAL_PAUSE_MAX_BYTES = 512 KiB`, `JOURNAL_PARSE_SLICE_LINES = 400`. Lifecycle: `start()` loads the tail (`readJournalTail`), sets `liveOffset` from `planTailLoad` (accepts tail-start or end offsets; backfills from offset 0 when `truncated`), parses in 400-line slices with idle yields, publishes, then backfills older chunks (`readJournalSince`, max 256 KiB, stops at the planned boundary or on rotation) and schedules polling. Polling is single-flight (`polling` guard), suspended while `document.visibilityState === "hidden"` (resumes on `visibilitychange` with delay 0), and uses `readJournalSince` from `liveOffset` with the last generation. Errors: `isMissingFileError` (regex on common "not exist"/"ENOENT" wording) on the current source means `noFile` (the empty "No log file yet" state) and keeps polling; other errors set `liveError`, double the delay from 750 up to 4000 ms (`min(4000, max(1500, delay*2))`), and `retryLive()` clears the error and polls immediately. Rotation: `batch.rotated`, a changed generation, or `liveOffset > fileSizeBytes` pushes a `{kind:"rotation", timeLabel}` item, sets `rotating` for 700 ms, resets the offset/generation, and continues with any lines in the batch; while paused, rotation sets `pausedRotation` and stops polling. Pause: incoming raw lines buffer raw (not parsed) up to 5000 lines / 512 KiB; overflow drops the buffer and sets `bufferOverflow`; resume either appends the buffered lines or, on overflow or `pausedRotation`, reloads the tail. Snapshot (`previous`): polls every 1500 ms with `maxBytes: 1` and an end offset; a rotated/different generation/size change reloads the full tail and sets the note "Previous log was replaced by a newer rotation." `retryLoad()` resets the stream and reloads the tail. State fields: `source`, `loading`, `loadedOnce`, `rotating`, `items`, `noFile`, `readError`, `liveError`, `paused`, `bufferedCount`, `bufferOverflow`, `pausedRotation`, `fileSizeBytes`, `liveAppendedCount`, `snapshotNote`. `useVirtualWindow(rowCount, element)` tracks `scrollTop`/`clientHeight` with a passive scroll listener + `ResizeObserver` and returns `computeVirtualWindow`. `useJournalWindowBounds()` persists the live window geometry (Wails `Window.Size()`/`Window.Position()`, DOM fallback) to `lily.journal.bounds` debounced 300 ms on `resize`/`focus`/`blur` and on `beforeunload`. `useJournalStream` exposes `{state, setPaused, retryLoad, retryLive}` and avoids stale state when `source` changes.
- **Components**: `JournalView` owns filter/search/selection/detail/follow/new-count/copy/level state and the keyboard shortcuts; it asks `JournalApp` to refresh `getJournalInfo()` after a level save, on source change, and when the stream reports rotation / paused rotation / a snapshot note. `JournalHeader` (title `Journal`, size line, truncated path with full-path title, `Log file` select, `Copy`, `Open file location`, copy status inline: `role="status"` polite for "Copied …" and `role="alert"` destructive for errors); `JournalControls` (Recording level select with `role="status"` `Saving…` or a 2 s `Saved` flash beside it, per-level help or the env-locked help "Controlled by the LILY_LOG_LEVEL environment variable.", `role="alert"` "Could not change logging level: {error}" + `Retry` which retries the attempted level (the select falls back to the current level on error), note "Applies to records written from now on." or "Saved — applies from the next start (currently recording X)." — also shown initially when `restartRequired`/`!appliesLive` and editable; `Show` select + show hint; search input with clear button; `Pause`/`Resume` (titles "Pause live updates"/"Resume live updates"), `Following`/`Follow tail` (titles "Stop following the tail"/"Follow the tail") changing-label buttons (no `aria-pressed`) disabled in snapshot mode with title "Not available for a saved log"; snapshot note `role="status"`); `JournalList` (virtualized `role="listbox"` `aria-label="Log records"`, rows `role="option"` with `aria-selected`/`aria-posinset`/`aria-setsize` and roving `tabIndex`, level chip, clock, message + attrs, `border-l-2 border-destructive` on error rows; day separators `role="presentation" aria-hidden="true"`; rotation divider as a `role="presentation"` wrapper containing the text and its native "View previous log" button (it stays inside the listbox DOM — known non-blocking conformance nit); state views: loading `role="status"` "Loading log…", read error `role="alert"` "Could not read the log file." + error + `Retry`, no file "No log file yet — records appear here as Lily writes them." + path, empty — `emptyMessage` is "The log file is empty — Lily writes records to this file as it runs." when the file is 0 bytes, or "The log file has no complete lines yet — records appear here once a line finishes writing." when the file has bytes but no complete line (torn/oversized unterminated line), no matches "No records match the current filters." + `Reset filters`; floating "↓ N new records" button while following is off; follow pinning at bottom, scroll listener toggles following when the user leaves/returns to the bottom within one row height; keyboard ArrowUp/Down, PageUp/PageDown, Home/End and Enter/Space are handled only when the event target is the listbox itself or inside a `[data-journal-row]` option (so the rotation divider's `View previous log` button keeps native Enter/Space); any non-End keyboard move landing away from the last row releases following (`onFollowChange(false)`), End re-enables it; Enter/Space opens the detail; the pin effect skips only while the detail pane is open and the selected record is more than a viewport above the bottom (so it stays visible), and opening the detail scrolls the selected row into view); `JournalDetail` (`role="region"` `aria-label="Selected record"`, header time/level/msg, `Copy record`, `Copy raw line`, `Close record`, pretty JSON or raw line in a `<pre>`); `JournalFooter` (a `role="status"` `aria-live="polite"` region with status segments only — snapshot "Snapshot · <source> · N records"; live error "Live updates stopped — {error}" + counts; paused "Paused — log rotated; resume to reload" / "Paused — 5,000+ new records" (`formatCount(JOURNAL_PAUSE_MAX_LINES)`) / "Paused — N new records" + counts; rotating "Log file is rotating…" + counts; live "● Live · Following/Not following · N shown of M records"; plus a level status segment `Saving…`/`Could not change logging level`/`Saved` — while the action controls `Back to current log` and `Retry` render outside the status region after a separator). Counts are debounced 500 ms (`useDebouncedValue`). `JournalUnavailable` is the full-window fallback.
- **Mock parity (statistics)**: `mockBackend.ts` derives per-message usage groups from its usage records joined against the conversation's messages (`getDialogueMessages`), keeps live voice attribution (STT/TTS/decision records bound to the user/assistant/interrupted message ids), seeds decision details with raw response JSON, and folds unknown/empty message ids into `unattributed`.
- **Mock parity** (`mockBackend.ts`): `openJournal` calls `window.open("/journal.html")`; `getJournalInfo` reports `C:\Users\demo\AppData\Roaming\Lily\lily.log` / `.1`, a 25 MiB cap, the in-memory level (initially `info`), backup availability, and derives `levelEditable`/`levelLockedReason` from `lily.journal.mockEnvLock=1`; `readJournalTail`/`readJournalSince` serve canned JSONL lines (incl. an unknown-level record, a legacy text line and a torn write — rendered raw) plus a previous-log seed, compute offsets/generations/rotation like the backend, and append a synthetic record every ~1 s (10 templates round-robin); rotation is forced by `lily.journal.mockRotateEvery=<n>` or `lily.journal.mockRotateOnce=1` (flag cleared after firing); `lily.journal.mockNoFile=1` makes reads throw a no-such-file error (no-file state); `lily.journal.mockLevelError=1` makes `setRecordingLevel` throw a config-write error; `setRecordingLevel` rejects when env-locked, validates `debug|info|warn|error`, stores the level only when `appliedLive` (`!lily.journal.mockRestartRequired=1`) and returns `{recordingLevel, persisted: true, appliedLive}`; `openJournalLocation` is a no-op.
- **No new dependencies**: no virtual-list, parser, file-watcher or clipboard package is added; `frontend/package.json`/`package-lock.json` are unchanged. The pure modules (`journalParse.ts`, `journalFormat.ts`, `journalRows.ts`, `journalVirtual.ts`, `journalBounds.ts`) are ready for future Vitest tests; none are installed yet.

## Voice UX (implemented)

The reference is OpenAI's voice mode: one microphone button + an honest state indicator. The mic
button controls capture/transcription only; barge-in is in scope (hands-free with always-on linear echo
cancellation, `bargeIn` setting; the half-duplex fallback is `bargeIn=false`, default until the
manual hardware smoke gate; the noise suppression toggle/0–40 dB ceiling in Settings adjusts the
AEC preprocessor). Implemented in `features/voice` (`MicButton`, `VoiceIndicator`,
`useVoiceEvents`) and `stores/voiceStore`; details — [audio-pipeline.md](../architecture/audio-pipeline.md),
[ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0013](../decisions/0013-echo-cancellation.md):

- The "microphone on/off" button (`MicButton` in the composer, `aria-pressed`, labels "Turn
  microphone on"/"Turn microphone off") is the only activation point: it issues a sequenced
  `VoiceService.SetMicIntent(sequence, conversationID)` through `voiceStore` — a conversation ID
  for on (the currently open conversation; new conversations are created by the
  `create_conversation` app tool or the UI "New conversation" action) and an empty ID for off.
  The button's effective on state is `micDesired || micEnabled` so Off stays reachable while a
  capture open is pending; a pending disable keeps it disabled until the ack or error
  (`voiceStore.busy`). VAD segmentation is inside Go. The UI stays on the chat screen: voice
  turns (user transcript + assistant reply) appear as normal messages in that conversation and
  `reply.*` events stream the answer; `voice.transcript {conversationId, text}` reports the
  recognized user text. When the `create_conversation` tool emits `conversation.created
  {conversationId, title}`, the UI starts switching to the new conversation before refreshing
  the list. Switching the active conversation is guarded: `chatStore.selectConversation` waits
  for `voiceStore.guardConversationTarget(id)`, showing a spinner + "Switching…" (`aria-busy`)
  on the pending row, and commits only after the authoritative mic intent ack; while the mic is
  on this re-targets the voice session with a new intent (new conversation ID); clearing the
  active conversation sends Off (empty ID). Deleting the active conversation sends Off before
  clearing the thread; deleting a pending target cancels that selection and restores the guard
  for the active conversation.
- Mic on/off semantics: turning the mic **off** (empty-ID `SetMicIntent`) only stops capturing
  and transcribing speech into chat messages — it does **not** stop Lily's current reply, TTS or
  playback, and does **not** end the voice session; the state indicator keeps showing
  `thinking`/`speaking` and then moves to `idle` when the reply finishes. While mic is off
  barge-in is impossible. Turning the mic on while Lily is speaking is allowed and enables
  capture (for barge-in when `bargeIn` is on). A `false` ack (stale/superseded intent) or an
  intent error reconciles `micDesired` to the actual reported state and surfaces the error; a
  capture error `voice.state` with `micEnabled=false` clears the desired on state.
- Session state indicator: `listening → capturing → transcribing → arbitrating → thinking →
  speaking`; the source of truth is `voice.state` events `{state, sessionId, conversationId,
  micEnabled, error?}` from Go, no timers or guesses in the UI. `VoiceIndicator` in the chat
  header shows the state label ("Listening…", "Capturing speech…", "Transcribing…", "Deciding
  how to respond…", "Thinking…", "Speaking…") with "Mic on"/"Mic off" shown independently of the
  turn state, and a dismissible error line; when voice is unavailable it is hidden unless the
  status request failed (then an alert with Retry).
- Barge-in: with `bargeIn=true` and mic on, user speech during `speaking` is captured, transcribed
  and decided (`yield`/`continue`/`retort`; without an arbiter or on decision error it yields
  immediately). AEC removes Lily's own voice from the capture (linear AEC is always on with the mic
  in cgo builds and has no off switch; the noise suppression switch and 0–40 dB level in Settings
  adjust preprocessor suppression); the toggle label is "Voice barge-in (hands-free)" with the hint
  describing speakers or headphones, half-duplex when off and the invisible hardware mute switch. The UI receives `voice.interruption {sessionId, conversationId, decision,
  transcript}` (legacy `emotion`/`style`/`retort` fields were removed; the Go event contract test
  pins the payload fields) and shows a subtle inline indicator ("Barge-in: Lily
  stopped/continued/retorted"). Semantics: `continue` queues the phrase and sends all pending phrases as one batch on
  the natural reply end; `yield` cancels the current reply and sends pending phrases plus the
  current phrase as one batch of user messages; `retort` does the same and the main LLM answers in
  character with the transient retort prompt (an ordinary assistant message). With `bargeIn=false`
  (half-duplex fallback for speakers) frames during `speaking` are dropped.
- **Audio tab (`AudioSettingsSection.tsx`)**: card "Audio devices" (description "Microphone and
  speaker selection, input level test and output volume."). `Microphone (input)` and `Speaker
  (output)` selects (`sm:grid-cols-2`) list `System default` (`""`) first, then the devices from
  `VoiceService.GetAudioDevices()`, with ` (default)` appended to the default device name; a saved
  ID not present in the list (or the current ID while devices are still loading) adds a synthetic
  option "Unavailable device — select another" ("Loading devices…" before the first load settles).
  Hints: "Applies the next time you turn the microphone on." / "Applies to the next voice reply.".
  A device-list error shows inline with "Retry". The meter (`role="meter"`, 0..100,
  `aria-valuenow={Math.round(micLevel * 100)}`) follows `voiceStore.micLevel` from
  `voice.micLevel`; hints: "Microphone is picking up sound." (>3%), "Speak to test the
  microphone.", or "Microphone test is unavailable." when audio is unusable. A monitor error
  (`voiceStore.monitorError`) shows a destructive `role="alert"` line and a "Retry" button that
  starts the monitor again. Output volume slider (0–100% → `playbackVolume`, "Applies to playback
  immediately and is saved automatically." / "Live playback is unavailable in this build; the
  value is still saved.") lives here, below a separator. When voice is unavailable (status or
  device probe `available=false`) the card notes "Voice is unavailable in this build; audio
  devices cannot be listed." and disables the selects and meter. On mount the tab loads devices;
  once loaded and usable it starts the monitor on the current input device; device changes and
  Retry call `startMicMonitor` again (start supersedes in Go; no stop→start race); unmount or
  audio becoming unusable calls `stopMicMonitor`. Device changes persist through the debounced
  settings save (`selectAudioInputDevice`/`selectAudioOutputDevice`).
- Playback volume control (`SetVolume`, slider 0–100% mapped to 0..1) is a setting
  (`playbackVolume`) in the Audio tab: it applies to current playback immediately and persists via
  the 300 ms debounced settings save (the hint says the value is still saved when voice is
  unavailable).
- TTS voice: `ttsVoice` is a free-text field in settings in the MVP (empty = engine/profile
  default; max 100 characters, placeholder "Engine default"); there is no voice list from the
  provider yet — a select replaces it when the provider exposes voices.
- TTS phrase length limit: `ttsPhraseLimitRunes` (`Slider` in the Voice tab Speech card, 20–1000
  runes, step 10, default 120, readout `<N> characters`, hint describing the soft limit and
  next-reply application; `aria-describedby` forwarded to the Thumb). It auto-saves through the
  300 ms debounce; the backend reads it once per reply, so a change applies from the next reply
  ([ADR-0018](../decisions/0018-tts-phrase-limit.md)).
- The UI does not block the stream: deltas render incrementally, voice status is a separate
  indicator, the chat stays scrollable.
- Errors (no active STT/TTS profile, provider failure, empty LLM reply, TTS/synthesis failure,
  arbiter failure → yield fallback, `microphone is unavailable: …` from a capture `Read` error,
  which also turns the mic off) are shown by Go: the UI displays the message, the session returns
  to `listening` (or `idle` if mic is off). Mic off never cancels the current reply.
- In an unsupported `!cgo` compilation (builds are CGO-only) `VoiceStatus.available=false`, `GetAudioDevices` returns `{available: false, inputs: [], outputs: []}` and `StartMicMonitor` returns an error: voice
  controls are hidden or disabled based on the backend status, not on a frontend build flag.

### Chat display: sound tags (implemented)

`features/chat/soundTags.ts` hides known TTS sound tags in assistant message bubbles only
(product decision 28):

- `collectSoundTags(snapshot)` returns the union of `capabilities.soundTags` over engines with
  `type === "tts"` (blank duplicates dropped); `[]` when the profiles snapshot is not loaded or no
  TTS engine declares tags (nothing is hidden). `App.tsx` calls `useProfilesStore.load()` on mount
  so the tag list is available to already-rendered bubbles.
- `hideSoundTags(text, { tags, streaming })`: literal, case-insensitive removal of known tags
  (regex-escaped, longest first); arbitrary brackets (`[note]`, `[1]`, links) are preserved. If
  any tag was removed, runs of ASCII spaces/tabs collapse to one space and leading spaces/tabs are
  trimmed; trailing spaces/tabs are trimmed only when a removed tag (or a streaming fragment) was
  at the end; newlines are never touched. When `streaming` is true, a trailing `\[[A-Za-z-]*$`
  that is a prefix of a known tag is hidden so split tags never flash.
- `MessageBubble.tsx` applies the filter via `useMemo` only to assistant messages; emptiness and
  typing dots use the display text; a non-streaming message whose filtered text is blank while the
  raw text is not falls back to the raw text. Stored text, history, `reply.*` payloads and TTS
  input remain verbatim; the store is not mutated.

No extra screens: chat + settings (+ voice controls). Wake-word is future; streaming
STT is future (separate port interface; the current STT pipeline is one request per segment).
Streaming TTS is implemented on the Go side (`StreamingSynthesizer`/`AudioClipStream`; no new UI
state — the existing `speaking` indicator covers it); linear echo cancellation is always on with the
microphone on the Go side (no off switch; `bargeIn` remains the barge-in toggle) and the preprocessor
noise suppression toggle + 0–40 dB level slider and the phrase length limit slider live in
Settings → Voice (Voice tab); microphone/speaker selection, the microphone level meter and output
volume live in Settings → Audio.

## Tests and checks

- Mandatory: `tsc --noEmit` (types), `npm run lint` (`eslint .`, flat config), `vite build` (build).
- Vitest and frontend tests are **planned**: there is no `vitest` in `package.json`/lock and no test
  files yet (the stats modules `statsFormat.ts` (incl. `formatMessageDateTime`/`formatPrettyJson`/`formatDecisionCallMeta`), `statsSeries.ts` and the tone maps in `statsTheme.ts`,
  and the journal modules `journalParse.ts`, `journalFormat.ts`, `journalRows.ts`, `journalVirtual.ts`,
  `journalBounds.ts` are pure and ready for unit tests).
  When added — pure logic only: store selectors/reducers, `lib/` utilities, event parsing.
  We do not introduce component or browser e2e tests in the MVP — see [testing.md](testing.md).
- The table-driven Go test conventions (multi-case tables; single-scenario tests may be plain `Test*`; testify; testcontainers planned) apply to Go; we do not bloat
  frontend tests.
- CI builds and lints the frontend in the single Windows CGO-only job `windows-cgo` (`npm ci`,
  `npm run build`, `npm run lint` on Node 26, after generated bindings and alongside Go build/test/lint).
  Other typecheck/test scripts run when they exist in `frontend/package.json`.

```bash
npm run typecheck   # tsc --noEmit
npm run lint        # eslint .
npm run lint:fix    # eslint . --fix
npm run build       # tsc && vite build --mode production
# npm run test      # vitest run — planned, no test runner installed yet
```

## Security and UX basics

- Secrets (API keys) are not stored in the frontend: neither in localStorage nor in the bundle. The UI knows only
  the presence and source (env/`.env`/keyring/none) and whether the keyring is available; values
  are write-only (`SetSecret`) and go through Go to the OS keyring (env/`.env` remain
  fallback/override: `process env > keyring > .env`). Keys are entered per profile under the
  read-only derived key name (`LILY_<TYPE>_<ID>`, e.g. the `llm/openai-main` profile uses
  `LILY_LLM_OPENAI_MAIN`); old generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) are not used
  or migrated; deleting a profile clears its derived keyring entry in Go; keyring availability
  comes from the snapshot-level probe (`ProfilesSnapshot.keyringAvailable`) which is authoritative
  in `resolveSecretStatus` — see [product-decisions.md](../product-decisions.md),
  [libraries.md](libraries.md), [ADR-0009](../decisions/0009-profiles-and-secrets.md).
- No direct network calls to providers from the browser: all I/O goes through bindings/events.
- Errors of bound methods and `failed` events are shown to the user (toast/inline), without
  unhandled promises; cancellation is an explicit action, not a timeout.
- We do not introduce i18n yet: UI copy is English; Russian localization is future i18n.
- Accessibility baseline: keyboard navigation, visible focus, `aria` states for the voice indicator
  and send statuses.

## Future

- Wake-word, streaming STT, TTS voice picker (free-text `ttsVoice` in the MVP; list when a provider exposes voices); i18n; Discord UI (`IntegrationService`, `features/integrations`); OpenCode as a future app tool/subagent with its own separate dialogue window (claudian-like; not an in-chat screen); Vitest/frontend tests; Journal extras not in the MVP (regex search, structured attribute filters, log export/clear); moving to TypeScript 7 (native compiler) after checking the toolchain.

## Links

- [project-structure.md](../architecture/project-structure.md) — `frontend/`, bindings, build entry points
- [audio-pipeline.md](../architecture/audio-pipeline.md) — voice loop and session states
- [ports.md](../architecture/ports.md) — `ReplyStream` contracts, voice ports and API, settings
- [ADR-0005](../decisions/0005-cgo-audio-build.md) — cgo boundary, per-session VAD, provisioning, CI
- [ui-ux.md](../design/ui-ux.md) — UI/UX design: principles, screens (chat, settings), states, interaction patterns, startup error screen
- [ADR-0006](../decisions/0006-app-tools.md), [ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md), [ADR-0013](../decisions/0013-echo-cancellation.md) — app tools, barge-in mechanics, playback/spool, echo cancellation
- [ADR-0009](../decisions/0009-profiles-and-secrets.md), [ADR-0010](../decisions/0010-decision-model-arbiter.md), [ADR-0011](../decisions/0011-streaming-tts.md), [ADR-0012](../decisions/0012-decision-context-budget.md), [ADR-0014](../decisions/0014-llm-context-budget.md), [ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md), [ADR-0016](../decisions/0016-dialogue-statistics.md), [ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md), [ADR-0018](../decisions/0018-tts-phrase-limit.md), [ADR-0020](../decisions/0020-per-message-statistics.md) — engine profiles and keyring secrets, decision-model arbiter and outcome prompts, streaming TTS, decision and LLM context budgets, audio devices and mic monitor, dialogue statistics, Journal window and JSON Lines logging, TTS phrase length limit, per-message statistics
- [libraries.md](libraries.md) — Go dependencies and Wails v3.1.0
- [testing.md](testing.md) — testing approach
