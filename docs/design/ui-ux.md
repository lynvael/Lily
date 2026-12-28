# UI/UX Design

Status: Current
Scope: shared Lily UX — principles, shell, navigation, theme, visual language, typography, motion,
accessibility baseline, error placement and wording, startup error screen, cross-screen states, shared
limitations and owner questions (none open). Screen behaviour: [chat.md](chat.md), [settings.md](settings.md),
[voice.md](voice.md), [statistics.md](statistics.md), [journal.md](journal.md).

## UX principles

- **Calm minimalism**: two screens plus the separate Journal window; no dashboards; one accent colour
  (purple `primary`), neutral greys, thin scrollbars.
- **Answer-first**: chat is the landing screen; thread and composer dominate; settings are one click away.
- **One attention stream**: one active generation per conversation; while streaming the composer is
  disabled and "Stop" is the only secondary action. Planned (items 42, 59, not implemented): the
  next message can be composed and queued in a per-conversation queue while a reply streams; the
  queue strip display and behavior are decided, implementation and architecture review are pending
  ([message-queue](../features/message-queue.md)).
- **Predictability**: replies stream from backend events and end on `reply.done`/`reply.failed`/
  `reply.cancelled`; settings auto-save 300 ms after the last edit (no Save button) and re-sync from
  `GetSettings()` without overwriting edits made meanwhile; voice state only from `voice.state`, no UI
  timers.
- **Minimum of modals**: no dialogs or overlays; errors and statuses appear inline next to the
  action that caused them. Accepted exceptions, both implemented: a confirmation dialog before
  deleting a conversation (item 41, Radix alert dialog with `Cancel` focused, Esc dismiss and focus
  returned to the delete button) and a controlled Radix dialog in the main window for editing an
  engine profile (item 46; outside dismissal prevented, focus trapped and restored to the trigger,
  pending save/key mutations block dismissal and duplicate submits). Adding a profile stays inline.
- **English UI now; Russian accepted for future i18n** (item 47,
  [localization](../features/localization.md)): UI copy is English until i18n is built; Russian
  localization is planned, not implemented; strings quoted verbatim.
- **No imposed persona** (item 37): Lily's character is defined by the user's prompt; the UI imposes
  no personality of its own.
- **Backend owns truth and secrets**: the frontend sees only profile metadata (no API keys), makes no
  provider network calls, shows errors returned by Go.
- **Implemented vs planned**: statements are implemented in the MVP unless marked planned/future.

## Application shell and navigation

- **Single window, no router**: `sidebar + main` layout; screen switching is instant state
  (`uiStore.screen`, default `"chat"`: `ChatScreen` when `"chat"`, else `SettingsScreen`), no URL.
- **Sidebar** (`AppSidebar`): logo (`/lily.svg`) + "Lily", theme toggle, nav (`aria-label="Main
  navigation"`) with "Chat" and "Settings" (`aria-current="page"`). Below a divider, a `Journal` button
  (`aria-label="Open journal window"`, title "Journal — open log viewer (Ctrl+Shift+L)") opens the
  Journal window; failure shows inline `Could not open the journal window: …` (`role="alert"`).
  `Ctrl+Shift+L` opens it from anywhere in the main window. Chat renders the conversation list below the
  nav.
- **Theme**: `uiStore.theme` (`"dark" | "light"`) in `localStorage` `lily.theme`; anything except `"light"`
  is dark. `.dark` is set on `<html>` inline in `index.html` before mount (no flash); the Sun/Moon toggle
  sits only in the sidebar header (`aria-label` "Switch to light theme"/"Switch to dark theme"). The
  Journal follows the same theme without a toggle.
- **Window**: 1200×800, title "Lily" (`internal/bootstrap/app.go`); no minimum size, no responsive layout
  (fixed `w-72` sidebar); only local `sm:` utilities collapse two-column settings grids and some flex rows.
- **Entry flow**: `main.tsx` awaits `initBackend()` before rendering `App` (failure → startup error
  screen). On mount `App` loads conversations, settings, voice status and the profiles snapshot;
  reply and voice events (`useReplyEvents()`, `useVoiceEvents()` for `voice.state`,
  `voice.transcript`, `voice.interruption`) are subscribed at `App` level so generation survives
  opening settings; `voice.micLevel` is subscribed only by the small meter components (the Chat
  dashed meter, the Settings panel meter and the Audio-tab meter, through the shared ref-counted
  `useVoiceMicLevelEvents`), not at `App` level. `App` hosts chat, the main-window `VoicePanel`
  (passed to Chat as inline composer `voiceControl` and to Settings as `bottomPanel`), the
  optional statistics panel and the separate Journal window.

