# Libraries and dependencies

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

Checked via `proxy.golang.org` and GitHub on 2026-12-23. Principle: minimum dependencies; where the Go standard library is enough — we use the stdlib. Large binaries and native libraries are not committed to the repository (except the Silero VAD model, ~2.2 MB, with a pinned version/checksum). Frontend dependencies are not duplicated here — see [frontend.md](frontend.md).

## Selected dependencies (Go)

| Module | Version | Purpose | Status / note | Source |
|---|---|---|---|---|
| Go | `go.mod` pins `1.27.5`; minimum for Wails v3 — `1.26` | Language/toolchain | selected | <https://wails.io/blog/wails-v3-released/> |
| `github.com/wailsapp/wails/v3` | `v3.1.0` (2026-11-01) | Desktop (Wails v3) + headless server build (`-tags server`), bindings | selected | <https://wails.io/blog/wails-v3-1-released/>, <https://wails.io/guides/server-build/> |
| `github.com/knadh/koanf/v2` | `v2.4.1` (2026-10-18) | Configuration: JSON file + `.env` + env overrides | selected | <https://github.com/knadh/koanf> |
| `github.com/knadh/koanf/providers/file` | `v1.2.1` | Config file provider (JSON) | selected (koanf submodule) | proxy.golang.org |
| `github.com/knadh/koanf/providers/env/v2` | `v2.0.2` | Environment variable provider | selected (koanf submodule) | proxy.golang.org |
| `github.com/knadh/koanf/parsers/json` | `v1.0.1` | JSON parser | selected (koanf submodule) | proxy.golang.org |
| `github.com/knadh/koanf/parsers/dotenv` | `v1.1.3` | `.env` parser (for `SecretResolver`/config) | selected (koanf submodule) | proxy.golang.org |
| `github.com/jmoiron/sqlx` | `v1.4.0` | Wrapper over `database/sql` for repositories | selected | <https://github.com/jmoiron/sqlx> |
| `modernc.org/sqlite` | `v1.64.0` (2026-12-01) | Pure Go SQLite driver (no CGO) | selected | <https://gitlab.com/cznic/sqlite> |
| `github.com/pressly/goose/v3` | `v3.30.2` (2026-11-25) | SQLite migrations (embed, `goose.SetBaseFS`) | selected | <https://github.com/pressly/goose> |
| `github.com/disgoorg/disgo` | `v0.21.0` (2026-12-20) | Discord REST + gateway + voice; DAVE via golibdave | **planned** (Discord text+voice integration is not implemented; not in `go.mod`) | <https://github.com/disgoorg/disgo> |
| `github.com/disgoorg/godave/golibdave` | `v0.3.0` (2026-07-16) | CGO binding for `libdave` for DAVE E2EE in disgo voice; requires `libdave` (release.txt: v1.1.0 for v0.3.0) | **planned** (not in `go.mod`) | <https://github.com/disgoorg/godave> |
| `github.com/kazzmir/opus-go` | `v1.7.1` (2026-10-22) | Opus encode/decode in pure Go (transpiled libopus, no cgo, PCM 48 kHz) | **planned** (not in `go.mod`) | <https://github.com/kazzmir/opus-go> |
| `github.com/gorilla/websocket` | `v1.5.3` | WebSocket | **planned if needed**; not in `go.mod` and not transitive today (the actual indirect websocket dependency in `go.mod` is `github.com/coder/websocket v1.8.15`) | <https://github.com/gorilla/websocket> |
| `github.com/yalue/onnxruntime_go` | `v1.38.0` | Go wrapper for ONNX Runtime (cgo, dynamic loading of the shared library); Silero VAD | selected; integrated in `adapters/vad/sileroonnx` (per-session `AdvancedSession` + tensors), tests cover environment init/close idempotency, detector contract, concurrent sessions and serialized embedded-model cache materialization | <https://github.com/yalue/onnxruntime_go> |
| ONNX Runtime | `1.31.1` shared libraries (`onnxruntime.dll` on Windows; from `onnxruntime-win-x64-1.31.1.zip`) | C API compatible with `onnxruntime_go` v1.38.0; 1.32 is **not** compatible (`ORT_API_VERSION` 32) | selected; used by `adapters/vad/sileroonnx` (external binary, not committed; resolution: explicit path → `LILY_ONNXRUNTIME_PATH` → `onnxruntime.dll` next to the executable, no CWD search; provisioned to `third_party/onnxruntime/win-x64/onnxruntime.dll` by `wails3 task fetch:onnxruntime`; the Windows build task copies it to `bin/` and packaging ships it: NSIS/MSIX/cross-docker per [ADR-0005](../decisions/0005-cgo-audio-build.md)). In `windows-cgo` `LILY_ONNXRUNTIME_PATH` is set so the real VAD tests run; locally they skip when the library is not found via env/executable-directory probes | <https://github.com/microsoft/onnxruntime/releases> |
| Silero VAD | tag `v6.3` (2026-11-23), `silero_vad.onnx` (2,204,103 bytes, sha256 `f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31`, MIT) | VAD model; 16 kHz, 512-sample frame + 64 context; inputs `input [1,576]`, `state [2,1,128]`, `sr` int64 scalar; outputs `output [1,1]`, `stateN [2,1,128]` verified | selected; integrated in `adapters/vad/sileroonnx` (model resolution with checksum verification, embedded fallback to disk cache; model committed in `assets/models/silero_vad.onnx`); checksum checked by `assets_test.go` in both CI jobs, golden/speech VAD test in `windows-cgo` | <https://github.com/snakers4/silero-vad> |
| `github.com/gen2brain/malgo` | `v0.11.28` (2026-11-14) | Audio capture/playback (miniaudio binding, cgo; WASAPI on Windows); opened in shared mode, exclusive mode never requested | selected; integrated in `adapters/audio/malgo` (`AudioInput`/`AudioOutput`, negotiated `PlaybackStream.Info()`, bounded frame/sample queues sized by the negotiated format, backpressure, volume at read time); device-level behavior is manual smoke, CI uses fakes | <https://github.com/gen2brain/malgo> |
| `github.com/stretchr/testify` | `v1.12.1` (2026-08-17) | Assertions (`require`/`assert`), table-driven tests | selected | <https://github.com/stretchr/testify> |
| `github.com/testcontainers/testcontainers-go` | `v0.45.0` (2026-11-05) | Integration tests with Docker containers: external services only (future OpenCode/mocks); not needed for SQLite | **planned** (build tag `integration`); not in `go.mod` and no integration tests exist yet | <https://github.com/testcontainers/testcontainers-go> |
| `github.com/google/uuid` | `v1.6.0` | ID (UUIDv7) for domain value objects | selected | <https://github.com/google/uuid> |
| `github.com/golangci/golangci-lint` (CLI) | `v2.16.0` (2026-12-09) | Linter (config `.golangci.yml`) | selected (dev tool) | <https://github.com/golangci/golangci-lint> |

