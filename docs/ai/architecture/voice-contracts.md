# Voice contracts

Status: Current
Scope: `voice/ports` interfaces and the voice service boundary: speech ports, active profiles and
audio preferences, voice capabilities and playback stop, the continuous voice draft and status
API, VAD, echo cancellation, the interruption-policy port, audio devices and monitor, audio I/O
and buffer ownership, voice service API, event spool and voice usage entries. Workflow behavior
(segmentation, draft deadlines and recovery, playback, suppressed and stopped turns, barge-in
fallback, AEC tuning) is in [audio-pipeline.md](audio-pipeline.md),
[echo-cancellation.md](echo-cancellation.md) and [barge-in.md](barge-in.md). Single-dialogue
decisions: [ADR-0028](../decisions/0028-one-lily-one-history.md). Continuous voice draft:
[ADR-0039](../decisions/0039-continuous-voice-draft.md).

## Speech ports

**STT**: input audio is mono float32 PCM in `[-1,1]` at 16 kHz; a request carries audio, a BCP-47
language hint (`""` = auto) and an optional vocabulary prompt (`""` = none); a transcript carries
text and language (BCP-47 or `""`). The transcriber transcribes and closes; a per-profile factory
builds it. Port DTOs and domain value objects are distinct — never mix them; mapping happens only
in the voice app (adding segment start time from the session timeline and transcript
validation). MVP: one request per segment after VAD. Streaming STT is future: a separate
streaming transcriber without changing the one-shot port.

**TTS**: a request carries text, voice (`""` = default voice from the profile), language (BCP-47;
`""` = auto/not set) and speed (`0` = default; `>0` = multiplier, `1.0` = normal). A one-shot clip
is mono float32 PCM in `[-1,1]` at the actual engine rate, always mono in MVP. A streaming chunk
is mono float32 in `[-1,1]` with a rate constant per stream; streams yield chunks in arrival
order, end-of-stream after the last chunk and promptly when the context is cancelled or close is
called. Close is idempotent, cancels the request and unblocks receive; after close receive ends
with end-of-stream, while a context-cancelled stream returns the context error. An optional
streaming synthesizer embeds the one-shot synthesizer and adds a streaming call.

Adapters return unpacked mono float32 PCM; resampling to the playback device is the pipeline's
job. Zero-valued request fields mean "take the default from the profile configuration" (engine
parameters live in the profile). Non-streaming adapters (`openai` TTS) stay on the one-shot path;
the app type-asserts the built synthesizer for streaming. Streaming PCM has no total-size cap
in the adapter by default; it is bounded by cancellation, the 60 s stream idle timeout that
resets on progress, and an optional explicit positive timeout; bounded queues, size limits and
the phrase queue live in the app
([ADR-0011](../decisions/0011-streaming-tts.md)).

Adapter obligations (full parameter reference: [engines.md](engines.md),
[providers.md](providers.md)):

- `openai` STT/TTS: profile model is required (empty → `ErrInvalidRequest`). STT language
  resolves request → profile language → omitted; empty transcript text passes through and the
  app treats it as `NoSpeechDetected` (not a failure); transcript language is always `""`. TTS
  voice = request → profile voice → default `alloy`; non-zero speed outside `[0.25, 4.0]` →
  `ErrInvalidRequest` before HTTP; response WAV becomes a clip with the header rate.
- `omnivoice` TTS: endpoint base URL **without** `/v1`; response format `pcm` (default, chunked
  s16le 24 kHz mono streamed in real time; implements streaming with odd-byte carry) or `wav`
  (one-shot RIFF; streaming wraps one chunk), others → `ErrUnsupportedCapability`. Defaults:
  `instructions: "mita"`, `language: "ru"`, `response_format: "pcm"`, voice optional and
  omitted; speed `[0.25, 4.0]` (request speed > 0 wins), duration in `(0, 300]` else
  `ErrInvalidRequest`, `num_step` (`steps` alias), two-state booleans always sent explicitly;
  one-shot responses capped at 64 MiB; capabilities: streaming, formats `pcm`/`wav`, sample rate
  24000, sound tags, no voice list.

Sentinels (checked with `errors.Is`): `ErrInvalidRequest`, `ErrUnsupportedCapability`, provider
sentinels `ErrProviderUnavailable`, `ErrProviderUnauthorized`, `ErrRateLimited`,
`ErrContextLengthExceeded`, `ErrNoActiveProfile`, `ErrInvalidDevice`/`ErrDeviceUnavailable`, and
decision sentinels `ErrInvalidDecisionResponse`, `ErrDecisionRefused`,
`ErrDecisionLowConfidence`; adapters map provider HTTP statuses/errors to these.
`ErrDialogueNotFound` remains a declared legacy sentinel, but no conversation/dialogue-ID lookup
exists.

## Active profiles and audio preferences

Active audio profiles (declared by voice, implemented over settings by the directed
`audioprefs` adapter in the composition root tree — voice does not import settings) expose the
active STT and TTS profile IDs. An empty profile ID
means no engine selected → `ErrNoActiveProfile` (not an empty string with `nil`). The app builds
the transcriber and synthesizer strictly by the passed profile ID: the STT profile is resolved
per transcription fragment and the TTS profile per reply. A profile change applies to the next
fragment or reply; on `ErrNoActiveProfile` the fragment or turn fails and the session returns to
`listening` (or `idle` if the mic is off).

Audio preferences (declared by voice, implemented over settings by the directed `audioprefs`
adapter in the composition root tree):

