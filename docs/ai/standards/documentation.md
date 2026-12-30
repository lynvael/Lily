# Documentation

Status: Current
Scope: how documentation assigns each fact to one home, when documents must change, and the
structure and writing rules for every document. Catalog: [docs/ai/README.md](../README.md).
Repository rules: [AGENTS.md](../../../AGENTS.md).

Agent-facing documentation lives in `docs/ai/`; `docs/` itself is reserved for future human-facing
documents. Code is the source of truth for what exists; documentation holds the ideas, decisions,
requirements, rules and constraints that code cannot state on its own.

## When documentation changes

Documentation describes durable intent, not the current state of the code.

- A code-only change does not require a documentation update. Refactors, renames, new helpers,
  changed call structure, test additions and file moves are code-only.
- Update documentation when a decision, requirement, rule, contract or significant constraint
  changes: new or changed behavior visible to users or adapters, changed defaults, limits,
  failure semantics, compatibility, privacy or safety guarantees, or an accepted/rejected
  alternative.
- Record accepted decisions with trade-offs in an ADR and stable owner decisions in
  `product-decisions.md`. Update the owning document in the same change.
- Never record status churn ("now implemented", "synced on a date"), implementation path or
  symbol inventories, or test file lists. Name the idea and the rule; the code shows the rest.
- One fact has one home. Other documents orient in one sentence and link to the owner.

## Ownership

| Question | Authoritative source |
|---|---|
| What did the owner approve, exclude or defer? | `product-decisions.md`, keeping decision numbers stable |
| Why was an alternative selected or rejected? | Existing ADR, or the owning document when no ADR holds the rationale |
| Which context owns a concept or may import another? | `architecture/contexts.md` |
| Which domain states and transitions are legal? | `architecture/domain-model.md` |
| What must a caller or adapter guarantee? | The architecture contract document for that area |
| How does a workflow coordinate its components? | The architecture pipeline for that area |
| What does the user see and experience? | The relevant `design/` document for meaning, accessibility requirements and explicitly mandated wording; code is authoritative for incidental UI copy and exact accessible labels |
| How must frontend code synchronize and recover? | `standards/frontend-state.md` |
| How should behavior be verified? | The relevant testing standard |
| What remains unverified? | The owning topic's verification section, indexed from `product-decisions.md` |

### Boundaries

- Providers own adapter protocols, capabilities and failure semantics; engines own the registry,
  profiles and validation; settings contracts own configuration validation, compatibility and
  update semantics.
- Echo cancellation owns the hybrid pipeline and hardware gates (the echo-dominance gate and its
  diagnostics were removed; ADR-0019 is historical); barge-in
  owns interruption decisions, fallback and budgeting; the voice design owns the switch and
  feedback.
- Statistics owns ledger attribution, unknown-versus-zero pricing and snapshot semantics;
  persistence owns transactions and storage; the statistics design owns presentation.
- Chat contracts own replay, truncation and terminal events; the chat design owns rendering and
  disclosure.
- Runtime owns configuration, startup, shutdown and build constraints; project structure owns
  where code belongs.
- Tests: the testing standard owns levels and patterns; the voice testing standard owns timing,
  hardware and measurement; the integration testing standard owns the manual provider suite.

## Document structure

```markdown
# Topic name

Status: Current
Scope: what this document owns.

## Contract

## Invariants

## Failure and cancellation

## Compatibility

## Verification and pending gates

## References
```

Use only applicable sections; add descriptive topic headings where needed. Planned proposals use
`Status: Planned` and separate accepted requirements from open questions.

## Writing rules

| Rule | Requirement |
|---|---|
| Language | English prose; keep code identifiers and error strings exact |
| Content | Ideas, reasons, decisions, contracts and durable constraints; no implementation paths, symbol or test catalogs, or status narratives |
| Section size | At most 3,000 estimated tokens or 12,000 characters per independently readable section, examples included |
| Line length | At most 160 characters outside fenced code, tables and indivisible URLs |
| Tables | One fact per row; at most 300 characters per row unless a link target requires more |
| Headings | One H1; descriptive H2/H3 headings; stable, searchable wording; no skipped levels |
| Navigation | Relative Markdown links; link to the owning section directly when practical |
| ADR references | Link by number and descriptive title; do not restate amendment histories |
| Status | One status line per document; label mixed-status sections explicitly |
| Pending gates | The owning topic states what is unverified, the evidence required and the consequence; referrers name the gate and link the owner |
| History | Existing ADRs keep their history; preserve unique non-ADR rationale in the owning document |

Referring documents name a pending gate and link to its owning topic without repeating the
evidence or consequence. Contractual limits, defaults, compatibility-sensitive values and
measured thresholds belong in documentation; incidental implementation constants do not.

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

## Verification statements

A verification section states what evidence is required and whether it exists: automated checks,
manual smoke, owner hardware, or a pending gate. Do not list test files or test names; the
relevant suite and the gate are enough. Accepted ADRs are historical records: never edit an
accepted ADR to repair an incoming link; update the referring document instead.

## References

- Catalog and onboarding order: [docs/ai/README.md](../README.md)
- Repository rules and commands: [AGENTS.md](../../../AGENTS.md)
- Context boundaries: [architecture/contexts.md](../architecture/contexts.md)
- Decision records: [docs/ai/decisions/](../decisions/)
