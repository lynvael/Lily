# ADR-0013: Acoustic Echo Cancellation with Vendored SpeexDSP

Status: Accepted (2026-12-24); barge-in default flip (`bargeIn=true`) remains gated on a manual hardware smoke pass (P6) and the project build/CI contract is CGO-only (ADR-0005 amendment)
Date: 2026-12-24
Deciders: owner
Amends [ADR-0007](0007-barge-in-arbiter.md) — barge-in is no longer headphones-first: echo cancellation is part of the voice pipeline

## Context

[ADR-0007](0007-barge-in-arbiter.md) made barge-in headphones-first because Lily's own voice through speakers would be captured and trigger VAD; the `bargeIn` setting (default `false`) was the half-duplex fallback, and AEC was deferred. That leaves speaker users with either no barge-in or self-interruption.

The owner asked for speaker-safe barge-in. A spike on real hardware (HyperX Cloud Stinger 3 on 3.5 mm Realtek, 48 kHz mono capture, 48 kHz stereo playback) compared candidates with a speaker echo path:

- **Echo-only** (run3, Lily's voice only): reference level −54.4 dBFS → residual −79.9 dBFS, **ERLE 25.5 dB** with SpeexDSP + preprocessor; an in-process AEC3 Go port baseline reached 19.7 dB, linear-only Speex 9.5 dB.
- **STT**: no transcript from the echo alone (en and ru).
- **Double-talk**: a phrase spoken over playback survived at **−1.0 dB** and was transcribed.
- **Gaps**: median ERLE 28.5 dB, minimum 21.4 dB.
- **Convergence**: ≥18 dB within 0.5 s of far-end activity.
- **Cost**: ~95× realtime on the target machine.
- **Alignment**: measured lag 47.9 ms (run3) / 45.7 ms (run1).
- **Tuning**: upstream SpeexDSP defaults (filter 250 ms, guard 24 ms / no alignment) leaked the first ~1.3 s of echo; a **60 ms filter + 10 ms guard** with NCC alignment was required.
- **Robustness**: held with ±6 dB echo gain, +20 ms extra delay, tanh distortion, 0.01% clock drift; it degrades at 0.1% drift (noise in the residual) and when echo arrives earlier than the guard. A 120/30 profile covers ±20 ms early echo at 22.8 dB.
- **Calibration cost**: NCC runs synchronously on the capture-reader goroutine (~30 ms non-race), absorbed by the 500 ms reference ring and the capture queue.

The spike code was in the git-ignored `local/aec-spike/` and is not committed.

## Decision

**Vendored upstream SpeexDSP 1.2.1, compiled statically via cgo.** `third_party/speexdsp/` is a committed Go package with the upstream Xiph sources needed for the 48 kHz mono MDF canceller and preprocessor: `mdf.c`, `preprocess.c`, `fftwrap.c`, `kiss_fft.c`, `kiss_fftr.c`, `filterbank.c`, public headers under `include/speex/`, internal headers under `include/speexdsp/`, `COPYING` (BSD-3-Clause), a provenance `README.md` and the cgo binding. Tarball SHA-256 `8c777343e4a6399569c72abc38a95b24db56882c83dbdb6c6424a5f4aeb54d3d`. No Go module dependency, no prebuilt `.a`/DLL, no build script: `go build ./...` compiles the `.c` files through cgo when `CGO_ENABLED=1`; `//go:build !cgo` provides a validating stub that fails with `ErrUnavailable`. Compile defines: `-DFLOATING_POINT -DUSE_KISS_FFT -DEXPORT= -O2`.

**Adapter and tuning.** `adapters/aec/speexdsp` (pure Go) implements `voice/ports.EchoCanceller` over the binding: 480-sample 48 kHz mono frames processed in place; defaults `WithFilterMs(60)`, `WithGuardMs(10)`, `WithPreprocess(true)`, `WithDenoise(true)`, residual echo suppression 40 dB inactive / 15 dB double-talk; `WithFilterMs`/`WithGuardMs`/`WithPreprocess`/`WithDenoise`/`WithEchoSuppress` override. The binding converts float32 ↔ int16 per frame and attaches the preprocessor with `SPEEX_PREPROCESS_SET_ECHO_STATE`; AGC is off. `Reset` clears the adaptive filter and replaces the preprocessor, keeping the current alignment as the starting point. Without cgo `New` returns `ErrUnavailable` while alignment logic stays testable.

**Alignment.** `align.go` delays the reference by `shift = lag − guard` so the echo sits inside the filter span. `Lag` starts from `EchoOptions.LatencyHint` (0 = filter spans the echo directly; malgo exposes no device latency yet, so it is always 0 today). Calibration correlates mic against the raw reference over the most recent 1 s window after ≥1 s of far-end-active frames (frame RMS above −80 dBFS) and ≥1.3 s of history; it accepts correlation ≥0.2 and searches lags 0..300 ms. The initial calibration obeys a 10 ms deadband: a shift within 10 ms of the hint is kept (the echo remains within the filter/guard margins) and `Calibrated` is set. Failed attempts retry after 1 s until the first successful calibration; once `Calibrated` is set, re-checks (including low-correlation ones) run every 10 s of active far-end. A measured shift that moves ≥10 ms is applied, increments `Realignments`, and resets the adaptive filter and preprocessor. Calibration therefore starts after ~1.0–1.4 s of far-end activity (needs ≥1 s active far-end and 1.3 s of capture history; measured ~1.29 s in `TestCalibrationStall`).

**Reference tap and ring.** The playback callback pushes the samples actually sent to the device (post-volume, post-zero-pad, interleaved in the negotiated `PlaybackInfo` format) to `PlaybackRequest.Reference` (`ports.RenderReference`). `internal/audio.ReferenceRing` is a lock-free SPSC ring (per-sample atomics, drop-oldest, allocation-free `PushRender`, 500 ms default window sized from the requested playback format); `ReferenceReader` downmixes and resamples to 48 kHz mono from the negotiated `PlaybackInfo`, returning silence on underrun. The malgo adapter calls `PushRender(dst)` after `queue.read(dst)`.

**Pipeline.** `voice/app.Dependencies.Echo` is an optional `EchoCancellerFactory` (nil bypasses AEC; bootstrap `voice_cgo.go` passes `speexdsp.NewFactory()`). With AEC active capture requests 48 kHz mono (`ports.EchoSampleRate = 48000`, `EchoFrameSize = 480`; the actual rate is read from `CaptureStream.Info()`); the capture path is downmix → resample to 48 kHz → 480-sample frames → `ReferenceReader.Read` → `EchoCanceller.Process` → 48 kHz→16 kHz → 512-sample framer → unchanged gate/VAD/segmenter. Without AEC the bypass path is identical to before. AEC runs whenever the mic is enabled, independent of `bargeIn` and session state; frame gating is unchanged (`speaking` frames are processed only with `bargeIn=true`). The reference ring is created per mic session in `completeEnable` and published via atomics; `openPlaybackStream` attaches it (nil when bypassed/inactive); the worker rebuilds its `ReferenceReader` when a playback stream publishes a new negotiated `stream.Info()` generation (the ring is not cleared; the reader drains continuously). Conversation switches and `bargeIn` toggles do not reset AEC. `DisableMic`/`Stop` close the canceller and ring.

**Failure handling.** A `Process` error leaves the frame unreliable: the frame is restored, `Reset` is attempted once per failing-frame episode (cleared after any successful frame) and the same frame is retried; a persistent error closes the canceller, releases the ring and switches to the bypass path (flushing the partial 48 kHz frame and resampler tail so no audio is lost). A factory error logs a warning once and uses the bypass path. Stats log `voice: aec alignment` on calibration changes and `voice: aec stopped` at close, with numeric fields only (`lag`, `shift`, `correlation`, `calibrated`, `realignments`, `ring_dropped`, `ring_underrun`); `voice: aec disabled after process failure` logs the same numeric fields plus `error` when a persistent `Process` error triggers bypass.

**Always on, no user setting.** There is no DSP setting in the UI or settings. `bargeIn` stays the user toggle, relabelled "Voice barge-in (hands-free)" with a hint explaining speakers or headphones, that turning it off restores half-duplex, and that a headset's hardware mute switch is invisible to Lily. Its default stays `false` until the hardware smoke gate passes.

## Known limitations

1. A playback stream opened while the mic was off keeps its original nil or previous reference if the mic is enabled mid-reply (`DisableMic` → `EnableMic` during `speaking`): AEC gets no reference for the rest of that reply, until the next playback stream opens.
2. The ring capacity is sized from the requested playback format; if the device negotiates a larger rate or channel count the effective reference window shrinks proportionally (bounded and correct, because the reader converts from `Info()`).
3. Calibration NCC runs synchronously on the capture-reader goroutine (~30 ms non-race), absorbed by the ring and capture queue.
4. 0.1% clock drift degrades the residual; the 60/10 tuning is hardware-specific, with the 120/30 tolerance profile as a fallback option.
5. A hardware mic mute is invisible to the application: while muted there is no echo and no near-end speech.
6. SpeexDSP 1.2.1 exposes only `spx_int16_t` entry points, so precision is int16 at very low levels.
7. `LatencyHint` is always 0 today (malgo exposes no device latency); NCC calibrates after ~1.0–1.4 s of far-end activity (needs ≥1 s active far-end and 1.3 s of capture history; measured ~1.29 s in `TestCalibrationStall`).

## Alternatives considered

| Alternative | Verdict |
|---|---|
| AEC3 Go port as the production engine | Rejected: owner direction after the spike; lower ERLE (19.7 dB vs 25.5 dB on the same hardware) and a large port to maintain |
| Own DSP implementation | Rejected: a two-path adaptive filter with residual echo suppression and double-talk handling is a large, risky surface for the MVP |
| WebRTC Audio Processing C++ via cgo | Rejected: a much larger vendored C++ dependency and toolchain for no measured gain over SpeexDSP on this path |
| SpeexDSP linear canceller only (no preprocessor) | Rejected: 9.5 dB hardware / 16.9 dB fixture ERLE vs 25.5 / 37.5–38.1 dB; residual echo above the VAD threshold |
| SpeexDSP as an external DLL/prebuilt library or Go module | Rejected: needs packaging like ONNX Runtime and a build step; static cgo compilation of six C files keeps the build simple |
| Defer AEC (stay headphones-first) | Rejected: owner asked for speaker-safe hands-free barge-in; ADR-0007 is amended |
| User-facing DSP setting | Rejected: AEC is always on with the microphone; `bargeIn` stays the single user control |

## Consequences

- Simpler for users: barge-in is hands-free with speakers or headphones; no DSP configuration; `bargeIn=false` still gives the old half-duplex behavior.
- More complex: committed vendored C sources and a cgo binding (`third_party/speexdsp`), an alignment stage (NCC calibration, deadband, realignment), a lock-free reference ring and reader, a 48 kHz capture path with AEC active, per-session lifecycle and bypass handling in `voice/app`, a reference tap in malgo.
- Risks: hardware-specific tuning (clock drift, early echo before calibration, device latency unknown); int16 precision at very low levels; the first ~1.0–1.4 s of a reply before calibration (needs ≥1 s active far-end and 1.3 s of capture history; measured ~1.29 s in `TestCalibrationStall`) are covered only by the filter/guard margin; a mic enabled mid-reply loses the reference for that reply; `!cgo` compilations cannot cancel echo (voice is unavailable there anyway; they are not a supported build contract); vendored C code needs occasional review for upstream security fixes (none known for 1.2.1).
- Tests: adapter synthetic fixtures (deterministic speech-like signal with tanh echo, 48 ms lag, 0.25 gain): echo-only ERLE 37.5–38.1 dB with preprocessor vs 16.9 dB linear only; double-talk near-end loss −1.7 dB and recovery to ≥15 dB; gain step recovery; early-echo 60/10 0.8 dB vs 120/30 17.9 dB before calibration; calibrated 35.5–39.3 dB across cases (config sanity 35.5–37.8 dB across 48/150 ms lags and both configs; tolerance 38.4/39.3 dB); `TestCalibrationStall` (calibrated within the 3 s signal): production builds (`//go:build cgo && !race`, `stall_budget_norace_test.go`) assert calibration frame max < 500 ms and linearized stereo ring occupancy < 48,000 samples (measured max ~30 ms); under `-race` (`//go:build cgo && race`, `stall_budget_race_test.go`) only a generous 2 s hang guard (`calibrationStallCeiling`) and calibration are asserted, not the 48,000-sample ring bound (`enforceRingAbsorption=false`); alignment unit tests (NCC, deadband, retry, reset; aligner calibration reuses `estimateScratch` and is allocation-free, `TestAlignerCalibrationNoAllocs`); pure-Go ring/reader tests (allocation-free `PushRender`, drop-oldest, alignment, resampling, underrun silence, concurrent producer/consumer); `voice/app` fakes (`aec_fakes_test.go`, `aec_test.go`: capture format, AEC before VAD, negotiated capture rate, reference tap, ring persists and reader rebuilds across playback streams, lifecycle, bypass/reset semantics, stats logs); bootstrap end-to-end with the real adapter (`internal/bootstrap/aec_e2e_test.go`, `//go:build cgo`): echo-only produces 0 of 110 VAD frames above 0.012 RMS with max frame RMS 0.0002 and no interruption, double-talk yields "stop". CI enforces the CGO-only contract (`CGO_ENABLED=1`); the `!cgo` stubs and their unit tests remain for cross-platform compilation only (`CGO_ENABLED=0` is not a supported build contract).

## Phases

| Phase | Scope | Status |
|---|---|---|
| P1 | Vendored SpeexDSP 1.2.1 and cgo binding (`third_party/speexdsp`) | Implemented |
| P2 | Adapter, alignment/NCC calibration, tests (`adapters/aec/speexdsp`) | Implemented |
| P3 | Echo port, reference ring/reader, malgo tap | Implemented |
| P4 | `voice/app` wiring, lifecycle, bypass/reset, logging, bootstrap factory | Implemented |
| P5 | Settings/UI copy update and docs sync | Implemented |
| P6 | Manual hardware smoke (real mic/speakers, speaker and headset) before flipping `bargeIn` default | Pending — owner gate |

See [ADR-0007](0007-barge-in-arbiter.md), [ADR-0005](0005-cgo-audio-build.md), [audio-pipeline.md](../architecture/audio-pipeline.md), [ports.md](../architecture/ports.md), [project-structure.md](../architecture/project-structure.md), [libraries.md](../standards/libraries.md), [testing.md](../standards/testing.md), [product-decisions.md](../product-decisions.md), [frontend.md](../standards/frontend.md), [ui-ux.md](../design/ui-ux.md).
