# UI/UX Design

Status: Current
Scope: shared Lily UX — principles, shell, theme, visual language, typography, motion,
accessibility baseline, error placement and wording, startup error screen, cross-screen states,
shared limitations and owner questions. Screen behaviour: [chat.md](chat.md),
[settings.md](settings.md), [voice.md](voice.md), [statistics.md](statistics.md),
[journal.md](journal.md); event and state synchronization:
[frontend-state.md](../standards/frontend-state.md).

## UX principles

- **Calm minimalism**: two screens plus the Journal window; no dashboards; one accent colour
  (purple `primary`), neutral greys, thin scrollbars.
- **Answer-first**: chat is the landing screen; thread and composer dominate; settings are one
  click away.
- **One attention stream**: one active reply application-wide; while streaming the composer is
  disabled and "Stop" is the only secondary action. New sends are rejected/unavailable while a
  reply is active until a queue exists; a future single-dialogue queue is deferred without a
  timeline, and the old per-conversation design is obsolete
  ([message-queue](../features/message-queue.md)).
- **Predictability**: replies stream from backend events ending on `reply.done`/`reply.failed`/
  `reply.cancelled`; settings auto-save 300 ms after the last edit (no Save button) and re-sync
  without overwriting edits made meanwhile; voice response state comes only from `voice.state`
  and the continuous draft preview/countdown from `voice.draft`, with no UI timers.
- **Minimum of modals**: errors and statuses appear inline beside the action, with one accepted
  exception: the engine-profile edit dialog (item 46); adding a profile stays inline.
  Conversation-delete confirmation was removed with conversations (item 66).
- **English UI now; Russian accepted for future i18n** (item 47,
  [localization](../features/localization.md)): copy is English until i18n is built. Code is
  authoritative for incidental UI copy and exact accessible labels; documentation owns meaning,
  accessibility requirements and any explicitly mandated wording. **No imposed persona** (item
  37): Lily's character is defined by the user's prompt; the UI adds no personality.
- **Backend owns truth and secrets**: the frontend sees only profile metadata (no API keys), makes
  no provider network calls, and shows errors returned by Go.
- **Implemented vs planned**: statements describe the MVP unless marked planned/future.

## Application shell and navigation

- **Single window, no router**: sidebar + main layout; instant screen state (default chat,
  otherwise Settings), no URL.
- **Sidebar**: logo + "Lily", theme toggle, nav ("Main navigation") with "Chat" and "Settings"
  (`aria-current="page"`); below a divider the `Journal` button ("Open journal window", shortcut
  named in its title) opens the Journal window, and failure shows an inline alert. `Ctrl+Shift+L`
  opens it from anywhere in the main window. Below is a full-height reserved shell area for
  future tasks with no placeholder entries or controls. There is no conversation list.
- **Theme**: `lily.theme` in `localStorage` (`"dark" | "light"`), dark unless `"light"`, applied
  to `<html>` inline before mount (no flash); the Sun/Moon toggle sits only in the sidebar header.
  The Journal follows the same theme without a toggle.
- **Window**: 1200×800, title "Lily"; no minimum size or responsive layout (fixed `w-72`
  sidebar); only local `sm:` utilities collapse two-column settings grids and some flex rows.
