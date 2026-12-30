# Conversation contracts

Status: Current
Scope: conversation context public contracts for the single dialogue: LLM port, repository and
profile ports, dialogue bridge, turn/reply streaming API, assistant artifacts and reply activity
index, keyset history, separate context reader, tool loop and chat UI mapping. Decisions:
[ADR-0028](../decisions/0028-one-lily-one-history.md).

## LLM port

`conversation/ports` declares `ChatModel`, `ChatStream`, `ChatModelFactory`; signatures live in
code.

- `ChatMessage`: `ToolCallID` for `RoleTool` results, never-serialized `Name`, `ToolCalls` on an
  assistant tool-call message, assistant-only `ReasoningContent` replayed as `reasoning_content`
  on history replay. `ChatRequest.Messages` excludes system and includes transient tool messages;
  empty `Tools` = no tools offered; `TokenUsage` subsets are 0 = not reported;
  `ChatChunk.ReasoningDelta` carries a provider reasoning fragment; deltas may be empty;
  `FinishReason` only in the final chunk.
- `Recv()` yields chunks as they arrive (`io.EOF` after normal completion, the error after
  error/cancellation); `Close()` releases. `Stream(ctx, req)` may emit one full-text chunk for
  non-streaming providers; `Close()` releases engine resources; one engine is built per turn and
  owned and closed by the calling turn after its last stream.
- Adapter wire obligations (tool definitions in `tools`, streamed `delta.tool_calls`, `RoleTool`
  serialization, `reasoning_content` send/parse precedence, unsupported tools →
  `ErrUnsupportedCapability`/`ErrInvalidRequest`): [providers.md](providers.md),
  [engines.md](engines.md), [ADR-0006 app tools](../decisions/0006-app-tools.md).
- Extensions `ContextWindowReporter.ContextWindowTokens() int` (0 = unknown; missing/`<= 0` = no
  trimming, else history fits the window,
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)) and
  `ModelReporter.ModelName() string` (`adapters/llm/openai.OpenAI`; absent = empty snapshot).
- `UsageEntry` (kind `llm`/`tool`, tool, outcome, duration, TTFT 0 = not measured, tokens,
  `TokensKnown`) via `UsageRecorder.RecordUsage(ctx, messageID, entries)` (nil no-op;
  `WithUsageRecorder`); no conversation id and no profile id — the adapter resolves the active LLM
  profile at record time ([ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md)).
