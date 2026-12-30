# Roadmap

Status: Current — priority ordering of pending work; adds no decisions, contracts or gates.
Scope: order of remaining work. Acceptance and gate status are owned by
[product-decisions.md](product-decisions.md); behavior, evidence and verification are owned by the
linked documents. Single-dialogue rules: [ADR-0028](decisions/0028-one-lily-one-history.md).

## P0 — verification and gates

### Echo cancellation and interruption policy (item 64)

- The progressive Sparse→Speex hybrid runs in normal Lily with no feature flag; barge-in is on by
  default for fresh and legacy-missing settings, and an explicit saved `false` keeps half-duplex
  behavior. This owner decision for single-user preproduction supersedes the
  P6-before-default policy ([product-decisions.md](product-decisions.md) item 64,
  [echo-cancellation.md](architecture/echo-cancellation.md#progressive-hybrid-cancellation-current),
  [ADR-0013 echo cancellation](decisions/0013-echo-cancellation.md)).
- Owner-hardware P3/P6 verification of the combined hybrid is still pending and is the only path
  to hardware acceptance; Sparse-only trials do not satisfy it. The pending criterion includes
  no VAD speech start and no STT request from echo-only windows. The echo-dominance gate and
  its diagnostics were removed (item 68;
  [ADR-0019](decisions/0019-echo-dominance-gate.md) is historical); valid mixed evidence is no
  longer an open task. Only owner evidence changes the gate. Procedure:
  [testing-voice.md](standards/testing-voice.md#hardware-measurement-gates); gate owner:
  [echo-cancellation.md](architecture/echo-cancellation.md#verification-and-pending-gates).

### Other P0 items

- **Real-provider checks.** The manual integration suite still awaits an owner run with untracked
  configuration and the local STT/`omnivoice` sidecars; a skipped test is not evidence
  ([testing-integration](standards/testing-integration.md#pending-gates)).
- **Single-dialogue and Journal smoke.** Manual owner pass over history paging, recovery,
  TTS/voice, the complete sidebar and the Journal window; this stays manual smoke, never CI
  ([conversation-contracts](architecture/conversation-contracts.md#verification-and-pending-gates),
  [journal](design/journal.md#verification-and-pending-gates)).
- **Native desktop, real audio hardware and a user database** remain unverified; automated checks
  cover the portable layers only.
- **Documentation.** Maintain docs against decisions, requirements and constraints under
  [documentation](standards/documentation.md); code-only changes need no doc update.

## P1 — accepted UI and chat features

- **Message Retry and Edit** (item 43); a failed reply has no Retry until this ships
  ([design/chat](design/chat.md#message-thread)).
- **Message queue for one dialogue** (items 42/59; deferred without a timeline): new sends stay
  rejected or unavailable while generation is active; the old per-conversation queue design is
  obsolete, and display, ownership and architecture for a future queue are undecided
  ([message-queue](features/message-queue.md)).
- **Message undo/redo** (item 43): separate feature, design not started
  ([message-undo-redo](features/message-undo-redo.md)).
- **Russian UI** (item 47): English UI remains current until localization ships
  ([localization](features/localization.md)).

Withdrawn: conversation auto-titles and rename (items 51/56/62) have no object under the
one-dialogue model; memory, tasks, future task titles and new integrations need separate later
decisions.

## P2 — voice ideas, not designed

- **Silent replies (ordinary turns)**: a no-reply arbiter outcome; design not started
  ([silent-replies](features/silent-replies.md)). Barge-in explicit-stop `silence` is implemented
  ([ADR-0034](decisions/0034-silence-barge-in-outcome.md)).
- **Name trigger**: always answer when called by name, without the wake-word requirement
  ([name-trigger](features/name-trigger.md)).
- **Wake-word**: a future microphone-open trigger
  ([audio-pipeline](architecture/audio-pipeline.md#wake-word-future-not-in-mvp)).
- **Memory and tasks**: later decisions; no feature, store, task object or sidebar entry accepted.

## P3 — integrations and platforms

- **Discord** (item 5): text and voice planned; host undecided after server/headless mode was
  dropped ([discord](integrations/discord.md)).
- **OpenCode** (item 14): future tool/subagent with its own dialogue window and project
  selection; live auth and server verification still required ([opencode](integrations/opencode.md)).
- **Vision** (item 1): screen and webcam input; code and dependencies not chosen
  ([vision](features/vision.md)).
- **Additional app tools**: only through the existing custom registry
  ([ADR-0006 app tools](decisions/0006-app-tools.md),
  [ADR-0025 standalone tools package](decisions/0025-standalone-tools.md)).
- **Linux**: after the Windows version stabilizes
  ([runtime](architecture/runtime.md#build-and-native-provisioning)).

## References

- [product-decisions.md](product-decisions.md) — owner decisions, dropped scope, pending gates
- [docs/ai/README.md](README.md) — document catalog
