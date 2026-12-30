# ADR-0020: Per-Message Statistics in the Dialogue Statistics Panel

Status: Accepted (2026-12-26); implemented (2026-12-26); amended 2026-12-27 by [ADR-0023](0023-move-exchange-on-create-conversation.md) (narrow ownership exception: `conversation_id` on message-attributed records may change during an exchange move; `message_id` preserved)
Date: 2026-12-26
Deciders: owner

Relates to: [ADR-0010](0010-decision-model-arbiter.md), [ADR-0016](0016-dialogue-statistics.md); product decisions 29–31, 35.

This decision adds a **Messages** block to the dialogue statistics panel (`StatsPanel`): one accordion per conversation message showing the message text and that message's metered statistics across every metered kind (LLM reply stats, STT, TTS, decision-model calls), plus a full raw decision-model answer snapshot stored per decision call. It amends ADR-0010 (the arbiter now propagates the parsed provider answer through its ports) and ADR-0016 (ledger records carry a `message_id` for all kinds, `usage_records` gains `detail_json`, and the privacy wording is extended for decision response JSON). File paths and symbols describe the code at the time of the decision (2026-12-26).

## Context

ADR-0016 shipped dialogue-level statistics: `message_stats` per assistant reply (LLM steps) shown in the bubble and the right-hand panel, and an append-only `usage_records` ledger for LLM, tool, decision, STT and TTS calls shown as Overall and per-profile aggregates. Two gaps remained:

- **No per-message view.** The panel could say what the whole dialogue spent, but not which message a voice call belonged to. Ledger records for STT, TTS and decision had no `message_id` (only LLM/tool records carried one), and `message_stats` covers LLM replies only — voice-path calls had no place in a per-message breakdown. There was no UI that joined a message with its statistic snapshot and its ledger call groups.
- **No visibility into the arbiter's reasoning.** `voice/ports.DecisionResult` / `ArbiterResult` carried only the parsed choice, confidence, probabilities and optional usage; the raw provider response and the metadata (`id`, `model`, `provider`, `refusal`) were discarded. When the arbiter chose `yield`/`continue`/`retort` — especially on a fallback (low confidence, refusal, invalid response, provider error) — the user could not see why.

Constraints carried over from ADR-0016: DDD boundaries and the consumer-port rule (`voice` imports no `conversation`/`settings`/`usage`; `usage` imports no other context); SQLite forward-only `STRICT` migrations; no new Go or npm dependency; stats tables text-free by default; Wails v3 bindings and mock parity; English UI, calm minimalism, keyboard accessible.

## Decision

### Owner-confirmed decisions (2026-12-26)

1. The Messages block is shown in **both** the profile views and the **Overall** view.
2. Decision-model calls are grouped **per interrupted assistant reply**, with one JSON block per decision call.
3. A decision accordion shows the **full model response JSON** plus the interrupted assistant message text in muted style.
4. The **full raw decision-model response JSON** (≤ 64 KiB, no prompt, state or message text) is stored locally in `usage_records.detail_json`; the privacy wording of ADR-0016 is amended accordingly.

### Attribution: `message_id` for every kind

`usage_records.message_id` is now filled for all metered kinds (it was already written for `llm`/`tool`):

| Kind | `message_id` | How |
|---|---|---|
| `llm`, `tool` | assistant reply | unchanged |
| `tts` | assistant reply whose text is being synthesized | `playbackRun.messageID` captured from `turn.messageID` when the playback worker starts; passed to every phrase's `SpeechUsageEntry` |
| `stt` | user message created from that transcript | deferred attribution: the usage entry of a successful non-empty transcript is held and bound when `DialogueStarted.UserMessageIDs` arrives (see below) |
| `decision` | interrupted assistant reply | `turn.messageID` captured when the arbiter starts; `""` when there is no active turn |
| STT empty transcript / failure | `""` (unattributed) | recorded immediately |

**Ownership changes (2026-12-27, [ADR-0023](0023-move-exchange-on-create-conversation.md)).** When `create_conversation` moves the active exchange to a new conversation, existing usage records carrying the moved message IDs are re-attributed to the destination by changing only `conversation_id` in the move transaction; `message_id` and every other field are preserved, and records are never duplicated. `UsageRepository.Append` resolves the current owner of each known message ID in its own write transaction; unattributed records stay in the origin.

