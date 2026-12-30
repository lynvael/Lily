# Statistics contracts

Status: Current
Scope: global metering ledger storage and reporting contracts: repository port, usage service,
attribution from replies and voice, unpriced versus free, single-read per-message report, decision
detail and UI usage DTOs. Record value objects, cost math and aggregation formulas:
[domain-model.md](domain-model.md#context-usage-supporting). Voice-side entry production:
[voice-contracts.md](voice-contracts.md). Presentation:
[design/statistics.md](../design/statistics.md). Decision:
[ADR-0028](../decisions/0028-one-lily-one-history.md).

## Ledger repository port

The global append-only ledger repository:

- `Append(ctx, records)`: one immediate transaction per batch (empty batch no-op), no conversation
  lookup or re-attribution.
- `Summary(ctx)`: all-time overall and per-profile totals; reads and validates the whole ledger
  in a read-only transaction.
- `ListPage(ctx, PageQuery{Cursor, Limit})`: ascending keyset page by occurrence time then id;
  default 50, max 200; only a bounded page. The cursor is opaque (base64url JSON `{v:1, at, id}`,
  validated and re-encoded for equality); malformed → `ErrInvalidCursor`.
- `ListByMessageIDs(ctx, messageIDs)`: only requested message IDs, ordered by occurrence then
  id, batched lookups, no full-ledger scan.
- `ListUnattributed(ctx)`: records whose message id is empty or matches no existing message,
  ordered by occurrence then id.

Invalid or unknown enum values, bad known flags, inconsistent total tokens, bad pricing JSON or
invalid records wrap `sqlite.ErrCorruptData`; cancellation propagates `ctx.Err()`. Usage records
are append-only with no exceptions: no conversation column, foreign key, cascade or
update/delete path. Decision detail stores the raw provider answer verbatim (bounded, provider
answer text only). Message attribution exists for every kind (llm/tool/tts → assistant reply, stt
→ user message, decision → interrupted assistant reply, empty = unattributed)
([ADR-0020](../decisions/0020-per-message-statistics.md)).

## Usage service

The usage service (`WithClock` option; consumed by the bootstrap recorder adapter and the usage
UI service):

- `Record` validates and costs records, assigns record IDs and occurrence time when empty, and
  appends one batch.
- `GlobalSummary` returns all-time totals plus unattributed groups for empty or unknown message
  IDs (tool records excluded).
- `RecordsPage` returns a bounded ledger keyset page; `MessageCosts` delegates to the
  message-ID lookup.
- `MessageUsageDetails` returns report and costs from one message-ID read for exactly the
  requested IDs. The report groups by message id and `(kind, profileId, model)`, excludes tool
  records and omits requested IDs with no records; unknown or empty IDs appear only when
  requested as known IDs; the global unattributed bucket comes from `GlobalSummary`.

Decision detail is valid only on decision records (effective/fallback enum, finite numbers, valid
JSON response), stored verbatim and validated by the usage domain
([ADR-0020](../decisions/0020-per-message-statistics.md)).

## Usage attribution

Reply usage: a usage entry (kind llm/tool, tool name, outcome ok/failed/cancelled, duration, TTFT
0 = not measured, tokens, known flag) is recorded at the terminal transition (model step plus
per-tool steps) through the usage recorder. Recording is detached with a 2 s context,
best-effort (error logs `usage: record reply`, never fails the reply) and happens once per
terminal path regardless of persistence outcome. No profile id travels in the entry: the adapter
resolves the active LLM profile at record time
([ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md)). All steps of a reply
are attributed to the unchanged assistant reply message ID; there is no conversation owner or
re-attribution.

Voice records speech and decision entries through its own usage recorder; decision entries cover
attempted Lily interruption resolutions. Recording runs off the loop with a detached 2 s context
(warn log on error; stop waits for pending records). The composition-root adapter maps entries
to ledger records, resolving profile model and price snapshot via settings and engine pricing; a
missing profile is unpriced. TTS entries carry the assistant reply id; decision entries carry the
interrupted assistant reply id (empty when no turn is active) and decision detail mapped from
Lily's interruption result (effective decision, fallback, answer snapshot with threshold; Lily
owns resolution and fallback classification;
[ADR-0024](../decisions/0024-one-lily-entity.md)). STT failures and empty transcripts (outcome
ok) are recorded immediately unattributed; a successful non-empty transcript's entry is held and
bound to its combined draft's user-message ID on dialogue started (all fragments of one draft
bind to that message) or to the appended message ID on a committed silence append. It is
released exactly once, unattributed, on any drop, error, cancel, recoverable recovery/dismissal,
pending-queue overflow, mic disable, stop, aborted deferred send, canceled/failed silence append
or stale voice send.
Accepted trade-offs: the deferred STT record's occurrence time
is the release time, and a crash between STT completion and bind/flush loses that STT ledger
record.

## Unpriced versus free and snapshot consistency

- Token subsets are 0 = not reported (the known flag distinguishes unknown from zero); duration
  and TTFT are observed values (TTFT 0 = not measured).
- Absent price parameter → unpriced (cost nil, no pricing stored); explicit 0 → free (cost
  pointer to 0, counted as priced); all-empty pricing is unpriced; non-finite or overflow costs
  are unpriced. Tool records are never priced and excluded from priced/unpriced counts. In
  storage cost is null for unpriced and 0 with pricing for free.
