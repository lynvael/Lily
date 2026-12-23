# UI/UX Design

Status: actual (MVP; voice/integrations — planned)
Date: 2026-12-23

This document describes the intended UI/UX of Lily: what is implemented in the first vertical slice
(text chat + settings) and the target UX for later stages. It gathers UX decisions previously
spread across [frontend.md](../standards/frontend.md), [product-decisions.md](../product-decisions.md)
(decisions 10–13) and [audio-pipeline.md](../architecture/audio-pipeline.md). Current-slice facts come
from `frontend/src/**` and `internal/bootstrap/app.go`. UI copy is English; Russian localization is
future i18n, so UI strings are quoted verbatim as in the code. **implemented** = exists in the first
slice; **planned (voice increment)** / **target UX** = agreed in docs, not built yet. The current
slice has no voice controls, no `conversation.created` handling, and Settings uses an explicit
Save button; voice/settings/DTO additions described below are marked planned.

## 1. UX principles

- **Calm minimalism**: two screens (chat, settings), no dashboards or decorative chrome; one accent
  colour (purple `primary`), neutral greys, thin scrollbars.
- **Answer-first**: chat is the landing screen; thread and composer dominate the viewport; settings
  are one nav click away.
- **One attention stream**: one active generation per conversation; while streaming the composer is
  disabled and the only secondary action is an explicit "Stop" button.
- **Predictability**: UI mirrors backend facts — streaming is driven by backend events, terminal
  status comes from `reply.done/failed/cancelled`; settings are saved explicitly with Save and the
  form re-syncs from `GetSettings()`. Target UX (planned voice increment): settings auto-save
  300 ms after the last edit (no Save button).
- **Minimum of modals**: no dialogs/overlays in the current slice; errors and statuses appear inline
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
  `aria-current="page"` when active. On the `chat` screen the conversation list is rendered below
  the nav.
- **Main area**: `ChatScreen` when `screen === "chat"`, otherwise `SettingsScreen`
  (`uiStore.screen`, default `"chat"`). Screen switching is instant state change, no route/URL.
- **Theme**: `uiStore.theme` (`"dark" | "light"`) in `localStorage` under `lily.theme`; anything but
  `"light"` means dark. `.dark` is toggled on `<html>`; `index.html` applies it inline before React
  mounts to avoid a flash. Toggle lives only in the sidebar header (Sun/Moon; `aria-label`
  "Switch to light theme" / "Switch to dark theme").
- **Window**: 1200×800, title "Lily" (`internal/bootstrap/app.go`); no minimum size, no responsive
  breakpoints.
- **Entry flow**: on mount `App` loads conversations; `useReplyEvents()` subscribes to stream events
  at `App` level so generation is not lost when opening settings.

**Implemented** (first slice):

| Area | Status | Notes |
|---|---|---|
| Chat | implemented | messages, composer, cancel, error banner; only `reply.*` events |
| Settings | implemented | default LLM model card only; explicit Save button with dirty/saving/saved states |

**Planned (voice increment / target UX, not built yet):**

| Area | Status | Notes |
|---|---|---|
| Voice controls (chat) | planned (voice increment) | mic button, state indicator, barge-in decisions, volume, `EnableMic(conversationID)`/`DisableMic()` — §8 |
| Settings: voice additions | planned (voice increment) | auto-save debounce (no Save button), STT/TTS profile selects, playback volume, free-text TTS voice, `bargeIn` toggle — §4, §9 |
| App tools | planned (voice increment) | `conversation.created {conversationId, title}` from `create_conversation` — §9 |
| Integrations (OpenCode, Discord) | planned | `features/integrations`, `IntegrationService` — §9 |

## 3. Chat screen (implemented)

- **Header**: `h1` = active conversation title (truncated) or "Chat" when none. While streaming,
  `StreamingIndicator` appears on the right: three animated `primary` dots, "Lily is typing…",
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
  - `pending`/`streaming`, empty content → three typing dots (`aria-label="Typing"`, 1.2 s
    `pulse-dot`, 0.2 s stagger); with content → dots appended inline after the text.
  - `failed` → destructive border/tint + inline caption "Generation failed — please try again."; the
    concrete error is in the banner.
  - `cancelled` → muted caption "Generation stopped."; `completed` → plain bubble. No timestamps,
    avatars, copy or retry controls.