Frontend (TypeScript + React, Zustand, shadcn/ui, Tailwind, Vite, etc.) — a separate document: [frontend.md](frontend.md).

## stdlib instead of libraries

| Task | Solution | Why |
|---|---|---|
| HTTP client/server, OpenCode SSE parsing | `net/http` + `bufio`/`encoding/json` | OpenAI-compatible and OpenCode are plain HTTP/SSE; no SDK needed |
| Logging | `log/slog` | Structured logs in the stdlib |
| WAV encoding/decoding for STT and `omnivoice` | `encoding/binary` (a minimal RIFF/WAV writer/reader in `internal/audio`) | A small amount of code, no extra dependency |
| Resampling/audio slicing | our own package `internal/audio` (pure Go) | 48↔16 kHz and 16↔48 kHz rates for speech; no cgo libsamplerate dependency |
| Secrets | env + `.env` via koanf (`SecretResolver`); future: OS keyring — a separate adapter with the same interface | We are not pulling in a keyring library now; only `.env.example` in the repository |

## Platform and cgo consequences

The target OS now is **Windows** (desktop and server); Linux — later, when it matures; macOS is not a priority.

- **Wails v3.1.0**: CGO by default; `WAILS_PUREGO=1` (CGO-free) is an experimental backend for macOS/Linux and does not cover ONNX/audio, so it is not a foundation. Desktop on Windows requires a C compiler (MinGW) for cgo packages; Linux later — GTK4/WebKitGTK and libdl.
- **ONNX Runtime**: `onnxruntime_go` v1.38.0 requires cgo and loading a shared library (`onnxruntime.dll` on Windows, `libonnxruntime.so` / `libonnxruntime.dylib` on other OSes) from the path set by `ort.SetSharedLibraryPath`: explicit path → `LILY_ONNXRUNTIME_PATH` (the path to the DLL **file**) → `onnxruntime.dll` next to the executable; the working directory is never searched. `ort.InitializeEnvironment` is called once in the composition root. Version **1.31.1** matches the wrapper's API; **1.32 is not used** — its `ORT_API_VERSION` 32 is incompatible with `onnxruntime_go` v1.38.0. Binaries are not committed; provisioning on Windows: `wails3 task fetch:onnxruntime` (`scripts/fetch-onnxruntime.ps1`) downloads `onnxruntime-win-x64-1.31.1.zip` with pinned SHA-256, verifies it and extracts only `onnxruntime.dll` to `third_party/onnxruntime/win-x64/onnxruntime.dll` (gitignored). The Windows build task copies it next to the exe; packaging ships it: NSIS includes the DLL (deleted on uninstall), MSIX injects it via MakeAppx (`build/windows/msix/add-package-file.ps1`, Windows SDK) then signs when `CERT_PATH` is set, cross-docker copies it for windows/amd64; packaging requires `fetch:onnxruntime` first. The Silero model is committed at `assets/models/silero_vad.onnx` and embedded into the binary (`//go:embed`); the adapter resolves `LILY_VAD_MODEL_PATH` → repository file → materialized embedded copy on disk (cache materialization serialized), checking size and sha256.
- **malgo**: cgo, but no external libraries on Windows (WASAPI); on Linux it links `-ldl` (ALSA/PulseAudio). Devices are opened in shared mode (exclusive mode is never requested, so other applications can still use the microphone). In the server build without cgo, VAD/audio adapters are excluded by the `cgo` build tag and `VoiceStatus.available=false`.
- **Discord voice (planned)**: `disgo` is pure Go, but `golibdave` would require cgo and `libdave` (Windows: MinGW + `libdave_install.ps1` from godave; the `libdave` version is per `libdave/release.txt` of the installed godave, for v0.3.0 — v1.1.0). Opus — `kazzmir/opus-go` (pure Go, no cgo and no ffmpeg). `libdave` DLLs are not committed; when updating godave with a minor change, `libdave` may need to be reinstalled. None of these modules are in `go.mod` yet; add them deliberately when the integration starts.
- **SQLite**: `modernc.org/sqlite` is pure Go, CGO is not needed; `goose` migrations are embedded into the binary (`embed`). Schema and pragma details are in [persistence.md](../architecture/persistence.md).
- **Secrets**: env + `.env` (gitignored, `.env.example` in the repository); future: OS keyring.

## Checking versions before implementation

The versions above are pinned as of 2026-12-23 and checked against `proxy.golang.org` and GitHub Releases/README; the implemented dependencies are those present in `go.mod` (the VAD/audio/STT/TTS/arbiter integrations are implemented and covered by the unit/contract tests described in [testing.md](testing.md)). Planned modules — `disgo`, `godave/golibdave`, `opus-go`, `gorilla/websocket` (if needed) and `testcontainers-go` — are not in `go.mod`; add them deliberately when their feature starts. Before starting development and when updating dependencies, re-check: Wails v3 (patches/Go toolchain), `onnxruntime_go` ↔ ONNX Runtime (matching C API headers; stay on 1.31.1 for v1.38.0), Silero VAD (model tag/size/checksum and ONNX metadata — inputs/outputs verified), koanf submodules, sqlx/`modernc.org/sqlite`/goose; and for the planned work — disgo/godave (voice and DAVE, `libdave` version) and testcontainers-go. Facts that are not actually verified (external OpenCode auth) are listed in [product-decisions.md](../product-decisions.md). The cgo/per-session VAD/CI decision — [ADR-0005](../decisions/0005-cgo-audio-build.md); playback/spool — [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md).