**Deferred STT attribution.** `conversation/app` now sets `ReplyEvent.UserMessageIDs []domain.MessageID` on `ReplyStarted`, aligned with the sent texts (single message and batch). The bootstrap dialogue adapter maps it to `voice/ports.DialogueEvent.UserMessageIDs []string`. In `voice/app`:

- `startSTT` records failed STT calls immediately unattributed. A successful result is wrapped in an `sttUsageHold` and carried with the utterance (`pendingUtterance{text, usage}`; a `deferredSend` replaces the old `afterSettle func()`).
- A transcript that goes through the arbiter keeps the hold on `captureAttempt.sttUsage`; when the phrase is queued (`pending`) or sent, the hold travels with it to the turn's `heldUsage`.
- `handleReplyEvent` on `DialogueStarted` calls `bindTurnUsage(turn, ev.UserMessageIDs)`: the i-th held entry is released with `messageIDs[i]` (empty when missing).
- Every other path releases held entries **unattributed exactly once** (`sttUsageHold.release` guarded by `sync.Once`): arbiter disabled/fallback, cancelled/failed decision, state mismatch, send error / nil stream / superseded turn, turn failure/cancel/abandon before `started`, pending-queue overflow, `DisableMic`, `Stop`, and aborted deferred sends (`abortPendingSends`). A dropped or failed send therefore never loses the STT ledger record.

The `voice.interruption` event payload is unchanged (`{sessionId, conversationId, decision, transcript}`); the new detail travels only through the usage recorder.

### Decision answer snapshot and detail

**Ports (`voice/ports`).**

```go
// DecisionAnswerSnapshot is the parsed provider answer of one decision call.
type DecisionAnswerSnapshot struct {
    QuestionKey   string
    Choice        string
    Confidence    *float64
    Threshold     *float64
    Probabilities map[string]float64
    Refusal       string
    ResponseID    string
    Model         string
    Provider      string
    RawResponse   json.RawMessage // copy of the raw 2xx response body
}

type DecisionResult struct {
    // ... unchanged fields ...
    Answer *DecisionAnswerSnapshot // non-nil whenever a body was read and parsed
}

type ArbiterResult struct {
    Decision ArbiterDecision
    Usage    *DecisionTokenUsage
    Answer   *DecisionAnswerSnapshot
}
```

`DecisionResult.Answer` is non-nil whenever a response body was read and JSON-parsed — including partial answers, refusal, low confidence and invalid/unknown choices reported through the error; it is nil when no body was read or JSON parsing failed. `ArbiterResult.Answer` is propagated through **all** arbiter returns, including errors. The decisions adapter parses `id`, `model`, `provider`, the answer for the asked question key, `refusal` and the configured `threshold`, and keeps a copy of the raw response body. The arbiter wraps invalid-response errors with `voiceports.ErrInvalidDecisionResponse` (alongside its own `ErrInvalidResponse`) so the fallback reason can be classified. Fallback precedence: `cancelled` → `timeout` → `low_confidence` → `refused` → `invalid_response` → `rate_limited` → `unauthorized` → `invalid_request` → `provider_error`; `""` only when the model decision was applied unchanged.

**Decision detail.** `voice/app` builds a `voice/ports.DecisionDetail` for every arbiter call:

```go
type DecisionDetail struct {
    QuestionKey   string
    ModelChoice   string
    Confidence    *float64
    Threshold     *float64
    Probabilities map[string]float64
    Refusal       string
    ResponseID    string
    Model         string
    Provider      string
    Effective     string          // applied decision: yield|continue|retort
    Fallback      string          // "" or the fallback code above
    Response      json.RawMessage // raw provider response body
}
```

`Effective` is the decision actually applied (`normalizeArbiterResult`); `Fallback` is `""` when the model decision was applied, otherwise the fallback reason code. `SpeechUsageEntry` and `DecisionUsageEntry` gain `MessageID`; `DecisionUsageEntry` gains `Detail *DecisionDetail`. The bootstrap usage adapter copies `MessageID` and `Detail` into `usage/domain.Record`.

