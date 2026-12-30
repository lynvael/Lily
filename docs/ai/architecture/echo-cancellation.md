# Echo cancellation

Status: Current
Scope: AEC in the voice capture path — the progressive Sparse→Speex hybrid, vendored SpeexDSP
engine and adapter, reference tap and ring, alignment and calibration, noise suppression, the
Shadow-only echo-dominance gate and its observation-only provisional startup evidence, known
limitations and hardware gates. The port contract is in
[voice-contracts.md](voice-contracts.md#echo-cancellation); capture framing in
[audio-pipeline.md](audio-pipeline.md#lifecycle-overview); settings in
[settings-contracts.md](settings-contracts.md); UX in [design/voice.md](../design/voice.md);
decisions in [ADR-0013](../decisions/0013-echo-cancellation.md) and
[ADR-0019](../decisions/0019-echo-dominance-gate.md).

## Engine and adapter

AEC removes Lily's own playback from the microphone so barge-in works with speakers. The
progressive Sparse→Speex hybrid is always on with the mic in cgo builds; no feature flag, off
switch, filter/guard tuning or other user DSP control beyond noise suppression.

- **Engine**: the Speex side is vendored upstream **SpeexDSP 1.2.1** (Xiph, BSD-3-Clause;
  tarball SHA-256 `8c777343e4a6399569c72abc38a95b24db56882c83dbdb6c6424a5f4aeb54d3d`) compiled
  statically via cgo. No Go module, DLL, prebuilt library or build script; file list, defines
  and provenance details are in [ADR-0013](../decisions/0013-echo-cancellation.md) and
  [libraries.md](../standards/libraries.md). The binding exposes process, reset, close,
  preprocessor control checks and allocate-first reset; `!cgo` validates configuration then
  returns `ErrUnavailable`.
- **Adapter**: implements the echo canceller port over mono 48 kHz 480-sample frames (10 ms), in
  place. Factory defaults: filter 60 ms, guard 10 ms, preprocess on, denoise on, noise
  suppression 15 dB, residual echo 40 dB inactive / 15 dB double-talk. Construction applies an
  optional initial suppression preference; live suppression updates are single-owner and a no-op
  without a preprocessor; reset preserves the latest suppression. SpeexDSP exposes only int16
  entry points: float32 ↔ int16 per frame, preprocessor attached with AGC off. `!cgo`
  construction returns `ErrUnavailable`; alignment logic stays testable.

## Progressive hybrid cancellation (current)

Owner decision 64 (single-user preproduction): the progressive Sparse→Speex hybrid runs in
normal Lily immediately with the microphone, with no feature flag, settings switch or user
control.

- **Parallel operation**: Sparse and Speex process the capture path in parallel. Sparse starts
  with 40 ms of prior history; its available range grows by 10 ms frames up to 300 ms, and its
  lag is refined at sample resolution (not quantized to 10 ms). Speex runs raw with the default
  60 ms filter / 10 ms guard tuning.
- **Progressive handoff**: output starts on Sparse and hands off to Speex 2 s after calibration
  or realignment, completed with an 80 ms fade. Reset restarts the progressive cycle. A
  reference discontinuity clears Sparse history but does not clear the handoff state or the
  Speex state.
- **Noise suppression scope**: noise suppression affects the Speex path only. The Sparse output
  has no noise suppression until handoff, potentially indefinitely when handoff does not occur.
- **Evidence, stats and limits**: hybrid echo evidence is unsupported/zero, so the
  echo-dominance gate stays off in normal Lily (Shadow off; no valid hybrid measurement). Stats
  report Speex stats only. Valid evidence for the mixed Sparse/Speex output remains open.
  Sparse-only trials do not verify the combined hybrid.

## Echo processing pipeline

- **Wiring**: the echo-canceller factory dependency is optional; `nil` bypasses AEC and keeps the
  legacy 16 kHz capture path. Bootstrap passes the progressive Sparse→Speex hybrid in normal
  Lily. A reference ring is created per mic session and published via atomics; the playback
  stream attaches it to the playback request (nil when bypassed/inactive). The capture-reader
  goroutine owns the canceller and is the only caller of process/reset/stats/set-suppression/
  close; the playback callback reaches only the render-reference push.
- **Stage order**: downmix → resample to 48 kHz → 480-sample frames → reference read → echo
  process → 48→16 kHz → 512-sample framer → unchanged gate/VAD/segmenter. With AEC active the app
  requests 48 kHz mono capture (actual rate from capture info). The reader is rebuilt when a
  playback stream publishes a new negotiated format generation (ring not cleared; the worker
  drains continuously).
- **Suppression polling**: read once at stage creation (fallback `{Enabled: true, Db: 15}` with a
  warning) and passed as the initial suppression; the capture echo stage polls the
  noise-suppression preference every 10 echo frames (~100 ms on the capture-reader goroutine),
  applies live only on change, keeps the previous configuration on a read error (warning once
  until a read succeeds), is quiet on cancellation, safe when disabled/closed/bypassed, and adds
  no per-frame allocations.
- **Lifecycle**: mic disable and stop close the canceller and ring after the reader stops and
  log final stats. `bargeIn` toggles and noise-suppression changes do not reset AEC (suppression
  updates preprocessor controls; a reset would preserve the latest values).
- **Failure**: a factory error logs Warn `voice: echo canceller unavailable, continuing without
  aec` once with `error` and releases the ring (legacy bypass); a 48 kHz output or capture
  resampler construction failure logs a Warn and bypasses. A process error leaves the frame
  unreliable: the frame is restored, one reset per failing-frame episode (cleared after any
  successful frame) logs Warn `voice: aec process failed, resetting` with `error`, and the same
  frame is retried; a persistent error closes the canceller, releases the ring, logs Warn
  `voice: aec disabled after process failure` (with error and numeric stats fields) and switches
  to bypass (flushing the partial 48 kHz frame and resampler tail so no audio is lost).

## Reference ring and tap

The reference ring is a lock-free single-producer/single-consumer ring of interleaved samples
in atomics; the render push is non-blocking, allocation-free and drops the oldest unread samples
on overflow; frame alignment is preserved. Capacity is the 500 ms default window sized from the
requested playback format (192 KB at 48 kHz stereo). Tracked reads report samples skipped because
the producer overwrote them (even when the destination is filled); legacy read delegates.

The reference reader converts from the negotiated playback format (downmix + resample to 48 kHz
mono) and always fills the destination, returning silence on underrun. Status reads report
underrun, dropped and missing lookahead samples and discontinuity: first read, any partial
underrun, a producer overwrite and a playback-format generation change are discontinuous; missing
trailing resampler lookahead is benign. The legacy read path is sample/resampler bit-exact
(including consecutive 441-sample 44.1 kHz blocks); gaps never reset the resampler. The playback
callback pushes post-volume, post-zero-pad samples in the negotiated playback format after
reading its queue.

## Alignment and calibration

The Speex alignment and calibration below applies to the Speex path; the hybrid's Sparse side
grows its available range by 10 ms frames up to 300 ms with lag refined at sample resolution,
not quantized to 10 ms (see progressive hybrid cancellation).

The raw reference is delayed by `shift = lag − guard` so echo sits `guard` samples inside the
adaptive filter. Lag starts from the latency hint (`0` = unknown; always 0 today, the audio
library exposes no device latency). Normalized cross-correlation calibrates over the last 1 s
window after ≥1 s of far-end-active frames (frame RMS ≥ 1e-4, ~−80 dBFS) and ≥1.3 s of history,
searching lags 0..300 ms and accepting correlation ≥0.2.

- **First calibration recenters** the shift to `lag − guard` (10 ms deadband against the
  hint/current shift) with one adaptive-filter and preprocessor reset: the centered filter has
  the full span for the echo-path tail (guard 10, filter 60 unchanged). Failed attempts retry
  after 1 s until first success; once calibrated, re-checks (including low-correlation ones) run
  every 10 s of active far-end.
- **Covered-window hysteresis**: later re-checks realign only outside
  `lag − shift ∈ [guard, min(2*guard, filterSamples−1)]` (default 10..20 ms); inside it the
  anchored shift and filter stay (anchor/correlation update only if better). Outside, the shift
  moves only if it differs ≥10 ms from the current shift and the candidate correlation is at
  least 0.1 better than the anchored lag's correlation; only then are filter and preprocessor
  reset and realignments incremented. Guard 0 is safe (covered offset 0, upper bound
  `filterSamples − 1`).
- **Timing**: calibration starts after ~1.0–1.4 s of far-end activity (≥1 s active far-end,
  1.3 s capture history; measured ~1.29 s).
- **Stats**: lag and correlation are the latest accepted measurement (lag may vary on re-checks);
  shift is the anchored applied shift (moves only on realignments); calibrated means at least
  one success; realignments counts applied shift changes only.

## Noise suppression

The only user DSP controls are Settings → Voice "Noise suppression" (`noiseSuppression`, default
`true`) and "Noise suppression level" (`noiseSuppressionDb`, 0–40 dB, step 1, default 15,
disabled while off), auto-saved with the 300 ms debounce; fields and validation in
[settings-contracts.md](settings-contracts.md), labels and hints in
[design/settings.md](../design/settings.md) and [design/voice.md](../design/voice.md). Under the
progressive hybrid, noise suppression affects the Speex path only; the Sparse output before
handoff is not noise-suppressed, potentially indefinitely if handoff does not occur.

Mapping: off → denoise control 0 (preprocessor gains bypassed; linear AEC runs); on → denoise 1
and noise-suppress ceiling = `db` (maximum ceiling; Speex estimates background noise adaptively
internally — no separate Auto control), inactive residual echo suppress = `db + 25` dB,
active/double-talk echo suppress = `db`. `db` is clamped 0..40 at the adapter; `db = 15`
reproduces the tuned 15/40/15 defaults; disabled configurations keep the mapped ceilings so
re-enable restores them. Initial configuration sets the initial control; live updates set the
current controls and are stored so reset rebuilds the preprocessor with the latest values
(`!cgo` stub stores/no-ops; upstream C untouched). Factory defaults noise suppress 15 dB plus
options for noise-suppress, echo-suppress, denoise and preprocess. Toggling applies live via the
~100 ms poll and never resets AEC.

## Echo-dominance gate (Shadow-only)

[ADR-0019](../decisions/0019-echo-dominance-gate.md): a frame-level echo-dominance gate in the
capture echo stage ahead of the 16 kHz framer and VAD, driven by per-frame echo evidence from the
canceller. It is **Shadow-only developer instrumentation**: it evaluates the rule and records
counters/diagnostics but never zeroes or replaces frames (`gated` always false, `gated_frames`
always 0). Under the progressive hybrid the evidence is unsupported/zero, so the gate stays off
(Shadow off) and cannot be measured on the hybrid path; valid mixed evidence remains open
(product decision 64).

- **Production default** is Off (zero value): no evidence requested, no gate state, no gate
  logs. A developer enables a measurement session by passing a gate configuration to service
  construction, temporarily editing the bootstrap — no env override, config/settings key or UI
  control (owner decision 24 remains the only user DSP surface).
- **Configuration**: mode is Off or Shadow; Enforce is rejected with an error matching both
  `ErrInvalidEchoGateConfig` and `ErrEchoGateEnforceDisabled` via `errors.Is` (neither sentinel
  wraps the other), and service construction rejects it. Shadow requires explicit coherence
  threshold in `(0,1]` and coherence release threshold in `(0, threshold)`; optional silence
  floor RMS in `[0,1]` (`0` disables the near-empty limb); onset and hold frames ≥ 0 (no guessed
  defaults; onset 0 and 1 engage on the first qualifying fresh observation).
- **Shadow never mutates frames**: evaluation returns `gated=false`, counters keep
  `gated_frames=0`, and the cleaned frame is forwarded unchanged to the shared framer; a cgo
  check verifies Off and Shadow are sample-identical over a fixed interval with identical
  transcripts and interruption outcomes.

## Gate evidence and provisional diagnostics

Evidence: rolling coherence of the cleaned output against the raw reference delayed by the
measured lag plus the preprocessor WOLA output delay (one 480-sample frame when preprocess is
attached), reusing preallocated buffers; coherence = `|Σ clean·ref| / sqrt(Σ clean² · Σ ref²)`
clamped to 1, with negligible window energy (`1e-5`) reporting 0 while still supported. Defaults:
window 250 ms, interval 10 ms (10–1000 ms developer options, validated by the factory); buffers
are allocated only when evidence is requested. Supported requires calibrated alignment, a
complete continuous active-reference window and no reset/realignment/calibration change; fresh
is true only on frames computing coherence (held values never authorize). After a reference gap,
lag confirmation needs a full aligner window plus max-lag search of post-gap processed samples
(~1.3 s of processed audio, counted per processed frame, not active-reference samples) and a
read-only anchor correlation at the anchored lag passing the minimum correlation; it is retried
per processed frame without resetting filter or shift and can take longer or never succeed. No
vendored C changes.

Provisional startup evidence is observation-only diagnostic data carried by the same opt-in
evidence result and independent of calibration, covering the warm-up before first calibration and
the reconvergence window after resets/realignments/invalidations. It is a bounded normalized
cross-correlation delay search between the cleaned (post-AEC) output and the raw reference with
fixed bounds (not developer options): 100 ms correlation window, 100 ms update cadence, 16×
block-mean low-pass decimated coarse search over acoustic lags 0..maxLag (300 ms, bounded by
available active history) plus full-rate ±16-sample refinement (block averaging keeps arbitrary
off-grid delays detectable; per-sample decimation would miss delays off the 16-sample grid), lag
stability over 3 fresh updates within ≤10 ms, and a 5 ms competing-peak exclusion. The first
candidate appears once active history covers the window plus the preprocessor output delay
(~110 ms with preprocess), so max lag searched is 0 there (acoustic lag 0 only); later updates
widen the search as active history grows. A search with no usable candidate (negligible window
energy or no admissible reference) reports not fresh with zero candidate fields, does not count
as a stability observation, clears pending stability and does not update diagnostics extrema.
Preallocated bounded history and scratch (clean 4800 samples, reference 19680 samples = 4800 +
300 ms max lag + 480 output delay), zero steady-state allocations; allocated only when evidence
is requested (Off adds no allocation or per-frame work). It never mutates alignment, shift, the
adaptive filter, frames or the reference; it is invalidated on calibration/lag/shift/realignment
changes, evidence invalidation, reset, inactive reference frames and reference
discontinuity/generation changes. It is **never gate input**: the gate policy ignores provisional
values, which are not gate coverage or threshold evidence.

## Gate policy

The capture echo stage passes evidence to the gate after processing and before the shared
framer; the frame is never mutated.

- A reference discontinuity or playback generation change resets gate state and invalidates
  evidence (no AEC reset). A reset-retry frame and a failing frame pass zero evidence; a
  persistent process error disables the stage and falls back to bypass.
- Unsupported, inactive-reference, lag-unconfirmed or discontinuous evidence passes and resets
  the decision state (it cannot authorize or carry onset across a gap); held (non-fresh)
  supported evidence is neutral. Fresh observations must be supported, reference-active and
  lag-confirmed with an active reference frame.
- Provisional evidence is observation-only diagnostics: the stage logs it and the gate
  aggregates provisional counters, but the decision state ignores it — unsupported established
  evidence with a high provisional candidate never engages, never counts would-gate frames and
  never mutates frames.
- Unengaged: an onset observation — near-empty (`CleanRMS < SilenceFloorRMS` when the floor is
  positive) or coherence ≥ coherence threshold — increments the consecutive onset count and a
  contradictory fresh observation resets it; onset-frames consecutive onset observations engage
  the gate and the engaging frame counts in would-gate frames.
- Engaged: a fresh observation that is near-empty or has coherence ≥ release threshold keeps the
  gate engaged, refreshes hold to hold-frames, and counts as would-gate; a contradictory fresh
  observation (coherence < release threshold) passes immediately (not counted), consumes one
  hold frame if allowance is positive, and once exhausted the next contradiction disengages the
  gate and resets onset. Hold never authorizes on its own.

Logs (Debug; numeric/boolean/enum only): `voice: aec gate configured` once at stage creation
(mode, shadow-only true, thresholds, floor, onset/hold); `voice: aec gate` every 100 processed
frames plus a final partial report (`final: true`) on close/bypass (mode, final, frame counters
by supported/fresh/reference-active/ref-gap/lag-unconfirmed/would-gate/gated, coherence and RMS
extrema, window/interval, thresholds, floor, onset/hold, engaged, provisional counts and
extrema); `voice: aec provisional` (Shadow-only, one line per fresh provisional update, ~100 ms
cadence: coherence, lag, stability, second peak, max lag, window/interval, clean RMS; failed
searches emit no line); `voice: aec levels` every 100 processed echo frames (~1 s: RMS values,
calibration, lag, correlation, realignments, suppression toggle and dB, the `echo_*`
evidence/provisional flags and `gated`/`gate_engaged`, zero/false when Off and populated in
Shadow). Gate configured/gate/provisional lines are Shadow-only; RMS values are computed only at
that boundary (and per frame while the gate is enabled for its counters), keeping the
default-off per-frame path allocation-free.

## Diagnostics and logging

Logging pipeline and privacy: [journal.md](journal.md). AEC logs carry numeric fields only,
never user text, secrets, transcript or audio: `voice: aec alignment` (Info, only on
calibrated/realignment transitions, throttled to stats checks every 100 processed frames),
`voice: aec stopped` at close with lag, shift, correlation, calibrated, realignments, ring
dropped/underrun, `voice: aec enabled` (Debug) once after stage build (capture rate/channels,
suppression toggle and dB), `voice: aec provisional` (Debug, Shadow-only) and `voice: aec levels`
as above. A failed suppression read logs once until a read succeeds. Realignments counts applied
shift changes only; lag and correlation may bounce between near-equal side peaks without a
reset; shift is the anchored applied delay.

## Known limitations

- A playback stream already open when the mic is enabled (disable then enable during `speaking`)
  keeps its original nil/previous reference until the next stream opens — no AEC reference for
  the rest of that reply.
- Ring capacity is sized from the requested playback format; a larger negotiated rate/channel
  count shrinks the effective window proportionally (bounded and correct; the reader converts
  from negotiated info).
- Calibration runs synchronously on the capture-reader goroutine (~30 ms non-race), absorbed by
  the ring/capture queue; race builds assert only a 2 s hang guard.
- 0.1 % clock drift degrades the residual; 60/10 tuning is hardware-specific, the 120/30
  tolerance profile is a fallback option.
- A hardware mic mute is invisible: no echo and no near-end while muted.
- int16-only Speex API limits precision at very low levels.
- The latency hint is always 0 today (the audio library exposes no device latency), so
  calibration runs after ~1.0–1.4 s of far-end activity (measured ~1.29 s).
- The first calibration pays one adaptive-filter/preprocessor reset to recenter the shift; the
  tail fit relies on that centered filter.
- 0.1 correlation hysteresis ignores in-span side lobes: a genuine echo-path change inside the
  covered offset window does not move the anchored shift; larger changes need a clear ≥0.1
  correlation margin.
- The manual hardware smoke pass (P3/P6) remains pending before hardware acceptance with 60/10
  Speex defaults unchanged; the hybrid's Sparse path has no noise suppression before handoff,
  hybrid evidence is unsupported/zero and valid mixed evidence remains open; Sparse-only trials
  do not verify the combined hybrid.
- The echo-dominance gate is Shadow-only (off by default, no muting, Enforce rejected): its
  rolling coherence window can stay high for up to one evidence window after near-end onset
  (would-gate/engaged counters only); speech below the silence floor is near-empty for
  would-gate; post-gap lag confirmation needs ~1.3 s of post-gap processed history and a passing
  anchor correlation (can take longer or never succeed); startup/uncalibrated/reset/refill
  intervals report no supported evidence and pass (not gate coverage or threshold evidence;
  provisional startup candidates are diagnostics only and never gate input); AEC bypass and
  missing-reference paths have no evidence; Shadow never mutes, so echo-only leak windows still
  reach VAD/STT as today ("no echo-only VAD/STT" stays a pending hardware acceptance criterion
  for a future Enforce mode, not delivered by Shadow); P3/P6 hardware measurement is pending
  before hardware acceptance. `bargeIn` defaults to `true` for fresh and legacy-missing settings
  and an explicit saved `false` is honored (product decision 64).

## Verification and pending gates

- **Unverified**: P3/P6 owner-hardware verification and the manual P6 hardware smoke pass (real
  microphone and speakers, speaker and headset runs, 100 % and lower playback volume) before
  hardware acceptance; no hardware verification exists. Sparse-only trials do not verify the
  combined hybrid. The criterion that echo-only windows produce no VAD speech start and no STT
  request is **not** delivered by Shadow and must not be reported as passed from a Shadow run.
- **Evidence required**: combined Sparse→Speex hybrid hardware verification at 100 % and lower
  playback volume over speakers and headset; no automatic microphone opening. The ADR-0019
  measurement matrix applies only where valid evidence exists: hybrid evidence is
  unsupported/zero and the gate stays off (Shadow off), so the matrix cannot be measured on the
  hybrid path until valid mixed evidence is designed (open). The measurement procedure and its
  acceptance checks are owned by
  [testing-voice.md](../standards/testing-voice.md#hardware-measurement-gates).
- **Consequence of failure**: no hardware acceptance and no Enforce mode; `EchoGateEnforce`
  stays rejected and Shadow never mutes; only owner evidence changes these gates. The `bargeIn`
  default on for single-user preproduction is product decision 64 and does not depend on P6.
- **Provisional evidence**: observation-only startup/refill candidates are diagnostics only —
  not gate coverage, not threshold evidence — and authorize no Enforce mode. P1/P2 echo-only and
  double-talk measurement data exists only in local git-ignored scaffolding (not a decision); P6
  remains pending.
- **Automated checks**: adapter fixtures, alignment/NCC, evidence estimator, reference
  continuity, stage/gate checks and bootstrap cgo end-to-end checks are specified in
  [testing-voice.md](../standards/testing-voice.md).

## Compatibility

Nil echo-canceller factory bypasses AEC and keeps the legacy capture path; the legacy reference
read path is sample/resampler bit-exact and gaps never reset the resampler. `!cgo` builds keep
`ErrUnavailable` canceller creation (compilation/unit tests only; CGO-only build/CI —
[ADR-0005](../decisions/0005-cgo-audio-build.md)). No Enforce or muting mode exists. Noise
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
