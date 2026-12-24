# ADR-0002: Modular Monolith with DDD Boundaries

Status: Accepted (2026-12-23)
Date: 2026-12-23

## Context

A small team, one product, several sources/consumers (UI, voice, OpenCode, Discord) and swappable STT/TTS/LLM engines. Boundaries are needed that will survive growth, but without the operational cost of microservices, brokers and distributed transactions. The domain currently fits in one process; dialogue and voice session invariants are local.

## Decision

Modular monolith: bounded contexts `conversation` (core), `voice` (core), `settings` (supporting), `integrations` (supporting) + generic `engines`/`platform`. Inside a context — layers `domain` / `app` / `ports`; adapters and drivers are moved out to `adapters/`, `internal/ui`. Dependencies point inward: the domain knows nothing about infrastructure, the consumer declares ports, cross-context calls go only through the provider's app API. Import rules and the dependency map — in [contexts.md](../architecture/contexts.md).

Alternatives: layered CRUD/transaction scripts (simpler, but holds voice loop invariants and engine swapping worse); microservices (no need for independent deployment/scaling, high cost for the team); event bus (excessive for the MVP — aggregate events are processed in-process).

## Consequences

- Simpler: one binary/deploy, local tests, explicit boundaries, the ability to later move a context to a separate process behind a port.
- More complex: import discipline (`depguard` rules in `.golangci.yml` plus code review; see [contexts.md](../architecture/contexts.md)), DTO mapping at context boundaries, the risk of type "leaks" when careless.
- Domain events in the MVP are in-process aggregate facts, without a broker and outbox; application services currently drain them with no external consumers yet (the mechanism is kept for future use); persistence is behind repository ports: history and bindings directly in SQLite (`adapters/persistence/sqlite`, goose migrations; [persistence.md](../architecture/persistence.md)), settings — a JSON file (`adapters/settings/file`); audio is not persisted.
- Voice and integrations must not become core dependencies: core communicates with the outside world through ports.

See [domain-model.md](../architecture/domain-model.md), [ports.md](../architecture/ports.md).
