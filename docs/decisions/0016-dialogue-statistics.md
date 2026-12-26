# ADR-0016: Dialogue Statistics — Metrics, Metering Ledger, Cost Estimates, Persistence and UI

Status: Accepted (2026-12-24); implemented (2026-12-24); amended 2026-12-24 (statistics panel UI revamp: shadcn Charts + `recharts` dependency, lazy-loaded panel, resizable session-only width); amended 2026-12-26 by [ADR-0020](0020-per-message-statistics.md) (per-message statistics: `message_id` for all kinds, `usage_records.detail_json` decision response snapshot, privacy wording extended)
Date: 2026-12-24
Deciders: owner

Relates to: [ADR-0002](0002-modular-monolith-ddd.md), [ADR-0006](0006-app-tools.md), [ADR-0009](0009-profiles-and-secrets.md), [ADR-0010](0010-decision-model-arbiter.md), [ADR-0011](0011-streaming-tts.md), [ADR-0014](0014-llm-context-budget.md), product decisions 3, 11, 12, 25, 27, 28; recorded as product decisions 29–31.

The decision covers per-reply statistics, a metering ledger for LLM, tool, decision-model, STT and TTS calls, an estimated cost from optional per-profile USD prices, and the statistics UI: a hover/focus meta line with click-expanded detail under assistant replies, a collapsible right-hand dialogue statistics panel with an Overall view and per-profile views, and a compact context-occupancy ring near the composer. File paths and symbols in the Context section describe the code at the time of the decision (2026-12-24); the Implementation notes section records where the shipped code extends or differs from this design.

## Context

Lily is a desktop chat app (Wails v3 + Go modular monolith). Text and voice turns both produce
assistant replies through `conversation/app` → `conversation/ports.ChatModel` →
`adapters/llm/openai`; voice additionally calls STT, TTS and an optional decision-model arbiter.
Today the metering data is partly present and then dropped:

- `internal/conversation/ports/ports.go` — `TokenUsage{PromptTokens, CompletionTokens,
  TotalTokens}`, `ChatChunk.Usage *TokenUsage`, `ChatChunk.FinishReason`.
- `adapters/llm/openai/sse.go` — `completionDTO.Usage` maps the three totals into
  `ports.TokenUsage`. `requestDTO` in `adapters/llm/openai/openai.go` has **no `stream_options`**,
  so providers are never asked to include usage in streaming; provider extras
  (`prompt_tokens_details.cached_tokens`, `completion_tokens_details.reasoning_tokens`,
  Anthropic-style `cache_read_input_tokens`/`cache_creation_input_tokens`, DeepSeek
  `prompt_cache_hit_tokens`) are ignored.
- `internal/conversation/domain/conversation.go` — `Message` is `{id, role, content, status,
  createdAt, updatedAt}`; terminal messages never change again. `Conversation` is the aggregate.
- `internal/conversation/app/service.go` — `runGeneration` runs an agentic loop of
  `streamRound` (one `ChatModel.Stream` + `Recv` loop = one model "step") with up to
  `maxToolRounds = 4` tool rounds; `executeTool` executes `ports.ToolCall`s through
  `ToolRegistry`. Tool calls/results are transient; only the final text is stored. No request
  timing, first-token timing or tool timing is measured. Terminal events: `ReplyDone`,
  `ReplyFailed`, `ReplyCancelled` (`ReplyEvent`) delivered over `ReplyStream` → `ui.ChatService.pump`.
- `internal/conversation/app/history_budget.go` — `planRequestBudget` type-asserts the model to
  `ports.ContextWindowReporter` (`ContextWindowTokens() int`, 0 = unset) and trims history to the
  profile's `context_window` param.
- Profiles: `ProfileCatalog` (`settings/domain/profile.go`, `profiles.json`) holds engine
  profiles (`llm`/`stt`/`tts`/`decision`) with schema-driven `Params`; each engine descriptor
  declares `ParamSpec`s (`internal/engines/params.go`: string/number/integer/boolean/enum with
  min/max/step/default). `settings/app.Service.GetProfile(ctx, kind, id)` returns the profile
  (model, params). `ProfileForm` renders any descriptor param automatically; empty
  number/integer fields are omitted on save (ADR-0014).
- Engines/adapters: `adapters/llm/openai` (ChatModel, `ContextWindowReporter`), `adapters/stt/openai`
  (Transcriber), `adapters/tts/openai` + `adapters/tts/omnivoice` (Synthesizer, omnivoice
  streams PCM), `adapters/decision/decisions` (`POST {endpoint}/decisions`; the response DTO has
  no usage field).
- Voice (`internal/voice/app`, `turn.go`/`bargein.go`): `startSTT` measures `attempt.elapsed`
  and knows `attempt.audioDuration`; `transcribe` resolves the active STT profile id;
  `runPlaybackWorker`/`playStreamingPhrase` synthesize phrase by phrase with the active TTS
  profile (the streaming loop's wall time is dominated by playback backpressure, but the first
  audio chunk time is honest); `startArbiter` calls `arbiter.Decide` with the decision profile
  id from `ArbiterConfig` and a 1.2 s/3 s timeout. `voice/app` knows its target
  `s.conversationID` and each turn's `turn.conversationID`.
- Import rules ([contexts.md](../architecture/contexts.md), enforced by depguard in `.golangci.yml`):
  domains import stdlib/uuid/`internal/engines` only; `voice` must not import `conversation` or
  `settings` (adapters to other contexts live in `internal/bootstrap`, e.g. `dialogue.go`);
  `conversation` must not import `voice`/`settings`/`platform`/`adapters`/`ui`; `adapters/*`
  must not import `ui`, `bootstrap` or app packages; `ui` is a thin mapping layer allowed to
  import app services, ports and value types; `bootstrap` is the only place that knows everyone.
  There is no generic "shared value types" package except `internal/engines` and
  `internal/audio`.
- Persistence: SQLite (sqlx + goose), migrations `00001_init.sql` (`conversations`, `messages`,
  `channel_bindings`), `00002_voice_event_spool.sql`; `adapters/persistence/sqlite/
  conversation_repository.go` maps rows ↔ `RestoreMessage`/`RestoreConversation`.
- UI: `frontend/src/app/App.tsx` = `flex h-dvh`: `<AppSidebar/>` (fixed `w-72`) + `<main
  className="min-w-0 flex-1">` rendering `ChatScreen` (`flex h-full flex-col`: header with
  `VoiceIndicator` + `StreamingIndicator` / `ErrorBanner` / `MessageList` / `Composer` with
  `MicButton` + `Textarea` + send button) or `SettingsScreen`. `MessageBubble.tsx` shows caption
  + bubble + inline failed/cancelled captions. `stores/chatStore.ts` (`applyReplyEvent`),
  `stores/uiStore.ts` (`screen`, `theme` persisted in localStorage `lily.theme`),
  `lib/backend.ts` (DTO mirrors), `lib/wailsBackend.ts` (`import.meta.glob` masks for
  chatservice/settingsservice/profilesservice/voiceservice + `Events.On`),
  `lib/mockBackend.ts` (parity mock). `Settings → Engine profiles` renders descriptor params.

Scope agreed with the owner: cost estimation is in scope; per-message meta appears on
hover/focus with click-expanded detail; whole-dialogue statistics live in a collapsible right
sidebar panel; detail includes cached/reasoning rows and per-tool breakdown; stats are shown for
failed/cancelled replies too; a compact context-occupancy indicator (token count in thousands +
small ring with %) is shown in the chat UI and opens the detail; voice-path stats (STT, TTS,
decision-model arbiter) are included, with a per-profile filter and an "Overall" mode summing
the dialogue; per-step data is stored now.

### Constraints

- DDD modular monolith with the import rules above; new cross-context interaction only through
  consumer ports implemented in `internal/bootstrap`.
- SQLite via sqlx + goose, forward-only `STRICT` migrations, unix-ms timestamps.
- No new dependency (no chart library, no tokenizer, no price table service) — **amended 2026-12-24** for the statistics panel UI only: owner approved `recharts` + the copied shadcn Charts component (see Amendment below); no tokenizer, no price-table service.
- Wails v3 JS bindings; DTOs mirrored in `packages.ts`-style `lib/backend.ts`; mock parity.
- UI English, calm minimalism, no dashboards by default, no modals; keyboard accessible.
- Windows-first; prices in one currency (see Cost estimation); privacy: local only, no telemetry,
  no message text in stats or logs.

### Research summary — how harnesses do it

| System | What they show | Practices adopted |
|---|---|---|
| Claude Code ecosystem | input / output / cache-write / cache-read tokens, cache hit rate, TTFT, output tok/s (tool gaps and idle excluded), cost from a client-side price table ("unpriced" when unknown), session/window totals, per-turn breakdown, "where time went" (model vs tools vs waiting), tool-call count, **context-usage indicator** (tokens used vs window, % ring/bar near the input) | cache read/write separated from prompt; tok/s excludes tool wait; cost is an estimate and may be unpriced; time split model/tools/other; context occupancy shown compactly near the composer |
| Codex | session stats (turns, steps, model time, tool time, avg TTFT, output speed), token usage (total, cache hit rate, uncached/cached input, output), current context-window usage | TPS = output tokens ÷ step decode window; context occupancy from the last request |
| OpenCode plugins | per-session decode and prefill t/s, TTFT, wall/active/waiting split, model requests, tool calls by name, input/output/reasoning-in-output/cache-read tokens, sub-agent breakdown, context size | tool breakdown by name; reasoning is a subset of output; requests = model calls |
| Cline | token/cost per task, cache effectiveness, tool usage mix, latency (TTFT, duration), provider errors | failed calls are tracked alongside successful ones |

Definitions adopted (stated precisely in the metric catalog and edge cases below):

- **TTFT** = request start → first streamed output unit (text delta or tool-call delta for LLM;
  first non-empty audio chunk for streaming TTS; whole clip for one-shot TTS; none for STT).
- **Decode tok/s** = Σ output tokens ÷ Σ decode time (weighted across steps, not the mean of
  per-step rates); excludes tool waiting and user idle.
- **Prompt (input) tokens** and **completion (output) tokens** = what the provider reports;
  cached read, cache write and reasoning are shown as subsets, never added on top.
- **Cost** is an estimate computed from user-entered prices; unpriced = unknown (not $0).
- **Missing data is hidden or shown as "—", never as 0.** Failed/cancelled calls still count
  what was reported/observed.

## Decision

**Resolved owner choices (2026-12-24):**

- **Currency — USD only.** Price params and display use USD (`$`): providers quote prices in USD,
  and Overall sums require a single currency. A future currency label/display change is P2 only —
  no conversion, not in P1.
