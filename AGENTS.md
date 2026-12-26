# AGENTS.md

Lily — an AI chat application: text and voice conversation with pluggable LLM, STT and TTS,
local Silero VAD (ONNX Runtime), a desktop app on Wails v3; server/headless mode is out of scope
(dropped by the owner 2026-12-24).

Status: architecture agreed 2026-12-23; the MVP desktop app is implemented — text chat, tabbed
settings (Model / Audio / Voice / Engine profiles) with auto-save, engine profiles with derived
secret references and write-only OS-keyring secrets, LLM and decision context-window budgets,
voice pipeline with streaming PCM TTS, optional decision-model arbiter, always-on SpeexDSP echo
cancellation with noise suppression controls and barge-in (`bargeIn` default `false`), audio
devices/mic monitor/volume, TTS phrase length limit, dialogue statistics with the `usage`
metering ledger and per-message stats, the Journal log-viewer window, assistant reasoning and
tool-call artifacts (persisted per message, reasoning replay `preserveThinking` default true) with
Markdown reply rendering (GFM, highlighted code blocks), STT/TTS/VAD/audio adapters,
graceful shutdown, shared provider HTTP helpers. ADR-0019 is Shadow-only developer
instrumentation (off by default, no muting, `EchoGateEnforce` rejected); P3/P6 hardware
measurement pending. Build and CI contract is CGO-only (`CGO_ENABLED=1`). OpenCode/Discord
integrations are planned; server/headless mode is out of scope (dropped 2026-12-24). Current-state
index and decisions: [docs/README.md](docs/README.md). Code — `cmd/`, `internal/`, `adapters/`,
`frontend/`; the rest — documentation (`docs/`), `config.example.json`,
`integration.example.json`, `.env.example`, CI and tool configs.

## Stack

- Go 1.27.5, module `github.com/lynvael/Lily`.
- Desktop: Wails v3 + TypeScript/React frontend; builds and CI are CGO-only (`CGO_ENABLED=1` always; a C compiler is required and ONNX Runtime is provisioned for voice/CI). `!cgo` stubs remain in code for cross-platform compilation/unit tests, but `CGO_ENABLED=0` is not a supported build contract. Server/headless mode is out of scope (owner decision 2026-12-24); there is no `server` build tag.
- Storage: SQLite (sqlx + modernc.org/sqlite + goose); settings and engine profiles — JSON (`settings.json`, `profiles.json`); secrets — OS keyring (Windows Credential Manager) with `.env`/env fallback.
- Target OS: Windows-first, Linux later.
- Documentation language — English; code and identifiers — English. UI copy is English; Russian localization is planned as future i18n.

## Rules

1. We use DDD and OOP; functional style — where it removes boilerplate.
   Example: Functional Options for constructors/configuration is better than OOP boilerplate.
2. Comments do NOT retell the code. Comments are short and only where the code is complex or non-obvious.
3. Go tests use table-driven cases with testify for multi-case behavior; a single-scenario behavior test may be a plain `Test*`. The manual real-provider integration suite lives in `internal/bootstrap/*_integration_test.go` under the build tag `integration` (`integration && cgo` for the voice pipeline), configured by untracked `local/integration.json` or `LILY_INTEGRATION_CONFIG` (placeholder `integration.example.json`); it never runs in CI. `testcontainers` stays planned for future containerized external services only. Details in
   [docs/standards/testing.md](docs/standards/testing.md).
4. The domain does not depend on infrastructure; import rules — [docs/architecture/contexts.md](docs/architecture/contexts.md).
5. New dependencies — deliberately, via [docs/standards/libraries.md](docs/standards/libraries.md).
6. Architectural decisions with trade-offs are recorded as short ADRs in [docs/decisions/](docs/decisions/).
7. A change is considered done after code review.

## Document map

- Architecture: [overview](docs/architecture/overview.md), [contexts](docs/architecture/contexts.md),
  [domain-model](docs/architecture/domain-model.md), [ports](docs/architecture/ports.md),
  [engines](docs/architecture/engines.md), [audio-pipeline](docs/architecture/audio-pipeline.md),
  [persistence](docs/architecture/persistence.md), [project-structure](docs/architecture/project-structure.md)
- Features: [vision](docs/features/vision.md) (future, not MVP)
- Integrations (planned): [opencode](docs/integrations/opencode.md), [discord](docs/integrations/discord.md)
- Standards: [libraries](docs/standards/libraries.md), [testing](docs/standards/testing.md),
  [frontend](docs/standards/frontend.md), [ui-ux](docs/design/ui-ux.md) (incl. the Journal window section)
