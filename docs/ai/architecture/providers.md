# Provider adapters: protocols, capabilities and failure semantics

Status: Current
Scope: the HTTP provider adapters (`openai` LLM/STT/TTS, `omnivoice` TTS, `decisions` decision):
wire protocols, parameter semantics and quirks, static capabilities, usage parsing, shared HTTP
transport, timeout and body-cap rules, redaction and provider error classification. Registry,
descriptors and validation live in [engines.md](engines.md); ports in [ports.md](ports.md),
[conversation-contracts.md](conversation-contracts.md) and
[voice-contracts.md](voice-contracts.md); profiles and secrets in
[settings-contracts.md](settings-contracts.md).

## Adapter identities

| EngineID | Type | Port | Protocol |
|---|---|---|---|
| `openai` | LLM | `ChatModel` | OpenAI-compatible Chat Completions over SSE |
| `openai` | STT | `Transcriber` | `POST {endpoint}/audio/transcriptions` |
| `openai` | TTS | `Synthesizer` | `POST {endpoint}/audio/speech` |
| `omnivoice` | TTS | `Synthesizer`, `StreamingSynthesizer` | `POST {endpoint}/v1/audio/speech` |
| `decisions` | Decision | `lily/ports.DecisionModel` | TypeSafe Jev `POST {endpoint}/decisions` |

The `openai` STT and TTS adapters share a provider but have separate ports and profiles (`stt` and
`tts`). `omnivoice` is a separate adapter, not an `openai` profile: it has its own request schema,
defaults and sound tags, and `omnivoice.cpp` has no STT server, so it is registered for TTS only.
`model` is required for `openai` LLM/STT/TTS and `decisions` (empty fails with invalid request at
build or request time), and those engines require a non-blank endpoint. For `omnivoice` the model
field is not sent: the server is launched with its model and codec, and `voice` and `instructions`
select the voice; the field remains for uniformity and UI hints.

## Shared HTTP helper (`internal/platform/httpx`)

All five adapters share one helper that imports no contexts or ports.

- **Redaction.** Error snippets trim, redact the secret, cap at 400 runes and redact again after
  truncation, so truncation never leaks a secret. An error body is read up to 4096 bytes plus the
  secret length; the response-body form closes the body, the reader form does not. Errors never
  include the secret or more than a redacted 400-rune snippet.
- **Status classification.** 401/403 is unauthorized, 429 rate limited, 5xx unavailable, other
  non-2xx invalid request; transport failures are unavailable with context cancellation checked
  first. STT, TTS, `omnivoice` and `decisions` use shared classification; `openai` LLM keeps its
  own 400 mapping. `decisions` keeps cancellation precedence on a failed body read.
- **Client and transport defaults.** The shared client has no whole-request timeout; its transport
  clones the default transport, preserving proxy settings, with a 10 s dial timeout, 30 s
  keep-alive, 10 s TLS handshake, 60 s response-header timeout and 90 s idle-connection timeout.
  Bootstrap shares this client across adapters; `decisions` stays bounded by caller context. The
  one-shot request default is 180 s; the streamed-body idle default is 60 s. Cloning a client with
  a timeout preserves its transport, redirect policy and cookie jar and never mutates the supplied
  client; a non-positive timeout leaves the client timeout untouched.
- **Stream idle reader.** A streamed body gets a fresh idle timer per read; progress resets the
  window. Close stops the timer and closes the body idempotently; concurrent read and close are
  safe. Idle expiry cancels the request and returns an error wrapping the idle-timeout sentinel;
  parent context cancellation wins. A non-positive timeout disables the timer; after close, reads
  fail closed.
- **Body caps.** Response caps are 1 MiB for `openai` STT, 64 MiB for `openai` TTS and
  `omnivoice`, and 64 KiB for `decisions`; each returns a typed error naming the limit. Streaming
  PCM has no total-size cap by default; it is bounded by cancellation, the 60 s idle timeout that
  resets on progress, and an optional positive timeout that caps the whole streamed body.

## Per-adapter timeout semantics

| Adapter | Default | Controls and notes |
|---|---|---|
| `openai` LLM | no whole-request timeout; 60 s SSE idle | a positive timeout caps the whole request or stream, `0` disables it; idle timeout resets per chunk and a non-positive value disables it |
| `openai` STT/TTS | 180 s one-shot | a positive timeout overrides; `0` disables the adapter default; a supplied client timeout is not mutated |
| `omnivoice` one-shot | 180 s | includes the WAV fallback from the stream method; `0` disables |
| `omnivoice` PCM stream | no whole-body cap; 60 s idle | inherits a supplied client timeout when positive; a positive timeout caps the whole streamed body; a non-positive idle timeout disables it |
| `decisions` | caller context | shared transport; Lily applies a 1200 ms decision stage after history inside the voice outer 3 s cap, which includes history |

