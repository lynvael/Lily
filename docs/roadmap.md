# Roadmap

Status: Current — priority ordering of pending work; adds no decisions, contracts or gates.
Scope: order of remaining work. Acceptance and gate status are owned by
[product-decisions.md](product-decisions.md); behavior, evidence and verification are owned by the
linked documents. Single-dialogue docs pass status: [ADR-0028](decisions/0028-one-lily-one-history.md).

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
  configuration and the local STT/`omnivoice` sidecars; a skipped test is not evidence. The
  single-dialogue bootstrap sources were compile-checked under the `integration` tag only
  ([testing-integration](standards/testing-integration.md#pending-gates)).
- **Manual single-dialogue/Journal smoke.** Owner pass over the one-dialogue UI (history paging,
  recovery, TTS/voice, full sidebar without fictitious entries) and the Journal window; stays
  manual smoke, never CI
  ([conversation-contracts](architecture/conversation-contracts.md#verification-and-pending-gates),
  [journal](design/journal.md#verification-and-pending-gates)).
- **Native desktop/real hardware/user database verification** for the single-dialogue release;
  automated Go/race/lint, temporary SQLite and frontend/mock checks passed on 2026-12-30, but those
  environments remain unverified.
- **Docs sync.** Maintain the documentation against current code, manifests and behavior under the
  ownership rules in [documentation](standards/documentation.md); the post-ADR-0028 pass is current.

## P1 — accepted UI and chat features

- **Message Retry and Edit** (item 43): per-message actions; failed-reply `Retry` waits for this
  ([design/chat](design/chat.md#message-thread)).
- **Message queue for one dialogue** (items 42/59; deferred, no timeline): current behavior keeps
  rejecting/unavailable new sends while generation is active; the old per-conversation queue
  design is obsolete. Display, ownership and architecture are undecided
  ([message-queue](features/message-queue.md)).
- **Message undo/redo** (item 43): separate feature, design not started
  ([message-undo-redo](features/message-undo-redo.md)).
- **Russian UI** (item 47): English UI stays current until i18n ships
  ([localization](features/localization.md)).

Withdrawn by item 66: conversation auto-titles/rename (items 51/56/62) have no conversation
object under the one-dialogue model; memory, tasks, future task titles and new integrations are
separate later decisions.

## P2 — voice ideas, not yet designed

- **Silent replies**: arbiter outcome, design not started
  ([silent-replies](features/silent-replies.md)).
- **Name trigger**: always answer when called by name ([name-trigger](features/name-trigger.md)).
- **Wake-word**: future microphone-open trigger
  ([audio-pipeline](architecture/audio-pipeline.md#wake-word-future-not-in-mvp)).
- **Memory and tasks**: separate later decisions; no feature, store, task object, sidebar entries
  or policy accepted yet.

## P3 — integrations and platforms

- **Discord** (item 5): text and voice planned; host undecided after server/headless mode was
  dropped ([discord](integrations/discord.md)).
- **OpenCode** (item 14): future app tool/subagent with its own dialogue window and project
  selection; live auth/server verification still required ([opencode](integrations/opencode.md)).
- **Vision** (item 1): screen and webcam input; code and dependencies not chosen
  ([vision](features/vision.md)).
- **Additional app tools**: future tools only via the existing custom registry
  ([ADR-0006 app tools](decisions/0006-app-tools.md),
  [ADR-0025 standalone tools package](decisions/0025-standalone-tools.md)).
- **Linux**: after the Windows version stabilizes
  ([runtime](architecture/runtime.md#build-and-native-provisioning)).

## References

- [product-decisions.md](product-decisions.md) — owner decisions, dropped scope, pending gates
- [docs/README.md](README.md) — document catalog
