# Chat

Status: Current
Scope: chat screen — layout, thread, assistant Markdown, hidden sound tags, reasoning blocks and
tool-call cards, composer, conversation list, send-failure retention, per-reply statistics,
context-occupancy ring, mock triggers. Shared UX: [ui-ux.md](ui-ux.md); voice: [voice.md](voice.md);
panel: [statistics.md](statistics.md).

## Layout and header

- `ChatScreen`: chat column (header / `ErrorBanner` / `MessageList` / `Composer`) plus the right
  statistics panel when `uiStore.statsPanelOpen` (lazy-loaded, spinner + sr-only `Loading statistics…`
  fallback; [statistics.md](statistics.md)).
- Header `h1`: active conversation title or "Chat"; right: `VoiceIndicator`, streaming indicator,
  statistics toggle (`aria-label`/`title` "Toggle dialogue statistics", `aria-expanded`,
  `aria-controls="stats-panel"`).
- `StreamingIndicator`: three dots "Lily is typing…", `role="status" aria-live="polite"`, "Stop" →
  "Stopping…" disabled while cancel is in flight; terminal state awaited via `reply.cancelled`.
- `ErrorBanner`: `role="alert"` strip below the header, destructive tint, error text + close `X`
  (`aria-label="Close error"`) clearing `chatStore.error`.

## Message thread

- `MessageList`: auto-scrolls to bottom on message change only within 120 px of the bottom; wrapper
  `role="log"` `aria-label="Conversation messages"`; `system` messages filtered out.
- Bubble: caption "You"/"Lily"; user right-aligned plain text in `primary`; assistant left-aligned in
  `muted` Markdown, preceded by reasoning block and tool-call cards; no timestamps, avatars, copy or
  retry controls. Answer presentation stays chat bubbles (item 52; free-form document styling rejected
  for now). Planned (item 43, not implemented): per-message actions Copy, Retry and Edit;
  message-level undo/redo is a separate future feature, feature doc only
  ([message-undo-redo](../features/message-undo-redo.md)).
- `pending`/`streaming` with empty display text → three typing dots (`aria-label="Typing"`, 1.2 s
  `pulse-dot`, 0.2 s stagger, static under reduced motion); with text → dots below the text.
- `failed` → destructive tint + inline "Generation failed — please try again." (error in banner);
  `cancelled` → muted "Generation stopped."; `completed` → plain bubble. Planned (item 61, not
  implemented): an error of a specific reply lives under that message — localizable explanation,
  expandable `Details` (plain-text diagnostic, no Markdown/HTML/links), `Retry` (repeat the reply
  without re-adding the user message) — with no duplicate banner; errors not tied to a message stay
  in the banner. Retrying a failed reply does not resume a paused queue without user consent.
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

## Reasoning and tool calls

- Order: reasoning → tool cards → Markdown text → captions (failed/cancelled) → per-reply stats. Both use
  the shared `Collapsible` (height/opacity, off under reduced motion) and stay in the tab order; statuses
  are icons + sr-only words, never colour-only.
- **Reasoning block**: "Thinking…" with a live dot while streaming, "Thought process" settled; auto-open
  while streaming, history starts collapsed, manual click overrides; hidden when empty; `aria-live="off"`;
  body `role="region" aria-label="Reasoning"`, `max-h-64` scrollable, muted pre-wrapped raw text.
