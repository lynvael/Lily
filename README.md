# Lily

Lily — an AI chat application: text and voice conversation with pluggable LLM, STT and TTS engines.

## Status

Architecture agreed 2026-12-23; the MVP is implemented: text chat, settings (auto-save, engine
profiles with schema-driven parameters and derived per-profile secret names, OS-keyring secrets), and the voice pipeline (mic capture →
Silero VAD → STT → LLM → TTS → playback, barge-in with optional decision-model arbiter and
context-window budget, OpenAI-compatible and streaming `omnivoice` PCM TTS adapters). Server mode and OpenCode/Discord integrations are
planned.
The repository contains code (`cmd/`, `internal/`, `adapters/`, `frontend/`), `docs/` (architecture, integrations, standards, ADRs, product decisions), `go.mod`, CI, `config.example.json` and tool configs.

## Repository

| Path                                                                                                                       | What it is                                                                                             |
| -------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| [docs/](docs/README.md)                                                                                                    | documentation: [index](docs/README.md), [product decisions](docs/product-decisions.md)                |
| [AGENTS.md](AGENTS.md)                                                                                                     | working rules, stack, commands, document map                                                           |
| [go.mod](go.mod)                                                                                                           | module `github.com/lynvael/Lily`, Go 1.27.5                                                            |
| [.env.example](.env.example)                                                                                               | template for secrets and environment variables (`.env` gitignored)                                     |
| [.github/workflows/ci.yml](.github/workflows/ci.yml)                                                                       | CI (Windows-only): two jobs — `windows-nocgo` (frontend build/lint, Go lint, build, tests without `-race`) and `windows-cgo` (MinGW-w64, ONNX Runtime cache, `-race`, lint); a Linux job will return when we move to Linux |
| [.golangci.yml](.golangci.yml), [.editorconfig](.editorconfig), [.gitattributes](.gitattributes), [.gitignore](.gitignore) | tool configs                                                                                           |
| `cmd/`, `internal/`, `adapters/`, `frontend/`                                                                              | code of the MVP (chat + settings + voice); layout — [project-structure](docs/architecture/project-structure.md) |

## Requirements

- Go 1.27.5 — for building and tests.
- Wails v3 CLI and Node 26 — for the frontend and the desktop build.
- SQLite — no separate install needed: embedded via the `modernc.org/sqlite` driver (pure Go).
- Windows-first: MinGW-w64/CGO and `onnxruntime` — for local voice; `libdave`/disgo — planned for the future Discord voice integration; Linux — later.

Desktop build: `scripts/build.sh` (Git Bash/MSYS2) runs `wails3 task build` and produces `bin/lily.exe`
and `bin/onnxruntime.dll`; `--no-cgo` builds without voice, `--skip-ort-fetch` skips downloading a missing
ONNX Runtime DLL. Build and test commands are in [AGENTS.md](AGENTS.md).

## Documentation

- [docs/README.md](docs/README.md) — documentation index: descriptions, statuses, reading order
- [AGENTS.md](AGENTS.md) — rules, stack, commands
- [docs/product-decisions.md](docs/product-decisions.md) — owner decisions and what is left for the future
