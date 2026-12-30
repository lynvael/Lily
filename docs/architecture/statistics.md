# Statistics contracts

Status: Current
Scope: global metering ledger storage and reporting contracts: `UsageRepository`, `usage/app`
record and report semantics, usage attribution from replies and voice, unpriced versus free,
single-read per-message report, decision detail and the UI usage/reporting DTOs. Record value
objects, cost math and aggregation formulas live in [domain-model.md](domain-model.md); voice-side
entry production in [voice-contracts.md](voice-contracts.md); presentation in
[design/statistics.md](../design/statistics.md). Decision:
[ADR-0028](../decisions/0028-one-lily-one-history.md).

## Ledger repository port

`usage/ports` declares the global append-only ledger repository:

- `Append(ctx, records []domain.Record) error`
- `Summary(ctx) (domain.Summary, error)` — all-time overall and per-profile totals
- `ListPage(ctx, PageQuery{Cursor, Limit}) (Page{Records, NextCursor}, error)` — ascending keyset
  page by `(occurred_at, id)`; default `DefaultPageLimit = 50`, `MaxPageLimit = 200`; cursor is
  opaque (base64url JSON `{v:1, at, id}`, validated and re-encoded for equality); malformed →
  `ErrInvalidCursor`
- `ListByMessageIDs(ctx, messageIDs []string) ([]domain.Record, error)` — only records for the
  requested message IDs, ordered by `(occurred_at, id)`, batched lookups, no full-ledger scan
- `ListUnattributed(ctx) ([]domain.Record, error)` — records whose `message_id` is empty or does
  not match an existing message, ordered by `(occurred_at, id)`

Implemented by `adapters/persistence/sqlite.UsageRepository` (table `usage_records`; schema and
semantics — [persistence.md](persistence.md)). `Append` inserts a batch in one immediate
transaction (empty slice no-op) with no conversation lookup or re-attribution; `Summary` reads and
validates the whole ledger in a read-only transaction (all-time totals); `ListPage` returns only a
bounded page; `ListByMessageIDs` preserves the requested-message boundary. Invalid/unknown enum
values, bad `tokens_known`, inconsistent `total_tokens`, bad pricing JSON or invalid records wrap
`sqlite.ErrCorruptData`; context cancellation propagates `ctx.Err()`. `usage_records` is
append-only with no exceptions: no conversation column, foreign key, cascade or update/delete
path. `detail_json` holds the raw provider answer for decision records (stored verbatim; bounded,
text from the provider's answer only) and `message_id` exists for every kind (`llm`/`tool`/`tts` →
assistant reply, `stt` → user message, `decision` → interrupted assistant reply, `""` =
unattributed; [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md)).

## Usage service

`usage/app.Service`:
- `Record(ctx, []domain.Record)` validates/costs records, assigning `use_<uuidv7>` IDs and
  `OccurredAt` when empty and calling `Append` in one batch.
- `GlobalSummary(ctx) GlobalSummary{Summary domain.Summary, Unattributed []MessageKindUsage}` —
  calls `Summary` and `ListUnattributed`; the summary is all-time over the whole ledger and the
  unattributed groups list empty/unknown message IDs (tool records excluded).
- `RecordsPage(ctx, cursor, limit) RecordsPage` — bounded ledger keyset page.
- `MessageCosts(ctx, messageIDs) map[string]domain.MessageCost` — calls `ListByMessageIDs`.
- `MessageUsageDetails(ctx, messageIDs) MessageUsageDetails{Report, Costs}` — one
  `ListByMessageIDs` read for exactly the requested IDs; `Report` comes from
  `domain.MessageUsagesForKnown` (per-message report grouped by `message_id` and `(kind,
  profileId, model)`, tool records excluded, requested IDs with no records omitted; unknown/empty
  IDs are included only when the caller requests them as known IDs; the global unattributed bucket
  comes from `GlobalSummary`), and `Costs` from that same read.
- Option `WithClock`; consumed by the bootstrap recorder adapter and `ui.UsageService`.

Ledger `Record.Detail *DecisionDetail` is valid only on `kind=decision` (effective/fallback enum,
finite numbers, valid JSON response); values are stored verbatim and validated by
`usage/domain.ValidateRecord` ([ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md)).

## Usage attribution

Reply usage: `conversation/ports.UsageEntry` (kind `llm`/`tool`, tool name, outcome
`ok`/`failed`/`cancelled`, duration, TTFT 0 = not measured, tokens, `TokensKnown`) is recorded
through `UsageRecorder.RecordUsage(ctx, messageID, entries)` at the terminal transition (model
step + per-tool steps); recording runs detached with a 2 s context, is best-effort (an error logs
`usage: record reply` and does not fail the reply) and happens once per terminal path regardless
of persistence outcome. `UsageEntry` carries no profile id: the adapter resolves the active LLM
profile at record time
([ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md)). All model and tool
steps of a reply are attributed to the unchanged assistant reply message ID; no conversation owner
exists and no re-attribution exists.