- **Composer** (`Composer.tsx`): bottom bar with border-top; auto-growing `Textarea` (rows=1,
  `min-h-10`, grows up to 160 px / `max-h-40`, then scrolls) and a 40×40 primary icon button
  (`SendHorizontal`, `aria-label="Send message"`, textarea `aria-label="Message"`). `Enter` sends,
  `Shift+Enter` inserts a newline; whitespace-only input is not sent. Disabled when there is no
  active conversation, while sending or while streaming; the button is also disabled when trimmed
  input is empty. Placeholders: no conversation "Select or create a conversation first"; streaming
  "Lily is typing — wait for the reply or stop generation"; idle "Write a message… (Enter to send,
  Shift+Enter for a new line)".
- **Empty/loading states**: no conversation → "Select a conversation on the left or create a new
  one — then start chatting with Lily."; loading → "Loading messages…"; empty conversation → "This
  conversation is empty — write the first message.".
- **Sidebar conversation list** (`ConversationList.tsx`): header "Conversations" + ghost "New"
  button (`Plus`, `aria-label`/`title` "Create conversation"). Items are full-width truncated
  buttons with `aria-current` for the active one; delete icon (`Trash2`,
  `aria-label="Delete conversation \"…\""`) appears on hover/focus-within only. Loading →
  "Loading…"; empty → "No conversations yet — create the first one.". New conversations get the
  fixed title "New conversation" and are selected; deleting the active conversation clears the
  thread and selects the next one if any.
- **Optimistic send**: user message appears immediately; if `SendMessage` rejects, the optimistic
  copy is removed and the error goes to the banner. On success conversations are reloaded.
- **Streaming across screens/conversations**: the event subscription is app-level, so opening
  settings does not interrupt a reply. `applyReplyEvent` ignores events for non-active
  conversations; switching conversations clears `streamingMessageId` and loads stored messages (§10).
- Current slice subscribes only to `reply.*` events; `conversation.created` (app tools) and voice
  events are planned (voice increment) and not handled by the current frontend (§9).

## 4. Settings screen (implemented)

Centered column (`max-w-2xl`), header "Settings", subtitle "Default model changes apply to the next
message.". One card "Default model" (description "LLM profile, system prompt and default generation
parameters.").

- **LLM profile**: `Select` ("LLM profile", placeholder "Select a profile"); options show
  `profile.model || profile.id` with endpoint as muted suffix. Empty `llmProfiles` → hint "No
  profiles configured — add them in the Lily config."; no onboarding or config link.
- **System prompt**: `Textarea` (4 rows), placeholder "Define how Lily should behave…".
- **Generation params**: fieldset "Generation parameters" with note "Leave a field empty to keep the
  parameter unset (null) and use the backend default; 0 is an explicit value.". Values are edited as
  strings in a 2-column grid (`sm:grid-cols-2`); empty field → `null` in the update request, `0` is
  sent explicitly. `GetSettings` returns materialized defaults, so fields show numbers on load; only
  `seed` is nullable (`""` when null).

| Field | Rule | Hint / key error |
|---|---|---|
| Temperature | 0…2 | "0 — precise, 2 — creative" |
| Top P | (0…1] | "Probability mass of tokens"; "Value must be greater than 0" |
| Top K | integer ≥ 0 | "0 — no limit" |
| Max tokens | integer ≥ 1 | "Reply length limit" |
| Presence penalty | −2…2 | "Penalty for topics already mentioned" |
| Frequency penalty | −2…2 | "Penalty for frequent repetitions" |
| Seed | integer | "Reproducible replies" |
| Stop sequences | comma-separated, ≤ 4 | placeholder "For example: STOP, END"; hint "Stops generation on substrings, comma-separated (up to 4)." |

Validation runs live before sending: "Enter a number", "Whole number required", "Number is too
large" (safe-integer limit), "Minimum N", "Maximum N", "At most 4 sequences". Invalid fields get
`aria-invalid` and replace their hint with the error via `aria-describedby`.

- **Footer** (`role="status" aria-live="polite"`): status left, primary "Save" button right, disabled
  while `!isDirty || !isValid || saving`. Priority: saving → spinner + "Saving…"; error →
  destructive truncated clickable text (click dismisses, full text in `title`); saved and clean →
  check icon + "Saved"; dirty → "Unsaved changes"; else empty. Dirty is compared to the last
  loaded/saved settings; after save the form re-syncs from re-read `GetSettings()` because the
  backend normalizes/merges params.
- **Screen states**: first load → centered spinner "Loading settings…"; load failure with no data →
  error text (or "Could not load settings.") + outline "Retry".

