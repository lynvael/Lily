# ADR-0035: Native Desktop Tools Under the Global Tool Switch

Status: Accepted (2026-12-30); global tool switch and access generation ownership clarified by
[ADR-0036](0036-neutral-global-tool-access.md) (2026-12-30: neutral access and generation; native
tool rules and revocation behavior unchanged)
Date: 2026-12-30
Deciders: owner
Author: Luno

## Context

Lily needs a small set of desktop capabilities without requiring users to configure an
MCP server. Reading local data and changing desktop state carry different risks from
reporting the time. The owner chose to limit what each tool can do and defer separate
permissions for each tool.

## Decision

Provide six built-in tools running with the user's existing rights, without elevation:

- `datetime` reports local and UTC time. `system_info` reports a fixed subset of OS
  and hardware facts, not a general system query.
- `read_file` and `list_directory` provide bounded, read-only access to UTF-8 text
  and non-recursive listings under `configDir/workspace`. Exclude secret-like names.
  If the workspace is unavailable, do not fall back to another directory.
- `open_application` accepts only trusted application IDs. Lily chooses the launch
  target; the model cannot supply executable paths, commands or arguments.
- `clipboard` reads or writes plain text on the Windows system clipboard only when
  invoked. Lily does not monitor clipboard changes.

Use the existing default-on global tool switch for both native and MCP tools. Bind native
calls to the access generation advertised for the reply. Switching tools off revokes
that generation; switching them back on does not revive old calls.

Keep OS access in a supporting adapter consumed only by bootstrap. Its dependencies are
the [standalone tools contract (ADR-0025)](0025-standalone-tools.md), the Go standard
library and `golang.org/x/sys`. This keeps platform concerns out of conversation and
avoids a second execution or authorization path.

## Consequences

Users cannot keep time queries enabled while denying clipboard access. A model call
can read sensitive clipboard text copied from another application or replace it.
Tool arguments and results, including clipboard text and workspace content, can reach
the model provider and persist in local conversation history. Revocation cannot recall
disclosed data or undo a clipboard write or application launch.