Voice: `voice/app` records speech and decision entries through the `voice/ports.UsageRecorder`;
decision entries cover attempted Lily interruption resolutions (`InterruptionResult.Attempted`).
Entry types and production timing are detailed in [voice-contracts.md](voice-contracts.md#voice-usage-entries).
Recording runs off the loop with a detached 2 s context (warn-log on error; `Stop` waits for
pending records). The bootstrap adapter maps entries to `usage/domain.Record`, resolving the
profile model and price snapshot via `settings/app.GetProfile` + `engines.ParsePricing`; a missing
profile is unpriced ([ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md)).
Per-message attribution
([ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md)): TTS entries
carry the assistant reply id; decision entries the interrupted assistant reply id (empty when no
turn is active) and `Detail` mapped by bootstrap from Lily's `InterruptionResult` (effective
decision, fallback, answer snapshot with threshold; Lily owns resolution/fallback classification;
[ADR-0024](../decisions/0024-one-lily-entity.md)); STT failures and empty transcripts (outcome `ok`)
are recorded immediately unattributed, while a successful non-empty transcript's entry is held
(`sttUsageHold`, released exactly once) and bound to the i-th `DialogueEvent.UserMessageIDs` entry
on `DialogueStarted`; any drop/error/cancel/pending-queue overflow/`DisableMic`/`Stop`/aborted
deferred send or stale voice send releases it unattributed. Trade-offs accepted: the deferred STT
record's `occurred_at` is the release time, and a crash between STT completion and bind/flush loses
that STT ledger record.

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
  `ListByMessageIDs` read. `UsageService.GetUsageMessages` performs that single ledger read for the
  message IDs on one history page; `UsageService.GetUsageSummary` separately reads `GlobalSummary`.
  The summary and usage-detail resources are independent, so there is no atomic snapshot across
  the all-time summary and the loaded page. A ledger error in `MessageUsageDetails` fails the whole
  loaded Messages page (unlike `ChatService`, whose `WithMessageCosts` lookup stays best-effort
  with a warning and unset cost). `Reply` is mapped through the shared `toMessageStats` with the
  cost breakdown from that same `MessageUsageDetails` snapshot so cost and stats parity with
  `ChatService` holds (a `Reply` may exist even when the LLM ledger group is missing, e.g. rows
  without ledger records).

## Per-message report and UI DTOs

Report types (`usage/domain`): `MessageUsageReport{Messages []MessageUsage, Unattributed
[]MessageKindUsage}`, `MessageUsage{MessageID, Groups []MessageKindUsage}`; groups are sorted by
`(kind, profileId, model)`, `Decisions` is ordered by `OccurredAt` then `RecordID`, tool records
are excluded, and the per-group accumulator is the same one used by `Summarize` so units, cost
and averages are identical.

`internal/ui` usage contracts: `UsageBackend` with `GlobalSummary(ctx)
(usageapp.GlobalSummary, error)` and `MessageUsageDetails(ctx, messageIDs)`;
`HistoryReader.GetHistory(ctx, HistoryPageQuery)`; `UsageOption`/`WithHistoryReader(reader)`;
`UsageService` (`NewUsageService(usage, opts...)`) with:

- `GetUsageSummary() (UsageSummary, error)` — global all-time `Overall`, `Profiles []ProfileUsage`
  and `Unattributed []MessageKindUsage`. Parses no id; reads `GlobalSummary` and maps it. Slices
  are non-nil; unknown numbers pointer/`omitempty`; `CostSummary{costMicros *int64, pricedCalls,
  unpricedCalls}`; `OverallUsage` has separate LLM and decision token rows, per-kind
  counts/time/quantities, `models []ModelRef`, `cost`; `ProfileUsage` is single-kind with
  `calls`/`failedCalls`/`cancelledCalls`, tokens/known, decode rate, avg TTFT, time, audio in,
  chars/audio out, cost.
- `GetUsageMessages(cursor, direction, limit) (UsageMessagesPage, error)` — normalizes the same
  history page query (opaque cursor, direction `older`/`newer`, default 50, max 200), reads one
  history page through `HistoryReader`, collects the page's message IDs, calls
  `MessageUsageDetails` for only those IDs, and maps each page message that has reply stats or
  metered groups (messages with neither are omitted) in chronological order. Cursors pass through
  from the history page. `ResponseJSON` is the raw provider response string. Missing history
  reader → error `history reader unavailable`; invalid cursor/direction → wrapped error.

