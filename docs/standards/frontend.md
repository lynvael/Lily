# Frontend

Status: up to date (agreed 2026-12-23; updated 2026-12-24 for streaming TTS notes, capabilities/keyring DTOs, profile form robustness, removed legacy interruption fields, user-facing noise suppression toggle/dB level controls, the tabbed Settings screen, LLM context-window row/validation, audio device selects + microphone level meter + output volume, sound tags hidden in the chat display only, the dialogue-statistics UI — per-message stats, context-occupancy ring, right statistics panel — and the stats-panel UI revamp: shadcn Charts + Recharts (`^3.11.3`, lazy-loaded `StatsPanel` chunk) and a resizable session-only panel width; updated 2026-12-25 for the Journal window — second Vite entry, polling client, mock flags, entry points, bounds/theme sync; updated 2026-12-26 for the Settings → Voice phrase length limit slider and `ttsPhraseLimitRunes`, [ADR-0018](../decisions/0018-tts-phrase-limit.md), the statistics panel Messages block (`StatsMessagesBlock.tsx`, `getDialogueMessages`, decision JSON), [ADR-0020](../decisions/0020-per-message-statistics.md), and markdown reply rendering — `react-markdown`/`remark-gfm`/`rehype-highlight`, `MarkdownMessage`/`markdownComponents`/`CodeBlock`/`markdownStream`/`useThrottledValue`, external-link allowlist (`lib/openExternal.ts`), Onest Variable font (`@fontsource-variable/onest`, `LICENSE-fonts.md`) and motion tokens, and lively chat rendering — [ADR-0022](../decisions/0022-lively-chat-rendering.md), and failed-send retention — per-conversation `failedSends` with an inline "Message not sent" alert and empty-draft restore; P0 hygiene sync (2026-12-26): shared `atomicfile` writer, `httpx` status helpers (`ClassifyStatus`/`StatusError`/`ReadErrorSnippet`), `MessageUsageDetails` single ledger read for `GetDialogueMessages`, failed-fields-only settings retry, `stores/settingsSave.ts` `node:test` run, FSD-lite model note, removed unused `TONE_STROKE`/`levelRank` exports; P0'–P2 refactor sync (2026-12-26): save states `idle`/`pending`/`saving`/`write-failed`/`refresh-failed`/`saved` with dismissed-error retention, typed `SETTINGS_FIELD_MAP`, pure `replyEvent.ts` reducer, `chatVoiceCoordinator.ts`/`chatVoice.ts` as the single `chatStore`↔`voiceStore` binding, `statsResource.ts`/`useStatsResource.ts` per-panel resources, settings draft/section split (`settingsDraft.ts`, `useSettingsDraft.ts`, `ModelSettingsSection`, `VoiceSettingsSection`, `Profile*` components), expanded `node:test` suite in CI)
Date: 2026-12-26

Owner decision: **TypeScript + React**; state — **Zustand**, components — **shadcn/ui**,
styles — **Tailwind CSS**. The frontend is presentation and local UI state; business logic, data
and secrets live in Go. The contract with the backend: generated Wails bindings + events; the physical
structure and build entry points — [project-structure.md](../architecture/project-structure.md).

Ownership: this document owns the stack, `frontend/` structure, the Go contract (services, DTOs,
events, hooks/stores, guards), mock parity and checks. UX behaviour, copy, states, visual language
and accessibility are owned by [ui-ux.md](../design/ui-ux.md); statistics decisions by
[ADR-0016](../decisions/0016-dialogue-statistics.md) and [ADR-0020](../decisions/0020-per-message-statistics.md);
Journal decisions by [ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md); lively chat rendering by [ADR-0022](../decisions/0022-lively-chat-rendering.md).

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
| react-markdown | `^10.1.0` (MIT) | assistant reply Markdown renderer (`MarkdownMessage.tsx`); raw HTML skipped (`skipHtml`), URL transform allowlists `http(s)`/`mailto` (`markdownUrlTransform` over `isSafeHref`) |
| remark-gfm | `^4.0.1` (MIT) | GitHub-flavored Markdown (tables, task lists, strikethrough) for `react-markdown` |
| rehype-highlight | `^7.0.2` (MIT) | build-time syntax highlighting of fenced code blocks via lowlight/highlight.js (`detect: false`, language from the fence info string); `hljs-*` classes styled by dedicated `--hljs-*` tokens in `styles/globals.css` (light darkened for ≥ 4.5:1 contrast, dark chart-derived) |
| @fontsource-variable/onest | `^6.0.0` | bundled Onest variable font (wght 100–900, SIL OFL 1.1) imported as `@fontsource-variable/onest/wght.css`; `--font-sans` starts with "Onest Variable"; license in `frontend/LICENSE-fonts.md` |
| @wailsio/runtime | `3.1.0` | pinned by the generator in lockstep with the Wails CLI (v3.1.0 — [libraries.md](libraries.md)) |
| ESLint | `^10.17.0` | flat config (`eslint.config.js`): `@eslint/js ^10.0.1`, `typescript-eslint ^8.77.0`, `eslint-plugin-react-hooks ^7.1.1`, `eslint-plugin-react-refresh ^0.5.8`, `globals ^17.15.1`; ignores `dist`, `node_modules`, `bindings`; scripts `lint` (`eslint .`) and `lint:fix` |
| Vitest | **planned** (not installed) | no `vitest` in `package.json`/lock; pure-module tests run with the built-in Node runner (`npm test` → `node --test tests/`, `frontend/tests/`) |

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
│   │   ├── ui/               # shadcn/ui primitives (copied by CLI, committed; incl. tabs.tsx, collapsible.tsx (Radix), chart.tsx — shadcn Charts over Recharts)
│   │   └── common/           # shared presentational components
│   ├── features/
│   │   ├── chat/             # messages (soundTags.ts, MessageBubble.tsx — ReasoningBlock + ToolCallCard list + assistant Markdown, streaming throttle + closeOpenFence), ReasoningBlock.tsx (collapsible reasoning: auto-open while streaming, collapsed when settled, aria-live off; manual toggle overrides), ToolCallCard.tsx (collapsible per-call card: name/icon, duration, Running/Completed/Failed/Cancelled status, pretty arguments/result, neutral "Tool payload truncated" note), MarkdownMessage.tsx (react-markdown + remark-gfm + rehype-highlight), markdownComponents.tsx (headings as paragraphs, links via openExternal, inert image chips, scrolling tables), CodeBlock.tsx (language label, Copy code/Copied/Copy failed), markdownStream.ts (markdownUrlTransform, languageFromClassName, closeOpenFence), useThrottledValue.ts, MessageStats.tsx (incl. exported MessageStatsDetail), ContextIndicator.tsx), input/composer, cancelling, statsResource.ts + useStatsResource.ts (latest-request-wins resource with own sequence/invalidate; StatsPanel runs two independent instances for usage and messages), StatsPanel.tsx + StatsPanelFallback.tsx + useStatsPanelLayout.ts + stats components (StatsCharts/StatsCommon/StatsBreakdownCards/StatsActivityCard/StatsListCards/StatsMessagesBlock/StatsOverallView/StatsProfileView/StatsResizeHandle), statsFormat.ts, statsSeries.ts, statsTheme.ts
│   │   ├── journal/          # Journal window: JournalApp/View/Header/Controls/List/Detail/Footer/Unavailable; journalParse.ts, journalFormat.ts, journalRows.ts, journalVirtual.ts, journalStream.ts, journalBounds.ts, journalCopy.ts; useJournalStream.ts, useVirtualWindow.ts, useJournalWindowBounds.ts, openJournalWindow.ts
│   │   ├── voice/            # voice: microphone button, state indicator
│   │   ├── settings/         # SettingsScreen.tsx (tabs, sticky footer, useSettingsDraft), ModelSettingsSection.tsx, VoiceSettingsSection.tsx, AudioSettingsSection.tsx, ProfileForm.tsx (identity/params subcomponents: ProfileIdentityFields.tsx, ProfileParamsSection.tsx, ProfileParamField.tsx), ProfilesEmptyHint.tsx, EngineProfilesCard.tsx, settingsDraft.ts (pure defaults/mapping/sync/validators/contextWindowFor), useSettingsDraft.ts, profileParams.ts, profileSecrets.ts, sampling.ts (imports lib/defaults.ts with an explicit .ts extension so the pure chain runs under node:test)
│   │   └── integrations/     # planned: Discord connection/bindings/status (OpenCode is a separate future window)
│   ├── stores/               # Zustand: chatStore, voiceStore, settingsStore (+ settingsSave.ts pure save-queue logic), profilesStore, uiStore (screen/theme + session-only stats panel state and width), integrationStore (planned); pure modules: replyEvent.ts (reply-event reducer used by chatStore), chatVoiceCoordinator.ts + chatVoice.ts (single chatStore↔voiceStore binding)
│   ├── lib/                  # backend.ts (DTO mirrors, initBackend/getBackend), defaults.ts (Go-mirror defaults/limits: noise suppression, tts phrase limit, preserveThinking, max tokens), openExternal.ts (isSafeHref allowlist + Wails Browser.OpenURL / window.open fallback), wailsBackend.ts, mockBackend.ts, utils.ts; planned separate lib/wails/ typed-wrapper layer
│   ├── hooks/                # shared hooks planned; event subscriptions currently live in feature hooks (features/chat/useReplyEvents.ts, features/voice/useVoiceEvents.ts)
│   └── styles/               # Tailwind entry point (globals.css), theme tokens (incl. --warning/--warning-foreground, --chart-1..6), Onest font import, motion tokens + keyframes, highlight.js token colors, prefers-reduced-motion reset
├── bindings/                 # generated by wails3; do not edit, do not commit
├── dist/                     # Vite build; embedded into the binary
├── eslint.config.js          # ESLint 10 flat config
├── index.html
├── journal.html              # second Vite entry for the Journal window
├── LICENSE-fonts.md          # bundled Onest font license (SIL OFL 1.1)
├── tests/                    # node:test suite (`npm test`): settingsSave.test.ts, settingsDraft.test.ts, statsResource.test.ts, replyEvent.test.ts, chatVoiceCoordinator.test.ts — pure modules only; no DOM/React runner
├── package.json / package-lock.json
├── vite.config.ts
└── tsconfig.json
```

`features/integrations`, `stores/integrationStore` and a separate `lib/wails/`/`hooks/` layer are planned (the current code keeps backend wrappers in `lib/` and event subscriptions in feature hooks such as `features/chat/useReplyEvents.ts` and `features/voice/useVoiceEvents.ts`).

Rules:

- Import direction: `app` → `features` → `components` → `components/ui`; `stores` and `lib`
  do not depend on `features`/`components`.
- **FSD-lite (owner decision, 2026-12-26):** the import model above is kept as is and full FSD is
  not introduced; cross-feature composition is allowed only through a feature's public
  `index.ts` (currently `features/chat` imports `MicButton`/`VoiceIndicator` from `../voice` —
  2 imports).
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
  demo triggers `/fail` (reasoning + failed tool call), `/slow` (reasoning + running tool call,
  cancellation marks it cancelled and keeps the reasoning), `/new [title]`, `/tags` (a reply with
  TTS sound tags, including a split tag), `/think` (reasoning deltas then an answer) and
  `/tool [title]` (reasoning, a `create_conversation` tool call running → `conversation.created`
  → completed, then the answer); `/think`, `/fail` and `/slow` are navigation-free, and the seeded
  history conversation includes persisted reasoning and tool-call artifacts (completed, failed,
  truncated and running records), an in-memory profile catalog with engine descriptors/schemas and full capabilities (incl.
  `context_window` on the LLM profile and the `omnivoice` sound tags), derived secret refs with
  collision checks, a snapshot `keyringAvailable` flag, secret statuses (a `keyringSecrets` set),
  decision profiles and arbiter prompts, `preserveThinking` settings (default `DEFAULT_PRESERVE_THINKING`
  = true, validated boolean `updatePreserveThinking`), fake audio devices (`inputs`/`outputs`), validated
  `selectAudioInputDevice`/`selectAudioOutputDevice` and a simulated ~100 ms mic level monitor
  (start/stop, device existence check), deterministic fake reply stats, reasoning/tool-call message
  artifacts with `reply.reasoning`/`reply.tool` events, per-conversation derived
  usage records returned by `getDialogueUsage`, per-message statistics returned by
  `getDialogueMessages` (seeded groups, live voice attribution, decision detail + raw response JSON,
  an unattributed record), Journal mock flags (below), and settings validation mirrors; it does not
  persist data and is never used in a production bundle.
- A store is a slice of feature state (selectors, no business rules); settings are persisted only
  through Go (`SettingsService`), not in localStorage. Settings edits are auto-saved after a 300 ms
  debounce (`SETTINGS_SAVE_DEBOUNCE_MS` in `settingsStore.ts`; pure queue helpers in
  `stores/settingsSave.ts` keyed by a typed `SETTINGS_FIELD_MAP` whose keys derive `SETTINGS_FIELDS`): there is no Save button; pending
  edits flush on leaving the settings screen/`beforeunload`; saves are serialized (one batch at a
  time, latest value wins); on a partial failure only the failed fields are retried, together
  with the next edit or by "Retry"; a failed `getSettings()` re-read after successful writes
  shows the error and Retry repeats only the refresh (no writes are resent);
  and invalid values are not sent (`Fix invalid fields to save`); Saving…/Saved statuses remain,
  and a failed write or failed post-write reload keeps its non-Saved status and Retry even after
  the error text is dismissed (`deriveSaveStatus`/`isRetryAvailable` in `settingsSave.ts`);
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

Not implemented in the frontend: i18n (UI copy is English), Discord UI (`features/integrations`), the future OpenCode separate window, streaming STT partial results, Vitest component/browser tests (pure store modules have a `node:test` run in `frontend/tests/`). Streaming TTS is a backend capability (`StreamingSynthesizer`, [ADR-0011](../decisions/0011-streaming-tts.md)) and needs no separate UI control; linear echo cancellation is always on with the microphone (SpeexDSP, [ADR-0013](../decisions/0013-echo-cancellation.md)) and has no off switch, while its preprocessor noise suppression and the phrase length limit are configurable voice settings.

- Methods take primitives/DTOs and return DTOs/errors; domain types are not exposed outward
  (contracts — [ports.md](../architecture/ports.md)).
- Streamed replies — via Wails events `reply.delta`, `reply.reasoning`, `reply.tool`, `reply.done`,
  `reply.failed`, `reply.cancelled` for text and voice turns. Payload fields — camelCase from the
  JSON tags of `internal/ui/dto.go`: `conversationId`, `messageId`, plus `delta` (also on
  `reply.reasoning`), `text` / `error`, and an optional `stats` (`MessageStats`) on the three
  terminal events (omitted when nil); `reply.tool` carries `call` (`MessageToolCall`: `id`,
  `name`, `arguments`, `result?`, `status`, `isError?`, `durationMs`, `truncated?` — one running
  snapshot, then side-effect events such as `conversation.created`, then the final snapshot per
  call). Terminal reply payloads are unchanged. `src/lib/backend.ts` mirrors these as
  `ReplyEventDTO` variants `reasoning` and `tool`, and `wailsBackend.onReplyEvent` subscribes
  `reply.reasoning` and `reply.tool` and routes them to the same handler as the other reply
  events (normalizing `MessageToolCall`). `chatStore.applyReplyEvent` handles `reasoning` (appends
  to `message.reasoning`), `tool` (upserts the call by id in `message.toolCalls`; a running call
  gains its final status/result/duration from the next snapshot), and settles any still-running
  calls to `failed`/`cancelled` on the corresponding terminal events. `Message` DTO fields `reasoning` (omitted when empty)
  and `toolCalls` (always an array; `wailsBackend` normalizes legacy/missing values to `""`/`[]`)
  are mirrored in `backend.ts` and normalized by `getConversation`. `SettingsService` mirrors
  `preserveThinking` (`updatePreserveThinking(enabled)` → `UpdatePreserveThinking`; missing field
  defaults to `true` in `normalizeSettings`).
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
  `ui: stop mic monitor: %w`). `wailsBackend` maps missing voice bindings to `{available: false,
  inputs: [], outputs: []}` for devices, no-ops for monitor start/stop, and `false` for
  `setMicIntent`; when the voice module exists but lacks `SetMicIntent` it throws
  `VoiceService.SetMicIntent is missing from generated bindings: run wails3 generate bindings`;
  device fields are normalized (`id`/`name`/`isDefault` defaults). `mockBackend.setMicIntent`
  validates a positive safe-integer sequence, returns `false` for sequences at or below the
  high-water mark and for superseded attempts, treats empty conversation ID as Off, rejects an
  unknown conversation, and updates the mock voice state and events.
- Mic semantics: a microphone-on intent opens capture and makes speech transcription/sending
  active (including during `speaking` for barge-in when the `bargeIn` setting is on); an empty-ID
  intent is **microphone off only** — it stops capture/transcription/sending speech and clears
  pending utterances, and never cancels Lily's current LLM reply, TTS or playback and never ends
  the session (state continues to `idle` when the reply finishes). `Stop` is not bound to the mic
  button. Voice turns are ordinary messages in that conversation: the UI stays on the chat
  screen and consumes `reply.*` events as for text. Enabling while already enabled: same
  `conversationID` → idempotent no-op (`true`); different `conversationID` → switches the session
  target (the in-flight reply stays in the origin conversation and is not cancelled, an in-flight
  capture/STT/arbiter attempt is not cancelled, the pending queue is cleared, VAD/segmenter are
  reset, `voice.state` is emitted with the new `conversationId`); Off while already off is
  accepted as applied. Newer sequences fence older validations and pending capture opens on the
  command loop and again before application; superseded intents return `false` (no
  `ErrEnableSuperseded` reaches the UI), and an intent whose capture open fails returns the
  error.
- `voiceStore` and `chatStore` guards: `chatStore` does not import `voiceStore`; `chatVoiceCoordinator.ts` holds the pure voice-guard orchestration over a narrow snapshot (`busy`, `micActive`, `conversationId`, `desiredConversationId`, `guardConversationTarget`, `disableMic`), and `chatVoice.ts` is the single binding that reads `voiceStore`. `voiceStore` keeps the actual `micEnabled`/`conversationId`
  (from `GetVoiceStatus`/`voice.state`) separate from the logical `micDesired`/
  `desiredConversationId` (true while the user wants the mic on, including while an open is
  pending). Intent sequences come from `nextMicIntentSequence()` (positive safe high-water
  persisted in `localStorage` `lily.micIntentSequence`, floored by `Date.now() * 1000` so a
  renderer reload still exceeds the backend's last accepted sequence). A `false` ack or error
  reconciles the desired state to the actual reported state and surfaces the error; a settled
  `voice.state` event with an error and `micEnabled=false` clears the desired on state (capture
  auto-off). `MicButton` treats `micDesired || micEnabled` as on, so Off stays reachable while an
  enable is pending, and a pending disable keeps it disabled via `busy`.
  `chatStore.selectConversation` calls `chatVoice.guardConversationTarget(id)` (the coordinator bound to
  `voiceStore`) before switching:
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
  `MessageList` (`retryLoadMessages`; while a fetch is in flight `historyFetching` disables Retry
  and shows "Loading history…"), `Composer` disables input/send until history is loaded
  (placeholders "Loading conversation…" while loading or while a history refresh is in flight /
  "Conversation history failed to load — retry to send"), and `sendMessage` resolves `false`
  (refused) before `messagesLoaded` or while the active conversation is pending deletion or
  tombstoned; the composer restores the draft when the send is refused and is disabled with
  placeholder "This conversation is being deleted" while the active conversation is locked (the
  header Stop is disabled too). A single snapshot-fetch scheduler allows one authoritative
  fetch at a time (initial load or reconcile) plus one coalesced pending refresh marker; switching
  invalidates the in-flight fetch and may start a new RPC while the invalidated one settles;
  reconcile waits while sending, streaming or a voice turn is active, and snapshots never
  overwrite live-touched messages (`liveMessagesVersion`, `mergeSnapshotMessages`); an assistant
  stream that overlapped a load is marked so its terminal event requests a reconcile (the live
  copy can lack earlier reasoning/tool artifacts). Deleting a conversation tombstones it (late
  events and actions are refused, and stale list responses cannot resurrect it), invalidates the
  conversation's fetch/pending reconcile before `disableMic` on the deleted active conversation,
  and clears the thread. Error banners carry source identity: a successful reconcile clears only
  the history-failure banner it recovered from, never a newer unrelated error. Failed sends are
  retained per conversation (`failedSends: Record<string, FailedSend>` with `{conversationId,
  text, error}`): when a send RPC rejects for a non-active, non-tombstoned conversation (the user
  switched away while the send was in flight), no banner is shown and the trimmed `text` and the
  error are kept instead; an active-conversation rejection is unchanged (optimistic message
  dropped from the thread + error banner); a tombstoned conversation is not retained. A retained
  or restored failure renders in `Composer` as an inline `role="alert"` bar above the composer
  ("Message not sent: …", dismiss `X` with `aria-label="Dismiss send error"`), hidden while the
  active conversation is locked (`selectActiveConversationLocked`). Returning to a conversation
  with a retained failure restores its text into the draft only when the draft is empty (a
  non-empty draft is never overwritten; the error still shows from the retained record); a
  restored failure moves into `Composer` state and clears the store record (`clearFailedSend`),
  and dismiss or resubmit clears the record too (`sendMessage` deletes
  `failedSends[activeConversationId]` at submit). Deleted and tombstoned conversations never
  restore drafts or errors: delete success clears the retention, while a delete in flight keeps
  it so a failed delete can still restore.
- `SettingsService`: `GetSettings()` returns `defaultModel { llmProfileId, systemPrompt, params }`,
  `sttProfile`, `ttsProfile`, `arbiterProfileId`, `arbiterSystemPrompt`, `arbiterDefaultPrompt`
  (read-only built-in), `arbiterRetortPrompt`, `arbiterRetortDefaultPrompt` (read-only built-in),
  `playbackVolume` (0..1), `ttsVoice` (free text), `bargeIn` (bool, default false),
  `noiseSuppression` (bool, default true), `noiseSuppressionDb` (integer 0..40 dB, default 15),
  `ttsPhraseLimitRunes` (integer 20..1000 runes, default 120),
  `preserveThinking` (bool, default true; replay stored assistant reasoning in history),
  `audioInputDevice` and `audioOutputDevice` (opaque device IDs, `""` = system default).
  `wailsBackend.normalizeSettings` fills missing `noiseSuppression`/`noiseSuppressionDb` from
  older generated bindings with `true`/15, missing `ttsPhraseLimitRunes` with 120, missing
  `preserveThinking` with `true` and missing `audioInputDevice`/`audioOutputDevice` with `""`. There are no profile lists in the DTO anymore:
  profile options and schemas come from `ProfilesService.GetProfiles()`. `UpdateDefaultModel(args)`
  returns `void` (`Promise<void>`) — `SettingsService` only maps the DTO to
  `settings/app.DefaultModelPatch`; the domain merge lives in `settings/app.UpdateDefaultModelPatch`
  (starts from `DefaultGenerationParams()`, nil/omitted fields → backend default, explicit `0`
  preserved, `Stop: []` overrides the default), so the UI re-reads `GetSettings()` after saving
  because the backend normalizes/merges `params`; an empty `sttProfile`/`ttsProfile`/`arbiterProfileId`
  means "not selected" (arbiter empty = immediate yield); there are also `SelectSTTProfile(id)`,
  `SelectTTSProfile(id)`, `SelectArbiterProfile(id)` (decision profiles only),
  `UpdateArbiterSystemPrompt(prompt)`, `UpdateArbiterRetortPrompt(prompt)` (trimmed, ≤8000 runes,
  empty = built-in), `UpdatePlaybackVolume(v)`, `UpdateTTSVoice(voice)`, `UpdateBargeIn(enabled)`,
  `UpdateNoiseSuppression(enabled)`, `UpdateNoiseSuppressionDb(db)`,
  `UpdateTTSPhraseLimitRunes(runes)`, `UpdatePreserveThinking(enabled)`, `SelectAudioInputDevice(id)`, `SelectAudioOutputDevice(id)`
  — all return `void` (`Promise<void>`). Backend methods are immediate (no server-side debounce).
  The frontend debounces **all** settings changes by 300 ms after the last edit (no Save button;
  Saving…/Saved statuses and a Retry button on error remain, and dismissing the error text only
  hides it — failed writes/reloads stay not-Saved with Retry available; invalid values are not
  saved and show an error under the field/footer; leaving Settings or `beforeunload` flushes
  pending edits).
  The Settings screen is tabbed — Model / Audio / Voice / Engine profiles — with a sticky footer
  status on every tab and a `max-w-4xl` column; the Engine profiles tab stays mounted
  (`forceMount`, `hidden`) so profile form drafts survive tab switches; Model and Voice tab
  triggers show an error dot while invalid (`TabErrorDot`, sr-only "(has validation errors)").
  Composition: `SettingsScreen.tsx` owns tabs, validation and footer status, draft/sync state
  comes from `useSettingsDraft.ts` over the pure `settingsDraft.ts` (`emptySettingsDraft`,
  `draftValuesFromSettings`, `syncSettingsDraft`, `validateTTSVoice`, `validateArbiterPrompt`,
  `contextWindowFor`), and the tabs are rendered by `ModelSettingsSection.tsx` and
  `VoiceSettingsSection.tsx` (both with `ProfilesEmptyHint.tsx`); the Engine profiles form is
  split into `ProfileIdentityFields.tsx`, `ProfileParamsSection.tsx` and `ProfileParamField.tsx`.
  The Model tab has the LLM profile select, a read-only context-window row, the "Preserve reasoning" `Switch` (label "Preserve reasoning", hint "Send saved reasoning back to the model in the conversation history. Applies from the next reply.", `aria-describedby`, saved through the debounced update `updatePreserveThinking`), system prompt and
  generation params in a 2-column grid; `validateParamsDraft(draft, contextWindow)` adds
  `maxTokens <= floor(contextWindow/4)` using `DEFAULT_MAX_TOKENS = 2048` when Max tokens is empty
  (message `At most N (a quarter of the W-token context window)`, blocks saving). The Voice tab
  has the Speech card (STT/TTS selects, free-text `ttsVoice` max 100 characters, phrase length
  limit slider with the constants `MIN_TTS_PHRASE_LIMIT_RUNES` 20 / `MAX_TTS_PHRASE_LIMIT_RUNES`
  1000 / `TTS_PHRASE_LIMIT_STEP_RUNES` 10 / `DEFAULT_TTS_PHRASE_LIMIT_RUNES` 120, hint linked via
  `aria-describedby`, shared `Slider` forwards it to the Thumb; mock validates an integer 20..1000)
  and the Interaction card (barge-in toggle, noise suppression switch + dB slider 0..40 step 1
  with the mock rejecting non-integer/out-of-range values, decision model select, `Collapsible`
  advanced decision/retort prompts collapsed by default with built-in previews, custom textareas
  and Reset to default). The Audio tab has `AudioSettingsSection` (device selects, mic meter,
  output volume; playback volume applies immediately via `VoiceService.SetVolume` while
  `playbackVolume` persists through the debounced update). UI copy, states and exact hints are
  owned by [ui-ux.md](../design/ui-ux.md) §4.
- `ProfilesService` (`profilesservice.js`): `GetProfiles()` returns `{profiles, engines,
  keyringAvailable}` — `EngineProfile { id, type, engine, endpoint, model, secretRef, hasSecret,
  secretSource, keyringStored, keyringAvailable, params }` and engine descriptors `{ id, type,
  displayName, description, capabilities, params: ParamSpec[] }` of all four kinds
  (LLM/STT/TTS/decision); `secretRef` is **read-only and derived** from `type`/`id`
  (`LILY_<TYPE>_<ID>`; the profile DTO exposes it, profiles store no `secret_ref`).
  `EngineDescriptor.capabilities` is `EngineCapabilities { streaming, languages, voices,
  sampleRates, formats, soundTags, maxContextTokens }`; Go always emits slice fields as JSON arrays
  (`[]`, never `null`) and `wailsBackend.ts` normalizes missing/legacy capabilities
  (`normalizeCapabilities`) so older bindings still load; `soundTags` are surfaced to the UI
  through this DTO. `ProfilesSnapshot.keyringAvailable` is the snapshot-level keyring probe
  (independent of profiles, so it is meaningful on a fresh install with zero profiles); a failed
  per-profile secret status in Go degrades that profile to source `none`/no flags instead of
  failing the snapshot. `CreateProfile`/`UpdateProfile(input: ProfileInput)` take
  `{ id, type, engine, endpoint, model, params }` — **no secret reference field** — and return the
  saved profile with fresh derived secret status; `DeleteProfile(kind, id)` surfaces the backend
  "profile in use" error and, on success, the backend best-effort deletes the profile's derived
  keyring credential; `SetSecret(ref, value)` and `ClearSecret(ref)` remain ref-based (the ref
  is the derived key name) and return `SecretStatus { ref, hasSecret, source, keyringStored,
  keyringAvailable }`. Secret values are write-only and never returned. The Engine profiles tab
  groups profiles by type with inline create/edit/delete (confirm step); `ProfileForm` renders
  string/number/integer/boolean/enum controls from the descriptor schema (client validation for
  required/number/integer/min/max/enum, no `step` check — `step` only sets the number input
  attribute; booleans are a `Switch` defaulting to `false`, no unset/tri-state, and
  `buildProfileParams` always emits explicit `true`/`false`; an optional enum's empty option is
  `Default (<value>)` when the schema has a default and `Not set` otherwise; prefills the schema
  default for a new profile via `defaultsDraft`, keeps an absent stored numeric/integer value
  empty when editing via `draftFromProfileParams`/`absentDraftValue`, and omits an empty
  number/integer field from saved params, so clearing `context_window` saves without the key —
  "no trimming"; see [ADR-0014](../decisions/0014-llm-context-budget.md)). `profileParams.ts` and
  `profileSecrets.ts` hold the form logic: derived key name read-only in create and edit modes,
  descriptor-missing guard (keeps existing params, inline error, Save/Create disabled), per-profile
  key section (source label, Set/Replace/Clear for the derived ref, env/`.env` override warning,
  keyring-unavailable notice using the snapshot-level flag, inline delete confirmation);
  `profilesStore` keeps the snapshot, caches secret statuses and reloads after mutations.
  `EngineProfilesCard` stays mounted while another tab is active (`forceMount`, `hidden`).
  Copy and states — [ui-ux.md](../design/ui-ux.md) §4 "Engine profiles card".
- `UsageService` (`usageservice.js`): `GetDialogueUsage(conversationId)` returns
  `DialogueUsage { overall, profiles }` mirroring `internal/ui/dto.go`; `GetDialogueMessages`
  returns the per-message report. `wailsBackend.ts` normalizes missing/legacy fields
  (`normalizeMessageStats`, `normalizeDialogueUsage`, etc.; missing stats → `null`, missing arrays
  → `[]`) and throws an actionable error when the `usageservice` bindings are missing or lack a
  method (`usageService bindings not found … run wails3 generate bindings`).
- `JournalService` (`journalservice.js`): optional `import.meta.glob` mask
  `../../bindings/**/journalservice.js`; `journalCall` throws the actionable "JournalService
  bindings not found in frontend/bindings: run `wails3 generate bindings`" (or
  `JournalService.<Method> is missing …`) when the module or method is absent. Wrappers call
  `OpenJournal(bounds ?? null)`, `GetJournalInfo`, `ReadJournalTail`, `ReadJournalSince`,
  `SetRecordingLevel`, `OpenJournalLocation` and normalize responses (`normalizeJournalInfo`
  source/level fallbacks, `levelLockedReason` only `"env"|"dotenv"`, `levelEditable` defaulting to
  `levelLockedReason === ""`, `appliesLive` default true, `restartRequired` default false;
  `normalizeJournalTail`/`normalizeJournalBatch` non-negative numbers, string arrays, default
  `nextOffset`, `rotated` flag; `normalizeRecordingLevelResult`). `backend.ts` mirrors the Journal
  DTOs and the six methods.
- Cancellation — a bound method call (`CancelGeneration`), not a local emulation; the UI reflects the
  terminal event, not its own assumption. Microphone off (empty-ID `SetMicIntent`) is not
  cancellation (the reply/playback continues); the voice session has no user-facing Stop.
- In an unsupported `!cgo` compilation (builds are CGO-only) voice is unavailable (no audio adapters
  registered in the stub): `GetVoiceStatus().available=false`, `GetAudioDevices` reports
  `available=false` with empty lists, `StartMicMonitor` returns an error and a microphone-on
  `SetMicIntent` returns an error (empty-ID Off is accepted; `StopMicMonitor` succeeds); voice
  controls are hidden or disabled based on the backend status, not on a frontend build flag.

### Chat statistics (implemented)

All components live in `features/chat` and derive/format through the pure modules `statsFormat.ts`, `statsSeries.ts`, `statsTheme.ts` (no React/store access; display-only rounding; storage integer micro-USD/ms; unknown → `—` or hidden, never `0`; future Vitest surface). Loading is driven by `statsResource.ts` + `useStatsResource.ts` (a pure latest-request-wins resource with its own sequence, stale-response/failure ignore and `invalidate`; `StatsPanel` runs two independent instances — `getDialogueUsage` for the summary and `getDialogueMessages` for the Messages block — so one failure/stale response never crosses resources). Per-message stats (`MessageStats.tsx` incl. the exported `MessageStatsDetail` reused by the Messages block), the composer `ContextIndicator.tsx`, the lazy loaded `StatsPanel.tsx` + `StatsPanelFallback.tsx` + `useStatsPanelLayout.ts` + `StatsResizeHandle.tsx` + `StatsCharts`/`StatsCommon`/`StatsBreakdownCards`/`StatsActivityCard`/`StatsListCards`/`StatsMessagesBlock`/`StatsOverallView`/`StatsProfileView`, `chatStore` context merging and `uiStore` session panel state/width. The reply-event reducer lives in `stores/replyEvent.ts` (`applyReplyEventToMessages`, `applyReplyEventToMessage`, `settleRunningToolCalls`, `contextAfterTerminal`, `ensureAssistantMessage`, `emptyMessageFields`); `chatStore.applyReplyEvent` delegates the message transitions to it. UI behaviour, copy, layout modes, focus restoration and accessibility are owned by [ui-ux.md](../design/ui-ux.md) §3 "Chat statistics"; the decisions by [ADR-0016](../decisions/0016-dialogue-statistics.md) (incl. 2026-12-24 Amendment) and [ADR-0020](../decisions/0020-per-message-statistics.md). Pure-module contract: `statsFormat.ts` formats tokens (`formatTokens`), durations, speed, percent (precise), USD/cost, cost summary/breakdown, unpriced note, kind/model labels, message meta/date-time, pretty JSON, decision call meta, cache hit ratio, token buckets, time split rows; `statsSeries.ts` builds `replySeries(messages, ordinals?)` (one point per assistant message with stats; `ordinals` maps every assistant message id to its 1-based assistant-reply index so `Reply #N` is the true ordinal) and `aggregateToolUsage(messages)`; `statsTheme.ts` maps kinds to `--chart-N` tones (`TONE_BG`/`TONE_TEXT`/`TONE_CSS`, icons: llm→Cpu, stt→Mic, tts→Volume2, decision→GitBranch, tool→Wrench). Recharts lives only in the lazy panel chunk; latest production build (2026-12-26, `npm run build` / `vite build --mode production`): main JS chunk 140.40 kB gzip, lazy `StatsPanel` chunk 143.87 kB gzip, Journal entry 13.42 kB gzip, CSS 15.10 kB gzip (fonts are separate woff2 files).

### Journal window (implemented)

The Journal is a **separate** Wails window: entry `frontend/journal.html` → `src/journal/main.tsx` (second Vite entry), logic in `features/journal/`. UX, copy, states, keyboard and accessibility are owned by [ui-ux.md](../design/ui-ux.md) "Journal window (implemented)"; decisions by [ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md). Pure modules (future Vitest surface, no React/backend access): `journalParse.ts` (line is a record only when a non-array JSON object with a recognized level — `debug`/`info`/`warn`/`warning`→`warn`/`error`, case-insensitive; everything else is raw and never dropped; `SKIPPED_ATTR_KEYS` = `time`/`level`/`msg`/`source`; attribute values stringified; nanosecond timestamps truncated to ms; local date/clock formatters), `journalFormat.ts` (level names/labels/help/chip classes, source labels, Show options, size/count/attr formatting, pretty JSON, show filter and search predicate, truncation helpers), `journalRows.ts` (`buildJournalRows(items, show, query)` filters by show + search, keeps rotation items, inserts a day separator only when more than one local date is shown, assigns 1-based `optionIndex`), `journalVirtual.ts` (`JOURNAL_ROW_HEIGHT = 28`, `JOURNAL_OVERSCAN_ROWS = 10`, `computeVirtualWindow`, `revealRowScrollTop`), `journalBounds.ts` (`lily.journal.bounds`, min 640×420, default 1040×720, clamp to screen, validate/store), `journalCopy.ts` (`navigator.clipboard` with `@wailsio/runtime` `Clipboard.SetText` fallback). Controller `journalStream.ts` (`JournalStream` + React binding `useJournalStream(source)`): constants `JOURNAL_TAIL_MAX_LINES = 1000`, `JOURNAL_TAIL_MAX_BYTES = 1 MiB`, `JOURNAL_BACKFILL_CHUNK_BYTES`/`JOURNAL_LIVE_CHUNK_BYTES = 256 KiB`, `JOURNAL_POLL_INTERVAL_MS = 750`, `JOURNAL_SNAPSHOT_POLL_INTERVAL_MS = 1500`, `JOURNAL_POLL_MAX_BACKOFF_MS = 4000`, `JOURNAL_PAUSE_MAX_LINES = 5000`, `JOURNAL_PAUSE_MAX_BYTES = 512 KiB`, `JOURNAL_PARSE_SLICE_LINES = 400`; loads the tail, backfills older chunks from offset 0, parses in slices with idle yields, single-flight polling every 750 ms (suspended while hidden, resumes immediately), error backoff `min(4000, max(1500, delay*2))`; missing current file → `noFile` state with continued polling; rotation on `batch.rotated`, changed generation or `liveOffset > fileSizeBytes` pushes a rotation item, sets `rotating` for 700 ms, resets offset/generation; pause buffers raw lines up to 5000 lines / 512 KiB (overflow drops the buffer; resume reloads on overflow/`pausedRotation`, else appends); previous-log snapshot polls every 1500 ms with `maxBytes: 1` and a replacement note; `useVirtualWindow(rowCount, element)` (`scrollTop`/`clientHeight` + `ResizeObserver`); `useJournalWindowBounds()` persists geometry debounced 300 ms; `useJournalStream` exposes `{state, setPaused, retryLoad, retryLive}`. Components: `JournalApp`/`JournalView`/`JournalHeader`/`JournalControls`/`JournalList`/`JournalDetail`/`JournalFooter`/`JournalUnavailable` (a full-window fallback). Mock flags in `mockBackend.ts`: `lily.journal.mockEnvLock`, `mockNoFile`, `mockRestartRequired`, `mockLevelError`, `mockRotateEvery=<n>`, `mockRotateOnce`; the mock serves canned JSONL (incl. unknown-level/legacy/torn lines), a previous log, offsets/generations/rotation, a synthetic record every ~1 s, and `window.open("/journal.html")` for `openJournal`. No new dependencies; the pure modules are ready for future Vitest tests (none installed yet).

### Chat display: markdown replies, reasoning, tool calls, code blocks, typography and motion (implemented)

Assistant message bubbles render a reasoning block and tool-call cards (when the message has them) and Markdown text in the order reasoning → tool cards → Markdown bubble → captions → stats (user bubbles stay plain text with `whitespace-pre-wrap`); the sound-tag display filter runs before rendering, so TTS sound tags stay hidden while stored text is unchanged.

- **Reasoning block** (`ReasoningBlock.tsx`, above the assistant bubble when `message.reasoning !== ""`, hidden when empty): a `Collapsible` card (max width 85%, `Brain` icon) with trigger label "Thinking…" while the message is streaming (plus a live dot) or "Thought process" once settled; automatic open state follows streaming (open while streaming, collapsed when settled; history messages start collapsed) and a manual toggle overrides it; the block carries `aria-live="off"` so streaming reasoning stays out of the thread's `role="log"` live region; body `role="region" aria-label="Reasoning"`, `max-h-64` scrollable, muted `whitespace-pre-wrap text-xs`. Streaming `reply.reasoning` deltas append to `message.reasoning` in `chatStore`; `failed`/`cancelled` reply events locally settle running tool calls (`failed`/`cancelled`, with `isError: true` on failed) in the store.
- **Tool-call cards** (`ToolCallCard.tsx`, one card per `message.toolCalls` record above the bubble): a `Collapsible` card per call with trigger: tool icon (`MessageSquarePlus` for `create_conversation`, `Wrench` otherwise), monospace tool name, duration (`formatDurationMs`, shown once finished or when > 0), status indicator (`Running`/`Completed`/`Failed`/`Cancelled` with icon + sr-only label; the status change fades in with `motion-safe:animate-fade-in`), chevron. Automatic open state: open unless `completed` (failed and cancelled stay open); a manual toggle overrides. Body `role="region"` labeled "<tool> call details": pretty-printed `Arguments` JSON (`formatPrettyJson`, `max-h-48` scrollable), then while `running` a muted "Running…" line, otherwise the pretty-printed `Result` only when non-empty; a neutral muted "Tool payload truncated" note appears whenever `truncated` is set, independent of result presence and running state. Persisted records render statically. `reply.tool` running/final snapshots upsert the call by id in `chatStore`.
- **Renderer** (`MarkdownMessage.tsx`): `react-markdown` with `remark-gfm` (tables, task lists, strikethrough), `rehype-highlight` (`detect: false` — highlighting uses the fence language only), `skipHtml` (raw HTML is not rendered) and `urlTransform={markdownUrlTransform}`. `markdownUrlTransform` returns the trimmed URL only when `isSafeHref` allows it (`http(s)://` or `mailto:`, no control characters or whitespace), otherwise an empty string. Element styling lives in `markdownComponents.tsx`: headings render as styled `<p>` elements (h1–h6 typography, so assistant headings do not hijack the document outline), paragraphs, lists, blockquotes, `hr`, strong, del, inline `code`, tables wrapped in a horizontal scroller, checkboxes rendered read-only/disabled, links allowlisted and opened via `openExternal` (`lib/openExternal.ts`: Wails `Browser.OpenURL`, with `window.open(..., "_blank", "noopener,noreferrer")` in mock/dev or on failure, also on middle-click; unsafe links render as plain text), and images rendered as an inline `[image: <alt>]` chip with an icon (alt falls back to "image", source in `title`; remote images are never fetched).
- **Code blocks** (`CodeBlock.tsx`, wired as the `pre` component): header with the fence language label (from the `language-*` class via `languageFromClassName`, `text` fallback) and a ghost "Copy" button (`aria-label`/`title` "Copy code"; feedback "Copied" for 1600 ms plus an sr-only `role="status" aria-live="polite"` line "Copied to clipboard"); a failed write shows a transient destructive "Copy failed" state (button label/title "Copy failed, try again"/"Copy failed", sr-only status "Copy failed") that clears after the same timeout. Copy attempts use a counter so superseded completions are ignored, and a mounted guard skips state updates after unmount. Clipboard uses `navigator.clipboard.writeText` when available and falls back to the Wails `Clipboard.SetText`. The `<pre>` is capped at `max-h-80` with internal scrolling, monospace, `tabIndex={0}` and an `aria-label` ("<language> code block — scroll for more") only while it overflows (measured with `ResizeObserver`). highlight.js `hljs-*` classes are mapped to dedicated `--hljs-*` tokens in `styles/globals.css` (`--hljs-keyword`/`title`/`number`/`string`/`built-in`/`comment`/`deletion`; light values darkened for ≥ 4.5:1 contrast, dark values chart-derived).
- **Streaming**: `MessageBubble` is memoized; assistant Markdown source is throttled with `useThrottledValue` (50 ms) and, while `streaming`, passed through `closeOpenFence` (`markdownStream.ts`), which closes an unclosed fenced code block (or completes a trailing partial closing fence) so a partial reply renders as a code block instead of swallowing the rest; no per-token animation. Non-streaming messages render the full filtered text.
- **Typography and motion**: `styles/globals.css` self-hosts the Onest variable font (`@import "@fontsource-variable/onest/wght.css"`, license `frontend/LICENSE-fonts.md`, SIL OFL 1.1) as `--font-sans` and defines `--font-mono: ui-monospace, "Cascadia Mono", Consolas, "Liberation Mono", monospace`. CSS-only motion tokens in `@theme` (`--ease-soft`, `--animate-message-in` 180 ms, `--animate-collapsible-down`/`--animate-collapsible-up` 200 ms, `--animate-panel-in` 200 ms, `--animate-fade-in` 120 ms) with keyframes; no animation library. Applied: new bubbles after history settles (`motion-safe:animate-message-in` via `MessageList` `seen` tracking, never history load or conversation switch), newly added conversation rows fading in (`motion-safe:animate-fade-in` via `ConversationList`), the stats panel body entrance (`motion-safe:animate-panel-in`, panel width is never animated), `CollapsibleContent` height/opacity transitions, and active-press scale on the send and mic buttons. A global `prefers-reduced-motion: reduce` rule zeroes animation/transition durations and freezes spinners and streaming dots (loading text conveys state); the streaming dots use `motion-reduce:animate-none` and the scale/transition utilities have `motion-reduce:` overrides.

### Chat display: sound tags (implemented)

`features/chat/soundTags.ts` hides known TTS sound tags in assistant message bubbles only (product decision 28): `collectSoundTags(snapshot)` returns the union of `capabilities.soundTags` over engines with `type === "tts"` (blank duplicates dropped; `[]` when profiles are not loaded or no TTS engine declares tags); `App.tsx` calls `useProfilesStore.load()` on mount so the tag list is available to already-rendered bubbles. `hideSoundTags(text, { tags, streaming })` removes literal case-insensitive matches (regex-escaped, longest first), preserves arbitrary brackets, collapses ASCII spaces/tabs after a removal and trims leading spaces/tabs (trailing spaces/tabs only when a removed tag or streaming fragment was at the end; newlines never touched), and hides a trailing streaming `\[[A-Za-z-]*$` that is a prefix of a known tag. `MessageBubble.tsx` applies it via `useMemo` only to assistant messages; emptiness and typing dots use the display text; a non-streaming message whose filtered text is blank while the raw text is not falls back to the raw text. Stored text, history, `reply.*` payloads and TTS input remain verbatim; the store is not mutated.

### Voice UX and audio devices (implemented)

`features/voice` (`MicButton`, `VoiceIndicator`, `useVoiceEvents`) and `stores/voiceStore` implement the UI side of the voice contract; `AudioSettingsSection.tsx` (device selects with "System default"/"(default)"/"Unavailable device — select another", hints, mic level `role="meter"`, monitor error alert + Retry, output volume slider) and the Voice-tab controls (`ttsVoice`, phrase length limit slider, barge-in, noise suppression + dB slider, decision model, advanced prompts) live in `features/settings`; `useVoiceEvents` subscribes `voice.micLevel`; `voiceStore` holds devices, `micLevel`, `monitorError`, start/stop; `settingsStore`/`wailsBackend`/`mockBackend` mirror the fields and a simulated monitor. Behaviour, copy and states are owned by [ui-ux.md](../design/ui-ux.md) §8 and §4; decisions by [ADR-0013](../decisions/0013-echo-cancellation.md), [ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md), [ADR-0018](../decisions/0018-tts-phrase-limit.md).

No extra screens: chat + settings (+ voice controls) + the separate Journal window. Wake-word is future; streaming STT is future (separate port interface; the current STT pipeline is one request per segment).

## Tests and checks

- Mandatory: `tsc --noEmit` (types), `npm run lint` (`eslint .`, flat config), `vite build` (build).
- Frontend tests use the built-in Node runner (`npm test` → `node --test tests/`): `frontend/tests/settingsSave.test.ts` covers the pure save-queue module `stores/settingsSave.ts` (`hasUpdates`/`mergeUpdates`/`mergeDraftField`/`runSettingsOperations`/`planAfterFlush`/`deriveSaveStatus`/`isRetryAvailable`: failed-fields-only retry, refresh-only retry after a failed `getSettings()`, no requeue of successful writes, in-flight edit protection, failure state after error dismissal); `settingsDraft.test.ts` covers `features/settings/settingsDraft.ts` (defaults, settings→draft mapping, `syncSettingsDraft`, validators, `contextWindowFor`); `statsResource.test.ts` covers `features/chat/statsResource.ts` (stale-ignore, invalidate, independent instances); `replyEvent.test.ts` covers `stores/replyEvent.ts` (reply-event reducer transitions, tool-call settle, context after terminal); `chatVoiceCoordinator.test.ts` covers `stores/chatVoiceCoordinator.ts` (guard skip/restore/stray-mic/shutdown decisions). No DOM/React environment and no Vitest in `package.json`/lock yet; Vitest and component tests are **planned**. Pure modules still ready for unit tests: `statsFormat.ts`, `statsSeries.ts`, `statsTheme.ts`, `journalParse.ts`, `journalFormat.ts`, `journalRows.ts`, `journalVirtual.ts`, `journalBounds.ts`, `markdownStream.ts` (`markdownUrlTransform`, `languageFromClassName`, `closeOpenFence`), `lib/openExternal.ts` (`isSafeHref`) and `useThrottledValue.ts`. When added — pure logic only: store selectors/reducers, `lib/` utilities, event parsing. No component or browser e2e tests in the MVP — see [testing.md](testing.md).
- The table-driven Go test conventions (multi-case tables; single-scenario tests may be plain `Test*`; testify; testcontainers planned) apply to Go; we do not bloat frontend tests.
- CI builds, lints and tests the pure modules of the frontend in the single Windows CGO-only job `windows-cgo` (`npm ci`, `npm run build`, `npm run lint`, `npm test` on Node 26, after generated bindings and alongside Go build/test/lint). `npm run typecheck` exists in `frontend/package.json` but is not run separately in CI (`npm run build` runs `tsc`).

```bash
npm run typecheck   # tsc --noEmit
npm run lint        # eslint .
npm run lint:fix    # eslint . --fix
npm run build       # tsc && vite build --mode production
npm run test        # node --test tests/ (pure modules; runs in CI)
# Vitest/browser runner — planned (not installed)
```

## Security and UX basics

- Secrets (API keys) are not stored in the frontend: neither in localStorage nor in the bundle. The UI knows only the presence and source (env/`.env`/keyring/none) and whether the keyring is available; values are write-only (`SetSecret`) and go through Go to the OS keyring (env/`.env` remain fallback/override: `process env > keyring > .env`). Keys are entered per profile under the read-only derived key name (`LILY_<TYPE>_<ID>`, e.g. the `llm/openai-main` profile uses `LILY_LLM_OPENAI_MAIN`); old generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) are not used or migrated; deleting a profile clears its derived keyring entry in Go; keyring availability comes from the snapshot-level probe (`ProfilesSnapshot.keyringAvailable`) which is authoritative in `resolveSecretStatus` — see [product-decisions.md](../product-decisions.md), [libraries.md](libraries.md), [ADR-0009](../decisions/0009-profiles-and-secrets.md).
- No direct network calls to providers from the browser: all I/O goes through bindings/events.
- Errors of bound methods and `failed` events are shown to the user (toast/inline), without unhandled promises; cancellation is an explicit action, not a timeout.
- We do not introduce i18n yet: UI copy is English; Russian localization is future i18n.
- Accessibility baseline: keyboard navigation, visible focus, `aria` states for the voice indicator and send statuses.

