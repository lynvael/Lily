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
  action that caused them. Accepted exceptions: a confirmation dialog before deleting a
  conversation (item 41, implemented as a Radix alert dialog with `Cancel` focused, Esc dismiss
  and focus returned to the delete button) and a modal dialog for editing an engine profile
  (item 46, planned, not implemented).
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
  screen). On mount `App` loads conversations, voice status and the profiles snapshot; reply and voice
  events (`useReplyEvents()`, `useVoiceEvents()`, incl. `voice.micLevel`) are subscribed at `App` level so
  generation survives opening settings; voice settings/status sync on startup. `App` hosts chat, the
  optional statistics panel and the separate Journal window.

## Startup error screen

- A failed `initBackend()` before React mounts replaces the app with a full-screen `Lily cannot start`
  heading and the error text; the text is the recovery instruction (no retry button or other chrome).
- Typical cause: production build without generated bindings — the text carries the `wails3 generate
  bindings` hint. Production never falls back to the browser mock.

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
  voice indicator, copy feedback, settings status and background-generation announcements;
  `role="alert"` for error banner and voice errors; `aria-invalid`/`aria-describedby` invalid fields;
  `aria-pressed` toggles; `aria-expanded`/`aria-controls` for the statistics panel toggles.
- **Dialogs**: the delete confirmation is a Radix alert dialog: `Cancel` takes focus on open, Esc
  dismisses, focus returns to the delete button, and the confirm action keeps the row's in-flight
  state with focus moved to the nearest row or `New` after deletion.
- **Never colour-only**: statuses pair an icon with an sr-only word; unknown values show `—` or a muted
  "not reported" stub, never `0`.
