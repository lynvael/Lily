# UI/UX Design

Status: Current
Scope: shared Lily UX — principles, shell, navigation, theme, visual language, typography, motion,
accessibility baseline, error placement, startup error screen, cross-screen states, shared limitations
and open owner questions. Screen behaviour: [chat.md](chat.md), [settings.md](settings.md),
[voice.md](voice.md), [statistics.md](statistics.md), [journal.md](journal.md).

## UX principles

- **Calm minimalism**: two screens plus the separate Journal window; no dashboards; one accent colour
  (purple `primary`), neutral greys, thin scrollbars.
- **Answer-first**: chat is the landing screen; thread and composer dominate; settings are one click away.
- **One attention stream**: one active generation per conversation; while streaming the composer is
  disabled and "Stop" is the only secondary action.
- **Predictability**: replies stream from backend events and end on `reply.done`/`reply.failed`/
  `reply.cancelled`; settings auto-save 300 ms after the last edit (no Save button) and re-sync from
  `GetSettings()` without overwriting edits made meanwhile; voice state only from `voice.state`, no UI
  timers.
- **Minimum of modals**: no dialogs or overlays; errors and statuses appear inline next to the action
  that caused them.
- **English UI, no i18n yet**: UI copy is English; Russian localization is future i18n; strings quoted
  verbatim.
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
  voice indicator and settings status; `role="alert"` for error banner and voice errors; `aria-invalid`/
  `aria-describedby` invalid fields; `aria-pressed` toggles.
- **Never colour-only**: statuses pair an icon with an sr-only word; unknown values show `—` or a muted
  "not reported" stub, never `0`.
- **Keyboard**: native focus order; Enter sends, Shift+Enter newline; Journal keys in
  [journal.md](journal.md). **Contrast**: OKLCH tokens; [chat.md](chat.md#markdown-replies),
  [journal.md](journal.md#row-anatomy-and-level-chips), [statistics.md](statistics.md#accessibility).
- **Known gaps**: no shortcuts beyond `Ctrl+Shift+L` (no Esc to stop), no focus management on screen
  switch, no skip link; conversation rows use `aria-current="true"`; typing dots not announced as status.

## Errors and feedback

- **Placement**: inline next to the action; no toasts or modal error dialogs. Chat failures
  (list/select/create/delete/send/cancel rejects, `reply.failed`, failed event without `messageId`) →
  `chatStore.error` → `ErrorBanner` ([chat.md](chat.md)). Settings load failure takes the screen, save
  failure → sticky footer, field validation inline ([settings.md](settings.md)). Voice errors →
  dismissible `VoiceIndicator` line, mic-button title when unavailable, or alert + "Retry" for a failed
  status request ([voice.md](voice.md)). Audio-tab, statistics-panel and Journal errors stay local;
  backend init failure shows the startup screen.
- **Wording**: short English sentences ("Generation failed — please try again.", "Generation stopped.",
  "Could not load settings.", fallback "Unknown error"); provider/backend errors pass through as text from
  Go (`errorMessage` in `frontend/src/lib/utils.ts`); the UI neither translates nor classifies them.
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
| Startup | backend init failure | full-screen `Lily cannot start` heading + error text (bindings hint) |

## Planned surfaces

- **OpenCode**: future app tool/subagent with its own dialogue in a **separate window** (like claudian
  for Obsidian), not an in-chat panel or `IntegrationService` screen; permissions not auto-approved; UI
  not fixed — [opencode.md](../integrations/opencode.md).
- **Discord**: planned bot (text + voice; server/headless host dropped 2026-12-24); via
  `IntegrationService`; UI unspecified — [discord.md](../integrations/discord.md).
- **Vision (VLLM)**: future screen/webcam input; not MVP; UI undesigned — [vision.md](../features/vision.md).

## Known limitations and UX backlog

- **No delete confirmation or undo**: one click removes a conversation; deleting during a stream calls no
  cancel from the UI (mock cancels internally; real behavior depends on Go).
- **No retry/regenerate/copy** for failed or completed messages; "try again" leaves the user retyping.
- **No conversation rename** (domain `Rename`, no UI); new conversations keep "New conversation".
- **No onboarding without an LLM profile**: only the hint "open Engine profiles"; sending fails in the
  banner; no setup wizard.
- **Background stream invisible**: settings or another conversation drop the live view; returning
  mid-stream picks it up on the next delta.
- **Error banner only on chat**: sidebar load/delete errors appear there, not from settings.
- **Theme control** only in the sidebar header; no theme setting, no "system" option.
- **No responsive/min-size work**: fixed `w-72` sidebar, 1200×800 window, no minimum size; narrow layouts
  undesigned (params grid collapses at `sm`, sidebar does not).
- **Raw backend errors** shown verbatim, sometimes duplicated with "Generation failed".
- **Mock mode** (`VITE_BACKEND=mock` or dev server without bindings): in-memory mock, no demo indicator,
  not persisted; see [chat.md](chat.md#browser-mock-mode), [statistics.md](statistics.md),
  [journal.md](journal.md); production shows the startup error screen. Frontend tests: `node:test` for
  pure modules only; component/Vitest planned ([frontend.md](../standards/frontend.md)).

## Open questions for the owner

1. **Delete confirmation**: a confirm dialog (despite "minimum of modals") or an undo toast?
2. **Missing LLM profile**: guide to settings/onboarding on failure, or keep the config hint?
3. **Conversation titles**: auto-title from the first message or manual rename (sidebar rename for MVP)?
4. **Background generation**: a "streaming" marker on other conversations in the sidebar?
5. **Failed message recovery**: retry action on failed assistant messages or keep retyping?
6. **Error wording**: provider errors verbatim (current) or a friendly summary with details on demand?

## Verification and pending gates

- Implemented UX facts come from `frontend/src/**` and `internal/bootstrap/app.go`; UI rules are verified
  by review and the pure-module tests named above. Component/Vitest tests are pending for every design
  surface ([testing.md](../standards/testing.md)).
- Pending hardware gates: voice barge-in stays default off until the manual hardware smoke gate passes
  ([voice.md](voice.md); [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)). The
  echo-dominance gate ([ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md)) is
  Shadow-only developer instrumentation with no user-visible effect (off by default, never mutes).

## References

- [product-decisions.md](../product-decisions.md) — owner decisions (voice UX 10–13, AEC 23–24, settings
  IA and sound tags 25–28, Journal 33)
- [frontend.md](../standards/frontend.md) — stack, structure, Wails contract, stores, checks
- [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md)
- [overview.md](../architecture/overview.md); [audio-pipeline.md](../architecture/audio-pipeline.md);
  [docs/decisions/](../decisions/)
