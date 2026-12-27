# Name trigger: Lily always answers when called (future)

Status: Planned (future/backlog; not in MVP; design not started)
Scope: owner proposal for a name-trigger rule and the open owner questions; current reply behavior
is owned by [audio-pipeline.md](../architecture/audio-pipeline.md) and
[silent-replies.md](silent-replies.md).

## Proposal

Owner request (2026-12-26): respond to the name Lily, Lilia and other derivatives — on this
trigger Lily must always answer. The owner assumed this exists as a "trigger word" feature; it
does not. The only related future item is the wake-word
([audio-pipeline.md](../architecture/audio-pipeline.md#wake-word-future-not-in-mvp)), which is a
microphone-open trigger, not a mandatory-reply rule. No trigger-word feature exists in code.

Target behavior (rough):

- A name trigger: when the user says or addresses Lily by name or a derivative, Lily always
  replies, even if the future silent-reply arbiter ([silent-replies.md](silent-replies.md)) would
  skip the turn.
- Candidate trigger words: "Лили", "Лилия" and derivatives/case forms ("Лиля", "Лиль", ...),
  possibly Latin "Lily"/"Lili"; the final word list is an open question.
- Detection either from the STT transcript text (word match) or from a wake-word-style detector;
  the choice is open.

## Open questions (owner)

- Exact trigger word list and matching rules (case, morphology, ASR errors, Latin spellings).
- Does the name only force a reply, or also open the microphone / wake the session like a
  wake-word?
- Is the name stripped from the phrase or kept for the LLM?
- Voice only or text chat too?
- Interaction with the silent-reply arbiter: does the name override silence unconditionally?

## References

- [audio-pipeline.md](../architecture/audio-pipeline.md#wake-word-future-not-in-mvp) (wake-word
  future item); planning target: [barge-in.md](../architecture/barge-in.md)
- [silent-replies.md](silent-replies.md), [voice-contracts.md](../architecture/voice-contracts.md)
