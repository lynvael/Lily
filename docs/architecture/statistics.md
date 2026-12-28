# Statistics contracts

Status: Current
Scope: metering ledger storage and reporting contracts: `UsageRepository`, `usage/app` record and
report semantics, usage attribution from replies and voice, unpriced versus free, single-read
per-message report, decision detail and the UI usage/reporting DTOs. Record value objects, cost
math and aggregation formulas live in [domain-model.md](domain-model.md); voice-side entry
production in [voice-contracts.md](voice-contracts.md).

## Ledger repository port

`usage/ports` declares `UsageRepository.Append(ctx, records []domain.Record) error` and
`UsageRepository.ListByConversation(ctx, conversationID) ([]domain.Record, error)`.

Implemented by `adapters/persistence/sqlite.UsageRepository` (table `usage_records`; schema and
semantics — [persistence.md](persistence.md)). `Append` inserts a batch in one immediate
transaction (no-op for an empty slice) and resolves each known message ID to its message's current
conversation owner inside that transaction, falling back to the supplied conversation for
unattributed or unknown message IDs (the single writer serializes lookup and exchange move);
`ListByConversation` runs in a read-only transaction and returns records ordered by
`occurred_at, id` (always a non-nil slice). Invalid/unknown enum values, bad `tokens_known`,
inconsistent `total_tokens`, bad pricing JSON or invalid records wrap `sqlite.ErrCorruptData`;
context cancellation propagates `ctx.Err()`. The repository has no sentinel not-found (an empty
result is valid). `usage_records` is append-only with one narrow exception: during the exchange
move transaction only `conversation_id` of records carrying moved message IDs changes to the
destination; every other field is preserved and records are never duplicated
([ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md)).
`detail_json` holds the raw provider answer for decision records (stored verbatim; bounded, text
from the provider's answer only) and `message_id` exists for every kind (`llm`/`tool`/`tts` →
assistant reply, `stt` → user message, `decision` → interrupted assistant reply, `""` =
unattributed; [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md)).

## Usage service

`usage/app.Service`:
- `Record(ctx, []domain.Record)` validates/costs records, assigning `use_<uuidv7>` IDs and
  `OccurredAt` when empty and calling `Append` in one batch.
- `DialogueSummary(ctx, conversationID)` → `domain.Summarize` (`DialogueSummary`).
- `MessageCosts(ctx, conversationID)` → `domain.MessageCosts`.
- `MessageUsageDetails(ctx, conversationID, knownMessageIDs)` → `MessageUsageDetails{Report,
  Costs}` from **one** `ListByConversation` read; `Report` comes from
  `domain.MessageUsagesForConversation` (per-message report grouped by `message_id` and
  `(kind, profileId, model)`, tool records excluded, empty/unknown message ids folded into
  `Unattributed`; `MessageUsageReport`/`MessageUsage`/`MessageKindUsage`/`DecisionCall` in
  `usage/domain`; same aggregation math as `Summarize`).
- Option `WithClock`; consumed by the bootstrap recorder adapter and by `ui.UsageService` /
  `ui.ChatService`.

Ledger `Record.Detail *DecisionDetail` is valid only on `kind=decision` (effective/fallback enum,
finite numbers, valid JSON response); values are stored verbatim and validated by
`usage/domain.ValidateRecord` ([ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md)).

## Usage attribution

Conversation replies: `conversation/ports.UsageEntry` (kind `llm`/`tool`, tool name, outcome
`ok`/`failed`/`cancelled`, duration, TTFT 0 = not measured, tokens, `TokensKnown`) is recorded
through `UsageRecorder.RecordUsage(ctx, conversationID, messageID, entries)` at the terminal
transition (model step + per-tool steps); recording runs detached with a 2 s context, is
best-effort (an error logs `usage: record reply` and does not fail the reply) and happens once per
terminal path regardless of persistence outcome. `UsageEntry` carries no profile id: the adapter
resolves the active LLM profile at record time
([ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md)). All model and tool
steps of a reply, including those before an exchange move, are recorded against the
generation's current owner at the terminal transition (destination after a committed move) and
against the unchanged assistant message ID.

