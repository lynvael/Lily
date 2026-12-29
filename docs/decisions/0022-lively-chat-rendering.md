# ADR-0022: Lively Chat Rendering — Reasoning, Tool-Call Artifacts, Markdown, Font and Motion

Status: Accepted (owner-approved and implemented 2026-12-26; amended by
[ADR-0027](0027-reply-activity-and-provider-independent-tts.md) 2026-12-30: the reply activity
index and summary UI supersede the reasoning/tool-call cards and live voice artifacts supersede
terminal-only delivery; canonical artifacts, caps and reasoning replay are unchanged)
Date: 2026-12-26
Deciders: owner

Relates to: [ADR-0006](0006-app-tools.md) (app tools and `create_conversation`), [ADR-0008](0008-voice-playback-and-event-spool.md) (voice event spool), [ADR-0014](0014-llm-context-budget.md) (chat-history budget), [ADR-0018](0018-tts-phrase-limit.md) (TTS phrase limit), [ADR-0020](0020-per-message-statistics.md) (per-message statistics). Recorded as product decision 36.

## Context

Assistant replies were rendered as plain text. The owner wanted a livelier reply: visible assistant reasoning ("thinking"), per-call tool-call cards, Markdown replies with highlighted code blocks, a bundled Cyrillic-first font and restrained motion. Several constraints shaped the design:

- **Persistence and replay.** Reasoning and tool calls had to survive reloads and provider rounds. DeepSeek-style thinking with `tools` requires the round's reasoning to be sent back with the tool-call message (a request without it is rejected with 400). Replaying stored reasoning for conversation history is a user preference (it increases prompt tokens), while the current round's reasoning must always be sent back.
- **Live streaming versus cancellation.** Reasoning deltas and tool-call snapshots arrive before the terminal event. Cancellation and completion can race; the stream must deliver one terminal outcome, never lose final tool snapshots, and never let a reader observe a delta gap before the terminal event.
- **Safety and offline desktop defaults.** Provider Markdown is untrusted: raw HTML must not execute, links must be allowlisted, remote images must not be fetched (offline desktop), and the font must be bundled rather than downloaded.
- **Scope.** Lily has no "skills" concept; tool-call cards show generic tool calls. `reasoning_details` / signed thinking blocks are out of scope. Voice turns show artifacts after completion, not live.

## Decision

### Owner-confirmed decisions (2026-12-26)

1. Show assistant reasoning and per-call tool-call cards in the chat thread; capture and persist reasoning plus ordered per-call tool records on the assistant message.
2. Tool cards are generic tool calls (no skills concept; skills out of scope); syntax highlighting with `rehype-highlight` ships in this change.
3. Blocks render in the order reasoning → tool cards → Markdown text → captions → stats; Markdown applies to assistant messages only (user text stays plain).
4. Remote images are not fetched (inert `[image: <alt>]` chip); caps are 128 KiB reasoning, 16 KiB arguments, 16 KiB result; reasoning replay defaults on (`preserveThinking`).
5. Voice turns get artifacts after completion (terminal reconcile); the live voice event spool and codec are unchanged.
6. Frontend dependencies: `react-markdown` `^10.1.0`, `remark-gfm` `^4.0.1`, `rehype-highlight` `^7.0.2` (MIT) and bundled `@fontsource-variable/onest` `^6.0.0` (OFL-1.1, license in `frontend/LICENSE-fonts.md`).

### Reasoning and tool-call artifacts (domain and persistence)

**Message model.** An assistant `Message` carries `reasoning string` and ordered `[]ToolCallRecord` (`ID`, `Name`, `Arguments`, `Result`, `Status`, `IsError`, `Duration`, `Truncated`). Status values are `running`, `completed`, `failed`, `cancelled`. `AppendAssistantReasoning` accepts streaming-only deltas, ignores empty deltas and returns the fragment accepted into storage; storage caps in bytes are `MaxReasoningBytes = 128 KiB`, `MaxToolArgumentBytes = 16 KiB`, `MaxToolResultBytes = 16 KiB`, clipped at a UTF-8 rune boundary (never splitting a rune). Clipping latches: once reasoning is clipped, later deltas are rejected so the clipped tail cannot be refilled; `StartToolCall` clips arguments and sets `Truncated`; `FinishToolCall` clips the result and keeps `Truncated` sticky (`rec.Truncated || truncated || clipped`).

