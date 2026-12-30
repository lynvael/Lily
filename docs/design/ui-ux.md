# UI/UX Design

Status: Current
Scope: shared Lily UX — principles, shell, theme, visual language, typography, motion, accessibility
baseline, error placement and wording, startup error screen, cross-screen states, shared limitations and
owner questions (none open). Screen behaviour: [chat.md](chat.md), [settings.md](settings.md),
[voice.md](voice.md), [statistics.md](statistics.md), [journal.md](journal.md); event and state
synchronization: [frontend-state.md](../standards/frontend-state.md).

## UX principles

- **Calm minimalism**: two screens plus the Journal window; no dashboards; one accent colour (purple
  `primary`), neutral greys, thin scrollbars.
- **Answer-first**: chat is the landing screen; thread and composer dominate; settings are one click away.
- **One attention stream**: one active generation per conversation; while streaming the composer is
  disabled and "Stop" is the only secondary action. Planned (items 42, 59, not implemented): the next
  message can be composed and queued per conversation; display and behavior are decided,
  implementation and architecture review pending ([message-queue](../features/message-queue.md)).
- **Predictability**: replies stream from backend events and end on `reply.done`/`reply.failed`/
  `reply.cancelled`; settings auto-save 300 ms after the last edit (no Save button) and re-sync without
  overwriting edits made meanwhile; voice state comes only from `voice.state`, with no UI timers.
