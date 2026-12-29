# Voice contracts

Status: Current
Scope: `voice/ports` interfaces and the voice service boundary: speech ports, active profiles and
audio preferences, voice capabilities and playback stop, VAD, echo cancellation, the
interruption-policy port, audio devices and monitor, audio I/O and buffer ownership, voice service
API, event spool and voice usage entries. Workflow behavior (segmentation, playback, suppressed and
stopped turns, barge-in fallback, AEC tuning) is in
[audio-pipeline.md](audio-pipeline.md), [echo-cancellation.md](echo-cancellation.md) and
[barge-in.md](barge-in.md).

## Speech ports

Transcription (STT): `AudioSegment{Samples []float32 (mono float32 PCM in [-1,1], 16 kHz),
SampleRate int (16000)}` with `Duration()`; `TranscribeRequest{Audio, Language (BCP-47 hint; ""
= auto), Prompt (optional vocabulary hint; "" = none)}`; `Transcript{Text, Language (BCP-47 or
"")}`. `Transcriber` has `Transcribe(ctx, req) (Transcript, error)` and `Close()`;
`TranscriberFactory.Build(ctx, profileID) (Transcriber, error)`. `ports.AudioSegment`/`ports.
Transcript` are port DTOs while `domain.SpeechSegment`/`domain.Transcript` are aggregate VOs;
never mix them. Mapping happens only in `voice/app` (`AudioSegment` → `SpeechSegment` adds
`StartedAt` from the session timeline; `Transcript` → `domain.Transcript` validation); reverse
conversions are not needed. MVP: one request per segment after VAD. Streaming STT is future: a
separate `StreamingTranscriber` (`OpenStream(ctx) (TranscriptStream, error)`) without changing
`Transcriber`.

Synthesis (TTS): `SynthesizeRequest{Text, Voice ("" = default voice from the profile), Language
(BCP-47; "" = auto/not set), Speed float64 (0 = default; >0 = multiplier, 1.0 = normal)}`;
`AudioClip{Samples []float32 (mono float32 PCM in [-1,1]), SampleRate (actual engine rate),
Channels (always 1 in MVP)}`; `Synthesizer` has `Synthesize(ctx, req) (AudioClip, error)` and
`Close()`; `SynthesizerFactory.Build(ctx, profileID) (Synthesizer, error)`. `AudioChunk{Samples
[]float32, SampleRate}` (mono float32 in [-1,1]; rate constant per stream); `AudioClipStream`
has `Recv() (AudioChunk, error)` (chunks in arrival order; `io.EOF` after the last chunk and
promptly when the context is cancelled or `Close` is called) and `Close() error` (idempotent,
cancels the request and unblocks `Recv`; after `Close` `Recv` returns `io.EOF`, while a
context-cancelled stream returns the context error). Optional `StreamingSynthesizer` embeds
`Synthesizer` and adds `SynthesizeStream(ctx, req) (AudioClipStream, error)`.

Adapters return unpacked PCM (mono float32): one-shot `AudioClip` or streamed `AudioChunk`s;
resampling to the playback device is the audio pipeline's job. Zero-valued request fields mean
"take the default from the profile configuration" (engine parameters live in `Profile.Params`).
Non-streaming adapters (`openai` TTS) stay on the one-shot path; `voice/app` type-asserts the
built synthesizer for `StreamingSynthesizer`. Streaming PCM has no total-size cap in the adapter
by default; it is bounded by cancellation, the 60 s stream idle timeout that resets on progress,
and an optional explicit positive `WithTimeout`; bounded queues, size limits and the phrase queue
live in `voice/app` ([ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md)).

Adapter obligations (full parameter reference — [engines.md](engines.md),
[providers.md](providers.md)):

- `openai` STT/TTS: `Profile.Model` required (empty → `ErrInvalidRequest`). STT language resolves
  request → `Profile.Params.language` → omitted; empty transcript text passes through and
  `voice/app` treats it as `NoSpeechDetected` (not a failure); `Transcript.Language` is always
  `""`. TTS `voice` = request → `Profile.Params.voice` → default `alloy`; non-zero `Speed` outside
  `[0.25, 4.0]` → `ErrInvalidRequest` before HTTP; response WAV → `AudioClip` (rate from header).
- `omnivoice` TTS: endpoint base URL **without** `/v1`; `response_format` `pcm` (default, chunked
  s16le 24 kHz mono streamed in real time; implements `StreamingSynthesizer` with odd-byte carry)
  or `wav` (one-shot RIFF; `SynthesizeStream` wraps one chunk), others →
  `ErrUnsupportedCapability`. Defaults `instructions: "mita"`, `language: "ru"`,
  `response_format: "pcm"`, `voice` optional and omitted; `speed` `[0.25, 4.0]` (request `Speed >
  0` wins), `duration` in `(0, 300]` else `ErrInvalidRequest`, `num_step` (`steps` alias),
  `denoise`/`preprocess_prompt` plain two-state booleans always sent explicitly; one-shot
  responses capped at 64 MiB; capabilities `Streaming: true`, `Formats: ["pcm", "wav"]`,
  `SampleRates: [24000]`, `SoundTags`; no voice list.

Sentinels (`voice/ports`, checked with `errors.Is`): `ErrInvalidRequest`,
`ErrUnsupportedCapability`, provider sentinels `ErrProviderUnavailable`,
`ErrProviderUnauthorized`, `ErrRateLimited`, `ErrContextLengthExceeded`, `ErrNoActiveProfile`,
`ErrDialogueNotFound` (Dialogue port), `ErrInvalidDevice`/`ErrDeviceUnavailable` (audio devices)
and decision sentinels `ErrInvalidDecisionResponse`, `ErrDecisionRefused`,
`ErrDecisionLowConfidence`; adapters map provider HTTP statuses/errors to these.

## Active profiles and audio preferences

`ActiveAudioProfiles` (declared by `voice`, implemented over `settings/app` in the composition
root — voice does not import settings) has `ActiveSTTProfile(ctx)` and `ActiveTTSProfile(ctx)
(engines.ProfileID, error)`. An empty `ProfileID` = no engine selected → `ErrNoActiveProfile`
(not an empty string with `nil`). Before a voice turn `voice/app` gets the active `ProfileID`s and
calls `TranscriberFactory.Build`/`SynthesizerFactory.Build`; factories assemble strictly by the
passed `ProfileID`. A profile change applies to the next turn; on `ErrNoActiveProfile` the turn
fails and the session returns to `listening` (or `idle` if mic is off).

`AudioPreferences` (declared by `voice`, implemented over `settings/app` in the composition
root):

