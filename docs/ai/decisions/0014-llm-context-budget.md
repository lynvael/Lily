# ADR-0014: LLM Context Window Budget for Chat History

Status: Accepted (2026-12-24); implemented (2026-12-24); amended 2026-12-24 — the profile form no
longer materializes the schema default when the numeric field is empty (empty number/integer
params are omitted on save); amended 2026-12-30 — ordered instructions are part of the effective
system prompt and tools are never dropped to fit
([ADR-0029](0029-mcp-tools-and-system-instructions.md))
Date: 2026-12-24
Amended: 2026-12-30
Deciders: owner

Complements [ADR-0012](0012-decision-context-budget.md) (same `ContextWindowReporter` method shape, declared separately in `conversation/ports`) with different budget rules; differs in one deliberate point: an unset window means no trimming, not a 16384 fallback.

## Context

The chat model (`conversation/app`) sent the whole conversation history on every request with no notion of the model's context window. Until the provider rejects the request (`ErrContextLengthExceeded`), the conversation grows unbounded: the user sees an opaque provider error instead of an answer, and the same prompt can succeed on one profile and fail on another. Self-hosted and hosted OpenAI-compatible models differ widely in window size, and the window is a property of the model/profile, not of Lily.

ADR-0012 solved the analogous problem for the optional decision-model arbiter with a `context_window` profile param (default 16384). The main chat LLM needs the same idea, but with different stakes and different rules: the chat history is the product, so trimming must keep whole user turns, tool rounds must stay intact, and a missing window must never silently start dropping messages the user wrote.

## Decision

**Profile param `context_window` on the `openai` LLM profile.** The `openai` LLM engine gets an optional profile param `context_window`, kind integer, range `1024..1 048 576`, step `1024`, with schema `Default: 16384` (`adapters/llm/openai/profile.go`, `LLMDescriptor().Params`). The schema default is only the new-profile form prefill: `ProfileForm` fills defaults from the schema for a new profile (`defaultsDraft`); when editing an existing profile an absent stored numeric value stays empty (`draftFromProfileParams` → `absentDraftValue`), and `buildProfileParams` omits an empty number/integer field from the saved params, so clearing the field saves a profile without `context_window` — matching the help text "leave empty for no trimming". **At runtime an absent or `null` `context_window` means no trimming** — `NewChatModel` parses the raw params (`parseContextWindow`): key absent or `null` → `0`; malformed params JSON or a non-integer value → error wrapping `conversation/ports.ErrInvalidRequest`. Unlike ADR-0012's 16384 fallback, the chat path never invents a window: without a declared window the request is sent as before and only the runtime `ErrContextLengthExceeded` mapping applies. `context_window` is never sent in the provider HTTP request body.

**Optional `ContextWindowReporter` port.** The built chat model exposes its window through the explicit optional `conversation/ports.ContextWindowReporter` interface (`ContextWindowTokens() int`, declared in `internal/conversation/ports/ports.go`), compile-time asserted on `*openai.OpenAI` (`Config.ContextWindow` → `ContextWindowTokens()`, `0` = unset). `conversation/app` type-asserts the model; a model that does not implement it or reports `0` or `<= 0` means no trimming and leaves the request params unchanged.

**Budget in `internal/conversation/app`** (`history_budget.go`). Every chat request computes the budget in `planRequestBudget` before the tool-round loop:
- Token estimate without a tokenizer: `ceil(runes / 2)` (UTF-8 rune count divided by 2, rounded up; empty text = 0).
- Code constants (not UI settings): `requestOverheadTokens = 128` and `messageOverheadTokens = 4`.
- Output reserve: `min(params.MaxTokens, max(1, window / 4))` (at least 1 token, never more than the configured `maxTokens`).
- Estimated against the window: the full effective system prompt (base prompt, enabled ordered
  instructions and the transient directive when one is set), every offered tool definition
  (name, description and JSON-schema parameters), the current input, and the candidate history.
  Each message costs its content estimate plus 4 tokens plus its tool-call name/arguments
  estimates. Enabled instructions are composed into the prompt per turn as described in
  [ADR-0029](0029-mcp-tools-and-system-instructions.md).
- `available = window − outputReserve − 128 − estimate(effective system prompt, tools)`.
- If `available <= 0`, the request fails with `ErrContextBudgetExhausted` **before any model
  call** (the reply message is finalized as failed). Tools are never dropped to make room
  (amended 2026-12-30); the earlier rule logged a warning and retried without tools, which
  silently removed configured capabilities.

