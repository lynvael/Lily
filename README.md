# Lily

Lily is an AI chat app for text and voice conversation, with pluggable LLM, STT and TTS engines
and local voice activity detection. It is a Windows-first desktop application (Wails v3); server
and headless modes are out of scope. The desktop MVP is implemented and its build is CGO-only.

## Documentation

- [Documentation catalog](docs/ai/README.md) — statuses and reading order
- [Working rules and commands](AGENTS.md) — stack, conventions, task routing
- [Product decisions](docs/ai/product-decisions.md) — owner decisions, scope and open gates
- [Architecture](docs/ai/architecture/overview.md) — system overview

Agent-facing documentation lives in `docs/ai/`; `docs/` is reserved for future human-facing
documents.
