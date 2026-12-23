# Testing

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

Tools: standard `testing`, table-driven tests, `github.com/stretchr/testify` (`require` for mandatory checks, `assert` for additional ones), `net/http/httptest` for HTTP adapters, SQLite tests on a temporary file (no Docker). `testcontainers-go` (Docker) is **planned** for future external-service integration tests; it is not in `go.mod` yet. Versions — [libraries.md](libraries.md).

## Pyramid

| Level | What we test | Where | Dependencies |
|---|---|---|---|
| Unit: domain | Invariants and transitions of `Conversation` (incl. startup `FailAssistantReply` from `pending`/`streaming`), `VoiceSession` (mic flag, barge-in `arbitrating`, decisions), `Settings` (`bargeIn`, defaults materialization on restore, partial patch via `settings/app`), planned `ChannelBinding`; value objects and errors | `*/domain/*_test.go` | None; stdlib/testify only |
| Unit: app | Use cases, `ReplyStream` close/backpressure contract, startup recovery (`RecoverInterruptedGenerations`), single tool registry + tool loop (`create_conversation`, `ToolResult.Events`), `InterruptionArbiter` decisions/fallback, voice pipeline (turn/playback with negotiated `Info()`, barge-in, deferred failures), event spool policy + codec, VAD segmenter, `SentenceSplitter`, resampler, WAV, settings partial patch | `*/app`, `internal/audio`, `internal/voice/app/*_test.go` | Fake ports (incl. `Dialogue`, `EventSpool`, `ToolRegistry`, `InterruptionArbiter`, `AudioPreferences`, audio I/O with `Info()`, VAD factory); repositories — fakes or SQLite on a temp file |
| Persistence (SQLite) | `ConversationRepository`, `EventSpool`, goose migrations, schema constraints (`channel_bindings` included), `List` order; `ChannelBindingRepository` planned | `adapters/persistence/sqlite/*_test.go` | Temporary file (`t.TempDir()`), no Docker; migrations are applied at test start |
| Adapter contract | Request/response mapping, streaming (SSE provider error chunks, Close/Recv races), provider errors, capabilities, HTTP client `WithTimeout` cloning, negotiated playback `Info()` | `adapters/<kind>/<engine>/*_test.go` | `httptest.Server`, fixtures; no network |
| UI bridge | DTO mapping, `ChatService`/`SettingsService`/`VoiceService` and `VoiceEventSink` events (incl. `VoiceConversationCreated` → `conversation.created`) | `internal/ui/*_test.go` | Fake backends/emitter |
| Bootstrap wiring | Voice wiring with/without cgo, ONNX failure fallback, settings adapters, registries, dialogue adapter, spool clear | `internal/bootstrap/*_test.go` | Fakes; `voice_cgo_test.go` (`cgo`) / `voice_nocgo_test.go` (`!cgo`) |
| Integration | Planned: real external services in containers/processes (future OpenCode/HTTP services) | planned `*_integration_test.go`, build tag `integration`; **none exist in the repository yet** | Planned Docker (testcontainers-go); ONNX Runtime if installed — local smoke; model checksum test runs without ONNX |
| Manual / smoke | A real microphone/speakers (malgo), the future Discord bot and voice, the future OpenCode tool | manually | Outside CI |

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

