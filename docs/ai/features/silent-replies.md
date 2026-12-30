# Silent replies: Lily may choose not to reply (ordinary turns future)

Status: Mixed — barge-in `silence` is current
([ADR-0034](../decisions/0034-silence-barge-in-outcome.md)); ordinary-turn silent replies are
planned (design not started).
Scope: current barge-in stop-talking outcome, remaining ordinary-turn silent-reply proposal and
open questions. Barge-in mechanics: [barge-in.md](../architecture/barge-in.md#outcomes); voice
UX: [design/voice.md](../design/voice.md).

## Current state

- **Ordinary turns**: every transcribed phrase and chat message produces a reply; there is no
  ordinary-turn "no reply" path.
- **Barge-in `silence`**: the decision-model arbiter has a fourth outcome `silence`, reserved by
  the built-in prompt for an explicit request to stop talking or not answer (ADR-0034). The
  arbiter runs only for a voice draft resolved while a reply is active (`thinking` or
  `speaking`) with barge-in enabled; ordinary turns do not consult it.
  `silence` cancels/drains the current reply like `yield` (leaving an already terminal reply
  unchanged), atomically saves pending queued drafts plus the current combined draft in arrival
  order as completed user messages via the user-only append path, and generates no
  reply, generation, TTS, playback or `reply.*` events. It emits `voice.interruption` with decision `silence` only after commit (also
  when superseded, so the UI reconciles history without touching a newer turn); each saved draft
  also emits `voice.transcript` with its combined text. The session stays `thinking` while
  saving, then returns to
  `listening` (mic on) or `idle`. A failed save reports `failed to save message` via
  `voice.state`, emits no `voice.interruption` and has no automatic retry. Arbiter failure,
  timeout, low confidence or refusal still falls back to `yield`.
- An empty transcript is detected as no speech (not a reply decision).

## Target behavior (ordinary turns, future)

- A no-reply silent outcome in the decision-model arbiter for ordinary turns, backed by a prompt
  judging whether the phrase needs a reply: background speech, musings, acknowledgements, noise
  words and remarks not addressed to Lily. Barge-in `silence` remains the explicit stop-talking
  outcome, not a general unworthy-phrase filter.
- Applies to ordinary turns; whether a no-answer filter should also cover barge-in speech remains
  open (current barge-in `silence` only handles explicit stop requests). Text scope is open.
- No assistant message, no TTS, and the session returns to listening (or idle with mic off).

## Decisions settled for barge-in (ADR-0034)

- The transcript is kept: pending queued drafts plus the current combined draft are saved as
  user messages and appear in history and future context.
- No reply, TTS, playback or reply events; the UI reconciles history on the one
  `voice.interruption` emitted after commit.
- UI feedback: the existing interruption line shows `Lily stayed silent` (transcript in title).
- The built-in prompt reserves silence for explicit stop requests; outcome choices stay fixed
  while custom decision instructions remain editable.
- Fallback on error, timeout, low confidence or refusal is `yield`; a failed save reports
  `failed to save message` with no event and no automatic retry.

## Open questions (owner)

Remaining ordinary-turn questions:

- Voice only or text chat too?
- Is the ordinary-turn transcript stored in history when Lily stays silent, or dropped?
- Does the arbiter run on every ordinary turn, or only when a trigger or condition fires?
- Does an ordinary-turn outcome also cover barge-in speech that needs no answer (separate from the
  explicit stop request), or stay ordinary-turn only?
- UI feedback for ordinary-turn silence: none, a brief indicator, or a subtle debug/journal entry?
- Built-in prompt text; same decision model/prompt as barge-in or a separate one? Does the user
  edit it in Settings like the other arbiter prompts?
- Confidence threshold and fallback on error or timeout (likely reply, not silence).

## References

- [ADR-0010 decision-model arbiter](../decisions/0010-decision-model-arbiter.md),
  [ADR-0034 silence as a barge-in outcome](../decisions/0034-silence-barge-in-outcome.md)
- [barge-in.md](../architecture/barge-in.md),
  [audio-pipeline.md](../architecture/audio-pipeline.md),
  [design/voice.md](../design/voice.md), [name-trigger.md](name-trigger.md)
