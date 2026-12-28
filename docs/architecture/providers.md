# Provider adapters: protocols, capabilities and failure semantics

Status: Current
Scope: the five HTTP provider adapters (`openai` LLM/STT/TTS, `omnivoice` TTS, `decisions`
decision): wire protocols, parameter semantics and quirks, static capabilities, usage parsing,
shared HTTP transport, timeout and body-cap rules, redaction and provider error classification.
Registry, descriptors and validation are in [engines.md](engines.md); port interfaces in
[ports.md](ports.md), [conversation-contracts.md](conversation-contracts.md) and
[voice-contracts.md](voice-contracts.md); profiles and secrets in
[settings-contracts.md](settings-contracts.md).

## Adapter inventory

| EngineID | Type | Adapter | Port | Protocol |
|---|---|---|---|---|
| `openai` | LLM | `adapters/llm/openai` | `ChatModel` | OpenAI-compatible Chat Completions, SSE |
| `openai` | STT | `adapters/stt/openai` | `Transcriber` | `/audio/transcriptions` |
| `openai` | TTS | `adapters/tts/openai` | `Synthesizer` | `/audio/speech` |
| `omnivoice` | TTS | `adapters/tts/omnivoice` | `Synthesizer`, `StreamingSynthesizer` | `POST {endpoint}/v1/audio/speech` |
| `decisions` | Decision | `adapters/decision/decisions` | `lily/ports.DecisionModel` | TypeSafe Jev `POST {endpoint}/decisions` |

The `openai` STT and TTS adapters share a provider but have separate ports and profiles
(`type: "stt"`/`"tts"`). `omnivoice` is a separate adapter, not an `openai` profile: it has its
own request schema, defaults and sound tags, and `omnivoice.cpp` has no STT server (registered
only in the TTS registry). `Profile.Model` is required for `openai` LLM/STT/TTS (empty → `ErrInvalidRequest`
at build or request time) and `decisions`, and `ValidateEndpointAndModel` requires a non-blank
`Endpoint` there; for `omnivoice` `model` is not sent — the server is launched with
`--model`/`--codec`, and `voice`/`instructions` select the voice; the field stays for
uniformity and UI hints.

## Shared HTTP helper (`internal/platform/httpx`)

All five adapters share `internal/platform/httpx` (generic, imports no contexts or ports):

- `SafeSnippet(raw, secret)` trims, redacts the secret, caps at `MaxSnippetRunes` (400 runes)
  and redacts again after truncation. `ReadErrorSnippet(r, secret)` reads at most
  `MaxErrorSnippetBytes` (4096 bytes) plus the secret length from an error body and returns
  `SafeSnippet` with any read error without closing the reader; `ErrorSnippet(resp, secret)` is
  the response-body form and closes it. Secrets never leak through a truncated snippet.
- `ClassifyStatus` (401/403 unauthorized, 429 rate limited, 5xx unavailable, otherwise invalid
  request) and `StatusError` format the matching sentinel; `RequestError` maps transport
  failures to `ErrProviderUnavailable` with context cancellation/`ctx.Err()` first. STT, TTS,
  `omnivoice` and `decisions` use them (`decisions` via `ClassifyStatus` and
  `ReadErrorSnippet`, keeping cancellation precedence on a failed body read); the `openai` LLM
  adapter keeps its own `mapStatusError` for the 400 mapping.
