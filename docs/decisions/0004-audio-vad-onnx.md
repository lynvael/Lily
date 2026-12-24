# ADR-0004: Local VAD — Silero VAD on ONNX Runtime

Status: Accepted (2026-12-23)
Date: 2026-12-23

## Context

We need local speech start/end segmentation, without network, with low latency and small size. The Silero VAD model is ~2 MB, there is a ready ONNX file and a reference input/output contract (16 kHz, frame 512 samples + context 64, state `[2,1,128]`). The project already has cgo dependencies (Wails desktop, audio). We need to isolate VAD from the domain and not pull in a heavy ML stack.

## Decision

Use Silero VAD (`silero_vad.onnx`, tag v6.3, MIT) via the adapter `adapters/vad/sileroonnx` on `github.com/yalue/onnxruntime_go` v1.38.0 and ONNX Runtime 1.31.1 shared libs. The `VoiceActivityDetector` port returns only speech probability per 512-sample frame; thresholds and segmentation — in `voice/app` (rules testable without ONNX). The model is stored in `assets/models/` with a fixed version/checksum; ONNX Runtime shared libraries are not committed. The adapter is built only with cgo; the library path and environment initialization — in the composition root, not in `init()`. Details — [audio-pipeline.md](../architecture/audio-pipeline.md); per-session detector factory, exact provisioning and CI — [ADR-0005](0005-cgo-audio-build.md).

Alternatives: WebRTC VAD (simpler/no ONNX, but weaker quality and requires cgo glue/another dependency); an external VAD process (extra complexity and IPC); an energy threshold (insufficient quality in noise). We do not take the separate Go wrapper `silero-vad-go` — a direct adapter gives control over the model version and contract.

## Consequences

- Simpler: one self-contained adapter, fast CPU inference (<1 ms per frame according to Silero data), segmentation is tested with tables without the model.
- More complex: platform ONNX Runtime libraries (Windows-first: `onnxruntime.dll`, MinGW; Linux later; macOS not a priority), cgo build, the need for version matching `onnxruntime_go` ↔ ONNX Runtime 1.31.1; a `!cgo` compilation (cross-platform compilation/unit tests only; not a supported build contract) would remain without local VAD, and the project build/CI contract is CGO-only (voice input from a local microphone is not in the MVP in headless; server/headless mode was later dropped from scope on 2026-12-24). The model's outputs (`output`/`stateN`) are verified against the ONNX file metadata ([ADR-0005](0005-cgo-audio-build.md)).
- Accuracy depends on threshold calibration; default values are taken from the Silero reference and moved to the segmenter config.

See [ports.md](../architecture/ports.md), [libraries.md](../standards/libraries.md), [testing.md](../standards/testing.md), [product-decisions.md](../product-decisions.md).
