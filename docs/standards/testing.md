# Testing

Status: Current
Scope: test levels and patterns, fakes, adapter contract tests, SQLite strategy, frontend test policy, commands
and verification rules. Voice testing and hardware gates: [testing-voice.md](testing-voice.md). Manual
real-provider suite: [testing-integration.md](testing-integration.md).

## Tools

Standard `testing`, table-driven tests, `github.com/stretchr/testify` (`require` for mandatory checks, `assert`
for additional ones), `net/http/httptest` for HTTP adapters, and SQLite tests on a temporary file without
Docker. `testcontainers-go` is planned for future containerized external services only and is not in `go.mod`.
Active versions live in the manifests (`go.mod`, `frontend/package.json` and its lockfile); dependency policy:
[libraries.md](libraries.md). Rule: business logic (domain/app) does not depend on cgo, the network, Docker
or Wails — every external dependency is substituted through ports. Adapter tests verify the port contract,
not the provider implementation.

## Pyramid

| Level | What we verify | Where | Dependencies |
|---|---|---|---|
| Unit: domain | invariants, transitions, validation, defaults | `*/domain/*_test.go` | stdlib/testify only |
| Unit: app | use cases, reply streaming, budgets, settings, voice/usage | `*/app`, `internal/audio`, `internal/voice/app` | fake ports; temp SQLite |
| Persistence | repositories, spool, migrations, schema, JSON stores, config, atomic writes | `adapters/persistence/sqlite`, `adapters/settings/file`, `internal/platform/*` | temp directory, no Docker |
| Adapter contract | protocol, streaming, errors, capabilities, validators, timeouts, keyring | `adapters/*`, `third_party/speexdsp`, `internal/platform/httpx` | `httptest.Server`, fixtures |
| UI bridge | DTO mapping, services, event payloads, error wrapping, no secrets | `internal/ui` | fake backends/emitter |
| Bootstrap wiring | registries, adapters, cgo/nocgo voice wiring, shutdown, Journal | `internal/bootstrap` | fakes; `cgo`/`!cgo` files |
| Integration (manual) | manual real-provider suite, opt-in | `internal/bootstrap/*_integration_test.go`, tag `integration` | owner config; [testing-integration.md](testing-integration.md) |
| Manual / smoke | real mic/speakers, AEC P3/P6, future Discord/OpenCode | manually, outside CI | hardware; [testing-voice.md](testing-voice.md) |

Current files, symbols and test functions are the inventory; documentation names representative packages and
symbols only.

## Table-driven tests and testify

- Multi-case behavior tests are tables of cases (`name`, input, expectation/error) run with `t.Run(tc.name, ...)`;
  `t.Parallel()` where there is no shared state. A single-scenario behavior test may be a plain `Test*` function;
  tables are still expected when a behavior has several cases.
- Check errors with `require.ErrorIs(t, err, ErrX)`; assert error messages only when they are part of the
  contract.
- Domain: test invalid transitions and boundary values (`GenerationParams` temperature 0/2/-0.1, top-p,
  max tokens, stop > 4), a single active generation, and idempotency/rejection of repeated transitions.
- Deterministic time: `time.Time` is passed to domain methods as an argument; tests use fixed values and never
  call `time.Now()` inside the domain.
- `-race` is mandatory for app services and adapters with goroutines (voice pipeline, SSE).

## Fakes and httptest

- Port fakes are hand-written structs in `_test.go` or `internal/<context>/testutil`, without mock generation;
  they expose controllable channels, results, recorded calls and errors for the port they replace.
- A `ChatStream` fake yields configured chunks/error/`io.EOF` and asserts context cancellation and `Close`.
- External boundaries are always substituted: no real network, audio hardware, keyring writes or broker
  connections in unit tests. Voice fakes, fixtures and thresholds: [testing-voice.md](testing-voice.md).
- HTTP adapters use `httptest.NewServer`; shared helpers in `internal/platform/httpx` are tested directly.
- Event contract: `internal/voice/app` parses `internal/ui/dto.go` as source (importing `ui` would be a cycle)
  and asserts every voice event kind and payload JSON field set matches the event structs.
- Secrets in tests are dummy strings; tests must not log auth headers or secret values.

## Adapter contract tests

