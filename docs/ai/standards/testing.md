# Testing

Status: Current
Scope: test levels and patterns, fakes, adapter contract tests, SQLite strategy, frontend test
policy, commands and verification rules. Voice testing and hardware gates:
[testing-voice.md](testing-voice.md). Manual real-provider suite:
[testing-integration.md](testing-integration.md).

## Tools

Standard `testing`, table-driven cases, testify (`require` for mandatory checks, `assert` for
additional ones), local HTTP test servers for HTTP adapters, and SQLite tests on a temporary
file without Docker. `testcontainers-go` is planned for future containerized external services
only and is not in `go.mod`. Active versions live in the manifests; dependency policy:
[libraries.md](libraries.md).

Rule: business logic (domain and app) never depends on cgo, the network, Docker or Wails — every
external dependency is substituted through ports. Adapter tests verify the port contract, not
the provider implementation.

## Pyramid

| Level | What we verify | Dependencies |
|---|---|---|
| Unit: domain | Invariants, transitions, validation, defaults | Standard library and testify only |
| Unit: app | Use cases, streaming, budgets, settings, voice, usage | Fake ports; temporary SQLite |
| Persistence | Repositories, spool, migrations, schema, JSON stores, configuration, atomic writes | Temporary directory; no Docker |
| Adapter contract | Protocol, streaming, errors, capabilities, validators, timeouts, keyring | Local HTTP test server, fixtures |
| UI bridge | Data mapping, services, event payloads, error wrapping, no secrets | Fake backends and emitters |
| Supporting runtime | MCP configuration/trust/transports/tool authorization | Local HTTP test server, helper process |
| Bootstrap wiring | Registries, adapters, tool pool and tools/UI adapters, cgo and non-cgo voice wiring, shutdown, Journal | Fakes; build-tagged files |
| Integration (manual) | Real-provider suite, opt-in | Owner configuration; [testing-integration.md](testing-integration.md) |
| Manual smoke | Real microphone and speakers, AEC hardware gates, real third-party MCP servers, future Discord and OpenCode | Hardware; [testing-voice.md](testing-voice.md) |

The code is the test inventory; documentation names representative behavior, not test files or
test names.

## Table-driven tests and testify

- Multi-case behavior tests are tables (name, input, expectation or error) run as subtests, in
  parallel where there is no shared state. A single-scenario behavior test may be a plain test;
  several cases still belong in a table.
- Check errors by identity from wrapping; assert error messages only when the message is part of
  the contract.
- Domain tests cover invalid transitions and boundary values, a single active generation, and
  idempotency or rejection of repeated transitions.
- Deterministic time: time values are inputs to domain methods; tests pass fixed values and
  domain code never reads the wall clock.
- The race detector is mandatory for app services and adapters with goroutines (voice pipeline,
  event streams).

## Fakes and httptest

- Port fakes are hand-written structs in tests or shared test utilities, without mock
  generation; they expose controllable channels, results, recorded calls and errors for the port
  they replace.
- A streaming fake yields configured chunks, errors or end-of-stream and checks cancellation and
  close.
- External boundaries are always substituted: no real network, audio hardware, keyring writes or
  broker connections in unit tests. Voice fakes, fixtures and thresholds:
  [testing-voice.md](testing-voice.md).
- HTTP adapters use a local HTTP test server; shared HTTP helpers are tested directly.
- Event contract: the voice app validates emitted event kinds and payload fields against the UI
  event definitions without importing UI (which would be an import cycle).
- Secrets in tests are dummy strings; tests never log authorization headers or secret values.

## Adapter contract tests

- For every speech, synthesis and chat engine, one contract set per port: empty and valid
  requests, provider errors mapped to port sentinels, cancellation, closing, streaming until
  end-of-stream or mid-stream error, and no leaked goroutines.
- Capabilities and descriptors: non-empty identifiers; declared capabilities match behavior (for
  example, a streaming capability really yields more than one chunk).
- Protocol fixtures: method, path and headers including authorization, request bodies, stream
  parsing (splits mid-line and mid-event, provider error chunks, close/read races, errors after
  completion ignored), audio fixtures, chunked streaming, status mapping (401/403/429/5xx with
  secret-redacted snippets), cancellation, body closing and body limits (STT 1 MiB, TTS 64 MiB,
  decisions 64 KiB).
- Timeouts: one-shot requests default to 180 s; streams use a 60 s idle timeout reset on chunks
  (overridable, zero disables); transport defaults are 10 s dial and TLS, 30 s keep-alive, 60 s
  response-header and 90 s idle-connection; supplied HTTP clients are cloned without mutation.