- `CostSummary{CostMicros *int64 (nil when no billable call was priced), PricedCalls,
  UnpricedCalls}`; numeric unknowns in UI DTOs are pointers with `omitempty` (unknown ≠ zero).
- `MessageCosts` sums priced llm records per non-empty message ID; a message appears only when
  every llm record of that message was priced (any unpriced LLM step omits it); other kinds and
  empty message ids are ignored. The four breakdown components add up to the micros total
  (rounding residual added to the largest component or removed from the largest positive ones).
- Snapshot consistency: `MessageUsageDetails` takes report and costs from one message-ID read.
  The usage UI service reads the ledger once for the message IDs of one history page; the summary
  is read separately. The two resources are independent, so there is no atomic snapshot across
  the all-time summary and the loaded page. A ledger error in `MessageUsageDetails` fails the
  whole loaded Messages page (unlike chat history, whose message-cost lookup stays best-effort
  with a warning and unset cost). The reply message stats mapping uses that same cost snapshot,
  so cost and stats parity holds (a reply may exist while the LLM ledger group is missing).

## Per-message report and UI DTOs

Report types: `MessageUsageReport{Messages, Unattributed}`; each message's groups are sorted by
`(kind, profileId, model)`, decisions by occurrence time then record id; tool records are
excluded; the per-group accumulator is the one used by the global summary, so units, cost and
averages are identical.

UI usage contracts: a usage backend reads the global summary and message usage details; the
usage service takes an optional history reader:

- Summary reads all-time overall, profile and unattributed totals and parses no id.
- Paged messages normalizes the history page query (opaque cursor, `older`/`newer`, default 50,
  max 200), reads one history page, requests message usage details for only that page's message
  IDs, and maps each page message with reply stats or metered groups (messages with neither are
  omitted) in chronological order. Cursors pass through. The raw provider response string is
  carried verbatim. Missing history reader → error `history reader unavailable`; invalid cursor
  or direction → wrapped error.

DTO rules: arrays are always non-nil; unknown numbers are pointers with `omitempty`. Message
stats carry model and profile, token totals (nil when no model step reported usage), cost micros
(nil = unpriced), a four-component cost breakdown (all components non-nil with cost), timing
(TTFT pointer, model/tool/decode/wall milliseconds, decode tokens per second), context window and
context tokens, per-step stats and per-tool-call stats. Overall totals keep separate LLM and
decision token rows, sorted models, per-kind counts, time, quantities and cost; profile totals
are single-kind with calls, failures, cancellations, tokens and known flag, decode rate, average
TTFT, time, audio in, characters and audio out, and cost. Kind usage carries kind, profile, model,
calls, failures, cancellations, tokens and known flag, time, audio/characters, average TTFT, cost
and optional decision calls (record id, occurrence, outcome, duration, tokens, cost, optional
detail with the answer snapshot and effective/fallback outcome). The paged usage message carries
message identity, role, status, created time, text, optional reply stats (`omitempty`) and groups.

Chat history maps reply stats into message stats on history page messages and on the three
terminal reply payloads and attaches ledger costs from the optional message-costs lookup
([conversation-contracts.md](conversation-contracts.md#chat-ui-contract)). History context
occupancy comes from the latest assistant message with stats.

## Failure and cancellation

- Ledger reads and writes propagate cancellation; corrupt rows surface as
  `sqlite.ErrCorruptData`.
- A ledger error in message usage details fails the whole Messages page; a summary failure fails
  the summary call; chat history message costs stay best-effort (warning, cost unset).
- Recording failures never fail a reply or a voice turn (warn log, detached 2 s context); stop
  waits for pending records.
- Decision snapshots are stored verbatim (bounded); provider values are shown as sent
  (out-of-range percentages may display; non-finite values are rejected at validation and
  filtered in the UI).

## Compatibility

- Fresh single-dialogue database only; legacy `lily.db` usage rows are never imported or migrated
  ([persistence.md](persistence.md#compatibility-and-legacy-guard)).
- Rows may omit decision detail, message stats (reply stats present without the LLM ledger
  group), or costs (unpriced nil).
- Decision detail is valid only on decision records; tool records stay excluded from profiles
  and priced/unpriced counts.
- Unknown numbers are pointers with `omitempty` in DTOs; empty arrays are always non-nil.

## Verification and pending gates

Automated checks cover decision-detail validation, message-usage grouping and parity with profile
summaries, service parity and single-read snapshots, global summary, paged records, summary and
paged UI service paths, page normalization and error paths, and ledger repository order, limits,
cursors, unattributed reads, message-ID lookup, indexes, corruption and concurrency
([testing.md](../standards/testing.md)). All SQLite tests use temporary databases only; no live
or user database was used. Global usage has no move-time ownership tests because the move and
conversation ownership no longer exist. Frontend pure-module tests cover latest-request-wins
stats resources; component tests for the Messages block and charts are not automated yet
(planned Vitest). No pending contract gates. Native desktop, real providers and a user database
remain unverified.

## References

- [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
- [domain-model.md](domain-model.md), [voice-contracts.md](voice-contracts.md),
  [conversation-contracts.md](conversation-contracts.md), [persistence.md](persistence.md),
  [design/statistics.md](../design/statistics.md), [ports.md](ports.md)
