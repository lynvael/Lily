# Documentation

Status: Current
Scope: how Lily's documentation assigns each fact to one owner, structures every document and
edits prose. Catalog: [docs/README.md](../README.md). Repository rules: [AGENTS.md](../../AGENTS.md).

## Ownership

Each fact has one normative home. Other documents give a one-sentence orientation and link to
the owner.

| Question | Authoritative source |
|---|---|
| What did the owner approve, exclude or defer? | `product-decisions.md`, keeping decision numbers stable |
| Why was an alternative selected or rejected? | Existing ADR, or the owning reference when no ADR holds the rationale |
| Which context owns a concept or may import another? | `architecture/contexts.md` |
| Which domain states and transitions are legal? | `architecture/domain-model.md` |
| What must a caller or adapter guarantee? | The architecture contract document for that area |
| How does a workflow coordinate its components? | The architecture pipeline or workflow for that area |
| What does the user see and experience? | The relevant `design/` document |
| How must frontend code synchronize and recover? | `standards/frontend-state.md` |
| How should behavior be verified? | The relevant testing standard |
| Which files, fields, functions and tests exist now? | Source code, manifests, migrations and tests |
| What remains unverified? | The owning topic's verification section, indexed from `product-decisions.md` |

### Boundary examples

- Providers: `architecture/providers.md` owns adapter protocols, capabilities and failure semantics;
  `architecture/engines.md` owns registry, descriptors and validation.
- Echo and interruption: `architecture/echo-cancellation.md` owns progressive hybrid AEC,
  Shadow-only evidence and hardware gates; `architecture/barge-in.md` owns decisions, fallback and
  budgeting; `design/voice.md` owns the switch and feedback.
- Statistics: `architecture/statistics.md` owns ledger attribution, unknown-versus-zero pricing and
  snapshot semantics; `architecture/persistence.md` owns transactions and storage;
  `design/statistics.md` owns presentation.
- Settings: `architecture/settings-contracts.md` owns validation, compatibility and update
  semantics; `standards/frontend-state.md` owns retry and concurrent edits;
  `design/settings.md` owns visible controls and feedback.
- Chat artifacts: `architecture/conversation-contracts.md` owns replay, truncation and terminal
  events; `design/chat.md` owns rendering and disclosure.
- Journal: `architecture/journal.md` owns redaction, rotation and read guarantees;
  `design/journal.md` owns the window and controls.
- Runtime: `architecture/runtime.md` owns configuration, startup, shutdown and build constraints;
  `architecture/project-structure.md` owns code placement.
- Tests: `standards/testing.md` owns levels and patterns; `standards/testing-voice.md` owns voice
  timing, hardware and measurement; `standards/testing-integration.md` owns the manual
  real-provider suite.

## Document structure

```markdown
# Topic name

Status: Current
Scope: What this document owns.

## Contract

## Invariants

## Failure and cancellation

## Compatibility

## Verification and pending gates

## References
```

Use only applicable sections; add descriptive topic headings where needed. Planned proposals use
`Status: Planned` and separate accepted requirements from open questions.

## Hard rules

| Rule | Requirement |
|---|---|
| Language | English prose; keep code identifiers and error strings exact |
| Section size | At most 3,000 estimated tokens or 12,000 characters per independently readable section, examples included |
| Line length | At most 160 characters outside fenced code, tables and indivisible URLs |
| Tables | One fact per row; at most 300 characters per row unless a link target requires more |
| Headings | One H1; descriptive H2/H3 headings; stable, searchable wording; no skipped levels |
| Navigation | Relative Markdown links; link to the owning section directly when practical |
| Code references | Representative package, file and relevant symbol only; no exhaustive file, field or test catalogs |
| ADR references | Link by number and descriptive title; do not restate amendment histories |
| Status | One status line per document; label mixed-status sections explicitly |
| Pending gates | Owning topic states what is unverified, the evidence required and the consequence of failure; referrers name the gate and link the owner |
| History | Existing ADRs keep history; preserve unique non-ADR rationale in the owning reference |
| Size budgets | Aim for the agreed file budget; investigate deviations over 20% before acceptance |

A referring document names a pending gate and links to its owning topic without repeating the
evidence or consequence.

## Preservation

Never remove or weaken:

- Domain invariants, transaction and dependency boundaries.
- Public contracts, ordering, error precedence, cancellation and ownership semantics.
- Buffer lifetimes, backpressure, fallback and recovery guarantees.
- Privacy, secret handling, accessibility and security constraints.
- Legacy compatibility, meaningful defaults, contractual limits and behavioral distinctions.
- Accepted trade-offs, rejected alternatives and unresolved owner decisions.
- Hardware measurement gates, known limitations and pending verification requirements.

When uncertain, preserve the fact and flag it for review. Size targets never override correctness.

## Referencing code, tests and ADRs

- Current files, fields, functions and tests: see the code, manifests, migrations and tests;
  documentation cites representative packages, files and symbols only.
- Keep contractual limits, defaults, timeout guarantees, compatibility-sensitive values and tested
  thresholds. Drop incidental implementation constants that do not define behavior.
- Link ADRs by number and descriptive title, for example
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md). Never edit an accepted ADR
  to repair an incoming link.
- A verification claim names the test or suite that proves the behavior, or records the pending
  gate in the topic's verification section.

## References

- Catalog and onboarding order: [docs/README.md](../README.md)
- Repository rules and commands: [AGENTS.md](../../AGENTS.md)
- Context boundaries: [architecture/contexts.md](../architecture/contexts.md)
- Decision records: [docs/decisions/](../decisions/)
