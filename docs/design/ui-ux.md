# UI/UX Design

Status: actual (MVP implemented: text chat, settings with auto-save, engine profiles with write-only secrets, arbiter/retort prompts, voice controls, noise suppression toggle + 0–40 dB level slider, streaming TTS backend, startup error screen; integrations — planned; updated 2026-12-24: profile-form descriptor guard, snapshot keyring availability, delete clears keyring, removed legacy barge-in event fields, hands-free barge-in copy with echo cancellation and noise suppression controls)
Date: 2026-12-24

This document describes the intended UI/UX of Lily: what is implemented in the MVP (text chat,
settings, voice controls, startup error screen) and the target UX for later stages (integrations).
It gathers UX decisions previously spread across [frontend.md](../standards/frontend.md),
[product-decisions.md](../product-decisions.md) (decisions 10–15) and
[audio-pipeline.md](../architecture/audio-pipeline.md). Implemented facts come from
`frontend/src/**` and `internal/bootstrap/app.go`. UI copy is English; Russian localization is
future i18n, so UI strings are quoted verbatim as in the code. **implemented** = exists in the
MVP; **planned** / **future** = agreed in docs, not built yet. Settings auto-save all edits
(300 ms debounce, no Save button), the chat screen has the microphone button and voice state
indicator, `conversation.created` is handled, and a startup failure shows the `Lily cannot start`
screen; only integrations (and OpenCode as a future separate dialogue window), Vitest tests and
the items listed in §8–§9 remain planned/future.

## 1. UX principles

- **Calm minimalism**: two screens (chat, settings), no dashboards or decorative chrome; one accent
  colour (purple `primary`), neutral greys, thin scrollbars.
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
- **Entry flow**: `main.tsx` awaits `initBackend()` before rendering `App`; if backend selection
  fails (for example a production build without generated Wails bindings), it renders the startup
  error screen `Lily cannot start` with the error text instead of the app. On mount `App` loads
  conversations and voice status (`loadStatus()`); `useReplyEvents()` and `useVoiceEvents()`
  subscribe to stream and voice events at `App` level so generation is not lost when opening
  settings; voice settings/status are synced on startup.

**Implemented (MVP):**

| Area | Status | Notes |
|---|---|---|
| Chat | implemented | messages, composer with mic button, cancel, error banner, voice state indicator; `reply.*` and `conversation.created` events plus voice events — §3, §8 |
| Settings | implemented | default LLM model card + voice and speech card + engine profiles card (LLM/STT/TTS/decision, schema-driven params, write-only keys); auto-save debounce (no Save button) for settings, immediate save for profiles — §4 |
| App tools | implemented | `conversation.created {conversationId, title}` from `create_conversation` refreshes the list and selects the new conversation — §9 |
| Voice controls (chat) | implemented | mic button, state indicator, barge-in indicator, volume, `EnableMic(conversationID)`/`DisableMic()` — §8 |
| Startup error screen | implemented | `Lily cannot start` with the backend-init error text when `initBackend()` fails (e.g. production without bindings) — §2, §6 |

**Planned (not built yet):**

| Area | Status | Notes |
|---|---|---|
| Discord integration UI | planned | `features/integrations`, `IntegrationService` — §9 |
| OpenCode window | planned | future app tool/subagent with its own separate dialogue window (claudian-like), not an in-chat screen — §9 |

## 3. Chat screen (implemented)

- **Header**: `h1` = active conversation title (truncated) or "Chat" when none. On the right,
  `VoiceIndicator` (§8) and, while streaming, `StreamingIndicator`: three animated `primary` dots
  ("Lily is typing…"), `role="status" aria-live="polite"`, and outline `sm` button "Stop" →
  "Stopping…" disabled while the cancel call is in flight. Cancel calls `CancelGeneration`;
  terminal state is awaited via `reply.cancelled`, not assumed locally.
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
- **Composer** (`Composer.tsx`): bottom bar with border-top; a 40×40 `MicButton` on the left (§8),
  an auto-growing `Textarea` (rows=1, `min-h-10`, grows up to 160 px / `max-h-40`, then scrolls)
  and a 40×40 primary icon button (`SendHorizontal`, `aria-label="Send message"`, textarea
  `aria-label="Message"`). `Enter` sends, `Shift+Enter` inserts a newline; whitespace-only input
  is not sent. The textarea and send button are disabled when there is no active conversation,
  while sending or while streaming; the button is also disabled when trimmed input is empty. The
  mic button stays usable while streaming (mic on/off never blocks text). Placeholders: no
  conversation "Select or create a conversation first"; streaming "Lily is typing — wait for the
  reply or stop generation"; idle "Write a message… (Enter to send, Shift+Enter for a new line)".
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
- **Streaming across screens/conversations**: the event subscriptions are app-level, so opening
  settings does not interrupt a reply. `applyReplyEvent` ignores events for non-active
  conversations; switching conversations clears `streamingMessageId` and loads stored messages (§10).