`internal/ui` DTOs (`dto.go`):
- `MessageStats{Model, ProfileID, Tokens *TokenStats (nil when no model step reported usage),
  CostMicros *int64 (nil = unpriced), CostBreakdown *CostBreakdown (inputMicros/cachedMicros/
  cacheWriteMicros/outputMicros; all four non-nil with CostMicros), TTFTMs *int64, ModelMs, ToolMs,
  DecodeMs, WallMs, DecodeTokensPerSecond *float64, ContextWindow, ContextTokens *int64, Steps
  []ReplyStepStats, ToolCalls []ToolCallStats}`; `TokenStats{Prompt, Completion, Total,
  CachedPrompt, CacheWrite, Reasoning}`; `ReplyStepStats{Kind, Tool, Failed, DurationMs, TTFTMs
  *int64, Tokens *TokenStats}`; `ToolCallStats{Name, Count, Failed, TotalMs}`.
- `UsageSummary{Overall OverallUsage, Profiles []ProfileUsage, Unattributed
  []MessageKindUsage}`; `OverallUsage`; `ProfileUsage`; `MessageKindUsage`; `DecisionCall`;
  `DecisionDetail` (same shapes as before; `OverallUsage`/`ProfileUsage` include `Models`,
  cost/known fields, per-kind counters).
- `UsageMessagesPage{Messages []UsageMessage, OlderCursor, NewerCursor}`;
  `UsageMessage{MessageID, Role, Status, CreatedAt, Text, Reply *MessageStats "reply,omitempty",
  Groups []MessageKindUsage}`; `MessageKindUsage{Kind, ProfileID, Model, Calls, FailedCalls,
  CancelledCalls, Tokens TokenStats, TokensKnown, TimeMs, AudioInMs, CharsIn, AudioOutMs,
  AvgTtftMs *float64, Cost CostSummary, Decisions []DecisionCall "decisions,omitempty"}`;
  `DecisionCall{RecordID, OccurredAt, Outcome, DurationMs, Tokens, TokensKnown, CostMicros
  *int64, Detail *DecisionDetail}`; `DecisionDetail{QuestionKey, ModelChoice, Confidence,
  Threshold *float64, Probabilities map[string]float64, Refusal, ResponseID, Model, Provider,
  Effective, Fallback, ResponseJSON string "responseJson,omitempty"}`.

`internal/ui.ChatService` maps reply stats into `MessageStats` (on `Message` in history pages and
on the three terminal reply payloads) and attaches ledger costs from `WithMessageCosts`
([conversation-contracts.md](conversation-contracts.md#chat-ui-contract)).
`HistoryPage.Context *ContextOccupancy{usedTokens, windowTokens}` is derived from the latest
assistant message with stats.

## Failure and cancellation

- Ledger reads/writes propagate `ctx.Err()` on cancellation; corrupt rows surface as
  `sqlite.ErrCorruptData` through the repository methods.
- A ledger error in `MessageUsageDetails` fails the whole Messages page in `GetUsageMessages`; a
  `GetUsageSummary` failure fails the call; `ChatService.WithMessageCosts` is best-effort
  (warning, cost unset).
- Recording failures never fail a reply or a voice turn (warn-log only; detached 2 s context);
  `Stop` waits for pending records.
- `decision` snapshots are stored verbatim (bounded); provider values are shown as sent (out-of-
  range percentages may display; non-finite values are rejected at validation and filtered in the
  UI).

## Compatibility

- Fresh single-dialogue database only; legacy `lily.db` usage rows are never imported or
  migrated ([persistence.md](persistence.md#compatibility-and-legacy-guard)).
- Rows may have `detail_json IS NULL` (decision detail omitted), missing `message_stats` (reply
  stats present without the LLM ledger group), or absent costs (unpriced `nil`).
- `detail_json` is valid only on `decision` records; tool records stay excluded from profiles and
  priced/unpriced counts.
- Unknown numbers are pointer/`omitempty` in DTOs; empty arrays are always non-nil.

## Verification and pending gates

- Repository and report tests: `usage/domain` (`TestDecisionDetailValidation`,
  `TestMessageUsages`, `TestMessageUsagesForKnown`, `TestMessageUsagesMatchesSummarizeProfiles`),
  `usage/app` (`MessageUsageDetails` path parity and single-read snapshot, `GlobalSummary`,
  `RecordsPage`), `internal/ui` (`TestUsageService*`: summary, paged messages, single-read
  snapshot, normalization, empty/errors), `adapters/persistence/sqlite/usage_repository_test.go`
  (append/page order/limits/cursors/global summary/unattributed/message-ID lookup/indexes/
  corruption/concurrency) per [testing.md](../standards/testing.md). All SQLite tests use
  temporary databases only; no live/user database was used. Global usage has no move-time
  ownership tests because the move and conversation ownership no longer exist.
- Frontend `node:test` covers `statsResource.test.ts` (latest-request-wins resources);
  component tests for the Messages block/charts are not automated yet (planned Vitest).
- No pending contract gates. Native desktop, real providers and a user database remain
  unverified.

## References

- [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
- [domain-model.md](domain-model.md), [voice-contracts.md](voice-contracts.md),
  [conversation-contracts.md](conversation-contracts.md), [persistence.md](persistence.md),
  [design/statistics.md](../design/statistics.md), [ports.md](ports.md)