- **Keyboard**: native focus order; Enter sends, Shift+Enter newline; Journal keys in
  [journal.md](journal.md). **Contrast**: OKLCH tokens; [chat.md](chat.md#markdown-replies),
  [journal.md](journal.md#row-anatomy-and-level-chips), [statistics.md](statistics.md#accessibility).
- **Known gaps**: no shortcuts beyond `Ctrl+Shift+L` (no Esc to stop), no focus management on screen
  switch, no skip link; conversation rows use `aria-current="true"`; typing dots not announced as status.

## Errors and feedback

- **Placement**: one error, one primary place, inline next to the action; no toasts or modal error
  dialogs. Chat failures not tied to a message (list/select/create/delete/send/cancel rejects,
  `reply.failed`, failed event without `messageId`) → `chatStore.error` → `ErrorBanner`
  ([chat.md](chat.md)). Planned (item 61, not implemented): an error of a specific reply lives under
  that message, with no duplicate banner. Settings load failure takes the screen, save failure →
  sticky footer, field validation inline ([settings.md](settings.md)). Voice errors → dismissible
  `VoiceIndicator` line, mic-button title when unavailable, or alert + "Retry" for a failed status
  request ([voice.md](voice.md)); planned (items 58, 61): the explanation appears immediately in the
  voice panel with technical details expandable. Audio-tab, statistics-panel and Journal-viewer
  errors stay local; backend init failure shows the startup screen.
- **Wording (planned, item 61, not implemented)**: localizable explanation + expandable `Details` +
  `Retry` where applicable. Example: "The provider rejected the API key. Check the selected LLM
  profile." + `▸ Details`. The explanation says what failed and what the user can do; unknown causes
  get an honest generic wording, no guessed cause. `Details` holds the original bounded,
  secret-redacted diagnostic text, plain text only — no Markdown, HTML, active links, and no
  translation of provider text. `Retry` repeats the specific failed operation (history load,
  statistics load, status fetch, settings refresh or only the failed fields; for generation the
  accepted message `Retry` without re-adding the user message); no pointless `Retry` when the fix
  is an action (bad key, missing profile, validation error). `Stop` is a status, not an error.
  Exception: Journal records stay technical and verbatim; the Journal viewer's own errors follow
  this policy. Explanation strings are translatable; provider diagnostic text is not
  ([localization](../features/localization.md)).
- **Wording (current implementation)**: short English sentences ("Generation failed — please try
  again.", "Generation stopped.", "Could not load settings.", fallback "Unknown error");
  provider/backend errors pass through as text from Go (`errorMessage` in
  `frontend/src/lib/utils.ts`); the UI neither translates nor classifies them.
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
| Errors | wording policy (planned, item 61) | localizable explanation + expandable `Details` + `Retry` where applicable; one primary place per error |
| Startup | backend init failure | full-screen `Lily cannot start` heading + error text (bindings hint) |

## Planned voice panel

Accepted Luno design decision (item 58, 2026-12-27); planned UI, not implemented. Details and
rejected alternatives: [voice.md](voice.md#planned-voice-panel-placement).

- **One compact voice panel at the composer, owned by the main window** — not by `ChatScreen`. No
  voice elements in the chat header.
- **Chat**: the panel sits directly above the message composer, outside the scroll area: mic
  toggle button (40×40) with its actual state and live input-level mini-meter on the left, the
  voice cycle state with the interruption outcome as a secondary line in the centre, `Stop
  playback` on the right while there is speech to stop; voice errors below the panel
  (`role="alert"`, no toasts or modals) with the explanation visible immediately and technical
  details expandable (item 61).
- **Settings**: the same panel stays at the bottom of the main area while a voice session is
  active, connecting, or needs attention; hidden when the mic is off and no session is active.
  Chat then shows only the neutral mic button at the composer. Enabling the mic for a conversation
  stays available only in Chat; Journal gets no voice controls.
- **Settings → Voice** has two independent persistent toggles, `Microphone` and `Lily's voice`,
  both enabled by default (items 48, 54); both off gives a plain text UI.

## Planned surfaces

- **OpenCode**: future app tool/subagent with its own dialogue in a **separate window** (like claudian
  for Obsidian), not an in-chat panel or `IntegrationService` screen; permissions not auto-approved; UI
  not fixed — [opencode.md](../integrations/opencode.md).
- **Discord**: planned bot (text + voice; server/headless host dropped 2026-12-24); via
  `IntegrationService`; UI unspecified — [discord.md](../integrations/discord.md).
- **Vision (VLLM)**: future screen/webcam input; not MVP; UI undesigned — [vision.md](../features/vision.md).

## Known limitations and UX backlog

Accepted owner decisions (2026-12-27, items 37–62 in
[product-decisions.md](../product-decisions.md)): items 40, 41, 43 (Copy), 44, 56, 57 and 60 are
implemented; the limitations below are the accepted items that are not implemented yet.

- **No message undo/redo**: deleting a conversation now asks for confirmation (item 41) but cannot
  be undone, and deleting during a stream calls no cancel from the UI (mock cancels internally;
  real behavior depends on Go). Message-level undo/redo is a future feature, feature doc only (43,
  [message-undo-redo](../features/message-undo-redo.md)).
- **No retry or edit for messages**: per-message Copy exists (item 43, implemented); Retry and Edit
  are accepted and planned, so "try again" still leaves the user retyping.
- **No conversation auto-titles**: manual rename is implemented (item 56); new conversations keep
  "New conversation" until the future small-model setting ships, whose selector and title policy
  are decided (items 51, 62, [small-model](../features/small-model.md)).
- **No onboarding without an LLM profile**: only the hint "open Engine profiles"; sending fails in the
  banner. A setup wizard is deferred future work (item 53), not planned now.
- **No compose/queue while streaming**: the composer is disabled during a stream; a per-conversation
  queue is accepted, feature doc only, with display and behavior decided (items 42, 59,
  [message-queue](../features/message-queue.md)), architecture review pending.
- **No voice settings or voice panel**: two voice-disable toggles (`Microphone`, `Lily's voice`,
  items 48, 54), the composer voice panel with `Stop playback` and the input-level mini-meter (items
  49–50, 58) are accepted and planned; the chat-header `VoiceIndicator` moves into the panel.
- **English-only UI**: Russian localization is accepted, feature doc only (item 47,
  [localization](../features/localization.md)).
- **Background stream not shown live**: the sidebar and Settings `Chat` nav show the static
  background-generation marker (item 60, implemented), but settings or another conversation still
  drop the live thread view; returning mid-stream picks it up on the next delta.
- **Error banner only on chat**: sidebar load/delete errors appear there, not from settings. Per-reply
  errors move under the message with the error wording policy (item 61, planned).
- **Theme control** only in the sidebar header; no theme setting, no "system" option.
- **No responsive/min-size work**: fixed `w-72` sidebar, 1200×800 window, no minimum size; narrow layouts
  undesigned (params grid collapses at `sm`, sidebar does not).
- **Raw backend errors** shown verbatim, sometimes duplicated with "Generation failed". Localizable
  explanation + expandable `Details` + `Retry` where applicable is accepted and planned (item 61).
- **Mock mode** (`VITE_BACKEND=mock` or dev server without bindings): in-memory mock, no demo indicator,
  not persisted; see [chat.md](chat.md#browser-mock-mode), [statistics.md](statistics.md),
  [journal.md](journal.md); production shows the startup error screen. Frontend tests: `node:test` for
  pure modules only; component/Vitest planned ([frontend.md](../standards/frontend.md)).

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
  by review and the pure-module tests named above. Component/Vitest tests are pending for every design
  surface ([testing.md](../standards/testing.md)).
- Pending hardware gates: voice barge-in stays default off until the manual hardware smoke gate passes
  ([voice.md](voice.md); [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)); item
  55 accepts default barge-in on as the implementation dependency on the echo fix and P6
  verification. The echo-dominance gate
  ([ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md)) is Shadow-only developer
  instrumentation with no user-visible effect (off by default, never mutes).

## References

- [product-decisions.md](../product-decisions.md) — owner decisions (voice UX 10–13, AEC 23–24, settings
  IA and sound tags 25–28, Journal 33, UI/UX audit 37–62);
  [message-queue](../features/message-queue.md), [message-undo-redo](../features/message-undo-redo.md),
  [localization](../features/localization.md), [small-model](../features/small-model.md)
- [frontend.md](../standards/frontend.md) — stack, structure, Wails contract, stores, checks
- [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md)
- [overview.md](../architecture/overview.md); [audio-pipeline.md](../architecture/audio-pipeline.md);
  [docs/decisions/](../decisions/)