### Domain, service and UI API

**`usage/domain`.** `DecisionDetail` mirrors the port type with camelCase JSON tags (`questionKey`, `modelChoice`, `confidence`, `threshold`, `probabilities`, `refusal`, `responseId`, `model`, `provider`, `effective`, `fallback`, `response`); `Record` gains `Detail *DecisionDetail` (valid only on `kind=decision`). Validation (`ValidateRecord` → `validateDecisionDetail`) checks only what the ledger owns: `effective` is one of `yield`/`continue`/`retort`; `fallback` is empty or one of the fixed codes; `confidence`, `threshold` and each probability are finite (NaN/Inf rejected, negative/out-of-range accepted); `response` is valid JSON when present. Snapshots are stored **verbatim as untrusted provider values**: range checks on confidence/probabilities belong to the decisions adapter, and the ledger record must persist even when the provider sends odd values.

**Per-message report.** Pure functions in `usage/domain`:

- `MessageUsages(records []Record) MessageUsageReport` — groups records by `message_id` and by `(kind, profileId, model)`; records with an empty `message_id` go to `Unattributed`.
- `MessageUsagesForConversation(records []Record, knownMessageIDs []string) MessageUsageReport` — same, but records whose `message_id` is not among the conversation's message ids are folded into `Unattributed` before grouping, so totals, averages and decision ordering keep the `Summarize` math.
- Report types: `MessageUsageReport{Messages []MessageUsage, Unattributed []MessageKindUsage}`, `MessageUsage{MessageID, Groups []MessageKindUsage}`, `MessageKindUsage{Kind, ProfileID, Model, Calls, FailedCalls, CancelledCalls, Tokens, TokensKnown, TimeMs, AudioInMs, CharsIn, AudioOutMs, AvgTTFTMs *float64, Cost CostSummary, Decisions []DecisionCall}`, `DecisionCall{RecordID, OccurredAt, Outcome, DurationMs, Tokens, TokensKnown, CostMicros, Detail}`. Groups are sorted by `(kind, profileId, model)`; `Decisions` is ordered by `OccurredAt` then `RecordID`; tool records are excluded (as in `Summarize` profiles); the per-group accumulator is the same `profileAccum.add` used by `Summarize`, so units, cost and averages are identical.

**`usage/app.Service.MessageUsageDetails(ctx, conversationID, knownMessageIDs)`** returns `MessageUsageDetails{Report, Costs}` from one repository list read (domain grouping + `domain.MessageCosts`); `MessageCosts` remains as a separate wrapper over its own read, while the `usage/app.Service.MessageUsagesForConversation` wrapper was removed in the P0/P1 refactor (N5) — only the domain `MessageUsagesForConversation` remains and `MessageUsageDetails` calls it (arbitrary single-report reads would use `domain.MessageUsagesForConversation` or a new helper). **`UsageService.GetDialogueMessages(conversationID)`.** `UsageBackend` is `DialogueSummary` plus `MessageUsageDetails` (narrowed from the earlier `MessageUsagesForConversation`/`MessageCosts` pair; P0 refactor); `UsageService` has an optional `ConversationReader` (`GetConversation(ctx, domain.ConversationID) (domain.Conversation, error)`) set through `WithConversationReader(chatSvc)` in `internal/bootstrap/app.go`. The method parses the conversation id, reads the aggregate, passes its message ids as `knownMessageIDs` to `MessageUsageDetails`, and maps:

- `DialogueMessages{Messages []DialogueMessage, Unattributed []MessageKindUsage}` (both always non-nil);
- `DialogueMessage{MessageID, Role, Status, CreatedAt, Text, Reply *MessageStats, Groups []MessageKindUsage}` in conversation order (chronological); messages with neither reply stats nor metered groups are omitted;
- `MessageKindUsage`, `DecisionCall`, `DecisionDetail` (`responseJson` carries the raw provider JSON as a compact string); `Reply` is mapped through the shared `toMessageStats` with the cost breakdown from the same `MessageUsageDetails` snapshot so cost and stats parity with `ChatService` holds (`Reply` may be present even when the LLM ledger group is missing, e.g. legacy rows). `GetDialogueMessages` makes two ledger reads total: `DialogueSummary` for the overview and `MessageUsageDetails` for the Messages block; a ledger error in `MessageUsageDetails` fails the whole block (unlike `ChatService`, whose `WithMessageCosts` lookup stays best-effort with a warning and unset cost).

