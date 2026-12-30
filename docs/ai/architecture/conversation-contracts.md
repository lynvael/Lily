# Conversation contracts

Status: Current
Scope: conversation context public contracts for the single dialogue: LLM port, repository and
profile ports, dialogue bridge, turn and reply streaming API, assistant artifacts and reply
activity index, keyset history, context reader, tool loop and binding, prompt composition, chat
UI mapping. Decision: [ADR-0028](../decisions/0028-one-lily-one-history.md); MCP tools, trust and
instructions: [ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md); MCP runtime
placement: [ADR-0030](../decisions/0030-mcp-supporting-runtime.md).

## LLM port

Port signatures live in code.

- `ChatMessage`: `ToolCallID` on tool results, `Name` never serialized, `ToolCalls` on assistant
  tool-call messages, assistant-only `ReasoningContent` replayed as `reasoning_content`.
  `ChatRequest.Messages` excludes the system prompt and includes transient tool messages; empty
  `Tools` offers no tools; `TokenUsage` subsets 0 = not reported; `ReasoningDelta` carries a
  provider fragment (deltas may be empty); `FinishReason` only in the final chunk.
- `Recv()` yields chunks as they arrive (EOF after normal completion, the error after error or
  cancellation); `Close()` releases. `Stream` may emit one full-text chunk for non-streaming
  providers; one engine is built per turn, owned and closed by the calling turn after its last
  stream.
- Wire obligations (tool definitions, streamed tool calls, tool-role serialization,
  reasoning send and parse precedence, unsupported tools →
  `ErrUnsupportedCapability`/`ErrInvalidRequest`): [providers.md](providers.md),
  [engines.md](engines.md), [ADR-0006 app tools](../decisions/0006-app-tools.md).
- Extensions: context window reporting (0 = unknown; missing or <= 0 = no trimming, else history
  fits the window) ([ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)) and
  model name reporting (absent = empty snapshot).
- Usage entries (kind llm/tool, tool, outcome, duration, TTFT 0 = not measured, tokens, known
  flag) go through the usage recorder (nil no-op). They carry no conversation id or profile id:
  the adapter resolves the active LLM profile at record time
  ([ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md)).
