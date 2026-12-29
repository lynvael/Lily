# Conversation contracts

Status: Current
Scope: conversation context public contracts: LLM port, dialogue bridge, `conversation/app` reply
API and stream semantics, assistant reasoning/tool-call artifacts and reply activity index, chat
UI mapping.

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
  trimming, else history trims to the window,
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)) and
  `ModelReporter.ModelName() string` (`adapters/llm/openai.OpenAI`; absent = empty snapshot).
- `UsageEntry` (kind `llm`/`tool`, tool, outcome, duration, TTFT 0 = not measured, tokens,
  `TokensKnown`) via `UsageRecorder.RecordUsage(ctx, conversationID, messageID, entries)` (nil
  no-op; `WithUsageRecorder`); no profile id — the adapter resolves the active LLM profile at
  record time ([ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md)).
- Sentinels (`errors.Is`): `ErrProviderUnavailable`, `ErrProviderUnauthorized`, `ErrRateLimited`,
  `ErrContextLengthExceeded`, `ErrInvalidRequest`, `ErrUnsupportedCapability`; adapters map
  provider statuses/errors ([ports.md](ports.md#shared-error-semantics)).

## Profile and repository ports

`ConversationRepository` embeds `ExchangeMover` (`MoveExchange(ctx, move domain.ExchangeMove) error`;
`Get`, `Save`, `Delete`, `List`; sentinels `ErrNotFound`, `ErrExchangeConflict`; `List` sorted by
`UpdatedAt`) and is `adapters/persistence/sqlite` ([persistence.md](persistence.md)); no alternatives
planned; the service saves after every aggregate change and applies a validated exchange move through
`MoveExchange` ([ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md)).
`ProfileProvider` and `ReplyPreferences`
are declared here and implemented over `settings/app`
([settings-contracts.md](settings-contracts.md#preferences-consumed-by-other-contexts));
nil/missing `ReplyPreferences` defaults to `true`. Send commands carry an optional
`ComposeSystemPrompt func(basePrompt string) string`; Lily's `SendMessages` prepares it from
`EffectiveSystemPrompt` and bootstrap bridges `lily/ports.Generation[ReplyStream]` to
`conversation/app.SendUserMessages`. Conversation applies the function under its conversation
lock to a copy of the loaded profile; it never imports Lily
([domain-model.md](domain-model.md#context-lily-core), [ADR-0024](../decisions/0024-one-lily-entity.md)).

## Dialogue port

Narrow consumer-owned port from `voice/app` toward the conversation context: `voice/app` depends on
it only, `internal/voice/**` imports no `internal/conversation/**` packages, and
`internal/bootstrap/dialogue.go` is the only adapter. `SendMessages` delegates to the shared Lily
turn entry (`lily/app.Service.SendMessages` with the batch and optional turn directive), which
then calls `conversation/app.SendUserMessages` through the generation bridge; `Messages` reads
`conversation/app.GetConversation` directly for stored artifacts and existence checks.

`DialogueEventKind` (wire string): `DialogueStarted` (`started`), `DialogueDelta` (`delta`),
`DialogueReasoning` (`reasoning`), `DialogueToolCallEvent` (`tool_call`), `DialogueDone` (`done`),
`DialogueFailed` (`failed`), `DialogueCancelled` (`cancelled`),
`DialogueConversationCreated` (`conversation_created`). `DialogueEvent` carries `Kind`,
`MessageID` (stable reply ID), `UserMessageIDs` (`started` and `conversation_created`), `Delta`,
`Reasoning` (`reasoning`), `ToolCall` (`tool_call` snapshot), `Text` (`done`), `Err` (`failed`),
`ConversationID` (current owner: destination on the move event), `Title`,
`OriginConversationID`, `OriginDeleted` (move event only), `ActivityEntries`/`ActivityRounds`
(changed entries/rounds, upsert by stable ID/number) and `Speech` (`DialogueSpeech{Signal, Round,
FirstRoundHadText, FinalText, AlreadyStreamed}`). Speech signals are `first_round` on the started
event, `tool_boundary` on the first tool-call event and `final` on successful completion. There is
no second `DialogueStarted`; the move event carries no `messages` snapshot (voice reads stored
artifacts through `Messages`). `Recv()` returns `io.EOF` after the terminal event; `Close()`
requests cancellation. `SendMessages(ctx, conversationID, texts, directive)`; `Messages(ctx,
conversationID, limit)` returns the last `limit` messages chronologically (`limit <= 0` checks
existence only).

- Invalid/unknown conversation ID → `ErrDialogueNotFound` (`voice/ports` sentinel, `errors.Is`; the
  adapter wraps `ErrNotFound` and parse errors). `Messages(ctx, id, 0)` checks existence for
  microphone enable; voice reads stored artifacts through it. Lily's interruption `History` port is
  a separate bootstrap adapter over `conversation/app.GetConversation` that reads the last 12 raw
  messages.
- `SendMessages` calls `SendUserMessages`: `texts` become separate user messages in order, then
  one streaming reply with the optional transient `Directive`. `RecordAssistantMessage` was
  removed: a retort is an ordinary reply
  ([ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md)).
- `UserMessageIDs` on `DialogueStarted` aligns the batch's user message ids with the sent texts
  (`ReplyEvent.UserMessageIDs`) so `voice/app` binds deferred STT usage
  ([ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md)); on
  `DialogueConversationCreated` it lists the moved exchange user messages.
- `Close()` follows the non-blocking `ReplyStream.Close()` behavior below. The bridge maps
  `ReplyReasoning`/`ReplyToolCall` and `ReplyEvent.ActivityEntries`/`ActivityRounds`/`Speech` to
  the voice `DialogueEvent`; `voice/app` delivers live reasoning, tool snapshots and activity to
  the UI through a separate out-of-band `LiveReplySink` that bypasses the event buffer and spool
  ([voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery)). Stored
  artifacts remain readable through `Messages` for terminal reconciliation.

## Public conversation API

Consumers (the voice dialogue adapter, UI) call `conversation/app`; future channel integrations
would use Lily's shared `SendMessages` entry, not conversation directly. Domain and repositories
are not exposed outward.

`ReplyEventKind` (wire string): `ReplyStarted` (`started`), `ReplyDelta` (`delta`),
`ReplyReasoning` (`reasoning`), `ReplyToolCall` (`tool_call`), `ReplyDone` (`done`), `ReplyFailed`
(`failed`), `ReplyCancelled` (`cancelled`), `ReplyConversationCreated` (`conversation_created`).
`ReplyEvent` carries `Kind`, `MessageID` (stable reply ID on every event), `ConversationID`
(current owner on every event; destination on the move event; queued origin events keep their
emitted owner); `ReplyStarted` adds `UserMessageIDs` (aligned with sent texts), `ReplyReasoning`
`Reasoning`, `ReplyToolCall` `ToolCall` (running snapshot, then final), `ReplyDone` `Text`,
`ReplyFailed` `Err`, `ReplyConversationCreated` `Title`, `OriginConversationID`, `OriginDeleted`,
`UserMessageIDs` (moved exchange) and `Exchange` (committed exchange snapshot at the transfer
boundary; text path only); terminal events carry `Stats` (nil when none). Every event may also
carry `ActivityEntries`/`ActivityRounds` (only the entries/rounds changed since the previous
event, upserted by stable ID/number) and `Speech *SpeechEvent` (`first_round` with round 1 on
`ReplyStarted`, `tool_boundary` with `FirstRoundHadText` on the first tool-call event, `final`
with `FinalText` and `AlreadyStreamed` on `ReplyDone`). There is no new `ReplyEventKind`. `Recv()`
returns `io.EOF` after the terminal event; `Close()` requests cancellation without waiting for
settlement.

`SendMessageCommand{ConversationID, Text, ComposeSystemPrompt}` and `SendUserMessagesCommand`
(`Texts []string`, `ComposeSystemPrompt func(basePrompt string) string`); the composer is
optional, applied once under the conversation lock to the loaded profile copy after validation,
model build and message save, and never persisted (tests cover validation order and per-turn
isolation). `NewService(store, chat, profiles, tools, opts ...Option)` takes the repository,
`ChatModelFactory`, `ProfileProvider` and required `ports.ToolExecutor[ReplyEvent]`; options
include `WithLogger`, `WithClock`, `WithUsageRecorder` (nil = no ledger writes),
`WithReplyPreferences` (nil preserves stored reasoning). There is no `WithTools` option and
conversation imports no tools package. Methods: `CreateConversation`,
`SendMessage`, `SendUserMessages`, `RecordAssistantMessage`, `GetConversation`,
`ListConversations`, `RenameConversation` (under the conversation lock: loads the aggregate,
validates and trims the title via domain `Rename` — empty or over 200 runes is
`ErrInvalidTitle` — and saves; a missing conversation is `ports.ErrNotFound`),
`DeleteConversation`, `CancelGeneration`,
`CancelReply(ctx, conversationID, expectedReplyID)` (resolves the active generation by the stable
reply ID; `conversationID` must be the generation's current or original owner), `Shutdown`,
`RecoverInterruptedGenerations`.

App tools: `conversation/ports` declares `ToolExecutor[Event]`
(`Definitions() []ToolDefinition`; `Execute(ctx, ToolCall, ToolCreateConversationFunc)
ToolResult[Event]`), `ToolResult[Event]{Content, IsError, Events}` and
`ToolCreateConversationFunc`. `ToolDefinition.Metadata *domain.ActivityMetadata` is optional
trusted semantic metadata declared by the tool registration (never derived from provider
arguments/results); bootstrap maps `tools.Definition.Metadata` (`SemanticMetadata`) into it and
`StartToolCallWithMetadata` stores it on the action entry. The built-in `create_conversation`
declares kind `conversation`, label `Create conversation`, icon `message-square-plus` and group
`conversation`; values are an open vocabulary with generic fallback.
`conversation/app.NewService` receives the executor as a required
dependency; bootstrap `toolExecutorAdapter` (`internal/bootstrap/tools.go`) bridges it over the
standalone `internal/tools` package (`tools.Tool`, `tools.Registry`, `tools.Execute`,
`tools.NewDefaultRegistry` with built-in `create_conversation` plus custom overlay), constructed
once per service via `newToolExecutor`. Definitions go to the model each turn; execution is
bounded to max 4 tool rounds per user message. `internal/tools` owns lookup, JSON-object argument
validation and error-result encoding; conversation sanitizes emitted events (a tool-emitted
`ReplyConversationCreated` becomes the legacy `{ConversationID, Title}` form — only the
generation's committed move event carries move metadata), filters terminal tool events, saves
tool-call artifacts, meters steps, handles cancellation and keeps ADR-0023 exchange move
atomicity. Conversation retains the LLM loop. Only the built-in `create_conversation` receives
the generation's per-execution `ToolCreateConversationFunc`; custom tools (including a custom
tool shadowing that name) receive `Execute(ctx, call)` only and cannot trigger a transfer
([ADR-0025](../decisions/0025-standalone-tools.md)).

## SendMessages use case

`SendMessage` and `SendUserMessages` validate the active profile and build the chat model
**before** writing (missing/empty `ModelProfile` or build failure returns an error, no
persistence). `SendUserMessages` validates every text in `Texts` (empty batch or blank text →
`ErrEmptyMessage`, no mutation), appends each text as a separate `AppendUserMessage` in order,
begins the assistant reply placeholder (`pending` → `streaming`) and saves the aggregate **once**
in one transaction, then returns a `ReplyStream`; `SendMessage` is the single-text form.

While the stream is read, `ChatChunk.TextDelta` becomes `ReplyDelta` and non-empty
`ChatChunk.ReasoningDelta` becomes `ReplyReasoning`. Each round starts a technical activity
round (`StartAssistantRound`); reasoning and text deltas append or coalesce range entries
(reasoning kind, text commentary kind) and are emitted as activity updates on the same events.
`AppendAssistantReasoning` emits immediately only the fragment accepted after clipping (provider
replay keeps the full stream); reasoning saves with the next text delta or the terminal save.
Model and tool steps are measured (duration, TTFT, usage, finish reason, failed). At the terminal
transition the service builds one
`domain.ReplyStats` (model from `ModelReporter`, LLM profile id, captured context window, ordered
steps; `nil` when the budget fails before any model call or on restart recovery), persists it with
the reply's `[]ports.UsageEntry` to `message_stats` in the same transaction, then calls
`RecordUsage` detached with a 2 s context (best-effort: error logs `usage: record reply`).
Terminal events carry the same `Stats` pointer. `RecordAssistantMessage` (no `ChatModel`
generation or user message) validates non-empty text, respects the "≤1 active generation"
invariant (`ErrGenerationInProgress`) and records a completed assistant message; `voice/app` no
longer uses it — a retort is an ordinary generated reply.

## Stream emission and terminal claim

- While the stream is open and its context is not cancelled, `emit` blocks when the queue (buffer
  8) is full (backpressure) and preserves event order.
- Queued events are never evicted. After `Close()` or context cancellation `emit` never blocks;
  ordinary events append only while the queue is below the buffer, and once one ordinary event is
  dropped later ordinary events are rejected (drop latch), so a reader that saw a delta prefix
  never sees a gap before the terminal event. Critical events (final tool-call snapshots, the
  committed move event and terminal events) always append FIFO, even above the buffer.
- `Close()` records the cancellation request before cancelling the context and releasing blocked
  senders; `Recv()` drains the queue and returns `io.EOF`.
- One synchronized terminal claim (`terminalClaim`) arbitrates completion, failure and
  cancellation: the winner writes the single terminal persisted state and emits the single
  terminal event; a loser does nothing; a post-decision cancel is a no-op. Draining no longer
  releases the per-conversation lock; `voice/app` still drains to the terminal event/EOF to
  observe settlement before the next `SendMessages`.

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
- Per call: `StartToolCallWithMetadata` (or `StartToolCall` without metadata) saves `running`
  (save failure finalizes the reply as cancelled when the context is cancelled, else failed) and
  emits the running snapshot; execution; side-effect events (e.g. `conversation.created`);
  `FinishToolCall` saves `completed` or `failed` (execution failure / error tool result) with
  result, `IsError`, duration and emits the final snapshot; a mutation failure moves the reply to
  `ReplyFailed`. The `create_conversation` transfer commits its completed card in the move
  transaction instead (below). A tool-call boundary closes the technical round
  (`ActivityBoundaryToolCalls`) and the first tool-call event carries the speech
  `tool_boundary` signal with `FirstRoundHadText`.
- `pendingFinals` tracks tool-call indices whose final snapshot is not emitted (at most one in
  flight). On a failed/cancelled reply, final snapshots for still-`running` calls are emitted as
  critical `ReplyToolCall` events before `ReplyFailed`/`ReplyCancelled`; locally finalized
  snapshots are used when save + reconcile fail. Successful `ToolResult.Events` are emitted on the
  active stream; terminal kinds are filtered and warned.

Text streamed in a tool-call round stays visible in the same assistant message: deltas become
`ReplyDelta` and are saved; the round's text and reasoning also travel in the transient assistant
tool-call message's `Content`/`ReasoningContent` alongside `ToolCalls` (round reasoning always
goes back); the message completes once with all streamed text (`ReplyDone` carries it). Only that
message and follow-up tool-result messages are transient (not persisted; recorded artifacts are).
A stream with tool-call fragments but no `FinishToolCalls`, or `FinishToolCalls` with no calls,
moves the reply to `ReplyFailed` instead of silently dropping the calls.

`create_conversation` validates its arguments in `internal/tools` and asks the active generation
for a create-and-move operation through the built-in-only per-execution callback; a custom tool
(including a shadowing custom `create_conversation`) receives no callback and its event can never
authorize a transfer. The first valid call plans `PlanExchangeMove` (the ordered user message IDs followed by the
streaming assistant reply must be the exact exchange suffix of the origin; the destination is new)
and runs `MoveExchange`; on commit the run's aggregate and lock move to the destination, the same
generation is re-keyed in `s.gens` under `s.mu` (the reply ID never changes), the origin lock is
released, and the critical `ReplyConversationCreated` event carries the destination ID,
`OriginConversationID`, `OriginDeleted`, `Title`, `UserMessageIDs` and the text-path `Exchange`
snapshot. The completed `create_conversation` card is finalized on the destination candidate and
committed in the transfer transaction, then emitted after the move event; the model continues
the same stream, reply ID, meter and tool loop against the destination. There is no second
`ReplyStarted`; ordering is `ReplyStarted` (origin), origin reasoning/deltas/tool running, the move
event (destination), tool completed, then destination reasoning/deltas/terminal event. Repeated
valid calls in one reply return the first destination's id and title without another transfer or
event (each keeps its own card and metering step); failed attempts before a successful transfer
may be retried. Validation or confirmed rollback failures produce an error tool result in the
origin; an unreconciled commit failure stops the reply without saving either conversation
([ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md)).
The `voice/app` dialogue adapter consumes the move event to follow the destination
([voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery)). The turn
`Directive` is turned by Lily `SendMessages` into `ComposeSystemPrompt`, which conversation
applies to the active `SystemPrompt` under the lock for that turn only and never stores
([domain-model.md](domain-model.md#context-lily-core)). `CancelGeneration` cancels
the active generation owning the conversation (terminal event still delivered); `CancelReply`
does the same by the stable reply ID across a move; the UI driver chooses how to deliver
`ReplyEvent`. `DeleteConversation` cancels or waits only for a generation owning the requested
conversation; a delete racing a committed move follows the commit boundary, and deleting an
already auto-deleted origin is an idempotent success. `Shutdown` stops new operations, cancels
active generations and waits for in-flight work. `RecoverInterruptedGenerations` runs once after
migrations: `pending`/`streaming` assistant messages become `failed` with reason
`"interrupted by restart"`; list failure is fatal, individual/corrupt conversation errors are
logged and skipped; after a committed move recovery operates on the destination.

## Terminal settlement

Terminal settlement is persisted under `context.WithoutCancel(stream.ctx)`. If that `Save` fails,
the service logs a warning and makes **one** detached retry against a fresh persisted aggregate
(`store.Get` → same terminal transition → `Save`) while holding the per-conversation lock — one
attempt, not a time-bounded wait. A failed completion retries as a failure (`FailAssistantReply`,
`stats = nil`) and emits `ReplyFailed` with the save error; on retry success the reply is persisted
`failed` and usable again without restart. Failed/cancelled replies retry the same way;
`ReplyCancelled` is emitted only when the cancel is persisted, else `ReplyFailed`; in-memory
terminal errors take the same path. Usage entries are recorded once per terminal path regardless
of persistence outcome. If the retry also fails, the terminal event is still emitted with a
warning; the reply stays `pending`/`streaming` until startup recovery marks it `failed`
(`"interrupted by restart"`). Save-failure tests: `internal/conversation/app/service_test.go`.

## Assistant artifacts and reasoning replay

Domain states and restore validation are in [domain-model.md](domain-model.md). Artifacts are
assistant-only (`reasoning`, ordered `[]ToolCallRecord`), immutable once terminal, no domain
events. Storage caps in bytes, clipped at a rune boundary: `MaxReasoningBytes = 128 KiB`
(`128<<10`), `MaxToolArgumentBytes = 16 KiB`, `MaxToolResultBytes = 16 KiB`; clipping latches
(later reasoning deltas ignored, no error) and `Truncated` is sticky. Only the accepted reasoning
fragment is emitted live; provider replay keeps the full stream. Details —
[ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md).

`buildHistory(conv, preserveThinking)` includes user and completed assistant messages only; with
`preserveThinking` true, stored reasoning is attached as `ChatMessage.ReasoningContent`, else
omitted (text stays). `Service.preserveThinking` reads the preference once per reply through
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
round without text heuristics: deltas are recorded as commentary and `CompleteAssistantReply`
promotes the last round's commentary to final; failed and cancelled replies have no final entry.
Legacy rows and messages without an index have `Activity() == nil`; `FinalText()`,
`CommentaryText()` and `ActivityText(kind)` project canonical text and return empty for legacy
messages (or no matching entries). Unknown future versions restore as a generic fallback entry
(unknown entry kinds are rejected as corrupt data); saving an unknown future version keeps its
version number but rewrites the entries as that fallback (not losslessly preserved). Invalid
stored rows, ranges/rounds/references/timing, out-of-sequence positions or activity on
non-assistant messages are rejected (`ErrInvalidReplyActivity`, `ErrInvalidMessageArtifacts`,
`sqlite.ErrCorruptData`). Exchange moves clone and preserve the index; live events and
`GetConversation` carry the same entry IDs and order. Details and verification:
[persistence.md](persistence.md), [domain-model.md](domain-model.md#aggregate-conversation),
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
tool-round loop ([ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)):

- Token estimate without a tokenizer: `ceil(runes / 2)` (empty text = 0); constants
  `requestOverheadTokens = 128`, `messageOverheadTokens = 4`. Output reserve:
  `min(params.MaxTokens, max(1, window / 4))`; the effective request `max_tokens` is clamped to
  that reserve.
- Estimated against the window: the full effective system prompt (base plus transient directive
  composed under the lock when set), tool definitions (name, description, JSON-schema parameters),
  the current input and the candidate history; each message costs its content and reasoning
  estimates plus 4 tokens plus its tool-call name/arguments estimates.
- `available = window − outputReserve − 128 − estimate(system prompt, retort directive, tools)`.
  `available <= 0` drops tools (warning `conversation: dropping tools to fit context window`) and
  re-checks; still `<= 0` fails with `ErrContextBudgetExhausted` before any model call (the reply
  is finalized failed).
- History units are consecutive user messages plus the assistant messages that follow, with
  leading assistant-only messages as their own oldest unit. Whole units are taken newest → oldest
  while they fit; the first older unit that does not fit stops selection (no skipping). The
  newest unit must fit alone or the request fails with `ErrContextBudgetExhausted`. The current
  turn's transient tool-call/tool-result tail is never trimmed, and each tool round re-checks
  `history + transient <= available` (`ErrContextBudgetExhausted` on overflow).
- Trimming only selects what the request sends; stored history is never modified, and a provider
  that counts differently still maps to `ErrContextLengthExceeded`.

## Chat UI contract

`internal/ui.ChatService` maps reply stats into the `MessageStats` DTO (on `Message` in
`GetConversation` and terminal reply payloads; DTO shapes — [statistics.md](statistics.md#per-message-report-and-ui-dtos))
and maps `ReplyReasoning`/`ReplyToolCall` to Wails events `reply.reasoning`
(`ReplyReasoningPayload{conversationId, messageId, delta}`) and `reply.tool`
(`ReplyToolCallPayload{conversationId, messageId, call MessageToolCall}`; nil `ToolCall` skipped).
Any reply event carrying `ActivityEntries`/`ActivityRounds` also emits `reply.activity`
(`ReplyActivityPayload{conversationId, messageId, entries?, rounds?}`, only changed entries/rounds,
upserted by ID/number; empty updates are not emitted). `GetConversation` carries
`Message.Reasoning` (`json:"reasoning,omitempty"`), `Message.ToolCalls` (`json:"toolCalls"`,
always non-nil) and `Message.Activity` (`json:"activity,omitempty"`: `MessageActivity{version,
entries, rounds}` referencing canonical payloads; absent on legacy messages); `MessageToolCall{ID,
Name, Arguments (raw JSON text), Result (omitempty), Status, IsError (omitempty), DurationMs,
Truncated (omitempty)}`; terminal payloads unchanged. `WithMessageCosts` reads ledger costs per
conversation into `costMicros` + `costBreakdown` (failure warns, cost unset). `Conversation.context
*ContextOccupancy{usedTokens, windowTokens}` comes from the last assistant message with stats.

`ReplyConversationCreated` maps to Wails `conversation.created` with
`ConversationCreatedPayload{conversationId, title, messageId?, userMessageIds?,
originConversationId?, originDeleted?, messages?}`: `conversationId`, `messageId` and
`userMessageIds` are the current owner and the stable reply/exchange identifiers, `messages` is the
exchange snapshot mapped to the existing `Message` DTOs (text path only; omitted on the voice
path). `ChatService.pump` stamps each event with the event's own ownership (the current stream
owner only backs the transport-error payload and stats/cost lookups); `CancelReply(conversationID,
messageID)` is the reply-ID-qualified cancel binding (generation resolved by the stable reply ID;
`conversationID` must be the current or original owner), while `CancelGeneration(conversationID)`
is unchanged. `RenameConversation(id, title)` parses the id via
`domain.ParseConversationID` and wraps parse and backend errors (`ui: rename conversation …`);
validation (`domain.ErrInvalidTitle`) and not-found (`ports.ErrNotFound`) stay `errors.Is`-matchable.

## Compatibility and invariants

- `preserveThinking` (default `true`) controls reasoning replay; history never replays reasoning
  for non-assistant roles. `ChatMessage.Name` is never serialized; `RoleTool` messages serialize
  only `role`, `tool_call_id`, `content`.
- `reasoning_details` and signed thinking blocks are not preserved; transient provider tool
  messages are never persisted while recorded artifacts are. Legacy replies may have nil stats,
  empty reasoning / nil tool calls and no activity index; `Stats()`, `Reasoning()`, `ToolCalls()`
  and `Activity()` return copies. Activity entries are presentation metadata: never replayed,
  never counted in the token estimate. Unknown future activity versions use a generic fallback
  entry and are not preserved losslessly on rewrite; invalid stored rows or kinds fail restore as
  corrupt data. After a terminal
  save failure, live UI state may temporarily carry activity/text that differs from the restored
  snapshot; persisted reconciliation wins.
- A terminal claim emits exactly one terminal event; cancellation never skips settlement.

## Verification and pending gates

- Adapter contract tests on `httptest` servers cover port obligations
  ([testing.md](../standards/testing.md)); the real-provider suite is manual only
  ([ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)).
- `internal/conversation/app` service tests cover stream emission, terminal claim, artifacts and
  settle-retry ([ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md)),
  exchange moves (`exchange_move_test.go`: transfer/commit ordering, repeated calls, rollback and
  cancellation/delete races, unreconciled commit, destination settlement, custom-tool event
  sanitization; [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md))
  and the reply activity index (`activity_test.go`, `activity_internal_test.go`,
  `activity_live_test.go`, `speech_signals_test.go`: multi-round classification, failure and
  cancellation, move preservation, replay/budget byte equality, trusted tool metadata, live
  event/snapshot merge, speech signals; [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)).
  Domain validation/persistence tests: `internal/conversation/domain/activity_test.go`,
  `adapters/persistence/sqlite/{conversation_activity_test,migration_message_activity_test}.go`,
  `internal/ui/activity_test.go` and `internal/bootstrap/speech_flow_e2e_test.go` (fake voice
  end-to-end). Real providers (distinct-channel, channel-less and multi-round tool callers), audio
  hardware, the native desktop shell and a live database are not verified; manual real-provider
  checks remain pending. Rendering is owned by [design/chat.md](../design/chat.md).

## References

- [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0025 standalone tools package and executor port](../decisions/0025-standalone-tools.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md);
  [settings-contracts.md](settings-contracts.md), [statistics.md](statistics.md),
  [persistence.md](persistence.md), [ports.md](ports.md)