- **Pricing units — P1.** STT is priced in USD per audio minute; TTS in USD per 1M input
  characters (OpenAI style); LLM and decision models in USD per 1M tokens. TTS audio-minute
  pricing is P2.
- **Statistics panel state.** The right panel is collapsed by default on every start; its open
  state (`statsPanelOpen`) lives in `uiStore` for the session only and is not persisted to
  `localStorage`. Clicking the context-occupancy ring opens the panel with Overall selected.

### Usage context and metering ledger

A new supporting context `usage` with an append-only metering ledger
(`internal/usage/{domain,app,ports}`):

- `usage/domain` — `UsageRecord` VO (append-only, immutable), `Kind` (`llm`, `tool`, `decision`,
  `stt`, `tts`), quantities (tokens / audio duration / characters), timings, outcome, price
  snapshot + cost in micro-USD, `DialogueSummary`/`Overall`/`ProfileTotals` pure aggregation and
  formatting-ready numbers. Imports stdlib + `internal/engines` (allowed shared value types).
- `usage/ports` — `UsageRepository` (`Append`, `ListByConversation`), implemented by
  `adapters/persistence/sqlite` (`usage_repository.go`, table `usage_records`).
- `usage/app` — `Service`: `Record(ctx, []domain.UsageRecord) error`,
  `DialogueSummary(ctx, conversationID) (domain.DialogueSummary, error)`.
- Consumers declare small ports they call (ports are declared by the consumer, contracts rule 3):
  - `conversation/ports.UsageRecorder` — `RecordUsage(ctx, []UsageEntry)` (LLM steps + tool steps
    of one reply, batched at the terminal transition).
  - `voice/ports.UsageRecorder` — `RecordSpeechUsage(ctx, SpeechUsageEntry)` and
    `RecordDecisionUsage(ctx, DecisionUsageEntry)` (one call each).
  - Both are implemented by one adapter in `internal/bootstrap` (`usage_adapter.go`), which
    maps entries to `usage/domain.UsageRecord`, resolves the profile's model name and price
    snapshot via `settings/app.GetProfile` + `engines.ParsePricing`, and calls `usage/app.Record`.
  - `conversation`/`voice` never import `usage`; `usage` imports neither.
- `message_stats` (owned by `conversation`) remains the **per-reply detail snapshot** for the
  bubble/detail panel (steps incl. tool steps, TTFT, per-step usage, window). LLM/tool numbers
  are therefore stored twice (reply detail + ledger) — a deliberate denormalization:
  `message_stats` answers "what did this reply cost", the ledger answers "what did this dialogue
  spend, by profile and kind". Both are written by `conversation/app` in the same finalize path
  from one stats builder.
- `ui` imports `usage/app` (rule 9 exception already allows app services) for the new
  `UsageService`; depguard gets a `usage-boundaries` rule (usage must not import
  conversation/voice/settings/adapters/platform/ui) and `conversation-boundaries`/
  `voice-boundaries` additionally deny `internal/usage` (ports only).

### Ports and events

- **Reply stats**: attach `Stats *domain.ReplyStats` to the existing terminal `ReplyEvent`s
  (`ReplyDone`, `ReplyFailed`, `ReplyCancelled`) — no new event kind, no re-fetch for text
  turns (voice turns already reconcile via `getConversation`).
- **Voice usage**: recorded by `voice/app` through `voice/ports.UsageRecorder` at the call site
  (STT goroutine, TTS worker, arbiter goroutine); no new presentation events. The panel
  refreshes on existing terminal/voice events and on open.
- **Reads**: one new bound service `UsageService.GetDialogueUsage(conversationID)` returning
  both Overall and per-profile aggregates computed in `usage/domain`; no filtering logic in
  the frontend (selector just switches between precomputed entries).

Package plan: `internal/usage/{domain,app,ports}`, `adapters/persistence/sqlite/usage_repository.go`,
`internal/bootstrap/usage_adapter.go`, `internal/ui/usage_service.go`, frontend
`features/chat/{MessageStats,StatsPanel,ContextIndicator}.tsx` + `statsFormat.ts`.

### Metric catalog

#### (a) Per assistant reply (`message_stats`, shown in the hover meta + detail)

| Group | Metric | Definition | Source | Exactness |
|---|---|---|---|---|
| Tokens | Prompt (input) | Σ provider `prompt_tokens` over the reply's model steps (includes cached read and cache write; each tool round re-sends the whole prompt, so this is real input spend) | provider usage | reported |
| | Completion (output) | Σ provider `completion_tokens` (includes reasoning when the provider counts it there) | provider usage | reported |
| | Cached prompt | Σ cached-read tokens (subset of prompt): `prompt_tokens_details.cached_tokens`, DeepSeek `prompt_cache_hit_tokens`, Anthropic-compat `cache_read_input_tokens` | provider usage | reported; 0 = not reported |
| | Cache write | Σ `cache_creation_input_tokens` (Anthropic-compat) | provider usage | reported; 0 = not reported |
| | Reasoning | Σ `completion_tokens_details.reasoning_tokens` (subset of completion) | provider usage | reported; 0 = not reported |
| | Total | Σ prompt + Σ completion (provider `total_tokens` not trusted) | derived | reported |
| | Cache hit rate | cached ÷ prompt | derived | only if prompt > 0 and cached reported |
| Speed | TTFT | first model step: `model.Stream` start → first chunk with non-empty `TextDelta` or `ToolCalls` | measured (app clock) | observed (includes network) |
| | Decode time | Σ over model steps with output tokens of (duration − TTFT) | measured | observed |
| | Decode tok/s | Σ output tokens ÷ Σ decode time (weighted) | derived | only when both known |
| Time | Model time | Σ wall duration of model steps (request start → stream terminal/EOF) | measured | observed |
| | Tool time | Σ local tool execution durations | measured | observed |
| | Wall | `message.updatedAt − message.createdAt` (already stored) | derived | observed |
| | Other | `max(0, wall − model − tool)` (queueing, persistence, scheduling) | derived | observed |
| Calls | Model calls (steps); tool calls by name `{name, count, failed, totalMs}` | counted/measured | exact |
| Context | Occupancy | last model step's `prompt + completion` tokens vs the `ContextWindowReporter` window captured at request time (stored per reply; `0` = unset) | stored | reported / configured |
| Cost | Estimated cost | `usage` record(s) of this reply's model steps, priced with the price snapshot at request time (see Cost estimation); unpriced → hidden/"—" | derived | **estimated** |
| Attribution | Model display name, LLM profile id | snapshot at reply time | adapter `ModelReporter`, `profile.LLMProfile` | exact |

Per-step data (stored, shown summarised as step count; timeline is P2): `model` steps
(`duration`, `TTFT`, usage, `usageKnown`, `finishReason`, `failed`) and `tool` steps (`tool`,
`duration`, `failed`) in execution order.

#### (b) Per metered call — the ledger (`usage_records`)

One record per metered engine call; the ledger is the single source for dialogue totals and
profile filtering. Records carry `kind`, `conversationId`, `messageId` (LLM/tool only),
`sessionId` (voice calls), `profileId`, `model` (snapshot), `tool` (tool kind), `outcome`
(`ok`/`failed`/`cancelled`), `occurredAt`, `durationMs`, `ttftMs` (nullable), quantities,
pricing snapshot, `costMicros` (nullable).

| Kind | Emitted per | Quantities | Timings | Billable unit | Cost |
|---|---|---|---|---|---|
| `llm` | each model step (`streamRound`) | prompt, completion, total, cached, cacheWrite, reasoning (all known/unknown together) | duration, TTFT | 1M tokens | `uncached_in·P_in + cached·P_cacheRead + cacheWrite·P_cacheWrite + completion·P_out` |
| `tool` | each local tool execution (`executeTool`) incl. unknown-tool/invalid-args errors | none | duration | not billable | not applicable (excluded from priced/unpriced counts) |
| `decision` | each arbiter `Decide` call (`startArbiter`) | tokens only if the decision provider returns `usage` (optional); otherwise unknown | duration | 1M tokens | only when tokens are reported and prices set |
| `stt` | each transcription request (`startSTT`, incl. empty transcript and failures) | audio input duration (ms) | duration (elapsed) | audio minute | `audioMs/60000 · P_minute` |
| `tts` | each phrase synthesis (`runPlaybackWorker` / `playStreamingPhrase`, one-shot and streamed) | input characters (phrase rune count), audio produced (ms) | streaming: TTFT (first non-empty audio chunk); one-shot: duration (= TTFT); streaming total duration is playback-paced and **not** reported as synthesis speed | 1M characters | `chars · P_mchar` |

Notes: tool kind is recorded so Overall has tool counts/times from one source and needs no
second query; tools are never counted as unpriced. STT/TTS/decision calls are recorded even
when they fail or are cancelled (outcome + observed duration/quantities; a cancelled TTS
phrase still has its characters — the billed unit where per-character pricing applies).
`reasoning` is never priced separately (it is within completion tokens).

#### (c) Dialogue views (right panel)

- **Overall** (`DialogueSummary.Overall`, all records of the conversation):
  - **Estimated total cost** (USD): sum of priced `costMicros` (`~$0.0183`), plus
    `PricedCalls` / `UnpricedCalls`; "Not priced" when `PricedCalls == 0`; a note
    `N billable calls not priced` when `UnpricedCalls > 0`. Overall cost never claims to be
    complete when some billable calls are unpriced.
  - **Tokens (LLM)**: prompt/completion/cached/reasoning/total, cache hit %, decode tok/s
    (weighted), TTFT (average TTFT over LLM steps and weighted decode tok/s over `llm` records).
    **Decision tokens** are a separate row (`Decision calls: N · tokens: known/unknown`),
    because a decision model is a different model with different prices; LLM and decision tokens
    stay two rows to remain unambiguous and are not summed into one row.
  - **Voice**: STT requests, audio input (`1m 12s`), STT time; TTS phrases, characters,
    audio produced, first-audio latency; arbiter calls, arbiter time (tokens if reported).
  - **Counts**: LLM model calls, tool calls (and failed), STT requests, TTS phrases, decision
    calls, failed/cancelled calls.
  - **Time split**: LLM model time, tool time, STT time, TTS first-audio time, decision time
    (sum of observed durations; nothing invented for gaps).
  - **Models**: distinct `(kind, profileId, model)` snapshots.
  - Units that are not comparable are never added: tokens, audio seconds and characters are
    listed per kind; cost is the only universal sum. Money total + per-kind breakdown is the
    honest "Overall".