- For every STT/TTS/LLM engine, one set of tests per port: empty/valid request, provider errors mapped to port
  sentinel errors, cancellation, closing, streaming (`Recv` until `io.EOF`, an error mid-stream), no goroutine
  leaks.
- `Descriptor()`/capabilities: non-empty `EngineID`/`Type`; declared capabilities match behavior (for example,
  `Streaming=true` really yields more than one chunk).
- Protocol fixtures: method/path/headers including auth, request bodies, SSE parsing (splits mid-line and
  mid-event, provider error chunks, `Close`/`Recv` races, errors after done ignored), WAV/PCM fixtures,
  chunked streaming, status mapping (401/403/429/5xx with secret-redacted snippets), context cancellation,
  body closing, body limits (STT 1 MiB, TTS/`omnivoice` 64 MiB, decisions 64 KiB).
- Timeouts: one-shot requests default to 180 s, streams to a 60 s idle timeout reset on chunks (overridable,
  zero disables); transport defaults are 10 s dial/TLS, 30 s keep-alive, 60 s response-header, 90 s
  idle-connection; supplied `http.Client` values are cloned without mutating the base.
- Provider-specific contracts (Jev decision JSON shape, usage, refusal, context window, arbiter outcomes,
  tool calling, param schemas) and their tests:
  [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0012 decision context budget](../decisions/0012-decision-context-budget.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md).
- Silero VAD adapter: golden speech/silence WAV fixtures (`testdata/speech.wav`) and a real ONNX Runtime
  session; the helper uses `LILY_ONNXRUNTIME_PATH` or walks upward (8 levels) from the test source and working
  directory for `third_party/onnxruntime/win-x64/<lib>` or `<lib>`, skipping when absent (`requireORT`); CI
  provisions the DLL. `assets/models/silero_vad.onnx` is 2,204,103 bytes with sha256
  `f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31` and the embedded copy matches; model and
  library resolution (`LILY_VAD_MODEL_PATH`/override/upward walk/per-user cache, `ErrModelMismatch`;
  `LILY_ONNXRUNTIME_PATH`, DLL next to the executable, working directory never searched) are unit-tested.
  Tests cover init/close idempotency, detector contract, CPU determinism, per-session independence under
  `-race`, `Reset` isolation.
- OpenCode adapter (planned, not implemented): REST/SSE fixtures with reconnect/resync will arrive with the
  future app tool; a real server only in integration/manual. No adapter tests exist now.

## SQLite: tests without testcontainers

SQLite (`modernc.org/sqlite`, pure Go) is tested locally without Docker or testcontainers:

- each test opens a temporary file in `t.TempDir()` (`:memory:` only for SQL without file pragmas) and closes
  it in `t.Cleanup`;
- goose migrations run at test start from the production embed FS; fresh creation, Down/Up
  round-trip (Down test-only), idempotency, legacy/incompatible schema rejection without touching
  the file and pre-goose schema validation are checked;
- repository tests cover dialogue turn/checkpoint/finalize/recovery, keyset history paging and
  stability under appends, invalid cursors/limits, context grouping/index use, stats/artifacts,
  usage append/global summary/paging/message-ID lookup/unattributed and event-spool behavior;
  schema and spool tests cover constraints/cascade, FIFO, eviction, clear, reopen persistence and
  concurrency; corrupt rows written by direct SQL (`PRAGMA ignore_check_constraints=ON`) yield
  `ErrCorruptData` without a partial aggregate; `dialogue_history_test.go`,
  `dialogue_context_test.go`, `dialogue_activity_test.go`, `dialogue_stats_test.go`,
  `dialogue_regressions_test.go` cover turn atomicity, current-reply-only checkpoints,
  terminal+stats rollback, recovery closing activity/tools, history bounds/stability,
  changed-only child writes, future-version fallback and corrupt data (temporary databases only);
  schema, indexes, pragmas, path policy and legacy guard: [persistence.md](../architecture/persistence.md);
- races run under `go test -race`; transaction rollback on error is table-driven;
- testcontainers-go is **not used** for SQLite and is not in `go.mod`;
- `adapters/settings/file`, `internal/platform/config` and `internal/platform/atomicfile` use `t.TempDir()`:
  JSON round-trip and legacy defaults, atomic write failure leaving no temp file, config precedence
  (`LILY_CONFIG` override), concurrent writes.

## testcontainers-go (planned)

