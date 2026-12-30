# ADR-0032: Pages-First Strict FSD Frontend

Status: Accepted (2026-12-30); phased
Date: 2026-12-30
Deciders: owner
Author: Luno

## Context

Under FSD-lite, Chat combined screen layout, the message thread and the statistics panel.
Switching profiles reached into Settings form validation, and a global store directory
obscured which part of the application owned each state transition. Local subdirectories
would shorten file lists without preventing those dependencies.

## Decision

Replace FSD-lite with strict Feature-Sliced Design (FSD). Start with pages, not a catalog
of reusable parts. The layer order is `app → pages → widgets → features → entities → shared`.
Dependencies may skip layers but must point down. Slices on the same layer cannot import
one another. Consumers use a slice's public index, never its internals.

- **App** owns both window entry points, page mounting and long-lived event subscriptions.
- **Pages** own Chat, Settings and Journal composition and behavior specific to each screen.
- **Widgets** encapsulate substantial autonomous blocks, such as the voice panel.
- **Features** represent distinct user capabilities, not individual buttons.
- **Entities** own reusable domain models, state and presentation.
- **Shared** provides domain-independent UI and utilities, styles and backend infrastructure.

Create a layer directory only when it has content. Keep related files together at the
slice root until a segment such as `ui` or `model` improves navigation. Keep Zustand state
and selectors with their owning slice, not in a global store directory. Business rules
stay outside stores.

Use Steiger as a development dependency through `npm run lint`. Reject upward imports,
imports between slices on the same layer and imports that bypass a slice's public API.
Limit enforcement to these boundaries without requiring segment directories.

## Alternatives and consequences

Local segmentation was cheaper but left cross-screen coupling unchecked. Populating every
layer and segment up front would trade long file lists for deep navigation and premature
abstractions. Pages-first keeps screen changes local. In return, extracting reusable
behavior requires an explicit owner and a public API.

Steiger adds a development dependency but avoids building and maintaining a custom
import analyzer for standard FSD rules.

## Migration and verification

Migrate in runnable phases rather than rewriting both windows at once. Establish shared
infrastructure and reusable models, then move screen composition, autonomous blocks,
capabilities and their state. Remove old paths after their consumers move.

At each phase, run frontend checks and verify both windows. Switching pages must not
interrupt or duplicate reply or voice subscriptions. Preserve Go contracts, mock/Wails
selection and parity, and existing state lifetimes. Verify that Recharts loads only with
the lazy statistics panel.

See [Frontend standards](../standards/frontend.md) and
[Frontend state ownership](../standards/frontend-state.md#state-ownership).