- **Voice turns in the thread**: `voice.transcript` for the active conversation appends an
  optimistic user message (ids prefixed `temp_voice_`, duplicate events deduped) and marks a voice
  turn; when the reply reaches a terminal `reply.done`/`reply.failed`/`reply.cancelled` event,
  `chatStore` reconciles the thread from `GetConversation` (replacing the temporary user message
  with the stored one). Voice turns also stream through the same `reply.*` events.
- **App tools**: `conversation.created` reloads the conversation list and selects the new
  conversation (`handleConversationCreated`), in text and voice turns; the origin reply keeps
  streaming in its conversation.
- **Voice events**: `useVoiceEvents()` subscribes to `voice.state`, `voice.transcript`,
  `voice.interruption` at `App` level (§8).

## 4. Settings screen (implemented)

Scrollable centered column (`max-w-2xl`), header "Settings", subtitle "Changes are saved
automatically and apply to the next message or voice turn.". Three cards: "Default model"
(description "LLM profile, system prompt and default generation parameters."), "Voice and
speech" (see below) and "Engine profiles" (last, see "Engine profiles card" below). Settings
edits are auto-saved 300 ms after the last change (no Save button); profile create/edit/delete
and secret set/clear are immediate calls and show their own inline statuses.

- **LLM profile**: `Select` ("LLM profile", placeholder "Select a profile"); options show
  `profile.model || profile.id` with endpoint as muted suffix. The profile list comes from
  `ProfilesService.GetProfiles()`; empty list → hint "No profiles configured — add one in Engine
  profiles below.".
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

- **Footer** (`role="status" aria-live="polite"`): status left; outline "Retry" button on the
  right when an error is shown and no save is in progress. Priority: saving/pending → spinner +
  "Saving…"; error → destructive truncated clickable text (click dismisses, full text in
  `title`); invalid fields → "Fix invalid fields to save"; saved → check icon + "Saved"; else
  empty. Edits are debounced 300 ms (`SETTINGS_SAVE_DEBOUNCE_MS`), saved in serialized batches
  (latest value wins), and flushed when leaving the screen or on `beforeunload`. Invalid values
  are not sent; the form re-syncs from re-read `GetSettings()` after saves without overwriting
  values edited meanwhile.
- **Screen states**: first load → centered spinner "Loading settings…"; load failure with no data →
  error text (or "Could not load settings.") + outline "Retry".

### Voice and speech card (implemented)

Second card, title "Voice and speech", description "Speech recognition, speech synthesis and
playback. Changes apply to the next voice turn; volume applies to playback immediately.". Fields:

- **STT profile** and **TTS profile** selects: options come from `ProfilesService` (`type: "stt"` /
  `"tts"`), show `model || id` with endpoint as muted suffix; the first item is "None (not
  selected)" mapping to an empty id; empty lists show "No profiles configured — add one in Engine
  profiles below.".
