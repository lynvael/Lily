# Silent replies: Lily may choose not to reply (future)

Status: Planned (future/backlog; not in MVP; design not started)
Scope: owner proposal for a silent arbiter outcome, the current reply behavior and open questions.

## Proposal

Owner request (2026-12-26): Lily must be able to stay silent. Not every user utterance deserves a
reply; the arbiter decides. A prompt must be written that detects when no answer is needed.

## Current state

- Every transcribed phrase and chat message produces a reply: STT → `voice/ports.Dialogue` → LLM
  → streamed TTS, or text turn → LLM; there is no "no reply" path.
- The decision-model arbiter ([ADR-0010 decision-model
  arbiter](../decisions/0010-decision-model-arbiter.md)) runs only on barge-in during `speaking`
  with outcomes `yield`, `continue`, `retort`; none skips a reply.
- Empty STT transcript is `NoSpeechDetected` (not a reply decision); decision failure, timeout or
  low confidence falls back to `yield`.

## Target behavior (rough)

- A new silent outcome (e.g. `ignore`/`silence`) in the decision-model arbiter, backed by a prompt
  judging whether the phrase needs a reply (background speech, musings, acknowledgements, noise
  words, remarks not addressed to Lily).
- Applies to ordinary user turns, not only barge-in (voice; scope for text turns is open).
- No assistant message, no TTS, playback of the current reply untouched (if any), session returns
  to `listening`.

## Open questions (owner)

- Voice only or text chat too?
- Is the transcript stored in history when Lily stays silent, or dropped?
- Should the arbiter run on every turn, or only when a trigger/condition fires?
- UI feedback: none, brief indicator, or a subtle journal/debug entry?
- Built-in prompt text; does the user edit it in Settings like the other arbiter prompts?
- Confidence threshold and fallback on error/timeout (likely reply, not silence).

## References

- [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [barge-in.md](../architecture/barge-in.md), [name-trigger.md](name-trigger.md),
  [audio-pipeline.md](../architecture/audio-pipeline.md)
