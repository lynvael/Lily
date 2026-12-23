# Voice Pipeline

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

MVP cycle: microphone capture → resampling to 16 kHz mono → Silero VAD (ONNX) → speech segment → STT → LLM (via `conversation/app`) → TTS → playback. The cycle is half-duplex: capture is paused during playback. Barge-in (interrupting a reply by voice) and wake-word are target future features; their requirements are described below and are not implemented in the MVP. Ports — in [ports.md](ports.md), states — in [domain-model.md](domain-model.md).

Voice UX (MVP): microphone on/off button (the only activation point; `voice/app.Service.Start`/`Stop` → `VoiceSession.Start`/`Stop`), playback volume control (`PlaybackStream.SetVolume`), session state indicator from Go. Reference — OpenAI app voice mode (one microphone button, honest state indicator, volume settings). UI details — [frontend.md](../standards/frontend.md).

## Schematic

```
AudioInput.OpenCapture (native rate, e.g. 48 kHz)
        │  AudioFrame (float32)
        ▼
 internal/audio: downmix→mono, resample→16 kHz, slicing into 512-sample frames (32 ms)
        │  frame [512]float32
        ▼
 VAD adapter (Silero ONNX): ProcessFrame → speechProb
        │
        ▼
 Segmenter (rules): pre-roll 30 ms, speech start/end, max duration
        │  SpeechSegment (16 kHz mono)
        ▼
 Turn worker (sequential, one per VoiceSession)
   ├─ Transcriber.Transcribe ──► Transcript
   ├─ conversation/app.SendMessage ──► ReplyStream (deltas)
   ├─ SentenceSplitter ──► phrases
   ├─ Synthesizer.Synthesize ──► AudioClip   (openai / omnivoice: POST /v1/audio/speech)
   └─ AudioOutput (PlaybackStream.Write / SetVolume / Drain)
```

## Silero VAD via ONNX Runtime