- **Client and transport defaults.** `NewClient()` returns `*http.Client` with `Timeout=0` and
  the `NewTransport()` transport, which clones `http.DefaultTransport` (preserving `Proxy`) with
  `DefaultDialTimeout=10s`, `DefaultKeepAlive=30s`, `DefaultTLSHandshakeTimeout=10s`,
  `DefaultResponseHeaderTimeout=60s`, `DefaultIdleConnTimeout=90s`. Bootstrap sets
  `BuildDeps.HTTPClient = httpx.NewClient()`, shared by all provider adapters (`decisions` stays
  bounded by caller context). `DefaultRequestTimeout=180s` is the one-shot request default;
  `DefaultStreamIdleTimeout=60s` the streamed-body idle default. `OrDefaultClient`/
  `OrDefaultLogger` supply defaults for nil `BuildConfig` fields. `ClientWithTimeout` clones a
  client with `Timeout` set while preserving `Transport`/`CheckRedirect`/`Jar` (non-positive
  leaves the client's timeout untouched; the supplied client is never mutated).
- `IdleTimeoutReader` wraps a streamed body and arms a fresh timer per `Read`; progress resets
  the idle window, `Close` stops the timer and closes the body (idempotent), and concurrent
  `Read`/`Close` are safe. Idle expiry cancels the request and returns an error wrapping
  `ErrIdleTimeout` (`httpx: idle timeout`); parent context cancellation wins. A non-positive
  timeout disables the timer; after `Close`, `Read` returns `io.ErrClosedPipe`.
- Body caps are explicit: `openai` STT 1 MiB; `openai` TTS and `omnivoice` 64 MiB; `decisions`
  64 KiB — each returns a typed error naming the limit. Streaming PCM has no total-size cap by
  default; it is bounded by cancellation, the 60 s stream idle timeout that resets on progress,
  and an optional explicit positive `WithTimeout` that caps the whole streamed body.

## Per-adapter timeout semantics

| Adapter | Default | Controls and notes |
|---|---|---|
| `openai` LLM | no whole-request timeout; 60 s SSE idle | `WithTimeout(d)` positive caps the whole request/stream (`0` disables); `WithStreamIdleTimeout(d)` (non-positive disables) resets per chunk |
| `openai` STT/TTS | 180 s one-shot | `WithTimeout(d)` positive overrides, `0` disables the adapter default; a supplied client's `Timeout` is not mutated |
| `omnivoice` one-shot | 180 s | `Synthesize` (including the WAV fallback from `SynthesizeStream`); `0` disables |
| `omnivoice` PCM stream | no whole-body cap; 60 s idle | separate `streamClient` inherits a supplied client's `Timeout>0`; positive `WithTimeout` caps the whole streamed body; `WithStreamIdleTimeout(d)` non-positive disables |
| `decisions` | caller context | shared transport; Lily 1200 ms decision stage after history inside voice's outer 3 s cap (which includes history) |

An LLM SSE idle expiry cancels the request and returns an error wrapping
`ErrProviderUnavailable` and `httpx.ErrIdleTimeout`; parent cancellation keeps precedence;
`Close` cancels the stream request and body. Streamed-tool and normal replies share the LLM
behavior; `omnivoice` streaming behaves the same way and context/`Close` unblock `Recv`.

## Error classification and fallback

| Condition | Port error |
|---|---|
| HTTP 401/403 | `ErrProviderUnauthorized` |
| HTTP 429 | `ErrRateLimited` |
| HTTP 5xx, transport failure, ended context | `ErrProviderUnavailable` |
| Other non-2xx | `ErrInvalidRequest` with a safe snippet |
| LLM provider rejects context length | `ErrContextLengthExceeded` |
| Provider rejects an unsupported capability/parameter | `ErrUnsupportedCapability` |

- Context cancellation wins over a transport or read error; errors never include the secret or
  more than a 400-rune redacted snippet. Retries are limited to the single `openai` LLM
  `stream_options` fallback; LLM streaming is not retried automatically
  ([ports.md](ports.md#adapter-obligations)).
- `openai` LLM maps HTTP 400 from the snippet: context length → `ErrContextLengthExceeded`,
  unsupported parameter/capability → `ErrUnsupportedCapability`, otherwise `ErrInvalidRequest`.
  Providers that reject tools surface `ErrUnsupportedCapability`/`ErrInvalidRequest`; the
  adapter does not silently drop tool definitions.
- `decisions` is a provider-protocol adapter over `lily/ports.DecisionModel`: `refusal` →
  `lily/ports.ErrDecisionRefused`, missing/answer not for the asked key/choice outside options,
  invalid confidence or probabilities → `lily/ports.ErrInvalidDecisionResponse`; it returns
  `DecisionResult.Threshold` and Lily applies the `confidence < threshold` check
  (`lily/ports.ErrDecisionLowConfidence`). Lily treats any decision error as `yield`
  ([barge-in.md](barge-in.md), [engines.md](engines.md)).
- `GenerationParams` rejects NaN/Inf for float fields; the LLM adapter `New` wraps validation
  errors as `ports.ErrInvalidRequest`.

## OpenAI LLM protocol

OpenAI-compatible Chat Completions over SSE; the base URL is configurable per profile.

- **Tools and messages**: with non-empty `ChatRequest.Tools` the body carries `tools:
  [{type: "function", function: {name, description, parameters}}]` and `tool_choice: "auto"`;
  when empty no tool fields are sent. Streaming `delta.tool_calls[]` (`index`, `id`,
  `function.name`, `function.arguments` fragments) maps to `ChatChunk.ToolCalls []ToolCallDelta`
  as it arrives; the final chunk carries `FinishReason: "tool_calls"`; `conversation/app`
  accumulates arguments by index. A `RoleTool` message serializes as `{"role": "tool",
  "tool_call_id": "...", "content": "..."}`; an assistant message with `ToolCalls` carries
  `tool_calls` with JSON arguments; an assistant message with non-empty
  `ChatMessage.ReasoningContent` carries `reasoning_content` (omitted when empty), including the
  assistant tool-call message in the loop; other roles never carry reasoning.
- **Reasoning streaming and replay**: SSE deltas parse `delta.reasoning_content`
  (DeepSeek-style), falling back to `delta.reasoning` (OpenRouter-style) when
  `reasoning_content` is empty; when both appear in one chunk `reasoning_content` wins. The
  fragment returns as `ChatChunk.ReasoningDelta`, never mixed into `TextDelta`; replay and
  `preserveThinking` gating are in [conversation-contracts.md](conversation-contracts.md).
  `reasoning_details` and signed thinking blocks are ignored
  ([ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md)).
- **Context window**: profile param `context_window` (declared in `LLMDescriptor().Params`;
  integer `1024..1 048 576`, step `1024`, schema `Default: 16384` = profile-form prefill only)
  is parsed from `Profile.Params`: absent
  or `null` → `0`; malformed params JSON or a non-integer → error wrapping
  `conversation/ports.ErrInvalidRequest` (then `ErrEngineBuild`). The value lands in
  `Config.ContextWindow`; the model implements the optional
  `conversation/ports.ContextWindowReporter` (compile-time asserted; `0` = unset = no trimming;
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)). It is a local param
  only and never serialized in the request body.
- **Usage reporting**: the body adds `stream_options: {"include_usage": true}`. If the provider
  rejects it with HTTP 400 whose body mentions `stream_options`/`include_usage` (or an unknown
  parameter), the adapter retries once without it, sets instance flag `usageUnsupported` (no
  further requests include it for that instance) and debug-logs. Usage parsing covers
  `prompt_tokens`/`completion_tokens`/`total_tokens`, `input_tokens`/`output_tokens` with
  `cache_read_input_tokens`/`cache_creation_input_tokens` (normalized to `PromptTokens =
  input + cacheRead + cacheWrite`), DeepSeek `prompt_cache_hit_tokens`/`prompt_cache_miss_tokens`
  (folded into prompt/cached), `prompt_tokens_details.cached_tokens` and
  `completion_tokens_details.reasoning_tokens`. `TotalTokens` is always prompt + completion. A
  `usage` object with no recognized non-null field (`usage:{}` or all null) yields `nil`; a
  usage chunk after the finish chunk (`choices: []`) is kept by `streamRound` (last non-nil
  usage). `ModelName()` returns `Config.Model` through `conversation/ports.ModelReporter`.

## OpenAI STT and TTS protocols

Both use an OpenAI-compatible endpoint with `/v1` (for example `https://api.openai.com/v1`) and
append `/audio/transcriptions` or `/audio/speech`.

- **STT** (`adapters/stt/openai`): multipart `POST {endpoint}/audio/transcriptions` with `file`
  (`audio.wav`, WAV 16 kHz mono), `model`, `response_format=json`. `language` resolves request
  `Language` → `Profile.Params.language` → omitted (trimmed, reduced to the primary subtag
  before `-`/`_`, lowercased; empty = auto, omitted). `prompt` (request `Prompt`) is forwarded
  only when non-empty after trim. Response JSON `text` is trimmed into `Transcript.Text`;
  `Transcript.Language` is always `""` (the response has none).
- **TTS** (`adapters/tts/openai`): JSON `POST {endpoint}/audio/speech` with `model`, `input`,
  `response_format: "wav"`, `voice` = request `Voice` → `Profile.Params.voice` → default
  `"alloy"`, `instructions` from `Profile.Params.instructions` when set, and `speed` = request
  `Speed` when `> 0`. A non-zero `Speed` outside `[0.25, 4.0]` → `ErrInvalidRequest` before the
  HTTP call; `0` means the provider default and is not sent. The WAV response decodes into a
  mono float32 `AudioClip` (sample rate from the header); the adapter is non-streaming.

## omnivoice TTS protocol

Fixed against the local `omnivoice-lora` repository (README dated 2026-12-23; GGUF server
`tts-server.exe` from `build/windows-x64/{vulkan,cuda}`) and the model
`omnivoice-mita-base-Q8_0.gguf` with mandatory `omnivoice-mita-tokenizer-F32.gguf`.

- **Starting the server** (outside Lily, manually or by script):

  ```text
  tts-server.exe --model models_gguf\omnivoice-mita-base-Q8_0.gguf --codec models_gguf\omnivoice-mita-tokenizer-F32.gguf --host 127.0.0.1 --port 8080
  ```

  The Vulkan package is the default; the CUDA package needs an NVIDIA driver and VC++
  Redistributable x64; use `--device CPU` with no GPU. The local server needs no authorization
  (no derived secret for `omnivoice-local`, so no `Authorization` header).
- **Endpoint and response**: the profile `endpoint` is the base URL **without** `/v1` (for
  example `http://127.0.0.1:8080`); the adapter calls `POST {endpoint}/v1/audio/speech` with
  `Content-Type: application/json`; an endpoint ending in `/v1` is rejected by the profile
  validator. The JSON response is not used — the body carries audio in the chosen format:
  - `pcm` (default): chunked s16le PCM, 24 kHz mono, streamed in real time while generating.
    The adapter implements `StreamingSynthesizer`; `SynthesizeStream` reads chunks incrementally
    and carries a trailing odd byte across reads (odd final byte at EOF →
    `ErrProviderUnavailable`); closing the stream or cancelling its context aborts the HTTP
    request (client disconnect stops synthesis on the server) and unblocks `Recv`. One-shot
    `Synthesize` supports `pcm` (odd payload length → error, 64 MiB cap).
  - `wav`: one-shot RIFF decoded with `audio.DecodeWAV` (mono float32, rate from header). There
    is no streaming WAV wire format, so `SynthesizeStream` wraps one `Synthesize` as a
    single-chunk stream.
  - Other `response_format` (for example `mp3`) → `ErrUnsupportedCapability`.
- **Request fields**: `input` (required; text, inline sound tags allowed), `language` (default
  `ru`), `instructions` (voice instruction, default `mita` — Mita's LoRA adapter), `voice`
  (server-registered cloned voice name; empty default, omitted; request `Voice` wins over
  profile `params.voice`; `instructions` selects the voice by design), `seed` (not sent by
  default, non-deterministic), `response_format` (`pcm` default or `wav`), `speed` (`0.25–4.0`,
  >1 faster; unset = server default; request `Speed > 0` wins), `duration` (seconds in
  `(0, 300]`, other values → `ErrInvalidRequest`; exact one-shot output, overrides `speed` on
  the server), `num_step`/`steps` (`steps` is a parser-only alias; `num_step` wins and `steps`
  is not sent), `guidance_scale`/`t_shift`/temperatures (sampler),
  `denoise`/`preprocess_prompt` (plain booleans, schema default `false`, always sent explicitly
  as `false`/`true`; absent = `false`, no tri-state or server default),
  `chunk_duration`/`chunk_threshold`. Unknown fields are ignored by the server.
- **Precedence and validation**: `SynthesizeRequest` fields win over `Profile.Params`, then the
  adapter defaults above; profile `speed` validates into `0.25..4.0` (NaN/Inf/non-positive →
  `ErrInvalidRequest`); `duration` must be in `(0, 300]`; `language` is normalized to the
  lowercase primary subtag.
- **Sound tags**: 13 inline tags of nonverbal sounds in square brackets, exact lowercase
  spelling, work in any language, placed at the start of a phrase or where the sound occurs;
  they are not passed via `instructions`: `[laughter]`, `[sigh]`, `[confirmation-en]`,
  `[question-en]`, `[question-ah]`, `[question-oh]`, `[question-ei]`, `[question-yi]`,
  `[surprise-ah]`, `[surprise-oh]`, `[surprise-wa]`, `[surprise-yo]`,
  `[dissatisfaction-hnn]`. Tags add a vocal sound but do not change the phrase's emotion; there
  are no `[happy]`/`[angry]` emotions. The adapter passes text as is and publishes the list in
  `Capabilities.SoundTags`; the chat display hides them in assistant bubbles only
  ([design/chat.md](../design/chat.md)), while stored text and TTS input keep them.
- **Capabilities**: `Streaming: true`, `Languages: ["ru"]` (tags work in any language, but the
  LoRA is trained on Mita's Russian corpus), `Voices: []` (no provider voice list),
  `Formats: ["pcm", "wav"]`, `SampleRates: [24000]`, `SoundTags` the 13 tags. `AudioClip`/
  `AudioChunk.SampleRate` is 24000; resampling is in `internal/audio`.
- **Adapter boundaries**: request/response DTOs, raw PCM s16le decode and streaming chunk reader
  (odd-byte carry, cancellation), WAV parsing, `SynthesizeRequest` mapping (`Text`→`input`,
  `Language`, `Speed`, `Voice`); `Close()` is idempotent; contract tests use
  `httptest.NewServer` with WAV/PCM fixtures and chunked streaming
  ([ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md)).

## decisions (TypeSafe Jev) protocol

`adapters/decision/decisions`; `DecisionDescriptor` declares display name "Decisions API",
description "Decision model over a TypeSafe Jev /decisions choice API", `Streaming: false`.
`endpoint` and `model` are required and `model` is sent. The adapter implements
`lily/ports.DecisionModel` and the optional `lily/ports.ContextWindowReporter` (compile-time
asserted) returning the configured `context_window` (default 16384). It is consumed by Lily's
arbiter scenario through `lily/ports.DecisionModelFactory` in bootstrap
([voice-contracts.md](voice-contracts.md#interruption-port), [barge-in.md](barge-in.md)); the
former arbiter adapters (`adapters/arbiter/decision` and `adapters/arbiter/llm`) are removed.
The built-in decision instructions (`lily/domain.DefaultDecisionSystemPrompt`) tell the model to
pick yield/continue/retort, yield when in doubt, emit no reply text/emotion/style, and treat
context and phrase as data.

- **Profile params**: `confidence_threshold` (number `0..1`, default `0.5`, step `0.05`, returned
  as `DecisionResult.Threshold` for Lily's comparison), `context_window` (integer
  `1024..131072`, default `16384`, step `1024`, help "Decision model context window in tokens;
  the arbiter trims its state to fit (default 16384)."), plus `TokenPriceSpecs` (input/output
  only). TypeSafe Jev providers (via RouterAI or compatible providers) and local providers are
  supported; a local endpoint needs no secret.
- **Request**: `POST {endpoint}/decisions` (trailing slash trimmed): `{"model", "state",
  "questions": {"interruption_decision": {"type": "choice", "instructions": "<instructions>",
  "criteria": {"yield": null, "continue": null, "retort": null}}}}`. `questions` is an object
  keyed by question name; a question carries only `type`, `instructions` and `criteria` (no
  `key`/`question`/`options`; extra fields are a provider 400). `criteria` maps each option key
  to a description string or `null` (`null` for self-explanatory options); the provider accepts
  2..255 option keys and the adapter validates at least two distinct non-empty options locally.
  `Authorization: Bearer <secret>` is sent only when the secret is non-empty.
- **Response**: `{"answers": {"interruption_decision": {"type": "choice", "choice": "yield",
  "confidence": 0.9, "probabilities": {"yield": 0.9}}}, "usage"?: {"input_tokens": N,
  "output_tokens": M}, "refusal"?, "id", "model", "provider"}`. `answers` is an object keyed by
  question name; the legacy array shape, empty `answers` and null `answers` →
  `lily/ports.ErrInvalidDecisionResponse`. An optional `usage` object is parsed before semantic
  validation and returned in `lily/ports.DecisionResult.Usage` even on refusal/invalid-answer
  errors (nil when missing, malformed, empty or all-null); Jev `input_tokens`/`output_tokens` map
  to prompt/completion with `TotalTokens = prompt + completion`, and OpenAI/Anthropic/DeepSeek
  shapes are normalized too. The documented Jev success response has no `refusal` field; a
  non-empty `refusal` is still returned as `lily/ports.ErrDecisionRefused` with the answer
  snapshot. A successful parse returns `DecisionResult.Threshold` and does not fail on low
  confidence; Lily performs that comparison ([barge-in.md](barge-in.md)).
- **Errors**: body 64 KiB; semantic and status mapping are in
  [Error classification](#error-classification-and-fallback). `DecisionAnswerSnapshot.RawResponse`
  is a copy of the raw 2xx body (nil when no body was read or JSON parsing failed).

## Capabilities

Capabilities are static per engine and declared in the descriptor; dynamic provider capabilities
such as model lists are not supported in the MVP
([engines.md](engines.md#registration-descriptors-and-build-guarantees)). `decisions` declares
`Streaming: false`; `omnivoice` declares the full set above; `openai` LLM streams SSE, `openai`
STT runs one request per segment, `openai` TTS is non-streaming (one `AudioClip`); no provider
exposes a voice list ([design/settings.md](../design/settings.md)).

## Usage reporting

Provider usage parsing is in the adapter sections above (`openai` LLM details and the
`stream_options` fallback; `decisions` usage parsed before semantic validation). Token subsets
are `0` = not reported; `TotalTokens` is always prompt + completion. Ledger records,
attribution and pricing snapshots are in [statistics.md](statistics.md); voice-side entries in
[voice-contracts.md](voice-contracts.md#voice-usage-entries); `Pricing` and `ParsePricing` in
[engines.md](engines.md#pricing-value-type-and-price-params).

## Verification and pending gates

- Adapter contract tests run on `httptest` servers (SSE, WAV/PCM fixtures, chunked streaming,
  fake status codes); registry tests use fake adapters ([testing.md](../standards/testing.md)).
  The real-provider suite is manual only under
  [ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md).
- `omnivoice` is fixed against the `omnivoice-lora` README dated 2026-12-23; revalidate when
  upgrading the local server.
- Hardware gates (P3/P6 combined-hybrid verification, echo-dominance Shadow-only) are owned by
  [barge-in.md](barge-in.md) and [echo-cancellation.md](echo-cancellation.md).

## References

- [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md),
  [ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md)
- [engines.md](engines.md), [ports.md](ports.md),
  [conversation-contracts.md](conversation-contracts.md),
  [voice-contracts.md](voice-contracts.md), [settings-contracts.md](settings-contracts.md),
  [statistics.md](statistics.md), [domain-model.md](domain-model.md)