- Port fakes — hand-written structs in `_test.go` (or `internal/<context>/testutil`), without mock generation; for `ChatModel`/`Transcriber`/`Synthesizer`/`VoiceActivityDetector`/`AudioInput`/`AudioOutput`/`InterruptionArbiter`/`AudioPreferences`/`ToolRegistry`/`Dialogue`/`EventSpool` — with controllable channels, results and errors. Fake `AudioOutput` streams report a configurable negotiated `PlaybackInfo`.
- A `ChatStream` fake yields the given chunks/error/`io.EOF` and checks context cancellation and the `Close` call.
- The audio pipeline is tested with a fake VAD (a given sequence of probabilities), fake input/output (WAV/buffers) and a deterministic clock; real microphones/speakers are not used. Fake `VoiceActivityDetectorFactory` yields fake detectors per call; tests verify that two sessions get independent detectors and that `Reset` on one does not affect the other. Segmenter and `SentenceSplitter` are table-driven tests in `internal/voice/app` (gated frames, `StartedAt` from processed-frame time, empty LLM reply → `ReplyFailed`, `SpeakingFailed` → `listening`/`idle`).
- `internal/audio` unit tests: resampler quality/alias-suppression fixtures (48→16, 44.1→16, 32→16, passband/harmonics), streaming chunks vs single-pass bit-exact equality, latency/tail bounds, `Flush` partial group/size behavior, channel downmix/upmix and framing; WAV decode/encode with the 8000..384000 Hz range and `ErrInvalidWAV`/`ErrUnsupportedWAV`/`ErrInvalidSampleRate` cases ([resampler_test.go](../../internal/audio/resampler_test.go), [wav_test.go](../../internal/audio/wav_test.go)).
- Mic/barge-in: `DisableMic` never cancels reply/playback (state keeps `thinking`/`speaking`, then `idle`); `DisableMic` during normal capturing/transcribing discards the unsent phrase, while during barge-in capturing/transcribing/arbitrating it returns to `speaking`; `DisableMic` while already off is a no-op; repeated `EnableMic` with the same `conversationID` is an idempotent no-op, with a different `conversationID` switches the target (in-flight reply stays in origin, an in-flight capture/STT/arbiter attempt is not cancelled, pending queue cleared, VAD/segmenter reset, `voice.state` emitted with new `conversationId`); barge-in `SpeechDiscarded`/`TranscriptionFailed` returns to `speaking`; `bargeIn=false` drops frames during `speaking`; `bargeIn=true` transitions `speaking → capturing → transcribing`; `Interrupted` is not entered without an active turn/playback; arbiter disabled/error/timeout/invalid JSON → immediate `yield`; decision table (`yield` cancels both contexts, `continue` keeps both and queues the phrase with a transient `Directive`, `retort` cancels both, records the retort via `RecordAssistantMessage`, speaks it, then processes the phrase); pending queue cleared on `DisableMic` (bounded to 4); arbiter timeout via a cancelled context; a reply/playback failure during `capturing`/`transcribing`/`arbitrating` is deferred until the decision and then applied/settled (`deferred_test.go`, `reply_events_test.go`).
- ReplyStream/reply settlement: `CloseWithoutReadingReleasesConversation` — a caller that closes without draining no longer blocks the next generation (emit is non-blocking after close/cancel, lock releases); `CloseWithReadingDeliversTerminal` — `Recv` still yields the terminal `ReplyCancelled`/`ReplyFailed` then `io.EOF`; `CancelWhileEmitBlocked` via `Close` and `CancelGeneration`; `CloseDropsNonTerminalWhenFull` — after close the buffer (8) keeps terminal events by replacing the oldest; internal test guards `eventBufferSize`; `voice/app` still drains on `yield`/`retort`; `RecordAssistantMessage` rejects empty text and active generation (`ErrGenerationInProgress`), creates a completed assistant message without a user message; `AudioPreferences.TTSVoice` maps to `SynthesizeRequest.Voice` (empty leaves it empty), `PlaybackVolume` initializes `VoiceStatus.Volume` and live `SetVolume` is not overwritten by a stale settings read.
- Startup recovery: `RecoverInterruptedGenerations` marks `pending` and `streaming` assistant messages `failed` with reason `"interrupted by restart"` and saves them, leaves completed conversations untouched; a list error is returned; a corrupt/unsaveable conversation is logged and skipped while others recover.
- Settings: `NewSettings` materializes default generation params; `RestoreSettings` materializes defaults for an empty `LLMProfile` with zero params and validates custom params/volume/voice; `UpdateDefaultModelPatch` starts from `DefaultGenerationParams()`, nil fields fall back to defaults, explicit zeros are preserved, `Stop: []string{}` overrides defaults; validation/profile lookup/save errors; app state is committed only after a successful save (save failure preserves the previous state); legacy settings-file defaults tests.
- Tools registry/events: `NewService` builds the registry once (built-in `create_conversation` + optional `WithTools` overlay; custom tool shadows built-in); `ToolResult.Events` are emitted on the active stream and terminal kinds (`done`/`failed`/`cancelled`) are filtered with a warning; tool loop tests cover mixed content, cancellation between rounds and during `Execute`, unfinished tool-call EOF → `ReplyFailed`, round limit.
- Voice event spool & playback negotiated: codec round-trip for all 8 event types and decode errors (bad version/kind/data); `isPriorityEvent` classification (`VoiceStateEvent`, terminal reply events); memory/spill/overflow at 256/768/1024; priority eviction from memory, from spill, then oldest overall; FIFO order on refill; spool errors with throttling; `nil` spool memory-only fallback; concurrent enqueue/drain; final shutdown drain includes spill; `PlaybackUsesNegotiatedInfo` (converted clip matches `audio.ToPlayback` to the negotiated rate/channels while the request stays 48 kHz stereo) and `PlaybackRejectsInvalidNegotiatedInfo` (invalid rate/channels → playback failure, stream closed, no samples written); malgo `NegotiatedPlaybackInfo`/`PlaybackStream.Info` and queue sizing by actual format; SQLite event spool tests (`event_spool_test.go`): FIFO/`Len`, `EvictOldestNonPriority`, `Clear`, persistence across reopen, concurrent access under `-race`, schema constraints.
- Voice pipeline behavior (`internal/voice/app`: `service_test.go`, `segmenter_test.go`, `sentence_test.go`, `bargein_test.go`, `bargein_more_test.go`, `deferred_test.go`, `failures_test.go`, `reply_events_test.go`, `advanced_test.go`): state machine integration with fake ports (capture/VAD/STT/LLM/TTS/playback/arbiter), first-phrase-then-`OpenPlayback` ordering, playback stream/synthesizer closed before `SpeakingFinished`/pending start, desired playback request default 48 kHz/2 and `WithPlaybackFormat` only changing the request, negotiated `PlaybackStream.Info()` conversion and invalid-info rejection, default `BargeInTimeout`/`WithArbiterTimeout`, segmenter validation (`NegThreshold > 0` and `< Threshold`, `MaxSegmentDuration >= FrameSize`) and exit-frame tail (`tail = max(SpeechPad, exitFrameSamples)`), `StartedAt` timeline and `Reset`, capture buffer overflow drops, event queue bound (256 memory, spill/priority policy when a spool is present; memory-only fallback with oldest `voice.state` dropped when `nil`) and panicking sink isolation, `Stop` idempotency and goroutine-leak checks (`-race`), reply events for voice turns (`reply.delta`/`done`/`failed`/`cancelled`, retort `done` with recorded message ID, playback failure after `done` surfaces only via `voice.state` error, `VoiceConversationCreated` → `conversation.created`). `internal/ui/voice_service_test.go` and `services_test.go` cover the `VoiceService` DTO/method mapping and `VoiceEventSink` → Wails event payloads (including `reply.*` for voice turns and `VoiceConversationCreated` → `conversation.created`). `internal/bootstrap/voice_test.go`, `voice_cgo_test.go` (ONNX Runtime path pointed at a missing file → `available=false`, `EnableMic` returns `ErrUnavailable`), `voice_nocgo_test.go`, `dialogue_test.go` (conversation/app → `voice/ports.Dialogue` ID/event/error mapping, `Messages` limit/existence semantics, `ErrDialogueNotFound`) and `voice_spool_test.go` (spool cleared at startup, warning on clear failure) cover the bootstrap wiring; `assets_test.go` at the repository root checks the embedded and committed model checksum in both CI jobs.
- App tools: `create_conversation` creates a conversation, emits `ReplyConversationCreated` (`conversation.created` on the UI boundary) and returns the result to the model; invalid arguments — `null` title, non-string title (number/bool), overlong title, invalid JSON, empty arguments — produce an error tool result and create no conversation; tool loop accumulates `ToolCallDelta` by index (multiple calls/indices), returns error tool results for unknown tool/invalid args/tool error, stops after max 4 rounds with `ReplyFailed`; mixed content (`TextDelta` in a tool-call round) stays in the same assistant message — deltas are emitted and persisted in order and the next request carries the round text as the tool-call message `Content`; cancellation between rounds (`Close`/`CancelGeneration`) and during tool `Execute` gives `ReplyCancelled`, closes the round stream, opens no follow-up round and cancels the tool context; an unfinished tool-call EOF (fragments without `FinishToolCalls`) gives `ReplyFailed`, executes no tool and marks the message `failed`; intermediate tool messages are not persisted in the aggregate or SQLite; `Directive` is applied to the system prompt for one turn only ([tools_test.go](../../internal/conversation/app/tools_test.go), [service_test.go](../../internal/conversation/app/service_test.go)).
- `conversation.created` UI mapping: the `ChatService` reply pump maps `ReplyConversationCreated` to the Wails event `conversation.created` with payload `{conversationId, title}` ([services_test.go](../../internal/ui/services_test.go)).
- HTTP adapters currently implemented (OpenAI-compatible LLM/STT/TTS, `omnivoice` TTS): `httptest.NewServer`; we check the method/path/headers (including auth), the request body, SSE parsing (including chunk splits in the middle of a line/event, provider error chunks in SSE, Close/Recv races, error after done ignored), audio responses (WAV fixtures for `omnivoice` and `openai` TTS; no PCM in the first slice), retries/status errors (401/429/5xx), context cancellation, body closing; `WithTimeout` preserves a supplied `http.Client` (clones/copies the transport/timeout without mutating the base client) and handles a nil client. The OpenCode adapter is planned (not implemented); its REST/SSE fixtures will be added with it.
- OpenAI LLM tool calling: `tools`/`tool_choice` sent only when tools exist; streamed `delta.tool_calls` (split arguments across chunks, multiple calls/indices) mapped to `ChatChunk.ToolCalls`; `FinishToolCalls`; `RoleTool` serialized with only `role`/`tool_call_id`/`content` (`Name` is not sent); provider error/unsupported tools mapped to sentinels.
- Arbiter adapter: strict JSON parsing of `yield`/`continue`/`retort` with `emotion`/`style`/`retort`, field truncation/response-size caps, input JSON fields `context`/`currentReply`/`userPhrase` truncated, invalid JSON/missing `retort`/provider error/timeout propagated as error (voice/app falls back to yield).
- `openai` STT/TTS contract: `model` required (`ErrInvalidRequest` when empty); STT language resolution (request → `params.language` → omitted, normalized), `prompt` forwarded only if non-empty, `response_format=json`, `Transcript.Language=""`; TTS `voice` resolution (request → profile → `alloy`), `response_format=wav`, `instructions` forwarded only if set, `speed` outside 0.25–4.0 → `ErrInvalidRequest`; `omnivoice` endpoint without `/v1` (request goes to `{endpoint}/v1/audio/speech`), `pcm` rejected with `ErrUnsupportedCapability`, `steps` alias/`num_step` precedence, `duration` range validation.
- Discord (planned, not implemented): without a real gateway — a fake transport/event handlers, table-driven tests for mapping, the allowlist, text splitting, errors; REST wrappers — `httptest`/an injectable client. Voice — a fake `OpusFrameReceiver`/`OpusFrameProvider` and a fake DAVE layer, without real UDP packets; separately — an `opus-go` encode/decode roundtrip and 48↔16 kHz resampling.
- Secrets in tests — dummy strings; tests must not log auth headers.

