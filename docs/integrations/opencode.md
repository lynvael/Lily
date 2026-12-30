# OpenCode integration

Status: Planned (not implemented; design research for a future app tool/subagent)
Scope: planned OpenCode tool direction, verified OpenCode 2.x HttpApi observations, risks and
required revalidation. `internal/integrations` contains only the root channel contract
(`ChannelKind`, `ChannelRef{Kind, ExternalRef}`, `ChannelResponder.SendText` outbound text); no
OpenCode runtime, adapter, consumer, registry, permission wiring, turn driver or
`adapters/integrations` package exists, and OpenCode is a model-invoked `tools.Tool` role, not a
channel.

## Planned direction

OpenCode is a future **app tool/subagent** Lily's main model can invoke for tasks, implemented as
a `tools.Tool[Event]` (standalone tools package, bridged by bootstrap through
`conversation/ports.ToolExecutor`) rather than a channel or external turn driver. It keeps its
own session, shows its own dialogue in a **separate window** (like claudian for Obsidian), and
owns its project selection: Lily has no project/workspace model (ADR-0028). Lily does not build
an agent harness or drive OpenCode as an external turn: the former
`BeginExternalTurn`/`ExternalTurn` API was removed from `conversation/app`; no external-turn flow
exists. OpenCode is not a Lily LLM engine (own sessions, models, tools, permissions), so it is not
a `ChatModel` ([engines.md](../architecture/engines.md),
[providers.md](../architecture/providers.md)). It does not import `internal/integrations`; the
channel contract there is only `ChannelKind`, `ChannelRef{Kind, ExternalRef}` and
`ChannelResponder.SendText` outbound text. Owner decisions:
[product-decisions.md](../product-decisions.md) items 14 and 66; extension point:
[ADR-0006 app tools](../decisions/0006-app-tools.md),
[ADR-0025 standalone tools package](../decisions/0025-standalone-tools.md),
[ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md).

## Verified OpenCode 2.x HttpApi observations

