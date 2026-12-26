# ADR-0021: Real-Provider Integration Test Suite

Status: Accepted (2026-12-26); implemented (2026-12-26)
Date: 2026-12-26
Deciders: owner

Relates to: [ADR-0005](0005-cgo-audio-build.md) (CGO-only build/CI contract), [ADR-0009](0009-profiles-and-secrets.md) (profiles and derived secret references), [testing.md](../standards/testing.md) (`integration` build tag, `testcontainers-go` section), [project-structure.md](../architecture/project-structure.md) (composition root, build tags), [engines.md](../architecture/engines.md) (profiles, registries, param schemas).

This decision places the manual, opt-in **real-provider integration test suite** in `package bootstrap`. It exercises provider protocols, engine adapters, app services and the `usage` ledger without starting the desktop app, adding dependencies or running in CI.

## Context

- **No integration coverage before this decision.** Real external behaviour was verified only by `httptest` contract tests with fixtures and by manual smoke runs. `docs/standards/testing.md` stated that integration tests were planned (`*_integration_test.go`, build tag `integration`) and that `testcontainers-go` was planned but not in `go.mod`; no such files existed.
- **Real behaviour that fakes cannot confirm:** OpenAI-compatible SSE streaming, the TypeSafe Jev decision API, OpenAI-compatible multipart STT, OpenAI TTS, local `omnivoice` one-shot and streaming PCM, and the voice pipeline with real Silero VAD (ONNX Runtime) feeding real STT → LLM → TTS.
- **Local test-only services the owner runs:** an OpenAI-compatible STT sidecar on `127.0.0.1:8090` (model `tinyasr-en-ru-uk`) and an `omnivoice` TTS server on `127.0.0.1:11090`, launched from `local/` (git-excluded via `.git/info/exclude`, never committed). The real LLM and decision endpoints and their keys are supplied by the owner.
- **Composition root coupling.** `internal/bootstrap/app.go` (`Run`) builds config → secret store → SQLite → repos → four engine registries (`internal/bootstrap/engines.go`: `newLLMRegistry`, `newSTTRegistry`, `newTTSRegistry`, `newDecisionRegistry`, `engineCatalog`, `registryFactory`) → services → Wails UI in one monolith with unexported helpers; `Run` also touches the real config directory, the OS keyring, the log file and Wails. Tests cannot call it without starting the desktop app and mutating user state.
- **Real providers are non-deterministic, rate-limited and paid.** Assertions must be invariants; runs must be manual and serial; failures must distinguish "not configured" from "configured but broken".

## Decision

### Owner-confirmed decisions (2026-12-26)

1. **Two layers.** Thin adapter-level smoke tests per provider kind against real endpoints, plus service-level end-to-end tests with real adapters inside the app services. No Wails UI, no real microphone/speakers, no full-binary e2e — those stay manual smoke.
2. **Invariants only.** Never compare exact model text or require a specific arbiter choice or tool call.
3. **Untracked local config** at `local/integration.json`, env override `LILY_INTEGRATION_CONFIG`; partial config is valid; a tracked placeholder example lives in the repository.
4. **Never in CI**; build tag `integration`; fresh graph and temp SQLite per test; serial by default; bounded per-call deadlines; `t.Cleanup`.
5. **No new dependencies** (stdlib + testify + existing repository code; no testcontainers, no Docker).

### Wiring A (chosen) — tests in `package bootstrap`

Both layers live in `internal/bootstrap/*_integration_test.go` (`package bootstrap`, not `bootstrap_test`). This keeps cross-context assembly inside the existing composition root under [contexts.md rule 8](../architecture/contexts.md) and gives tests access to private constructors and fakes. Neither call `Run` nor export a new production API.

Use `//go:build integration` for tests and helpers (`config_integration_test.go`, `wiring_integration_test.go`); use `//go:build integration && cgo` for the Silero pipeline and its native helpers. Keep shared helpers independent of cgo-only fakes. Default builds, tests, lint and CI are unchanged. `CGO_ENABLED=1` remains the supported contract ([ADR-0005](0005-cgo-audio-build.md)).

### Reuse and drift control

