# ADR-0005: CGO Audio/VAD Boundary, Per-Session ONNX Runtime and Provisioning

Status: Accepted (2026-12-23)
Date: 2026-12-23

## Context

The MVP voice loop needs local speech capture/playback and local speech segmentation: Silero VAD via ONNX Runtime (`yalue/onnxruntime_go` v1.38.0, cgo) and audio I/O via `gen2brain/malgo` (miniaudio, cgo; WASAPI on Windows). The product stays usable without cgo: server/headless builds and tests on a clean Windows machine must keep working without native audio or ONNX Runtime. The target OS is Windows-first (Linux later, macOS not a priority).

Three questions need explicit answers:

- Where is the cgo boundary and how do non-cgo builds stay green?
- Is the VAD detector shared between voice sessions or private to each session?
- How are ONNX Runtime binaries and the model provisioned, verified and found at runtime — and how is this checked in CI?

The model contract is fixed ([ADR-0004](0004-audio-vad-onnx.md), [audio-pipeline.md](../architecture/audio-pipeline.md)): 16 kHz, 512-sample frames, state/context kept by the adapter; inputs `input [1,576]`, `state [2,1,128]`, `sr` int64 scalar 16000; outputs `output [1,1]`, `stateN [2,1,128]` (verified against the model metadata on 2026-12-23).

## Decision

**CGO boundary.** Only the adapters that need native code are built with cgo and guarded by the `cgo` build tag: `adapters/vad/sileroonnx`, `adapters/audio/malgo`, and the voice part of `adapters/integrations/discord` (godave/libdave). Ports, domain and `internal/audio`/`internal/voice/app` stay pure Go. The composition root registers cgo adapters in files isolated by the `cgo` tag; a build without cgo (server/headless or a default toolchain without a C compiler) omits them and still compiles and tests. In that mode the voice backend reports `available=false` in `VoiceStatus`, and `VoiceService.EnableMic` returns an error.

**Per-session VAD.** `voice/ports` declares `VoiceActivityDetectorFactory` (`New(ctx context.Context) (VoiceActivityDetector, error)`). Every `VoiceSession` receives a fresh detector with its own `ort.AdvancedSession` and its own `input`/`state`/`sr`/`output`/`stateN` tensors; the adapter still serializes `ProcessFrame` calls on one instance. There is no shared detector or global lock: sessions are independent, one session's `Reset`/`Close` cannot affect another. The only shared ONNX Runtime state is the process-wide environment: `ort.SetSharedLibraryPath` and `ort.InitializeEnvironment` run once in the composition root (`internal/bootstrap`), not in `init()`; `ort.DestroyEnvironment` runs on shutdown.

**Provisioning of binaries and model.**

- The ONNX Runtime shared library is **not** committed. On Windows use `onnxruntime-win-x64-1.31.1.zip` (ONNX Runtime 1.31.1). Version 1.32 is not used: its `ORT_API_VERSION` 32 is incompatible with `onnxruntime_go` v1.38.0, which targets the 1.31 API.
- Library path: `LILY_ONNXRUNTIME_PATH` is the path to the `onnxruntime.dll` **file**; default — `onnxruntime.dll` next to the binary (in the application directory). Set via `ort.SetSharedLibraryPath` in the composition root. Provisioning: `wails3 task fetch:onnxruntime` (`scripts/fetch-onnxruntime.ps1`) downloads `onnxruntime-win-x64-1.31.1.zip` with pinned SHA-256, verifies it and extracts only `onnxruntime.dll` to `third_party/onnxruntime/win-x64/onnxruntime.dll` (gitignored); copy it next to the binary or point `LILY_ONNXRUNTIME_PATH` at that file.
- Model: `assets/models/silero_vad.onnx` (Silero VAD v6.3, MIT) **is committed**: 2,204,103 bytes, sha256 `f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31`. Size and checksum are verified by a Go test and in CI. The model is also embedded into the binary (`//go:embed`); at runtime the adapter resolves a file path for ONNX Runtime: `LILY_VAD_MODEL_PATH` if set, otherwise `assets/models/silero_vad.onnx` if present, otherwise the embedded copy is written to a disk cache file (checksum verified before use).
- Model path override: `LILY_VAD_MODEL_PATH` (default `assets/models/silero_vad.onnx`).

**CI.** Applied in `.github/workflows/ci.yml`: two Windows jobs:

- `windows-nocgo` — the baseline contract (no C compiler/ORT needed): lint (`golangci-lint`), `go build ./...`, `go test ./...` without `-race`.
- `windows-cgo` — the cgo contract: MinGW-w64 GCC (the `windows-latest` / Windows Server 2025 image ships it at `C:\mingw64\bin`, UCRT; the job prefers it and falls back to MSYS2 `C:\msys64\ucrt64\bin` / `mingw64\bin`, failing loudly if no `gcc.exe` is found), ONNX Runtime zip `onnxruntime-win-x64-1.31.1.zip` downloaded/extracted with a cache keyed by version, `CGO_ENABLED=1`, `go test -race ./...`, `go build ./...`, `golangci-lint` with cgo enabled.

A Linux job with `go test -race` returns when the project moves to Linux.

**Capture stays open while the mic is enabled.** While the microphone is enabled (`EnableMic` → `DisableMic`) the capture stream stays open; frames are discarded outside `listening`/`capturing` (and in `speaking` when `bargeIn=false`, the half-duplex fallback), the VAD/segmenter are `Reset` when the session returns to `listening` and when toggling `bargeIn`. The device is not reopened per turn and is closed on `DisableMic`. The device is opened in shared mode (malgo/miniaudio WASAPI); exclusive mode is never requested, so other applications can keep using the microphone. Mic off only stops capture/transcription and never cancels the current reply/TTS/playback; barge-in capture rules are refined in [ADR-0007](0007-barge-in-arbiter.md).

## Alternatives considered

- **Shared VAD singleton with a mutex/lock** — rejected: serializes sessions, `Reset`/state from one session leaks into another, and a panic/stuck inference takes down every session. Per-session ORT sessions have a small memory cost, but they are independent and match one turn worker per session.
- **Eagerly initialized global detector in `init()`** — rejected: `init()` couples package import to the presence of `onnxruntime.dll` and makes tests/`-tags server` fragile; initialization belongs to the composition root.
- **Pure Go / purego loading of ONNX Runtime or an external VAD process** — rejected: `onnxruntime_go` needs cgo, Wails purego is experimental and does not cover ONNX/audio, and a separate process adds IPC and packaging complexity for a 32 ms frame loop.
- **Committing `onnxruntime.dll` to the repository** — rejected: binary artifacts, licensing and update noise; provisioning by release zip + `LILY_ONNXRUNTIME_PATH` keeps the repository source-only. The model is the one committed binary exception: 2.2 MB, MIT, pinned by checksum.
- **Downloading the model at build time instead of committing it** — rejected: builds must be reproducible and work offline; a committed file with a checked sha256 is simpler and auditable.
- **ONNX Runtime 1.32** — rejected: `ORT_API_VERSION` 32 is incompatible with `onnxruntime_go` v1.38.0; stay on 1.31.1.
- **Reopening the capture device on every `listening` phase** — rejected: device churn/latency and permission prompt issues; keeping the stream open with a dropped-frame gate is simpler. Exclusive WASAPI mode was rejected because it blocks other applications from using the microphone.
- **Single CI job with conditional cgo steps** — rejected: mixes "clean clone without compiler" and "full cgo with ONNX/race" contracts; two explicit jobs keep a fast no-cgo signal and a full cgo signal.

## Consequences

- Simpler: clean-clone/server builds stay pure Go and fast; the VAD detection state is isolated per session; the model provenance is verifiable offline; the no-cgo contract is tested by its own CI job.
- More complex: two CI jobs and an extra cgo toolchain path (MinGW-w64 — image toolchain with MSYS2 fallback — + ORT zip cache); ORT version and `onnxruntime_go` must be bumped together; the model checksum must be updated with any model change; one ORT session per voice session costs memory proportional to concurrent sessions; cgo-tagged adapters need build-tag discipline in bootstrap.
- Runtime: a missing/incompatible `onnxruntime.dll` fails VAD initialization (reported error, not a crash); a missing model checksum match fails startup of the adapter. In no-cgo/server mode voice capture is unavailable (`available=false`), which the UI reflects.
- Microphone capture remains open while the mic is enabled in shared mode, so other apps are not locked out; with `bargeIn=false` (default) capture frames are still discarded during `speaking` (half-duplex fallback), and mic off closes capture without cancelling the current reply/playback.

See [ADR-0004](0004-audio-vad-onnx.md), [ADR-0006](0006-app-tools.md), [ADR-0007](0007-barge-in-arbiter.md), [ports.md](../architecture/ports.md), [audio-pipeline.md](../architecture/audio-pipeline.md), [project-structure.md](../architecture/project-structure.md), [libraries.md](../standards/libraries.md), [testing.md](../standards/testing.md), [product-decisions.md](../product-decisions.md).