- **Profile view** (a selector entry per distinct `(kind, profileId, model)` present in the
  dialogue's records, label e.g. `LLM · openai-main · gpt-4o-mini`, `STT · whisper`, `TTS ·
  omnivoice`, `Decision · jev-arbiter`): a profile has exactly one engine type, so its view is
  always single-kind: tokens/speed/time/cost for `llm` and `decision`; requests/audio
  minutes/latency/cost for `stt`; phrases/characters/audio produced/first-audio latency/cost
  for `tts`. A model rename or price edit creates a new entry (snapshot semantics); a deleted
  profile still appears from its records.
- **Scope**: `conversationId` — every record attributed to the conversation. LLM and tool
  records carry the conversation + message id; STT/decision records carry the voice session's
  target conversation at call start; TTS records carry the reply's `turn.conversationID`
  (so phrases of a reply that created a new conversation stay with the origin conversation).
  Records exist only inside a conversation (voice calls always have a target conversation;
  `EnableMic(conversationID)` requires it) — no "unassigned" bucket in P1. Voice sessions
  are therefore linked to a dialogue through attribution, without `voice` importing
  `conversation`.

#### (d) Formatting (frontend, one module `features/chat/statsFormat.ts`)

Tokens `512`, `1.2k`, `12.4k`, `1.2M`; durations `850 ms` / `2.1 s` / `1m 12s`; speed
`42.3 tok/s`; percent integer `16%`; cost: USD, `$0.0042` (4 decimals under $1), `$1.23`
(2 decimals otherwise, half-up), `~` prefix + "Estimated" label; audio minutes for STT
displayed as `1m 12s`. Rounding is display-only; storage is integer micro-USD and integer ms.

### Cost estimation

**Source**: optional price params on the engine profile, entered in Settings → Engine
profiles (the existing schema-driven `ProfileForm` renders them under "Engine parameters"; no
new screen). They are appended to each engine descriptor's `Params` from a shared helper in
`internal/engines/pricing.go` (`TokenPriceSpecs()`, `AudioPriceSpecs()`, `TextPriceSpecs()`,
`ParsePricing(raw json.RawMessage)`), so validation (`ValidateParams`) and the profile form
pick them up automatically; adapters ignore unknown params (existing structs) and old
profiles without prices stay valid.

| Engine type | Param key | Label / Help | Kind | Range |
|---|---|---|---|---|
| llm, decision | `price_input_per_mtok` | "Input price (USD / 1M tokens)"; "Leave empty if you do not know the price; unpriced calls show no cost." | number, not required | min 0 |
| llm, decision | `price_output_per_mtok` | "Output price (USD / 1M tokens)" | number | min 0 |
| llm | `price_cached_input_per_mtok` | "Cached input price (USD / 1M tokens)"; "Optional; empty = same as input price." | number | min 0 |
| llm | `price_cache_write_per_mtok` | "Cache write price (USD / 1M tokens)"; "Optional; empty = same as input price." | number | min 0 |
| stt | `price_per_minute` | "Price (USD / audio minute)" | number | min 0 |
| tts | `price_per_mchar` | "Price (USD / 1M input characters)" | number | min 0 |

- **Currency**: USD only, fixed (single currency is required for Overall sums). All params are
  USD; help text and the panel state "USD". A future currency label/display change is P2 only
  (no conversion, not in P1).
- **Semantics of unset vs 0**: param absent/empty → unpriced (cost unknown); explicit `0` →
  free (cost $0.00 is a real, priced estimate — e.g. local `omnivoice` / local LLM).
- **Cost per call** (integer micro-USD, `1e6 micros = $1`):
  - LLM/decision (tokens): `micros = round((prompt − cached − cacheWrite) × P_in + cached ×
    P_cachedRead + cacheWrite × P_cacheWrite + completion × P_out)` where prices are USD per
    1M tokens (the algebra cancels the 1e6, so `tokens × price-per-MTok` is already micro-USD;
    `P_cachedRead`/`P_cacheWrite` default to `P_in` when unset). Cost is **known** when every
    component with nonzero tokens has a price (i.e. `P_in` and `P_out` if there are uncached
    input/output tokens); otherwise the record is unpriced (cost `NULL`).
  - STT: `round(audioMs × P_minute × 1000 / 60)` micros (per-minute price); known when
    `audioMs > 0` and `P_minute` set.
  - TTS: `round(chars × P_mchar)` micros; known when `chars > 0` and `P_mchar` set.
  - Decision: known only when the response supplied usage and token prices are set; otherwise
    unpriced (latency still recorded).
- **Snapshot**: each record stores `pricing_json` (the price fields used, USD) and
  `cost_micros` (`NULL` = unpriced). Later profile edits/deletions never rewrite records.
- **Labels**: every cost is an **estimate** — compact meta `~$0.0042`; detail/panel row
  "Estimated cost (USD)"; panel footnote: "Estimated from prices in Engine profiles; provider
  subscriptions or local endpoints may not bill per token." Unpriced: hidden in the compact
  line, "—" in detail ("Not priced"). When pricing is absent for the whole dialogue: Overall
  cost row shows "Not priced" (not $0.00).
- **Resolution point**: `internal/bootstrap/usage_adapter.go` resolves the price snapshot and
  model name via `settings/app.GetProfile(kind, id)` + `engines.ParsePricing` when a record is
  written; profile missing at that moment → unpriced, empty model.
- **Tests**: pricing parse/validate, per-kind cost math and rounding (table tests), unset vs
  zero, cached fallback rule, snapshot immutability after profile edit.

### Capture points

**Ports — `internal/conversation/ports/ports.go`** (provider-neutral):
```go
type TokenUsage struct {
    PromptTokens       int
    CompletionTokens   int
    TotalTokens        int
    CachedPromptTokens int // subset of prompt; 0 = not reported
    CacheWriteTokens   int // 0 = not reported
    ReasoningTokens    int // subset of completion; 0 = not reported
}

// ModelReporter is an optional ChatModel extension exposing the display model name.
type ModelReporter interface{ ModelName() string }

// UsageEntry is one metered call of a reply, recorded through UsageRecorder.
type UsageEntry struct {
    Kind domain.UsageKind // llm | tool (domain value type, see Domain and persistence)
    Tool string
    Outcome domain.UsageOutcome
    Duration time.Duration
    TTFT time.Duration // 0 when not measured
    Tokens TokenUsage
    TokensKnown bool
}

// UsageRecorder appends engine/tool usage to the metering ledger; nil = no-op.
type UsageRecorder interface {
    RecordUsage(ctx context.Context, conversationID domain.ConversationID, messageID domain.MessageID, entries []UsageEntry) error
}
```
`conversation/app.Service` gets a functional option `WithUsageRecorder(rec)` (nil default;
tests stay clean).

**`adapters/llm/openai`**:
- `requestDTO` gains ``StreamOptions *streamOptionsDTO `json:"stream_options,omitempty"` `` with
  `{"include_usage": true}`. Compatibility: on HTTP 400 whose snippet mentions
  `stream_options`/`include_usage`/unknown parameter (reuse the `rejectsTools` pattern) retry
  once without `stream_options`, set an instance flag `usageUnsupported` for the rest of that
  reply, Debug-log. No profile param.
- `completionDTO.Usage` parses the detail objects: OpenAI `prompt_tokens_details.cached_tokens`
  and `completion_tokens_details.reasoning_tokens`; Anthropic-compat
  `cache_read_input_tokens`/`cache_creation_input_tokens` (normalized into
  `PromptTokens = input + cacheRead + cacheWrite`); DeepSeek `prompt_cache_hit_tokens` (and
  `prompt_cache_miss_tokens`) folded into cached. Provider quirks stay in the adapter.
- With `include_usage` the usage chunk arrives after the `finish_reason` chunk (`choices: []`);
  `streamRound` ends the step at EOF/`[DONE]` and keeps the last non-nil `Usage` seen.
- `*OpenAI` implements `ports.ModelReporter` (`o.cfg.Model`).

**`internal/conversation/app`** (*service.go*):
- `streamRound`: `start := s.clock()` before `model.Stream`; record `firstOutput` on the first
  chunk with non-empty `TextDelta` or `ToolCalls`; accumulate `Usage`; end at terminal
  chunk/EOF. `roundResult` gains the step (`Duration`, `FirstOutput`, `Usage`, `UsageKnown`,
  `FinishReason`, `Failed`). On error it returns the partial step too (duration, TTFT, usage
  if seen, `Failed=true`), so failed/cancelled replies keep measured time.
- `runGeneration` builds `[]domain.ReplyStep` and `[]ports.UsageEntry`: each round appends a
  model step then a tool step per `result.toolCalls` (around `executeTool`, `Failed` from
  `ToolResult.IsError`/error, covering unknown-tool and invalid-arguments errors). Budget
  failures before any call record no entries and a `nil` stats. `maxToolRounds` excess fails
  with steps recorded so far.
- Terminal transitions pass stats: `CompleteAssistantReply(id, now, stats)`,
  `FailAssistantReply(id, reason, now, stats)`, `CancelAssistantReply(id, now, stats)`.
  After saving the aggregate, the app calls `UsageRecorder.RecordUsage` (detached context,
  2 s timeout) with the reply's entries; a recorder error is logged (`usage: record reply`) and
  does not fail the reply (the reply stats event still goes out).
- `profile.LLMProfile` → `Profile`; `model.(ports.ModelReporter)` → `Model`;
  `planRequestBudget` returns `budget.window` for the reply's `Window`.

**`internal/voice/app`** (new optional dependency `Usage ports.UsageRecorder`, nil = no-op):
- **STT** (`turn.go: startSTT` goroutine): `transcribe` returns the resolved STT profile id
  (add it to `sttResult`); capture `convID := s.conversationID` into `attempt` at start.
  After `s.transcribe` returns (already timed via `start`/`attempt.elapsed`): record
  `SpeechUsageEntry{Kind: stt, ConversationID: convID, SessionID: s.session.ID(), ProfileID:
  profileID, Outcome: ok|failed (empty transcript = ok), Duration: attempt.elapsed, AudioIn:
  attempt.audioDuration}` — from the goroutine via `s.recordUsage(...)` (best-effort,
  warn-log, detached 2 s ctx; never blocks the loop).
- **Arbiter** (`bargein.go: startArbiter` goroutine): `convID` already computed (turn's or
  session's); measure around `arbiter.Decide`; record `DecisionUsageEntry{Kind: decision,
  ConversationID: convID, ProfileID: cfg.DecisionProfileID, Outcome: ok/Err… → failed,
  Duration, Tokens if DecisionResult reports usage}`. Optional usage: `voice/ports.
  DecisionResult` gains `Usage *DecisionTokenUsage` (prompt/completion/cached/reasoning,
  provider-neutral); `adapters/decision/decisions` parses an optional `usage` object from the
  response if present (unknown today — if the provider never sends it, tokens stay unknown
  and only latency/calls are recorded).
- **TTS** (`turn.go: runPlaybackWorker` / `playStreamingPhrase`): `buildSynthesizer` also
  returns the active TTS profile id; per phrase capture `chars := utf8.RuneCountInString(
  phrase)`, `start`, and audio produced (sum of chunk samples / chunk rate or clip
  samples / rate). One-shot: duration around `synth.Synthesize` (TTFT = duration, first audio
  arrives with the clip). Streaming (`playStreamingPhrase`): TTFT = request → first non-empty
  chunk (measured before the first `Write`); the loop duration is playback-paced and is not
  stored as synthesis duration. Record `SpeechUsageEntry{Kind: tts, ConversationID:
  turn.conversationID, SessionID: s.session.ID(), ProfileID, Outcome: ok/failed/cancelled
  (cancel via barge-in/Close), Duration (one-shot only; TTFTKnown), TTFT, CharsIn: chars,
  AudioOut}`. Recording happens in the playback worker goroutine (off the loop) on phrase end,
  failure, and cancellation paths.
- No new presentation events; `voice/app` keeps its own string IDs and imports no other
  context. `voice/ports` additions: `UsageRecorder`, `SpeechUsageEntry`, `DecisionUsageEntry`,
  `DecisionTokenUsage`, optional `Usage` on `DecisionResult` (documented in
  [ports.md](../architecture/ports.md)).

**Wiring (`internal/bootstrap`)**:
- `usageRepo := sqlite.NewUsageRepository(db)`; `usageSvc := usageapp.NewService(usageRepo)`;
  `usageAdapter := newUsageAdapter(usageSvc, settingsSvc)` (implements both recorder ports;
  `settingsSvc.GetProfile` + `engines.ParsePricing` + profile `Model`/`Endpoint` snapshot).
- `conversationapp.NewService(..., conversationapp.WithUsageRecorder(usageAdapter))`.
- `voiceDependencies{..., Usage: usageAdapter}` (and `voice/app.NewService` `WithUsageRecorder`).
- `usageService := ui.NewUsageService(usageSvc)` registered with `application.NewService`.

### Domain and persistence

**`conversation/domain`** — new `stats.go` (pure Go):
```go
type ReplyStepKind string
const (StepModel ReplyStepKind = "model"; StepTool ReplyStepKind = "tool")

type Usage struct {
    PromptTokens, CompletionTokens, TotalTokens int
    CachedPromptTokens, CacheWriteTokens, ReasoningTokens int // subsets; 0 = not reported
}

type ReplyStep struct {
    Kind         ReplyStepKind
    Tool         string        // StepTool
    Failed       bool
    Duration     time.Duration
    FirstOutput  time.Duration // StepModel: TTFT
    Usage        Usage
    UsageKnown   bool
    FinishReason string
}

type ReplyStats struct {
    Model   string   // display name snapshot
    Profile string   // LLM profile id snapshot
    Window  int      // context window captured at request time; 0 = unknown
    Steps   []ReplyStep
}

// UsageKind / UsageOutcome value types shared with the recorder port (no context imports):
type UsageKind string    // "llm" | "tool"
type UsageOutcome string // "ok" | "failed" | "cancelled"
```
Validation (`NewReplyStats`/`ValidateReplyStats`): non-negative, `FirstOutput <= Duration`,
known kinds, tool steps non-empty `Tool`, model steps `Duration > 0`; stats allowed only on
assistant messages at a terminal transition. Derived helpers (pure methods used by `ui`):
`Totals() (Usage, bool)`, `ModelTime()`, `ToolTime()`, `DecodeTime()`,
`DecodeTokensPerSec() (float64, bool)`, `TTFT() (time.Duration, bool)`, `ToolCalls()
[]ToolCallSummary`, `LastStepTokens() (prompt, completion int, ok bool)`.
Domain: `Message` gains `stats *ReplyStats` + `Stats() *ReplyStats` (copy); terminal methods
take `stats *ReplyStats`; `RestoreMessage(id, role, content, status, createdAt, updatedAt,
stats *ReplyStats)`; legacy rows pass `nil`. No new domain events.

**`internal/usage/domain`** — `usage.go`:
```go
type Kind string // "llm" | "tool" | "decision" | "stt" | "tts"
type Outcome string // "ok" | "failed" | "cancelled"

type Pricing struct { // engines.Pricing value type; nil = unpriced
    InputPerMTok, OutputPerMTok, CachedInputPerMTok, CacheWritePerMTok *float64
    PerMinute, PerMChar *float64
}

type Record struct {
    ID             string
    ConversationID string
    MessageID      string    // llm / tool
    SessionID      string    // stt / tts / decision
    Kind           Kind
    ProfileID      string    // "" for tool
    Model          string    // snapshot, "" for tool
    Tool           string    // tool kind
    Outcome        Outcome
    OccurredAt     time.Time
    DurationMs     int64
    TTFTMs         *int64
    Tokens         Usage     // llm / decision
    TokensKnown    bool
    AudioInMs      int64     // stt
    CharsIn        int       // tts
    AudioOutMs     int64     // tts
    Pricing        *Pricing  // snapshot used (nil = unpriced)
    CostMicros     *int64    // nil = unpriced; 0 with Pricing = free
}

type DialogueSummary struct {
    Overall  OverallTotals
    Profiles []ProfileTotals // by (Kind, ProfileID, Model)
}
```
Constructors compute `CostMicros` from `Pricing` + quantities (see Cost estimation) and
validate. Pure aggregation: `Summarize(records []Record) DialogueSummary`; `OverallTotals` holds
priced/unpriced counts, `CostMicros` sum, per-kind counts/durations/quantities (tokens for llm
and decision separately, audio/characters for stt/tts, tool counts), `Models []ModelRef`.
Currency: USD implicit (documented on the type: "USD micros").

**SQLite — migration `00003_dialogue_stats.sql`** (one migration, two tables):

```sql
-- +goose Up
CREATE TABLE message_stats (
    message_id           TEXT    NOT NULL PRIMARY KEY REFERENCES messages (id) ON DELETE CASCADE,
    model                TEXT    NOT NULL,
    profile_id           TEXT    NOT NULL,
    context_window       INTEGER NOT NULL DEFAULT 0 CHECK (context_window >= 0),
    usage_known          INTEGER NOT NULL CHECK (usage_known IN (0, 1)),
    prompt_tokens        INTEGER NOT NULL CHECK (prompt_tokens >= 0),
    completion_tokens    INTEGER NOT NULL CHECK (completion_tokens >= 0),
    total_tokens         INTEGER NOT NULL CHECK (total_tokens >= 0),
    cached_prompt_tokens INTEGER NOT NULL CHECK (cached_prompt_tokens >= 0),
    cache_write_tokens   INTEGER NOT NULL CHECK (cache_write_tokens >= 0),
    reasoning_tokens     INTEGER NOT NULL CHECK (reasoning_tokens >= 0),
    model_ms             INTEGER NOT NULL CHECK (model_ms >= 0),
    tool_ms              INTEGER NOT NULL CHECK (tool_ms >= 0),
    decode_ms            INTEGER NOT NULL CHECK (decode_ms >= 0),
    steps_json           TEXT    NOT NULL
) STRICT;

CREATE TABLE usage_records (
    id              TEXT    NOT NULL PRIMARY KEY,             -- use_<uuidv7>
    conversation_id TEXT    NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    message_id      TEXT    NOT NULL DEFAULT '',              -- llm / tool step
    session_id      TEXT    NOT NULL DEFAULT '',              -- voice session
    kind            TEXT    NOT NULL CHECK (kind IN ('llm', 'tool', 'decision', 'stt', 'tts')),
    profile_id      TEXT    NOT NULL DEFAULT '',
    model           TEXT    NOT NULL DEFAULT '',
    tool            TEXT    NOT NULL DEFAULT '',
    outcome         TEXT    NOT NULL CHECK (outcome IN ('ok', 'failed', 'cancelled')),
    occurred_at     INTEGER NOT NULL,                         -- unix ms UTC
    duration_ms     INTEGER NOT NULL CHECK (duration_ms >= 0),
    ttft_ms         INTEGER     NULL CHECK (ttft_ms IS NULL OR ttft_ms >= 0),
    tokens_known    INTEGER NOT NULL CHECK (tokens_known IN (0, 1)),
    prompt_tokens         INTEGER NOT NULL DEFAULT 0 CHECK (prompt_tokens >= 0),
    completion_tokens     INTEGER NOT NULL DEFAULT 0 CHECK (completion_tokens >= 0),
    total_tokens          INTEGER NOT NULL DEFAULT 0 CHECK (total_tokens >= 0),
    cached_prompt_tokens  INTEGER NOT NULL DEFAULT 0 CHECK (cached_prompt_tokens >= 0),
    cache_write_tokens    INTEGER NOT NULL DEFAULT 0 CHECK (cache_write_tokens >= 0),
    reasoning_tokens      INTEGER NOT NULL DEFAULT 0 CHECK (reasoning_tokens >= 0),
    audio_in_ms     INTEGER NOT NULL DEFAULT 0 CHECK (audio_in_ms >= 0),
    chars_in        INTEGER NOT NULL DEFAULT 0 CHECK (chars_in >= 0),
    audio_out_ms    INTEGER NOT NULL DEFAULT 0 CHECK (audio_out_ms >= 0),
    pricing_json    TEXT        NULL,
    cost_micros     INTEGER     NULL CHECK (cost_micros IS NULL OR cost_micros >= 0)
) STRICT;

CREATE INDEX idx_usage_records_conversation_id ON usage_records (conversation_id, occurred_at);

-- +goose Down
DROP INDEX IF EXISTS idx_usage_records_conversation_id;
DROP TABLE IF EXISTS usage_records;
DROP TABLE IF EXISTS message_stats;
```

- `message_stats`: 1:1 with `messages`, scalar totals derived from `Steps` once in Go, plus
  `steps_json` (ordered steps: `kind`, `tool`, `failed`, `durationMs`, `firstOutputMs`,
  `durationNs`, `firstOutputNs`, `usage`, `usageKnown`, `finishReason`; decode prefers the
  nanosecond fields and falls back to the legacy ms fields — see Implementation notes); additive
  versioning (unknown JSON fields ignored).
- `usage_records`: append-only; one row per metered call (~200 bytes). Cascade on conversation
  delete; no individual message FK (voice/tool records may lack one; conversation cascade is
  the lifecycle). `pricing_json` mirrors `engines.Pricing` fields used; `cost_micros` NULL when
  unpriced.
- Repository (`conversation_repository.go`): `Get` reads `message_stats` for the conversation's
  message ids and passes `*ReplyStats` to `RestoreMessage`; unknown kind/malformed JSON →
  `ErrCorruptData`. `Save`: in the same transaction upsert changed `message_stats` rows,
  delete orphan ones (messages cascade handles the rest). `usage_repository.go`:
  `Append(ctx, records)` (batch insert in one tx), `ListByConversation(ctx, id)` ordered by
  `occurred_at, id`. Usage rows are never updated. No retention/archival (same as messages).
- Old rows without stats → `Message.Stats() == nil`; no usage records → empty summary ("No
  usage recorded for this dialogue yet.").
- Migrations test: upgrades from version 2 to 3 on a populated DB; CHECKs; cascade removes
  usage rows when the conversation is deleted.

### Events, DTOs, bindings

- `conversation/app.ReplyEvent` gains `Stats *domain.ReplyStats` on `ReplyDone`/`ReplyFailed`/
  `ReplyCancelled` (`replyStream` unchanged; stats travel inside the terminal event).
- `internal/ui/dto.go`:
  - `Message` gains ``Stats *MessageStats `json:"stats"` `` (nil for user/system/legacy).
  - `Conversation` gains ``Context *ContextOccupancy `json:"context"` `` — derived from the last
    assistant message with stats: `{usedTokens int, windowTokens int}` (window 0 = unset); nil
    when no stats yet.
  - `MessageStats{model, profileId, tokens *TokenStats, costMicros *int64,
    costBreakdown *CostBreakdown, ttftMs *int64, modelMs, toolMs, decodeMs, wallMs,
    decodeTokensPerSecond *float64, contextWindow, contextTokens *int64, steps
    []ReplyStepStats, toolCalls []ToolCallStats}` — pointer fields express unknown/unpriced;
    `TokenStats{prompt, completion, total, cachedPrompt, cacheWrite, reasoning}`;
    `CostBreakdown{inputMicros, cachedMicros, cacheWriteMicros, outputMicros}` (all four
    non-nil whenever `costMicros` is present — see Implementation notes);
    `ReplyStepStats{kind, tool?, failed?, durationMs, ttftMs?, tokens?}`;
    `ToolCallStats{name, count, failed, totalMs}`.
  - `ReplyDonePayload`, `ReplyFailedPayload`, `ReplyCancelledPayload` gain
    ``Stats *MessageStats `json:"stats,omitempty"` ``.
  - New ``DialogueUsage{overall OverallUsage `json:"overall"`, profiles []ProfileUsage
    `json:"profiles"`}``; `CostSummary{costMicros *int64, pricedCalls int, unpricedCalls int}`;
    `OverallUsage{models []ModelRef, llm TokenStats+known, llmCalls, decodeTokensPerSecond*,
    avgTtftMs*, llmMs, decisionCalls, decisionTokens TokenStats+known, decisionMs, toolCalls,
    toolFailed, toolMs, sttRequests, sttFailed, sttMs, audioInMs, ttsPhrases, ttsFailed,
    ttsMs, charsIn, audioOutMs, ttftTtsMs*, failedCalls, cancelledCalls, cost CostSummary}`;
    `ProfileUsage{kind, profileId, model, calls, failedCalls, ...kind-specific fields, cost}`.
    All slices non-nil `[]`; unknown numbers are `null` (pointers/`omitempty`), never 0.
- `ui.ChatService.pump` maps `ev.Stats` → `MessageStats`; `toConversationDTO` maps messages
  stats and computes `Context`. `ChatBackend` unchanged.
- New `internal/ui/usage_service.go`: `UsageService` (`UsageBackend` interface with
  `DialogueSummary(ctx, conversationID)`; production backend is `usage/app.Service`; mapping
  `domain.DialogueSummary` → `DialogueUsage`). `GetDialogueUsage(conversationID string)
  (DialogueUsage, error)`; invalid id → wrapped parse error like `ChatService`.
- `internal/bootstrap/app.go`: register `UsageService` in `application.NewService`;
  `registerEvents` unchanged (no new event kinds).
- Frontend contract: `lib/backend.ts` gains the stats/usage types and `getDialogueUsage
  (conversationID)`, `onReplyEvent` terminal variants gain `stats?`; `wailsBackend.ts` gains
  `usageservice.js` in the `import.meta.glob` masks and a typed wrapper + normalization
  (missing stats → null); `mockBackend.ts` fabricates deterministic per-message stats (canned
  replies, `/fail` partial time without usage, `/slow` with a tool step, `/tags` with priced
  LLM) and `getDialogueUsage` (LLM + STT + TTS + decision records including one unpriced).
- Voice event-contract test (`internal/voice/app/event_contract_test.go`) pins voice event
  payload fields against `dto.go`; adding `Stats` to `ReplyDonePayload` touches its
  expectations.

### UI and UX

Grounded in [ui-ux.md](../design/ui-ux.md) (calm minimalism, one attention stream, no modals,
English, Tailwind v4 tokens, `text-xs text-muted-foreground` captions, lucide icons, Radix
primitives). The per-message meta line is a hover/focus trigger (not always visible) with a
click-expanded detail; dialogue totals live in the collapsible right sidebar panel (not a strip
above the composer); context occupancy is a compact ring + token count button in the composer
row; there is no separate screen and no modal — the primitives already exist
(`Select`, `Collapsible`, `Button`, lucide icons). (Amended 2026-12-24: chart rendering in the
panel uses `recharts` through the copied shadcn Charts component — see Amendment.)

**A. Per-message meta line — hover/focus trigger, click to expand** (`MessageBubble.tsx`,
new `MessageStats.tsx`, pure `statsFormat.ts`):
- Rendered in the existing caption slot under an assistant bubble (`px-1 text-xs`) only when
  `stats != null` and status is `completed|failed|cancelled`; never for user messages, never
  for `nil` stats (legacy), never while streaming.
- Trigger: a ghost `<button>` in a `group` container:
  `className="... opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100 [@media(hover:none)]:opacity-100 focus-visible:opacity-100"`, plus forced
  visible while expanded. The button stays in the tab order (opacity, not `display:none`), so
  keyboard users Tab into it (`focus-visible:ring-2 ring-ring`), `aria-expanded`,
  `aria-controls`, chevron icon (`aria-hidden`).
- Collapsed content (known segments only, `·` separated):
  `~$0.0042 · 1.2k in · 512 out · 42.3 tok/s · 2.1 s · 1 tool`
  — cost `~$…` only when priced; `in`/`out` only when tokens reported; tok/s only when
  computable; wall time always; `N tool(s)` only when > 0. Failed/cancelled keep the existing
  inline caption and show the meta line on hover too (muted).
- Expanded panel (inline under the line, bordered `rounded-lg bg-background/60 p-2.5`,
  `<dl>` 2-column grid, text-xs; component-local state):
  - **Tokens**: Input; of which cached (+ cache hit %); Cache write (only when reported > 0);
    Output; of which reasoning (only when reported > 0); Total. Unreported → "—" (and a
    single line "Token usage not reported by the provider." when none reported).
  - **Cost**: `Estimated cost (USD)` → `~$0.0042`, breakdown row (`Input $… · Output $… ·
    Cached $…` when prices were set), or "Not priced" when unpriced.
  - **Speed**: Time to first token; Decode speed (tok/s); Decode time; Model calls.
  - **Time**: Model, Tools, Other, Total (wall).
  - **Tools** (only if any): per tool name `create_conversation — 1 call · 12 ms` (+ `1
    failed`), failed/cancelled markers.
  - **Context** (only when `window > 0` and tokens known): `20.4k / 128k tokens (16%)`, thin
    muted progress bar (optional), "Window not set" note otherwise.
  - **Model**: `openai-main · gpt-4o-mini` when recorded.

**B. Context-occupancy indicator — compact ring + token count** (new
`features/chat/ContextIndicator.tsx`, placed in the composer row of `Composer.tsx` between
the `Textarea` and the Send button; the composer row becomes `MicButton | Textarea |
ContextIndicator | Send`):
- Value: the **last model step of the last assistant reply with stats** in the active
  conversation: `usedTokens = step.promptTokens + step.completionTokens` (provider-reported,
  includes cached and reasoning; not the `ceil(runes/2)` estimate) and `windowTokens` from that
  reply's stored `context_window` (captured from `ContextWindowReporter` at request time).
  Source: `Conversation.context` from `getConversation` + live update from the terminal
  `reply.*` event stats (merged into the store when the reply completes).
- Render: a small SVG ring (12–14 px, stroke `currentColor`, arc = `used/window`, neutral
  `text-muted-foreground`, `text-destructive` at ≥ 90%) followed by the count in thousands
  (`20k`, `3.4k`, below 1k `840`, ≥ 1M `1.2M`) — `text-xs text-muted-foreground`; it is a ghost
  `<button>` with `aria-label="Context: 20.4k of 128k tokens, 16%. Open statistics"` and a
  `title` tooltip with the same text. Click opens the right statistics panel (if closed) and
  keeps Overall selected; focusable, `focus-visible` ring.
- States: no assistant reply with stats yet (new/legacy conversation) → **hidden**; window
  unset → token count text only, no ring, tooltip "Context: 20.4k tokens (window not set)",
  click still opens the panel; while streaming → keeps showing the last completed reply
  (optionally dimmed, tooltip "Updates when the reply finishes"); failed/cancelled reply with
  a last step → shows that step's values if reported; multi-model dialogue → last reply's model
  and its stored window.

**C. Right statistics panel — collapsible, chat screen only** (`features/chat/StatsPanel.tsx`,
layout in `ChatScreen.tsx`, open state in `uiStore.ts` as `statsPanelOpen`):
- Layout: `ChatScreen` becomes `<div className="flex h-full min-h-0">` with the chat column
  `<div className="flex min-w-0 flex-1 flex-col">` (header / `ErrorBanner` / `MessageList` /
  `Composer`) and, when open, `<aside id="stats-panel" aria-label="Dialogue statistics"
  className="flex h-full w-80 shrink-0 flex-col overflow-y-auto border-l bg-card/40">`. The
  existing `App` layout (`AppSidebar w-72` + `main flex-1`) is unchanged; the panel lives
  inside the chat screen so it disappears on Settings.
- Toggle: header button next to `VoiceIndicator`/`StreamingIndicator` (lucide
  `ChartNoAxesColumn` or `ChartColumn`, ghost icon button, `aria-label="Toggle dialogue
  statistics"`, `aria-expanded`, `aria-controls="stats-panel"`). Closing: same button or the
  panel's close `X` (`aria-label="Close statistics"`). The panel is collapsed by default on
  every start; `statsPanelOpen` is session-only state in `uiStore` and is not persisted to
  `localStorage`.
- Panel header: "Dialogue statistics" + close button. Scope selector (`Select` from
  `components/ui`): **"Overall"** first, then one entry per `ProfileUsage` from
  `getDialogueUsage` (label `LLM · openai-main · gpt-4o-mini`, `STT · whisper-1`, `TTS ·
  omnivoice`, `Decision · jev-arbiter`). Options come from the dialogue's records, so deleted
  profiles still appear.
- **Overall** body (groups mirror the background design — `dl` grid, muted labels, values
  right-aligned):
  - *Estimated cost (USD)*: `~$0.0183` with `2 billable calls not priced` note when
    `unpricedCalls > 0`; "Not priced" when nothing is priced; footnote "Estimated from prices
    in Engine profiles (USD). Subscriptions and local endpoints may not bill per token.".
  - *Tokens (LLM)*: input, cached (+ hit %), output, reasoning, total; decode tok/s; avg TTFT;
    LLM calls. *Decision model*: calls, tokens (if reported), time, cost included in the total.
  - *Voice*: STT requests / audio input / time; TTS phrases / characters / audio produced /
    first-audio latency; arbiter calls / time.
  - *Tools*: calls, failed, time.
  - *Time split*: LLM model, tools, STT, TTS first audio, decision (observed sums only).
  - *Models*: distinct entries.
  - Nothing is summed across incompatible units (no "total tokens + characters"); cost is the
    single universal sum.
- **Profile** body: single-kind card for that profile (tokens/tok-s/TTFT/time/cost for
  `llm`/`decision`; requests/audio/cost for `stt`; phrases/characters/audio/first-audio/cost
  for `tts`), plus the profile's model snapshot.
- Data lifecycle: `loadDialogueUsage(conversationId)` on panel open and when the active
  conversation changes; refresh (debounced ~500 ms) while the panel is open on terminal
  `reply.*` events and on `voice.state` transitions to `listening`/`idle` (voice calls
  finished); a manual refresh button on error/retry only. Loading → "Loading statistics…";
  error → message + Retry; empty → "No usage recorded for this dialogue yet." (legacy
  conversations).
- Density / responsive: panel is `w-80` (amended 2026-12-24: resizable, default 360 px, bounds
  320–640 px and ≤ container − 360 px — see Amendment); the original window is fixed 1200×800
  with `w-72` sidebar, so the chat column narrowed while the panel is open — acceptable because
  the panel is collapsed by default and collapsible; no responsive redesign (existing limitation,
  see [ui-ux.md](../design/ui-ux.md) §10). The panel is not shown on Settings; no modal, no hover
  popovers.

**D. Live while streaming**: only the existing `StreamingIndicator` and the unchanged
context indicator (previous value). No live token counters or live tok/s — providers report
usage at the end of a request; an estimate labelled as such is a P2 idea.

**E. Accessibility**: meta trigger is a real button in tab order with `aria-expanded` /
`aria-controls` and a visible focus ring; detail `<dl>` is plain text; the context indicator is
a button with `aria-label` + `title`; the panel toggle is a button with `aria-expanded`;
panel section headings are real `<h2>`/`<h3>`; numbers are not `aria-live`.

### Edge cases and exact semantics

| Case | Behavior |
|---|---|
| Provider omits usage / `stream_options` unsupported | Adapter retries once without `stream_options`, logs Debug, marks the instance; `usageKnown=false`; token rows hidden in the meta line, "—" + "Token usage not reported by the provider." in detail; t/s hidden; time, tools, steps still shown; cost unpriced (tokens needed). Never fabricated from characters. |
| Usage chunk after the finish chunk | `streamRound` ends the step at EOF/`[DONE]`, keeps the last non-nil usage. |
| Cancelled mid-stream | Provider usage usually absent: LLM step `Failed`/cancelled outcome with measured TTFT/duration, `usageKnown=false`; stats shown on the cancelled bubble; conversation totals include time, not tokens. |
| Failed model call (HTTP 4xx/5xx, rate limit, idle timeout) | One `llm` record/step with outcome `failed`, measured duration, no usage; prior tool rounds keep their entries; no retry counter (no automatic retries). |
| Tool failure (unknown tool, invalid args, tool error) | Tool step `Failed=true`, duration measured, counted in tool calls/failed; `tool` record with outcome `failed`; never billable/unpriced. |
| Tool loops | Each round = model step + its tool steps in order; input tokens reflect every re-sent prompt. `maxToolRounds` excess → failed reply with recorded steps. |
| Concurrent steps | Tools run sequentially today; if parallel, model/tool sums stay additive; "Other" = `max(0, wall − model − tool)` (never negative). |
| Context window unset (`0`) | Ring hidden, count still shown; Context row says "Window not set"; occupancy not claimed. Window stored per reply; later profile edits don't change history. |
| Occupancy definition | Last model step `prompt_tokens + completion_tokens` (provider-reported) vs the stored window captured at request time; not the `ceil(runes/2)` budget estimate. |
| Multi-model dialogue | Each reply/record keeps its own model/profile snapshot; Overall lists distinct models; profile selector shows one entry per `(kind, profileId, model)`. |
| Legacy messages / conversations | No stats row → `Stats() == nil` → no meta line; `Conversation.context` nil → indicator hidden; summary "No usage recorded…". |
| Restart recovery (`pending`/`streaming` → `failed`) | Stats `nil`, no usage records; unknown. |
| Provider `total_tokens` inconsistent | Total = prompt + completion (computed). |
| cached/reasoning/cache-write not reported | Fields 0 → rows hidden, not shown as 0. |
| Price param unset | Unpriced: cost hidden in meta, "Not priced" in detail; `unpricedCalls` counts billable calls without a priced snapshot (tools excluded). |
| Price param explicit `0` | Free: priced estimate `$0.00`, counted as priced. |
| Cached/write price unset while cached/write tokens > 0 | Priced at the input rate (documented fallback in help text). |
| Cached/write price set but cached tokens unreported | No cached discount applied (only reported tokens priced). |
| Decision model returns no usage | Arbiter call recorded with duration/outcome/calls; tokens unknown; cost unpriced unless price+usage; Overall `decision` tokens show "—". |
| Decision provider returns usage later | `DecisionResult.Usage` parsed when present; priced like an LLM call with the decision profile's price snapshot. |
| STT empty transcript / failure | Recorded with outcome `ok` (empty) / `failed`; audio duration and elapsed counted; billed (per minute) when priced. |
| TTS streaming phrase | TTFT = first non-empty chunk; total duration is playback-paced and not stored as synthesis duration; chars and produced audio counted; cancelled phrases keep chars (billed unit for character pricing). |
| TTS one-shot phrase | Duration = TTFT = synth call wall time; audio duration from clip; chars counted. |
| Voice call during conversation switch | STT/decision use the session target conversation captured at call start; TTS uses `turn.conversationID` (origin reply's conversation). |
| Profile renamed/deleted/edited/re-priced after calls | Records keep `profileId`+`model`+`pricing_json` snapshots; selector still lists the old entry; new prices apply to new calls only. |
| Currency | USD only; format `$`; no conversion. |
| Time zones / precision | Stored UTC ms (existing convention); durations displayed only; wall = `updatedAt − createdAt` (ms). |
| Failed/cancelled in totals | Included: reported tokens, observed durations, quantities, priced cost where applicable. |
| Parallel/concurrent ledger writes | SQLite pool of 1 serializes; `Append` is one tx per batch; voice writers are off-loop goroutines with detached 2 s ctx; failures warn-log only. |
| Privacy | Records contain numbers, tool names, profile ids and model names only — no message text, no audio; local DB only. **Amended 2026-12-26 by [ADR-0020](0020-per-message-statistics.md):** decision records may also carry `detail_json` — the raw decision-model provider response body (bounded by the 64 KiB response cap) with the parsed answer and applied decision/fallback; still no prompt, state, message text or audio. |

### Implementation notes (2026-12-24)

Where the shipped code extends or differs from the design above (decisions are unchanged):

- **Per-message cost from the ledger.** `usage/domain.MessageCosts(records)` (exposed as
  `usage/app.Service.MessageCosts`) sums priced LLM step costs per `messageId` and returns a
  `MessageCost{Micros, Breakdown}` with `CostBreakdown{InputMicros, CachedMicros,
  CacheWriteMicros, OutputMicros}`; the four components always sum to the total (rounding
  residual is assigned across components). A message is priced only when every LLM step of that
  message was priced. `ui.ChatService` receives the lookup via `WithMessageCosts` (bootstrap
  passes `usageSvc`) and fills `MessageStats.costMicros` + `costBreakdown` on `GetConversation`
  and on the terminal reply events. The lookup for terminal events is best-effort: a failed
  ledger read logs a warning and leaves cost unset on the event (the message reload fills it).
- **`steps_json` precision.** Each step stores `durationNs`/`firstOutputNs` (nanoseconds)
  alongside the legacy `durationMs`/`firstOutputMs`; decode prefers the nanosecond fields and
  falls back to ms. The `message_stats` scalar columns stay milliseconds (derived from the
  same steps, rounded down by `time.Duration.Milliseconds()`).
- **Decision usage parsing and propagation.** The decision adapter parses an optional `usage`
  object before semantic validation and returns it in `DecisionResult.Usage` (and the arbiter
  in `ArbiterResult.Usage`) alongside refusal, low-confidence, missing/invalid-answer and
  unknown-choice errors, so failed decision calls keep reported tokens. An empty `usage:{}` or
  all-null fields is treated as not reported (`Usage == nil`). Accepted edge: a `usage` object
  carrying only `total_tokens` and/or cache-detail fields without prompt/completion fields is
  treated as reported (prompt/completion stay 0 / folded as designed).
- **LLM profile attribution at record time.** `conversation/ports.UsageEntry` carries no
  profile id; the bootstrap usage adapter resolves the active `defaultModel.llmProfileId` via
  `settings/app.Get` plus `GetProfile` + `engines.ParsePricing` when the reply's entries are
  recorded. A profile change between request and record time attributes the reply to the new
  profile (known limitation; request-time attribution would extend the port). Voice entries
  carry an explicit `ProfileID`.
- **Price specs helpers.** `engines.CachedTokenPriceSpecs()` is separate from
  `TokenPriceSpecs()`: LLM descriptors append `TokenPriceSpecs()` + `CachedTokenPriceSpecs()`;
  decision descriptors append only `TokenPriceSpecs()`; STT appends `AudioPriceSpecs()`; TTS
  appends `TextPriceSpecs()`.
- **Record ids.** `use_<uuidv7>` ids are generated by `usage/domain.NewRecordID` with stdlib
  `crypto/rand` (no uuid dependency in the `usage` context).
- **Voice recorder goroutines.** `voice/app` records STT/TTS/decision usage in goroutines
  tracked by `Service.wg` (detached 2 s context); `Stop` waits for them so pending records flush
  on shutdown. Recording failures warn-log only.
- **Unpriced snapshot.** `usage/domain.NewRecord` clears `Pricing` when the cost cannot be
  computed, so `pricing_json` is stored only for priced records (`cost_micros` and
  `pricing_json` are both NULL when unpriced).
- **Frontend.** `uiStore` holds `statsPanelOpen` and `statsPanelSelection` (session-only);
  the panel is remounted per conversation and resets the selector to Overall on a conversation
  switch; `getDialogueUsage` throws an actionable error when `usageservice` bindings are missing
  (`run wails3 generate bindings`); the context ring opens the panel with Overall selected;
  the mock backend derives per-conversation usage records from its fabricated reply stats.
- **Later/revisit:** request-time LLM profile attribution on `UsageEntry`, and the
  decision-usage edge above.

### Amendment (2026-12-24): statistics panel UI revamp — shadcn Charts + Recharts, lazy-loaded, resizable

Owner-approved UI-only amendment; the data model, metering ledger, cost rules, services and events
of the Decision above are unchanged. It supersedes the "no chart library / no new dependency"
constraint **for the dialogue-statistics UI only** (still no tokenizer, no price-table service).

- **Dependency.** `recharts` `^3.11.3` (lock `3.11.3`, MIT; React 19 peer, `react-is@19` resolves;
  `frontend/package.json` + `package-lock.json` committed) plus the shadcn Charts component copied
  into `frontend/src/components/ui/chart.tsx` (shadcn registry, new-york, MIT; copied and owned in
  the repo like the other `components/ui` primitives). Chosen because it is the shadcn Charts
  standard (the repo already uses shadcn/ui primitives), renders SVG, is themed by CSS variables
  (`var(--chart-N)` from the `--chart-1..6` tokens in `styles/globals.css` `:root`/`.dark`, mapped
  in `@theme inline` as `--color-chart-N`), ships `ChartTooltip`/`ChartLegend` components and a
  configurable `accessibilityLayer` (left `false` here — see Charts), and can be confined to a
  lazy chunk. Only the statistics panel imports it.
- **Lazy loading.** `ChatScreen.tsx` imports `StatsPanel` with `React.lazy`; `Suspense` with
  `StatsPanelFallback.tsx` renders it only while `statsPanelOpen` (collapsed by default
  unchanged). `ChatScreen` owns `useStatsPanelLayout(containerRef)` (initial `useLayoutEffect`
  measurement so first paint uses the right mode, then `ResizeObserver` on the chat container;
  zero/hidden measurements ignored) and measures the header height; it passes `layout` and the
  overlay top offset to both `StatsPanel` and the fallback (same classes; spinner + sr-only
  `Loading statistics…`). Recharts and the panel components live only in the lazy `StatsPanel`
  chunk; the main bundle stays free of Recharts (bundle figures checked at the revamp in a mock
  Chrome run at 1200×800, light/dark, widths 320–552 px: main ~159 kB gzip, stats chunk ~140.64
  kB gzip).
- **Resizable panel and layout modes (session-only).** `uiStore` keeps `statsPanelWidth`/
  `setStatsPanelWidth` (default `STATS_PANEL_DEFAULT_WIDTH = 360`, min `STATS_PANEL_MIN_WIDTH =
  320`, max `STATS_PANEL_MAX_WIDTH = 640`; width not persisted, not in `localStorage`).
  `useStatsPanelLayout.ts` resolves `mode`/`width`/`minWidth`/`maxWidth` from `available =
  containerWidth − STATS_PANEL_MIN_CHAT_WIDTH (360 px)`: **normal** when unmeasured or `available
  ≥ 320` (panel `clamp(preferred, 1, min(640, floor(available)))`; a stored width over the capped
  max is tightened in the store only while the panel is open — `useStatsPanelLayout(containerRef,
  open)`; a closed panel never rewrites the stored width when the window shrinks), **shrink**
  when `available` is 200–319 (panel width = `min(preferred, floor(available))` so the chat keeps
  360 px; stored width untouched), **overlay** when `available < 200` (container < 560 px: panel
  is `absolute right-0 bottom-0 z-30 shadow-xl` with inline `top: headerHeight` — it starts below
  the chat header; the header becomes `relative z-40 bg-background` and the chat body gets
  `inert={overlay}`, with focus moved to the header toggle when overlay turns on while focus was
  inside the chat body or on `document.body`; width = `min(preferred, min(640, containerWidth))`;
  stored width untouched). `StatsResizeHandle.tsx`
  is a 6 px left-edge handle (`role="separator"`, `aria-orientation="vertical"`,
  `aria-valuemin/max/now` with the mode-resolved bounds, `aria-valuetext="<width> pixels"`,
  `tabIndex=0`): pointer drag with pointer capture (drag left widens), ArrowLeft/ArrowRight ±16 px
  (Shift ±32), Home/End, double-click resets toward 360 within the mode bounds; clamps live and
  callbacks fire only on change. The fixed `w-80` in section C is superseded by this inline width.
  **Focus restoration**: profile selection autofocus is gated by an `autoFocusBack` prop set only
  for user-initiated selection (scope selector changed to a profile or profile row clicked), so
  resolving a stored selection after async load does not steal focus; the "All statistics" back
  button receives focus on that selection, going back to Overall moves focus to the scope
  selector trigger, and closing the panel returns focus to the chat-header toggle.
- **Charts and sections.** Recharts via shadcn `ChartContainer`/`ChartConfig`/`ChartTooltip`/
  `ChartTooltipContent` (`StatsCharts.tsx`, `StatsActivityCard.tsx`): 52 px radial context ring;
  single-row stacked share bars for context occupancy, cost by profile, token composition
  (Uncached input / Cached input / Cache write / Output), time split, outcomes and profile tokens;
  per-reply activity histogram over the last 48 replies (the visible window: peak/last, metric
  availability, kind legend and context sparkline are computed over that window; `Reply #N` is
  the true assistant-reply ordinal from an id→index map over all assistant messages, stats-less
  ones included; header counts are stats-bearing replies: "Per-reply <metric> · N replies with
  stats"/"Last n of N replies with stats") with a metric toggle (Tokens/Cost/Speed, shown only
  for metrics with data), rich tooltip, unknown-value muted stub + "not reported" legend, and a
  context-growth area sparkline
  (`connectNulls={false}`, gaps never bridged, small dots shown when the series has gaps so
  isolated known points stay visible, caption "Plotted X of Y replies with context data;
  unreported replies are gaps, not bridged." when some replies lack context, `aria-label` with
  first/latest/trend/plotted count/missing count); CSS `MiniBar`s remain for list-row shares.
  `ShareSegment.displayValue` lets the occupancy "Used" bar stay clamped to the window while its
  tooltip and `aria-label` show the actual used tokens (over-100% case stays honest). Overall
  becomes chart/tile-led (context hero, KPI tiles with data only in a
  `minmax(min(140px,100%),1fr)` grid, cost card with per-profile stacked bar and unpriced note,
  Tokens (LLM) composition card, time split, outcomes, activity, clickable profile rows
  (`aria-pressed`) that open the profile view, tools, speech-to-text/text-to-speech, decision);
  the Profile view gains an "All statistics" back button, kind-appropriate KPI tiles, a
  token-composition card and cost notes. Colors come from `--chart-1..6` (`statsTheme.TONE_CSS`),
  animations are off. **Chart accessibility**: `role="img"` + descriptive `aria-label` sit
  directly on each Recharts SVG (`RadialBarChart`/`AreaChart`/`BarChart`) with
  `accessibilityLayer={false}` (no `role="application"`, no extra chart tab stop, no `aria-hidden`
  wrapper around the SVG); the ring's center label span is `aria-hidden`; semantic rows, summary
  text and captions carry the values.
- **Honesty rules unchanged.** Tiles/cards without data are omitted; unknown values are hidden,
  `—`, or a muted "not reported" stub — never 0; unpriced calls stay excluded from cost and noted;
  every cost remains an estimate; nothing is summed across incompatible units; no live token
  counters while streaming; no modal, no separate screen, no persisted panel width; per-step
  timeline remains P2.
- **Files.** New `frontend/src/features/chat/{StatsCharts,StatsCommon,StatsBreakdownCards,StatsActivityCard,StatsListCards,StatsOverallView,StatsProfileView,StatsResizeHandle,StatsPanelFallback}.tsx`,
  `useStatsPanelLayout.ts`, `statsSeries.ts`, `statsTheme.ts`; rewritten `StatsPanel.tsx`; updated `statsFormat.ts`,
  `ChatScreen.tsx`, `stores/uiStore.ts`, `styles/globals.css`, `package.json`/`package-lock.json`;
  new `components/ui/chart.tsx`. Docs updated: [libraries.md](../standards/libraries.md),
  [frontend.md](../standards/frontend.md), [ui-ux.md](../design/ui-ux.md),
  [product-decisions.md](../product-decisions.md) item 32, [docs/README.md](../README.md),
  [project-structure.md](../architecture/project-structure.md), `AGENTS.md`.
- **Verification at the revamp.** Typecheck, lint and build green; mock Chrome checks at
  1200×800 light/dark for widths 320–552 px, and at 800×800 and 600×800 for the narrow
  normal/shrink/overlay modes (overlay below the header, header toggle reachable, chat body
  inert, no overflow); bundle figures above.

### Amendment (2026-12-26, ADR-0020): per-message statistics and decision response snapshot

See [ADR-0020](0020-per-message-statistics.md). Owner-approved follow-up to this ADR:

- **`message_id` for every kind.** `usage_records.message_id` is now filled for `tts` (assistant reply), `stt` (user message, via deferred attribution bound on `DialogueStarted.UserMessageIDs`) and `decision` (interrupted assistant reply) in addition to `llm`/`tool`; records without a known message id appear under an explicit **Unattributed** bucket. `usage/domain.MessageUsages`/`MessageUsagesForConversation` and `ui.UsageService.GetDialogueMessages(conversationID)` provide the per-message report (same math as `Summarize`, tool records excluded).
- **Decision answer snapshot.** `usage_records` gains a nullable `detail_json` column (migration `00004_voice_message_attribution.sql`, `STRICT`, no new index) carrying the full raw decision-model response JSON (≤ 64 KiB, no prompt/state/message text), the parsed answer fields, the applied decision (`effective`) and the fallback reason (`fallback`); `voice/ports.DecisionResult.Answer`/`ArbiterResult.Answer` propagate it from the decisions adapter through the arbiter. This supersedes the "no raw provider payloads" non-goal **for the decision-model response body only**.
- **Panel.** `StatsPanel` gains a **Messages** block (`StatsMessagesBlock.tsx`) in both the Overall view and profile views: collapsed accordions per message (id left, local date-time right, message text + per-kind statistics), full pretty-printed decision response JSON + muted interrupted assistant text for decision calls, and the Unattributed section. No new dependency; the block stays in the lazy `StatsPanel` chunk.
- **Privacy.** The statistics privacy bullet above is extended: decision records may store the raw provider response body locally; message text is read from `messages` through the API, never stored in stats tables.

### Non-goals (now P2 / deferred)

1. **Cross-session / global dashboard**, period aggregates (day/week), conversation-list totals
   per item — the ledger can serve them later via SQL over `usage_records` without a schema
   change.
2. **Bundled price table / automatic price sync**, currency selection, conversion or a
   currency label/display change (USD is fixed in P1).
3. **TTS audio-minute pricing** (only input characters in P1) and STT pricing other than per
   audio minute.
4. **Live per-delta counters / streaming speed estimate**.
5. **Per-step timeline visualization** and prefill tok/s (per-step data is stored now; the
   view is P2).
6. **Full tool-call persistence** (arguments/results) and raw provider payloads.
7. **Export/CSV, retention/aggregation jobs, telemetry.**
8. **Retroactive re-pricing / re-attribution** of historical records after price edits.

### Phased plan

#### P1 — implemented (2026-12-24)

| Layer | Files (touched or new) |
|---|---|
| Engines (shared) | new `internal/engines/pricing.go` (+ tests): `Pricing`, `ParsePricing`, `TokenPriceSpecs`/`AudioPriceSpecs`/`TextPriceSpecs`; descriptors append specs in `adapters/llm/openai/profile.go`, `adapters/stt/openai/profile.go`, `adapters/tts/openai/profile.go`, `adapters/tts/omnivoice/profile.go`, `adapters/decision/decisions/decisions.go`; `docs/architecture/engines.md` |
| Ports | `internal/conversation/ports/ports.go` (extend `TokenUsage`, `ModelReporter`, `UsageEntry`, `UsageRecorder`); `internal/voice/ports/ports.go` (`UsageRecorder`, `SpeechUsageEntry`, `DecisionUsageEntry`, `DecisionTokenUsage`, optional `Usage` on `DecisionResult`) |
| Adapters (LLM/decision) | `adapters/llm/openai/openai.go` (`stream_options`, fallback, `ModelName()`), `adapters/llm/openai/sse.go` (usage details); `adapters/decision/decisions/model.go` (optional `usage` parse) |
| Conversation domain | new `internal/conversation/domain/stats.go` (+ tests), `conversation.go` (stats field, terminal methods, `RestoreMessage`) |
| Conversation app | `internal/conversation/app/service.go` (`streamRound` timing, step/entry collection, `executeTool` timing, stats builder, terminal calls, `WithUsageRecorder`), tests with fake clock/model |
| Usage context | new `internal/usage/domain/usage.go` (record, cost math, summary; tests), `internal/usage/ports/ports.go` (`UsageRepository`), `internal/usage/app/service.go` (Record, DialogueSummary; tests) |
| Voice app | `internal/voice/app/service.go` (`Dependencies.Usage`, option), `turn.go` (STT profile id, `convID` capture, TTS profile id/chars/audio/TTFT/outcome records), `bargein.go` (arbiter timing/usage), tests with fake recorder |
| Persistence | `adapters/persistence/sqlite/migrations/00003_dialogue_stats.sql`, `conversation_repository.go` (message_stats load/upsert/delete), new `usage_repository.go` (+ tests, migration tests) |
| Bootstrap | `internal/bootstrap/usage_adapter.go` (both recorder ports; profile → model + pricing snapshot), `app.go` (wire usage repo/service, recorder options, `UsageService`, `NewService`) |
| UI | `internal/ui/dto.go` (stats, context, usage DTOs, payload field), `chat_service.go` (mapping), new `usage_service.go`; tests |
| Frontend | `lib/backend.ts`, `lib/wailsBackend.ts` (`usageservice` mask + wrapper), `lib/mockBackend.ts` (fake stats/usage), `stores/chatStore.ts` (attach `event.stats`, merge context), `stores/uiStore.ts` (`statsPanelOpen`), `features/chat/MessageBubble.tsx`, new `MessageStats.tsx`, `statsFormat.ts`, `ContextIndicator.tsx`, `StatsPanel.tsx`, `Composer.tsx`, `ChatScreen.tsx` |
| Lint config | `.golangci.yml`: `usage-boundaries` (new context), deny `internal/usage` in `conversation-boundaries`/`voice-boundaries` |
| Docs sync (done 2026-12-24) | `docs/architecture/{contexts,domain-model,ports,persistence,engines,overview,project-structure}.md`; `docs/standards/frontend.md`; `docs/design/ui-ux.md`; `graphify update .` (this ADR, [product-decisions.md](../product-decisions.md) items 29–31, the [docs/README.md](../README.md) ADR index and `AGENTS.md`) |

#### P2 — later

- Cross-session dashboard / period totals; conversation-list totals; export.
- Bundled/synced price table, currency label/display change (no conversion), TTS audio-minute
  pricing.
- Per-step timeline; live estimate explicitly labelled; prefill speed.
- Retention/aggregation jobs for `usage_records`.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| Option A — extend the two contexts' aggregates (no new context): `message_stats` in `conversation` for LLM replies and a new `voice_usage` table owned by `voice` (voice gets its own `voice/ports.UsageRepository`); dialogue totals = a query union of both tables performed in `ui`/a read helper | Rejected: `voice` gains its first persistence dependency and a repository port; totals are a union across two stores with two writers; "Overall"/profile filtering/pricing rules would live in `ui` (violates "no business rules in ui") or be duplicated; cost logic in two places; a third kind of metered engine (future) would need a third table |
| Option B — shared value types package (e.g. `internal/usage/domain` imported by both contexts) | Rejected: a shared kernel with no shared-kernel rule; [contexts.md](../architecture/contexts.md) forbids core contexts importing supporting ones and `engines` is the only shared language (value types only); would invite further coupling |
| Option C — new supporting context `usage` with an append-only metering ledger | **Chosen** (see Decision) |
| Bundled price table (shipped JSON of provider/model prices) | Rejected for P1: stale; wrong for custom/local endpoints and subscriptions; requires maintenance and a new dependency/shape; model names on OpenAI-compatible endpoints vary |
| Optional per-profile price params on the engine profile (`profiles.json` → `Params`, edited through the schema-driven `ProfileForm`) | **Chosen**: prices are a property of the endpoint + model the user configured (same argument as `context_window`, ADR-0014); unset = unpriced, explicit `0` = free; snapshot at call time; no new screen, no new dependency; the user enters prices once per profile (help text explains units and "leave empty if unsure") |
| Global prices table in Settings (endpoint/model → price rows) | Deferred: more flexible for shared prices across profiles, but a new settings aggregate, new UI and a matching step at call time |
| Per-profile currencies | Rejected: Overall sums across profiles need one currency; prices are entered in USD (industry convention for provider price lists) |
| Separate `stats` event or re-fetch for reply stats | Rejected: attaching `Stats` to the existing terminal `ReplyEvent`s needs no new event kind and no re-fetch for text turns (voice turns already reconcile via `getConversation`) |
| Always-visible per-message meta line | Rejected: the owner chose a hover/focus trigger that keeps the chat calm; the button stays in the tab order and is forced visible on touch (`@media (hover: none)`) |
| Statistics strip above the composer | Rejected: replaced by the collapsible right sidebar panel |
| Remembered panel state in `localStorage` | Rejected: the panel is collapsed by default on every start and `statsPanelOpen` is session-only state in `uiStore` |
| Live token counters or live tok/s while streaming | Rejected: providers report usage at the end of a request; an estimate labelled as such is P2 |

| Dimension | A (two aggregates) | B (shared kernel) | C (`usage` ledger, chosen) |
|---|---|---|---|
| Import rules | OK | violates spirit | OK, mirrors `voice/ports.Dialogue` + bootstrap adapter |
| Single source for totals | No (union) | — | Yes |
| Cost & pricing logic in one place | No | partly | Yes (`usage/domain`) |
| New packages/files | Medium | Small | Medium (`internal/usage`, table, adapter, UI service) |
| Future kinds (embeddings, images) | New table each | — | New `Kind` + record fields |
| Rewrites history on profile edits | — | — | No (model + price snapshot per record) |

## Consequences

- Easier: every reply shows honest, measured tokens/time/cost on hover; tool spend, cache
  effects and context pressure become visible; the dialogue panel answers "what did this
  dialogue spend" across text and voice, including unpriced calls; new LLM/STT/TTS engines get
  metering by reporting usage (LLM) or by reusing existing voice timing — only the decision
  adapter gains an optional usage parse.
- Harder: a new supporting context (`usage`), a ledger table plus `message_stats`, one migration
  (two tables), a new bound `UsageService` + binding mask, voice `Dependencies`/options grow a
  recorder, terminal `Conversation` methods and `RestoreMessage` take stats, `ReplyEvent` and
  three UI payloads gain `stats`, adapters gain price params in their descriptors, the
  composer row and chat layout gain components; mock backend grows fake stats/usage.
- Trade-offs accepted: LLM/tool numbers stored twice (`message_stats` detail vs `usage_records`
  ledger) as a deliberate, single-writer denormalization; USD-only prices; streaming TTS total
  duration not claimed as synthesis speed; TTS priced per input characters; cost is always an
  estimate and may be partial (unpriced counts shown); a reply's ledger append is best-effort
  after the aggregate save (a recorder failure logs a warning and does not fail the reply).
- Revisit if: multi-currency is needed, providers return more usage shapes, parallel tool
  execution is introduced, or a cross-session dashboard is requested (the ledger's scalar
  columns already support it).
- Implemented (2026-12-24); architecture, standards and design docs were synced after the
  implementation landed (see Implementation notes).

See [ADR-0002](0002-modular-monolith-ddd.md), [ADR-0006](0006-app-tools.md),
[ADR-0009](0009-profiles-and-secrets.md), [ADR-0010](0010-decision-model-arbiter.md),
[ADR-0011](0011-streaming-tts.md), [ADR-0014](0014-llm-context-budget.md),
[contexts.md](../architecture/contexts.md), [domain-model.md](../architecture/domain-model.md),
[ports.md](../architecture/ports.md), [engines.md](../architecture/engines.md),
[persistence.md](../architecture/persistence.md), [frontend.md](../standards/frontend.md),
[ui-ux.md](../design/ui-ux.md), [product-decisions.md](../product-decisions.md).
