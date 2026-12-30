# ADR-0011: Streaming TTS (PCM) and Incremental Playback

Status: Accepted (2026-12-24); amended 2026-12-24 — provider timeout defaults: one-shot requests 180 s, streaming idle timeout 60 s, optional explicit positive `WithTimeout` caps the whole streamed body
Date: 2026-12-24
Amended: 2026-12-24
Deciders: owner

## Context

The `omnivoice` fork of the TTS server streams synthesized audio while it is still generating: `POST {endpoint}/v1/audio/speech` with `response_format: "pcm"` returns chunked s16le PCM (24 kHz mono) in real time, and a client disconnect aborts synthesis on the server. Before this change the voice pipeline expected one complete `AudioClip` per phrase from `Synthesizer.Synthesize`, the adapter requested `wav` only (the PCM sample rate was unverified), and `wav` is a one-shot RIFF file with no streaming wire format. Waiting for a whole phrase delayed the start of playback. The owner decided that streaming TTS is mandatory with `pcm` as the default format. The fork also added a `speed` profile parameter (0.25–4.0); `duration` overrides `speed` on the server.

## Decision

**Streaming TTS is mandatory; `pcm` is the default for `omnivoice`.** The `omnivoice` profile default `response_format` is `pcm` (enum `pcm`|`wav`); `wav` remains available as an explicit one-shot format. `pcm` means chunked s16le, 24 kHz mono, streamed in real time while generating; closing the HTTP request/connection aborts synthesis. A new optional profile param `speed` (number, `0.25..4.0`, step `0.05`, no default — the server default when unset) is forwarded; a request `SynthesizeRequest.Speed > 0` wins over the profile value; `duration` overrides `speed` on the server.

**Port contract: an optional streaming extension.**
- `AudioChunk{Samples []float32, SampleRate int}` — one mono float32 PCM chunk (`[-1, 1]`); the sample rate may be set on each chunk and must stay constant for the stream.
- `AudioClipStream{Recv() (AudioChunk, error), Close() error}` — chunks in arrival order. `Recv` returns `io.EOF` after the last chunk and promptly when the context passed to `SynthesizeStream` is canceled or `Close` is called (callers rely on this for barge-in and `Service.Stop`). `Close` is idempotent, cancels the underlying request and unblocks `Recv`; after `Close`, `Recv` returns `io.EOF`, while a stream canceled through its context returns the context error.
- `StreamingSynthesizer{Synthesizer; SynthesizeStream(ctx, SynthesizeRequest) (AudioClipStream, error)}` — optional extension. Non-streaming adapters (the `openai` TTS adapter) are unchanged; `voice/app` type-asserts the built synthesizer and keeps the one-shot path otherwise.

**Adapter `omnivoice`.**
- Capabilities: `Streaming: true`, `Formats: ["pcm", "wav"]`, `SampleRates: [24000]`.
- `Synthesize` (one-shot) supports both formats: `pcm` is decoded as s16le (odd payload length → error; body limited to 64 MiB), `wav` through `audio.DecodeWAV` (rate from the header).
- `SynthesizeStream` streams PCM incrementally and carries a trailing odd byte across reads (an odd final byte at EOF is an error). `wav` has no streaming wire format and is wrapped as a single-chunk stream from one `Synthesize` call. Streaming PCM has no total-size cap by default (a real-time stream bounded by cancellation, a 60 s stream idle timeout that resets on progress, and an optional explicit positive `WithTimeout`); `WithStreamIdleTimeout` configures/disables that idle window, a caller-supplied `http.Client` with its own `Timeout>0` is inherited by the streaming client, and an explicit positive `WithTimeout` caps the whole streamed body. Idle expiry cancels the request and returns an error wrapping `ErrProviderUnavailable` and `httpx.ErrIdleTimeout`. One-shot `Synthesize` (including the WAV fallback) defaults to a 180 s request timeout (`WithTimeout(0)` disables). `Close` and context cancellation abort the HTTP request and unblock a blocked `Recv`; parent context cancellation takes precedence over idle expiry.

**Playback worker (`voice/app`).** When the built synthesizer implements `StreamingSynthesizer`:
- The first non-empty chunk with a valid sample rate (`8000..384000`) opens the playback stream (after `SpeakingStarted`, preserving the first-phrase rule) and each converted chunk is written immediately — playback does not wait for `io.EOF`.
- The chunk sample rate must stay constant for the whole stream; an invalid rate or a change between chunks is a playback error.
- Conversion uses `audio.PlaybackConverter` (streaming resampler + upmix) per phrase; `Flush` emits the resampler tail at EOF. Multiple phrases reuse the same playback stream with a fresh converter per phrase.
- An empty stream (no non-empty chunk) is an error (`voice: empty synthesis stream`) — the session must not stay `speaking` silently.
- Barge-in, cancel and `Stop` close the clip stream (aborting the HTTP request) in addition to the playback stream.
- The one-shot path for non-streaming synthesizers is unchanged (`Synthesize` → `AudioClip` → `ToPlayback` → `Write`).

## Alternatives considered

- **Keep one-shot WAV only** — rejected by the owner: waiting for the full phrase delays playback; the fork already streams PCM and disconnecting aborts synthesis.
- **Make `SynthesizeStream` mandatory on `Synthesizer`** — rejected: would force one-shot providers (`openai` TTS) to fake a streaming implementation or break the port; an optional interface keeps existing adapters untouched.
- **Buffer streamed chunks into an `AudioClip` before playback** — rejected: it gives up the latency benefit; the worker writes each chunk immediately, backpressured by `PlaybackStream.Write`.
- **Stream WAV** — rejected: RIFF WAV has no streaming wire format; `wav` stays a one-shot path wrapped as a single chunk for `SynthesizeStream`.
- **Require `speed` profile param with a numeric default** — rejected: the server has its own default when `speed` is unset; the param is optional and omitted when not configured.

## Consequences

- Simpler: playback starts on the first chunk; one optional interface and one streaming converter cover all current needs; non-streaming adapters keep the old path.
- More complex: `AudioChunk`/`AudioClipStream`/`StreamingSynthesizer` ports, a PCM stream reader with odd-byte carry and cancellation, `audio.PlaybackConverter`, a branch in the playback worker, and the `speed` profile param.
- Risks: streaming PCM has no total-size cap and relies on cancellation, the 60 s idle timeout and optional explicit `WithTimeout`; a provider that changes the chunk sample rate or streams no non-empty audio fails the turn; a client that stops reading must close the stream to abort synthesis on the server.
- Tests: `omnivoice` one-shot PCM/WAV, streaming chunks arriving before EOF, odd-byte carry across reads, odd final byte error, `Close` cancels the request/unblocks `Recv`, ctx cancel returns the context error, status mapping, WAV single-chunk fallback, `speed` precedence/validation, one-shot and WAV-fallback short timeouts, streaming PCM idle timeout and its reset on chunks, timeout configuration/zero-disable, client cloning; `audio.PlaybackConverter` streaming matches `ToPlayback`, upmix, append, validation, reused-dst allocation-free path; `voice/app` writes before EOF, empty/invalid streams, sample-rate changes, barge-in cancels the clip stream, multi-phrase reuse of the playback stream ([testing.md](../standards/testing.md)).

See [ADR-0008](0008-voice-playback-and-event-spool.md), [ADR-0010](0010-decision-model-arbiter.md), [ports.md](../architecture/ports.md), [engines.md](../architecture/engines.md), [audio-pipeline.md](../architecture/audio-pipeline.md), [product-decisions.md](../product-decisions.md).
