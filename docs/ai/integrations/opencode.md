# OpenCode integration

Status: Planned (not implemented; design research for a future app tool/subagent)
Scope: planned OpenCode direction, OpenCode 2.x research observations, constraints, risks and
revalidation required before implementation. Only the root channel contract exists; no OpenCode
runtime, adapter, consumer, registry, permission wiring or turn driver exists.

## Planned direction

OpenCode is a future app tool or subagent that Lily's main model can invoke for tasks, built on
the standalone tools mechanism ([ADR-0006 app tools](../decisions/0006-app-tools.md),
[ADR-0025 standalone tools package](../decisions/0025-standalone-tools.md)), not as a channel or
external turn driver. It keeps its own session, shows its own dialogue in a separate window, owns
its project selection, and owns its native session history; Lily does not copy or mirror that
history. Lily has no project or workspace model
([ADR-0028](../decisions/0028-one-lily-one-history.md)).

Lily does not build an agent harness and does not drive OpenCode as an external turn; there is
no external-turn API. OpenCode is not a Lily LLM engine: it has its own sessions, models, tools
and permissions, so it is not a chat model ([engines.md](../architecture/engines.md),
[providers.md](../architecture/providers.md)). OpenCode does not use the root channel contract;
the two roles are separate and not mutually exclusive. Owner decisions:
[product-decisions.md](../product-decisions.md) items 14 and 66.

## Research: OpenCode 2.x observations

Evidence class: OpenCode documentation, its published OpenAPI, and observation of a reference
client (claudian), reviewed on 2026-12-23. This is external research for a future design, not a
Lily contract, not approved implementation behavior, and not evidence that any route or behavior
will remain stable. The HTTP API is an experimental surface whose contract may change between
versions.

- Server information reports version, process details and paths. Sessions can be created,
  listed, fetched and deleted; creation accepts an idempotent id, parent, title, agent, model,
  location, metadata and permissions. A repeated id is idempotent, and location defaults to the
  server working directory. Session lookup and deletion are by session id.
- Sending a prompt accepts required text plus an idempotency id, files, agents, skills, metadata,
  delivery mode (steer or queue) and resume. It returns after queueing, not after completion.
  Reusing an idempotency id is safe for retry; a conflict is reported separately. An undelivered
  steered prompt can be recalled from the session inbox by id (reference-client finding; future
  groundwork for barge-in, not a Lily guarantee yet).
- Session messages support cursor paging up to 200 per page in either order with a cursor; they
  are the final-reply and reconciliation path after reconnect or interruption. A reference client
  pages newest first with growing page sizes, detects repeated cursors, assembles message parts,
  and deduplicates by message id and ordinal. Message ids and session ids are distinct
  identifiers.
- Interrupting stops the current execution through the session interrupt endpoint. The reference
  client interrupts with resume disabled (`?resume=false`), waits for the execution-interrupted
  event, and reconciles messages afterward; a cancelled prompt remains in OpenCode's native
  history.
- Events arrive over server-sent events and are live-only: there is no replay and no
  last-event-id, so events during a break are lost, a slow consumer can overflow the stream, a
  late subscriber only receives a connected notice, and the client guide warns to buffer events
  before slow processing. Events are filtered by type, not by session; session filtering must be
  applied on the consumer side. Delta events carry session id, assistant message id, ordinal and
  text; other event families cover text start/end, execution start/success/failure/interruption,
  idle and permission/form activity.
- Permission and form requests are interactive flows: a permission question is answered through
  a session-scoped permission reply; a created form is answered through a form reply or deleted;
  pending forms can be listed; the reference client supports an asking mode and an auto-allow
  mode; permission-replied and form-replied events complete the wait. Lily must not inherit an
  auto-allow mode.
- OpenCode 2.x runs a shared background service by default, can be launched as a local service,
  and generates a password each start when none is configured. The reference client gates on
  version 2, starts its own server on loopback, injects the password, and passes the working
  directory as location per request. Its model catalog may take up to about a minute to populate
  after readiness, so an empty catalog is not an immediate error.
- Session persistence is bound to `OPENCODE_DB`: different databases mean different server
  processes and different histories. A session id is meaningful only against the server and
  database that created it; a client cannot assume it can reopen a session against another
  database instance.
- Authentication for an external server is ambiguous in the documentation: pairing issues a
  token used as a bearer credential, while a self-launched server uses Basic authentication with
  the configured password. This scheme and its 401 behavior must be verified on a live server
  before implementation.

Reference-client observations confirm the version gate, startup and auth patterns, explicit event
failure with native-history resync, repeated-cursor detection, queue steering and inbox recall,
no-resume interruption, permission/form reply flow, ephemeral-session cleanup and `OPENCODE_DB`
isolation. No code is copied; these are research notes, not requirements.

## Planned mapping into Lily (proposal only)

Nothing in this section is implemented or approved for implementation; it records the proposed
mapping to validate with a separate task.

