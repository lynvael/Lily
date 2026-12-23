# ADR-0007: Barge-in with Optional LLM Arbiter (Headphones First)

Status: Accepted (2026-12-23)
Date: 2026-12-23

## Context

The owner moved voice barge-in (interrupting Lily by voice while she is speaking) into the MVP. Constraints:

- No acoustic echo cancellation (AEC) now: with speakers, Lily's own voice would be captured and trigger VAD. Barge-in is designed **headphones-first**; speakers need a half-duplex fallback (frames during `speaking` dropped as before).
- The mic button semantics changed: mic off means only "do not transcribe speech to text and do not send it to chat"; it does **not** cancel Lily's current reply/TTS/playback and does **not** end the voice session. Mic off closes capture (cannot barge in); mic on keeps capture/VAD active including during `speaking` when barge-in is enabled.
- An optional **arbiter** (System 1 / fast LLM profile) may decide whether Lily should yield, continue, or retort; without an arbiter, any user speech during `speaking` immediately interrupts Lily.
- LLM generation and TTS/playback must be independently cancellable.

## Decision

**Mic semantics.** The public API is `VoiceService.EnableMic(conversationID)` / `VoiceService.DisableMic()` (not `Start`/`Stop` as a session switch). Mic on opens capture and enables VAD (including during `speaking` when barge-in is on). Calling `EnableMic` while already enabled: same `conversationID` → idempotent no-op; different `conversationID` → switch the session target (the in-flight reply stays in the origin conversation, the pending utterance queue is cleared, VAD/segmenter are `Reset`, `voice.state` is emitted with the new `conversationId`). Mic off closes capture, discards an in-flight not-yet-sent capture/transcription and the pending utterance queue; `DisableMic` while already off is a no-op. Mic off never cancels the running LLM reply, TTS or playback. If a reply/turn is active, its state continues (`thinking`/`speaking`) and the session moves to `idle` when it finishes; otherwise `listening` → `idle`; a normal capture (`capturing`/`transcribing`) is discarded to `idle`, while a barge-in capture (`interrupting=true`: `capturing`/`transcribing`/`arbitrating`) is cancelled and returns to `speaking` (the current reply continues). `VoiceStatus`/`voice.state` expose `micEnabled` and state. `voice/app.Service.Stop` remains only as hard teardown (shutdown), not bound to the mic button.

**Barge-in setting `bargeIn`.** A boolean in `Settings` (persisted in `settings.json`), default **`false`** — the safe half-duplex fallback for speakers. The UI exposes a Settings toggle labelled for headphones ("Voice barge-in (headphones only); requires headphones, turn off for speakers"). When `bargeIn=false`, capture frames during `speaking` are dropped (half-duplex as before). When `bargeIn=true`, capture/VAD stay active during `speaking`; the device is still opened in shared mode, and AEC is not implemented. Toggling the setting while mic is on resets VAD/segmenter to avoid partial frames.

**Barge-in flow (mic on + `bargeIn=true`).**

1. During `speaking`, VAD detects a user speech segment → `VoiceSession.Interrupted(now)` transitions `speaking → capturing` (event `BargeInDetected`); playback/TTS keep running until a decision.
2. Segment ends → `capturing → transcribing`; STT produces the user phrase.
3. If the arbiter is not configured (or after arbiter failure/timeout): **immediate `yield`** — after `TranscriptReady` the session goes `transcribing → thinking` (no `arbitrating`), cancels playback/TTS and the current LLM generation, drains the old `ReplyStream` to its terminal event/`io.EOF` (settlement), and processes the user phrase as the next message in the conversation.
4. If the arbiter is configured: `transcribing → arbitrating` (`TranscriptReady`), a short arbiter request runs, then `InterruptionDecided(decision)` transitions:
   - `yield` → `thinking`: cancel playback/TTS and current LLM generation; cancel and drain the old `ReplyStream` to its terminal event/`io.EOF`; process the user phrase as the next message.
   - `continue` → `speaking`: keep generation and playback running (Lily finishes the current reply); queue the user phrase with the arbiter's `emotion`/`style` directive; after playback finishes the queued phrase is processed as the next turn (`SendMessageCommand.Directive`, transient system-prompt directive, not persisted).
   - `retort` → `speaking`: cancel playback/TTS and current LLM generation; cancel and drain the old `ReplyStream` to its terminal event/`io.EOF`; record the short in-character retort via `conversation/app.RecordAssistantMessage` (domain `AppendAssistantMessage`; assistant message without a user message, respects ≤1 active generation) and speak it as **plain text** (`retort` only; the TTS port has no tone fields, so `emotion`/`style` go only to `voice.interruption` and to the `Directive` of the following queued phrase), then process the queued user phrase as the next turn.
5. `DisableMic` during a barge-in `capturing`/`transcribing`/`arbitrating` (`interrupting=true`) cancels the barge-in capture/arbitration and returns to `speaking` (Lily continues; the phrase is discarded); during a normal `capturing`/`transcribing` it discards the unsent phrase and goes to `idle`. The pending queue is cleared on `DisableMic`. Barge-in abort (`SpeechDiscarded`/`TranscriptionFailed` while interrupting) also returns to `speaking`.

**Optional arbiter.**

