# AGENTS.md

## Project and supported scope

Lily — an AI chat app for text and voice: pluggable LLM, STT and TTS, local Silero VAD (ONNX
Runtime), TypeScript/React UI on Wails v3. Desktop-only: server/headless mode is out of scope
(owner decision 2026-12-24); there is no `server` build tag. Windows-first, Linux later.
Go 1.27.5, module `github.com/lynvael/Lily`. Build and CI are CGO-only (`CGO_ENABLED=1`, C
compiler and ONNX Runtime required); `!cgo` stubs serve cross-platform compilation and unit tests
only; `CGO_ENABLED=0` is unsupported.

## Mandatory rules

1. DDD and OOP; functional style (e.g. functional options) where it removes boilerplate.
2. Comments never retell code; keep them short and only where code is complex or non-obvious.
3. Go tests: table-driven with testify for multi-case behavior; single-scenario tests may be
   plain `Test*`. The manual real-provider suite (`internal/bootstrap/*_integration_test.go`, tag
   `integration`, `integration && cgo` for voice; untracked `local/integration.json` or
   `LILY_INTEGRATION_CONFIG`, placeholder `integration.example.json`) never runs in CI;
   `testcontainers` stays planned for external services only. See [testing](docs/standards/testing.md).
4. Domain does not depend on infrastructure; imports: [contexts](docs/architecture/contexts.md).
5. New dependencies need approval via the [libraries policy](docs/standards/libraries.md).
6. Architectural decisions with trade-offs are short ADRs in [docs/decisions/](docs/decisions/).
7. A change is considered done after code review.

Documentation language is English; code, identifiers and error strings stay exact.

## Reading protocol

- Read `MEMORY.md` first when present: durable decisions, conventions, gotchas.
- Route by task below; do not load the whole docs tree. Route docs weigh 10–30k chars: list
  headings first (`grep '^##'`), then read only the sections that own your question in bounded
  ranges.
- Contract docs state the effective rule: stop when the route doc answers the question; open
  another doc only for a cross-cutting rule, and open an ADR only when the task is about
  rationale or a contract doc defers a rule to its ADR.
- [product-decisions](docs/product-decisions.md) is a register by owner item number: `grep` the
  item you need instead of reading the file.
- Behavior lives in code, tests and manifests; verify there.
- [docs/README](docs/README.md) is the full catalog; its onboarding order is for humans, not a
  mandatory agent route.

## Task routing

| Task | Start with | Follow when relevant |
|---|---|---|
| System boundaries | [contexts](docs/architecture/contexts.md) | [domain-model](docs/architecture/domain-model.md) |
| Chat, streaming, tools | [conversation-contracts](docs/architecture/conversation-contracts.md) | [design/chat](docs/design/chat.md) |
| Voice lifecycle | [audio-pipeline](docs/architecture/audio-pipeline.md) | [voice-contracts](docs/architecture/voice-contracts.md) |
| Echo or interruption | [echo-cancellation](docs/architecture/echo-cancellation.md), [barge-in](docs/architecture/barge-in.md) | [testing-voice](docs/standards/testing-voice.md) |
| Profiles and engines | [settings-contracts](docs/architecture/settings-contracts.md) | [engines](docs/architecture/engines.md), [providers](docs/architecture/providers.md) |
| Statistics | [statistics](docs/architecture/statistics.md) | [design/statistics](docs/design/statistics.md), [persistence](docs/architecture/persistence.md) |
| Logging and Journal | [journal](docs/architecture/journal.md) | [design/journal](docs/design/journal.md) |
| Frontend | [frontend](docs/standards/frontend.md) | [frontend-state](docs/standards/frontend-state.md), relevant design doc |
| Tests | [testing](docs/standards/testing.md) | [testing-voice](docs/standards/testing-voice.md), [testing-integration](docs/standards/testing-integration.md) |
| Build and runtime | [runtime](docs/architecture/runtime.md) | [project-structure](docs/architecture/project-structure.md) |
| Documentation | [documentation](docs/standards/documentation.md) | [docs/README](docs/README.md) |

## Commands

```bash
# CGO-only contract (ADR-0005): CGO_ENABLED=1, MinGW-w64 gcc and ONNX Runtime required
go build ./...
go test ./...
go test -race ./...
golangci-lint run              # .golangci.yml
cd frontend && npm run build   # tsc + vite build
cd frontend && npm run lint    # eslint flat config
cd frontend && npm test        # node --test tests/ (pure modules, no DOM)
scripts/build.sh               # bin/lily.exe + bin/onnxruntime.dll
```

`scripts/build.sh` (Git Bash/MSYS2, `--help`) exports `CGO_ENABLED=1`, needs MinGW-w64 gcc and
runs `wails3 task build`; `--no-cgo` is rejected (exit 2); `--skip-ort-fetch` skips a missing ONNX
Runtime DLL (warning; voice unavailable unless the DLL is provided separately). Bindings:
`wails3 generate bindings ./...` after a frontend build (`wails3 dev`/`wails3 build`); Go commands
work on a clean clone (`frontend/dist/.gitkeep` keeps `embed` happy). Details:
[runtime](docs/architecture/runtime.md).

## graphify (opt-in)

`graphify-out/` is a local, disposable knowledge-graph cache: untracked, not rebuilt
automatically, fine to leave stale or absent. Graphify is opt-in — use it only when the user
explicitly asks (including `/graphify`, via the installed graphify skill) or when broad navigation
genuinely helps. Normal search, grep and source reads need no graph lookup, and edits need no
update; manual refresh: `graphify update .` (AST-only, no API cost).
