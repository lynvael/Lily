# Silent replies: Lily may choose not to reply (future)

Status: Planned (not in MVP; design not started)
Scope: owner proposal for a silent arbiter outcome, current reply behavior and open questions.

## Proposal

Owner request (2026-12-26): Lily must be able to stay silent. Not every user utterance deserves a
reply; the arbiter decides, and a prompt must detect when no answer is needed.

## Current state

- Every transcribed phrase and chat message produces a reply; there is no "no reply" path.
- The decision-model arbiter ([ADR-0010 decision-model
  arbiter](../decisions/0010-decision-model-arbiter.md)) runs only on barge-in during speaking
  with outcomes yield, continue and retort; none skips a reply.
- An empty transcript is detected as no speech (not a reply decision); arbiter failure, timeout or
  low confidence falls back to yielding.

## Target behavior

- A new silent outcome (for example ignore or silence) in the decision-model arbiter, backed by a
  prompt judging whether the phrase needs a reply: background speech, musings, acknowledgements,
  noise words and remarks not addressed to Lily.
- Applies to ordinary turns, not only barge-in; text scope is open.
- No assistant message, no TTS and no change to playback of the current reply; the session returns
  to listening.

## Open questions (owner)

- Voice only or text chat too?
- Is the transcript stored in history when Lily stays silent, or dropped?
- Does the arbiter run on every turn, or only when a trigger or condition fires?
- UI feedback: none, a brief indicator, or a subtle debug/journal entry?
- Built-in prompt text; does the user edit it in Settings like the other arbiter prompts?
- Confidence threshold and fallback on error or timeout (likely reply, not silence).

## References

- [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [barge-in.md](../architecture/barge-in.md), [name-trigger.md](name-trigger.md),
  [audio-pipeline.md](../architecture/audio-pipeline.md)
