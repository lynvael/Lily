# Libraries and dependencies

Status: Current
Scope: dependency policy, significant choices, native and platform obligations, planned
dependencies and frontend policy. Exact versions live in `go.mod` and frontend manifests;
rationale lives in the linked ADRs.

## Dependency policy

- **Minimum dependencies; standard library first.** Where the Go standard library is enough,
  use it; see [Stdlib instead of a library](#stdlib-instead-of-a-library).
- **Add deliberately.** New modules, vendored C sources and native binaries are recorded here
  and, with trade-offs, in an ADR ([AGENTS.md](../../../AGENTS.md) rule 5); planned modules wait
  for their feature.
- **Owner approval.** Frontend packages are owner-approved before adoption.
- **Selection criteria.** Prefer pure Go over cgo; keep native code behind a port with a pure-Go
  adapter; reuse the existing stack (Wails v3, koanf, sqlx/goose, shadcn/ui, Radix, Tailwind);
  prefer static compilation; check license and offline behavior.
- **No committed binaries**, except the Silero VAD model (about 2.2 MB, MIT, size and checksum
  verified) and vendored SpeexDSP C sources (BSD-3-Clause, static cgo).

## Significant choices (Go)

| Choice | Role and boundary | Record |
|---|---|---|
| Wails v3 | Desktop shell and bindings; CGO; no server or headless mode | [ADR-0001 Wails v3](../decisions/0001-wails-v3.md) |
| koanf, sqlx, pure-Go SQLite, goose | Read-only JSON, `.env` and environment configuration; repositories over `database/sql`; embedded migrations | [product-decisions.md](../product-decisions.md) item 4, [persistence.md](../architecture/persistence.md) |
| ONNX Runtime bindings + ONNX Runtime | Silero VAD through cgo and a loaded shared library | [ADR-0004 Silero VAD](../decisions/0004-audio-vad-onnx.md), [ADR-0005 CGO audio build](../decisions/0005-cgo-audio-build.md) |
| malgo | Capture, playback and device listing (miniaudio, cgo, WASAPI); shared mode only | [ADR-0008 voice playback](../decisions/0008-voice-playback-and-event-spool.md), [ADR-0015 audio devices](../decisions/0015-audio-devices-and-mic-monitor.md) |
| testify, UUID generator, Windows system bindings, golangci-lint | Assertions; UUIDv7 ids; keyring through the Windows API (no keyring library); development linter | [testing.md](testing.md), [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md) |
| `modelcontextprotocol/go-sdk` | MCP client protocol and stdio/Streamable HTTP transports; production import only in the `internal/mcp` supporting runtime; its transitive OAuth support is unused and no OAuth flow is implemented | [ADR-0029 MCP tools and system instructions](../decisions/0029-mcp-tools-and-system-instructions.md), [ADR-0030 MCP supporting runtime](../decisions/0030-mcp-supporting-runtime.md) |

## Stdlib instead of a library

| Task | Solution | Why |
|---|---|---|
| HTTP and server-sent events | `net/http`, `bufio`, `encoding/json` | Plain HTTP and event streams; no SDK |
| Logging | `log/slog` with text stderr and JSON file handlers sharing one level | Own rotating sink, reader and reserved-key guard; no logging library ([ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md)) |
| Rewriting the log level in configuration | JSON raw map plus shared atomic file replace | Other keys preserved; the config loader stays read-only |
| WAV, resampling, audio slicing | Binary encoding plus pure-Go audio utilities | Minimal RIFF/WAV, 48↔16 kHz; no resampling library |
| Secrets | Process environment, OS keyring and `.env` chain with derived names per type and id | No keyring library; old generic names are not migrated ([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)) |
| Frontend unit tests | Built-in Node test runner and assert | No framework; pure modules only ([testing.md](testing.md)) |

Deliberately no new dependency for: LLM context budgeting
([ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)); audio device listing and
microphone monitor (existing audio device listing); tabbed settings (existing Radix tabs and
collapsible primitives); Journal and logging (no Go or npm modules; product decision 33); reply
rendering on the Go side (standard JSON encoding); MCP configuration parsing and fingerprinting
(standard JSON/SHA-256 and `net/http`, only the protocol/transports use the MCP SDK).

## Native and platform obligations

Target OS: Windows desktop only; Linux later; macOS not a priority. Build and CI are CGO-only
(`CGO_ENABLED=1`, MinGW-w64 GCC on Windows); non-CGO stubs exist for compilation and unit tests
only, not as a supported build contract. Build specifics: [runtime.md](../architecture/runtime.md).

### Wails and cgo

Wails v3 is cgo by default; the pure-Go Wails mode is experimental and lacks ONNX and audio. Linux
later needs GTK4/WebKitGTK; malgo links the audio system libraries there.

### ONNX Runtime and Silero VAD

- The ONNX Runtime wrapper needs cgo and a shared library, resolved by explicit path,
  `LILY_ONNXRUNTIME_PATH`, or a DLL next to the executable; the working directory is never
  searched. The runtime is initialized once in the composition root, never in `init()`.
- ONNX Runtime 1.31.1 matches the wrapper's C API; 1.32 is not used because its API version is
  incompatible with the pinned wrapper. Bump both together.
- The runtime is not committed: a fetch task verifies the pinned checksum and extracts the DLL to
  a gitignored directory; the build copies it to the binary directory; packaging requires the
  fetch first ([ADR-0005 CGO audio build](../decisions/0005-cgo-audio-build.md)).
- The Silero VAD model is a committed exception (MIT, about 2.2 MB, checksum verified) embedded in
  the build with a resolution chain (override or environment path, workspace model, embedded copy
  materialized to a per-user cache with size and checksum verification). Model contract:
  [ADR-0004 Silero VAD](../decisions/0004-audio-vad-onnx.md).

### Vendored C: SpeexDSP

Vendored unmodified SpeexDSP 1.2.1 (BSD-3-Clause, tarball checksum recorded) is the one committed
C dependency, compiled statically through cgo behind a Go package with a non-CGO stub. No Go
module, DLL, prebuilt library or build script; the echo-cancellation adapter is pure Go.
Evidence: [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md).

Vendored C policy: vendor only needed files (no resampler, jitter buffer, tests or autotools);
keep unmodified sources, license and a provenance note (version, URL, tarball checksum, file
list, compile defines) in a dedicated third-party package with a clear binding; no build script,
prebuilt binary or module pseudo-dependency; keep the adapter pure Go. Native binaries that
cannot be built from source stay gitignored and are provisioned separately
([project-structure.md](../architecture/project-structure.md)).

### SQLite, secrets and Discord voice (planned)

- SQLite is pure Go with embedded goose migrations.
- The keyring uses direct Windows API access (Credential Manager) on Windows only, with
  precedence process environment > keyring > `.env`; only `.env.example` is committed
  ([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)).
- Discord voice (planned): the gateway library is pure Go; the DAVE binding is cgo and needs a
  dynamic `libdave` (Windows: MinGW plus the vendor install script, version matched to the binding
  release); the Opus library is pure Go with no ffmpeg. `libdave` DLLs are not committed; a
  binding minor update may require a `libdave` reinstall — [discord.md](../integrations/discord.md).

## Frontend dependencies

Stack and build: [frontend.md](frontend.md); versions: manifests. Owner-approved additions:

| Package or component | License | Purpose and boundary |
|---|---|---|
| Recharts with copied shadcn chart wrappers | MIT | SVG chart primitives for the statistics panel; takes CSS-variable chart colors for light and dark tokens, tooltip and legend primitives, accessible layer disabled in favor of an image role with label and semantic rows; loaded only in the lazily loaded statistics panel, never the main bundle |
| Markdown renderer with GFM and syntax highlighting | MIT | Assistant reply Markdown: raw HTML skipped, link allowlist, GFM tables and task lists, fenced-code highlighting with theme tokens at accessible contrast; main bundle |
| Onest variable font, self-hosted | SIL OFL-1.1 | Cyrillic-first font loaded from the bundle, no network fetch, no binary in the repository root; license recorded with the frontend |
| Zod (`zod/mini`, pinned 4.6.7) | MIT | Runtime validation of frontend inputs; schemas reused where inputs share a contract (shared max-tokens validation across Chat and Settings), screen-specific feedback stays with the screen; Go remains authoritative and a frontend pass never bypasses Go validation or suppresses backend errors ([ADR-0033 Zod validation](../decisions/0033-frontend-zod-validation.md)) |
| Steiger (dev-only; manifest `^0.11.1`, lockfile resolution 0.11.1; dependency `@feature-sliced/steiger-plugin` 0.10.0) | MIT | FSD boundary check over `src` in `npm run lint` alongside ESLint; rules and limits: [frontend.md](frontend.md#module-boundaries-fsd-pages-first); requires Node >=22.18 (minimum of the tool, below the project's Node 26 requirement) ([ADR-0032 pages-first FSD](../decisions/0032-frontend-fsd-pages-first.md)) |

### Frontend chart dependency

Recharts through copied shadcn chart wrappers is the shadcn standard: SVG output, CSS-variable
colors, accessible primitives and a separate bundle only when the statistics panel is shown
([ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
[product-decisions.md](../product-decisions.md) item 32).

### Frontend addition rules

- Markdown needs GFM and highlighting with React 19; raw HTML is skipped and links are
  allowlisted; rejected alternatives are recorded in
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md).
- Font: self-hosted, Cyrillic-first, no network fetch; the sans stack starts with Onest, monospace
  stays a system stack.
- Motion: CSS only with theme tokens and a global reduced-motion rule; animation libraries are
  rejected ([ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md)).
- The Journal window adds no npm packages: it reuses React, Tailwind, existing shadcn primitives
  and icons, the Wails runtime and own pure TypeScript modules; no virtual-list, parser or
  file-watcher dependency ([ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md)).
- Validation: Zod 4.6.7 is owner-approved, pinned and imported through `zod/mini`; remaining
  handwritten checks migrate incrementally per owner, comparing accepted/rejected inputs,
  defaults and field errors and keeping Go rejections visible in mock and Wails
  ([ADR-0033 Zod validation](../decisions/0033-frontend-zod-validation.md)).

## Planned dependencies (not added yet)

None are in `go.mod`; add each deliberately when its feature starts
([product-decisions.md](../product-decisions.md) item 5 and integration documents).

| Planned dependency | Purpose and constraint |
|---|---|
| `disgo` | Discord REST, gateway and voice with DAVE support; not implemented |
| `godave`/`libdave` binding | CGO DAVE encryption binding; requires matching dynamic `libdave` |
| `opus-go` | Pure-Go Opus encode and decode, 48 kHz, no cgo or ffmpeg |
| WebSocket library | Only if needed; already available indirectly |
| `testcontainers-go` | External-service containers only (future OpenCode and mocks), never SQLite; integration tag only; the real-provider suite needs none ([ADR-0021 real-provider integration testing](../decisions/0021-real-provider-integration-tests.md)) |

## Version pinning and upgrade checks

- `go.mod` and frontend manifests pin active versions; check upstream releases before changing
  them.
- Re-verify on bumps: Wails v3 against the Go toolchain; the ONNX Runtime wrapper against ONNX
  Runtime 1.31.1; Silero VAD tag, size, checksum and model metadata; configuration loader
  submodules; repositories, SQLite driver and migration tool; the MCP SDK transports against
  local MCP fixtures; planned Discord libraries and `testcontainers-go`.
- Implemented integrations are covered by [testing.md](testing.md); unverified facts (OpenCode
  authentication) are in [product-decisions.md](../product-decisions.md).

## References

- [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md); companion
  documents are linked inline.
