# Localization: Russian UI (future)

Status: Planned (future/backlog; not in MVP; feature doc only; design not started)
Scope: Russian localization of the UI, the current state and open questions. Implementation and
architecture are decided later.

## Proposal

Owner decision (2026-12-27, item 47 in [product-decisions.md](../product-decisions.md)): the UI
needs Russian. English UI remains the current implementation until i18n is built. Feature doc only
for now: implementation and architecture are decided later.

## Current state

- UI copy is English on every screen and window; strings are quoted verbatim in the design docs
  ([ui-ux.md](../design/ui-ux.md#ux-principles)).
- No i18n library, message catalog or language setting exists; frontend stack and checks are in
  [frontend.md](../standards/frontend.md).
- The item 61 error wording policy is implemented with English explanation/action copy in the
  closed `UiFailure` copy map (`frontend/src/lib/uiFailure.ts`) and `ErrorNotice`
  ([ui-ux.md](../design/ui-ux.md#errors-and-feedback)). Explanations and actions are the strings
  future i18n translates; provider diagnostic text stays verbatim and untranslated in native
  `Details`. All error surfaces, including engine profiles load/save/delete, secret set/clear and
  the voice stop-playback operation (`voice.stopPlayback`: "Could not stop Lily's speech." /
  "Try again from the voice controls."), use this copy map; there is no message catalog or language
  switch yet. The Chat composer redesign and global LLM profile selector strings (`LLM profile`,
  `Applying profile…`, `Dictate — turn microphone on`, `Stop — turn microphone off`,
  `Cancel microphone connection`, `Cancelling microphone connection…`, placeholder/status and
  validation/notice copy) are likewise English UI copy owned by [chat.md](../design/chat.md#composer)
  and [voice.md](../design/voice.md#voice-panel). Client/field validation strings stay inline;
  per-message reply `Retry` awaits
  item 43.
- Documentation language stays English (repository rule).

## Target behavior (rough)

- Russian localization of the UI, with English the current implementation until it ships.
- Language switch details, string coverage and affected surfaces are open.

## Open questions (owner)

- Language switch: a setting in Settings, OS-locale detection, or both; what is the default?
- All screens at once, or partial coverage (chat first, then settings and the Journal window)?
- Are Lily's built-in prompts, defaults and sample placeholders localized, or left English?
- Pluralization, number/date formatting, and the date-time format used in the Journal and Messages
  block.
- Strings in accessible names, sr-only text and aria labels, and how translations are tested.
- Glossary: keep product terms (Lily, barge-in, arbiter) in English or translate them?
- i18n library choice; new dependencies need approval
  ([libraries.md](../standards/libraries.md)).

## Architecture review

Implementation and architecture are decided later; an architecture review is pending. i18n
changes frontend and app contracts. Message queueing remains deferred for the single dialogue
without a timeline (old per-conversation items 42/59 are obsolete; sends stay rejected while a
reply is active); message undo/redo (43) is in the same pending position
([product-decisions.md](../product-decisions.md)).

## References

- [product-decisions.md](../product-decisions.md) — items 47, 61
- [ui-ux.md](../design/ui-ux.md#ux-principles); [frontend.md](../standards/frontend.md);
  [settings.md](../design/settings.md)
