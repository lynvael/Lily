# Voice testing

Status: Current
Scope: voice testing strategy — fixtures, thresholds, timing, allocation regressions — the
progressive Sparse→Speex hybrid contract, and the P3/P6 hardware measurement procedure/matrix.
Gate status, required evidence and consequence of failure are owned by
[echo-cancellation.md → Verification and pending gates](../architecture/echo-cancellation.md#verification-and-pending-gates).
General test rules and commands: [testing.md](testing.md); real-provider voice run:
[testing-integration.md](testing-integration.md).

## Fakes and audio units

Fake ports only: fake VAD (probability sequence), fake input/output (WAV/buffers), deterministic
clock; real microphones and speakers are never used. Fake detector factories are per-session
(reset isolated); fake audio preferences expose noise suppression (fallback `{true, 15}`), phrase
limit and device IDs; fake echo cancellers record calls, resets, closes, suppression, failures,
evidence and evidence invalidation.

Audio units verify: resampler chunked streaming matches single-pass bit-exactly (plus flush);
WAV rate errors (`ErrInvalidWAV`, `ErrUnsupportedWAV`, `ErrInvalidSampleRate` for 8000..384000);
playback conversion matches one-shot conversion with an allocation-free reused destination;
reference ring/reader continuity (tracked overwrite skips, status reads mark discontinuity,
legacy read bit-exact, race-clean); allocation-free malgo capture/playback/queue paths; pooled
frames (16 MiB budget, 8 slots normally, at least one); partial-write rollback; optional
real-hardware smoke.

## Echo cancellation adapter

Fixtures: synthetic deterministic speech-like signals (tanh echo, 48 ms lag, 0.25 gain, noise;
multipath tails). cgo tests run with `CGO_ENABLED=1`; `!cgo` validates configuration then returns
`ErrUnavailable`.

- **Suppression and calibration**: across lags and hints ≥20 dB ERLE after convergence, lag
  within 1 ms, correlation ≥0.5. First calibration recenters (shift ≈ lag − 10 ms, one
  realignment): ERLE ≥35 dB direct, ≥30 dB mild tails, ≥38 dB heavy tails; covered-window
  hysteresis rejects a competing 60 ms side peak; realigning outside the window needs ≥0.1
  correlation margin. Preprocessor required: ≥8 dB over linear-only (linear <25 dB). Double-talk
  keeps near-end speech within −6..+3 dB and recovers ≥15 dB; early echo converges under 60/10
  and 120/30; lag change realigns once.
- **Lifecycle and suppression controls**: reset keeps the lag and restarts the progressive
  hybrid cycle; reset/close idempotent; process panics on length mismatch and after close; stats
  start from the latency hint (silence never calibrates). Noise suppression: initial preference
  applied, live apply, reset keeps latest, no-preprocessor no-op, dB clamped 0..40 (default 15 →
  15/40/15).
- **Calibration stall**: non-race cgo runs assert max calibration frame < 500 ms and linearized
  stereo ring occupancy < 48,000 samples (measured max ~30 ms); race runs assert only a 2 s hang
  guard and do not require ring absorption.
- **Hybrid contract**: Sparse starts with 40 ms prior history, its available range grows by
  10 ms frames up to 300 ms, and lag is refined at sample resolution (not quantized to 10 ms);
  parallel raw Speex runs at 60/10; output hands off to Speex 2 s after calibration/realignment
  with an 80 ms fade; reset restarts the cycle; a reference discontinuity clears Sparse history
  but not the handoff or Speex state; noise suppression affects Speex only and not Sparse until
  handoff (potentially indefinitely); hybrid evidence is unsupported/zero; stats report Speex
  only. Valid mixed evidence remains open; Sparse-only trials do not verify the combined hybrid.
- **Alignment and evidence units**: coverage includes suppression mapping and clamping, lag
  estimation correlation/refinement, recenter/deadband, hysteresis, failed-calibration retry,
  reset keeping alignment while clearing pacing/history, request validation (evidence
  window/interval 10–1000, negative hint, canceled context) and allocation-free calibration.
  Evidence checks cover estimator states and cgo fixtures (echo-only high vs double-talk low
  coherence, reset/inactive reference, leak window, realignment invalidation, post-gap lag
  confirmation, invalidation keeping alignment/filter); default off returns zero evidence and no
  buffers; processing with evidence is allocation-free; bindings cover control round-trip, live
  suppression update and no-preprocessor no panic.
- **Provisional startup estimator**: delay search before calibration verifies reported
  window/interval, first fresh frame at `(window + outputDelay)/frame − 1` with max lag 0, next
  fresh candidate 100 ms later, lag within 32 samples, unstable then stable after 3 updates;
  off-grid delay sweep over offsets 0..15 samples on speech-like and white-noise references
  (every offset detected with high coherence, refined lag within 1 sample, stable candidates);
  off-grid competing-peak exclusion; near-end speech lowering coherence; lag-jump stability
  reset; failed search (zero-energy clean window) reports not fresh with zero candidate fields;
  inactive-reference and explicit invalidation clearing/refill at the exact frame; zero
  allocations. cgo fixtures show warm-up echo-only detected before first calibration (exact
  first fresh frame, lag ~48 ms) while established evidence stays unsupported, warm-up
  double-talk lowers coherence, invalidation and realignment invalidate then refill provisional
  without changing stats, and Off-vs-On output and stats are bit-identical.

## AEC wiring and Shadow gate

- **Wiring**: capture request `{48000,1}` with AEC versus `{}` without; echo stage between
  capture and VAD; negotiated capture rate resampled to 48 kHz before processing; playback
  carries the reference ring with the render tap; ring nil without AEC. Mic disable closes
  canceller/ring; re-enable creates a fresh canceller; stop closes; `bargeIn` toggle keeps the
  canceller; factory error falls back to bypass; process error resets once, retries the same
  frame, then bypasses; partial 48 kHz frame flushed on mid-frame bypass; ring persists and the
  reader is rebuilt per playback format generation (stale publish does not leak). Known coverage
  gap: bypass runs at 48 kHz capture, so flushing the negotiated non-48 kHz capture resampler
  tail on mid-frame bypass is not exercised.
- **Logs and suppression**: logs numeric/boolean/enum only, no transcript text, audio or secrets.
  Noise suppression read error gives `{true, 15}` with a warning; live changes apply on the
  ~100 ms poll; read error keeps the previous configuration and logs once; bypassed/closed paths
  are no-ops.
- **Shadow gate validation**: unknown mode/threshold/release/floor/onset/hold rejected; Enforce
  rejected matching both `ErrInvalidEchoGateConfig` and `ErrEchoGateEnforceDisabled` via
  `errors.Is` (neither sentinel wraps the other); service construction rejects it.
- **Shadow gate state and stage**: hysteresis/hold/onset; lag confirmation required; held or
  contradictory cadences never authorize; gaps reset. Counters and extrema report every 100
  processed frames and as a final partial window on close/bypass; default Off passes through
  with no gate logs or evidence; Shadow never mutates audio (VAD frames keep cleaned samples,
  `gated=false`, `gated_frames=0`, gate/levels fields match); reference discontinuity or
  generation change invalidates evidence; Shadow requests evidence, Off does not.
- **Provisional diagnostics**: one `voice: aec provisional` Debug line per fresh provisional
  update (coherence, lag, lag stable, second-peak coherence/lag, max lag, window, interval,
  clean RMS); provisional fields in levels; provisional counters/extrema in gate reports from
  fresh updates only (held values ignored); unsupported established evidence with a high fresh
  provisional candidate never engages or counts (fresh/would-gate/gated frames 0, engaged false)
  and VAD frames stay unchanged; Off emits no provisional line and zero/false fields;
  discontinuity and inactive-provisional-reference observations are not aggregated.
- **Bootstrap cgo end-to-end**: real SpeexDSP with synthetic speaker echo; echo-only yields 0 of
  110 VAD frames above 0.012 RMS (max 0.0002), no interruption or transcript; double-talk yields
  "stop" and sends the batch; preferences `{true, 15}`. Off-vs-Shadow: 20-frame interval
  sample-identical, identical transcripts/outcomes; Off emits no gate reports; Shadow reports
  mode, evidence window 250 ms, interval 10 ms, zero gated frames and non-empty
  supported/fresh/would-gate counters.

## Pipeline, devices and diagnostics

Verification covers the workflow rules in their owning documents; representative checks and
thresholds:

- **Segmentation and phrase limit**: invalid segmenter configuration rejected and exit-frame tail
  preserved; empty/whitespace transcript is no speech, not failure. Phrase limit defaults to 120
  runes (20..1000), resolves per reply and applies from the next reply; read error or
  non-positive falls back with a warning; static splitter configuration skips preference reads;
  splitting emits at sentence boundaries only, keeps crossing sentences whole and never emits
  empty/whitespace.
- **Playback and streaming TTS**: playback opens after the first phrase; stream and synthesizer
  close before `SpeakingFinished`; request default 48 kHz/2 and negotiated info conversion with
  invalid-info rejection; first non-empty chunk with a valid rate is written before end of
  stream; chunks plus tail match one-shot conversion; invalid/varying rates and receive errors
  fail playback; empty stream reports `voice: empty synthesis stream`; barge-in closes the clip
  stream without a playback error.
- **Event spool**: round-trip for the three voice event types; priority state events; memory/
  spill/overflow 256/768/1024 and eviction order; nil-spool memory-only rule; shutdown drain
  includes spill; panicking sink isolated; negotiated clip matches one-shot conversion while the
  request stays 48 kHz stereo; shared reply events bypass the spool; the codec rejects
  reply/move/activity payloads.
- **Speech policy and live activity**
  ([ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)): coverage of
  first-round streaming, tool-boundary flush and playback continuity, later-round final-only
  speech, action-only and truly empty replies, phrase limit/backpressure, failed/cancelled
  replies, decision input filtering, stop/suppression, TTS failure, and live reasoning/tool/
  activity on the shared path end to end to Wails events. Real-provider channel variance and
  multi-round provider behavior remain manual/unverified.
- **Reply settlement**: closing without draining releases dialogue admission; closing while
  reading yields the terminal then end-of-stream; queued events are never evicted after close;
  cancellation is recorded before cancel and wins over buffered chunks/end-of-stream; the voice
  app drains on `yield`/`retort`.
- **Microphone, barge-in and devices**: ordering/supersession and capability errors for mic
  intents; `bargeIn` half-duplex drop and barge-in transitions, deferred failures, pending queue
  bound 4, typed-turn cancellation of stale capture/STT/arbiter and shared admission/retirement.
  Device-ID validation (trim, 256-rune cap), playback fallback retry once, capture read-error
  mic disable, monitor transitions and level delivery bypassing the event buffer/spool, level
  mapping, numeric/boolean-only voice debug logs and UI error wrapping are covered.

## Timing and deadlines

| Item | Contract |
|---|---|
| Arbiter outer timeout | default 3 s, overridable with `WithArbiterTimeout` |
| Shadow gate frame budget | stays within the 10 ms capture frame |
| Streaming TTS idle timeout | 60 s reset on progress; optional positive whole-stream timeout |
| Calibration stall | production: frame < 500 ms, ring < 48,000 samples; race builds: 2 s hang guard only |

## Hardware measurement gates

The P3/P6 hardware gate status, required evidence and consequence of failure are owned by
[echo-cancellation.md → Verification and pending gates](../architecture/echo-cancellation.md#verification-and-pending-gates).
This section owns the measurement procedure and matrix referenced from there.

P6 manual hardware verification
([ADR-0013](../decisions/0013-echo-cancellation.md)): real microphone and speakers, speaker and
headset runs, 100 % and lower playback volume, on the combined progressive Sparse→Speex hybrid
(Sparse-only trials do not verify it). P3/P6 remain pending before hardware acceptance;
`bargeIn` defaults on for fresh and legacy-missing settings and an explicit saved `false` is
honored (item 64); no automatic microphone opening; `EchoGateEnforce` stays rejected. Hybrid
echo evidence is unsupported/zero, so the
[ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md) stays off in normal Lily
(Shadow off); the ADR-0019 matrix below cannot be measured on the hybrid path until valid mixed
evidence is designed (open). Hardware mic mute is invisible; 0.1 % clock drift degrades residual;
60/10 Speex tuning is hardware-specific (120/30 fallback). Noise suppression affects Speex only,
not Sparse until handoff, potentially indefinitely. Debug log `%APPDATA%\Lily\lily.log`,
numeric/boolean/enum only, no audio or transcript.

Historical P3/P6 gate measurement matrix (ADR-0019; not measurable on the current hybrid path
because evidence is unsupported/zero; valid mixed evidence remains open):

- Thresholds and windows are fixed from fresh supported observations only; startup,
  reset/realignment and post-gap/refill windows are recorded separately (supported/fresh frames
  = 0) and never count as low coherence.
- Coherence threshold sits above the highest supported double-talk coherence and below the
  lowest supported echo-only leak-window coherence with margins; release threshold below onset;
  silence floor RMS below the quietest near-end speech to pass; window, cadence, onset and hold
  come from the separation and reader-budget check.
- Report supported echo-only min versus double-talk max separation and any overlap; on overlap
  the pass side wins (raise the threshold or do not gate, accept a possible extra STT request,
  arbiter as safety net) and record the residual risk.
- Gated frames are 0 everywhere; supported/fresh frames are non-zero only in supported windows;
  would-gate frames and engaged state only on fresh supported observations and quiet for
  listening, user-only and headphone runs; ref-gap and lag-unconfirmed frames are reported
  separately; coherence extrema come from fresh usable observations only; no capture-reader
  frame drops.
- Provisional startup evidence (`voice: aec provisional`, provisional counters, provisional
  levels fields) is recorded separately as observation-only candidate data: it is not gate
  coverage or threshold evidence and never feeds a gate decision. P1/P2 echo-only and double-talk
  measurement data exists only in local git-ignored scaffolding; P6 remains pending and no
  provisional value sets a threshold or authorizes Enforce.

## References

- [Testing](testing.md)
- [Real-provider integration suite](testing-integration.md)
- [ADR-0013 acoustic echo cancellation](../decisions/0013-echo-cancellation.md)
- [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md)
- [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md)