## Future

- Wake-word, streaming STT, TTS voice picker (free-text `ttsVoice` in the MVP; list when a provider exposes voices); i18n; Discord UI (`IntegrationService`, `features/integrations`); OpenCode as a future app tool/subagent with its own separate dialogue window (claudian-like; not an in-chat screen); Vitest/component frontend tests; Journal extras not in the MVP (regex search, structured attribute filters, log export/clear); moving to TypeScript 7 (native compiler) after checking the toolchain.

## Links

- [project-structure.md](../architecture/project-structure.md) — `frontend/`, bindings, build entry points
- [audio-pipeline.md](../architecture/audio-pipeline.md) — voice loop and session states
- [ports.md](../architecture/ports.md) — `ReplyStream` contracts, voice ports and API, settings
- [ADR-0005](../decisions/0005-cgo-audio-build.md) — cgo boundary, per-session VAD, provisioning, CI
- [ui-ux.md](../design/ui-ux.md) — UI/UX design: principles, screens (chat, settings), states, interaction patterns, startup error screen
- [ADR-0006](../decisions/0006-app-tools.md), [ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md), [ADR-0013](../decisions/0013-echo-cancellation.md) — app tools, barge-in mechanics, playback/spool, echo cancellation
- [ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md), [ADR-0018](../decisions/0018-tts-phrase-limit.md), [ADR-0019](../decisions/0019-echo-dominance-gate.md), [ADR-0020](../decisions/0020-per-message-statistics.md), [ADR-0022](../decisions/0022-lively-chat-rendering.md) — Journal window/logging, TTS phrase limit, echo-dominance gate, per-message statistics, lively chat rendering
