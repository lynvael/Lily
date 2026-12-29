# Chat

Status: Current
Scope: chat screen — layout, thread, per-message copy, assistant Markdown, hidden sound tags,
reply activity summary and entry details, composer card and control row (inline voice control,
global LLM profile selector, profile-switch gating), conversation list (delete confirmation,
rename, background generation marker), send-failure retention, per-reply statistics,
context-occupancy ring, mock triggers. Shared UX: [ui-ux.md](ui-ux.md); voice: [voice.md](voice.md);
panel: [statistics.md](statistics.md).

## Layout and header

- `ChatScreen`: chat column (header / `ErrorBanner` / `MessageList` / `Composer`) plus the right
  statistics panel when `uiStore.statsPanelOpen` (lazy-loaded, spinner + sr-only `Loading
  statistics…` fallback; [statistics.md](statistics.md)). `App` composes one `VoicePanel` and passes
  it to `ChatScreen` as `voiceControl`, which forwards it to `Composer`; the Chat branch renders
  inline in the composer control row, outside the message scroll area
  ([voice.md](voice.md#voice-panel)). There is no separate voice panel above the composer and no
  `beforeComposer` slot.
- Header `h1`: active conversation title or "Chat"; right: streaming indicator and statistics
  toggle (`aria-label`/`title` "Toggle dialogue statistics", `aria-expanded`,
  `aria-controls="stats-panel"`). The header has no voice elements.
- `StreamingIndicator`: three dots "Lily is typing…", `role="status" aria-live="polite"`, "Stop" →
  "Stopping…" disabled while cancel is in flight; terminal state awaited via `reply.cancelled`.
- `ErrorBanner`: renders the shared `ErrorNotice` (`role="alert"`) below the header from
  `chatStore.error` (`UiFailure`): explanation + action, native `Details` when a bounded original
  diagnostic exists, close `X` (`aria-label`/`title` "Dismiss error") clearing the banner. `Retry`
  is shown only for read operations that can be repeated: `conversation.list` (`loadConversations`,
  disabled/`Retrying…` while loading) and `history.load` (`retryLoadMessages`, while fetching);
  mutation, send, cancel and message-less `reply.generate` failures have no `Retry`. A successful
  owned reload clears only the banner it recovered from
  ([frontend-state.md](../standards/frontend-state.md#errors-and-diagnostics)).

## Message thread

- `MessageList`: auto-scrolls to bottom on message change only within 120 px of the bottom; wrapper
  `role="log"` `aria-label="Conversation messages"`; `system` messages filtered out.
- Bubble: caption "You"/"Lily"; user right-aligned plain text in `primary`; assistant left-aligned in
  `muted` Markdown, preceded by the activity summary line when the reply has reasoning,
  commentary or actions; no timestamps or avatars.
  Answer presentation stays chat bubbles (item 52; free-form document styling rejected for now).
- Per-message **Copy** (`CopyMessageButton`, item 43) sits below a bubble whenever its display text
  is non-empty: a user message copies its plain text; an assistant message copies its visible
  display text after sound-tag hiding, as displayed — the confirmed final text for an indexed
  reply, legacy raw content when no index exists. Reasoning, commentary and actions have their own
  entry-level Copy buttons. Opacity-hidden until hover, `focus-within` or
  `focus-visible`, always visible on touch (`hover: none`) and while showing feedback; in the tab
  order. `Copy` → `Copied` or destructive `Copy failed` for ~1.6 s (shared `useCopyFeedback`,
  superseded completions ignored); `aria-label` "Copy message"/"Copy failed, try again", `title`
  "Copy message"/"Copy failed", and an sr-only `role="status"` line "Copied to clipboard"/"Copy
  failed". Clipboard write uses the shared helper (`features/chat/clipboard.ts`):
  `navigator.clipboard` with Wails `Clipboard.SetText` fallback. Planned (item 43, not
  implemented): per-message Retry and Edit; real reply `Retry` is deferred to item 43. Message-level
  undo/redo is a separate future feature, feature doc only
  ([message-undo-redo](../features/message-undo-redo.md)).
- `pending`/`streaming` with empty display text → three typing dots (`aria-label="Typing"`, 1.2 s
  `pulse-dot`, 0.2 s stagger, static under reduced motion); with text → dots below the text.
- `failed` → destructive tint and an `ErrorNotice` (`reply.generate`, `role="none"` inside the
  `role="log"` thread) directly under the bubble, with no duplicate banner. Copy: "Lily could not
  finish the reply. Check the selected model profile in Settings, then send your message again.";
  `Details` appears only when the session recorded a real diagnostic for that message id; a
  historical failed message shows the generic explanation with no `Details`. A `reply.failed` event
  with a `messageId` stores its bounded diagnostic in session-only `chatStore.replyFailures` keyed by
  message id; entries survive snapshot reconcile and exchange moves (moved ids follow the exchange)
  and are removed when the conversation is deleted. A `reply.failed` without a message id falls back
  to the chat banner (`reply.generate`, no `Retry`). The failed reply notice has no `Retry` button:
  real message retry is deferred to item 43; no fake `Retry` is shown. Retrying a failed reply does
  not resume a paused queue without user consent.
- `cancelled` → muted "Generation stopped." (a status, not an error); `completed` → plain bubble.
  Errors not tied to a message stay in the banner.
- New bubbles fade/slide in only when appended after history settles; history load and switch never
  animate.

## Markdown replies

- Assistant only (`react-markdown` + `remark-gfm` + `rehype-highlight`); user bubbles plain text. GFM
  tables (scroll horizontally), task lists, strikethrough; raw HTML skipped; headings render as styled
  paragraphs (not outline headings); inline code monospace.
- Links: native `<a>`; only `http(s)`/`mailto` clickable, opened externally via Wails `Browser.OpenURL`
  (`window.open` fallback in mock/dev); unsafe links render plain text.
- Images: inline `[image: <alt>]` chips, never fetched; alt falls back to "image".
- Code blocks: language header from the fence info (`text` if absent); `--hljs-*` tokens
  (`--hljs-keyword`, `--hljs-title`, `--hljs-number`, `--hljs-string`, `--hljs-built-in`,
  `--hljs-comment`, `--hljs-deletion`) readable in light (≥ 4.5:1 on the light code surface) and dark
  (chart-derived).
- Copy: "Copy" → "Copied" ~1.6 s + sr-only "Copied to clipboard"; failed write → transient destructive
  "Copy failed" ~1.6 s (label/title "Copy failed, try again"/"Copy failed", sr-only "Copy failed");
  superseded completions ignored; `navigator.clipboard` with Wails fallback; `aria-label`/`title`
  "Copy code"; capped at `max-h-80`, keyboard-scrollable (`tabIndex=0`, `aria-label="<language> code
  block — scroll for more"`) only when overflowing.
- Streaming: source throttled 50 ms; unclosed fence auto-closed so a partial reply is a code block;
  dots below the text; no per-token animation.

## Sound tags

- Assistant bubbles pass stored text through `hideSoundTags` (`features/chat/soundTags.ts`): TTS tags
  hidden in the chat view only. Tags = union of `capabilities.soundTags` of `type: "tts"` engines in the
  profiles snapshot (no hardcoded list; empty when profiles are unloaded or no engine declares tags →
  nothing hidden); `App` loads profiles at startup.
- Literal, case-insensitive, longest first. A removed tag collapses adjacent ASCII spaces/tabs to one
  space, trims leading spaces/tabs, and trims trailing ones only when the tag was at the end; newlines
  untouched. Streaming hides a trailing `[fragment` that is a prefix of a known tag.
- Emptiness and typing dots use display text; a finished message whose filtered text is blank falls back
  to raw text. Stored content, `history`, `reply.*` payloads and TTS input stay verbatim; hiding ignores
  the active TTS profile; arbitrary brackets (`[note]`, `[1]`, links) stay; render-only.

## Reply activity

The single summary line and entry list supersede the separate reasoning block and tool-call cards
(items 44 and 57; [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)).
The index is presentation metadata; replay and token accounting are unchanged
([conversation-contracts.md](../architecture/conversation-contracts.md#assistant-artifacts-and-reasoning-replay)).

- **Summary line above the bubble**: one compact-typography accordion line appears only when the
  reply has reasoning, commentary or action entries; a final-only plain text reply has no summary
  line. When present it is always visible, always above the bubble, and starts collapsed for every
  new reply. There is no hide toggle; expanding it reveals the ordered entries (one inline level).
  It shows the current operation while pending/streaming (`Running <tool>`, `Thinking…`,
  `Writing…`, or the fallback `Working…`) plus cumulative semantic counts and errors separated by
  `·`: reasoning `Thought for <duration>` only when a duration was measured else `Thought`,
  `Created N conversation(s)` for completed non-error conversation-metadata actions, `N call(s)`
  for other actions, `N activity/activities` for generic entries, and `N error(s)` in destructive
  text kept visible without expanding. A running reasoning entry suppresses the settled `Thought`
  item until it finishes; counts collapse to `Activity` only when no other item exists. The
  trigger has `aria-expanded`/`aria-controls`, an `aria-label`/`title` with the joined summary,
  and a chevron; the container is `aria-live="off"`.
- **Final text only in the bubble and message Copy**: while a technical round is open, its
  streamed text appears provisionally in the bubble until classification. When the round closes at
  a tool boundary, its text becomes a `commentary` entry in the activity (out of the bubble) and
  the bubble stays empty until the confirmed final text after successful completion; commentary
  and actions never become the message-level Copy target. A final-only plain reply has no summary
  line; the bubble and per-message Copy show the final text. Failed/cancelled replies keep their
  commentary in activity and have no final bubble text. The message-level Copy still copies the
  displayed text (legacy raw content when no index).
- **Ordered entries**: expanded rows follow reply order with reasoning (`Thought`),
  commentary (`Commentary`, with a muted collapsed-whitespace preview), action rows (`Call` +
  monospace tool name) and generic rows (`<metadata label>` or `Activity`). Row status text is
  shown only for non-completed states (`Running`/`Failed`/`Cancelled`), never color-only;
  completed rows omit the word. Action rows use the tool name (metadata label only when a tool
  name is missing); optional trusted metadata (`kind`, `label`, `icon`, `group`) supplies
  counters and grouping only (the icon is carried in the DTO but not rendered), with
  missing/unknown values falling back to the tool name, generic call count and metadata label.
- **Grouping with individual access**: adjacent action entries with the same tool name, metadata
  group/kind, status, error flag and truncation shape group into one `Call <name> ×N` row; a
  grouped row shows a total duration only when every member has a measured duration. Expanding
  the group shows numbered member rows (`#1` …) with accessible names `<name> call <N>`; each
  member remains individually expandable, detail-capable and copyable. Grouping is presentation
  only and never merges index entries or IDs.
- **Independent inline details**: each single entry and each grouped member expands independently
  into a details region (`<label> details` / `<name> call <N> details`) with status, measured
  duration (absent when unknown, never zero), error text when present, text (`Thought`/`Text`
  with Copy thought/commentary/activity), pretty-printed `Arguments` (Copy arguments) and
  `Result` (Copy result), and the muted `Tool payload truncated` note when the sticky truncation
  flag is set. Missing results and unknown durations render as absent; `No details available.`
  appears when nothing else is present. Each Copy button shows `Copy`, transient `Copied` or
  destructive `Copy failed` with accessible labels (`Copy <target>`, `Copy failed, try again`,
  `Copy failed`) and an sr-only polite status; copy failures stay inline.
- **Expansion persistence**: summary, group and entry-detail expansion are stored locally in
  `localStorage` key `lily.chat.activityExpansion` as `Record<messageId, {summary?: true, groups?:
  string[], details?: string[]}>` — only IDs and state, no payloads or text. Stale IDs are
  ignored on render; unreadable/invalid JSON falls back to collapsed; reads/writes are sanitized,
  failed storage access leaves in-memory expansion, and a toggle merges only the current
  message's entry so other messages are preserved. Because keys are the stable message ID and
  entry/group ID, expansion survives app restart, conversation switch and exchange move, and new
  replies start collapsed.
- **Legacy and unknown fallback**: messages without an activity index render reasoning then tool
  calls in stable legacy order with no rounds, boundaries or inferred timing; their content stays
  the bubble and Copy text. Unknown entry kinds or unknown future index versions fall back to a
  generic entry or preserved content instead of inventing kinds, order or durations. Invalid
  ranges are not rendered as text; content fallback is used where available.
- Updates arrive via `reply.reasoning`/`reply.tool` and `reply.activity` (only changed entries and
  rounds, upserted by stable ID/number); snapshots carry the same IDs and order. Voice turns
  deliver the same events live (no terminal-only delay) and reconcile from the stored message.
  Legacy/unknown shapes are tolerated in normalization ([frontend.md](../standards/frontend.md#contract-with-go)).
  Skills and metadata producers beyond built-in tools are out of scope.

## Composer

- **Input card**: a rounded card (`rounded-2xl` border, `focus-within` ring) holds a borderless,
  auto-growing `Textarea` (`id="chat-composer"`, `aria-label="Message"`, rows=1, 40 px minimum,
  grows to 160 px then scrolls; width-aware resize via `ResizeObserver`) and an embedded 40×40
  primary `SendHorizontal` button on the right (`aria-label="Send message"`, press scale 95%,
  reduced-motion aware). There is no attachment or paperclip control (attachments are unsupported).
  `Enter` sends, `Shift+Enter` newline; whitespace-only input is not sent; Send is disabled when the
  trimmed input is empty. Drafts, placeholders and per-conversation draft restoration are unchanged
  (below).
- **Control row below the card**: a wrapping flex row (narrow widths wrap without overflow). Left:
  the inline voice control (`VoicePanel` Chat branch, [voice.md](voice.md#voice-panel)); right:
  `ContextIndicator` (below) + the global LLM profile selector + a transient `Applying profile…`
  hint while a profile switch is pending. Voice errors render full-width below the row via existing
  `ErrorNotice`s; the selector notice renders below the row. The chat header carries no voice
  elements.
- **Global LLM profile selector** (Radix `Select`, pill `h-9`, max width ~11rem, `aria-label="LLM
  profile"`): options come from the profiles snapshot's `type: "llm"` profiles, label
  `profile.model.trim() || profile.id`, `title` adding the id when the model is shown; it updates
  the global default LLM profile through the existing `SettingsService.UpdateDefaultModel` path
  (same grouped write as Settings → Model → LLM profile; no backend/API/schema change) and applies
  to the next text reply or voice turn. The optimistic pending target stays shown and selectable
  while a switch is in flight (`aria-busy`; rapid switches allowed, latest wins). Disabled with
  placeholder when settings are loading/unavailable ("Loading settings…"/"Settings unavailable"),
  profiles are loading/unavailable ("Loading profiles…"/"Profiles unavailable"), no LLM profile
  exists ("No LLM profile", title points to Settings → Engine profiles), or the current profile is
  empty/missing ("Select a profile"). Failure shows an inline `settings.save` `ErrorNotice` with
  `Retry` (re-attempts the failed profile) and `Dismiss`; switching to a profile whose quarter
  window is below the current Max tokens is blocked before queuing with an inline dismiss-only
  `role="alert"` explanation naming the limit and "Lower Max tokens in Settings → Advanced first."
  The validation error clears when settings, profiles or the profile switch state changes. Queue,
  rollback, retry and failure-cleanup semantics: [frontend-state.md](../standards/frontend-state.md#settings-draft-and-autosave).
- **Profile-switch gating**: while a global profile switch is pending, text submission is blocked
  (Send disabled, `Enter` ignored, draft preserved, `Applying profile…` visible, referenced by
  `aria-describedby` on the textarea/Send; Send `title` "Applying the selected LLM profile…") and
  starting a new mic capture is blocked (`Dictate` disabled with the same reason). An active
  capture/Stop, `Stop playback`, Settings actions and already-running turns stay usable. An ongoing
  capture can still produce a voice turn that reads the old backend profile at turn start — an
  accepted race with no backend coordination; already-running replies are unaffected.
- **Inline voice control**: states, labels, dashed level meter and errors are in
  [voice.md](voice.md#voice-panel). The voice control (mic and controls) stays usable while
  streaming; only the profile-switch gate blocks starting a new capture.
- Planned (items 42, 59, not implemented): a compact queue strip sits above the composer, outside
  the message scroll area. Top-to-bottom order: message feed (with the streaming reply) → queue →
  composer (the voice control sits inside the composer control row; the queue strip is not
  implemented). Each row:
  one-line message preview + keyboard-accessible `Remove from
  queue` button; shared heading/label `Queued (N)`; bounded height with scrolling on overflow.
  FIFO, one message per reply; a message enters the history only when actually sent; removal only
  (no edit or reorder in v1). A successful reply automatically sends the next queued message;
  `Stop`, cancellation or an error pause the queue keeping the texts and showing a `Resume queue`
  action; retrying a failed reply does not resume the queue without user consent. Switching chats
  or Settings does not affect the queue; confirmed conversation deletion deletes its queue;
  session-only storage (no auto-send after app restart). Count changes and pause are announced
  with `aria-live="polite"` ([message-queue](../features/message-queue.md)).
- Disabled: no active conversation; history not loaded (`messagesLoaded`); sending/streaming; pending
  deletion/tombstoned (header Stop also disabled); pending global profile switch blocks submit as
  above. Refused submit restores the draft.
- Planned (items 42, 59, not implemented): the next message can be sent while a reply streams and
  waits in a per-conversation queue; display and behavior are decided (above) and an architecture
  review is pending ([message-queue](../features/message-queue.md)).
- Placeholders: no conversation "Select or create a conversation first"; locked "This conversation is
  being deleted"; history loading/refreshing "Loading conversation…"; history load failure "Conversation
  history failed to load — retry to send"; streaming "Lily is typing — wait for the reply or stop
  generation"; idle "Write a message… (Enter to send, Shift+Enter for a new line)".
- Thread: no conversation "Select a conversation on the left or create a new one — then start chatting
  with Lily."; loading "Loading messages…"; history failure `role="alert"` with `historyError` (or
  "Could not load this conversation.") + "Retry" (`retryLoadMessages`; "Loading history…" while
  refreshing); empty "This conversation is empty — write the first message.".

## Conversation list

- `ConversationList` (sidebar, chat only): header "Conversations" + ghost "New" ("Create conversation").
  Full-width truncated buttons; active has `aria-current`; a guarded switch waiting for the voice intent
  ack shows a spinner + sr-only "Switching…" (`aria-busy`) on the target row; hover/focus-within row
  actions: rename pencil (`aria-label` "Rename conversation \"…\"", title "Rename conversation") and
  delete (`aria-label` "Delete conversation \"…\"", `aria-haspopup="dialog"`). Loading "Loading…";
  empty "No conversations yet — create the first one.".
- New conversations get the fixed title "New conversation" and are selected. Deleting the active
  conversation turns the mic off, clears the thread and selects the next one if any; deleting a pending
  switch target cancels that selection and restores the guard. List errors surface in the chat
  `ErrorBanner`.
- Deleting asks for confirmation first (item 41, Radix `AlertDialog`): title `Delete conversation?`,
  description `Delete "<title>"? This cannot be undone.`, `Cancel` focused on open and destructive
  `Delete`; `Cancel` or Esc dismisses and returns focus to the row's delete button (outside clicks
  do not dismiss the alert dialog). Confirming closes the dialog and keeps the row's in-flight state
  (disabled delete button with spinner, `aria-busy`, tooltip "Deleting conversation", sr-only
  "Deleting…" on the row). After deletion the nearest remaining row at the same position (or `New`
  when the list is empty) receives focus unless focus already moved elsewhere; a failed delete
  returns focus to the delete button. Rows stay present until the delete settles.
- Manual rename (item 56): the pencil swaps the row for an inline form with a prefilled, selected
  input (`aria-label="Conversation title"`). Enter saves; Esc or blur cancels (not while a save is
  in flight). Local validation before sending (`validateConversationTitle`: trimmed 1..200 runes):
  "Title cannot be empty." / "Title must be 200 characters or fewer." in an inline `role="alert"`
  with `aria-invalid`/`aria-describedby`; unchanged titles just close. On save the input is
  read-only with `aria-busy`, success closes and returns focus to the row, focus stays in the form
  on failure; backend rejects surface in the chat `ErrorBanner`. A successful rename updates the
  summary optimistically (new title and `updatedAt`, list re-sorted newest first) and a pending
  overlay re-applies it over list responses that predate it until a response carries the new title.
- Auto-titles await the small-model setting whose selector and title policy are decided (items 51,
  62, [small-model](../features/small-model.md)).
- Background generation marker (item 60): a non-active, non-busy row shows a small static
  incomplete-ring icon (`LoaderCircle`, accent `text-primary`) left of the row actions, with
  tooltip `Generating reply` and an accessible description (sr-only or `aria-describedby`); no
  pulse, no token counter, no completion badge, no unread marker; it does not reuse the `Switching…`
  spinner and is not shown on the active conversation (state is visible in the thread). In
  Settings the conversation list is hidden, so the same single indicator appears on the `Chat` nav
  item while any reply is generating. State changes are announced through a single polite
  `role="status"` region in the sidebar (`Generating reply in "<title>"` / `Reply finished in
  "<title>"`; without a title `Generating reply` / `Reply finished`; plural counts for several
  conversations); no per-token or repeated-on-navigation announcements. The state comes from
  `chatStore.generatingConversationIds` (see [Streaming, voice turns and app tools](#streaming-voice-turns-and-app-tools)).

## Sending, failures and retention

- Optimistic send shows the user message immediately; drafts are session-only and isolated per
  conversation, surviving conversation switches and Settings. A `SendMessage` reject for the active
  conversation removes the optimistic message, sets the banner and restores the trimmed text into
  that conversation's draft only when no newer draft exists.
- A reject for a conversation the user already left shows no banner: trimmed text and error are retained
  per conversation. On return the text is restored into the draft only when the draft is empty (never
  overwritten) and the error shows in an inline `ErrorNotice` (`conversation.send`, `role="alert"`)
  above the composer card: "Could not send the message. Try sending it again." with `Details` when a
  bounded diagnostic exists and dismiss `X` (`aria-label`/`title` "Dismiss error"); no `Retry` is
  shown (resending the draft is the action). The notice is hidden while locked.
- An active send reject removes the optimistic message, sets the banner (`conversation.send`, no
  `Retry`) and restores the trimmed text under the same empty-draft rule.
- Dismiss/resubmit clears the record. Deleted/tombstoned conversations never restore drafts or errors;
  delete success clears retention and draft, a delete in flight keeps them. Success reloads conversations.

## Streaming, voice turns and app tools

- Reply/voice subscriptions are app-level: opening settings never interrupts a reply. `applyReplyEvent`
  updates background-generation tracking for every conversation before the active-conversation
  filter, then ignores non-active conversations for the feed; switching clears
  `streamingMessageId` and loads stored messages. Generating state is marked when a send starts
  and on non-terminal reply events with a message ID, cleared on terminal replies, delete and
  send failure, transferred with an exchange move, and marked (with a polite announcement) when
  the user leaves a still-streaming conversation; events for deleted conversations are ignored.
- Voice turns: `voice.transcript` for the active conversation appends an optimistic user message (ids
  `temp_voice_`, duplicates deduped); on terminal `reply.done`/`reply.failed`/`reply.cancelled`,
  `chatStore` reconciles from `GetConversation`, replacing it with the stored message (voice artifacts
  arrive here). One snapshot-fetch scheduler allows one authoritative fetch plus one coalesced pending
  refresh; reconcile waits while a send/stream/voice turn is active; switching invalidates the in-flight
  fetch; snapshots never overwrite optimistic or live messages (`mergeSnapshotMessages`; overlapped
  streams mark for terminal reconcile), deferred during initial history load.
- `conversation.created` from `create_conversation` moves the current exchange: when the user is
  on the origin conversation, the new conversation is selected in one transition with its title
  and the moved messages (user turn + streaming reply and its cards) while the same reply keeps
  streaming there; earlier messages stay in the origin, and an origin left empty disappears from
  the sidebar (without a delete confirmation or turning the mic off). A background generation
  never steals focus when the user has navigated elsewhere; it only updates the sidebar. Stop
  targets the reply across the move. Duplicate move notifications and stale origin reply events
  are ignored; a conversation selected from the sidebar while its reply streams recovers the
  streaming state from its pending/streaming assistant message. `useVoiceEvents()` subscribes to
  `voice.state`, `voice.transcript` and `voice.interruption` at `App` level; `voice.micLevel` is
  subscribed only by the small meter components (shared ref-counted `useVoiceMicLevelEvents`: the
  Chat dashed meter, the Settings voice-panel meter and the Audio-tab meter), not at `App` level
  ([voice.md](voice.md#level-meter-and-settings-capabilities)).

## Per-reply statistics

- `MessageStats` renders below an assistant bubble after any failed/cancelled caption only when
  `stats != null` and status is `completed`/`failed`/`cancelled`; never for user messages, legacy
  messages, or while streaming.
- Trigger: ghost `<button>`, opacity-hidden until hover/focus and always visible on touch or while
  expanded; in the tab order, `aria-expanded`, `aria-controls` (id from `useId`), chevron `aria-hidden`,
  `focus-visible` ring.
- Collapsed line (`·`-joined known segments): `~$0.0042` (only priced) · `1.2k in` · `512 out` ·
  `42.3 tok/s` · `2.1 s` wall · `1 tool` (only > 0).
- Expanded panel (`<dl>`, real `<h3>` titles): **Tokens** — Input; `of which cached` (+ hit %) if > 0;
  Cache write if > 0; Output; `of which reasoning` if > 0; Total; unknown "—" + footer "Token usage not
  reported by the provider." when no model step reported usage. **Cost** — `Estimated cost (USD)` `~$…`
  or "Not priced", footer `Input $… · Output $… · Cached $… · Cache write $…` (present only). **Speed**
  — `Time to first token`, `Decode speed`, `Decode time` ("—" unless tokens known and decode time > 0),
  `Model calls`. **Time** — `Model`, `Tools`, `Other` (`max(0, wall − model − tool)`), `Total (wall)`.
  **Tools** (when any) — per tool `N call(s) · <duration>` (+ `· N failed`). **Context** — `Occupancy`
  `20.4k / 128k tokens (16%)`, thin muted bar when window set; "—" if tokens unknown; "Window not set"
  when stored window is 0. **Model** (when recorded) — `openai-main · gpt-4o-mini`.

## Context-occupancy ring

- `ContextIndicator`: value = last model step of the last assistant reply with stats (`prompt +
  completion` provider tokens vs stored `context_window` captured at request time), from
  `Conversation.context`, merged live on terminal `reply.*` (`chatStore`).
- 14 px SVG ring (`aria-hidden`, arc `used/window`, neutral, `text-destructive` at ≥ 90%) + token count
  in thousands (`20k`, `3.4k`, below 1k `840`, ≥ 1M `1.2M`). Ghost `<button>` toggles the statistics
  panel (item 40): `aria-expanded`, `aria-controls="stats-panel"`, `aria-label`/`title` "Context:
  20.4k of 128k tokens, 16%. Open statistics" while closed (window unset: "Context: 20.4k tokens
  (window not set). Open statistics") and "… Close statistics" while open. Clicking while closed
  opens the panel with **Overall** selected; clicking while open closes it. Closing the panel
  returns focus to the header toggle only when the close removed the focused control (focus falls
  to `body`); a control that stays mounted keeps focus.
- Hidden (`null`): no stats yet, unknown tokens, invalid value. Window unset (0): count only, no ring,
  click still opens. Streaming: last completed reply dimmed with "Updates when the reply finishes."
  appended to the label. Failed/cancelled with reported tokens show them; a terminal event without
  context tokens clears the value; multi-model dialogue uses the last reply's model and window.

## Accessibility

- Thread `role="log"`; streaming and voice status `role="status"`; banner and voice/selector
  errors `role="alert"` (the inline profile-switch validation conflict is a dismiss-only
  `role="alert"`); failed reply notices use `role="none"` inside the thread log so they
  are read with the thread and not announced twice; the activity container is `aria-live="off"`,
  its summary/rows are `aria-expanded`/`aria-controls` buttons, row status text is visible words
  (never color-only), details are labelled `role="region"` regions, and copy feedback uses
  sr-only `role="status"`; the voice level meters are `aria-hidden` and
  non-interactive; truncated note is text. Profile-switch gating exposes the hint through
  `aria-describedby` on the textarea and Send plus Send `title`. The global profile selector and
  the Chat mic control are labelled buttons/`combobox` in the tab order; the Chat mic pill does not
  use `aria-pressed` (it is an action button; Settings keeps the toggle).
- Overflowing code `<pre>` gets `tabIndex=0` + label; Copy buttons (code, message and activity
  entry) `aria-label`/`title` + sr-only `role="status"` feedback; meta trigger
  `aria-expanded`/`aria-controls`; detail uses `<h3>`; ring button `aria-label` + `title` with
  `aria-hidden` SVG, `aria-expanded` and
  `aria-controls="stats-panel"`; message Copy revealed on hover/focus and always on touch; rename
  form input labelled with `aria-invalid`/`aria-describedby` error; delete confirmation is a Radix
  `alertdialog` with focused `Cancel`, Esc dismiss and focus restored to the delete button; light
  `--hljs-*` values ≥ 4.5:1.
- Background generation marker has tooltip + accessible description (sr-only or `aria-describedby`)
  and its state changes are announced once through a polite sidebar status region, without
  per-token or repeated-on-navigation announcements.
- Planned (item 59): queue count changes and pause use `aria-live="polite"`.
- Gaps: typing dots not announced as status; conversation rows use `aria-current="true"`; delete
  dialog has no outside-click dismissal (Radix alert dialog default).

## Browser mock mode

- `VITE_BACKEND=mock` (dev server without bindings; absent from production): lazily imported in-memory
  mock, no demo indicator, not persisted.
- Composer triggers: `/fail` (reasoning + failed tool call), `/slow` (reasoning + running call; cancel
  marks it cancelled and keeps reasoning; no navigation), `/new [title]` (moves the exchange into a
  new conversation), `/tags` (sound tags incl. a split tag), `/think` (reasoning deltas then
  answer), `/tool [title]` (`create_conversation` running → exchange move with
  `conversation.created` → completed, then answer in the new conversation); `/think`, `/fail`,
  `/slow` are navigation-free.
- Mock failure flags (localStorage): `lily.chat.mockSendError=1` makes `SendMessage` reject (checks
  active and inactive failed-send retention/restore); `lily.chat.mockListError=1` makes
  `ListConversations` reject; `lily.chat.mockHistoryError=1` makes `GetConversation` reject;
  `lily.chat.mockFailPartial=1` makes `/fail` stream partial text before failing. Voice, settings,
  statistics and Journal failure flags are listed in
  [frontend.md](../standards/frontend.md#backend-selection-and-mock-parity); `lily.startup.mockInitError=1`
  simulates the startup error (value `long` produces an oversized diagnostic for truncation).
- Mock rename mirrors the trim and 1..200-rune validation, fails for an unknown conversation and
  updates `updatedAt`; mock delete and reply events feed the same background-generation state.
- The mock snapshot has two LLM profiles — `openai-main` (`gpt-4o-mini`, default) and `openai-fast`
  (`gpt-4.1-mini`, 16384-token context window) — so the composer profile selector can be smoke-tested
  with a switch; `lily.settings.mockSaveError=1` / `lily.settings.mockRefreshError=1` exercise its
  failure and refresh paths. Mock voice flags and automatic levels are unchanged, and the Chat
  `VoiceDashedLevelMeter` reacts to the mock's automatic capture levels.
- Seed data and live triggers emit the activity index and `reply.activity` updates: reasoning and
  text deltas build/coalesce entries and rounds, first tool boundary closes the round, actions
  carry durations/status and `create_conversation` metadata, completion promotes the last round to
  final, `/fail` closes the round as failed and `/slow` cancellation closes the running action and
  open round as cancelled. The seeded artifacts message has a two-round activity index with
  reasoning, grouped conversation actions, a failed call, a truncated call and final text.
- Seeded history holds persisted reasoning/tool artifacts (completed, failed, truncated, plus a
  running call only while a mock stream is active) and the activity index; the
  mock also fakes audio devices, automatic capture levels and monitor, voice capability
  enforcement, stop playback (`lily.voice.mockStopPlaybackError=1` failure), per-reply stats, usage
  records, `preserveThinking`. Missing `usageservice` bindings make `getDialogueUsage` throw the
  `wails3 generate bindings` hint. Details: `mockBackend.ts`.

## Verification and pending gates

- Rules come from `frontend/src/features/chat/**` (`llmProfileSelector.ts`,
  `useLlmProfileSelector.tsx`, `Composer.tsx`, `ChatScreen.tsx`, `activityView.ts`,
  `activityModel.ts`, `activityExpansion.ts`, `ReplyActivity.tsx`),
  `stores/chatStore.ts`, `stores/messageActivity.ts`, `stores/chatMove.ts`,
  `stores/profileSwitch.ts` and `stores/settingsStore.ts`; shared limits in
  [ui-ux.md](ui-ux.md). `node:test` covers `features/chat/statsResource.ts`,
  `features/chat/llmProfileSelector.ts`, `features/chat/activityEvents.test.ts` (store
  integration of activity events/merge), `features/chat/activityView.test.ts`,
  `features/chat/activityExpansion.test.ts`, `features/chat/messageActivity.test.ts`,
  `features/chat/replyActivity.test.ts`, `stores/profileSwitch.ts`, `stores/replyEvent.ts`,
  `stores/chatMove.ts`, `stores/chatVoiceCoordinator.ts`,
  `stores/chatDrafts.ts`, `stores/backgroundGeneration.ts`, `stores/conversationRename.ts`,
  `stores/replyFailures.ts`, `stores/bannerError.ts`, `lib/uiFailure.ts` and
  `lib/conversationTitle.ts`; formatting/rendering helpers and component focus behaviour (copy
  feedback, delete confirmation, rename editor, marker, failed notice, selector/composer DOM,
  activity component focus/ARIA wiring) are
  untested (Vitest planned).
- Live reasoning/tool/activity streaming and stats parity are mock-only until the manual
  real-provider suite is run ([testing-integration.md](../standards/testing-integration.md),
  [testing.md](../standards/testing.md)); real providers (distinct-channel, channel-less and
  multi-round tool callers), audio hardware, the native desktop shell and a live database remain
  unverified. The mock browser checks covered the rendered surface manually; there is no automated
  browser e2e suite.

## References

- [conversation-contracts.md](../architecture/conversation-contracts.md) — reply lifecycle and artifacts
- [frontend.md](../standards/frontend.md), [ports.md](../architecture/ports.md), [ui-ux.md](ui-ux.md),
  [voice.md](voice.md), [statistics.md](statistics.md); [product-decisions.md](../product-decisions.md)
  — items 40–44, 51–52, 56–63; [message-queue](../features/message-queue.md)
- [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)
