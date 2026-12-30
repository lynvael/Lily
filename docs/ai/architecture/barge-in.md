# Barge-in and interruption

Status: Current
Scope: hands-free voice interruption: the `bargeIn` trigger, barge-in flow and states, the
optional decision-model interruption policy owned by Lily (settings snapshot, request, context
budget, outcome resolution, fallback classification, defaults) and the `voice.interruption`
payload. Voice executes decisions and records usage; Lily owns the policy. Interface types:
[voice-contracts.md](voice-contracts.md#interruption-port); Lily's domain and outbound ports:
[domain-model.md](domain-model.md#context-lily-core) and [ports.md](ports.md#port-map); echo
processing: [echo-cancellation.md](echo-cancellation.md); UX:
[design/voice.md](../design/voice.md).
Decisions: [ADR-0007](../decisions/0007-barge-in-arbiter.md),
[ADR-0010](../decisions/0010-decision-model-arbiter.md),
[ADR-0012](../decisions/0012-decision-context-budget.md),
[ADR-0024](../decisions/0024-one-lily-entity.md),
[ADR-0034](../decisions/0034-silence-barge-in-outcome.md),
[ADR-0038](../decisions/0038-manual-microphone-sensitivity.md).

## Trigger and flow

`bargeIn=false` (explicit off, including the honored saved value) is the half-duplex fallback:
frames during `speaking` are dropped. With `bargeIn=true` (default on for fresh and
legacy-missing settings) and the mic enabled, capture and VAD stay active during `speaking` in
shared mode; toggling `bargeIn` while the mic is on resets VAD/segmenter (not AEC). Hands-free
barge-in relies on the always-on progressive Sparse→Speex AEC
([echo-cancellation.md](echo-cancellation.md)).

1. During `speaking`, a speech start through the segmenter gate (Silero indicates speech and the
   frame RMS reaches speech-start sensitivity; [audio-pipeline.md](audio-pipeline.md#speech-segmentation))
   → `speaking → capturing`, event `BargeInDetected`,
   `interrupting=true`. Barge-in is entered only when an active turn with an open playback run
   exists; speech during `speaking` without one (e.g. between a retort decision and its playback)
   is ignored and logged as `voice: barge-in speech ignored`. Playback and TTS keep running
   until a decision.
2. Speech starts → voice calls the interruption prepare once for this attempt. The adapter
   delegates to Lily, which snapshots the interruption settings (`arbiterProfileId`,
   `arbiterSystemPrompt`, `defaultModel.systemPrompt`, `arbiterRetortPrompt`) at speech onset.
   Changes apply from the next attempt. `Configured()` is true only when the trimmed decision
   profile ID is non-empty. A prepare error logs `voice: read arbiter config` and leaves the
   attempt unconfigured (immediate yield after STT).
3. Speech ends → `capturing → transcribing`; STT produces the phrase. If barge-in speech is
   discarded, yields an empty transcript or STT fails while interrupting, `interrupting` clears
   and the session returns to `speaking` without cancelling the reply or playback.
4. `DisableMic` during `capturing`/`transcribing`/`arbitrating` cancels the barge-in
   capture/arbitration, returns to `speaking` (Lily continues), discards the phrase, and clears
   the pending barge-in phrase queue. If the turn's speech was suppressed by stop-playback or
   Lily-voice off/read error while barge-in is in flight, capture and the pending decision are
   preserved but the turn silently normalizes to `thinking` (or finishes) instead of returning
   to a false `speaking` state; `yield`/`retort`/`silence` keep ordinary cancellation and drain,
   and a new barge-in still requires an actual playback run
   ([audio-pipeline.md](audio-pipeline.md),
   [ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)). An
   accepted typed send during any barge-in phase or while residual playback of a terminal reply
   remains cancels/aborts the pending voice capture/STT/arbitration attempt, retires the previous
   turn's residual playback, and starts the typed turn after the previous stream settles; the
   stale STT/arbiter callback and any late phrase ack are inert and never create a message. An
   active-turn failure (reply failure, stream error, playback/TTS error) while in
   `capturing`/`transcribing`/`arbitrating` is **deferred** until the decision: a reply-kind
   failure stops stream handling (generation cancelled, reply failed emitted immediately) and a
   playback-kind failure closes the deferred ack and cancels playback; after the decision the
   failure is applied or the turn settles to `speaking` — `continue`/`retort` with playback
   already finished/failed finish or fail the turn, `yield`/`silence` replace it. Interruption is
   never entered without an active turn/playback.
5. A ready transcript moves `transcribing → thinking` (no arbiter) or `transcribing →
   arbitrating` (arbiter configured); arbiter availability comes from the prepared snapshot.
   A decision (valid only from `arbitrating`; else `ErrInvalidDecision`) maps `continue →
   speaking`, `yield`/`retort`/`silence → thinking`, and clears `interrupting`
   ([domain-model.md](domain-model.md)).

## Interruption policy

Arbitration is optional: `arbiterProfileId` in `settings.json` references a `decision` profile
([ADR-0009](../decisions/0009-profiles-and-secrets.md)); empty or blank means no arbiter →
immediate yield on any speech during `speaking` with no decision usage record. Lily owns the
policy as a decision-model arbitration scenario over the same Lily entity; defaults and outcome
rules stay in Lily's domain. The arbiter runs only for barge-in speech during `speaking`; it is
not an ordinary-turn policy. Voice calls resolve after STT under its outer timeout
(`defaultArbiterTimeout = 3 s`, overridable) and receives the interruption result; the adapter
maps it to the voice port; voice executes the decision and records usage.

- **Call chain**: voice → interruption port → Lily service delegates → Lily arbiter → Lily domain
  and outbound ports (generation is not used for interruption; history, interruption settings
  provider and decision-model factory are consumed by the arbiter). The arbiter owns per-decision
  provider build/close, prompts, budget and the interruption scenario; defaults and resolution
  rules are in the Lily domain.
- **Timing**: the voice outer 3 s context covers history loading and the decision stage. Lily's
  inner `DefaultDecisionTimeout = 1200 ms` (positive required) starts after history is loaded and
  bounds model build, state budget, decision and model close. The result duration measures that
  inner stage whenever it starts (excludes history, includes build and close); it is zero when
  the stage never starts.
- **Context**: Lily reads the last 12 stored messages through the history port (the SQL tail).
  It trims each text, skips empty messages, and formats `role: text` joined by newline. History
  errors are best-effort: logged and the context field omitted; they do not fail the decision.
  If the outer context is already cancelled after history, the result is a failed yield with
  fallback `cancelled` and `Attempted=false`.
- **Snapshot**: resolving uses only the prepare snapshot (settings read once at speech onset); it
  never re-reads settings. A missing/blank profile or blank user phrase returns
  `Attempted=false`, failed yield (`ErrInvalidInput`).
- **Model and question**: the arbiter scenario builds a fresh decision model per decision from
  the decision-model factory (profile resolved from settings on each build) and always closes it
  afterwards (close errors log and never override the result). One choice question key
  `"interruption_decision"` with fixed options `yield`, `continue`, `retort`, `silence`;
  instructions are the trimmed configured system prompt or the domain default; criteria map the
  keys to `null`. The built-in prompt reserves `silence` for an explicit request to stop talking
  or not answer (for example "be quiet", "shut up", "don't answer") and tells the model to yield
  when in doubt. Wire schema and provider parsing: [engines.md](engines.md) and
  [providers.md](providers.md#decisions-typesafe-jev-protocol).
- **State**: JSON object `{systemPrompt?, context?, currentReply?, userPhrase}` with trimmed
  values; `systemPrompt` is `defaultModel.systemPrompt`, `context` is the formatted history,
  `currentReply` is only the current reply's speech-eligible text exposed so far (first-round
  speech text streamed to TTS plus confirmed final text after successful completion; never
  reasoning, action arguments/results or later-round non-spoken text), `userPhrase` is the STT
  transcript. Dialogue streams without speech signals fall back to accumulated reply text. Empty
  fields are omitted. The context budget trims the state before sending.
- **Response**: the decisions adapter implements only the provider protocol: it parses usage
  before semantic validation (returned on refusal/invalid-answer errors too), maps refusal to
  the refused sentinel, maps missing/invalid answer, unknown choice or invalid
  confidence/probabilities to the invalid-response sentinel, and returns the result with the
  profile's threshold, usage and answer snapshot (raw 2xx body ≤ 64 KiB; nil when no body was
  read or JSON parsing failed). Lily trims the returned choice, treats an unknown choice as
  invalid response, and compares `confidence < threshold` (equality passes) to mark the attempt
  failed with low confidence. Usage and answer propagate through failures.
- **Resolution**: Lily computes one effective outcome for execution and usage detail. A
  caller-supplied fallback wins → `yield` with no directive. Otherwise a valid `yield`/`continue`/
  `silence` applies with an empty directive; `retort` returns the transient directive (trimmed
  `arbiterRetortPrompt`, or the default retort prompt when blank) and any attempt error resolves
  to `yield`. The interruption result carries decision, directive, fallback, attempted, failed,
  duration, profile ID, tokens, answer and error; bootstrap maps the answer plus effective
  outcome into the voice decision detail (effective is the applied decision; fallback is `""`
  only when the model decision applied).
- **Defaults**: the default decision system prompt and retort prompt live in the Lily domain;
  bootstrap passes them to the UI for display. The retort default is: `The user interrupted you
  while you were speaking. Respond in character with a short, emotional, annoyed or cheeky
  comeback that fits the conversation context.` Wiring and construction errors of the Lily
  service abort startup; voice requires a non-nil interruption dependency (`ErrInvalidOption`).

## Context budget

[ADR-0012](../decisions/0012-decision-context-budget.md) trims the state to the model's window;
Lily owns the implementation:

| Rule | Value |
|---|---|
| Window | profile `context_window` (default 16384, 1024..131072); fallback 16384 if no reporter or `<= 0` |
| Reserves | 256 output + 128 request tokens |
| Estimate | `ceil(runes / 2)` (conservative, no tokenizer) |
| Usable | `usableTokens = window − 256 − 128 − estimate(instructions)`; `usableRunes = usableTokens × 2` |
| Shares | `systemPrompt 15%`, `context 35%`, `currentReply 25%`, `userPhrase 25%`, each capped by demand |
| Leftover | water-fill `userPhrase → currentReply → context → systemPrompt` |
| Truncation | `userPhrase`/`systemPrompt` keep head; `currentReply` keeps tail; `context` keeps tail dropping oldest lines whole (rune-tail of newest if alone over budget) |
| Impossible fit | `usableTokens <= 0` → invalid config; attempt fails as fallback `provider_error`; voice warns and yields |

Truncation is UTF-8 rune-safe; empty fields are omitted from the JSON; the total state never
exceeds the usable runes.

## Outcomes

Every barge-in phrase becomes an ordinary user message; outcomes differ in whether the turn
continues, whether a new reply is generated and whether a retort directive is added
([ADR-0010](../decisions/0010-decision-model-arbiter.md),
[ADR-0034](../decisions/0034-silence-barge-in-outcome.md)).

| Outcome | State | Generation / playback | Phrase handling |
|---|---|---|---|
| `yield` | `→ thinking` | cancel playback/TTS and LLM generation; cancel and **drain** the old dialogue stream to terminal/end | clear pending queue; send pending + current phrase in order as one batch, directive empty → ordinary reply |
| `continue` | `→ speaking` (suppressed turn normalizes to `thinking`/finished) | keep generation and playback; Lily finishes reply (suppressed: no playback) | append to pending queue; at natural reply end send pending in order as one batch (no directive) → ordinary reply |
| `retort` | `→ thinking` | same cancellation and drain as `yield` | clear pending queue; send pending + current phrase as one batch with the interruption directive as turn directive; ordinary assistant message |
| `silence` | `→ thinking`, then `listening`/`idle` after commit | same cancellation/drain as `yield`; terminal reply unchanged | clear pending queue; atomically save pending + current as user messages only (no reply/TTS; `voice.interruption` after commit) |

- **Silence batch append**: `silence` takes the same pending + current batch as `yield`, cancels
  playback/TTS and LLM generation, and drains the old reply stream exactly like `yield`; an
  already terminal reply keeps its stored result. After the old stream drains, the batch is
  appended through the dialogue port's `AppendUserMessages` and the turns coordinator's
  admission: it validates a non-empty batch of non-blank texts, rejects while any assistant
  reply is active (`ErrGenerationInProgress`), writes all user rows in one transaction or
  nothing, and creates no assistant message, reply generation, TTS/playback or `reply.*` events.
  The stored rows are ordinary completed user messages in history and future dialogue context.
  The session stays `thinking` while the old reply cancels/drains and the append runs; after
  success `ReplyFinished` returns to `listening` when the mic is enabled, otherwise `idle`.
  Each saved phrase's STT usage is bound to its appended user message ID after commit, even when
  the attempt was superseded; failed, canceled or aborted attempts without a commit release usage
  unattributed.
- **Silence event and failure**: only after a successful commit does voice emit each phrase as
  `voice.transcript` and emit `voice.interruption` with decision `silence`; the payload's
  `transcript` is the current phrase. A write failure emits no `voice.interruption`, returns to
  `listening`/`idle` with `voice.state` error `failed to save message` (a `voice.runtime` error in
  the UI), and is never retried automatically. An accepted typed send or new turn cancels a
  pending deferred silence append before it starts and cancels an in-flight append; if a commit
  already succeeded (including when the attempt was superseded), its transcript and
  `voice.interruption` events are still emitted so the UI reconciles the committed history, but
  the handler does not change a newer turn's state, playback or pending work. A canceled or
  failed stale append emits no event and no error. Microphone off during a silence append does
  not cancel it; it completes and returns to `idle`. `Stop` cancels an in-flight append.
- **No arbiter**: a ready transcript moves `transcribing → thinking`, clears `interrupting`,
  emits the decided event as `yield`; no `arbitrating` state and no usage entry.
- **Pending phrase queue**: in the voice app, at most 4 entries; further phrases are dropped with
  a warning. Cleared on `DisableMic`, `yield`/`retort`/`silence` and before a batch send; this is
  barge-in `continue` phrase batching, not a send queue. A new turn is accepted only when no
  reply is active ([ADR-0028](../decisions/0028-one-lily-one-history.md)).
- **Explicit typed text**: typed sends bypass the decision model entirely. If a typed send is
  accepted after a previous terminal reply whose TTS/playback is still residual, the shared
  coordinator retires/suppresses that playback as an interruption before the new turn starts
  speaking; the old reply stays terminal with unchanged stored result. A rejected (active reply)
  or stale send does not interrupt playback.
- **Stale voice input**: an accepted text turn cancels pending unaccepted voice sends, clears
  in-flight capture/STT/arbitration, drops late STT/arbiter completions and blocked phrase acks,
  and ignores stale admission sequences in the shared reader, so late transcripts never become
  messages and never disturb the new reply.
- **Retort**: Lily supplies the directive (trimmed configured prompt or default). Voice passes
  it as the directive to dialogue send; bootstrap routes through Lily's send path, which builds
  a pure per-turn composer; conversation applies it to a copy of the active profile's system
  prompt under the service admission lock for that turn only and never persists it
  ([domain-model.md](domain-model.md#context-lily-core)). No separate retort message, no
  assistant-message recording call, no standalone retort TTS; the reply is persisted, streamed
  with `reply.*` and voiced normally. If the main LLM fails it is an ordinary failed turn; a
  playback failure after `reply.done` reports via `voice.state`.
- **Drain**: the old stream is drained on `yield`/`retort`/`silence` to observe settlement and
  order terminal events before the next send or user-message append through the shared turn
  coordinator
  ([conversation-contracts.md](conversation-contracts.md#stream-emission-and-terminal-claim)).
- **Speech eligibility scope**: provider-independent speech eligibility changes only which reply
  text is spoken and therefore what `currentReply` contains. Barge-in still requires `bargeIn`
  enabled and an active playback run; without a decision model valid STT yields immediately;
  silent thinking (no playback) creates no interruption point; fallback precedence, arbitration,
  TTS failure handling, stop-playback and Lily-voice suppression keep their semantics
  ([audio-pipeline.md](audio-pipeline.md#speech-eligibility-and-live-voice-activity),
  [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)).
- **Cancel scopes**: `yield`/`retort`/`silence` cancel both LLM generation and playback (TTS
  worker, phrase queue, playback stream); `continue` and `DisableMic` cancel neither; hard
  stop/shutdown/context cancel both
  ([audio-pipeline.md](audio-pipeline.md#cancellation-errors-backpressure)).

## Fallback classification and precedence

Lily classifies every decision error and normalizes the outcome to `yield`: precedence `cancelled`
→ `timeout` → `low_confidence` → `refused` → `invalid_response` → `rate_limited` →
`unauthorized` → `invalid_request` → `provider_error`. Cancellation wins over deadline; a
provider error joined with deadline maps to `timeout`. `invalid_response` includes unknown/blank
choices and invalid adapter answers; model-independent failures such as oversized instructions
map to `provider_error`. The fallback is computed once in Lily's arbiter scenario and carried in
the interruption result and the usage detail (`""` only when the model decision applied;
[voice-contracts.md](voice-contracts.md#voice-usage-entries)). A failed result still propagates
tokens and answer when the provider returned them. Decision errors are logged without user text
or secrets.

## Interruption event payload

`voice.interruption {sessionId, decision, transcript}` carries the effective decision and
transcript. `yield`/`continue`/`retort` emit it before the state transition; `silence` emits it
only after a successful batch commit (including a commit that completed after supersession, for
history reconciliation; `transcript` is the current phrase and each saved phrase also emits
`voice.transcript`). A failed or canceled silence append emits no `voice.interruption`;
`voice.state` reports `thinking` while the append runs and the `failed to save message` error on
failure. The payload has no `emotion`/`style`/`retort` fields or conversation ID; a contract
check pins event kinds and payload field sets against the UI DTOs. Voice turns mirror the reply
stream with `reply.started/delta/done/failed/cancelled` like text turns through the shared
reader, so the UI shows ordinary chat messages; `yield`/`retort` cancel the previous reply with
`reply.cancelled`
and the batch reply streams as a new assistant message; a retort uses the same ordinary stream.
An accepted typed send retires residual playback without cancelling or rewriting the previous
terminal reply.

## Verification and pending gates

Automated checks cover the arbiter policy, context budget, fallback precedence, voice decision
execution and usage, silence batch append/failure/supersession, user-only append atomicity, and
shared-reader admission/origin/retirement per
[testing-voice.md](../standards/testing-voice.md) and [testing.md](../standards/testing.md). Real
providers, audio hardware, the native desktop shell and a live/user database remain unverified.

**Pending hardware gate**: P3/P6 owner-hardware verification of the combined Sparse→Speex hybrid
remains open (product decisions 55 and 64); status, required evidence and consequence are owned
by [echo-cancellation.md](echo-cancellation.md#verification-and-pending-gates). The pending
criterion includes no VAD speech start and no STT request from echo-only windows. The
echo-dominance gate and its diagnostics were removed (product decision 68; ADR-0019 is
historical). Only owner evidence changes the gate.

## Compatibility

Arbitration types and decision sentinels live in the Lily ports; the provider adapter speaks the
protocol only. The old arbiter adapter, decision-model types and sentinels from the voice ports,
voice-specific arbiter configuration and options, and system-instructions from the conversation
ports are removed; the Lily domain's default retort prompt replaces the former voice port type.
Nil/unconfigured preparation, empty `arbiterProfileId` and any policy failure all behave as
immediate `yield`; a blank configured retort prompt falls back to the Lily default. Ordinary-turn
silent replies remain future ([silent-replies.md](../features/silent-replies.md)); the arbiter
runs only for barge-in and `silence` is not a general no-reply path. There is no conversation ID
or conversation targeting (ADR-0028). Streaming STT is future and does not change the transcriber
or this flow.

## References

- [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0019 echo-dominance gate (historical, withdrawn)](../decisions/0019-echo-dominance-gate.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0034 silence as a barge-in outcome](../decisions/0034-silence-barge-in-outcome.md)
- [voice-contracts.md](voice-contracts.md#interruption-port),
  [domain-model.md](domain-model.md#context-lily-core),
  [audio-pipeline.md](audio-pipeline.md), [echo-cancellation.md](echo-cancellation.md),
  [engines.md](engines.md), [providers.md](providers.md),
  [ports.md](ports.md), [statistics.md](statistics.md),
  [testing-voice.md](../standards/testing-voice.md), [design/voice.md](../design/voice.md)