## Adapter contract tests

- For every STT/TTS/LLM engine — one set of tests per port: an empty/valid request, provider errors → port sentinel errors, cancellation, closing, streaming (`Recv` until `io.EOF`, an error in the middle of a stream), no goroutine leaks.
- `Descriptor()`/capabilities: we check that the declared `EngineID`/`Type` are not empty and that the capabilities values match the adapter's behavior (for example, `Streaming=true` really yields >1 chunk when streaming).
- For the Silero VAD adapter: a golden/speech test on WAV fixtures (`testdata/speech.wav`, silence/speech) with a probability threshold and a real model/session run; the tests need the real `onnxruntime.dll` — the test helper finds it through `LILY_ONNXRUNTIME_PATH` (set by CI `windows-cgo`) or the repository `third_party/onnxruntime/win-x64/` / executable-directory probes; when the library cannot be found locally they skip (`requireORT`), while in `windows-cgo` the DLL is provisioned and the real tests run. Real VAD tests cover environment init/close idempotency, detector contract, determinism and per-session independence/concurrent sessions; determinism on CPU. A model file test (no ONNX Runtime needed) verifies `assets/models/silero_vad.onnx` size 2,204,103 bytes and sha256 `f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31`, and that the embedded copy matches; a factory test verifies per-session detectors (independent state, `Reset`, idempotent `Close`) and, when the library is present, creates two sessions concurrently under `-race` without sharing state. Model resolution (`LILY_VAD_MODEL_PATH` override, repository file, embedded copy materialized to the per-user cache with serialized concurrent materialization (`TestMaterializeEmbeddedModelConcurrent`), cache write failure, size/checksum mismatch → `ErrModelMismatch`) and library resolution (`LILY_ONNXRUNTIME_PATH`, explicit argument, executable directory, working directory ignored) are covered without a live ONNX environment.
- OpenCode adapter (planned, not implemented): REST/SSE fixtures + reconnect/resync logic will be added with the future app tool; a real server — only in integration/manual. The external-turn API was removed, so no adapter tests exist now.

