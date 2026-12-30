# ADR-0039: Continuous Voice Draft and Interruption During Replies

Status: Accepted (2026-12-30)
Date: 2026-12-30
Deciders: owner
Author: Luno

## Context

A short pause can end a useful fragment for speech recognition without ending the user's
message. If capture waits for recognition, arbitration or a reply, it can miss the next
phrase. Users also need to see what Lily will receive without risking their typed draft.

## Decision

- Go owns one continuous voice draft independently of the reply. Keep capturing while STT
  runs and assemble transcripts in speech order. This is not a general message queue.
- Measure two configurable deadlines from the same end of speech. By default, 200 ms of
  silence queues a fragment for STT and 2500 ms permits automatic submission of the whole
  draft. Wait for outstanding STT without restarting the delay. Renewed speech resets the
  countdown and preserves earlier fragments.
- Show a read-only preview in the composer, separate from typed text, with a countdown
  beside the dictation control. Stop or a dictation error disables automatic submission.
  Once pending STT settles, recover the available text for manual editing without losing
  existing typed text.
- With barge-in enabled, immediately lower playback volume on speech onset. Apply the same
  interruption policy during thinking and speaking. Renewed speech invalidates any pending
  arbitration decision; reconsider the combined draft when ready.

## Alternatives considered

One silence threshold forces a choice between early recognition and time to pause.
Sharing an editable draft across Go and the UI would require resolving concurrent edits
and recognition results before automatic submission.

## Consequences

Recognition can overlap natural pauses, but slow STT can delay submission beyond the
countdown. Ducking makes room for speech without cancelling the reply, at the cost of
brief volume dips on false speech detections.

## References

- [ADR-0010: Decision-Model Arbiter and Barge-In Outcome Semantics](0010-decision-model-arbiter.md)
- [ADR-0034: Silence as a Barge-In Outcome](0034-silence-barge-in-outcome.md)
