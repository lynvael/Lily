# Echo cancellation

Status: Current
Scope: AEC in the voice capture path — the progressive Sparse→Speex hybrid, vendored SpeexDSP
engine and adapter, reference tap and ring, alignment and calibration, noise suppression, known
limitations and hardware gates. The echo-dominance gate and its diagnostics were removed
(product decision 68; [ADR-0019](../decisions/0019-echo-dominance-gate.md) is historical). The
port contract is in
[voice-contracts.md](voice-contracts.md#echo-cancellation); capture framing in
[audio-pipeline.md](audio-pipeline.md#lifecycle-overview); settings in
[settings-contracts.md](settings-contracts.md); UX in [design/voice.md](../design/voice.md);
decisions in [ADR-0013](../decisions/0013-echo-cancellation.md) and
[ADR-0019](../decisions/0019-echo-dominance-gate.md) (historical).

## Engine and adapter

AEC removes Lily's own playback from the microphone so barge-in works with speakers. The
progressive Sparse→Speex hybrid is always on with the mic in cgo builds; no feature flag, off
switch or filter/guard tuning. The only AEC preprocessor controls are the noise suppression
toggle and dB level; speech-start sensitivity is a separate level gate outside AEC
([ADR-0038](../decisions/0038-manual-microphone-sensitivity.md)).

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
  lag is refined at sample resolution (not quantized to 10 ms). Sparse tap gains are signed
  within magnitude bounds, so inverted-polarity echo paths and mixed reflections cancel while
  near speech is preserved. Speex runs raw with the default
  60 ms filter / 10 ms guard tuning.
- **Progressive handoff**: output starts on Sparse and hands off to Speex 2 s after calibration
  or realignment, completed with an 80 ms fade. Reset restarts the progressive cycle. A
  reference discontinuity clears Sparse history and any fast-recovery candidate but does not
  clear the handoff state or the Speex state.
- **Noise suppression scope**: noise suppression affects the Speex path only. The Sparse output
  has no noise suppression until handoff, potentially indefinitely when handoff does not occur.
- **Stats and limits**: stats report Speex stats only. The echo-dominance gate and its
  diagnostics were removed (product decision 68; ADR-0019 is historical). Sparse-only trials do
  not verify the combined hybrid.

## Echo processing pipeline

- **Wiring**: the echo-canceller factory dependency is optional; `nil` bypasses AEC and keeps the
  legacy 16 kHz capture path. Bootstrap passes the progressive Sparse→Speex hybrid in normal
  Lily. A reference ring is created per mic session and published via atomics; the playback
  stream attaches it to the playback request (nil when bypassed/inactive). The capture-reader
  goroutine owns the canceller and is the only caller of process/reset/stats/set-suppression/
  close; the playback callback reaches only the render-reference push.
- **Stage order**: downmix → resample to 48 kHz → 480-sample frames → reference read → echo
  process → 48→16 kHz → 512-sample framer → VAD/segmenter. With AEC active the app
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
- **Fast recovery after handoff**: once full handoff is reached (Speex weight ≥1 and
  calibrated) and the Sparse primary tap lag is available, an earlier-than-shift lag
  (`shift − lag ≥ 2 ms`, lag 0..300 ms) can realign without a full lag search. Starting and
  applying require the candidate shift to differ from the current shift by the ≥10 ms deadband;
  the hint must stay within 1 ms. Three non-overlapping 40 ms active blocks accumulate, then
  one fresh 160 ms window; each check requires active reference (RMS ≥ 1e-4) and NCC ≥ 0.5 at
  the candidate, at least 0.1 better than the anchored lag. Success updates lag, correlation,
  shift, refLag and refCorr, increments realignments, resets the adaptive filter/preprocessor
  and restarts the 2 s handoff cycle. Weak/inactive reference, missing/changing hint,
  discontinuity or reset clears the candidate; reset also drops the fresh-window wait. This
  path leaves the regular calibrated 10 s active-far-end check timer unchanged; after a
  successful fast realignment the deferred scheduled full check waits for a fresh 1 s capture
  window first.
- **Timing**: calibration starts after ~1.0–1.4 s of far-end activity (≥1 s active far-end,
  1.3 s capture history; measured ~1.29 s).
- **Stats**: lag and correlation are the latest accepted measurement (lag may vary on re-checks);
  shift is the anchored applied shift (moves only on realignments); calibrated means at least
  one success; realignments counts applied shift changes only.

## Noise suppression

The noise-suppression controls are Settings → Voice "Noise suppression" (`noiseSuppression`,
default `true`) and "Noise suppression level" (`noiseSuppressionDb`, 0–40 dB, step 1, default 15,
disabled while off), auto-saved with the 300 ms debounce; fields and validation in
[settings-contracts.md](settings-contracts.md), labels and hints in
[design/settings.md](../design/settings.md) and [design/voice.md](../design/voice.md). Settings
→ Audio adds a speech-start sensitivity threshold that gates speech starts on the post-AEC
frame level and does not change the AEC or preprocessor audio path
([ADR-0038](../decisions/0038-manual-microphone-sensitivity.md)). Under the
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

## Reference discontinuity and the removed echo-dominance gate

The echo-dominance gate, its Shadow-only instrumentation, per-frame echo evidence and
observation-only provisional startup diagnostics were removed (product decision 68); the
withdrawn design and measurement history are in
[ADR-0019](../decisions/0019-echo-dominance-gate.md). No gate or provisional diagnostics are
logged, and `voice: aec levels` no longer carries echo or gate fields.

A reference continuity gap (partial underrun or producer overwrite) is reported after the frame
is processed and a playback-format generation change before the first frame under the new
generation. The stage calls `EchoCanceller.OnReferenceDiscontinuity()`; it does not reset the
adaptive filter or alignment. The SpeexDSP canceller's implementation is a no-op; the hybrid
canceller clears Sparse history and any fast-recovery candidate without resetting Speex or
restarting the handoff timeline.

## Diagnostics and logging

Logging pipeline and privacy: [journal.md](journal.md). AEC logs carry numeric fields only,
never user text, secrets, transcript or audio: `voice: aec alignment` (Info, only on
calibrated/realignment transitions, throttled to stats checks every 100 processed frames),
`voice: aec stopped` at close with lag, shift, correlation, calibrated, realignments, ring
dropped/underrun, `voice: aec enabled` (Debug) once after stage build (capture rate/channels,
suppression toggle and dB), and `voice: aec levels` every 100 processed echo frames (~1 s: raw,
clean and ref RMS values, calibration, lag, correlation, realignments, suppression toggle and
dB). The removed gate and provisional lines (`voice: aec gate`, `voice: aec provisional`) and
the `echo_*`, `gated` and `gate_engaged` fields are no longer emitted. A failed suppression read
logs once until a read succeeds. Realignments counts applied shift changes only; lag and
correlation may bounce between near-equal side peaks without a reset; shift is the anchored
applied delay.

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
- Fast recovery is narrow by design: it handles only an earlier-than-shift Sparse primary lag
  after full handoff; later delay drift, double-talk, weak reference, near-equal side peaks and
  covered-window changes do not realign it, and the regular 10 s full check remains the
  fallback.
- The manual hardware smoke pass (P3/P6) remains pending before hardware acceptance with 60/10
  Speex defaults unchanged; the hybrid's Sparse path has no noise suppression before handoff;
  Sparse-only trials do not verify the combined hybrid. Echo-only windows still reach VAD/STT as
  today: the echo-only criterion (no VAD speech start and no STT request) remains pending before
  hardware acceptance. `bargeIn` defaults to `true` for fresh and legacy-missing settings and an
  explicit saved `false` is honored (product decision 64). The echo-dominance gate and its
  diagnostics were removed (product decision 68).

## Verification and pending gates

- **Unverified**: P3/P6 owner-hardware verification and the manual P6 hardware smoke pass (real
  microphone and speakers, speaker and headset runs, 100 % and lower playback volume) before
  hardware acceptance; no hardware verification exists. Sparse-only trials do not verify the
  combined hybrid. The criterion that echo-only windows produce no VAD speech start and no STT
  request remains pending.
- **Evidence required**: combined Sparse→Speex hybrid hardware verification at 100 % and lower
  playback volume over speakers and headset; echo-only windows (steady state, uncalibrated reply
  start and post-reset/realignment) produce no VAD speech start and no STT request and the
  reported self-echo does not recur; genuine double-talk still transcribes and interrupts;
  listening/user-only and headphone runs produce no echo STT; no automatic microphone opening.
  The measurement procedure and its acceptance checks are owned by
  [testing-voice.md](../standards/testing-voice.md#hardware-measurement-gates).
- **Consequence of failure**: no hardware acceptance; only owner evidence changes the gate. The
  `bargeIn` default on for single-user preproduction is product decision 64 and does not depend
  on P6. The echo-dominance gate and its diagnostics were removed (product decision 68;
  ADR-0019 is historical). Speech-start sensitivity gates starts on the post-AEC frame RMS but
  does not replace hardware acceptance: its initial threshold is a tuning starting point, not
  a hardware acceptance result, and the P3/P6 gate and echo-only criterion are unchanged
  ([ADR-0038](../decisions/0038-manual-microphone-sensitivity.md)).
- **Automated checks**: adapter fixtures, alignment/NCC, reference continuity, stage
  continuity/reset-retry checks, synthetic fast-recovery fixtures (three 40 ms blocks plus a
  160 ms window, margins/deadband, pause/discontinuity and fresh-window scheduling) and
  bootstrap cgo end-to-end checks are specified in
  [testing-voice.md](../standards/testing-voice.md). Synthetic fast-recovery evidence is not
  hardware acceptance: P3/P6 remain pending and unverified.

## Compatibility

Nil echo-canceller factory bypasses AEC and keeps the legacy capture path; the legacy reference
read path is sample/resampler bit-exact and gaps never reset the resampler. `!cgo` builds keep
`ErrUnavailable` canceller creation (compilation/unit tests only; CGO-only build/CI —
[ADR-0005](../decisions/0005-cgo-audio-build.md)). No echo-dominance gate or muting mode exists.
Noise suppression is two-state plus a dB ceiling; legacy settings missing the fields load as
`true`/15, explicit `false`/0 preserved ([settings-contracts.md](settings-contracts.md)).

## References

- [ADR-0005 cgo audio build](../decisions/0005-cgo-audio-build.md),
  [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0013 acoustic echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0019 echo-dominance gate (historical, withdrawn)](../decisions/0019-echo-dominance-gate.md),
  [ADR-0038 manual microphone sensitivity](../decisions/0038-manual-microphone-sensitivity.md)
- [voice-contracts.md](voice-contracts.md#echo-cancellation),
  [audio-pipeline.md](audio-pipeline.md), [barge-in.md](barge-in.md),
  [settings-contracts.md](settings-contracts.md), [journal.md](journal.md),
  [testing-voice.md](../standards/testing-voice.md),
  [libraries.md](../standards/libraries.md), [design/voice.md](../design/voice.md)