| Reuse unchanged | Test responsibility |
|---|---|
| `newLLMRegistry`, `newSTTRegistry`, `newTTSRegistry`, `newDecisionRegistry`, `engineCatalog` (`engines.go`) | Validate all supplied profiles using production registrations. Smoke tests call `Registry.Build` only for the provider under test; no chat, usage or voice service is needed. |
| `engines.BuildDeps`, `httpx.NewClient()` | Inject a test logger and an in-memory resolver over JSON `secrets` only. Return `engines.ErrSecretNotFound` for absent references (no auth). Never construct the platform store or `engineSecretResolver` from `secrets.go`. |
| `sqlite.Open`, `db.Migrate`, `settings/file` stores, `settingsapp.New` | Use `t.TempDir()` for SQLite, v1 `profiles.json` and minimal `settings.json` selecting configured profiles. Load settings with a nil secret store; never persist the secrets map. |
| `registryFactory`, `settingsProfileProvider`, `newUsageAdapter`, `dialogueAdapter` | For service tests, connect the required SQLite repositories and app services as in `app.go`, with settings-backed profile lookup, the real usage recorder and, for the voice pipeline, the real dialogue bridge. |
| `voiceapp.NewService`, `sileroonnx` factory, `adapters/arbiter/decision.New`, existing bootstrap test fakes | Bypass `newVoiceBackend` (`voice_cgo.go` creates malgo devices). Inject fake audio and event sinks; use real Silero only for the pipeline and the real decision arbiter with fake dialogue and other ports for barge-in. Stop voice before closing the ONNX environment. |

**Residual drift:** tests exercise the production constructors, not the way `Run` and `newVoiceBackend` select and connect them. Review service options and lifecycle changes there against `wiring_integration_test.go`. Tagged compilation catches signature changes; profile validation and ledger assertions check behaviour, not desktop startup. If the two assemblies repeatedly diverge, extract a shared builder used by production and tests.

### Test layers and matrix

All paths below are relative to `internal/bootstrap/`. Name smoke tests `Test…SmokeIntegration` and service tests `Test…Integration`.

| Layer | File | Build tag | Real dependency / what runs | Invariant assertions |
|---|---|---|---|---|
| Adapter smoke | `llm_smoke_integration_test.go` | `integration` | `openai` LLM profile built via registry; stream one short prompt | Non-empty accumulated text; clean terminal (`done`/EOF) and `Close`; reported token counts > 0 when provided |
| Adapter smoke | `decision_smoke_integration_test.go` | `integration` | `decisions` profile built via registry; one `Decide` with the production Jev request shape (`yield`/`continue`/`retort`) | No transport/semantic error; any valid choice; parsed `Answer` snapshot has a non-empty raw body and consistent choice when present; reported token counts > 0 when provided |
| Adapter smoke | `stt_smoke_integration_test.go` | `integration` | `openai` STT profile; multipart WAV from `speechWav` | Non-empty trimmed transcript |
| Adapter smoke | `tts_smoke_integration_test.go` | `integration` | Each configured TTS profile: `openai` one-shot WAV; `omnivoice` one-shot and, for its `pcm` format, `StreamingSynthesizer` | Non-empty audio (samples > 0, sample rate > 0); streaming yields ≥ 1 chunk, total samples > 0, clean EOF and `Close` |
| Service e2e | `chat_integration_test.go` | `integration` | Text chat turn through real `conversation/app` + real `usageAdapter` + real SQLite (migrated temp DB) + real LLM profile | Non-empty reply; user and assistant messages persisted (assistant completed); ledger records for the LLM call(s) attributed to the conversation and message with tokens > 0 when reported |
| Service e2e | `arbiter_integration_test.go` | `integration` | `voice/app` barge-in with real `adapters/arbiter/decision` over the real decision profile; fake STT/LLM/TTS/audio ports and fake dialogue | Effective decision is one of `yield`/`continue`/`retort` (model choice or fallback yield both accepted); interruption event decision equals the effective decision; state transitions, batch/directive and queue semantics match the chosen outcome; decision ledger record exists with `message_id` of the interrupted reply and tokens > 0 when reported; `DecisionDetail` consistent when present |
| Service e2e | `voice_pipeline_integration_test.go` | `integration && cgo` | One voice turn with fake audio input (fed from `speechWav`) and fake audio output, real Silero VAD (ONNX Runtime), real STT → real LLM → real TTS, real `dialogueAdapter` + `usageAdapter` + SQLite | Valid state progression (`listening → capturing → transcribing → thinking → speaking → listening`); non-empty transcript event; user and assistant messages persisted; non-empty audio written to the fake output; at least one TTS phrase; ledger records for STT, LLM and TTS attributed to the messages, with LLM tokens > 0 when reported and positive audio/character units for STT/TTS |

**Not covered (stays manual smoke):** Wails UI and frontend rendering, real microphone/speakers/malgo devices, the AEC hardware pass (P3/P6 in [ADR-0013](0013-echo-cancellation.md) and [ADR-0019](0019-echo-dominance-gate.md)), the Journal window, and full-binary runs.

**Assertion rules.** Require ledger records even when token usage is unknown; assert positive token totals only when reported (`TokensKnown`). Never assert exact model text, a specific arbiter choice, tool calls or other probabilistic behaviour; a retort or tool call occurring or not occurring must not fail the suite.

### Integration config

