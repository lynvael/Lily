# Barge-in and interruption

Status: Current
Scope: hands-free voice interruption: the `bargeIn` trigger, barge-in flow and states, the optional
decision-model arbiter's request and context budget, outcome semantics (`yield`/`continue`/
`retort`), fallback classification and precedence, prompts, and the `voice.interruption` payload.
Interface types (`DecisionModel`, `InterruptionArbiter`, `ArbiterConfig`, `ArbiterResult`) are in
[voice-contracts.md](voice-contracts.md#decision-model-and-interruption-arbiter); echo processing
and the Shadow-only echo-dominance gate are in
[echo-cancellation.md](echo-cancellation.md); UX in [design/voice.md](../design/voice.md).
Decisions: [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
[ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
[ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md).

## Trigger and flow

`bargeIn=false` (default until the manual hardware smoke gate passes) is the half-duplex
fallback: frames during `speaking` are dropped. With `bargeIn=true` and the mic enabled,
capture/VAD stay active during `speaking` in shared mode; toggling `bargeIn` while mic is on
resets VAD/segmenter (not AEC). Hands-free barge-in relies on always-on AEC
([echo-cancellation.md](echo-cancellation.md)).

1. During `speaking`, VAD detects user speech → `VoiceSession.Interrupted(now)` (`speaking →
   capturing`, event `BargeInDetected`, `interrupting=true`). Barge-in is entered only when an
   active turn with an open playback run exists (`turn != nil && turn.playback != nil`); speech in
   `speaking` without one (e.g. the gap between a retort decision and its playback) is ignored
   and logged as `voice: barge-in speech ignored`. Playback/TTS keep running until a decision.
2. Speech ends → `capturing → transcribing`; STT produces the phrase. `ArbiterConfig` is
   snapshotted at barge-in capture start (changes apply from the next attempt). If the barge-in
   speech is discarded (`SpeechDiscarded`), yields an empty transcript (`NoSpeechDetected`) or
   STT fails (`TranscriptionFailed`) while `interrupting=true`, `interrupting` clears and the
   session returns to `speaking` without cancelling the reply/playback.
3. `DisableMic` during `capturing`/`transcribing`/`arbitrating` cancels the barge-in
   capture/arbitration, returns to `speaking` (Lily continues), discards the phrase, and clears
   the pending queue. An active-turn failure (reply failure, stream error, playback/TTS error)
   while in `capturing`/`transcribing`/`arbitrating` is **deferred** until the decision: a
   reply-kind failure stops stream handling (generation cancelled, `reply.failed` emitted
   immediately) and a playback-kind failure closes the deferred ack and cancels playback; after
   the decision the failure is applied or the turn settles to `speaking`
   (`settleSpeakingAfterBargeIn`) — `continue`/`retort` with playback already finished/failed
   finish or fail the turn, `yield` replaces it. `Interrupted` is never entered without an active
   turn/playback.
4. `TranscriptReady(t, arbiterAvailable, now)` moves `transcribing → thinking` (no arbiter) or
   `transcribing → arbitrating` (arbiter configured). `InterruptionDecided` (valid only from
   `arbitrating`; else `ErrInvalidDecision`) maps `continue → speaking`, `yield`/`retort →
   thinking`, and clears `interrupting` ([domain-model.md](domain-model.md)).

## Decision-model request

The arbiter is optional: `arbiterProfileId` in `settings.json` references a `decision` profile
([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)); empty or nil = no arbiter → immediate
yield on any speech during `speaking`. `adapters/arbiter/decision` implements
`voice/ports.InterruptionArbiter` over a `DecisionModelFactory` (`adapters/decision/decisions`).

- **Call**: `Decide(ctx, cfg ArbiterConfig, in ArbiterInput)` under outer timeout
  `defaultArbiterTimeout = 3 s` (`WithArbiterTimeout`); the adapter's decision stage times out at
  1200 ms (`DefaultDecisionTimeout`, `WithDecisionTimeout`) and builds/closes a `DecisionModel`
  per decision.
- **Question**: one choice question `"interruption_decision"` with fixed keys `yield`, `continue`,
  `retort`; `instructions` = `DecisionInstructions` or `DefaultSystemPrompt`; `criteria` maps the
  keys to `null`. Wire schema is in [engines.md](engines.md) and [providers.md](providers.md);
  `Authorization: Bearer` only when the profile secret is non-empty.
- **State**: JSON object `{systemPrompt?, context?, currentReply?, userPhrase}` — `systemPrompt`
  is the main `defaultModel.systemPrompt` (`omitempty`; no built-in main system prompt),
  `context` is the last 12 conversation messages as `role: text`, `currentReply` is the
  accumulated reply text so far, `userPhrase` is the transcript; trimmed by the budget below.
- **Response**: parsed into `DecisionResult`/`ArbiterResult` (`Decision`, `Usage`, `Answer` —
  [voice-contracts.md](voice-contracts.md#decision-model-and-interruption-arbiter)). `usage` is
  parsed before semantic validation and returned alongside semantic errors; `Answer` is non-nil
  whenever a body was read and parsed (including partial, refusal, low-confidence and invalid
  answers returned with an error), propagated through all returns. Body cap 64 KiB; status/error
  mapping in [ports.md](ports.md#shared-error-semantics); refusal → `ErrDecisionRefused`; missing
  or invalid answer → `ErrInvalidDecisionResponse`; `confidence < confidence_threshold` (default
  0.5) → `ErrDecisionLowConfidence`.

## Context budget

[ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md) trims the state to the model's window:

| Rule | Value |
|---|---|
| Window | profile `context_window` (default 16384, 1024..131072); fallback 16384 if no `ContextWindowReporter` or `<= 0` |
| Reserves | 256 output + 128 request tokens |
| Estimate | `ceil(runes / 2)` (conservative, no tokenizer) |
| Usable | `usableTokens = window − 256 − 128 − estimate(instructions)`; `usableRunes = usableTokens × 2` |
| Shares | `systemPrompt 15%`, `context 35%`, `currentReply 25%`, `userPhrase 25%`, each capped by demand |
| Leftover | water-fill `userPhrase → currentReply → context → systemPrompt` |
| Truncation | `userPhrase`/`systemPrompt` keep head; `currentReply` keeps tail; `context` keeps tail dropping whole oldest lines (rune-tail of the newest line if it alone exceeds the budget) |
| Impossible fit | `usableTokens <= 0` → error wrapping `ErrInvalidConfig`; `voice/app` warns and falls back to `yield` |

Truncation is UTF-8 rune-safe; empty fields are omitted from the JSON; the total state never
exceeds `usableRunes`.

## Outcomes

Every barge-in phrase becomes an ordinary user message; outcomes differ in whether the turn
continues and whether a retort directive is added
([ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md)).

| Outcome | State | Generation / playback | Phrase handling |
|---|---|---|---|
| `yield` | `→ thinking` | cancel playback/TTS and LLM generation; cancel and **drain** the old `DialogueStream` to terminal/`io.EOF` | clear pending queue; send pending + current phrase in order as one batch, `Directive` empty → ordinary reply |
| `continue` | `→ speaking` | keep generation and playback; Lily finishes the reply | append phrase to pending queue; at natural reply end send all pending in order as one batch (`StartPendingTurn`, no directive) → one ordinary reply |
| `retort` | `→ thinking` | same cancellation and drain as `yield` | clear pending queue; send pending + current phrase as one batch with the effective retort prompt as `Directive`; ordinary assistant message |

- **No arbiter**: `TranscriptReady(t, false, now)` moves `transcribing → thinking`, clears
  `interrupting`, emits `InterruptionDecided{yield}`; no `arbitrating` state.
- **Pending queue**: in `voice/app`, at most 4 entries (`maxPendingUtterances`); further phrases
  dropped with a warning. Cleared on `DisableMic`, conversation switch, `yield`/`retort` and
  before a batch send.
- **Retort**: the effective retort prompt (`ArbiterConfig.RetortPrompt`, fallback
  `ports.RetortPrompt`) is appended to the main LLM system prompt for that reply only and never
  persisted. No separate retort message, no `RecordAssistantMessage`, no standalone retort TTS;
  the reply is persisted, streamed with `reply.*` and voiced normally. If the main LLM fails it is
  an ordinary failed turn; a playback failure after `reply.done` reports via `voice.state`.
- **Drain**: the old stream is drained on `yield`/`retort` to observe settlement and order
  terminal events before `SendMessages` in the same conversation
  ([conversation-contracts.md](conversation-contracts.md#stream-emission-and-terminal-claim)).
- **Cancel scopes**: `yield`/`retort` cancel both `genCtx` (LLM generation) and `playbackCtx`
  (TTS worker, phrase queue, `PlaybackStream`); `continue` and `DisableMic` cancel neither;
  hard `Stop`/shutdown/`ctx` cancel both
  ([audio-pipeline.md](audio-pipeline.md#cancellation-errors-backpressure)).

## Fallback classification and precedence

Any decision error, timeout, low confidence, refusal, invalid response or cancelled context
normalizes to `yield`. `voice/app` classifies the fallback reason in precedence order: `cancelled`
→ `timeout` → `low_confidence` → `refused` → `invalid_response` → `rate_limited` →
`unauthorized` → `invalid_request` → `provider_error`. Invalid responses wrap
`voiceports.ErrInvalidDecisionResponse` alongside `voice/app`'s own `ErrInvalidResponse`.
`ArbiterResult.Answer` is propagated through all returns including errors (nil when no body was
read); usage propagates with decision errors. The classification is recorded in the decision
usage entry's `Detail.Fallback` (`""` only when the model decision was applied;
[voice-contracts.md](voice-contracts.md#voice-usage-entries)). Decision errors are logged without
user text or secrets.

## Prompts and configuration

- `arbiterSystemPrompt` (`DecisionInstructions`): empty → `DefaultSystemPrompt`; a custom prompt
  fully replaces the built-in one; the three option keys stay fixed.
- `arbiterRetortPrompt` (effective `ArbiterConfig.RetortPrompt`): empty → `DefaultRetortPrompt`
  (= `voice/ports.RetortPrompt`): `The user interrupted you while you were speaking. Respond in
  character with a short, emotional, annoyed or cheeky comeback that fits the conversation
  context.`
- Both built-in prompts are exposed read-only to the UI (`arbiterDefaultPrompt`,
  `arbiterRetortDefaultPrompt`) with Reset to default; custom settings are trimmed ≤8000 runes.
  Instructions are transient: never stored in the conversation or sent to the next turn. Deleting
  the selected decision profile fails with `ErrProfileInUse`; if the arbiter adapter cannot be
  constructed, bootstrap logs `voice: arbiter disabled` and voice runs without an arbiter.

## Interruption event payload

`voice.interruption {sessionId, conversationId, decision, transcript}` is emitted with the
normalized decision and transcript before the state transition; `voice.state` includes
`arbitrating`. Legacy `emotion`/`style`/`retort` fields are removed from `ArbiterResult`, the
event and the UI DTO; a contract test (`internal/voice/app/event_contract_test.go`) pins event
kinds and payload field sets against `internal/ui/dto.go`. Voice turns mirror the reply stream
with `reply.delta`/`reply.done`/`reply.failed`/`reply.cancelled` like text turns, so the UI shows
ordinary chat messages; `yield`/`retort` cancel the previous reply with `reply.cancelled` and the
batch reply streams as a new assistant message; a retort uses the same ordinary stream.

## Verification and pending gates

Tests: [testing-voice.md](../standards/testing-voice.md), [testing.md](../standards/testing.md).
**Pending hardware gate**: `bargeIn` stays default `false` until the manual hardware smoke gate
(P6) passes, and the echo-dominance gate it depends on is Shadow-only pending P3/P6 owner-hardware
measurement. Unverified scope, required evidence and consequence of failure are owned by
[echo-cancellation.md](echo-cancellation.md#verification-and-pending-gates); only owner evidence
changes either gate.

## Compatibility

Removed: `RecordAssistantMessage` from the `Dialogue` port; legacy `emotion`/`style`/`retort`
fields from `ArbiterResult` and `voice.interruption`. Nil arbiter, empty `arbiterProfileId` and
any arbiter failure all behave as immediate `yield`; `RetortPrompt` is the fallback when no custom
retort prompt is set. Streaming STT is future and does not change `Transcriber` or this flow.

## References

- [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md)
- [voice-contracts.md](voice-contracts.md#decision-model-and-interruption-arbiter),
  [audio-pipeline.md](audio-pipeline.md), [echo-cancellation.md](echo-cancellation.md),
  [domain-model.md](domain-model.md), [engines.md](engines.md), [providers.md](providers.md),
  [ports.md](ports.md), [statistics.md](statistics.md),
  [testing-voice.md](../standards/testing-voice.md), [design/voice.md](../design/voice.md)