Generated bindings were regenerated with `wails3 generate bindings ./...`; `usageservice.js` exports `GetDialogueMessages` (bindings directory is gitignored).

### Storage

**Migration `00004_voice_message_attribution.sql`** (one column):

```sql
-- +goose Up
ALTER TABLE usage_records ADD COLUMN detail_json TEXT NULL;

-- +goose Down
ALTER TABLE usage_records DROP COLUMN detail_json;
```

`usage_records` stays `STRICT`; no new index; value validation lives in Go (`usage/domain.ValidateRecord`). `DROP COLUMN` is supported by the bundled SQLite 3.54.1 (`modernc.org/sqlite` v1.64). Migration tests cover a populated v3 → v4 upgrade, legacy rows reading `detail_json IS NULL`, new decision rows storing a detail snapshot, STRICT/CHECK/FK constraints, Down/Up round-trip, and down-to-zero.

**`usage_repository.go`** encodes `Record.Detail` to `detail_json` (NULL when nil) and decodes it on read into `usage/domain.DecisionDetail`; malformed JSON fails through the existing `sqlite.ErrCorruptData` path (domain validation runs on read). `message_id` persists for every kind unchanged in shape (the column already existed).

### Frontend

- **`features/chat/StatsMessagesBlock.tsx`** — a `SectionCard` titled **Messages** (icon `MessageSquare`, header count "N message(s)" once loaded). Each row is a collapsed accordion: `<button>` inside `<h4>` with `aria-expanded`, `aria-controls` (id from `useId`), chevron `aria-hidden`; the open body is `role="region"` with an accessible label. The header shows the message id on the left (mono, truncated, `title` with the full id) and the message's local sent date-time `YYYY-MM-DD HH:mm:ss` on the right (`<time dateTime>`). The body shows the message text (assistant text with known TTS sound tags stripped via `hideSoundTags`/`collectSoundTags`, raw text restored if stripping leaves it blank; failed/cancelled messages in muted style) and then one section per `(kind, profileId, model)` group with a `KindGlyph` + `formatModelRef` heading:
  - `llm` — exported `MessageStatsDetail` (`framed={false}`, `sectionHeadingLevel="h6"`) when the message has reply stats; otherwise compact group rows (Calls, Tokens, Avg TTFT, Time, Estimated cost, unpriced footnote, "Reply detail not recorded.").
  - `stt` — Requests (with outcome counts), Audio input, Time, Estimated cost + unpriced note.
  - `tts` — Phrases, Characters, Audio produced, First-audio latency, Time, Estimated cost + unpriced note.
  - `decision` — one item per `DecisionCall`: meta line (`recordId · occurredAt · outcome · duration · tokens · cost · Effective · Fallback` via `formatDecisionCallMeta`), parsed summary (`Model choice`, `Confidence` vs threshold, `Probabilities`, `Refusal`, `Model`, `Provider`, `Response ID`; hidden when all absent), and the raw response pretty-printed in a `<pre>` (`formatPrettyJson`, falls back to the raw string when it does not parse); "No provider response recorded for this call." when no response/decisions were stored. Group totals are shown only when no per-call records exist.
  - **Overall** lists every group of every message; a **profile view** filters groups by `(kind, profileId, model)` and shows the reply detail only when its `profileId`/`model` match the selected `llm` profile. Records without a message (or with an unknown id) appear under **Unattributed calls (N)** with the same per-group accordions. Open state is component-local (`Set<string>` keyed `message:<id>` / `unattributed:<kind>:<profileId>:<model>`). The block has isolated loading ("Loading messages…" with spinner, `role="status"`), error (`role="alert"` + Retry) and empty ("No messages with statistics in this scope yet.") states, so a failure of the message list never hides the summary.
