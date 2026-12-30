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
(reset isolated); fake audio preferences expose capture preferences (barge-in, sensitivity
default `-50`, dictation pauses default `200`/`2500`), noise suppression (fallback
`{true, 15}`), phrase limit and device IDs; fake echo
cancellers record calls, resets, closes, suppression, failures and reference discontinuities.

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
  Sparse tap gains are signed so inverted-polarity paths cancel while near speech survives;
  parallel raw Speex runs at 60/10; output hands off to Speex 2 s after calibration/realignment
  with an 80 ms fade; reset restarts the cycle; a reference discontinuity clears Sparse history
  and any fast-recovery candidate but not the handoff or Speex state; noise suppression affects
  Speex only and not Sparse until handoff (potentially indefinitely); stats report Speex only.
  Sparse-only trials do not verify the combined hybrid.
- **Alignment and continuity units**: coverage includes suppression mapping and clamping, lag
  estimation correlation/refinement, recenter/deadband, hysteresis, failed-calibration retry,
  reset keeping alignment while clearing pacing/history and fast-recovery state, request
  validation (negative hint, canceled context) and allocation-free calibration. Processing is
  allocation-free; the SpeexDSP canceller's `OnReferenceDiscontinuity` is a no-op preserving
  stats; the hybrid clears Sparse history and any fast-recovery candidate without resetting
  Speex or the handoff timeline. Synthetic fast-recovery fixtures cover the earlier-than-shift
  Sparse primary lag after full handoff, three 40 ms blocks plus a 160 ms window,
  margins/deadband, pause/discontinuity and fresh-window scheduling; they are not hardware
  acceptance. Bindings cover control round-trip, live suppression update and no-preprocessor no
  panic.

## AEC wiring and continuity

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
- **Continuity**: a reference gap (partial underrun or producer overwrite) calls
  `OnReferenceDiscontinuity` after processing that frame; a playback generation change calls it
  before the first frame under the new generation; neither resets the adaptive filter. The
  removed echo-dominance gate and provisional diagnostics leave no gate/provisional lines or
  echo/gate fields in `voice: aec levels`.
- **Bootstrap cgo end-to-end**: real SpeexDSP with synthetic speaker echo; echo-only frames
  stay below the VAD threshold with no interruption or transcript; double-talk yields "stop"
  and sends the batch; preferences `{true, 15}`. A fixed echo-only interval keeps its expected
  VAD frame count with recorded audio and no interruption while near-end double-talk yields
  transcripts and a yield interruption.

## Pipeline, devices and diagnostics

Verification covers the workflow rules in their owning documents; representative checks and
thresholds:

- **Segmentation and phrase limit**: invalid segmenter configuration rejected and exit-frame tail
  preserved; sensitivity gate requires both Silero probability and frame RMS at/above the
  threshold at speech start only, preserves continuation/pre-roll/end detection, applies a
  committed change to the next start without restarting capture, and on a preference read error
  keeps the previous threshold (default `-50` before first knowledge); empty/whitespace transcript
  is no speech, not failure. Phrase limit defaults to 120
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
  reply/move/activity and draft payloads; `voice.draft` is emitted out of band and never
  buffered or spooled.
- **Continuous voice draft**: two independent deadlines from the same speech end (fragment queues
  STT, send permits whole-draft submission), defaults 200/2500 ms, frozen per draft with settings
  changes applying next draft, countdown on VAD frame boundaries (32 ms), renewed speech reset
  keeping earlier fragments, slow STT waiting without timer restart, FIFO bound 16 overflow to
  recoverable with `too many fragments`, empty draft clearing, single combined transcript on
  accepted send, recoverable drain and no auto-send after Stop/error/barge-in off, early
  dismissal rejection while draining, idle dismissal no-op, keep-until-dismissal and ignored new
  speech while recoverable, arbiter during thinking and speaking, renewed speech invalidating a
  stale arbitration
  decision, 25% playback ducking and restore, barge-in off blocking frames during thinking and
  speaking, typed turns aborting active drafts while preserving recoverable ones, and draft
  status/event contract against UI DTOs.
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
  app drains on `yield`/`retort`/`silence`.
