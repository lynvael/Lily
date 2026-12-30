# Localization: Russian UI (future)

Status: Planned (not in MVP; design not started)
Scope: Russian UI localization — why it is wanted, what is current, and the open decisions.

## Proposal

Owner decision (item 47 in [product-decisions.md](../product-decisions.md)): the UI needs Russian.
The English UI remains the current implementation until localization ships; implementation and
architecture are decided later.

## Current state

- All UI copy is English. Code is authoritative for incidental UI copy and exact accessible
  labels; documentation owns the meaning, accessibility requirements and any explicitly mandated
  wording.
- There is no i18n library, message catalog or language setting.
- Error surfaces follow the error-wording policy: Lily's own explanations and actions are the
  strings localization will translate, while provider diagnostic text stays verbatim in native
  `Details` ([ui-ux.md](../design/ui-ux.md#errors-and-feedback)).
- Client and field validation strings are inline today.
- Documentation language stays English (repository rule).

## Target behavior

- Russian UI with a language choice; English stays available and remains the implementation
  until localization ships.
- Coverage, switching mechanism and affected surfaces are undecided.

## Open questions (owner)

- Language switch: a Settings option, OS-locale detection, or both; what is the default?
- All screens at once, or partial coverage (chat first, then settings and the Journal window)?
- Are Lily's built-in prompts, defaults and example placeholders localized, or left English?
- Pluralization, number/date formatting, and the date-time format used in the Journal and
  statistics views.
- Accessible names, screen-reader-only text and aria labels, and how translations are tested.
- Glossary: keep product terms (Lily, barge-in, arbiter) in English or translate them?
- i18n library choice; new dependencies need approval
  ([libraries.md](../standards/libraries.md)).

## Architecture review

Implementation and architecture are decided later; an architecture review is pending because
localization changes frontend and app contracts. Message queueing stays deferred for the single
dialogue without a timeline (old per-conversation items 42/59 are obsolete; sends stay rejected
while a reply is active); message undo/redo (43) is in the same pending position
([product-decisions.md](../product-decisions.md)).

## References

- [product-decisions.md](../product-decisions.md) — items 47, 61
- [ui-ux.md](../design/ui-ux.md#ux-principles); [frontend.md](../standards/frontend.md);
  [settings.md](../design/settings.md)
