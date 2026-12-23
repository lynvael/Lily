# Testing

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

Tools: standard `testing`, table-driven tests, `github.com/stretchr/testify` (`require` for mandatory checks, `assert` for additional ones), `net/http/httptest` for HTTP adapters, SQLite tests on a temporary file (no Docker), `testcontainers-go` v0.45.0 (Docker) only for external services. Versions — [libraries.md](libraries.md).

## Pyramid

| Level | What we test | Where | Dependencies |
|---|---|---|---|
| Unit: domain | Invariants and transitions of `Conversation`, `VoiceSession`, `Settings`, `ChannelBinding`; value objects and errors | `*/domain/*_test.go` | None; stdlib/testify only |
| Unit: app | Use cases, `ReplyStream`, the VAD segmenter, `SentenceSplitter`, the resampler | `*/app`, `internal/audio` | Fake ports; repositories — fakes or SQLite on a temp file |
| Persistence (SQLite) | `ConversationRepository`/`ChannelBindingRepository`, goose migrations, binding uniqueness, `List` order | `adapters/persistence/sqlite/*_test.go` | Temporary file (`t.TempDir()`), no Docker; migrations are applied at test start |
| Adapter contract | Request/response mapping, streaming, provider errors, capabilities | `adapters/<kind>/<engine>/*_test.go` | `httptest.Server`, fixtures; no network |
| Integration | Real external services (OpenCode/mocks) in containers/processes | `*_integration_test.go`, build tag `integration` | Docker (testcontainers-go), optionally OpenCode; ONNX Runtime (if installed) — local smoke |
| Manual / smoke | A real microphone/speakers, the Discord bot and voice, a live OpenCode | manually | Outside CI |

Rule: business logic (domain/app) does not depend on cgo, the network, Docker or Wails — all external dependencies are substituted through ports. Adapter tests verify the port contract, not the provider implementation.

## Table-driven tests and testify

- Every behavior test is a table of cases (`name`, input, expectation/error) + `t.Run(tc.name, ...)`; `t.Parallel()` where there is no shared state.
- We check errors via `require.ErrorIs(t, err, ErrX)`; messages — only if they are part of the contract.
- Domain: tests for invalid transitions and boundary values of `GenerationParams` (temperature 0/2/-0.1, top-p, max tokens, stop > 4), for a single active generation, for idempotency/rejection of repeated transitions.
- Deterministic time: `time.Time` is passed as an argument to domain methods; in tests — fixed values, no `time.Now()` inside the domain.
- `-race` is mandatory for app services and adapters with goroutines (voice pipeline, SSE).

Style example:

```go
func TestGenerationParamsValidate(t *testing.T) {
    tests := []struct {
        name    string
        params  domain.GenerationParams
        wantErr error
    }{
        {name: "defaults", params: domain.DefaultGenerationParams(), wantErr: nil},
        {name: "temperature too high", params: domain.GenerationParams{Temperature: 3, TopP: 1, MaxTokens: 1}, wantErr: domain.ErrInvalidGenerationParams},
    }
    for _, tc := range tests {
        t.Run(tc.name, func(t *testing.T) {
            err := tc.params.Validate()
            if tc.wantErr != nil {
                require.ErrorIs(t, err, tc.wantErr)
                return
            }
            require.NoError(t, err)
        })
    }
}
```

## Fakes and httptest

- Port fakes — hand-written structs in `_test.go` (or `internal/<context>/testutil`), without mock generation; for `ChatModel`/`Transcriber`/`Synthesizer`/`VoiceActivityDetector`/`AudioInput`/`AudioOutput` — with controllable channels and errors.
- A `ChatStream` fake yields the given chunks/error/`io.EOF` and checks context cancellation and the `Close` call.
- The audio pipeline is tested with a fake VAD (a given sequence of probabilities), fake input/output (WAV/buffers) and a deterministic clock; real microphones/speakers are not used.
- HTTP adapters (OpenAI-compatible LLM/STT/TTS, OpenCode, `omnivoice` TTS): `httptest.NewServer`; we check the method/path/headers (including auth), the request body, SSE parsing (including chunk splits in the middle of a line/event), audio responses (WAV/PCM fixtures for `omnivoice`), retries/status errors (401/429/5xx), context cancellation, body closing. SSE/REST fixtures — in `testdata/`; for OpenCode, capture golden responses from the test server.
- Discord: without a real gateway — a fake transport/event handlers, table-driven tests for mapping, the allowlist, text splitting, errors; REST wrappers — `httptest`/an injectable client. Voice — a fake `OpusFrameReceiver`/`OpusFrameProvider` and a fake DAVE layer, without real UDP packets; separately — an `opus-go` encode/decode roundtrip and 48↔16 kHz resampling.
- Secrets in tests — dummy strings; tests must not log auth headers.

