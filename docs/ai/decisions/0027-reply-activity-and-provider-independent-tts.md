# ADR-0027: Reply Activity Index, Compact Action UI and Provider-Independent TTS

Status: Accepted (2026-12-30); planned scope implemented (2026-12-30, independent review PASS;
final integrated SQLite schema adopted by owner, Chisa review PASS); agreed direction and
undecided questions remain deferred/open; MCP tool metadata implemented 2026-12-30 by
[ADR-0029](0029-mcp-tools-and-system-instructions.md)
Date: 2026-12-30
Deciders: owner

Relates to: [ADR-0006](0006-app-tools.md) (app tools and `create_conversation`),
[ADR-0010](0010-decision-model-arbiter.md) (decision-model arbiter),
[ADR-0011](0011-streaming-tts.md) (streaming TTS), [ADR-0012](0012-decision-context-budget.md)
(decision context budget), [ADR-0018](0018-tts-phrase-limit.md) (TTS phrase limit),
[ADR-0022](0022-lively-chat-rendering.md) (reasoning/tool-call artifacts and cards),
[ADR-0025](0025-standalone-tools.md) (standalone tools),
[ADR-0026](0026-voice-capabilities-playback-suppression-and-metering.md) (voice capabilities and
playback). Recorded as product decision 65. Effective contracts: [conversation-contracts.md](../architecture/conversation-contracts.md),
[audio-pipeline.md](../architecture/audio-pipeline.md), [barge-in.md](../architecture/barge-in.md),
[persistence.md](../architecture/persistence.md), [design/chat.md](../design/chat.md),
[design/voice.md](../design/voice.md); product decisions 36, 44, 57 and 64; external tool
direction item 14 ([opencode.md](../integrations/opencode.md)). The Context, Decision and
Consequences wording below records the planning-time state (history); implemented behavior is
summarized under Implementation and the SQLite schema amendment. Where the planning text names a
nullable `activity_json` column, that draft was superseded before first application and is not an
effective contract.

## Context

Assistant replies already persist canonical artifacts (reasoning text capped at 128 KiB; tool-call
arguments and results capped at 16 KiB each) and stream them live as `reply.reasoning` and
`reply.tool`. The chat renders both as separate collapsible cards above the bubble in a fixed
order (reasoning → tool cards → Markdown), and voice turns reconcile the same artifacts only at
the terminal event (ADR-0022). Text streamed in a tool-call round joins the same assistant
message, the TTS phrase splitter consumes every accumulated reply delta, and the interruption
Decision model's `currentReply` receives the accumulated reply text so far.

Four gaps block the next step:

- **Presentation.** Cards above the bubble cannot express one reply's internal chronology, rounds
  and action boundaries; there is no live "current action" with cumulative counts or errors, no
  grouping of adjacent equivalent actions, no commentary-versus-final distinction, no durable
  expansion state across restart, conversation switch or exchange move, and voice turns deliver
  artifacts only at terminal reconcile instead of live.
- **Model.** Reasoning and tool calls are stored as payload fields with no recorded ordering,
  round boundaries or timing; new kinds (commentary, final text, future tools) have no slot; no
  trusted semantic metadata exists; legacy rows have no order to preserve.
- **Speech.** TTS is provider-agnostic but structure-blind: it speaks every delta of every tool
  round, which can double-speak or voice intermediate planning text, and it depends on provider
  channel behavior. The Decision model can be given text the reply never speaks.
- **Future direction.** Long local tools, external tasks and task lifecycle questions sit near the
  same surface; they need to be split into agreed direction with implementation deferred and a
  small set of undecided questions so the accepted work does not expand into them.

## Decision

The decision below records the planning-time agreement (history). Effective behavior is owned by
the Implementation and SQLite schema amendment sections below; design documents named here remain
the owning contracts.

### Reply activity model and index

- **Canonical data and stable IDs.** An assistant reply keeps canonical payload data with stable
  IDs: reasoning segments, text segments by kind (`reasoning`, `commentary`, `final`), and
  action/tool-call records (existing `ToolCallRecord` IDs). Existing caps, clipping and
  `Truncated` rules stay canonical (16 KiB arguments and 16 KiB result per call); the index
  references canonical data and never duplicates arguments, results, reasoning or text.
