# Voice pipeline

Status: Current
Scope: the voice lifecycle from capture to playback — capture, resampling and framing, Silero VAD,
segmentation, STT and dialogue, phrase splitting, TTS and playback, cancellation, backpressure,
failure recovery, the audio-spool note and voice diagnostics. Interfaces, buffer ownership, the
service API and the event spool are in [voice-contracts.md](voice-contracts.md); echo cancellation
and its gate are in [echo-cancellation.md](echo-cancellation.md); interruption arbitration is in
[barge-in.md](barge-in.md); logging pipeline and privacy are in [journal.md](journal.md); UX is in
[design/voice.md](../design/voice.md). Single-dialogue text/voice sharing:
[ADR-0028](../decisions/0028-one-lily-one-history.md).

## Lifecycle overview

Capture → AEC (cgo builds register `EchoCancellerFactory`; 48 kHz mono capture, reference tap from
playback, [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)) → 16 kHz resample → Silero VAD
(ONNX) → segment → STT → LLM via `voice/ports.Dialogue` (bootstrap adapter routes
`SendMessages` through the shared `turnCoordinator` and Lily's shared turn entry, which composes
the turn prompt and calls `conversation/app`) → shared reply stream → phrase split → TTS (one-shot
`Synthesize`, or `SynthesizeStream` with `StreamingSynthesizer`; `omnivoice` streams PCM by
default, [ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md)) → playback (format from
`PlaybackStream.Info()`; streamed chunks via `audio.PlaybackConverter`).

When `lilyVoiceEnabled` is on, TTS/playback speaks both text-originated and STT-originated replies
regardless of microphone state; off/unreadable is fail-closed (no TTS provider, playback or TTS
usage). Capture and playback availability are independent: when VAD/capture initialization fails,
`available=false` disables microphone/device controls, while text-reply TTS/playback can still run
when synthesizers and audio output are wired.