- Configuration: top-level `"arbiterProfileId"` in `config.json` (a string referencing an `engines.llm[]` profile `id`); empty/absent = no arbiter. No new engine type/registry: the arbiter reuses the LLM registry and `ChatModelFactory` through a consumer port declared in `voice/ports`:
  `InterruptionArbiter.Decide(ctx, ArbiterInput) (ArbiterResult, error)` with `ArbiterInput` = recent conversation context + what Lily is currently generating/saying (partial/full reply text) + the recognized user phrase; `ArbiterResult{Decision: yield|continue|retort, Emotion, Style, Retort}`.
- Implementation: `adapters/arbiter/llm` built by the composition root over `ChatModelFactory` and the configured profile; non-streaming short request (collect `ChatModel.Stream` chunks), dedicated built-in system prompt (fast decisive JSON, System 1), low token budget/temperature. Strict JSON response; any transport/provider error, timeout (default ~1.5 s), invalid JSON or invalid decision, or `retort` without text → fallback **immediate `yield`**. The arbiter is a single optional LLM profile, not a new engine kind; the user configures it via the existing `engines.llm` array.
- The UI receives `voice.interruption {sessionId, conversationId, decision, transcript, emotion?, style?, retort?}` when a decision is made; `voice.state` reflects `arbitrating`.

**Separate cancellation contexts.** `voice/app` owns `genCtx` (LLM `ReplyStream`/generation) and `playbackCtx` (TTS worker, phrase queue, `PlaybackStream`). They can be cancelled independently (`ReplyStream.Close`/`CancelGeneration` vs `PlaybackStream.Close`/TTS worker cancel). Decision table: `continue` cancels neither; `yield` cancels both; `retort` cancels both and plays the retort before the next turn; arbiter failure/timeout behaves as `yield`. `ReplyStream.Close()` requests cancellation and makes the stream's `emit` non-blocking: while the stream is open and not cancelled it applies backpressure (buffer 8) and full event order; after `Close()` or context cancellation non-terminal events are dropped when the queue is full, terminal events are preserved (replacing the oldest queued event if needed), and `Recv()` drains the queue then returns `io.EOF`. The generation still settles the aggregate and holds the per-conversation lock until it exits, but a non-reading caller can no longer pin it, so draining the old stream is no longer required to release the lock; `voice/app` still drains to the terminal event/`io.EOF` to observe settlement and order terminal events before the next `SendMessage`/`RecordAssistantMessage` in that conversation. `voice/app` reaches the dialogue only through `voice/ports.Dialogue` (adapter in bootstrap), not by importing `conversation/app`. `ttsVoice` and initial `playbackVolume` come from `AudioPreferences` (`TTSVoice` → `SynthesizeRequest.Voice`; startup volume from `Settings.PlaybackVolume`; live `SetVolume` wins).

## Alternatives considered

- **AEC now** — deferred: echo cancellation is a complex DSP/implementation dependency and is not needed for the headphones-first MVP; without AEC, speaker playback would self-trigger VAD.
- **Always half-duplex (no barge-in)** — rejected: owner moved barge-in into scope; the `bargeIn` setting still provides this mode as the fallback.
- **Always-yield (no arbiter)** — kept as the no-arbiter fallback, but rejected as the only mode: coughs, backchannel ("uh-huh") and noise would cancel good replies; an optional arbiter lets Lily decide to continue/retort.
- **Always-arbiter (required profile)** — rejected: adds latency/cost/failure dependency to every interruption and blocks barge-in without a second model; without a profile immediate yield is deterministic and low-latency.
- **A separate arbiter engine registry/type** — rejected: it is a normal LLM chat call; reusing `engines.llm` + `ChatModelFactory` avoids duplicated plugin mechanics. Only one optional profile ID is configured.
- **Default `bargeIn=true`** — rejected for now: without AEC it fails for speaker users; default off with an explicit headphones-only toggle is safer.
- **Only cancel playback, keep generation for yield/retort** — rejected: the user's new phrase is the next message in the same conversation; keeping an old generation wastes tokens and conflicts with the "≤1 active generation" aggregate invariant; only `continue` keeps both.

## Consequences

- Simpler: barge-in works on headphones with one setting; no AEC dependency; arbiter is optional and falls back deterministically; mic off no longer kills Lily's answer; domain `speaking → capturing` branch and pending queue keep the conversation natural.
- More complex: new state `arbitrating`, separate `genCtx`/`playbackCtx`, pending utterance queue with directives, arbiter adapter/prompt/JSON contract/timeout, VAD active during playback (shared-mode capture; headphones assumption), extra Settings field `bargeIn`.
- Risks: without AEC, enabling barge-in on speakers self-triggers (documented; default off); arbiter latency adds a short delay before interruption takes effect; continue/retort keep/replace generation according to the decision table.
- Tests: state transitions for `speaking → capturing → transcribing → arbitrating → …`, decision table, fallback on arbiter error/timeout/invalid JSON, pending queue and `Directive`, mic off during speaking/capturing/arbitration, repeated `EnableMic`/`DisableMic` idempotency and conversation switch, barge-in off drops frames during speaking, `RecordAssistantMessage` retort recording, `ReplyStream.Close` drain/settlement, `voice.interruption` events ([testing.md](../standards/testing.md)).

See [ADR-0005](0005-cgo-audio-build.md), [ADR-0008](0008-voice-playback-and-event-spool.md), [ports.md](../architecture/ports.md), [domain-model.md](../architecture/domain-model.md), [audio-pipeline.md](../architecture/audio-pipeline.md), [engines.md](../architecture/engines.md), [project-structure.md](../architecture/project-structure.md), [frontend.md](../standards/frontend.md), [ui-ux.md](../design/ui-ux.md), [product-decisions.md](../product-decisions.md).