- **Ordinary text classified by round.** Lily classifies ordinary assistant text (non-reasoning)
  by reply structure, also when a provider exposes no reasoning/commentary/final channels: text
  of a round that ends in a tool-call boundary is commentary; text of the successful last round
  is the final reply — the bubble text and the Copy target. Providers that expose distinct
  channels keep those kinds; classification uses no text heuristics.
- **Versioned ordered index.** Each assistant message carries a versioned, ordered activity index
  of entries; an entry records its kind, the stable ID it references, and the observed round and
  boundary placement. The index records observed rounds/boundaries and timing (start/end and
  measured duration where the runtime observes one). Unobserved timing is absent, never
  synthesized; unknown future index versions or entry kinds fall back to a generic entry; malformed
  JSON is rejected on load like existing artifacts.
- **Persistence (planned; superseded by the SQLite schema amendment).** The planned design added a
  nullable `activity_json TEXT` column on `messages`. The implemented design replaces that draft
  before first application with strict child tables and `messages.activity_version` (see SQLite
  schema amendment below); the index is still written atomically with the message row in the same
  save/transaction, travels with the message in `MoveExchange`, has no backfill, and `NULL` means
  no index with a stable legacy order and no inferred rounds, boundaries or timing.
- **Live and snapshot consistency.** Live reply events (text and voice) and `GetConversation`
  snapshots use the same stable entry IDs and order, so a coalesced reconcile neither duplicates
  nor reorders entries; an exchange move keeps the same message, IDs and index.
- **Replay and context unchanged.** The index is presentation metadata: it is never sent to
  providers and never counted in the chat-history token estimate. Reasoning replay
  (`preserveThinking`), transient tool-loop messages, the LLM context budget and the tool loop's
  wire behavior are unchanged.
- **Optional trusted semantic metadata.** Entries may carry optional semantic metadata from
  trusted producers only: built-in Lily tools and future skill declarations plus MCP tool
  registrations, using an open vocabulary for labels, icons and grouping. Unknown or missing
  values fall back to the generic kind or tool name; provider-supplied text, arguments and results
  are never treated as metadata. MCP tool metadata is implemented by
  [ADR-0029](0029-mcp-tools-and-system-instructions.md); skills are not implemented.

### Compact action presentation (planned UI)

- **Single summary line above the bubble.** The planned chat UI replaces separate cards above the
  bubble with one compact-typography summary line above the assistant reply bubble. The summary
  line appears only when the reply has reasoning, commentary or actions; a final-only plain text
  reply has no summary line. When present, the line is always visible and has no hidden state or
  hide toggle. Entry kinds distinguish provider-exposed reasoning, commentary, final text and
  actions; unknown kinds use the generic fallback; commentary text lives in activity entries, and
  a successfully completed reply's final text is the bubble text and Copy target. Exact layout,
  copy, focus and accessibility details are planned to be owned by
  [design/chat.md](../design/chat.md) when implemented.
- **Collapsed by default per reply; persistent summary and entry expansion.** Every new reply
  with a summary line starts collapsed to it. Expansion has two independent persisted levels:
  the summary line (reveals the ordered entries) and each entry (inline details). Both are keyed
  by stable reply/entry IDs and stored locally as state/IDs only (no payloads), surviving app
  restart, conversation switch and exchange move; stale IDs are ignored.
- **Summary line content.** While live, the line shows the current action plus cumulative semantic
  counters and errors (counts over semantic kinds and statuses, plus errors seen). Settled replies
  show the final counts and errors; errors stay visible without expanding. Reasoning keeps a
  single summary form; a reasoning duration appears only when it was actually measured and is
  omitted when unknown.
- **Independent inline details.** Each entry opens its own inline details independently of its
  neighbours and offers copy (arguments, result or text), arguments, result, duration, status and
  a truncation note. Truncation uses the existing sticky flag; missing results and unknown
  durations render as absent/unknown, never as zero.
