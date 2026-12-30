# Real-provider integration suite

Status: Current
Scope: the manual, opt-in real-provider integration suite. General test rules:
[testing.md](testing.md); voice specifics: [testing-voice.md](testing-voice.md). Decision:
[ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md).

## Contract

- Manual and opt-in only; the suite never runs in CI.
- The suite lives in the composition root's test package and reuses its private composition-root
  constructors and fakes without calling `Run` and without exporting new production API. Build
  tags separate adapter and service tests from the CGO-dependent voice pipeline.
- Two layers: adapter smoke tests per provider kind against real endpoints, and service-level
  end-to-end tests with real adapters inside the app services — a text turn through the shared
  coordinator, a real decision-arbiter barge-in, and a voice pipeline with real VAD, STT, LLM and
  TTS over fake audio I/O. No Wails UI, no real microphone or speakers, no full-binary end-to-end.
- No containers, Docker or new dependencies; `testcontainers-go` stays planned for future
  containerized external services only ([testing.md](testing.md)).
- Real endpoints are non-deterministic, rate-limited and paid: tests are serial, bounded by
  deadlines, and assert invariants only.

## Config

- Configuration is untracked at `local/integration.json` (found by walking up from the working
  directory to the module root); `LILY_INTEGRATION_CONFIG` takes precedence. A tracked
  `integration.example.json` holds placeholders only. No real key is ever committed.
- Secrets live only in the configuration's secret map, keyed by derived secret reference
  (`LILY_<TYPE>_<ID>`); keys must match a profile in the same file, and an unknown key fails
  loudly. The test resolver reads values from memory only, never from the keyring, `.env` or the
  process environment.
- The schema version must be 1; profiles are validated through the production profile path, so
  invalid ids, engines, parameters or derived-reference collisions fail loudly. Partial
  configuration is valid. An optional `speechWav` path supplies spoken audio for STT and voice
  tests, relative to the config file or absolute.
- Missing, invalid and partial config: no config file makes every test skip with guidance;
  present but unreadable, malformed, wrong version, invalid profile or parameters, unknown secret
  key, or unreadable audio fails loudly; a valid config without a needed profile kind or audio
  fixture skips only the affected test and names what is missing; missing ONNX Runtime skips the
  voice pipeline test with an actionable message; a configured provider call that fails (auth,
  network, timeout, invalid response) fails the test. Only absent configuration skips.

## Isolation, redaction and deadlines

- A fresh graph per test: temporary SQLite database opened and migrated, temporary settings and
  profiles, only needed components built; everything released in cleanup. Serial only, no
  parallel tests or subtests. No automatic retries; re-run manually.
- Configured secret values are redacted at logging and assertion boundaries, including child test
  processes, so they never appear in logs, test output or failure messages. Provider responses
  stored verbatim in per-test SQLite are untrusted provider data even if they echo a secret; such
  echoes are not harness writes, no persistence-boundary sanitizer is required, and
  temporary-directory cleanup removes the database.
- Deadlines: every provider call and stream uses a timeout — 60 s for STT, TTS and decision smoke
  calls, 120 s for LLM streaming and the voice pipeline turn — and the whole run has a 10 m
  timeout.
- Service-level tests run with the race detector, mandatory for app services and concurrent
  adapters ([testing.md](testing.md)).

## Assertions

- Invariants only: never assert exact model text, a specific arbiter choice or whether a tool
  call happens. A retort or tool call occurring or not occurring must not fail the suite.
- Require ledger records even when token usage is unknown; assert positive token totals only when
  reported.
- Smoke: non-empty accumulated text, trimmed transcript or audio with positive samples and sample
  rate, a clean terminal state and close, at least one streamed chunk, positive token counts when
  provided, a valid decision choice and a consistent parsed answer snapshot.
- Service end-to-end: persisted user and assistant messages in the single dialogue with the
  assistant completed; global ledger records attributed to message or reply id (the decision's
  message id is the interrupted reply; decision detail consistent when present); valid voice state
  progression and ledger attribution for STT, LLM and TTS; the interruption event decision equals
  the effective decision and matches the outcome's queue, batch and directive semantics (model
  choice and fallback yield both accepted). No conversation-attribution assertion exists.

## Coverage and manual boundaries

- Covered: adapter smoke for LLM streaming, decision choice, STT, TTS (one-shot WAV and streaming
  PCM); service end-to-end for a text turn through the shared coordinator, real arbiter barge-in
  and one voice turn through real VAD, STT, LLM and TTS.
- Stays manual smoke: Wails UI and frontend, real microphone, speakers and audio devices, the AEC
  hardware pass (P3/P6 in
  [ADR-0013 acoustic echo cancellation](../decisions/0013-echo-cancellation.md) and
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md)), the Journal window
  and full-binary runs.

## Wiring drift risk

The suite exercises production constructors, not how desktop startup selects and connects them.
Tagged compilation catches signature changes; profile validation and ledger assertions check
behavior rather than desktop startup. Review service wiring and lifecycle changes against the
suite's assembly helpers; if production and test assemblies diverge repeatedly, extract a shared
builder. Tagged helpers are not compiled by default checks, so run tagged compilation after
bootstrap changes.

## Commands

```bash
CGO_ENABLED=1 go vet -tags integration ./internal/bootstrap
CGO_ENABLED=1 go test -tags integration -run '^$' ./internal/bootstrap
CGO_ENABLED=1 go test -tags integration -run 'SmokeIntegration$' -count=1 -v -timeout 10m ./internal/bootstrap
CGO_ENABLED=1 go test -race -tags integration -run 'Integration$' -count=1 -v -timeout 10m ./internal/bootstrap
LILY_INTEGRATION_CONFIG=C:/path/to/integration.json CGO_ENABLED=1 go test -race -tags integration -run 'Integration$' -count=1 -v -timeout 10m ./internal/bootstrap
```

The first two compile the tagged sources without running tests. Tagged runs also compile the
regular bootstrap tests; select the suite with `-run` and use `-count=1` to avoid cached results.

## Pending gates

- The suite never runs in CI; it requires the owner's untracked configuration plus the local STT
  and TTS sidecars for STT, TTS and voice tests. Until the owner supplies that configuration and
  runs the suite, real-provider behavior remains unverified; only compile-only tagged checks have
  run for recent changes, and no real-provider run has been performed.
- Missing ONNX Runtime leaves the voice pipeline unverified. Every integration test skips without
  a config file, and a skipped test is not evidence.
- Consequence: broken provider behavior is caught only by manual runs; default test runs check
  contract tests with fixtures, not live providers.

## References

- [ADR-0021 real-provider integration tests](../decisions/0021-real-provider-integration-tests.md)
- [Testing](testing.md)
- [Voice testing](testing-voice.md)