- **Entry flow**: backend initialization is awaited before rendering the app (failure → startup
  error screen). The app loads the single-dialogue history, settings, voice status and profiles,
  and subscribes reply and voice events (including `voice.draft` for the preview/recovery) so
  generation survives opening settings; `voice.micLevel`
  is subscribed only by the small meters. The app hosts chat, the voice panel, the optional
  statistics panel and the Journal window
  ([frontend-state.md](../standards/frontend-state.md#wails-event-synchronization)).

## Startup error screen

- A failed backend initialization before React mounts replaces the app with a full-screen "Lily
  cannot start" heading and a `startup` `ErrorNotice` ("Lily could not start." + action, native
  `Details` with the bounded original diagnostic, no Retry; restarting is the action).
- Typical cause: production build without generated bindings — the diagnostic carries the
  `wails3 generate bindings` hint. Production never falls back to the browser mock.

## Shared visual language

- **Tokens** (Tailwind v4 CSS-first, OKLCH; light in `:root`, dark overrides in `.dark`):
  `primary` purple, `destructive` red, neutrals hue 285, `--radius: 0.625rem` with derived sizes.
- **Chart palette**: `--chart-1..6` (lavender, teal, amber, blue, rose, slate) with kind mapping
  LLM 1, STT 2, TTS 3, Decision 4, Tools 5.
- **Solid status tokens**: warning and destructive token pairs (light/dark) drive Journal level
  chips ([journal.md](journal.md#row-anatomy-and-level-chips)).
- **Chrome**: thin scrollbars; `lucide-react` icons; shadcn/ui primitives; copied MIT shadcn
  Charts wrap Recharts only in the lazy statistics chunk, animations off
  ([frontend.md](../standards/frontend.md#stack)).

## Typography

- **Sans**: bundled **Onest Variable** woff2 (wght 100–900, SIL OFL 1.1, license in
  `frontend/LICENSE-fonts.md`), then system sans fallbacks and emoji. **Mono**:
  `ui-monospace`, `Cascadia Mono`, Consolas, `Liberation Mono` for code, JSON and message ids.
  Body is antialiased; small body/caption/header sizes; numbers use tabular figures.

## Motion

CSS only, no animation library; tokens in `@theme`:

| Token | Value and use |
|---|---|
| `--ease-soft` | `cubic-bezier(0.22, 1, 0.36, 1)` softening curve |
| `--animate-message-in` | 180 ms opacity/translateY — new chat bubbles |
| `--animate-collapsible-down`/`-up` | 200 ms height ↔ 0 plus opacity — disclosure content |
| `--animate-panel-in` | 200 ms opacity/translateX — statistics panel body |
| `--animate-fade-in` | 120 ms — tool status change |

- Enter animations only for appended bubbles after history settles and for the panel body on
  open; width never animates. Press feedback scales Send/Mic; chevrons rotate; streaming dots
  pulse with a stagger.
- `prefers-reduced-motion: reduce` zeroes durations, stops streaming dots and smooth scroll,
  freezes spinners; enter animations and press/chevron effects are gated on motion preference.

## Accessibility baseline

- **Focus**: visible `focus-visible` ring on controls; hover-revealed actions stay
  keyboard-reachable (`focus-within`/`focus-visible`).
- **Semantics**: `aria-label` on icon buttons; `aria-hidden` on decorative icons and
  non-interactive voice meters; `role="log"` thread; polite `role="status"` for streaming, voice
  status, copy feedback, settings status and background-generation announcements; `role="alert"`
  for errors and the profile-switch validation conflict; `aria-pressed` toggles (Settings mic
  toggle; the Chat mic is an action pill without it); labelled combobox profile selector;
  `aria-expanded`/`aria-controls` panel toggles; `aria-invalid`/`aria-describedby` invalid fields.
- **Dialogs**: focus contained while open, restored to the trigger on close; pending operations
  block dismissal and duplicate submits ([settings.md](settings.md#engine-profiles-tab)).
- **Never colour-only**: statuses pair an icon with an sr-only word; unknown values show `—` or a
  muted "not reported" stub, never `0`.
- **Keyboard**: native focus order; Enter sends, Shift+Enter newline; Journal keys in
  [journal.md](journal.md#keyboard). **Contrast**: OKLCH tokens; [chat.md](chat.md#markdown-replies),
  [journal.md](journal.md#row-anatomy-and-level-chips), [statistics.md](statistics.md#accessibility).
- **Known gaps**: no shortcuts beyond `Ctrl+Shift+L` (no Esc to stop), no focus management on
  screen switch, no skip link; typing dots are not announced.

## Errors and feedback

- **Placement**: one error, one primary place, inline next to the action; no toasts or modal error
  dialogs. Each screen owns placement, meaning and explicitly mandated wording:
  [chat.md](chat.md#layout-and-header),
  [settings.md](settings.md#layout-and-tabs), [voice.md](voice.md#errors),
  [statistics.md](statistics.md#data-lifecycle), [journal.md](journal.md#states). Backend init
  failure shows the startup screen.
- **Wording policy (item 61)**: the shared closed `UiFailure` operation set maps each failure to
  an English explanation and action pair; unknown/foreign operations fall back to generic
  wording. The explanation says what failed and what the user can do, never inferred from
  provider text. An optional diagnostic is only the original error message string (no objects,
  stacks, causes or metadata), capped at 2048 Unicode code points with a truncation marker.
  `ErrorNotice` renders explanation + action, then a native "Details" disclosure with a plain
  block only when a real diagnostic exists — no Markdown, HTML, active links or translation of
  provider text.
- `Retry`, `Retrying…` and `Dismiss` are caller-owned; `Retry` only where it repeats the specific
  failed operation: history/list loads, settings refresh or failed fields, `profiles.load`,
  secret set/clear while meaningful, audio devices/monitor/volume, statistics summary/messages,
  voice status, and Journal init/read/level/location. There is no `Retry` when the fix is an
  action (bad key, missing profile, validation error), for profile save/delete (Save/Create and
  Delete remain), or for mutations, send, cancel, voice runtime, voice stop-playback, failed
  replies until item 43, and startup. `Dismiss` hides only that notice and never implies
  success. `ErrorNotice` defaults to `role="alert"` and uses `role="none"` inside an ancestor
  live region so one error is not announced twice. `Stop` is a status, not an error. Explanation
  strings are English now and prepared for translation; provider diagnostics stay untranslated
  ([localization](../features/localization.md)). Exception: Journal log records stay technical
  and verbatim; only the Journal viewer's own errors follow this policy.
- **No secrets reach the UI**: DTOs carry only profile metadata and derived secret status, not key
  values. Keys are write-only in the OS keyring (env/`.env` fallback), handled on the Go side,
  never in the UI or logs ([frontend.md](../standards/frontend.md#security-and-frontend-rules)).
- **Cancellation is explicit**: only "Stop" triggers it (no timeout auto-cancel), only while a
  reply is streaming in the one dialogue.

## Cross-screen states

State tables live in the five sibling design documents. Shared states:

| Area | State | UI |
|---|---|---|
| Sidebar / Settings nav | reply generating (item 60, revised by item 66) | static incomplete-ring icon in the accent colour on the `Chat` nav item in Settings with tooltip `Generating reply`; polite announcement without navigation spam |
| Errors | wording policy (item 61) | `UiFailure` explanation + action, `Details` only for a real bounded diagnostic, `Retry` only for retryable operations, caller `Dismiss`, one primary place per error |
| Startup | backend init failure | full-screen `Lily cannot start` heading + `startup` `ErrorNotice` (explanation + `Details`, no `Retry`; bindings hint) |

## Voice panel (implemented)

Owner decisions items 48–50, 54 and 58, amended for Chat placement by item 63. Layout, states and
copy are owned by [voice.md](voice.md#voice-panel) and [settings.md](settings.md#voice-tab).

- **One voice surface owned by the main window**: the app mounts one `VoicePanel` for both
  screens; the chat header carries no voice elements and Journal gets no voice controls.
- **Chat**: inline in the composer control row (left of the context indicator and global profile
  selector), no separate panel above the composer. **Settings**: as `bottomPanel` above the save
  footer, visible only while a session is active, connecting or needs attention; keeps its
  `Mic on`/`Mic off` toggle and solid meter and cannot enable new capture.
- **Profile-switch gating**: while a global profile switch is pending, Chat blocks new text
  submission and starting new capture ("Applying profile…"); active capture/Stop, `Stop
  playback`, Settings actions and running turns stay usable.
- **Settings → Voice** has `Microphone` and `Lily's voice` switches, both enabled by default; both
  off gives a plain text UI. **Global LLM profile quick selector** (item 63): a select in the
  composer control row updates the global LLM profile through `UpdateDefaultModel`; semantics in
  [chat.md](chat.md#composer) and
  [frontend-state.md](../standards/frontend-state.md#settings-draft-and-autosave).

## Planned surfaces

- **OpenCode**: future app tool/subagent with its own dialogue in a **separate window** (like
  claudian for Obsidian), not an in-chat panel or `IntegrationService` screen; permissions not
  auto-approved; UI not fixed — [opencode.md](../integrations/opencode.md).
- **Discord**: planned bot (text + voice; server/headless host dropped 2026-12-24); via
  `IntegrationService`; UI unspecified — [discord.md](../integrations/discord.md).
- **Vision (VLLM)**: future screen/webcam input; not MVP; UI undesigned — [vision.md](../features/vision.md).

## Known limitations and UX backlog

- **No message undo/redo** (future work, feature doc only, item 43,
  [message-undo-redo](../features/message-undo-redo.md)). **No retry or edit for messages**:
  per-message Copy exists; failed replies show their own notice without Retry until item 43; Edit
  is planned. All other error surfaces use the shared `ErrorNotice` policy.
- **One dialogue, no conversation list or titles**: conversations, archive, create/delete/rename,
  auto-titles and move are removed (item 66, [ADR-0028](../decisions/0028-one-lily-one-history.md));
  the sidebar keeps its reserved shell for future tasks without placeholders. **No onboarding
  without an LLM profile**: only the hint "open Engine profiles"; the setup wizard is deferred
  (item 53).
- **No compose/queue while streaming currently**: the composer is disabled while a reply is
  active; new sends are rejected/unavailable. A future single-dialogue queue is deferred without a
  timeline (old per-conversation items 42/59 are obsolete).
- **Voice**: the main-window voice surface and composer global LLM profile selector are
  implemented; interruption controls stay in Settings → Advanced (item 45). Default barge-in on
  is implemented via item 64 (item 55), honoring an explicit saved `false`, with P3/P6 hardware
  acceptance pending.
- **English-only UI** (item 47, [localization](../features/localization.md)). **Background stream
  not shown live**: the Settings `Chat` nav shows the static marker (item 60), but Settings hides
  the live thread; returning picks it up on the next delta.
- **Error banner only on chat** (banner Retry limited to history loads). **Theme control** only in
  the sidebar header (no theme setting or "system" option). **No responsive/min-size work**: fixed
  `w-72` sidebar, 1200×800 window, no minimum size.
- **Mock mode** (`VITE_BACKEND=mock` or dev server without bindings): in-memory mock, no demo
  indicator, not persisted; failure flags simulate chat, voice, settings, statistics, Journal and
  startup errors (scenarios in [chat.md](chat.md#browser-mock-mode),
  [statistics.md](statistics.md#browser-mock-parity), [journal.md](journal.md#browser-mock-flags)
  and [settings.md](settings.md); flags in
  [frontend.md](../standards/frontend.md#backend-selection-and-mock-parity)); production shows
  the startup error screen. Frontend tests cover pure modules only; component/Vitest tests are
  planned ([frontend.md](../standards/frontend.md#tests-and-checks)).

## Open questions for the owner

None blocking. Historical UI/UX questions 59–62 were resolved; conversation-related directions
(auto-titles, rename) were withdrawn by item 66, while a future single-dialogue message queue is
deferred without a timeline (old per-conversation queue design obsolete); memory/tasks are
separate later decisions ([ADR-0028](../decisions/0028-one-lily-one-history.md)).

## Verification and pending gates

- UI rules are verified by review, pure-module tests
  ([frontend-state.md](../standards/frontend-state.md#verification-and-pending-gates)) and manual
  mock smoke. Component and Vitest tests are pending for every design surface
  ([testing.md](../standards/testing.md)).
- Pending hardware gate: the combined Sparse→Speex hybrid AEC and default barge-in on (item 64)
  await P3/P6 owner-hardware verification before hardware acceptance
  ([voice.md](voice.md#limitations-and-pending-gates)). The echo-dominance gate and its
  diagnostics were removed (item 68; ADR-0019 is historical).

## References

- [product-decisions.md](../product-decisions.md) — owner decisions (voice UX 10–13, AEC 23–24,
  settings IA and sound tags 25–28, Journal 33, UI/UX audit 37–66);
  [message-undo-redo](../features/message-undo-redo.md), [localization](../features/localization.md),
  [small-model](../features/small-model.md)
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
  [decisions/](../decisions/)
