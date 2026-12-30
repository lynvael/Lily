# Barge-in and interruption

Status: Current
Scope: hands-free voice interruption: the `bargeIn` trigger, barge-in flow and states, the optional
decision-model interruption policy owned by Lily (settings snapshot, request, context budget,
outcome resolution, fallback classification, defaults) and the `voice.interruption` payload. Voice
executes decisions and records usage; Lily owns the policy. Interface types
(`voice/ports.Interruption`, `InterruptionPreparation`, `InterruptionInput`, `InterruptionResult`,
`ArbiterDecision`) are in [voice-contracts.md](voice-contracts.md#interruption-port); Lily's
domain and outbound ports are in [domain-model.md](domain-model.md#context-lily-core) and
[ports.md](ports.md#port-map); echo processing and the Shadow-only echo-dominance gate are in
[echo-cancellation.md](echo-cancellation.md); UX in [design/voice.md](../design/voice.md).
Decisions: [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
[ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
[ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md),
[ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md).

## Trigger and flow

`bargeIn=false` (explicit off; also the honored saved value) is the half-duplex fallback: frames
during `speaking` are dropped. With `bargeIn=true` (default on for fresh and legacy-missing
settings) and the mic enabled, capture/VAD stay active during `speaking` in shared mode; toggling
`bargeIn` while mic is on resets VAD/segmenter (not AEC). Hands-free barge-in relies on
always-on progressive Sparse→Speex AEC ([echo-cancellation.md](echo-cancellation.md)).

1. During `speaking`, VAD detects user speech → `VoiceSession.Interrupted(now)` (`speaking →
   capturing`, event `BargeInDetected`, `interrupting=true`). Barge-in is entered only when an
   active turn with an open playback run exists (`turn != nil && turn.playback != nil`); speech in
   `speaking` without one (e.g. the gap between a retort decision and its playback) is ignored
   and logged as `voice: barge-in speech ignored`. Playback/TTS keep running until a decision.
2. Speech starts → voice calls `voice/ports.Interruption.Prepare(ctx)` once for this attempt. The
   bootstrap `lilyInterruptionAdapter` delegates to Lily `PrepareInterruption`, which snapshots
   the interruption settings (`arbiterProfileId`, `arbiterSystemPrompt`,
   `defaultModel.systemPrompt`, `arbiterRetortPrompt`) through
   `lily/ports.InterruptionSettingsProvider` (bootstrap `lilyInterruptionSettings` over
   `settings/app.Get`). Changes apply from the next attempt. `Configured()` is true only when the
   trimmed decision profile ID is non-empty. A prepare error logs `voice: read arbiter config`
   and leaves the attempt unconfigured (immediate yield after STT).
3. Speech ends → `capturing → transcribing`; STT produces the phrase. If the barge-in speech is
   discarded (`SpeechDiscarded`), yields an empty transcript (`NoSpeechDetected`) or STT fails
   (`TranscriptionFailed`) while `interrupting=true`, `interrupting` clears and the session
   returns to `speaking` without cancelling the reply/playback.
4. `DisableMic` during `capturing`/`transcribing`/`arbitrating` cancels the barge-in
   capture/arbitration, returns to `speaking` (Lily continues), discards the phrase, and clears
   the pending barge-in phrase queue. If the turn's speech was suppressed by `StopPlayback` or
   `LilyVoiceEnabled` off/read error while barge-in is in flight, capture and the pending decision
   are preserved but the turn silently normalizes to `thinking` (or finishes) instead of returning
   to a false `speaking` state; `yield`/`retort` keep ordinary cancellation and drain, and a new
   barge-in still requires an actual playback run ([audio-pipeline.md](audio-pipeline.md),
   [ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)). An
   accepted typed send during any barge-in phase or while residual playback of a terminal reply
   remains cancels/aborts the pending voice capture/STT/arbitration attempt, retires the previous
   turn's residual playback, and starts the typed turn after the previous stream settles; the
   stale STT/arbiter callback and any late phrase ack are inert and never create a message. An
   active-turn failure (reply failure, stream error, playback/TTS error)
   while in `capturing`/`transcribing`/`arbitrating` is **deferred** until the decision: a
   reply-kind failure stops stream handling (generation cancelled, `reply.failed` emitted
   immediately) and a playback-kind failure closes the deferred ack and cancels playback; after
   the decision the failure is applied or the turn settles to `speaking`
   (`settleSpeakingAfterBargeIn`) — `continue`/`retort` with playback already finished/failed
   finish or fail the turn, `yield` replaces it. `Interrupted` is never entered without an active
   turn/playback.
5. `TranscriptReady(t, arbiterAvailable, now)` moves `transcribing → thinking` (no arbiter) or
   `transcribing → arbitrating` (arbiter configured); `arbiterAvailable` comes from the prepared
   snapshot (`preparation != nil && Configured()`). `InterruptionDecided` (valid only from
   `arbitrating`; else `ErrInvalidDecision`) maps `continue → speaking`, `yield`/`retort →
   thinking`, and clears `interrupting` ([domain-model.md](domain-model.md)).

## Interruption policy

Arbitration is optional: `arbiterProfileId` in `settings.json` references a `decision` profile
([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)); empty or blank = no
arbiter → immediate yield on any speech during `speaking` with no decision usage record. Lily
owns the policy in `internal/lily/arbiter` (a decision-model arbitration scenario over the same
Lily entity, delegated by `lily/app.Service` with its API preserved); defaults and outcome rules
stay in `internal/lily/domain`. Voice calls `Interruption.Resolve(ctx, preparation, input)` after
STT under its outer timeout `defaultArbiterTimeout = 3 s` (`WithArbiterTimeout`), and receives
`InterruptionResult`. The bootstrap adapter maps the result to `voice/ports.InterruptionResult`;
voice executes the decision and records usage.

- **Call chain**: `voice/app` → `voice/ports.Interruption` → `lilyInterruptionAdapter` →
  `lily/app.Service.ResolveInterruption` (delegates) → `internal/lily/arbiter.Arbiter` → Lily
  domain and outbound ports (`Generation[Stream]` is not used for interruption; `History`,
  `InterruptionSettingsProvider`, `DecisionModelFactory` are consumed by `arbiter`). `arbiter`
  owns per-decision provider build/close, prompts, budget and the interruption scenario; defaults
  and resolution rules are in `domain`. No `DecisionModel` port or arbiter wrapper adapter exists
  in `voice` or under `adapters/`.
- **Timing**: the voice outer 3 s context covers history loading and the decision stage. Lily's
  inner `DefaultDecisionTimeout = 1200 ms` (`WithDecisionTimeout`, positive required) starts
  after history is loaded and bounds model build, state budget, `DecisionModel.Decide` and model
  close. `InterruptionResult.Duration` measures that inner stage whenever it starts (excludes
  history, includes build and close); it is zero when the stage never starts.
- **Context**: Lily reads the last 12 stored messages through `lily/ports.History`
  (bootstrap `lilyHistory` over `conversation/app.RecentMessages`, the SQL tail). Trims each
  text, skips empty
  messages, formats `role: text` joined by newline. History errors are best-effort: logged as
  `lily: interruption context` and the `context` field is omitted; they do not fail the decision.
  If the outer context is already cancelled after history, the result is a failed yield with
  fallback `cancelled` and `Attempted=false`.
- **Snapshot**: `ResolveInterruption` uses only the `PrepareInterruption` snapshot (settings read
  once at speech onset); it never re-reads settings. Missing/blank profile or blank user phrase
  returns `Attempted=false`, failed yield (`ErrInvalidInput`).
- **Model and question**: the arbiter scenario builds a fresh `lily/ports.DecisionModel` per
  decision from `lily/ports.DecisionModelFactory` (bootstrap
  `registryFactory[lily/ports.DecisionModel]` over the decision registry, profile resolved from
  `settings/app` on each `Build`), always closes it afterwards (close errors log
  `lily: interruption: close decision model` and never override the result). Prompt helpers live
  in `internal/lily/arbiter/prompts.go`; one choice question key `"interruption_decision"` with
  fixed options `yield`, `continue`, `retort`; `instructions` = trimmed `arbiterSystemPrompt` or
  domain `DefaultDecisionSystemPrompt`; `criteria` maps the keys to `null`. Wire schema and provider
  parsing are in [engines.md](engines.md) and
  [providers.md](providers.md#decisions-typesafe-jev-protocol).
- **State**: JSON object `{systemPrompt?, context?, currentReply?, userPhrase}` with trimmed
  values; `systemPrompt` is `defaultModel.systemPrompt`, `context` is the formatted history,
  `currentReply` is only the current reply's speech-eligible text exposed so far (first-round
  speech text streamed to TTS plus confirmed final text after successful completion; never
  reasoning, action arguments/results or later-round non-spoken text), `userPhrase` is the STT
  transcript. Dialogue streams without speech signals fall back to accumulated reply text. Empty
  fields are omitted (`omitempty`). The context budget below trims the state before sending.
- **Response**: the decisions adapter implements only the provider protocol: parses usage before
  semantic validation (returned on refusal/invalid-answer errors too), maps `refusal` →
  `lily/ports.ErrDecisionRefused`, missing/invalid answer, unknown choice or invalid
  confidence/probabilities → `lily/ports.ErrInvalidDecisionResponse`, and returns
  `DecisionResult` with the profile's `Threshold`, `Usage` and `Answer` snapshot (raw 2xx body
  ≤ 64 KiB; nil when no body was read or JSON parsing failed). Lily trims the returned choice,
  treats an unknown choice as `lily/app.ErrInvalidResponse` + `lily/ports.ErrInvalidDecisionResponse`,
  and compares `confidence < threshold` (equality passes) to mark the attempt failed with
  `lily/ports.ErrDecisionLowConfidence`. `Usage` and `Answer` propagate through failures.
- **Resolution**: `lily/domain.Lily.ResolveInterruption` computes one effective outcome for execution
  and usage detail. A caller-supplied fallback wins → `yield` with no directive. Otherwise a valid
  `yield`/`continue` applies; `retort` returns the transient directive (trimmed
  `arbiterRetortPrompt`, or `DefaultRetortPrompt` when blank) and any attempt error resolves to
  `yield`. `InterruptionResult` carries `Decision`, `Directive`, `Fallback`, `Attempted`,
  `Failed`, `Duration`, `ProfileID` (from the snapshot), `Tokens`, `Answer` and `Err`; bootstrap
  maps `Answer` plus the effective outcome into `voice/ports.DecisionDetail` (`Effective` is the
  applied decision, `Fallback` is `""` only when the model decision applied).
- **Defaults**: `DefaultDecisionSystemPrompt` and `DefaultRetortPrompt` live in
  `internal/lily/domain`; bootstrap passes them to the UI (`WithArbiterDefaultPrompt`,
  `WithArbiterRetortDefaultPrompt`). The retort default is: `The user interrupted you while you
  were speaking. Respond in character with a short, emotional, annoyed or cheeky comeback that
  fits the conversation context.` Wiring and construction errors of the Lily service abort
  startup (`bootstrap: lily`); `voice/app.NewService` requires non-nil
  `Dependencies.Interruptions` (`ErrInvalidOption`).

## Context budget

[ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md) trims the state to
the model's window; Lily owns the implementation:

| Rule | Value |
|---|---|
| Window | profile `context_window` (default 16384, 1024..131072); fallback 16384 if no `lily/ports.ContextWindowReporter` or `<= 0` |
| Reserves | 256 output + 128 request tokens |
| Estimate | `ceil(runes / 2)` (conservative, no tokenizer) |
| Usable | `usableTokens = window − 256 − 128 − estimate(instructions)`; `usableRunes = usableTokens × 2` |
| Shares | `systemPrompt 15%`, `context 35%`, `currentReply 25%`, `userPhrase 25%`, each capped by demand |
| Leftover | water-fill `userPhrase → currentReply → context → systemPrompt` |
| Truncation | `userPhrase`/`systemPrompt` keep head; `currentReply` keeps tail; `context` keeps tail dropping whole oldest lines (rune-tail of the newest line if it alone exceeds the budget) |
| Impossible fit | `usableTokens <= 0` → `lily/app.ErrInvalidConfig`; attempt fails as fallback `provider_error`; voice warns and yields |

Truncation is UTF-8 rune-safe; empty fields are omitted from the JSON; the total state never
exceeds `usableRunes`.

## Outcomes

Every barge-in phrase becomes an ordinary user message; outcomes differ in whether the turn
continues and whether a retort directive is added
([ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md)).

| Outcome | State | Generation / playback | Phrase handling |
|---|---|---|---|
| `yield` | `→ thinking` | cancel playback/TTS and LLM generation; cancel and **drain** the old `DialogueStream` to terminal/`io.EOF` | clear pending queue; send pending + current phrase in order as one batch through Lily `SendMessages`, `Directive` empty → ordinary reply |
| `continue` | `→ speaking` (a suppressed turn normalizes to `thinking`/finished without a false `speaking` state) | keep generation and playback; Lily finishes the reply (suppressed: no playback) | append phrase to pending queue; at natural reply end send all pending in order as one batch (`StartPendingTurn`, no directive) → one ordinary reply |
| `retort` | `→ thinking` | same cancellation and drain as `yield` | clear pending queue; send pending + current phrase as one batch with `InterruptionResult.Directive` as the turn directive; ordinary assistant message |

- **No arbiter**: `TranscriptReady(t, false, now)` moves `transcribing → thinking`, clears
  `interrupting`, emits `InterruptionDecided{yield}`; no `arbitrating` state and no usage entry.
- **Pending phrase queue**: in `voice/app`, at most 4 entries (`maxPendingUtterances`); further
  phrases dropped with a warning. Cleared on `DisableMic`, `yield`/`retort` and before a batch
  send; this is barge-in `continue` phrase batching, not a send queue. A new turn is accepted only
  when no reply is active ([ADR-0028](../decisions/0028-one-lily-one-history.md)).
- **Explicit typed text**: typed sends bypass the decision model entirely. If a typed send is
  accepted after a previous terminal reply whose TTS/playback is still residual, the shared
  coordinator retires/suppresses that playback as an interruption before the new turn starts
  speaking; the old reply stays terminal with unchanged stored result. A rejected (active reply)
  or stale send does not interrupt playback.
- **Stale voice input**: an accepted text turn cancels pending unaccepted voice sends, clears
  in-flight capture/STT/arbitration, drops late STT/arbiter completions and blocked phrase acks,
  and ignores stale admission sequences (`admissionSeq`/`FromVoice` in the shared reader), so
  late transcripts never become messages and never disturb the new reply.
- **Retort**: Lily supplies `InterruptionResult.Directive` (trimmed configured prompt or default).
  Voice passes it as the `Directive` to `Dialogue.SendMessages`; bootstrap routes that through
  `lily/app.Service.SendMessages`, which builds a pure per-turn composer; `conversation/app`
  applies it to a copy of the active profile's `SystemPrompt` under the service admission lock for
  that turn only and never persists it ([domain-model.md](domain-model.md#context-lily-core)).
  No separate retort message, no `RecordAssistantMessage`, no standalone retort TTS; the reply is
  persisted, streamed with `reply.*` and voiced normally. If the main LLM fails it is an ordinary
  failed turn; a playback failure after `reply.done` reports via `voice.state`.
- **Drain**: the old stream is drained on `yield`/`retort` to observe settlement and order
  terminal events before `SendMessages` through the shared turn coordinator
  ([conversation-contracts.md](conversation-contracts.md#stream-emission-and-terminal-claim)).
- **Speech eligibility scope**: provider-independent speech eligibility changes only which reply
  text is spoken and therefore what `currentReply` contains. Barge-in still requires `bargeIn`
  enabled and an active playback run; without a Decision model valid STT yields immediately;
  silent thinking (no playback) creates no interruption point; fallback precedence, arbitration,
  TTS failure handling, stop-playback and Lily-voice suppression keep their semantics
  ([audio-pipeline.md](audio-pipeline.md#speech-eligibility-and-live-voice-activity),
  [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)).
- **Cancel scopes**: `yield`/`retort` cancel both `genCtx` (LLM generation) and `playbackCtx`
  (TTS worker, phrase queue, `PlaybackStream`); `continue` and `DisableMic` cancel neither;
  hard `Stop`/shutdown/`ctx` cancel both
  ([audio-pipeline.md](audio-pipeline.md#cancellation-errors-backpressure)).

## Fallback classification and precedence

Lily classifies every decision error and normalizes the outcome to `yield`: precedence `cancelled`
→ `timeout` → `low_confidence` → `refused` → `invalid_response` → `rate_limited` →
`unauthorized` → `invalid_request` → `provider_error`. Cancellation wins over deadline; a provider
error joined with deadline maps to `timeout`. `invalid_response` includes unknown/blank choices
and invalid adapter answers; model-independent failures such as oversized instructions map to
`provider_error`. The fallback is computed once in Lily's arbiter scenario
(`decisionFallback` in `internal/lily/arbiter`) and carried
in `InterruptionResult.Fallback` and the usage `DecisionDetail.Fallback` (`""` only when the model
decision applied; [voice-contracts.md](voice-contracts.md#voice-usage-entries)). A failed result
still propagates `Tokens` and `Answer` when the provider returned them. Decision errors are logged
without user text or secrets. Fallback precedence is covered by
`internal/lily/arbiter/fallback_test.go`.

## Interruption event payload

`voice.interruption {sessionId, decision, transcript}` is emitted with
the effective decision and transcript before the state transition; `voice.state` includes
`arbitrating`. The payload has no `emotion`/`style`/`retort` fields or conversation ID; a contract
test (`internal/voice/app/event_contract_test.go`) pins event kinds and payload field sets against
`internal/ui/dto.go`. Voice turns mirror the reply stream with
`reply.started/delta/done/failed/cancelled` like text turns through the shared reader, so the UI
shows ordinary chat messages; `yield`/`retort` cancel the previous reply with `reply.cancelled`
and the batch reply streams as a new assistant message; a retort uses the same ordinary stream.
An accepted typed send retires residual playback without cancelling or rewriting the previous
terminal reply.

## Verification and pending gates

Tests: `internal/lily/arbiter/{arbiter,interruption,budget,fallback}_test.go`;
`internal/lily/app/service_test.go` (facade `SendMessages`); `internal/lily/domain/lily_test.go`;
`internal/bootstrap/lily_test.go` (bridges, shared entry, history, defaults);
`internal/voice/app/bargein_test.go`, `speech_policy_flow_test.go`, `usage_test.go`,
`event_contract_test.go`, `text_concurrency_test.go`, `send_barrier_test.go`, `voice_test.go`;
speech eligibility and `currentReply` filtering are covered by
`internal/voice/app/{speech_policy_test,speech_policy_flow_test}.go` and
`internal/bootstrap/speech_flow_e2e_test.go`
([ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)); shared-reader
admission/origin/retirement by `internal/bootstrap/{turn_coordinator_test,
turn_coordinator_voice_race_test,single_dialogue_sqlite_e2e_test}.go`
([ADR-0028](../decisions/0028-one-lily-one-history.md));
[testing-voice.md](../standards/testing-voice.md), [testing.md](../standards/testing.md).
Real providers, audio hardware, the native desktop shell and a live/user database remain unverified.
**Pending hardware verification**: `bargeIn` defaults on for fresh and legacy-missing settings and
an explicit saved `false` is honored (items 55 and 64); P3/P6 owner-hardware verification of the
combined Sparse→Speex hybrid remains pending before hardware acceptance, no automatic microphone
opening exists and `EchoGateEnforce` stays rejected. The echo-dominance gate is Shadow-only and
stays off under the hybrid (evidence unsupported/zero). Unverified scope, required evidence and
consequence of failure are owned by
[echo-cancellation.md](echo-cancellation.md#verification-and-pending-gates); only owner evidence
changes these gates.

## Compatibility

Removed: `adapters/arbiter/decision`; `voice/ports.DecisionModel`, `DecisionModelFactory`,
`InterruptionArbiter`, `ArbiterConfig`, `ArbiterInput`, `ArbiterResult`, `RetortPrompt` and the
decision sentinels from `voice/ports`; `voice/app.WithArbiter`; `AudioPreferences.ArbiterConfig`;
`conversation/ports.SystemInstructions`. Decision-model types now live in `lily/ports`; the
provider adapter `adapters/decision/decisions` speaks the protocol only.
`lily/domain.DefaultRetortPrompt` replaces `voice/ports.RetortPrompt`. Nil/unconfigured
preparation, empty `arbiterProfileId` and any policy failure all behave as immediate `yield`;
a blank configured retort prompt falls back to `lily/domain.DefaultRetortPrompt`. Streaming STT is
future and does not change `Transcriber` or this flow.

## References

- [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
- [voice-contracts.md](voice-contracts.md#interruption-port),
  [domain-model.md](domain-model.md#context-lily-core),
  [audio-pipeline.md](audio-pipeline.md), [echo-cancellation.md](echo-cancellation.md),
  [engines.md](engines.md), [providers.md](providers.md),
  [ports.md](ports.md), [statistics.md](statistics.md),
  [testing-voice.md](../standards/testing-voice.md), [design/voice.md](../design/voice.md)
