# Name trigger: Lily always answers when called (future)

Status: Planned (not in MVP; design not started)
Scope: owner proposal for a name-trigger rule and open questions. Current reply behavior is owned
by [audio-pipeline.md](../architecture/audio-pipeline.md) and [silent-replies.md](silent-replies.md).

## Proposal

Owner request (2026-12-26): respond to the name Lily, Lilia and other derivatives; on this trigger
Lily must always answer. This is not the wake-word feature: the future wake-word only opens the
microphone ([audio-pipeline.md](../architecture/audio-pipeline.md#wake-word-future-not-in-mvp)).
No trigger-word feature exists.

Target behavior:

- When the user says or addresses Lily by name or a derivative, Lily always replies, even if a
  future ordinary-turn silent-reply outcome would skip the turn ([silent-replies.md](silent-replies.md)).
- Candidate words include Russian forms such as "Лили", "Лилия", "Лиля", "Лиль", and possibly
  Latin "Lily"/"Lili"; the final word list is open.
- Detection either from transcript text (word match) or a wake-word-style detector; the choice is
  open.

## Open questions (owner)

- Exact trigger word list and matching rules (case, morphology, ASR errors, Latin spellings).
- Does the name only force a reply, or also open the microphone like a wake-word?
- Is the name stripped from the phrase or kept for the LLM?
- Voice only or text chat too?
- Interaction with ordinary-turn silence: does the name override it unconditionally?

## References

- [audio-pipeline.md](../architecture/audio-pipeline.md#wake-word-future-not-in-mvp) (wake-word
  future item); planning target: [barge-in.md](../architecture/barge-in.md)
- [silent-replies.md](silent-replies.md), [voice-contracts.md](../architecture/voice-contracts.md)
