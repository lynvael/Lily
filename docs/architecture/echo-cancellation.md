# Echo cancellation

Status: Current
Scope: AEC in the voice capture path — progressive Sparse→Speex hybrid, vendored SpeexDSP engine
and adapter, reference tap and ring, NCC alignment and calibration, noise suppression mapping, the
Shadow-only echo-dominance gate and its observation-only provisional startup evidence, known
limitations and hardware gates.
The `voice/ports` interface (`EchoCanceller`, `EchoEvidence`, `ReferenceReader`) is in
[voice-contracts.md](voice-contracts.md#echo-cancellation); capture framing in
[audio-pipeline.md](audio-pipeline.md#lifecycle-overview); settings in
[settings-contracts.md](settings-contracts.md); UX in [design/voice.md](../design/voice.md);
decisions in [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md) and
[ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md).

## Engine and adapter

AEC removes Lily's own playback from the microphone so barge-in works with speakers. The
progressive Sparse→Speex hybrid AEC is always on with the mic in cgo builds; no feature flag, off
switch, filter/guard tuning or other user DSP control beyond noise suppression.

- **Engine**: normal Lily runs the progressive Sparse→Speex hybrid (next section); its Speex side
  is vendored upstream **SpeexDSP 1.2.1** (Xiph, BSD-3-Clause; tarball SHA-256
  `8c777343e4a6399569c72abc38a95b24db56882c83dbdb6c6424a5f4aeb54d3d`) compiled statically via cgo
  in `third_party/speexdsp` (six upstream `.c` files, headers under `include/speex/` and
  `include/speexdsp/`, `COPYING`, provenance `README.md`, binding `speexdsp.go` `//go:build cgo`:
  `Process(mic, ref)`, `Reset`, `Close`, preprocess ctl checks, allocate-first `Reset`;
  `nocgo.go` validates config then returns `ErrUnavailable`). No Go module, no DLL/prebuilt `.a`,
  no build script; file list, defines and provenance details in
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md) and
  [libraries.md](../standards/libraries.md).
- **Adapter** (`adapters/aec/speexdsp`, pure Go): `voice/ports.EchoCanceller` over mono 48 kHz
  480-sample frames (10 ms), in place (`EchoSampleRate = 48000`, `EchoFrameSize = 480`).
  `NewFactory` defaults: `WithFilterMs(60)`, `WithGuardMs(10)`, `WithPreprocess(true)`,
  `WithDenoise(true)`, `WithNoiseSuppress(15)`, residual echo 40 dB inactive / 15 dB double-talk
  (`WithEchoSuppress`). `New` applies optional `EchoOptions.Suppression`;
  `Canceller.SetNoiseSuppression` applies a preference live (single-owner goroutine; no-op
  without preprocessor; `Reset` preserves the latest suppression). SpeexDSP has only int16 entry
  points: float32 ↔ int16 per frame, preprocessor attached via `SPEEX_PREPROCESS_SET_ECHO_STATE`
  (AGC off). `!cgo` `New` returns `ErrUnavailable`; alignment logic stays testable.

## Progressive hybrid cancellation (current)

Owner decision 64 (single-user preproduction): the progressive Sparse→Speex hybrid runs in normal
Lily immediately with the microphone, with no feature flag, settings switch or user control.

- **Parallel operation**: Sparse and Speex process the capture path in parallel. Sparse starts
  with 40 ms of prior history; its available range grows by 10 ms frames up to 300 ms, and its
  lag is refined at sample resolution (not quantized to 10 ms). Speex runs raw with the default
  60 ms filter / 10 ms guard tuning.
- **Progressive handoff**: output starts on Sparse and hands off to Speex 2 s after calibration or
  realignment, completed with an 80 ms fade. `Reset` restarts the progressive cycle. A reference
  discontinuity clears Sparse history but does not clear the handoff state or the Speex state.
- **Noise suppression scope**: noise suppression (below) affects the Speex path only. The Sparse
  output has no noise suppression until handoff, potentially indefinitely when handoff does not
  occur.
- **Evidence, stats and limits**: hybrid echo evidence is unsupported/zero, so the echo-dominance
  gate stays off in normal Lily (Shadow off; no valid hybrid measurement). `Stats()` reports Speex
  stats only. Valid evidence for the mixed Sparse/Speex output remains open. Sparse-only trials do
  not verify the combined hybrid.

## Echo processing pipeline

- **Wiring** (`internal/voice/app`, `aec.go`/`capture.go`/`turn.go`): `Dependencies.Echo` is an
  optional `EchoCancellerFactory`; `nil` bypasses AEC and keeps the legacy 16 kHz capture path.
  Bootstrap passes the canceller factory (progressive Sparse→Speex hybrid in normal Lily). A
  reference ring is created per mic
  session in `completeEnable` and published via atomics
  (`referenceRing`/`referenceFormat`/`referenceGen`); `openPlaybackStream` attaches it to
  `PlaybackRequest.Reference` (`nil` when bypassed/inactive). The capture-reader goroutine owns
  the canceller and is the only caller of `Process`/`Reset`/`Stats`/`SetNoiseSuppression`/
  `Close`; the playback callback reaches only `RenderReference.PushRender`.
- **Stage order**: downmix → resample to 48 kHz → 480-sample frames → `ReferenceReader.Read` →
  `EchoCanceller.Process` → 48→16 kHz → 512-sample framer → unchanged gate/VAD/segmenter. With
  AEC active `voice/app` requests 48 kHz mono capture (actual rate from `CaptureStream.Info()`).
  The reader is rebuilt when a playback stream publishes a new negotiated `stream.Info()`
  generation (ring not cleared; the worker drains continuously).
- **Suppression polling**: read once in `newEchoStage` (fallback `{Enabled: true, Db: 15}` +
  warning) and passed as `EchoOptions.Suppression`; `captureEchoStage` polls
  `AudioPreferences.NoiseSuppression` every 10 echo frames (~100 ms on the capture-reader
  goroutine), calls `SetNoiseSuppression` only on change, keeps the previous configuration on a
  read error (warning once until a read succeeds), is quiet on cancellation, safe when
  disabled/closed/bypassed, and adds no per-frame allocations.
- **Lifecycle**: `DisableMic`/`Stop` close the canceller and ring after the reader stops and log
  final stats. Conversation switches, `bargeIn` toggles and noise-suppression changes do not
  reset AEC (suppression updates preprocessor ctls; `Reset` would preserve the latest values).
- **Failure**: a factory error logs Warn `voice: echo canceller unavailable, continuing without
  aec` once with `error` and releases the ring (legacy bypass); a 48 kHz output or capture
  resampler construction failure logs Warn `voice: aec output resampler, continuing without aec`
  or `voice: aec capture resampler, continuing without aec` with `error` and bypasses. A
  `Process` error leaves the frame unreliable: frame restored, `Reset` once per failing-frame
  episode (cleared after any successful frame) logging Warn `voice: aec process failed,
  resetting` with `error`, and the same frame retried; a persistent error closes the canceller,
  releases the ring, logs Warn `voice: aec disabled after process failure` (`error` plus the
  numeric stats fields) and switches to bypass (flushing the partial 48 kHz frame and resampler
  tail so no audio is lost).

## Reference ring and tap

`internal/audio/reference.go`: `ReferenceRing` is a lock-free SPSC ring of interleaved samples in
atomics; `PushRender` is non-blocking, allocation-free and drops the oldest unread samples on
overflow; frame alignment is preserved. Capacity is the 500 ms default window
(`DefaultReferenceRingWindow`) sized from the requested playback format (192 KB at 48 kHz
stereo). `ReadTracked(dst, align) (n int, skipped uint64)` reports samples skipped because the
producer overwrote them (even when `dst` is filled); legacy `Read` delegates.

`ReferenceReader` converts from the negotiated `PlaybackInfo` (downmix + resample to 48 kHz mono)
and always fills `dst`, returning silence on underrun. `ReadWithStatus(dst)` returns
`ReferenceReadStatus{UnderrunSamples, DroppedSamples, LookaheadSamples, Discontinuous}`: first
read, any partial underrun, a producer overwrite and a playback-format generation change are
`Discontinuous`; missing trailing resampler lookahead (`LookaheadSamples`, input the output does
not depend on) is benign. The legacy `Read` path is sample/resampler bit-exact (including
consecutive 441-sample 44.1 kHz blocks); gaps never reset the resampler. The malgo playback
callback pushes `dst` to `PlaybackRequest.Reference` after `queue.read(dst)` — post-volume,
post-zero-pad, interleaved in the negotiated `PlaybackInfo` format.

## Alignment and calibration

The Speex alignment/calibration below applies to the Speex path; the hybrid's Sparse side grows
its available range by 10 ms frames up to 300 ms with lag refined at sample resolution, not
quantized to 10 ms (see Progressive hybrid cancellation).

`adapters/aec/speexdsp/align.go`: the raw reference is delayed by `shift = lag − guard` so echo
sits `guard` samples inside the adaptive filter. `lag` starts from `EchoOptions.LatencyHint` (0 =
unknown; always 0 today, malgo exposes no device latency). NCC calibrates over the last 1 s
window after ≥1 s of far-end-active frames (frame RMS ≥ 1e-4, ~−80 dBFS) and ≥1.3 s of history,
searching lags 0..300 ms, accepting correlation ≥0.2.

- **First calibration recenters** the shift to `lag − guard` (10 ms deadband against the
  hint/current shift) with one adaptive-filter and preprocessor reset: the centered filter has
  the full span for the echo-path tail (`GuardMs` 10, `FilterMs` 60 unchanged). Failed attempts
  retry after 1 s until first success; once `Calibrated`, re-checks (including low-correlation
  ones) run every 10 s of active far-end.
- **Covered-window hysteresis**: later re-checks realign only outside
  `lag − shift ∈ [guard, min(2*guard, filterSamples−1)]` (default 10..20 ms); inside it the
  anchored shift/filter stay (anchor/correlation updates only if better). Outside, the shift
  moves only if it differs ≥10 ms from the current shift and the candidate NCC is at least 0.1
  better than `correlationAt` of the anchored lag; only then are filter and preprocessor reset and
  `Realignments` incremented. `guard == 0` is safe (covered offset 0, upper bound
  `filterSamples − 1`).
- **Timing**: calibration starts after ~1.0–1.4 s of far-end activity (≥1 s active far-end, 1.3 s
  capture history; measured ~1.29 s in `TestCalibrationStall`).
- **`Stats()`**: `Lag`/`Correlation` = latest accepted measurement (`Lag` may vary on re-checks);
  `Shift` = anchored applied shift (moves only on realignments); `Calibrated` = at least one
  success; `Realignments` = applied shift changes only.

## Noise suppression

The only user DSP controls are Settings → Voice "Noise suppression" (`noiseSuppression`, default
`true`) and "Noise suppression level" (`noiseSuppressionDb`, 0–40 dB, step 1, default 15,
disabled while off), auto-saved with the 300 ms debounce; fields/validation in
[settings-contracts.md](settings-contracts.md), labels/hints in
[design/settings.md](../design/settings.md) and [design/voice.md](../design/voice.md). Under the
progressive hybrid, noise suppression affects the Speex path only; the Sparse output used before
handoff is not noise-suppressed, potentially indefinitely if handoff does not occur.

SpeexDSP mapping (`adapters/aec/speexdsp`): off → `SPEEX_PREPROCESS_SET_DENOISE=0` (preprocessor
gains bypassed; linear AEC runs); on → `denoise=1`, `SPEEX_PREPROCESS_SET_NOISE_SUPPRESS = db`
(maximum ceiling; Speex estimates background noise adaptively internally — no separate Auto
control), inactive residual echo `SPEEX_PREPROCESS_SET_ECHO_SUPPRESS = db + 25` dB,
active/double-talk `SPEEX_PREPROCESS_SET_ECHO_SUPPRESS_ACTIVE = db`. `db` clamped 0..40 at the
adapter; `db = 15` reproduces the tuned 15/40/15 defaults; disabled configs keep the mapped
ceilings so re-enable restores them. The binding's `Config.NoiseSuppressDB` sets the initial ctl;
`Engine.SetSuppression` updates live ctls and stores the current suppression so `Reset` rebuilds
the preprocessor with the latest values (`Engine.Suppression()` for tests; `!cgo` stub
stores/no-ops; upstream C untouched). Factory defaults `NoiseSuppressDB=15` plus
`WithNoiseSuppress`/`WithEchoSuppress`/`WithDenoise`/`WithPreprocess`. Toggling applies live via
the ~100 ms poll and never resets AEC.

## Echo-dominance gate (Shadow-only)

[ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md): a frame-level
echo-dominance gate in the capture echo stage ahead of the 16 kHz framer and VAD, driven by
per-frame `EchoEvidence` from `EchoCanceller`. It is **Shadow-only developer instrumentation**:
it evaluates the rule and records counters/diagnostics but never zeroes or replaces frames
(`gated` always false, `gated_frames` always 0). Under the progressive hybrid the evidence is
unsupported/zero, so the gate stays off (Shadow off) and the gate cannot be measured on the hybrid
path; valid mixed evidence remains open (product decision 64).

- **Production default** `EchoGateOff` (zero value): no evidence requested
  (`EchoOptions.Evidence=false`), no gate state, no gate logs. A developer passes
  `voiceapp.WithEchoGate(EchoGateConfig{...})` to `voiceapp.NewService`, temporarily editing
  `internal/bootstrap/voice_cgo.go` for a measurement session; no env override, config/settings
  key or UI control (owner decision 24 remains the only user DSP surface).
- **Configuration**: `EchoGateMode` is `EchoGateOff` or `EchoGateShadow`; `EchoGateEnforce` is
  rejected with an error matching both `ErrInvalidEchoGateConfig` and
  `ErrEchoGateEnforceDisabled` via `errors.Is` (neither sentinel wraps the other), and
  `NewService` rejects it. Shadow requires explicit `CoherenceThreshold` in `(0,1]` and
  `CoherenceReleaseThreshold` in `(0, threshold)`; optional `SilenceFloorRMS` in `[0,1]` (`0`
  disables the near-empty limb); `OnsetFrames`/`HoldFrames` ≥ 0 (no guessed defaults;
  `OnsetFrames` 0 and 1 engage on the first qualifying fresh observation).
- **Shadow never mutates frames**: `evaluate` returns `gated=false`, counters keep
  `gated_frames=0`, and the cleaned frame is forwarded unchanged to the shared framer; bootstrap
  cgo test `TestAECGateShadowDoesNotAffectAudioOrSTT` checks Off and Shadow are sample-identical
  over a fixed interval with identical transcripts and interruption outcomes.

Evidence (`adapters/aec/speexdsp/evidence.go`; port fields in
[voice-contracts.md](voice-contracts.md#echo-cancellation)): rolling coherence of the cleaned
output against the raw reference delayed by the measured lag (`refLag`) plus the preprocessor
WOLA output delay (one 480-sample frame when `Preprocess` is attached), reusing preallocated
buffers; coherence = `|Σ clean·ref| / sqrt(Σ clean² · Σ ref²)` clamped to 1, negligible window
energy (`evidenceMinRMS = 1e-5`) reporting 0 while still `Supported`. Defaults
`WithEvidenceWindow(250 ms)` / `WithEvidenceInterval(10 ms)` (10–1000 ms developer options,
validated by the factory); buffers allocated only when `EchoOptions.Evidence` is requested.
`Supported` requires calibrated alignment, a complete continuous active-reference window and no
reset/realignment/calibration change; `Fresh` is true only on frames computing coherence (held
values never authorize). After a reference gap, lag confirmation needs a full aligner window plus
max-lag search of post-gap processed samples (~1.3 s of processed audio, counted per processed
frame, not active-reference samples) and a read-only `anchorCorrelation` at the anchored lag
passing the minimum correlation; retried per processed frame without resetting filter or shift
(can take longer or never succeed). No vendored C changes.

Provisional startup evidence (`adapters/aec/speexdsp/provisional.go`; port fields in
[voice-contracts.md](voice-contracts.md#echo-cancellation)): observation-only diagnostic candidate
carried by the same opt-in `EchoOptions.Evidence` result and independent of calibration, so it
covers the warm-up before the first calibration and the reconvergence window after
resets/realignments/invalidations. It is a bounded normalized cross-correlation delay search
between the cleaned (post-AEC) output and the raw reference with fixed bounds (not developer
options): 100 ms correlation window, 100 ms update cadence, 16× block-mean low-pass decimated
coarse search over acoustic lags 0..maxLag (300 ms, bounded by available active history) plus
full-rate ±16-sample refinement (block averaging keeps arbitrary off-grid delays detectable;
per-sample decimation would miss delays off the 16-sample grid), lag stability over 3 fresh
updates within ≤10 ms, and a 5 ms competing-peak exclusion. The first candidate appears once
active history covers the window plus the preprocessor output delay (~110 ms with `Preprocess`),
so `MaxLagSamples` is 0 there (acoustic lag 0 only); later updates widen the search as active
history grows. A search that finds no usable candidate (negligible window energy or no admissible
reference) reports `Fresh=false` with zero candidate fields, does not count as a stability
observation, clears pending stability and does not update diagnostics extrema. Preallocated
bounded history and scratch (clean 4800
samples, reference 19680 samples = 4800 + 300 ms max lag + 480 output delay), zero steady-state
allocations; allocated only when `EchoOptions.Evidence` is true (`Off` adds no allocation or
per-frame work). It never mutates alignment, shift, the adaptive filter, frames or the reference;
it is invalidated on calibration/lag/shift/realignment changes, `InvalidateEvidence`, `Reset`,
inactive reference frames and reference discontinuity/generation changes. It is **never gate
input**: the gate policy ignores `Provisional`, and provisional values are not gate coverage or
threshold evidence.

Gate policy (`internal/voice/app/echo_gate.go`, `aec.go`): `captureEchoStage` passes evidence to
`echoGate.evaluate` after `Process` and before the shared framer; the frame is never mutated.

- A reference discontinuity or playback generation change resets gate state and calls
  `EchoCanceller.InvalidateEvidence()` (no AEC reset). A `Reset`-retry frame and a failing frame
  pass zero evidence; a persistent `Process` error disables the stage and falls back to bypass.
- Unsupported, inactive-reference, lag-unconfirmed or discontinuous evidence passes and resets
  the decision state (cannot authorize or carry onset across a gap); held (non-fresh) supported
  evidence is neutral. Fresh observations must be `Supported && RefActive && LagConfirmed` with
  an active reference frame.
- `EchoEvidence.Provisional` is observation-only diagnostics: `captureEchoStage` logs it and
  `echoGate` aggregates `provisional_*` counters, but the decision state ignores it — unsupported
  established evidence with a high provisional candidate never engages, never counts
  `would_gate_frames` and never mutates frames.
- Unengaged: an onset observation — near-empty (`CleanRMS < SilenceFloorRMS` when the floor is
  positive) or `Coherence >= CoherenceThreshold` — increments the consecutive onset count and a
  contradictory fresh observation resets it; `OnsetFrames` consecutive onset observations engage
  the gate and the engaging frame counts in `would_gate_frames`.
- Engaged: a fresh observation that is near-empty or has `Coherence >= CoherenceReleaseThreshold`
  keeps the gate engaged, refreshes hold to `HoldFrames`, and counts as would-gate; a
  contradictory fresh observation (`Coherence < CoherenceReleaseThreshold`) passes immediately
  (not counted), consumes one hold frame if allowance is positive, and once exhausted the next
  contradiction disengages the gate and resets onset. Hold never authorizes on its own.

Logs (Debug; numeric/boolean/enum only): `voice: aec gate configured` once at stage creation
(`mode`, `shadow_only: true`, `threshold`, `release_threshold`, `silence_floor`, `onset_frames`,
`hold_frames`); `voice: aec gate` per 100 processed frames plus a final partial report
(`final: true`) on close/bypass (`mode`, `final`, `processed_frames`, `supported_frames`,
`fresh_frames`, `ref_active_frames`, `ref_gap_frames`, `lag_unconfirmed_frames`,
`would_gate_frames`, `gated_frames`, `echo_coherence_min/max/mean` over fresh usable
observations, all-frame `raw_rms_min/max`, `clean_rms_min/max`, `ref_rms_min/max`, last
`ref_rms`/`raw_rms`/`clean_rms`, `evidence_window_ms`, `evidence_interval_ms`, thresholds,
`silence_floor`, `onset_frames`, `hold_frames`, `engaged`, `provisional_fresh_frames`,
`provisional_stable_frames`, `provisional_coherence_min/max/mean` over fresh provisional
updates, `provisional_second_peak_max`, `provisional_lag_ms_min/max`); `voice: aec provisional`
(Shadow-only, one line per fresh provisional update, ~100 ms cadence: `coherence`, `lag_ms`,
`lag_stable`, `second_peak_coherence`, `second_peak_lag_ms`, `max_lag_ms`, `window_ms`,
`interval_ms`, `clean_rms`; failed searches report `Fresh=false` and emit no provisional line);
`voice: aec levels` (every 100 processed echo frames, ~1 s:
`raw_rms`, `clean_rms`, `ref_rms`, `calibrated`, `lag_ms`, `correlation`, `realignments`,
`suppression_enabled`, `suppression_db`) always includes `echo_coherence`, `echo_supported`,
`echo_fresh`, `echo_lag_confirmed`, `echo_ref_active`, `echo_provisional_fresh`,
`echo_provisional_coherence`, `echo_provisional_lag_ms`, `echo_provisional_lag_stable`,
`echo_provisional_second_peak_coherence`, `echo_provisional_second_peak_lag_ms`, `gated`,
`gate_engaged` (zero/false when Off, populated in Shadow). Gate configured/gate/provisional lines
are Shadow-only; RMS values are computed only at that boundary (and per frame while the gate is
enabled for its counters), keeping the default-off per-frame path allocation-free.

## Diagnostics and logging

Logging pipeline and privacy: [journal.md](journal.md). AEC logs carry numeric fields only, never
user text, secrets, transcript or audio: `voice: aec alignment` (Info, only on
`Calibrated`/`Realignments` transitions, throttled to stats checks every 100 processed frames)
and `voice: aec stopped` at close with `lag`, `shift`, `correlation`, `calibrated`,
`realignments`, `ring_dropped`, `ring_underrun`; `voice: aec enabled` (Debug) once after stage
build (`capture_rate`, `capture_channels`, `suppression_enabled`, `suppression_db`);
`voice: aec provisional` (Debug, Shadow-only) per fresh provisional update with the numeric and
boolean fields listed above (`clean_rms` from the same frame); `voice: aec levels` as listed
above. A failed suppression read logs once until a read succeeds.
`realignments` counts applied shift changes only; `lag_ms`/`correlation` may bounce between
near-equal side peaks without a reset; `shift` is the anchored applied delay.

## Known limitations

- A playback stream already open when the mic is enabled (`DisableMic` → `EnableMic` during
  `speaking`) keeps its original nil/previous reference until the next stream opens — no AEC
  reference for the rest of that reply.
- Ring capacity is sized from the requested playback format; a larger negotiated rate/channel
  count shrinks the effective window proportionally (bounded and correct; the reader converts
  from `Info()`).
- NCC calibration runs synchronously on the capture-reader goroutine (~30 ms non-race), absorbed
  by the ring/capture queue; `-race` builds assert only a 2 s hang guard
  ([testing-voice.md](../standards/testing-voice.md)).
- 0.1 % clock drift degrades the residual; 60/10 tuning is hardware-specific, the 120/30
  tolerance profile is a fallback option.
- A hardware mic mute is invisible: no echo and no near-end while muted.
- int16-only Speex API limits precision at very low levels.
- `LatencyHint` is always 0 today (malgo exposes no device latency), so NCC calibrates after
  ~1.0–1.4 s of far-end activity (≥1 s active far-end, 1.3 s capture history; measured ~1.29 s
  in `TestCalibrationStall`).
- The first calibration pays one adaptive-filter/preprocessor reset to recenter the shift; the
  tail fit relies on that centered filter.
- 0.1 NCC hysteresis ignores in-span side lobes: a genuine echo-path change inside the covered
  offset window does not move the anchored shift; larger changes need a clear ≥0.1 correlation
  margin.
- The manual hardware smoke pass (P3/P6) remains pending before hardware acceptance with 60/10
  Speex defaults unchanged; the hybrid's Sparse path has no noise suppression before handoff,
  hybrid evidence is unsupported/zero and valid mixed evidence remains open; Sparse-only trials
  do not verify the combined hybrid.
- The echo-dominance gate is Shadow-only (off by default, no muting, `EchoGateEnforce` rejected):
  its rolling coherence window can stay high for up to one evidence window after near-end onset
  (`would_gate`/`gate_engaged` counters only); speech below `SilenceFloorRMS` is near-empty for
  `would_gate`; post-gap lag confirmation needs ~1.3 s of post-gap processed history and a
  passing anchor correlation (can take longer or never succeed);
  startup/uncalibrated/reset/refill intervals report no supported evidence and pass (not gate
  coverage or threshold evidence; provisional startup candidates are diagnostics only and never
  gate input); AEC bypass and missing-reference paths have no evidence;
  Shadow never mutes, so echo-only leak windows still reach VAD/STT as today ("no echo-only
  VAD/STT" stays a pending hardware acceptance criterion for a future Enforce mode, not delivered
  by Shadow); P3/P6 hardware measurement is pending before hardware acceptance. `bargeIn` defaults
  to `true` for fresh and legacy-missing settings and an explicit saved `false` is honored
  (product decision 64).

## Verification and pending gates

- **Unverified**: P3/P6 owner-hardware verification and the manual P6 hardware smoke pass (real
  microphone and speakers, speaker and headset runs, 100 % and lower playback volume) before
  hardware acceptance; no hardware verification exists. Sparse-only trials do not verify the
  combined hybrid. The criterion that echo-only windows produce no VAD speech start and no STT
  request is **not** delivered by Shadow and must not be reported as passed from a Shadow run.
- **Evidence required**: combined Sparse→Speex hybrid hardware verification at 100 % and lower
  playback volume over speakers and headset; no automatic microphone opening. The ADR-0019
  measurement matrix applies only where valid evidence exists: hybrid evidence is
  unsupported/zero and the gate stays off (Shadow off), so the gate matrix cannot be measured on
  the hybrid path until valid mixed evidence is designed (open). The measurement procedure and
  its acceptance checks are owned by
  [testing-voice.md](../standards/testing-voice.md#hardware-measurement-gates).
- **Consequence of failure**: no hardware acceptance and no Enforce mode; `EchoGateEnforce` stays
  rejected and Shadow never mutes; only owner evidence changes these gates. The `bargeIn` default
  on for single-user preproduction is product decision 64 and does not depend on P6.
- **Provisional evidence**: observation-only startup/refill candidates are diagnostics only —
  not gate coverage, not threshold evidence — and authorize no Enforce mode. P1/P2 echo-only and
  double-talk measurement data exists only in local git-ignored scaffolding (not a decision); P6
  remains pending.
- **Tests**: adapter fixtures, alignment/NCC, evidence estimator, reference continuity,
  `voice/app` AEC/gate stage tests and bootstrap cgo end-to-end tests are in
  [testing-voice.md](../standards/testing-voice.md).

## Compatibility

Nil `EchoCancellerFactory` bypasses AEC and keeps the legacy capture path; the legacy reference
`Read` path is sample/resampler bit-exact and gaps never reset the resampler. `!cgo` builds keep
`ErrUnavailable` canceller creation (compilation/unit tests only; CGO-only build/CI —
[ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md)). No Enforce or muting mode exists. Noise
suppression is two-state plus a dB ceiling; legacy settings missing the fields load as `true`/15,
explicit `false`/0 preserved ([settings-contracts.md](settings-contracts.md)).

## References

- [ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md),
  [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0013 acoustic echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md)
- [voice-contracts.md](voice-contracts.md#echo-cancellation),
  [audio-pipeline.md](audio-pipeline.md), [barge-in.md](barge-in.md),
  [settings-contracts.md](settings-contracts.md), [journal.md](journal.md),
  [testing-voice.md](../standards/testing-voice.md),
  [libraries.md](../standards/libraries.md), [design/voice.md](../design/voice.md)
