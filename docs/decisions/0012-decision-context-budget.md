# ADR-0012: Decision-Model Context Window Budget

Status: Accepted (2026-12-24); amended 2026-12-24 — explicit optional `ContextWindowReporter` interface
Date: 2026-12-24
Deciders: owner

Complements [ADR-0010](0010-decision-model-arbiter.md); supersedes its fixed 8000/4000-rune state limits.

## Context

ADR-0010 trimmed the decision-model state with fixed rune limits (`systemPrompt` 8000 runes, `context`/`currentReply`/`userPhrase` 4000 runes each). Those limits ignore the decision model's context window: a small model can overflow once the instruction prompt, JSON framing, state and answer are counted, while a large model wastes most of its window. Self-hosted and OpenRouter-style decision models differ widely in context size, and the user can switch models per profile. The arbiter needs an explicit budget that guarantees the request fits the configured window and degrades gracefully when the instructions alone do not.

## Decision

**Profile param `context_window` and the optional `ContextWindowReporter` port.** The `decisions` engine gets a second profile param alongside `confidence_threshold`: `context_window`, kind integer, default `16384`, range `1024..131072`, step `1024`, help "Decision model context window in tokens; the arbiter trims its state to fit (default 16384).". `ValidateDecisionProfile` validates it through the `ParamSpec` schema (wrong type, fractional or out-of-range values → `ErrInvalidProfileParams`). The adapter implements the explicit optional `voice/ports.ContextWindowReporter` interface (`ContextWindowTokens() int`, compile-time asserted: `var _ ports.ContextWindowReporter = (*DecisionModel)(nil)`) returning the configured value; the arbiter type-asserts the model to `voice/ports.ContextWindowReporter`.

**Budget constants (code constants, not UI settings).** The arbiter (`adapters/arbiter/decision`) computes the state budget on every decision:
- Fallback window `16384` tokens when the model does not implement `voice/ports.ContextWindowReporter` or reports `<= 0`.
- Reserves: `256` output tokens for the model answer and `128` tokens for request overhead (JSON framing and request metadata).
- Token estimate without a tokenizer: `ceil(runes / 2)` (UTF-8 rune count divided by 2, rounded up) — deliberately conservative.
- `usableTokens = window − 256 − 128 − estimateTokens(instructions)`; `usableRunes = usableTokens × 2`.
- If `usableTokens <= 0` (the instructions plus reserves do not fit the window), the arbiter returns an error wrapping `ErrInvalidConfig`; `voice/app` logs a warning and falls back to `yield` as for any other decision failure.

**Allocation.** Base caps are `floor(usableRunes × share / 100)` capped by the field's actual demand, with shares `systemPrompt 15%`, `context 35%`, `currentReply 25%`, `userPhrase 25%`. Leftover budget is water-filled in priority order `userPhrase → currentReply → context → systemPrompt`; the total state never exceeds `usableRunes`.

**Truncation.** UTF-8 rune-safe; empty fields are omitted from the JSON state (`omitempty`):
- `userPhrase` and `systemPrompt` keep the head (the leading runes).
- `currentReply` keeps the tail (the latest runes).
- `context` keeps the tail by dropping whole oldest lines; if the newest line alone exceeds its budget, a rune-tail of that line is kept.

## Alternatives considered

- **Keep fixed 8000/4000-rune limits** — replaced: they do not relate to the model's window and both overflow small models and under-use large ones.
- **Use a real tokenizer** — rejected: provider-specific tokenizers are a heavy dependency for a decision query and differ per model; a conservative rune estimate with explicit reserves is enough.
- **Make shares or reserves UI settings** — rejected: owners and users need one number (the model window); the relative importance of phrase/reply/context/system prompt is a property of the decision task, so the constants live in code.
- **Fail the turn when the state cannot fit** — rejected: the arbiter is optional and any failure already normalizes to `yield`; a warning plus `yield` keeps interruption behavior predictable.
- **Truncate only by message count instead of a budget** — rejected: message count ignores actual size; whole-line tail dropping for context plus direction-aware truncation for the other fields preserves the most relevant text.

## Consequences

- Simpler: the request always fits the declared window; a larger model gets proportionally more context; truncation keeps what matters (head of the user phrase and system prompt, tail of the reply and recent context).
- More complex: `ContextWindowReporter` in the model and the optional port contract, the budget/water-fill algorithm, `context_window` in the profile schema and UI form, and a new failure mode (`ErrInvalidConfig` when instructions do not fit).
- Risks: `ceil(runes / 2)` and the fixed reserves are estimates — a provider tokenizer may still count differently (the estimate is conservative for Latin text but can under-count some scripts); a model configured with too small a window and too long instructions always yields; a profile that reports a window larger than the provider actually allows can still overflow at the provider.
- Tests: token estimate, rune budget allocation and water-fill priority, head/tail/context truncation directions and UTF-8 safety, instructions reducing the budget, instructions too large (`ErrInvalidConfig`), fallback window `16384` for models not implementing `ContextWindowReporter` or reporting `<= 0`, `omitempty` state fields, `context_window` profile validation and `ContextWindowTokens()` defaults/custom values with the compile-time `ContextWindowReporter` assertion ([testing.md](../standards/testing.md)).

See [ADR-0010](0010-decision-model-arbiter.md), [engines.md](../architecture/engines.md), [ports.md](../architecture/ports.md), [audio-pipeline.md](../architecture/audio-pipeline.md), [product-decisions.md](../product-decisions.md).
