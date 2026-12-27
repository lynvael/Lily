# Libraries and dependencies

Status: Current
Scope: dependency policy, significant choices, native/platform obligations, planned dependencies and
frontend policy. Versions: `go.mod` and frontend manifests; rationale: linked ADRs.

## Dependency policy

- **Minimum dependencies; stdlib first.** Where the Go standard library is enough, use it; see
  [Stdlib instead of a library](#stdlib-instead-of-a-library).
- **Add deliberately.** New modules, vendored C sources and native binaries are recorded here and,
  with trade-offs, in an ADR ([AGENTS.md](../../AGENTS.md) rule 5); planned modules wait for their
  feature.
- **Owner approval.** Frontend packages are owner-approved before adoption.
- **Selection criteria.** Prefer pure Go over cgo; keep native code behind a port with a pure-Go
  adapter; reuse the existing stack (Wails v3, koanf, sqlx/goose, shadcn/ui, Radix, Tailwind);
  prefer static compilation; check license and offline behavior.
- **No committed binaries.** Except the Silero VAD model (~2.2 MB, MIT, size/checksum verified)
  and vendored SpeexDSP 1.2.1 C sources (BSD-3-Clause, static cgo).

## Significant choices (Go)

| Choice | Role and boundary | Record |
|---|---|---|
| Wails v3 (`wailsapp/wails/v3`) | desktop shell and bindings; Go 1.26+ floor; CGO; no server/headless | [ADR-0001 Wails v3](../decisions/0001-wails-v3.md) |
| koanf v2, sqlx, `modernc.org/sqlite`, goose v3 | JSON/`.env`/env config (read-only); sqlx repositories over `database/sql`; pure-Go SQLite; embedded migrations | [product-decisions.md](../product-decisions.md) item 4, [persistence.md](../architecture/persistence.md) |
| `yalue/onnxruntime_go` + ONNX Runtime | Silero VAD via cgo and a loaded shared library | [ADR-0004 Silero VAD](../decisions/0004-audio-vad-onnx.md), [ADR-0005 CGO audio build](../decisions/0005-cgo-audio-build.md) |
| `gen2brain/malgo` | capture, playback, device listing (miniaudio, cgo, WASAPI); shared mode only | [ADR-0008 voice playback](../decisions/0008-voice-playback-and-event-spool.md), [ADR-0015 audio devices](../decisions/0015-audio-devices-and-mic-monitor.md) |
| `stretchr/testify`, `google/uuid`, `golang.org/x/sys`, golangci-lint | asserts; UUIDv7 IDs; keyring via Windows API (no `go-keyring`); dev linter | [testing.md](testing.md), [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md) |

## Stdlib instead of a library

| Task | Solution | Why |
|---|---|---|
| HTTP/SSE (OpenAI-compatible, OpenCode) | `net/http`, `bufio`, `encoding/json` | plain HTTP/SSE; no SDK |
| Logging | `log/slog` (`TextHandler` stderr, `JSONHandler` file, one shared `slog.LevelVar`) | own rotating sink, `Reader` and AST guard; no logging library ([ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md)) |
| `config.json` `logLevel` write | `encoding/json` raw map + shared atomic temp-file/rename | other keys preserved; koanf stays read-only |
| WAV, resampling, audio slicing | `encoding/binary` + pure-Go `internal/audio` | STT and `omnivoice`; minimal RIFF/WAV; 48↔16 kHz; no `libsamplerate` |
| Secrets | `platform/secrets.Store` (`process env > OS keyring > .env`), derived names `LILY_<TYPE>_<ID>` | no keyring library; old generic names not migrated ([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)) |
| Frontend unit tests | `node:test` + `node:assert/strict` (`npm test`) | no framework; pure modules only ([testing.md](testing.md)) |

### Deliberately no new dependency

LLM context budget ([ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)); audio
devices/mic monitor (`malgo` device listing); tabbed settings layout (existing `radix-ui` for
`tabs`/`collapsible`); Journal/logging (no npm or Go modules; product decision 33); reply-rendering
Go side (`encoding/json`).

## Native and platform obligations

Target OS: Windows (desktop only); Linux later; macOS not a priority. Build/CI contract is CGO-only
(`CGO_ENABLED=1`, MinGW-w64 GCC on Windows); `!cgo` stubs are for compilation and unit tests only,
not a supported build contract (cgo adapters excluded, `VoiceStatus.available=false`). Build
specifics: [runtime.md](../architecture/runtime.md).

### Wails and cgo

Wails v3 is cgo by default; `WAILS_PUREGO=1` is experimental (macOS/Linux, no ONNX or audio). Linux
later needs GTK4/WebKitGTK; `malgo` links `-ldl` (ALSA/PulseAudio) there.

### ONNX Runtime and Silero VAD

- `onnxruntime_go` v1.38.0 needs cgo and a shared library (`onnxruntime.dll`; `.so`/`.dylib`
  elsewhere), resolved by `ort.SetSharedLibraryPath`: explicit path → `LILY_ONNXRUNTIME_PATH` (the
  DLL file) → `onnxruntime.dll` next to the executable; the working directory is never searched.
  `ort.InitializeEnvironment` runs once in the composition root (not `init()`).
- ONNX Runtime **1.31.1** matches the wrapper's C API; **1.32 is not used** (`ORT_API_VERSION` 32
  is incompatible with v1.38.0); bump both together.