- **Grouping with individual access.** Adjacent equivalent actions (same tool/kind and outcome
  shape) may group into one row; every member stays individually reachable, expandable and
  copyable. Grouping is presentation-only and never merges index entries.
- **Parity with live voice activity.** The same IDs, ordering, kinds and summary behavior apply to
  text and voice replies, live and settled. Planned voice turns deliver activity live as it
  happens, not only at terminal reconcile; the current terminal-only voice artifact behavior
  (ADR-0022) is a gap this work closes and would amend on implementation.

### Provider-independent TTS and speech eligibility

- **Structure-based eligibility.** Speech-eligible text is determined by observed reply structure
  (first technical round, tool-call boundaries, successful completion) and by channels a provider
  actually exposes. Ordinary text is classified by round as in the activity model (tool-bound
  text is commentary; only the successful last round's text is final) even without provider
  channels; classification uses no text heuristics.
- **First technical round.** If the reply's first technical round (its first LLM round, before
  any tool-call boundary) produces speech-eligible text, it streams to TTS as it arrives under
  the existing phrase splitting and limit. At a tool-call boundary, buffered text is flushed so
  it is not lost, and an already open playback run stays open (not detached or closed) while the
  action executes and across the following rounds. If the first technical round has no
  speech-eligible text, the next round's text is never substituted for it: silence stays silent.
- **Subsequent rounds.** After the first tool boundary, later rounds' text is not streamed into
  speech as it arrives; only the final text of a successfully completed reply is spoken, after
  completion is observed. Text from failed, cancelled or interrupted replies is not spoken under
  this final rule.
- **First round is final.** When the first technical round is also the final reply (no tool
  boundary), its text streams once and the final step is skipped: no double speaking.
- **Action-only success.** A reply that completes successfully with an action/tool result and no
  final text is allowed; no additional speech is produced for the missing final step (even when
  the first technical round was already spoken), and the missing final text is not a speech
  failure (planned amendment to the current empty-reply speech rule on implementation).
- **No extra LLM requests or prompts.** Speech eligibility adds no extra LLM requests and no
  prompt instructions that force a final answer; this rule does not constrain TTS request counts.
- **Decision input.** The interruption policy's `currentReply` field carries only the current
  reply's speech-eligible text (what the reply exposes for speech under these rules), not
  reasoning, action arguments/results or other non-eligible text; the existing context budget and
  trimming still apply to the field.
- **Interruption rules unchanged.** Barge-in still requires `bargeIn` enabled and an active
  playback run; without a Decision model, valid STT still yields immediately; silent thinking
  (no playback) creates no new interruption point; TTS failure handling, fallback precedence and
  arbitration behavior are unchanged; stop-playback and Lily-voice suppression keep their current
  semantics.

### Agreed direction (implementation deferred) and undecided questions

Agreed direction is accepted with implementation deferred; none of it is implemented or
scheduled now. The last list records the questions that remain undecided.

**Agreed direction, implementation deferred:**

- **External task role.** OpenCode stays the future external model-invoked tool/subagent with its
  own dialogue window (item 14, [opencode.md](../integrations/opencode.md)), not an in-house Lily
  worker. Lily keeps one persona and its existing engine-profile model; no second persona or
  profile system.
- **Concurrent independent tasks and barge-in.** Multiple independent OpenCode tasks may run
  concurrently and survive barge-in; barge-in never cancels or stops them.
- **Acceptance versus completion.** A short launch success reports a task as accepted, not as
  externally completed; acceptance and external completion are distinct states.
- **Explicit cancel only.** Only an explicit user UI action or request cancels a task; barge-in
  is never a task cancel.
- **No spoken progress; result announcement.** No spoken progress or status speech. Lily announces
  a task's result at the next conversational pause without interrupting her speech; paused
  playback is not a conversational pause and does not trigger an announcement.
- **Quick local tools stay turn-bound.** Quick local tools remain tied to the turn.
- **Thinking interruptions unchanged.** No interruption point without playback; reasoning-only
  phases stay non-interruptible.
- **Replay and context unchanged.** The activity index never changes replay or the context
  budget; any future change is separate.