- Provider-specific contracts (decision JSON shape, usage, refusal, context window, arbiter
  outcomes, tool calling, parameter schemas):
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md).
- MCP transport and lifecycle contracts: strict `config.json` validation and value redaction,
  stdio minimal-environment and helper-process behavior, Streamable HTTP headers/redirect
  rejection/body caps against local test servers, fingerprint trust/reload/revocation
  persistence failure, neutral tool switch and server/tool switches, opaque per-reply tool
  bindings and pre-dispatch denial; runtime tests cover the supporting runtime and bootstrap
  integration tests cover the tool pool/adapters and tool-preferences coordination; no
  real external MCP server or OAuth flow is exercised
  ([ADR-0029 MCP tools and system instructions](../decisions/0029-mcp-tools-and-system-instructions.md),
  [ADR-0030 MCP supporting runtime](../decisions/0030-mcp-supporting-runtime.md)).
- Speech activity detection: golden speech and silence fixtures with a real local runtime
  session; the helper resolves the runtime library the same way production does and skips when
  absent; CI provisions it. Model and library resolution, initialization and close idempotency,
  detector contract, determinism, per-session independence under the race detector and reset
  isolation are tested; the committed model checksum is asserted in CI.
- OpenCode adapter (planned): HTTP and event-stream fixtures with reconnect and resync arrive
  with the future app tool; a real server is integration or manual only.

## SQLite: tests without testcontainers

SQLite is pure Go and tested locally without Docker or testcontainers:

- Each test opens a temporary file in a temporary directory and closes it in cleanup; in-memory
  databases are used only for SQL without file pragmas.
- Migrations run at test start from the production embedded set; fresh creation, down/up
  round-trips (down is test-only), idempotency, rejection of legacy or incompatible schemas
  without touching the file, and pre-migration schema validation are checked.
- Repository tests cover turn begin, checkpoint, finalize and recovery; keyset history paging and
  stability under appends; invalid cursors and limits; context grouping and index use;
  statistics and artifacts; usage append, summary, paging, per-message lookup and unattributed
  records; event-spool behavior, constraints, FIFO ordering, eviction, clear, reopen persistence
  and concurrency. Corrupt rows written by direct SQL yield a corrupt-data error without a
  partial aggregate; migrations that roll back leave no partial state; only the named active
  reply can be checkpointed or finalized; terminal rollback takes statistics with it; changed-only
  child writes are preserved; future-version data falls back safely.
- Races run under the race detector; transaction rollback on error is table-driven.
- The container library is not used for SQLite and is not in `go.mod`.
- File settings, configuration and atomic writes also use temporary directories: JSON
  round-trip and legacy defaults, a failed atomic write leaving no temp file, configuration
  precedence and concurrent writes.

## testcontainers-go (planned)

`testcontainers-go` is planned for future containerized external services only and is not a
dependency yet; no containerized integration tests exist. Containers are not needed for SQLite,
file adapters or Discord fakes; use them only when a dependency cannot be meaningfully tested
with a fake or a local HTTP server and needs a containerized external service (for example a
future OpenCode or mock provider with end-to-end event streams). Rules for future containerized
tests:

- Integration-tagged files that do not run in the default test run.
- Docker required; fail explicitly when it is unavailable, with an optional explicit local skip
  flag; never rely on short mode.
- Clean up containers; pin images by tag, never latest.
- No secrets or tokens of real services; local test credentials only.
- Tests are parallelizable or explicitly isolated with unique names and ports.

The manual real-provider suite uses no containers, no Docker and no new dependencies:
[testing-integration.md](testing-integration.md).

## Secrets and keyring in tests

- The secret store precedence (process environment > keyring > `.env`, empty ignored), status
  sources and availability probe, unavailable keyring not being an error when `.env` provides a
  fallback, reference validation, and values never appearing in errors or logs:
  [ADR-0009 profiles and keyring secrets](../decisions/0009-profiles-and-secrets.md).
- Availability probing never writes; a not-found result means reachable, while a missing or
  failing backend means unavailable.
- The Windows Credential Manager smoke test runs only with an explicit manual environment flag,
  never in CI, with a unique test reference and cleanup. The non-Windows stub reports
  unavailable.
- Bridge tests assert that data objects carry only the derived read-only secret reference and no
  secret value, that profile input has no secret field, that a failed secret lookup degrades only
  that profile while list or descriptor failure still fails, and that the keyring probe is time
  bounded.

## Frontend tests