- **Location and precedence:** `LILY_INTEGRATION_CONFIG` (absolute path or relative to the test working directory) wins; otherwise the tests walk upward from the working directory to the module root looking for `local/integration.json` (bounded depth, the same lookup style as the VAD model resolver). The file is untracked (`local/` is git-excluded); secrets never touch the OS keyring, `.env` or the process environment.
- **Schema** (JSON; element shape reuses `profiles.json` v1):

```json
{
  "version": 1,
  "profiles": [
    {"id": "openai-main", "engine": "openai", "type": "llm", "endpoint": "https://...", "model": "...", "params": {}},
    {"id": "stt-local", "engine": "openai", "type": "stt", "endpoint": "http://127.0.0.1:8090/v1", "model": "tinyasr-en-ru-uk", "params": {}},
    {"id": "omnivoice-local", "engine": "omnivoice", "type": "tts", "endpoint": "http://127.0.0.1:11090", "model": "omnivoice-local", "params": {"response_format": "pcm"}},
    {"id": "jev-arbiter", "engine": "decisions", "type": "decision", "endpoint": "https://...", "model": "...", "params": {}}
  ],
  "secrets": {"LILY_LLM_OPENAI_MAIN": "<api-key>", "LILY_DECISION_JEV_ARBITER": "<api-key>"},
  "speechWav": "speech.wav"
}
```

  - `version` must be `1`; `profiles` entries are validated by the production profile path (`settings/file` v1 load + `settings/domain.ProfileCatalog` + registries' `ValidateProfile`), so invalid ids, engines, params or derived-reference collisions fail loudly.
  - `secrets` is keyed by the **derived** secret reference (`engines.SecretRefFor(kind, id)` = `LILY_<TYPE>_<ID>`); keys must match a profile in the same file (an unknown key fails loudly). The test resolver reads values in memory. The harness redacts configured secret values at logging and assertion boundaries so they never appear in logs, test output, failure messages or assertion output.
  - Provider responses stored verbatim in per-test SQLite are untrusted provider data, even if they echo a configured secret. Such echoes are not harness writes of secrets; no persistence-boundary sanitizer is required. `t.TempDir()` cleanup removes the database.
  - `speechWav` is optional: a path to a spoken-audio WAV fixture for the STT and voice tests, relative to the config file's directory (or absolute).
- **Missing vs invalid vs partial:**
  - No config file at all → every integration test **skips** with instructions naming `LILY_INTEGRATION_CONFIG`, `local/integration.json` and `integration.example.json`.
  - Present but unreadable, malformed, wrong/missing `version`, invalid profile/params, unknown secret key, or an unreadable/invalid `speechWav` → **fail loudly** (no skip).
  - Valid config without a profile of a kind a test needs (or, for STT/voice tests, without `speechWav`) → that test **skips** clearly naming the missing kind/fixture; other tests run normally.
  - A configured provider call that fails (auth, network, timeout, invalid response) → **fails** the test; only absence of configuration skips. Missing ONNX Runtime library for the voice test → skip with an actionable message (existing VAD test convention).
- **Tracked example:** `integration.example.json` at the repository root (next to `config.example.json` and `.env.example`, since `local/` is git-excluded) with placeholder profile/secret values only; copy it to `local/integration.json` and fill in real values. No real key is ever committed.

### Run policy, isolation and commands

- **Never in CI.** `.github/workflows/ci.yml` is unchanged (`go test -race -timeout 10m ./...` runs without `-tags integration`); the suite is manual only.
- **Fresh graph per test:** each test opens and migrates a temp-file SQLite database, writes temp settings/profiles, builds only the components it needs, and releases everything in `t.Cleanup` (streams and adapters closed, services stopped, DB closed).
- **Serial by default:** no `t.Parallel()` in integration tests or subtests (shared real endpoints: rate limits and cost; local sidecars).
- **Bounded deadlines:** every provider call/stream runs on a `context.WithTimeout` in the 60–120 s range (60 s for STT/TTS/decision smoke calls; 120 s for LLM streaming calls and the voice pipeline turn); the whole run uses `-timeout 10m`.
- **No automatic retries:** a failed call fails the test; re-run manually.
- **Race detector:** service-level tests are run with `-race` (mandatory for app services and concurrent adapters per [testing.md](../standards/testing.md)).

Tagged runs compile the existing bootstrap tests too. Without `-run`, they also execute them. Use `-count=1` to avoid cached results.

```bash
# Check tagged sources and compile the test binary without selecting any tests
go vet -tags integration ./internal/bootstrap
go test -tags integration -run '^$' ./internal/bootstrap

# Adapter smoke only
go test -tags integration -run 'SmokeIntegration$' -count=1 -v -timeout 10m ./internal/bootstrap

# Both layers including the voice pipeline
CGO_ENABLED=1 go test -race -tags integration -run 'Integration$' -count=1 -v -timeout 10m ./internal/bootstrap

# custom config location
LILY_INTEGRATION_CONFIG=C:/path/to/integration.json go test -race -tags integration -run 'Integration$' -count=1 -v -timeout 10m ./internal/bootstrap
```

## Implementation notes (2026-12-26)

- Files (`internal/bootstrap/`, `package bootstrap`): adapter smoke tests `llm_smoke_integration_test.go`, `decision_smoke_integration_test.go`, `stt_smoke_integration_test.go`, `tts_smoke_integration_test.go`; service tests `chat_integration_test.go`, `arbiter_integration_test.go`, `voice_pipeline_integration_test.go` (`//go:build integration && cgo`); shared helpers without tests `config_integration_test.go` (config lookup, schema/profile/secret/`speechWav` validation, in-memory secret resolver, redaction), `wiring_integration_test.go` (registries, temp SQLite/settings/services, redacting logger, safe-failure and assertion helpers), `audio_fakes_integration_test.go` (fake audio input/output, VAD, STT, TTS, dialogue, preferences and event sink for the arbiter and voice tests).
- Harness test `TestSecretRedactionIntegration` (`redaction_integration_test.go`, `//go:build integration`): configured secrets stay out of log output, config diagnostics, failure messages and assertion output, including a child test process; like every test in the suite it skips without a config file.
- Top-level tests (8): `TestLLMSmokeIntegration`, `TestDecisionSmokeIntegration`, `TestSTTSmokeIntegration`, `TestTTSSmokeIntegration`, `TestChatIntegration`, `TestArbiterIntegration`, `TestVoicePipelineIntegration`, `TestSecretRedactionIntegration`.
- `integration.example.json` is tracked at the repository root with placeholder values only; `local/integration.json` stays untracked.
- Documentation synced: [testing.md](../standards/testing.md) (Integration pyramid row, `testcontainers-go` section, manual-only note under "What we do not test with real hardware in CI", commands), [project-structure.md](../architecture/project-structure.md) (tagged tests, root example, `integration (tests)` build-tag row), [docs/README.md](../README.md) and `AGENTS.md` (rule 3 and ADR status).

## Alternatives considered

| Alternative | Verdict |
|---|---|
| **Wiring A — both layers in `package bootstrap`** | **Chosen.** Reuses private production helpers and test fakes under rule 8 without changing startup. Costs: tagged package compilation and separate service assembly. |
| **Wiring B — exported bootstrap seam** | Deferred. External tests using only the seam and app types could respect rule 8. Exporting registries alone adds API without sharing service assembly. A core builder would give the strongest drift protection only if `Run` also used it, requiring a production refactor to inject paths, logging, secrets and device boundaries. |
| **Wiring C — dedicated `internal/integration` package importing adapters and assembling services** | Rejected: creates a second composition root contrary to rule 8, even without UI imports or a depguard violation. |
| **Hybrid — separate smoke package, service tests in bootstrap** | Rejected: splits shared config and validation helpers across test packages and requires exported wiring or bypasses production registration. `-run` already isolates smoke execution. |
| **testcontainers-go / Docker with containerized mock providers** | Rejected: mocks do not exercise the real models, servers or protocols (that is the point of this suite); `httptest` contract tests already cover protocol behaviour; it would add a dependency and a Docker requirement. `testcontainers-go` stays planned for future containerized external services only |
| **Full-binary / Wails UI e2e with real microphone and speakers** | Rejected: hardware and GUI non-determinism, no headless host; stays manual smoke (incl. AEC P3/P6 hardware pass) |
| **Env-gated tests under the default build tag (like `LILY_KEYRING_SMOKE=1`)** | Rejected: default `go test ./...` and CI would still compile the files, and a leaked env var could trigger paid network calls; the `integration` build tag matches the convention already documented in testing.md |
| **Secrets through the app's `platform/secrets.Store` (keyring / `.env` / env)** | Rejected: tests would depend on the user's machine state and could touch the OS keyring; the explicit untracked config keeps them self-contained |
| **Asserting exact model text, specific arbiter outcomes or tool calls** | Rejected: flaky against real probabilistic models; invariants only |

## Consequences

- Easier: both layers exercise production registration and service tests use the real bootstrap bridges. No production, dependency or CI changes are required.
- Harder: default checks cannot detect broken tagged helpers. Run tagged vet and compilation after bootstrap changes; review service wiring separately. Even smoke-only runs compile the bootstrap package.
- Trade-offs: manual serial runs cost time and provider fees; the owner manages keys in an untracked file. Invariants detect broken behaviour, not model quality. Missing ONNX Runtime leaves the voice pipeline unverified.

See [ADR-0005](0005-cgo-audio-build.md), [ADR-0009](0009-profiles-and-secrets.md), [testing.md](../standards/testing.md), [engines.md](../architecture/engines.md), [project-structure.md](../architecture/project-structure.md), [overview.md](../architecture/overview.md).