- Sentinels (`errors.Is`): `ErrProviderUnavailable`, `ErrProviderUnauthorized`, `ErrRateLimited`,
  `ErrContextLengthExceeded`, `ErrInvalidRequest`, `ErrUnsupportedCapability`; adapters map
  provider errors ([ports.md](ports.md#shared-error-semantics)).

## Profile and repository ports

The dialogue repository persists the single dialogue and serves its read models: `BeginTurn`,
`AppendUserMessages`, `CheckpointReply`, `FinalizeReply`, `RecoverInterrupted`, `ReadHistory`,
`ContextGroups`, `ReadTail`, `LatestAssistantStats`. It returns `ErrStaleReply` for checkpoints or
finalizations of a non-active reply, `ErrGenerationInProgress` when a turn begin or user-message
append runs while a reply is active, and `ErrInvalidCursor` for malformed cursors. SQLite is the
only adapter
([persistence.md](persistence.md)); no conversation CRUD, list or exchange-move port exists.
The profile provider and reply preferences are declared here and implemented over settings
([settings-contracts.md](settings-contracts.md#preferences-consumed-by-other-contexts));
nil or missing reply preferences default to preserve thinking. Send commands carry an optional
pure `ComposeSystemPrompt func(basePrompt string) string`; Lily prepares it from a per-send
snapshot of enabled ordered instructions and the transient directive, and the directed `lily`
adapter in the composition root bridges Lily's generation port to the conversation send path. A missing instructions provider
composes as before; a snapshot read error fails the send before any message is written.
Conversation applies the function to a copy of the loaded profile under its admission lock; it
never imports Lily and never persists instructions or directives
([domain-model.md](domain-model.md#context-lily-core), [ADR-0024](../decisions/0024-one-lily-entity.md),
[ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md)).

### History page contract

`HistoryPageQuery{Cursor, Direction, Limit}` normalizes as: direction `older` (default when
empty) or `newer`; limit <= 0 uses default 50, above 200 clamps to 200; an unknown direction is
rejected. An empty cursor returns the newest page. Cursors are opaque: the SQLite adapter encodes
`{"v":1,"seq":<seq>}` as unpadded base64url JSON; malformed, re-encoded-different or non-positive
cursors return `ErrInvalidCursor`. Messages return chronological ascending inside the page;
`OlderCursor` is the oldest returned row's sequence when an older row exists, `NewerCursor` the
newest returned row when a newer row exists (both empty otherwise). Keyset selection by the
monotonic message sequence stays stable under concurrent appends and never loads full history.

### Context reader contract

`ContextQuery{PreserveThinking, BeforeSeq, Limit}` requests one bounded backward page of whole
completed context groups (default limit 16). Only completed user and assistant rows are read
(content, plus reasoning only when preserve thinking is true); artifacts, tool calls, activity
and stats are never read. A group is consecutive user messages plus the completed assistant
messages that follow them (a leading assistant-only group is its own unit); its oldest row's
sequence is the backward cursor; groups return newest first and a has-more flag reports older
groups. Trigger paths page through groups to the end, with no whole-history or aggregate load.
History is not memory; the reader has no memory policy or store.

## Dialogue port

Narrow consumer-owned port from voice toward the single dialogue with `SendMessages(ctx, texts,
directive) (replyID string, err error)`, `AppendUserMessages(ctx, texts) (messageIDs []string,
err error)` and `CancelReply(ctx, replyID) error`. `AppendUserMessages` inserts the texts in
order as completed user messages without a reply, generation or reply events, shares the turns
coordinator's admission (waiting for the previous reply stream to drain) and is rejected with
`ErrGenerationInProgress` while a reply is active. Voice receives reply events through the
shared `internal/turns` coordinator via a bootstrap-connected subscriber and settlement through
its reply handler; it imports no conversation package, and the directed dialogue adapter plus
turns coordinator are the only bridges. There is no conversation target, message or
conversation-id method, or move notification.

Dialogue event kinds (wire strings): `started`, `delta`, `reasoning`, `tool_call`, `done`,
`failed`, `cancelled`. Events carry kind, stable reply `MessageID`, user message IDs on started,
delta and reasoning text, a tool-call snapshot, final text on done, error on failed, changed
activity entries and rounds (upserted by stable ID or number), speech payload (signal, round,
first-round-had-text, final text, already-streamed), a voice-origin flag (true only for a turn
accepted by the voice service's own send) and an admission sequence (1-based order from the
turns coordinator; 0 when unprovided). Speech signals are `first_round` on started,
`tool_boundary` on the first tool-call event and `final` on successful completion. `SendMessages`
delegates through Lily to the conversation send path: texts become separate user messages in
order, then one streaming reply with the optional transient directive. `CancelReply` takes the
expected reply ID; stale, unknown or terminal IDs are no-ops.

Lily's interruption history port is a separate directed `lily` adapter under the composition
root over the SQL tail of the last 12 raw messages. Reply activity, reasoning and tool events reach voice for speech and
activity handling; the UI emits `reply.*` once from the shared reader for text and STT turns
alike.

## Public conversation API

Consumers call the conversation application service: UI sends and cancellation reach it through
the turns coordinator, while history and per-message statistics read it directly; the voice
dialogue port reaches the turns coordinator through the directed dialogue adapter.

Reply event kinds (wire strings): `started`, `delta`, `reasoning`, `tool_call`, `done`, `failed`,
`cancelled`; there is no `conversation_created`. Events carry kind, a stable reply `MessageID` on
every event (used by cancellation), user message IDs on started, delta and reasoning text, a
tool-call snapshot (running, then final), final text on done, error on failed, stats and
timestamps on terminal events (stats nil when none), changed activity entries and rounds, and
speech signalling (`first_round` on started, `tool_boundary` on the first tool call, `final` with
projected final text and an already-streamed flag on completion). `Recv()` returns EOF after the
terminal event; `Close()` requests cancellation without waiting for settlement.

Send commands carry text or texts and the optional prompt composer. The service takes the
dialogue repository, chat model factory, profile provider and a required tool executor; options
include logger, clock, usage recorder (nil = no ledger writes) and reply preferences (nil
preserves stored reasoning). It offers send, append user messages, history, latest assistant
stats, recent messages (SQL tail), cancel reply (only the matching active reply; stale, unknown
or terminal IDs are no-ops), shutdown and recovery. There is no conversation CRUD, list or move,
no cancel-generation,
no record-assistant-message and no tool wiring option; conversation imports no tools package.

App tools: ports declare a tool executor (`Definitions()`, `Execute(ctx, ToolCall)`) and a result
(content, error flag, side-effect events). Tool definitions may carry optional trusted semantic
metadata declared by the tool registration (never derived from provider arguments or results);
native tools use the `native` kind with the `Lily` group and a display label/icon, MCP tools use
the `mcp` kind with server group and display label. Definitions carry an opaque `Binding` naming
the concrete offered tool instance; `Name` remains the stable tool ID, unique and provider-safe
across native, custom and MCP tools; bootstrap reserves native tool names when naming MCP tools.
The directed `mcptools` adapter under the composition root is the MCP source adapter for
`internal/toolpool` (source id `mcp`): it maps MCP runtime definitions and results into the
standalone tools contract and supplies semantic metadata; the directed `toolsexecutor` bridge
adapts the tool pool registry to conversation's tool-executor port; conversation stores metadata
on the action entry. The executor is a required service dependency bridged over the composition
root's tool pool (`toolpool.New`): local native tools plus peer sources behind access-gated
opaque bindings. The `internal/tools` package is core primitives, a static registry and
`Execute` only and contains no built-in tools; `internal/toolpool` owns the access snapshot
contract, source contract, registry, binding envelope, `ErrNotAvailable` and dispatch recheck and
imports only the standard library and `internal/tools`; `internal/nativetools` implements the
built-in set over the tools contract and is imported only by bootstrap wiring
([ADR-0035](../decisions/0035-native-desktop-tools.md),
[ADR-0036](../decisions/0036-neutral-global-tool-access.md),
[ADR-0037](../decisions/0037-toolpool-package.md)). Definitions go to the model each turn;
execution is bounded to at most 4 tool rounds per user message. The tools package owns lookup,
JSON-object argument validation and error-result encoding; conversation filters terminal tool
events, saves tool-call artifacts and metering steps and handles cancellation. No app tool has a
conversation creation side effect or can create or move anything.

**Built-in native tools.** Bootstrap registers six built-in tools that run with the user's
rights without elevation and have no per-tool permissions or switches; the neutral
settings-owned default-on global tool switch gates them together with MCP tools, and they need
no trust confirmation
([ADR-0035](../decisions/0035-native-desktop-tools.md)). Each tool decodes a JSON object argument
(unknown fields rejected; arguments limited to 128 KiB) and returns JSON content, with an error
payload on failure:

- `datetime` reports local and UTC RFC 3339 time, time zone, weekday and Unix timestamp.
- `read_file` reads a UTF-8 text file under `<configDir>/workspace` (path at most 512 bytes);
  secret-like names are excluded, non-regular files and symlinks are rejected, and content is
  bounded to 64 KiB with a `truncated` flag. `list_directory` lists one workspace directory
  without recursion, excludes secret-like entries and returns at most 200 entries (scanning at
  most 1000) with a `truncated` flag.
- Workspace paths reject absolute paths, drive or volume prefixes, `..` traversal, colons
  (alternate data streams) and control characters, then resolve through `os.Root` containment
  under `<configDir>/workspace`. When the workspace is unavailable both file tools return
  `workspace is unavailable` and never fall back to another directory.
- `open_application` accepts only the fixed trusted IDs `notepad`, `calculator`, `explorer`,
  `paint` and `settings`; Lily chooses the launch target and the model supplies no executable
  path, command or arguments.
- `clipboard` reads or writes plain text on the Windows system clipboard only when invoked; it
  does not monitor clipboard changes. Reads are bounded to 64 KiB with a `truncated` flag and
  writes to 16 KiB; on non-Windows platforms the tool is unavailable.
- `system_info` returns only OS, architecture, CPU count, OS version and total memory.

Tool access and binding revocation follow the tool-pool rules below. Tool arguments and
results, including clipboard text and workspace content, can be sent to the model provider and
persist in local conversation history
([ADR-0035](../decisions/0035-native-desktop-tools.md)).

## SendMessages use case

Sending validates texts (`ErrEmptyMessage` for empty batch or blank text), resolves the active
profile and builds the chat model before writing; missing/empty profile or build failure returns
an error with no persistence. Under the admission lock a send is rejected while another reply is
active (`ErrGenerationInProgress`) — no queue in this step; a future single-dialogue queue is
deferred without a timeline. The service builds a validated turn with fresh user message IDs and
a fresh pending reply ID and atomically inserts the completed user messages and pending reply
before returning the stream. Validation, model-build or begin-turn failure writes nothing.
Single-message send is the one-text form.

## AppendUserMessages use case

`AppendUserMessages` validates a non-empty batch of non-blank texts, resolves no profile or model
and emits no reply events. Under the admission lock it rejects while a reply is active
(`ErrGenerationInProgress`) and writes all messages in input order with fresh IDs in one
transaction, or writes nothing on validation, active-reply or storage failure. It backs the
barge-in `silence` outcome after the old reply drains; stored rows are ordinary completed user
messages in history and future context ([barge-in.md](barge-in.md#outcomes)).

Generation starts streaming and emits started (user message IDs and first-round speech signal),
then prepares by reading active profile preferences and planning the request budget through the
context reader before any model call (budget failure finalizes the reply failed with nil stats).
Text deltas become reply deltas; non-empty reasoning deltas become reasoning events. Each round
opens a technical activity round; reasoning and text deltas append or coalesce range entries and
emit activity updates. Accepted reasoning after clipping is emitted immediately (provider replay
keeps the full stream). Text deltas checkpoint only the active reply (content, reasoning, tool
calls, activity; no history rewrite, no stats write). Model and tool steps are measured
(duration, TTFT, usage, finish reason, failed).

At the terminal transition the service builds one reply-stats snapshot (model from the model
reporter, LLM profile id, captured context window, ordered steps; nil when the budget fails
before any model call or on restart recovery), validates the terminal reply with stats and
finalizes atomically (terminal message row, child artifacts, message stats). Usage entries are
then recorded once per terminal path, detached with a 2 s context (best-effort: errors log
`usage: record reply` and never fail the reply). Terminal events carry the same stats pointer.
There is no assistant-message insertion API: a retort is an ordinary generated reply, and
user-message-only append (`AppendUserMessages`) never creates an assistant reply.

## Stream emission and terminal claim

- While the stream is open and its context is not cancelled, emission blocks when the queue
  (buffer 8) is full (backpressure) and preserves event order.
- Queued events are never evicted. After `Close()` or context cancellation emission never blocks;
  ordinary events append only while the queue is below the buffer, and once one ordinary event is
  dropped later ordinary events are rejected (drop latch). Critical events (final tool-call
  snapshots and terminal events) always append FIFO, even above the buffer.
- `Close()` records the cancellation request before cancelling the context and releasing blocked
  senders; `Recv()` drains the queue and returns EOF.
- One synchronized terminal claim arbitrates completion, failure and cancellation: the winner
  writes the single terminal persisted state and emits the single terminal event; a loser does
  nothing; a post-decision cancel is a no-op. Draining releases the service for the next send;
  the turns coordinator drains to the terminal event or EOF before the next turn's started
  barrier.

## Reply lifecycle and tool loop

On a tool-call finish reason the loop accumulates streamed tool calls by index, executes through
the injected executor (unknown tool, invalid arguments or tool error → error result to the
model), appends the transient assistant tool-call message and tool-result messages and calls the
model stream again (at most 4 rounds; exceeding → failed reply).

- Tool-call record IDs are unique across the reply: provider IDs of the round are reserved before
  synthesis; a missing provider ID is synthesized as `tc_<position>` (1-based, skipping used IDs)
  on the wire and as the record ID; a colliding provider ID stays on the wire while the record
  is deduplicated (`<id>_2`, …).
- Per call: start (optionally with metadata) and checkpoint running (a checkpoint failure
  finalizes cancelled if the context is cancelled, else failed) and emit the running snapshot;
  execute; emit side-effect events; finish and checkpoint completed or failed (execution failure
  or error result) with result, error flag and duration, emitting the final snapshot; a mutation
  failure moves the reply to failed. Tool-emitted terminal reply events are filtered and warned;
  there is no conversation-creation event or exchange move. A tool-call boundary closes the
  technical round; the first tool-call event carries the speech tool-boundary signal with the
  first-round-had-text flag.
- At most one final tool snapshot is pending. On a failed or cancelled reply, final snapshots for
  still-running calls are emitted as critical tool-call events before the failed/cancelled event;
  locally finalized snapshots are used when save and reconcile fail. Successful tool result
  events are emitted on the active stream; terminal kinds are filtered and warned.
- **Offered bindings and dispatch revocation.** Preparing a reply snapshots the offered
  definitions and each opaque binding from the tool pool. A peer source supplies only
  its source id, definitions and local-binding lookup; it never sees the access snapshot or other
  sources. Discovery is local-first, then sources in registration order; the first owner of a name
  wins, and empty, duplicate or reserved local source ids are ignored. Each binding encodes
  the access generation, source id and local binding; unbound lookup never resolves, and lookup
  and execution re-resolve against the current committed access snapshot and source/local binding
  immediately before dispatch. Missing,
  disabled, stale-generation, changed-source or revoked bindings return `toolpool.ErrNotAvailable`
  and an error tool result (`unknown tool` or `not available`) without calling the source. The neutral settings-owned
  global tool switch gates all offered tools (native, custom and MCP) and invalidates bindings;
  switching it off revokes calls and switching it back on creates a new generation that does not
  revive old calls. Per-server/per-tool MCP switches, config reload, trust changes and reconnect
  create new MCP bindings or remove them; the MCP runtime revalidates authorization and the
  connection instance before the call. Native tools have no per-tool switch or permission.

Text in a tool-call round stays visible in the same assistant message: deltas become reply deltas
and are checkpointed; the round's text and reasoning also travel in the transient assistant
tool-call message alongside tool calls (round reasoning always goes back); the message completes
once with all streamed text. Only that message and follow-up tool-result messages are transient
(not persisted; recorded artifacts are). Tool-call fragments without a tool-call finish, or a
tool-call finish with no calls, moves the reply to failed instead of silently dropping calls.

The send's prompt composer carries the ordered enabled instruction snapshot and the transient
directive; conversation applies it to the active system prompt for that turn only and never
stores instructions or directives
([domain-model.md](domain-model.md#context-lily-core),
[ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md)). Cancelling a reply cancels the active
generation by stable reply ID and still delivers the terminal event. Shutdown stops new
operations, cancels the active generation and waits for in-flight work. Startup recovery runs
once after migrations: pending and streaming assistant replies become failed with reason
`"interrupted by restart"`, keeping their accepted user batch and stable reply ID; recovery is
transactional and failure is fatal to startup.

## Terminal settlement

A terminal state, its canonical artifacts and stats are persisted under a non-cancellable
context; finalization updates only the named active reply and fails with `ErrStaleReply` if it
is missing or terminal. If the terminal save fails, the service logs a warning and makes **one**
detached retry with the same terminal snapshot. A failed completion retries as a failure (nil
stats) and emits failed with the save error; on retry success the reply is persisted failed and
the next turn is accepted without restart. Failed and cancelled replies retry the same way; the
cancelled event is emitted only when the cancel is persisted, else failed; in-memory terminal
errors take the same path. Usage entries are recorded once per terminal path regardless
of persistence outcome. If the retry also fails, the terminal event is still emitted with a
warning; the reply stays pending or streaming until startup recovery marks it failed
`"interrupted by restart"`.

## Assistant artifacts and reasoning replay

Domain states and restore validation are in [domain-model.md](domain-model.md#context-conversation-core).
Artifacts are assistant-only (reasoning and ordered tool-call records), immutable once terminal,
with no domain events. Storage caps in bytes, clipped at a rune boundary: reasoning 128 KiB
(`128<<10`), tool arguments 16 KiB and tool results 16 KiB; clipping latches (later reasoning
deltas ignored, no error) and truncation is sticky. Tool arguments and results, including native
clipboard text and workspace content, are persisted on the assistant message up to these caps; a
larger native result is sent to the model in full as a transient tool message but clipped for
storage with `Truncated` set. Only the accepted reasoning fragment is
emitted live; provider replay keeps the full stream.
[ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md).

Replay reads only completed user and assistant text (plus stored reasoning when preserve thinking
is true) in whole groups; tool-call records and activity metadata are never replayed. Preserve
thinking is read once per reply through reply preferences with a 2 s bounded context (next-reply
effect; nil provider or read error warns and falls back to true). The reply's own tool loop
always returns the round's reasoning with its tool-call message. The history budget counts
content, reasoning content and tool-call names and arguments plus 4-token message overhead, so
replayed reasoning counts against the window
([ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md); algorithm —
[Chat-history context budget](#chat-history-context-budget)).

**Reply activity index.** Assistant messages may carry a versioned ordered presentation index
(version, entries, rounds) alongside canonical payload fields; it never duplicates arguments,
results, reasoning or text and is never sent to providers or counted in token estimation. Entries
have a stable ID, kind (`reasoning`, `commentary`, `final`, `action`, `generic`), observed round
and placement (`round`, `tool_boundary`, `unknown`), optional range, observed timing (absent =
unknown) and optional trusted metadata (open-vocabulary kind/label/icon/group from tool
registration only). Text and reasoning entries reference canonical payloads by UTF-8 byte offsets
(non-empty, aligned); action entries reference a tool-call record ID and have no range. Rounds
are 1-based contiguous in version 1 with 1-based entry order; boundary is `open`, `tool_calls`,
`completed`, `failed`, `cancelled` or `unknown`; only the last round may be open and never on a
terminal message. Text is classified by round without heuristics: deltas record commentary,
completion promotes the last round's commentary to final, and failed or cancelled replies have
no final entry. Legacy messages have nil activity; final, commentary and kind projections return
canonical text and are empty for legacy messages or no match. Unknown future versions restore as
one generic fallback entry (unknown entry kinds are rejected as corrupt); a save keeps the
version number but rewrites entries as that fallback (not lossless). Invalid stored rows, ranges,
rounds, references, timing, positions or activity on non-assistant messages are rejected
(`ErrInvalidReplyActivity`, `ErrInvalidMessageArtifacts`, `sqlite.ErrCorruptData`). The index is
checkpointed and finalized with the active reply and returned by history reads.

The active model profile comes through the profile provider; the directed `enginefactory`
factory resolves it from the catalog on every build before building the engine and opening a
stream. The
reply stream owns the instance and closes chat stream and model on terminal event, error or
close. Profile edits apply to the next turn; the old engine closes when its last stream ends or
is cancelled. Transcription and synthesis factories share this per-build rule; the decision model
factory belongs to Lily's interruption policy.

## Chat-history context budget

A chat model that does not report a context window or reports <= 0 is not trimmed and sends
history unchanged. With a positive window, conversation plans every request before the tool-round
loop using context groups pages
([ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)):

- Token estimate without a tokenizer: `ceil(runes / 2)` (empty text = 0); request overhead 128
  tokens and per-message overhead 4 tokens. Output reserve:
  `min(params.MaxTokens, max(1, window / 4))`; the effective request `max_tokens` is clamped to
  that reserve.
- Estimated against the window: the full effective system prompt (base system prompt, enabled
  ordered instructions and the transient directive composed for the turn), every offered tool
  definition (name, description, JSON-schema parameters, including native and MCP tools), the
  current input and the candidate history; each history message costs its content and reasoning
  estimates plus 4 tokens (stored history groups carry no tool-call records); transient tool
  messages additionally count tool-call name and argument estimates.
- `available = window − outputReserve − 128 − estimate(effective system prompt, tools)`.
  If available <= 0, the request fails with `ErrContextBudgetExhausted` before any model call
  (the reply is finalized failed). Tools are never dropped to make room
  ([ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md)).
- History units are whole completed groups (consecutive user messages plus the assistant messages
  that follow, a leading assistant-only group its own oldest unit). Whole groups are taken newest
  to oldest while they fit; the first older group that does not fit stops selection (no
  skipping). The newest group must fit alone or the request fails with
  `ErrContextBudgetExhausted`. The current turn's transient tool-call and tool-result tail is
  never trimmed, and each tool round re-checks `history + transient <= available`
  (`ErrContextBudgetExhausted` on overflow). Built-in results are bounded per tool, but a large
  result (for example a 64 KiB `read_file` or clipboard read) can still exceed a small window
  and fail the reply with `ErrContextBudgetExhausted` after the tool call.
- Trimming only selects what the request sends; stored history is never modified, and a provider
  that counts differently still maps to `ErrContextLengthExceeded`.

## Chat UI contract

The chat backend contract is send message, get history, cancel reply and latest assistant stats;
bootstrap maps sends and cancellation to the `internal/turns` coordinator and reads history and
latest assistant stats directly from conversation. Sending returns the assistant reply ID;
progress arrives as events `reply.started {messageId}`, `reply.delta {messageId, delta}`,
`reply.reasoning {messageId, delta}`, `reply.tool {messageId, call}`, `reply.activity {messageId,
entries?, rounds?}`, `reply.done {messageId, text, stats?}`, `reply.failed {messageId, error,
stats?}` and `reply.cancelled {messageId, stats?}`. No payload carries a conversation id and
there is no conversation-created event. Any reply event carrying activity changes also emits
`reply.activity` (only changed entries and rounds, upserted by ID or number; empty updates are
not emitted).

History reads return messages chronological inside the page, both cursors, and context
occupancy from the latest assistant message with stats (used tokens = last step prompt plus
completion, window tokens 0 = unknown). System messages are filtered by the UI; opaque cursors
pass back unchanged. A message carries stats, reasoning (omitted when empty), tool calls (always
an array) and optional activity (version, entries, rounds referencing canonical payloads; absent
on legacy rows). Optional message costs read ledger costs per page message id into cost micros
and breakdown (failure warns, cost unset). Cancel reply validates the message ID and calls the
backend; stale or finished IDs are no-ops. There is no conversation get, rename, delete or move
binding.

## Compatibility and invariants

- Preserve thinking (default true) controls reasoning replay; history never replays reasoning
  for non-assistant roles. `ChatMessage.Name` is never serialized; tool-role messages serialize
  only role, tool-call id and content.
- `reasoning_details` and signed thinking blocks are not preserved; transient tool messages are
  never persisted while recorded artifacts are. Messages may have nil stats, empty reasoning, nil
  tool calls and no activity index; getters return copies.
- Activity entries are presentation metadata: never replayed, never counted in the token
  estimate. Unknown future activity versions use a generic fallback entry and are not preserved
  losslessly on rewrite; invalid stored rows or kinds fail restore as corrupt data. After a
  terminal save failure, live UI state may differ from the restored snapshot; persisted
  reconciliation wins.
- The database is fresh (`lily-dialogue.db`); there is no migration or transfer from the legacy
  `lily.db`, which is never opened or modified
  ([persistence.md](persistence.md#compatibility-and-legacy-guard)).
- A terminal claim emits exactly one terminal event; cancellation never skips settlement.

## Verification and pending gates

- Adapter contract tests against local HTTP test servers cover port obligations
  ([testing.md](../standards/testing.md)); the real-provider suite is manual only
  ([ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)).
- Automated tests cover turn begin, user-message-only append validation/atomicity and
  active-reply rejection, validation no-write, active-reply checkpoints, terminal
  settlement, single active reply and no queue, cancel, history pages, context budget (including
  tool refusal without dropping), tool loop, offered bindings and pre-dispatch revocation,
  instruction prompt composition, artifacts and activity, speech signals, domain invariants,
  dialogue persistence, UI activity mapping, turns coordination, native tool bounds and
  workspace containment, and the tool pool access gate, source/name rules, opaque bindings and
  dispatch revocation.
- Real providers, audio hardware, real Windows clipboard/application launch/system probe
  behavior, the native desktop shell and a live or user database are not
  verified; manual real-provider checks remain pending. Rendering is owned by
  [design/chat.md](../design/chat.md).

## References

- [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0025 standalone tools package and executor port](../decisions/0025-standalone-tools.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0029 MCP tools and system instructions](../decisions/0029-mcp-tools-and-system-instructions.md),
  [ADR-0030 MCP supporting runtime](../decisions/0030-mcp-supporting-runtime.md),
  [ADR-0031 strict composition root](../decisions/0031-hybrid-composition-boundaries.md),
  [ADR-0034 silence as a barge-in outcome](../decisions/0034-silence-barge-in-outcome.md),
  [ADR-0035 native desktop tools](../decisions/0035-native-desktop-tools.md),
  [ADR-0036 neutral global tool access](../decisions/0036-neutral-global-tool-access.md),
  [ADR-0037 tool pool package](../decisions/0037-toolpool-package.md)
- [settings-contracts.md](settings-contracts.md), [statistics.md](statistics.md),
  [persistence.md](persistence.md), [ports.md](ports.md), [domain-model.md](domain-model.md)