Conversation ownership changes: when `create_conversation` moves the active exchange, existing
origin usage records carrying moved message IDs (any kind, including TTS) are re-attributed to the
destination by changing only `conversation_id` in the move transaction; unattributed records stay
in the origin and follow its cascade if it is deleted. Records appended after the move resolve
their owner through `Append`. The destination's per-message report and costs therefore include the
moved messages' full usage; the surviving origin keeps the usage of its preceding messages
([ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md)).

Voice: `voice/app` records speech and decision entries through the `voice/ports.UsageRecorder`;
decision entries cover attempted Lily interruption resolutions (`InterruptionResult.Attempted`).
Entry types and production timing are detailed in [voice-contracts.md](voice-contracts.md#voice-usage-entries). Recording
runs off the loop with a detached 2 s context (warn-log on error; `Stop` waits for pending
records). The bootstrap adapter maps entries to `usage/domain.Record`, resolving the profile model
and price snapshot via `settings/app.GetProfile` + `engines.ParsePricing`; a missing profile is
unpriced ([ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md)). Per-message attribution
([ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md)): TTS entries
carry the assistant reply id; decision entries the interrupted assistant reply id (empty when no
turn is active) and `Detail` mapped by bootstrap from Lily's `InterruptionResult` (effective
decision, fallback, answer snapshot with threshold; Lily owns resolution/fallback classification;
[ADR-0024](../decisions/0024-one-lily-entity.md));
STT failures and empty transcripts (outcome `ok`) are recorded immediately unattributed, while a
successful non-empty transcript's entry is held (`sttUsageHold`, released exactly once) and bound
to the i-th `DialogueEvent.UserMessageIDs` entry on `DialogueStarted`; any drop/error/cancel/
pending-queue overflow/`DisableMic`/`Stop`/aborted deferred send releases it unattributed.
Trade-offs accepted: the deferred STT record's `occurred_at` is the release time, and a crash
between STT completion and bind/flush loses that STT ledger record; previously STT was recorded
immediately.

## Unpriced versus free and snapshot consistency

- Token subsets are 0 = not reported (`TokensKnown` distinguishes unknown from zero); `Duration`
  and `TTFT` are observed values (`TTFT` 0 = not measured).
- Unpriced versus free: absent price parameter → unpriced (`CostMicros` nil; `pricing_json` is
  not written and `NewRecord` clears the snapshot); explicit `0` → free (`CostMicros` pointer to
  0, counted as priced); an all-empty `Pricing` is unpriced; non-finite/overflow costs are
  unpriced. `tool` records are never priced and excluded from priced/unpriced counts. In storage
  `cost_micros` is NULL for unpriced and `0` with pricing for free.
- `CostSummary{CostMicros *int64 (nil when no billable call was priced), PricedCalls,
  UnpricedCalls}`; numeric unknowns in UI DTOs are pointers with `omitempty` (unknown ≠ zero).
- `MessageCosts` sums priced `llm` records per non-empty `MessageID`; a message appears only when
  every `llm` record of that message was priced (any unpriced LLM step omits the message); records
  of other kinds and empty `MessageID` are ignored; the four breakdown components add up to
  `Micros` (rounding residual added to the largest component or removed from the largest positive
  ones).
- Snapshot consistency: `MessageUsageDetails` returns `Report` and `Costs` from one
  `ListByConversation` read; `GetDialogueMessages` performs that single ledger read (plus the
  conversation aggregate read through `ConversationReader`). `GetDialogueUsage` separately reads
  `DialogueSummary`; the two UI calls are independent resources, so there is no atomic snapshot
  across the overview and the Messages block. A ledger error in `MessageUsageDetails` fails the
  whole Messages block (unlike `ChatService`, whose `WithMessageCosts` lookup stays best-effort
  with a warning and unset cost). `Reply` is mapped through the shared `toMessageStats` with the
  cost breakdown from that same `MessageUsageDetails` snapshot so cost and stats parity with
  `ChatService` holds (a `Reply` may exist even when the LLM ledger group is missing, e.g. legacy
  rows).

## Per-message report and UI DTOs