- **`StatsPanel.tsx`** loads `getDialogueMessages(conversationId)` with its own request sequence counter, on open/conversation change and on the same 500 ms debounced refresh triggers as `getDialogueUsage`; it passes `messages`, `messagesLoading`, `messagesError`, `onMessagesRetry` to both views. Placement: after the cost footnotes in `StatsProfileView`, last in `StatsOverallView`.
- **`MessageStats.tsx`** extracts `MessageStatsDetail({stats, className, sectionHeadingLevel, framed})` without changing the bubble trigger (`MessageStats` keeps its local expanded state and framed default).
- **`statsFormat.ts`** adds `formatMessageDateTime`, `formatPrettyJson`, `formatDecisionCallMeta`.
- **`lib/backend.ts`** mirrors `MessageKindUsage`, `DecisionDetail`, `DecisionCall`, `DialogueMessage`, `DialogueMessages` and the `Backend.getDialogueMessages` method; **`wailsBackend.ts`** normalizes the payload and throws an actionable error when the binding is missing (`wails3 generate bindings`); **`mockBackend.ts`** keeps mock seed data, live voice attribution and decision details in parity with the backend. No new dependencies; the block ships inside the existing lazy `StatsPanel` chunk.

### Privacy (amends ADR-0016)

- `usage_records` and `message_stats` remain text-free: no message text, no prompt, no model state, no audio. Message text shown in the Messages block comes from the `messages` table through `GetDialogueMessages`, not from stats tables.
- `usage_records.detail_json` stores the decision-model **provider response body** verbatim (bounded by the decisions adapter's 64 KiB response body limit), plus the parsed answer fields and the applied decision/fallback code. The request (prompt, question instructions, state, conversation context, transcript) is never stored. Data stays in the local SQLite file; deleting a conversation cascades its ledger rows (including `detail_json`).

## Alternatives considered

| Alternative | Verdict |
|---|---|
| Build per-message statistics in the frontend from `getDialogueUsage` + messages | Rejected: the ledger has no per-message breakdown; grouping, averaging and cost rules would be duplicated in `ui`/frontend, violating "no business rules in `ui`" |
| Extend `message_stats`/`MessageStats` with STT/TTS/decision fields | Rejected: voice calls have no `message_stats` row (TTS phrases, STT attempts and decision calls are ledger records, often several per message); the ledger is the single source |
| Match STT usage to user messages by timestamp or transcript text | Rejected: inexact and fragile; the deferred hold keyed on `DialogueStarted.UserMessageIDs` gives exact id attribution with one small trade-off (see Residual risks) |
| Record decision detail only for successful calls | Rejected: fallbacks (low confidence, refusal, invalid response, provider error) are exactly when the raw response explains the outcome |
| Separate `decision_details` table | Rejected: one nullable `detail_json` column on `usage_records` needs no join, no new index and no extra write; only decision records carry it |
| Range-validate confidence/probabilities in `usage/domain` | Rejected: provider values are untrusted and the ledger record must always persist; the domain only requires finite numbers, range validation stays in the decisions adapter |
| Store one aggregated JSON blob per decision group | Rejected: the owner asked for one JSON block per decision call on the interrupted reply (ordering by occurredAt, record id) |
| Render per-message stats inline in `MessageBubble` only | Rejected: the bubble shows one reply's LLM snapshot; voice calls and decision explanation belong in the dialogue statistics panel alongside the Overall/profile totals |

## Consequences

- Easier: a message in the panel now shows its text, every metered call attributed to it (LLM, STT, TTS, decision) and, for decisions, why the arbiter answered as it did; unattributed calls are visible instead of silently excluded; per-message numbers use the same math as Overall/profile totals.
- Harder: `voice/app` gained a deferred STT usage hold and `deferredSend` plumbing (replacing `afterSettle`), `ReplyEvent`/`DialogueEvent` gained `UserMessageIDs`, `voice/ports` grew `DecisionAnswerSnapshot`/`DecisionDetail` and the arbiter/decisions adapters wrapper errors, `usage/domain` grew the report types, `ui.UsageService` gained a conversation reader option and a new bound method, one migration, a new frontend block and DTO normalization.
- Trade-offs accepted: STT usage for a successful transcript is recorded only when the user message id is known or the utterance is abandoned (so a crash in that window loses that one STT ledger record, whereas previously it was recorded immediately); the deferred STT record's `occurred_at` is the release time; snapshots are stored verbatim and may contain out-of-range provider percentages; decision response JSON is stored locally (bounded, text from the provider's answer only).
- Implemented (2026-12-26); ADR-0010 and ADR-0016 carry "Amended by ADR-0020" notes; product decision 35 records the owner confirmations.