## SQLite: tests without testcontainers

SQLite (`modernc.org/sqlite`, pure Go) is tested locally, without Docker and testcontainers:
- each test opens a DB on a temporary file in `t.TempDir()` (or `:memory:` only for unit checks of SQL without file pragmas); the connection is closed in `t.Cleanup`;
- goose migrations are applied at test start with the same embed FS as in production; upgrade from scratch (applied versions 1 and 2), down-all (`DownTo(0)`) → up and idempotency of a repeated run are checked;
- schema, indexes, pragmas and the DB path — [persistence.md](../architecture/persistence.md); repository tests check aggregate mapping, `List` order and errors (`ErrNotFound`); schema tests cover `channel_bindings` constraints and cascade; event-spool tests check FIFO, eviction, clear, persistence across reopen, concurrency and schema constraints;
- races/concurrent access — `go test -race`; transactions and rollback on error — with table-driven tests;
- testcontainers-go is **not used** for SQLite, and it is not in `go.mod` yet.

## testcontainers-go (planned)

`testcontainers-go` is planned for future integration tests and is not a dependency yet; there are **no** integration test files (`*_integration_test.go`) in the repository.

When to use (later): only if the dependency cannot be meaningfully tested with a fake/httptest — a real external service, for example a future OpenCode/HTTP service or a containerized provider mock for end-to-end SSE. Containers are not needed for SQLite, file adapters and Discord fakes.