- Decisions: [ADR-0001 Wails v3](docs/decisions/0001-wails-v3.md),
  [ADR-0002 modular monolith](docs/decisions/0002-modular-monolith-ddd.md),
  [ADR-0003 engine registry](docs/decisions/0003-engine-registry.md),
  [ADR-0004 Silero VAD](docs/decisions/0004-audio-vad-onnx.md),
  [ADR-0005 cgo audio build](docs/decisions/0005-cgo-audio-build.md),
  [ADR-0006 app tools](docs/decisions/0006-app-tools.md),
  [ADR-0007 barge-in arbiter](docs/decisions/0007-barge-in-arbiter.md),
  [ADR-0008 voice playback and event spool](docs/decisions/0008-voice-playback-and-event-spool.md),
  [ADR-0009 profiles and secrets](docs/decisions/0009-profiles-and-secrets.md),
  [ADR-0010 decision-model arbiter](docs/decisions/0010-decision-model-arbiter.md),
  [ADR-0011 streaming TTS](docs/decisions/0011-streaming-tts.md),
  [ADR-0012 decision context budget](docs/decisions/0012-decision-context-budget.md),
  [ADR-0013 echo cancellation](docs/decisions/0013-echo-cancellation.md),
  [ADR-0014 LLM context budget](docs/decisions/0014-llm-context-budget.md),
  [ADR-0015 audio devices and mic monitor](docs/decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0016 dialogue statistics](docs/decisions/0016-dialogue-statistics.md),
  [ADR-0017 journal window and JSONL log](docs/decisions/0017-journal-window-and-jsonl-log.md),
  [ADR-0018 TTS phrase length limit](docs/decisions/0018-tts-phrase-limit.md),
  [ADR-0019 echo-dominance gate](docs/decisions/0019-echo-dominance-gate.md),
  [ADR-0020 per-message statistics](docs/decisions/0020-per-message-statistics.md),
  [ADR-0021 real-provider integration tests](docs/decisions/0021-real-provider-integration-tests.md),
  [ADR-0022 lively chat rendering](docs/decisions/0022-lively-chat-rendering.md) — ADR-0001–0022 Accepted and implemented, ADR-0019 as Shadow-only developer instrumentation (P3/P6 owner-hardware measurement pending)
- Product decisions: [product-decisions](docs/product-decisions.md) — 36 owner decisions

Full index with descriptions and statuses: [docs/README.md](docs/README.md).

## Commands

```bash
# CGO-only build/CI contract: CGO_ENABLED=1, gcc/MinGW and ONNX Runtime required (ADR-0005)
go build ./...        # build
go test ./...         # tests
go test -race ./...   # tests with race detector
golangci-lint run     # linters (config: .golangci.yml)
cd frontend && npm run build   # tsc + vite build
cd frontend && npm run lint    # eslint (flat config)
cd frontend && npm test        # node --test tests/ (pure modules, no DOM)
scripts/build.sh      # desktop build -> bin/lily.exe + bin/onnxruntime.dll
```

Desktop binary: `scripts/build.sh` (Git Bash/MSYS2; `--help` for options) always exports
`CGO_ENABLED=1`, requires a C compiler (MinGW-w64 gcc) and runs `wails3 task build`, producing
`bin/lily.exe` plus `bin/onnxruntime.dll`; `--no-cgo` was removed and is rejected with exit 2;
`--skip-ort-fetch` skips downloading a missing ONNX Runtime DLL (the build continues with a warning;
voice is unavailable at runtime unless the DLL is provided separately).

Frontend bindings are generated with `wails3 generate bindings ./...` (the `generate:bindings` task in the Taskfile);
before the first run or UI build a frontend build is needed (`wails3 dev` or `wails3 build`), while Go commands
work on a clean clone — the empty `frontend/dist/.gitkeep` keeps `embed` happy.

CI: [.github/workflows/ci.yml](.github/workflows/ci.yml) — one Windows job `windows-cgo`
(`Build & test (Windows, cgo)`, timeout 30 min) under the CGO-only contract per
[ADR-0005](docs/decisions/0005-cgo-audio-build.md): MinGW-w64 GCC (image `C:\mingw64\bin`, MSYS2
`ucrt64`/`mingw64` fallback, fail loudly if absent), Wails CLI v3.1.0, generated bindings, Node 26
frontend `npm ci` + `npm run build` + `npm run lint` + `npm test`, ONNX Runtime `1.31.1` zip cache and fetch,
`go build ./...`, `go test -race -timeout 10m ./...`, golangci-lint v2.16.0. The `windows-nocgo`
job was removed; `!cgo` stubs still compile for cross-platform unit tests but are not a CI/build
contract. A Linux job with `go test -race` will return when we move to Linux.

## graphify (opt-in)

`graphify-out/` is a local, disposable knowledge-graph cache: untracked, not rebuilt automatically,
and fine to leave stale or absent. Graphify is opt-in — use it only when the user explicitly asks
(including `/graphify`, via the installed graphify skill) or when broad navigation genuinely helps.
Normal search, grep and source reads do not need a graph lookup first, and edits do not need a
graph update afterwards; manual refresh is `graphify update .` (AST-only, no API cost).