- Not committed: `wails3 task fetch:onnxruntime` (`scripts/fetch-onnxruntime.ps1`) verifies the
  pinned SHA-256 and extracts `onnxruntime.dll` into gitignored
  `third_party/onnxruntime/win-x64/`; the build copies it to `bin/`; packaging requires the fetch
  first — [ADR-0005 CGO audio build](../decisions/0005-cgo-audio-build.md).
- Silero VAD model: committed exception `assets/models/silero_vad.onnx` (v6.3, 2,204,103 bytes,
  MIT; checksum in ADR-0005), embedded (`//go:embed`). Resolution: override/`LILY_VAD_MODEL_PATH`
  → `assets/models/silero_vad.onnx` (walk up ≤ 8 levels) → embedded copy materialized to a per-user
  cache with size/sha256 check. Model contract: [ADR-0004 Silero VAD](../decisions/0004-audio-vad-onnx.md).

### Vendored C: SpeexDSP

`third_party/speexdsp/` is the one committed C dependency: unmodified SpeexDSP 1.2.1 (Xiph,
BSD-3-Clause; tarball `speexdsp-1.2.1.tar.gz` SHA-256
`8c777343e4a6399569c72abc38a95b24db56882c83dbdb6c6424a5f4aeb54d3d`) as a Go package — six `.c`
files, headers, `COPYING`, provenance `README.md`, cgo binding `speexdsp.go` (`//go:build cgo`)
and `!cgo` stub `nocgo.go` (returns `ErrUnavailable`). Static cgo only: no Go module, no DLL, no
prebuilt `.a`, no build script; the adapter `adapters/aec/speexdsp` is pure Go. Evidence:
[ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md).

Vendored C policy: vendor only needed files (not the resampler, jitter buffer, tests or autotools);
keep unmodified sources, license and a provenance `README.md` (version, URL, tarball SHA-256, file
list, compile defines) in a `third_party/<name>/` Go package with a clear binding — no build
script, prebuilt binaries or module pseudo-dependency; keep the adapter pure Go. Unbuildable native
binaries stay gitignored and are provisioned separately
([project-structure.md](../architecture/project-structure.md)).

### SQLite, secrets and Discord voice (planned)

- SQLite: `modernc.org/sqlite` is pure Go; goose migrations are embedded.
- Keyring: `golang.org/x/sys/windows` direct (`advapi32` Credential Manager), imported only on
  Windows; precedence `process env > keyring > .env`; `adapters/secrets/keyring`; only
  `.env.example` is committed ([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)).
- Discord voice (planned): `disgo` is pure Go; `golibdave` needs cgo and `libdave` (Windows:
  MinGW + `libdave_install.ps1` from godave; version per `libdave/release.txt`, v1.1.0 for
  v0.3.0); `kazzmir/opus-go` is pure Go (no cgo, no ffmpeg). `libdave` DLLs are not committed; a
  godave minor update may need a `libdave` reinstall — [discord.md](../integrations/discord.md).

## Frontend dependencies

Frontend stack and build: [frontend.md](frontend.md); installed versions: manifests. Owner-approved
additions:

| Package or component | License | Purpose and boundary |
|---|---|---|
| `recharts` | MIT | chart primitives for the statistics panel; React 19 peer, `react-is@19` resolves; lazy `StatsPanel` chunk only (`ChatScreen.tsx`), `--chart-1..6` tokens |
| shadcn Charts `chart.tsx` (copied, not an npm package) | MIT | chart wrappers over Recharts (registry new-york style), copied to `frontend/src/components/ui/chart.tsx`, owned in repo; no other chart wrapper |
| `react-markdown`, `remark-gfm`, `rehype-highlight` | MIT | assistant reply Markdown (`MarkdownMessage.tsx`): raw HTML skipped, `isSafeHref` link allowlist, GFM tables/task lists/strikethrough, fenced-code highlighting (`detect: false`, `--hljs-*` tokens, light ≥ 4.5:1 and dark); main bundle |
| `@fontsource-variable/onest` | SIL OFL-1.1 (package and font) | self-hosted Onest variable font (wght 100–900, woff2) in `styles/globals.css`; main and Journal windows; license in `frontend/LICENSE-fonts.md` |

### Frontend chart dependency

Recharts via shadcn Charts is the shadcn Charts standard (copied shadcn/ui), renders SVG, takes
CSS-variable colors (`var(--chart-N)`) for light/dark tokens, provides tooltip/legend primitives
and an `accessibilityLayer` (disabled for `role="img"` plus `aria-label` and semantic rows), and
stays out of the main bundle.
[ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
[product-decisions.md](../product-decisions.md) item 32.

### Frontend addition rules

- Markdown needs GFM and highlighting with React 19; raw HTML skipped, links allowlisted
  (`isSafeHref`/`openExternal`); rejected alternatives:
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md).
- Font: self-hosted, Cyrillic-first, no network fetch, no binary in the repo root; `--font-sans`
  starts with "Onest Variable", monospace is a system stack.
- Motion: CSS-only `@theme` tokens/keyframes and a global `prefers-reduced-motion` rule; no
  animation library (`motion`/framer-motion rejected, [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md)).
- Journal window (second Vite entry `journal.html`) adds no npm packages: reuses React, Tailwind,
  shadcn primitives, `lucide-react`, `@wailsio/runtime` (`Window`, `Clipboard`) and own pure TS
  modules (no virtual-list, parser or file-watcher dependency); reply-rendering additions share the
  common build ([ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md)).

## Planned dependencies (not added yet)

None are in `go.mod`; add each deliberately when its feature starts. Versions:
[product-decisions.md](../product-decisions.md) item 5 and integration documents.

| Planned dependency | Purpose and constraint |
|---|---|
| `github.com/disgoorg/disgo` | Discord REST + gateway + voice; DAVE via golibdave; not implemented |
| `github.com/disgoorg/godave/golibdave` | cgo binding for `libdave` (DAVE E2EE); requires `libdave` (v1.1.0 for v0.3.0 per `release.txt`) |
| `github.com/kazzmir/opus-go` | Opus encode/decode in pure Go (transpiled libopus, no cgo, PCM 48 kHz) |
| `github.com/gorilla/websocket` | if needed; not transitive today (indirect module is `github.com/coder/websocket`) |
| `github.com/testcontainers/testcontainers-go` | external-service containers only (future OpenCode/mocks), not SQLite; tag `integration`; [ADR-0021 real-provider integration testing](../decisions/0021-real-provider-integration-tests.md) needs none |

## Version pinning and upgrade checks

- `go.mod` and the frontend manifests pin active versions; check `proxy.golang.org` and GitHub
  releases before changing them.
- Re-verify on bumps: Wails v3 ↔ Go toolchain; `onnxruntime_go` v1.38.0 ↔ ONNX Runtime 1.31.1;
  Silero VAD tag/size/checksum/ONNX metadata; koanf submodules; sqlx, `modernc.org/sqlite`,
  goose; planned disgo/godave (`libdave`) and testcontainers-go.
- Implemented integrations are covered by [testing.md](testing.md); unverified facts (OpenCode
  auth) are in [product-decisions.md](../product-decisions.md).

## References

- [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md); companion
  documents are linked inline.