## Adapter contract tests

- For every STT/TTS/LLM engine — one set of tests per port: an empty/valid request, provider errors → port sentinel errors, cancellation, closing, streaming (`Recv` until `io.EOF`, an error in the middle of a stream), no goroutine leaks.
- `Descriptor()`/capabilities: we check that the declared `EngineID`/`Type` are not empty and that the capabilities values match the adapter's behavior (for example, `Streaming=true` really yields >1 chunk when streaming).
- For the Silero VAD adapter: a golden test on WAV fixtures (silence/speech) with a probability threshold; if the ONNX Runtime library is unavailable — `t.Skip("onnxruntime shared library not found")`; determinism on CPU.
- OpenCode adapter: REST/SSE fixtures + checking reconnect and resync logic; a real server — only in integration/manual.

## SQLite: tests without testcontainers

SQLite (`modernc.org/sqlite`, pure Go) is tested locally, without Docker and testcontainers:
- each test opens a DB on a temporary file in `t.TempDir()` (or `:memory:` only for unit checks of SQL without file pragmas); the connection is closed in `t.Cleanup`;
- goose migrations are applied at test start with the same embed FS as in production; upgrade from scratch and idempotency of a repeated run are checked;
- schema, indexes, pragmas and the DB path — [persistence.md](../architecture/persistence.md); repository tests check aggregate mapping, `(channel, external_ref)` uniqueness, `List` order and errors (`ErrNotFound`);
- races/concurrent access — `go test -race`; transactions and rollback on error — with table-driven tests;
- testcontainers-go is **not used** for SQLite.

## testcontainers-go

When to use: only if the dependency cannot be meaningfully tested with a fake/httptest — a real external service, for example an OpenCode server (given a reproducible image) or a containerized provider mock for end-to-end SSE. Containers are not needed for SQLite, file adapters and Discord fakes.

Rules:
- Integration tests — separate files with `//go:build integration`; they do not run in the normal `go test ./...`.
- They require Docker; if Docker is unavailable, the test must fail explicitly with a clear message (CI has Docker), locally `testing.Short()`/skipping by a flag is allowed.
- Containers are started in `TestMain` or in the test, cleaned up via `testcontainers.CleanupContainer(t, c)` (or `defer Terminate`), images are pinned by tags (not `latest`).
- No secrets/tokens of real services in integration tests; only local/test credentials.
- Tests must be parallelizable or explicitly isolated (unique names/ports).

## What we do not test with real hardware in CI

- A real microphone and speakers, malgo devices, audio latency — only manual smoke on desktop; in CI — fake ports and WAV fixtures.
- A real Discord gateway/voice and tokens — only manual smoke with a test bot; in CI — a fake gateway/transport, voice — fake `OpusFrameReceiver`/`OpusFrameProvider` without a real gateway/DAVE.
- Real external OpenAI/OpenCode/`omnivoice` APIs — only manual checks/recorded fixtures; keys are not used in CI.
- UI (the Wails window) — in CI we check the build (`wails3 build`/`go build`) and, if present, tests of pure frontend functions; there are no browser e2e tests in the MVP (more — [frontend.md](frontend.md)).
- Cross-platform cgo builds — separate CI jobs: currently CI is Windows-only (lint, build, `go test` without `-race`; Windows — MinGW, `onnxruntime.dll`, `libdave` for Discord voice); a Linux job with `go test -race` will return when we move to Linux (GTK4/WebKitGTK, `libdave_install.sh`); macOS is not a priority. ONNX/audio/Discord voice tests run on the platform where the libraries are present, otherwise skip.

## Commands

```bash
go test ./...                          # unit + adapter contract (cgo-dependent tests skipped when lib is missing)
go test -race ./...                    # mandatory run for concurrent code
go test -short ./...                   # quick local run
go test -tags integration ./...        # integration (Docker/testcontainers)
go test -tags integration -run TestOpenCode -v ./adapters/integrations/opencode/...
go test ./internal/voice/... -run TestSegmenter -v
go build -tags server ./cmd/lily       # server build (no GUI)
golangci-lint run                      # config .golangci.yml
```

The CI pipeline (`.github/workflows/ci.yml`) ideally: `go test -race ./...`, desktop/server build, linter, integration tests — as a separate job with Docker. Concrete CI steps are not pinned in this document.