- **TTS failure isolation deferred.** Current whole-turn speech failure behavior stays; isolating
  one failed phrase or entry is later work with implementation deferred.

**Undecided:**

- **Exact result-announcement timing:** which states count as the next conversational pause and
  the exact delivery point of the announcement.
- **Restart semantics:** what continues, is reconciled or is marked failed after an app restart.
- **Ambiguous cancel:** which explicit user gesture or request cancels when several tasks run or
  a task is queued.
- **Launch race:** cancellation or navigation arriving while a tool or external task is still
  launching, before an ID exists to cancel.
- **Long local tools:** whether and how to answer a status question during long local execution,
  and whether to move a long local tool to the background at all.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| Duplicate reasoning, text and action payloads into the activity index | Rejected: a second source of truth drifts on clipping, edits and moves and doubles storage; stable-ID references keep canonical data authoritative |
| Keep per-kind cards above the bubble and add a separate summary line | Rejected: fragments chronology, rounds and errors; for replies with reasoning, commentary or actions one compact summary line shows current action, counters and errors |
| Hide or collapse the activity line entirely | Rejected: when the reply has reasoning, commentary or actions the single summary line stays visible, and only the entry list and entry details collapse; final-only plain text has no summary line |
| Backfill order, rounds and timing for legacy rows | Rejected: order was never observed; legacy rows stay unordered in a stable legacy order with no invented rounds |
| Persist summary and entry expansion in SQLite alongside the index | Rejected: expansion is presentation-only per client and needs no backend contract or migration; local state/ID storage survives restart, switches and moves |
| Derive kinds only from provider channels or text heuristics | Rejected: providers without channels still need commentary versus final; Lily classifies ordinary text by round (tool-bound = commentary, successful last = final) and keeps exposed channels, never text heuristics |
| Deliver voice activity only at terminal reconcile (status quo) | Rejected: planned parity requires live voice activity like text; terminal-only delivery is a gap |
| Speak every round's streamed text (status quo) | Rejected: speaks intermediate planning text and risks double speaking; first-round streaming plus final-only after completion is predictable and provider-independent |
| Substitute the next round's text when the first technical round is silent | Rejected: breaks the timing the user hears and ties one round's speech to another round's output; silence remains silent |
| Stream final-round text live before completion is known | Rejected: text that turns out to be intermediate is spoken; final text waits for successful completion |
| Force a final answer or add a hidden prompt when an action succeeds without text | Rejected: extra LLM requests/prompts and costs; an action-only success is a normal outcome |
| Feed the whole accumulated reply (including reasoning) to the Decision model | Rejected: the arbiter should judge only what is actually speech-eligible; reasoning and action payloads are excluded |
| Change replay or the context budget to include activity | Rejected: index is presentation metadata; provider input and token estimate stay unchanged |
| Separate in-house worker harness or profile system for external tasks | Rejected: agreed direction keeps OpenCode an external tool/subagent (item 14) and Lily keeps one persona and profile model |
| Cancel OpenCode tasks on barge-in | Rejected: agreed direction cancels tasks only through an explicit user UI action or request; barge-in never cancels them |
| Treat a short launch success as external completion | Rejected: agreed direction treats launch success as accepted, distinct from later external completion |
| Add spoken progress for actions | Rejected: agreed direction has no progress speech; Lily announces the result once at the next conversational pause without interrupting, and not during paused playback |

## Consequences

- **Persistence (implemented via the SQLite schema amendment):** the planning-time
  `activity_json` column was replaced before first application by migration 6's
  `messages.activity_version` plus `STRICT` `message_tool_calls`, `message_activity_rounds` and
  `message_activity_entries` tables; atomic message writes, typed restore validation and move
  preservation are implemented. Canonical artifacts keep stable-ID segments while existing caps
  and `Truncated` stay unchanged.
- **Presentation change (implemented):** the single summary line supersedes the separate reasoning
  and tool-call cards above the bubble from ADR-0022 (artifact caps, storage and live events stay
  unless separately amended); summary and entry expansion state is local IDs/state only; live
  voice activity parity amends ADR-0022's terminal-only voice artifact rule. No new dependency
  was added.