- **Tool-call card**: one per recorded call; trigger shows tool icon (`MessageSquarePlus` for
  `create_conversation`, `Wrench` otherwise), monospace tool name, duration (finished, or a running
  call's measured duration), status icon + sr-only Running/Completed/Failed/Cancelled; auto-open unless
  completed (failed/cancelled stay open), manual toggle overrides. Body `role="region"` "<tool> call
  details": **Arguments** JSON, "Running…" while running, else **Result** JSON only when non-empty, plus
  a neutral muted "Tool payload truncated" note whenever truncated — independent of result and running
  state. Persisted records render statically; manual toggles reset on message-list key change.
- Planned (items 44, 57, not implemented): reasoning blocks and tool-call cards are collapsed/hidden by
  default and shown only by manual click — no auto-open while streaming and no auto-collapse logic.
  Current behavior (above): the reasoning block auto-opens while streaming and collapses when settled;
  tool-call cards auto-open unless completed.
- Updates via `reply.reasoning`/`reply.tool`; replay/truncation in
  [conversation-contracts.md](../architecture/conversation-contracts.md). Voice turns show reasoning/tool
  cards only after completion (terminal reconcile). Skills out of scope.

## Composer

- Bar: 40×40 `MicButton` ([voice.md](voice.md)); auto-growing `Textarea` (rows=1, grows to 160 px then
  scrolls; `aria-label="Message"`); `ContextIndicator` between textarea and Send; 40×40 primary
  `SendHorizontal` (`aria-label="Send message"`). `Enter` sends, `Shift+Enter` newline; whitespace-only
  not sent; Send disabled when trimmed input is empty.
- Planned (item 58, not implemented): the compact voice panel sits directly above the composer,
  outside the scroll area; the chat header then carries no voice elements
  ([voice.md](voice.md#planned-voice-panel-placement)).
- Planned (items 42, 59, not implemented): a compact queue strip sits above the composer, outside
  the message scroll area. Top-to-bottom order: message feed (with the streaming reply) → queue →
  voice panel → composer. Each row: one-line message preview + keyboard-accessible `Remove from
  queue` button; shared heading/label `Queued (N)`; bounded height with scrolling on overflow.
  FIFO, one message per reply; a message enters the history only when actually sent; removal only
  (no edit or reorder in v1). A successful reply automatically sends the next queued message;
  `Stop`, cancellation or an error pause the queue keeping the texts and showing a `Resume queue`
  action; retrying a failed reply does not resume the queue without user consent. Switching chats
  or Settings does not affect the queue; confirmed conversation deletion deletes its queue;
  session-only storage (no auto-send after app restart). Count changes and pause are announced
  with `aria-live="polite"` ([message-queue](../features/message-queue.md)).
- Disabled: no active conversation; history not loaded (`messagesLoaded`); sending/streaming; pending
  deletion/tombstoned (header Stop also disabled). Mic stays usable while streaming. Refused submit
  restores the draft.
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
  ack shows a spinner + sr-only "Switching…" (`aria-busy`) on the target row; delete icon (`aria-label`
  "Delete conversation \"…\"") on hover/focus-within only. Loading "Loading…"; empty "No conversations
  yet — create the first one.".
- New conversations get the fixed title "New conversation" and are selected. Deleting the active
  conversation turns the mic off, clears the thread and selects the next one if any; deleting a pending
  switch target cancels that selection and restores the guard. List errors surface in the chat
  `ErrorBanner`.
- Planned (items 41, 56, not implemented): deleting a conversation asks for confirmation first; manual
  conversation rename is accepted and planned now (domain `Rename` exists, no UI yet); auto-titles
  await the small-model setting whose selector and title policy are decided (items 51, 62,
  [small-model](../features/small-model.md)).
- Planned (item 60, not implemented): a non-active conversation row shows a small static
  incomplete-ring icon in the accent color, left of the row actions, with tooltip `Generating reply`
  and screen-reader text; no pulse, no token counter, no completion badge, no unread marker; it does
  not reuse or confuse the `Switching…` spinner and is not shown on the active conversation (state
  is visible in the thread). In Settings the conversation list is hidden, so the same single
  indicator appears on the `Chat` nav item while any reply is generating. State change is a polite
  announcement, no per-token or repeated-on-navigation announcements. Implementation note: the
  current contract ignores events of inactive conversations when updating the feed, so a reliable
  background-generation state source is an implementation decision.

## Sending, failures and retention

- Optimistic send shows the user message immediately; drafts are session-only and isolated per
  conversation, surviving conversation switches and Settings. A `SendMessage` reject for the active
  conversation removes the optimistic message, sets the banner and restores the trimmed text into
  that conversation's draft only when no newer draft exists.
- A reject for a conversation the user already left shows no banner: trimmed text and error are retained
  per conversation. On return the text is restored into the draft only when the draft is empty (never
  overwritten) and the error shows in an inline `role="alert"` `Message not sent: …` bar above the
  composer with dismiss `X` (`aria-label="Dismiss send error"`), hidden while locked.
- Dismiss/resubmit clears the record. Deleted/tombstoned conversations never restore drafts or errors;
  delete success clears retention and draft, a delete in flight keeps them. Success reloads conversations.
  Planned (item 61, not implemented): this message-level error follows the general wording policy
  (localizable explanation + expandable `Details`, `Retry` only where it repeats the failed
  operation).

## Streaming, voice turns and app tools

- Reply/voice subscriptions are app-level: opening settings never interrupts a reply. `applyReplyEvent`
  ignores non-active conversations; switching clears `streamingMessageId` and loads stored messages.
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
  `voice.state`, `voice.transcript`, `voice.interruption` and `voice.micLevel` at `App` level.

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
  in thousands (`20k`, `3.4k`, below 1k `840`, ≥ 1M `1.2M`). Ghost `<button>` `aria-label`/`title`
  "Context: 20.4k of 128k tokens, 16%. Open statistics" (window unset: "Context: 20.4k tokens (window
  not set). Open statistics"); click opens the panel if closed and selects **Overall**. Planned
  (item 40, not implemented): a second click while the panel is open closes it.
- Hidden (`null`): no stats yet, unknown tokens, invalid value. Window unset (0): count only, no ring,
  click still opens. Streaming: last completed reply dimmed with "Updates when the reply finishes."
  appended to the label. Failed/cancelled with reported tokens show them; a terminal event without
  context tokens clears the value; multi-model dialogue uses the last reply's model and window.

## Accessibility

- Thread `role="log"`; streaming/voice `role="status"`; banner and voice errors `role="alert"`; reasoning
  `aria-live="off"`; tool status `aria-hidden` icon + sr-only word; truncated note is text.
- Overflowing code `<pre>` gets `tabIndex=0` + label; Copy button `aria-label`/`title` + sr-only live
  status; meta trigger `aria-expanded`/`aria-controls`; detail uses `<h3>`; ring button `aria-label` +
  `title` with `aria-hidden` SVG; light `--hljs-*` values ≥ 4.5:1.
- Planned (items 59, 60): queue count changes and pause use `aria-live="polite"`; the background
  generation marker carries screen-reader text and announces state changes politely, without
  per-token or repeated-on-navigation announcements.
- Gaps: typing dots not announced as status; conversation rows use `aria-current="true"`.

## Browser mock mode

- `VITE_BACKEND=mock` (dev server without bindings; absent from production): lazily imported in-memory
  mock, no demo indicator, not persisted.
- Composer triggers: `/fail` (reasoning + failed tool call), `/slow` (reasoning + running call; cancel
  marks it cancelled and keeps reasoning; no navigation), `/new [title]` (moves the exchange into a
  new conversation), `/tags` (sound tags incl. a split tag), `/think` (reasoning deltas then
  answer), `/tool [title]` (`create_conversation` running → exchange move with
  `conversation.created` → completed, then answer in the new conversation); `/think`, `/fail`,
  `/slow` are navigation-free.
- localStorage `lily.chat.mockSendError=1` makes `SendMessage` reject (checks active and inactive
  failed-send retention/restore).
- Seeded history holds persisted reasoning/tool artifacts (completed, failed, truncated, running); the
  mock also fakes audio devices and mic monitor, per-reply stats, usage records, `preserveThinking`.
  Missing `usageservice` bindings make `getDialogueUsage` throw the `wails3 generate bindings` hint.
  Details: `mockBackend.ts`.

## Verification and pending gates

- Rules come from `frontend/src/features/chat/**`, `stores/chatStore.ts` and `stores/chatMove.ts`;
  shared limits in [ui-ux.md](ui-ux.md). `node:test` covers `features/chat/statsResource.ts`,
  `stores/replyEvent.ts`, `stores/chatMove.ts`, `stores/chatVoiceCoordinator.ts`,
  `stores/chatDrafts.ts`; formatting/rendering helpers are untested (Vitest planned).
- Live reasoning/tool streaming and stats parity are mock-only until the manual real-provider suite is
  run ([testing-integration.md](../standards/testing-integration.md),
  [testing.md](../standards/testing.md)).

## References

- [conversation-contracts.md](../architecture/conversation-contracts.md) — reply lifecycle and artifacts
- [frontend.md](../standards/frontend.md), [ports.md](../architecture/ports.md), [ui-ux.md](ui-ux.md),
  [voice.md](voice.md), [statistics.md](statistics.md); [product-decisions.md](../product-decisions.md)
  — items 40–44, 51–52, 56–62; [message-queue](../features/message-queue.md)
- [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md),
  [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)
