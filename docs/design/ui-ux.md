# UI/UX Design

Status: actual (MVP implemented: text chat with sound tags hidden in assistant bubbles only, per-reply statistics (hover/focus meta line + expanded detail), composer context-occupancy ring + token count, lazy-loaded resizable right dialogue-statistics panel (chart-led Overall + per-profile views via shadcn Charts/Recharts; default 360 px, min 320, max 640, max container−360; session-only width), settings with auto-save in a tabbed layout — Model / Audio / Voice / Engine profiles, engine profiles with write-only secrets and optional USD price params, context-window row and `maxTokens` limit, audio device selects + microphone level meter + output volume, arbiter/retort prompts in a collapsed advanced section, voice controls, noise suppression toggle + 0–40 dB level slider, phrase length limit slider, streaming TTS backend, startup error screen, Journal window (separate Wails window reading the rotating JSON Lines log file, recording level vs Show filter, legacy text rows, keyboard navigation, memory-bounded polling); integrations — planned; updated 2026-12-24: dialogue statistics UI, tabbed settings IA with `max-w-4xl` and sticky footer, context-window row, Audio tab with devices/meter/output volume, advanced prompts `Collapsible`, sound tags hidden in chat display only, stats-panel UI revamp — shadcn Charts + `recharts@^3.11.3` in the lazy chunk, per-reply activity histogram, profile rows click-to-select, resize handle with keyboard/double-click reset, `--chart-1..6` tokens; updated 2026-12-25: Journal window section, `--warning`/`--warning-foreground` tokens, sidebar `Journal` action + `Ctrl+Shift+L`, Journal state matrix and limitations; updated 2026-12-26: Settings → Voice phrase length limit slider in the Speech card, [ADR-0018](../decisions/0018-tts-phrase-limit.md), and the statistics panel Messages block (per-message accordions, decision response JSON, unattributed calls), [ADR-0020](../decisions/0020-per-message-statistics.md))
Date: 2026-12-26

This document describes the intended UI/UX of Lily: what is implemented in the MVP (text chat,
settings, voice controls, startup error screen, Journal window) and the target UX for later stages (integrations).
It gathers UX decisions previously spread across [frontend.md](../standards/frontend.md),
[product-decisions.md](../product-decisions.md) (decisions 10–15) and
[audio-pipeline.md](../architecture/audio-pipeline.md). Implemented facts come from
`frontend/src/**` and `internal/bootstrap/app.go`. UI copy is English; Russian localization is
future i18n, so UI strings are quoted verbatim as in the code. **implemented** = exists in the
MVP; **planned** / **future** = agreed in docs, not built yet. Settings auto-save all edits
(300 ms debounce, no Save button), the chat screen has the microphone button and voice state
indicator, `conversation.created` is handled, dialogue statistics (per-message stats, context
indicator, right statistics panel) are implemented, the Journal is a separate log-viewer window,
and a startup failure shows the
`Lily cannot start` screen; only integrations (and OpenCode as a future separate dialogue window),
Vitest tests and the items listed in §9–§10 remain planned/future.

## 1. UX principles

- **Calm minimalism**: two screens (chat, settings) plus the separate Journal window, no
  dashboards or decorative chrome; one accent colour (purple `primary`), neutral greys, thin
  scrollbars.
- **Answer-first**: chat is the landing screen; thread and composer dominate the viewport; settings
  are one nav click away.
- **One attention stream**: one active generation per conversation; while streaming the composer is
  disabled and the only secondary action is an explicit "Stop" button.
- **Predictability**: UI mirrors backend facts — streaming is driven by backend events, terminal
  status comes from `reply.done/failed/cancelled`; settings auto-save 300 ms after the last edit
  (no Save button), and the form re-syncs from `GetSettings()` after saves without overwriting
  values edited meanwhile. Voice state comes only from `voice.state` events, no UI timers.
- **Minimum of modals**: no dialogs/overlays in the MVP; errors and statuses appear inline
  next to the action that caused them.
- **Errors next to the action**: chat errors in a banner above the thread and inline on the failed
  message; settings errors in the card footer and under invalid fields.
- **English UI, no i18n yet**: UI copy is English; Russian localization is future i18n.
- **Backend owns truth and secrets**: the frontend knows only profile metadata (no API keys), makes
  no direct network calls to providers, and displays errors that Go returns.

## 2. Information architecture and navigation

**Implemented.** Single window (no router), layout `sidebar + main` in an `h-dvh` flex container:

- **Sidebar** (`AppSidebar.tsx`, fixed `w-72`): logo (`/lily.svg`) + "Lily", theme toggle, nav
  (`aria-label="Main navigation"`) with two buttons — "Chat", "Settings" — lucide icons,
  `aria-current="page"` when active. Below the nav, after a divider (`mx-3 … h-px bg-border`), a
  separate **`Journal`** action button (`aria-label="Open journal window"`, title "Journal — open
  log viewer (Ctrl+Shift+L)", `ScrollText` icon + `AppWindow` affordance) opens the separate Journal
  window; an open failure shows inline `Could not open the journal window: …` (`role="alert"`).
  `Ctrl+Shift+L` (`App.tsx`) opens it from anywhere in the main window. On the `chat` screen the
  conversation list is rendered below the nav (and the Journal action).
- **Main area**: `ChatScreen` when `screen === "chat"`, otherwise `SettingsScreen`
  (`uiStore.screen`, default `"chat"`). Screen switching is instant state change, no route/URL.
- **Theme**: `uiStore.theme` (`"dark" | "light"`) in `localStorage` under `lily.theme`; anything but
  `"light"` means dark. `.dark` is toggled on `<html>`; `index.html` applies it inline before React
  mounts to avoid a flash. Toggle lives only in the sidebar header (Sun/Moon; `aria-label`
  "Switch to light theme" / "Switch to dark theme"). The Journal window follows the same
  `lily.theme` value (applied inline in `journal.html` before mount and kept in sync through the
  `storage` event) and has no toggle of its own.
- **Window**: 1200×800, title "Lily" (`internal/bootstrap/app.go`); no minimum size and no full
  responsive layout (fixed `w-72` sidebar, narrow layouts not designed); only local `sm:` utilities
  collapse two-column settings grids (and a few flex rows) below the breakpoint. The separate
  Journal window is a named Wails window `"journal"` (title `Journal — Lily`, URL `/journal.html`,
  default 1040×720, min 640×420, clamped to the primary work area, centered unless saved bounds
  have a position; remembered in `localStorage` `lily.journal.bounds`, below); closing it does not
  quit Lily, while closing the main window quits the app even with the Journal open. The chat screen
  optionally adds a right statistics panel: **default 360 px** (`STATS_PANEL_DEFAULT_WIDTH`),
  resizable from its left edge between **min 320 px** and **max 640 px**, further capped at
  container width − 360 px (`STATS_PANEL_MIN_CHAT_WIDTH`) so the chat column stays usable in
  normal mode; in narrower containers the layout resolves to **shrink** (available 200–319 px →
  panel takes the available width, chat keeps 360 px) and then **overlay** (available < 200 px →
  the panel is absolutely positioned over the chat body below the chat header — the header stays
  visible and the chat body is `inert` — capped to the container);
  with the `w-72` sidebar and the panel open at the default width the chat column is ≈ 530 px,
  which is acceptable because the panel is still collapsed by default and collapsible. The width
  is session-only (`uiStore.statsPanelWidth`, not persisted; only normal mode while the panel is
  open tightens it). The panel lives inside `ChatScreen`, so it disappears on Settings; the panel component is
  lazy-loaded on first open with a layout-matched fallback.
- **Entry flow**: `main.tsx` awaits `initBackend()` before rendering `App`; if backend selection
  fails (for example a production build without generated Wails bindings), it renders the startup
  error screen `Lily cannot start` with the error text instead of the app. On mount `App` loads
  conversations, voice status and the profiles snapshot (`loadConversations()`, `loadStatus()`,
  `useProfilesStore.load()`); `useReplyEvents()` and `useVoiceEvents()` subscribe to stream and
  voice events (incl. `voice.micLevel`) at `App` level so generation is not lost when opening
  settings; voice settings/status are synced on startup.
- **Chat display and sound tags**: assistant message bubbles render stored text through the pure
  display filter in `features/chat/soundTags.ts` — TTS sound tags from the engine capabilities
  (`ProfilesSnapshot.engines[].capabilities.soundTags` for `type === "tts"` engines; union, so no
  hardcoded tag list) are hidden in the chat view only. Stored text, `history`, `reply.*` payloads
  and TTS input stay verbatim; hiding is case-insensitive and unconditional (it does not depend
  on the active TTS profile); while streaming, a trailing `[fragment` that is a prefix of a known
  tag is hidden so a split tag never flashes; ASCII spaces/tabs left behind collapse and trim,
  newlines are untouched; if a finished message would become empty after hiding, the raw text is
  shown instead (§3). `App` loads profiles at startup so the tag list is available to existing
  bubbles.

**Implemented (MVP):**

| Area | Status | Notes |
|---|---|---|
| Chat | implemented | messages, composer with mic button + context-occupancy indicator, cancel, error banner, voice state indicator, sound tags hidden in assistant bubbles, per-reply stats meta/detail, collapsible right statistics panel; `reply.*` and `conversation.created` events plus voice events incl. `voice.micLevel` — §3, §8 |
| Settings | implemented | tabbed screen (Model / Audio / Voice / Engine profiles), default LLM model card with context-window row, audio devices + mic meter + output volume, speech and interaction cards, collapsed advanced prompts, engine profiles card; auto-save debounce (no Save button) for settings, immediate save for profiles — §4 |
| App tools | implemented | `conversation.created {conversationId, title}` from `create_conversation` refreshes the list and selects the new conversation — §9 |
| Voice controls (chat) | implemented | mic button, state indicator, barge-in indicator; sequenced `SetMicIntent(sequence, conversationID)` (empty ID Off); device selection, mic level and volume live in Settings → Audio — §8 |
| Journal window | implemented | separate Wails window (`/journal.html`; sidebar `Journal` + `Ctrl+Shift+L`): rotating `lily.log`/`.1` view, recording level (shared with stderr) vs `Show` display filter, search, follow/pause/rotation/snapshot states, keyboard listbox, detail pane, footer status — "Journal window (implemented)" |
| Startup error screen | implemented | `Lily cannot start` with the backend-init error text when `initBackend()` fails (e.g. production without bindings) — §2, §6 |

**Planned (not built yet):**

| Area | Status | Notes |
|---|---|---|
| Discord integration UI | planned | `features/integrations`, `IntegrationService` — §9 |
| OpenCode window | planned | future app tool/subagent with its own separate dialogue window (claudian-like), not an in-chat screen — §9 |

## 3. Chat screen (implemented)

- **Layout**: `ChatScreen` is `relative flex h-full min-h-0` — a `min-w-0 flex-1` chat column
  (header / `ErrorBanner` / `MessageList` / `Composer`) and, when `uiStore.statsPanelOpen`, the
  right `<aside id="stats-panel">` statistics panel: lazily loaded (`React.lazy`, `Suspense`
  fallback `StatsPanelFallback` receiving the same `layout` and overlay top offset — spinner +
  sr-only `Loading statistics…`). `ChatScreen` owns `useStatsPanelLayout(containerRef)` (initial
  `useLayoutEffect` measurement so first paint already has the right mode, then `ResizeObserver`;
  zero/hidden measurements ignored) and measures the header height for the overlay top; panel
  width comes from that hook (`relative h-full shrink-0` in normal/shrink; overlay `absolute
  right-0 bottom-0 z-30 shadow-xl` with inline `top: headerHeight`, header `relative z-40
  bg-background`, chat body `inert`), with a 6 px left-edge resize handle (§3 "Chat statistics").
  Layout modes by container width: **normal** when available (container − 360 px) ≥ 320 px →
  panel 320…min(640, container−360); **shrink** when available is 200–319 px → panel = available
  width, chat keeps 360 px; **overlay** when available < 200 px → right panel below the header,
  capped to the container; stored width is tightened only in normal mode and only while the panel
  is open (a closed panel never rewrites it when the window shrinks).
- **Header**: `h1` = active conversation title (truncated) or "Chat" when none. On the right,
  `VoiceIndicator` (§8), while streaming `StreamingIndicator`, and the statistics panel toggle
  button: lucide `ChartColumn`, ghost icon button, `aria-label`/`title` "Toggle dialogue statistics",
  `title` "Dialogue statistics", `aria-expanded={statsPanelOpen}`, `aria-controls="stats-panel"`.
  `StreamingIndicator`: three animated `primary` dots ("Lily is typing…"),
  `role="status" aria-live="polite"`, and outline `sm` button "Stop" → "Stopping…" disabled while
  the cancel call is in flight. Cancel calls `CancelGeneration`; terminal state is awaited via
  `reply.cancelled`, not assumed locally.
- **Error banner** (`ErrorBanner.tsx`): `role="alert"` strip under the header, destructive tint,
  error text + close button (`X`, `aria-label="Close error"`) clearing `chatStore.error`.
- **Message thread** (`MessageList.tsx`): scrollable `min-h-0 flex-1`; auto-scrolls to bottom on
  message change only if the user is within 120 px of the bottom. Wrapped in
  `div[role="log"][aria-label="Conversation messages"]`; `system` messages are filtered out.
- **Message bubbles** (`MessageBubble.tsx`): caption "You" / "Lily" above the bubble; user bubbles
  right-aligned in `primary`, assistant left-aligned in `muted`; `max-w-[85%]`, `rounded-2xl` with
  one small corner, `whitespace-pre-wrap break-words`.
  - **Assistant sound tags**: only assistant messages pass their text through `hideSoundTags`
    (`features/chat/soundTags.ts`, `useMemo`): known TTS tags (the union of
    `capabilities.soundTags` of `type === "tts"` engines in the profiles snapshot; empty when
    profiles are not loaded or no engine declares tags, so nothing is hidden) are matched
    literally and case-insensitively, longest first; the removed span leaves ASCII spaces/tabs
    collapsed to one space and leading spaces/tabs trimmed, trailing spaces/tabs trimmed only
    when the removed tag was at the end; newlines are never touched. While `status ===
    "streaming"`, a trailing `[fragment` that is a prefix of a known tag is hidden too. Empty
    state and typing dots are computed from the display text; a non-streaming message whose
    filtered text is blank while the raw text is not falls back to the raw text. Stored content,
    history and TTS input are unchanged; the filter is render-only and never mutates the store.
  - `pending`/`streaming`, empty display content → three typing dots (`aria-label="Typing"`, 1.2 s
    `pulse-dot`, 0.2 s stagger); with content → dots appended inline after the text.
  - `failed` → destructive border/tint + inline caption "Generation failed — please try again."; the
    concrete error is in the banner.
  - `cancelled` → muted caption "Generation stopped."; `completed` → plain bubble. No timestamps,
    avatars, copy or retry controls.
  - **Per-message statistics** (implemented, §3 "Chat statistics"): assistant messages with
    `stats != null` and status `completed`/`failed`/`cancelled` show a hover/focus meta trigger
    below the bubble and any inline caption (never for user messages, legacy messages without stats
    or while streaming); click expands the detail inline.
- **Composer** (`Composer.tsx`): bottom bar with border-top; a 40×40 `MicButton` on the left (§8),
  an auto-growing `Textarea` (rows=1, `min-h-10`, grows up to 160 px / `max-h-40`, then scrolls),
  the `ContextIndicator` (compact ring + token count, see "Chat statistics"), and a 40×40 primary
  icon button (`SendHorizontal`, `aria-label="Send message"`, textarea `aria-label="Message"`).
  `Enter` sends, `Shift+Enter` inserts a newline; whitespace-only input is not sent. The textarea
  and send button are disabled when there is no active conversation, until stored history is
  loaded (`messagesLoaded`), while sending or while streaming; the button is also disabled when
  trimmed input is empty. The mic button stays usable while streaming (mic on/off never blocks
  text). Placeholders: no conversation "Select or create a conversation first"; history loading
  "Loading conversation…"; history load failure "Conversation history failed to load — retry to
  send"; streaming "Lily is typing — wait for the reply or stop generation"; idle "Write a
  message… (Enter to send, Shift+Enter for a new line)".
- **Empty/loading/error states**: no conversation → "Select a conversation on the left or create a
  new one — then start chatting with Lily."; loading → "Loading messages…"; history load failure
  → alert (`role="alert"`) with `historyError` (or "Could not load this conversation.") and a
  "Retry" button (`retryLoadMessages`); empty conversation → "This conversation is empty — write
  the first message.".
- **Sidebar conversation list** (`ConversationList.tsx`): header "Conversations" + ghost "New"
  button (`Plus`, `aria-label`/`title` "Create conversation"). Items are full-width truncated
  buttons with `aria-current` for the active one; while a guarded conversation switch is waiting
  for the voice intent ack, the target row shows a `Loader2` spinner and sr-only "Switching…"
  with `aria-busy`; delete icon (`Trash2`, `aria-label="Delete conversation \"…\""`) appears on
  hover/focus-within only. Loading → "Loading…"; empty → "No conversations yet — create the
  first one.". New conversations get the fixed title "New conversation" and are selected;
  deleting the active conversation turns the mic off, clears the thread and selects the next one
  if any; deleting a pending switch target cancels that selection and restores the guard for the
  active conversation.
- **Optimistic send**: user message appears immediately; if `SendMessage` rejects, the optimistic
  copy is removed and the error goes to the banner. On success conversations are reloaded.
- **Streaming across screens/conversations**: the event subscriptions are app-level, so opening
  settings does not interrupt a reply. `applyReplyEvent` ignores events for non-active
  conversations; switching conversations clears `streamingMessageId` and loads stored messages (§10).
- **Voice turns in the thread**: `voice.transcript` for the active conversation appends an
  optimistic user message (ids prefixed `temp_voice_`, duplicate events deduped) and marks a voice
  turn; when the reply reaches a terminal `reply.done`/`reply.failed`/`reply.cancelled` event,
  `chatStore` reconciles the thread from `GetConversation` (replacing the temporary user message
  with the stored one); if the initial history fetch is still in flight, the reconciliation is
  deferred until that fetch settles, and snapshots never overwrite optimistic or live-streamed
  messages. Voice turns also stream through the same `reply.*` events.
- **App tools**: `conversation.created` starts selecting the new conversation before reloading
  the conversation list (`handleConversationCreated`: `selectConversation(event.conversationId)`
  then `loadConversations()`), in text and voice turns; the origin reply keeps streaming in its
  conversation.
- **Voice events**: `useVoiceEvents()` subscribes to `voice.state`, `voice.transcript`,
  `voice.interruption` and `voice.micLevel` at `App` level (§8).

### Chat statistics (implemented)

Per [ADR-0016](../decisions/0016-dialogue-statistics.md) (incl. its 2026-12-24 Amendment — charts and resizable panel) and [ADR-0020](../decisions/0020-per-message-statistics.md) (per-message Messages block and decision detail); implementation in
`features/chat/{MessageStats,ContextIndicator,StatsPanel,StatsPanelFallback,StatsCharts,StatsCommon,StatsBreakdownCards,StatsActivityCard,StatsListCards,StatsMessagesBlock,StatsOverallView,StatsProfileView,StatsResizeHandle}.tsx`,
`useStatsPanelLayout.ts`, `statsFormat.ts`, `statsSeries.ts`, `statsTheme.ts`, `components/ui/chart.tsx` (copied shadcn
Charts over `recharts`), `stores/chatStore.ts`, `stores/uiStore.ts`,
`lib/{backend,wailsBackend,mockBackend}.ts`, `styles/globals.css` (`--chart-1..6`). All copy is
English; the only chart dependency is `recharts` (`^3.11.3`, MIT) through the copied MIT-licensed
shadcn Charts component and it is loaded only with the lazy statistics panel; no modal, no separate
screen; nothing is summed across incompatible units (cost in USD is the only universal sum);
unknown values are hidden, shown as "—", or a muted "not reported" stub — never 0.

- **Per-reply meta line — hover/focus trigger, click to expand** (`MessageStats.tsx` in
  `MessageBubble.tsx`): rendered below an assistant bubble after any failed/cancelled caption
  only when `stats != null` and status is `completed`/`failed`/`cancelled`; never for user
  messages, legacy messages without stats, or while streaming. Trigger: ghost `<button>` in a
  `group/msg` container,
  `opacity-0 group-hover/msg:opacity-100 group-focus-within/msg:opacity-100
  focus-visible:opacity-100 [@media(hover:none)]:opacity-100`, forced visible while expanded; stays
  in the tab order (opacity, not display), `aria-expanded`, `aria-controls` (id from `useId`),
  chevron `aria-hidden` rotating when expanded, `focus-visible` ring. Collapsed line shows known
  segments joined by `·` in order: `~$0.0042` (only priced) · `1.2k in` · `512 out` · `42.3 tok/s` ·
  `2.1 s` (wall) · `1 tool` (only when > 0). Expanded inline panel (`rounded-lg border
  bg-background/60 p-2.5`, `<dl>` two-column grid, indented subset rows) with real `<h3>` section
  titles:
  - **Tokens**: Input; `of which cached` (+ hit %) only when cached > 0; Cache write only when > 0;
    Output; `of which reasoning` only when > 0; Total. Unknown → "—" with the footer "Token usage
    not reported by the provider." when no model step reported usage.
  - **Cost**: `Estimated cost (USD)` → `~$…` (or "Not priced"); breakdown footer
    `Input $… · Output $… · Cached $… · Cache write $…` (present fields only).
  - **Speed**: `Time to first token`; `Decode speed`; `Decode time` ("—" unless tokens known and
    decode time > 0); `Model calls`.
  - **Time**: `Model`, `Tools`, `Other` (`max(0, wall − model − tool)`), `Total (wall)`.
  - **Tools** (only when any): per tool name `N call(s) · <duration>` (+ `· N failed`).
  - **Context**: `Occupancy` = `20.4k / 128k tokens (16%)` with a thin muted bar when the window is
    set and tokens known; `—` when tokens unknown; "Window not set" when the stored window is 0.
  - **Model** (only when recorded): `openai-main · gpt-4o-mini`.
- **Context-occupancy indicator** (`ContextIndicator.tsx` in the composer between the textarea and
  Send): value = last model step of the last assistant reply with stats (`prompt + completion`
  provider-reported tokens vs the stored `context_window` captured at request time), from
  `Conversation.context` and merged live on terminal `reply.*` events (`chatStore`). A 14 px SVG
  ring (stroke `currentColor`, arc = `used/window`, neutral `text-muted-foreground`, `text-destructive`
  at ≥ 90%) followed by the token count in thousands (`20k`, `3.4k`, below 1k `840`, ≥ 1M `1.2M`,
  `tabular-nums`, `text-xs text-muted-foreground`) — a ghost `<button>` with `aria-label` and
  `title` "Context: 20.4k of 128k tokens, 16%. Open statistics" (window unset: "Context: 20.4k
  tokens (window not set). Open statistics"); click opens the statistics panel if closed and
  selects **Overall** (`openStatsPanel("overall")`); hover accent + `focus-visible` ring.
  States: no assistant reply with stats yet, unknown occupied tokens, or invalid value → hidden
  (`null`); window unset (0) → token count text only, no ring, click still opens the panel;
  streaming → shows the last completed reply dimmed (`opacity-70`) and appends "Updates when the
  reply finishes." to the label; failed/cancelled reply with reported last-step tokens → shows
  those values; a terminal event whose stats have no reported context tokens clears the value
  (`contextAfterTerminal` → null); multi-model dialogue → last reply's model and its stored window.
- **Right statistics panel — lazy-loaded, resizable, chat screen only** (`StatsPanel.tsx` in
  `ChatScreen.tsx`): `ChatScreen` imports the panel with `React.lazy` and renders it inside
  `Suspense` (fallback `StatsPanelFallback.tsx`) only while `statsPanelOpen`; both children
  receive `layout` from `useStatsPanelLayout(containerRef)` in `ChatScreen` (`useLayoutEffect`
  initial measurement + `ResizeObserver` on the chat container; ignores zero/hidden
  measurements) and the measured header height as `overlayTop`. The fallback uses the same
  panel classes (`relative h-full shrink-0`; overlay `absolute right-0 bottom-0 z-30 shadow-xl`
  with inline `top`) and shows a spinner + sr-only `Loading statistics…`. The panel is
  `<aside id="stats-panel" aria-label="Dialogue statistics">` with inline width (`flex min-h-0
  min-w-0 flex-col border-l`; `bg-card/40` in normal/shrink, `bg-card` in overlay; normal/shrink
  `relative h-full shrink-0`; overlay
  `absolute right-0 bottom-0 z-30 shadow-xl` with inline `top: headerHeight`, so the panel
  starts below the chat header; the header becomes `relative z-40 bg-background` and the chat
  body gets `inert={overlay}` while overlaying), inner column `overflow-x-hidden
  overflow-y-auto`, a sticky header ("Dialogue statistics" `h2` + close `X` "Close statistics" +
  scope `Select`) and a scrolling body. The header toggle (next to
  `VoiceIndicator`/`StreamingIndicator`, lucide `ChartColumn`, ghost icon button,
  `aria-label`/`title` "Dialogue statistics"/"Toggle dialogue statistics", `aria-expanded`,
  `aria-controls="stats-panel"`) opens/closes it.
  Collapsed by default on every start; `statsPanelOpen`, `statsPanelSelection` and
  `statsPanelWidth` live in `uiStore` for the session only (never in `localStorage`); the scope
  resets to Overall on a conversation switch and the panel component is remounted per
  conversation. Recharts and the chart components exist only in the lazy panel chunk (bundle
  check: main ~159 kB gzip, stats chunk ~140.64 kB gzip).
  - **Layout modes** (`useStatsPanelLayout.ts`, measured on the chat container; `available =
    container − STATS_PANEL_MIN_CHAT_WIDTH (360)`): **normal** when unmeasured or `available ≥
    320` (container ≥ 680 px) — width = `clamp(preferred, 1, min(640, floor(available)))`, min
    320 (or capped max), and a stored width above the capped max is tightened in `uiStore` only
    while the panel is open (closed panel never rewrites the user's width); **shrink** when
    `available` is 200–319 (container 560–679 px) — width = `min(preferred, floor(available))`
    so the chat keeps 360 px, stored preference untouched; **overlay** when `available < 200`
    (container < 560 px) — panel is `absolute right-0 bottom-0 z-30 shadow-xl` with inline `top:
    headerHeight` (below the chat header; header stays visible and interactive, chat body
    `inert`), width = `min(preferred, min(640, containerWidth))`, min = min(320, max), stored
    preference untouched.
  - **Resize handle** (`StatsResizeHandle.tsx`): 6 px (`w-1.5`) strip on the panel's left edge
    (`absolute inset-y-0 left-0 z-20`) — `role="separator"`, `aria-orientation="vertical"`,
    `aria-label="Resize statistics panel"`, `aria-valuemin`/`aria-valuemax`/`aria-valuenow`
    (mode-resolved bounds), `aria-valuetext="<width> pixels"`, `tabIndex={0}`,
    `cursor-col-resize`, a thin indicator shown on hover/focus/drag,
    `title="Drag to resize · double-click to reset"`. Pointer drag uses pointer capture (drag left
    widens) and sets `user-select: none` + `col-resize` on `body` until release/cancel/lost
    capture/unmount. Keyboard: ArrowLeft widens / ArrowRight narrows by 16 px (Shift: 32 px),
    Home → min, End → max; double-click resets toward 360 within the mode bounds; callbacks fire
    only when the clamped width changes. Preferred width is session-only; bounds — min 320 px
    (`STATS_PANEL_MIN_WIDTH`), default 360 px (`STATS_PANEL_DEFAULT_WIDTH`), max 640 px
    (`STATS_PANEL_MAX_WIDTH`), capped at `available` in normal mode and at the container in
    overlay mode; only normal mode tightens the stored value.
  - **Focus restoration**: profile selection is autofocus-gated (`autoFocusBack` prop on
    `ProfileView` is set true only on user-initiated selection — scope selector changed to a
    profile, or a profile row clicked — and false on back), so resolving a stored selection after
    async load does not steal focus; the "All statistics" back button receives focus on that
    user-initiated selection, going back to Overall moves focus to the scope selector trigger,
    and closing the panel returns focus to the chat-header toggle; when overlay mode turns on
    while focus is inside the chat body (or on `body`), focus moves to the header toggle so the
    close/toggle affordance stays reachable while the chat body is `inert` (the header stays
    interactive).
  - **Scope selector** (`Select`, `aria-label="Statistics scope"`): **Overall** first, then one
    entry per `ProfileUsage` snapshot labelled `LLM · openai-main · gpt-4o-mini` / `STT · …` /
    `TTS · …` / `Decision · …` (deleted or renamed profiles still appear from their records; a
    missing selected profile falls back to Overall).
  - **Charts and palette**: Recharts through the copied shadcn Charts component `chart.tsx`
    (`ChartContainer`/`ChartConfig`, `ChartTooltip`/`ChartTooltipContent`, `ChartLegend`): a 52 px
    radial context ring, single-row stacked share bars (occupancy, cost by profile, token
    composition, time split, outcomes, profile tokens), the per-reply activity histogram and the
    context-growth area sparkline; CSS `MiniBar`s stay for list-row share affordances. Colors come
    from the `--chart-1..6` tokens in `globals.css` (`:root` light, `.dark` overrides, mapped in
    `@theme inline` as `--color-chart-N`) via `ChartConfig` (`var(--chart-N)`, plus `--muted` and
    `--destructive`); kind mapping is fixed (LLM 1, STT 2, TTS 3, Decision 4, Tools 5). Chart
    animations are off. `ShareSegment.displayValue` keeps clamped bars honest: the occupancy "Used"
    segment bar is clamped to the window while its tooltip/`aria-label` show the actual used count
    (over-100% case). **Chart accessibility**: each Recharts SVG carries `role="img"` + a
    descriptive `aria-label` directly on the SVG (`RadialBarChart`/`AreaChart`/`BarChart`) with
    `accessibilityLayer={false}` (no `role="application"`, no extra chart tab stop, no
    `aria-hidden` wrapper around the SVG); the ring's center label span is `aria-hidden`; semantic
    legend/stat rows and summary text carry the values; the sparkline label covers first/latest,
    trend, window, plotted count and gaps (`connectNulls={false}`, gaps never bridged; when the
    series has any gap, `dot` renders small 2 px dots (r 2) so isolated known points stay visible;
    card caption "Plotted X of Y replies with context data; unreported replies are gaps, not
    bridged." when some are unreported).
  - **Overall view** (only tiles/cards with data render): *Context hero* when context is known
    from `chatStore.context` or the last reply with reported context tokens — 52 px ring, `used /
    window` tokens, `N% used` (or "Window not set"), `Cache hit xx.xx%`, caption "Last reply
    context occupancy"/"Tokens used in the last reply", Used/Free occupancy bar (used bar clamped
    to the window, tooltip/label report the real used tokens when over 100%; ring destructive
    at ≥ 90%); **KPI tiles** (`grid-cols-[repeat(auto-fit,minmax(min(140px,100%),1fr))]` so tiles
    never overflow a narrow shrink/overlay panel) — Estimated cost
    (`~$…` or "Not priced" + unpriced note/"from engine profile prices"), LLM tokens (`in … · out
    …`), Decode speed (`N.N tok/s`), Avg TTFT, LLM calls (+ model time); *Estimated cost* card —
    priced total, stacked bar by priced profile, rows with share/USD, unpriced calls excluded and
    noted, footnote "Estimated from prices in Engine profiles (USD). Subscriptions and local
    endpoints may not bill per token."; *Tokens (LLM)* card — stacked composition Uncached input /
    Cached input / Cache write / Output with shares and values, reasoning sub-row under Output,
    cache hit in the header, "Reasoning tokens are included in output." (or "Token usage not
    reported by the provider."/"No token usage recorded."); *Time split* card (non-zero kinds
    only: LLM model, Tools, STT, TTS first audio, Decision); *Outcomes* card (only when
    failed/cancelled > 0); *Activity* card (per-reply histogram of the last 48 replies with
    stats — `Peak … · Last …`, metric availability, kind legend and context sparkline are computed
    over that last-48 visible window; metric toggle Tokens/Cost/Speed shown only for metrics that
    have data — `role="group"` + `aria-pressed`; "Per-reply <metric> · N replies with
    stats"/"Last n of N replies with stats" (counts are stats-bearing replies) and "Peak … · Last
    …"; SVG `aria-label` states metric, window, peak, last and
    not-reported count; custom tooltip with `Reply #N` (true assistant-reply ordinal from the
    id→index map over all assistant replies, stats-less ones included), non-completed status,
    tokens, cost, decode speed, wall time, profile · model; unknown values render a muted
    stub and add "<metric> not reported" to the legend; kind legend when several kinds; *Context
    across replies* sparkline when ≥ 2 replies in the window reported context tokens, gaps
    unbridged with dots on a gapped series, heading adds "(last 48)" when truncated, caption
    "Plotted X of Y replies with context data; unreported replies are gaps, not bridged." when
    some are unreported);
    *Profiles* list — rows are clickable buttons (`aria-pressed`) that
    select the profile view (active row highlighted; share mode cost → tokens → calls; value,
    share bar and detail line; snapshot/deleted profiles still listed; falls back to a *Models*
    list when `profiles` is empty); *Tools* card (per-tool from message stats: count, share bar,
    time, failed; falls back to overall Calls/Failed/Time); *Speech to text* / *Text to speech*
    cards (when present); *Decision model* card (Calls, Tokens or "—", Time; footer "Cost included
    in the total.").
  - **Profile view** (`StatsProfileView.tsx`): "All statistics" back button (`ArrowLeft`) to
    Overall (receives focus when `autoFocusBack` is true — user-initiated profile selection only,
    never on a stored selection resolved after async load); kind glyph + label and `profile ·
    model` (or "—"); kind-appropriate KPI tiles (Calls/Requests/Phrases with outcome note, tokens
    in/out, decode speed, Avg TTFT, Time; audio input/time; characters/audio produced/first-audio
    latency; Estimated cost + unpriced note); *Tokens* composition card with cache hit and
    reasoning footnote for `llm`/`decision`; unpriced/estimate footnotes.
  - **Messages block** (`StatsMessagesBlock.tsx`, per [ADR-0020](../decisions/0020-per-message-statistics.md)): a `SectionCard` "Messages" (icon `MessageSquare`, header count "N message(s)" once loaded) shown in **both** the Overall view (last, after the Decision model card) and every profile view (after the cost footnotes). One accordion per message in chronological order (top-down); messages without reply stats and without metered groups are omitted. Accordion semantics: a `<button>` inside an `<h4>` with `aria-expanded` and `aria-controls` (body id from `useId`), chevron `aria-hidden`, collapsed by default; the open body is `role="region"` with the accessible name "Message <id> statistics". Header: message id on the left (mono, truncated, `title` = full id) and the local sent date-time `YYYY-MM-DD HH:mm:ss` on the right (`<time dateTime>`, `tabular-nums`, muted). Body: the message text (assistant text with known TTS sound tags stripped via `hideSoundTags`; raw text restored if stripping leaves it blank; "No text." when empty; failed/cancelled messages rendered in muted style), then one section per `(kind, profileId, model)` group with a `KindGlyph` + `formatModelRef` heading:
    - `llm` — the shared `MessageStatsDetail` (`framed={false}`, heading level `h6`) when the message has reply stats; otherwise compact group rows (Calls, Tokens, Avg TTFT, Time, Estimated cost, unpriced note, "Reply detail not recorded.").
    - `stt` — Requests (with outcome note), Audio input, Time, Estimated cost + unpriced note.
    - `tts` — Phrases, Characters, Audio produced, First-audio latency, Time, Estimated cost + unpriced note.
    - `decision` — one item per decision call: a meta line (`recordId · occurredAt · outcome · duration · tokens · cost · Effective: … · Fallback: …` via `formatDecisionCallMeta`), a parsed summary (Model choice, Confidence vs threshold, Probabilities, Refusal, Model, Provider, Response ID; omitted when all absent), and the raw provider response pretty-printed in a scrollable `<pre>` (`formatPrettyJson`, raw fallback when unparseable); "No provider response recorded for this call." when no response/decisions were stored. Group totals are shown only when no per-call records exist.
    - Scope: **Overall** shows every group; a **profile view** shows only groups matching the selected `(kind, profileId, model)` and shows the reply detail only when the reply's `profileId`/`model` match the selected `llm` profile. Records with no message or an unknown id appear under **Unattributed calls (N)** (count = calls; same per-group accordions, header = kind glyph + `formatModelRef` label and outcome counts).
    - The accordion list sits in a bounded scrollable sub-panel (`max-h-80`, ~320 px, `overflow-y-auto overscroll-contain rounded-md border bg-background/40 p-1.5 pr-2`, padding keeps focus-visible rings visible) so the panel never grows without limit; expanded accordions (including decision JSON) scroll inside it, while the card header, loading/error/empty states and the Unattributed calls section stay outside.
    - States: loading "Loading messages…" (spinner, `role="status"`), error text (`role="alert"`) + outline "Retry", empty "No messages with statistics in this scope yet."; the block loads independently of the summary, so a message-list failure never hides the Overall/profile totals. Open state is component-local (not persisted).
  - **Data lifecycle**: `getDialogueUsage(conversationId)` and `getDialogueMessages(conversationId)` (own request sequence guard) on open and when the active conversation changes, with a 500 ms debounced refresh while open on terminal `reply.*` events of the active conversation and on `voice.state` transitions to `listening`/`idle` (voice calls finished); stale responses are ignored. Summary states: loading `Loading statistics…` (`role="status"`, spinner) → error text (`role="alert"`) + outline "Retry" → no conversation `No conversation selected.` → empty `No usage recorded for this dialogue yet.` (legacy conversations) → Overall / Profile views. No manual refresh button beyond Retry; the Messages block has its own loading/error/Retry states.
- **Chart honesty**: charts are display-only over backend-reported values; tiles/cards without
  data are omitted; unknown values are hidden, "—", or a muted "not reported" stub (never 0);
  unpriced calls are excluded from cost and noted; every cost is labelled an estimate; tokens,
  audio and characters are never summed across kinds; unknown-metric bars use a muted stub (never a
  zero-height claimed value).
- **Live while streaming**: only the existing `StreamingIndicator`; no live token counters or live
  tok/s; the context indicator keeps the previous value (dimmed) and the panel shows the last
  completed values. Per-step timeline is P2.
- **Accessibility**: trigger, ring, header toggle, close, profile rows, back button, message
  accordion headers and activity metric toggle are real buttons with visible focus rings;
  `aria-expanded`/`aria-controls` on the meta trigger, the header toggle and the message
  accordions (open body `role="region"` with an accessible label); the Messages block uses real
  `<h4>` accordion headers and `<h5>`/`<h6>` inside; open accordion state is local and
  keyboard reachable; profile rows expose `aria-pressed`; the ring has `aria-label` +
  `title` and an `aria-hidden` SVG; charts put `role="img"` + descriptive `aria-label` directly
  on the Recharts SVG (`RadialBarChart`/`AreaChart`/`BarChart`) with `accessibilityLayer={false}`
  (no `role="application"`, no chart tab stop, no `aria-hidden` wrapper around the SVG); the ring
  center label span is `aria-hidden`, semantic rows/summary/caption text carry the values, and
  the sparkline label includes first/latest, trend, window, plotted count and gaps; the resize
  handle is a focusable `role="separator"` with `aria-orientation="vertical"`,
  `aria-valuemin/max/now` and `aria-valuetext="<width> pixels"`; focus restoration: profile
  selection → "All statistics" back button, back → scope selector trigger, close → chat-header
  toggle (autofocus gated to user-initiated selection via `autoFocusBack`); in overlay mode the
  chat body is `inert` and the header stays above the panel (`z-40`), with focus moved to the
  header toggle when overlay turns on while focus was in the body/`body`; section headings are real
  `<h3>`/`<h2>` (messages block `<h4>`, groups `<h5>`, detail `<h6>`); loading is `role="status"`,
  errors `role="alert"`; numbers are not `aria-live`.
- **Mock parity** (`VITE_BACKEND=mock`): deterministic per-reply stats (`/fail` partial time
  without usage, `/slow` with a tool step, `/tags` priced LLM with cache write/reasoning, cancelled
  replies with measured time), per-conversation derived usage records (LLM + tool + STT + TTS +
  decision, including an unpriced case) returned by `getDialogueUsage`, and per-message statistics
  (`getDialogueMessages`: seeded per-message groups, live voice attribution of STT/TTS/decision
  records to messages, a decision call with an answer snapshot + raw response JSON, and an
  unattributed record); cost/aggregation mirrors Go.

## 4. Settings screen (implemented)

Layout: a full-height flex column — a scrollable area with a centered column (`max-w-4xl`, 896 px)
and a sticky status footer pinned below it on every tab. Header: "Settings", subtitle "Changes
are saved automatically and apply to the next message or voice turn.". Below the header a
`Tabs` bar (`TabsList`): **Model**, **Audio**, **Voice**, **Engine profiles** (default tab
`model`). The Model and Voice triggers show a small destructive dot (`TabErrorDot`, sr-only
"(has validation errors)") while their fields are invalid. Settings edits are auto-saved 300 ms
after the last change (no Save button); profile create/edit/delete and secret set/clear are
immediate calls and show their own inline statuses. The Engine profiles tab keeps its content
mounted (`TabsContent forceMount`, `hidden` when inactive) so in-progress profile forms and
secret inputs survive switching tabs.

- **Footer** (sticky below the scroll area, `role="status" aria-live="polite"`): status left;
  outline "Retry" button on the right when an error is shown and no save is in progress.
  Priority: saving/pending → spinner + "Saving…"; error → destructive truncated clickable text
  (click dismisses, full text in `title`); any invalid field → "Fix invalid fields to save";
  saved → check icon + "Saved"; else empty. Edits are debounced 300 ms
  (`SETTINGS_SAVE_DEBOUNCE_MS`), saved in serialized batches (latest value wins), and flushed when
  leaving the screen or on `beforeunload`. Invalid values are not sent; the form re-syncs from
  re-read `GetSettings()` after saves without overwriting values edited meanwhile.
- **Screen states**: first load → centered spinner "Loading settings…"; load failure with no data
  → error text (or "Could not load settings.") + outline "Retry".

### Model tab (implemented)

Card "Default model", description "LLM profile, system prompt and default generation parameters.".

- **LLM profile**: `Select` ("LLM profile", placeholder "Select a profile"); options show
  `profile.model || profile.id` with endpoint as muted suffix. The profile list comes from the
  profiles snapshot (`ProfilesService.GetProfiles()`); empty list → "No profiles configured — "
  followed by an inline link button "open Engine profiles".
- **Context window** (read-only row): a bordered muted box with label "Context window" and hint
  "Set on the LLM profile (context_window); conversation history is trimmed to fit."; on the right
  the value `${window} tokens` or, when the selected LLM profile has no positive
  `params.context_window`, "Not set — conversation history is not trimmed", plus a link button
  "Open Engine profiles". It reads `params.context_window` from the selected profile in the
  profiles snapshot (not from engine capabilities) and switches to the Engine profiles tab.
- **System prompt**: `Textarea` (4 rows), placeholder "Define how Lily should behave…".
- **Generation params**: fieldset "Generation parameters" with note "Leave a field empty to keep
  the parameter unset (null) and use the backend default; 0 is an explicit value.". Values are
  edited as strings in a 2-column grid (`sm:grid-cols-2`); empty field → `null` in the update
  request, `0` is sent explicitly. `GetSettings` returns materialized defaults, so fields show
  numbers on load; only `seed` is nullable (`""` when null).

| Field | Rule | Hint / key error |
|---|---|---|
| Temperature | 0…2 | "0 — precise, 2 — creative" |
| Top P | (0…1] | "Probability mass of tokens"; "Value must be greater than 0" |
| Top K | integer ≥ 0 | "0 — no limit" |
| Max tokens | integer ≥ 1; with a context window also `≤ floor(window / 4)` | "Reply length limit"; "At most N (a quarter of the W-token context window)" |
| Presence penalty | −2…2 | "Penalty for topics already mentioned" |
| Frequency penalty | −2…2 | "Penalty for frequent repetitions" |
| Seed | integer | "Reproducible replies" |
| Stop sequences | comma-separated, ≤ 4 | placeholder "For example: STOP, END"; hint "Stops generation on substrings, comma-separated (up to 4)." |

Validation runs live before sending: "Enter a number", "Whole number required", "Number is too
large" (safe-integer limit), "Minimum N", "Maximum N", "At most 4 sequences", and the context
window limit (using the backend's materialized default `2048` when Max tokens is empty). Invalid
fields get `aria-invalid` and replace their hint with the error via `aria-describedby`; the footer
shows "Fix invalid fields to save" and the Model tab shows an error dot.

### Audio tab (implemented)

Single card `AudioSettingsSection`: title "Audio devices", description "Microphone and speaker
selection, input level test and output volume.". When voice status is loaded and not usable
(`available=false`, or the device probe reports `available=false`), a muted line reads "Voice is
unavailable in this build; audio devices cannot be listed.", the selectors and the meter are
disabled, and the meter hint reads "Microphone test is unavailable.".

- **Microphone (input)** and **Speaker (output)**: two `Select`s side by side (`sm:grid-cols-2`).
  The first item is "System default" (value `""`); device options are the device name, with
  " (default)" appended for the default device. A saved ID that is not in the list adds a
  synthetic option "Unavailable device — select another" (or "Loading devices…" before the first
  load settles) so the saved value stays visible and selectable to another device. Hints:
  "Applies the next time you turn the microphone on." (input) and "Applies to the next voice
  reply." (output). Device-list errors show the error text + "Retry". Changing a selector queues
  the debounced settings save (`selectAudioInputDevice`/`selectAudioOutputDevice`).
- **Microphone level**: label "Microphone level" and a horizontal meter
  (`role="meter"`, `aria-labelledby`, `aria-valuemin=0`, `aria-valuemax=100`,
  `aria-valuenow=<rounded level × 100>`), filled by `voice.micLevel` (`voiceStore.micLevel`,
  0..1) with a 100 ms width transition. The hint below reads "Microphone is picking up sound."
  when the rounded level is above 3%, otherwise "Speak to test the microphone." (or "Microphone
  test is unavailable." when audio is unusable). A monitor/start error replaces the hint with a
  destructive `role="alert"` line and a "Retry" button that starts the monitor again; the meter is
  dimmed while an error is shown.
- **Output volume** (separated by a border): label "Output volume" with the numeric `N%` value;
  `Slider` 0–100% mapped to `playbackVolume` 0..1, step 1. It calls `VoiceService.SetVolume`
  immediately (live playback) while persistence goes through the debounced settings save; hint
  "Applies to playback immediately and is saved automatically." (or "Live playback is unavailable
  in this build; the value is still saved." when `available=false`).
- **Monitor lifecycle**: on mount the tab loads `GetAudioDevices()`; once loaded and audio is
  usable it calls `StartMicMonitor(currentInputDevice)`. Changing the input device or pressing
  Retry starts the monitor again (start supersedes the previous monitor in Go; no stop→start
  race). Leaving the tab (unmount) or audio becoming unusable calls `StopMicMonitor()`.
- **Device list source**: `VoiceService.GetAudioDevices()` → `{available, inputs, outputs}` with
  `{id, name, isDefault}` items; `wailsBackend` normalizes missing fields and returns
  `{available: false, inputs: [], outputs: []}` without voice bindings.

### Voice tab (implemented)

Two cards:

**Speech** — description "Speech recognition and speech synthesis. Changes apply to the next
voice turn.". Fields:

- **STT profile** and **TTS profile** selects side by side (`sm:grid-cols-2`): options come from
  the profiles snapshot (`type: "stt"` / `"tts"`), show `model || id` with endpoint as muted
  suffix; the first item is "None (not selected)" mapping to an empty id; empty lists show "No
  profiles configured — open Engine profiles" with the tab link.
- **TTS voice**: free-text input `ttsVoice` (placeholder "Engine default", max 100 characters,
  validation "At most 100 characters"; hint "Free-text voice name for the TTS provider; leave
  empty to use the engine or profile default."). No voice list from the provider yet.
- **Phrase length limit**: directly after the TTS voice field, a `Slider` `ttsPhraseLimitRunes`
  (label "Phrase length limit", min 20, max 1000, step 10, default 120) with a live readout
  `<N> characters`; hint "Soft limit: Lily waits until at least this many characters of a reply
  are buffered, then speaks up to the next sentence boundary. Lower speaks sooner in shorter
  phrases; higher gives longer phrases with more delay. Applies from the next reply." The hint is
  linked with `aria-describedby`, and the shared `Slider` primitive forwards `aria-describedby` to
  its Thumb. It auto-saves through the existing 300 ms debounce/batch (no Save button) and applies
  from the next voice reply (an in-flight reply keeps its splitter) ([ADR-0018](../decisions/0018-tts-phrase-limit.md)).

**Interaction** — description "Voice barge-in, noise suppression and the interruption decision
model.". Fields:

- **Voice barge-in (hands-free)**: `Switch` `bargeIn` (default off until the manual hardware
  smoke gate), hint "Lets you interrupt Lily while she is speaking — works with speakers or
  headphones. Lily cancels her own voice from the microphone; turn off for half-duplex if she
  still interrupts herself. A headset's hardware mute switch isn't visible to Lily, so barge-in
  cannot work while muted.". Linear echo cancellation is always on with the microphone and has no
  off switch ([ADR-0013](../decisions/0013-echo-cancellation.md)).
- **Noise suppression**: `Switch` `noiseSuppression` (default on), hint "Suppresses background
  noise and Lily's residual echo from the microphone."; right below it a `Slider` "Noise
  suppression level" (`noiseSuppressionDb`, 0–40 dB, step 1, default 15) with the current value
  shown as `<db> dB`, disabled while the switch is off, and hint "Maximum attenuation 0–40 dB;
  higher values suppress more but may make interrupting harder.". Only these two controls exist
  (no Auto mode, filter/guard or barge-in threshold tuning); changes auto-save with the same
  300 ms debounce and apply live to the echo preprocessor; turning the switch off leaves linear
  echo cancellation running.
- **Decision model (interruption arbiter)**: `Select` over **decision** profiles only
  (`type: "decision"`); first item "None (no arbiter; yield immediately)". Helper text: "Optional
  decision model that picks yield, continue or retort when you speak during playback; retort
  replies are written by the main LLM with the retort prompt under “Decision and retort prompts
  (advanced)”. Empty = Lily yields immediately. Used when voice barge-in is on.". Empty list →
  the same "open Engine profiles" link hint.
- **Decision and retort prompts (advanced)**: a `Collapsible` (collapsed by default) whose
  trigger is an outline full-width button with "Decision and retort prompts (advanced)" and a
  chevron. Expanded content:
  - **Built-in decision prompt**: read-only `<pre>` (scrollable, monospace) showing
    `arbiterDefaultPrompt` from `GetSettings()` (fallback "Built-in prompt is provided by the
    backend.").
  - **Custom decision prompt (replaces built-in)**: `Textarea` `arbiterSystemPrompt` (placeholder
    "Leave empty to use the built-in prompt shown above", max 8000 characters, validation "At
    most 8000 characters"), "Reset to default" button (disabled when empty) setting it to `""`;
    hint "Outcome choices yield / continue / retort stay fixed; custom text replaces the built-in
    prompt. Only used when a decision model is selected.".
  - **Built-in retort prompt**: read-only `<pre>` showing `arbiterRetortDefaultPrompt` (fallback
    "Built-in retort prompt is provided by the backend.").
  - **Custom retort prompt (appended to the main LLM system prompt for retort replies)**:
    `Textarea` `arbiterRetortPrompt` (same length rule/placeholder), "Reset to default"; hint
    "Used only for retort replies; yield replies use no instruction and continue replies are
    queued. The prompt is transient and is not stored in the conversation.".

Invalid fields on the Voice tab make the Voice trigger show an error dot and the footer show
"Fix invalid fields to save".

### Engine profiles card (implemented)

Fourth tab, still titled "Engine profiles", description "Configure LLM, STT, TTS and decision engines
and their API keys. Profiles and keys apply to the next message or voice turn.", with an "Add
profile" button in the header. Content:

- **Groups**: sections "LLM profiles", "STT profiles", "TTS profiles", "Decision profiles" (empty
  hints "No <kind> profiles yet."). Each profile row shows `id`, a secret badge derived from the
  read-only key name (text `Key: env|.env|keyring|none`, i.e. `Key: <short source>` when
  `hasSecret` and `Key: none` otherwise; tooltip `Key <ref>: <source label> (stored in keyring)`
  when the key is in the keyring and `Key <ref>: <source label>` otherwise), engine display
  name/id, endpoint, model, the derived secret key name (`LILY_<TYPE>_<ID>`), Edit and Delete buttons. Delete uses an
  inline confirmation ("Delete this profile? Delete / Cancel"); a backend "in use" error
  (`ErrProfileInUse`) is shown next to the confirmation and the profile is not removed. A
  successful delete also removes the profile's derived keyring credential in Go (best-effort;
  env/`.env` entries with that name stay untouched). Loading shows "Loading profiles…"; load
  errors show the error + Retry.
- **Profile form** (`ProfileForm`, inline): Type select (LLM/STT/TTS/Decision; disabled in edit
  with hint "Type and ID cannot be changed after creation."), Profile ID (unique within the type;
  pattern `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`; the id and type determine the secret key name),
  Engine select from descriptors of the type (describe hint "DisplayName (id): description"; a
  saved profile whose engine is not registered shows `<engine> (not registered)`), Endpoint, Model,
  the read-only key name section and the API key section, then engine parameters. There is **no
  Secret reference input**; the key name is derived and shown read-only in both create and edit
  modes as type/id are entered (`LILY_<TYPE>_<ID>`; key section appears once the id is valid)
  and keys are entered per profile. If the selected engine has no descriptor in the snapshot, the
  form keeps existing parameters, shows `Engine descriptor unavailable for "<engine>"; existing
  parameters are preserved and saving is disabled.` (edit) or `Engine descriptor unavailable for
  "<engine>"; select a registered engine.` (create), and disables the Save/Create button.
  Decision profiles show endpoint placeholders like `https://openrouter.ai/api/v1` and
  model `typesafe/jev-1.14`. "Profile saved." on success; backend validation errors (including
  derived-reference collisions) appear inline under the form.
- **Engine parameters**: rendered from `EngineDescriptor.params` when non-empty — string/number/
  integer inputs (min/max/step from the spec, integer step 1), boolean `Switch` (default `false`
  from the schema, no unset/tri-state; sent explicitly as `true`/`false`), enum `Select` (optional
  empty item: `Default (<value>)` when the schema has a default, otherwise `Not set`), labels
  with required `*`, help text, live validation (`Required`, `Enter a
  number`, `Whole number required`, `Number is too large`, `Minimum N`, `Maximum N`, `Unsupported
  value`); defaults are prefilled from the schema; the backend validates the final values.
  Optional price params (USD; `price_input_per_mtok`/`price_output_per_mtok` for LLM/decision,
  cached/cache-write for LLM, `price_per_minute` for STT, `price_per_mchar` for TTS) are ordinary
  optional number fields (min 0, no default, prefilled empty) with their help "Leave empty if you
  do not know the price; unpriced calls show no cost." / "Optional; empty = same as input price.";
  empty stays omitted on save (unpriced), `0` is saved as free.
- **API key (write-only)**: the profile's key name is derived from its type and id
  (`LILY_<TYPE>_<ID>`) and shown read-only; a password input (placeholder "New value for <ref>")
  with Set/Replace and Clear buttons and helper text "Write-only value, never shown again after
  saving. Stored under the key name `<ref>`." is shown per profile (also in create mode once the
  derived name is valid). A status pill shows the source
  ("From environment", "From .env", "Stored in keyring", "Not set"). If the keyring is unavailable
  (from the snapshot-level `keyringAvailable` probe, which works on a fresh install with zero
  profiles): notice "Keyring is unavailable; the key is read from environment or .env only." and the
  input/buttons are disabled. If env/`.env` provides the key: a notice that it overrides the
  keyring and saving here will not change the effective key while `<ref>` is set externally.
  Inline "Key stored."/"Key cleared." statuses; Set/Replace is disabled for an empty value, Clear
  is disabled unless `keyringStored`. Old generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`)
  are not read for profiles; users enter keys per profile or set the derived env/`.env` name.

## Journal window (implemented)

Grounded in [ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md), [frontend.md](../standards/frontend.md) ("Journal window (implemented)") and product decision 33. Implemented in `frontend/journal.html`, `frontend/src/journal/main.tsx` and `frontend/src/features/journal/**`; it is a **separate window**, not a screen of the main app.

**Window model and entry.** A named Wails window `"journal"` (`Title: "Journal — Lily"`, URL `/journal.html`, second Vite entry) opened idempotently: an already-open window is restored and focused; closing it destroys it and a later open creates a new one. Default 1040×720, minimum 640×420, clamped to the primary work area (centered unless saved bounds carry a position). Bounds are remembered in `localStorage` `lily.journal.bounds` by the window itself (debounced 300 ms on resize/focus/blur and flushed on `beforeunload`) and read by the main window before `OpenJournal`; the main window's `Journal` sidebar item (below a divider) and the global `Ctrl+Shift+L` shortcut are the only entry points. Closing the main window quits Lily even while the Journal is open; closing the Journal does not quit. Theme follows `lily.theme` (`dark` unless `"light"`), applied before mount in `journal.html` and kept in sync through the `storage` event; no theme toggle. The Journal adds no Wails events; it polls.

**Layout** (`flex h-dvh flex-col overflow-hidden bg-background text-foreground`):
1. **Header** (`JournalHeader`, `shrink-0 border-b bg-card/20 px-4 py-3`): `h1` "Journal" + size line (`X of Y` of the 25 MiB cap, e.g. `1.2 MiB of 25 MiB`; ` — rotates soon` at ≥ 95%), the log path in `font-mono text-xs` truncated in the middle to 72 characters (full path in `title`), the `Log file` select (`Current log (lily.log)` / `Previous log (lily.log.1)`, the previous option disabled when no backup exists), buttons `Copy` (visible raw records, disabled at 0, title `Copy N visible records`) and `Open file location` (title "Open the log file location"), and an inline copy notice (`role="status"` polite: `Copied N records` / `Copied record` / `Copied raw line`; `role="alert"` destructive: `Could not copy to clipboard.`, `Could not open the log file location: …`; copied notices clear after 2 s, errors after 5 s).
2. **Controls** (`JournalControls`, `border-b bg-card/10 px-4 py-2.5`, labelled groups): **Recording level** (`Select` Debug/Info/Warn/Error with per-level help, e.g. Debug "Records Debug and above — everything, including voice diagnostics — to lily.log and stderr.", Info "Records Info, Warn and Error to lily.log and stderr.", Warn "Records Warn and Error only to lily.log and stderr.", Error "Records Error only to lily.log and stderr."; disabled with help "Controlled by the LILY_LOG_LEVEL environment variable." when `levelEditable` is false; `aria-describedby`, `aria-invalid` on error; inline `role="status"` `Saving…` or a 2 s `Saved` flash beside the select; note "Applies to records written from now on." after a live save or "Saved — applies from the next start (currently recording X)." if `appliedLive` were false — shown initially too when the info reports `restartRequired`/`!appliesLive` and editable, while production always applies live; error `role="alert"` "Could not change logging level: {error}" + `Retry`, which retries the attempted level and keeps the select on the current level until retried). **Show** (`Select`: `All levels (Debug)`, `Info and above`, `Warn and above`, `Error only`; a hint below with the level name, e.g. "Showing Info and above — lower-level records are hidden." — display only, the file is never filtered or rewritten). **Search** (`Input type="search"` placeholder "Search records…", `aria-label="Search log records"`, clear `X` button `aria-label="Clear search"`; case-insensitive substring over the raw line). **Live** (`Pause`/`Resume` with titles "Pause live updates"/"Resume live updates", `Following`/`Follow tail` with titles "Stop following the tail"/"Follow the tail"; changing-label action buttons without `aria-pressed`, disabled in the previous-log snapshot mode with title "Not available for a saved log"). A snapshot note (`role="status"`): "Previous log was replaced by a newer rotation.".
3. **List** (`JournalList`, `min-h-0 flex-1`): the virtualized `role="listbox"` `aria-label="Log records"`; fixed 28 px rows with 10-row overscan (`journalVirtual.ts`) and top/bottom spacer divs, so the DOM stays bounded while the whole file (≤ 25 MiB) lives in memory. A floating button "↓ N new record(s)" appears over the list bottom-right when following is off and new lines arrived.
4. **Detail** (`JournalDetail`, `shrink-0 border-t bg-card/40`, `max-h-[45%]`): `role="region"` `aria-label="Selected record"`; header shows local `YYYY-MM-DD HH:MM:SS.mmm` (or `—` for raw lines), the level chip (`—` for raw), the message (or the raw line), and buttons `Copy record` (pretty-printed JSON for records, raw text otherwise), `Copy raw line`, `Close record` (`aria-label="Close record"`); body is a scrollable `<pre>` with `whitespace-pre-wrap break-all font-mono text-xs`. A raw/unparsable line shows its raw text; a record shows pretty JSON including `time`/`level`/`msg`/`source`.
5. **Footer** (`JournalFooter`, `border-t bg-card/20 px-4 py-1.5 text-xs`): a `role="status" aria-live="polite"` region (no `aria-atomic`) holding status segments separated by `·`, one of: **snapshot** `Snapshot · Previous log (lily.log.1) · N records`; **live error** `Live updates stopped — {error}` + `N shown of M records`; **paused** `Paused — N new records`, `Paused — 5,000+ new records` on buffer overflow (the number is `formatCount(JOURNAL_PAUSE_MAX_LINES)`), or `Paused — log rotated; resume to reload` when the log rotated while paused + counts; **rotating** `Log file is rotating…` + counts; **live** `● Live` + `Following`/`Not following` + `N shown of M records`. A trailing level-status segment reads `Saving…`, `Could not change logging level`, or `Saved` (2 s flash). The action controls are **outside** the status region, after a separator: `Back to current log` in snapshot mode, `Retry` on a live error. Counts are debounced 500 ms. In snapshot mode the counts show the total records of the previous log.

**Row anatomy and level chips.** Each selectable row (`h-7`, mono `text-xs`, `border-l-2 border-transparent`, selected `bg-accent text-accent-foreground`, hover `bg-muted/50`, `focus-visible` inset ring) shows: local clock `HH:MM:SS.mmm` (`w-24`, `tabular-nums`, muted), a level chip (`w-14`, `h-5`, `rounded-sm border px-1.5 text-[11px] tracking-wide`, `DEBUG`/`INFO`/`WARN`/`ERROR`, or `—` for a raw line), and a truncated message line: for records `msg` followed by `key=value` attributes (muted); for raw lines the raw text. Error rows additionally carry a `border-destructive` left border. Chips are **solid** (opaque, independent of the row background): debug/raw neutral (`border-border bg-muted text-muted-foreground`), info secondary (`border-border bg-secondary text-secondary-foreground`), warn `border-warning bg-warning text-warning-foreground`, error `border-destructive bg-destructive text-destructive-foreground`. Token values in `styles/globals.css`: light `--warning: oklch(0.48 0.13 70)` / `--warning-foreground: oklch(0.98 0.01 70)`, `--destructive: oklch(0.55 0.22 27)` / `--destructive-foreground: oklch(0.98 0.01 27)`; dark `--warning: oklch(0.8 0.14 78)` / `--warning-foreground: oklch(0.2 0.03 78)`, `--destructive: oklch(0.64 0.19 25)` / `--destructive-foreground: oklch(0.17 0.02 25)`; mapped in `@theme inline` as `--color-warning`/`--color-warning-foreground` and `--color-destructive`/`--color-destructive-foreground`. Non-selectable **day separators** (`role="presentation" aria-hidden="true"`, `── YYYY-MM-DD ──`) appear only when the shown records span more than one local date. A non-selectable **rotation divider** (`role="presentation"` wrapper inside the listbox DOM containing the text and a native `View previous log` button) reads `Log rotated at HH:MM:SS — earlier records are in the previous log`; the button switches the source select to the previous log. Loading lines are rendered in 400-line slices with idle yields so large tails do not block input.

**Recording level vs Show.** `Recording level` changes what Lily **records** (both `lily.log` JSON Lines and stderr; persisted in `config.json` `logLevel`; live via the shared level handle; disabled and explained when `LILY_LOG_LEVEL` comes from `.env` or the process environment). `Show` only filters what is **displayed** from lines already loaded (default `All levels (Debug)`); raw/legacy lines have no level and pass only `All levels`. The helper text under `Show` says lower-level records are hidden (e.g. "Showing Info and above — lower-level records are hidden."). Changing either never rewrites the log file; there is no clear/truncate control (rotation is the only lifecycle).

**States matrix:**

| State | UI |
|---|---|
| Journal window loading (first `getJournalInfo`) | full-window `role="status"` spinner + `Loading journal…` |
| Journal unavailable (backend init before mount, or first info load failed; also full-window fallback) | heading `Journal unavailable` + error text + `Retry` (page reload) + `The main Lily window is still usable.` |
| Loading log (tail read) | list area `role="status"` spinner + `Loading log…` (backfill continues silently on top) |
| No log file yet (missing current file on first tail or live poll) | `No log file yet — records appear here as Lily writes them.` + full path in mono; polling continues every 750 ms and flips to the loaded list when the file appears |
| Empty log file (exists, 0 bytes) | `The log file is empty — Lily writes records to this file as it runs.` |
| File has bytes but no complete line yet (e.g. only a torn/unterminated line) | `The log file has no complete lines yet — records appear here once a line finishes writing.` |
| Read error (tail/backfill read failure other than missing file) | `role="alert"` `Could not read the log file.` + error text + `Retry` (retry load) |
| No matches (filters exclude every line, loaded lines > 0) | `No records match the current filters.` + `Reset filters` button (clears search and sets Show to All levels) |
| Live stopped (poll error) | footer `Live updates stopped — {error}` + `Retry`; polling backs off 750 → 1500 → 3000 → 4000 ms; list stays usable |
| Paused | footer `Paused — N new records`; incoming raw lines buffer up to 5000 lines / 512 KiB; overflow shows `Paused — 5,000+ new records` (`formatCount(JOURNAL_PAUSE_MAX_LINES)`); a rotation while paused shows `Paused — log rotated; resume to reload`; `Resume` reloads the tail on overflow/rotation, otherwise appends the buffered lines |
| Snapshot (previous log selected) | footer `Snapshot · Previous log (lily.log.1) · N records · Back to current log`; pause/follow buttons disabled ("Not available for a saved log"); polled every 1500 ms; replaced backup → reload + `role="status"` "Previous log was replaced by a newer rotation." |
| Rotating | rotation divider inserted (`Log rotated at HH:MM:SS …` + `View previous log`); footer `Log file is rotating…` for 700 ms; offset/generation reset |
| Not following (user scrolled up) | footer `● Live · Not following`; floating `↓ N new record(s)` button; scroll to bottom, `End`, `Follow tail` or the button re-attaches |
| Recording level saving | select disabled; `Saving…` beside the select and in the footer; `Saved` flash (2 s) both beside the select and in the footer + "Applies to records written from now on."; `getJournalInfo` is refreshed after the save |
| Environment-locked level (`env`/`dotenv`) | select disabled; help `Controlled by the LILY_LOG_LEVEL environment variable.`; no save controls active |
| Level not live (mock/legacy `appliedLive=false`; production always live) | note `Saved — applies from the next start (currently recording X).` |
| Level save error | select re-enabled showing the current level; `role="alert"` `Could not change logging level: {error}` + `Retry` (retries the attempted level); footer `Could not change logging level`; the running level is unchanged when the persist step failed |
| Level save refused because locked (race) | error alert with the backend message; select syncs to the state returned by `getJournalInfo` on next focus |
| Copy notice | header `Copied …` (`role="status"`) or `Could not copy to clipboard.` / `Could not open the log file location: …` (`role="alert"`) |
| Legacy/raw line | neutral `—` chip, raw text in the row and detail; hidden under `Info and above`/`Warn and above`/`Error only` |

**Keyboard:**

| Context | Key | Action |
|---|---|---|
| Main window | `Ctrl+Shift+L` | Open (or focus) the Journal window (ignores key repeat; no Alt/Meta) |
| Journal search | `Ctrl+F` / `Cmd+F` | Focus and select the search input |
| Search input | `Escape` | Clear the query; focus moves to the listbox (or the Recording level trigger when there are no records) |
| Detail open | `Escape` | Close the detail pane; focus returns to the selected row (or the listbox/level trigger) |
| Listbox / option | `ArrowDown` / `ArrowUp` | Move selection one selectable row (from none → first row); a non-End move landing away from the last row releases following |
| Listbox / option | `PageDown` / `PageUp` | Move by visible rows − 1 |
| Listbox / option | `Home` / `End` | First row / last row (End re-enables following) |
| Listbox / option | `Enter` / `Space` | Open the detail pane for the selected row |
| Rotation divider | `Tab` / `Enter` / `Space` | The `View previous log` button keeps its native behavior (listbox navigation keys are ignored for targets outside the listbox and `[data-journal-row]` options) |
| Anywhere (no text selected, not in an input) | `c` or `Ctrl+C` / `Cmd+C` | Copy the selected raw line ("Copied raw line") |
| List | scroll up / back to bottom | Detach / re-attach following (within one row height of the bottom) |
| Native controls | Tab/Shift+Tab, Enter/Space on buttons, arrows in `Select` | Standard focus order; focus rings on all controls |

**Accessibility.** The list is a `role="listbox"` (`aria-label="Log records"`, `tabIndex={-1}`) with `role="option"` rows carrying `aria-selected`, 1-based `aria-posinset` among selectable filtered rows and `aria-setsize` = the selectable count; roving `tabIndex` is `0` on the selected row when rendered, otherwise on the first rendered line row. Day separators are `role="presentation" aria-hidden="true"`; the rotation divider is a `role="presentation"` wrapper containing the text and the native `View previous log` button. List navigation keys (Arrow/Page/Home/End/Enter/Space) are handled only when the event target is the listbox itself or inside a `[data-journal-row]` option, so `Enter`/`Space` on `View previous log` works natively; list navigation moves DOM focus to the newly selected rendered row once it exists (`preventScroll`, then `revealRowScrollTop` scrolls minimally). Known non-blocking nit: the rotation divider (`role="presentation"`) and its button remain inside the `role="listbox"` DOM. Status text lives outside action buttons: the footer's status segments sit in one `role="status" aria-live="polite"` region while `Back to current log` / `Retry` render outside it after a separator; header copy notices are `role="status"` or `role="alert"`; `Saving…`/`Saved` are `role="status"` next to the level select (and repeated in the footer — two status nodes, a minor duplicate-announcement nit); the loading screens are `role="status"`; the read error is `role="alert"`. Search has a visible `<Label>` and `aria-label`; the Recording level select is described by its help paragraph and marked `aria-invalid` on error; the chip labels are text (`DEBUG`/`INFO`/`WARN`/`ERROR`/`—`), not color-only (error rows also have a destructive left border). Focus rules: on first settled load focus goes to the selected/listbox row when selectable rows exist, else to `Retry` on a read error, else to the Recording level trigger when editable; closing the detail returns focus to the selected row (or the listbox, else the level trigger); Esc from search returns focus to the listbox (or the level trigger); "Reset filters" stays focusable in the no-matches state. Contrast (solid chips, opaque, independent of normal/selected row background; OKLCH→sRGB→WCAG): `WARN` 6.32:1 light / 9.56:1 dark, `ERROR` 5.11:1 / 5.21:1, `DEBUG` 4.84:1 / 5.55:1, `INFO` 12.81:1 / 12.66:1 — all ≥ 4.5:1 on normal and selected rows. No animations beyond the existing spinner.

**Narrow layout.** The window minimum is 640×420, so the Journal is designed for narrow widths: header and controls are `flex-wrap` rows (path block `basis-[280px]`, controls groups `basis-[220px]`); below 880 px the search group becomes full-width on its own row (order 4) and the Live group moves up (order 3); the list fills the remaining height (`min-h-0 flex-1`) and the detail pane is capped at 45% of the window height with internal scrolling; the footer wraps with `gap-y-1`. The window is not resizable below the minimum.

**Polling, live updates, follow, pause.** The client loads the newest 1000 lines / at most 1 MiB of the source; if truncated it backfills older lines in 256 KiB chunks from offset 0 (`JOURNAL_BACKFILL_CHUNK_BYTES`), then polls `readJournalSince` every 750 ms (`JOURNAL_POLL_INTERVAL_MS`; live chunk 256 KiB) with one in-flight request; after a live error the delay doubles from 750 ms to 1500, 3000, 4000 ms (`JOURNAL_POLL_MAX_BACKOFF_MS`) and resets on success; polling is suspended while the window is hidden and resumes immediately on visibility. The previous log is polled every 1500 ms with a 1-byte lookahead at the end offset to detect replacement. Pause buffers raw lines up to 5000 lines / 512 KiB (`JOURNAL_PAUSE_MAX_LINES`/`JOURNAL_PAUSE_MAX_BYTES`); overflow drops the buffer and sets `bufferOverflow`; a rotation observed while paused sets `pausedRotation` and stops polling; resume reloads the tail on overflow or `pausedRotation`, otherwise appends the buffered lines. Following pins the list to the bottom; any non-End keyboard move (Arrow/Page/Home) that lands away from the last row releases following (`onFollowChange(false)`), and `End` re-enables it; the pin effect skips only while the detail pane is open and the selected record is more than a viewport above the bottom (so the selected record stays visible), and the next appended batch pins to bottom again when following is on; scrolling up detaches following and counting new records shows the floating button. Rotation resets the offset/generation, inserts the rotation divider, shows the rotation footer notice for 700 ms, keeps reading the new file from the start, and refreshes `getJournalInfo` (backup availability/size). There is no server push and no new Wails event.

**Mock flags** (`mockBackend.ts`, browser development): `lily.journal.mockEnvLock=1` locks the level (`levelLockedReason: "env"`, `setRecordingLevel` throws), `lily.journal.mockNoFile=1` makes reads fail with a no-such-file error (no-file state), `lily.journal.mockRestartRequired=1` returns `appliedLive: false` (restart note; the mock level is not changed until restart), `lily.journal.mockLevelError=1` makes `setRecordingLevel` throw a config-write error (save error state), `lily.journal.mockRotateEvery=<n>` rotates after n synthetic appends, `lily.journal.mockRotateOnce=1` forces one rotation on the next append. The mock seeds JSON Lines records (with nested attrs and unknown `TRACE`/legacy lines rendered raw), a previous log, in-memory level (`info` initially), and appends a synthetic record every ~1 s; `openJournal` opens `/journal.html` in a browser tab.

## 5. State matrix

**Implemented (MVP):**

| Screen | State | UI |
|---|---|---|
| Sidebar | loading, empty list / no conversations | "Loading…" / "No conversations yet — create the first one." |
| Sidebar | list error | chat `ErrorBanner` (visible on chat screen only) |
| Chat | no active conversation / loading / empty | thread hint / "Loading messages…" / "This conversation is empty — write the first message." |
| Chat | history load failed | thread alert (`role="alert"`) with the load error + "Retry"; composer disabled with "Conversation history failed to load — retry to send" |
| Chat | conversation switch waiting on voice intent | target sidebar row shows spinner + sr-only "Switching…" (`aria-busy`); selection commits after the voice intent ack |
| Chat | sending | composer + send button disabled |
| Chat | streaming / cancelling | header indicator + "Stop" / "Stopping…"; composer disabled; typing dots |
| Chat | message `failed` / `cancelled` | inline caption + tint; banner for `failed` |
| Chat | assistant message with sound tags | known TTS tags are hidden in the bubble only (case-insensitive; streaming partial tag hidden; spaces/tabs cleaned, newlines untouched); empty finished message falls back to raw text; typing dots/emptiness use display text |
| Chat | finished reply with stats (completed/failed/cancelled) | hover/focus ghost meta line (also visible on touch and while expanded); click toggles inline detail; no trigger for legacy/nil stats, user messages or while streaming |
| Chat | reply without reported usage / unpriced | token rows hidden in meta and "—" in detail with "Token usage not reported by the provider."; cost "Not priced"; time/tools/steps still shown |
| Chat | context indicator | hidden without stats/known tokens; count only when window unset; ring + count when set (destructive ≥ 90%); dimmed with "Updates when the reply finishes." while streaming; click opens panel with Overall |
| Chat / stats panel | closed / open | collapsed by default on every start (`statsPanelOpen` session-only); header toggle `aria-expanded` with a ref; close `X`; panel `<aside>` gets `layout` from `ChatScreen`'s `useStatsPanelLayout` (initial `useLayoutEffect` measure + `ResizeObserver`), overlay top = measured header height; lazily mounted with `StatsPanelFallback` (same `layout`/classes, spinner + sr-only "Loading statistics…") while the chunk loads; closing returns focus to the chat-header toggle |
| Chat / stats panel | layout modes | normal (available ≥ 320): panel 320…min(640, container−360) and a stored width over the max is tightened only while the panel is open; shrink (available 200–319): panel = available width, chat keeps 360 px, stored width untouched; overlay (available < 200): `absolute right-0 bottom-0 z-30 shadow-xl` with `top: headerHeight` (below the chat header; header `relative z-40 bg-background`, chat body `inert`, focus inside the body/`body` moves to the header toggle when overlay turns on), panel capped to container width, stored width untouched; zero/hidden container measurements ignored |
| Chat / stats panel | resize handle | left-edge `role="separator"` with `aria-valuemin/max/now` (mode bounds) and `aria-valuetext="<width> pixels"`; pointer drag, ArrowLeft/ArrowRight ±16 px (Shift ±32), Home/End, double-click resets toward 360; clamped live; callbacks only on change; width not persisted |
| Chat / stats panel | loading / error / no conversation / empty | "Loading statistics…" (spinner / lazy fallback) / error alert + "Retry" / "No conversation selected." / "No usage recorded for this dialogue yet." |
| Chat / stats panel | Overall / profile selected | chart-led Overall (context hero ring + occupancy bar with clamped used bar and true used-count tooltip, KPI tiles with data only in `minmax(min(140px,100%),1fr)` grid, cost stacked bar by profile with unpriced note, LLM token composition bar, time split, outcomes when > 0, activity histogram over the last-48 visible window with Tokens/Cost/Speed toggle when data exists, unknown stubs, `Reply #N` true assistant-reply ordinal, context sparkline with unbridged gaps, gap dots and "Plotted X of Y…" caption, profiles list rows click-to-select, tools, speech-to-text/text-to-speech, decision, **Messages** block last) or single-kind profile view with "All statistics" back (focus: user-initiated profile select → back button via `autoFocusBack`, back → scope trigger, close → header toggle) and the filtered **Messages** block after the cost footnotes; selector resets to Overall on conversation switch; refreshes debounced 500 ms while open on terminal reply/voice events |
| Chat / stats panel | Messages block | `SectionCard` "Messages" with per-message collapsed accordions in chronological order (`<h4><button aria-expanded aria-controls>`; open body `role="region"`): header message id left (mono, truncated + `title`) and local `YYYY-MM-DD HH:mm:ss` right; body message text (assistant sound tags hidden; failed/cancelled muted; "No text." when empty) + per-group sections (LLM `MessageStatsDetail` or compact rows with "Reply detail not recorded.", STT rows, TTS rows, decision calls with meta line + parsed summary + pretty raw JSON `<pre>` or "No provider response recorded for this call."); profile view filters by `(kind, profileId, model)`; accordion list bounded in a `max-h-80` (~320 px) `overflow-y-auto overscroll-contain` bordered sub-panel (header/loading/error/empty and "Unattributed calls (N)" section stay outside); "Unattributed calls (N)" section for empty/unknown message ids; own loading "Loading messages…" (`role="status"`), error (`role="alert"` + Retry, isolated from the summary) and empty "No messages with statistics in this scope yet."; open state local, not persisted |
| Chat / stats panel | activity metric without data | metric toggle shows only metrics present; replies missing the metric render a muted stub and a "<metric> not reported" legend chip (never 0); sparkline gaps are not bridged (`connectNulls={false}`) |
| Chat / voice | mic off and idle (voice available) | `VoiceIndicator` hidden; `MicButton` outline |
| Chat / voice | mic on, listening/capturing/transcribing | `MicButton` active (`aria-pressed`, primary ring); indicator shows the state label and "Mic on"/"Mic off" from `voice.state` |
| Chat / voice | thinking / speaking (mic off) | indicator keeps showing the reply; mic off never cancels it; playback continues |
| Chat / voice | speaking with barge-in (`bargeIn=true`) | capture stays active; "Deciding how to respond…" for `arbitrating`; inline "Barge-in: Lily stopped/continued/retorted" |
| Chat / voice | mic intent pending | button shows effective on (desired or actual mic on): Off stays reachable while capture opens; a pending disable keeps it disabled; `false` ack/error reconciles desired to actual state |
| Chat / voice | voice unavailable (unsupported `!cgo` compilation; builds are CGO-only) | mic button disabled with title "Voice is unavailable in this build"; status failure → alert + "Retry" |
| Chat / voice | voice error | dismissible error line in the indicator, `role="alert"`; state returns from Go; capture-error `voice.state` with `micEnabled=false` clears the desired on state |
| Settings | loading (no data) / load error | "Loading settings…" / error text + "Retry" |
| Settings | no LLM/STT/TTS/decision profiles | hint under the select: "No profiles configured — open Engine profiles" (inline tab link) |
| Settings | context window row | `${window} tokens` or "Not set — conversation history is not trimmed"; action "Open Engine profiles" switches to the Engine profiles tab |
| Settings | editing (debounce 300 ms) / saving / saved | pending auto-save (no Save button) / spinner + "Saving…" / check + "Saved"; sticky footer visible on every tab |
| Settings | invalid field | inline error, `aria-invalid`, footer "Fix invalid fields to save"; error dot on the Model/Voice tab trigger; value not auto-saved (arbiter prompts: "At most 8000 characters"; Max tokens: "At most N (a quarter of the W-token context window)") |
| Settings | save error | destructive footer text, "Retry" button; next edit retries together with the failed batch |
| Settings / Audio | devices loading / loaded / list error | selectors disabled until loaded; list error text + "Retry"; loaded empty lists still show "System default" |
| Settings / Audio | saved device ID not in the list | synthetic selected option "Unavailable device — select another" (or "Loading devices…" before the first load settles) |
| Settings / Audio | audio unavailable | muted note "Voice is unavailable in this build; audio devices cannot be listed.", selectors and meter disabled, meter hint "Microphone test is unavailable.", volume hint "Live playback is unavailable in this build; the value is still saved." |
| Settings / Audio | mic monitor running | meter `role="meter"` 0..100% follows `voice.micLevel`; hint "Microphone is picking up sound." (>3%) or "Speak to test the microphone." |
| Settings / Audio | mic monitor error (start or event) | alert line in the Audio card + "Retry" (starts the monitor again); meter dimmed; leaving the tab/unmount stops the monitor |
| Settings / profiles | loading / load error | "Loading profiles…" / error + "Retry" |
| Settings / profiles | creating/editing a profile | inline form with schema params, required/min/max validation, bool Switch default false, enum "Default (<value>)"/"Not set", key name in create mode too, "Create profile"/"Save profile", inline backend error, "Profile saved." |
| Settings / profiles | engine descriptor missing | inline error; existing params preserved; Save/Create disabled |
| Settings / profiles | deleting an in-use profile | inline confirm shows the backend "in use" error; profile stays; successful delete removes the profile and clears its derived keyring key (Go) |
| Settings / secrets | derived key source env/.env/keyring/none | status pill and key name read-only (derived `LILY_<TYPE>_<ID>`); env/.env override warning; keyring-unavailable notice (snapshot-level `keyringAvailable` probe, independent of profile count) with disabled controls |
| Settings / secrets | set/replace/clear | inline "Key stored."/"Key cleared." or error; input cleared after save; key value never shown |
| Startup | backend init failure | full-screen `Lily cannot start` heading + error text (e.g. `wails3 generate bindings` hint) |
| Journal | loading / unavailable | `Loading journal…` (`role="status"`) / `Journal unavailable` + error + `Retry` + "The main Lily window is still usable." |
| Journal | no file / empty / read error / no matches | "No log file yet — records appear here as Lily writes them." + path / "The log file is empty — Lily writes records to this file as it runs." (0 bytes) or "The log file has no complete lines yet — records appear here once a line finishes writing." (bytes but no complete line) / `role="alert"` "Could not read the log file." + `Retry` / "No records match the current filters." + `Reset filters` |
| Journal | live / live stopped / paused / rotating / snapshot | footer `● Live · Following|Not following · N shown of M records` / `Live updates stopped — {error}` + `Retry` / `Paused — N new records`, `Paused — 5,000+ new records` or `Paused — log rotated; resume to reload` / `Log file is rotating…` / `Snapshot · Previous log (lily.log.1) · N records` + `Back to current log`; rotation divider + "View previous log" in the list; replacement note "Previous log was replaced by a newer rotation." |
| Journal | level saving / saved / env-locked / restart-required / save error | `Saving…` → `Saved` flash (2 s, beside the select and in the footer) + "Applies to records written from now on." / select disabled with "Controlled by the LILY_LOG_LEVEL environment variable." / mock `appliedLive: false` "Saved — applies from the next start (currently recording X)." (production always live) / `role="alert"` "Could not change logging level: {error}" + `Retry` (retries the attempted level), select shows the current level |
| Journal | legacy text lines | neutral chip `—`, raw text in row and detail; hidden under `Show` filters other than `All levels (Debug)` |

**Planned (not implemented):** Discord integration screens (`IntegrationService`); OpenCode as a separate future dialogue window (app tool/subagent) — §9.

## 6. Errors and feedback

- **Placement**: chat-level failures (list/select/create/delete/send/cancel rejects, `reply.failed`,
  failed event without `messageId`) go to `chatStore.error` → `ErrorBanner`; a failed assistant
  message also gets its inline caption. Settings load failure without data takes the whole screen;
  save failure goes to the footer status; field validation is inline under the field. Voice errors
  (failed `SetMicIntent` call, session errors from `voice.state.error`, status load failure) live in
  `voiceStore.error`: a dismissible line in the `VoiceIndicator` (or the mic button title when
  voice is unavailable, and an alert with "Retry" when the status request failed). Audio-tab
  errors are local to the tab: device-list errors show inline with "Retry"; microphone-monitor
  errors live in `voiceStore.monitorError` and render as a `role="alert"` line in the Audio card
  with a "Retry" button that starts the monitor again. Statistics-panel load errors stay local to
  the panel: a destructive `role="alert"` text + outline "Retry" (no banner); statistics copy
  states that costs are estimates and unpriced calls are not included in the total. A backend
  initialization failure happens before React mounts and replaces the app with the `Lily cannot
  start` screen (heading + error text, e.g. the `wails3 generate bindings` hint). No toasts, no
  modal error dialogs.
- **Wording**: UI texts are short English sentences ("Generation failed — please try again.",
  "Generation stopped.", "Could not load settings.", fallback "Unknown error"). Provider/backend
  errors pass through as text from Go (`errorMessage` in `lib/utils.ts`); the UI neither translates
  nor classifies them.
- **No secrets**: DTOs carry only profile metadata and derived secret status (`hasSecret`,
  `secretSource`, `keyringStored`, `keyringAvailable`) plus the snapshot-level
  `ProfilesSnapshot.keyringAvailable` and static engine capabilities
  (`EngineDescriptor.capabilities` incl. `soundTags`); the key value is write-only (`SetSecret`)
  and lives in the OS keyring (env/`.env` fallback) on the Go side — it never reaches the UI or
  logs. No browser network calls to providers.
- **Cancellation is explicit**: only the "Stop" button triggers it (no timeout auto-cancel),
  available only while streaming in the active conversation.

## 7. Visual language and accessibility

- **Tokens** (`styles/globals.css`, Tailwind v4 CSS-first): OKLCH palette, light in `:root`, dark
  overrides in `.dark` (`color-scheme: dark`). `primary` purple (light `oklch(0.51 0.24 293)`, dark
  `oklch(0.68 0.19 293)`); `destructive` red; neutrals hue 285. Radius `--radius: 0.625rem` with
  derived `sm/md/lg/xl`. Light background slightly warm, dark deep neutral. Chart series palette:
  `--chart-1..6` (lavender, teal, amber, blue, rose, slate; separate light `:root` and `.dark`
  values), mapped in `@theme inline` as `--color-chart-N`; consumed by the statistics charts via
  `var(--chart-N)` (`statsTheme.TONE_CSS` → `ChartConfig`). Journal level chips are **solid**
  (opaque, independent of row background): warn `bg-warning text-warning-foreground`, error
  `bg-destructive text-destructive-foreground`, info `bg-secondary text-secondary-foreground`,
  debug/raw `bg-muted text-muted-foreground`. Token values: light `--warning`/`--warning-foreground`
  `oklch(0.48 0.13 70)` / `oklch(0.98 0.01 70)`, `--destructive`/`--destructive-foreground`
  `oklch(0.55 0.22 27)` / `oklch(0.98 0.01 27)`; dark `--warning`/`--warning-foreground`
  `oklch(0.8 0.14 78)` / `oklch(0.2 0.03 78)`, `--destructive`/`--destructive-foreground`
  `oklch(0.64 0.19 25)` / `oklch(0.17 0.02 25)`; mapped in `@theme inline` as
  `--color-warning`/`--color-warning-foreground` and
  `--color-destructive`/`--color-destructive-foreground`. Solid-chip contrast (OKLCH→sRGB→WCAG):
  `WARN` 6.32:1 light / 9.56:1 dark, `ERROR` 5.11:1 / 5.21:1, `DEBUG` 4.84:1 / 5.55:1, `INFO`
  12.81:1 / 12.66:1 — all ≥ 4.5:1 on normal and selected rows (see the Journal accessibility
  note).
- **Typography**: sans stack starting with "Segoe UI", system fallbacks, emoji fonts; body
  `antialiased`; `text-sm` body, `text-xs` captions/hints, `text-base`/`text-xl` headers.
- **Details**: thin scrollbars globally (`scrollbar-width: thin`, thumb `--border`); streaming dots
  use the `streaming-dot` class with the `pulse-dot` animation (opacity 0.25→1, −2 px translate,
  1.2 s); icons `lucide-react`; primitives are shadcn/ui-style components in `components/ui`
  (Button with cva variants, Card, Input, Label, Select on Radix, Slider, Switch, Textarea) with
  `radix-ui` and `cn`; shadcn Charts `chart.tsx` (copied, MIT) wraps Recharts (`recharts@^3.11.3`,
  MIT) for the statistics panel only (lazy chunk); chart animations off, stacked share bars and
  the per-reply histogram use `--chart-1..6` tones, CSS `MiniBar`s remain for list rows.
- **Accessibility**: visible focus (`focus-visible` ring-2 `ring-ring` on custom buttons, 3 px
  `ring-ring/50` in shadcn Button); `aria-current` on nav and active conversation; icon buttons
  have `aria-label`; decorative icons `aria-hidden`; `role="log"` on the thread,
  `role="status" aria-live="polite"` on streaming, voice indicator and settings status,
  `role="alert"` on the error banner and voice errors; `aria-invalid`/`aria-describedby` on
  params and `ttsVoice`; `aria-pressed` on the mic button; settings tabs are Radix `Tabs` triggers
  with an sr-only "(has validation errors)" label next to the decorative error dot, the advanced
  prompts use a `Collapsible` trigger button (chevron `aria-hidden`), the microphone meter is a
  `role="meter"` with `aria-labelledby` and `aria-valuemin/max/now`, and the device selects are
  labelled by their `Label htmlFor`; keyboard: Enter/Shift+Enter in composer,
  native button/Select/Tabs/Collapsible focus order, delete reachable via keyboard (shown on
  `focus-within`/`focus-visible`). Contrast relies on OKLCH tokens; param labels use standard Latin names
  (Temperature, Top P, …). Chat statistics: the meta trigger, context ring, panel toggle, close,
  profile rows, "All statistics" back button and activity metric toggle are real buttons with
  `focus-visible:ring-2`, `aria-expanded`/`aria-controls` on the trigger and toggle,
  `aria-pressed` on profile rows and metric toggle buttons, `aria-label` + `title` on the ring
  (`Context: … Open statistics`) with an `aria-hidden` SVG, real `h3`/`h2` section headings,
  `role="status"` for loading and `role="alert"` for panel errors, numbers not `aria-live`; chart
  SVGs carry `role="img"` + descriptive `aria-label` directly on the Recharts SVG
  (`RadialBarChart`/`AreaChart`/`BarChart`) with `accessibilityLayer={false}` (no
  `role="application"`, no chart tab stop, no `aria-hidden` wrapper around the SVG), the ring
  center label is `aria-hidden`, semantic rows/summary/captions carry the values, and the
  sparkline label covers first/latest, trend, window, plotted count and gaps; the panel resize
  handle is a focusable `role="separator"` with `aria-orientation="vertical"`,
  `aria-valuemin/max/now` and `aria-valuetext="<width> pixels"` (keyboard Arrow/Home/End,
  double-click reset); focus returns to the "All statistics" button on user-initiated profile
  selection (`autoFocusBack` gating), to the scope trigger on back, and to the header toggle on
  close; in overlay mode the chat body is `inert` while the header stays above (`z-40`) and focus
  inside the body/`body` moves to the header toggle when overlay turns on; em
  dashes (`—`) and muted "not reported" stubs mark unknown values. Journal window: the list is a
  `role="listbox"` (`aria-label="Log records"`) of `role="option"` rows with `aria-selected`,
  `aria-posinset`/`aria-setsize` and roving `tabIndex`; day separators are
  `role="presentation" aria-hidden="true"`; the rotation divider is a `role="presentation"`
  wrapper with its native `View previous log` button, and list navigation keys are handled only
  on the listbox or `[data-journal-row]` options (known non-blocking nit: the divider sits inside
  the listbox DOM); the
  footer's status segments are a polite `role="status"` region (no `aria-atomic`) with its action controls
  (`Back to current log`, `Retry`) outside it after a separator, header copy notices
  are `role="status"`/`role="alert"`, `Saving…`/`Saved` are statuses beside the level select (also
  repeated in the footer — a minor duplicate-announcement nit), read errors
  are `role="alert"`, the window's loading screens are statuses, and the unavailable fallback is a
  full-window `main` with a heading, error text and `Retry`; the Recording level select
  is described by its help text and `aria-invalid` on error; sidebar `Journal` has
  `aria-label="Open journal window"` and title with the shortcut; keyboard: listbox
  Arrow/Page/Home/End/Enter/Space, `Ctrl+F` search, `Esc` (search clear → listbox / detail close →
  selected row), `c`/`Ctrl+C` copy raw line, `Ctrl+Shift+L` open from the main window; focus on
  first load goes to the list row, else `Retry` on error, else the level trigger; contrast
  (solid opaque chips; computed from tokens): `WARN` 6.32:1 light / 9.56:1 dark, `ERROR` 5.11:1 /
  5.21:1, `DEBUG` 4.84:1 / 5.55:1, `INFO` 12.81:1 / 12.66:1 — all ≥ 4.5:1 on normal and selected
  rows (chip labels are text, not color-only; error rows also have a destructive left border).

## 8. Voice UX (implemented)

From [frontend.md](../standards/frontend.md), [audio-pipeline.md](../architecture/audio-pipeline.md),
[ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0013](../decisions/0013-echo-cancellation.md),
[ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md); reference is the OpenAI voice mode
(decision 10). Implemented in `frontend/src/features/voice` (`MicButton`, `VoiceIndicator`,
`useVoiceEvents`), `features/settings/AudioSettingsSection.tsx`, `stores/voiceStore` and `App.tsx`:

- **Single activation point**: one microphone on/off button in the composer (`MicButton`,
  `VoiceService.SetMicIntent(sequence, conversationID)` through `voiceStore`). A sequenced
  intent carries the ID of the currently open conversation for on (it must exist: new
  conversations are created by the model's `create_conversation` app tool —
  `conversation.created` starts selecting it before refreshing the list — or by the UI "New
  conversation" action) and an empty ID for off. The button treats `micDesired || micEnabled` as
  on, so Off stays reachable while capture is still opening; a pending disable keeps it disabled
  (`busy`) until ack or error; the button is disabled when the mic is off and no conversation is
  active, and its title hints "Select or create a conversation first". VAD
  segmentation happens inside Go. The UI stays on the chat screen: voice turns are ordinary
  messages in that conversation, `reply.*` events stream the answer, and
  `voice.transcript {conversationId, text}` reports the recognized user text (shown as an
  optimistic user message and reconciled on the terminal event, deferred while the initial
  history load is in flight).
- **Mic button semantics**: mic off is *only* "do not transcribe speech to text and do not send it
  to chat". It closes capture and makes barge-in impossible, but it does **not** cancel Lily's
  current reply/playback/TTS and does **not** end the voice session; the answer keeps playing and
  the state moves to `idle` only after it finishes. Mic on makes capture/VAD active (including
  during `speaking` when barge-in is enabled). While the mic is on, switching the active
  conversation in the sidebar is guarded: `chatStore.selectConversation` waits for the
  `voiceStore.guardConversationTarget(id)` ack (target row spinner + sr-only "Switching…",
  `aria-busy`) before committing and re-targets the session with a new intent (new conversation
  ID); clearing the active conversation sends Off (empty ID); deleting the active conversation
  sends Off before clearing the thread, and deleting a pending target cancels that selection and
  restores the guard for the active conversation. A `false` ack or error reconciles the logical
  `micDesired` state to the actual reported `micEnabled`/`conversationId` and surfaces the error
  in the indicator.
- **Honest state indicator**: `VoiceIndicator` in the chat header shows `listening → capturing →
  transcribing → arbitrating → thinking → speaking`, fed only by `voice.state` events `{state,
  sessionId, conversationId, micEnabled, error?}` from Go; no UI timers or guesses; labels
  "Listening…", "Capturing speech…", "Transcribing…", "Deciding how to respond…", "Thinking…",
  "Speaking…", with "Mic on"/"Mic off" shown independently of the turn state. It renders nothing
  while idle with the mic off and no error/interruption; `role="status" aria-live="polite"`.
- **Barge-in (hands-free)**: the `bargeIn` setting (default off; label "Voice barge-in
  (hands-free)", hint explains speakers or headphones, half-duplex when off, and that a hardware
  mute switch is invisible) enables capture/VAD during `speaking`; Lily's own voice is removed
  from the capture by always-on linear echo cancellation (no off switch, SpeexDSP 1.2.1 —
  [ADR-0013](../decisions/0013-echo-cancellation.md)). The echo preprocessor noise suppression is
  adjustable with the Settings → Voice toggle and 0–40 dB level slider; turning it off bypasses
  the preprocessor suppression while linear echo cancellation keeps running. Turning barge-in off
  is the half-duplex fallback:
  frames during `speaking` are dropped. When enabled, a user phrase during `speaking` is transcribed and either
  immediately interrupts Lily (no arbiter / arbiter error/timeout/low confidence/refusal →
  `yield`), or the optional decision-model arbiter decides: `yield` (cancel playback/TTS and the
  current generation; pending phrases plus this phrase are sent as one batch of user messages and
  answered normally), `continue` (finish the current reply; the phrase is queued and all pending
  phrases are sent as one batch when the reply ends), `retort` (cancel the current reply, send the
  batch with the transient retort prompt; the main LLM answers in character as an ordinary
  assistant message). `voice.interruption {sessionId, conversationId, decision, transcript}` informs the UI (legacy
  `emotion`/`style`/`retort` fields were removed from the event and DTO; a Go contract test pins
  the payload fields); the indicator shows "Barge-in: Lily stopped/continued/retorted" with the
  transcript in the title, and `arbitrating` is shown while the decision model runs.
- **Volume and devices** (Settings → Audio, §4): microphone and speaker `Select`s list the local
  devices from `VoiceService.GetAudioDevices()` with "System default" first and " (default)" on
  the default device; the selected input applies from the next time the mic is turned on, the
  selected output from the next voice reply (a reply already playing is not interrupted). A saved
  ID for an unplugged device stays visible as "Unavailable device — select another". The
  microphone level meter follows `voice.micLevel` (normalized 0..1, ~10 Hz) while the Audio tab is
  open; the monitor taps the active capture stream when the mic is on and otherwise opens its own
  capture stream on the selected input. Output volume (`Slider` 0–100%) calls
  `VoiceService.SetVolume` immediately for current playback and persists via the debounced save;
  the free-text `ttsVoice` field and the phrase length limit slider stay on the Voice tab (Speech card).
- **Mic monitor errors**: the monitor start and `voice.micLevel {level, error?}` errors surface in
  the Audio card (`voiceStore.monitorError`) as an alert with "Retry"; a capture `Read` error on
  the live mic turns the mic off and reports `microphone is unavailable: <cause>` in
  `voice.state` (dismissible in the indicator like other voice errors).
- **Errors**: missing active STT/TTS profile, provider failure, empty LLM reply (`ReplyFailed` from
  `thinking`), TTS/synthesis failure (`SpeakingFailed` from `speaking`) or a failed `SetMicIntent`
  call are reported by Go; the UI shows the message (dismissible line in the indicator or the mic
  button title for availability) and the session returns to `listening` (or `idle` if mic is off).
  Mic off never cancels the current reply.
- **`!cgo` stub**: `GetVoiceStatus().available=false`, `GetAudioDevices()`
  reports `available=false` with empty lists, `StartMicMonitor` returns an error and a
  microphone-on `SetMicIntent` returns an error (empty-ID Off is accepted; builds are CGO-only;
  server/headless mode is out of scope — dropped by the owner 2026-12-24); the local voice controls are hidden/disabled based on the backend status (`MicButton`
  disabled with the unavailable title, `VoiceIndicator` hidden unless the status request failed —
  then an alert with "Retry"), not a frontend build flag; the Audio tab shows the unavailable note
  and disables its selectors/meter.
- **Future**: wake-word, streaming STT, TTS voice picker when a provider exposes voices. No extra
  voice screens: controls live in chat and settings. (Streaming TTS and always-on linear echo
  cancellation are implemented in the backend with no off switch for AEC; the noise suppression
  toggle and 0–40 dB level slider and the phrase length limit slider live in the Voice tab, device
  selection/meter/volume in the Audio tab.)

## 9. Future screens and extensions (planned, not implemented)

- **OpenCode**: a future app tool/subagent invoked by Lily's main model; OpenCode keeps its own
  dialogue in a **separate window** (like claudian for Obsidian), not an in-chat panel and not an
  `IntegrationService` screen. Lily does not build its own agent harness; permissions are not
  auto-approved — see [opencode.md](../integrations/opencode.md); UI design not fixed in docs yet.
- **Discord**: planned bot (text + voice; originally designed for a server/headless host, which was dropped from scope 2026-12-24); bindings and status via
  `IntegrationService`; see [discord.md](../integrations/discord.md); UI unspecified.
- **Vision (VLLM)**: future "eyes" for text-only models (screen/webcam); not MVP; see
  [vision.md](../features/vision.md); UI surface not designed yet.

Implemented and therefore no longer in this list: voice controls in chat, settings voice additions
and auto-save, `conversation.created` handling, the startup error screen, the `voice.*`
events/`VoiceService`, sound-tag hiding in chat bubbles, the tabbed settings IA with the
context-window row, audio devices, microphone meter and output volume, dialogue statistics
(per-reply meta/detail, context-occupancy ring, right statistics panel; §2–§4, §6, §8), and the
Journal log-viewer window (separate window, recording level + `Show` filter, keyboard listbox;
"Journal window (implemented)").

## 10. Known limitations and UX backlog of the MVP

- **No confirmation or undo for deleting a conversation**; one click removes history. Deleting during
  an active stream does not call cancel from the UI (mock cancels internally; real behavior depends
  on Go).
- **No retry/regenerate/copy** for failed or completed messages — the inline caption says "try
  again", but the user retypes.
- **No conversation rename** (domain has `Rename`, no service/UI); new conversations keep "New
  conversation" — no auto-title from the first message.
- **No onboarding without an LLM profile**: settings only show a hint under the select ("open
  Engine profiles") and the Engine profiles tab is one click away; sending fails with a backend
  error in the banner; no dedicated setup wizard.
- **Background stream is invisible**: switching to settings or another conversation drops the live
  view of a reply (no per-conversation marker); returning mid-stream picks it up on the next delta.
- **Error banner only on the chat screen**: sidebar load/delete errors appear in the chat banner,
  not where the list is visible from settings.
- **Theme toggle only in the sidebar header**; no theme control in settings, no "system" option.
- **No responsive/min-size work**: fixed `w-72` sidebar, 1200×800 window without minimum size; narrow
  layouts not designed (params grid collapses at `sm`, sidebar does not).
- **Keyboard/a11y gaps**: no global shortcuts (Esc to stop, etc.), no focus management on screen
  switch, no skip link; `aria-current="true"` for conversations; typing dots have an `aria-label`
  but are not announced as a status by themselves.
- **Raw backend errors** shown verbatim (language depends on Go), sometimes duplicated with the
  inline "Generation failed" caption.
- **Mock mode**: with `VITE_BACKEND=mock` (or in the dev server when bindings are not generated)
  the app runs on a lazily imported in-memory mock with canned replies and demo triggers `/fail`,
  `/slow`, `/new`, `/tags` (a reply with TTS sound tags, including a split tag); data is not
  persisted and the UI does not indicate demo mode. The mock also fakes audio devices and a
  simulated ~100 ms microphone monitor stream, deterministic per-reply stats (priced LLM, partial
  failure time, tool step, cancelled) and per-conversation usage records for `getDialogueUsage`
  (including an unpriced case). The mock is absent from
  the production bundle: production without generated bindings shows `Lily cannot start` with the
  `wails3 generate bindings` hint instead of falling back to the mock. Without generated
  `usageservice` bindings, `getDialogueUsage` throws an actionable error to run
  `wails3 generate bindings` (shown in the panel's error state).
- **Statistics limits (MVP)**: statistics are per dialogue only (no cross-session dashboard,
  period totals or conversation-list totals — P2); per-step data is stored but there is no step
  timeline view (P2); no live token counters or live tok/s while streaming; costs are USD-only
  estimates from optional profile prices (no bundled price table, currency switch or conversion;
  TTS audio-minute pricing is P2); the panel width is session-only (no persisted preference) and
  the panel remains chat-screen-only; in normal/shrink modes the panel never takes the chat column
  below 360 px, and in very narrow containers (< 560 px) it switches to an overlay below the
  header capped to the container width (header still reachable; chat body `inert`; focus moves to
  the header toggle when overlay turns on while it was in the body/`body`); there is no
  full responsive redesign; with the header toggle closed and panel hidden no
  statistics are visible except the composer context indicator and per-message hover meta;
  `recharts` is loaded only with the lazy panel chunk; frontend statistics have no unit tests yet
  (Vitest planned). Per-message statistics ([ADR-0020](../decisions/0020-per-message-statistics.md))
  cover the metered kinds only (LLM reply stats, STT, TTS, decision; tool records are excluded
  from the per-message groups and stay in Overall); decision response JSON is stored locally and
  bounded to the provider cap (64 KiB); calls without a known message id appear under
  Unattributed; the message-block open state is component-local and resets when the panel
  remounts.
- **Settings cover the tabbed Model / Audio / Voice / Engine profiles layout** (§4): default LLM
  model (LLM profile, system prompt, sampling params, read-only context-window row, `maxTokens`
  limit), Audio (device selects, microphone level meter, output volume), Voice (STT/TTS selects,
  free-text TTS voice, phrase length limit slider 20–1000 step 10 default 120, barge-in toggle,
  noise suppression toggle + 0–40 dB level slider, decision model, advanced arbiter/retort
  prompts in a collapsed section; auto-save, no Save button) and
  Engine profiles (LLM/STT/TTS/decision CRUD, schema-driven params, write-only keys; profile
  deletion clears the derived keyring key; immediate save). No TTS voice list from the provider.
  There is no migration from the legacy `config.json` engine sections: profiles are
  created in the app (`profiles.json`); legacy keys are ignored. Settings/profile changes apply to
  the next message/turn (arbiter config to the next barge-in attempt); volume also applies
  immediately to playback, `bargeIn` to the next frame/speech decision, input device to the next
  microphone-on intent (`SetMicIntent`), output device to the next playback stream and the TTS
  phrase limit from the next reply.
- **Context-window limits (implemented)**: the "Context window" row is read-only and reflects the
  selected LLM profile's `context_window` param; "Not set — conversation history is not trimmed"
  appears for profiles saved without the param (the profile form prefills the schema default
  `16384` only for a new profile, keeps an absent stored value empty when editing, and omits an
  empty numeric field on save, so clearing it saves a profile without `context_window` — matching
  the field help "leave empty for no trimming"). A declared window smaller than the system prompt new message fails the turn with
  `ErrContextBudgetExhausted` before any model call; `maxTokens` above a quarter of the window is
  blocked in the form with "At most N (a quarter of the W-token context window)".
- **Sound tags (implemented)**: known TTS tags are hidden only in the chat display of assistant
  messages; stored text, history, `reply.*` payloads and TTS input remain verbatim. Hiding does
  not depend on the active TTS profile; if the profile snapshot is not loaded yet or declares no
  tags, nothing is hidden. The display leaves arbitrary brackets (`[note]`, `[1]`, links) untouched
  and never rewrites history.
- **Audio devices and the microphone meter (implemented)**: device IDs are opaque strings from
  the OS/backend and may change when hardware is re-enumerated; a saved ID for an unplugged device
  stays selected as "Unavailable device — select another". Capture never falls back to another
  microphone (the failure is shown); playback retries once with the system default when the
  selected output device is invalid/unavailable. With the mic off the monitor opens the input
  device itself for the duration of the Audio tab, so an OS microphone-in-use indicator may
  appear; the meter is best-effort and not replayed after reconnect.
- **Voice limitations (implemented, hands-free with AEC)**: linear echo cancellation is always on with
  the microphone in cgo builds, the noise suppression toggle + 0–40 dB ceiling adjust the
  preprocessor live (default on/15 preserves the tuned 15/40/15 behavior), but `bargeIn` stays default off until the manual hardware smoke
  gate passes (turn it off for half-duplex if Lily still interrupts herself on some hardware;
  a headset's hardware mute switch is invisible to the backend — while muted there is no echo and
  no near-end speech). Calibration and tuning limits are listed in
  [audio-pipeline.md](../architecture/audio-pipeline.md#acoustic-echo-cancellation). Playback
  requests 48 kHz stereo as the desired format; the adapter reports the negotiated
  `PlaybackStream.Info()` and the pipeline converts clips to it (device format no longer
  assumed). `voice.interruption` carries only
  `{sessionId, conversationId, decision, transcript}` (legacy `emotion`/`style`/`retort` fields
  were removed from the event and DTO); a retort is an ordinary
  assistant reply written by the main LLM with the transient retort prompt.
- **No arbiter profile by default**: `arbiterProfileId` is empty in default settings; without it
  any user speech during `speaking` immediately yields (no `continue`/`retort`). The arbiter is
  optional: select a `decision` profile in Settings → Voice (a decision profile is
  created in Engine profiles; a local decision endpoint needs no API key); deleting the selected
  profile is blocked while it is in use. Built-in decision/retort prompts are visible read-only
  under "Decision and retort prompts (advanced)" and can be replaced by custom text or reset.
- **Mic off semantics are implemented**: the mic button controls only transcription/sending
  speech; it does not stop Lily's current reply or playback, and the user can turn the mic back on
  while Lily is speaking (barge-in applies when `bargeIn` is enabled). Switching the active
  conversation while the mic is on is guarded and waits for the voice intent ack before
  re-targeting the session; clearing the active conversation turns the mic off.
- **Journal window limits (implemented)**: the Journal reads files only — there is no clear, truncate or export action (rotation by the logging subsystem is the only lifecycle); updates are polled (no push), so new records appear with up to ~750 ms latency, and polling pauses while the window is hidden; the whole current or previous file (≤ 25 MiB cap) is loaded in memory and the list is a fixed-row (28 px) virtual window, not a table with column resizing or sorting; legacy/unparsable text lines have no level and are hidden under `Show` filters other than `All levels (Debug)` while remaining in the file (and visible in the file opened from OS); there is no regex search, no structured attribute filter and no per-level highlight beyond the chips; there is no level control when `LILY_LOG_LEVEL` comes from `.env` or the process environment (it overrides `config.json` and locks the select); "Open file location" is Windows-only; the theme has no toggle in the window (it follows `lily.theme` and relies on the `storage` event); the log path is fixed (`<configDir>/lily.log`); the recording-level status (`Saving…`/`Saved`/error) is rendered both beside the select and in the footer (two status nodes; a screen reader may announce it twice); the rotation divider lives inside the `role="listbox"` DOM (non-blocking conformance nit); frontend Journal modules have no unit tests yet (Vitest planned).
- **Frontend tests are planned**: no Vitest/test files exist yet (pure logic only when added, see
  [frontend.md](../standards/frontend.md)); `npm run lint` and `npm run build` are in CI.

## 11. Open questions for the owner

1. **Delete confirmation**: a confirm dialog (despite "minimum of modals") or an undo toast?
2. **Missing LLM profile**: guide the user to settings/onboarding on failure, or keep the config
   hint for MVP?
3. **Conversation titles**: auto-title from the first user message or manual rename, and is rename
   in the sidebar needed for MVP?
4. **Background generation**: show a "streaming" marker on other conversations in the sidebar?
5. **Failed message recovery**: retry action on failed assistant messages or keep retyping?
6. **Error wording**: provider errors verbatim (current) or a friendly UI summary with details on
   demand?

## Links

- [frontend.md](../standards/frontend.md) — stack, structure, Wails contract, voice UX rules
- [product-decisions.md](../product-decisions.md) — owner decisions (voice UX — items 10, 11, 12, 13; AEC — items 23, 24; context budget, audio devices, settings IA, sound tags — items 25–28)
- [audio-pipeline.md](../architecture/audio-pipeline.md) — voice states, half-duplex, cgo/VAD provisioning, barge-in/wake-word
- [ADR-0005](../decisions/0005-cgo-audio-build.md) — cgo boundary, per-session VAD, provisioning, CI
- [ADR-0006](../decisions/0006-app-tools.md), [ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md) — app tools, barge-in mechanics, playback/spool
- [ADR-0009](../decisions/0009-profiles-and-secrets.md), [ADR-0010](../decisions/0010-decision-model-arbiter.md), [ADR-0011](../decisions/0011-streaming-tts.md), [ADR-0012](../decisions/0012-decision-context-budget.md) — engine profiles/keyring secrets, decision-model arbiter and outcome prompts, streaming TTS, decision context-window budget
- [ADR-0014](../decisions/0014-llm-context-budget.md), [ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md), [ADR-0016](../decisions/0016-dialogue-statistics.md), [ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md), [ADR-0018](../decisions/0018-tts-phrase-limit.md), [ADR-0020](../decisions/0020-per-message-statistics.md) — LLM chat-history context budget, audio devices + microphone monitor, dialogue statistics, Journal window and JSON Lines logging, TTS phrase length limit, per-message statistics
- [overview.md](../architecture/overview.md) — runtime mode (desktop), MVP boundaries
- [opencode.md](../integrations/opencode.md), [discord.md](../integrations/discord.md) — future integrations
- [vision.md](../features/vision.md) — future vision feature