`testcontainers-go` is planned for future containerized external services only and is not a dependency yet; no
containerized integration tests exist. Containers are not needed for SQLite, file adapters or Discord fakes;
use them only when a dependency cannot be meaningfully tested with a fake/`httptest` and needs a containerized
external service (for example a future OpenCode/HTTP service or a mock provider for end-to-end SSE). Rules for
future containerized integration tests:

- `//go:build integration` files; they do not run in `go test ./...`;
- require Docker; fail explicitly with a clear message when it is unavailable; an explicit local skip flag is
  allowed (no test implements `testing.Short()`);
- clean up via `testcontainers.CleanupContainer(t, c)` (or `defer Terminate`), pin images by tag (never
  `latest`);
- no secrets or tokens of real services; local/test credentials only;
- tests are parallelizable or explicitly isolated (unique names/ports).

The manual real-provider suite uses no containers, no Docker and no new dependencies:
[testing-integration.md](testing-integration.md).

## Secrets and keyring in tests

- `platform/secrets.Store` precedence (`process env > keyring > .env`, empty ignored), status sources and
  `keyringAvailable`, unavailable keyring not an error with `.env` fallback, ref validation, values never in
  errors/logs: [ADR-0009 profiles and keyring secrets](../decisions/0009-profiles-and-secrets.md).
- `KeyringAvailable` probe (`LILY_KEYRING_PROBE`): `ErrNotFound` means reachable; nil backend, unavailable or
  another error means false; the probe never writes.
- Windows Credential Manager smoke test is skipped unless `LILY_KEYRING_SMOKE=1` is set manually; it never runs
  in CI, uses a unique `LILY_TEST_<nano>` ref and cleans up. The non-Windows stub returns `ErrUnavailable`.
- Bridge tests assert DTOs carry only the derived read-only `secretRef` and no secret value, `ProfileInput`
  has no secret field, a failed secret lookup degrades per-profile status while list/descriptor failure
  still fails, and the snapshot keyring probe has a 2 s bound.

## Frontend tests

The frontend uses the built-in Node runner: `npm test` → `node --test tests/`, run in CI. Suites cover pure
store/feature modules only (settings save queue and draft, stats resource, reply-event reducer,
history reconciliation and voice sync, page window, reply failures, reply activity events/view,
`messageActivity`, `replyActivity` (covering `activityModel`), `activityExpansion` persistence,
voice lifecycle/panel mode, profile switch/selector, UI failures). 211 tests passed on 2026-12-30. There is
no DOM/React runner and no Vitest yet;
most stores, rendering and remaining pure modules
are verified by typecheck, lint and build, or manually. Vitest and component tests are planned, pure logic
only. No automated browser e2e tests exist in the MVP; mock browser checks and the fake voice
end-to-end test (`internal/bootstrap/speech_flow_e2e_test.go`) are additional evidence, and real
providers, audio hardware, the native desktop shell and a live/user database remain unverified. Rules:
[frontend.md](frontend.md).

## What we do not test with real hardware in CI

- Real microphone, speakers, malgo devices and audio latency: manual smoke only; CI uses fake ports and WAV
  fixtures. AEC hardware behavior uses synthetic fixtures plus the manual hardware smoke pass (P3/P6 in
  [ADR-0013 acoustic echo cancellation](../decisions/0013-echo-cancellation.md), including
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md) Shadow-only observations/counters; P3/P6 pending
  before hardware acceptance) on the combined Sparse→Speex hybrid; Sparse-only trials do not verify
  it. Device listing/selection and the microphone monitor use real hardware
  only in manual smoke (`TestDeviceSmoke` skips without devices). Criteria: [testing-voice.md](testing-voice.md).
- Real Discord gateway/voice and tokens: planned; future manual smoke with a test bot, CI uses fakes for
  gateway/transport, Opus frames and DAVE, without real UDP packets.
- Real external OpenAI/OpenCode/`omnivoice` APIs: manual checks, recorded fixtures and the manual real-provider
  suite ([testing-integration.md](testing-integration.md)), never in CI; keys and endpoints come from the
  owner's untracked `local/integration.json`.