The source of the model contract is `OnnxWrapper` in the Silero VAD repository: [`src/silero_vad/utils_vad.py`](https://github.com/snakers4/silero-vad/blob/master/src/silero_vad/utils_vad.py) (verified 2026-12-23, tag v6.3). Model: [`src/silero_vad/data/silero_vad.onnx`](https://github.com/snakers4/silero-vad/blob/v6.3/src/silero_vad/data/silero_vad.onnx), ~2.2 MB (2,204,103 bytes on master), MIT license. Fix the checksum when adding the file to `assets/models/`.

**Model inputs/outputs (batch = 1, 16 kHz):**

| Name | Shape | Type | Meaning |
|---|---|---|---|
| `input` | `[1, 576]` | float32 | 64 context samples (tail of the previous frame) + 512 new samples. The adapter itself stores the 64-sample context, like `OnnxWrapper` |
| `state` | `[2, 1, 128]` | float32 | Recurrent state (LSTM), zeros at session start; the adapter stores and updates it |
| `sr` | `[]` (scalar) | int64 | Sample rate, always `16000` |
| `output` (output) | `[1, 1]` | float32 | Speech probability in the frame |
| `stateN` (output) | `[2, 1, 128]` | float32 | New state for the next frame |

The input names `input`/`state`/`sr` are confirmed by the `OnnxWrapper` code; the output names (`output`/`stateN`) remain **to be verified** — check against the ONNX file metadata during integration.

Details the adapter must replicate:
- A frame is exactly **512 samples** at 16 kHz (32 ms); the model does not accept any other number of samples. The adapter checks `len(frame) == 512` and returns an error otherwise.
- Context: the first 64 input samples are the last 64 samples of the previous input (including the context); on the first frame they are zeros. Equivalent: `input = concat(prevInput[512:], frame)`.
- `state` is initialized to zeros and updated from `stateN`; `Reset()` zeroes the state and context.
- The pipeline is fixed at 16 kHz; `silero_vad.onnx` from v6.3 also supports 8 kHz (frame 256), but 8 kHz is not used. The separate `silero_vad_16k_op15.onnx` file is not used.

**Adapter implementation** (`adapters/vad/sileroonnx`):
- `github.com/yalue/onnxruntime_go` v1.38.0 + ONNX Runtime **1.31.x** shared library ([libraries.md](../standards/libraries.md)). `ort.SetSharedLibraryPath` and `ort.InitializeEnvironment` are called once in the composition root/server mode with cgo, not in `init()`; the library path comes from config/environment or sits next to the binary (`onnxruntime.dll` on Windows).
- One `ort.AdvancedSession` per `VoiceSession`; the `input`, `state`, `sr`, `output`, `stateN` tensors are allocated once and reused. `ProcessFrame` calls are serialized by a mutex (the tensors are not thread-safe), `intra/inter_op_num_threads = 1` — as in the Silero reference; 32 ms of audio is processed substantially faster than real time.
- `ProcessFrame` checks `ctx.Err()` before the call; `Close()` idempotently destroys the session and tensors. `FrameSize()` returns 512.
- The package is built only with cgo; registration in bootstrap is isolated by the `cgo` build tag so that a server build without cgo does not pull in ONNX Runtime.

## Capture, resampling, framing

- `AudioInput.OpenCapture` opens the device via malgo at the native rate (usually 44.1/48 kHz, 1–2 channels). We do not rely on requesting 16 kHz from the OS: the adapter reports the actual `SampleRate`/`Channels` in `CaptureStream.Info()`.
- `internal/audio` (pure Go, no cgo) does: downmix to mono (average of channels), resampling to 16 kHz, buffer accumulation and slicing into 512-sample frames. The resampler is linear interpolation with preliminary averaging/decimation when downsampling (the 48→16 ratio is a multiple of 3); this is a deliberate trade-off for speech. **The resampler's speed and quality need verification** with tests on tonal fixtures (frequency, aliases, latency); an upgrade to windowed-sinc is possible inside the package without changing ports.
- Capture writes frames to a buffered channel (e.g. capacity 8); on overflow, frames are **dropped** and a loss counter is incremented — better to lose 32 ms than to accumulate latency. VAD processing is cheap and must not fall behind.

## Speech segmentation

Segmenter rules (not in the engine) follow the logic of Silero `VADIterator`/`get_speech_timestamps` with the defaults:
- `threshold = 0.5` — speech start probability; `negThreshold = 0.35` (`max(threshold-0.15, 0.01)`) — exit threshold.
- `minSpeechDuration = 250 ms`, `minSilenceDuration = 100 ms`, `speechPad = 30 ms` (pre-roll and tail).
- `maxSegmentDuration = 30 s` (configurable; protection against endless speech) — forced segment completion while preserving the current buffer.
- The segmenter keeps a ring buffer of the last 30 ms and the accumulated segment; states: `silence → speech → trailingSilence`. The frame on which the exit threshold triggered is not lost.
- A segment shorter than `minSpeechDuration` is discarded (`SpeechDiscarded`), the session returns to `listening`.
- In `capturing`, segments are not sent until `VoiceSession` is in `listening`; in the MVP, while the turn worker is busy the segment is discarded (half-duplex: new segments during transcribing/thinking/speaking are ignored, capture is paused during speaking).

## STT and dialogue

- Before a voice turn, `voice/app` obtains the active `ProfileID`s via `voice/ports.ActiveAudioProfiles` (an adapter over `settings/app`) and builds `Transcriber`/`Synthesizer` with the corresponding factories for that `ProfileID`; a profile change in settings applies to the next turn, no profile selected → `ErrNoActiveProfile` (turn error, return to `listening`).
- Segment → `Transcriber.Transcribe(ctx, TranscribeRequest{Audio, Language, Prompt})`; empty text/error → `TranscriptionFailed`, return to `listening`.
- Text → `conversation/app.Service.SendMessage` for the session dialogue (created on the first segment via `CreateConversation`). `VoiceSession.TranscriptReady` → `thinking`.
- `ReplyStream` is read until the terminal event; deltas are accumulated and simultaneously split into phrases by `SentenceSplitter`: boundaries `.!?…` and newline; for long fragments without boundaries — by comma/space with a minimum length of ~40 characters; the first phrase is sent to TTS as soon as the terminus is accumulated. On `ReplyFailed` — session `ReplyFailed`, return to `listening`.

## TTS and playback

- `Synthesizer.Synthesize` is called **sequentially** per phrase (the adapter may not be streaming); finished `AudioClip`s are placed into a bounded playback queue (capacity 4–8 phrases). When the queue is full, TTS/reading `ReplyStream` pauses — natural backpressure, without unbounded memory.
- For `omnivoice`, the adapter calls `POST {endpoint}/v1/audio/speech` with `input` (the phrase as is — inline sound tags `[laughter]` etc. are supported), `instructions`/`language`/`response_format` from the profile (`mita`/`ru`/`wav` by default), passes `speed` and `voice`; the contract and fields — [engines.md](engines.md). The adapter returns a decoded `AudioClip` (PCM float32 mono); the sample rate is taken from the response/WAV header.
- The audio pipeline converts the `AudioClip` (mono, engine rate) to the `PlaybackStream` rate/channels (native device rate) with the same `internal/audio` package.
- `PlaybackStream.Write` blocks on buffer fill; `SetVolume` applies the volume adjustment from the UI; `Drain` — at the end of the last phrase; then `SpeakingFinished` → `listening` and capture resumes.
- The first playback starts after the first phrase is synthesized; for short replies the latency = STT + first LLM token + first TTS. TTS pipelining can start in parallel with reading the LLM (phrase queue), but playback order is strictly sequential.

## Cancellation, errors, backpressure

- On `VoiceSession` there is one `turnCtx` context with `cancel`; `Stop`/an error/closing the application cancels it. Cancellation propagates along the chain: `PlaybackStream.Close` → TTS worker → `ReplyStream.Close` → `ChatStream.Close` → HTTP requests.
- Capture is not blocked on downstream: the frame channel is small with dropping; the segment channel has capacity 1; there is one turn worker. Adapter errors do not crash the session: they are logged (without user text/secrets), translated into a UI event/state and return the session to `listening`, except for `Stop`.
- All goroutines are owned by `voice/app.Service` and finish on `Stop`/`ctx`; goroutine leaks are not allowed (verified by tests with fake ports).

## Memory and temporary audio spool

- MVP default: audio is not persisted at all; segments, `AudioClip`s and queues live in memory with bounded buffers (see backpressure above). No audio archive is kept.
- Future (optional mechanism for memory shortage): temporary spool of long segments/clips to files in the OS `Temp` folder via a separate internal interface (not visible beyond the `AudioInput`/`AudioOutput`/`Synthesizer` ports). Requirements: files are created only when explicitly enabled and when a memory threshold is exceeded; deleted immediately after use and on startup/abnormal termination (garbage collection); access rights only for the current user; content encryption on disk if possible; content is never logged and never enters history; the mechanism is covered by tests (creation, deletion, leak on cancellation/error). Disabled by default.

## Barge-in and wake-word (future, not in MVP)

**Barge-in.** Target behavior: during `speaking` capture continues; VAD detects user speech → TTS/playback and the current LLM generation are cancelled immediately, the session transitions `speaking → capturing`. This will require:
- the `speaking → capturing` transition in `VoiceSession` (method `Interrupted`);
- separation of contexts: the LLM generation context and the TTS playback context are cancelled independently; cancellation propagates along the chain `PlaybackStream.Close` → TTS worker → `ReplyStream.Close` → `ChatStream.Close`;
- echo suppression/threshold so that the assistant's voice from the speakers does not trigger VAD (in the MVP this problem does not exist, since capture is paused);
- possibly `delivery: "steer"` for OpenCode sessions (see [integrations/opencode.md](../integrations/opencode.md)).

**Wake-word.** An alternative trigger for starting a session on top of an already open `AudioInput`/VAD (local model/detector, a separate adapter); in the MVP the trigger is only the microphone button. Requires a separate decision on the engine and port; does not affect the current ports.

The VAD/ONNX decision — [ADR-0004](../decisions/0004-audio-vad-onnx.md); pipeline tests — [testing.md](../standards/testing.md); adopted voice UX decisions — [product-decisions.md](../product-decisions.md) (item 10).