An idle expiry cancels the request and returns an error wrapping both provider-unavailable and
idle-timeout sentinels; parent cancellation keeps precedence. Close cancels the stream request and
body. Streamed-tool and normal LLM replies share this behavior; `omnivoice` streaming behaves the
same way and context cancellation or close unblocks receiving.

## Error classification and fallback

| Condition | Port error |
|---|---|
| HTTP 401/403 | `ErrProviderUnauthorized` |
| HTTP 429 | `ErrRateLimited` |
| HTTP 5xx, transport failure, ended context | `ErrProviderUnavailable` |
| Other non-2xx | `ErrInvalidRequest` with a safe snippet |
| LLM provider rejects context length | `ErrContextLengthExceeded` |
| Provider rejects an unsupported capability or parameter | `ErrUnsupportedCapability` |

Context cancellation wins over a transport or read error. Retries are limited to the single
`openai` LLM `stream_options` fallback; LLM streaming is not retried automatically
([ports.md](ports.md#adapter-obligations)). `openai` LLM maps HTTP 400 from the snippet: context
length to `ErrContextLengthExceeded`, unsupported parameter or capability to
`ErrUnsupportedCapability`, otherwise invalid request. Providers that reject tools surface
unsupported capability or invalid request; the adapter never silently drops tool definitions.

`decisions` maps a non-empty `refusal` to `lily/ports.ErrDecisionRefused`; missing answers, an
answer not for the asked key, a choice outside the offered options, and invalid confidence or
probabilities map to `lily/ports.ErrInvalidDecisionResponse`. It returns the configured threshold
and Lily applies the `confidence < threshold` check as low confidence. Lily treats any decision
error as yield ([barge-in.md](barge-in.md)).

Generation parameters reject NaN and infinite float values; the LLM constructor wraps validation
failures as invalid request.

## OpenAI LLM protocol

OpenAI-compatible Chat Completions over SSE; the base URL is configurable per profile.

- **Tools and messages.** With non-empty request tools the body carries function tool definitions
  and `tool_choice: "auto"`; when empty no tool fields are sent. Streaming `delta.tool_calls`
  fragments map to tool-call deltas as they arrive; the final chunk carries
  `FinishReason: "tool_calls"`, and the application accumulates arguments by index. A tool-role
  message serializes as `{"role": "tool", "tool_call_id": "...", "content": "..."}`. An assistant
  message with tool calls carries them with JSON arguments. An assistant message with non-empty
  reasoning content carries `reasoning_content` (omitted when empty), including the assistant
  tool-call message in the loop; other roles never carry reasoning.
- **Reasoning streaming and replay.** Deltas parse `delta.reasoning_content` (DeepSeek-style),
  falling back to `delta.reasoning` (OpenRouter-style) when `reasoning_content` is empty; when
  both appear in one chunk `reasoning_content` wins. The fragment returns as a reasoning delta and
  is never mixed into text deltas; replay and preserve-thinking gating belong to
  [conversation-contracts.md](conversation-contracts.md). `reasoning_details` and signed thinking
  blocks are ignored ([ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md)).
- **Context window.** Profile parameter `context_window` is an integer `1024..1 048 576`, step
  `1024`; the schema default `16384` is a profile-form prefill only. Parsing treats absent or null
  as `0`; malformed params JSON or a non-integer fails with an error wrapping invalid request
  (then engine build). The value feeds the optional context-window reporter; `0` means unset and no
  trimming ([ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)). It is local
  only and never serialized in the request body.
- **Usage reporting.** The request adds `stream_options: {"include_usage": true}`. If the
  provider rejects it with HTTP 400 whose body mentions `stream_options`/`include_usage` or an
  unknown parameter, the adapter retries once without it, records on the instance that usage
  options are unsupported (no further request includes them) and logs at debug. Parsing covers
  `prompt_tokens`/`completion_tokens`/`total_tokens`,
  `input_tokens`/`output_tokens` with `cache_read_input_tokens`/`cache_creation_input_tokens`
  (prompt becomes input plus both cache counts), DeepSeek cache-hit and cache-miss tokens folded
  into prompt and cached, `prompt_tokens_details.cached_tokens` and
  `completion_tokens_details.reasoning_tokens`. Total tokens are always prompt plus completion. A
  usage object with no recognized non-null field yields nil; a usage chunk after the finish chunk
  is kept (last non-nil usage). The model reporter returns the configured model.

## OpenAI STT and TTS protocols

Both use an OpenAI-compatible endpoint with `/v1` (for example `https://api.openai.com/v1`) and
append `/audio/transcriptions` or `/audio/speech`.

- **STT.** Multipart POST with `file` (`audio.wav`, WAV 16 kHz mono), `model` and
  `response_format=json`. Language resolves from request language, then profile param, then
  omitted: trimmed, reduced to the primary subtag before `-`/`_`, lowercased; empty means auto and
  is omitted. Prompt is forwarded only when non-empty after trimming. The response text is trimmed
  into the transcript; returned language is always empty because the response carries none.
- **TTS.** JSON POST with `model`, `input`, `response_format: "wav"`, `voice` resolved from
  request voice, then profile voice, then default `alloy`, `instructions` from the profile when
  set, and `speed` from the request when positive. A non-zero speed outside `[0.25, 4.0]` fails
  with invalid request before any HTTP call; `0` means provider default and is not sent. The WAV
  response decodes to mono float32 audio with the rate from its header; the adapter is
  non-streaming.

## omnivoice TTS protocol

Fixed against the local `omnivoice-lora` README dated 2026-12-23: a GGUF server (`tts-server.exe`
from `build/windows-x64/{vulkan,cuda}`) with `omnivoice-mita-base-Q8_0.gguf` and the mandatory
`omnivoice-mita-tokenizer-F32.gguf`.

- **Server.** Started outside Lily, manually or by script:

  ```text
  tts-server.exe --model models_gguf\omnivoice-mita-base-Q8_0.gguf --codec models_gguf\omnivoice-mita-tokenizer-F32.gguf --host 127.0.0.1 --port 8080
  ```

  The Vulkan package is the default; CUDA needs an NVIDIA driver and the VC++ x64 redistributable;
  `--device CPU` runs without a GPU. A local server needs no authorization and the local profile
  has no derived secret, so no `Authorization` header is sent.
- **Endpoint and response.** The profile endpoint is the base URL without `/v1`; the adapter calls
  `POST {endpoint}/v1/audio/speech` with JSON. A profile endpoint ending in `/v1` is rejected by
  validation. The JSON response is not used; the body carries audio in the requested format:
  - `pcm` (default): chunked s16le PCM, 24 kHz mono, streamed in real time while generating. The
    adapter supports streaming; chunks carry a trailing odd byte across reads, and an odd final
    byte at EOF is provider unavailable. Closing the stream or cancelling its context aborts the
    HTTP request (server stops synthesis) and unblocks receiving. One-shot PCM rejects an odd
    payload length and uses the 64 MiB cap.
  - `wav`: one-shot RIFF decoded to mono float32 with the rate from its header. There is no
    streaming WAV wire format, so streaming wraps one one-shot synthesis as a single chunk.
  - Any other format (for example `mp3`) is unsupported capability.
- **Request fields.** Required `input` (text, inline sound tags allowed); `language` default
  `ru`; `instructions` default `mita` (Mita's LoRA adapter) selects the voice by design; `voice`
  is a server-registered cloned voice name, empty default and omitted, request voice wins over
  profile voice; `seed` is not sent by default (non-deterministic); `response_format` is `pcm` or
  `wav`; `speed` is `0.25..4.0` (above 1 faster, unset means server default, request wins);
  `duration` in `(0, 300]` means exact one-shot output and overrides speed on the server (other
  values invalid); `num_step` is the sampler step count with `steps` as a parser-only alias
  (`num_step` wins and `steps` is not sent); `guidance_scale`, `t_shift` and temperatures are
  sampler controls; `denoise` and `preprocess_prompt` are plain booleans, schema default `false`,
  always sent explicitly as `false` or `true` (absent = `false`, no tri-state or server default);
  `chunk_duration` and `chunk_threshold`. The server ignores unknown fields.
- **Precedence and validation.** Request fields win over profile params, which win over adapter
  defaults. Profile speed must be `0.25..4.0` (non-finite or non-positive invalid); duration must
  be in `(0, 300]`; language normalizes to the lowercase primary subtag.
- **Sound tags.** There are 13 inline nonverbal tags in square brackets with exact lowercase
  spelling. They work in any language, sit at the start of a phrase or where the sound occurs, and
  are never passed through `instructions`: `[laughter]`, `[sigh]`, `[confirmation-en]`,
  `[question-en]`, `[question-ah]`, `[question-oh]`, `[question-ei]`, `[question-yi]`,
  `[surprise-ah]`, `[surprise-oh]`, `[surprise-wa]`, `[surprise-yo]`,
  `[dissatisfaction-hnn]`. Tags add a vocal sound without changing the phrase emotion; there are
  no `[happy]` or `[angry]` emotions. The adapter passes text as is and publishes the list in
  capabilities; chat hides tags in assistant bubbles only while stored text and TTS input keep
  them ([design/chat.md](../design/chat.md)).
- **Capabilities.** Streaming true; languages `["ru"]` (tags work in any language, but the LoRA is
  trained on Mita's Russian corpus); no provider voice list; formats `pcm` and `wav`; sample rate
  24000; the 13 sound tags. Audio clips and chunks report 24000 Hz; resampling is internal.
- **Lifecycle.** Close is idempotent; contract tests use local HTTP servers with WAV/PCM fixtures
  and chunked streaming ([ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md)).

## decisions (TypeSafe Jev) protocol

The decision adapter declares display name "Decisions API", description "Decision model over a
TypeSafe Jev /decisions choice API" and non-streaming capability. Endpoint and model are required
and the model is sent. It implements the Lily decision-model port and the optional context-window
reporter, returning the configured `context_window` (default 16384); Lily consumes it through its
decision factory ([voice-contracts.md](voice-contracts.md#interruption-port),
[barge-in.md](barge-in.md)). The built-in decision instructions tell the model to pick
yield/continue/retort/silence, reserve silence for an explicit request to stop talking or not
answer, yield when in doubt, emit no reply text, emotion or style, and treat context and phrase
as data.

- **Profile parameters.** `confidence_threshold` is a number `0..1`, default `0.5`, step `0.05`,
  returned as the decision threshold for Lily to compare. `context_window` is an integer
  `1024..131072`, default `16384`, step `1024`, help "Decision model context window in tokens; the
  arbiter trims its state to fit (default 16384)." Price parameters are input and output only.
  TypeSafe Jev providers (direct, RouterAI or compatible) and local providers are supported; a
  local endpoint needs no secret.
- **Request.** `POST {endpoint}/decisions` with trailing slash trimmed:
  `{"model", "state", "questions": {"interruption_decision": {"type": "choice", "instructions":
  "<instructions>", "criteria": {"yield": null, "continue": null, "retort": null,
  "silence": null}}}}`. Questions
  are an object keyed by question name; a question carries only `type`, `instructions` and
  `criteria` (no `key`, `question` or `options`; extra fields cause a provider 400). Criteria map
  each option key to a description string or `null` for self-explanatory options. The provider
  accepts 2..255 option keys; the adapter locally requires at least two distinct non-empty
  options. Bearer authorization is sent only when the secret is non-empty.
- **Response.** `{"answers": {"interruption_decision": {"type": "choice", "choice": "yield",
  "confidence": 0.9, "probabilities": {"yield": 0.9}}}, "usage"?: {"input_tokens": N,
  "output_tokens": M}, "refusal"?, "id", "model", "provider"}`. Answers are an object keyed by
  question name; the legacy array shape, empty answers or null answers are invalid decision
  responses. Optional usage is parsed before semantic validation and returned even on refusal or
  invalid-answer errors (nil when missing, malformed, empty or all null); Jev input/output tokens
  plus OpenAI, Anthropic and DeepSeek shapes normalize to prompt/completion with total equal to
  prompt plus completion. The documented Jev success response has no refusal field; a non-empty
  refusal is still refused with the answer snapshot attached. A successful parse returns the
  threshold and does not fail on low confidence; Lily compares it. The answer snapshot's raw
  response is a copy of the raw 2xx body, nil when no body was read or JSON parsing failed.

## Capabilities

Capabilities are static per engine and declared in the descriptor; dynamic provider capabilities
such as model lists are unsupported in the MVP
([engines.md](engines.md#descriptors-registration-and-build-guarantees)). `decisions` is
non-streaming; `omnivoice` declares the full set above; `openai` LLM streams SSE, `openai` STT
runs one request per segment and `openai` TTS is non-streaming (one clip). No provider exposes a
voice list ([design/settings.md](../design/settings.md)).

## Usage reporting

Adapter usage parsing details are in the protocol sections above. Token subsets use `0` for not
reported; total tokens are always prompt plus completion. Ledger records, attribution and pricing
snapshots belong to [statistics.md](statistics.md), voice-side entries to
[voice-contracts.md](voice-contracts.md#voice-usage-entries), and optional pricing to
[engines.md](engines.md#optional-usd-pricing).

## Verification and pending gates

- Adapter contract tests run against local HTTP servers (SSE, WAV/PCM fixtures, chunked streaming,
  fake status codes); registry tests use fake adapters
  ([testing.md](../standards/testing.md)). The real-provider suite is manual only
  ([ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)).
- `omnivoice` is fixed against the `omnivoice-lora` README dated 2026-12-23; revalidate after
  upgrading the local server.
- Hardware gates (P3/P6 combined-hybrid verification) are owned by
  [barge-in.md](barge-in.md) and [echo-cancellation.md](echo-cancellation.md).

## References

- [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0034 silence as a barge-in outcome](../decisions/0034-silence-barge-in-outcome.md),
  [ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md),
  [ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md)
- [engines.md](engines.md), [ports.md](ports.md),
  [conversation-contracts.md](conversation-contracts.md),
  [voice-contracts.md](voice-contracts.md), [settings-contracts.md](settings-contracts.md),
  [statistics.md](statistics.md), [domain-model.md](domain-model.md)
