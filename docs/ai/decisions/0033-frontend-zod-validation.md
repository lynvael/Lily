# ADR-0033: Zod for Frontend Validation

Status: Accepted (2026-12-30); phased
Date: 2026-12-30
Deciders: owner
Author: Luno

## Context

TypeScript types do not validate runtime input. Handwritten checks can drift when several
screens accept the same values. Relying on Go alone would defer feedback until submission.

## Decision

Adopt Zod 4.6.7 for frontend validation. Replace handwritten checks incrementally as their
owners migrate. Reuse schemas where inputs share a contract; keep screen-specific feedback
with the screen. Go remains authoritative: frontend success does not bypass Go validation
or suppress backend errors.

## Alternatives and consequences

Keeping handwritten checks avoids a runtime dependency but leaves each caller responsible
for interpreting the same constraints. Zod provides reusable runtime schemas and runs
locally without a validation service. The trade-off is additional bundle weight and upkeep
of an MIT-licensed dependency. Frontend schemas can still diverge from Go.

## Verification

For each migration, compare accepted and rejected inputs, defaults and field errors with
existing behavior. Verify that mock and Wails agree and that Go rejections remain visible.

See [Dependency policy](../standards/libraries.md#dependency-policy) and
[Contract with Go](../standards/frontend.md#contract-with-go).