## Testing

Frontend has no Vitest/DOM runner (the built-in `node:test` suite covers the pure settings/stats/chat store modules, not the Messages block; the block is covered by `tsc`/lint/build and manual checks only). Go coverage:

- `adapters/decision/decisions`: `TestDecisionModelAnswerSnapshot` (success, refusal, low confidence, missing/invalid answer, unknown choice, raw body copy, threshold/id/model/provider), `TestDecisionModelAnswerNilWhenBodyNotParsed`, `TestDecisionInvalidAnswerDetailPersistsInUsageRecord`.
- `adapters/arbiter/decision`: `TestDecidePropagatesAnswer` (answer propagated on success and on every error path; invalid response wraps `ErrInvalidDecisionResponse`).
- `usage/domain`: `TestDecisionDetailValidation` (effective/fallback enum, finite numbers, valid JSON response, detail on non-decision rejected), `TestMessageUsages`, `TestMessageUsagesEmpty`, `TestMessageUsagesForConversation` (unknown/empty ids → Unattributed), `TestMessageUsagesMatchesSummarizeProfiles` (same math as `Summarize`).
- `usage/app`: `MessageUsageDetails` tests (`TestServiceMessageUsageDetailsMatchesSeparatePaths`, `TestServiceMessageUsageDetails`, `TestServiceMessageUsageDetailsSnapshotIsConsistent` — one read for report + costs); the separate `MessageUsagesForConversation` app wrapper was removed (N5; domain function still tested under `usage/domain`).
- `adapters/persistence/sqlite`: `usage_repository_test.go` (`TestUsageRepositoryDecisionDetailRoundTrip`, `TestUsageRepositoryOutOfRangeDecisionDetailPersists`, `TestUsageRepositoryLegacyNullDetailAndUnknownFields`), migration tests in `migration_voice_message_attribution_test.go` (`TestMigrateFromV3ToV4PreservesData`, `TestUsageRecordsV4ConstraintsStillEnforced`, `TestMigrateV4DownAndUpAgain`), updated `db_test.go`/`migration_dialogue_stats_test.go` version expectations.
- `internal/bootstrap`: `TestUsageAdapterVoiceAttributionAndDecisionDetail`.
- `internal/conversation/app`: `TestReplyStartedCarriesUserMessageIDs`.
- `internal/voice/app`: `usage_test.go` deferred-attribution tests (`TestSTTUsageBindTurnAlignment`, `TestPendingSTTUsageFlushedUnattributedOnDisableMicAndStop`, `TestSTTUsageFlushedUnattributedOnSendError`, `TestSTTUsageFlushedUnattributedWhenTurnCanceledBeforeStarted`, `TestPendingSTTUsageQueueOverflowDropsUnattributed`, `TestDeferredSendAbortedOnStopRecordsPendingSTTOnce`, `TestBargeInContinueBatchAttributesPendingSTTUsage`), `TestBuildDecisionDetailCopiesAnswer`, `TestDecisionFallbackMapping`, `TestArbiterDecisionUsageDetailAndAttribution`.
- `internal/ui`: `TestUsageServiceGetDialogueMessages`, `TestUsageServiceGetDialogueMessagesMovesOrphanToUnattributed`, `TestUsageServiceGetDialogueMessagesEmptyAndErrors`, `TestUsageServiceGetDialogueMessagesSingleReadSnapshot` (mapping, message order/omission, reply cost parity, single `MessageUsageDetails` read, ledger error fails the block, unavailable reader, invalid id).

## Implementation notes (2026-12-26)

