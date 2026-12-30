# Real-provider integration suite

Status: Current
Scope: the manual, opt-in real-provider integration test suite in `internal/bootstrap`. General test rules:
[testing.md](testing.md); voice specifics: [testing-voice.md](testing-voice.md). Decision:
[ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md).

## Contract

- Manual and opt-in only; the suite never runs in CI (`.github/workflows/ci.yml` runs
  `go test -race -timeout 10m ./...` without `-tags integration`).
- Lives in `internal/bootstrap` as `package bootstrap` tests (`*_integration_test.go`); build tag `integration`
  for adapter smoke and service tests, `integration && cgo` for the Silero voice pipeline and its native
  helpers. It reuses private composition-root constructors and fakes without calling `Run` and without
  exporting new production API.
- Two layers: adapter-level smoke tests per provider kind against real endpoints, and service-level
  end-to-end tests with real adapters inside the app services (text chat turn through the shared
  turn coordinator, real decision arbiter barge-in, voice pipeline with real Silero VAD, real STT →
  LLM → TTS, and fake audio I/O). No Wails UI, no real microphone/speakers, no full-binary e2e.
  The manual suite was verified compile-only (`go test -tags integration -run '^$'`) for the
  single-dialogue bootstrap; the provider runs were not executed because real providers/fixtures
  were unavailable.
- The suite uses no containers, no Docker and no new dependencies (stdlib, testify and existing code).
  `testcontainers-go` stays planned for future containerized external services only ([testing.md](testing.md)).
- Real endpoints are non-deterministic, rate-limited and paid: tests are serial, bounded by deadlines and
  assert invariants only.

## Config

- Untracked `local/integration.json` at the repository root, found by walking upward from the working
  directory to the module root (bounded depth, same style as the VAD model resolver). `LILY_INTEGRATION_CONFIG`
  (absolute path or relative to the test working directory) wins over it.
- Tracked `integration.example.json` at the repository root holds placeholders only; copy it to
  `local/integration.json` and fill in real values. No real key is ever committed.
- Secrets live only in the config's `secrets` map — never in the OS keyring, `.env` or the process environment.
  `secrets` is keyed by the derived reference `engines.SecretRefFor(kind, id)` = `LILY_<TYPE>_<ID>`; keys must
  match a profile in the same file (an unknown key fails loudly). The test resolver reads values from memory
  only.
- `version` must be `1`; `profiles` entries are validated through the production profile path (`settings/file`
  v1 load, `settings/domain.ProfileCatalog`, registries' `ValidateProfile`), so invalid ids, engines, params or
  derived-reference collisions fail loudly. Partial config is valid.
- `speechWav` is optional: a spoken-audio WAV path for STT and voice tests, relative to the config file's
  directory or absolute.
- Missing, invalid and partial config:
  - no config file → every test skips with guidance naming `LILY_INTEGRATION_CONFIG`, `local/integration.json`
    and `integration.example.json`;
  - present but unreadable, malformed, wrong or missing `version`, invalid profile/params, unknown secret key,
    or unreadable/invalid `speechWav` → fails loudly;
  - valid config without a needed profile kind (or `speechWav` for STT/voice) → only that test skips, naming
    the missing kind/fixture;
  - missing ONNX Runtime → the voice pipeline test skips with an actionable message;
  - a configured provider call that fails (auth, network, timeout, invalid response) → fails the test; only
    absence of configuration skips.

## Isolation, redaction and deadlines

- Fresh graph per test: temporary-file `lily-dialogue.db` opened and migrated, temp settings and profiles, only the needed
  components built; everything released in `t.Cleanup` (streams and adapters closed, services stopped, DB
  closed). Serial by default: no `t.Parallel()` in tests or subtests. No automatic retries; re-run manually.
- Secret redaction: configured secret values are redacted at logging and assertion boundaries, including a
  child test process, so they never appear in logs, test output, failure messages or assertion output.
  Provider responses stored verbatim in per-test SQLite are untrusted provider data even if they echo a
  secret; such echoes are not harness writes, no persistence-boundary sanitizer is required, and
  `t.TempDir()` cleanup removes the database.
- Deadlines: every provider call and stream uses `context.WithTimeout` — 60 s for STT/TTS/decision smoke
  calls, 120 s for LLM streaming calls and the voice pipeline turn; the whole run uses `-timeout 10m`.
- Service-level tests run with `-race` (mandatory for app services and concurrent adapters per
  [testing.md](testing.md)).

## Assertions

- Invariants only: never assert exact model text, a specific arbiter choice or tool calls. A retort or tool
  call occurring or not occurring must not fail the suite.
- Require ledger records even when token usage is unknown; assert positive token totals only when reported
  (`TokensKnown`).
- Smoke: non-empty accumulated text, trimmed transcript or audio (samples > 0, sample rate > 0), clean terminal
  state and `Close`, streaming yields ≥ 1 chunk, reported token counts > 0 when provided, a valid decision
  choice and a consistent parsed `Answer` snapshot.
- Service end-to-end: persisted user and assistant messages in the single dialogue (assistant
  completed); global ledger records attributed to message or reply id (decision `message_id` is
  the interrupted reply, `DecisionDetail` consistent when present); valid voice state progression
  and ledger attribution for STT, LLM and TTS; interruption event decision equals the effective
  decision and matches the chosen outcome's queue, batch and directive semantics (model choice or
  fallback yield both accepted). There is no conversation-attribution assertion.

