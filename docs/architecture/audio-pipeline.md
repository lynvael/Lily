# Voice Pipeline

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

MVP cycle: microphone capture → resampling to 16 kHz mono → Silero VAD (ONNX) → speech segment → STT → LLM (via `conversation/app`) → TTS → playback. Barge-in is in scope: while the microphone is on and the `bargeIn` setting is enabled, capture/VAD stay active during `speaking`; without `bargeIn` (default) frames during `speaking` are dropped — the half-duplex fallback for speakers (headphones-first, no AEC). A user phrase during `speaking` is either an immediate interruption or goes through the optional LLM arbiter (`yield`/`continue`/`retort`, [ADR-0007](../decisions/0007-barge-in-arbiter.md)). Wake-word remains a future feature. Ports — in [ports.md](ports.md), states — in [domain-model.md](domain-model.md).

Voice UX (MVP): Mic on/off (`VoiceService.EnableMic(conversationID)`/`DisableMic()` → `voice/app.Service` → `VoiceSession.EnableMic`/`DisableMic`); mic off only stops capture/transcription/sending speech to chat — it does not cancel Lily's current reply, TTS or playback and does not end the voice session. Playback volume control (`playbackVolume` setting → `VoiceService.SetVolume` → `PlaybackStream.SetVolume`), barge-in toggle (`bargeIn` setting, default off, headphones only), free-text TTS voice (`ttsVoice`), and session state indicator from Go. Reference — OpenAI app voice mode (one microphone button, honest state indicator, volume settings). UI details — [frontend.md](../standards/frontend.md), contract — [ports.md](ports.md) ("Voice service API").

## Schematic

```
AudioInput.OpenCapture (native rate, e.g. 48 kHz)
        │  AudioFrame (float32)
        ▼
 internal/audio: downmix→mono, resample→16 kHz, slicing into 512-sample frames (32 ms)
        │  frame [512]float32
        ▼
 VAD adapter (Silero ONNX, per-session from VoiceActivityDetectorFactory): ProcessFrame → speechProb
        │
        ▼
 Segmenter (rules, internal/voice/app): pre-roll 30 ms, speech start/end, max duration
        │  SpeechSegment (16 kHz mono)
        ▼
 Turn worker (sequential, one per VoiceSession)
   ├─ Transcriber.Transcribe ──► Transcript      (StartedAt = processed-frame time since mic enable)
   ├─ conversation/app.SendMessage(conversationID, Directive?) ──► ReplyStream (deltas; tool events)
   ├─ SentenceSplitter (internal/voice/app) ──► phrases
   ├─ Synthesizer.Synthesize ──► AudioClip   (openai / omnivoice: POST /v1/audio/speech)
   └─ AudioOutput (PlaybackStream.Write / SetVolume / Drain)

 Barge-in path (mic enabled + bargeIn setting):
   speaking ── VAD speech ──► capturing (Interrupted) → transcribing → [arbitrating] → yield|continue|retort
   arbiter (optional, arbiterProfileId in config.json): short LLM JSON decision, timeout/error → yield
```

## Silero VAD via ONNX Runtime

