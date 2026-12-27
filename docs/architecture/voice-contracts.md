# Voice contracts

Status: Current
Scope: `voice/ports` interfaces and the voice service boundary: speech ports, active profiles and
audio preferences, VAD, echo cancellation, decision and arbiter ports, audio devices and monitor,
audio I/O and buffer ownership, voice service API, event spool and voice usage entries. Workflow
behavior (segmentation, playback, barge-in fallback, AEC tuning) is in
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
| `BargeInEnabled(ctx)` | default `false`; read before deciding whether `speaking` frames are processed (barge-in) or dropped (half-duplex fallback); a change applies to the next frame/speech decision and resets VAD/segmenter when mic is on (not AEC) |
| `PlaybackVolume(ctx)` | startup volume `[0,1]` read at construction; `VoiceStatus.Volume` initializes from it; live `SetVolume` wins |
| `TTSVoice(ctx)` | once per turn when the synthesizer is built; non-empty maps to `SynthesizeRequest.Voice`; empty = adapter profile/engine default |
| `TTSPhraseLimitRunes(ctx)` | phrase split limit, default 120; read once per reply when the turn's `SentenceSplitter` is created (2 s bounded context); read error/non-positive warns and uses `DefaultSentenceSplitterConfig()` (120); `WithSentenceSplitterConfig` is a static override |
| `NoiseSuppression(ctx)` | toggle + 0..40 dB ceiling; read timing, live apply and error fallback are in [echo-cancellation.md](echo-cancellation.md#noise-suppression) |
| `AudioInputDevice(ctx)` / `AudioOutputDevice(ctx)` | opaque ID, `""` = system default; read in `openCapture` (per mic open) and `openPlaybackStream` (per stream/reply); read error warns and uses `""` |
| `ArbiterConfig(ctx)` | snapshot per barge-in attempt at capture start (`arbiterProfileId`, `arbiterSystemPrompt`, `defaultModel.systemPrompt` as `MainSystemPrompt`, effective retort prompt); change applies from the next attempt |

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
and keeps the legacy capture path. Bootstrap `voice_cgo.go` passes `speexdsp.NewFactory()`. One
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
(`EchoGateEnforce` rejected, Shadow never mutes, P3/P6 hardware measurement pending,
`bargeIn` stays default `false`).

## Decision model and interruption arbiter

Decision model (`voice/ports`): `DecisionKeyYield = "yield"`, `DecisionKeyContinue =
"continue"`, `DecisionKeyRetort = "retort"`; `DecisionQuestion{Key, Prompt, Options []string}`;
`DecisionRequest{State json.RawMessage, Question}` (`State` is a JSON object);
`DecisionTokenUsage` (subsets 0 = not reported); `DecisionAnswerSnapshot{QuestionKey, Choice,
Confidence *float64, Threshold *float64, Probabilities map[string]float64, Refusal, ResponseID,
Model, Provider, RawResponse json.RawMessage}` (parsed provider answer of one call; `RawResponse`
is a copy of the raw 2xx body; nil when no body was read or JSON parsing failed);
`DecisionResult{Key, Choice, Confidence float64, Probabilities, Usage *DecisionTokenUsage (nil =
unknown), Answer *DecisionAnswerSnapshot (non-nil whenever a body was read and parsed, including
partial/invalid answers returned with an error)}`. `DecisionModel` has `Decide(ctx, req)
(DecisionResult, error)` and `Close()` (safe for concurrent calls after construction); optional
`ContextWindowReporter.ContextWindowTokens() int`; `DecisionModelFactory.Build(ctx, profileID)`.
The caller owns and closes the instance after the call.

Adapter `adapters/decision/decisions` (engine `decisions`, type `decision`) speaks the TypeSafe Jev
`POST {endpoint}/decisions` choice API: object-keyed `questions` (`type`/`instructions`/`criteria`
only; extra fields → 400), 2..255 option keys and at least two distinct non-empty options
validated locally, `Authorization: Bearer <secret>` only when non-empty; object-keyed `answers`
(legacy array, empty or null → `ErrInvalidDecisionResponse`); optional `usage` parsed before
semantic validation (Jev input/output tokens plus OpenAI/Anthropic/DeepSeek shapes) and returned
with refusal/low-confidence/invalid-answer errors; body capped at 64 KiB; `401`/`403` →
`ErrProviderUnauthorized`, `429` → `ErrRateLimited`, `5xx`/network/context →
`ErrProviderUnavailable`, other non-2xx → `ErrInvalidRequest` (snippet capped at 400 runes, secret
redacted before and after truncation via `internal/platform/httpx`); `refusal` →
`ErrDecisionRefused`; missing/invalid answer → `ErrInvalidDecisionResponse`; `confidence <
confidence_threshold` → `ErrDecisionLowConfidence`. `DecisionModel` implements
`ContextWindowReporter` (compile-time asserted) returning configured `context_window` (default
16384); the arbiter falls back to 16384 if unavailable or `<= 0`. Profile params
`confidence_threshold` (0..1, default 0.5, step 0.05) and `context_window` (1024..131072, default
16384, step 1024); `endpoint` and `model` required. Wire schema — [engines.md](engines.md),
[providers.md](providers.md).

Arbiter: `ArbiterYield = "yield"`, `ArbiterContinue = "continue"`, `ArbiterRetort = "retort"`;
`ArbiterConfig{DecisionProfileID engines.ProfileID ("" = no arbiter), DecisionInstructions ("" =
built-in), MainSystemPrompt, RetortPrompt}`; `RetortPrompt` constant is the fixed transient
directive appended to the main system prompt for a retort reply only and never persisted: `The
user interrupted you while you were speaking. Respond in character with a short, emotional,
annoyed or cheeky comeback that fits the conversation context.` `ArbiterInput{Context,
CurrentReply, UserPhrase}`; `ArbiterResult{Decision, Usage *DecisionTokenUsage (propagated with
decision errors), Answer *DecisionAnswerSnapshot (propagated through all returns incl. errors;
nil when no body was read)}`; `InterruptionArbiter.Decide(ctx, cfg, in) (ArbiterResult, error)`
declared by `voice`, implemented by `adapters/arbiter/decision` over a `DecisionModelFactory` in
the composition root. A nil arbiter = no arbiter → immediate yield on any speech during speaking.

Semantics: optional — `arbiterProfileId` in `settings.json` references a `decision` profile
([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)); empty = none, and a
nil arbiter means immediate yield on any speech during speaking. `voice/app` snapshots
`ArbiterConfig` at barge-in start and calls `Decide` under outer timeout
`defaultArbiterTimeout = 3 s` (`WithArbiterTimeout`); the adapter has a 1200 ms decision-stage
timeout (`DefaultDecisionTimeout`, `WithDecisionTimeout`) and builds/closes a `DecisionModel` per
decision. The state shape `{systemPrompt?, context?, currentReply?, userPhrase}`, the context
budget, prompts, outcome semantics (`yield`/`continue`/`retort`), fallback classification and the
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

Monitor (`voice/app.Service`, `monitor.go`): `StartMicMonitor(ctx, deviceID)` returns once ready;
a superseded start returns `ErrMonitorSuperseded`; `StopMicMonitor(ctx)` is idempotent and emits
final `voice.micLevel {level: 0}`. When the mic is enabled (`capture != nil &&
session.MicEnabled()`) the monitor taps the active capture stream and reads the level from each
downmixed frame **before AEC** (`captureLevelBits`, reset on capture change); otherwise it opens
its own 16 kHz mono capture stream on `deviceID` (`""` = system default) for its lifetime.
Applying a microphone-on intent (`SetMicIntent`/`EnableMic`) hands an own-stream monitor over to
tapping; turning the mic off (`SetMicIntent` empty ID/`DisableMic`) reopens the monitor's own
stream on its stored device; stale read errors are ignored via a run-identity check. Level
mapping: RMS (`segmentLevel`, floor `1e-7`) → dBFS clamped `[-60, 0]` → `[0, 1]` (`(db + 60) /
60`) → smoothed per tick (attack `0.6` on rise, release `0.15` on fall). Ticker interval defaults
to `100 ms` (`WithMicLevelInterval`; must be positive or `NewService` returns `ErrInvalidOption`).
Events go to the optional `MicLevelSink` asserted from `WithEventSink` (`ui.VoiceEventSink`
implements it; `nil` drops them), bypassing event buffer, spool and replay queue; the Wails event
is `voice.micLevel {level, error?}` (`VoiceMicLevelPayload`). An own-stream read error warns, ends
the monitor and emits `voice.micLevel` with `error` (`microphone is unavailable: <cause>`);
context cancellation is quiet. Under `!cgo` the backend returns empty lists and `available=false`
(`GetAudioDevices`), rejects `StartMicMonitor` with `ErrUnavailable` and accepts `StopMicMonitor`
as a no-op ([ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md)).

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
`VoiceService` wrapper over `voice/app.Service` (linear AEC always on, no off switch; `bargeIn`
is the hands-free barge-in toggle, default `false` until the hardware smoke gate; noise
suppression toggle + 0–40 dB level are Settings fields applied live by `voice/app` polling).

`VoiceStatus{State domain.VoiceState (idle/listening/capturing/transcribing/arbitrating/thinking/
speaking), Available bool (false in !cgo stubs), MicEnabled bool, Volume float64 [0,1]}`. Service
methods used by `internal/ui`: `SetMicIntent(ctx, sequence int64, conversationID string) (bool,
error)` (UI path; empty ID = Off), `EnableMic(ctx, conversationID) error`, `DisableMic(ctx)
error` (retained app API, not bound to Wails), `GetVoiceStatus() VoiceStatus`, `SetVolume(volume
float64)`, `ListAudioDevices(ctx) (ports.AudioDevices, error)`, `StartMicMonitor(ctx, deviceID
string) error`, `StopMicMonitor(ctx) error`.

- `SetMicIntent(sequence, conversationID)`: positive ordering token (`sequence <= 0` →
  `ErrInvalidMicSequence`). Empty `conversationID` = microphone off; non-empty = microphone on for
  that conversation (must exist: whitespace-only → `ErrInvalidConversationID`, unavailable voice
  → `ErrUnavailable`, unknown ID → wrapped `ErrDialogueNotFound` via `Dialogue.Messages(ctx, id,
  0)`; capture open errors propagate). Ordering: the highest sequence accepted on the command loop
  wins; older, reused or out-of-order sequences return `(false, nil)` without affecting the mic.
  Accepting a newer sequence fences earlier validation and cancels a pending capture open before
  slow validation/device work, and the loop fences again before applying the enable, so a
  superseded enable returns `(false, nil)` (`ErrEnableSuperseded` maps to `false`, not surfaced);
  a newer intent keeps the fence even when it later fails validation or capture open. Validation
  and capture open run off the command loop so other commands are not blocked. Returns `(true,
  nil)` only when the intent was applied. Microphone on opens capture/VAD (shared mode), sets
  `micEnabled=true`, starts/reuses the voice session (`idle → listening` if idle); if mic is
  enabled while `thinking`/`speaking`, state is unchanged and capture is active for barge-in when
  `bargeIn=true`. It does not cancel an already running reply/playback. Voice turns go into the
  target conversation as ordinary messages via `voice/ports.Dialogue` (adapter →
  `conversation/app`); the UI stays on the chat screen and consumes the usual `reply.*` events.
  Enabling while already enabled: same `conversationID` = idempotent no-op (`true`); different
  `conversationID` switches the session target (the in-flight reply stays in its current
  conversation and is not cancelled; an in-flight capture/STT/arbiter attempt is not cancelled;
  pending utterance queue cleared; VAD/segmenter reset; `voice.state` emitted with the new
  `conversationId`; subsequent turns use it). `EnableMic(conversationID)` is the app-level wrapper
  with the same validation/open flow returning `voice/app.ErrEnableSuperseded` on a concurrent
  open (while stopping, `ErrStopped` wins). `voice.state`/`voice.transcript` carry the target
  `conversationId`.
- Committed exchange move (`DialogueConversationCreated` from `create_conversation`; [ADR-0023
  move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md)): the turn's
  synchronized owner (`turnOwner`) moves to the destination; the session target follows only while
  it still targets the origin and either this move belongs to the active turn or no turn is
  active, so a newer explicit user navigation is preserved. The reply continues in the
  destination; `VoiceConversationCreated` is emitted, then
  `voice.state` when the target followed; playback TTS and arbiter/decision usage and context use
  the new owner. Move notifications are processed even while a cancelled or draining turn ignores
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
- `GetVoiceStatus()`: state, availability, mic flag, live volume. In `!cgo` `available=false`; a
  microphone-on `SetMicIntent` returns an error and empty-ID Off is accepted as applied (the UI
  hides/disables voice controls from this flag, not a build flag). At construction the service
  reads initial volume through `AudioPreferences.PlaybackVolume` (unavailable backend gets the
  same value via bootstrap `readPlaybackVolume`; tests may pass `WithInitialVolume`). `SetVolume`
  updates it live, applies it to the open `PlaybackStream`, and persists `playbackVolume` via the
  debounced settings update; new playback streams use the current in-memory value rather than
  re-reading a possibly stale (debounced) setting.

`ui.VoiceService` wraps these: `SetMicIntent(sequence, conversationID)` passes the boolean
through (`true` applied, `false` stale/superseded without error) and wraps errors as `ui: set mic
intent: %w`; `GetAudioDevices()` returns `AudioDevices{available, inputs, outputs}` with
`AudioDevice{id, name, isDefault}` (unavailable voice: `available=false`, empty non-nil lists, no
error); `StartMicMonitor(deviceID)` treats `voice/app.ErrMonitorSuperseded` as success and wraps
other errors as `ui: start mic monitor: %w`; `StopMicMonitor()` wraps errors as `ui: stop mic
monitor: %w`. `ui.VoiceEventSink` implements `voice/app.EventSink` and `MicLevelSink`, mapping
`VoiceMicLevelEvent` to Wails `voice.micLevel` (`VoiceMicLevelPayload{level, error?}`).

Wails events (camelCase payloads from `internal/ui`): `voice.state {state, sessionId,
conversationId, micEnabled, error?}`; `voice.transcript {conversationId, text}`;
`voice.interruption {sessionId, conversationId, decision, transcript}`; `voice.micLevel {level,
error?}` (ephemeral, never buffered or spooled); `conversation.created` exchange-move notification
from `create_conversation`: `{conversationId, title, messageId?, userMessageIds?,
originConversationId?, originDeleted?, messages?}` — `messages` (exchange snapshot of `Message`
DTOs) is text-path only and absent on the voice path (`VoiceConversationCreatedEvent` carries the
same fields minus `messages`, enforced by the event contract test allowlist);
`reply.delta`/`reply.done`/`reply.failed`/`reply.cancelled` — emitted for voice turns too with the
same payloads as `ChatService`. The
dialogue bridge `internal/bootstrap/dialogue.go` reads the reply stream through the terminal event
and skips `ReplyReasoning`/`ReplyToolCall`: those updates stay out of the voice bridge and spool
(voice turns read stored artifacts from the conversation).

Internally `voice/app` delegates presentation queue/spool policy to `eventBuffer`
(`event_buffer.go`) and enable/capture lifecycle to `capture.go` (`enableState`/`capturePipeline`);
`Service` (`service.go`) keeps the public API and command loop. `voice/app.Service` publishes
presentation events through `voice/app.EventSink` (`VoiceState`, `VoiceTranscript`,
`VoiceConversationCreated`, `VoiceInterruption`, `VoiceReplyDelta`, `VoiceReplyDone`,
`VoiceReplyFailed`, `VoiceReplyCancelled`; the `VoiceReply*` types are the internal UI-bridge
contract, not domain events). `voice.state` is emitted on every state change, mic toggle and
conversation switch; `voice.transcript` carries the recognized text sent to chat (mic on only);
`voice.interruption` carries `{sessionId, conversationId, decision: yield|continue|retort,
transcript}`. A committed tool-created exchange move moves the turn owner and (when it still
targets the origin) the session target to the destination, emits `VoiceConversationCreated` and
then `voice.state` when the target moved; the same reply continues in the destination and a newer
explicit user navigation is preserved. Voice turns emit
`reply.delta` per delta, `reply.done` on stream completion, `reply.failed` on a reply/empty-reply
failure and `reply.cancelled` for an interrupted reply or when a playback failure aborts a reply
before its stream terminal; a retort uses the same ordinary `reply.*` stream. Reply-owned failures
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
rejected on decode and the record dropped with a warning. `voice.micLevel` is ephemeral and never
enters the spool (`MicLevelSink` only). SQLite adapter: `adapters/persistence/sqlite`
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
committed move). Decision: one entry per `arbiter.Decide` call with `DecisionProfileID`;
`ConversationID` = the active turn's current owner (destination after a committed move), else the
session target; tokens known only when the provider returned usage (parsed before semantic
validation, returned in `DecisionResult.Usage`/`ArbiterResult.Usage` even on
refusal/low-confidence/invalid-response errors; empty or all-null usage counts as not reported).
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
  fields from the arbiter result and `voice.interruption` payload.