## Coverage and manual boundaries

- Covered: adapter smoke for LLM streaming, decision `Decide`, STT, TTS (`openai` one-shot WAV; `omnivoice`
  one-shot and `pcm` streaming); service e2e for a text chat turn through the shared coordinator, real
  decision arbiter barge-in, and one voice turn through real Silero VAD, STT, LLM and TTS.
- Stays manual smoke: Wails UI and frontend, real microphone/speakers/malgo devices, the AEC hardware pass
  (P3/P6 in [ADR-0013 acoustic echo cancellation](../decisions/0013-echo-cancellation.md) and
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md)), the Journal window and full-binary runs.

## Wiring drift risk

Tests exercise production constructors, not how `Run` and `newVoiceBackend` select and connect them. Tagged
compilation catches signature changes; profile validation and ledger assertions check behaviour rather than
desktop startup. Review service options and lifecycle changes in `app.go`/`voice_cgo.go` against
`wiring_integration_test.go` (shared assembly helpers). If production and test assemblies repeatedly diverge,
extract a shared builder used by both. Tagged helpers are not compiled by default checks, so run tagged vet
and compilation after bootstrap changes.

## Commands

```bash
CGO_ENABLED=1 go vet -tags integration ./internal/bootstrap
CGO_ENABLED=1 go test -tags integration -run '^$' ./internal/bootstrap
CGO_ENABLED=1 go test -tags integration -run 'SmokeIntegration$' -count=1 -v -timeout 10m ./internal/bootstrap
CGO_ENABLED=1 go test -race -tags integration -run 'Integration$' -count=1 -v -timeout 10m ./internal/bootstrap
LILY_INTEGRATION_CONFIG=C:/path/to/integration.json CGO_ENABLED=1 go test -race -tags integration -run 'Integration$' -count=1 -v -timeout 10m ./internal/bootstrap
```

The first two compile the tagged sources without running tests. Tagged runs also compile (and without `-run`
execute) the regular bootstrap tests; select the suite with `-run 'Integration$'` or
`-run 'SmokeIntegration$'` and use `-count=1` to avoid cached results.

## Pending gates

- The suite never runs in CI; running it requires the owner's untracked `local/integration.json`, plus the
  local STT and `omnivoice` sidecars for STT, TTS and voice tests. Until the owner supplies that config and
  runs the suite, real-provider behaviour remains unverified. Only compile-only tagged checks were run
  for the single-dialogue bootstrap change; no real-provider run was performed.
- Missing ONNX Runtime leaves the voice pipeline unverified. Every integration test skips without a config
  file, and a skipped test is not evidence.
- Consequence: broken provider behaviour is caught only by manual runs; default `go test ./...` checks
  contract tests with fixtures, not live providers.

## References

- [ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)
- [Testing](testing.md)
- [Voice testing](testing-voice.md)
