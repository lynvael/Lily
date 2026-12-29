# Voice testing

Status: Current
Scope: voice testing strategy — fixtures, thresholds, timing, allocation regressions — the progressive
Sparse→Speex hybrid contract, and the P3/P6 hardware measurement procedure/matrix. Gate status, required evidence and consequence of failure are owned by
[echo-cancellation.md → Verification and pending gates](../architecture/echo-cancellation.md#verification-and-pending-gates).
General test rules and commands: [testing.md](testing.md); real-provider voice run:
[testing-integration.md](testing-integration.md).

## Fakes and audio units

Fake ports only: fake VAD (probability sequence), fake input/output (WAV/buffers), deterministic clock; real
microphones and speakers are never used. Fake detector factories are per-session (`Reset` isolated); fake
`AudioPreferences` expose `NoiseSuppression` (fallback `{true, 15}`), `TTSPhraseLimitRunes` and device IDs;
fake echo cancellers record calls, resets, closes, suppression, failures, evidence and `InvalidateEvidence`.

Audio units (`internal/audio`, `adapters/audio/malgo`) verify resampler streaming vs single-pass bit-exact
equality and `Flush`, WAV 8000..384000 Hz errors (`ErrInvalidWAV`, `ErrUnsupportedWAV`,
`ErrInvalidSampleRate`), `PlaybackConverter` matching `ToPlayback` with allocation-free reused `dst`,
reference ring/reader continuity (`ReadTracked` overwrite skips, `ReadWithStatus` → `Discontinuous`, legacy
`Read` bit-exact, `-race`), malgo zero-allocation capture/playback/`sampleQueue` paths, pooled frames (16 MiB
budget, 8 slots normally, at least one), partial-write rollback and optional real-hardware `TestDeviceSmoke`.

## Echo cancellation adapter

Fixtures: synthetic deterministic speech-like signals (tanh echo, 48 ms lag, 0.25 gain, noise; multipath
tails). `CGO_ENABLED=1` for cgo tests; `!cgo` validates config then returns `ErrUnavailable`.

- Suppression across lags/hints: ≥20 dB ERLE after convergence, lag within 1 ms, correlation ≥0.5. First
  calibration recenters (shift ≈ lag − 10 ms, `Realignments == 1`): ERLE ≥35 dB direct, ≥30 dB mild tails,
  ≥38 dB heavy tails; covered-window hysteresis rejects a competing 60 ms side peak; realigning outside the
  window needs ≥0.1 NCC margin. Preprocessor required: ≥8 dB over linear-only (linear <25 dB). Double-talk
  keeps near-end speech within −6..+3 dB and recovers ≥15 dB; early echo converges under 60/10 and 120/30;
  lag change realigns once.
- Reset keeps the lag and restarts the hybrid progressive cycle; reset/close idempotent; `Process` panics on length mismatch and after `Close`; `Stats`
  from `LatencyHint` (silence never calibrates). Noise suppression: initial `EchoOptions.Suppression`, live
  `SetNoiseSuppression`, `Reset` keeps latest, no-preprocessor no-op, dB clamped 0..40 (default 15 → 15/40/15).
- Calibration stall: `cgo && !race` asserts max calibration frame < 500 ms and linearized stereo ring
  occupancy < 48,000 samples (measured max ~30 ms); `-race` asserts only a 2 s hang guard
  (`calibrationStallCeiling`) with `enforceRingAbsorption=false`.
- Progressive hybrid (current normal Lily): Sparse starts with 40 ms prior history, its available
  range grows by 10 ms frames up to 300 ms, and lag is refined at sample resolution (not
  quantized to 10 ms); it runs in parallel with raw Speex at 60/10; output hands off to Speex
  2 s after calibration/realignment with an 80 ms fade; `Reset` restarts the cycle; a reference
  discontinuity clears Sparse history but not the handoff or Speex state; noise suppression affects
  Speex only and not Sparse until handoff (potentially indefinitely); hybrid evidence is
  unsupported/zero; `Stats` reports Speex only. Valid mixed evidence remains open; Sparse-only
  trials do not verify the combined hybrid.
- Pure Go: suppression mapping/clamp, `estimateLag` NCC/refinement, recenter/deadband, hysteresis, failed
  calibration retry, `Reset` keeps alignment and clears pacing/history, request validation (evidence
  window/interval 10–1000, negative hint, canceled context), allocation-free calibration. Evidence: estimator
  states and cgo fixtures (echo-only high vs double-talk low coherence, reset/inactive reference, leak window,
  realignment invalidation, post-gap lag confirmation, `InvalidateEvidence` keeping alignment/filter); default
  off returns zero evidence and no buffers; `Process` with evidence allocation-free; bindings cover ctl
  round-trip, live `SetSuppression`, no-preprocessor no panic. Provisional startup estimator: pure-Go
  delay search before calibration (reported window/interval, exact first fresh frame at
  `(window+outputDelay)/frame - 1` with `MaxLagSamples=0`, next fresh candidate 100 ms later, lag
  within 32 samples, unstable then stable after 3 updates), off-grid delay sweep over offsets 0..15
  samples on speech-like and white-noise references (every offset detected with high coherence,
  correct refined lag within 1 sample, stable candidates), off-grid competing-peak exclusion,
  near-end speech lowering coherence, lag-jump stability reset, failed search (zero-energy clean
  window) reporting `Fresh=false` with zero candidate fields, inactive-reference and explicit
  invalidation clearing/refill at the exact frame, zero allocations; cgo fixtures: warm-up echo-only
  detected before the first calibration (exact first fresh frame, lag ~48 ms) while established
  evidence stays unsupported, warm-up double-talk lowers coherence, `InvalidateEvidence` and
  realignment invalidate then refill provisional without changing `Stats`, and Off-vs-On output and
  `Stats` bit-identical (`TestProvisional*` in `provisional_test.go`/`provisional_cgo_test.go`).

## AEC wiring and Shadow gate

- Capture request `{48000,1}` with AEC vs `{}` without; stage between capture and VAD; negotiated capture
  rate resampled to 48 kHz before `Process`; playback carries the reference ring with `PushRender` tapped;
  ring nil without AEC. `DisableMic` closes canceller/ring; re-enable creates a fresh canceller; `Stop`
  closes; conversation switch and `bargeIn` toggle keep the canceller; factory error falls back to bypass;
  `Process` error resets once, retries the same frame, then bypasses; partial 48 kHz `frameBuf` flushed on
  mid-frame bypass; ring persists and the reader is rebuilt per playback format generation (stale publish
  does not leak). Known coverage gap: the bypass test runs at a 48 kHz capture rate, so flushing the
  negotiated non-48 kHz capture resampler tail on mid-frame bypass is not exercised.
- Logs numeric/boolean/enum only; no transcript text, audio or secrets. Noise suppression: read error gives
  `{true, 15}` with a warning; live changes on the ~100 ms poll; read error keeps previous and logs once;
  bypassed/closed paths are no-ops.
- Shadow gate validation: unknown mode/threshold/release/floor/onset/hold rejected; `EchoGateEnforce` rejected
  matching both `ErrInvalidEchoGateConfig` and `ErrEchoGateEnforceDisabled` via `errors.Is` (neither sentinel
  wraps the other); `NewService` rejects it.
- Shadow gate state/stage: hysteresis/hold/onset, lag confirmation required, held or contradictory cadences
  never authorize, gaps reset; counters/extrema report every 100 processed frames and as a final partial
  window on close/bypass; default `EchoGateOff` passes through with no gate logs or evidence; `EchoGateShadow`
  never mutates audio (VAD frames keep cleaned samples, `gated=false`, `gated_frames=0`, gate/levels fields
  match); reference discontinuity or generation reset calls `InvalidateEvidence`; Shadow requests
  `EchoOptions.Evidence`, Off does not.
- Provisional diagnostics (`provisional_diagnostics_test.go`): one `voice: aec provisional` Debug
  line per fresh provisional update with `coherence`, `lag_ms`, `lag_stable`,
  `second_peak_coherence`, `second_peak_lag_ms`, `max_lag_ms`, `window_ms`, `interval_ms`,
  `clean_rms`; `echo_provisional_*` fields in `voice: aec levels`; `provisional_*` counters/extrema
  in `voice: aec gate` from fresh updates only (held values ignored); unsupported established
  evidence with a high fresh provisional candidate never engages or counts
  (`fresh_frames`/`would_gate_frames`/`gated_frames` 0, `engaged` false) and VAD frames stay
  unchanged; `EchoGateOff` emits no provisional line and zero/false provisional levels fields;
  discontinuity and inactive-provisional-reference observations are not aggregated.
- Bootstrap (`aec_e2e_test.go`, `cgo`): real SpeexDSP with synthetic speaker echo; echo-only yields 0 of 110
  VAD frames above 0.012 RMS (max 0.0002), no interruption or transcript; double-talk yields "stop" and sends
  the batch; preferences `{true, 15}`. Off-vs-Shadow (`aec_gate_e2e_test.go`, `cgo`): 20-frame interval
  sample-identical, identical transcripts/outcomes; Off emits no gate reports; Shadow reports `mode`,
  `evidence_window_ms=250`, `evidence_interval_ms=10`, `gated_frames=0` and non-empty
  supported/fresh/would-gate counters.

## Pipeline, devices and diagnostics

- Segmentation and phrase limit: segmenter validation (`NegThreshold > 0` and `< Threshold`,
  `MaxSegmentDuration >= FrameSize`), exit-frame tail; empty/whitespace transcript is no speech, not failure.
  TTS phrase limit (default 120 runes, 20..1000) resolves per reply, applies from the next reply, read error
  or non-positive falls back with a warning, static `WithSentenceSplitterConfig` skips preference reads.
  `SentenceSplitter`: sentence boundaries only (no comma/space/hard cut), crossing sentences kept whole,
  never emits empty/whitespace.
- Playback and streaming TTS: first phrase then `OpenPlayback`; stream and synthesizer close before
  `SpeakingFinished`; request default 48 kHz/2, negotiated `Info()` conversion and invalid-info rejection;
  first non-empty chunk with valid rate is written before EOF; chunks plus tail match `ToPlayback`;
  invalid/varying rates and receive errors fail playback; empty stream gives `voice: empty synthesis
  stream`; barge-in closes the clip stream without a playback error.
- Spool: codec round-trip for all 8 event types (including `conversation.created` move metadata);
  priority (`VoiceStateEvent`, committed move notifications `VoiceConversationCreatedEvent`, terminal
  reply events); memory/spill/overflow 256/768/1024; eviction memory, then spill, then oldest; nil
  spool memory-only evicts a queued non-priority event first (new non-priority dropped / new priority
  evicts oldest when all are priority); shutdown drain includes spill; panicking sink isolated;
  negotiated clip matches `audio.ToPlayback` while the request stays 48 kHz stereo. Live
  `reply.reasoning`/`reply.tool`/`reply.activity` bypass the spool (`LiveReplySink`) and never
  persist reasoning or tool payloads there (`activity_live_test.go`).
- Speech policy and live voice activity ([ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)):
  `speech_policy_test.go` covers first-round streaming, tool-boundary flush with the playback run
  staying open, later-round text not streamed, confirmed final through the splitter once,
  first-equals-final once, silent first round not substituted, action-only success (silent or
  after a spoken first round, including whitespace final), truly empty reply still failing, and
  phrase-limit/backpressure on final text; `speech_policy_flow_test.go` covers failed/cancelled
  replies speaking no final text, Decision `currentReply` containing only speech-eligible text,
  stop-playback/Lily-voice suppression and TTS failure; `activity_live_test.go` covers live
  reasoning/tool/activity on the out-of-band sink with stable IDs and no spool writes;
  `internal/bootstrap/speech_flow_e2e_test.go` runs the fake voice pipeline end to end through
  the conversation bridge to Wails events (including exchange move). Real-provider channel
  variance and multi-round provider behavior remain manual/unverified.
- Reply settlement: closing without draining releases the conversation; closing while reading yields the
  terminal then `io.EOF`; queued events are never evicted after close; cancellation is recorded before cancel
  and wins over buffered chunks/EOF; `voice/app` drains on `yield`/`retort`.
- Microphone and barge-in: `DisableMic` never cancels reply/playback; `EnableMic` for the same conversation
  is idempotent, another conversation switches target and resets VAD/segmenter; a newer enable superseding a
  slow open is `ErrEnableSuperseded` (`ErrStopped` wins while stopping). `SetMicIntent`: highest positive
  sequence wins, stale/out-of-order return `(false,nil)`, `<= 0` is `ErrInvalidMicSequence`, blank ID is
  `ErrInvalidConversationID`, unknown is `ErrDialogueNotFound`, unavailable backend rejects non-empty intent
  with `ErrUnavailable` while Off applies. `bargeIn=false` drops frames in `speaking`; `bargeIn=true` moves
  to `capturing`/`transcribing`; `Interrupted` needs an active turn/playback; arbiter failure/timeout/refusal
  yields; `yield`/`continue`/`retort` outcomes flush batches (retort adds the transient directive); config
  snapshot at barge-in start; pending queue bounded to 4; deferred failures. Exchange move
  (`exchange_move_test.go`): a surviving origin keeps its earlier messages while the turn/session
  target moves to the destination and the reply finishes there, a newer explicit navigation is
  preserved, a move during cancellation retargets the deferred send away from a deleted origin,
  playback TTS usage and arbiter context/decision usage follow the new owner, and the move event
  is handled while the turn is cancelled/draining. The event contract test pins the voice payload
  field set (move metadata minus the text-only `messages`).
- Devices, monitor and diagnostics: `ErrInvalidAudioDevice` (trim, 256-rune cap), `ErrDeviceUnavailable`/
  `ErrUnavailable`, playback fallback retries once for `ErrInvalidDevice`/`ErrDeviceUnavailable`, capture
  read error turns mic off (`microphone is unavailable: ...`), non-positive mic level interval rejected;
  monitor transitions, read error emits `{error}` and stops, levels bypass event buffer and spool;
  `segmentLevel` table; AEC/VAD/STT Debug logs numeric/boolean only; `SetMicIntent` errors wrap as
  `ui: set mic intent: %w`.

## Timing and deadlines

| Item | Contract |
|---|---|
| Arbiter outer timeout | default 3 s, overridable with `WithArbiterTimeout` |
| Shadow gate frame budget | stays within the 10 ms capture frame |
| Streaming TTS idle timeout | 60 s reset on progress; optional positive whole-stream timeout |
| Calibration stall | production: frame < 500 ms, ring < 48,000 samples; `-race`: 2 s hang guard only |

## Hardware measurement gates

The P3/P6 hardware gate status, required evidence and consequence of failure are owned by
[echo-cancellation.md → Verification and pending gates](../architecture/echo-cancellation.md#verification-and-pending-gates).
This section owns the measurement procedure and matrix referenced from there.

P6 manual hardware verification ([ADR-0013 acoustic echo cancellation](../decisions/0013-echo-cancellation.md)):
real microphone and speakers, speaker and headset runs, 100 % and lower playback volume, on the
combined progressive Sparse→Speex hybrid (Sparse-only trials do not verify it). P3/P6 remain pending
before hardware acceptance; `bargeIn` defaults on for fresh and legacy-missing settings and an
explicit saved `false` is honored (item 64); no automatic microphone opening; `EchoGateEnforce` stays
rejected. Hybrid echo evidence is unsupported/zero, so the [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md)
stays off in normal Lily (Shadow off); the ADR-0019 matrix below cannot be measured on the hybrid path
until valid mixed evidence is designed (open). Hardware mic mute is invisible; 0.1 % clock drift
degrades residual; 60/10 Speex tuning is hardware-specific (120/30 fallback). Noise suppression affects
Speex only, not Sparse until handoff, potentially indefinitely. Debug log `%APPDATA%\Lily\lily.log`,
numeric/boolean/enum only, no audio or transcript.

Historical P3/P6 gate measurement matrix (ADR-0019; not measurable on the current hybrid path
because evidence is unsupported/zero; valid mixed evidence remains open):

- Thresholds and windows are fixed from fresh supported observations only; startup, reset/realignment and
  post-gap/refill windows are recorded separately (`supported_frames`/`fresh_frames` = 0) and never count as
  low coherence.
- `CoherenceThreshold` sits above the highest supported double-talk coherence and below the lowest supported
  echo-only leak-window coherence with margins; `CoherenceReleaseThreshold` below onset; `SilenceFloorRMS`
  below the quietest near-end speech to pass; window, cadence, onset and hold come from the separation and
  reader-budget check.
- Report supported echo-only min vs double-talk max separation and any overlap; on overlap the pass side wins
  (raise the threshold or do not gate, accept a possible extra STT request, arbiter as safety net) and record
  the residual risk.
- `gated_frames` is 0 everywhere; supported/fresh frames non-zero only in supported windows;
  `would_gate_frames`/`gate_engaged` only on fresh supported observations and quiet for listening, user-only
  and headphone runs; ref-gap and lag-unconfirmed frames reported separately; coherence extrema from fresh
  usable observations only; no capture-reader frame drops.
- Provisional startup evidence (`voice: aec provisional`, `provisional_*` counters, `echo_provisional_*`
  levels fields) is recorded separately as observation-only candidate data: it is not gate coverage or
  threshold evidence and never feeds a gate decision. P1/P2 echo-only and double-talk measurement data
  exists only in local git-ignored scaffolding; P6 remains pending and no provisional value sets a
  threshold or authorizes Enforce.

## References

- [Testing](testing.md)
- [Real-provider integration suite](testing-integration.md)
- [ADR-0013 acoustic echo cancellation](../decisions/0013-echo-cancellation.md)
- [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md)
- [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md)
