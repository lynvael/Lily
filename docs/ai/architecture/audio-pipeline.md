# Voice pipeline

Status: Current
Scope: the voice lifecycle from capture to playback: capture, resampling and framing, Silero VAD,
segmentation, STT and dialogue, speech eligibility, phrase splitting, TTS and playback,
cancellation, backpressure, failure recovery, devices and monitor, diagnostics, the future audio
spool and wake word. Interfaces, buffer ownership, the service API and the event spool:
[voice-contracts.md](voice-contracts.md); echo cancellation:
[echo-cancellation.md](echo-cancellation.md); interruption arbitration: [barge-in.md](barge-in.md);
logging pipeline and privacy: [journal.md](journal.md); UX: [design/voice.md](../design/voice.md).
Single-dialogue sharing: [ADR-0028](../decisions/0028-one-lily-one-history.md).

## Lifecycle overview

Capture → AEC (cgo builds; 48 kHz mono capture, reference tap from playback,
[ADR-0013](../decisions/0013-echo-cancellation.md)) → 16 kHz resample → Silero VAD (ONNX) →
segment → STT → LLM through the voice dialogue port (shared turn coordinator and per-turn prompt
composer) → shared reply stream → phrase split → TTS (one-shot, or streaming when supported;
`omnivoice` streams PCM by default,
[ADR-0011](../decisions/0011-streaming-tts.md)) → playback (format from stream info; streamed
chunks converted).

- **Lily voice capability**: when on, TTS and playback speak text-originated and STT-originated
  replies regardless of microphone state; off or unreadable fails closed (no TTS provider,
  playback or TTS usage).
- **Availability**: capture and playback availability are independent. When VAD or capture
  initialization fails, `available=false` disables microphone and device controls, while
  text-reply TTS and playback still run when synthesizers and audio output are wired.
- **Barge-in default**: with the mic on and `bargeIn` enabled (default on for fresh and
  legacy-missing settings; an explicit saved `false` is honored), capture and VAD stay active
  during `speaking` and the progressive Sparse→Speex hybrid removes Lily's voice; `bargeIn=false`
  drops `speaking` frames (half-duplex). A phrase during `speaking` interrupts immediately or
  passes Lily's optional decision-model policy (`yield`/`continue`/`retort`/`silence`;
  [ADR-0007](../decisions/0007-barge-in-arbiter.md),
  [ADR-0010](../decisions/0010-decision-model-arbiter.md),
  [ADR-0012](../decisions/0012-decision-context-budget.md),
  [ADR-0024](../decisions/0024-one-lily-entity.md),
  [ADR-0034](../decisions/0034-silence-barge-in-outcome.md)) — [barge-in.md](barge-in.md).
  Wake word is future.

Capture requests 48 kHz mono with AEC or zero rates without it (resolves to 16 kHz mono in shared
mode); playback follows its negotiated format. Reply events reach the UI once through the shared
reader; only `voice.state`, `voice.transcript` and `voice.interruption` are spoolable voice
events.

## Silero VAD via ONNX Runtime