| Method | Contract and read timing |
|---|---|
| `BargeInEnabled(ctx)` | default `true` for fresh and legacy-missing settings, explicit saved `false` honored; read before deciding whether `speaking` frames are processed (barge-in) or dropped (half-duplex fallback); a change applies to the next frame/speech decision and resets VAD/segmenter when mic is on (not AEC) |
| `MicrophoneEnabled(ctx)` | user microphone capability, default `true`; read when claiming/starting a mic intent, completing an async capture open and starting the monitor; off or unreadable fails closed (`ErrMicrophoneDisabled`); read once more during `ApplyVoicePreferences` |
| `LilyVoiceEnabled(ctx)` | user spoken-reply capability, default `true`; read once at reply start (off or unreadable makes the turn silent) and again during `ApplyVoicePreferences`; enabling never resurrects a silent turn |
| `PlaybackVolume(ctx)` | startup volume `[0,1]` read at construction; `VoiceStatus.Volume` initializes from it; live `SetVolume` wins |
| `TTSVoice(ctx)` | once per turn when the synthesizer is built; non-empty maps to `SynthesizeRequest.Voice`; empty = adapter profile/engine default |
| `TTSPhraseLimitRunes(ctx)` | phrase split limit, default 120; read once per reply when the turn's `SentenceSplitter` is created (2 s bounded context); read error/non-positive warns and uses `DefaultSentenceSplitterConfig()` (120); `WithSentenceSplitterConfig` is a static override |
| `NoiseSuppression(ctx)` | toggle + 0..40 dB ceiling; read timing, live apply and error fallback are in [echo-cancellation.md](echo-cancellation.md#noise-suppression) |
| `AudioInputDevice(ctx)` / `AudioOutputDevice(ctx)` | opaque ID, `""` = system default; read in `openCapture` (per mic open) and `openPlaybackStream` (per stream/reply); read error warns and uses `""` |

`AudioPreferences` is implemented in bootstrap by `settingsAudioProfiles`: capability methods read
the committed lock-free `settings/app.Service.VoiceCapabilitiesSnapshot()` (never blocking behind
a save) and return an error wrapping `settings/app.ErrNotLoaded` before the first settings load;
read errors are logged and fail closed. `voice/app` bounds preference reads with a 2 s context.
`ApplyVoicePreferences(ctx)` reconciles the committed capabilities at runtime: microphone off or
unreadable fences pending mic validation/open, stops a tap monitor before disabling capture (so it
does not reopen), and closes active capture; Lily's voice off or unreadable suppresses the current
turn's playback. Reconcile reads both preferences and joins their errors while still applying both.
`settings/app` publishes `microphoneEnabled`/`lilyVoiceEnabled`/`preserveThinking` together in the
preference snapshot on load and commit. Bootstrap wraps the backend passed to
`ui.NewSettingsService`: after a successful capability write (settings lock released) it
synchronously calls voice `ApplyVoicePreferences(ctx)`; an unavailable voice backend is a no-op and
reconcile errors are logged, never failing the settings write
([ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)).

After startup the live `SetVolume` value is authoritative (UI persists `playbackVolume` via the
debounced settings update; a mid-debounce settings read must not overwrite it); enabling the mic
or opening a playback stream applies the current in-memory volume. The pending utterance queue
lives in `voice/app` and is cleared on `DisableMic`
([ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
[ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md)). One
`voice/app.Service` owns one voice session by design; future integrations (e.g. Discord per
voice channel) create one Service per channel/session. Toggling noise suppression does not reset
AEC.

## Voice activity detection

`VoiceActivityDetector`: `FrameSize() int` (samples in one 16 kHz frame; Silero: 512);
`ProcessFrame(ctx, frame []float32) (speechProb float64, err error)` (probability in `[0,1]` for
the next sequential frame; adapter keeps internal state); `Reset() error`; `Close() error`.
`VoiceActivityDetectorFactory.New(ctx) (VoiceActivityDetector, error)` creates an independent
detector with its own ONNX Runtime session and tensors for one `VoiceSession` (sessions do not
share detector state or a lock; only the ORT environment is process-wide).

The port returns a probability rather than a speech start/end decision: thresholds, minimum
duration and segment stitching are domain/application rules testable without ONNX. Each
`VoiceSession` calls `New(ctx)` once and owns the detector (`Close` on session stop); no shared
singleton. `ort.SetSharedLibraryPath`/`ort.InitializeEnvironment` run once in the composition
root; `AdvancedSession` and tensors are per instance. The adapter requires the `cgo` tag; `!cgo`
stubs register no factory and `VoiceService` reports `available=false` (`!cgo` is for
compilation/unit tests only; build/CI contract is CGO-only —
[ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md)). Silero details —
[audio-pipeline.md](audio-pipeline.md).

## Echo cancellation

Constants: `EchoSampleRate = 48000`, `EchoFrameSize = 480` (mono 48 kHz, 10 ms frames),
`EchoRefActiveRMS = 1e-4` (reference RMS above which a frame counts as active playback,
~-80 dBFS).

`RenderReference` receives playback samples sent to the device (`PushRender(samples []float32)`):
post-volume, interleaved in the stream's negotiated `PlaybackInfo` format; called from the
playback device callback, must be non-blocking, allocation-free and panic-free (the producer drops
old samples rather than waiting). `NoiseSuppression{Enabled bool, Db int}`: `Enabled` is the
master switch (off bypasses denoise and residual echo suppression, leaving linear AEC active),
`Db` is the maximum suppression ceiling in dB (0..40). `EchoOptions{LatencyHint time.Duration
(expected reference-to-mic delay used as starting alignment until calibration measures the lag;
0 = unknown), Suppression *NoiseSuppression (optional initial preference; nil uses factory
defaults), Evidence bool (per-frame echo evidence; false is the production default and returns
zero evidence without computing it)}`. `EchoStats{Lag (latest measured reference-to-mic delay;
hint until calibrated; may vary), Shift (anchored reference delay before the adaptive filter;
moves only on realignment), Correlation (normalized correlation of the latest accepted
calibration, matching Lag), Calibrated (at least one correlation calibration succeeded),
Realignments (reference shift changes applied by calibration)}`.

`EchoEvidence` is the per-frame evidence returned alongside `Process`; the zero value means "no
evidence" and must never gate a frame. `Supported` separates an unsupported/stale measurement from
a genuinely low `Coherence` (when false the caller must pass the frame); `Fresh` separates a
newly measured rolling observation from a held value (a held `Coherence` may remain supported but
must never authorize a gate). Fields: `RefActive` (reference active per `EchoRefActiveRMS`, not
underrun/stale silence), `Supported` (coherence from a complete continuous window under current
alignment and confirmed lag), `Fresh` (measured on this `Process` call), `LagConfirmed` (aligned
echo delay trusted for this frame — post-gap confirmation), `Coherence` (0..1 energy-normalized
correlation of cleaned output vs delayed raw reference), `CleanRMS`, `WindowSamples` (zero when
disabled), `IntervalFrames` (zero when disabled), `Provisional` (`ProvisionalEchoEvidence`:
observation-only startup/reconvergence evidence from a bounded delay-search correlation
independent of calibration; diagnostics only, never gate input, zero value means unavailable; a
failed provisional search reports `Fresh=false` with zero candidate fields).
`ProvisionalEchoEvidence` fields: `RefActive` (reference frame active playback), `Fresh` (new
candidate computed on this `Process` call; false holds the previous candidate or means
unavailable — a computation with negligible window energy or no admissible reference reports
`Fresh=false` with zero candidate fields), `Coherence` (0..1 energy-normalized correlation of the
cleaned output window vs the reference delayed by `LagSamples`), `LagSamples` (candidate
reference-to-mic echo delay in samples at `EchoSampleRate`, excluding the preprocessor output
delay, which the estimator accounts for internally), `LagStable` (consecutive fresh candidates
stayed within the estimator's stability tolerance; false until enough fresh updates exist),
`SecondPeakCoherence`/`SecondPeakLagSamples` (highest correlation and delay at a competing peak
separated from `LagSamples` by the estimator's exclusion), `MaxLagSamples` (highest delay
searched for this candidate, bounded by available active history; `0` on the first candidate,
which searches acoustic lag 0 only until the preprocessor output delay is covered),
`WindowSamples`/`IntervalFrames` (provisional window and update cadence; zero when evidence is
disabled).

`EchoCanceller` removes echo in place. `Process(mic, ref []float32) (EchoEvidence, error)`: mono
48 kHz slices of `EchoFrameSize` samples; writes the cleaned signal to `mic` and returns per-frame
evidence. On an error the evidence is zero and the frame is unreliable: the caller may `Reset` and
retry once, then bypass. Panics (frame length mismatch, `Process` after `Close`) are programmer
errors, not recovered. One owner goroutine calls `Process`, `Reset`, `Stats` and `Close`; the
type is not safe for concurrent use. `InvalidateEvidence()` clears the rolling evidence window
and the provisional startup-evidence window and marks the currently aligned lag untrusted (if
calibration had completed) without changing alignment, the adaptive filter or suppression.
`Reset()` clears the adaptive filter and calibration history, keeping the current alignment as
starting point and preserving the latest noise suppression configuration.
`SetNoiseSuppression(config)` applies live to the preprocessor; no-op when the engine has no
preprocessor, and subsequent `Reset` calls keep it. `Stats()
EchoStats`. `Close()` releases native resources; idempotent; `Process` panics after `Close`.
`EchoCancellerFactory.New(ctx, opts EchoOptions)` creates one canceller per voice session (own
adaptive filter and alignment state).

Semantics: `voice/app.Dependencies.Echo` is optional `EchoCancellerFactory`; `nil` bypasses AEC
and keeps the legacy capture path. Bootstrap wires the progressive Sparse→Speex hybrid canceller. One
canceller per mic session on the capture-reader goroutine, the only caller of
`Process`/`Reset`/`Stats`/`SetNoiseSuppression`/`Close`; the playback callback reaches only
`RenderReference.PushRender` on the reference ring. Provisional startup evidence is diagnostics
only (never gate input); its estimator bounds, invalidation rules and log fields are owned by
[echo-cancellation.md](echo-cancellation.md). With AEC active `voice/app` requests 48 kHz
mono capture and runs the echo stage before 16 kHz resampling/framing; the reference ring is per
mic session, attached to `PlaybackRequest.Reference` in `openPlaybackStream` (nil when
bypassed/inactive), and rebuilt on every newly published negotiated `PlaybackInfo` generation.
`LatencyHint` is always 0 today (malgo exposes no device latency). Engine, alignment, reference
continuity, stage failure policy, limitations and the Shadow-only gate are owned by
[echo-cancellation.md](echo-cancellation.md); the gate is Shadow-only developer instrumentation
(`EchoGateEnforce` rejected, Shadow never mutes, P3/P6 hardware verification pending before
hardware acceptance, gate off under the hybrid because evidence is unsupported/zero). `bargeIn`
defaults on for fresh and legacy-missing settings; explicit saved `false` is honored.

## Interruption port

`voice/ports` keeps only the policy boundary consumed by voice; arbitration policy itself
(settings snapshot, history, budget, model invocation, threshold, fallback, defaults) is owned by
Lily ([barge-in.md](barge-in.md), [domain-model.md](domain-model.md#context-lily-core)).
`ArbiterDecision` values `ArbiterYield = "yield"`, `ArbiterContinue = "continue"`,
`ArbiterRetort = "retort"`. `InterruptionPreparation` is opaque with `Configured() bool` (Lily's
prepared snapshot wrapper); `InterruptionInput{ConversationID, CurrentReply, UserPhrase}`;
`InterruptionResult{Decision, Directive, Fallback, Attempted, Failed, Duration, ProfileID, Tokens
*DecisionTokenUsage, Detail *DecisionDetail, Err}`. `Interruption`:
`Prepare(ctx context.Context) (InterruptionPreparation, error)` and
`Resolve(ctx context.Context, preparation InterruptionPreparation, input InterruptionInput)
InterruptionResult`. `voice/app.Dependencies.Interruptions` is required (nil →
`ErrInvalidOption`); bootstrap `lilyInterruptionAdapter` implements it over
`lily/app.Service.PrepareInterruption`/`ResolveInterruption` (delegated to
`internal/lily/arbiter` over the same entity). A preparation error logs
`voice: read arbiter config` and leaves the attempt unconfigured (immediate yield after STT);
`Resolve` runs under voice's outer `defaultArbiterTimeout = 3 s` (`WithArbiterTimeout`) which
includes Lily's history load, while Lily's inner `DefaultDecisionTimeout = 1200 ms`
(`WithDecisionTimeout`) starts after history and covers build, state budget, `Decide` and close.
Voice applies the returned decision (`yield`/`continue`/`retort`), uses `Directive` only for
retort, and records decision usage from `Attempted`, `Failed`, `Duration`, `ProfileID`, `Tokens`
and `Detail`; it does not classify fallbacks or read arbiter settings.

Decision-model types (`DecisionKey`, `DecisionQuestion`, `DecisionRequest`, `DecisionResult`
including `Threshold`, `DecisionAnswerSnapshot`, `DecisionModel`, `ContextWindowReporter`,
`DecisionModelFactory`) live in `lily/ports`; sentinels `ErrInvalidDecisionResponse`,
`ErrDecisionRefused`, `ErrDecisionLowConfidence` belong to `lily/ports` as well.
`adapters/decision/decisions` implements `lily/ports.DecisionModel` as a provider-protocol adapter
only; request/response and profile params are in
[providers.md](providers.md#decisions-typesafe-jev-protocol) and [engines.md](engines.md). The
state shape, context budget, prompts, outcome semantics, fallback classification and
`voice.interruption` payload are owned by [barge-in.md](barge-in.md).

## Audio devices and microphone monitor

Types: `AudioDevice{ID (opaque adapter-defined; empty = system default), Name, IsDefault bool}`;
`AudioDevices{Inputs, Outputs []AudioDevice}`; `AudioDeviceLister.ListAudioDevices(ctx)
(AudioDevices, error)`; sentinels `ErrInvalidDevice` (malformed/unknown adapter ID) and
`ErrDeviceUnavailable` (enumeration/open failed for an explicit device).
`VoiceMicLevelEvent{Level float64 json:"level", Error string json:"error,omitempty"}` is an
ephemeral microphone level sample normalized `[0,1]`, never buffered or spooled;
`MicLevelSink.VoiceMicLevel(event)` receives samples out of band at the monitor tick rate (may be
called concurrently; must not call back into `Service` synchronously).

Semantics: `voice/app.Dependencies.AudioDevices` holds the lister (bootstrap passes the malgo
adapter in cgo builds); nil makes `ListAudioDevices` fail with `ErrDeviceUnavailable`; an
`!cgo`/unavailable service returns `ErrUnavailable`. `Service.ListAudioDevices(ctx)` runs off the
command loop and needs no active session. The `malgo` adapter lists via its own `ma.InitContext`
+ `Context.Devices(Capture|Playback)` (hex ID from `DeviceID.String()`, `Name()`, `IsDefault !=
0`), cleans up, wraps init/`Devices` errors as `ErrDeviceUnavailable`; explicit IDs parse with
`ma.ParseDeviceID` (invalid → `ErrInvalidDevice`) and pass through `SubConfig.DeviceID` (pointer
with `runtime.KeepAlive` after `ma.InitDevice`; explicit-device init failure wraps
`ErrDeviceUnavailable` with the device ID).

Monitor (`voice/app.Service`, `monitor.go`): confirmed capture owns one automatic level publisher
and ticker: `voice.micLevel` is emitted during capture without `StartMicMonitor`. The level is
read from each downmixed capture frame **before AEC** (`captureLevelBits`, reset on capture
change); the capture pipeline stops/joins its publisher on capture close. `StartMicMonitor(ctx,
deviceID)` returns once ready; a superseded start returns `ErrMonitorSuperseded`; `StopMicMonitor(
ctx)` is idempotent. When the mic is enabled (`capture != nil && session.MicEnabled()`) the
monitor only records its selected device and tap intent — it creates no second ticker and opens no
second stream while capture is active. Outside capture it opens its own 16 kHz mono capture stream
on `deviceID` (`""` = system default) and publishes levels from its own ticker. A previous
publisher is stopped and joined before a new one starts; the sampled level resets between
captures. Applying a microphone-on intent (`SetMicIntent`/`EnableMic`) hands an own-stream monitor
over to tapping; turning the mic off (`SetMicIntent` empty ID/`DisableMic`) reopens the monitor's
own stream on its stored device unless the microphone capability is off/unreadable. Stale read
errors are ignored via a run-identity check. `StartMicMonitor` fails with
`ErrMicrophoneDisabled` when the capability is off/unreadable. Level mapping: RMS (`segmentLevel`,
floor `1e-7`) → dBFS clamped `[-60, 0]` → `[0, 1]` (`(db + 60) / 60`) → smoothed per tick
(attack `0.6` on rise, release `0.15` on fall). Ticker interval defaults to `100 ms`
(`WithMicLevelInterval`; must be positive or `NewService` returns `ErrInvalidOption`). Events go
to the optional `MicLevelSink` asserted from `WithEventSink` (`ui.VoiceEventSink` implements it;
`nil` drops them), bypassing event buffer, spool and replay queue; the Wails event is
`voice.micLevel {level, error?}` (`VoiceMicLevelPayload`).

Final-zero rule (amends [ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md)): the final
`voice.micLevel {level: 0}` is emitted only when the last level source ends, determined by
`hasLevelSource()` — a capture publisher, a pending monitor open, or an own-stream monitor
publisher/stream; a bare tap marker is not a source. Thus `StopMicMonitor` during active capture
neither zeroes nor disturbs the capture feed, and capture close with a pending own-stream reopen
keeps the feed alive without a zero until the monitor settles. An own-stream read error warns,
ends the monitor and emits `voice.micLevel {level: 0, error: "microphone is unavailable:
<cause>"}`; capture read errors stay `voice.state` (mic off with the error, no `voice.micLevel`
error); context cancellation is quiet. Under `!cgo` the backend returns empty lists and
`available=false` (`GetAudioDevices`), rejects `StartMicMonitor` with `ErrUnavailable` and accepts
`StopMicMonitor` as a no-op ([ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
[ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)).

## Audio I/O and frame ownership

`CaptureRequest{SampleRate (desired; 0 = 16000), Channels (1 = mono), DeviceID ("" = system
default)}`; `CaptureInfo{SampleRate, Channels}`; `AudioFrame{Samples []float32 (interleaved when
Channels > 1; owned by the caller only until the next Read or Close), SampleRate, Channels}`;
`CaptureStream` with `Info() CaptureInfo` (actual device configuration), `Read(ctx) (AudioFrame,
error)` (blocks until the next frame; `Close` unblocks `Read`; the returned `Samples` is valid
only until the next `Read` or `Close` because adapters may recycle the backing array;
single-consumer, concurrent `Read` not supported) and `Close() error`; `AudioInput.OpenCapture(ctx,
req) (CaptureStream, error)`. `PlaybackRequest{SampleRate, Channels, DeviceID ("" = system
default), Reference RenderReference (when non-nil, receives the post-volume interleaved samples
actually sent to the device — the echo reference tap)}` is the **desired** playback format; an
adapter may negotiate a different actual format reported by `PlaybackStream.Info()`.
`PlaybackInfo{SampleRate, Channels}`; `PlaybackStream` with `Info() PlaybackInfo` (format `Write`
accepts), `Write(ctx, samples []float32) error` (blocks when the buffer overflows; must not
retain samples past its return — callers may reuse the slice), `SetVolume(volume float64) error`
(`[0,1]`, applied to subsequent and already buffered samples at the adapter's discretion; part of
MVP UX), `Drain(ctx) error` (waits until written buffers finished playing), `Close() error`;
`AudioOutput.OpenPlayback(ctx, req) (PlaybackStream, error)`.

`voice/app` converts rate/channels itself: capture request `{SampleRate: 48000, Channels: 1,
DeviceID}` when an echo canceller factory is configured and zero `CaptureRequest{DeviceID}`
otherwise (`malgo` defaults to 16 kHz mono, shared mode); it reads the negotiated format from
`CaptureStream.Info()` and downmixes/resamples in `internal/audio` from that value (AEC at 48 kHz
before the 16 kHz resample/framer). Capture `Read` is single-consumer; the returned
`AudioFrame.Samples` belongs to the caller only until the next `Read` or `Close`. For playback
`voice/app` requests **48 kHz / 2 channels** by default (`WithPlaybackFormat` overrides in
bootstrap/tests); the adapter negotiates the actual device format (`malgo` takes
`dev.SampleRate()`/`dev.PlaybackChannels()`, falling back to requested values when zero, and
sizes/validates its queue by the actual format). `PlaybackRequest.Reference` is an optional tap:
the malgo playback callback pushes the post-volume, post-zero-pad interleaved samples actually
sent to the device after `queue.read(dst)`.
After `OpenPlayback`,
`voice/app` reads/validates `Info()` (rate `8000..384000`, channels `>= 1`), converts every mono
`AudioClip` with `audio.ToPlayback` before `Write`, and converts streamed mono chunks
incrementally with `audio.PlaybackConverter` (streaming resampler + upmix per phrase; `Flush`
emits the resampler tail at EOF) written chunk by chunk. Device selection: `DeviceID` from
`AudioPreferences.AudioInputDevice` (read in `openCapture`; an open error propagates — no
fallback to another microphone) or `AudioPreferences.AudioOutputDevice` (read in
`openPlaybackStream`; when non-empty and the open fails with `ErrInvalidDevice`/
`ErrDeviceUnavailable`, one retry with `DeviceID: ""` and warning `voice: playback device
unavailable, falling back to default`). A capture `Read` error after mic is on fails the read loop
and calls `disableMic("microphone is unavailable: <cause>")`: mic off, final `voice.state` carries
the error. See [ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md),
[ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md),
[ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
[ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md).

Microphone semantics: capture opens on a microphone-on intent (`SetMicIntent` with a conversation
ID, or `EnableMic(conversationID)`) and closes on a microphone-off intent (`SetMicIntent` empty
ID, or `DisableMic()`) (once while enabled, not per turn), always shared mode
(malgo/miniaudio WASAPI; exclusive mode never requested, so other applications can still use the
microphone). While mic is off capture is closed and voice barge-in is impossible; turning mic off
does not cancel the current LLM reply, TTS or playback. Microphone frame-processing rules (which
states process frames, the `bargeIn=false` half-duplex fallback, VAD/segmenter resets, AEC
independent of `bargeIn`, and that the audio device adapter does not know the state machine) and
device selection are owned by
[audio-pipeline.md](audio-pipeline.md#capture-resampling-and-framing); wake-word remains a future
separate trigger on top of `AudioInput`
([ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
[ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)).

## Voice service API and event delivery

The UI controls microphone, volume, audio devices and monitor only through `internal/ui`'s thin
`VoiceService` wrapper over `voice/app.Service` (progressive Sparse→Speex AEC always on, no flag or
off switch; `bargeIn` is the hands-free barge-in toggle, default on for fresh and missing settings
with explicit saved `false` honored; noise suppression toggle + 0–40 dB level are Settings fields
applied live by `voice/app` polling and affect the Speex path only, not Sparse until handoff).
`voice/app.ErrMicrophoneDisabled` is the backend sentinel for a microphone action rejected by the
`microphoneEnabled` capability (wrapping the preference read error when read fails).

`VoiceStatus{State domain.VoiceState (idle/listening/capturing/transcribing/arbitrating/thinking/
speaking), Available bool (false in !cgo stubs), MicEnabled bool, Volume float64 [0,1],
ConversationID string (current session target; snapshot for reload), PlaybackMessageID string
(assistant message whose speech is currently playing; empty when none)}`. Service methods used by
`internal/ui`: `SetMicIntent(ctx, sequence int64, conversationID string) (bool, error)` (UI path;
empty ID = Off), `EnableMic(ctx, conversationID) error`, `DisableMic(ctx) error` (retained app
API, not bound to Wails), `GetVoiceStatus() VoiceStatus`, `SetVolume(volume float64)`,
`StopPlayback(ctx, messageID string) error`, `ApplyVoicePreferences(ctx) error` (internal
bootstrap reconcile, not bound to Wails), `ListAudioDevices(ctx) (ports.AudioDevices, error)`,
`StartMicMonitor(ctx, deviceID string) error`, `StopMicMonitor(ctx) error`. `StopPlayback` empty,
mismatched, stale or already-stopped IDs are no-ops; a matching ID silences the current assistant
reply's speech without cancelling generation, emitting `reply.cancelled`, disabling the mic or
emitting TTS usage for unstarted phrases (see [audio-pipeline.md](audio-pipeline.md)).

- `SetMicIntent(sequence, conversationID)`: positive ordering token (`sequence <= 0` →
  `ErrInvalidMicSequence`). Empty `conversationID` = microphone off; non-empty = microphone on for
  that conversation (must exist: whitespace-only → `ErrInvalidConversationID`, unavailable voice
  → `ErrUnavailable`, unknown ID → wrapped `ErrDialogueNotFound` via `Dialogue.Messages(ctx, id,
  0)`; capture open errors propagate). A microphone-on intent when the microphone capability is
  off or unreadable returns `(false, ErrMicrophoneDisabled)` (wrapping the read error), fences
  pending validation/open and reconciles capture off; microphone-off intents remain allowed.
  Enabling the capability again never starts capture. Ordering: the highest sequence accepted on
  the command loop wins; older, reused or out-of-order sequences return `(false, nil)` without
  affecting the mic. A newer sequence fences earlier validation before slow work, and the loop
  re-checks the capability before applying an enable and again when an async capture open
  completes (an opened stream is closed on denial).
  Accepting a newer sequence fences earlier validation and cancels a pending capture open before
  slow validation/device work, and the loop fences again before applying the enable, so a
  superseded enable returns `(false, nil)` (`ErrEnableSuperseded` maps to `false`, not surfaced);
  a newer intent keeps the fence even when it later fails validation or capture open. Validation
  and capture open run off the command loop so other commands are not blocked. Returns `(true,
  nil)` only when the intent was applied. Microphone on opens capture/VAD (shared mode), sets
  `micEnabled=true`, starts/reuses the voice session (`idle → listening` if idle); if mic is
  enabled while `thinking`/`speaking`, state is unchanged and capture is active for barge-in when
  `bargeIn=true`. It does not cancel an already running reply/playback. Voice turns go into the
  target conversation as ordinary messages via `voice/ports.Dialogue` (bootstrap adapter →
  Lily `SendMessages` → `conversation/app`); the UI stays on the chat screen and consumes the
  usual `reply.*` events.
  Enabling while already enabled: same `conversationID` = idempotent no-op (`true`); different
  `conversationID` switches the session target (the in-flight reply stays in its current
  conversation and is not cancelled; an in-flight capture/STT/interruption attempt is not
  cancelled; pending utterance queue cleared; VAD/segmenter reset; `voice.state` emitted with the
  new `conversationId`; subsequent turns use it). `EnableMic(conversationID)` is the app-level wrapper
  with the same validation/open flow returning `voice/app.ErrEnableSuperseded` on a concurrent
  open (while stopping, `ErrStopped` wins). `voice.state`/`voice.transcript` carry the target
  `conversationId`.
- Settings capability writes: successful `UpdateMicrophoneEnabled`/`UpdateLilyVoiceEnabled`
  commits call `ApplyVoicePreferences(ctx)` synchronously after the settings lock is released;
  microphone off/unknown reconciles off and Lily's voice off/unknown suppresses the current turn.
  See Active profiles and audio preferences and [ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md).
- Committed exchange move (`DialogueConversationCreated` from `create_conversation`; [ADR-0023
  move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md)): the turn's
  synchronized owner (`turnOwner`) moves to the destination; the session target follows only while
  it still targets the origin and either this move belongs to the active turn or no turn is
  active, so a newer explicit user navigation is preserved. The reply continues in the
  destination; `VoiceConversationCreated` is emitted, then
  `voice.state` when the target followed; playback TTS and interruption/decision usage and input
  conversation ID use the turn's current owner (destination after a committed move). Move
  notifications are processed even while a cancelled or draining turn ignores
  ordinary events, so a deferred barge-in send never targets an auto-deleted origin.
- Microphone off (empty `conversationID` intent): applied synchronously on the command loop,
  returns `(true, nil)` when accepted (even if already off; stopping → `ErrStopped`): closes
  capture, sets `micEnabled=false`, cancels an in-flight not-yet-sent capture/transcription (and
  in-flight barge-in capture/arbitration) and clears the pending utterance queue. It never cancels
  the current LLM reply, TTS or playback and does not end the session: active
  `thinking`/`speaking` continues; barge-in `capturing`/`transcribing`/`arbitrating` is cancelled
  and returns to `speaking` (phrase discarded); normal `capturing`/`transcribing` → `idle`;
  `listening` → `idle`; the session moves to `idle` when no turn/playback remains. Barge-in is
  impossible while mic is off. `DisableMic()` is the app-level wrapper; `Stop()` is
  app-shutdown/hard teardown only, not bound to the mic button.
- `GetVoiceStatus()`: state, availability, mic flag, live volume, `ConversationID` and
  `PlaybackMessageID` (playback id is published after the playback worker installs and cleared on
  every detach, including interruption; the original assistant message id survives an exchange
  move). `voice.state` carries the same `playbackMessageId` and is emitted after the worker
  installs so subscribing UIs see it. In `!cgo` `available=false`; a microphone-on `SetMicIntent`
  returns an error and empty-ID Off is accepted as applied (the UI hides/disables voice controls
  from this flag, not a build flag). At construction the service
  reads initial volume through `AudioPreferences.PlaybackVolume` (unavailable backend gets the
  same value via bootstrap `readPlaybackVolume`; tests may pass `WithInitialVolume`). `SetVolume`
  updates it live, applies it to the open `PlaybackStream`, and persists `playbackVolume` via the
  debounced settings update; new playback streams use the current in-memory value rather than
  re-reading a possibly stale (debounced) setting.

`ui.VoiceService` wraps these: `SetMicIntent(sequence, conversationID)` passes the boolean
through (`true` applied, `false` stale/superseded without error) and wraps errors as `ui: set mic
intent: %w`; `GetAudioDevices()` returns `AudioDevices{available, inputs, outputs}` with
`AudioDevice{id, name, isDefault}` (unavailable voice: `available=false`, empty non-nil lists, no
error); `StopPlayback(messageID)` wraps errors as `ui: stop playback: %w`; `StartMicMonitor(
deviceID)` treats `voice/app.ErrMonitorSuperseded` as success and wraps other errors as `ui:
start mic monitor: %w`; `StopMicMonitor()` wraps errors as `ui: stop mic monitor: %w`. The
unavailable backend's `StopPlayback` is a no-op and `GetVoiceStatus` returns empty
`ConversationID`/`PlaybackMessageID`. `ui.VoiceEventSink` implements `voice/app.EventSink`,
`MicLevelSink` and `LiveReplySink`, mapping `VoiceMicLevelEvent` to Wails `voice.micLevel`
(`VoiceMicLevelPayload{level, error?}`) and live reply events to `reply.reasoning`/`reply.tool`/
`reply.activity` with the same payloads as `ChatService`.

Wails events (camelCase payloads from `internal/ui`): `voice.state {state, sessionId,
conversationId, micEnabled, playbackMessageId, error?}`; `voice.transcript {conversationId, text}`;
`voice.interruption {sessionId, conversationId, decision, transcript}`; `voice.micLevel {level,
error?}` (ephemeral, never buffered or spooled); `conversation.created` exchange-move notification
from `create_conversation`: `{conversationId, title, messageId?, userMessageIds?,
originConversationId?, originDeleted?, messages?}` — `messages` (exchange snapshot of `Message`
DTOs) is text-path only and absent on the voice path (`VoiceConversationCreatedEvent` carries the
same fields minus `messages`, enforced by the event contract test allowlist);
`reply.delta`/`reply.reasoning`/`reply.tool`/`reply.activity`/`reply.done`/`reply.failed`/
`reply.cancelled` — emitted for voice turns too with the same payloads as `ChatService`. The
dialogue bridge `internal/bootstrap/dialogue.go` reads the reply stream through the terminal event
and maps `ReplyReasoning`/`ReplyToolCall`/activity/speech signals; `voice/app` delivers reasoning,
tool snapshots and activity live through the out-of-band `LiveReplySink` (`WithLiveReplySink` or
an `EventSink` that also implements it; sink panics are recovered and logged; implementations must
be concurrency-safe and must not call back into `Service` synchronously), never through the event
buffer or spool, and reads stored artifacts from `Messages` for terminal reconciliation.

Internally `voice/app` delegates presentation queue/spool policy to `eventBuffer`
(`event_buffer.go`) and enable/capture lifecycle to `capture.go` (`enableState`/`capturePipeline`);
`Service` (`service.go`) keeps the public API and command loop. `voice/app.Service` publishes
presentation events through `voice/app.EventSink` (`VoiceState`, `VoiceTranscript`,
`VoiceConversationCreated`, `VoiceInterruption`, `VoiceReplyDelta`, `VoiceReplyDone`,
`VoiceReplyFailed`, `VoiceReplyCancelled`; the `VoiceReply*` types are the internal UI-bridge
contract, not domain events) and payload-bearing live reply events through
`LiveReplySink` (`VoiceReplyReasoning`, `VoiceReplyToolCall`, `VoiceReplyActivity`, never
buffered or spooled). `voice.state` is emitted on every state change, mic toggle and
conversation switch; `voice.transcript` carries the recognized text sent to chat (mic on only);
`voice.interruption` carries `{sessionId, conversationId, decision: yield|continue|retort,
transcript}`. A committed tool-created exchange move moves the turn owner and (when it still
targets the origin) the session target to the destination, emits `VoiceConversationCreated` and
then `voice.state` when the target moved; the same reply continues in the destination and a newer
explicit user navigation is preserved. Voice turns emit
`reply.delta` per delta, `reply.done` on stream completion, `reply.failed` on a reply/empty-reply
failure and `reply.cancelled` for an interrupted reply or when a playback failure aborts a reply
before its stream terminal; a retort uses the same ordinary `reply.*` stream. A stop-playback or
Lily-voice-suppressed turn never emits `reply.cancelled`: it still streams deltas, emits
`reply.done`, persists the assistant message and finishes silently. Reply-owned failures
are not repeated as a `voice.state` error: the state transition is still emitted with an empty
error, leaving the error in the reply terminal event. TTS/playback errors are voice-owned and stay
local: they are reported only via the `voice.state` error, also when they occur after `reply.done`.
All are presentation events, not domain events. A contract test
(`internal/voice/app/event_contract_test.go`) parses `internal/ui/dto.go` and asserts event kinds
and payload JSON field sets match the voice event structs.

Event buffer/spool policy: events are delivered asynchronously through a bounded queue; memory
holds the oldest FIFO prefix of up to 256 events; the tail spills to SQLite
(`voice/ports.EventSpool`, up to 768 records, total cap 1024); a panicking sink is isolated and
logged. A new non-priority event over the cap is dropped; priority events (`VoiceStateEvent`,
committed move notifications `VoiceConversationCreatedEvent`, and terminal reply events
`VoiceReplyDone`/`Failed`/`Cancelled`) evict the oldest non-priority event (memory first, then
spool, otherwise the oldest event overall), preserving FIFO order. With a nil spool the
memory-only fallback applies (256 events): a queued non-priority event is evicted first; when
every queued event is priority, a new non-priority event is dropped and a new priority event
evicts the oldest overall. Spool calls run with a 2 s timeout; errors/drops are warned with
throttling (first and every 100th); the spool is cleared once at startup before the voice service
is created (failure is a warning).

## Event spool

`EventRecord{Priority bool, Payload []byte}` (one serialized voice event); `EventSpool` (thread-safe persistent
FIFO) with `Push(ctx, record) error`, `Pop(ctx) (record EventRecord, ok bool, err error)`,
`Len(ctx) (int, error)`, `EvictOldestNonPriority(ctx) (bool, error)` and `Clear(ctx) error`.
Payload is a JSON envelope `{"v":1,"kind":"...","data":{...}}` covering the 8 event types
(`voice.state`, `voice.transcript`, `conversation.created`, `voice.interruption`, `reply.delta`,
`reply.done`, `reply.failed`, `reply.cancelled`); unknown versions/kinds or missing data are
rejected on decode and the record dropped with a warning. `reply.reasoning`, `reply.tool`,
`reply.activity` and `voice.micLevel` are out-of-band (`LiveReplySink` / `MicLevelSink`) and
never enter the spool, so reasoning and tool payloads are never persisted there. SQLite adapter:
`adapters/persistence/sqlite`
(`event_spool.go`, migration `00002_voice_event_spool.sql`, table
`voice_event_spool(seq, priority, payload)` — [persistence.md](persistence.md)); policy/limits —
[ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md).

## Voice usage entries

Types (`voice/ports`): `UsageKind` (`stt`|`tts`|`decision`), `UsageOutcome`
(`ok`|`failed`|`cancelled`); `SpeechUsageEntry{Kind, ConversationID, MessageID (user message for
STT, assistant reply for TTS; "" = unattributed), SessionID, ProfileID, Outcome, Duration
(one-shot TTS / STT wall time), TTFT (streaming TTS first audio / one-shot TTS duration),
TTFTKnown, AudioIn, CharsIn, AudioOut}`; `DecisionDetail{QuestionKey, ModelChoice, Confidence
*float64, Threshold *float64, Probabilities, Refusal, ResponseID, Model, Provider, Effective
(yield|continue|retort), Fallback ("" only when the model decision was applied; else
low_confidence|refused|invalid_response|provider_error|rate_limited|unauthorized|invalid_request|
timeout|cancelled), Response json.RawMessage}`; `DecisionUsageEntry{Kind, ConversationID,
MessageID (interrupted assistant reply; "" = unattributed), SessionID, ProfileID, Outcome,
Duration, Tokens DecisionTokenUsage, TokensKnown, Detail *DecisionDetail}`; `UsageRecorder` with
`RecordSpeechUsage(ctx, entry) error` and `RecordDecisionUsage(ctx, entry) error` (nil recorder
no-op).

`voice/app.Dependencies.Usage` (or `WithUsageRecorder`) holds the recorder; nil disables
recording. Calls run off the loop in goroutines tracked by `Service.wg` with a detached 2 s
context (warn-log on error; `Stop` waits for pending records). STT: one entry per transcription
attempt including empty transcripts (`ok`) and failures; `ConversationID` is the session target
captured at call start, `ProfileID` the resolved STT profile, `AudioIn` the segment duration.
TTS: one entry per phrase; one-shot `Duration = TTFT` and `AudioOut` from the clip; streaming
records `TTFT` = first non-empty audio chunk (playback-paced total duration is not stored as
synthesis duration), `CharsIn` = phrase rune count, cancelled/failed outcomes keep observed data;
`ConversationID` = the turn's current owner (`turnOwner.current()`, the destination after a
committed move). Stopping playback or a Lily-voice-suppressed turn preserves usage recorded for
already-played phrases, records a synthesis cancelled in flight as `cancelled`, and records no TTS
usage for suppressed phrases that never started synthesis. Decision: one entry per attempted Lily resolution (`InterruptionResult.Attempted`;
unconfigured/pre-decision failures are not recorded) with `ProfileID` from the result;
`ConversationID` = the active turn's current owner (destination after a committed move), else the
session target; `Outcome` is `ok` when `!Failed` else `failed`; `Duration` is Lily's decision-stage
duration (excludes history, includes build/call/close); `Tokens` known only when the provider
returned usage (`lily/ports.DecisionResult.Usage`, parsed before semantic validation and returned
on refusal/invalid-answer errors; empty or all-null usage is not reported); `Detail` is mapped by
bootstrap from Lily's resolved decision/fallback and `Answer` snapshot (threshold always recorded
when an answer was read).
Per-message attribution, deferred STT release rules, ledger mapping, pricing and report semantics —
[statistics.md](statistics.md).

## Compatibility

- `!cgo` stubs exist for compilation/unit tests only: the VAD factory is not registered,
  `available=false`, `ListAudioDevices` returns empty lists, `StartMicMonitor` returns
  `ErrUnavailable`, `StopMicMonitor` is a no-op; build/CI contract is CGO-only
  ([ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md)).
- Nil `EchoCancellerFactory` bypasses AEC and keeps the legacy capture path; the legacy reference
  `Read` path stays sample/resampler bit-exact and gaps never reset the resampler.
- Streaming STT is future (`StreamingTranscriber` separate, current `Transcriber` unchanged);
  `StreamingSynthesizer` is optional and non-streaming adapters stay one-shot.
- Removed: `RecordAssistantMessage` from the Dialogue port; legacy `emotion`/`style`/`retort`
  fields from `voice.interruption`; `DecisionModel`/`DecisionModelFactory`/`InterruptionArbiter`/
  `ArbiterConfig`/`ArbiterInput`/`ArbiterResult`/`RetortPrompt` and decision sentinels from
  `voice/ports`; `AudioPreferences.ArbiterConfig`; `voice/app.WithArbiter`. Decision-model types
  and sentinels now live in `lily/ports`, and `voice/ports.Interruption` replaces
  `InterruptionArbiter`.
- Noise suppression is two-state plus dB ceiling; legacy settings missing fields load as
  `true`/15 while explicit `false`/`0` are preserved.
- Voice capabilities `microphoneEnabled`/`lilyVoiceEnabled` are two-state, default `true`; legacy
  settings files missing them load `true`, explicit `false` is preserved, and the file DTO always
  serializes both pointer fields. Capability read errors fail closed (microphone off, Lily's voice
  off). `voice.micLevel` is emitted automatically during capture; the final zero follows the
  source rules in Audio devices and microphone monitor.
- Removed from the voice/UI contract: chat-header `VoiceIndicator` and old composer `MicButton` (the
  main window's `VoicePanel` replaces them, rendered inline in the Chat composer control row and as
  the Settings `bottomPanel`; UI rules live in [design/voice.md](../design/voice.md)).
  `StopPlayback`/`ApplyVoicePreferences` are new; `AudioPreferences` gains the two capability
  methods.
- Voice turns now deliver `reply.reasoning`/`reply.tool`/`reply.activity` live through
  `LiveReplySink` out of band (superseding terminal-only voice artifacts); these payloads are
  never spooled. Stored artifacts remain on the message for reconciliation; speech eligibility
  signals and the resulting playback rules are owned by
  [audio-pipeline.md](audio-pipeline.md#speech-eligibility-and-live-voice-activity).

## Verification and pending gates

- Voice timing/hardware strategy: [testing-voice.md](../standards/testing-voice.md); adapter
  contract tests: [testing.md](../standards/testing.md); real-provider suite manual only
  ([ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)).
- Pending hardware verification: P3/P6 owner-hardware verification of the combined Sparse→Speex
  hybrid remains pending before hardware acceptance (`bargeIn` defaults on for fresh/missing
  settings, explicit saved `false` honored; no automatic microphone opening); the echo-dominance
  gate is Shadow-only, stays off under the hybrid (evidence unsupported/zero; valid mixed evidence
  open) and `EchoGateEnforce` stays rejected
  ([echo-cancellation.md](echo-cancellation.md), [barge-in.md](barge-in.md)); observation-only
  provisional startup evidence is diagnostics only and authorizes no Enforce mode.
- `voice_cgo.go` `WithEchoGate` is a temporary developer edit (no env/config/settings/UI key).
- Event contract test (`event_contract_test.go`) pins Wails event kinds and payload field sets
  including live `reply.reasoning`/`reply.tool`/`reply.activity`; `activity_live_test.go` proves
  live voice activity bypasses the spool with stable IDs; `speech_policy_test.go` and
  `speech_policy_flow_test.go` cover first-round/boundary/final speech eligibility, action-only
  success, truly empty failures, Decision `currentReply` eligibility and suppression;
  `internal/conversation/app/{activity_test,speech_signals_test}.go`, `internal/ui/activity_test.go`
  and fake voice end-to-end `internal/bootstrap/speech_flow_e2e_test.go` complete the coverage
  ([ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)). Real providers,
  audio hardware, the native desktop shell and a live database remain unverified.
- Exchange-move voice behavior is covered by `internal/voice/app/exchange_move_test.go` (turn
  owner/session target, preserved newer navigation, move during cancellation/deferred send,
  playback and interruption/decision usage ownership) and the event contract allowlist test.
  Interruption execution/usage is covered by `internal/voice/app/bargein_test.go` and
  `usage_test.go`; policy/budget/bridge tests are listed in [barge-in.md](barge-in.md).
- Capabilities, playback stop, silent turns and conversational level publishing are covered by
  `internal/voice/app/capabilities_test.go` and `monitor_test.go`, `internal/voice/domain/
  voice_session_test.go` (`PlaybackStopped`/`ReplyFinished`), settings/UI/bootstrap capability
  tests and `frontend/tests/voiceLifecycle.test.ts`/`voicePanelMode.test.ts`
  ([ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)).

## References

- [ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md),
  [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0011 streaming TTS](../decisions/0011-streaming-tts.md),
  [ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md),
  [ADR-0024 one Lily entity per application](../decisions/0024-one-lily-entity.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0018 TTS phrase limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md)
- [audio-pipeline.md](audio-pipeline.md), [echo-cancellation.md](echo-cancellation.md),
  [barge-in.md](barge-in.md), [engines.md](engines.md), [providers.md](providers.md),
  [statistics.md](statistics.md), [ports.md](ports.md)
