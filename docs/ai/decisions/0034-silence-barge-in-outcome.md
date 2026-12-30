# ADR-0034: Silence as a Barge-In Outcome

Status: Accepted (2026-12-30)
Date: 2026-12-30
Deciders: owner
Author: Luno

## Context

Every outcome in [ADR-0010: Decision-Model Arbiter and Barge-In Outcome Semantics](0010-decision-model-arbiter.md)
leads to a reply, immediately or later. Lily needs to stop speaking without answering or
forgetting what the user said.

## Decision

Add `silence` as a fourth barge-in outcome. As with `yield`, stop playback and synthesis,
cancel any active generation and drain the old reply stream. Leave an already terminal
reply unchanged.

Save all pending `continue` phrases followed by the current phrase atomically, in arrival
order, as separate user messages in history and future dialogue context. Do not start a
reply or create an assistant message. Only after commit, emit `voice.interruption` with
decision `silence` so the UI can refresh history. Resume listening if the microphone is
enabled; otherwise return to idle. Arbiter failures still fall back to `yield`.

## Alternatives and consequences

Discarding the batch would lose context. Muting playback alone would still generate an
unwanted reply. Saving without replying requires a separate write operation, but reusing
`voice.interruption` avoids a new event and prevents the UI from reading uncommitted history.

## Verification

Verify that the entire batch appears once in history and subsequent context, with no new
reply or playback. Check that a failed write emits no `silence` event.
