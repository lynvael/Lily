# Feature: Name Trigger — Lily Always Answers When Called (Future)

Status: future / backlog (not MVP, design not started)
Date: 2026-12-26

Owner request: respond to the name Lily, Lilia and other derivatives — on this trigger Lily must
always answer. The owner assumed this exists as a "trigger word" feature; it does not. The only
related future item is wake-word ([audio-pipeline.md](../architecture/audio-pipeline.md#wake-word-future-not-in-mvp)),
and that is a microphone-open trigger, not a mandatory-reply rule. No trigger-word feature exists
in code.

## Target behavior (rough)

- A name trigger: when the user says/addresses Lily by name or a derivative, Lily always replies,
  even if the future silent-reply arbiter ([silent-replies.md](silent-replies.md)) would skip the
  turn.
- Candidate trigger words: "Лили", "Лилия" and derivatives/case forms ("Лиля", "Лиль", ...),
  possibly Latin "Lily"/"Lili"; final word list is an open question.
- Detection either from the STT transcript text (word match) or from a wake-word-style detector;
  choice is open.

## Open questions (owner)

- Exact trigger word list and matching rules (case, morphology, ASR errors, Latin spellings).
- Does the name only force a reply, or also open the microphone / wake the session like a
  wake-word?
- Is the name stripped from the phrase or kept for the LLM?
- Voice only or text chat too?
- Interaction with the silent-reply arbiter: name overrides silence unconditionally?