With the mic on and `bargeIn` enabled (default on for fresh and legacy-missing settings; an explicit
saved `false` is honored), capture/VAD stay active during `speaking` and the progressive
Sparse→Speex hybrid AEC removes Lily's voice; `bargeIn=false` drops `speaking` frames (half-duplex).
A phrase during `speaking` interrupts immediately or passes Lily's optional
decision-model interruption policy (`yield`/`continue`/`retort`;
[ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
[ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
[ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md),
[ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md)) —
[barge-in.md](barge-in.md). Wake-word is future. Ports:
[voice-contracts.md](voice-contracts.md), [ports.md](ports.md).

```text
OpenCapture (AEC: {48000, 1, DeviceID}; bypass: zero rates + DeviceID → 16 kHz mono; shared mode)
  → downmix→mono → [bypass: 16 kHz → 512-sample frames | AEC: 48 kHz → 480-sample frames →
    ReferenceReader → EchoCanceller.Process → 16 kHz → 512-sample frames]
  → VAD (Silero ONNX, per-session) → Segmenter → SpeechSegment (capture publisher emits pre-AEC
    voice.micLevel automatically)
  → command loop → Transcriber → Dialogue.SendMessages (shared turn coordinator)
  → reply events → SentenceSplitter → Synthesize / SynthesizeStream → AudioOutput.OpenPlayback
  → presentation events → internal/ui → Wails:
    reply.started/delta/reasoning/tool/activity/done/failed/cancelled (once, from shared reader),
    voice.state (incl. playbackMessageId), voice.transcript, voice.interruption
    (voice.state/transcript/interruption are the only spoolable voice events)
Barge-in: speaking → VAD → capturing → transcribing → [arbitrating] → yield|continue|retort
Stop playback / Lily's voice off: detach speech, keep generation → thinking → ReplyFinished
Accepted new typed turn while residual speech remains: retire previous speech, then new starts
```

## Silero VAD via ONNX Runtime

Contract source: `OnnxWrapper` in
[`src/silero_vad/utils_vad.py`](https://github.com/snakers4/silero-vad/blob/master/src/silero_vad/utils_vad.py)
(verified 2026-12-23, tag v6.3). Model
[`silero_vad.onnx`](https://github.com/snakers4/silero-vad/blob/v6.3/src/silero_vad/data/silero_vad.onnx):
MIT, committed `assets/models/silero_vad.onnx`, **2,204,103
bytes**, sha256 `f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31` (test/CI
verified), also embedded (`lily.VADModel`) and materialized to a disk cache when
`LILY_VAD_MODEL_PATH` is unset and the repo file is absent
([ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md)). Verified model IO (batch 1, 16 kHz): inputs
`input [1,576]` (64-sample context + 512 new samples), `state [2,1,128]` LSTM state (zeros at
start, updated from `stateN`), `sr` scalar int64 `16000`; outputs `output [1,1]` speech
probability, `stateN [2,1,128]`.

`adapters/vad/sileroonnx`:

- Frames are exactly **512 samples** at 16 kHz (32 ms), any other length errors; fixed 16 kHz (the
  model's 8 kHz/256 mode and `silero_vad_16k_op15.onnx` are unused). Context is the tail of the
  previous input's last 64 samples, zeros on frame one: `input = concat(prevInput[512:], frame)`;
  `Reset()` zeroes state and context.
- **Per-session detector**: `VoiceActivityDetectorFactory.New(ctx)` gives every `VoiceSession`
  its own `ort.AdvancedSession`, reused `input`/`state`/`sr`/`output`/`stateN` tensors and state —
  no singleton or global lock; `ProcessFrame` serialized by a per-detector mutex;
  `intra/inter_op_num_threads = 1`; faster than real time.
- Resolution: `WithModelPath` → `LILY_VAD_MODEL_PATH` (process env) → `assets/models/silero_vad.onnx`
  walking up from working/exe dirs (≤8 levels) → embedded copy to
  `os.UserCacheDir()/Lily/silero_vad.onnx` (temp + rename, reused when valid); size/sha256 checked
  before load and after materialize; missing/mismatch → `New` error.
- `ProcessFrame` checks `ctx.Err()` first; `Close()` idempotent. `cgo`-only; `!cgo` registers no
  factory (`available=false`, tests only). ORT library init runs once in the composition root and
  is destroyed only after a successful voice `Stop`; version `1.31.1` + `onnxruntime_go` v1.38.0
  and provisioning in [libraries.md](../standards/libraries.md). Port:
  [voice-contracts.md](voice-contracts.md#voice-activity-detection).

## Capture, resampling and framing

- **Open**: `OpenCapture` gets `{DeviceID}` (zero rates) without AEC, or `{SampleRate: 48000,
  Channels: 1, DeviceID}` with `Dependencies.Echo != nil`. `audioInputDevice` is read in
  `openCapture` once per mic open (read error warns, default). `malgo` resolves zero to **16 kHz
  mono** and opens in **shared mode** (malgo/miniaudio WASAPI; exclusive never requested, other
  apps can use the mic). `CaptureStream.Info()` is authoritative (convert from it, not the
  request). Open failure propagates — **no fallback** to another mic (invalid ID →
  `ErrInvalidDevice`; explicit-device init failure → `ErrDeviceUnavailable`).
- **Read error**: read loop fails (warning `voice: capture read failed`) → `disableMic(
  "microphone is unavailable: <cause>")`: mic off, pending barge-in cancelled,
  `settleSpeakingAfterBargeIn`, final `voice.state` carries the error; a tap monitor reopens its
  own stream unless the microphone capability is off/unreadable. Capture errors never become
  `voice.micLevel` errors.
- **Lifetime**: mic-on intent opens capture, mic-off intent closes it; stays open across turns,
  shared mode. Mic off closes capture (no transcription/sending) and never cancels the reply,
  TTS or playback. A microphone-on intent while `microphoneEnabled` is off or unreadable fails
  with `ErrMicrophoneDisabled` and reconciles capture off; re-enabling never opens capture.
  Capability revocation during a pending open fences it and closes the opened stream.
  `ApplyVoicePreferences` stops a tap monitor before disabling capture.
- **Frame gating**: frames are processed in `listening`/`capturing`, and in `speaking` only with
  `bargeIn` enabled; otherwise dropped (`bargeIn=false` half-duplex fallback). AEC runs whenever
  the mic is enabled, independent of `bargeIn` and state. VAD/segmenter `Reset` on return to
  `listening` and on `bargeIn` toggle; a change applies to the next frame. The device adapter
  does not know the state machine; `voice/app` decides. Shared mode keeps the mic busy without
  locking other apps out.
- **Conversion** (`internal/audio`, pure Go): downmix = channel average; resampler = **box
  low-pass** (average of `ceil(inRate/outRate)` samples when downsampling) then **linear
  interpolation** (upsampling linear only); 48→16 kHz is an exact 3-sample average. Measured:
  48→16 kHz alias attenuation **5.87 dB** for 10 kHz→6 kHz (passband 0.994); 44.1→16 **10.16 dB**
  (0.978); 32→16 **5.06 dB**. Latency ≤1 intermediate sample (≤3 input; flush tail ≤2 output).
  Chunked streaming matches single-pass bit-exactly; output size may differ by 1–2 samples
  (phase rounding/`Flush`). Accepted speech compromise; windowed-sinc is a possible future.
- **Rates**: **8000..384000 Hz** (`MinSampleRate`/`MaxSampleRate`). WAV: `rate == 0` →
  `ErrInvalidWAV`, out of range → `ErrUnsupportedWAV`; resampler/WAV encoder reject with
  `ErrInvalidSampleRate`.
- **Reader**: validates negotiated rate range, non-positive channels and a VAD frame size other
  than 512 at open; downmixes, resamples to 16 kHz, slices 512-sample frames; with AEC the echo
  stage precedes the resampler/framer.
- **Frames to VAD**: buffered channel, capacity 8 default (`WithCaptureBufferCapacity`); overflow
  **drops** frames and increments a loss counter (logged first and every 100th) — losing 32 ms
  beats accumulating latency.
- **Hot-path allocations**: malgo capture callback allocation-free with a preallocated pool (8
  slots, 2×20 ms device periods per slot, clamped to 16 MiB, ≥1 slot); oversized callbacks dropped
  and counted; frames recycle on the next `Read`/`Close`. Playback callback uses scratch and an
  allocation-free `sampleQueue` (buffered `spaceWake`, waiters). `voice/app` reuses `pcmBuf`;
  `PlaybackConverter` grows the caller's reused `dst`; the SpeexDSP aligner reuses
  `estimateScratch` (allocation-free calibration). Slice lifetimes:
  [voice-contracts.md](voice-contracts.md#audio-io-and-frame-ownership).
- **Time base**: `SpeechSegment.StartedAt` = processed-frame offset from `EnableMic()` (monotonic
  timeline preserved across `Reset`, not UI wall clock).

## Acoustic echo cancellation

The progressive Sparse→Speex hybrid AEC removes Lily's own playback from the microphone; always on
with the mic in cgo builds, no feature flag or off switch. Engine, progressive handoff, alignment,
reference ring, noise suppression (Speex only until handoff), limitations, the Shadow-only
echo-dominance gate (off under the hybrid; evidence unsupported/zero) and the observation-only
provisional startup evidence (diagnostics only, never gate input):
[echo-cancellation.md](echo-cancellation.md).

## Speech segmentation

Rules (in the app, not the engine) follow Silero `VADIterator`/`get_speech_timestamps`:
`threshold = 0.5` (start), `negThreshold = 0.35` (`max(threshold-0.15, 0.01)`, exit),
`minSpeechDuration = 250 ms`, `minSilenceDuration = 100 ms`, `speechPad = 30 ms` (pre-roll and
minimum tail), `maxSegmentDuration = 30 s` (configurable; forced completion preserving the
buffer). `SegmenterConfig.Validate`: `threshold` in `(0,1]`, `negThreshold > 0` and `< threshold`,
positive durations, `speechPad >= 0`, `maxSegmentDuration >= minSpeechDuration`, at least one VAD
frame (`MaxSegmentSamples >= FrameSize`, 32 ms) — else `ErrInvalidSegmenterConfig`.

- Ring buffer of the last 30 ms plus the accumulated segment; states `silence → speech →
  trailingSilence`.
- The exit-trigger frame is always included **in full**; tail = `max(SpeechPad, exitFrameSamples)`
  capped by available trailing samples and room to `maxSegmentDuration` (at least one exit frame,
  32 ms, or `SpeechPad` when larger).
- Segments shorter than `minSpeechDuration` are discarded (`SpeechDiscarded`) → `listening`.
- In `capturing`, segments wait for a free turn worker; while busy, frames are dropped outside
  `listening`/`capturing`/`speaking` (barge-in uses the `speaking → capturing` path). Capture
  stays open while mic is enabled. Segmenter and `SentenceSplitter` live in `internal/voice/app`
  (pure Go, table-tested without cgo).

## STT and dialogue

- **Isolation**: dialogue access only through `voice/ports.Dialogue` (`SendMessages(ctx, texts,
  directive)`, `CancelReply(ctx, replyID)`) and shared reader callbacks; no
  `internal/conversation/**` imports under `internal/voice/**`; bootstrap
  `internal/bootstrap/dialogue.go` and `turn_coordinator.go` are the adapters
  ([conversation-contracts.md](conversation-contracts.md#dialogue-port)).
- **Mic intents**: `SetMicIntent(ctx, sequence, enabled)` (positive sequence; `enabled=false` =
  Off, target-free; there is no conversation ID). Highest accepted sequence wins, stale intents
  return `(false, nil)`; validation and availability/capability semantics are in
  [voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery). Enabling while
  already enabled is an idempotent no-op; there is no conversation switch, target validation or
  move. A mic-on intent when `available=false` returns `ErrUnavailable`; when microphone
  capability is off/unreadable returns `ErrMicrophoneDisabled`.
- **No queue currently.** Typed and STT turns share one admission path. A voice send is attempted only when
  no reply is active; if another turn becomes active first, the conversation service rejects it
  and the voice send fails its turn without creating a message. This prohibition stays until a
  future single-dialogue queue is implemented (deferred, no timeline). An accepted typed send cancels
  pending unaccepted voice STT sends/attempts so stale speech never becomes a message; a late STT
  completion for an aborted attempt is inert (records its STT usage unattributed, emits no
  transcript/message). An accepted typed turn also retires residual speech from a previous
  terminal reply before the new turn's synthesis/playback begins.
- **Profiles**: `ActiveAudioProfiles` yields the active `ProfileID`s; factories build per turn;
  settings changes apply next turn; none selected → `ErrNoActiveProfile` (turn error →
  `listening`/`idle`). `bargeIn`, the microphone/Lily-voice capabilities, noise suppression,
  devices and the phrase limit are read via `AudioPreferences`
  ([voice-contracts.md](voice-contracts.md#active-profiles-and-audio-preferences)).
- **STT**: `Transcribe(ctx, TranscribeRequest{Audio, Language, Prompt})`; `voice/app` sends
  `Language: ""`, `Prompt: ""`. Empty/whitespace transcript is **no speech**, not failure:
  `NoSpeechDetected` → `listening` (`idle` if mic off; a barge-in capture → `speaking`, reply
  kept), no error/transcript/message/`voice.interruption`. A real STT error →
  `TranscriptionFailed`, same transitions, `voice.state` error `"transcription failed"`. Adapter
  parameters: [voice-contracts.md](voice-contracts.md#speech-ports),
  [providers.md](providers.md).
- **Dialogue**: `SendMessages(texts, directive)` (bootstrap adapter → shared coordinator → Lily
  `SendMessages` → `conversation/app.SendUserMessages` with a per-turn prompt composer) appends
  `texts` in order as separate user messages (one phrase normally; pending + current for
  `yield`/`retort`; all pending on a natural `continue` flush) and generates one streamed reply;
  `directive` is empty except `retort`, where voice passes Lily's
  `InterruptionResult.Directive`. `TranscriptReady(t, arbiterAvailable, now)` → `thinking` (or
  `arbitrating`); `arbiterAvailable` comes from Lily's `Interruption.Prepare` snapshot at speech
  onset. Voice turns are ordinary messages; reply events reach the UI once through the shared
  reader and `voice/app` for speech/state ([voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery),
  [ADR-0024](../decisions/0024-one-lily-entity.md)).
- **Phrase split**: deltas accumulate; `SentenceSplitter` splits under one limit —
  `ttsPhraseLimitRunes` (integer 20..1000, default 120; slider step 10) or static
  `WithSentenceSplitterConfig` override. The limit is read once per reply via
  `AudioPreferences.TTSPhraseLimitRunes` (2 s bounded context) when the turn's splitter is
  created; read error or non-positive warns and uses `DefaultSentenceSplitterConfig()` (120); the
  turn never fails for this. Below the limit nothing is emitted, even past sentence boundaries.
  Once buffered text reaches the limit, a phrase is emitted at the first sentence boundary
  (`.`/`!`/`?`/`…` with grouped terminators and closing quotes/brackets, or newline) whose end
  position (runes from buffer start, after closers) is at or beyond the limit; the crossing
  sentence is included whole (a phrase may slightly exceed the limit). No comma/space or hard cut
  — boundary-less text stays buffered until an eligible boundary or reply end. After emission the
  remainder restarts at length 0; `Flush` emits all remaining buffered text as one trimmed phrase;
  empty/whitespace fragments are never emitted. A reply shorter than the limit is one phrase at
  `DialogueDone` ([ADR-0018 TTS phrase limit](../decisions/0018-tts-phrase-limit.md)).
- **Failures**: `DialogueFailed` → `ReplyFailed` → `listening`/`idle`. A truly empty reply (no
  speech phrases, no speech started and no action observed) is `ReplyFailed` from `thinking`
  (never `SpeakingStarted`); a successful action-only reply is not an empty-reply failure.

## Speech eligibility and live voice activity

Speech eligibility follows the reply's observed structure and explicit conversation speech signals
(`DialogueSpeech`: `first_round` on started, `tool_boundary` on the first tool-call event,
`final` with projected final text and `AlreadyStreamed` on successful completion;
[conversation-contracts.md](conversation-contracts.md#dialogue-port),
[ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)). The phrase limit
and splitter rules above still apply to every spoken phrase.

- **First technical round**: speech-eligible text of the first technical round streams to the
  splitter and TTS as it arrives (under the phrase splitting and limit above). At the first
  tool-call boundary the splitter is flushed so buffered text is not lost, and an already open
  playback run stays open (not detached, drained or closed) while the action executes and across
  later rounds. A silent first round (no speech-eligible text) is not substituted: silence stays
  silent even if a later round produces text.
- **Later rounds**: after the first tool boundary, later-round text still streams to the UI and
  persists, but is never fed to the splitter live. Only the final text of a successfully completed
  reply is spoken, after completion is observed, through the same splitter and phrase limit once.
  Failed, cancelled or interrupted replies speak no final text; phrases already played from the
  first round remain valid.
- **First round is final**: when the first technical round has no tool boundary, its text streams
  once as it arrives and the final step does not speak it again (`AlreadyStreamed`).
- **Action-only success**: a successful reply with an action/tool result and no final text is a
  normal outcome; it produces no additional speech even when the first round was already spoken,
  and it is not an empty-reply speech failure. A truly empty reply (no speech text, no phrases and
  no action) still transitions to `ReplyFailed` "empty reply" without `SpeakingStarted`.
- **Decision input**: the interruption policy's `currentReply` carries only speech-eligible text
  exposed by the reply (the first-round speech text streamed so far plus confirmed final text
  after successful completion), never reasoning, action arguments/results or later-round
  non-spoken text. For dialogue streams without speech signals (compatibility/legacy fakes), the
  previous accumulated-delta feed and `currentReply` remain the fallback. The context budget and
  tail trimming still apply; barge-in triggers, fallback precedence, TTS failure handling,
  stop-playback and Lily-voice suppression are unchanged.
- **Live voice activity**: reasoning, tool-call snapshots and activity are delivered once through
  the shared reply reader's Wails `reply.reasoning`/`reply.tool`/`reply.activity` payloads for
  both text and STT turns; `voice/app` consumes them for speech/state but does not own a separate
  UI sink. Reply events and their reasoning/tool/activity payloads bypass the voice event buffer
  and SQLite spool, so they never enter `voice_event_spool`

## TTS and playback

- **Silent turn**: when `LilyVoiceEnabled` is off or unreadable at reply start (or synthesizers /
  audio output are unavailable), the turn is created with `speechSuppressed`: no splitter, TTS
  provider, phrase queue, playback stream or TTS usage is created, while reply events,
  persistence and empty-reply detection (from the actual reply text) still run. `StopPlayback`,
  barge-in `continue` and stale retirement detach/suppress speech without cancelling generation.
  Enabling Lily's voice never resurrects a silent in-flight turn. Microphone state is irrelevant
  to TTS: text replies speak while the mic is off, and a mic-off gesture never cancels playback.
- **Synthesis**: `Synthesize` sequentially per phrase; with a `StreamingSynthesizer`
  (`omnivoice`) the worker calls `SynthesizeStream` to `io.EOF`. Phrase queue capacity 4 default
  (`WithPhraseQueueCapacity`); a full queue pauses reply reading — natural backpressure. One
  `Synthesizer` per turn (built at the first phrase), reused, closed when the playback worker
  finishes/fails ([ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md)).
- **Streaming path**: playback opens on the first non-empty chunk with a valid rate
  (`8000..384000`) after `SpeakingStarted`; chunks written immediately (backpressure from
  `Write`), not waiting for `io.EOF`. Empty chunks skipped; invalid rate or a rate change is a
  playback error. `PlaybackConverter` (streaming resampler + upmix) converts per phrase; `Flush`
  emits the resampler tail; multiple phrases reuse the stream with a fresh converter. An empty
  stream errors (`voice: empty synthesis stream`). Barge-in, cancel and `Stop` close the clip
  stream (aborting HTTP) and the playback stream.
- **One-shot path** (`openai` TTS): playback opens after the first phrase is synthesized;
  worker synthesizes, `OpenPlayback`, validates `Info()` (rate `8000..384000`, channels `>= 1`),
  writes the clip converted by `audio.ToPlayback` (channels not 0/1 or out-of-range rate rejected
  before playback).
- **Playback request**: desired format **48 kHz / 2 channels** (`WithPlaybackFormat` overrides
  only the request) plus output `DeviceID` (one system-default retry on
  `ErrInvalidDevice`/`ErrDeviceUnavailable`, see [devices](#audio-devices-and-microphone-monitor)).
  `malgo` reads the negotiated format (`dev.SampleRate()`/`dev.PlaybackChannels()`, falling back
  to the request), validates and sizes its queue by it, reports it in `Info()`; `Write` takes
  interleaved float32 in that format
  ([ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md)).
- **Voice**: `AudioPreferences.TTSVoice(ctx)` read once per turn at synthesizer build;
  non-empty → `SynthesizeRequest.Voice`, empty → profile/engine default; requests send
  `Language: ""`, `Speed: 0`. Provider parameters:
  [voice-contracts.md](voice-contracts.md#speech-ports).
- **Retort / pending**: `retort` has no special TTS/record path (ordinary assistant message). A
  natural reply end flushes pending phrases via `StartPendingTurn` as one batch → one ordinary
  reply; the pending barge-in phrase queue (max 4; further phrases dropped with a warning) belongs
  to [barge-in.md](barge-in.md).
- **Latency**: one-shot starts after the first phrase; streaming on the first chunk. Short-reply
  latency = STT + first LLM token + first TTS (full phrase / first chunk). TTS pipelining
  overlaps LLM reading; playback order is strictly sequential.
- **Volume and queue**: initial volume from `AudioPreferences.PlaybackVolume` (unavailable stub:
  `readPlaybackVolume`) initializes `VoiceStatus.Volume`; live `SetVolume` is authoritative and
  applies to the open `PlaybackStream`; enabling the mic or opening a stream applies the
  in-memory volume (a stale debounced value must not overwrite it); later UI changes apply
  immediately and persist after the 300 ms debounce. `malgo` applies volume at read time, holds
  two seconds of the negotiated format clamped to 16 MiB; `Drain` waits for queue empty plus a
  50 ms device-period tail.
- **Completion**: after `Drain` the worker closes `PlaybackStream` and `Synthesizer` **before**
  posting done; then the loop runs `SpeakingFinished` → `listening` if `micEnabled` else `idle`,
  emits `voice.state`, resets VAD when listening, starts `StartPendingTurn` (or idle). A TTS or
  playback error during `speaking` → `SpeakingFailed` → `listening`/`idle` (error in
  `voice.state`; `reply.failed` too if the stream had not terminated). A playback failure after
  `reply.done` reports only via `voice.state`.
- **Playback identity and stop**: the assistant message id is published as `playbackMessageId` in
  `voice.state`/`VoiceStatus` after the playback worker is installed (including the pre-playback
  turn before audio starts) and cleared on every detach, including interruption.
  `StopPlayback(ctx, messageID)` and Lily-voice suppression use one detach primitive that
  cancels/closes the playback worker and stream, clears deferred phrases and closes the deferred
  ack, without cancelling generation or the mic and without emitting `reply.cancelled`.
  - State: `PlaybackStopped` moves `speaking → thinking`; `ReplyFinished` moves `thinking →
    listening` (mic on) or `idle`. Stop while `speaking` → `thinking`, then once the reply terminal
    and stream settlement are observed → `ReplyFinished`. Stop while `thinking` (before playback)
    stays `thinking` and finishes the same way; stop before playback never creates audio.
  - During barge-in the capture and pending decision are preserved; a suppressed turn that would
    return to `speaking` silently normalizes to `thinking`/finished for continue, discard,
    no-speech, transcription-failure and mic-disable paths (no false `speaking`). `yield`/`retort`
    keep their ordinary cancellation and drain. A new barge-in still requires an actual playback
    run.
  - TTS usage: already-recorded phrases stay; an in-flight synthesis cancelled by the stop is
    recorded `cancelled`; suppressed unstarted phrases record no TTS usage. Empty, mismatched,
    stale or already-stopped ids are no-ops without state events.
- **Residual speech and a new turn**: when an accepted typed turn follows a terminal reply whose
  playback is still playing/draining, the coordinator calls `RetireReplySpeech(previousID)` before
  the new turn barrier and starts the new reply only after the previous stream is retired; the
  old reply stays terminal and its stored result is unchanged. Rejected or stale sends do not
  retire playback. Voice-originated new turns follow the same admission/retirement rules through
  `admissionSeq`.

## Cancellation, errors, backpressure

- **Cancel scopes**: `genCtx` (LLM generation: `ReplyStream.Close`/`CancelReply` → `ChatStream.Close`)
  and `playbackCtx` (TTS worker, phrase queue, `PlaybackStream.Close`). `continue` cancels
  neither; `yield`/`retort` cancel both; any Lily interruption failure/timeout/low confidence/
  refusal resolves to `yield`; `DisableMic` cancels neither; `StopPlayback` and Lily-voice
  suppression cancel only playback/TTS, never generation; hard `Stop`/shutdown/`ctx` cancels both
  — [barge-in.md](barge-in.md#outcomes).
- **Old stream settlement**: closing the old reply stream and its terminal claim are owned by
  [conversation-contracts.md](conversation-contracts.md#stream-emission-and-terminal-claim);
  `voice/app` still drains `Recv()` to terminal/`io.EOF` on `yield`/`retort` to observe settlement
  and the shared coordinator delivers the previous terminal before the next `started` barrier.
  Reasoning, tool-call and activity events use the shared UI event path, never the voice spool
  ([ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028](../decisions/0028-one-lily-one-history.md)).
- **Event loop and errors**: capture is not blocked on downstream (dropping frame channel,
  capacity 8). One command-loop goroutine owns mutable session/turn state; helper goroutines
  (capture reader, VAD processor, STT, reply reader callbacks, playback worker, interruption
  decision, dialogue sends) post results back. Adapter errors never crash the session: logged
  without user text/secrets, mapped to UI events/state, session returns to `listening` (or `idle`
  if mic off) except `Stop`. Mapping: STT failure → `TranscriptionFailed`; empty transcript →
  `NoSpeechDetected` (no error); empty LLM reply/`ReplyFailed` → `ReplyFailed` from `thinking`;
  TTS/playback failure → `SpeakingFailed` from `speaking`; interruption failure → effective
  `yield`; capture read error → mic off with `microphone is unavailable: <cause>`.
- **Presentation events**: the event buffer and SQLite spool policy (256 memory + 768 spill, cap
  1024, priority eviction, 2 s spool timeout, throttled warnings, `voice.micLevel` exclusion) is
  in [voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery)
  ([ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md)).
  Reply events (`reply.*`, including reasoning/tool/activity) are emitted once by the shared
  reader's UI sink and never enter the voice buffer/spool. A panicking sink is recovered and
  logged; sinks must not call back into the service synchronously. One-shot stop drains accepted
  commands in order before exit; the final drain includes spilled records. The spool is cleared
  at startup before the voice service is created (failure warns). Shutdown order: voice `Stop`
  with final drain → `conversation/app.Shutdown` → `db.Close`.
- **Goroutines**: owned by `voice/app.Service`, finish on `Stop`/`ctx`; leaks not allowed
  (fake-port tests). `Stop` is idempotent, cancels the current turn/playback and pending mic
  enable, closes capture, closes the event queue after a final `voice.state` when active.

## Audio devices and microphone monitor

[ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md)
(product decision 26). The full device and monitor contract — IDs and malgo parsing, listing,
monitor ownership and tap-versus-own-stream handover, level math, events, errors and the
unavailable stub — is in
[voice-contracts.md](voice-contracts.md#audio-devices-and-microphone-monitor); UX is in
[design/voice.md](../design/voice.md#devices-monitor-and-playback). Pipeline-facing rules:

- **Availability boundary**: when the voice service reports `available=false`, capture, device
  listing (UI returns `available=false`, empty lists) and monitor start are unavailable; device
  selection cannot be probed. This is independent of text TTS/playback when synthesizers and
  audio output are wired (VAD failure keeps text speech working) and from the separate user
  capability toggles.
- **Apply timing**: the input device is read per `EnableMic` (`openCapture`); the output device
  per playback stream (`openPlaybackStream`, once per reply). A playing reply is not interrupted;
  volume applies immediately. A preference read error warns and uses the default.
- **Open failures**: capture never falls back to another microphone (the open error propagates);
  playback with a non-empty `DeviceID` that fails with `ErrInvalidDevice`/`ErrDeviceUnavailable`
  logs warning `voice: playback device unavailable, falling back to default` (`device`, `error`),
  retries once with `DeviceID: ""`, else surfaces the error; nothing else is retried.
- **Monitor**: confirmed capture owns the single automatic level publisher over pre-AEC
  `captureLevelBits` (reset between captures); `voice.micLevel` is emitted without
  `StartMicMonitor`. While the mic is on the monitor only records its selected device/tap intent
  and starts no second ticker or stream; outside capture it opens its own 16 kHz mono stream on
  the selected device with its own publisher. A previous publisher stops/joins before a switch.
  `EnableMic`/`DisableMic` hand it over between own stream and tap; `StartMicMonitor` requires the
  microphone capability; `StopMicMonitor` during capture neither zeroes nor disturbs the feed. A
  superseded start returns `ErrMonitorSuperseded` (treated as success by the UI); a monitor error
  while stopping reports `ErrStopped`. The ticker defaults to 100 ms (`WithMicLevelInterval`;
  non-positive → `ErrInvalidOption`); `voice.micLevel` events bypass the event buffer, spool and
  replay queue (never spooled). Final `{level: 0}` is emitted only when the last level source ends
  (`hasLevelSource()`: capture publisher, pending monitor open, or own-stream publisher/stream; a
  bare tap marker is not a source). An own-stream read error emits
  `error: "microphone is unavailable: <cause>"`; capture read errors stay `voice.state`
  ([ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)).

## Diagnostics and logging

Log destinations, shared live level, rotation and privacy: [journal.md](journal.md). Voice
policy: attributes are numeric, boolean or derived only — **never** transcript text, TTS input,
secrets or raw audio (`text_len` is a rune count). Purpose: diagnose echo during barge-in and
silent barge-in branches. Triage: `voice: aec enabled`/`voice: aec levels` (`raw_rms`/
`clean_rms`/`ref_rms`, `calibrated`, `lag_ms`, `correlation`, `realignments`, suppression, and
always `echo_coherence`, `echo_supported`, `echo_fresh`, `echo_lag_confirmed`, `echo_ref_active`,
`echo_provisional_fresh`, `echo_provisional_coherence`, `echo_provisional_lag_ms`,
`echo_provisional_lag_stable`, `echo_provisional_second_peak_coherence`,
`echo_provisional_second_peak_lag_ms`, `gated`, `gate_engaged` — zero/false when Off, populated in
Shadow), Shadow gate reports (`voice: aec gate` including `provisional_*` counters and extrema)
and observation-only provisional candidate lines `voice: aec provisional` (Shadow-only, one per
fresh provisional update: `coherence`, `lag_ms`, `lag_stable`, `second_peak_coherence`,
`second_peak_lag_ms`, `max_lag_ms`, `window_ms`, `interval_ms`, `clean_rms`; never gate input —
[echo-cancellation.md](echo-cancellation.md)), then:

- **VAD (Debug)**: `voice: vad speech started` (`vad_prob`, `state`, `barge_in`); `voice: vad
  speech discarded` (`vad_prob`, `state`); `voice: vad segment` (`vad_prob`, `duration_ms`,
  `rms`, `peak`, `started_at_ms`, `state`, `barge_in`); `voice: barge-in speech ignored`
  (`reason` = `barge-in disabled` or `no active playback`). RMS/peak via allocation-free
  `segmentLevel`.
- **STT (Debug)**: `voice: stt result` (`interrupting`, `audio_duration_ms`, `rms`, `peak`,
  `elapsed_ms`, `ok`; success adds `text_len`, `has_arbiter`; error adds `error`, `empty` for
  `ErrEmptyTranscript`). Info `voice: empty transcript, no speech`: `duration_ms`, `rms`, `peak`,
  `interrupting`, `elapsed_ms`; Warn `voice: transcription failed` adds `error` + same fields.
- **Device warnings**: `voice: read audio input device preference, using default` /
  `voice: read audio output device preference, using default`; `voice: playback device
  unavailable, falling back to default` (`device`, `error`); `voice: capture read failed`;
  `voice: monitor capture read failed`.
- **Capability warnings**: `voice: read microphone preference, failing closed`,
  `voice: read lily voice preference, suppressing speech`,
  `voice: read microphone preference, not reopening monitor` (error only, no transcript/audio);
  bootstrap logs `bootstrap: reconcile voice preferences` with the field name when reconcile fails.
- AEC diagnostics: [echo-cancellation.md](echo-cancellation.md#diagnostics-and-logging).

## Memory and temporary audio spool

- **MVP**: audio is not persisted; segments, `AudioClip`s and queues live in memory with bounded
  buffers; no audio archive. Separate from the presentation **event** spool (`voice_event_spool`:
  voice UI events only, not audio).
- **Future (optional, disabled by default)**: temporary spool of long segments/clips to files in
  the OS `Temp` folder behind a separate internal interface (hidden from
  `AudioInput`/`AudioOutput`/`Synthesizer`). Requirements: created only when explicitly enabled
  and memory is short; deleted after use and on startup/abnormal termination (GC); current-user
  access only; encryption on disk if possible; never logged, never in history; tests cover
  creation, deletion and cancellation/error leaks.

## Wake word (future, not in MVP)

**Wake-word.** An alternative trigger for opening the microphone on top of an already open
`AudioInput`/VAD (local model/detector, separate adapter); in the MVP the trigger is only the mic
button. Requires a separate engine/port decision; does not affect current ports. AEC is always
on with the mic ([echo-cancellation.md](echo-cancellation.md)); the half-duplex `bargeIn=false`
fallback remains ([barge-in.md](barge-in.md)). Related: [name-trigger.md](../features/name-trigger.md).

## Verification and pending gates

Strategy, fixtures, timing budgets and the P3/P6 matrix: [testing-voice.md](../standards/testing-voice.md);
general rules: [testing.md](../standards/testing.md); real-provider suite manual only
([ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)).
Single-dialogue voice behavior is covered by `internal/voice/app/{text_concurrency_test,
send_barrier_test,voice_test,event_queue_test,event_contract_test}.go` and
`internal/bootstrap/{turn_coordinator_test,turn_coordinator_voice_race_test,
single_dialogue_sqlite_e2e_test,voice_fallback_cgo_test}.go` (text/STT shared stream, residual
speech retirement, stale STT/ack, voice origin/admission order, voice spool-only events, VAD
fallback TTS); 211 frontend pure-module tests, frontend build/lint and mock smoke passed on
2026-12-30. **Pending hardware verification**:
the progressive Sparse→Speex hybrid runs in normal Lily and `bargeIn` defaults on for fresh and
missing settings, with an explicit saved `false` honored (item 64); P3/P6 owner-hardware
verification remains pending before hardware acceptance, `EchoGateEnforce` stays rejected and no
automatic microphone opening exists. The echo-dominance gate is Shadow-only and stays off under
the hybrid (evidence unsupported/zero) — unverified scope, required evidence and consequence of
failure are owned by
[echo-cancellation.md](echo-cancellation.md#verification-and-pending-gates). Capability
enforcement, silent/stopped turns and conversational level publishing are covered by
`internal/voice/app/capabilities_test.go`, `monitor_test.go`,
`internal/voice/domain/voice_session_test.go` and frontend `voiceLifecycle`/`voicePanelMode` tests
([ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)). Speech
eligibility and live voice activity are covered by
`internal/voice/app/{speech_policy_test,speech_policy_flow_test}.go`,
`internal/conversation/app/{activity_test,activity_budget_test,speech_signals_test}.go`,
`internal/ui/activity_test.go` and fake voice end-to-end
`internal/bootstrap/speech_flow_e2e_test.go` ([ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)).
Real providers (distinct reasoning/commentary/final channels, no channels, multi-round tools),
audio hardware, the native desktop shell and a live/user database are not verified for the
activity index, speech policy or single dialogue; manual checks remain pending.

## Compatibility

- Nil `EchoCancellerFactory` bypasses AEC and keeps the legacy 16 kHz capture path; the legacy
  reference `Read` path is sample/resampler bit-exact.
- `!cgo` stubs are for compilation/unit tests only (`available=false`, empty device lists,
  `StartMicMonitor` → `ErrUnavailable`); build/CI contract is CGO-only
  ([voice-contracts.md](voice-contracts.md#compatibility)).
- Streaming STT is future (separate `StreamingTranscriber`; `Transcriber` unchanged);
  `StreamingSynthesizer` is optional and non-streaming adapters stay one-shot.
- Dialogue streams without speech signals keep the previous accumulated-delta speech feed and
  `currentReply` as a compatibility fallback; current conversation streams always carry speech
  signals.
- Audio is never persisted; `voice_event_spool` stores only `voice.state`,
  `voice.transcript` and `voice.interruption`; reply events and live reasoning/tool/activity
  bypass it.

## References

- [ADR-0004 local VAD on ONNX Runtime](../decisions/0004-audio-vad-onnx.md),
  [ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md),
  [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md),
  [ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0018 TTS phrase limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
- [voice-contracts.md](voice-contracts.md), [echo-cancellation.md](echo-cancellation.md),
  [barge-in.md](barge-in.md), [journal.md](journal.md), [ports.md](ports.md),
  [conversation-contracts.md](conversation-contracts.md), [engines.md](engines.md),
  [providers.md](providers.md), [testing-voice.md](../standards/testing-voice.md),
  [libraries.md](../standards/libraries.md), [design/voice.md](../design/voice.md)