Model: [silero_vad.onnx](https://github.com/snakers4/silero-vad/blob/v6.3/src/silero_vad/data/silero_vad.onnx)
v6.3, MIT, committed at `assets/models/silero_vad.onnx`, **2,204,103 bytes**, sha256
`f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31` (test/CI verified), also
embedded and materialized to a cache file when `LILY_VAD_MODEL_PATH` is unset and the repo file
is absent ([ADR-0005](../decisions/0005-cgo-audio-build.md)). Frames are exactly **512 samples**
at 16 kHz (32 ms); any other length errors; fixed 16 kHz (the 8 kHz/256 mode and the 16k op15
model are unused). Context is the last 64 samples of the previous input, zeros on frame one;
reset zeroes state and context.

- **Per-session detector**: every voice session gets its own ONNX Runtime session and reused
  tensors/state — no singleton or global lock; processing is serialized per detector; thread
  count is 1; faster than real time.
- **Resolution**: explicit model path → `LILY_VAD_MODEL_PATH` → repo model searched upward from
  working/exe dirs (≤8 levels) → embedded copy materialized to a user cache file (temp + rename,
  reused when valid). Size and sha256 are checked before load and after materialize; missing or
  mismatch fails construction.
- **Lifecycle**: processing checks context first and serializes per detector; close is
  idempotent. cgo-only; `!cgo` registers no factory (`available=false`, tests only). ORT library
  init runs once in the composition root and is destroyed only after a successful voice stop;
  version 1.31.1 with `onnxruntime_go` v1.38.0 and provisioning:
  [libraries.md](../standards/libraries.md). Port:
  [voice-contracts.md](voice-contracts.md#voice-activity-detection).

## Capture, resampling and framing

- **Open**: with AEC, capture requests 48 kHz mono plus the device ID; without AEC, only the
  device ID (zero rates). The input device preference is read once per mic open (read error
  warns, uses default). Zero resolves to **16 kHz mono**, opened in **shared mode** (exclusive
  is never requested; other apps keep using the mic). Capture info is authoritative; convert from
  it, not the request. Open failure propagates — **no fallback** to another mic (invalid ID →
  `ErrInvalidDevice`; explicit-device init failure → `ErrDeviceUnavailable`).
- **Read error**: a read failure warns and disables the mic with
  `"microphone is unavailable: <cause>"`: mic off, pending barge-in cancelled, speaking settled
  after barge-in, final `voice.state` carries the error. A tap monitor reopens its own stream
  unless the microphone capability is off/unreadable. Capture errors never become
  `voice.micLevel` errors.
- **Lifetime**: mic-on intent opens capture; mic-off closes it; capture stays open across turns
  in shared mode. Mic off closes capture (no transcription or sending) and never cancels the
  reply, TTS or playback. A microphone-on intent while `microphoneEnabled` is off or unreadable
  fails with `ErrMicrophoneDisabled` and reconciles capture off; re-enabling never opens capture.
  Capability revocation during a pending open fences it and closes the opened stream. Preference
  reconcile stops a tap monitor before disabling capture.
- **Frame gating**: frames are processed in `listening`/`capturing`, and in `speaking` only with
  `bargeIn` enabled; otherwise dropped (`bargeIn=false` half-duplex fallback). AEC runs whenever
  the mic is enabled, independent of `bargeIn` and state. VAD/segmenter reset on return to
  `listening` and on a `bargeIn` toggle; a change applies to the next frame. The device adapter
  does not know the state machine; the app decides. Shared mode keeps the mic busy without
  locking other apps out.
- **Conversion** (pure Go): downmix averages channels; resampling is a **box low-pass** (mean of
  `ceil(inRate/outRate)` samples when downsampling) then **linear interpolation**; 48→16 kHz is
  an exact 3-sample average. Measured alias attenuation: 48→16 kHz **5.87 dB** for 10 kHz→6 kHz
  (passband 0.994); 44.1→16 **10.16 dB** (0.978); 32→16 **5.06 dB**. Latency ≤1 intermediate
  sample (≤3 input; flush tail ≤2 output). Chunked streaming matches single-pass bit-exactly;
  output size may differ by 1–2 samples (phase rounding/flush). Accepted speech compromise;
  windowed-sinc is a possible future.
- **Rates**: **8000..384000 Hz**. WAV: rate 0 → `ErrInvalidWAV`, out of range →
  `ErrUnsupportedWAV`; resampler/WAV encoder reject with `ErrInvalidSampleRate`.
- **Reader**: validates negotiated rate range, positive channels and VAD frame size 512 at open;
  downmixes, resamples to 16 kHz, slices 512-sample frames; with AEC the echo stage precedes the
  resampler/framer.
- **Frames to VAD**: buffered channel, capacity 8 default; overflow **drops** frames and counts
  the loss (throttled logs) — losing 32 ms beats accumulating latency.
- **Hot-path allocations**: the capture callback is allocation-free from a preallocated pool (8
  slots, 2×20 ms device periods per slot, clamped to 16 MiB, at least 1 slot); oversized
  callbacks are dropped and counted; frames recycle on the next read/close. Playback uses scratch
  and an allocation-free queue. The pipeline reuses its PCM buffer, playback conversion grows a
  reused destination, and Speex alignment calibration is allocation-free. Slice lifetimes:
  [voice-contracts.md](voice-contracts.md#audio-io-and-frame-ownership).
- **Time base**: segment start time is the processed-frame offset from mic enable (monotonic
  across reset, not UI wall clock).

## Acoustic echo cancellation

The progressive Sparse→Speex hybrid removes Lily's own playback from the microphone; it is
always on with the mic in cgo builds, with no feature flag or off switch. Engine, progressive
handoff, alignment, reference ring, noise suppression (Speex only until handoff) and limitations:
[echo-cancellation.md](echo-cancellation.md). The echo-dominance gate and its diagnostics were
removed (product decision 68; [ADR-0019](../decisions/0019-echo-dominance-gate.md) is
historical).

## Speech segmentation

Rules (in the app, not the engine) follow Silero `VADIterator`/`get_speech_timestamps`:
`threshold = 0.5` (start), `negThreshold = 0.35` (`max(threshold-0.15, 0.01)`, exit),
`minSpeechDuration = 250 ms`, `minSilenceDuration = 100 ms`, `speechPad = 30 ms` (pre-roll and
minimum tail), `maxSegmentDuration = 30 s` (configurable; forced completion preserving the
buffer). Validation: threshold in `(0,1]`, `negThreshold > 0` and `< threshold`, positive
durations, `speechPad >= 0`, `maxSegmentDuration >= minSpeechDuration`, at least one VAD frame
(32 ms) — else `ErrInvalidSegmenterConfig`.

- Ring buffer of the last 30 ms plus the accumulated segment; states `silence → speech →
  trailingSilence`.
- **Speech-start sensitivity gate** ([ADR-0038](../decisions/0038-manual-microphone-sensitivity.md)):
  a frame starts speech only when Silero probability reaches `threshold` **and** the frame RMS
  meets or exceeds `micSensitivityDb` (`10^(dB/20)` linear RMS). The measured frame is the
  actual Silero input: after AEC when echo cancellation processed it, or the raw frame when AEC
  is bypassed or absent. Silero is fed continuously; the gate applies only to speech starts
  (listening and barge-in), never to continuation, exit detection, pre-roll or tails. The
  threshold is read per captured frame from committed capture preferences; a change applies to
  the next start decision without restarting capture or resetting VAD/segmenter.
- The exit-trigger frame is always included **in full**; tail = `max(SpeechPad, exitFrameSamples)`
  capped by available trailing samples and room to `maxSegmentDuration` (at least one exit frame,
  32 ms, or `SpeechPad` when larger).
- Segments shorter than `minSpeechDuration` are discarded (`SpeechDiscarded`) → `listening`.
- In `capturing`, segments wait for a free turn worker; while busy, frames are dropped outside
  `listening`/`capturing`/`speaking` (barge-in uses the `speaking → capturing` path). Capture
  stays open while the mic is enabled. Segmenter and phrase splitter are pure-Go and table-tested
  without cgo.

## STT and dialogue

- **Isolation**: dialogue access goes only through the voice dialogue port (send messages,
  cancel reply) and shared-reader callbacks; voice imports no conversation package. Bootstrap
  connects the directed dialogue adapter and voice subscriber to the `internal/turns`
  coordinator; turns starts through the directed lily adapter and Lily's shared turn entry
  ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md),
  [conversation-contracts.md](conversation-contracts.md#dialogue-port)).
- **Mic intents**: mic intents are target-free and ordered; there is no conversation switch,
  target validation or move. Ordering, availability and capability rules:
  [voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery).
- **No queue currently.** Typed and STT turns share one admission path. A voice send is attempted
  only when no reply is active; if another turn becomes active first, the conversation service
  rejects it and the voice send fails its turn without creating a message. This prohibition stays
  until a future single-dialogue queue is implemented (deferred, no timeline). An accepted typed
  send cancels pending unaccepted voice STT sends/attempts so stale speech never becomes a
  message; a late STT completion for an aborted attempt is inert (records its STT usage
  unattributed, emits no transcript or message). An accepted typed turn also retires residual
  speech from a previous terminal reply before the new turn's synthesis/playback begins.
- **Profiles**: active audio profiles yield active profile IDs; factories build per turn;
  settings changes apply next turn; none selected → `ErrNoActiveProfile` (turn error →
  `listening`/`idle`). `bargeIn`, speech-start sensitivity, microphone and Lily-voice
  capabilities, noise suppression, devices and phrase limit come from audio preferences
  ([voice-contracts.md](voice-contracts.md#active-profiles-and-audio-preferences)).
- **STT**: request carries audio, language and prompt; the pipeline sends an empty language and
  prompt. Empty or whitespace transcript is **no speech**, not failure: `NoSpeechDetected` →
  `listening` (`idle` if mic off; a barge-in capture → `speaking`, reply kept), with no error,
  transcript, message or `voice.interruption`. A real STT error → `TranscriptionFailed`, same
  transitions, `voice.state` error `"transcription failed"`. Adapter parameters:
  [voice-contracts.md](voice-contracts.md#speech-ports), [providers.md](providers.md).
- **Dialogue**: send appends texts in order as separate user messages (one phrase normally;
  pending + current for `yield`/`retort`; all pending on a natural `continue` flush) and
  generates one streamed reply; the directive is empty except `retort`, where voice passes the
  interruption directive. `silence` uses a user-only append of pending + current in one
  transaction after the old stream drains, with no reply, generation, TTS/playback or `reply.*`
  events; the stored user messages appear in history and future context
  ([barge-in.md](barge-in.md#outcomes)). A ready transcript moves to `thinking` (or
  `arbitrating`); arbiter availability comes from the preparation snapshot at speech onset.
  Voice turns are ordinary messages; reply events reach the UI once through the shared reader
  and the voice service for speech/state
  ([voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery),
  [ADR-0024](../decisions/0024-one-lily-entity.md)).
- **Phrase split**: deltas accumulate; the splitter uses one limit — `ttsPhraseLimitRunes`
  (integer 20..1000, default 120; slider step 10) or a static override. The limit is read once
  per reply (2 s bounded context) when the turn's splitter is created; read error or
  non-positive warns and uses the default (120); the turn never fails for this. Below the limit
  nothing is emitted, even past sentence boundaries. Once buffered text reaches the limit, a
  phrase is emitted at the first sentence boundary (`.`/`!`/`?`/`…` with grouped terminators and
  closing quotes/brackets, or newline) whose end position (runes from buffer start, after
  closers) is at or beyond the limit; the crossing sentence is included whole (a phrase may
  slightly exceed the limit). No comma/space or hard cut — boundary-less text stays buffered
  until an eligible boundary or reply end. After emission the remainder restarts at length 0;
  flush emits all remaining buffered text as one trimmed phrase; empty/whitespace fragments are
  never emitted. A reply shorter than the limit is one phrase at dialogue end
  ([ADR-0018](../decisions/0018-tts-phrase-limit.md)).
- **Failures**: dialogue failure → reply failure → `listening`/`idle`. A truly empty reply (no
  speech phrases, no speech started and no action observed) fails from `thinking` (never
  `SpeakingStarted`); a successful action-only reply is not an empty-reply failure.

## Speech eligibility and live voice activity

Speech eligibility follows the reply's observed structure and explicit conversation speech
signals (first round on started, tool boundary on the first tool-call event, final with
projected final text and already-streamed flag on successful completion;
[conversation-contracts.md](conversation-contracts.md#dialogue-port),
[ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)). The phrase limit
and splitter rules above still apply to every spoken phrase.

- **First technical round**: speech-eligible text of the first technical round streams to the
  splitter and TTS as it arrives. At the first tool-call boundary the splitter is flushed so
  buffered text is not lost, and an already open playback run stays open (not detached, drained
  or closed) while the action executes and across later rounds. A silent first round is not
  substituted: silence stays silent even if a later round produces text.
- **Later rounds**: after the first tool boundary, later-round text still streams to the UI and
  persists, but is never fed to the splitter live. Only the final text of a successfully
  completed reply is spoken, after completion is observed, through the same splitter and phrase
  limit once. Failed, cancelled or interrupted replies speak no final text; phrases already
  played from the first round remain valid.
- **First round is final**: when the first technical round has no tool boundary, its text
  streams once as it arrives and the final step does not speak it again.
- **Action-only success**: a successful reply with an action/tool result and no final text is a
  normal outcome; it produces no additional speech even when the first round was already spoken,
  and it is not an empty-reply speech failure. A truly empty reply still fails with "empty
  reply" without `SpeakingStarted`.
- **Decision input**: the interruption policy's `currentReply` carries only speech-eligible text
  exposed by the reply (first-round speech text streamed so far plus confirmed final text after
  successful completion), never reasoning, action arguments/results or later-round non-spoken
  text. Dialogue streams without speech signals (compatibility/legacy fakes) keep the previous
  accumulated-delta feed and `currentReply` fallback. Context budget and tail trimming still
  apply; barge-in triggers, fallback precedence, TTS failure handling, stop-playback and
  Lily-voice suppression are unchanged.
- **Live voice activity**: reasoning, tool-call snapshots and activity are delivered once through
  the shared reply reader's Wails `reply.reasoning`/`reply.tool`/`reply.activity` payloads for
  both text and STT turns; the voice service consumes them for speech/state but owns no separate
  UI sink. Reply events and their reasoning/tool/activity payloads bypass the voice event buffer
  and SQLite spool, so they never enter `voice_event_spool`.

## TTS and playback

- **Silent turn**: when `LilyVoiceEnabled` is off or unreadable at reply start (or synthesizers
  or audio output are unavailable), the turn is created silent: no splitter, TTS provider,
  phrase queue, playback stream or TTS usage, while reply events, persistence and empty-reply
  detection (from the actual reply text) still run. `StopPlayback`, barge-in `continue` and stale
  retirement detach/suppress speech without cancelling generation. Enabling Lily's voice never
  resurrects a silent in-flight turn. Microphone state is irrelevant to TTS: text replies speak
  while the mic is off, and a mic-off gesture never cancels playback.
- **Synthesis**: sequential per phrase; with a streaming synthesizer (`omnivoice`) the worker
  streams chunks to end of stream. Phrase queue capacity 4 default; a full queue pauses reply
  reading — natural backpressure. One synthesizer per turn (built at the first phrase), reused,
  closed when the playback worker finishes/fails
  ([ADR-0011](../decisions/0011-streaming-tts.md)).
- **Streaming path**: playback opens on the first non-empty chunk with a valid rate
  (`8000..384000`) after `SpeakingStarted`; chunks are written immediately (backpressure from
  write), not waiting for end of stream. Empty chunks are skipped; an invalid rate or a rate
  change is a playback error. The playback converter (streaming resampler + upmix) converts per
  phrase; flush emits the resampler tail; multiple phrases reuse the stream with a fresh
  converter. An empty stream errors (`voice: empty synthesis stream`). Barge-in, cancel and stop
  close the clip stream (aborting HTTP) and the playback stream.
- **One-shot path** (`openai` TTS): playback opens after the first phrase is synthesized; the
  worker synthesizes, opens playback, validates info (rate `8000..384000`, channels `>= 1`), and
  writes the clip converted to the playback format; channels not 0/1 or an out-of-range rate are
  rejected before playback.
- **Playback request**: desired format **48 kHz / 2 channels** (override affects only the
  request) plus output device ID (one system-default retry on
  `ErrInvalidDevice`/`ErrDeviceUnavailable`). The adapter reads the negotiated format, validates
  and sizes its queue by it, reports it in info; writes take interleaved float32 in that format
  ([ADR-0008](../decisions/0008-voice-playback-and-event-spool.md)).
- **Voice**: the TTS voice preference is read once per turn at synthesizer build; non-empty maps
  to the request voice, empty uses the profile/engine default; requests send an empty language
  and speed `0`. Provider parameters: [voice-contracts.md](voice-contracts.md#speech-ports).
- **Retort / pending**: `retort` has no special TTS/record path (ordinary assistant message). A
  natural reply end flushes pending phrases as one batch → one ordinary reply; the pending
  barge-in phrase queue (max 4; further phrases dropped with a warning) belongs to
  [barge-in.md](barge-in.md).
- **Latency**: one-shot starts after the first phrase; streaming on the first chunk. Short-reply
  latency = STT + first LLM token + first TTS (full phrase / first chunk). TTS pipelining
  overlaps LLM reading; playback order is strictly sequential.
- **Volume and queue**: initial volume from the playback-volume preference (unavailable stub
  uses the same bootstrap read) initializes the status volume; live volume changes are
  authoritative and apply to the open stream; enabling the mic or opening a stream applies the
  in-memory volume (a stale debounced value must not overwrite it); later UI changes apply
  immediately and persist after the 300 ms debounce. The adapter applies volume at read time and
  holds two seconds of the negotiated format clamped to 16 MiB; drain waits for queue empty plus
  a 50 ms device-period tail.
- **Completion**: after drain the worker closes the playback stream and synthesizer **before**
  posting done; then the loop runs `SpeakingFinished` → `listening` if mic enabled else `idle`,
  emits `voice.state`, resets VAD when listening, and starts the pending turn (or idle). A TTS or
  playback error during `speaking` → `SpeakingFailed` → `listening`/`idle` (error in
  `voice.state`; `reply.failed` too if the stream had not terminated). A playback failure after
  `reply.done` reports only through `voice.state`.

## Playback identity, stop and residual speech

The assistant message id is published as `playbackMessageId` in `voice.state`/status after the
playback worker is installed (including the pre-playback turn before audio starts) and cleared on
every detach, including interruption. `StopPlayback(ctx, messageID)` and Lily-voice suppression
use one detach primitive that cancels/closes the playback worker and stream, clears deferred
phrases and closes the deferred ack, without cancelling generation or the mic and without
emitting `reply.cancelled`.

- **State**: playback stopped moves `speaking → thinking`; reply finish moves `thinking →
  listening` (mic on) or `idle`. Stop while `speaking` → `thinking`, then once the reply terminal
  and stream settlement are observed → finished. Stop while `thinking` (before playback) stays
  `thinking` and finishes the same way; stop before playback never creates audio.
- **During barge-in**: capture and the pending decision are preserved; a suppressed turn that
  would return to `speaking` silently normalizes to `thinking`/finished for continue, discard,
  no-speech, transcription-failure and mic-disable paths (no false `speaking`).
  `yield`/`retort`/`silence` keep their ordinary cancellation and drain; `silence` leaves an
  already terminal reply unchanged. A new barge-in still requires an actual playback run.
- **TTS usage**: already-recorded phrases stay; an in-flight synthesis cancelled by the stop is
  recorded `cancelled`; suppressed unstarted phrases record no TTS usage. Empty, mismatched,
  stale or already-stopped ids are no-ops without state events.
- **Residual speech and a new turn**: when an accepted typed turn follows a terminal reply whose
  playback is still playing/draining, the coordinator retires the previous speech before the new
  turn barrier and starts the new reply only after the previous stream is retired; the old reply
  stays terminal and its stored result is unchanged. Rejected or stale sends do not retire
  playback. Voice-originated new turns follow the same admission/retirement rules.

## Cancellation, errors, backpressure

- **Cancel scopes**: generation context (LLM generation) and playback context (TTS worker,
  phrase queue, playback stream close). `continue` cancels neither; `yield`/`retort`/`silence`
  cancel both; any Lily interruption failure/timeout/low confidence/refusal resolves to `yield`;
  `DisableMic` cancels neither; `StopPlayback` and Lily-voice suppression cancel only
  playback/TTS, never generation; hard stop/shutdown/context cancels both —
  [barge-in.md](barge-in.md#outcomes).
- **Old stream settlement**: closing the old reply stream and its terminal claim are owned by
  [conversation-contracts.md](conversation-contracts.md#stream-emission-and-terminal-claim); the
  app still drains the stream to terminal/end on `yield`/`retort`/`silence` to observe
  settlement, and the shared coordinator delivers the previous terminal before the next start
  barrier. Reasoning,
  tool-call and activity events use the shared UI event path, never the voice spool
  ([ADR-0022](../decisions/0022-lively-chat-rendering.md),
  [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028](../decisions/0028-one-lily-one-history.md)).
- **Event loop and errors**: capture is not blocked on downstream (dropping frame channel,
  capacity 8). One command-loop goroutine owns mutable session/turn state; helper goroutines post
  results back. Adapter errors never crash the session: logged without user text/secrets, mapped
  to UI events/state, and the session returns to `listening` (or `idle` if mic off) except stop.
  Mapping: STT failure → transcription failed; empty transcript → no speech (no error); empty
  LLM reply → reply failed from `thinking`; TTS/playback failure → speaking failed from
  `speaking`; interruption failure → effective `yield`; capture read error → mic off with
  `microphone is unavailable: <cause>`; silence append failure → `failed to save message` from
  `thinking` with no `voice.interruption` and no automatic retry (returns to `listening` or
  `idle`).
- **Presentation events**: the bounded queue and SQLite spool policy (memory 256, spill 768, cap
  1024, priority eviction, 2 s spool timeout, throttled warnings, `voice.micLevel` exclusion) is
  owned by [voice-contracts.md](voice-contracts.md#voice-service-api-and-event-delivery)
  ([ADR-0008](../decisions/0008-voice-playback-and-event-spool.md)). Reply events (including
  reasoning/tool/activity) are emitted once by the shared reader's UI sink and never enter the
  voice buffer/spool. A panicking sink is recovered and logged; sinks must not call back into the
  service synchronously. One-shot stop drains accepted commands in order before exit; the final
  drain includes spilled records. The spool is cleared at startup before the voice service is
  created (failure warns). Shutdown order: voice stop with final drain → conversation shutdown →
  database close.
- **Goroutines**: owned by the voice service, finish on stop/context; leaks are not allowed
  (fake-port tests). Stop is idempotent, cancels the current turn/playback and pending mic
  enable, closes capture, and closes the event queue after a final `voice.state` when active.

## Audio devices and microphone monitor

[ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md) (product decision 26). Device and
monitor contract — IDs, listing, monitor ownership and tap-versus-own-stream handover, level
math, events, errors and the unavailable stub — is in
[voice-contracts.md](voice-contracts.md#audio-devices-and-microphone-monitor); UX is in
[design/voice.md](../design/voice.md#devices-monitor-and-playback). Pipeline-facing rules:

- **Availability boundary**: when the voice service reports `available=false`, capture, device
  listing (UI returns `available=false`, empty lists) and monitor start are unavailable; device
  selection cannot be probed. This is independent of text TTS/playback when synthesizers and
  audio output are wired (VAD failure keeps text speech working) and from the separate user
  capability toggles.
- **Apply timing**: the input device is read per mic enable; the output device per playback
  stream (once per reply). A playing reply is not interrupted; volume applies immediately. A
  preference read error warns and uses the default.
- **Open failures**: capture never falls back to another microphone (the open error propagates);
  playback with a non-empty device ID that fails with
  `ErrInvalidDevice`/`ErrDeviceUnavailable` logs a warning, retries once with the default
  device, else surfaces the error; nothing else is retried.
- **Monitor**: confirmed capture owns the single automatic level publisher over pre-AEC capture
  levels (reset between captures); `voice.micLevel` is emitted without `StartMicMonitor`. While
  the mic is on the monitor only records its selected device/tap intent and starts no second
  ticker or stream; outside capture it opens its own stream. Monitor handover, level mapping,
  final-zero source rules, ticker default (100 ms) and error mapping are owned by
  [voice-contracts.md](voice-contracts.md#audio-devices-and-microphone-monitor)
  ([ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)).

## Diagnostics and logging

Log destinations, shared live level, rotation and privacy: [journal.md](journal.md). Voice
policy: attributes are numeric, boolean or derived only — **never** transcript text, TTS input,
secrets or raw audio (text length is a rune count). Purpose: diagnose echo during barge-in and
silent barge-in branches. AEC triage is owned by
[echo-cancellation.md](echo-cancellation.md#diagnostics-and-logging). Voice logs cover VAD
speech start/discard/segment and an
ignored barge-in phrase (with reason), STT result/empty-transcript/transcription-failure (with
timing, RMS/peak, interrupting and arbiter/text-length attributes), device preference/fallback/
read warnings, and capability/preference-reconcile warnings that fail closed or suppress speech
and never include transcript or audio.

## Memory and temporary audio spool

- **MVP**: audio is not persisted; segments, clips and queues live in memory with bounded
  buffers; no audio archive. Separate from the presentation **event** spool (`voice_event_spool`:
  voice UI events only, not audio).
- **Future (optional, disabled by default)**: temporary spool of long segments/clips to files in
  the OS temp folder behind a separate internal interface (hidden from audio input, audio output
  and synthesizers). Requirements: created only when explicitly enabled and memory is short;
  deleted after use and on startup/abnormal termination (GC); current-user access only;
  encryption on disk if possible; never logged, never in history; tests cover creation, deletion
  and cancellation/error leaks.

## Wake word (future, not in MVP)

An alternative trigger for opening the microphone on top of an already open audio input/VAD
(local model/detector, separate adapter); in the MVP the trigger is only the mic button. It
requires a separate engine/port decision and does not affect current ports. AEC is always on with
the mic ([echo-cancellation.md](echo-cancellation.md)); the half-duplex `bargeIn=false` fallback
remains ([barge-in.md](barge-in.md)). Related: [name-trigger.md](../features/name-trigger.md).

## Verification and pending gates

Automated checks cover the voice pipeline, devices, monitor, speech-start sensitivity, speech
eligibility, shared reply ownership and capability behavior per
[testing-voice.md](../standards/testing-voice.md) and
[testing.md](../standards/testing.md); the real-provider suite is manual only
([ADR-0021](../decisions/0021-real-provider-integration-tests.md)). Real providers (distinct
reasoning/commentary/final channels, no channels, multi-round tools), audio hardware, the native
desktop shell and a live/user database remain unverified for the activity index, speech policy
and single dialogue; manual checks remain pending.

**Pending hardware gate**: P3/P6 owner-hardware verification of the progressive Sparse→Speex
hybrid remains open before hardware acceptance. Status, required evidence and consequence of
failure are owned by
[echo-cancellation.md](echo-cancellation.md#verification-and-pending-gates).

## Compatibility

- Nil echo-canceller factory bypasses AEC and keeps the legacy 16 kHz capture path; the legacy
  reference read path is sample/resampler bit-exact.
- `!cgo` stubs are for compilation/unit tests only (`available=false`, empty device lists,
  monitor start → `ErrUnavailable`); build/CI contract is CGO-only
  ([voice-contracts.md](voice-contracts.md#compatibility)).
- Streaming STT is future (separate streaming transcriber; current transcriber unchanged);
  streaming TTS is optional and non-streaming adapters stay one-shot.
- Dialogue streams without speech signals keep the previous accumulated-delta speech feed and
  `currentReply` as a compatibility fallback; current conversation streams always carry speech
  signals.
- Audio is never persisted; `voice_event_spool` stores only `voice.state`, `voice.transcript`
  and `voice.interruption`; reply events and live reasoning/tool/activity bypass it.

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
  [ADR-0019 echo-dominance gate (historical, withdrawn)](../decisions/0019-echo-dominance-gate.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0038 manual microphone sensitivity](../decisions/0038-manual-microphone-sensitivity.md)
- [voice-contracts.md](voice-contracts.md), [echo-cancellation.md](echo-cancellation.md),
  [barge-in.md](barge-in.md), [journal.md](journal.md), [ports.md](ports.md),
  [conversation-contracts.md](conversation-contracts.md), [engines.md](engines.md),
  [providers.md](providers.md), [testing-voice.md](../standards/testing-voice.md),
  [libraries.md](../standards/libraries.md), [design/voice.md](../design/voice.md)