Report types (`usage/domain`): `MessageUsageReport{Messages []MessageUsage, Unattributed
[]MessageKindUsage}`, `MessageUsage{MessageID, Groups []MessageKindUsage}`; groups are sorted by
`(kind, profileId, model)`, `Decisions` is ordered by `OccurredAt` then `RecordID`, tool records
are excluded, and the per-group accumulator is the same one used by `Summarize` so units, cost
and averages are identical.

`internal/ui` usage contracts: `UsageBackend` with `DialogueSummary(ctx, conversationID)
(usagedomain.DialogueSummary, error)` and `MessageUsageDetails(ctx, conversationID,
knownMessageIDs) (usageapp.MessageUsageDetails, error)`; `ConversationReader.GetConversation`;
`UsageOption`/`WithConversationReader(reader)`; `UsageService` (`NewUsageService(usage, opts...)`)
with `GetDialogueUsage(conversationID) (DialogueUsage, error)` and
`GetDialogueMessages(conversationID) (DialogueMessages, error)`.

`GetDialogueUsage` parses the conversation id (`conversation/domain.ParseConversationID`;
invalid id → wrapped `ui: get dialogue usage: …`), reads the summary from `usage/app`, and maps
it to `DialogueUsage{overall OverallUsage, profiles []ProfileUsage}` (slices non-nil; unknown
numbers pointer/`omitempty`; `CostSummary{costMicros *int64, pricedCalls, unpricedCalls}`;
`OverallUsage` has separate LLM and decision token rows, per-kind counts/time/quantities, `models
[]ModelRef`, `cost`; `ProfileUsage` is single-kind with `calls`/`failedCalls`/`cancelledCalls`,
tokens/known, decode rate, avg TTFT, time, audio in, chars/audio out, cost). Registered as a bound
Wails service in bootstrap; the frontend mirror is `getDialogueUsage(conversationId)` with
`usageservice.js` in the `import.meta.glob` masks (missing bindings throw an actionable error to
run `wails3 generate bindings`).

`GetDialogueMessages` ([ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md)) requires the
optional `ConversationReader` (`WithConversationReader(chatSvc)` wired in
`internal/bootstrap/app.go`; nil → error `conversation reader unavailable`). It parses the
conversation id, reads the aggregate, passes its message ids as `knownMessageIDs` to
`usage/app.Service.MessageUsageDetails`, and maps each message with reply stats or metered groups
(messages with neither are omitted) in conversation order; the reply report and per-message cost
breakdown come from that one ledger read; `ResponseJSON` is the raw provider response string. The
frontend mirror is `getDialogueMessages(conversationId)`; `wailsBackend.ts` normalizes the
payload and throws an actionable `wails3 generate bindings` error when
`UsageService.GetDialogueMessages` is missing from stale bindings.

DTO shapes (`internal/ui/dto.go`):
- `MessageStats{Model, ProfileID, Tokens *TokenStats (nil when no model step reported usage),
  CostMicros *int64 (nil = unpriced), CostBreakdown *CostBreakdown (inputMicros/cachedMicros/
  cacheWriteMicros/outputMicros; all four non-nil with CostMicros), TTFTMs *int64, ModelMs, ToolMs,
  DecodeMs, WallMs, DecodeTokensPerSecond *float64, ContextWindow, ContextTokens *int64, Steps
  []ReplyStepStats, ToolCalls []ToolCallStats}`; `TokenStats{Prompt, Completion, Total,
  CachedPrompt, CacheWrite, Reasoning}`; `ReplyStepStats{Kind, Tool, Failed, DurationMs, TTFTMs
  *int64, Tokens *TokenStats}`; `ToolCallStats{Name, Count, Failed, TotalMs}`.
