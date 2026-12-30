# ADR-0029: MCP Tools, Trust and Ordered System Instructions

Status: Accepted (2026-12-30); implemented (2026-12-30); amends the configuration rule of
[ADR-0009](0009-profiles-and-secrets.md), the budget rule of [ADR-0014](0014-llm-context-budget.md)
and the MCP metadata reservation of [ADR-0027](0027-reply-activity-and-provider-independent-tts.md);
placement amended 2026-12-30 by [ADR-0030](0030-mcp-supporting-runtime.md); global switch,
access generation and combined tool registry ownership partially superseded by
[ADR-0036](0036-neutral-global-tool-access.md) (2026-12-30: neutral access owns the switch and
generation; MCP switch, trust and binding semantics unchanged)
Date: 2026-12-30
Deciders: owner

## Context

App tools came only from the custom-only registry, empty by default; there was no way to add
tools from external Model Context Protocol servers. The system prompt was a single profile field,
so reusable rules could not be ordered, toggled or managed independently. The LLM context budget
dropped tool definitions when room was tight, which silently removes capabilities once MCP tools
exist. MCP server configuration also needs plaintext environment/header values, which conflicts
with the profile-secrets rule unless explicitly bounded.

## Decision

- **MCP configuration in the existing config file.** `config.json` keeps its path (`LILY_CONFIG`,
  else `<configDir>/config.json`) and its scalar keys and gains an optional `mcpServers` map.
  Servers have `type: "stdio"` (command, args, env) or `type: "http"` (Streamable HTTP `url`,
  `headers`); unknown fields, `secretRef` and OAuth fields are rejected. Plaintext MCP `env` and
  `headers` values are the only secret exception, stored only in this hand-edited file; values
  are never exposed to the UI or logs (only key names and a query/fragment/credential-free URL
  are shown) and errors redact them. Engine profile secrets keep the existing rules of
  [ADR-0009](0009-profiles-and-secrets.md): derived reference, keyring, environment/`.env`
  fallback, never stored in profiles or `config.json`.
- **Trust fingerprint and manual lifecycle.** A SHA-256 fingerprint covers the normalized
  server configuration including type, command, args, env values, URL and header values;
  unrelated settings such as `logLevel` are excluded. A server never starts until its exact
  current fingerprint is confirmed and saved in settings. Any configuration change, including
  an env or header value, requires new confirmation, stops the old session and invalidates its
  tools. Reload is manual and re-reads only `mcpServers`: an invalid server entry keeps the last
  working server with a configuration warning, a file-level parse/limit error keeps all working
  servers and reports a reload error, and returning to the same valid configuration clears the
  warning without reconnecting. Trust revocation removes the stored fingerprint; when that save
  fails, an in-memory revocation keeps the server denied until restart and the failure is
  surfaced. Startup reads the section and connects trusted, enabled servers asynchronously;
  per-server configuration problems are reported on the entry and do not abort startup.
- **Preferences and enablement.** `settings.json` stores the global MCP switch (default on),
  per-server and per-tool switches (missing entries mean enabled), trust fingerprints and ordered
  instructions. New tools exposed by a trusted server are enabled automatically. The global
  switch gates all offered tools, including custom registry tools, and invalidates current tool
  bindings; disabling a server stops it and removes its tools; disabling a tool removes only that
  tool. Changes apply from the next reply.
- **Per-reply binding and revocation before dispatch.** Each reply captures its offered tool
  definitions and a binding to the concrete server/configuration/session instance when prepared.
  Tool names are stable, provider-safe and unique across servers and built-in tools. A model call
  executes only if the offered name and exact binding are still current, trusted and enabled at
  dispatch; otherwise it returns an error tool result without dispatching. Config, trust,
  reconnect or switch changes produce a new binding or remove it, so a stale reply cannot reach a
  replacement server, and server/tool switches are checked again immediately before dispatch.