## Startup error screen

- A failed `initBackend()` before React mounts replaces the app with a full-screen `Lily cannot start`
  heading and an `ErrorNotice` (`startup`: explanation "Lily could not start." + action, native
  `Details` with the bounded original diagnostic, and no `Retry` button; restarting the application is
  the action in the copy).
- Typical cause: production build without generated bindings — the diagnostic carries the `wails3
  generate bindings` hint. Production never falls back to the browser mock.

## Shared visual language

- **Tokens** (`frontend/src/styles/globals.css`, Tailwind v4 CSS-first): OKLCH palette, light in `:root`,
  dark overrides in `.dark` (`color-scheme: dark`); `primary` purple (light `oklch(0.51 0.24 293)`, dark
  `oklch(0.68 0.19 293)`), `destructive` red, neutrals hue 285, `--radius: 0.625rem` with derived
  `sm/md/lg/xl`.
- **Chart palette**: `--chart-1..6` (lavender, teal, amber, blue, rose, slate; light/dark values) mapped
  as `--color-chart-N`; kind mapping LLM 1, STT 2, TTS 3, Decision 4, Tools 5.
- **Solid status tokens**: `--warning`/`--warning-foreground`, `--destructive`/`--destructive-foreground`
  (light/dark OKLCH) drive Journal level chips ([journal.md](journal.md#row-anatomy-and-level-chips)).
- **Chrome**: thin scrollbars (thumb `--border`); icons `lucide-react`; shadcn/ui primitives in
  `frontend/src/components/ui`; copied MIT shadcn Charts `chart.tsx` wraps Recharts (`recharts@^3.11.3`,
  MIT) only in the lazy statistics chunk, animations off.

## Typography

- **Sans**: bundled **Onest Variable** (`@fontsource-variable/onest` woff2, wght 100–900, SIL OFL 1.1,
  license `frontend/LICENSE-fonts.md`), then `ui-sans-serif`, `system-ui`, `-apple-system`, `Segoe UI`,
  fallbacks, emoji. **Mono**: `ui-monospace`, `Cascadia Mono`, Consolas, `Liberation Mono` (code, JSON,
  message ids).
- Body `antialiased`; `text-sm` body, `text-xs` captions/hints, `text-base`/`text-xl` headers; numbers
  `tabular-nums`.

## Motion

CSS only, no animation library; tokens in `@theme`:

| Token | Value and use |
|---|---|
| `--ease-soft` | `cubic-bezier(0.22, 1, 0.36, 1)` softening curve |
| `--animate-message-in` | 180 ms opacity 0→1, translateY 6 px→0 — new chat bubbles |
| `--animate-collapsible-down`/`-up` | 200 ms height ↔ 0 plus opacity — `Collapsible` content |
| `--animate-panel-in` | 200 ms opacity, translateX 8 px→0 — statistics panel body |
| `--animate-fade-in` | 120 ms — new conversation rows, tool status change |

- Enter animations only for appended bubbles after history settles (never history load or switch), new
  conversation rows, panel body on open; width never animated. Press scales Send/Mic to 95%, chevrons
  rotate 150 ms; streaming dots `pulse-dot` (opacity 0.25→1, −2 px, 1.2 s, 0.2 s stagger).
- `prefers-reduced-motion: reduce` zeroes all durations, stops streaming dots and smooth scroll, freezes
  spinners; `motion-safe:` gates enter animations, `motion-reduce:` overrides press scaling and chevrons.

## Accessibility baseline

- **Focus**: visible `focus-visible` ring (`ring-2 ring-ring` on custom buttons, 3 px `ring-ring/50` in
  shadcn Button); hover-revealed actions stay keyboard-reachable (`focus-within`/`focus-visible`).
- **Semantics**: `aria-current` on nav and active conversation; `aria-label` on icon buttons;
  `aria-hidden` decorative icons; `role="log"` thread; `role="status" aria-live="polite"` for streaming,
  the voice status region, copy feedback, settings status and background-generation
  announcements; `role="alert"` for the error banner, voice errors and the inline profile-switch
  validation conflict; the voice level meters are `aria-hidden` and non-interactive;
  `aria-invalid`/`aria-describedby` invalid fields and the profile-switch submit hint;
  `aria-pressed` toggles (the Settings mic toggle; the Chat mic is an action pill without
  `aria-pressed`); the global LLM profile selector is a labelled combobox; `aria-expanded`/
  `aria-controls` for the statistics panel toggles.
- **Dialogs**: the delete confirmation is a Radix alert dialog: `Cancel` takes focus on open, Esc
  dismisses, focus returns to the delete button, and the confirm action keeps the row's in-flight
  state with focus moved to the nearest row or `New` after deletion. The engine-profile edit dialog is
  a Radix dialog in the main window: focus is contained while open, Esc/Cancel/Close close only when
  no save or key operation is pending, outside interaction is prevented, and focus returns to the Edit
  trigger (or `Add profile`).
- **Never colour-only**: statuses pair an icon with an sr-only word; unknown values show `—` or a muted
  "not reported" stub, never `0`.
- **Keyboard**: native focus order; Enter sends, Shift+Enter newline; Journal keys in
  [journal.md](journal.md). **Contrast**: OKLCH tokens; [chat.md](chat.md#markdown-replies),
  [journal.md](journal.md#row-anatomy-and-level-chips), [statistics.md](statistics.md#accessibility).
- **Known gaps**: no shortcuts beyond `Ctrl+Shift+L` (no Esc to stop), no focus management on screen
  switch, no skip link; conversation rows use `aria-current="true"`; typing dots not announced as status.

## Errors and feedback

- **Placement**: one error, one primary place, inline next to the action; no toasts or modal error
  dialogs. Chat failures not tied to a message (conversation list/create/rename/delete/send/cancel
  rejects, `reply.failed` without `messageId`) → `chatStore.error` (`UiFailure`) → `ErrorBanner`
  ([chat.md](chat.md)). An error of a specific reply lives under that message (`ErrorNotice`
  `reply.generate` with no duplicate banner), with session-only diagnostics keyed by message id; no
  fake `Retry` until item 43's real retry ships ([chat.md](chat.md#message-thread)). Retained send
  failures show in the composer notice, not the banner; active send rejections show in the banner.
  Settings load failure takes the screen with `Retry`, save/reload failure → sticky footer
  `ErrorNotice` with `Retry`/`Dismiss`, field validation inline ([settings.md](settings.md)).
  Profile list load/reload (`profiles.load`) has a reload-only `Retry` (also locally inside the edit
  dialog after a save reload failure, never resubmitting the save); profile save (`profiles.save`)
  and delete/in-use (`profiles.delete`) show `Details` and no `Retry` button because the existing
  Save/Create or Delete action remains; secret set/clear failures are local `ErrorNotice`s whose
  `Retry` appears only while the input/key still allows a meaningful repeat; client/field
  validation stays inline. Voice errors render as full-width `ErrorNotice`s below the voice
  controls (below the composer control row in Chat; below the Settings panel body):
  `voice.runtime` is dismissible with no `Retry`, a failed status request (`voice.status`) is the
  only voice error with `Retry`, and a failed stop-playback call uses `voice.stopPlayback`
  ("Could not stop Lily's speech." / "Try again from the voice controls.", dismiss only); the mic
  control shows only availability/reason titles, never raw error text, and messages are not
  announced twice ([voice.md](voice.md)). The composer global LLM profile selector shows a failed
  switch inline as a `settings.save` `ErrorNotice` with `Retry`/`Dismiss` and a target-profile Max
  tokens conflict as an inline dismiss-only `role="alert"` ([chat.md](chat.md#composer),
  [frontend-state.md](../standards/frontend-state.md#settings-draft-and-autosave)).
  Audio-tab, statistics-panel (summary and Messages block independently), Journal-viewer errors
  and the profile edit dialog's reload-after-save error stay local. Backend init failure shows the
  startup screen.
- **Wording policy (item 61, implemented)**: the shared `UiFailure` closed operation set maps each
  failure to an English explanation and action pair (`lib/uiFailure.ts`); unknown/foreign operations
  fall back to generic wording. The explanation says what failed and what the user can do from the
  operation, never guessed from provider text; unknown causes get honest generic wording. An optional
  diagnostic is only the original error message string (no objects, stacks, causes or metadata),
  capped at 2048 Unicode code points with a truncation marker. `ErrorNotice`
  (`components/common/ErrorNotice.tsx`) renders the explanation + action, then a native `<details>`
  "Details" containing a plain `<pre>` only when a real diagnostic exists — no Markdown, HTML,
  active links or translation of provider text. `Retry`, `Retrying…` and `Dismiss` are caller-owned
  props; `Retry` appears only where it repeats the specific failed operation (history/list loads,
  settings refresh or failed fields, profile list load/reload (`profiles.load`), secret set/clear
  only while the input/key still allows repetition, audio devices/monitor/volume, statistics
  summary/messages, voice status, Journal init/read/level/location; for generation the accepted
  message retry without re-adding the user message, deferred to item 43). No `Retry` when the fix is
  an action (bad key, missing profile, validation error), for profile save/delete (the Save/Create
  and Delete actions remain), or for mutations/send/cancel/voice runtime/voice stop-playback/startup.
  `Dismiss`
  hides only that notice and never implies success. `ErrorNotice` defaults to `role="alert"` and
  passes `role="none"` when an ancestor is already a live region, so one error is not announced
  twice. `Stop` is a status, not an error. Explanation strings are English now and prepared for
  future translation; provider diagnostic text stays untranslated
  ([localization](../features/localization.md)). Exception: Journal log records stay technical and
  verbatim; only the Journal viewer's own errors follow this policy.
- **No secrets reach the UI**: DTOs carry only profile metadata and derived secret status (`hasSecret`,
  `secretSource`, `keyringStored`, `keyringAvailable`), snapshot-level `ProfilesSnapshot.keyringAvailable`
  and static `EngineDescriptor.capabilities` (incl. `soundTags`). Keys are write-only (`SetSecret`) in the
  OS keyring (env/`.env` fallback) on the Go side, never in UI or logs.
- **Cancellation is explicit**: only "Stop" triggers it (no timeout auto-cancel), only while streaming in
  the active conversation.

## Cross-screen states

State tables live in the five sibling design documents. Shared states:

| Area | State | UI |
|---|---|---|
| Sidebar | loading, empty list | "Loading…" / "No conversations yet — create the first one." |
| Sidebar | list error | chat `ErrorBanner` (visible on the chat screen only) |
| Sidebar / Settings nav | background generation in another conversation (item 60) | non-active row: static incomplete-ring icon in the accent color, tooltip `Generating reply`, accessible description; in Settings the same single indicator on the `Chat` nav item; polite state-change announcement without navigation spam |
| Errors | wording policy (item 61) | `UiFailure` English explanation + action, native `Details` with bounded original diagnostic only when real, `Retry` only for retryable read/operation, caller `Dismiss`, no duplicate live announcement; one primary place per error |
| Startup | backend init failure | full-screen `Lily cannot start` heading + `ErrorNotice` (`startup`, explanation + `Details`, no `Retry`; bindings hint) |

## Voice panel (implemented)

Owner decisions items 48–50, 54 and 58 (2026-12-27), amended for Chat placement by item 63
(2026-12-28); implemented 2026-12-28. Details, states and copy: [voice.md](voice.md#voice-panel).

- **One voice surface owned by the main window** — not by `ChatScreen` or `SettingsScreen`; `App`
  mounts one `VoicePanel` and passes it to both screens. The chat header carries no voice elements.
- **Chat**: the Chat branch renders inline in the composer control row below the input card, left
  of `ContextIndicator` and the global LLM profile selector; there is no separate voice panel above
  the composer. Idle permitted mic off is a pill `Dictate` action (`Mic` icon, accessible name
  `Dictate — turn microphone on`); confirmed mic on is a destructive `Stop` pill (accessible name
  `Stop — turn microphone off`, no `aria-pressed`) with a destructive dot and dashed
  `VoiceDashedLevelMeter`; connecting/cancelling are neutral loader pills, stopping keeps the
  disabled destructive `Stop` pill with `Stopping…`. The single status region shows the cycle
  label, the interruption outcome as a secondary line only when it happened, and `Stop playback`
  only while `playbackMessageId` is set. Narrow widths wrap without overflow; there is no separate
  compact mode.
- **Settings**: the same panel is passed as `bottomPanel`, placed above the save footer outside
  the scrolling content and also rendered in the loading and `settings.load` error branches. It is
  visible only while a voice session is active, connecting, or needs attention; hidden when the
  mic is off and no session is active. Settings keeps the `Mic on`/`Mic off` toggle with
  `aria-pressed`, solid-bar meter, existing compact/wrap rules, and cannot enable new capture;
  enabling capture for a conversation stays available only in Chat. Journal gets no voice controls.
- **Profile-switch gating**: while a global LLM profile switch is pending, Chat blocks new text
  submission and starting a new mic capture (with the visible `Applying profile…` hint/reason);
  active capture/Stop, `Stop playback`, Settings actions and already-running turns stay usable.
- **Panel errors**: full-width `ErrorNotice`s below the voice controls (`role="alert"`,
  explanation visible immediately, `Details` only for a real bounded diagnostic, no toasts or
  modals): `voice.status` with `Retry`, `voice.runtime` dismiss only, `voice.stopPlayback` dismiss
  only ("Could not stop Lily's speech." / "Try again from the voice controls."), no duplicate live
  announcements. Audio-tab monitor errors stay in Audio.
- **Settings → Voice** has the `Voice controls` card with two independent persistent switches,
  `Microphone` and `Lily's voice`, both enabled by default; both off gives a plain text UI, and
  user disable is distinguished from technical unavailability.
- **Global LLM profile quick selector** (item 63, implemented): a Radix `Select` in the composer
  control row (`aria-label="LLM profile"`, LLM profiles only) updates the global default LLM profile
  through the existing `UpdateDefaultModel` path, optimistically shows the pending target, blocks
  invalid Max tokens conflicts inline, and surfaces failed switches as `settings.save` notices;
  semantics in [chat.md](chat.md#composer) and
  [frontend-state.md](../standards/frontend-state.md#settings-draft-and-autosave).

## Planned surfaces

- **OpenCode**: future app tool/subagent with its own dialogue in a **separate window** (like claudian
  for Obsidian), not an in-chat panel or `IntegrationService` screen; permissions not auto-approved; UI
  not fixed — [opencode.md](../integrations/opencode.md).
- **Discord**: planned bot (text + voice; server/headless host dropped 2026-12-24); via
  `IntegrationService`; UI unspecified — [discord.md](../integrations/discord.md).
- **Vision (VLLM)**: future screen/webcam input; not MVP; UI undesigned — [vision.md](../features/vision.md).

## Known limitations and UX backlog

Accepted owner decisions (2026-12-27, items 37–62 in
[product-decisions.md](../product-decisions.md); item 63 added 2026-12-28): items 40, 41, 43 (Copy),
44, 45 (Advanced settings group), 46 (profile edit dialog), 48–50, 54, 56–58, 60, 61 (shared error
wording; per-message `Retry` deferred to item 43) and 63 (Chat composer redesign and global LLM
profile quick selector) are implemented; the limitations below are the accepted items that are
not implemented yet.

- **No message undo/redo**: deleting a conversation now asks for confirmation (item 41) but cannot
  be undone, and deleting during a stream calls no cancel from the UI (mock cancels internally;
  real behavior depends on Go). Message-level undo/redo is a future feature, feature doc only (43,
  [message-undo-redo](../features/message-undo-redo.md)).
- **No retry or edit for messages**: per-message Copy exists (item 43, implemented); a failed reply
  shows its own notice under the bubble (item 61, explanation + `Details`) without a `Retry` button
  until the real message `Retry` ships with item 43; Edit is also still planned, so "try again" still
  leaves the user retyping.
- **No conversation auto-titles**: manual rename is implemented (item 56); new conversations keep
  "New conversation" until the future small-model setting ships, whose selector and title policy
  are decided (items 51, 62, [small-model](../features/small-model.md)).
- **No onboarding without an LLM profile**: only the hint "open Engine profiles"; sending fails in the
  banner. A setup wizard is deferred future work (item 53), not planned now.
- **No compose/queue while streaming**: the composer is disabled during a stream; a per-conversation
  queue is accepted, feature doc only, with display and behavior decided (items 42, 59,
  [message-queue](../features/message-queue.md)), architecture review pending.
- **Voice panel implemented**: the main-window voice surface — inline Chat composer voice control
  (`Dictate`/`Stop` action pill, destructive dot and dashed level meter, connecting/cancelling
  states, status region and `Stop playback`), the Settings `bottomPanel` (`Mic on`/`Mic off`
  toggle, solid meter), and the `Microphone`/`Lily's voice` controls and level meters — is
  implemented (items 48–50, 54, 58, amended by item 63 for Chat placement; the chat-header
  `VoiceIndicator` and old composer `MicButton` are gone). The global LLM profile selector lives in
  the composer control row (item 63, implemented). Interruption controls stay in Settings →
  Advanced (item 45, implemented); default barge-in on remains gated on item 55 P6 verification.
- **English-only UI**: Russian localization is accepted, feature doc only (item 47,
  [localization](../features/localization.md)).
- **Background stream not shown live**: the sidebar and Settings `Chat` nav show the static
  background-generation marker (item 60, implemented), but settings or another conversation still
  drop the live thread view; returning mid-stream picks it up on the next delta.
- **Error banner only on chat**: sidebar load/delete errors appear there, not from settings. Per-reply
  errors now live under the message; chat banner `Retry` is limited to conversation-list and history
  loads (item 61).
- **Theme control** only in the sidebar header; no theme setting, no "system" option.
- **No responsive/min-size work**: fixed `w-72` sidebar, 1200×800 window, no minimum size; narrow layouts
  undesigned (params grid collapses at `sm`, sidebar does not).
- **Item 61 residual**: per-message reply `Retry` awaits item 43; all other error surfaces named in
  [Errors and feedback](#errors-and-feedback), including Engine profiles list, save, delete and
  secret operations, use the shared `ErrorNotice` policy.
- **Mock mode** (`VITE_BACKEND=mock` or dev server without bindings): in-memory mock, no demo indicator,
  not persisted; failure flags simulate chat, voice, settings, statistics, Journal and startup errors
  (documented in [chat.md](chat.md#browser-mock-mode), [statistics.md](statistics.md),
  [journal.md](journal.md), [frontend.md](../standards/frontend.md)); production shows the startup
  error screen. Frontend tests: `node:test` for pure modules only; component/Vitest planned
  ([frontend.md](../standards/frontend.md)).

## Open questions for the owner

None. The four remaining UI/UX questions from the 2026-12-27 second round are resolved by Luno's
decisions (2026-12-27):

- **Next-message queue display** — item 59 ([message-queue](../features/message-queue.md)).
- **Background generation marker** — item 60 (implemented).
- **Error wording** — item 61 ([Errors and feedback](#errors-and-feedback)).
- **Small-model setting details** — item 62
  ([small-model](../features/small-model.md#open-questions-owner)).

## Verification and pending gates

- Implemented UX facts come from `frontend/src/**` and `internal/bootstrap/app.go`; UI rules are verified
  by review and pure-module tests (`uiFailure`, `bannerError`, `replyFailures`, `defaultModelGroup`,
  `settingsValidation`, `profileDialog`, `settingsSave`, `voiceLifecycle`, `voicePanelMode`,
  `llmProfileSelector`, `profileSwitch` and the other modules named above). Component/Vitest tests
  are pending for every design surface ([testing.md](../standards/testing.md)).
- Pending hardware verification: progressive Sparse→Speex hybrid AEC runs in normal Lily with no
  flag, and `bargeIn` defaults on for fresh/missing settings with explicit saved `false` honored
  (item 64; [voice.md](voice.md); [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)).
  P3/P6 owner-hardware verification remains pending before hardware acceptance and `EchoGateEnforce`
  stays rejected; no automatic microphone opening. The echo-dominance gate
  ([ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md)) is Shadow-only developer
  instrumentation with no user-visible effect (off by default, never mutes); hybrid evidence is
  unsupported/zero.

## References

- [product-decisions.md](../product-decisions.md) — owner decisions (voice UX 10–13, AEC 23–24, settings
  IA and sound tags 25–28, Journal 33, UI/UX audit 37–63);
  [message-queue](../features/message-queue.md), [message-undo-redo](../features/message-undo-redo.md),
  [localization](../features/localization.md), [small-model](../features/small-model.md)
- [frontend.md](../standards/frontend.md) — stack, structure, Wails contract, stores, checks
- [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)
- [overview.md](../architecture/overview.md); [audio-pipeline.md](../architecture/audio-pipeline.md);
  [docs/decisions/](../decisions/)
