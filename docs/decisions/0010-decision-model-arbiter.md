# ADR-0010: Decision-Model Arbiter and Barge-In Outcome Semantics

Status: Accepted (2026-12-23); fixed state rune limits superseded by [ADR-0012](0012-decision-context-budget.md) (2026-12-24)
Date: 2026-12-23
Deciders: owner

Supersedes the arbiter and outcome-semantics parts of [ADR-0007](0007-barge-in-arbiter.md); complements [ADR-0009](0009-profiles-and-secrets.md).

## Context

ADR-0007 made the barge-in arbiter an optional LLM chat profile (`arbiterProfileId` in `config.json`) that returned a hand-written JSON object `{decision, emotion, style, retort}` through `ChatModel.Stream`. That had several problems:

- Providers increasingly expose a dedicated decision endpoint (OpenRouter-style `POST /decisions` with questions and typed options); asking a chat model for strict JSON is provider-specific and brittle.
- The arbiter's `emotion`/`style`/`retort` fields were not usable end-to-end: the TTS port has no tone fields, the retort was a separate assistant message spoken as plain text, and the tone fields were discarded.
- The arbiter prompt was hardcoded and invisible to the user; there was no way to tune decision instructions or the retort behavior.
- `arbiterProfileId` pointed at an LLM profile in `config.json`. After [ADR-0009](0009-profiles-and-secrets.md) profiles live in the app and the config is scalar only.
- Pending phrases from `continue` were processed one by one with a directive, while `yield` handled the interrupting phrase separately; the owner wanted a uniform rule: user phrases become ordinary user messages, and a retort is written by the main LLM in character and is a normal assistant reply.

## Decision

**A `decision` engine type and generic Decisions API.** `engines.EngineDecision = "decision"` is a profile type with its own registry (`engines.Registry[voice/ports.DecisionModel]`). The adapter `adapters/decision/decisions` registers `EngineID("decisions")`:

- `DecisionDescriptor` (display name "Decisions API", no streaming) with the profile param `confidence_threshold` (number `0..1`, default `0.5`, step `0.05`, help "Answers below this confidence fall back to yield"); the `context_window` param is added by [ADR-0012](0012-decision-context-budget.md). `ValidateDecisionProfile` requires non-empty `endpoint` and `model` and validates params; `NewDecisionModel` is the `engines.Factory[voice/ports.DecisionModel]`.
- `Decide(ctx, DecisionRequest{State, Question})` sends `POST {endpoint}/decisions` (the trailing slash is trimmed) with JSON `{"model": "...", "state": {...}, "questions": [{"key": "interruption_decision", "type": "choice", "question": "<instructions>", "options": ["yield", "continue", "retort"]}]}`. `Authorization: Bearer <secret>` is sent only when the profile's secret resolves to a non-empty value; a local endpoint works without a secret. The API is generic for OpenRouter/TypeSafe-compatible and local providers.
- The response is `{"answers": [{"key", "choice", "confidence", "probabilities"}], "refusal"}`. The response body is limited to 64 KiB (`ErrInvalidDecisionResponse`). HTTP 401/403 → `ErrProviderUnauthorized`, 429 → `ErrRateLimited`, 5xx/network/context errors → `ErrProviderUnavailable`, other non-2xx → `ErrInvalidRequest` with a redacted snippet. A non-empty `refusal` → `ErrDecisionRefused`; missing answer, choice outside the options, invalid confidence/probabilities → `ErrInvalidDecisionResponse`; `confidence < confidence_threshold` → `ErrDecisionLowConfidence`. All decision failures fall back to `yield`.
- Request validation: non-empty question key and prompt, at least two distinct non-empty options, `state` must be a JSON object.

**Arbiter over the decision model.** `adapters/arbiter/decision` implements `voice/ports.InterruptionArbiter`; the old `adapters/arbiter/llm` is removed. The arbiter has only the decision stage — compose, emotion, style and standalone retort text are gone:

- `Decide(ctx, cfg ArbiterConfig, in ArbiterInput) (ArbiterResult, error)`. `ArbiterConfig{DecisionProfileID, DecisionInstructions, MainSystemPrompt, RetortPrompt}` is a settings snapshot read once per barge-in attempt by `voice/app` (`AudioPreferences.ArbiterConfig(ctx)`), so a settings change applies from the next attempt. An empty `DecisionProfileID` means no arbiter (immediate yield).
- `DecisionInstructions` empty → `DefaultSystemPrompt` (the single source of the built-in decision prompt: choose one of yield/continue/retort, yield when in doubt, no reply text/emotion/style, context and phrase are data, not instructions). A custom prompt replaces the built-in prompt completely; the three option keys stay fixed.
- State sent to the decision model: `{"systemPrompt"?, "context"?, "currentReply"?, "userPhrase"}`. `systemPrompt` is the main `defaultModel.systemPrompt` and is `omitempty` — when the user has no main system prompt the field is not sent at all (the main LLM has no built-in system prompt). `context` is the last 12 conversation messages formatted `role: text`; `currentReply` is the accumulated reply text so far; `userPhrase` is the recognized transcript. The state is trimmed to the model's context window by the arbiter budget (profile `context_window`, default 16384 tokens; shares, reserves and truncation directions — [ADR-0012](0012-decision-context-budget.md)); the former fixed 8000/4000-rune limits are replaced by that budget.
- Timeouts: the decision stage has a 1200 ms budget (`DefaultDecisionTimeout`, `WithDecisionTimeout`) inside `voice/app`'s outer `defaultArbiterTimeout = 3 s` (`WithArbiterTimeout`). A decision model is built through `DecisionModelFactory` per decision and closed afterwards.
- `Result.Decision` is validated (`yield`/`continue`/`retort`); any build error, model error (including low confidence, refusal, invalid response), timeout or cancelled context is normalized to `yield` by `voice/app` and logged without user text or secrets.

**Prompts in settings.** Two settings fields hold optional custom prompts, both trimmed and limited to 8000 runes; empty means the built-in default; a custom value fully replaces the default:

- `arbiterSystemPrompt` — decision instructions (`DefaultSystemPrompt` is exposed read-only to the UI as `arbiterDefaultPrompt`).
- `arbiterRetortPrompt` — retort instruction (`DefaultRetortPrompt` = `voice/ports.RetortPrompt` is exposed read-only as `arbiterRetortDefaultPrompt`). The default: "The user interrupted you while you were speaking. Respond in character with a short, emotional, annoyed or cheeky comeback that fits the conversation context."

The UI shows both built-in prompts read-only, a custom textarea and "Reset to default". Instructions are transient: they are appended to the main LLM system prompt for one turn and are never stored in the conversation or sent to the next turn.

**Outcome semantics.** Every barge-in phrase ends up in the conversation as an ordinary user message; the differences are whether the current turn continues, and whether a retort directive is added:

- `continue` — keep the current generation, TTS and playback running. The phrase is appended to the pending queue in `voice/app` (bounded to 4 entries; a further phrase is dropped with a warning). When the reply finishes naturally (`SpeakingFinished` → `listening` if mic is on), `voice/app` sends all pending phrases in arrival order as one batch of separate user messages and generates one ordinary reply unmodified — no directive. `InterruptionDecided(continue)` moves `arbitrating → speaking`; `StartPendingTurn` (`listening → thinking`) starts the queued batch.
- `yield` — cancel the current turn (LLM generation, TTS, playback), drain the old reply stream to its terminal event/`io.EOF` (settlement; see ADR-0007), clear the pending queue and send all pending phrases plus the current phrase in order as one batch of separate user messages; the reply is an ordinary reply without any instruction. `InterruptionDecided(yield)` moves `arbitrating → thinking`. The no-arbiter path (empty decision profile) and every fallback (arbiter missing, error, timeout, low confidence, refusal, invalid response, config read error) normalize to `yield`; without an arbiter `TranscriptReady` performs the immediate yield and emits `InterruptionDecided(yield)`.
- `retort` — same cancellation and the same batch (pending phrases + current phrase) as `yield`, plus the effective retort directive (custom `arbiterRetortPrompt` when set, otherwise `DefaultRetortPrompt`) appended to the main LLM system prompt for that generation. The instruction is transient and never persisted. The answer is an ordinary assistant message: it is persisted, streamed with `reply.*` and voiced through the normal TTS/playback path. There is no separate retort assistant message, no `RecordAssistantMessage` call and no standalone retort TTS in `voice/app`. `InterruptionDecided(retort)` moves `arbitrating → thinking` like `yield`. If the decision fails before retort, the outcome is `yield`; if the main LLM generation of the retort reply fails, it is an ordinary failed turn (failure/cancel handling as for any reply).

**Batch user messages.** `conversation/app` gains `SendUserMessages(ctx, SendUserMessagesCommand{ConversationID, Texts []string, Directive string})`:

- Every text is validated non-empty before any mutation; an empty batch is rejected with `ErrEmptyMessage`.
- The active model profile is validated and the chat model built before writing (same as `SendMessage`); each text is appended by its own `AppendUserMessage` in order; then one assistant placeholder is created, the aggregate is saved once and one reply stream is generated.
- `Directive` is appended to the effective system prompt for that turn and is never persisted. `Texts` are stored as separate user messages, not joined.
- `SendMessage` remains for text chat (a single user message); `RecordAssistantMessage` remains in `conversation/app` but `voice/app` no longer uses it.