- Sentinels (`errors.Is`): `ErrProviderUnavailable`, `ErrProviderUnauthorized`, `ErrRateLimited`,
  `ErrContextLengthExceeded`, `ErrInvalidRequest`, `ErrUnsupportedCapability`; adapters map
  provider statuses/errors ([ports.md](ports.md#shared-error-semantics)).

## Profile and repository ports

`conversation/ports.DialogueRepository` persists the single dialogue and serves its read models:
`BeginTurn(ctx, domain.Turn) error`, `CheckpointReply(ctx, domain.Reply) error`,
`FinalizeReply(ctx, domain.Reply) error`, `RecoverInterrupted(ctx, now) error`, `ReadHistory`,
`ContextGroups`, `ReadTail`, `LatestAssistantStats` (sentinel `ErrStaleReply` for checkpoints or
finalizations of a non-active reply; `ErrInvalidCursor` for malformed cursors). SQLite is the
only adapter ([persistence.md](persistence.md)); no conversation CRUD, list or exchange-move port
exists. `ProfileProvider` and `ReplyPreferences` are declared here and implemented over
`settings/app`
([settings-contracts.md](settings-contracts.md#preferences-consumed-by-other-contexts));
nil/missing `ReplyPreferences` defaults to `true`. Send commands carry an optional
`ComposeSystemPrompt func(basePrompt string) string`; Lily's `SendMessages` prepares it from
`EffectiveSystemPrompt` and bootstrap bridges `lily/ports.Generation[ReplyStream]` to
`conversation/app.SendUserMessages`. Conversation applies the function to a copy of the loaded
profile under its admission lock; it never imports Lily
([domain-model.md](domain-model.md#context-lily-core), [ADR-0024](../decisions/0024-one-lily-entity.md)).

### History page contract

`HistoryPageQuery{Cursor, Direction, Limit}` is normalized by `NormalizeHistoryPageQuery`:
`Direction` is `older` (default when empty) or `newer`; `Limit <= 0` uses `DefaultHistoryLimit =
50`, limits above `MaxHistoryLimit = 200` clamp to 200; an unknown direction is rejected. An empty
cursor returns the newest page. Cursor strings are opaque to callers: the SQLite adapter encodes
`{"v":1,"seq":<seq>}` as unpadded base64url JSON; malformed, re-encoded-different or non-positive
cursors return `ErrInvalidCursor`. Messages are returned chronological ascending inside the page;
`OlderCursor` is the `seq` of the oldest returned row when an older row exists, `NewerCursor` is
the newest returned row when a newer row exists (both empty otherwise). Keyset selection by the
monotonic `messages.seq` stays stable under concurrent appends and never loads the full history.

### Context reader contract

`ContextQuery{PreserveThinking, BeforeSeq, Limit}` requests one bounded backward page of whole
completed context groups (`DefaultContextGroupLimit = 16`). Only completed `user` and `assistant`
rows are read (`content` plus `reasoning` only when `PreserveThinking` is true); artifacts, tool
calls, activity and stats are never read. A group is consecutive user messages plus the completed
assistant messages that follow them (a leading assistant-only group is its own unit); `Seq` is
the oldest row in the group and serves as the backward cursor; groups are returned newest first
and `HasMore` reports older groups. Trigger paths page through groups until end, with no whole
history/aggregate load. History is not memory; the reader has no memory policy or store.

## Dialogue port

Narrow consumer-owned port from `voice/app` toward the single dialogue: `voice/ports.Dialogue`
with `SendMessages(ctx, texts, directive) (replyID string, err error)` and
`CancelReply(ctx, replyID) error`; `voice/app` receives reply events through the shared bootstrap
coordinator via `ReplyHandler.HandleReplyEvent` and settlement via `HandleReplySettled`.
`internal/voice/**` imports no `internal/conversation/**` packages, and
`internal/bootstrap/dialogue.go` plus the coordinator are the only adapters. There is no
conversation target, `Messages`/`ConversationID` method or move notification.

`DialogueEventKind` (wire string): `started`, `delta`, `reasoning`, `tool_call`, `done`, `failed`,
`cancelled`. `DialogueEvent` carries `Kind`, `MessageID` (stable reply ID), `UserMessageIDs`
(`started`), `Delta`, `Reasoning`, `ToolCall` (snapshot), `Text` (`done`), `Err` (`failed`),
`ActivityEntries`/`ActivityRounds` (changed entries/rounds, upsert by stable ID/number),
`Speech` (`DialogueSpeech{Signal, Round, FirstRoundHadText, FinalText, AlreadyStreamed}`),
`FromVoice` (true only for events of a turn accepted from the voice service's own
`SendMessages` request) and `AdmissionSeq` (1-based order assigned by the shared coordinator; 0
when no ordering is provided). Speech signals are `first_round` on started, `tool_boundary` on
the first tool-call event and `final` on successful completion. `SendMessages` delegates through
Lily to `conversation/app.SendUserMessages`: texts become separate user messages in order, then
one streaming reply with the optional transient directive. `CancelReply` takes the expected
reply ID; stale/unknown/terminal IDs are no-ops.

Lily's interruption `History` port is a separate bootstrap adapter over
`conversation/app.RecentMessages` (SQL tail of the last 12 raw messages). Reply activity,
reasoning and tool events reach voice for speech/activity handling but the UI emits `reply.*`
once from the shared reader for text and STT turns alike.

## Public conversation API

Consumers (voice dialogue adapter, UI through the shared coordinator) call `conversation/app`.

`ReplyEventKind` (wire string): `started`, `delta`, `reasoning`, `tool_call`, `done`, `failed`,
`cancelled`; there is no `conversation_created`. `ReplyEvent` carries `Kind`, `MessageID` (stable
reply ID on every event; the active reply ID used by cancellation), `UserMessageIDs` on started,
`Delta`, `Reasoning`, `ToolCall` (running snapshot, then final), `Text` on done, `Err` on
failed, `Stats` on terminal events (nil when none), `CreatedAt`/`UpdatedAt` on terminal events,
changed `ActivityEntries`/`ActivityRounds`, and `Speech` (`first_round` on started,
`tool_boundary` on the first tool call, `final` with projected final text and `AlreadyStreamed` on
successful completion). `Recv()` returns `io.EOF` after the terminal event; `Close()` requests
cancellation without waiting for settlement.

`SendMessageCommand{Text, ComposeSystemPrompt}` and `SendUserMessagesCommand{Texts,
ComposeSystemPrompt}`; `NewService(store, chat, profiles, tools, opts ...Option)` takes the
dialogue repository, `ChatModelFactory`, `ProfileProvider` and required
`ports.ToolExecutor[ReplyEvent]`; options include `WithLogger`, `WithClock`, `WithUsageRecorder`
(nil = no ledger writes), `WithReplyPreferences` (nil preserves stored reasoning). Methods:
`SendMessage`, `SendUserMessages`, `GetHistory(ctx, HistoryPageQuery)`, `LatestAssistantStats`,
`RecentMessages(ctx, limit)`, `CancelReply(ctx, replyID)` (only the matching active reply is
cancelled; stale, unknown or terminal IDs are safe no-ops), `Shutdown`, `RecoverInterrupted`.
There is no conversation create/list/get/rename/delete, no `CancelGeneration`, no
`RecordAssistantMessage` and no `WithTools` option; conversation imports no tools package.

App tools: `conversation/ports` declares `ToolExecutor[Event]` (`Definitions() []ToolDefinition`;
`Execute(ctx, ToolCall) ToolResult[Event]`) and `ToolResult[Event]{Content, IsError, Events}`.
`ToolDefinition.Metadata *domain.ActivityMetadata` is optional trusted semantic metadata declared
by the tool registration (never derived from provider arguments/results); bootstrap maps
`tools.Definition.Metadata` (`SemanticMetadata`) into it and `StartToolCallWithMetadata` stores it
on the action entry. `conversation/app.NewService` receives the executor as a required
dependency; bootstrap `toolExecutorAdapter` (`internal/bootstrap/tools.go`) bridges it over the
standalone `internal/tools` package (`tools.Tool`, `tools.Registry`, `tools.Execute`,
`tools.NewRegistry`); `newToolExecutor(nil)` builds an empty registry with no built-in tools.
Definitions go to the model each turn; execution is bounded to max 4 tool rounds per user
message. `internal/tools` owns lookup, JSON-object argument validation and error-result encoding;
conversation filters terminal tool events, saves tool-call artifacts and metering steps and
handles cancellation. A custom tool has no conversation creation side effect and cannot create or
move anything.

## SendMessages use case

`SendMessage` and `SendUserMessages` validate texts (`ErrEmptyMessage` for empty batch/blank
text), resolve the active profile and build the chat model **before** writing (missing/empty
profile or build failure returns an error, no persistence). Under the service admission lock they
reject a send while another reply is active (`ErrGenerationInProgress`) — there is no queue in
this step; a future single-dialogue queue is deferred without a timeline — then
build a validated `domain.Turn` with fresh user message IDs and a fresh pending reply ID and call
`BeginTurn`, which atomically inserts the completed user messages and the pending reply before
returning the stream. Validation, model build or `BeginTurn` failure writes nothing. `SendMessage`
is the single-text form.

Generation starts with `StartStreaming` and emits `ReplyStarted` (carrying `UserMessageIDs` and
the first-round speech signal), then `prepare` reads the active profile preferences and plans the
request budget through the context reader before any model call (a budget failure finalizes the
reply failed with nil stats). While the stream is read, `ChatChunk.TextDelta` becomes `ReplyDelta`
and non-empty `ChatChunk.ReasoningDelta` becomes `ReplyReasoning`. Each round opens a technical
activity round; reasoning and text deltas append or coalesce range entries and emit activity
updates. Accepted reasoning after clipping is emitted immediately (provider replay keeps the full
stream). Text deltas checkpoint only the active reply (`CheckpointReply`: content, reasoning, tool
calls, activity; no history rewrite and no stats write). Model and tool steps are measured
(duration, TTFT, usage, finish reason, failed).

At the terminal transition `conversation/app` builds one `domain.ReplyStats` (model from
`ModelReporter`, LLM profile id, captured context window, ordered steps; nil when budget fails
before any model call or on restart recovery), validates the terminal reply with stats, and
persists `FinalizeReply` atomically (terminal message row, child artifacts, `message_stats`).
Usage entries are then recorded once per terminal path through `RecordUsage` detached with a 2 s
context (best-effort: errors log `usage: record reply` but never fail the reply). Terminal events
carry the same `Stats` pointer. There is no completed-message insertion API: a retort is an
ordinary generated reply.

## Stream emission and terminal claim

- While the stream is open and its context is not cancelled, `emit` blocks when the queue (buffer
  8) is full (backpressure) and preserves event order.
- Queued events are never evicted. After `Close()` or context cancellation `emit` never blocks;
  ordinary events append only while the queue is below the buffer, and once one ordinary event is
  dropped later ordinary events are rejected (drop latch), so a reader that saw a delta prefix
  never sees a gap before the terminal event. Critical events (final tool-call snapshots and
  terminal events) always append FIFO, even above the buffer.
- `Close()` records the cancellation request before cancelling the context and releasing blocked
  senders; `Recv()` drains the queue and returns `io.EOF`.
- One synchronized terminal claim (`terminalClaim`) arbitrates completion, failure and
  cancellation: the winner writes the single terminal persisted state and emits the single
  terminal event; a loser does nothing; a post-decision cancel is a no-op. Draining releases the
  service for the next send; the shared coordinator drains to the terminal event/EOF before the
  next turn's started barrier.

## Reply lifecycle and tool loop

On `FinishToolCalls` the tool loop accumulates `ChatChunk.ToolCalls` by index, executes through
the injected `ports.ToolExecutor` (bootstrap adapter over standalone `internal/tools`; unknown
tool / invalid arguments / tool error → error tool result returned to the model), appends the
transient assistant tool-call message and tool-result messages, and calls `ChatModel.Stream`
again (max 4 rounds; exceeding → `ReplyFailed`).

- Tool-call record IDs are unique across the reply (`normalizeRoundToolCalls`): provider IDs of the
  round are reserved before synthesis; a missing provider ID is synthesized as `tc_<position>`
  (1-based, skipping used IDs) on the wire and as the record ID; a colliding provider ID stays on
  the wire while the record is deduplicated (`<id>_2`, …).
- Per call: `StartToolCallWithMetadata` (or `StartToolCall` without metadata) checkpoints
  `running` (checkpoint failure finalizes the reply as cancelled when the context is cancelled,
  else failed) and emits the running snapshot; execution; side-effect events; `FinishToolCall`
  checkpoints `completed` or `failed` (execution failure / error tool result) with result,
  `IsError`, duration and emits the final snapshot; a mutation failure moves the reply to
  `ReplyFailed`. There is no conversation-creation event or exchange move; any tool-emitted
  terminal reply event is filtered and warned. A tool-call boundary closes the technical round
  (`ActivityBoundaryToolCalls`) and the first tool-call event carries the speech `tool_boundary`
  signal with `FirstRoundHadText`.
- `pendingFinals` tracks tool-call indices whose final snapshot is not emitted (at most one in
  flight). On a failed/cancelled reply, final snapshots for still-`running` calls are emitted as
  critical `ReplyToolCall` events before `ReplyFailed`/`ReplyCancelled`; locally finalized
  snapshots are used when save + reconcile fail. Successful `ToolResult.Events` are emitted on the
  active stream; terminal kinds are filtered and warned.

Text streamed in a tool-call round stays visible in the same assistant message: deltas become
`ReplyDelta` and are checkpointed; the round's text and reasoning also travel in the transient
assistant tool-call message's `Content`/`ReasoningContent` alongside `ToolCalls` (round reasoning
always goes back); the message completes once with all streamed text (`ReplyDone` carries it).
Only that message and follow-up tool-result messages are transient (not persisted; recorded
artifacts are). A stream with tool-call fragments but no `FinishToolCalls`, or `FinishToolCalls`
with no calls, moves the reply to `ReplyFailed` instead of silently dropping the calls.

The turn `Directive` becomes `ComposeSystemPrompt` through Lily `SendMessages`; conversation
applies it to the active `SystemPrompt` for that turn only and never stores it
([domain-model.md](domain-model.md#context-lily-core)). `CancelReply` cancels the active
generation by stable reply ID (terminal event still delivered). `Shutdown` stops new operations,
cancels the active generation and waits for in-flight work. `RecoverInterrupted` runs once after
migrations: `pending`/`streaming` assistant replies become `failed` with reason
`"interrupted by restart"`, keeping their accepted user batch and stable reply ID; recovery is
transactional and the failure is fatal to startup.

## Terminal settlement

A terminal state and its canonical artifacts and `ReplyStats` are persisted by `FinalizeReply`
under `context.WithoutCancel(stream.ctx)`; `FinalizeReply` updates only the named active reply and
fails with `ErrStaleReply` if it is missing or terminal. If the terminal save fails, the service
logs a warning and makes **one** detached retry (`context.Background()`) with the same terminal
snapshot. A failed completion retries as a failure (`Fail`, nil stats) and emits `ReplyFailed`
with the save error; on retry success the reply is persisted failed and the service accepts the
next turn without restart. Failed/cancelled replies retry the same way; `ReplyCancelled` is
emitted only when the cancel is persisted, else `ReplyFailed`; in-memory terminal errors take the
same path. Usage entries are recorded once per terminal path regardless of persistence outcome.
If the retry also fails, the terminal event is still emitted with a warning; the reply stays
`pending`/`streaming` until startup recovery marks it failed `"interrupted by restart"`.
Save-failure tests: `internal/conversation/app/service_test.go` and `finalize` paths.

## Assistant artifacts and reasoning replay

Domain states and restore validation are in [domain-model.md](domain-model.md). Artifacts are
assistant-only (`reasoning`, ordered `[]ToolCallRecord`), immutable once terminal, no domain
events. Storage caps in bytes, clipped at a rune boundary: `MaxReasoningBytes = 128 KiB`
(`128<<10`), `MaxToolArgumentBytes = 16 KiB`, `MaxToolResultBytes = 16 KiB`; clipping latches
(later reasoning deltas ignored, no error) and `Truncated` is sticky. Only the accepted reasoning
fragment is emitted live; provider replay keeps the full stream.
[ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md).

The context reader supplies only completed user/assistant text (and stored reasoning when
`preserveThinking` is true) in whole groups; tool-call records and activity metadata are not
replayed. `Service.preserveThinking` reads the preference once per reply through
`ReplyPreferences` with a 2 s bounded context (next-reply effect; nil provider or read error warns
and falls back to `true`). The reply's own tool loop always sends the round's reasoning with its
tool-call message. The chat-history budget counts `Content`, `ReasoningContent` and tool call
names/arguments (plus 4-token overhead), so replayed reasoning counts against the window
([ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md); algorithm —
[Chat-history context budget](#chat-history-context-budget)).

**Reply activity index.** Assistant messages may also carry a versioned ordered presentation index
(`ActivityIndex`: `Version`, `Entries`, `Rounds`) alongside the canonical payload fields; it
never duplicates arguments, results, reasoning or text and is never sent to providers or counted
in the token estimate. Entries (`ActivityEntry`) carry a stable ID, kind (`reasoning`,
`commentary`, `final`, `action`, `generic`), observed round and placement (`round`,
`tool_boundary`, `unknown`), an optional range, observed timing (start/end/duration where absent
fields mean unknown) and optional trusted metadata (open vocabulary kind/label/icon/group from
tool registration only).
Text/reasoning entries reference canonical content/reasoning by UTF-8 byte offsets (non-empty,
UTF-8 aligned); action entries reference the `ToolCallRecord` ID and carry no range. Rounds
(`ActivityRound`) are 1-based contiguous numbers in version 1 with 1-based ordering of entries
within rounds; boundary is `open`, `tool_calls`, `completed`, `failed`, `cancelled` or `unknown`;
only the last round may be open and never on a terminal message. Ordinary text is classified by
round without text heuristics: deltas are recorded as commentary and `Complete` promotes the last
round's commentary to final; failed and cancelled replies have no final entry. Legacy rows and
messages without an index have `Activity() == nil`; `FinalText()`, `CommentaryText()` and
`ActivityText(kind)` project canonical text and return empty for legacy messages (or no matching
entries). Unknown future versions restore as a generic fallback entry (unknown entry kinds are
rejected as corrupt data); saving an unknown future version keeps its version number but
rewrites the entries as that fallback (not losslessly preserved). Invalid stored rows,
ranges/rounds/references/timing, out-of-sequence positions or activity on non-assistant messages
are rejected (`ErrInvalidReplyActivity`, `ErrInvalidMessageArtifacts`, `sqlite.ErrCorruptData`).
The index is checkpointed/finalized with the active reply and returned by history reads. Details:
[persistence.md](persistence.md), [domain-model.md](domain-model.md#context-conversation-core),
[ADR-0027 reply activity](../decisions/0027-reply-activity-and-provider-independent-tts.md).

The active `ModelProfile` comes through `ProfileProvider`; the composition root's
`ChatModelFactory` resolves it from the catalog (`settings/app.GetProfile`) on every `Build` before
building the engine and opening `Stream`. `ReplyStream` owns the instance: on a terminal event,
error or `Close` it closes `ChatStream` and calls `ChatModel.Close()`. A profile edit applies to
the next turn; the old engine closes when its last stream finishes or is cancelled. Same per-build
rule for `TranscriberFactory`/`SynthesizerFactory` (`ProfileID` from `ActiveAudioProfiles`); the
decision `DecisionModelFactory` belongs to Lily's interruption policy, not conversation.

## Chat-history context budget

A `ChatModel` that does not implement `ContextWindowReporter` or reports `<= 0` is not trimmed and
sends history unchanged. With `window > 0`, `conversation/app` plans every request before the
tool-round loop using `ContextGroups` pages ([ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)):

- Token estimate without a tokenizer: `ceil(runes / 2)` (empty text = 0); constants
  `requestOverheadTokens = 128`, `messageOverheadTokens = 4`. Output reserve:
  `min(params.MaxTokens, max(1, window / 4))`; the effective request `max_tokens` is clamped to
  that reserve.
- Estimated against the window: the full effective system prompt (base plus transient directive
  composed for the turn), tool definitions (name, description, JSON-schema parameters), the
  current input and the candidate history; each history message costs its content and reasoning
  estimates plus 4 tokens (stored history groups carry no tool-call records); transient tool
  messages additionally count tool-call name/arguments estimates.
- `available = window − outputReserve − 128 − estimate(system prompt, retort directive, tools)`.
  `available <= 0` drops tools (warning `conversation: dropping tools to fit context window`) and
  re-checks; still `<= 0` fails with `ErrContextBudgetExhausted` before any model call (the reply
  is finalized failed).
- History units are whole completed groups (consecutive user messages plus the assistant messages
  that follow, leading assistant-only group its own oldest unit). Whole groups are taken newest →
  oldest while they fit; the first older group that does not fit stops selection (no skipping).
  The newest group must fit alone or the request fails with `ErrContextBudgetExhausted`. The
  current turn's transient tool-call/tool-result tail is never trimmed, and each tool round
  re-checks `history + transient <= available` (`ErrContextBudgetExhausted` on overflow).
- Trimming only selects what the request sends; stored history is never modified, and a provider
  that counts differently still maps to `ErrContextLengthExceeded`.

## Chat UI contract

`internal/ui.ChatBackend` is `SendMessage(ctx, text) (MessageID, error)`, `GetHistory(ctx,
HistoryPageQuery)`, `CancelReply(ctx, replyID)`, `LatestAssistantStats(ctx)`; bootstrap maps it to
the shared coordinator. `ChatService.SendMessage(text)` returns the assistant reply ID; progress
arrives as events `reply.started {messageId}`, `reply.delta {messageId, delta}`, `reply.reasoning
{messageId, delta}`, `reply.tool {messageId, call}`, `reply.activity {messageId, entries?,
rounds?}`, `reply.done {messageId, text, stats?}`, `reply.failed {messageId, error, stats?}` and
`reply.cancelled {messageId, stats?}` — no payload carries a conversation id and there is no
`conversation.created`. Any reply event carrying activity changes also emits `reply.activity`
(only changed entries/rounds, upserted by ID/number; empty updates are not emitted).

`GetHistory(cursor, direction, limit)` returns `HistoryPage{Messages []Message, OlderCursor,
NewerCursor, Context *ContextOccupancy}`: messages chronological inside the page, system messages
filtered by the UI, opaque cursors pass back unchanged; `Context` is occupancy from the latest
assistant message with stats (`usedTokens` = last step prompt+completion, `windowTokens` 0 =
unknown). `Message` carries `stats`, `reasoning` (omitted when empty), `toolCalls` (always an
array) and optional `activity` (`MessageActivity{version, entries, rounds}` referencing canonical
payloads; absent on legacy rows). `WithMessageCosts` reads ledger costs per page message id into
`costMicros` + `costBreakdown` (failure warns, cost unset). `CancelReply(replyID)` validates the
message ID and calls the backend; stale or finished IDs are no-ops. There is no
`GetConversation`, `RenameConversation`, `DeleteConversation` or move binding.

## Compatibility and invariants

- `preserveThinking` (default `true`) controls reasoning replay; history never replays reasoning
  for non-assistant roles. `ChatMessage.Name` is never serialized; `RoleTool` messages serialize
  only `role`, `tool_call_id`, `content`.
- `reasoning_details` and signed thinking blocks are not preserved; transient provider tool
  messages are never persisted while recorded artifacts are. Messages may have nil stats, empty
  reasoning / nil tool calls and no activity index; `Stats()`, `Reasoning()`, `ToolCalls()` and
  `Activity()` return copies.
- Activity entries are presentation metadata: never replayed, never counted in the token estimate.
  Unknown future activity versions use a generic fallback entry and are not preserved losslessly
  on rewrite; invalid stored rows or kinds fail restore as corrupt data. After a terminal save
  failure, live UI state may temporarily carry activity/text that differs from the restored
  snapshot; persisted reconciliation wins.
- The database is fresh (`lily-dialogue.db`, `000001_init.sql`); there is no migration or transfer
  from the legacy `lily.db`, which is never opened or modified
  ([persistence.md](persistence.md#compatibility-and-legacy-guard)).
- A terminal claim emits exactly one terminal event; cancellation never skips settlement.

## Verification and pending gates

- Adapter contract tests on `httptest` servers cover port obligations
  ([testing.md](../standards/testing.md)); the real-provider suite is manual only
  ([ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)).
- `internal/conversation/app` tests cover atomic turn begin, validation/model-build no-write,
  current-reply checkpoints, terminal settlement, single active/no-queue, stale/terminal cancel,
  history pages, context budget, tool loop, artifacts/activity and speech signals
  (`service_test.go`, `history_pages_test.go`, `budget_test.go`, `activity_budget_test.go`,
  `stream_events_test.go`, `speech_signals_test.go`, `finalize.go` paths). Domain tests:
  `turn_reply_test.go`, `message_test.go`, `activity_test.go`, `toolcalls_test.go`; persistence
  tests: `adapters/persistence/sqlite/dialogue_*_test.go` and `errors.go`; UI `activity_test.go`.
  Bootstrap coordinator/shared-reader tests: `turn_coordinator_test.go`,
  `turn_coordinator_voice_race_test.go`, `single_dialogue_sqlite_e2e_test.go`.
  Real providers (distinct-channel, channel-less and multi-round tool callers), audio hardware,
  the native desktop shell and a live/user database are not verified; manual real-provider checks
  remain pending. Rendering is owned by [design/chat.md](../design/chat.md).

## References

- [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0025 standalone tools package and executor port](../decisions/0025-standalone-tools.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
- [settings-contracts.md](settings-contracts.md), [statistics.md](statistics.md),
  [persistence.md](persistence.md), [ports.md](ports.md), [domain-model.md](domain-model.md)
