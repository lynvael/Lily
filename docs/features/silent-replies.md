# Feature: Lily May Choose Not to Reply (Future)

Status: future / backlog (not MVP, design not started)
Date: 2026-12-26

Owner request: Lily must be able to stay silent. Not every user utterance deserves a reply; the
arbiter decides. A prompt must be written that detects when no answer is needed.

## Current state

- Every transcribed phrase and every chat message produces a reply: STT → `voice/ports.Dialogue`
  → LLM → streamed TTS, or text turn → LLM. There is no "no reply" path.
- The decision-model arbiter ([ADR-0010](../decisions/0010-decision-model-arbiter.md)) only runs
  on barge-in during `speaking` and has three outcomes: `yield`, `continue`, `retort`. None of
  them skips a reply.
- Empty STT transcript is `NoSpeechDetected` (not a reply decision); decision failure/timeout/low
  confidence falls back to `yield`.

## Target behavior (rough)

- A new silent outcome (e.g. `ignore`/`silence`) in the decision-model arbiter, backed by a prompt
  that judges whether the phrase needs a reply (background speech, musings, acknowledgements,
  noise words, remarks not addressed to Lily).
- Applies to ordinary user turns, not only barge-in (voice; scope for text turns — open question).
- No assistant message, no TTS, playback of the current reply untouched (if any), session returns
  to `listening`.

## Open questions (owner)

- Voice only or text chat too?
- Is the transcript stored in history when Lily stays silent, or dropped?
- Should the arbiter run on every turn, or only when a trigger/condition fires?
- UI feedback: none, brief indicator, or a subtle journal/debug entry?
- Built-in prompt text; does the user edit it in Settings like the other arbiter prompts?
- Confidence threshold and fallback on error/timeout (likely reply, not silence).
