# Chat

Status: Current
Scope: chat screen — layout, one dialogue thread with bounded history paging, per-message copy,
assistant Markdown, hidden sound tags, reply activity, composer and control row (inline voice
control, global LLM profile selector, profile-switch gating), sidebar shell, send-failure
retention, per-reply statistics, context-occupancy ring, mock scenarios. Shared UX:
[ui-ux.md](ui-ux.md); voice: [voice.md](voice.md); panel: [statistics.md](statistics.md); event
and state rules: [frontend-state.md](../standards/frontend-state.md). Single-dialogue decisions:
[ADR-0028](../decisions/0028-one-lily-one-history.md).

## Layout and header

- Chat column: header / `ErrorBanner` / message list / composer, plus the right statistics panel
  when open (lazy chunk, spinner + sr-only `Loading statistics…`; [statistics.md](statistics.md)).
  The one `VoicePanel` renders inline in the composer control row; no separate panel above the
  composer ([voice.md](voice.md#voice-panel)).
- Header `h1`: fixed "Chat" (there is no conversation title). Right: streaming indicator and
  statistics toggle (`aria-label`/`title` "Toggle dialogue statistics", `aria-expanded`,
  `aria-controls="stats-panel"`). No voice elements.
- `StreamingIndicator`: three dots "Lily is typing…", `role="status" aria-live="polite"`, "Stop" →
  "Stopping…" disabled while cancel is in flight; terminal awaited via `reply.cancelled`.
- `ErrorBanner`: shared `ErrorNotice` (`role="alert"`) below the header: explanation + action,
  `Details` only for a real bounded diagnostic, close `X` (`aria-label`/`title` "Dismiss error").
  `Retry` only for the repeatable read `history.load` (disabled/`Retrying…` while loading); there
  is no conversation-list load; mutations, send, cancel and message-less `reply.generate` have
  none; a successful owned reload clears only its own banner
  ([frontend-state.md](../standards/frontend-state.md#errors-and-diagnostics)).

## Message thread

- Auto-scrolls to bottom on message change only within 120 px of the bottom; when older pages are
  prepended the reading anchor is preserved; wrapper `role="log"` `aria-label="Dialogue
  messages"`; `system` messages filtered out. The scroll container is labelled "Dialogue".
- Bounded paging: initial history loads the newest page (limit 50) through `GetHistory("", "older",
  50)`; a `Load older messages` button appears while `olderCursor` exists and a `Load newer
  messages` button while `newerCursor` exists (errors render an inline `history.load` notice with
  Retry). Each direction has its own in-flight/error state; a successful newest reconcile resets
  the loaded window. The frontend keeps at most four loaded page windows (`pageWindow.ts`,
  `MAX_PAGE_WINDOW_PAGES = 4`), trimming the far end while keeping the visible anchor.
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
  generic explanation with no `Details` (fresh single-dialogue database has no historical legacy
  rows migrated from `lily.db`). A `reply.failed` with a `messageId` stores its bounded
  session-only diagnostic (survives snapshot reconcile; removed with the message); one
  without a message id falls back to the chat banner (`reply.generate`, no `Retry`). No `Retry` until
  item 43.
- `cancelled` → muted "Generation stopped." (status, not error); `completed` → plain bubble. Errors not
  tied to a message stay in the banner. New bubbles animate in only when appended after history
  settles; history load/older-page prepend never animates.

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
  `Thought`, `N call(s)` for actions, `N activity/activities` for generic entries, and `N error(s)`
  in destructive text kept visible without expanding. A running reasoning entry suppresses the
  settled `Thought` item until it finishes; counts collapse to `Activity` only when no other item
  exists. Trigger: `aria-expanded`/`aria-controls`, `aria-label`/`title` with the joined summary,
  chevron; container `aria-live="off"`.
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
  in-memory expansion; toggles preserve other messages. Expansion survives restart and history
  reload; new replies start collapsed.
- **Legacy and unknown fallback**: messages without an activity index render reasoning then tool
  calls in legacy order, with no rounds, boundaries or inferred timing; their content stays the
  bubble and Copy text. Unknown entry kinds or future index versions fall back to a generic entry or
  preserved content instead of inventing kinds, order or durations; invalid ranges are not rendered
  as text, with content fallback where available.
- Updates arrive via `reply.reasoning`/`reply.tool` and `reply.activity` (changed entries and rounds
  only, upserted by stable ID/number); snapshots carry the same IDs and order. Voice turns deliver
  the same events live through the shared reader (no terminal-only delay) and reconcile from the
  stored message; reducer rules:
  [frontend-state.md](../standards/frontend-state.md#reply-event-reducer). Skills and metadata
  producers beyond registered custom tools are out of scope.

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
- **No send queue currently; future queue deferred** (item 66, owner clarification): while a reply
  is active the composer is disabled and a new typed send is rejected/unavailable; there is no
  queued-message strip, queue count or `Resume queue`. A future queue for the single dialogue is
  deferred without a timeline (the old per-conversation design, items 42/59, is obsolete). While
  `sending`/streaming the placeholder reads "Lily is typing — wait for the reply or stop
  generation".
- Disabled: history not loaded; sending/streaming; pending profile switch blocks submit. Refused
  submit restores the draft.
- Placeholders: history loading/refreshing "Loading dialogue…"; history load failure "Dialogue
  history failed to load — retry to send"; streaming "Lily is typing — wait for the reply or stop
  generation"; idle "Write a message… (Enter to send, Shift+Enter for a new line)".
- Thread states: loading "Loading messages…"; history failure `history.load` `ErrorNotice` with
  `Retry` ("Loading history…" while fetching); empty "No messages yet — write to Lily to start the
  dialogue."; paging buttons as above.

## Sidebar shell

- Sidebar: logo + "Lily", theme toggle, nav (`aria-label="Main navigation"`) with "Chat" and
  "Settings" (`aria-current="page"`), divider + `Journal` button, then a full-height reserved shell
  area for future tasks with **no** placeholder entries, fake counts, dead controls or hidden
  conversation modes ([ADR-0028](../decisions/0028-one-lily-one-history.md)).
- There is no conversation list, "New" button, conversation row, rename editor, delete
  confirmation, archive or auto-title. Background generation marker (item 60, revised by item 66):
  while any reply is generating and the Settings screen is active, a static incomplete-ring icon in
  the accent colour appears on the `Chat` nav item (tooltip `Generating reply`, accessible
  description, polite status); no pulse, token counter, completion badge or unread marker.

## Sending, failures and retention

- Optimistic send appends one user message immediately; draft is a single session-only composer
  string (survives Settings switches; not persisted). The `SendMessage` reject path removes the
  optimistic message, sets the banner (`message.send`), restores the trimmed text into the draft
  only when no newer draft exists, and never adds a conversation-specific error. There is no
  per-conversation retention, tombstone or deleted-conversation flow. Sends are refused while
  history is not loaded or a reply is active.
- Voice transcripts do not add optimistic chat messages: `voice.transcript` is shown in the voice
  status only; canonical user/assistant messages appear through history reconciliation triggered by
  `reply.started` and terminal events (a late transcript never adds a message).
- Successful send resolves with the assistant reply ID; events update the active assistant message;
  history reconciliation after terminal events replaces optimistic placeholders with stored rows.

## Streaming, voice turns and history reconciliation

- Reply and voice subscriptions are app-level: opening settings never interrupts a reply.
  Generation tracking, event filtering, stale-response handling and snapshot merging belong to
  [frontend-state.md](../standards/frontend-state.md#wails-event-synchronization); visibly, a
  reply keeps generating while Settings is shown and returning mid-stream picks it up on the next
  delta.
- On `reply.started`, the chat store reconciles the newest history page in the background (never
  waiting for terminal), replacing optimistic user placeholders with canonical stored rows while
  preserving live-touched messages; terminal events request another reconcile. A stale/slow
  reconcile response is ignored and cannot clobber a newer send.
- `voice.transcript` only updates voice status/transcripts; chat messages come from canonical
  history. There is no `conversation.created`, exchange move or conversation target; reply events
  carry no conversation id. `voice.micLevel` is subscribed only by the small meters
  ([voice.md](voice.md#level-meter-and-settings-capabilities)).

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
  tokens vs stored `context_window` captured at request time), from `HistoryPage.context`, merged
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
  hint referenced via `aria-describedby` on the textarea and Send plus Send `title`; paging buttons
  carry `aria-busy` while loading.
- Overflowing code `<pre>` is focusable with a label; code/message/entry Copy buttons carry
  `aria-label`/`title` + sr-only status; ring button has `aria-label` + `title`, `aria-hidden` SVG,
  `aria-expanded` and `aria-controls="stats-panel"`; message Copy reveals on hover/focus and always
  on touch; light `--hljs-*` values ≥ 4.5:1. Background marker has an accessible description and
  polite status on the Chat nav item.
- Gaps: typing dots not announced as status; no conversation rows remain; no delete dialog remains.

## Browser mock mode

- `VITE_BACKEND=mock` (dev server without bindings; absent from production): lazily imported in-memory
  mock, no demo indicator, not persisted. It seeds one ongoing dialogue with more than one history
  page (55 earlier pairs) so older/newer paging can be smoke-tested, and mirrors target-free voice,
  global usage summary paging, and page cursors (`mock:<n>` opaque cursor validation).
- Composer triggers: `/fail` (reasoning + failed tool call, then error), `/slow` (reasoning +
  running call; cancel marks it cancelled and keeps reasoning), `/tags` (sound tags incl. a split
  tag), `/think` (reasoning deltas then answer), `/tool` (reasoning, running → completed custom
  tool call with arguments/result/duration, then answer). `/new` and `create_conversation` no longer
  exist; no trigger moves or creates a conversation.
- Failure flags (localStorage): `lily.chat.mockSendError=1` (`SendMessage` rejects; exercises
  failed-send draft restore), `lily.chat.mockHistoryError=1` (`GetHistory` rejects),
  `lily.chat.mockFailPartial=1` (`/fail` streams partial text before failing);
  `lily.startup.mockInitError=1` simulates the startup error (value `long` for an oversized
  diagnostic). Other flags:
  [frontend.md](../standards/frontend.md#backend-selection-and-mock-parity).
- The snapshot has `openai-main` (`gpt-4o-mini`, default) and `openai-fast` (`gpt-4.1-mini`,
  16384-token context window) for smoke-testing the profile selector;
  `lily.settings.mockSaveError=1` / `lily.settings.mockRefreshError=1` exercise its failure and
  refresh paths; the Chat dashed meter reacts to the mock's automatic capture levels.
- Seed data and live triggers emit the activity index and `reply.activity` updates: reasoning and
  text deltas build/coalesce entries and rounds, the first tool boundary closes the round, actions
  carry durations/status, completion promotes the last round to final, `/fail` closes it as failed
  and `/slow` cancellation closes the running action and open round as cancelled. The seeded
  artifacts message has a two-round index with reasoning, grouped actions, a failed call, a
  truncated call and final text.
- Seeded history holds persisted reasoning/tool artifacts (completed, failed, truncated, plus a
  running call only during a mock stream) and the activity index; the mock also fakes audio devices,
  automatic capture levels and monitor, voice capability enforcement, stop playback
  (`lily.voice.mockStopPlaybackError=1`), per-reply stats, usage records and `preserveThinking`.
  Missing `usageservice` bindings make `getUsageSummary`/`getUsageMessages` throw the
  `wails3 generate bindings` hint.

## Verification and pending gates

- Rules come from `frontend/src/features/chat/**` and chat stores; shared limits in
  [ui-ux.md](ui-ux.md). `node:test` covers the pure chat modules listed in
  [frontend-state.md](../standards/frontend-state.md#state-ownership); 211 frontend tests,
  build/lint and mock smoke (Lynae) passed on 2026-12-30. Component behaviour (copy feedback,
  failed notice, selector/composer DOM, activity focus/ARIA wiring, paging buttons) is verified by
  review/mock checks; Vitest/component tests are planned.
- Live reasoning/tool/activity streaming and stats parity are mock-only until the manual
  real-provider suite is run ([testing-integration.md](../standards/testing-integration.md),
  [testing.md](../standards/testing.md)); real providers (distinct-channel, channel-less and
  multi-round tool callers), audio hardware, the native desktop shell and a live/user database
  remain unverified. No automated browser e2e suite exists.

## References

- [conversation-contracts.md](../architecture/conversation-contracts.md) — reply lifecycle, history/context
- [frontend.md](../standards/frontend.md), [frontend-state.md](../standards/frontend-state.md),
  [ports.md](../architecture/ports.md), [ui-ux.md](ui-ux.md), [voice.md](voice.md),
  [statistics.md](statistics.md); [product-decisions.md](../product-decisions.md) — items 40–44,
  51–52, 56–63, 66; [message-queue](../features/message-queue.md)
- [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)