- `DialogueMessages{Messages []DialogueMessage json:"messages" (chronological), Unattributed
  []MessageKindUsage json:"unattributed"}` (both always non-nil); `DialogueMessage{MessageID,
  Role, Status, CreatedAt, Text, Reply *MessageStats json:"reply,omitempty", Groups
  []MessageKindUsage json:"groups"}`; `MessageKindUsage{Kind, ProfileID, Model, Calls,
  FailedCalls, CancelledCalls, Tokens TokenStats, TokensKnown, TimeMs, AudioInMs, CharsIn,
  AudioOutMs, AvgTtftMs *float64, Cost CostSummary, Decisions []DecisionCall
  json:"decisions,omitempty"}`; `DecisionCall{RecordID, OccurredAt, Outcome, DurationMs, Tokens,
  TokensKnown, CostMicros *int64, Detail *DecisionDetail json:"detail,omitempty"}`;
  `DecisionDetail{QuestionKey, ModelChoice, Confidence, Threshold *float64, Probabilities
  map[string]float64, Refusal, ResponseID, Model, Provider, Effective, Fallback, ResponseJSON
  string json:"responseJson,omitempty" (compact raw provider JSON)}`.

`internal/ui.ChatService` maps reply stats into `MessageStats` (on `Message` in `GetConversation`
and on the three terminal reply payloads) and attaches ledger costs from `WithMessageCosts`
(see [conversation-contracts.md](conversation-contracts.md#chat-ui-contract)).
`Conversation.context *ContextOccupancy{usedTokens, windowTokens}` is derived from the last
assistant message with stats. After an exchange move the destination's context reflects the actual
last model request of the moved reply (including any origin history it used); the next
independent request uses the destination's own history, and the surviving origin keeps its
preceding reply's occupancy.

## Failure and cancellation

- Ledger reads/writes propagate `ctx.Err()` on cancellation; corrupt rows surface as
  `sqlite.ErrCorruptData` through `ListByConversation`.
- A ledger error in `MessageUsageDetails` fails the whole Messages block in `GetDialogueMessages`;
  a `GetDialogueUsage` summary failure fails the call (`ui: get dialogue usage: …` for invalid
  ids); `ChatService.WithMessageCosts` is best-effort (warning, cost unset).
- Recording failures never fail a reply or a voice turn (warn-log only; detached 2 s context);
  `Stop` waits for pending records.
- Exchange move ownership follows the commit boundary: before commit the origin owns the exchange
  and its usage; after commit the destination owns both; after a committed move the terminal path
  (including detached retry and startup recovery) writes against the destination.
- `decision` snapshots are stored verbatim (bounded); provider values are shown as sent (out-of-
  range percentages may display; non-finite values are rejected at validation and filtered in the
  UI).

## Compatibility

- Legacy rows may have `detail_json IS NULL` (decision detail omitted), missing `message_stats`
  (reply stats present without the LLM ledger group), or absent costs (unpriced `nil`).
- `detail_json` is valid only on `decision` records; tool records stay excluded from profiles and
  priced/unpriced counts.
- Unknown numbers are pointer/`omitempty` in DTOs; empty arrays are always non-nil.
- The separate `usage/app.Service.MessageUsagesForConversation` wrapper was removed; only the
  domain function remains and `MessageUsageDetails` uses it.

## Verification and pending gates

- Repository and report tests: `usage/domain` (`TestDecisionDetailValidation`, `TestMessageUsages`,
  `TestMessageUsagesForConversation` for unknown/empty ids → `Unattributed`,
  `TestMessageUsagesMatchesSummarizeProfiles`), `usage/app` (`MessageUsageDetails` path parity and
  single-read snapshot), `internal/ui` (`TestUsageServiceGetDialogueMessages*`), per
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md) and
  [testing.md](../standards/testing.md). Move-time ownership is covered by
  `adapters/persistence/sqlite/exchange_move_test.go` (re-attribution and `Append` owner
  resolution in both orders) and `internal/conversation/app/exchange_move_test.go` (terminal
  attribution to the destination).
- Frontend component tests for the Messages block are not automated yet (planned Vitest); the
  `node:test` suite covers only pure store modules.
- No pending contract gates.

## References

- [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md)
- [domain-model.md](domain-model.md), [voice-contracts.md](voice-contracts.md),
  [conversation-contracts.md](conversation-contracts.md), [persistence.md](persistence.md),
  [design/statistics.md](../design/statistics.md), [ports.md](ports.md)