The source of the model contract is `OnnxWrapper` in the Silero VAD repository: [`src/silero_vad/utils_vad.py`](https://github.com/snakers4/silero-vad/blob/master/src/silero_vad/utils_vad.py) (verified 2026-12-23, tag v6.3). Model: [`src/silero_vad/data/silero_vad.onnx`](https://github.com/snakers4/silero-vad/blob/v6.3/src/silero_vad/data/silero_vad.onnx), MIT license, committed to `assets/models/silero_vad.onnx`: **2,204,103 bytes**, sha256 `f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31` (verified by a test and in CI). The model is also embedded into the binary and materialized to a disk cache file for ONNX Runtime when `LILY_VAD_MODEL_PATH` is not set and the repository file is absent; see [ADR-0005](../decisions/0005-cgo-audio-build.md).

**Model inputs/outputs (verified against the model metadata, batch = 1, 16 kHz):**

| Name | Shape | Type | Meaning |
|---|---|---|---|
| `input` | `[1, 576]` | float32 | 64 context samples (tail of the previous frame) + 512 new samples. The adapter itself stores the 64-sample context, like `OnnxWrapper` |
| `state` | `[2, 1, 128]` | float32 | Recurrent state (LSTM), zeros at session start; the adapter stores and updates it |
| `sr` | `[]` (scalar) | int64 | Sample rate, always `16000` |
| `output` (output) | `[1, 1]` | float32 | Speech probability in the frame |
| `stateN` (output) | `[2, 1, 128]` | float32 | New state for the next frame |

The input names `input`/`state`/`sr` and the output names `output`/`stateN` are confirmed against the model metadata.

Details the adapter must replicate:
- A frame is exactly **512 samples** at 16 kHz (32 ms); the model does not accept any other number of samples. The adapter checks `len(frame) == 512` and returns an error otherwise.
- Context: the first 64 input samples are the last 64 samples of the previous input (including the context); on the first frame they are zeros. Equivalent: `input = concat(prevInput[512:], frame)`.
- `state` is initialized to zeros and updated from `stateN`; `Reset()` zeroes the state and context.
- The pipeline is fixed at 16 kHz; `silero_vad.onnx` from v6.3 also supports 8 kHz (frame 256), but 8 kHz is not used. The separate `silero_vad_16k_op15.onnx` file is not used.

**Adapter implementation** (`adapters/vad/sileroonnx`):
- `github.com/yalue/onnxruntime_go` v1.38.0 + ONNX Runtime **1.31.1** shared library (not 1.32: its `ORT_API_VERSION` 32 is incompatible with `onnxruntime_go` v1.38.0; [libraries.md](../standards/libraries.md)). `onnxruntime.dll` is not committed; Windows package — `onnxruntime-win-x64-1.31.1.zip`, fetched by `wails3 task fetch:onnxruntime` (`scripts/fetch-onnxruntime.ps1`) into `third_party/onnxruntime/win-x64/onnxruntime.dll` (gitignored). `LILY_ONNXRUNTIME_PATH` is the path to the `onnxruntime.dll` **file** (default: `onnxruntime.dll` next to the binary). `ort.SetSharedLibraryPath` and `ort.InitializeEnvironment` are called once in the composition root (`internal/bootstrap`) with cgo, not in `init()`; `ort.DestroyEnvironment` runs on shutdown.
- **Per-session VAD**: `voice/ports.VoiceActivityDetectorFactory` (`New(ctx) (VoiceActivityDetector, error)`) is implemented by this adapter; every `VoiceSession` receives a fresh detector with its own `ort.AdvancedSession`, its own `input`/`state`/`sr`/`output`/`stateN` tensors (allocated once and reused) and its own context/state. There is no shared singleton detector and no global lock: sessions are independent; `Reset`/`Close` of one session does not affect another. Within one detector, `ProcessFrame` calls are serialized by a mutex (the tensors are not thread-safe); `intra/inter_op_num_threads = 1` as in the Silero reference; 32 ms of audio is processed substantially faster than real time.
- Model resolution: `LILY_VAD_MODEL_PATH` if set, otherwise `assets/models/silero_vad.onnx` if present, otherwise the embedded copy is written to a disk cache file; size/sha256 are checked against the pinned values before loading the session. Missing or mismatched model → error from `New(ctx)`.
- `ProcessFrame` checks `ctx.Err()` before the call; `Close()` idempotently destroys the session and tensors. `FrameSize()` returns 512.
- The package is built only with cgo (`//go:build cgo`); registration in bootstrap is isolated by the `cgo` build tag so that a server/no-cgo build does not pull in ONNX Runtime (`VoiceStatus.available=false`, `VoiceService.EnableMic` returns an error). Decision — [ADR-0005](../decisions/0005-cgo-audio-build.md).

## Capture, resampling, framing

- `AudioInput.OpenCapture` opens the device via malgo at the native rate (usually 44.1/48 kHz, 1–2 channels). The device is opened in **shared mode** (malgo/miniaudio WASAPI); exclusive mode is never requested, so other applications can keep using the microphone. We do not rely on requesting 16 kHz from the OS: the adapter reports the actual `SampleRate`/`Channels` in `CaptureStream.Info()`.
- **Microphone and capture stream**: `EnableMic(conversationID)` opens the capture stream; `DisableMic()` closes it. While the mic is enabled the stream stays open across turns (it is not reopened per turn) and the device stays in shared mode. Mic off means capture is closed and no speech is transcribed/sent; it never cancels the current LLM reply, TTS or playback.
- **Frame gating / barge-in**: the frame consumer in `voice/app` processes frames in `listening`/`capturing`, and in `speaking` only when the `bargeIn` setting is enabled (barge-in, headphones-first); otherwise frames are dropped. With `bargeIn=false` (default) `speaking` is the half-duplex fallback for speakers without AEC. VAD and segmenter are `Reset` when returning to `listening` and when toggling `bargeIn`; a change of `bargeIn` applies to the next frame. Because the device is in shared mode, the open stream keeps the microphone busy at the OS level without locking other applications out.
- `internal/audio` (pure Go, no cgo) does: downmix to mono (average of channels), resampling to 16 kHz, buffer accumulation and slicing into 512-sample frames. The resampler uses a **box low-pass** (preliminary averaging of `ceil(inRate/outRate)` input samples when downsampling) followed by **linear interpolation**; upsampling is linear interpolation only. The 48→16 kHz ratio is an exact 3-sample group average. Measured placement in the tonal fixture tests: 48→16 kHz — alias attenuation **5.87 dB** for 10 kHz→6 kHz (1 kHz passband amplitude 0.994); 44.1→16 kHz — **10.16 dB** (passband 0.978); 32→16 kHz — **5.06 dB**. Latency is at most one intermediate sample (≤3 input samples; flush tail ≤2 output samples). Streaming in chunks matches a single-pass conversion bit-exactly; output size may differ from the ideal `n*outRate/inRate` by 1–2 samples due to floating-point phase rounding/`Flush`. This is an accepted, deliberate compromise for speech (windowed-sinc remains a possible future improvement inside the package without changing ports). Tests — [resampler_test.go](../../internal/audio/resampler_test.go), [wav_test.go](../../internal/audio/wav_test.go).
- Supported sample-rate range: **8000..384000 Hz** (`MinSampleRate`/`MaxSampleRate`). In WAV decoding, `rate == 0` → `ErrInvalidWAV`, a rate outside the range is a well-formed but unsupported WAV → `ErrUnsupportedWAV`; the resampler and WAV encoder reject an invalid/out-of-range rate with `ErrInvalidSampleRate`.
- Capture writes frames to a buffered channel (e.g. capacity 8); on overflow, frames are **dropped** and a loss counter is incremented — better to lose 32 ms than to accumulate latency. VAD processing is cheap and must not fall behind.
- The segment time base: `StartedAt` of a `SpeechSegment` is the time offset of the processed frames from `EnableMic()` (monotonic timeline of accepted frames, not wall-clock of the UI).

## Speech segmentation

Segmenter rules (not in the engine) follow the logic of Silero `VADIterator`/`get_speech_timestamps` with the defaults:
- `threshold = 0.5` — speech start probability; `negThreshold = 0.35` (`max(threshold-0.15, 0.01)`) — exit threshold.
- `minSpeechDuration = 250 ms`, `minSilenceDuration = 100 ms`, `speechPad = 30 ms` (pre-roll and tail).
- `maxSegmentDuration = 30 s` (configurable; protection against endless speech) — forced segment completion while preserving the current buffer.
- The segmenter keeps a ring buffer of the last 30 ms and the accumulated segment; states: `silence → speech → trailingSilence`. The frame on which the exit threshold triggered is not lost.
- A segment shorter than `minSpeechDuration` is discarded (`SpeechDiscarded`), the session returns to `listening`.
- In `capturing`, segments are not sent until the turn worker is free; while the turn worker is busy, frames are dropped outside `listening`/`capturing`/`speaking` (with barge-in the separate `speaking → capturing` path handles a user phrase; see "Barge-in and arbiter"). The capture stream itself stays open while mic is enabled.
- The segmenter and `SentenceSplitter` live in `internal/voice/app` (pure Go, table-tested without cgo); `SpeechSegment.StartedAt` is the offset of the processed frames from `EnableMic()`.

## STT and dialogue

- `voice/app` calls `conversation/app` directly (as allowed by [contexts.md](contexts.md), rule 4) and does not import `conversation/domain`.
- `voice/app.Service.EnableMic(ctx, conversationID)` receives the ID of the currently open conversation from the UI (non-empty, existing; empty/unknown → error). New conversations are created by the model's `create_conversation` app tool ([ADR-0006](../decisions/0006-app-tools.md)) or manually by the UI "New conversation" action — not implicitly by the first speech segment. Calling `EnableMic` while the mic is already enabled: the same `conversationID` is an idempotent no-op; a different `conversationID` switches the session target to the new conversation — the in-flight reply stays in the origin conversation and is not cancelled, the pending utterance queue is cleared, VAD/segmenter are `Reset`, and `voice.state` is emitted with the new `conversationId`; subsequent turns use the new conversation. `DisableMic` while the mic is already off is a no-op. Voice turns (the user transcript and the assistant reply) are ordinary messages in the current target conversation — the UI stays on the chat screen and receives the usual `reply.*` events for the streamed reply. The user transcript is emitted to the UI as `voice.transcript {conversationId, text}`; `voice.state {state, sessionId, conversationId, micEnabled, error?}` carries the conversation and mic flag.
- When the model calls `create_conversation` during any chat (text or voice), `conversation/app` streams `ReplyConversationCreated`; the UI maps it to `conversation.created {conversationId, title}` and selects/refreshes the new conversation. `voice/app` consumes the same stream event: it switches the session target to the new `conversationId` and emits `voice.state` with it; the current reply finishes in the origin conversation and subsequent turns use the new conversation.
- Before a voice turn, `voice/app` obtains the active `ProfileID`s via `voice/ports.ActiveAudioProfiles` (an adapter over `settings/app`) and builds `Transcriber`/`Synthesizer` with the corresponding factories for that `ProfileID`; a profile change in settings applies to the next turn, no profile selected → `ErrNoActiveProfile` (turn error, return to `listening`/`idle`). The `bargeIn` setting is read through `voice/ports.AudioPreferences` (adapter over `settings/app`).
- Segment → `Transcriber.Transcribe(ctx, TranscribeRequest{Audio, Language, Prompt})`; empty text/error → `TranscriptionFailed`, return to `listening` (or `idle` if mic off; a barge-in capture returns to `speaking` and keeps the current reply/playback). For `openai` STT, `Profile.Model` is required, `params.language` is forwarded only if non-empty, `response_format=json`, and `Transcript.Language=""`.
- Text → `conversation/app.Service.SendMessage` for the conversation selected by the current `conversationId` (a normal turn) or with `Directive` for a queued `continue`/`retort` turn. `VoiceSession.TranscriptReady` → `thinking` (or `arbitrating` for a barge-in capture with arbiter).
- `ReplyStream` is read until the terminal event; deltas are accumulated and simultaneously split into phrases by `SentenceSplitter`: boundaries `.!?…` and newline; for long fragments without boundaries — by comma/space with a minimum length of ~40 characters; the first phrase is sent to TTS as soon as the terminus is accumulated. On `ReplyFailed` — session `ReplyFailed`, return to `listening` (or `idle` if mic off). An empty LLM reply (no phrases to voice) is also `ReplyFailed` from `thinking` (never `SpeakingStarted`).

## TTS and playback

- `Synthesizer.Synthesize` is called **sequentially** per phrase (the adapter may not be streaming); finished `AudioClip`s are placed into a bounded playback queue (capacity 4–8 phrases). When the queue is full, TTS/reading `ReplyStream` pauses — natural backpressure, without unbounded memory.
- `ttsVoice` mapping: before building a `SynthesizeRequest`, `voice/app` reads `AudioPreferences.TTSVoice(ctx)`; a non-empty value is mapped to `SynthesizeRequest.Voice`, an empty value leaves `Voice` empty so the adapter uses the profile/engine default. The preference is read per turn/first phrase so a settings change applies to the next turn.
- `openai` TTS: `Profile.Model` is required; `response_format: "wav"`; `voice` = request `Voice` → `params.voice` → default `alloy`; `params.instructions` is forwarded if set; `speed` is forwarded if > 0 and must be within `[0.25, 4.0]` (otherwise `ErrInvalidRequest`).
- For `omnivoice`, the adapter calls `POST {endpoint}/v1/audio/speech` (the profile `endpoint` is the base URL **without** `/v1`) with `input` (the phrase as is — inline sound tags `[laughter]` etc. are supported), `instructions`/`language`/`response_format` from the profile (`mita`/`ru`/`wav` by default), passes `speed` and free-text `voice` (default from profile / `mita`); the contract and fields — [engines.md](engines.md). Only `wav` is supported in the first slice: `pcm` is not supported (sample rate not verified) — requesting/configuring it → `ErrUnsupportedCapability`. The adapter returns a decoded `AudioClip` (PCM float32 mono); the sample rate is taken from the WAV header.
- The audio pipeline converts the `AudioClip` (mono, engine rate) to the `PlaybackStream` rate/channels (native device rate) with the same `internal/audio` package.
- `PlaybackStream.Write` blocks on buffer fill; playback volume initialization: at startup bootstrap reads `Settings.PlaybackVolume` from `settings/app` and sets the initial volume of `voice/app.Service` (`VoiceStatus.Volume`; the same value is exposed by `AudioPreferences.PlaybackVolume`); `SetVolume` updates the live authoritative volume and applies it to the open `PlaybackStream`; enabling the mic/opening a playback stream applies the current in-memory volume (a stale debounced settings value must not overwrite live `SetVolume`); later UI changes apply immediately and are persisted through the 300 ms debounced settings save. `Drain` — at the end of the last phrase; then `SpeakingFinished` → `listening` if `micEnabled` else `idle`, and frame processing resumes (or the pending queued utterance starts via `StartPendingTurn`). On a TTS/synthesis error during `speaking` — `SpeakingFailed` → `listening`/`idle` (error reported to the UI). A retort from the arbiter uses the same TTS/playback path as a short assistant message before the queued user phrase is processed; it is recorded via `conversation/app.RecordAssistantMessage` (domain `AppendAssistantMessage`) after the previous generation is cancelled and drained.
- The first playback starts after the first phrase is synthesized; for short replies the latency = STT + first LLM token + first TTS. TTS pipelining can start in parallel with reading the LLM (phrase queue), but playback order is strictly sequential.

## Barge-in and arbiter

Scope: **in the MVP**, headphones-first. AEC is not implemented; for speakers the `bargeIn` setting (default `false`) keeps the half-duplex fallback (frames during `speaking` are dropped). With `bargeIn=true` and mic enabled, capture/VAD stay active during `speaking`; the capture device remains in shared mode. Toggling `bargeIn` while mic is on resets VAD/segmenter.

Flow:

1. During `speaking`, VAD detects user speech → `VoiceSession.Interrupted(now)` (`speaking → capturing`, event `BargeInDetected`, marker `interrupting=true`). Playback/TTS keep running until a decision.
2. Speech ends → `capturing → transcribing`; STT produces the user phrase. `DisableMic` during `capturing`/`transcribing`/`arbitrating` cancels the barge-in capture/arbitration, returns to `speaking` (Lily continues) and clears the pending queue. If the barge-in speech is discarded as too short (`SpeechDiscarded`) or STT fails (`TranscriptionFailed`) while `interrupting=true`, the session also clears `interrupting` and returns to `speaking` without cancelling the current reply/playback.
3. **No arbiter** (no `arbiterProfileId` configured) or arbiter error/timeout/invalid JSON: immediate `yield` — `TranscriptReady` transitions `transcribing → thinking`, clears `interrupting`, cancels playback/TTS and the current LLM generation, drains the old `ReplyStream` to its terminal event/`io.EOF` (settlement; see "Cancellation, errors, backpressure"), and processes the user phrase as the next message in the conversation.
4. **Arbiter enabled** (`arbiterProfileId` in `config.json` → an `engines.llm` profile; `adapters/arbiter/llm` implements `voice/ports.InterruptionArbiter`): `TranscriptReady` transitions `transcribing → arbitrating`. The arbiter is a short non-streaming LLM request (existing `ChatModel.Stream`, chunks collected; low token budget/temperature; dedicated built-in system prompt; default timeout ~1.5 s) with recent conversation context, what Lily is currently generating/saying (partial/full reply) and the recognized user phrase. It returns strict JSON `{decision: yield|continue|retort, emotion, style, retort?}`; an invalid decision, transport/provider error, timeout or `retort` without text is treated as `yield`.
   - `yield`: `InterruptionDecided(yield)` → `thinking`; cancel playback/TTS and the current LLM generation; cancel and **drain** the old `ReplyStream` to its terminal event/`io.EOF` before calling `SendMessage` for the user phrase so the per-conversation lock is released; then process the user phrase as the next message.
   - `continue`: `InterruptionDecided(continue)` → `speaking`; keep generation and playback (Lily finishes the current reply); the user phrase is **not lost** — it is queued in `voice/app` with the arbiter's `emotion`/`style` directive. After playback finishes (`SpeakingFinished` → `listening` if mic on), `StartPendingTurn` (`listening → thinking`) sends the queued text via `conversation/app.SendMessage` with `SendMessageCommand.Directive` (transient system-prompt directive, not persisted in `Conversation`). If mic is disabled before that, the queue is cleared.
   - `retort`: `InterruptionDecided(retort)` → `speaking`; cancel playback/TTS and the current LLM generation; cancel and **drain** the old `ReplyStream` to its terminal event/`io.EOF`; record the short in-character retort via `conversation/app.RecordAssistantMessage` (assistant message in the current conversation, no user message; respects ≤1 active generation), synthesize/play it (`retort` text, `emotion`/`style` as its tone), then process the queued user phrase as the next turn.
5. `voice.state` includes `arbitrating`; `voice.interruption {sessionId, conversationId, decision, transcript, emotion?, style?, retort?}` is emitted when the decision is made; arbiter errors are logged (no user text/secrets) and fall back to `yield`.

## Cancellation, errors, backpressure

- Two independent cancel scopes per active turn: `genCtx` (LLM generation: `ReplyStream.Close`/`CancelGeneration` → `ChatStream.Close` → HTTP requests) and `playbackCtx` (TTS worker + phrase queue + `PlaybackStream.Close`). Cancelling playback/TTS does not have to kill generation; the barge-in decision table is: `continue` cancels neither; `yield` cancels both; `retort` cancels both then plays the retort; arbiter failure/timeout behaves as `yield`. `DisableMic` cancels neither; hard `Stop`/app shutdown/`ctx` cancels both.
- `ReplyStream.Close()` only requests cancellation: the generation goroutine still emits the terminal `ReplyCancelled`/`ReplyFailed` event and holds the per-conversation lock until `runGeneration` exits. After `Close()`/`CancelGeneration`, `voice/app` must drain `Recv()` to the terminal event/`io.EOF` and wait for the old stream to settle before calling `SendMessage` or `RecordAssistantMessage` for the next turn in the same conversation (otherwise the next call blocks on the conversation lock).
- Capture is not blocked on downstream: the frame channel is small with dropping; the segment channel has capacity 1; there is one turn worker. Adapter errors do not crash the session: they are logged (without user text/secrets), translated into a UI event/state and return the session to `listening` (or `idle` if mic is off), except for `Stop`. Transition mapping: STT failure → `TranscriptionFailed`; empty LLM reply / `ReplyFailed` → `ReplyFailed` from `thinking`; TTS/synthesis failure during playback → `SpeakingFailed` from `speaking`; arbiter failure → `yield`.
- All goroutines are owned by `voice/app.Service` and finish on `Stop`/`ctx`; goroutine leaks are not allowed (verified by tests with fake ports).

## Memory and temporary audio spool

- MVP default: audio is not persisted at all; segments, `AudioClip`s and queues live in memory with bounded buffers (see backpressure above). No audio archive is kept.
- Future (optional mechanism for memory shortage): temporary spool of long segments/clips to files in the OS `Temp` folder via a separate internal interface (not visible beyond the `AudioInput`/`AudioOutput`/`Synthesizer` ports). Requirements: files are created only when explicitly enabled and when a memory threshold is exceeded; deleted immediately after use and on startup/abnormal termination (garbage collection); access rights only for the current user; content encryption on disk if possible; content is never logged and never enters history; the mechanism is covered by tests (creation, deletion, leak on cancellation/error). Disabled by default.

## Wake-word (future, not in MVP)

**Wake-word.** An alternative trigger for opening the microphone on top of an already open `AudioInput`/VAD (local model/detector, a separate adapter); in the MVP the trigger is only the microphone button. Requires a separate decision on the engine and port; does not affect the current ports. Echo cancellation (AEC) for speaker-safe barge-in is also future; the MVP is headphones-first with the half-duplex `bargeIn=false` fallback ([ADR-0007](../decisions/0007-barge-in-arbiter.md)).

The VAD/ONNX decision — [ADR-0004](../decisions/0004-audio-vad-onnx.md); cgo boundary, per-session ORT, provisioning and CI — [ADR-0005](../decisions/0005-cgo-audio-build.md); app tools — [ADR-0006](../decisions/0006-app-tools.md); barge-in/arbiter — [ADR-0007](../decisions/0007-barge-in-arbiter.md); pipeline tests — [testing.md](../standards/testing.md); adopted voice UX decisions — [product-decisions.md](../product-decisions.md) (items 10, 11, 12, 13).
