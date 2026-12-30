# Lily

Lily — an AI chat application: text and voice conversation with pluggable LLM, STT and TTS engines.

## Status

Desktop MVP implemented (architecture agreed 2026-12-23). Lily keeps one ongoing dialogue in
`%APPDATA%\Lily\lily-dialogue.db` (legacy `lily.db` is left untouched; no migration). OpenCode and
Discord integrations are planned; server/headless mode is out of scope (dropped 2026-12-24). The
build and CI contract is CGO-only (`CGO_ENABLED=1`). Document catalog, per-document statuses and
reading order: [docs/README.md](docs/README.md).

## Repository

| Path | What it is |
|---|---|
| [docs/](docs/README.md) | documentation: [catalog](docs/README.md), [product decisions](docs/product-decisions.md) |
| [AGENTS.md](AGENTS.md) | working rules, stack, commands, document map |
| [go.mod](go.mod) | module `github.com/lynvael/Lily`, Go 1.27.5 |
| [.env.example](.env.example) | template for secrets and environment variables (`.env` gitignored) |
| [.github/workflows/ci.yml](.github/workflows/ci.yml) | CI (Windows-only, one CGO-only job `windows-cgo`): bindings, Node 26 frontend build/lint/`npm test`, ONNX Runtime, Go build and race tests, golangci-lint; `windows-nocgo` removed; Linux later |
| [.golangci.yml](.golangci.yml), [.editorconfig](.editorconfig), [.gitattributes](.gitattributes), [.gitignore](.gitignore) | tool configs |
| `cmd/`, `internal/`, `adapters/`, `frontend/` | code of the MVP (chat + settings + voice); layout — [project-structure](docs/architecture/project-structure.md) |

## Requirements

- Go 1.27.5 — for building and tests.
- Wails v3 CLI — for bindings and the desktop build; Node 26 — for the frontend build, lint and tests (`npm test`).
- SQLite — no separate install needed: embedded via the `modernc.org/sqlite` driver (pure Go).
- Windows-first: MinGW-w64/CGO is required for every build (the build/CI contract is CGO-only; a C
  compiler is mandatory); ONNX Runtime is required for local voice (CI and `scripts/build.sh`
  provision it; `--skip-ort-fetch` builds with a warning and voice unavailable unless the DLL is
  provided); `libdave`/disgo — planned for the future Discord voice integration; Linux — later.

Desktop build: `scripts/build.sh` (Git Bash/MSYS2) always exports `CGO_ENABLED=1`, requires gcc/MinGW-w64
and runs `wails3 task build`, producing `bin/lily.exe` and `bin/onnxruntime.dll`; `--no-cgo` was removed
and is rejected (exit 2); `--skip-ort-fetch` skips downloading a missing ONNX Runtime DLL (the build
continues with a warning; voice is unavailable at runtime unless the DLL is provided). Build and test
commands are in [AGENTS.md](AGENTS.md).

## Logs

One shared recording level (`logLevel` in `config.json`, default `debug` on a fresh install;
`LILY_LOG_LEVEL` in `.env` or the process environment overrides and locks the in-app control)
governs both sinks: stderr stays plain text while `%APPDATA%\Lily\lily.log` is written as JSON
Lines (25 MiB cap, one `lily.log.1` backup). The level can be changed live in the Journal window
(sidebar `Journal` or `Ctrl+Shift+L`); legacy text lines already in the file stay readable as raw
lines. Wails' own logger is discarded (`slog.New(slog.DiscardHandler)`), so only Lily's records
are written. Voice diagnostics are numeric/boolean only — no transcript text, secrets or raw audio.

## Documentation

- [docs/README.md](docs/README.md) — documentation index: descriptions, statuses, reading order
- [AGENTS.md](AGENTS.md) — rules, stack, commands
- [docs/product-decisions.md](docs/product-decisions.md) — owner decisions and what is left for the future