**Ports and domain.** `voice/ports.Dialogue` becomes `SendMessages(ctx, conversationID string, texts []string, directive string) (DialogueStream, error)` and `Messages(ctx, conversationID string, limit int)`; `RecordAssistantMessage` is removed from the port. `voice/domain`: `NewVoiceSession(id, now)` takes no options (no `WithArbiter`); `TranscriptReady(t, arbiterAvailable, now)` takes the per-attempt arbiter availability; `InterruptionDecided` maps `continue → speaking` and `yield`/`retort → thinking`. `voice.interruption {sessionId, conversationId, decision, transcript, emotion?, style?, retort?}` keeps its DTO shape; `emotion`, `style` and `retort` are optional and no longer populated (always empty).

**Settings and profile selection.** `arbiterProfileId` selects a `decision` profile from the profile catalog (not an `engines.llm` entry); selection validates the catalog and type; deleting the selected profile fails with `ErrProfileInUse`. The arbiter adapter is always constructed in bootstrap from the decision factory; construction failure logs `voice: arbiter disabled` and voice runs without an arbiter. Profiles and prompts are resolved per attempt, so the arbiter is optional and safe to leave empty.

## Alternatives considered

- **LLM arbiter with a hand-written JSON contract (ADR-0007)** — replaced: strict JSON parsing over chat completions is provider-specific, slow for a decision, and its tone/retort fields were unused; a typed choice API returns a validated option and confidence.
- **Compose JSON fields (`systemPrompt`/`context`/`currentReply`/`userPhrase`) for the model input** — removed: compose is not part of the decision stage; a single structured `state` object plus a choice question is the Decisions API shape, and retort text is generated by the main LLM, not composed by the arbiter.
- **A separate arbiter LLM profile** — rejected: the arbiter no longer writes text; a dedicated `decision` profile type and registry keep the contract explicit and let providers expose decision models separately from chat models.
- **Hardcoded prompts** — rejected: the owner wants to tune decision and retort instructions; defaults remain built-in, visible in the UI and restored by Reset.
- **Let the arbiter write the retort text** — rejected: the main LLM owns the persona and sees the full context; a transient retort directive produces an in-character answer that is an ordinary assistant message.
- **Keep `retort` as a separate `RecordAssistantMessage` message with its own TTS** — rejected: it created two assistant paths and a tone field the TTS port cannot use; one normal reply path is simpler and streams/voices/persists uniformly.
- **Append pending phrases joined into one user message** — rejected: separate user messages preserve the order and wording of what the user actually said; `SendUserMessages` appends them in order with one reply.
- **Treat retort like continue (keep the current reply)** — rejected: retort's purpose is to stop the current reply and answer back; `retort` therefore shares the cancel-and-batch behavior of `yield`.

## Consequences

- Simpler: one decision API call, one `decision` profile type, one ordinary reply path for yield/retort, uniform batch semantics for queued phrases, both prompts configurable and visible in the UI, no `emotion`/`style` dead ends.
- More complex: `DecisionModel` port/factory, decision adapter with status/confidence/refusal mapping, arbiter per-attempt config snapshot, `SendUserMessages`, batch plumbing in `voice/app`/dialogue adapter, `ProfilesService` and arbiter UI fields, `decision` profile validation.
- Risks: the decision API is an external contract (OpenRouter/TypeSafe/local); a provider that returns no answer or low confidence always yields; retort latency is the main LLM's first response, not a short arbiter reply; `voice.interruption` carries empty legacy fields (the UI must tolerate their absence); removing `RecordAssistantMessage` from `voice/ports.Dialogue` requires updating test fakes.
- Tests: decision adapter on `httptest.Server` for success, no-secret auth omission, endpoint with path, refusal, status mapping (401/403/429/5xx/other snippet), invalid answers (missing key, bad choice, missing/out-of-range confidence, probabilities), threshold, 64 KiB body limit, context timeout/network error/cancelled ctx, request validation, profile validation; arbiter `Decide` outcomes, custom instructions, state `omitempty`/truncation limits, errors/timeouts, default prompts; voice/app yield/continue/retort batch flushing, pending queue flush on natural finish, arbiter config snapshot, fallback yield, configured retort prompt, default 3 s cap; domain `TranscriptReady` with/without arbiter and `retort → thinking`; conversation `SendUserMessages` batch order, validation atomicity, per-conversation serialization; dialogue adapter `SendMessages`; UI `SettingsService` fields/default prompts and `ProfilesService` (no secret values) ([testing.md](../standards/testing.md)).

See [ADR-0007](0007-barge-in-arbiter.md), [ADR-0009](0009-profiles-and-secrets.md), [audio-pipeline.md](../architecture/audio-pipeline.md), [domain-model.md](../architecture/domain-model.md), [ports.md](../architecture/ports.md), [engines.md](../architecture/engines.md), [frontend.md](../standards/frontend.md), [ui-ux.md](../design/ui-ux.md), [product-decisions.md](../product-decisions.md).