- **Speech change (implemented):** multi-round replies no longer speak every streamed delta; the
  first technical round may be heard before tool work, then silence while acting and the final
  text after completion. An action-only success adds no extra speech even if the first round was
  already spoken. This amends ADR-0011/ADR-0018 input selection, the empty-reply speech rule, and
  the ADR-0010/ADR-0012 `currentReply` field content.
- **Trade-offs accepted:** first-round text can be preamble the user hears before tool work;
  silent first rounds produce no filler speech; grouping must keep every member individually
  accessible; activity metadata is deliberately optional with generic fallback; summary and
  entry expansion state is client-local and not synchronized across machines.
- **Risks to watch in implementation:** live/snapshot ID and ordering drift, exchange moves
  racing reconcile, unknown future schema versions, provider channel variance, live voice
  activity delivery, single-line summary accessibility, and the undecided long local tool
  questions (status during long execution and backgrounding).
- **Unchanged:** replay and the chat-history token estimate, barge-in triggers, fallback
  precedence, TTS failure handling, stop-playback and Lily-voice suppression keep their prior
  contracts. The agreed direction above remains accepted with implementation deferred, not as
  shipped behavior or scheduled work; the questions listed as undecided remain open.

## Verification goals

These were the verification goals for the implementation; automated coverage is listed under
Implementation. The manual real-provider checks remain pending and are not verified yet.

- **Model and persistence:** versioned index round-trip; unknown version/kind/metadata fallback;
  malformed index rejected on read; legacy `NULL` rows load unordered without inferred order or
  timing; stable IDs match canonical artifacts; arguments and results keep independent 16 KiB
  caps; ordinary text without provider channels classifies tool-bound rounds as commentary and a
  successful last round as final (bubble/Copy target), while exposed channels are preserved;
  index and message commit atomically; exchange move preserves message, index, order, IDs and
  observed timing; replay requests and token estimates are byte-for-byte unchanged with or
  without an index.
- **Live/snapshot consistency:** live entry IDs and order match the later snapshot; reconcile
  does not duplicate or reorder; live voice activity is delivered as it happens, not only at
  terminal reconcile; summary and entry expansion state is keyed on stable IDs and survives
  restart, conversation switch and move.
- **Speech eligibility:** first technical round streams and flushes at a tool boundary while
  playback stays open; silent first round is never substituted; later-round text is not streamed
  live and only successful final text is spoken after completion; first-equals-final is spoken
  once; action-only success adds no extra speech even when the first round was already spoken and
  no speech error; failure/cancel speaks no final text; no extra LLM request or prompt change;
  Decision `currentReply` contains only speech-eligible text.
- **Interruption invariants:** barge-in requires `bargeIn` enabled and active playback; no
  Decision model yields after valid STT; reasoning-only/silent thinking creates no interruption
  point; TTS failure, fallback precedence and arbitration behavior stay unchanged.
- **UI behavior:** summary line above the bubble present only when reasoning, commentary or
  actions exist (absent for final-only plain text), always visible when present with no hide
  state; new replies with a summary line start collapsed; summary line shows current action plus
  cumulative semantic counters and errors; summary and entry expansion both persist locally as
  state/IDs only; each entry
  independently expands with copy, arguments, result, duration, status and truncation; adjacent
  equivalent actions group with per-member access; kinds distinguish exposed
  reasoning/commentary/final with generic fallback for providers without channels; reasoning
  summary shows measured duration only; text/voice and live/settled parity; keyboard and
  accessible names; no duplicate live-region announcements.
- **Manual real-provider checks:** providers that expose distinct reasoning/commentary/final
  channels, providers that expose none, and tool-calling providers with multi-round replies.

## SQLite schema amendment (owner decision, 2026-12-30)

The owner adopted the final integrated SQLite schema after implementation review (Chisa review
PASS), replacing the planning draft's nullable `activity_json` column before that draft migration
was ever applied to a database. The draft `00006_message_activity.sql` was replaced in place as
SQL-only goose SQL; no live database was migrated.