- Wails UI: CI checks frontend build, lint and the pure-module `node:test` suite; no browser e2e tests.
- Cross-platform cgo builds: [ADR-0005 cgo audio/VAD boundary](../decisions/0005-cgo-audio-build.md) defines the CGO-only contract.
  One Windows job `windows-cgo` (`Build & test (Windows, cgo)`, timeout 30 min) runs `CGO_ENABLED=1`,
  MinGW-w64 GCC, Wails CLI v3.1.0 bindings, Node 26 `npm ci`/`build`/`lint`/`test`, the provisioned ONNX
  Runtime `1.31.1` DLL (`LILY_ONNXRUNTIME_PATH`), `go build ./...`, `go test -race -timeout 10m ./...` and
  golangci-lint v2.16.0. `windows-nocgo` was removed; `CGO_ENABLED=0` and `!cgo` stubs are not a supported
  contract. A Linux `go test -race` job returns when moving to Linux; macOS is not a priority. ONNX/audio/
  Discord voice tests run where the libraries exist, otherwise skip; the model checksum test runs in CI.

## Commands

```bash
go test ./...                          # unit + adapter contract
go test -race ./...                    # mandatory for concurrent code
golangci-lint run                      # config .golangci.yml
go test . -run TestVADModel            # model size/sha256 (no cgo/ONNX)
CGO_ENABLED=1 go test ./adapters/aec/speexdsp/... -v
cd frontend
npm run build                          # tsc && vite build --mode production
npm run lint                           # eslint .
npm run typecheck                      # tsc --noEmit
npm test                               # node --test tests/ (pure modules, no DOM)
```

Manual, never in CI: `LILY_KEYRING_SMOKE=1 go test ./adapters/secrets/keyring/... -run TestWindowsKeyringSmoke -v`.

The real-provider integration suite (`go test -tags integration ...` in `internal/bootstrap`,
[ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)) is manual only and never runs in CI; without
a config file every test skips; tagged compile-only checks (`go test -tags integration -run '^$'`)
are used after bootstrap changes. `testcontainers-go` remains planned for future containerized
external services; there is no Docker integration job.

## Verification and pending gates

- A behavior is verified by naming the test or suite that proves it, or by recording the pending gate in the
  owning topic's verification section; do not claim coverage without a pointer.
- `-race` is required for concurrent code; Go tests run with `-race -timeout 10m` in CI; frontend `typecheck`,
  `build`, `lint` and `test` run in CI.
- Single-dialogue contract coverage ([ADR-0028](../decisions/0028-one-lily-one-history.md),
  [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)):
  domain-turns/replies/messages `internal/conversation/domain/{turn_reply,message,activity,toolcalls}_test.go`;
  app turn atomicity, checkpoints, terminal settlement, no-queue, history keyset/context budget,
  activity/speech `internal/conversation/app/{service,service_test,history_pages,budget,`
  `activity_budget,stream_events,speech_signals}_test.go`; persistence
  `adapters/persistence/sqlite/{db,dialogue_repository,dialogue_history,dialogue_context,`
  `dialogue_activity,dialogue_stats,dialogue_regressions,usage_repository,event_spool}_test.go`;
  shared coordinator/renderer/fallback `internal/bootstrap/{turn_coordinator_test,`
  `turn_coordinator_voice_race_test,single_dialogue_sqlite_e2e_test,voice_fallback_cgo_test,`
  `speech_flow_e2e_test}.go`; voice text/STT concurrency and spool
  `internal/voice/app/{text_concurrency,send_barrier,voice,event_queue,event_contract,`
  `speech_policy,speech_policy_flow,activity_live}_test.go`; UI
  `internal/ui/{activity,usage,chat,voice}_test.go`; frontend
  `activityEvents`, `activityView`, `messageActivity`, `replyActivity`, `activityExpansion`,
  `chatStoreVoiceSync`, `pageWindow`, `statsResource`, `voiceLifecycle`, `voicePanelMode`.
  Real providers (distinct-channel, channel-less, multi-round tool callers), audio hardware, the
  native desktop shell and a live/user database are unverified; manual real-provider checks remain
  pending.
- Pending gates: AEC hardware verification P3/P6 of the combined Sparse→Speex hybrid in
  [testing-voice.md](testing-voice.md) (pending before hardware acceptance; echo-gate Enforce
  unavailable; `bargeIn` defaults on per item 64); Windows keyring smoke is manual; Vitest/component tests and
  testcontainers-go are planned; the real-provider suite awaits the owner's local config
  ([testing-integration.md](testing-integration.md)). `assets_test.go` checks the committed VAD model
  checksum in CI.