### Planned (voice increment) — settings additions (not implemented)

The current slice has only the default LLM model card and uses the explicit Save button/dirty
statuses above. The planned voice increment changes Settings as follows (target DTO fields
`playbackVolume`, `ttsVoice`, `bargeIn`, `sttProfiles`, `ttsProfiles` do not exist in the current
`SettingsService` DTO yet):

- All settings changes are auto-saved 300 ms after the last edit; the manual Save button is
  removed, while Saving…/Saved statuses remain; invalid values are not saved and show an inline
  error.
- Add STT/TTS profile selects (`sttProfiles`/`ttsProfiles`, target DTO), a playback volume slider
  0–100% (mapped to `playbackVolume` 0..1), a free-text `ttsVoice` input (placeholder:
  engine/profile default; no voice list from the provider yet — a select replaces it later), and
  a `bargeIn` toggle (default off, labelled "Voice barge-in (headphones only)" with a hint that it
  requires headphones and that switching it off gives the safe half-duplex behavior for speakers;
  no AEC yet). Playback volume is applied to current playback immediately via
  `VoiceService.SetVolume` (target voice service) while `playbackVolume` is persisted through the
  debounced settings save.

## 5. State matrix

**Implemented (current slice):**

| Screen | State | UI |
|---|---|---|
| Sidebar | loading, empty list / no conversations | "Loading…" / "No conversations yet — create the first one." |
| Sidebar | list error | chat `ErrorBanner` (visible on chat screen only) |
| Chat | no active conversation / loading / empty | thread hint / "Loading messages…" / "This conversation is empty — write the first message." |
| Chat | sending | composer + send button disabled |
| Chat | streaming / cancelling | header indicator + "Stop" / "Stopping…"; composer disabled; typing dots |
| Chat | message `failed` / `cancelled` | inline caption + tint; banner for `failed` |
| Settings | loading (no data) / load error | "Loading settings…" / error text + "Retry" |
| Settings | no LLM profiles | hint under the select |
| Settings | invalid field / dirty and valid | inline error, `aria-invalid`, Save disabled / "Unsaved changes", Save enabled |
| Settings | saving / saved and clean | "Saving…", Save disabled / check + "Saved" |
| Settings | save error | destructive footer text, Save enabled if still dirty |

**Planned (voice increment / target UX, not implemented):**

| Screen | State | UI |
|---|---|---|
| Chat / voice | mic on, listening/capturing/transcribing | Mic button active; state indicator + `micEnabled` from `voice.state` |
| Chat / voice | thinking / speaking (mic off) | state indicator keeps showing the reply; mic off never cancels it; playback continues |
| Chat / voice | speaking with barge-in (`bargeIn=true`) | capture stays active; `arbitrating` shown while the arbiter decides; `voice.interruption` decision (`yield`/`continue`/`retort`) may show inline |
| Settings | editing (debounce 300 ms) / saving / saved | pending auto-save (no Save button) / spinner + "Saving…" / check + "Saved" |
| Settings | invalid field / save error | inline error, `aria-invalid`; value not auto-saved / destructive footer text, next edit retries |

## 6. Errors and feedback

- **Placement**: chat-level failures (list/select/create/delete/send/cancel rejects, `reply.failed`,
  failed event without `messageId`) go to `chatStore.error` → `ErrorBanner`; a failed assistant
  message also gets its inline caption. Settings load failure without data takes the whole screen;
  save failure goes to the footer status; field validation is inline under the field. No toasts, no
  modal error dialogs.
- **Wording**: UI texts are short English sentences ("Generation failed — please try again.",
  "Generation stopped.", "Could not load settings.", fallback "Unknown error"). Provider/backend
  errors pass through as text from Go (`errorMessage` in `lib/utils.ts`); the UI neither translates
  nor classifies them.
- **No secrets**: the `Settings` DTO carries only profile `id/model/endpoint`; API keys stay in
  `.env`/env on the Go side and never reach the UI. No browser network calls to providers.
- **Cancellation is explicit**: only the "Stop" button triggers it (no timeout auto-cancel),
  available only while streaming in the active conversation.

## 7. Visual language and accessibility

- **Tokens** (`styles/globals.css`, Tailwind v4 CSS-first): OKLCH palette, light in `:root`, dark
  overrides in `.dark` (`color-scheme: dark`). `primary` purple (light `oklch(0.51 0.24 293)`, dark
  `oklch(0.68 0.19 293)`); `destructive` red; neutrals hue 285. Radius `--radius: 0.625rem` with
  derived `sm/md/lg/xl`. Light background slightly warm, dark deep neutral.