- **Minimum of modals**: no dialogs or overlays; errors and statuses appear inline next to the action
  that caused them. Two accepted exceptions are implemented: conversation-delete confirmation (item 41)
  and the engine-profile edit dialog (item 46); adding a profile stays inline
  ([chat.md](chat.md#conversation-list), [settings.md](settings.md#engine-profiles-tab)).
- **English UI now; Russian accepted for future i18n** (item 47,
  [localization](../features/localization.md)): copy is English until i18n is built; strings are
  quoted verbatim. **No imposed persona** (item 37): Lily's character is defined by the user's prompt;
  the UI adds no personality.
- **Backend owns truth and secrets**: the frontend sees only profile metadata (no API keys), makes no
  provider network calls, and shows errors returned by Go.
- **Implemented vs planned**: statements are implemented in the MVP unless marked planned/future.

## Application shell and navigation

- **Single window, no router**: `sidebar + main` layout; instant screen state `uiStore.screen`
  (default `"chat"`, otherwise `SettingsScreen`), no URL.
- **Sidebar**: logo + "Lily", theme toggle, nav (`aria-label="Main navigation"`) with "Chat" and
  "Settings" (`aria-current="page"`); below a divider the `Journal` button
  (`aria-label="Open journal window"`, title "Journal — open log viewer (Ctrl+Shift+L)") opens the
  Journal window, and failure shows inline `Could not open the journal window: …` (`role="alert"`).
  `Ctrl+Shift+L` opens it from anywhere in the main window. Chat renders the conversation list below
  the nav.
- **Theme**: `lily.theme` in `localStorage` (`"dark" | "light"`); anything except `"light"` is dark.
  `.dark` is set on `<html>` inline before mount (no flash); the Sun/Moon toggle sits only in the
  sidebar header (`aria-label` "Switch to light theme"/"Switch to dark theme"). The Journal follows
  the same theme without a toggle.
- **Window**: 1200×800, title "Lily"; no minimum size or responsive layout (fixed `w-72` sidebar);
  only local `sm:` utilities collapse two-column settings grids and some flex rows.
- **Entry flow**: `initBackend()` is awaited before rendering `App` (failure → startup error screen).
  `App` loads conversations, settings, voice status and profiles, and subscribes reply and voice events
  so generation survives opening settings; `voice.micLevel` is subscribed only by the small meters.
  `App` hosts chat, the `VoicePanel`, the optional statistics panel and the Journal window
  ([frontend-state.md](../standards/frontend-state.md#wails-event-synchronization)).

## Startup error screen

- A failed `initBackend()` before React mounts replaces the app with a full-screen `Lily cannot start`
  heading and an `ErrorNotice` (`startup`: "Lily could not start." + action, native `Details` with
  the bounded original diagnostic, no `Retry`; restarting is the action).
- Typical cause: production build without generated bindings — the diagnostic carries the `wails3
  generate bindings` hint. Production never falls back to the browser mock.

## Shared visual language

- **Tokens** (Tailwind v4 CSS-first, OKLCH; light in `:root`, dark overrides in `.dark` with
  `color-scheme: dark`): `primary` purple (light `oklch(0.51 0.24 293)`, dark
  `oklch(0.68 0.19 293)`), `destructive` red, neutrals hue 285, `--radius: 0.625rem` with derived
  `sm/md/lg/xl`.
- **Chart palette**: `--chart-1..6` (lavender, teal, amber, blue, rose, slate; light/dark values) mapped
  as `--color-chart-N`; kind mapping LLM 1, STT 2, TTS 3, Decision 4, Tools 5.
- **Solid status tokens**: `--warning`/`--warning-foreground`, `--destructive`/`--destructive-foreground`
  (light/dark OKLCH) drive Journal level chips
  ([journal.md](journal.md#row-anatomy-and-level-chips)).
- **Chrome**: thin scrollbars (thumb `--border`); `lucide-react` icons; shadcn/ui primitives; copied
  MIT shadcn Charts wraps Recharts only in the lazy statistics chunk, animations off
  ([frontend.md](../standards/frontend.md#stack)).

## Typography

- **Sans**: bundled **Onest Variable** woff2 (wght 100–900, SIL OFL 1.1, license
  `frontend/LICENSE-fonts.md`), then `ui-sans-serif`, `system-ui`, `-apple-system`, `Segoe UI`,
  fallbacks, emoji. **Mono**: `ui-monospace`, `Cascadia Mono`, Consolas, `Liberation Mono` (code, JSON,
  message ids). Body `antialiased`; `text-sm` body, `text-xs` captions/hints, `text-base`/`text-xl`
  headers; numbers `tabular-nums`.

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
- **Semantics**: `aria-label` on icon buttons; `aria-hidden` on decorative icons and voice meters
  (non-interactive); `role="log"` thread; `role="status" aria-live="polite"` for streaming, voice
  status, copy feedback, settings status and background-generation announcements; `role="alert"` for
  errors and the profile-switch validation conflict; `aria-pressed` toggles (the Settings mic toggle;
  the Chat mic is an action pill without it); labelled combobox profile selector;
  `aria-expanded`/`aria-controls` panel toggles; `aria-invalid`/`aria-describedby` invalid fields.
- **Dialogs**: focus is contained while open, restored to the trigger on close, and pending operations
  block dismissal and duplicate submits ([chat.md](chat.md#conversation-list),
  [settings.md](settings.md#engine-profiles-tab)).
- **Never colour-only**: statuses pair an icon with an sr-only word; unknown values show `—` or a muted
  "not reported" stub, never `0`.
- **Keyboard**: native focus order; Enter sends, Shift+Enter newline; Journal keys in
  [journal.md](journal.md#keyboard). **Contrast**: OKLCH tokens; [chat.md](chat.md#markdown-replies),
  [journal.md](journal.md#row-anatomy-and-level-chips), [statistics.md](statistics.md#accessibility).
- **Known gaps**: no shortcuts beyond `Ctrl+Shift+L` (no Esc to stop), no focus management on screen
  switch, no skip link; conversation rows use `aria-current="true"`; typing dots are not announced.

## Errors and feedback

- **Placement**: one error, one primary place, inline next to the action; no toasts or modal error
  dialogs. Each screen owns placements and copy: [chat.md](chat.md#layout-and-header),
  [settings.md](settings.md#layout-and-tabs), [voice.md](voice.md#errors),
  [statistics.md](statistics.md#data-lifecycle), [journal.md](journal.md#states). Backend init
  failure shows the startup screen.
- **Wording policy (item 61, implemented)**: the shared closed `UiFailure` operation set maps each
  failure to an English explanation and action pair; unknown/foreign operations fall back to generic
  wording. The explanation says what failed and what the user can do, never guessed from provider
  text. An optional diagnostic is only the original error message string (no objects, stacks, causes or
  metadata), capped at 2048 Unicode code points with a truncation marker. `ErrorNotice` renders the
  explanation + action, then a native `<details>` "Details" with a plain `<pre>` only when a real
  diagnostic exists — no Markdown, HTML, active links or translation of provider text. `Retry`,
  `Retrying…` and `Dismiss` are caller-owned props; `Retry` appears only where it repeats the specific
  failed operation: history/list loads, settings refresh or failed fields, `profiles.load`, secret
  set/clear while still meaningful, audio devices/monitor/volume, statistics summary/messages, voice
  status, and Journal init/read/level/location. There is no `Retry` when the fix is an action (bad
  key, missing profile, validation error), for profile save/delete (Save/Create and Delete remain), or
  for mutations/send/cancel/voice runtime/voice stop-playback/startup. Generation retry without
  re-adding the user message is deferred to item 43. `Dismiss` hides only that notice and never
  implies success. `ErrorNotice` defaults to `role="alert"` and uses `role="none"` inside an ancestor
  live region so one error is not announced twice. `Stop` is a status, not an error. Explanation strings
  are English now and prepared for future translation; provider diagnostic text stays untranslated
  ([localization](../features/localization.md)). Exception: Journal log records stay technical and
  verbatim; only the Journal viewer's own errors follow this policy.
- **No secrets reach the UI**: DTOs carry only profile metadata and derived secret status, not key
  values. Keys are write-only (`SetSecret`) in the OS keyring (env/`.env` fallback), handled on the Go
  side, never in the UI or logs ([frontend.md](../standards/frontend.md#security-and-frontend-rules)).
- **Cancellation is explicit**: only "Stop" triggers it (no timeout auto-cancel), only while streaming
  in the active conversation.

## Cross-screen states

State tables live in the five sibling design documents. Shared states:

| Area | State | UI |
|---|---|---|
| Sidebar | loading, empty list | "Loading…" / "No conversations yet — create the first one." |
| Sidebar | list error | chat `ErrorBanner` (visible on the chat screen only) |
| Sidebar / Settings nav | background generation elsewhere (item 60) | static incomplete-ring icon in the accent colour with tooltip `Generating reply`; Settings shows it on `Chat`; polite announcement without navigation spam |
| Errors | wording policy (item 61) | `UiFailure` explanation + action, `Details` only for a real bounded diagnostic, `Retry` only for retryable operations, caller `Dismiss`, one primary place per error |
| Startup | backend init failure | full-screen `Lily cannot start` heading + `ErrorNotice` (`startup`, explanation + `Details`, no `Retry`; bindings hint) |

## Voice panel (implemented)

Owner decisions items 48–50, 54 and 58, amended for Chat placement by item 63; implemented. Layout,
states and copy are owned by [voice.md](voice.md#voice-panel) and
[settings.md](settings.md#voice-tab).

- **One voice surface owned by the main window**: `App` mounts one `VoicePanel` and passes it to both
  screens; the chat header carries no voice elements and Journal gets no voice controls.
- **Chat**: inline in the composer control row (left of `ContextIndicator` and the global profile
  selector), no separate panel above the composer. **Settings**: as `bottomPanel` above the save
  footer, visible only while a session is active, connecting or needs attention; keeps its `Mic on`/
  `Mic off` toggle and solid meter and cannot enable new capture.
- **Profile-switch gating**: while a global profile switch is pending, Chat blocks new text submission
  and starting new capture (`Applying profile…` reason); active capture/Stop, `Stop playback`, Settings
  actions and already-running turns stay usable.
- **Settings → Voice** has the `Microphone` and `Lily's voice` switches, both enabled by default; both
  off gives a plain text UI. **Global LLM profile quick selector** (item 63): a Radix `Select` in the
  composer control row updates the global LLM profile through `UpdateDefaultModel`; semantics in
  [chat.md](chat.md#composer) and
  [frontend-state.md](../standards/frontend-state.md#settings-draft-and-autosave).

## Planned surfaces

- **OpenCode**: future app tool/subagent with its own dialogue in a **separate window** (like claudian
  for Obsidian), not an in-chat panel or `IntegrationService` screen; permissions not auto-approved; UI
  not fixed — [opencode.md](../integrations/opencode.md).
- **Discord**: planned bot (text + voice; server/headless host dropped 2026-12-24); via
  `IntegrationService`; UI unspecified — [discord.md](../integrations/discord.md).
- **Vision (VLLM)**: future screen/webcam input; not MVP; UI undesigned — [vision.md](../features/vision.md).

## Known limitations and UX backlog

- **No message undo/redo**: delete confirmation (item 41) cannot be undone, and deleting during a
  stream calls no cancel from the UI; message-level undo/redo is future work, feature doc only (item
  43, [message-undo-redo](../features/message-undo-redo.md)).
- **No retry or edit for messages**: per-message Copy exists (item 43); a failed reply shows its own
  notice (item 61) without `Retry` until item 43; Edit is planned. All other error surfaces, including
  Engine profiles list, save, delete and secret operations, use the shared `ErrorNotice` policy.
- **No conversation auto-titles**: manual rename is implemented (item 56); new conversations keep
  "New conversation" until the small-model setting ships (items 51, 62,
  [small-model](../features/small-model.md)). **No onboarding without an LLM profile**: only the hint
  "open Engine profiles"; the setup wizard is deferred (item 53).
- **No compose/queue while streaming**: the composer is disabled during a stream; the
  per-conversation queue display and behavior are decided (items 42, 59,
  [message-queue](../features/message-queue.md)), architecture review pending.
- **Voice**: the main-window voice surface (items 48–50, 54, 58, Chat placement amended by item 63) and
  the composer global LLM profile selector (item 63) are implemented; interruption controls stay in
  Settings → Advanced (item 45). Default barge-in on is implemented via item 64 (item 55), honoring an
  explicit saved `false`, with P3/P6 hardware acceptance pending.
- **English-only UI** (item 47, [localization](../features/localization.md)). **Background stream not
  shown live**: the sidebar and Settings `Chat` nav show the static marker (item 60), but settings or
  another conversation drop the live thread view; returning picks it up on the next delta.
- **Error banner only on chat**: sidebar load/delete errors appear there, not from settings;
  per-reply errors live under the message; banner `Retry` is limited to list/history loads. **Theme
  control** only in the sidebar header (no theme setting or "system" option). **No responsive/min-size
  work**: fixed `w-72` sidebar, 1200×800 window, no minimum size.
- **Mock mode** (`VITE_BACKEND=mock` or dev server without bindings): in-memory mock, no demo
  indicator, not persisted; failure flags simulate chat, voice, settings, statistics, Journal and
  startup errors (scenarios in [chat.md](chat.md#browser-mock-mode),
  [statistics.md](statistics.md#browser-mock-parity), [journal.md](journal.md#browser-mock-flags) and
  [settings.md](settings.md); flags in
  [frontend.md](../standards/frontend.md#backend-selection-and-mock-parity)); production shows the
  startup error screen. Frontend tests: `node:test` for pure modules only; component/Vitest planned
  ([frontend.md](../standards/frontend.md#tests-and-checks)).

## Open questions for the owner

None. The four remaining UI/UX questions from the 2026-12-27 second round are resolved:

- **Next-message queue display** — item 59 ([message-queue](../features/message-queue.md)).
- **Background generation marker** — item 60 (implemented).
- **Error wording** — item 61 ([Errors and feedback](#errors-and-feedback)).
- **Small-model setting details** — item 62
  ([small-model](../features/small-model.md#open-questions-owner)).

## Verification and pending gates

- Implemented UX facts come from `frontend/src/**` and `internal/bootstrap/app.go`; UI rules are
  verified by review and pure-module tests under `frontend/tests/`
  ([frontend-state.md](../standards/frontend-state.md#verification-and-pending-gates)). Component and
  Vitest tests are pending for every design surface ([testing.md](../standards/testing.md)).
- Pending hardware gate: the combined Sparse→Speex hybrid AEC and default barge-in on (item 64)
  await P3/P6 owner-hardware verification before hardware acceptance
  ([voice.md](voice.md#limitations-and-pending-gates)). The Shadow-only echo-dominance gate has no
  user-visible effect and stays off while hybrid evidence is unsupported.

## References

- [product-decisions.md](../product-decisions.md) — owner decisions (voice UX 10–13, AEC 23–24, settings
  IA and sound tags 25–28, Journal 33, UI/UX audit 37–64);
  [message-queue](../features/message-queue.md), [message-undo-redo](../features/message-undo-redo.md),
  [localization](../features/localization.md), [small-model](../features/small-model.md)
- [frontend.md](../standards/frontend.md) — stack, structure, Wails contract, mock flags, checks;
  [frontend-state.md](../standards/frontend-state.md) — state ownership, events, retry
- [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)
- [overview.md](../architecture/overview.md); [audio-pipeline.md](../architecture/audio-pipeline.md);
  [docs/decisions/](../decisions/)