- Noise suppression is two-state plus dB ceiling; legacy settings missing fields load as
  `true`/15 while explicit `false`/`0` are preserved.

## Verification and pending gates

- Voice timing/hardware strategy: [testing-voice.md](../standards/testing-voice.md); adapter
  contract tests: [testing.md](../standards/testing.md); real-provider suite manual only
  ([ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)).
- Pending hardware gates: barge-in stays default `false` until the manual hardware smoke gate; the
  echo-dominance gate is Shadow-only developer instrumentation pending P3/P6 owner-hardware
  measurement ([echo-cancellation.md](echo-cancellation.md), [barge-in.md](barge-in.md));
  observation-only provisional startup evidence is diagnostics only and authorizes no Enforce
  mode.
- `voice_cgo.go` `WithEchoGate` is a temporary developer edit (no env/config/settings/UI key).
- Exchange-move voice behavior is covered by `internal/voice/app/exchange_move_test.go` (turn
  owner/session target, preserved newer navigation, move during cancellation/deferred send,
  playback and arbiter/decision usage ownership) and the event contract allowlist test.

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
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md)
- [audio-pipeline.md](audio-pipeline.md), [echo-cancellation.md](echo-cancellation.md),
  [barge-in.md](barge-in.md), [engines.md](engines.md), [providers.md](providers.md),
  [statistics.md](statistics.md), [ports.md](ports.md)