- **Typography**: sans stack starting with "Segoe UI", system fallbacks, emoji fonts; body
  `antialiased`; `text-sm` body, `text-xs` captions/hints, `text-base`/`text-xl` headers.
- **Details**: thin scrollbars globally (`scrollbar-width: thin`, thumb `--border`); streaming dots
  use `pulse-dot` (opacity 0.25→1, −2 px translate, 1.2 s); icons `lucide-react`; primitives are
  shadcn/ui-style components in `components/ui` (Button with cva variants, Card, Input, Label,
  Select on Radix, Textarea) with `radix-ui` and `cn`.
- **Accessibility**: visible focus (`focus-visible` ring-2 `ring-ring` on custom buttons, 3 px
  `ring-ring/50` in shadcn Button); `aria-current` on nav and active conversation; icon buttons
  have `aria-label`; decorative icons `aria-hidden`; `role="log"` on the thread,
  `role="status" aria-live="polite"` on streaming and settings status, `role="alert"` on the error
  banner; `aria-invalid`/`aria-describedby` on params; keyboard: Enter/Shift+Enter in composer,
  native button/Select focus order, delete reachable via keyboard (shown on `focus-within`/
  `focus-visible`). Contrast relies on OKLCH tokens; param labels use standard Latin names
  (Temperature, Top P, …).

## 8. Voice UX (planned voice increment / target UX; not implemented)

From [frontend.md](../standards/frontend.md), [audio-pipeline.md](../architecture/audio-pipeline.md)
and [ADR-0007](../decisions/0007-barge-in-arbiter.md); reference is the OpenAI voice mode
(decision 10):

- **Single activation point**: one microphone on/off button in chat (`VoiceService.EnableMic(conversationID)`
  / `DisableMic()`). `EnableMic` passes the ID of the currently open conversation (it must exist:
  new conversations are created by the model's `create_conversation` app tool —
  `conversation.created` refreshes the list and switches to it — or by the UI "New conversation"
  action); VAD segmentation happens inside Go. The UI stays on the chat screen: voice turns are
  ordinary messages in that conversation, `reply.*` events stream the answer, and
  `voice.transcript {conversationId, text}` reports the recognized user text.
- **Mic semantics**: mic off is *only* "do not transcribe speech to text and do not send it to
  chat". It closes capture and makes barge-in impossible, but it does **not** cancel Lily's
  current reply/playback/TTS and does **not** end the voice session; the answer keeps playing and
  the state moves to `idle` only after it finishes. Mic on makes capture/VAD active (including
  during `speaking` when barge-in is enabled).
- **Honest state indicator**: `listening → capturing → transcribing → arbitrating → thinking →
  speaking`, fed only by `voice.state` events `{state, sessionId, conversationId, micEnabled,
  error?}` from Go; no UI timers or guesses; `micEnabled` and the turn state are shown
  independently; state exposed with ARIA.
- **Barge-in (headphones-first, planned voice increment)**: the `bargeIn` setting (default off) enables
  capture/VAD during `speaking`; without AEC, speakers should keep it off — the half-duplex
  fallback drops frames during `speaking` as before. When enabled, a user phrase during
  `speaking` is transcribed and either immediately interrupts Lily (no arbiter / arbiter
  error/timeout → `yield`), or the optional arbiter decides: `yield` (cancel playback/TTS and the
  current generation, process the user phrase next), `continue` (finish the current reply; the
  phrase is queued and answered next with an emotion/style directive), `retort` (short
  in-character reply first, then the user phrase). `voice.interruption {sessionId,
  conversationId, decision, transcript, emotion?, style?, retort?}` informs the UI; `arbitrating`
  is shown while the arbiter runs.
- **Volume and devices**: playback volume and free-text TTS voice are the planned settings described
  in §4 (not in the current DTO/UI); microphone/speaker selection appears only if the backend
  exposes devices.
- **Errors**: missing active STT/TTS profile, provider failure, empty LLM reply (`ReplyFailed` from
  `thinking`) or TTS/synthesis failure (`SpeakingFailed` from `speaking`) are reported by Go; the
  UI shows the message and the session returns to `listening` (or `idle` if mic is off). Mic off
  never cancels the current reply.
- **Server/no-cgo mode**: `GetVoiceStatus().available=false` and `EnableMic` returns an error;
  local voice controls are hidden or disabled based on the backend status, not a frontend build
  flag.
