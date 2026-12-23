# OpenCode Integration

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

Lily acts as a **client** of the OpenCode HTTP API: it binds a Lily dialogue to an OpenCode session, sends user text as a prompt and assembles the agent's reply from the event stream. OpenCode is not a Lily LLM engine: it has its own sessions, models, tools and permissions, so it is a separate adapter and supporting context `integrations`, not `ChatModel` ([engines.md](../architecture/engines.md)).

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
| Launch and auth | Launches `opencode serve --stdio --hostname 127.0.0.1 --port 0` itself with `OPENCODE_PASSWORD` (random base64url); header `Authorization: Basic base64("opencode:"+password)`; reads the endpoint from the readiness JSON line in stdout; adds `location[directory]=cwd` to every request | `src/providers/opencode/http/OpencodeHTTPClient.ts`, `runtime/OpencodeCLILaunch.ts` | Confirms the Basic `opencode:<password>` scheme and `location[directory]`; in the MVP Lily connects to an external server — its auth scheme (Bearer pairing token vs Basic) still needs to be checked on a live server |
| Events | `GET /api/event` SSE, waits for `server.connected` with a timeout; parses `{type, data}`; on stream break does not do a silent retry but explicitly fails and re-reads native history; multi-line `data`, event size limit | `http/OpencodeHTTPClient.ts` (`OpencodeSSEDecoder` class) | Same model for Lily: live-only stream, break → reconciliation via REST, no "stuck" turns |
| History and resync | Reads `/api/session/{id}/message?limit=&cursor=&order=asc\|desc` with cursors (max 200 per page; reverse order — from newest with growing page size); checks for the absence of a repeated cursor; assembles messages from `info`+`parts` | `http/OpencodeHTTPHistory.ts`, `history/OpencodeHistoryStore.ts` | For reconciliation after reconnect, take pages backwards from the tail; deduplicate by message IDs/ordinal |
| Model catalog | Reads `/api/model` (only `enabled`) and `/api/provider`; an empty catalog may fill up to ~60 s after server readiness — poll with a deadline; `/api/integration` as a readiness probe | `http/OpencodeNativeModelCatalog.ts`, `http/OpencodeServerService.ts` (`waitForActivation`) | Do not treat an empty catalog as an error immediately; bounded polling with a timeout |
| Prompt and queue | `POST /api/session/{id}/prompt` with `id` (idempotency) and `delivery: 'steer'` for inserting into the inbox; `POST .../command`, `.../compact`; waits for admission confirmation and user message boundaries; recall of an undelivered steer — `DELETE /api/session/{id}/inbox/{id}` | `execution/OpencodeHTTPSessionKernel.ts` | Confirms the semantics of `id`+`steer` and that `POST /prompt` returns the fact of queueing; inbox recall — groundwork for barge-in |
| Interruption | `POST /api/session/{id}/interrupt?resume=false`; waits for `session.execution.interrupted`; the cancelled prompt remains in native history | `execution/OpencodeHTTPSessionKernel.ts` | Use `?resume=false`; after interrupt reconcile messages |
| Permissions and forms | `permission.asked` → `POST /api/session/{sessionID}/permission/{id}/reply` `{decision: 'once'\|...}`; `form.created` → `POST .../form/{id}/reply` `{answer}` or `DELETE`; pending forms when opening a session — `GET /api/form`; modes `normal` (ask) and `yolo` (auto-`once`); `permission.replied`/`form.replied` close the wait | `execution/OpencodeHTTPSessionKernel.ts` (`interact`), `http/OpencodeHTTPForms.ts`, `permissionModes.ts` | In the MVP Lily does not auto-confirm permissions; lay out the policy and answers to permission/form through the interaction port |
| Sessions and persistence | Creating `POST /api/session` (with `location.directory`, `agent`), resume — `GET /api/session/{id}` (404 → missing); ephemeral sessions are deleted with `DELETE /api/session/{id}` when disposed; bound to `OPENCODE_DB` (different DBs — different server processes) | `execution/OpencodeSessionPersistence.ts`, `runtime/OpencodeBindingDatabase.ts` | The session is the source of truth for history; delete only ephemeral sessions created by Lily |
| Settings/profiles | Provider config (CLI path per host, env, aliases/visible models, thinking); profiles (model+effort+permission mode+prompt) — a separate plugin feature in `.claudian/profiles/<id>.json` | `config.ts`, `settings.ts`, `src/app/profiles/*`, `docs/profiles.md` | Lily profiles (model/engine/endpoint/secret) are stored in the Lily config, not in OpenCode; do not mix |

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
- Lily does not start or stop the OpenCode server in the MVP: the user sets `endpoint` and `secret_ref` in the profile/integration settings. Bind the server only to localhost; do not publish it externally. The session/directory path (`location`) is set by the integration setting.