| Concern | Observed OpenCode behavior (research) | Planned Lily rule |
|---|---|---|
| Invocation | Session prompt and event stream | Main model calls a future tool from a Lily turn; result returns as a tool result; OpenCode uses its own window; no external turn |
| History ownership | OpenCode owns native history | Lily does not mirror or own it; Lily creates ephemeral sessions only when needed and deletes only ephemeral sessions Lily created, never user-owned sessions |
| Session isolation | Sessions bound to `OPENCODE_DB` and a server instance | Treat session id as valid only for the configured server and database; verify server identity on connect; never assume sessions cross databases |
| User prompt | Prompt returns after queueing; idempotency id; steer or queue delivery | Client-generated idempotency id; same-id retry is safe, reuse is a conflict; default delivery and inbox recall to be confirmed before use |
| Reply delta | Live delta events | Deduplicate by message id and ordinal; ignore other sessions; buffer before slow processing |
| History resync | Cursor message pages up to 200 per page | Page backwards from the tail; detect repeated cursors; deduplicate by message id and ordinal; reconcile after reconnect or interrupt |
| Event-stream break | Live-only events with no replay; reference client fails explicitly and re-reads history with no silent retry | Fail the active exchange explicitly with no silent retry, reconcile through REST messages and sessions, and time out or fail/cancel turns that cannot reconcile |
| Completion | Text-ended and execution events | Reconcile final text through the message endpoint on mismatch or reconnect |
| Errors | Execution failed events | Structured errors without secret leaks |
| Cancellation | Interrupt endpoint; no-resume interrupt with interrupted event; cancelled prompt stays in native history | Interrupt without resume, wait for the interrupted event, reconcile messages after interrupt; never assume cancellation removed history |
| Permissions and forms | Permission asks and form requests with reply actions; pending forms list; ask or auto-allow mode | Never auto-confirm; use a restricted permission ruleset or surface the request through an interaction boundary; answer or dismiss explicitly; never send permission or form events as chat text; never enable auto-allow |
| Tools and reasoning | Separate tool and reasoning events | Not part of the main reply; reasoning ignored; tool activity mapped only when needed |

No persistent dialogue link or binding contract is designed yet. All OpenCode protocol, session
selection, resync and retry logic belong to the future tool adapter, never to conversation or
voice; conversation sees only its tool executor port
([conversation-contracts.md](../architecture/conversation-contracts.md),
[ADR-0028](../decisions/0028-one-lily-one-history.md)).

## Risks and revalidation before implementation

1. **Experimental API:** check server information on connect, pin the supported major and show a
   clear UI error on incompatibility, never a silent failure; check version compatibility and
   confirm endpoint shapes against a live server.
2. **Events without replay:** a stream break must fail explicitly with no silent retry, reconcile
   messages and sessions through REST, and never leave active turns hanging — timeout or
   reconciliation moves them to failed or cancelled. Verify repeated-cursor detection and
   deduplication across paging; buffer events before slow processing.
3. **Asynchronous prompts:** the reply arrives only through events or polling; a returned prompt
   call is not completion. Verify steer/queue delivery and inbox recall semantics before relying
   on them.
4. **Authentication:** the external-server scheme and 401 behavior must be verified; store the
   password or token only through the secret resolver and never log it. The planned model is an
   external server supplied by the user, bound to localhost only and never published externally.
5. **Permissions, forms and tools:** OpenCode may ask for permission, present forms, execute
   commands or modify files. Never auto-confirm and never use an auto-allow mode; use a
   restricted permissions ruleset on created sessions or ignore requests until the owner decides;
   surface permission and form requests through an interaction boundary and never send them as
   chat text. Lily permission support is contracts only.
6. **Server ownership and session isolation:** who launches the server and with which location
   remains an open owner question. Sessions are bound to `OPENCODE_DB` and a server instance;
   verify identity before assuming a session exists, and never carry session ids across database
   or server instances.
7. **Interruption:** verify no-resume interrupt semantics, wait for the interrupted event and
   reconcile messages after interrupt; a cancelled prompt remains in native history.
8. **Idempotency:** same-id prompt retry is safe; reusing an id is a conflict. Cover with contract
   tests.
9. **Session cleanup:** delete only ephemeral sessions created by Lily; OpenCode owns history and
   user-owned sessions must never be deleted.
10. **Event compatibility:** event payloads must be verified against a test server and pinned as
    golden fixtures; a mismatch is an adapter or version bug.

## Verification and pending gates

Nothing is implemented; product decision item 14 fixes the future role (app tool/subagent with
its own window), and implementation starts only after a separate task. Before coding, a test
bench, recorded event and REST fixtures, and adapter contract tests are required
([testing.md](../standards/testing.md)). Pending gates: external-server authentication, event
payloads, permission/form reply flows, interrupt/resume behavior and session isolation must be
verified on a live server before implementation; research observations are not verification.

## References

- [product-decisions.md](../product-decisions.md) items 14 and 66,
  [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0025 standalone tools package](../decisions/0025-standalone-tools.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [engines.md](../architecture/engines.md), [providers.md](../architecture/providers.md)
- [contexts.md](../architecture/contexts.md), [ports.md](../architecture/ports.md),
  [conversation-contracts.md](../architecture/conversation-contracts.md),
  [testing.md](../standards/testing.md)