- **Future**: wake-word, AEC (speaker-safe barge-in), TTS voice picker when a provider exposes
  voices. No extra voice screens: controls live in chat and settings.

## 9. Future screens and extensions (planned, not implemented)

- **Voice controls in chat**: `features/voice` + `stores/voiceStore` per §8 (planned voice increment).
- **Settings: voice additions and auto-save**: see §4 "Planned (voice increment)" (not implemented;
  target DTO fields do not exist in the current `SettingsService` DTO/UI yet).
- **App tools**: `conversation.created {conversationId, title}` from `create_conversation` will
  refresh and select the new conversation in chat and voice ([ADR-0006](../decisions/0006-app-tools.md));
  current frontend handles only `reply.*` events (planned voice increment).
- **Voice events**: `voice.state`, `voice.transcript`, `voice.interruption` and `VoiceService`
  are planned (voice increment); not emitted/generated by the current slice (§8).
- **OpenCode**: `features/integrations` + `IntegrationService` — connection, session bindings,
  status; tool events may surface as status (future), reasoning ignored, permissions not
  auto-approved — see [opencode.md](../integrations/opencode.md); UI design not fixed in docs yet.
- **Discord**: server/headless bot (text + voice); bindings and status via `IntegrationService`; see
  [discord.md](../integrations/discord.md); UI unspecified.
- **Vision (VLLM)**: future "eyes" for text-only models (screen/webcam); not MVP; see
  [vision.md](../features/vision.md); UI surface not designed yet.

## 10. Known limitations and UX backlog of the current slice

- **No confirmation or undo for deleting a conversation**; one click removes history. Deleting during
  an active stream does not call cancel from the UI (mock cancels internally; real behavior depends
  on Go).
- **No retry/regenerate/copy** for failed or completed messages — the inline caption says "try
  again", but the user retypes.
- **No conversation rename** (domain has `Rename`, no service/UI); new conversations keep "New
  conversation" — no auto-title from the first message.
- **No onboarding without an LLM profile**: settings only show a hint; sending fails with a backend
  error in the banner; nothing links to the config.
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
- **Mock mode**: without bindings or with `VITE_BACKEND=mock` the app runs on an in-memory mock with
  canned replies and demo triggers `/fail`, `/slow`; data is not persisted and the UI does not
  indicate demo mode.
- **Settings cover only the default LLM model** in the current slice (explicit Save, dirty/saving/
  saved states); STT/TTS profiles, playback volume, TTS voice (free-text), barge-in toggle,
  auto-save debounce, devices and integration settings are planned (voice increment; §4, §9).
  Settings changes apply to the next message/turn; target voice settings apply on the next turn
  (volume also immediately to playback; `bargeIn` to the next frame/frame decision).
- **Voice features are planned (voice increment), not in the current slice**: barge-in is
  headphones-first and has no AEC yet; with `bargeIn=true` and speakers, Lily's own voice can
  trigger VAD; default is off (half-duplex fallback). Speech echo cancellation is a future item.
- **No arbiter profile by default** (target voice increment): `arbiterProfileId` is empty in
  `config.example.json`; without it any user speech during `speaking` immediately yields (no
  `continue`/`retort`). Configuring it requires editing `config.json`; there is no settings UI
  for it.
- **Planned mic off semantics** (voice increment, not exposed in UI yet): the mic button only
  controls transcription/sending speech; it does not stop Lily's current reply or playback, and
  the user can turn the mic back on while Lily is speaking (barge-in applies when `bargeIn` is
  enabled).
- **No component/interaction tests** (Vitest for pure logic only, see
  [frontend.md](../standards/frontend.md)).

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
- [product-decisions.md](../product-decisions.md) — owner decisions (voice UX — items 10, 11, 12, 13)
- [audio-pipeline.md](../architecture/audio-pipeline.md) — voice states, half-duplex, cgo/VAD provisioning, barge-in/wake-word
- [ADR-0005](../decisions/0005-cgo-audio-build.md) — cgo boundary, per-session VAD, provisioning, CI
- [ADR-0006](../decisions/0006-app-tools.md), [ADR-0007](../decisions/0007-barge-in-arbiter.md) — app tools, barge-in/arbiter
- [overview.md](../architecture/overview.md) — runtime modes (desktop/server), MVP boundaries
- [opencode.md](../integrations/opencode.md), [discord.md](../integrations/discord.md) — future integrations
- [vision.md](../features/vision.md) — future vision feature