The frontend uses the built-in Node test runner in CI. Suites cover pure store and feature
modules only — settings save queue and drafts, statistics resources, reply-event reduction,
history reconciliation, voice sync, paging, reply failures, activity events and views,
activity expansion persistence, voice lifecycle and panel mode, profile selection and UI
failures. There is no DOM or React runner yet; stores, rendering and remaining pure modules are
verified by type-check, lint and build, or manually. Component tests with a lightweight runner
are planned for pure logic only. No automated browser end-to-end tests exist; mock browser checks
and the fake voice end-to-end test are additional evidence, while real providers, audio hardware,
the native desktop shell and a live user database remain unverified. Rules:
[frontend.md](frontend.md).

## What we do not test with real hardware in CI

- Real microphone, speakers, audio devices and latency (including continuous draft timing with
  real STT latency): manual smoke only; CI uses fake ports and deterministic frames/fixtures.
  Echo-cancellation hardware behavior uses synthetic fixtures plus the manual
  hardware smoke pass (P3/P6 in
  [ADR-0013 acoustic echo cancellation](../decisions/0013-echo-cancellation.md); P3/P6 pending
  before hardware acceptance) on the combined Sparse→Speex hybrid; Sparse-only trials do not
  verify it, and the echo-only criterion (no VAD speech start, no STT request) remains pending
  ([ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md) is historical,
  withdrawn by item 68). Device listing, selection and the microphone monitor use real hardware
  only in manual smoke. Criteria: [testing-voice.md](testing-voice.md).
- Real Discord gateway, voice and tokens: future manual smoke with a test bot; CI uses fakes for
  gateway, transport, Opus frames and DAVE, without real UDP packets.
- Real external model and TTS APIs: manual checks, recorded fixtures and the manual
  real-provider suite ([testing-integration.md](testing-integration.md)), never in CI; keys and
  endpoints come from the owner's untracked configuration.
- Wails UI: CI runs the frontend build, lint and pure-module tests; no browser end-to-end tests.
- Cross-platform cgo builds: build and CI follow the CGO-only contract
  ([ADR-0005 cgo audio/VAD boundary](../decisions/0005-cgo-audio-build.md)). One Windows job runs
  with CGO, MinGW-w64 GCC, Wails bindings, Node frontend checks, the provisioned ONNX Runtime,
  Go build, race tests with a 10 m timeout and the linter. The non-CGO CI job was removed;
  `CGO_ENABLED=0` and non-CGO stubs are not a supported contract. A Linux race job returns when
  moving to Linux; macOS is not a priority. ONNX, audio and Discord voice tests run where the
  libraries exist and skip otherwise; the model checksum test runs in CI.

## Commands

```bash
go test ./...                          # unit + adapter contract
go test -race ./...                    # mandatory for concurrent code
golangci-lint run                      # config .golangci.yml (unparam, modernize enabled)
CGO_ENABLED=1 go test ./adapters/aec/speexdsp/... -v
cd frontend
npm run build                          # tsc && vite build --mode production
npm run lint                           # eslint .
npm run typecheck                      # tsc --noEmit
npm test                               # node --test tests/ (pure modules, no DOM)
```

The Windows keyring smoke test and the real-provider integration suite are manual only and
never run in CI; tagged compile-only checks are used after bootstrap changes
([ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)).
`testcontainers-go` remains planned; there is no Docker integration job.

## Verification and pending gates

- A behavior is verified by naming the suite that proves it, or by recording the pending gate in
  the owning topic's verification section; do not claim coverage without evidence.
- The race detector is required for concurrent code; Go tests run with the race detector and a
  10 m timeout in CI; frontend type-check, build, lint and tests run in CI.
- Automated coverage exists for single-dialogue contracts (turn and reply domain rules, turn
  atomicity, checkpoints, terminal settlement, no-queue admission, history keyset and context
  budget, activity and speech signals, persistence, shared coordinator, voice concurrency and
  event spool, UI mappings and pure frontend modules). Real providers, audio hardware, the native
  desktop shell and a live user database are unverified; manual real-provider checks remain
  pending.
- Pending gates: AEC hardware verification P3/P6 of the combined Sparse→Speex hybrid in
  [testing-voice.md](testing-voice.md) (pending before hardware acceptance; barge-in defaults on
  per item 64; the echo-dominance gate and its diagnostics were removed by item 68); Windows
  keyring smoke is manual; component tests
  and `testcontainers-go` are planned; the real-provider suite awaits the owner's local
  configuration ([testing-integration.md](testing-integration.md)). The committed speech model
  checksum is checked in CI.