- **Microphone, barge-in and devices**: ordering/supersession and capability errors for mic
  intents; `bargeIn` half-duplex drop during thinking and speaking, mid-interruption toggle-off
  recovery without auto-send, barge-in transitions, deferred failures, pending continuation queue
  bound 4, `silence` batch saving/failure/supersession without a reply, typed-turn cancellation
  of stale capture/STT/arbiter and shared admission/retirement; combined draft preview,
  countdown, recovery merge/dismissal and dictation pause validation in frontend pure tests.
  Device-ID validation (trim, 256-rune cap), playback fallback retry once, capture read-error
  mic disable, monitor transitions and level delivery bypassing the event buffer/spool, level
  mapping, per-tick highest input dBFS with `-80..0` clamp and processed/raw source (raw preview
  for standalone monitoring or AEC bypass), numeric/boolean-only voice debug logs and UI error
  wrapping are covered.

## Timing and deadlines

| Item | Contract |
|---|---|
| Arbiter outer timeout | default 3 s, overridable with `WithArbiterTimeout` |
| Streaming TTS idle timeout | 60 s reset on progress; optional positive whole-stream timeout |
| Calibration stall | production: frame < 500 ms, ring < 48,000 samples; race builds: 2 s hang guard only |

## Hardware measurement gates

The P3/P6 hardware gate status, required evidence and consequence of failure are owned by
[echo-cancellation.md → Verification and pending gates](../architecture/echo-cancellation.md#verification-and-pending-gates).
This section owns the measurement procedure and matrix referenced from there.

P6 manual hardware verification
([ADR-0013](../decisions/0013-echo-cancellation.md)): real microphone and speakers, speaker and
headset runs, 100 % and lower playback volume, on the combined progressive Sparse→Speex hybrid
(Sparse-only trials do not verify it). P3/P6 remain pending before hardware acceptance and are
unconfirmed; `bargeIn` defaults on for fresh and legacy-missing settings and an explicit saved
`false` is honored (item 64); no automatic microphone opening. Hardware mic mute is invisible;
0.1 % clock drift degrades residual; 60/10 Speex tuning is hardware-specific (120/30 fallback).
Noise suppression affects Speex only, not Sparse until handoff, potentially indefinitely.
Debug log `%APPDATA%\Lily\lily.log`, numeric/boolean/enum only, no audio or transcript.

Pending P3/P6 acceptance criteria on the combined hybrid:

- Echo-only windows (steady state, uncalibrated reply start and post-reset/realignment) at 100 %
  and a lower playback volume over speakers produce no VAD speech start and no STT request, and
  the reported self-echo does not recur.
- Genuine double-talk (quiet/normal/loud, early/mid/late in a reply) still produces its STT
  request and interruption; a valid barge-in is expected to reach STT, so the criterion is no
  STT from echo-only stretches, not zero STT while Lily is speaking.
- User-only listening and headphone runs produce no echo STT; no capture-reader frame drops.
- Record actual VAD speech starts and STT requests per window; the echo-dominance gate and its
  diagnostics were removed (item 68;
  [ADR-0019](../decisions/0019-echo-dominance-gate.md) is historical), so no gate or provisional
  counters and fields exist.

## References

- [Testing](testing.md)
- [Real-provider integration suite](testing-integration.md)
- [ADR-0013 acoustic echo cancellation](../decisions/0013-echo-cancellation.md)
- [ADR-0019 echo-dominance gate (historical, withdrawn)](../decisions/0019-echo-dominance-gate.md)
- [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md)
- [ADR-0038 manual microphone sensitivity](../decisions/0038-manual-microphone-sensitivity.md)
- [ADR-0039 continuous voice draft](../decisions/0039-continuous-voice-draft.md)
