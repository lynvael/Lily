# OpenCode Integration

Status: planned (not implemented; design research for a future app tool/subagent)
Date: 2026-12-23

**Future model.** OpenCode is a future **app tool/subagent** that Lily's main model can invoke for
tasks; OpenCode keeps its own session and shows its own dialogue in a **separate window** (like
claudian for Obsidian). Lily does not build its own agent harness and is not an external-turn
driver for OpenCode. The former `BeginExternalTurn`/`ExternalTurn` API was removed from
`conversation/app`. This document records the OpenCode HTTP/SSE API research (verified against
claudian and the OpenCode docs) for when the tool is implemented; no code, packages
(`internal/integrations`, `adapters/integrations`) or dependencies exist yet. See
[product-decisions.md](../product-decisions.md) item 14 and [ADR-0006](../decisions/0006-app-tools.md)
(app tool extension point).

OpenCode is not a Lily LLM engine: it has its own sessions, models, tools and permissions, so it is
not a `ChatModel` ([engines.md](../architecture/engines.md)).

Sources (verified 2026-12-23):
- API reference: <https://opencode.ai/docs/build/api> (OpenAPI: <https://opencode.ai/docs/openapi.json>)
- Client guide (SSE, headers, service discovery): <https://opencode.ai/docs/build/client.md>
- CLI/service: <https://opencode.ai/docs/cli.md>

API status in the documentation: **Experimental HttpApi** (`info.version: 0.0.1`, "Experimental HttpApi surface for selected instance routes"; 214 operations / 628 schemas in OpenAPI). The contract may change between OpenCode versions.

## claudian reference

