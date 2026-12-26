# AGENTS.md

Lily — an AI chat application: text and voice conversation with pluggable LLM, STT and TTS,
local Silero VAD (ONNX Runtime), a desktop app on Wails v3; server/headless mode is out of scope
(dropped by the owner 2026-12-24).

Status: architecture agreed 2026-12-23; the MVP is implemented (text chat, settings with auto-save
and a tabbed IA — Model / Audio / Voice / Engine profiles — chat display hides TTS sound tags, engine profiles with derived per-profile secret references
and write-only OS-keyring secrets, an LLM context-window budget for chat history, voice pipeline with
hands-free barge-in, vendored SpeexDSP echo cancellation (NCC alignment with first-calibration recentering and covered-window hysteresis) and user-facing noise suppression toggle/dB level,
speech phrase length limit `ttsPhraseLimitRunes` (20–1000 runes, default 120) with single-limit phrase splitting,
audio device selection, microphone level monitor and output volume, a decision-model arbiter with a context-window budget and streaming PCM TTS,
dialogue statistics with a `usage` metering ledger, per-reply stats, USD cost estimates and a chart-led lazy-loaded resizable statistics panel (shadcn Charts + `recharts@^3.11.3`),
the Journal log-viewer window (second Wails window, rotating JSON Lines log file with a 25 MiB cap + text stderr at one shared live recording level editable in the Journal, env-locked; Wails' own logger is discarded so Wails emits no logs),
STT/TTS/VAD/audio adapters, graceful shutdown and shared provider HTTP helpers; build and CI contract is CGO-only). OpenCode/Discord
integrations are planned; server/headless mode is out of scope (dropped 2026-12-24). Code — `cmd/`, `internal/`, `adapters/`, `frontend/`; the rest —
documentation (`docs/`), `config.example.json`, `.env.example`, CI and tool configs.

## Stack

- Go 1.27.5, module `github.com/lynvael/Lily`.
- Desktop: Wails v3 + TypeScript/React frontend; builds and CI are CGO-only (`CGO_ENABLED=1` always; a C compiler is required and ONNX Runtime is provisioned for voice/CI). `!cgo` stubs remain in code for cross-platform compilation/unit tests, but `CGO_ENABLED=0` is not a supported build contract. Server/headless mode is out of scope (owner decision 2026-12-24); current code has only `cgo`/`!cgo` tags.
- Storage: SQLite (sqlx + modernc.org/sqlite + goose); settings and engine profiles — JSON (`settings.json`, `profiles.json`); secrets — OS keyring (Windows Credential Manager) with `.env`/env fallback.
- Target OS: Windows-first, Linux later.
- Documentation language — English; code and identifiers — English. UI copy is English; Russian localization is planned as future i18n.

## Rules

1. We use DDD and OOP; functional style — where it removes boilerplate.
   Example: Functional Options for constructors/configuration is better than OOP boilerplate.
2. Comments do NOT retell the code. Comments are short and only where the code is complex or non-obvious.
3. Go tests use table-driven cases with testify for multi-case behavior; a single-scenario behavior test may be a plain `Test*`; `testcontainers` is planned for future integration tests
   under the build tag `integration` (no integration tests yet; details in
   [docs/standards/testing.md](docs/standards/testing.md)).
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
  [ADR-0018 TTS phrase length limit](docs/decisions/0018-tts-phrase-limit.md) — all Accepted and implemented
- Product decisions: [product-decisions](docs/product-decisions.md) — 34 owner decisions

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
frontend `npm ci` + `npm run build` + `npm run lint`, ONNX Runtime `1.31.1` zip cache and fetch,
`go build ./...`, `go test -race -timeout 10m ./...`, golangci-lint v2.16.0. The `windows-nocgo`
job was removed; `!cgo` stubs still compile for cross-platform unit tests but are not a CI/build
contract. A Linux job with `go test -race` will return when we move to Linux.

## graphify

This project has a knowledge graph at graphify-out/ with god nodes, community structure, and cross-file relationships.

When the user types `/graphify`, use the installed graphify skill or instructions before doing anything else.

Rules:
- When graphify-out/graph.json exists, use the graph before your first grep, search or source-file read for a codebase question, and put this rule in every subagent prompt that explores code. For a precise structural lookup, run a terse `file:line` command — `graphify def NAME`, `graphify callers NAME` / `graphify callees NAME` (add `--depth 3` for callers of callers), `graphify chain FROM TO`, `graphify importers FILE`, `graphify tests NAME`, or `graphify outline FILE`; `callers` already cross-checks with rg, so do not grep again to confirm. Use `graphify query "<question>"` for a broad question about how a feature spans files. Read raw files only for the lines these commands point to. Use `graphify path "<A>" "<B>"` for relationships and `graphify explain "<concept>"` for focused concepts. When the answer is under a Markdown heading, `graphify section "<heading>"` prints that section's text, so the .md need not be opened. These return a scoped subgraph, usually much smaller than GRAPH_REPORT.md or raw grep output.
- Dirty graphify-out/ files are expected after hooks or incremental updates; dirty graph files are not a reason to skip graphify. Only skip graphify if the task is about stale or incorrect graph output, or the user explicitly says not to use it.
- If graphify-out/wiki/index.md exists, use it for broad navigation instead of raw source browsing.
- Read graphify-out/GRAPH_REPORT.md only for broad architecture review or when query/path/explain do not surface enough context.
- After modifying code, run `graphify update .` to keep the graph current (AST-only, no API cost).
- A committed graphify-out/graph.json is rewritten whole on every build, so a large diff to it in a pull request is expected. Do not flag it as churn or suggest skipping the graph rebuild or its hooks.
