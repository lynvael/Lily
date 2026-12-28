# Roadmap

Status: Current — priority ordering of pending work; adds no decisions, contracts or gates.
Scope: order of remaining work. Acceptance and gate status are owned by
[product-decisions.md](product-decisions.md); behavior, evidence and verification are owned by the
linked documents.

## P0 — verification and gates

### Current policy (item 64)

- **Progressive hybrid AEC in normal Lily now.** Sparse→Speex runs immediately with no feature
  flag; `bargeIn` defaults on for fresh and legacy-missing settings, and an explicit saved `false`
  is honored (half-duplex). This owner decision for single-user preproduction supersedes the
  P6-before-default policy ([product-decisions.md](product-decisions.md) item 64,
  [echo-cancellation.md](architecture/echo-cancellation.md#progressive-hybrid-cancellation-current),
  [ADR-0013 echo cancellation](decisions/0013-echo-cancellation.md)).
- **Owner-hardware P3/P6 verification remains pending before hardware acceptance.** It covers the
  combined Sparse→Speex hybrid, not Sparse alone; no automatic microphone opening. Hybrid echo
  evidence is unsupported/zero, so the echo-dominance gate stays off and Shadow/Enforce cannot be
  accepted on it; a valid mixed-evidence design remains open. `EchoGateEnforce` stays rejected and
  only owner evidence changes a gate
  ([ADR-0019 echo-dominance gate](decisions/0019-echo-dominance-gate.md)). Procedure and matrix:
  [testing-voice.md](standards/testing-voice.md#hardware-measurement-gates); gate owner:
  [echo-cancellation.md](architecture/echo-cancellation.md#verification-and-pending-gates).

### Remaining P0

- **Real-provider checks.** Owner run of the manual integration suite with untracked
  configuration and the local STT/`omnivoice` sidecars; a skipped test is not evidence
  ([testing-integration](standards/testing-integration.md#pending-gates)).
- **Manual Journal smoke.** Owner pass over the Journal window; stays manual smoke, never CI
  ([journal](design/journal.md#verification-and-pending-gates),
  [ADR-0021 real-provider integration tests](decisions/0021-real-provider-integration-tests.md)).
- **Docs sync.** Reconcile the documentation with current code, manifests and behavior under the
  ownership rules in [documentation](standards/documentation.md).

## P1 — accepted UI and chat features

- **Message queue** (items 42, 59): display and behavior decided, architecture review pending
  ([message-queue](features/message-queue.md)).
- **Message Retry and Edit** (item 43): per-message actions; failed-reply `Retry` waits for this
  ([design/chat](design/chat.md#message-thread)).
- **Message undo/redo** (item 43): separate feature, design not started
  ([message-undo-redo](features/message-undo-redo.md)).
- **Small model and auto-titles** (items 51, 62): setting shape and title policy decided,
  architecture not started ([small-model](features/small-model.md)).
- **Russian UI** (item 47): English UI stays current until i18n ships
  ([localization](features/localization.md)).

## P2 — voice ideas, not yet designed

- **Silent replies**: arbiter outcome, design not started
  ([silent-replies](features/silent-replies.md)).
- **Name trigger**: always answer when called by name ([name-trigger](features/name-trigger.md)).
- **Wake-word**: future microphone-open trigger
  ([audio-pipeline](architecture/audio-pipeline.md#wake-word-future-not-in-mvp)).
- **Memory and proactivity**: discussion only; no accepted decision, feature doc or commitment,
  and not accepted features.

## P3 — integrations and platforms

- **Discord** (item 5): text and voice planned; host undecided after server/headless mode was
  dropped ([discord](integrations/discord.md)).
- **OpenCode** (item 14): future app tool/subagent with its own dialogue window; live
  auth/server verification still required ([opencode](integrations/opencode.md)).
- **Vision** (item 1): screen and webcam input; code and dependencies not chosen
  ([vision](features/vision.md)).
- **Additional app tools**: future tools only via the existing registry
  ([ADR-0006 app tools](decisions/0006-app-tools.md),
  [ADR-0025 standalone tools package](decisions/0025-standalone-tools.md)).
- **Linux**: after the Windows version stabilizes
  ([runtime](architecture/runtime.md#build-and-native-provisioning)).

## References

- [product-decisions.md](product-decisions.md) — owner decisions, dropped scope, pending gates
- [docs/README.md](README.md) — document catalog