The reference is the Obsidian plugin [YishenTu/claudian](https://github.com/YishenTu/claudian) (supports OpenCode among agents; studied 2026-12-23 via a shallow clone of `main`). We do not copy code — only patterns and confirmed API paths/fields.

| Topic | What claudian does | Paths in the claudian repository | Conclusion for Lily |
|---|---|---|---|
| Version | Supports only OpenCode v2; v1 is explicitly rejected (`Unsupported OpenCode version`), check via `--version` | `src/providers/opencode/runtime/OpencodeVersion.ts` | On connect, check `GET /api/info`/version; pin major 2.x; on mismatch — a clear error |
| Launch and auth | Launches `opencode serve --stdio --hostname 127.0.0.1 --port 0` itself with `OPENCODE_PASSWORD` (random base64url); header `Authorization: Basic base64("opencode:"+password)`; reads the endpoint from the readiness JSON line in stdout; adds `location[directory]=cwd` to every request | `src/providers/opencode/http/OpencodeHTTPClient.ts`, `runtime/OpencodeCLILaunch.ts` | Confirms the Basic `opencode:<password>` scheme and `location[directory]`; when implemented, Lily is planned to connect to an external server — its auth scheme (Bearer pairing token vs Basic) still needs to be checked on a live server |
| Events | `GET /api/event` SSE, waits for `server.connected` with a timeout; parses `{type, data}`; on stream break does not do a silent retry but explicitly fails and re-reads native history; multi-line `data`, event size limit | `http/OpencodeHTTPClient.ts` (`OpencodeSSEDecoder` class) | Same model for Lily: live-only stream, break → reconciliation via REST, no "stuck" turns |
| History and resync | Reads `/api/session/{id}/message?limit=&cursor=&order=asc\|desc` with cursors (max 200 per page; reverse order — from newest with growing page size); checks for the absence of a repeated cursor; assembles messages from `info`+`parts` | `http/OpencodeHTTPHistory.ts`, `history/OpencodeHistoryStore.ts` | For reconciliation after reconnect, take pages backwards from the tail; deduplicate by message IDs/ordinal |
| Model catalog | Reads `/api/model` (only `enabled`) and `/api/provider`; an empty catalog may fill up to ~60 s after server readiness — poll with a deadline; `/api/integration` as a readiness probe | `http/OpencodeNativeModelCatalog.ts`, `http/OpencodeServerService.ts` (`waitForActivation`) | Do not treat an empty catalog as an error immediately; bounded polling with a timeout |
| Prompt and queue | `POST /api/session/{id}/prompt` with `id` (idempotency) and `delivery: 'steer'` for inserting into the inbox; `POST .../command`, `.../compact`; waits for admission confirmation and user message boundaries; recall of an undelivered steer — `DELETE /api/session/{id}/inbox/{id}` | `execution/OpencodeHTTPSessionKernel.ts` | Confirms the semantics of `id`+`steer` and that `POST /prompt` returns the fact of queueing; inbox recall — groundwork for barge-in |
| Interruption | `POST /api/session/{id}/interrupt?resume=false`; waits for `session.execution.interrupted`; the cancelled prompt remains in native history | `execution/OpencodeHTTPSessionKernel.ts` | Use `?resume=false`; after interrupt reconcile messages |
| Permissions and forms | `permission.asked` → `POST /api/session/{sessionID}/permission/{id}/reply` `{decision: 'once'\|...}`; `form.created` → `POST .../form/{id}/reply` `{answer}` or `DELETE`; pending forms when opening a session — `GET /api/form`; modes `normal` (ask) and `yolo` (auto-`once`); `permission.replied`/`form.replied` close the wait | `execution/OpencodeHTTPSessionKernel.ts` (`interact`), `http/OpencodeHTTPForms.ts`, `permissionModes.ts` | Planned policy: Lily does not auto-confirm permissions; lay out the policy and answers to permission/form through the interaction port |
| Sessions and persistence | Creating `POST /api/session` (with `location.directory`, `agent`), resume — `GET /api/session/{id}` (404 → missing); ephemeral sessions are deleted with `DELETE /api/session/{id}` when disposed; bound to `OPENCODE_DB` (different DBs — different server processes) | `execution/OpencodeSessionPersistence.ts`, `runtime/OpencodeBindingDatabase.ts` | The session is the source of truth for history; delete only ephemeral sessions created by Lily |
| Settings/profiles | Provider config (CLI path per host, env, aliases/visible models, thinking); profiles (model+effort+permission mode+prompt) — a separate plugin feature in `.claudian/profiles/<id>.json` | `config.ts`, `settings.ts`, `src/app/profiles/*`, `docs/profiles.md` | Lily profiles (model/engine/endpoint/secret) are stored in the Lily profile catalog (`profiles.json`), not in OpenCode; do not mix |

Reference: <https://github.com/YishenTu/claudian>. Especially useful: `src/providers/opencode/AGENTS.md` (OpenCode v2 limitations), `http/OpencodeHTTPClient.ts` (SSE/auth/stdio-launch), `execution/OpencodeHTTPSessionKernel.ts` (events, inbox, permissions), `http/OpencodeHTTPHistory.ts` (cursor history).

## Verified endpoints (OpenCode 2.x HttpApi)

| Purpose | Method and path | Body/response (per OpenAPI) |
|---|---|---|
| Server information | `GET /api/info` | `ServerInfo`: `version`, `pid`, `hostname?`, `urls[]`, `paths.tmp`, `capabilities?` |
| Create session | `POST /api/session` | Body: `id?`, `parentID?`, `title?`, `agent?`, `model?`, `location?`, `metadata?`, `permissions?`. Response `{ "data": Session.Info }`; repeat with the same `id` is idempotent; `location` defaults to the server's working directory |
| List/get/delete | `GET /api/session`, `GET/DELETE /api/session/{sessionID}` | `SessionsResponse` (`data[]`, `cursor`) / `Session.Info` |
| Send prompt | `POST /api/session/{sessionID}/prompt` | Body: `text` (required), `id?` (idempotency), `files?`, `agents?`, `skills?`, `metadata?`, `delivery?` (`"steer"`\|`"queue"`), `resume?`. Response `{ "data": Session.Inbox.User }`. **Returned after queueing, not after the agent completes** |
| Session messages | `GET /api/session/{sessionID}/message`, `GET .../message/{messageID}` | For reading the final reply/reconciliation after reconnect. Cursor pagination: `limit` (≤ 200), `cursor`, `order=asc\|desc` (confirmed by the claudian reference) |
| Interrupt execution | `POST /api/session/{sessionID}/interrupt` | Stop the current execution |
| Wait for completion | `POST /api/experimental/session/{sessionID}/wait` | Experimental path; alternative — events |
| Events | `GET /api/event?types=...` | `text/event-stream`; the `data` field is `V2EventEncoded` (JSON string of the event) |

Key facts about events (from OpenAPI/the client guide):
- The stream is **live-only**: no replay and no `Last-Event-ID`; events during a break are lost, a slow consumer leads to overflow and stream break. On reconnect, a late subscriber receives only `server.connected` — state must be reconciled via REST.
- The server filters by `types` (e.g. `session.text.delta`, `session.text.ended`, `session.execution.started|succeeded|failed|interrupted`, `session.idle`, `server.connected`), but **not by session** — filtering by `sessionID` is on the Lily side. The client guide also warns: buffer events before slow processing.
- Useful events: `session.text.delta` → `data: { sessionID, assistantMessageID, ordinal, delta }`; `session.text.started/ended`; `session.execution.*`; `session.idle`.
- OpenCode message IDs: `Session.Message.ID` matches `^msg_`; session IDs — `Session.ID`.

**Authentication and launch (the external server scheme requires verification on a live server):**
- The official docs mention `OPENCODE_PASSWORD` and the pairing flow: `POST /api/pair` → `{code, expires_in}`; `GET /auth/connect/{code}` for a JSON request returns `{token}`, which is used as the password. The client example sends the header `authorization: Bearer <token>`.
- The claudian reference for a **self-launched** server confirms: `OPENCODE_PASSWORD` + `Authorization: Basic base64("opencode:"+password)` and `location[directory]` in the query (see the section above). For an **external** server, Lily's exact scheme (Bearer pairing token vs Basic with login `opencode`, behavior on `401`) is not officially fixed unambiguously — **verify before implementation** and cover with a contract test.
- In OpenCode 2.x, a shared background service runs by default (`opencode serve --service`, `--server http://localhost:4096`); without `OPENCODE_PASSWORD` the password is generated on each start.
- Lily is planned not to start or stop the OpenCode server: the user sets `endpoint` in the future integration settings; the password secret reference is an integration setting (distinct from engine profiles, whose profile secret refs are derived `LILY_<TYPE>_<ID>`). Bind the server only to localhost; do not publish it externally. The session/directory path (`location`) is set by the integration setting.

## Mapping to the domain (future app tool/subagent)

OpenCode is not mapped to Lily dialogues through an external-turn API: it owns its session and its
own window. If a future tool needs a persistent link/binding, `ChannelBinding` and
`ChannelBindingRepository` are planned (the `channel_bindings` table exists in the schema, but the
domain/repository are not implemented); the future tool is an app tool of `conversation/app`
(extension point of [ADR-0006](../decisions/0006-app-tools.md)), not a new `ChatModel`.

| Lily / tool concern | OpenCode | Note |
|---|---|---|
| Tool invocation by the main model | future app tool/subagent | The main model decides to invoke OpenCode for a task; OpenCode opens/uses its own dialogue window; the tool result returns to the model (planned, not implemented) |
| Dialogue link (if needed) | `sessionID` | Planned `ChannelBinding{Channel: "opencode", ExternalRef: sessionID, ConversationID}` in SQLite — no repository yet |
| User prompt | `POST /api/session/{id}/prompt` with `prompt.text` | In the claudian reference, `id` is generated by the client (format `msg_...`) and passed for idempotency — use the same approach |
| Reply delta | `session.text.delta` | Future adapter/subscriber; deduplication by `(assistantMessageID, ordinal)`, events from other sessions are ignored |
| Reply completion | `session.text.ended` + `session.execution.succeeded` (or `session.idle` with `outcome: succeeded`) | Read the final text via `GET /api/session/{id}/message/{messageID}` on mismatch/after reconnect |
| Error | `session.execution.failed` / `session.idle.outcome: failed` | Structured error, without secret leaks |
| Cancellation | `POST /api/session/{sessionID}/interrupt` | Wait for `session.execution.interrupted` |
| Tools, reasoning, permission events | `session.tool.*`, `session.reasoning.*`, `permission.asked` | Not part of the main chat reply; reasoning ignored; permissions not auto-confirmed |

Flow (future): the main model calls the future OpenCode app tool/subagent from a Lily turn → the
tool routes the request (prompt, events) to OpenCode and/or opens its separate dialogue window;
the result is returned to the model as a tool result. No `BeginExternalTurn`/`ExternalTurn` and no
external-turn flow exist.

## Adapter boundaries (future, not created)

- `adapters/integrations/opencode` (planned): HTTP client (base URL, auth header, timeouts), DTOs and JSON tags of OpenAPI schemas, SSE parser (fields `id`, `event`, `data`; multi-line `data`), reconnect with backoff + `server.connected` as a resync signal, conversion to the integration's own types. No OpenAPI types in domain/app.
- `integrations/app` / the future tool (planned): session selection/creation, prompt retry policy (only on a network error before ACK; retry with the same `id` is safe), idempotency key, mapping to the app tool result.
- `Conversation`/`Voice` know nothing about OpenCode; the main model calls the future app tool through the registry in `conversation/app`.

## Risks and what to verify before implementation

1. **API experimental nature**: paths and schemas may change. Check `GET /api/info` on connect, pin the supported OpenCode major version, on incompatibility — a clear error in the UI, not a silent failure. Check the version matrix (OpenCode 1.x `/session/...` vs 2.x `/api/...`).
2. **SSE without replay**: reconnect and state reconciliation (`/message`, `/session`) are mandatory after every break; active turns must not "hang" — a timeout/reconciliation moves them to `Fail`/`Cancel`.
3. **Prompt asynchrony**: the reply arrives only via events/polling; `POST /prompt` returning must not be considered completion.
4. **Authentication**: for an external server, the header scheme (Bearer pairing token vs Basic `opencode:<password>`) and behavior on `401` remain **requiring verification**; store the password/token only via `SecretResolver`; do not log.
5. **Permissions and tools**: OpenCode may request `permission.asked` and execute commands/modify files. A policy is needed: planned — do not auto-confirm permissions (create sessions with a restricted `permissions` ruleset or ignore requests until the owner decides), do not send permission events as text to the user. Reply format (as in claudian): `POST /api/session/{sessionID}/permission/{id}/reply` with `{decision: "once"|...}`, forms — `.../form/{id}/reply` / `DELETE`.
6. **Server ownership**: who launches OpenCode and in which directory (`location`) — an open question; planned model — an external server.
7. **Idempotency**: the client `id` (`msg_...`) is passed in `prompt`; retry with the same `id` is safe (confirmed by the claudian reference), `409` on ID reuse — handle as a conflict; cover with a contract test.
8. **Event compatibility**: payloads of `session.text.delta/ended`, `session.execution.*` must be verified with a test server and pinned with golden fixtures (OpenAPI schemas are the main source; on mismatch — an adapter/version bug).

Before coding: set up a test bench (Docker/local OpenCode), capture golden fixtures of SSE and REST responses, write adapter contract tests (`httptest` + recorded fixtures, see [testing.md](../standards/testing.md)). Nothing in this document is implemented in the MVP; item 14 fixes the future model (an app tool/subagent with its own window), and implementation starts after a separate task.