**Lifecycle invariants.** `StartToolCall`/`FinishToolCall` require a streaming message; arguments/result clipping is domain-side. `CompleteAssistantReply` rejects while any tool call is `running`; `FailAssistantReply`/`CancelAssistantReply` close running calls (status `failed` with `IsError = true`, or `cancelled` with `IsError = false`); elapsed duration is measured only for a call started in the same process (recovered/restored starts have `Duration = 0`). `RestoreMessage` rejects reasoning or tool calls on non-assistant messages, empty/duplicate tool-call IDs (`ErrInvalidMessageArtifacts`) and running calls on terminal messages (`ErrInvalidToolCall`), and validates every record. Message snapshots clone the tool-call slice (`Message.ToolCalls()`, `Conversation.Messages()`, `Conversation.Message(id)`); artifacts produce no domain events and are immutable once the message is terminal.

**Tool-call IDs.** Record IDs are unique across the whole reply (`UniqueToolCallID`). Within a round, provider-supplied IDs are reserved before any synthesis: a missing provider ID is synthesized as `tc_<position>` (1-based, skipping used IDs) and the same value is used on the wire and as the record ID; a colliding provider ID stays unchanged on the wire and only the record gets a deduplicated ID (`<id>_2`, …); an empty provider ID is replaced by the synthesized record ID on the wire so tool-result messages match.