- **Decision.** Migration 6 keeps `messages.reasoning` from migration 5, adds nullable
  `activity_version INTEGER` (`NULL` = legacy or no index, `CHECK` >= 1), and moves tool calls and
  the activity index into `STRICT` relational child tables keyed by message ID:
  `message_tool_calls`, `message_activity_rounds` and `message_activity_entries`. The v5
  `tool_calls_json` column is converted once into `message_tool_calls` rows and dropped; there is
  no `activity_json` column and no JSON codec for artifacts at runtime.
- **Tool calls.** `message_tool_calls` stores typed columns (`id`, `name`, `arguments`, `result`,
  `status`, `is_error`, `duration_ms`, `truncated`) with `CHECK`s, per-message `position` and
  unique ID, and FK cascade. `arguments` and `result` remain opaque text and are not required to
  be valid JSON; the 16 KiB caps and clipping stay domain rules.
- **Activity.** `message_activity_rounds` holds `(message_id, round_number)`, boundary and observed
  nanosecond timing; `message_activity_entries` holds `(message_id, position)`, stable `entry_id`,
  kind/placement, optional range, timing, trusted metadata and `tool_call_id`, with FK cascades to
  the message, round and tool call plus `CHECK`s matching version-1 entry invariants. Restore is
  typed (no JSON decoding); malformed rows, invalid ranges/rounds/references/timing,
  out-of-sequence positions or activity rows without `activity_version` yield `ErrCorruptData`.
  Unknown future versions still restore as a generic fallback entry and are not preserved
  losslessly on rewrite.
- **Strict v5 conversion.** The migration validates `tool_calls_json` in SQL before dropping it:
  invalid JSON/JSON5, non-array containers, non-object elements, unknown or duplicate record keys,
  missing required or wrong-typed fields (optional `isError`/`truncated` default false), invalid
  enum/flag/duration values, duplicate IDs/positions, calls on non-assistant messages and running
  calls on terminal messages abort the transaction. The original v5 schema and rows remain
  intact on rollback, and startup fails on the migration error until the data is fixed and the
  migration retried.
- **Down and tests.** `Down` is test/local-development only: it rebuilds `tool_calls_json` from
  `message_tool_calls` (NULL when no calls), drops the child tables and `activity_version`, and
  loses activity data. Migration and repository tests run on temporary SQLite databases under
  `t.TempDir()`; no live database was used.
- **Rationale.** Typed columns, `CHECK` constraints and foreign keys enforce artifact shape and
  cross-references in SQLite itself instead of re-validating an opaque JSON blob in Go; avoiding a
  JSON codec removes unknown-key and type-coercion edge cases at runtime, while the strict
  one-time conversion fails closed rather than silently dropping unknown or duplicate v5 fields.
  Stable child positions keep append/update-only writes simple; reordering existing child rows is
  not supported.

## Implementation (2026-12-30)

The planned scope above is implemented; the agreed direction (OpenCode tasks, result
announcements) and the undecided questions remain unchanged, deferred and not implemented.

- **Model and persistence:** assistant messages carry a version-1 ordered activity index stored in
  migration 6's `message_activity_rounds`/`message_activity_entries` rows plus
  `messages.activity_version` (tool calls live in `message_tool_calls` rows) and written
  atomically with the message row; exchange moves keep message IDs, so child rows stay attached.
  Entries are `reasoning`, `commentary`, `final`, `action` or `generic`; text/reasoning entries
  are UTF-8 byte ranges into canonical content/reasoning and action entries reference
  `ToolCallRecord` IDs, so payloads and caps stay canonical. Ordinary
  text is classified by round without text heuristics: tool-bound text is commentary and a
  successful last round is promoted to final; failed/cancelled replies have no final. Optional
  trusted tool metadata (`SemanticMetadata`: kind, label, icon, group) comes only from tool
  registration (the built-in `create_conversation` declares
  `conversation`/`Create conversation`/`message-square-plus`/`conversation`); unknown/missing values
  fall back to the tool name/kind. Replay and the chat-history token estimate are byte-for-byte
  unchanged (tested with and without an index).