- **Trust boundaries and safe errors.** Trust confirmation allows running or contacting that exact
  server; it does not trust its output as instructions. stdio servers run with user permissions
  and are not sandboxed; the child receives an allowlisted subset of the parent environment plus
  configured env, with the parent's `PATH` inherited and not pinned for command lookup or the
  child. HTTP requires HTTPS except loopback HTTP, rejects credentials in URLs, fragments,
  redirects and transport-managed headers. Server descriptions, schemas and tool results are
  untrusted model content: images, audio and embedded resources are omitted, and results and
  errors are bounded and sanitized. OAuth, skills and code mode are not implemented.
- **Ordered system instructions.** Named, toggleable instructions are stored in order in
  `settings.json`: at most 64, unique IDs, trimmed name up to 100 runes, trimmed content up to
  16 KiB. Enabled non-blank instructions are appended in order after the active LLM profile's
  system prompt and before any transient directive, separated by blank lines, for text and voice
  alike. The list is snapshotted once per send before any message is written; a read error fails
  the send, changes apply from the next reply, and instructions are never stored in dialogue.
- **Budget amendment.** Tools are never dropped to fit the context window. The full effective
  system prompt (base prompt, enabled instructions and transient directive), all offered tool
  definitions, the output reserve and request overhead are counted; history is still trimmed as
  whole groups newest to oldest. If the prompt and tools leave no room, the newest group does not
  fit, or a tool-round transient tail overflows, the turn fails with `ErrContextBudgetExhausted`
  before a model call or next round. This amends [ADR-0014](0014-llm-context-budget.md).

## Alternatives considered

| Alternative | Verdict |
|---|---|
| Keep MCP env/headers in keyring-backed secret references | Rejected: MCP servers consume env/header maps; per-key references complicate hand-edited config and trust review. The exception is MCP-only, redacted and trust-gated. |
| Auto-start configured servers or trust on first use | Rejected: editing a file must not launch arbitrary commands or send headers without explicit per-fingerprint confirmation. |
| Drop tools when the window is tight | Rejected: silent capability loss breaks configured tools; failing before the request keeps behavior predictable. |
| Fold instructions into the profile system prompt | Rejected: ordering, toggles and CRUD are separate setting concerns; composition stays explicit and non-persisted per turn. |
| Sandbox stdio servers and pin parent `PATH` | Not implemented; the user-permissions and unpinned-`PATH` boundary is documented and reviewed through trust confirmation. |
| OAuth, skills or code mode | Not implemented; OAuth fields are rejected by configuration validation. |

## Consequences

- Simpler: external tools are configured in one file and reviewed by fingerprint; reusable prompt
  fragments have an order and switches; budget behavior is explicit.
- Risks accepted: plaintext MCP credentials live in `config.json`; stdio servers run with user
  permissions without sandboxing or pinned `PATH`; trusted server output can still influence the
  model and must be treated as untrusted data; a failed trust-revocation save denies the server
  only until restart; instructions and tool definitions compete for the same context window.
- Placement: MCP is a standalone supporting runtime in `internal/mcp`, not a bounded context;
  bootstrap owns wiring, the combined tool registry and tools/UI adapters
  ([ADR-0030](0030-mcp-supporting-runtime.md)).
- Verification: automated Go tests cover configuration validation and redaction, MCP trust,
  reload, revocation, bindings and dispatch denial, settings and instruction limits, prompt
  composition and budget refusal; frontend pure modules cover MCP/instruction state. Live
  third-party MCP servers, native desktop smoke and real-provider tokenization remain manual or
  pending ([settings-contracts.md](../architecture/settings-contracts.md#verification-and-pending-gates),
  [design/settings.md](../design/settings.md#verification-and-pending-gates)).

See [ADR-0009](0009-profiles-and-secrets.md), [ADR-0014](0014-llm-context-budget.md),
[ADR-0025](0025-standalone-tools.md), [ADR-0027](0027-reply-activity-and-provider-independent-tts.md),
[ADR-0030](0030-mcp-supporting-runtime.md),
[settings-contracts.md](../architecture/settings-contracts.md),
[conversation-contracts.md](../architecture/conversation-contracts.md),
[runtime.md](../architecture/runtime.md), [domain-model.md](../architecture/domain-model.md),
[design/settings.md](../design/settings.md), [product-decisions.md](../product-decisions.md) item 67.