Checked 2026-12-23 against the OpenCode docs and the claudian reference. API status:
**Experimental HttpApi** (`info.version: 0.0.1`, "Experimental HttpApi surface for selected
instance routes"; 214 operations / 628 schemas in the OpenAPI document); the contract may change
between versions. Sources: [API](https://opencode.ai/docs/build/api)
([OpenAPI](https://opencode.ai/docs/openapi.json)),
[client guide](https://opencode.ai/docs/build/client.md),
[CLI/service](https://opencode.ai/docs/cli.md).

### Endpoints

| Purpose | Method and path | Body / response (per OpenAPI) |
|---|---|---|
| Server information | `GET /api/info` | `ServerInfo`: `version`, `pid`, `hostname?`, `urls[]`, `paths.tmp`, `capabilities?` |
| Create session | `POST /api/session` | Body `id?`, `parentID?`, `title?`, `agent?`, `model?`, `location?`, `metadata?`, `permissions?`; response `{"data": Session.Info}`; same `id` idempotent; `location` defaults to server working directory |
| List/get/delete | `GET /api/session`, `GET/DELETE /api/session/{sessionID}` | `SessionsResponse` (`data[]`, `cursor`) / `Session.Info` |
| Send prompt | `POST /api/session/{sessionID}/prompt` | Body `text` (required), `id?` (idempotency), `files?`, `agents?`, `skills?`, `metadata?`, `delivery?` (`"steer"`\|`"queue"`), `resume?`; response `{"data": Session.Inbox.User}`; **returns after queueing, not on completion** |
| Session messages | `GET /api/session/{sessionID}/message`, `GET .../message/{messageID}` | Final reply/reconciliation after reconnect; cursor `limit` (≤200), `cursor`, `order=asc\|desc` (confirmed by claudian) |
| Interrupt | `POST /api/session/{sessionID}/interrupt` | Stop the current execution |
| Wait | `POST /api/experimental/session/{sessionID}/wait` | Experimental; alternative is events |
| Events | `GET /api/event?types=...` | `text/event-stream`; `data` is `V2EventEncoded` (JSON string of the event) |

### Events

- **Live-only**: no replay, no `Last-Event-ID`; events during a break are lost; a slow consumer
  causes overflow and stream break. A late subscriber after reconnect gets only
  `server.connected` — reconcile state via REST.
- Filtered by `types` (`session.text.delta`, `session.text.ended`,
  `session.execution.started|succeeded|failed|interrupted`, `session.idle`, `server.connected`),
  **not by session** — filter by `sessionID` on the Lily side. The client guide warns: buffer
  events before slow processing.
- `session.text.delta` data: `{sessionID, assistantMessageID, ordinal, delta}`;
  `session.text.started/ended`, `session.execution.*`, `session.idle`.
- Message IDs (`Session.Message.ID`) match `^msg_`; session IDs are `Session.ID`.

### Authentication and server ownership

- Docs: `OPENCODE_PASSWORD`; pairing `POST /api/pair` → `{code, expires_in}`, then
  `GET /auth/connect/{code}` for a JSON request returns `{token}`, used as the password; the
  client example sends `authorization: Bearer <token>`.
- Self-launched server (claudian): `OPENCODE_PASSWORD` +
  `Authorization: Basic base64("opencode:"+password)`, query `location[directory]`.
- External server: Lily's exact scheme (Bearer pairing token vs Basic login `opencode`, `401`
  behavior) is ambiguous in the docs — **verify on a live server before implementation**; cover
  with a contract test.
- OpenCode 2.x runs a shared background service by default (`opencode serve --service`,
  `--server http://localhost:4096`); without `OPENCODE_PASSWORD` the password is generated each
  start.
- Lily is planned not to start/stop the server: the user sets `endpoint` in future integration
  settings; the password secret reference is an integration setting (distinct from derived
  engine-profile `LILY_<TYPE>_<ID>`). Bind to localhost only; never publish externally; `location`
  is an integration setting. Server ownership (who launches OpenCode, which directory) is an
  **open question**; planned model: external server.

### claudian reference findings

Obsidian plugin [YishenTu/claudian](https://github.com/YishenTu/claudian) (supports OpenCode among
agents; studied 2026-12-23 via a shallow clone of `main`); no code copied — patterns and confirmed
paths/fields only.

- **Version:** OpenCode v2 only; v1 rejected (`Unsupported OpenCode version`) via `--version`.
- **Launch:** `opencode serve --stdio --hostname 127.0.0.1 --port 0`, random base64url
  `OPENCODE_PASSWORD`, header `Authorization: Basic base64("opencode:"+password)`, endpoint from
  the readiness JSON line on stdout, `location[directory]=cwd` on every request.
- **Events:** `GET /api/event` SSE; waits for `server.connected` with timeout; parses
  `{type, data}`; on break fails explicitly and re-reads native history (no silent retry);
  multi-line `data`, event size limit.
- **History/resync:** `GET /api/session/{id}/message?limit=&cursor=&order=asc|desc`, max 200 per
  page, newest-first with growing page size, repeated-cursor detection, assembles `info`+`parts`.
  Lily: page backwards from the tail; deduplicate by message IDs/ordinal.
- **Model catalog:** `/api/model` (`enabled` only), `/api/provider`; an empty catalog may take up
  to ~60 s after readiness — poll with a deadline; `/api/integration` is a readiness probe; never
  treat an empty catalog as an immediate error.
- **Prompt/queue:** `POST /api/session/{id}/prompt` with client `id` (idempotency) and
  `delivery: 'steer'`; `POST .../command`, `.../compact`; waits for admission and user-message
  boundaries; undelivered steer recalled via `DELETE /api/session/{id}/inbox/{id}` (groundwork for
  barge-in).
- **Interruption:** `POST /api/session/{id}/interrupt?resume=false`; waits for
  `session.execution.interrupted`; cancelled prompt stays in native history; reconcile messages
  after interrupt.
- **Permissions/forms:** `permission.asked` →
  `POST /api/session/{sessionID}/permission/{id}/reply` `{decision: 'once'|...}`;
  `form.created` → `POST .../form/{id}/reply` `{answer}` or `DELETE`; pending forms via
  `GET /api/form`; modes `normal` (ask) and `yolo` (auto-`once`);
  `permission.replied`/`form.replied` close the wait.
- **Sessions/persistence:** `POST /api/session` with `location.directory`, `agent`; resume
  `GET /api/session/{id}` (404 → missing); ephemeral sessions deleted with
  `DELETE /api/session/{id}` on dispose; bound to `OPENCODE_DB` (different DBs = different server
  processes); OpenCode owns history; delete only ephemeral sessions created by Lily.
- **Settings/profiles:** provider config (CLI path per host, env, aliases/visible models,
  thinking); claudian profiles (model+effort+permission mode+prompt) in
  `.claudian/profiles/<id>.json` are a separate plugin feature; Lily profiles
  (model/engine/endpoint/secret) stay in `profiles.json`, not OpenCode.

## Mapping into Lily (planned)

Not mapped to Lily turns through an external-turn API: OpenCode owns its session, project
selection and window. It is planned as a model-invoked `tools.Tool[Event]` (extension point of
[ADR-0006 app tools](../decisions/0006-app-tools.md) and
[ADR-0025 standalone tools](../decisions/0025-standalone-tools.md)), not a `ChatModel` and not a
channel or turn driver. No persistent dialogue link or binding contract is designed yet:
`internal/integrations` is a root channel contract only (`ChannelKind`, `ChannelRef{Kind,
ExternalRef}`, `ChannelResponder.SendText` outbound text); tool integration uses `tools.Tool`
separately without importing it; the two roles are not mutually exclusive.

| Lily / tool concern | OpenCode | Note |
|---|---|---|
| Tool invocation | Future `tools.Tool[Event]` | Main model invokes OpenCode for a task; OpenCode uses its own window; result returns to the model (planned) |
| Dialogue link (if needed) | `sessionID` | Future design only; no binding domain/port/repository exists |
| User prompt | `POST /api/session/{id}/prompt` with `prompt.text` | Client-generated `id` (`msg_...`) for idempotency (as claudian) |
| Reply delta | `session.text.delta` | Deduplicate by `(assistantMessageID, ordinal)`; ignore other sessions |
| Reply completion | `session.text.ended` + `session.execution.succeeded`, or `session.idle` with `outcome: succeeded` | Read final text via `GET /api/session/{id}/message/{messageID}` on mismatch/reconnect |
| Error | `session.execution.failed` / `session.idle.outcome: failed` | Structured error without secret leaks |
| Cancellation | `POST /api/session/{sessionID}/interrupt` | Wait for `session.execution.interrupted` |
| Tools, reasoning, permissions | `session.tool.*`, `session.reasoning.*`, `permission.asked` | Not part of the main reply; reasoning ignored; permissions not auto-confirmed |

Future flow: the model calls the OpenCode `tools.Tool` from a Lily turn → the tool routes
prompt/events to OpenCode and/or opens its separate window → result returns as a tool result. No
`BeginExternalTurn`/`ExternalTurn` exists.

## Adapter boundaries (planned, not created)

- No OpenCode runtime, adapter, consumer, registry, permission wiring or `adapters/integrations`
  package exists; `internal/integrations` is the root channel contract only and is not imported by
  a tool role.
- A future OpenCode tool adapter would implement `tools.Tool[Event]` (with HTTP client, base URL,
  auth header, timeouts, OpenAPI-derived DTOs/JSON tags, SSE parser with multi-line `data`,
  reconnect with backoff and `server.connected` resync, conversion to own types; no OpenAPI types
  in domain/app). It would be constructed once in bootstrap via `newToolExecutor`; session
  selection/creation, prompt retry only on network error before ACK (same-`id` retry safe),
  idempotency key and mapping to the tool result stay in that tool/adapter, not in `conversation`.
- The one dialogue and `Voice` know nothing about OpenCode; the main model calls the future
  `tools.Tool` through conversation's injected `ToolExecutor` port
  ([conversation-contracts.md](../architecture/conversation-contracts.md),
  [ADR-0025](../decisions/0025-standalone-tools.md),
  [ADR-0028](../decisions/0028-one-lily-one-history.md)).

## Risks and revalidation before implementation

1. **API experimental:** check `GET /api/info` on connect, pin the supported major, show a clear UI
   error on incompatibility (not silent failure); check the version matrix (1.x `/session/...` vs
   2.x `/api/...`).
2. **SSE without replay:** reconcile via `/message` and `/session` after every break; active turns
   must not hang — timeout/reconciliation moves them to `Fail`/`Cancel`.
3. **Prompt asynchrony:** the reply arrives only via events/polling; a returned `POST /prompt` is
   not completion.
4. **Authentication:** external-server scheme (Bearer pairing token vs Basic `opencode:<password>`)
   and `401` behavior **require verification**; store password/token only via `SecretResolver`;
   never log it.
5. **Permissions and tools:** OpenCode may request `permission.asked` and execute commands/modify
   files. Planned: never auto-confirm (create sessions with a restricted `permissions` ruleset, or
   ignore requests until the owner decides); surface permission policy and answers through the
   interaction port; never send permission events as text to the user. Lily permission contracts
   (`internal/permissions`) are types/interfaces only, with no permission checks, approval UI or
   wiring; OpenCode does not import `internal/integrations`. Reply format is in the claudian
   findings above.
6. **Server ownership:** who launches OpenCode and in which `location` — open question; planned:
   external server.
7. **Idempotency:** client `id` (`msg_...`) in `prompt`; same-`id` retry safe (confirmed by
   claudian); `409` on reuse is a conflict; cover with a contract test.
8. **Event compatibility:** `session.text.delta/ended`, `session.execution.*` payloads must be
   verified with a test server and pinned as golden fixtures (OpenAPI schemas are the main source;
   mismatch = adapter/version bug).

## Verification and pending gates

Nothing is implemented in the MVP; product decision item 14 fixes the future model (app
tool/subagent with its own window); implementation starts after a separate task. Only the root
channel contract exists in `internal/integrations`; no OpenCode tool, runtime, adapter, consumer,
registry, permission wiring or turn driver exists. Before coding: test bench (Docker or local
OpenCode), golden SSE/REST fixtures, adapter contract tests (`httptest` + recorded fixtures;
[testing.md](../standards/testing.md)). Pending gate: external-server auth scheme and event
payloads must be verified on a live server before implementation.

## References

- [product-decisions.md](../product-decisions.md) items 14 and 66,
  [ADR-0006 app tools](../decisions/0006-app-tools.md),
  [ADR-0025 standalone tools package](../decisions/0025-standalone-tools.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [engines.md](../architecture/engines.md), [providers.md](../architecture/providers.md)
- [contexts.md](../architecture/contexts.md), [ports.md](../architecture/ports.md),
  [conversation-contracts.md](../architecture/conversation-contracts.md),
  [testing.md](../standards/testing.md)