**History trimming by units.** History is split into units: a run of consecutive user messages together with the assistant messages that follow it; leading assistant-only messages form their own oldest unit. Units are taken newest → oldest, whole units only, while they fit; the first older unit that does not fit stops the selection (no skipping to try a smaller one). The newest unit must fit on its own — otherwise the request fails with `ErrContextBudgetExhausted` rather than sending a request with no user turn. The transient tool-call/tool-result tail of the current turn is never trimmed, and `checkTransient` re-checks `history + transient <= available` on every tool round (exceeding it fails with `ErrContextBudgetExhausted`).

**Request and error semantics.** The effective request `max_tokens` is clamped to the output reserve (the same value the budget reserved). Streaming, persistence and tool-round semantics are unchanged: trimming only decides which stored messages enter a request; persisted conversation history is never deleted or modified. A provider context-length error at runtime still maps to `ErrContextLengthExceeded` as before (a provider may count tokens differently; the estimate is conservative for Latin text but can under-count some scripts).

**Amendment (2026-12-30).** Tools are never excluded from a request to fit the window; a request
whose effective system prompt, instructions, directive and tool definitions leave no room fails
with `ErrContextBudgetExhausted` before any model call. Enabled system instructions added by
[ADR-0029](0029-mcp-tools-and-system-instructions.md) are counted as part of the effective system
prompt. History trimming, the newest-unit rule, the transient tool-tail check and the
`max_tokens` clamp are unchanged.

**UI.** Settings → Model shows a read-only "Context window" row (value `${window} tokens` or `"Not set — conversation history is not trimmed"`, hint "Set on the LLM profile (context_window); conversation history is trimmed to fit." and an "Open Engine profiles" link) read from the selected LLM profile's `params.context_window` in the profiles snapshot (`ProfilesService.GetProfiles()`), not from engine capabilities. The form validates `maxTokens <= floor(window / 4)` in `validateParamsDraft`, using the effective backend default `2048` when the field is empty; the error reads `At most N (a quarter of the W-token context window)` and blocks saving; the backend clamps the effective output reserve as defense in depth when stored values disagree.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| Put the window in `Settings` next to `maxTokens` | Rejected: the context window is a property of the model, not a user preference; a settings field duplicates the profile param and goes stale on profile switch |
| Use a real tokenizer library | Rejected: provider-specific tokenizers are a heavy dependency and differ per model; the conservative `ceil(runes / 2)` estimate with explicit reserves is enough for chat history |
| Fixed hidden limits (message count or rune cap) | Rejected: they ignore the actual model window, cut large-window models short and still overflow small-window ones |
| History summarization / compaction | Deferred to the future: it rewrites what the model sees and needs its own design (non-determinism, cost, persistence); whole-unit trimming keeps the stored history untouched and the request predictable |
| 16384 fallback when unset (as in ADR-0012) | Rejected: silently dropping chat messages on a model that never declared a window is worse than letting the provider reject an oversized request |

## Consequences

- Simpler: the request fits the declared window; a larger model gets proportionally more history; trimming only touches what is sent, never the stored conversation; an unset window keeps today's behavior.
- More complex: a second use of `ContextWindowReporter` (in `conversation/ports`), a new `context_window` param and UI prefill/read-only row, the unit-based trimming algorithm and tool-round re-checks, a new error (`ErrContextBudgetExhausted`) raised before any model call, and `max_tokens` clamping.
- Risks: `ceil(runes / 2)` and the fixed reserves are estimates — a provider tokenizer may still count differently; a too-small declared window with a long system prompt always fails with `ErrContextBudgetExhausted`; a profile that declares a window larger than the provider actually allows can still hit the runtime `ErrContextLengthExceeded`; a single oversized newest unit fails the turn until the user edits or starts a new conversation.
- Amendment (2026-12-24): the known gap is closed in code — an empty number/integer field is omitted from saved profile params and an existing profile's absent stored value stays empty in the form (`frontend/src/features/settings/profileParams.ts`, `ProfileForm.tsx`), so "no trimming" is reachable from the profile form by clearing the field; the field help text matches the behavior.
- Tests (implemented): history budget tests (estimate, output reserve, no-window request
  unchanged, unit trimming table, `max_tokens` clamp, tool estimation/fitting/refusal, system
  prompt too large, newest unit too large, transient check) and service budget tests (failure
  before any model call, clamp in the request, old units dropped, batch as newest unit,
  oversized tool refusal, tool-loop transient tail, system prompt too large, retort directive
  estimated); `openai` LLM tests (window reporting, window omitted from request body, profile
  `context_window` validation/default/type cases).

See [ADR-0012](0012-decision-context-budget.md),
[ADR-0010](0010-decision-model-arbiter.md), [ADR-0006](0006-app-tools.md),
[ADR-0029](0029-mcp-tools-and-system-instructions.md), [engines.md](../architecture/engines.md),
[ports.md](../architecture/ports.md), [domain-model.md](../architecture/domain-model.md),
[frontend.md](../standards/frontend.md), [product-decisions.md](../product-decisions.md).