- `DecisionDetail.ResponseJSON` in the UI DTO is a compact raw string (`string(detail.Response)`); the frontend pretty-prints it with `formatPrettyJson` and falls back to the raw string when parsing fails.
- `voice/app` builds the detail inside `startArbiter`'s goroutine from `ArbiterResult.Answer` and the error; `DecisionDetail` is omitted only when `Answer` is nil (no body read) — `Effective`/`Fallback` are always present.
- `usage/domain.Summarize` and the per-message report share `profileAccum.add`; `Summarize` output is unchanged.
- `ui.UsageService.GetDialogueMessages` returns the messages in conversation order; `usage/domain` orders its message buckets by message id, which the UI does not rely on.
- P0 refactor: `usage/app.Service.MessageUsageDetails` returns the per-message report and `MessageCosts` from one ledger read; `UsageBackend` is narrowed to `DialogueSummary` + `MessageUsageDetails`, so `GetDialogueMessages` makes one ledger read and a ledger error fails the whole Messages block (the separate `ChatService` `WithMessageCosts` lookup stays best-effort). P1/N5 refactor: the `usage/app.Service.MessageUsagesForConversation` wrapper was removed; the domain function stays and is used only through `MessageUsageDetails`.
- The Messages block is placed last in the Overall view and after the cost footnotes in the profile view; the block is keyed per profile in `StatsProfileView`. The accordion list is bounded in a scrollable sub-panel (`max-h-80` ≈ 320 px, `overflow-y-auto overscroll-contain rounded-md border bg-background/40 p-1.5 pr-2`); the card header, loading/error/empty states and the Unattributed calls section stay outside it.

## Residual risks and limitations

- **Crash between STT completion and bind/flush** loses that STT ledger record (inherent to deferred attribution; previously recorded immediately). Normal paths flush exactly once (bind on `DialogueStarted`, or unattributed on drop/error/cancel/overflow/DisableMic/Stop/aborted deferred send).
- **Deferred STT `occurred_at`** is the release time, not the transcription completion time — accounting totals are unaffected, but ordering within the ledger (and the per-message `Decisions` order, which uses `occurred_at, id`) can differ slightly from wall-clock order.
- **`detail_json` on summary reads**: `ListByConversation` decodes `detail_json` on every read; bounded by the 64 KiB adapter cap per decision call and acceptable for one dialogue's ledger. If the ledger grows large, split the detail column behind a separate query (the ADR-0016 P2 note about ledger growth applies).
- **Verbatim snapshots**: provider values are stored and shown as sent; a provider returning confidence outside 0..1 or negative probabilities displays out-of-range percentages (non-finite values are rejected at validation and filtered in the UI).
- **Privacy wording**: `usage_records`/`message_stats` remain text-free, but `usage_records.detail_json` stores the raw decision-model response body locally (no prompt/state/message text; bounded by the 64 KiB response cap). Message text is served from `messages` via the API, not stored in stats tables.
- **Unattributed calls**: STT empty/failed attempts and decision calls with no active turn appear under **Unattributed calls (N)**, not under a message.
- **Bindings**: the frontend requires regenerated bindings containing `UsageService.GetDialogueMessages`; a stale binding fails with an actionable error in `wailsBackend.ts`.
- **Frontend tests**: none covering the block (component/Vitest tests planned; the `node:test` suite covers only the pure store modules: `settingsSave`, `settingsDraft`, `statsResource`, `replyEvent`, `chatVoiceCoordinator`); the block is Go-tested end-to-end through `ui.UsageService` but its rendering and formatting helpers (`formatPrettyJson`, `formatMessageDateTime`, `formatDecisionCallMeta`) are unverified by automated UI tests.

See [ADR-0010](0010-decision-model-arbiter.md), [ADR-0016](0016-dialogue-statistics.md),
[contexts.md](../architecture/contexts.md), [ports.md](../architecture/ports.md),
[persistence.md](../architecture/persistence.md), [overview.md](../architecture/overview.md),
[project-structure.md](../architecture/project-structure.md), [frontend.md](../standards/frontend.md),
[testing.md](../standards/testing.md), [ui-ux.md](../design/ui-ux.md),
[product-decisions.md](../product-decisions.md).