## Mapping to the domain

| Lily | OpenCode | Note |
|---|---|---|
| `Conversation` ↔ session | `sessionID` | Stored in `ChannelBinding{Channel: "opencode", ExternalRef: sessionID, ConversationID}`. The session is created lazily on the first message or bound to an existing one |
| User message | `prompt.text` | `BeginExternalTurn` creates a user message and a pending reply in `Conversation`; then `POST .../prompt`. In the claudian reference, `id` is generated by the client (format `msg_...`) and passed in `prompt` for idempotency — use the same approach |
| Reply delta | `session.text.delta` | `ExternalTurn.AppendDelta`; deduplication by `(assistantMessageID, ordinal)`, events from other sessions are ignored |
| Reply completion | `session.text.ended` + `session.execution.succeeded` (or `session.idle` with `outcome: succeeded`) | Read the final text via `GET /api/session/{id}/message/{messageID}` on mismatch/after reconnect, then `Complete` |
| Error | `session.execution.failed` / `session.idle.outcome: failed` | `Fail(reason)`; the error text is structured, without secret leaks |
| Cancellation | `POST /api/session/{sessionID}/interrupt` | `CancelGeneration`/`ExternalTurn.Cancel`; wait for `session.execution.interrupted` |
| Tools, reasoning, permission events | `session.tool.*`, `session.reasoning.*`, `permission.asked` | In the MVP they do not enter the reply text; reasoning is ignored, tool events can be shown as a status in the UI (future) |

Flow: `ui/integration_service` or an incoming message → `integrations/app` (binding) → OpenCode adapter (`prompt`, event subscription) → `conversation/app.BeginExternalTurn`/`ExternalTurn` → deltas to the UI/voice output.

## Adapter boundaries

- `adapters/integrations/opencode`: HTTP client (base URL, auth header, timeouts), DTOs and JSON tags of OpenAPI schemas, SSE parser (fields `id`, `event`, `data`; multi-line `data`), reconnect with backoff + `server.connected` as a resync signal, conversion to the integration's own types. No OpenAPI types in domain/app.
- `integrations/app`: bindings, session selection/creation, incoming event handling, mapping to `ExternalTurn`, prompt retry policy (only on a network error before ACK; retry with the same `id` is safe), idempotency key.
- `Conversation`/`Voice` know nothing about OpenCode; voicing an OpenCode reply goes the same way as a regular reply (if the dialogue is voice).

## Risks and what to verify before implementation

1. **API experimental nature**: paths and schemas may change. Check `GET /api/info` on connect, pin the supported OpenCode major version, on incompatibility — a clear error in the UI, not a silent failure. Check the version matrix (OpenCode 1.x `/session/...` vs 2.x `/api/...`).
2. **SSE without replay**: reconnect and state reconciliation (`/message`, `/session`) are mandatory after every break; active turns must not "hang" — a timeout/reconciliation moves them to `Fail`/`Cancel`.
3. **Prompt asynchrony**: the reply arrives only via events/polling; `POST /prompt` returning must not be considered completion.
4. **Authentication**: for an external server, the header scheme (Bearer pairing token vs Basic `opencode:<password>`) and behavior on `401` remain **requiring verification**; store the password/token only via `SecretResolver`; do not log.
5. **Permissions and tools**: OpenCode may request `permission.asked` and execute commands/modify files. A policy is needed: MVP — do not auto-confirm permissions (create sessions with a restricted `permissions` ruleset or ignore requests until the owner decides), do not send permission events as text to the user. Reply format (as in claudian): `POST /api/session/{sessionID}/permission/{id}/reply` with `{decision: "once"|...}`, forms — `.../form/{id}/reply` / `DELETE`.
6. **Server ownership**: who launches OpenCode and in which directory (`location`) — an open question; in the MVP, an external server.
7. **Idempotency**: the client `id` (`msg_...`) is passed in `prompt`; retry with the same `id` is safe (confirmed by the claudian reference), `409` on ID reuse — handle as a conflict; cover with a contract test.
8. **Event compatibility**: payloads of `session.text.delta/ended`, `session.execution.*` must be verified with a test server and pinned with golden fixtures (OpenAPI schemas are the main source; on mismatch — an adapter/version bug).

Before coding: set up a test bench (Docker/local OpenCode), capture golden fixtures of SSE and REST responses, write adapter contract tests (`httptest` + recorded fixtures, see [testing.md](../standards/testing.md)).
