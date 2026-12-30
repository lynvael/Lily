# Chat

Status: Current
Scope: chat screen — layout, one dialogue thread with bounded history paging, copy, assistant
Markdown, hidden sound tags, reply activity, composer, read-only voice draft preview and
recovery, profile selection, sidebar shell, send-failure retention, per-reply statistics and
context ring. Shared UX: [ui-ux.md](ui-ux.md); voice: [voice.md](voice.md); panel:
[statistics.md](statistics.md); event and state rules:
[frontend-state.md](../standards/frontend-state.md). Single-dialogue decisions:
[ADR-0028](../decisions/0028-one-lily-one-history.md). Continuous voice draft:
[ADR-0039](../decisions/0039-continuous-voice-draft.md).

## Layout and header

- Column: header / error banner / thread / composer, plus the right statistics panel when open
  (lazy chunk, spinner + sr-only loading text; [statistics.md](statistics.md)). The one
  `VoicePanel` renders inline in the composer control row; none above the composer
  ([voice.md](voice.md#voice-panel)).
- Header heading is fixed "Chat" (no conversation title); right side has the streaming indicator
  and statistics toggle (`aria-expanded`, `aria-controls="stats-panel"` with an accessible name
  and title). No voice elements.
- Streaming indicator shows three typing dots in a polite status; "Stop" becomes disabled
  "Stopping…" while cancellation is in flight and waits for `reply.cancelled`.
- Error banner is the shared `ErrorNotice` alert below the header: explanation + action,
  `Details` only for a real bounded diagnostic, dismiss. `Retry` appears only for the repeatable
  `history.load` read and is disabled while that read is in flight; mutations, send, cancel and
  message-less `reply.generate` have none. A successful owned reload clears only its own banner
  ([frontend-state.md](../standards/frontend-state.md#errors-and-diagnostics)).

## Message thread

- Following is on by default: the thread stays stuck to the bottom, so new messages, streaming
  or other content growth, and viewport shrink while stuck scroll smoothly to the bottom, and
  entering the chat screen always lands at the bottom instantly. Any user scroll up detaches
  following, even inside the 120 px re-attach threshold; while detached, new content never moves
  the viewport. Scrolling back within 120 px of the bottom re-attaches, and a user scroll during
  a smooth follow cancels the animation and detaches. Reduced motion jumps instantly instead of
  animating. Prepending older pages preserves the reading anchor and never follows. The log
  wrapper and the scroll container each have an accessible name; the wrapper has `role="log"`;
  `system` messages are filtered out.
- Bounded paging: initial load takes the newest 50 messages; load-older and load-newer buttons
  show while their opaque cursor exists, each with its own in-flight/error state and inline
  `history.load` Retry. A newest reconcile resets the window; at most four page windows are kept,
  trimming the far end while preserving the visible anchor.
- Bubble: a caption identifies the speaker (user or Lily); user right-aligned plain `primary`
  text; assistant left-aligned `muted` Markdown with the activity summary line above when it has
  reasoning, commentary or actions. No timestamps or avatars. Answers stay chat bubbles (item 52); free-form document styling is rejected for now.
- Copy (item 43) sits below a bubble with display text and is in tab order; user text copies
  plain, assistant copies visible display text after sound-tag hiding (confirmed final text for
  an indexed reply, legacy raw content otherwise); activity entries have their own Copy. It
  reveals on hover/focus, stays visible on touch and while showing feedback; feedback switches
  to "Copied" or destructive "Copy failed" (~1.6 s, superseded completions ignored) with
  accessible labels and an sr-only polite status. Clipboard uses the web clipboard API with a
  Wails clipboard fallback. Planned (item 43, not implemented): per-message Retry and Edit;
  reply `Retry` is deferred to item 43; undo/redo is feature doc only
  ([message-undo-redo](../features/message-undo-redo.md)).
- Pending/streaming: empty display text shows three typing dots with an accessible name (1.2 s,
  0.2 s stagger, static under reduced motion); with text they sit below it.
- Failed: destructive tint plus a `reply.generate` `ErrorNotice` (`role="none"` inside the log)
  under the bubble, no duplicate banner. Copy points to the selected model profile in Settings
  before resending; `Details` only when the session holds a real diagnostic for that message id;
  historical failed messages have no `Details` (a fresh single-dialogue database has no legacy
  rows migrated from `lily.db`). A failed event with a message id keeps a bounded session-only
  diagnostic (survives snapshot reconcile, removed with the message); one without a message id
  falls back to the chat banner. No `Retry` until item 43.
- Cancelled shows muted "Generation stopped." (status, not error); completed is a plain bubble.
  Errors not tied to a message stay in the banner. New bubbles animate only when appended after
  history settles; history load and older-page prepend never animate.

## Markdown replies

- Assistant only; user bubbles plain text. GFM tables (horizontal scroll), task lists,
  strikethrough; raw HTML skipped; headings render as styled paragraphs, never outline headings;
  inline code monospace. Links use native anchors: only `http(s)` and `mailto` are clickable and
  open externally through the Wails browser opener (mock/dev fallback); unsafe links render plain
  text. Images render as inline `[image: <alt>]` chips and are never fetched; alt falls back to
  "image".
- Code blocks take the fence language as header (`text` if absent); tokens stay readable in light
  (≥ 4.5:1) and dark; Copy follows the message feedback with a "Copy code" label; height capped,
  keyboard-scrollable only when overflowing.
- Streaming: source updates throttled 50 ms; an unclosed fence auto-closes so partial replies
  render as code blocks; dots below text; no per-token animation.

## Sound tags

- TTS tags are hidden in the chat view only. Tags are the union of `capabilities.soundTags` of
  `type: "tts"` engines in the profiles snapshot — no hardcoded list; empty when profiles are
  unloaded or no engine declares tags, hiding nothing.
- Literal, case-insensitive, longest first. A removed tag collapses adjacent ASCII spaces/tabs to
  one space, trims leading spaces/tabs, and trims trailing ones only when the tag was at the end;
  newlines are untouched. Streaming hides a trailing `[fragment` that prefixes a known tag.
  Emptiness and typing dots use display text; a finished message filtered to blank falls back to
  raw text.
- Stored content, `history`, `reply.*` payloads and TTS input stay verbatim; hiding ignores the
  active TTS profile, leaves other bracketed text alone, and is render-only.

## Reply activity

The single summary line and entry list supersede the separate reasoning block and tool-call cards
(items 44 and 57; [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)).
The index is presentation metadata; replay and token accounting are unchanged
([conversation-contracts.md](../architecture/conversation-contracts.md#assistant-artifacts-and-reasoning-replay)).

- **Summary line above the bubble**: a compact accordion only when reasoning, commentary or
  action entries exist; final-only plain replies have none. Always visible above the bubble,
  collapsed for every new reply, no hide toggle; expansion reveals ordered entries at one inline
  level. While pending/streaming it shows the current operation (running tool, thinking, writing,
  or working) plus `·`-joined counts: thought duration (or bare "Thought"), call count, activity
  count, and error count in destructive text visible without expanding. A running reasoning
  entry suppresses the settled thought item; counts collapse to a generic activity count only
  when nothing else exists. The trigger has `aria-expanded`/`aria-controls`, an accessible name
  with the summary and a chevron; the container is `aria-live="off"`.
- **Final text only in the bubble and message Copy**: streamed text of an open technical round
  appears provisionally until classification. At a tool boundary the round text becomes a
  commentary entry outside the bubble and the bubble stays empty until confirmed final text
  after successful completion; commentary and actions are never message Copy. A final-only reply
  has no summary line; failed/cancelled replies keep commentary in activity and no final bubble
  text. Message Copy copies displayed text (legacy raw content when no index).
- **Entries**: reply order with reasoning, commentary (muted collapsed-whitespace preview),
  actions (call label + monospace tool name) and generic rows (metadata label or activity).
  Status text appears only for non-completed states, never colour-only. Actions use the tool
  name; optional trusted metadata supplies counters and grouping only.
- **Grouping with individual access**: adjacent actions with the same tool name, metadata
  group/kind, status, error flag and truncation shape group into one counted row; total duration
  appears only when all members are measured. Expanding shows numbered member rows with
  accessible names; each stays individually expandable, detail-capable and copyable. Grouping is
  presentation only and never merges index entries or IDs.
- **Inline details**: each entry/member expands into a labelled details region with status,
  measured duration (absent when unknown, never zero), error text, text with Copy, pretty
  arguments with Copy, result with Copy, and a muted truncation note when the sticky truncation
  flag is set; missing values stay absent; an explicit no-details message appears when empty.
  Copy feedback stays inline with accessible labels and sr-only polite status.
- **Expansion persistence**: summary, group and detail expansion persist in `localStorage` key
  `lily.chat.activityExpansion` by stable message and entry/group IDs — IDs and state only, no
  payloads or text. Stale IDs are ignored, invalid JSON collapses, failed storage access leaves
  in-memory expansion, toggles preserve other messages, expansion survives restart and reload,
  and new replies start collapsed.
- **Legacy and unknown fallback**: without an index, reasoning then tool calls render in legacy
  order with no rounds, boundaries or inferred timing; content stays the bubble and Copy text.
  Unknown kinds or future index versions fall back to generic/preserved content without inventing
  kinds, order or durations; invalid ranges are not rendered, with content fallback where
  available.
- Updates arrive via `reply.reasoning`/`reply.tool` and `reply.activity` (changed entries/rounds
  only, upserted by stable ID/number); snapshots carry the same IDs and order. Voice turns
  deliver the same events live through the shared reader and reconcile from the stored message;
  reducer rules: [frontend-state.md](../standards/frontend-state.md#reply-event-reducer). Skills
  and metadata producers beyond registered custom tools are out of scope.

## Composer

- **Input card**: rounded focus-within card with a borderless auto-growing textarea ("Message",
  one row/40 px minimum, grows to 160 px then scrolls) and an embedded primary Send button
  ("Send message", press feedback, reduced-motion aware). No attachment control. `Enter` sends,
  `Shift+Enter` inserts a newline; whitespace-only input is not sent; Send is disabled when
  trimmed input is empty.
- **Voice draft preview**: while a non-idle voice draft exists, the input card shows a separate
  read-only group labelled "Voice draft (read-only)" above the textarea, divided by a border. It
  never edits or replaces the typed textarea and its text is never included in a voice send. The
  group shows "Voice draft" and "Read-only", the combined Go draft text (or `Listening…`,
  `Waiting for transcription…`, or `Deciding how to respond…` while transcribing with no pending
  fragments), a `Not sent automatically` label and the generic error label when recoverable, and
  a `Dismiss` action only for a recoverable draft with no pending fragments. The dictation
  countdown sits beside the voice control ([voice.md](voice.md#voice-panel)).
- **Recovered text**: once a recoverable draft has no pending fragments, its text is merged into
  the typed composer without losing existing typed text (empty typed text becomes the recovered
  text; existing text is preserved and separated) and the voice draft is dismissed; the same
  draft version merges once even across remounts, and dismissal retries without duplicating
  text. Recovered text is sent only by the normal typed send. A dictation error also shows a
  dismissible status notice above the input card: `Dictation stopped: <label>. Recovered text
  was added to your message for manual sending.` The generic error label stays visible after the
  draft is consumed until the notice is dismissed.
- **Control row**: wrapping flex row without overflow on narrow widths. Left: inline voice control
  ([voice.md](voice.md#voice-panel)); right: context-occupancy ring, global LLM profile selector
  and a transient "Applying profile…" hint while a switch is pending. Voice and selector errors
  render full-width below the row.
- **Global LLM profile selector**: a `Select` ("LLM profile", LLM profiles only) showing
  `profile.model || profile.id`; it updates the default LLM profile through
  `UpdateDefaultModel` (the same grouped write as Settings → Model) and applies to the next text
  reply or voice turn. The optimistic pending target stays shown and selectable while switching
  (`aria-busy`; rapid switches allowed, latest wins). Disabled with a placeholder while
  settings/profiles load or are unavailable, when no LLM profile exists (points to Settings →
  Engine profiles), or when the current profile is empty/missing. Failure shows an inline
  `settings.save` `ErrorNotice` with Retry and Dismiss; a target whose quarter window is below
  the current Max tokens is blocked before queuing with a dismiss-only alert naming the limit
  and pointing to Settings → Advanced. The conflict clears when settings, profiles or switch
  state changes; queue, rollback and cleanup:
  [frontend-state.md](../standards/frontend-state.md#settings-draft-and-autosave).
- **Profile-switch gating**: while a switch is pending, text submission is blocked (Send
  disabled, Enter ignored, draft preserved, reason described and in the Send title) and starting
  new mic capture is blocked (`Dictate` disabled with the same reason). Active capture/Stop,
  `Stop playback`, Settings actions and running turns stay usable; an ongoing capture can still
  read the old backend profile at turn start (accepted race). Running replies are unaffected; the
  inline voice control stays usable while streaming.
- **No send queue currently; future queue deferred** (item 66): while a reply is active the
  composer is disabled and a new typed send is rejected/unavailable; there is no queued-message
  strip, count or Resume. A future single-dialogue queue is deferred without a timeline (the old
  per-conversation design, items 42/59, is obsolete).
- Disabled: history not loaded; sending/streaming; pending profile switch blocks submit. A refused
  submit restores the draft.
- Placeholders and thread states name the current status: history loading/refreshing; history
  failure ("retry to send"); streaming ("wait for the reply or stop generation"); idle input
  hint; thread loading "Loading messages…"; history failure notice with Retry; empty "No messages
  yet — write to Lily to start the dialogue."; paging buttons as above.

## Sidebar shell

- Sidebar: logo + "Lily", theme toggle, nav ("Main navigation") with "Chat" and "Settings"
  (`aria-current="page"`), divider + `Journal` button, then a full-height reserved shell area for
  future tasks with **no** placeholder entries, fake counts, dead controls or hidden conversation
  modes ([ADR-0028](../decisions/0028-one-lily-one-history.md)).
- No conversation list, New button, conversation row, rename editor, delete confirmation, archive
  or auto-title. Background generation marker (item 60, revised by item 66): while any reply
  generates and Settings is active, a static incomplete-ring icon in the accent colour appears on
  the `Chat` nav item (tooltip "Generating reply", accessible description, polite status); no
  pulse, token counter, completion badge or unread marker.

## Sending, failures and retention

- Optimistic send appends one user message immediately; the draft is a single session-only
  composer string (survives Settings switches, not persisted). A `SendMessage` rejection removes
  the optimistic message, sets the `message.send` banner and restores the trimmed text into the
  draft only when no newer draft exists; there is no per-conversation error, retention, tombstone
  or delete flow. Sends are refused while history is not loaded or a reply is active. Recovered
  voice text joins this typed draft only after pending recognition completes and is never sent
  automatically.
- Voice transcripts do not add optimistic messages: `voice.transcript` updates voice status only;
  canonical messages appear through history reconciliation triggered by `reply.started` and
  terminal events (a late transcript never adds a message). `voice.draft` updates only the
  read-only preview, countdown and recovery notice, never the thread.
- A successful send resolves the assistant reply ID; events update the active assistant message;
  history reconciliation after terminal events replaces optimistic placeholders with stored rows.

## Streaming, voice turns and history reconciliation

- Reply and voice subscriptions are app-level: opening Settings never interrupts a reply.
  Generation tracking, event filtering, stale-response handling and snapshot merging belong to
  [frontend-state.md](../standards/frontend-state.md#wails-event-synchronization); visibly, a
  reply keeps generating while Settings is shown and returning mid-stream picks it up on the next
  delta.
- On `reply.started`, chat reconciles the newest history page in the background (never waiting
  for terminal), replacing optimistic user placeholders with canonical rows while preserving
  live-touched messages; terminal events request another reconcile. A stale/slow reconcile
  response is ignored and cannot clobber a newer send.
- `voice.transcript` updates only voice status; chat messages come from canonical history. There
  is no `conversation.created`, exchange move or conversation target; reply events carry no
  conversation id. `voice.micLevel` is subscribed only by the small meters
  ([voice.md](voice.md#level-meter-and-settings-capabilities)); `voice.draft` is consumed at app
  level for the composer preview and recovery and is never a chat message.

## Per-reply statistics

- Renders below an assistant bubble after any failed/cancelled caption only when stats exist and
  status is completed/failed/cancelled; never for user or legacy messages, or while streaming.
  Ghost trigger hidden until hover/focus, always visible on touch or while expanded; in tab order
  with `aria-expanded`/`aria-controls` and focus ring.
- Collapsed line (`·`-joined known segments): estimated cost (only when priced), input tokens,
  output tokens, decode speed, wall time, and tool count (> 0 only).
- Expanded panel (definition list with real `h3` titles): **Tokens** (input; cached + hit % if
  > 0; cache write if > 0; output; reasoning if > 0; total; "—" plus a "usage not reported"
  footer when no model step reported usage). **Cost** (estimated USD `~$…` or "Not priced", with
  a footer for priced components only). **Speed** (time to first token, decode speed, decode time
  "—" unless tokens are known and decode time > 0, model calls). **Time** (model, tools, other =
  `max(0, wall − model − tool)`, total wall). **Tools** when any (per tool calls, duration,
  failed count). **Context** (occupancy `used / window tokens (%)`, thin muted bar when set,
  "—" if tokens unknown, "Window not set" when stored window is 0). **Model** when recorded
  (`profile · model`).

## Context-occupancy ring

- Value = last model step of the last assistant reply with stats (`prompt + completion` provider
  tokens against the stored `context_window` captured at request time), from
  `HistoryPage.context`, merged live on terminal `reply.*`.
- Small SVG ring (`aria-hidden`, arc `used/window`, neutral, destructive at ≥ 90%) plus the token
  count in thousands (`20k`, `3.4k`, below 1k `840`, ≥ 1M `1.2M`). A ghost button toggles the
  statistics panel (item 40) with `aria-expanded`, `aria-controls="stats-panel"` and an
  accessible label/title giving the context value and Open/Close statistics. Clicking while
  closed opens the panel with **Overall** selected; while open it closes it. Closing returns
  focus to the header toggle only when the close removed the focused control; a mounted control
  keeps focus.
- Hidden: no stats, unknown tokens, invalid value. Window unset (0): count only, no ring, click
  still opens. While streaming the last completed reply is dimmed and the label says it updates
  when the reply finishes. Failed/cancelled replies show reported tokens; a terminal event
  without context tokens clears the value; a multi-model dialogue uses the last reply's model
  and window.

## Accessibility

- Shared baseline: [ui-ux.md](ui-ux.md#accessibility-baseline); per-control roles, labels and
  `aria-expanded`/`aria-controls` are specified above. Cross-cutting: thread `role="log"`; failed
  notices `role="none"` inside it; voice draft preview is a labelled `role="group"` with a
  labelled Dismiss button and the recovery notice is a `role="status"` with a labelled dismiss
  button; activity container `aria-live="off"` with visible-word
  statuses and labelled `role="region"` details; copy feedback in sr-only `role="status"`;
  profile-switch hint referenced by `aria-describedby` on textarea and Send plus Send title;
  paging buttons `aria-busy` while loading; overflowing code focusable with a label; message
  Copy reveals on hover/focus and always on touch; light syntax tokens ≥ 4.5:1; background marker
  has accessible description and polite status.
- Gaps: typing dots are not announced as status; no conversation rows or delete dialog remain.

## Browser mock mode

- `VITE_BACKEND=mock` (dev server without bindings; absent from production): a lazily imported
  in-memory mock, no demo indicator, not persisted. It seeds one ongoing dialogue with more than
  one history page (55 earlier pairs) for paging smoke tests and mirrors target-free voice,
  global usage paging and opaque page cursors.
- Composer triggers: `/fail` (reasoning + failed tool call, then error), `/slow` (reasoning +
  running call; cancel keeps reasoning), `/tags` (sound tags including a split tag), `/think`
  (reasoning deltas then answer), `/tool` (reasoning, running → completed custom tool call with
  arguments/result/duration, then answer). `/new` and `create_conversation` are removed; no
  trigger moves or creates a conversation.
- The snapshot provides two LLM profiles with different context windows for selector smoke
  tests; the Chat dashed meter reacts to automatic capture levels. Seed data and live triggers
  emit the activity index and `reply.activity` updates: deltas build/coalesce entries and rounds,
  the first tool boundary closes the round, completion promotes the last round to final, failure
  closes it as failed and cancellation closes the running action and open round as cancelled.
  Seeded history holds persisted reasoning/tool artifacts and the activity index; the mock also
  fakes audio, capture levels, monitor, capability enforcement, stop playback, continuous voice
  draft preview/countdown/recovery, per-reply stats, usage records and preserve-reasoning.
  Failure flags and mock parity rules:
  [frontend.md](../standards/frontend.md#backend-selection-and-mock-parity).

## Verification and pending gates

- Pure chat state logic (including voice draft preview/countdown and recovered-text merge and
  dismissal) is covered by the frontend Node suite
  ([frontend-state.md](../standards/frontend-state.md#verification-and-pending-gates)).
  Component behaviour (copy feedback, failed notice, selector/composer DOM, activity focus/ARIA
  wiring, paging buttons) is verified by review and mock smoke only; Vitest/component tests are
  planned.
- Live reasoning/tool/activity streaming and stats parity are mock-only until the manual
  real-provider suite is run ([testing-integration.md](../standards/testing-integration.md),
  [testing.md](../standards/testing.md)); real providers (distinct-channel, channel-less and
  multi-round tool callers), audio hardware, the native desktop shell and a live/user database
  remain unverified. No automated browser e2e suite exists.

## References

- [conversation-contracts.md](../architecture/conversation-contracts.md) — reply lifecycle, history/context
- [frontend.md](../standards/frontend.md), [frontend-state.md](../standards/frontend-state.md),
  [ports.md](../architecture/ports.md), [ui-ux.md](ui-ux.md), [voice.md](voice.md),
  [statistics.md](statistics.md)
- [product-decisions.md](../product-decisions.md) — items 40–44, 51–52, 56–63, 66;
  [message-queue](../features/message-queue.md)
- [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0039 continuous voice draft](../decisions/0039-continuous-voice-draft.md),
  [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)