**Persistence (migration 5).** `00005_message_artifacts.sql` adds nullable `TEXT` columns `messages.reasoning` and `messages.tool_calls_json` (Down drops both). `NULL` means no reasoning / no tool calls; legacy rows load as `""` / nil. `tool_calls_json` is a JSON array of objects with `id`, `name`, `arguments`, `result`, `status`, `isError`, `durationMs`, `truncated`. Decoding ignores unknown fields, requires every required field and its JSON type, rejects non-array/non-object JSON, empty names, unknown statuses and negative or overflowed `durationMs`; empty/duplicate IDs are rejected by `RestoreMessage`. All of these surface as `sqlite.ErrCorruptData` on read. Message upserts keep 10 parameters per row (batch 99 = 990, under SQLite's 999 host-parameter limit) and the changed-column `WHERE` compares both artifact columns with `IS NOT` (NULL-aware). **Amended by [ADR-0027](0027-reply-activity-and-provider-independent-tts.md) (2026-12-30):** migration 6 migrates `tool_calls_json` with a strict one-time conversion into `STRICT` `message_tool_calls` rows (opaque arguments/result text) and drops the column; the migration-5 JSON decode rules above describe the schema before migration 6 only.

### Live events and the voice bridge

`conversation/app` emits `ReplyReasoning` and `ReplyToolCall` events on the reply stream; `internal/ui.ChatService` maps them to Wails events:

- `reply.reasoning {conversationId, messageId, delta}` — only the fragment the aggregate accepted into storage is emitted; the provider replay keeps the full provider stream.
- `reply.tool {conversationId, messageId, call}` — a running snapshot, then any side-effect events (for example `conversation.created` from `create_conversation`), then the final snapshot.

Terminal reply payloads (`reply.done`/`reply.failed`/`reply.cancelled`) are unchanged; `Message.reasoning` (omitted when empty) and `Message.toolCalls` (always an array) travel on `GetConversation` and the message DTO. Voice turns get artifacts after completion through terminal reconcile (the UI reloads the conversation on the terminal event). The voice event spool and codec are untouched: `internal/bootstrap/dialogue.go` skips `ReplyReasoning` and `ReplyToolCall`, so the new kinds never enter the voice bridge or spool.

### OpenAI-compatible adapter and reasoning replay

- **Stream parsing:** SSE `delta.reasoning_content` with an OpenRouter-style `reasoning` alias; when both appear in one chunk `reasoning_content` wins; the fragment becomes `ChatChunk.ReasoningDelta` (never mixed into `TextDelta`). `reasoning_details` and signed thinking blocks are not parsed (out of scope).
- **Request replay:** an assistant message with non-empty `ReasoningContent` sends `reasoning_content` (`omitempty`), including the transient assistant tool-call message in the loop; only assistant messages carry it.
- **Within a turn's tool loop:** the round's reasoning is always sent back with the tool-call message regardless of the setting (DeepSeek thinking+tools requires it; without it the provider returns 400).
- **Conversation history replay (`preserveThinking`):** global setting `preserveThinking` (default `true`; legacy settings files load `true`; explicit `false` kept). It applies from the next reply and is read once per reply through `conversation/ports.ReplyPreferences`. The bootstrap provider reads a committed lock-free atomic snapshot from `settings/app` (so a reply never stalls behind a settings save) with a bounded 2 s fallback read before the first load; a read error logs a warning and defaults to `true` (preserve). History replay attaches stored reasoning to completed assistant messages only.
- **Budget:** the chat-history token estimate counts replayed reasoning text (`Content` + `ReasoningContent` + tool names/arguments + message overhead), so replayed reasoning counts against the context window.

### Reply stream cancellation and completion

The stream has a mutex + event queue + broadcast and a single synchronized terminal claim (`terminalClaim`):

- **While open and not cancelled:** `emit` blocks when the queue (buffer 8) is full (backpressure) and preserves order.
- **After `Close()` / context cancellation:** queued ordinary deltas are never evicted. Ordinary events append only while the queue is below the buffer; once one ordinary event is dropped after cancellation, later ordinary events are rejected (drop latch), so a reader that saw a delta prefix never observes a gap before the terminal event. Critical events (final tool snapshots and terminal events) always append FIFO, even above the buffer.
- **Single terminal claim:** `Close()` records the cancellation request before cancelling the generation context and releasing blocked senders. Completion, failure and cancellation call `claim` atomically; the winner writes the single terminal persisted state and emits the single terminal event; a loser returns without acting and a cancel request after the decision is a no-op.
- **Final tool snapshots:** `pendingFinals` explicitly tracks tool-call indices whose final snapshot has not been emitted yet (calls run sequentially, so at most one in flight). On failure/cancel, final snapshots for still-running calls are emitted as critical `ReplyToolCall` events before `ReplyFailed`/`ReplyCancelled`; locally finalized snapshots are used when save + reconcile fail.
- **No sticky eviction:** the stream never evicts a queued event; the previous "evict oldest non-terminal / replace oldest with terminal" behavior is removed.

### Frontend dependencies and Markdown rendering

Dependencies (owner-approved): `react-markdown ^10.1.0` + `remark-gfm ^4.0.1` + `rehype-highlight ^7.0.2` (MIT) + `@fontsource-variable/onest ^6.0.0` (OFL-1.1, bundled offline, license `frontend/LICENSE-fonts.md`). Alternatives — `streamdown` (heavier stack, raw HTML on by default), `markdown-it`/`marked` + HTML string (XSS surface), Shiki now (async/heavy; deferred), `motion`/framer-motion (CSS + Radix `data-state` suffice) — were rejected.

**Markdown** renders assistant messages only (user messages stay plain `whitespace-pre-wrap`), applied after the TTS sound-tag display filter:

- Raw HTML is skipped (`skipHtml`; no `rehype-raw`/sanitize plugin). URL scheme allowlist is `http`/`https`/`mailto`; external links open through Wails `Browser.OpenURL` (mock/dev fallback `window.open`), unsafe links render as plain text. Remote images are never fetched: Markdown image syntax renders as an inert `[image: <alt>]` chip (source in `title`; alt falls back to "image").
- Tables scroll horizontally; task-list checkboxes are read-only/disabled; headings render as styled paragraphs (`<p>`, h1–h6 typography) so assistant Markdown does not hijack the document outline; inline code is monospace.
- Code blocks: language header from the fence info (`text` fallback); Copy code with "Copied" feedback (1.6 s), a transient "Copy failed" state, attempt tokens that ignore superseded copy completions and a mounted guard; clipboard `navigator.clipboard` with Wails clipboard fallback. The `<pre>` is capped at `max-h-80` with internal scrolling, `tabIndex={0}` and an `aria-label` only while it actually overflows (`ResizeObserver`). `rehype-highlight` runs with `detect: false`; token colors use dedicated `--hljs-*` tokens readable in light (≥ 4.5:1) and dark themes.
- Streaming: 50 ms throttle of the Markdown source, auto-close of an unclosed code fence (`closeOpenFence`) so a partial reply renders as a code block, memoized bubble, no per-token animation.

### Reasoning block and tool-call cards

**Reasoning block** (above the assistant bubble, hidden when empty): a collapsible card with trigger "Thinking…" plus a live dot while streaming and "Thought process" once settled; automatically open while streaming and auto-collapsed when settled (history starts collapsed); a manual toggle overrides the automatic state. The block carries `aria-live="off"` to stay out of the thread's `role="log"` live region; the body is `role="region"` (`aria-label="Reasoning"`), `max-h-64` scrollable, muted pre-wrapped text.

**Tool-call cards** (one per recorded call, above the Markdown bubble): collapsible cards with an icon per tool (`create_conversation` → `MessageSquarePlus`, otherwise `Wrench`), monospace tool name, duration, status icon plus sr-only label Running/Completed/Failed/Cancelled, and a chevron. Auto-open unless `completed` (failed and cancelled stay open); a manual toggle overrides. The body is `role="region"` labeled "<tool> call details": pretty-printed `Arguments` JSON, "Running…" while running, otherwise pretty-printed `Result` JSON when non-empty, plus a neutral muted "Tool payload truncated" note whenever `truncated` is set (independent of result presence and running state). Persisted records render statically (no animation beyond the status fade).

### Font and motion

- **Font:** Onest variable (Cyrillic-first; Inter and Geist were considered) bundled offline; `--font-sans` starts with `"Onest Variable"`; a system monospace stack token styles code; the OFL-1.1 license is committed in `frontend/LICENSE-fonts.md` and shown by the bundle (no network font fetch).
- **Motion:** CSS-only tokens and keyframes in `styles/globals.css` (`--ease-soft`, `message-in`, `collapsible-down`/`collapsible-up`, `panel-in`, `fade-in`). Applied to new-message enter (never on history load or conversation switch), `Collapsible` transitions, stats panel mount entrance (panel width is never animated), newly added sidebar rows, composer Send/Mic active-press scale, and spinner/status-change fades. A global `prefers-reduced-motion` rule zeroes animation/transition durations and freezes spinners and streaming dots (loading text conveys state). No animation library is added.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| `streamdown` for streaming Markdown | Rejected: heavier dependency stack, renders raw HTML by default; `react-markdown` + `remark-gfm` + `rehype-highlight` is smaller and skip-HTML by construction |
| `markdown-it` or `marked` producing an HTML string | Rejected: requires `dangerouslySetInnerHTML`, a larger XSS surface and a second sanitize layer; React element mapping in `react-markdown` keeps the allowlist in one place |
| Shiki syntax highlighting now | Deferred: async/highlighter payload is heavy for the MVP; `rehype-highlight` is synchronous and covers the fence languages needed now |
| `motion`/framer-motion | Rejected: CSS tokens/keyframes plus Radix `data-state` cover enter/collapse/fade; no animation dependency |
| Inter or Geist instead of Onest | Rejected by the owner: Onest is Cyrillic-first and fits the bilingual target; bundled offline in all cases |
| Render assistant Markdown in user bubbles too | Rejected: user text stays literal plain text; Markdown is an assistant presentation choice |
| Enable raw HTML (`rehype-raw`) or fetch remote images | Rejected: untrusted provider HTML and offline desktop safety; skipped HTML and inert image chips keep the view safe |
| Observable reasoning replay independent of the setting | Rejected: replay increases prompt tokens; the owner asked for an explicit `preserveThinking` switch (default on), while the tool loop always carries the round's reasoning because providers require it |
| Send reasoning only in conversation history, not in the tool loop | Rejected: DeepSeek thinking+tools rejects a request whose tool-call message lacks its reasoning (400) |
| Treat tool cards as "skills" | Rejected: no skills concept exists in Lily; cards show generic tool calls with a per-tool icon by name |
| Edit/retry/replay tool-call artifacts or stream voice artifacts live | Rejected for this change: artifacts are display-only; voice turns reconcile artifacts after the terminal event, keeping the voice spool/codec untouched |
| Add stream eviction for terminal events (old behavior) | Rejected: eviction creates delta gaps and races; a drop latch + FIFO critical events + single terminal claim is deterministic |

## Consequences

- **Easier:** replies show what the model thought and which tools it called, live and after reload; reasoning replay is user-controlled; Markdown renders safely offline; cancellation reliably persists one terminal state with final tool snapshots; tool-call cards are readable and accessible.
- **Harder:** `conversation/app` gained a terminal claim, drop latch, critical emission and explicit `pendingFinals` tracking; the domain gained tool-call ID normalization, clipping and restore validation; migration 5 and strict artifact decoding; `settings/app` publishes a lock-free preference snapshot; `ChatService` gained two events and DTO fields; the frontend gained four dependencies, a Markdown pipeline, two artifact components and motion tokens. Every new UI surface is covered by `tsc`/lint/build only (no frontend component/DOM test runner; the `node:test` suite covers the pure store modules — `stores/replyEvent.ts` reducer tests included, not rendering).
- **Trade-offs accepted:** reasoning/arguments/results are clipped for storage (128/16/16 KiB, rune-safe); live reasoning emits only accepted fragments while replay keeps the full provider stream; a colliding provider tool ID stays on the wire while the record ID is deduplicated; `reasoning_details`/signed thinking blocks are not preserved; voice artifacts appear after completion; Markdown headings are styled paragraphs (not document outline headings); images render as chips and are never fetched; no skills UI.
- **Implemented (2026-12-26):** Go domain/app/service ports and UI DTO/event mapping, OpenAI adapter parsing/replay, migration 5 + strict artifact decode, settings `preserveThinking` + lock-free snapshot, history budget reasoning count; frontend `MarkdownMessage.tsx`, `markdownComponents.tsx`, `CodeBlock.tsx`, `markdownStream.ts`, `useThrottledValue.ts`, `ReasoningBlock.tsx`, `ToolCallCard.tsx`, `lib/openExternal.ts`, `lib/defaults.ts`, settings Preserve reasoning switch, mock triggers (`/think`, `/tool`, `/fail`, `/slow`, seeded history with persisted artifacts), `--hljs-*` tokens, Onest font and motion tokens. Tests: `internal/conversation/domain` tool-call/artifact tests, `internal/conversation/app` artifacts/stream/settlement tests, SQLite artifact/migration v4→v5 tests, OpenAI reasoning streaming/replay tests, settings/UI/bootstrap `preserveThinking` tests, UI `ChatService` event/DTO tests; frontend has no component test runner (Vitest planned; the built-in `node:test` suite covers the pure store modules incl. `stores/replyEvent.ts`, not rendering).

See [ADR-0006](0006-app-tools.md), [ADR-0008](0008-voice-playback-and-event-spool.md), [ADR-0014](0014-llm-context-budget.md), [ADR-0020](0020-per-message-statistics.md), [domain-model.md](../architecture/domain-model.md), [ports.md](../architecture/ports.md), [persistence.md](../architecture/persistence.md), [engines.md](../architecture/engines.md), [overview.md](../architecture/overview.md), [project-structure.md](../architecture/project-structure.md), [frontend.md](../standards/frontend.md), [ui-ux.md](../design/ui-ux.md), [testing.md](../standards/testing.md), [libraries.md](../standards/libraries.md), [product-decisions.md](../product-decisions.md).