- **TTS voice**: free-text input `ttsVoice` (placeholder "Engine default", max 100 characters,
  validation "At most 100 characters"; hint "Free-text voice name for the TTS provider; leave
  empty to use the engine or profile default."). No voice list from the provider yet.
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
  replies are written by the main LLM with the retort prompt below. Empty = Lily yields
  immediately. Used when voice barge-in is on.".
- **Built-in decision prompt**: read-only `<pre>` (max height, scrollable, monospace) showing
  `arbiterDefaultPrompt` from `GetSettings()` (fallback text if absent).
- **Custom decision prompt (replaces built-in)**: `Textarea` `arbiterSystemPrompt` (placeholder
  "Leave empty to use the built-in prompt shown above", max 8000 characters, validation "At most
  8000 characters"), "Reset to default" button (disabled when empty) setting it to `""`; hint
  "Outcome choices yield / continue / retort stay fixed; custom text replaces the built-in prompt.
  Only used when a decision model is selected.".
- **Built-in retort prompt**: read-only `<pre>` showing `arbiterRetortDefaultPrompt`.
- **Custom retort prompt (appended to the main LLM system prompt for retort replies)**:
  `Textarea` `arbiterRetortPrompt` (same length rule/placeholder), "Reset to default"; hint "Used
  only for retort replies; yield replies use no instruction and continue replies are queued. The
  prompt is transient and is not stored in the conversation.".
- **Playback volume**: `Slider` 0–100% mapped to `playbackVolume` 0..1, with a numeric `N%`
  label; it calls `VoiceService.SetVolume` immediately (live playback) while persistence goes
  through the debounced settings save; hint "Applies to playback immediately and is saved
  automatically." (or "Live playback is unavailable in this build; the value is still saved."
  when the voice status settled with `available=false`).

### Engine profiles card (implemented)

Third card, title "Engine profiles", description "Configure LLM, STT, TTS and decision engines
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

## 5. State matrix

**Implemented (MVP):**

| Screen | State | UI |
|---|---|---|
| Sidebar | loading, empty list / no conversations | "Loading…" / "No conversations yet — create the first one." |
| Sidebar | list error | chat `ErrorBanner` (visible on chat screen only) |
| Chat | no active conversation / loading / empty | thread hint / "Loading messages…" / "This conversation is empty — write the first message." |
| Chat | sending | composer + send button disabled |
| Chat | streaming / cancelling | header indicator + "Stop" / "Stopping…"; composer disabled; typing dots |
| Chat | message `failed` / `cancelled` | inline caption + tint; banner for `failed` |
| Chat / voice | mic off and idle (voice available) | `VoiceIndicator` hidden; `MicButton` outline |
| Chat / voice | mic on, listening/capturing/transcribing | `MicButton` active (`aria-pressed`, primary ring); indicator shows the state label and "Mic on"/"Mic off" from `voice.state` |
| Chat / voice | thinking / speaking (mic off) | indicator keeps showing the reply; mic off never cancels it; playback continues |
| Chat / voice | speaking with barge-in (`bargeIn=true`) | capture stays active; "Deciding how to respond…" for `arbitrating`; inline "Barge-in: Lily stopped/continued/retorted" |
| Chat / voice | voice unavailable (unsupported `!cgo` compilation; builds are CGO-only; server mode planned) | mic button disabled with title "Voice is unavailable in this build"; status failure → alert + "Retry" |
| Chat / voice | voice error | dismissible error line in the indicator, `role="alert"`; state returns from Go |
| Settings | loading (no data) / load error | "Loading settings…" / error text + "Retry" |
| Settings | no LLM/STT/TTS/decision profiles | hint under the select ("No profiles configured — add one in Engine profiles below.") |
| Settings | editing (debounce 300 ms) / saving / saved | pending auto-save (no Save button) / spinner + "Saving…" / check + "Saved" |
| Settings | invalid field | inline error, `aria-invalid`, "Fix invalid fields to save"; value not auto-saved (arbiter prompts: "At most 8000 characters") |
| Settings | save error | destructive footer text, "Retry" button; next edit retries together with the failed batch |
| Settings / profiles | loading / load error | "Loading profiles…" / error + "Retry" |
| Settings / profiles | creating/editing a profile | inline form with schema params, required/min/max validation, bool Switch default false, enum "Default (<value>)"/"Not set", key name in create mode too, "Create profile"/"Save profile", inline backend error, "Profile saved." |
| Settings / profiles | engine descriptor missing | inline error; existing params preserved; Save/Create disabled |
| Settings / profiles | deleting an in-use profile | inline confirm shows the backend "in use" error; profile stays; successful delete removes the profile and clears its derived keyring key (Go) |
| Settings / secrets | derived key source env/.env/keyring/none | status pill and key name read-only (derived `LILY_<TYPE>_<ID>`); env/.env override warning; keyring-unavailable notice (snapshot-level `keyringAvailable` probe, independent of profile count) with disabled controls |
| Settings / secrets | set/replace/clear | inline "Key stored."/"Key cleared." or error; input cleared after save; key value never shown |
| Startup | backend init failure | full-screen `Lily cannot start` heading + error text (e.g. `wails3 generate bindings` hint) |

**Planned (not implemented):** Discord integration screens (`IntegrationService`); OpenCode as a separate future dialogue window (app tool/subagent) — §9.

## 6. Errors and feedback

- **Placement**: chat-level failures (list/select/create/delete/send/cancel rejects, `reply.failed`,
  failed event without `messageId`) go to `chatStore.error` → `ErrorBanner`; a failed assistant
  message also gets its inline caption. Settings load failure without data takes the whole screen;
  save failure goes to the footer status; field validation is inline under the field. Voice errors
  (failed mic enable, session errors from `voice.state.error`, status load failure) live in
  `voiceStore.error`: a dismissible line in the `VoiceIndicator` (or the mic button title when
  voice is unavailable, and an alert with "Retry" when the status request failed). A backend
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
  derived `sm/md/lg/xl`. Light background slightly warm, dark deep neutral.
- **Typography**: sans stack starting with "Segoe UI", system fallbacks, emoji fonts; body
  `antialiased`; `text-sm` body, `text-xs` captions/hints, `text-base`/`text-xl` headers.
- **Details**: thin scrollbars globally (`scrollbar-width: thin`, thumb `--border`); streaming dots
  use the `streaming-dot` class with the `pulse-dot` animation (opacity 0.25→1, −2 px translate,
  1.2 s); icons `lucide-react`; primitives are shadcn/ui-style components in `components/ui`
  (Button with cva variants, Card, Input, Label, Select on Radix, Slider, Switch, Textarea) with
  `radix-ui` and `cn`.
- **Accessibility**: visible focus (`focus-visible` ring-2 `ring-ring` on custom buttons, 3 px
  `ring-ring/50` in shadcn Button); `aria-current` on nav and active conversation; icon buttons
  have `aria-label`; decorative icons `aria-hidden`; `role="log"` on the thread,
  `role="status" aria-live="polite"` on streaming, voice indicator and settings status,
  `role="alert"` on the error banner and voice errors; `aria-invalid`/`aria-describedby` on
  params and `ttsVoice`; `aria-pressed` on the mic button; keyboard: Enter/Shift+Enter in composer,
  native button/Select focus order, delete reachable via keyboard (shown on `focus-within`/
  `focus-visible`). Contrast relies on OKLCH tokens; param labels use standard Latin names
  (Temperature, Top P, …).

## 8. Voice UX (implemented)

From [frontend.md](../standards/frontend.md), [audio-pipeline.md](../architecture/audio-pipeline.md),
[ADR-0007](../decisions/0007-barge-in-arbiter.md) and [ADR-0013](../decisions/0013-echo-cancellation.md);
reference is the OpenAI voice mode (decision 10). Implemented in `frontend/src/features/voice`
(`MicButton`, `VoiceIndicator`, `useVoiceEvents`), `stores/voiceStore` and `App.tsx`:

- **Single activation point**: one microphone on/off button in the composer (`MicButton`,
  `VoiceService.EnableMic(conversationID)` / `DisableMic()`). `EnableMic` passes the ID of the
  currently open conversation (it must exist: new conversations are created by the model's
  `create_conversation` app tool — `conversation.created` refreshes the list and switches to it —
  or by the UI "New conversation" action); the button is disabled when the mic is off and no
  conversation is active, and its title hints "Select or create a conversation first". VAD
  segmentation happens inside Go. The UI stays on the chat screen: voice turns are ordinary
  messages in that conversation, `reply.*` events stream the answer, and
  `voice.transcript {conversationId, text}` reports the recognized user text (shown as an
  optimistic user message and reconciled on the terminal event).
- **Mic button semantics**: mic off is *only* "do not transcribe speech to text and do not send it
  to chat". It closes capture and makes barge-in impossible, but it does **not** cancel Lily's
  current reply/playback/TTS and does **not** end the voice session; the answer keeps playing and
  the state moves to `idle` only after it finishes. Mic on makes capture/VAD active (including
  during `speaking` when barge-in is enabled). While the mic is on, switching the active
  conversation in the sidebar re-targets the session (`EnableMic(newId)`); clearing the active
  conversation calls `DisableMic()`.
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
- **Volume and devices**: the playback volume slider and free-text TTS voice field live in the
  Settings "Voice and speech" card (§4); volume applies to current playback immediately through
  `VoiceService.SetVolume` and persists via the debounced save. Microphone/speaker selection
  appears only if the backend exposes devices (future).
- **Errors**: missing active STT/TTS profile, provider failure, empty LLM reply (`ReplyFailed` from
  `thinking`), TTS/synthesis failure (`SpeakingFailed` from `speaking`) or a failed `EnableMic`
  call are reported by Go; the UI shows the message (dismissible line in the indicator or the mic
  button title for availability) and the session returns to `listening` (or `idle` if mic is off).
  Mic off never cancels the current reply.
- **`!cgo` stub / server mode (planned)**: `GetVoiceStatus().available=false` and `EnableMic` returns an error (builds are CGO-only; server mode is planned and the final build tag/guard pending); the
  local voice controls are hidden/disabled based on the backend status (`MicButton` disabled with
  the unavailable title, `VoiceIndicator` hidden unless the status request failed — then an alert
  with "Retry"), not a frontend build flag.
- **Future**: wake-word, streaming STT, TTS voice picker when a provider exposes voices, device
  selection. No extra voice screens: controls live in chat and settings. (Streaming TTS and
  always-on linear echo cancellation are implemented in the backend with no off switch for AEC;
  the noise suppression toggle and 0–40 dB level slider live in the voice settings card.)

## 9. Future screens and extensions (planned, not implemented)

- **OpenCode**: a future app tool/subagent invoked by Lily's main model; OpenCode keeps its own
  dialogue in a **separate window** (like claudian for Obsidian), not an in-chat panel and not an
  `IntegrationService` screen. Lily does not build its own agent harness; permissions are not
  auto-approved — see [opencode.md](../integrations/opencode.md); UI design not fixed in docs yet.
- **Discord**: planned server/headless bot (text + voice); bindings and status via
  `IntegrationService`; see [discord.md](../integrations/discord.md); UI unspecified.
- **Vision (VLLM)**: future "eyes" for text-only models (screen/webcam); not MVP; see
  [vision.md](../features/vision.md); UI surface not designed yet.

Implemented and therefore no longer in this list: voice controls in chat, settings voice additions
and auto-save, `conversation.created` handling, the startup error screen, and the `voice.*`
events/`VoiceService` (§2–§4, §6, §8).

## 10. Known limitations and UX backlog of the MVP

- **No confirmation or undo for deleting a conversation**; one click removes history. Deleting during
  an active stream does not call cancel from the UI (mock cancels internally; real behavior depends
  on Go).
- **No retry/regenerate/copy** for failed or completed messages — the inline caption says "try
  again", but the user retypes.
- **No conversation rename** (domain has `Rename`, no service/UI); new conversations keep "New
  conversation" — no auto-title from the first message.
- **No onboarding without an LLM profile**: settings only show a hint under the select and the
  Engine profiles card is below on the same screen; sending fails with a backend error in the
  banner; no dedicated setup wizard.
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
  `/slow`; data is not persisted and the UI does not indicate demo mode. The mock is absent from
  the production bundle: production without generated bindings shows `Lily cannot start` with the
  `wails3 generate bindings` hint instead of falling back to the mock.
- **Settings cover the default LLM model, the voice and speech card (STT/TTS/arbiter selects,
  arbiter prompts, free-text TTS voice, barge-in toggle, noise suppression toggle + 0–40 dB level
  slider, playback volume; auto-save, no Save button) and the engine profiles card (LLM/STT/TTS/decision CRUD, schema-driven params, write-only
  keys; profile deletion clears the derived keyring key; immediate save)** (§4). No microphone/speaker device selection and no TTS voice list from
  the provider. There is no migration from the legacy `config.json` engine sections: profiles are
  created in the app (`profiles.json`); legacy keys are ignored. Settings/profile changes apply to
  the next message/turn (arbiter config to the next barge-in attempt); volume also applies
  immediately to playback and `bargeIn` to the next frame/speech decision.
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
  optional: select a `decision` profile in Settings → Voice and speech (a decision profile is
  created in Engine profiles; a local decision endpoint needs no API key); deleting the selected
  profile is blocked while it is in use. Built-in decision/retort prompts are visible read-only
  and can be replaced by custom text or reset.
- **Mic off semantics are implemented**: the mic button controls only transcription/sending
  speech; it does not stop Lily's current reply or playback, and the user can turn the mic back on
  while Lily is speaking (barge-in applies when `bargeIn` is enabled). Switching the active
  conversation while the mic is on re-targets the session; clearing the active conversation turns
  the mic off.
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
- [product-decisions.md](../product-decisions.md) — owner decisions (voice UX — items 10, 11, 12, 13; AEC — items 23, 24)
- [audio-pipeline.md](../architecture/audio-pipeline.md) — voice states, half-duplex, cgo/VAD provisioning, barge-in/wake-word
- [ADR-0005](../decisions/0005-cgo-audio-build.md) — cgo boundary, per-session VAD, provisioning, CI
- [ADR-0006](../decisions/0006-app-tools.md), [ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md) — app tools, barge-in mechanics, playback/spool
- [ADR-0009](../decisions/0009-profiles-and-secrets.md), [ADR-0010](../decisions/0010-decision-model-arbiter.md), [ADR-0011](../decisions/0011-streaming-tts.md), [ADR-0012](../decisions/0012-decision-context-budget.md) — engine profiles/keyring secrets, decision-model arbiter and outcome prompts, streaming TTS, decision context-window budget
- [overview.md](../architecture/overview.md) — runtime modes (desktop/server), MVP boundaries
- [opencode.md](../integrations/opencode.md), [discord.md](../integrations/discord.md) — future integrations
- [vision.md](../features/vision.md) — future vision feature