| Method | Contract and read timing |
|---|---|
| `CapturePreferences` | barge-in (default `true` fresh/legacy-missing, saved `false` honored; off drops frames while any reply is active including `thinking` and `speaking`; change applies next frame, resets VAD/segmenter and recovers an in-flight interruption draft without auto-send), sensitivity dBFS (default `-50`, next start only) and dictation pauses (`fragmentSilenceMs` default `200` `1..10000`, `sendSilenceMs` default `2500` `1..60000`, send ≥ fragment; frozen per draft, change applies next draft); per frame; read error keeps last known |
| `MicrophoneEnabled` | microphone capability, default `true`; read when claiming/starting a mic intent, completing an async capture open and starting the monitor; off/unreadable fails closed (`ErrMicrophoneDisabled`); read again during reconcile |
| `LilyVoiceEnabled` | spoken-reply capability, default `true`; read once at reply start (off/unreadable makes the turn silent) and again during reconcile; enabling never resurrects a silent turn; independent of mic state and reply origin |
| `PlaybackVolume` | startup volume `[0,1]` read at construction; status volume initializes from it; live volume wins |
| `TTSVoice` | once per turn when the synthesizer is built; non-empty maps to request voice; empty = adapter profile/engine default |
| `TTSPhraseLimitRunes` | split limit, default 120; once per reply when the splitter is created (2 s bounded context); read error/non-positive warns and uses 120; static splitter config is an override |
| `NoiseSuppression` | toggle + 0..40 dB ceiling; read timing, live apply and error fallback: [echo-cancellation.md](echo-cancellation.md#noise-suppression) |
| `AudioInputDevice` / `AudioOutputDevice` | opaque ID, `""` = system default; read per mic open and per playback stream/reply; read error warns and uses `""` |

Preference contract: capability and capture preference reads use the committed lock-free
snapshot (never blocking behind a save) and return an error wrapping the settings not-loaded
error before the first load. Capability read errors are logged and fail closed; capture
preference read errors are logged and keep the last known values (first read: barge-in off,
sensitivity `-50`, dictation pauses `200`/`2500`). Reads are bounded by a 2 s context where a
settings read can block. `ApplyVoicePreferences` reconciles committed capabilities at runtime:
microphone
off/unreadable fences pending validation/open, stops a tap monitor before disabling capture (so
it does not reopen) and closes active capture; Lily-voice off/unreadable suppresses the current
turn's playback. It reads both preferences and joins their errors while still applying both.
Settings publishes microphone, Lily-voice, barge-in, speech-start sensitivity, both dictation
pauses and preserve-thinking together in the snapshot on load and commit. The UI settings backend is
decorated so only the two voice capability writes
delegate to the standard-library `internal/voiceprefs` coordinator; other settings writes go
directly to settings. After a successful capability write with the settings lock released, the
coordinator synchronously calls voice reconcile; an unavailable voice backend is a no-op and
reconcile errors are logged only, never failing the settings write. The unavailable voice backend
lives in `internal/voice/app` without UI or settings imports
([ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
[ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).

After startup the live volume is authoritative (UI persists playback volume via the debounced
settings update; a mid-debounce settings read must not overwrite it); enabling the mic or opening
a playback stream applies the current in-memory volume. The pending barge-in continuation queue
lives in the voice app and is cleared on `DisableMic`
([ADR-0007](../decisions/0007-barge-in-arbiter.md),
[ADR-0010](../decisions/0010-decision-model-arbiter.md)). The continuous draft contract lives in
[Voice draft](#continuous-voice-draft) and draft deadlines in
[audio-pipeline.md](audio-pipeline.md#continuous-voice-draft). One voice service owns one voice
session by design; future integrations (e.g. Discord per voice channel) create one service per
channel/session. Toggling noise suppression does not reset AEC.

## Voice activity detection

The detector reports its frame size in samples at 16 kHz (Silero: 512), returns the speech
probability in `[0,1]` for the next sequential frame (the adapter keeps internal state), and
offers reset and close. The factory creates an independent detector with its own ONNX Runtime
session and tensors for one voice session (sessions share no detector state or lock; only the
ORT environment is process-wide).

The port returns a probability rather than a speech start/end decision: thresholds, minimum
duration and segment stitching are domain/application rules testable without ONNX. Each voice
session creates one detector and owns it (close on session stop); no shared singleton. ORT
library path and environment initialize once in the composition root; sessions and tensors are
per instance. The adapter requires cgo; `!cgo` stubs register no factory and the service reports
`available=false` (`!cgo` is for compilation/unit tests only; build/CI contract is CGO-only —
[ADR-0005](../decisions/0005-cgo-audio-build.md)). Silero details:
[audio-pipeline.md](audio-pipeline.md).

## Echo cancellation

Constants: sample rate 48000, frame size 480 (mono 48 kHz, 10 ms frames), active-reference RMS
`1e-4` (reference RMS above which a frame counts as active playback, ~-80 dBFS).

- **Render reference**: receives playback samples sent to the device — post-volume, interleaved
  in the stream's negotiated format; called from the playback device callback, must be
  non-blocking, allocation-free and panic-free (the producer drops old samples rather than
  waiting).
- **Noise suppression**: enabled is the master switch (off bypasses denoise and residual echo
  suppression, leaving linear AEC active); dB is the maximum ceiling (0..40).
- **Options**: latency hint is the expected reference-to-mic delay used as starting alignment
  until calibration measures the lag (`0` = unknown); suppression is an optional initial
  preference (nil uses factory defaults).
- **Stats**: lag is the latest measured reference-to-mic delay (hint until calibrated; may vary);
  shift is the anchored reference delay before the adaptive filter and moves only on realignment;
  correlation is the normalized correlation of the latest accepted calibration, matching lag;
  calibrated means at least one calibration succeeded; realignments counts shift changes applied
  by calibration.

The echo-dominance gate, its per-frame echo evidence and its provisional startup diagnostics
were removed (product decision 68; [ADR-0019](../decisions/0019-echo-dominance-gate.md) is
historical).

The canceller removes echo in place: processing takes mono 48 kHz slices of 480 samples, writes
the cleaned signal to the input buffer and returns only an error (the SpeexDSP adapter always
returns nil; panics are programmer errors). On an error the frame is unreliable: the caller may
reset and retry once, then bypass. Panics (frame length mismatch, process after close) are
programmer errors, not recovered. `OnReferenceDiscontinuity` reports a reference continuity gap
(called after the frame with the gap) or a playback generation change (called before the first
frame under the new generation); implementations drop reference-history state that assumed
continuity without changing alignment, suppression or resetting the adaptive filter (the
SpeexDSP canceller is a no-op; the hybrid clears Sparse history and any fast-recovery candidate
without resetting Speex or the handoff timeline). One owner goroutine calls process, reset,
OnReferenceDiscontinuity, stats and close; the type is not safe for concurrent use. Reset clears
the filter, calibration history and fast-recovery state, keeping the current alignment as
starting point and preserving the latest noise suppression configuration. Setting noise
suppression applies live (no-op without a preprocessor) and later
resets keep it. Close releases native resources, is idempotent, and processing panics after
close. The factory creates one canceller per voice session with its own adaptive filter and
alignment state.

Semantics: the echo-canceller dependency is optional; `nil` bypasses AEC and keeps the legacy
capture path. Bootstrap wires the progressive Sparse→Speex hybrid. One canceller per mic session
runs on the capture-reader goroutine, the only caller of process/reset/OnReferenceDiscontinuity/
stats/set-suppression/close; the playback callback reaches only the reference push. With AEC
active the app requests 48 kHz mono capture and runs the echo stage before 16 kHz
resampling/framing; the reference ring is per mic session, attached to the playback request (nil
when bypassed/inactive), and rebuilt on every newly published negotiated playback info
generation. Latency hint is always 0 today (the audio library exposes no device latency).
Engine, alignment, reference continuity, stage failure policy, limitations and the pending P3/P6
hardware gate are owned by [echo-cancellation.md](echo-cancellation.md); gate status:
[echo-cancellation.md#verification-and-pending-gates](echo-cancellation.md#verification-and-pending-gates).
`bargeIn` defaults on for fresh and legacy-missing settings; explicit saved `false` is honored.

## Interruption port

Voice keeps only the policy boundary it consumes; arbitration policy itself (settings snapshot,
history, budget, model invocation, threshold, fallback, defaults) is owned by Lily
([barge-in.md](barge-in.md), [domain-model.md](domain-model.md#context-lily-core)). Decisions are
`yield`, `continue`, `retort`, `silence`. Preparation is opaque with a configured predicate
(Lily's prepared snapshot wrapper); input is current reply plus the combined user draft (no conversation ID);
the result carries decision, directive, fallback, attempted, failed, duration, profile ID,
decision token usage, decision detail and error. The interruption dependency is required (`nil` →
`ErrInvalidOption`); bootstrap adapts Lily's prepare/resolve over the same entity. A preparation
error logs the arbiter-config read failure and leaves the draft unconfigured (immediate yield
when ready). Timeout values and stage boundaries are owned by
[barge-in.md](barge-in.md#interruption-policy). Voice applies the returned decision, uses the
directive only for retort, and records decision usage from attempted, failed, duration, profile,
tokens and detail; it does not classify fallbacks or read arbiter settings. For `silence` it
cancels/drains like `yield`, appends the pending queued drafts plus the current combined draft
as user messages without a reply, and emits `voice.interruption` only after that commit
(including a superseded commit, for history reconciliation, without touching a newer turn); a
write failure reports `failed to save message` without the event or automatic retry.

Decision-model types and sentinels (`ErrInvalidDecisionResponse`, `ErrDecisionRefused`,
`ErrDecisionLowConfidence`) live in the Lily ports; the provider-protocol adapter only speaks the
decision protocol. Request/response and profile params are in
[providers.md](providers.md#decisions-typesafe-jev-protocol) and [engines.md](engines.md). The
state shape, context budget, prompts, outcome semantics, fallback classification and
`voice.interruption` payload are owned by [barge-in.md](barge-in.md).

## Continuous voice draft

The voice service owns one continuous voice draft independently of the reply and session state.
The frontend never edits draft text in place or sends it automatically; the draft is a read-only
preview with a Go-authoritative countdown. Workflow, deadlines, bounded FIFO and ducking live in
[audio-pipeline.md](audio-pipeline.md#continuous-voice-draft); interruption decisions in
[barge-in.md](barge-in.md); decisions in
[ADR-0039](../decisions/0039-continuous-voice-draft.md).

- **Snapshot and event**: `GetVoiceStatus().draft` and `GetVoiceDraft()` return the
  authoritative `VoiceDraft` snapshot. Wails event `voice.draft` carries the same payload. Its
  `version` is monotonic and strictly increases on each emitted change; consumers ignore any
  payload with `version <= lastAppliedVersion` and use the snapshot on connect/mount (an older
  snapshot never overwrites a newer event). Draft payloads are ephemeral and out of band: never
  buffered in the voice event queue, spooled, logged or persisted.
- **Fields**: `version`, `status` (`idle`/`capturing`/`transcribing`/`recoverable`), `text`
  (combined finalized fragments joined by single spaces in speech order), `countdownMs` (Go
  ms until auto-send; `0` when not counting), `autoSend` (automatic submission armed),
  `recoverable` (text retained for manual recovery), `pendingFragments` (accepted fragments not
  yet recognized: queued plus in flight) and optional `error` (generic label, never user
  content, for example `transcription failed` or `too many fragments`).
- **Statuses**: `idle` has empty text, zero countdown, `autoSend=false`, `recoverable=false` and
  zero pending fragments. `capturing` means speech is ongoing or the silence countdown is
  running with auto-send armed; `countdownMs` decreases from the frozen send pause on VAD frame
  boundaries (32 ms precision) while quiet and resets on renewed speech; text updates as
  fragments finish STT; slow STT never delays the countdown, and `capturing` never reports
  `countdownMs: 0` because reaching the deadline switches to `transcribing` first.
  `transcribing` means the quiet deadline elapsed (`countdownMs: 0`, `autoSend: true`); the
  draft waits for outstanding STT (`pendingFragments > 0`) and/or an interruption decision
  (`pendingFragments` may be `0` while a decision is pending). Once ready, Go sends one combined
  user message (fragments in speech order) and emits `voice.transcript` once with the combined
  text when accepted; the draft returns to `idle`. `recoverable` means automatic submission was
  disabled by Stop/microphone off, a dictation error, fragment queue overflow or turning
  barge-in off mid-interruption: `autoSend=false`, `recoverable=true`, `countdownMs: 0`,
  `text` holds all available recognized text, and accepted fragments already queued drain with
  `pendingFragments` and `version`/`text` updating as each finishes. Go never auto-sends
  recoverable text and keeps the recoverable draft until the UI dismisses it; new speech while a
  recoverable draft exists is ignored (not deferred or queued) until that dismissal.
- **Recovery action**: `DismissVoiceDraft()` clears a recoverable draft and emits `idle` with a
  new version. On `capturing`/`transcribing` it returns `voice: draft is active` and changes
  nothing; on a recoverable draft whose accepted fragments are still draining it returns
  `voice: draft is draining` and changes nothing; calling it when idle is a no-op. After
  `pendingFragments` reaches `0`, the UI may merge `draft.text` into its own typed composer
  without losing existing typed text (empty typed text becomes the recovered text; existing text
  is preserved and separated) and then dismiss; the UI never includes draft text in a voice send
  or auto-sends it.
- **Independence**: `voice.state` remains the response/session state. Draft capture can be active
  while `voice.state` is `transcribing`, `arbitrating`, `thinking` or `speaking`; countdown and
  draft readiness are never inferred from `voice.state`.
- **Privacy**: draft text is never logged, spooled or persisted outside the normal chat message
  created by an accepted send; `voice.draft` bypasses the event buffer and spool. Playback
  ducking is internal to the active stream volume and does not change `VoiceStatus.volume` or the
  saved `playbackVolume`.

## Audio devices and microphone monitor

Types: an audio device has an opaque adapter-defined ID (`""` = system default), a name and a
default flag; device listing returns inputs and outputs; sentinels are `ErrInvalidDevice`
(malformed/unknown adapter ID) and `ErrDeviceUnavailable` (enumeration/open failed for an
explicit device). The microphone level event is ephemeral: the normalized pre-cancellation
level in `[0,1]`, the highest final-input frame RMS in dBFS since the previous tick
(`inputDbfs`, clamped `-80..0`, absent when no frame arrived), its signal source (`processed`:
true when AEC processed the frame, false for raw input or standalone monitor) and an optional
error; it is never buffered or spooled. The level sink receives samples out of band at the
monitor tick rate, may be called concurrently, and must not call back into the service
synchronously.

Semantics: the device lister is optional; `nil` makes listing fail with `ErrDeviceUnavailable`;
an `!cgo`/unavailable service returns `ErrUnavailable`. Listing runs off the command loop and
needs no active session. The malgo adapter lists through its own context, uses a hex device ID,
cleans up, and wraps init/list errors as `ErrDeviceUnavailable`; explicit IDs parse strictly
(invalid → `ErrInvalidDevice`) and explicit-device init failure wraps `ErrDeviceUnavailable`
with the device ID.

Monitor: confirmed capture owns one automatic level publisher and ticker — `voice.micLevel` is
emitted during capture without `StartMicMonitor`. The normalized level is read from each
downmixed capture frame **before AEC** and resets on capture change; the final-input fields come
from the 16 kHz mono frames reaching Silero: `inputDbfs` is the highest frame RMS since the
previous tick (floor `-80`, clamped `[-80, 0]`, absent when no frame arrived) and `processed`
is true when AEC processed the frame, false when AEC is bypassed/absent (standalone monitoring
is a raw input preview). The capture pipeline stops/joins its publisher on close. Monitor start
returns once ready; a superseded start returns
`ErrMonitorSuperseded`; monitor stop is idempotent. When the mic is enabled the monitor only
records its selected device and tap intent — it creates no second ticker and opens no second
stream while capture is active. Outside capture it opens its own 16 kHz mono capture stream on
the device (`""` = system default) and publishes from its own ticker with raw input
(`processed=false`). A previous publisher is stopped and joined before a new one starts; the
sampled level and per-tick input maximum reset between captures. Applying
a microphone-on intent hands an own-stream monitor over to tapping; turning the mic off reopens
the monitor's own stream on its stored device unless the microphone capability is off/unreadable.
Stale read errors are ignored via a run-identity check. Monitor start fails with
`ErrMicrophoneDisabled` when the capability is off/unreadable. Normalized level mapping: RMS
(floor `1e-7`) → dBFS clamped `[-60, 0]` → `[0, 1]` (`(db + 60) / 60`) → smoothed per tick
(attack `0.6` on rise, release `0.15` on fall); `inputDbfs` is unsmoothed per-tick maximum
clamped `[-80, 0]`. Ticker interval defaults to `100 ms` (option must be positive or
service creation returns `ErrInvalidOption`). Events go to the optional level sink available
from the event sink (`nil` drops them), bypassing the event buffer, spool and replay queue; the
Wails event is `voice.micLevel {level, inputDbfs?, processed, error?}`.

Final-zero rule (amends [ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md)): the final
`voice.micLevel {level: 0}` (no `inputDbfs`, `processed: false`) is emitted only when the last
level source ends, determined by
whether any source exists — a capture publisher, a pending monitor open, or an own-stream monitor
publisher/stream; a bare tap marker is not a source. Thus monitor stop during active capture
neither zeroes nor disturbs the capture feed, and capture close with a pending own-stream reopen
keeps the feed alive without a zero until the monitor settles. An own-stream read error warns,
ends the monitor and emits `voice.micLevel {level: 0, processed: false, error: "microphone is
unavailable: <cause>"}`; capture read errors stay in `voice.state` (mic off with the error, no
`voice.micLevel` error); context cancellation is quiet. Under `!cgo` the backend returns empty
lists and
`available=false`, rejects monitor start with `ErrUnavailable` and accepts monitor stop as a
no-op ([ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md),
[ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)).

## Audio I/O and frame ownership

Capture request: desired sample rate (`0` = 16000), channels (`1` = mono), device ID (`""` =
system default). Capture info reports actual rate and channels. An audio frame carries
interleaved samples when channels > 1, owned by the caller only until the next read or close,
plus rate and channels. The capture stream exposes info, read (blocks until the next frame;
close unblocks read; returned samples are valid only until the next read or close because
adapters may recycle them; concurrent reads are not supported) and close. Audio input opens
capture by request.

Playback request: desired sample rate, channels, device ID and a render reference. The adapter
may negotiate another format reported in the playback stream's info; a non-nil reference
receives post-volume interleaved samples actually sent to the device; the reference ring is per
mic session and rebuilt on each newly published negotiated playback info generation. The
playback stream exposes info, write (interleaved in the negotiated format; blocks on buffer
overflow backpressure; must not retain samples after return), volume, drain (waits until the
written buffer finished playing) and close. Audio output opens playback by request.

Playback opens at the requested 48 kHz stereo default unless the request format is overridden;
adapter info is authoritative and conversion happens in the app. Device fallback, capture read
errors and adapter cleanup/close obligations are owned by
[audio-pipeline.md](audio-pipeline.md#capture-resampling-and-framing) and
[audio-pipeline.md](audio-pipeline.md#audio-devices-and-microphone-monitor); wake word remains a future separate
trigger on top of audio input ([ADR-0007](../decisions/0007-barge-in-arbiter.md),
[ADR-0013](../decisions/0013-echo-cancellation.md)).

## Voice service API and event delivery

The UI controls microphone, volume, audio devices and monitor only through the UI's thin voice
service wrapper over the voice app service (progressive Sparse→Speex AEC always on, no flag or
off switch; `bargeIn` is the hands-free barge-in toggle, default on for fresh and missing
settings with explicit saved `false` honored; noise suppression toggle + 0–40 dB level are
settings fields applied live and affect the Speex path only, not Sparse until handoff).
`ErrMicrophoneDisabled` is the backend sentinel for a microphone action rejected by the
microphone capability (wrapping the preference read error when read fails).

Status: state (`idle`/`listening`/`capturing`/`transcribing`/`arbitrating`/`thinking`/
`speaking`), available (false when the capture pipeline is incomplete or a stub), mic enabled,
volume `[0,1]`, playback message ID (assistant message whose speech is currently playing;
empty when none) and the continuous draft snapshot; no conversation ID. Service methods:
`SetMicIntent(ctx, sequence, enabled)` (UI
path; target-free boolean), `EnableMic`/`DisableMic` (app API, not bound to Wails),
`GetVoiceStatus`, `GetVoiceDraft`, `DismissVoiceDraft`, `SetVolume`, `StopPlayback(ctx, messageID)`,
`ApplyVoicePreferences` (internal voiceprefs reconcile target, not bound to Wails),
`ListAudioDevices`, `StartMicMonitor`, `StopMicMonitor`,
plus internal shared-reader callbacks for reply events, reply settlement and residual-speech
retirement. `StopPlayback` empty, mismatched, stale or already-stopped IDs are no-ops; a matching
ID silences the current assistant reply's speech without cancelling generation, emitting
`reply.cancelled`, disabling the mic or emitting TTS usage for unstarted phrases (see
[audio-pipeline.md](audio-pipeline.md)).

- **Availability boundary**: available is false when the constructed service lacks capture
  dependencies (audio input/output, VAD, transcribers, synthesizers) or bootstrap selected the
  unavailable stub. A VAD/ONNX init failure still constructs the voice service without VAD:
  available false, mic enable → `ErrUnavailable`, listing → `ErrUnavailable` (UI returns
  available false with empty lists), monitor start → `ErrUnavailable`, `EnableMic` →
  `ErrUnavailable`; capture never opens. Text-reply TTS/playback still works through the same
  service if synthesizers and audio output are wired and Lily's voice is enabled; `StopPlayback`
  remains effective. The unavailable backend in `internal/voice/app` (no UI or settings imports,
  used by `!cgo` builds and bootstrap fallback) has available false, empty devices, monitor start
  `ErrUnavailable`, monitor stop and `StopPlayback` no-ops, volume stored, empty-ID Off accepted
  as `(true, nil)`; UI hides/disables capture and device controls from availability.
- **Mic intent**: positive ordering token (`sequence <= 0` → `ErrInvalidMicSequence`);
  `enabled=false` is microphone off, `enabled=true` microphone on (target-free; no conversation
  validation). A mic-on intent when the microphone capability is off/unreadable returns
  `(false, ErrMicrophoneDisabled)` (wrapping the read error), fences pending validation/open and
  reconciles capture off; mic-off intents remain allowed. Enabling the capability again never
  starts capture. The highest sequence accepted on the command loop wins; older, reused or
  out-of-order sequences return `(false, nil)` without affecting the mic. A newer sequence
  fences earlier validation before slow work, cancels a pending capture open before slow
  validation/device work, and the loop re-checks the capability before applying an enable and
  again when an async capture open completes (an opened stream is closed on denial). A
  superseded enable returns `(false, nil)` (`ErrEnableSuperseded` maps to `false`, not surfaced);
  a newer intent keeps the fence even when it later fails validation or capture open. Validation
  and capture open run off the command loop so other commands are not blocked. Returns
  `(true, nil)` only when applied. Microphone on opens capture/VAD (shared mode), sets mic
  enabled, starts/reuses the voice session (`idle → listening` if idle); if enabled while
  `thinking`/`speaking`, state is unchanged and capture is active for barge-in when `bargeIn=true`.
  It does not cancel an already running reply/playback. Enabling while already enabled is an
  idempotent no-op (`true`) with no conversation switch or target event.
- **Capability writes**: the UI settings backend decorator routes only the two voice capability
  writes through the standard-library `internal/voiceprefs` coordinator; after a successful
  commit with the settings lock released, the coordinator synchronously calls
  `ApplyVoicePreferences`; microphone off/unknown reconciles off and Lily-voice off/unknown
  suppresses the current turn; reconcile errors are logged only. See audio preferences and
  [ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0031](../decisions/0031-hybrid-composition-boundaries.md).
- **Microphone off**: applied synchronously on the command loop, returns `(true, nil)` when
  accepted (even if already off; stopping → `ErrStopped`): closes capture, clears mic enabled,
  disables automatic submission for the active draft (accepted fragments drain into a
  `recoverable` draft with retained text; an empty draft clears to `idle`), cancels an in-flight
  arbitration without applying a decision and clears the pending continuation queue. It never
  cancels an already submitted voice send or the current LLM reply, TTS or playback and does not
  end the session: active `thinking`/`speaking` continues (an in-flight silence append still
  completes and returns to `idle`); barge-in `capturing`/`transcribing`/`arbitrating` returns to
  `speaking`; normal `capturing`/`transcribing` → `idle` if the draft was empty, otherwise the
  recoverable draft remains; `listening` → `idle`; the session moves to `idle` when no
  turn/playback remains. Barge-in is impossible while mic is off. `DisableMic` is the app-level
  wrapper; `Stop` is app-shutdown/hard teardown only, not bound to the mic button.
- **Shared reply events and turn ownership**: the voice app does not start a second reply stream.
  The reply-event callback receives every reply event from the shared `internal/turns` reader
  through the bootstrap-connected voice subscriber, with an admission sequence (1-based per
  coordinator lifetime) and a voice-origin flag (true for the
  voice service's own accepted send). It ignores events of an older admission sequence than the
  current turn and rejects a start with a lower sequence or same-sequence different message; a
  higher sequence retires an unseen/terminal previous turn. On a text-originated start it cancels
  pending unaccepted voice sends and an active non-recoverable draft (stale STT callbacks are
  inert, usage unattributed), cancels a pending/in-flight silence append, and
  retires/suppresses the previous turn's residual playback; a recoverable draft, including its
  draining accepted fragments, survives typed turns until dismissed and never becomes a message.
  A silence append that already committed still emits its transcript and
  `voice.interruption` for history reconciliation without changing the new turn. On a
  voice-originated start it marks the matching in-flight voice attempt accepted and binds held
  STT usage to the user message IDs. Reply settlement flushes usage and settles deferred voice
  sends. An accepted typed send
  after a terminal reply retires the previous reply's residual playback as an interruption before
  the new turn speaks; the finished reply stays terminal and its stored result unchanged.
  Explicit typed sends do not consult the decision model.
- **Status and volume**: status reports state, availability, mic flag, live volume, playback
  message ID (published after the playback worker installs and cleared on every detach,
  including interruption) and the current draft snapshot. `voice.state` carries the same
  playback message ID and is emitted after the worker installs. Ducking multiplies the active
  playback stream volume without changing status volume or the saved preference. At construction
  the service reads initial volume through the
  volume preference (unavailable backend gets the same value via bootstrap wiring from
  `audioprefs`; tests may pass an
  initial volume). Volume changes update live, apply to the open playback stream, and persist
  playback volume via the debounced settings update; new playback streams use the current
  in-memory value rather than re-reading a possibly stale (debounced) setting.

UI wrapper: mic intent passes the boolean through (`true` applied, `false` stale/superseded
without error) and wraps errors as `ui: set mic intent: %w`; device listing returns available,
inputs and outputs with id/name/default (unavailable voice: available false, empty non-nil
lists, no error); stop playback wraps errors as `ui: stop playback: %w`; monitor start treats
`ErrMonitorSuperseded` as success and wraps other errors as `ui: start mic monitor: %w`; monitor
stop wraps errors as `ui: stop mic monitor: %w`; dismiss voice draft wraps errors as
`ui: dismiss voice draft: %w`. The unavailable backend's stop playback is a
no-op, status returns the idle draft and empty playback message ID, and draft dismissal is a
no-op. The UI voice event sink implements the event, mic-level and draft sinks, mapping the
level event to Wails `voice.micLevel`
(`{level, inputDbfs?, processed, error?}`) and draft snapshots to `voice.draft`. Reply
events are mapped once by the shared reply sink for both text and voice turns; there is no
separate live voice reply sink and the voice app has no voice reply presentation callbacks.

Wails events (camelCase payloads from the UI): `voice.state {state, sessionId, micEnabled,
playbackMessageId, error?}`; `voice.transcript {text}`; `voice.interruption {sessionId, decision,
transcript}`; `voice.micLevel {level, inputDbfs?, processed, error?}` (ephemeral, never buffered
or spooled); and `voice.draft` with the `VoiceDraft` payload (versioned, ephemeral, out of band,
never buffered, spooled, logged or persisted). No payload
has a conversation ID. Reply events (`reply.started/delta/reasoning/tool/activity/done/failed/
cancelled`) are emitted once by the shared reader for both origins with the payloads in
[conversation-contracts.md](conversation-contracts.md#chat-ui-contract). `voice.state` is emitted
on every state change and mic toggle; `voice.transcript` carries the recognized text sent to chat
(mic on only, emitted once with the combined draft text after the turn is accepted, or for a
`silence` batch after its append commits for each saved phrase); `voice.interruption` carries
the effective decision and transcript before the state transition, except `silence`, which emits
only after a successful
append commit (also when superseded, for history reconciliation) and never on a failed or
canceled append. A silence append failure reports `failed to save message` via `voice.state`
from `thinking` and returns to `listening`/`idle`, with no `voice.interruption` and no automatic
retry. Reply-owned failures are not repeated as a `voice.state` error: the state transition is
still emitted with an empty error, leaving the error in the reply terminal event. TTS/playback
errors are voice-owned and stay local: reported only via the `voice.state` error, also when they
occur after `reply.done`. All are presentation events, not domain events. A contract check pins
event kinds and payload JSON field sets against the UI DTOs and proves the spool codec rejects
reply/move/activity events.

Event buffer and spool policy: events are delivered asynchronously through a bounded queue; memory
holds the oldest FIFO prefix of up to 256 events; the tail spills to SQLite (event spool, up to
768 records, total cap 1024); a panicking sink is isolated and logged. A new non-priority event
over the cap is dropped; priority events (voice state) evict the oldest non-priority event (memory
first, then spool, otherwise the oldest event overall), preserving FIFO order. With a nil spool
the memory-only fallback applies (256 events): a queued non-priority event is evicted first; when
every queued event is priority, a new non-priority event is dropped and a new priority event
evicts the oldest overall. Spool calls run with a 2 s timeout; errors/drops are warned with
throttling (first and every 100th); the spool is cleared once at startup before the voice service
is created (failure is a warning). Only `voice.state`, `voice.transcript` and
`voice.interruption` enter the spool; reply events, `voice.micLevel` and `voice.draft` are never
spooled.

## Event spool

An event record carries a priority flag and one serialized voice event payload. The event spool
is a thread-safe persistent FIFO with push, pop, length, evict-oldest-non-priority and clear
operations. The payload is a versioned JSON envelope (`v: 1`, kind, data) covering only the
three voice events (`voice.state`, `voice.transcript`, `voice.interruption`); unknown versions
or kinds or missing data are rejected on decode and the record dropped with a warning. Reply
events (`reply.delta`, `reply.done`, `reply.failed`, `reply.cancelled`, etc.), move events,
`voice.micLevel` and `voice.draft` never enter the spool, so reply/reasoning/tool and draft
payloads are never persisted there. SQLite storage is in [persistence.md](persistence.md); policy and limits:
[ADR-0008](../decisions/0008-voice-playback-and-event-spool.md).

## Voice usage entries

Usage kinds are `stt`/`tts`/`decision`; outcomes are `ok`/`failed`/`cancelled`. Speech usage
carries kind, message ID (user message for STT, assistant reply for TTS; `""` = unattributed),
session ID, profile ID, outcome, duration (one-shot TTS / STT wall time), time to first audio
(streaming TTS first audio / one-shot TTS duration) and whether it is known, audio in, characters
in, audio out. Decision detail carries question key, model choice, confidence, threshold,
probabilities, refusal, response ID, model, provider, effective outcome
(`yield`/`continue`/`retort`/`silence`), fallback (`""` only when the model decision was applied;
else `low_confidence`/`refused`/`invalid_response`/`provider_error`/`rate_limited`/`unauthorized`/
`invalid_request`/`timeout`/`cancelled`) and raw response. Decision usage carries kind, message ID
(interrupted assistant reply; `""` = unattributed), session ID, profile ID, outcome, duration,
tokens and whether known, detail. The usage recorder records speech and decision usage; a nil
recorder is a no-op. No entry has a conversation ID.

Recording contract: the optional usage recorder is held by the service; nil disables recording.
Calls run off the loop in goroutines tracked by the service with a detached 2 s context (warn-log
on error; stop waits for pending records). STT: one entry per transcription attempt including
empty transcripts (`ok`) and failures; profile ID is the resolved STT profile; audio in is the
fragment duration; a successful transcript's usage is held and bound to the combined draft's
single user message ID on dialogue start (all fragments of the draft bind to that message) or to
the appended message ID on a committed silence append (including a superseded commit that saved
its messages). Usage is released unattributed on stale/aborted/late attempts, Stop or dictation
errors that enter recoverable recovery, recoverable dismissal, pending-queue overflow and
failed/canceled silence appends without a commit. TTS: one
entry per phrase; one-shot duration equals time to first audio and audio out comes from the clip;
streaming records time to first audio as the first non-empty chunk (playback-paced total duration
is not stored as synthesis duration), characters in as the phrase rune count, and
cancelled/failed outcomes keep observed data; message ID is the assistant reply. Stopping
playback or a Lily-voice-suppressed turn preserves usage recorded for already-played phrases,
records a synthesis cancelled in flight as `cancelled`, and records no TTS usage for suppressed
phrases that never started synthesis. Decision: one entry per attempted Lily resolution
(attempted flag set; unconfigured/pre-decision failures are not recorded) with profile ID from the
result; message ID is the active interrupted assistant reply, else `""`; outcome is `ok` when not
failed else `failed`; duration is Lily's decision-stage duration (excludes history, includes
build/call/close); tokens are known only when the provider returned usage (parsed before semantic
validation and returned on refusal/invalid-answer errors; empty or all-null usage is not
reported); detail is mapped by bootstrap from Lily's resolved decision/fallback and answer
snapshot (threshold always recorded when an answer was read). Per-message attribution, deferred
STT release rules, ledger mapping, pricing and report semantics:
[statistics.md](statistics.md).

## Compatibility

- `!cgo` stubs exist for compilation/unit tests only: the VAD factory is not registered, available
  is false, listing returns `ErrUnavailable`/empty device lists, monitor start returns
  `ErrUnavailable`, monitor stop is a no-op; build/CI contract is CGO-only
  ([ADR-0005](../decisions/0005-cgo-audio-build.md)).
- Nil echo canceller bypasses AEC and keeps the legacy capture path; the legacy reference read
  path stays sample/resampler bit-exact and gaps never reset the resampler.
- Streaming STT is future (separate streaming transcriber, current transcriber unchanged);
  streaming TTS is optional and non-streaming adapters stay one-shot.
- No conversation ID, conversation targets, targeting arguments, exchange-move handling or
  conversation-created voice events exist in state, transcript, interruption or usage (removed
  by [ADR-0028](../decisions/0028-one-lily-one-history.md)). Voice interruption has no legacy
  emotion/style/retort fields. Arbitration types and decision sentinels live in Lily, not voice;
  voice's interruption port replaces the former arbiter abstraction; assistant-message recording
  is not part of the dialogue port.
- Noise suppression is two-state plus dB ceiling; legacy settings missing fields load as
  `true`/15 while explicit `false`/0 are preserved. Dictation pauses are two positive-integer
  milliseconds fields (`fragmentSilenceMs`/`sendSilenceMs`, default `200`/`2500`, send ≥
  fragment); legacy settings missing them load those defaults, explicit values are preserved and
  both are always written on save; out-of-range or cross-field-invalid values fail with their
  domain sentinels.
- Voice capabilities microphone and Lily voice are two-state, default `true`; legacy settings
  files missing them load `true`, explicit `false` is preserved, and the file DTO always
  serializes both pointer fields. Capability read errors fail closed (microphone off, Lily's
  voice off). `voice.micLevel` is emitted automatically during capture; the final zero follows
  the source rules above. The event adds optional `inputDbfs` and a `processed` source flag; the
  normalized `level` remains the pre-cancellation level for existing consumers, and payloads
  missing the new fields leave the input reading absent and source unknown.
- UI contract: chat-header voice indicator and old composer mic button are replaced by the main
  window's voice panel, rendered inline in the chat composer control row and as the settings
  bottom panel; the composer carries a read-only voice draft preview separate from typed text
  and the panel carries the dictation countdown; UI rules live in
  [design/voice.md](../design/voice.md) and [design/chat.md](../design/chat.md#composer).
- Reply reasoning/tool/activity reach the UI through the shared reader's Wails events, not a
  voice-owned live sink; stored artifacts remain on the message for reconciliation; speech
  eligibility signals and playback rules are owned by
  [audio-pipeline.md](audio-pipeline.md#speech-eligibility-and-live-voice-activity).

## Verification and pending gates

Automated checks cover voice timing and hardware strategy
([testing-voice.md](../standards/testing-voice.md)), adapter contracts
([testing.md](../standards/testing.md)), event payload/spool contract (including ephemeral
`voice.draft`), continuous draft status, deadlines, bounded FIFO, recovery and dismissal,
ducking, capture preferences and speech-start sensitivity, speech eligibility and single-dialogue
sharing; the real-provider suite is manual only
([ADR-0021](../decisions/0021-real-provider-integration-tests.md)).

**Pending hardware gate**: P3/P6 owner-hardware verification of the combined Sparse→Speex hybrid
remains open before hardware acceptance; status, required evidence and consequence are owned by
[echo-cancellation.md](echo-cancellation.md#verification-and-pending-gates). The pending
acceptance criterion includes no VAD speech start and no STT request from echo-only windows.
The echo-dominance gate and its diagnostics were removed (product decision 68; ADR-0019 is
historical). Real providers, audio hardware, the native desktop shell and a live/user database
remain unverified for the voice contracts.

## References

- [ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md),
  [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md),
  [ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0018 TTS phrase limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0019 echo-dominance gate (historical, withdrawn)](../decisions/0019-echo-dominance-gate.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0031 strict composition root](../decisions/0031-hybrid-composition-boundaries.md),
  [ADR-0034 silence as a barge-in outcome](../decisions/0034-silence-barge-in-outcome.md),
  [ADR-0038 manual microphone sensitivity](../decisions/0038-manual-microphone-sensitivity.md),
  [ADR-0039 continuous voice draft](../decisions/0039-continuous-voice-draft.md)
- [audio-pipeline.md](audio-pipeline.md), [echo-cancellation.md](echo-cancellation.md),
  [barge-in.md](barge-in.md), [engines.md](engines.md), [providers.md](providers.md),
  [statistics.md](statistics.md), [ports.md](ports.md)
