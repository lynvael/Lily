# ADR-0003: Factory/Registry for STT/TTS/LLM

Status: Accepted (2026-12-23)
Date: 2026-12-23

## Context

We need swappable STT and TTS engines (OpenAI-compatible ones and the custom TTS server `omnivoice.cpp` with its own HTTP API and fields), as well as LLM (OpenAI-compatible and custom servers). The set of engines will grow; settings define which engine profile is active. We need explicit registration, testability and no `init()` magic, but without overcomplication and plugin infrastructure (RPC, external processes, dynamic loading).

## Decision

Generic `Registry[T]` + `Factory[T]` in `internal/engines`, parameterized by the consumer's port (`ChatModel`, `Transcriber`, `Synthesizer`). Registration — only explicitly in the composition root (`internal/bootstrap`); engine profiles (`Profile`: engine, endpoint, model, engine-specific params; the secret reference is derived from type/id, [ADR-0009](0009-profiles-and-secrets.md)) are configuration; capabilities are static and set in `Descriptor`; secrets are substituted via `SecretResolver` during assembly. The registry does not cache instances; caching/closing on profile change is at the application/composition layer. Details — [engines.md](../architecture/engines.md).

Alternatives: `switch` by engine name in the application (simpler, but grows and mixes config with logic); registration via `init()` (implicit order, hard to test); full plugins/separate processes (not needed, `omnivoice.cpp` is already an HTTP server).

## Consequences

- Simpler: a new engine = adapter + one `Register` line; profiles allow several configurations of one engine; the registry is testable with fakes.
- More complex: generic types in the registry API, the need for explicit validation of `params` in factories and mapping of provider errors to port sentinel errors.
- LLM goes through the same mechanism, but remains simple: one port, minimal adapters.
- `omnivoice.cpp` — a separate TTS adapter `adapters/tts/omnivoice` (`EngineID("omnivoice")`): the `POST /v1/audio/speech` contract is fixed from the README of `omnivoice-lora` (`input`, `language`, `instructions`, `seed`, `response_format`, `speed`, sound tags); `omnivoice` has no STT server ([engines.md](../architecture/engines.md)).
- Future engines (vision/VLLM) are added by the same mechanism of a separate registry/adapter ([features/vision.md](../features/vision.md)).

Related to [ports.md](../architecture/ports.md), [product-decisions.md](../product-decisions.md).