Rules (for when integration tests are added):
- Integration tests — separate files with `//go:build integration`; they do not run in the normal `go test ./...`.
- They require Docker; if Docker is unavailable, the test must fail explicitly with a clear message (CI has Docker), locally `testing.Short()`/skipping by a flag is allowed.
- Containers are started in `TestMain` or in the test, cleaned up via `testcontainers.CleanupContainer(t, c)` (or `defer Terminate`), images are pinned by tags (not `latest`).
- No secrets/tokens of real services in integration tests; only local/test credentials.
- Tests must be parallelizable or explicitly isolated (unique names/ports).

## What we do not test with real hardware in CI

- A real microphone and speakers, malgo devices, audio latency — only manual smoke on desktop; in CI — fake ports and WAV fixtures.
- A real Discord gateway/voice and tokens — the Discord integration is planned, not implemented; future manual smoke with a test bot, in CI — a fake gateway/transport and fake `OpusFrameReceiver`/`OpusFrameProvider`.
- Real external OpenAI/OpenCode/`omnivoice` APIs — only manual checks/recorded fixtures; keys are not used in CI.
- UI (the Wails window) — in CI we check the frontend build (`npm run build`) and lint (`npm run lint`), and pure frontend tests when they exist; there are no browser e2e tests in the MVP (more — [frontend.md](frontend.md)).
- Cross-platform cgo builds — [ADR-0005](../decisions/0005-cgo-audio-build.md): the workflow runs two Windows CI jobs plus a future Linux job: `windows-nocgo` runs without a C compiler/ONNX Runtime (bindings, frontend `npm ci` + `npm run build`, `npm run lint`, Go `golangci-lint`, `go build ./...`, `go test ./...` without `-race`); `windows-cgo` runs with the MinGW-w64 toolchain (the image's `C:\mingw64\bin`, falling back to MSYS2 `ucrt64`/`mingw64` in `PATH`), ONNX Runtime zip `onnxruntime-win-x64-1.31.1.zip` downloaded/extracted with a version-keyed cache and `LILY_ONNXRUNTIME_PATH` set, `CGO_ENABLED=1`, `go test -race ./...`, `go build ./...`, `golangci-lint` with cgo; frontend build is repeated there, frontend lint is not duplicated. A Linux job with `go test -race` will return when we move to Linux (GTK4/WebKitGTK, `libdave_install.sh`); macOS is not a priority. ONNX/audio/Discord voice tests run on the platform where the libraries are present, otherwise skip; the model size/checksum test runs in every job.

## Commands

```bash
go test ./...                          # unit + adapter contract (cgo-dependent tests skipped when lib is missing locally)
go test -race ./...                    # mandatory run for concurrent code
go test -short ./...                   # quick local run
go test ./internal/voice/... -race      # voice/domain, voice/app, voice/ports
go test ./internal/voice/... -run TestSegmenter -v
go test . -run TestVADModel              # model size/sha256 (no cgo/ONNX needed)
go test ./internal/conversation/... -run 'TestReplyStream|TestRecover' -v
go test ./adapters/persistence/sqlite/... -run TestEventSpool -v
go test ./adapters/audio/malgo/... -run TestNegotiatedPlaybackInfo -v
golangci-lint run                      # config .golangci.yml
# Frontend (in frontend/):
npm run build                          # tsc && vite build --mode production
npm run lint                           # eslint .
npm run typecheck                      # tsc --noEmit
# Planned (not available yet): integration tests (testcontainers-go), server build, Vitest
```

Integration tests (`go test -tags integration ...`) and `testcontainers-go` are planned; no `*_integration_test.go` files exist yet. A separate Docker integration job is not in the workflow.

The CI pipeline (`.github/workflows/ci.yml`) runs two Windows jobs per [ADR-0005](../decisions/0005-cgo-audio-build.md): `windows-nocgo` (`CGO_ENABLED=0`, includes frontend build and `npm run lint`) and `windows-cgo` (`CGO_ENABLED=1`, ONNX Runtime DLL provisioned and `LILY_ONNXRUNTIME_PATH` set so real VAD tests run); concrete steps are in ADR-0005; app tools/barge-in tests follow [ADR-0006](../decisions/0006-app-tools.md) and [ADR-0007](../decisions/0007-barge-in-arbiter.md); playback/spool — [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md).
