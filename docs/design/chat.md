# Chat

Status: Current
Scope: chat screen — layout, thread, per-message copy, assistant Markdown, hidden sound tags,
reply activity, composer and control row (inline voice control, global LLM profile selector,
profile-switch gating), conversation list, send-failure retention, per-reply statistics,
context-occupancy ring, mock scenarios. Shared UX: [ui-ux.md](ui-ux.md); voice:
[voice.md](voice.md); panel: [statistics.md](statistics.md); event and state rules:
[frontend-state.md](../standards/frontend-state.md).

## Layout and header

- Chat column: header / `ErrorBanner` / message list / composer, plus the right statistics panel when
  open (lazy chunk, spinner + sr-only `Loading statistics…`; [statistics.md](statistics.md)). The one
  `VoicePanel` renders inline in the composer control row; no separate panel above the composer
  ([voice.md](voice.md#voice-panel)).
- Header `h1`: active conversation title or "Chat"; right: streaming indicator and statistics toggle
  (`aria-label`/`title` "Toggle dialogue statistics", `aria-expanded`, `aria-controls="stats-panel"`).
  No voice elements.
- `StreamingIndicator`: three dots "Lily is typing…", `role="status" aria-live="polite"`, "Stop" →
  "Stopping…" disabled while cancel is in flight; terminal awaited via `reply.cancelled`.
- `ErrorBanner`: shared `ErrorNotice` (`role="alert"`) below the header: explanation + action,
  `Details` only for a real bounded diagnostic, close `X` (`aria-label`/`title` "Dismiss error").
  `Retry` only for repeatable reads `conversation.list` and `history.load` (disabled/`Retrying…`
  while loading); mutations, send, cancel and message-less `reply.generate` have none; a successful
  owned reload clears only its own banner
  ([frontend-state.md](../standards/frontend-state.md#errors-and-diagnostics)).

## Message thread

- Auto-scrolls to bottom on message change only within 120 px of the bottom; wrapper `role="log"`
  `aria-label="Conversation messages"`; `system` messages filtered out.
- Bubble: caption "You"/"Lily"; user right-aligned plain text in `primary`; assistant left-aligned
  `muted` Markdown, preceded by the activity summary line when it has reasoning, commentary or
  actions; no timestamps or avatars. Answers stay chat bubbles (item 52; free-form document styling
  rejected for now).
- **Copy** (item 43) sits below a bubble with non-empty display text: user messages copy plain text;
  assistant messages copy visible display text after sound-tag hiding — confirmed final text for an
  indexed reply, legacy raw content without an index. Reasoning, commentary and actions have
  entry-level Copy buttons (Reply activity). Hidden until hover/`focus-within`/`focus-visible`,
  always visible on touch and while showing feedback; in tab order. `Copy` → `Copied` or
  destructive `Copy failed` ~1.6 s (superseded completions ignored). Normal state: `aria-label`
  "Copy message", `title` "Copy message"; failure state: `aria-label` "Copy failed, try again",
  `title` "Copy failed". sr-only `role="status"` "Copied to clipboard"/"Copy failed". Clipboard
  uses `navigator.clipboard` with Wails `Clipboard.SetText`
  fallback. Planned (item 43, not implemented): per-message Retry and Edit; real reply `Retry` is
  deferred to item 43; undo/redo is feature doc only
  ([message-undo-redo](../features/message-undo-redo.md)).
- `pending`/`streaming`: empty display text → three typing dots (`aria-label="Typing"`, 1.2 s
  `pulse-dot`, 0.2 s stagger, static under reduced motion); with text → dots below the text.
- `failed` → destructive tint and an `ErrorNotice` (`reply.generate`, `role="none"` inside the thread
  log) directly under the bubble, no duplicate banner. Copy: "Lily could not finish the reply. Check
  the selected model profile in Settings, then send your message again."; `Details` only when the
  session recorded a real diagnostic for that message id; a historical failed message shows the
  generic explanation with no `Details`. A `reply.failed` with a `messageId` stores its bounded
  session-only diagnostic (survives snapshot reconcile and exchange moves, removed on delete); one
  without a message id falls back to the chat banner (`reply.generate`, no `Retry`). No `Retry` until
  item 43; retrying a failed reply never resumes a paused queue without user consent.
- `cancelled` → muted "Generation stopped." (status, not error); `completed` → plain bubble. Errors not
  tied to a message stay in the banner. New bubbles animate in only when appended after history
  settles; history load and switch never animate.

## Markdown replies

- Assistant only; user bubbles plain text. GFM tables (scroll horizontally), task lists,
  strikethrough; raw HTML skipped; headings render as styled paragraphs (not outline headings); inline
  code monospace. Links: native `<a>`; only `http(s)`/`mailto` clickable, opened externally via Wails
  `Browser.OpenURL` (`window.open` fallback in mock/dev); unsafe links render plain text. Images:
  inline `[image: <alt>]` chips, never fetched; alt falls back to "image".
- Code blocks: language header from the fence info (`text` if absent); `--hljs-*` tokens readable in
  light (≥ 4.5:1 on the light code surface) and dark (chart-derived). Code Copy: "Copy" → "Copied"
  ~1.6 s + sr-only "Copied to clipboard"; failed write → transient destructive "Copy failed" ~1.6 s
  (label/title "Copy failed, try again"/"Copy failed", sr-only "Copy failed"); `aria-label`/`title`
  "Copy code"; capped at `max-h-80`, keyboard-scrollable (`tabIndex=0`, `aria-label="<language> code
  block — scroll for more"`) only when overflowing.
- Streaming: source throttled 50 ms; unclosed fence auto-closed so a partial reply is a code block;
  dots below the text; no per-token animation.

## Sound tags

- Assistant bubbles pass stored text through sound-tag hiding: TTS tags hidden in the chat view only.
  Tags = union of `capabilities.soundTags` of `type: "tts"` engines in the profiles snapshot (no
  hardcoded list; empty when profiles are unloaded or no engine declares tags → nothing hidden).
- Literal, case-insensitive, longest first. A removed tag collapses adjacent ASCII spaces/tabs to one
  space, trims leading spaces/tabs, and trims trailing ones only when the tag was at the end; newlines
  untouched. Streaming hides a trailing `[fragment` that is a prefix of a known tag.
- Emptiness and typing dots use display text; a finished message whose filtered text is blank falls
  back to raw text. Stored content, `history`, `reply.*` payloads and TTS input stay verbatim; hiding
  ignores the active TTS profile; arbitrary brackets (`[note]`, `[1]`, links) stay; render-only.

## Reply activity

The single summary line and entry list supersede the separate reasoning block and tool-call cards
(items 44 and 57; [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)).
The index is presentation metadata; replay and token accounting are unchanged
([conversation-contracts.md](../architecture/conversation-contracts.md#assistant-artifacts-and-reasoning-replay)).

- **Summary line above the bubble**: one compact accordion line appears only when the reply has
  reasoning, commentary or action entries; a final-only plain reply has none. When present it is
  always visible, always above the bubble, and starts collapsed for every new reply; no hide toggle.
  Expanding reveals the ordered entries (one inline level). It shows the current operation while
  pending/streaming (`Running <tool>`, `Thinking…`, `Writing…`, fallback `Working…`) plus cumulative
  counts and errors separated by `·`: `Thought for <duration>` only when a duration was measured else
  `Thought`, `Created N conversation(s)` for completed non-error conversation-metadata actions,
  `N call(s)` for other actions, `N activity/activities` for generic entries, and `N error(s)` in
  destructive text kept visible without expanding. A running reasoning entry suppresses the settled
  `Thought` item until it finishes; counts collapse to `Activity` only when no other item exists.
  Trigger: `aria-expanded`/`aria-controls`, `aria-label`/`title` with the joined summary, chevron;
  container `aria-live="off"`.
- **Final text only in the bubble and message Copy**: an open technical round's streamed text appears
  provisionally in the bubble until classification. At a tool boundary the round's text becomes a
  `commentary` entry (out of the bubble) and the bubble stays empty until the confirmed final text
  after successful completion; commentary and actions never become the message-level Copy target. A
  final-only reply has no summary line; failed/cancelled replies keep commentary in activity and have
  no final bubble text. Message-level Copy still copies the displayed text (legacy raw content when
  no index).
- **Ordered entries**: expanded rows follow reply order with reasoning (`Thought`), commentary
  (`Commentary`, muted collapsed-whitespace preview), actions (`Call` + monospace tool name) and
  generic rows (`<metadata label>` or `Activity`). Row status text appears only for non-completed
  states (`Running`/`Failed`/`Cancelled`), never colour-only. Actions use the tool name (metadata
  label only when missing); optional trusted metadata supplies counters and grouping only, falling
  back to tool name, generic call count and metadata label when missing/unknown.
- **Grouping with individual access**: adjacent action entries with the same tool name, metadata
  group/kind, status, error flag and truncation shape group into one `Call <name> ×N` row; total
  duration appears only when every member has a measured duration. Expanding shows numbered member
  rows (`#1` …) with accessible names `<name> call <N>`; each member remains individually expandable,
  detail-capable and copyable. Grouping is presentation only and never merges index entries or IDs.
- **Independent inline details**: each entry and grouped member expands independently into a details
  region (`<label> details` / `<name> call <N> details`) with status, measured duration (absent when
  unknown, never zero), error text when present, text (`Thought`/`Text` with Copy
  thought/commentary/activity), pretty-printed `Arguments` (Copy arguments), `Result` (Copy result)
  and the muted `Tool payload truncated` note when the sticky truncation flag is set. Missing
  results/durations render as absent; `No details available.` appears when nothing is present. Copy
  shows `Copy`, transient `Copied` or destructive `Copy failed` with labels (`Copy <target>`, `Copy
  failed, try again`, `Copy failed`) and an sr-only polite status; copy failures stay inline.
- **Expansion persistence**: summary, group and entry-detail expansion are stored in `localStorage`
  key `lily.chat.activityExpansion` by stable message and entry/group IDs, IDs and state only (no
  payloads or text). Stale IDs are ignored; invalid JSON collapses; failed storage access leaves
  in-memory expansion; toggles preserve other messages. Expansion survives restart, conversation
  switch and exchange move; new replies start collapsed.
- **Legacy and unknown fallback**: messages without an activity index render reasoning then tool
  calls in legacy order, with no rounds, boundaries or inferred timing; their content stays the
  bubble and Copy text. Unknown entry kinds or future index versions fall back to a generic entry or
  preserved content instead of inventing kinds, order or durations; invalid ranges are not rendered
  as text, with content fallback where available.
- Updates arrive via `reply.reasoning`/`reply.tool` and `reply.activity` (changed entries and rounds
  only, upserted by stable ID/number); snapshots carry the same IDs and order. Voice turns deliver
  the same events live (no terminal-only delay) and reconcile from the stored message; reducer rules:
  [frontend-state.md](../standards/frontend-state.md#reply-event-reducer). Skills and metadata
  producers beyond built-in tools are out of scope.

## Composer

- **Input card**: rounded card (`focus-within` ring) with borderless auto-growing `Textarea`
  (`id="chat-composer"`, `aria-label="Message"`, rows=1, 40 px minimum, grows to 160 px then
  scrolls) and an embedded 40×40 primary `SendHorizontal` button (`aria-label="Send message"`, press
  scale 95%, reduced-motion aware). No attachment or paperclip control. `Enter` sends, `Shift+Enter`
  newline; whitespace-only input is not sent; Send is disabled when the trimmed input is empty.
- **Control row below the card**: wrapping flex row (narrow widths wrap without overflow). Left: the
  inline voice control ([voice.md](voice.md#voice-panel)); right: `ContextIndicator` (below) + the
  global LLM profile selector + a transient `Applying profile…` hint while a profile switch is
  pending. Voice and selector errors render full-width below the row.
- **Global LLM profile selector** (Radix `Select`, `aria-label="LLM profile"`, LLM profiles only):
  option label `profile.model.trim() || profile.id`, `title` adding the id when shown; it updates the
  default LLM profile through `UpdateDefaultModel` (same grouped write as Settings → Model) and
  applies to the next text reply or voice turn. The optimistic pending target stays shown and
  selectable while switching (`aria-busy`; rapid switches allowed, latest wins). Disabled with
  placeholder for loading/unavailable settings ("Loading settings…"/"Settings unavailable") or
  profiles ("Loading profiles…"/"Profiles unavailable"), no LLM profile ("No LLM profile", title
  points to Settings → Engine profiles) or an empty/missing current profile ("Select a profile").
  Failure shows an inline `settings.save` `ErrorNotice` with `Retry` (re-attempts the failed profile)
  and `Dismiss`; a target whose quarter window is below the current Max tokens is blocked before
  queuing with an inline dismiss-only `role="alert"` naming the limit and "Lower Max tokens in
  Settings → Advanced first." The conflict clears when settings, profiles or switch state changes;
  queue, rollback and cleanup rules:
  [frontend-state.md](../standards/frontend-state.md#settings-draft-and-autosave).
- **Profile-switch gating**: while a switch is pending, text submission is blocked (Send disabled,
  `Enter` ignored, draft preserved, `Applying profile…` visible via `aria-describedby` on the
  textarea/Send; Send `title` "Applying the selected LLM profile…") and starting new mic capture is
  blocked (`Dictate` disabled with the same reason). Active capture/Stop, `Stop playback`, Settings
  actions and running turns stay usable; an ongoing capture can still read the old backend profile at
  turn start (accepted race). Already-running replies are unaffected; the inline voice control stays
  usable while streaming.
- Planned (items 42, 59, not implemented): a compact queue strip above the composer, outside the
  message scroll area (feed with streaming reply → queue → composer). Each row: one-line preview and
  a keyboard-accessible `Remove from queue` button; shared heading/label `Queued (N)`; bounded
  height with scrolling on overflow. FIFO, one message per reply; a message enters history only when
  actually sent; removal only (no edit or reorder in v1). A successful reply automatically sends the
  next queued message; `Stop`, cancellation or an error pauses the queue, keeps texts and shows
  `Resume queue`; retrying a failed reply never resumes it without consent. Switching chats or
  Settings does not affect the queue; confirmed conversation deletion deletes it; session-only (no
  auto-send after restart). Count changes and pause are announced with `aria-live="polite"`
  ([message-queue](../features/message-queue.md)).
- Disabled: no active conversation; history not loaded; sending/streaming; pending deletion or
  tombstoned (header Stop also disabled); pending profile switch blocks submit. Refused submit
  restores the draft.
- Placeholders: no conversation "Select or create a conversation first"; locked "This conversation is
  being deleted"; history loading/refreshing "Loading conversation…"; history load failure
  "Conversation history failed to load — retry to send"; streaming "Lily is typing — wait for the
  reply or stop generation"; idle "Write a message… (Enter to send, Shift+Enter for a new line)".
- Thread: no conversation "Select a conversation on the left or create a new one — then start chatting
  with Lily."; loading "Loading messages…"; history failure `role="alert"` with the error (or "Could
  not load this conversation.") + "Retry" ("Loading history…" while refreshing); empty "This
  conversation is empty — write the first message.".

## Conversation list

- Sidebar list, chat only: header "Conversations" + ghost "New" ("Create conversation"). Full-width
  truncated buttons; active has `aria-current`; a guarded switch waiting for the voice intent ack
  shows a spinner + sr-only "Switching…" (`aria-busy`) on the target row; hover/focus-within row
  actions: rename (`aria-label` "Rename conversation \"…\"", title "Rename conversation") and delete
  (`aria-label` "Delete conversation \"…\"", `aria-haspopup="dialog"`). Loading "Loading…"; empty
  "No conversations yet — create the first one.".
- New conversations get the fixed title "New conversation" and are selected. Deleting the active
  conversation turns the mic off, clears the thread and selects the next one if any; deleting a
  pending switch target cancels that selection and restores the guard. List errors surface in the
  chat `ErrorBanner`.
- Delete confirmation (item 41, Radix `AlertDialog`): title `Delete conversation?`, description
  `Delete "<title>"? This cannot be undone.`, `Cancel` focused on open and destructive `Delete`;
  `Cancel` or Esc dismisses and returns focus to the row's delete button (outside clicks do not
  dismiss). Confirming closes the dialog and keeps the row's in-flight state (disabled delete with
  spinner, `aria-busy`, tooltip "Deleting conversation", sr-only "Deleting…"). Afterwards focus moves
  to the nearest remaining row at the same position (or `New` when empty) unless it moved elsewhere;
  a failed delete returns focus to the delete button. Rows stay until delete settles.
- Rename (item 56): the pencil swaps the row for an inline form with a prefilled, selected input
  (`aria-label="Conversation title"`). Enter saves; Esc or blur cancels (not while saving). Local
  validation (trimmed 1..200 runes): "Title cannot be empty." / "Title must be 200 characters or
  fewer." in an inline `role="alert"` with `aria-invalid`/`aria-describedby`; unchanged titles just
  close. While saving the input is read-only with `aria-busy`; success closes and returns focus to
  the row, failure keeps focus in the form and puts backend rejects in the chat `ErrorBanner`.
  Success updates the summary optimistically (title, `updatedAt`, re-sort newest first);
  reconciliation: [frontend-state.md](../standards/frontend-state.md#conversation-rename).
- Auto-titles await the small-model setting whose selector and title policy are decided (items 51,
  62, [small-model](../features/small-model.md)).
- Background generation marker (item 60): a non-active, non-busy row shows a static incomplete-ring
  icon in the accent colour left of the row actions, with tooltip `Generating reply` and an
  accessible description; no pulse, token counter, completion badge or unread marker; not the
  `Switching…` spinner and absent on the active conversation. In Settings the same indicator appears
  on the `Chat` nav item while any reply is generating. State changes are announced once through a
  single polite sidebar `role="status"` region (`Generating reply in "<title>"` / `Reply finished in
  "<title>"`; title-less variants; plural counts for several conversations); no per-token or
  repeated-on-navigation announcements
  ([frontend-state.md](../standards/frontend-state.md#background-generation-tracking)).

## Sending, failures and retention

- Optimistic send shows the user message immediately; drafts are session-only and isolated per
  conversation, surviving conversation switches and Settings. A `SendMessage` reject for the active
  conversation removes the optimistic message, sets the banner and restores the trimmed text into
  that conversation's draft only when no newer draft exists.
- A reject for a conversation the user already left shows no banner: trimmed text and error are
  retained per conversation. On return the text restores only into an empty draft and the error shows
  in an inline `ErrorNotice` (`conversation.send`, `role="alert"`) above the composer card: "Could
  not send the message. Try sending it again." with `Details` when a bounded diagnostic exists and
  dismiss `X` (`aria-label`/`title` "Dismiss error"); no `Retry` (resending is the action). The
  notice is hidden while locked. Dismiss/resubmit clears the record. Deleted/tombstoned
  conversations never restore drafts or errors; delete success clears retention and draft, a delete
  in flight keeps them. Success reloads conversations
  ([frontend-state.md](../standards/frontend-state.md#failed-send-retention)).

## Streaming, voice turns and app tools

- Reply and voice subscriptions are app-level: opening settings never interrupts a reply. Generation
  tracking, event filtering, stale-response handling and snapshot merging belong to
  [frontend-state.md](../standards/frontend-state.md#wails-event-synchronization); visibly, a
  background reply keeps generating elsewhere and returning mid-stream picks it up on the next delta.
- Voice turns: `voice.transcript` for the active conversation appends an optimistic user message,
  replaced by the stored message on terminal `reply.done`/`reply.failed`/`reply.cancelled` (voice
  artifacts arrive there); snapshots never overwrite optimistic or live messages.
- `conversation.created` from `create_conversation` moves the current exchange: on the origin
  conversation the new conversation is selected in one transition with its title and moved messages
  while the same reply keeps streaming there; earlier messages stay, and an origin left empty
  disappears from the sidebar (without delete confirmation or turning the mic off). Background
  generation never steals focus; Stop targets the reply across the move; duplicate move notifications
  and stale origin reply events are ignored. Selecting a conversation whose reply streams recovers
  the streaming state from its pending/streaming assistant message. `voice.micLevel` is subscribed
  only by the small meters ([voice.md](voice.md#level-meter-and-settings-capabilities)).

## Per-reply statistics

- Renders below an assistant bubble after any failed/cancelled caption only when stats exist and
  status is `completed`/`failed`/`cancelled`; never for user messages, legacy messages, or while
  streaming. Trigger: ghost button, hidden until hover/focus and always visible on touch or while
  expanded; in tab order, `aria-expanded`, `aria-controls`, chevron `aria-hidden`, focus ring.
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

- Value = last model step of the last assistant reply with stats (`prompt + completion` provider
  tokens vs stored `context_window` captured at request time), from `Conversation.context`, merged
  live on terminal `reply.*`.
- 14 px SVG ring (`aria-hidden`, arc `used/window`, neutral, `text-destructive` at ≥ 90%) + token count
  in thousands (`20k`, `3.4k`, below 1k `840`, ≥ 1M `1.2M`). Ghost button toggles the statistics
  panel (item 40): `aria-expanded`, `aria-controls="stats-panel"`, `aria-label`/`title` "Context:
  20.4k of 128k tokens, 16%. Open statistics" while closed (window unset: "Context: 20.4k tokens
  (window not set). Open statistics") and "… Close statistics" while open. Clicking while closed
  opens the panel with **Overall** selected; clicking while open closes it. Closing the panel
  returns focus to the header toggle only when the close removed the focused control; a control
  that stays mounted keeps focus.
- Hidden (`null`): no stats yet, unknown tokens, invalid value. Window unset (0): count only, no ring,
  click still opens. Streaming: last completed reply dimmed with "Updates when the reply finishes."
  appended to the label. Failed/cancelled with reported tokens show them; a terminal event without
  context tokens clears the value; multi-model dialogue uses the last reply's model and window.

## Accessibility

- Shared baseline: [ui-ux.md](ui-ux.md#accessibility-baseline); per-control roles, labels and
  `aria-expanded`/`aria-controls` are specified above. Cross-cutting: thread `role="log"`; failed
  notices `role="none"` inside it; activity container `aria-live="off"` with visible-word statuses
  and labelled `role="region"` details; copy feedback in sr-only `role="status"`; profile-switch
  hint referenced via `aria-describedby` on the textarea and Send plus Send `title`.
- Overflowing code `<pre>` is focusable with a label; code/message/entry Copy buttons carry
  `aria-label`/`title` + sr-only status; ring button has `aria-label` + `title`, `aria-hidden` SVG,
  `aria-expanded` and `aria-controls="stats-panel"`; message Copy reveals on hover/focus and always
  on touch; rename input has `aria-invalid`/`aria-describedby`; delete confirmation is a Radix
  `alertdialog` with focused `Cancel`, Esc dismiss and focus restored to the delete button; light
  `--hljs-*` values ≥ 4.5:1. Background marker announces once through the sidebar status region;
  planned queue count/pause announcements use `aria-live="polite"`.
- Gaps: typing dots not announced as status; conversation rows use `aria-current="true"`; delete
  dialog has no outside-click dismissal.

## Browser mock mode

- `VITE_BACKEND=mock` (dev server without bindings; absent from production): lazily imported in-memory
  mock, no demo indicator, not persisted.
- Composer triggers: `/fail` (reasoning + failed tool call), `/slow` (reasoning + running call; cancel
  marks it cancelled and keeps reasoning; no navigation), `/new [title]` (moves the exchange into a
  new conversation), `/tags` (sound tags incl. a split tag), `/think` (reasoning deltas then
  answer), `/tool [title]` (`create_conversation` running → exchange move with
  `conversation.created` → completed, then answer in the new conversation); `/think`, `/fail`,
  `/slow` are navigation-free.
- Failure flags (localStorage): `lily.chat.mockSendError=1` (`SendMessage` rejects; exercises
  active/inactive failed-send retention), `lily.chat.mockListError=1` (`ListConversations` rejects),
  `lily.chat.mockHistoryError=1` (`GetConversation` rejects), `lily.chat.mockFailPartial=1` (`/fail`
  streams partial text before failing); `lily.startup.mockInitError=1` simulates the startup error
  (value `long` for an oversized diagnostic). Other flags:
  [frontend.md](../standards/frontend.md#backend-selection-and-mock-parity).
- Mock rename mirrors trim and 1..200-rune validation, fails for an unknown conversation and updates
  `updatedAt`; delete and reply events feed the same background-generation state. The snapshot has
  `openai-main` (`gpt-4o-mini`, default) and `openai-fast` (`gpt-4.1-mini`, 16384-token context
  window) for smoke-testing the profile selector; `lily.settings.mockSaveError=1` /
  `lily.settings.mockRefreshError=1` exercise its failure and refresh paths; the Chat dashed meter
  reacts to the mock's automatic capture levels.
- Seed data and live triggers emit the activity index and `reply.activity` updates: reasoning and
  text deltas build/coalesce entries and rounds, the first tool boundary closes the round, actions
  carry durations/status and `create_conversation` metadata, completion promotes the last round to
  final, `/fail` closes it as failed and `/slow` cancellation closes the running action and open round
  as cancelled. The seeded artifacts message has a two-round index with reasoning, grouped
  conversation actions, a failed call, a truncated call and final text.
- Seeded history holds persisted reasoning/tool artifacts (completed, failed, truncated, plus a
  running call only during a mock stream) and the activity index; the mock also fakes audio devices,
  automatic capture levels and monitor, voice capability enforcement, stop playback
  (`lily.voice.mockStopPlaybackError=1`), per-reply stats, usage records and `preserveThinking`.
  Missing `usageservice` bindings make `getDialogueUsage` throw the `wails3 generate bindings` hint.

## Verification and pending gates

- Rules come from `frontend/src/features/chat/**` and chat stores; shared limits in
  [ui-ux.md](ui-ux.md). `node:test` covers the pure chat modules listed in
  [frontend-state.md](../standards/frontend-state.md#state-ownership); formatting and component
  behaviour (copy feedback, delete confirmation, rename editor, marker, failed notice,
  selector/composer DOM, activity focus/ARIA wiring) are untested (Vitest planned).
- Live reasoning/tool/activity streaming and stats parity are mock-only until the manual
  real-provider suite is run ([testing-integration.md](../standards/testing-integration.md),
  [testing.md](../standards/testing.md)); real providers (distinct-channel, channel-less and
  multi-round tool callers), audio hardware, the native desktop shell and a live database remain
  unverified. No automated browser e2e suite exists.

## References

- [conversation-contracts.md](../architecture/conversation-contracts.md) — reply lifecycle and artifacts
- [frontend.md](../standards/frontend.md), [frontend-state.md](../standards/frontend-state.md),
  [ports.md](../architecture/ports.md), [ui-ux.md](ui-ux.md), [voice.md](voice.md),
  [statistics.md](statistics.md); [product-decisions.md](../product-decisions.md) — items 40–44,
  51–52, 56–63; [message-queue](../features/message-queue.md)
- [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)
