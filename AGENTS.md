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
   Implementers and the lead inspect actual diffs, including delegated work, not just reports or
   passing checks; verify responsibility placement, cohesion, explicit minimal dependencies,
   project conventions and no needless abstraction, and correct design issues before accepting.
2. Comments never retell code; keep them short and only where code is complex or non-obvious.
3. Go tests: table-driven with testify for multi-case behavior; single-scenario tests may be
   plain `Test*`. The manual real-provider suite runs only against untracked local configuration
   and never in CI; `testcontainers` stays planned for external services only. See
   [testing](docs/ai/standards/testing.md).
4. Domain does not depend on infrastructure; imports: [contexts](docs/ai/architecture/contexts.md).
5. New dependencies need approval via the [libraries policy](docs/ai/standards/libraries.md).
6. Architectural decisions with trade-offs are short ADRs in
   [docs/ai/decisions/](docs/ai/decisions/).
7. A change is considered done after code review.
8. Documentation records decisions, requirements, rules and significant constraints, not code.
   Code-only changes (refactors, renames, implementation details, test or file inventories) do
   not trigger documentation updates. Update docs only when one of those durable facts changes,
   and keep one home per fact. Norms: [documentation](docs/ai/standards/documentation.md).

Documentation language is English; code, identifiers and error strings stay exact. Agent-facing
documentation lives in `docs/ai/`; `docs/` itself is reserved for future human-facing documents.

## Reading protocol

- Read `MEMORY.md` first when present: durable decisions, conventions, gotchas.
- Route by task below; do not load the whole docs tree. Route docs weigh 10–30k chars: list
  headings first (`grep '^##'`), then read only the sections that own your question in bounded
  ranges.
- Contract docs state the effective rule: stop when the route doc answers the question; open
  another doc only for a cross-cutting rule, and open an ADR only when the task is about
  rationale or a contract doc defers a rule to its ADR.
- [product-decisions](docs/ai/product-decisions.md) is a register by owner item number: `grep` the
  item you need instead of reading the file.
- Behavior lives in code, tests and manifests; verify there rather than in docs.
- [docs/ai/README](docs/ai/README.md) is the full catalog; its onboarding order is for humans, not
  a mandatory agent route.

## Task routing

| Task | Start with | Follow when relevant |
|---|---|---|
| System boundaries | [contexts](docs/ai/architecture/contexts.md) | [domain-model](docs/ai/architecture/domain-model.md) |
| Chat, streaming, tools | [conversation-contracts](docs/ai/architecture/conversation-contracts.md) | [design/chat](docs/ai/design/chat.md) |
| Voice lifecycle | [audio-pipeline](docs/ai/architecture/audio-pipeline.md) | [voice-contracts](docs/ai/architecture/voice-contracts.md) |
| Echo or interruption | [echo-cancellation](docs/ai/architecture/echo-cancellation.md), [barge-in](docs/ai/architecture/barge-in.md) | [testing-voice](docs/ai/standards/testing-voice.md) |
| Profiles and engines | [settings-contracts](docs/ai/architecture/settings-contracts.md) | [engines](docs/ai/architecture/engines.md), [providers](docs/ai/architecture/providers.md) |
| Statistics | [statistics](docs/ai/architecture/statistics.md) | [design/statistics](docs/ai/design/statistics.md), [persistence](docs/ai/architecture/persistence.md) |
| Logging and Journal | [journal](docs/ai/architecture/journal.md) | [design/journal](docs/ai/design/journal.md) |
| Frontend | [frontend](docs/ai/standards/frontend.md) | [frontend-state](docs/ai/standards/frontend-state.md), relevant design doc |
| Tests | [testing](docs/ai/standards/testing.md) | [testing-voice](docs/ai/standards/testing-voice.md), [testing-integration](docs/ai/standards/testing-integration.md) |
| Build and runtime | [runtime](docs/ai/architecture/runtime.md) | [project-structure](docs/ai/architecture/project-structure.md) |
| Documentation | [documentation](docs/ai/standards/documentation.md) | [docs/ai/README](docs/ai/README.md) |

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
`wails3 generate bindings ./...` before the frontend build (`npm run build` type-checks generated
bindings; also run by `wails3 dev`/`wails3 build`); Go commands work on a clean clone
(`frontend/dist/.gitkeep` keeps `embed` happy). Details:
[runtime](docs/ai/architecture/runtime.md).