- **Compatibility limits:** legacy rows with `activity_version = NULL` (and v5 rows without tool
  calls) load without an index and render in stable legacy order; invalid rows, ranges, rounds,
  references or positions fail restore as `ErrCorruptData`. Unknown future index versions decode
  to a generic fallback entry (invalid kinds are corrupt data). An unknown future version is
  **not losslessly preserved on rewrite**: saving such a message keeps the version number but
  writes the generic fallback entry instead of the original entries. Live state after a terminal
  save failure may temporarily differ from the restored snapshot (persisted reconciliation wins on
  reload).
- **Presentation:** the separate cards are replaced by one compact summary line above the bubble
  when reasoning, commentary or actions exist (final-only plain text has none); it is always
  visible, starts collapsed, and expands inline to ordered entries. While a round is open its
  text shows provisionally in the bubble until classification; after classification commentary
  and actions live in the entries and the bubble plus message-level Copy show final text only.
  Action rows use the tool name with metadata for counters/grouping; adjacent equivalent actions
  group with every member individually reachable. Each entry expands independently with status,
  measured duration (absent when unknown), error, text/arguments/result, truncation note and its
  own Copy. Summary and group/entry expansion are keyed by persistent IDs only in localStorage
  `lily.chat.activityExpansion` (`summary` flag, group/detail ID lists; no payloads); stale IDs are
  ignored and storage failures leave in-memory state. Live `reply.activity` updates, snapshot
  `GetConversation` activity and exchange moves share stable IDs/order; legacy or unknown shapes
  fall back to content/generic rows without inventing order or timing.
- **Voice parity:** voice turns deliver live `reply.reasoning`/`reply.tool`/`reply.activity` on a
  separate `LiveReplySink` that bypasses the voice event buffer and spool, so reasoning and tool
  payloads never enter `voice_event_spool`; stored artifacts remain available through `Messages`.
- **Speech eligibility:** conversation emits explicit `SpeechEvent` signals (`first_round`,
  `tool_boundary`, `final` with projected final text and `AlreadyStreamed`). The first technical
  round streams to TTS under the phrase limit and flushes at a tool-call boundary while keeping
  the playback run open; a silent first round is never substituted. Later rounds stream to the UI
  and persist but are not voiced live; only confirmed final text after successful completion is
  spoken through the splitter once. First-equals-final speaks once; a successful action-only reply
  adds no speech and is not a failure; a truly empty reply still fails. Failed/cancelled replies
  speak no final text. Decision `currentReply` carries only speech-eligible text. Barge-in
  triggers, fallback precedence, TTS failure handling, stop-playback and Lily-voice suppression
  are unchanged.
- **Verification at implementation:** Go build, tests, `-race` (including SQLite `-race`) and
  lint; frontend build, typecheck, lint and `node:test` (256 tests); mock browser checks and fake
  voice Go end-to-end (`internal/bootstrap/speech_flow_e2e_test.go`) passed. SQLite migration and
  activity tests ran on temporary databases under `t.TempDir()`. Not verified: real providers
  (distinct-channel, channel-less and multi-round tool callers), audio hardware, the native
  desktop shell and a live database. The manual real-provider checks above remain pending.

See [conversation-contracts.md](../architecture/conversation-contracts.md),
[audio-pipeline.md](../architecture/audio-pipeline.md), [barge-in.md](../architecture/barge-in.md),
[persistence.md](../architecture/persistence.md), [domain-model.md](../architecture/domain-model.md),
[design/chat.md](../design/chat.md), [design/voice.md](../design/voice.md),
[testing.md](../standards/testing.md), [testing-voice.md](../standards/testing-voice.md),
[product-decisions.md](../product-decisions.md), [ADR-0006](0006-app-tools.md),
[ADR-0010](0010-decision-model-arbiter.md), [ADR-0011](0011-streaming-tts.md),
[ADR-0012](0012-decision-context-budget.md), [ADR-0018](0018-tts-phrase-limit.md),
[ADR-0022](0022-lively-chat-rendering.md), [ADR-0025](0025-standalone-tools.md),
[ADR-0026](0026-voice-capabilities-playback-suppression-and-metering.md).
