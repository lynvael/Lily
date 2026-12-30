# Persistence

Status: Current
Scope: storage boundaries and ownership, SQLite connection and transaction requirements, the
single-dialogue schema invariants, repository semantics, migration and legacy-file guard, failure
behavior and operational risks. Ledger rules — [statistics.md](statistics.md); settings and
profile validation — [settings-contracts.md](settings-contracts.md); logging —
[journal.md](journal.md); configuration and startup — [runtime.md](runtime.md); tests —
[testing.md](../standards/testing.md). Decision:
[ADR-0028](../decisions/0028-one-lily-one-history.md).

## Storage boundaries

History lives in SQLite from the start (in-memory history MVP cancelled;
[product-decisions.md](../product-decisions.md)). Storage uses a pure-Go SQLite driver, embedded
SQL migrations and no ORM; one `lily-dialogue.db` per data directory; Windows first.

| Data | Owner | Storage |
|---|---|---|
| Dialogue messages (artifacts and activity index), reply stats, turn writes | `conversation` | SQLite message, tool-call, activity and stats tables |
| Global usage ledger | `usage` | SQLite append-only `usage_records` (no conversation column) |
| Settings, model profile, prompts, preferences, neutral tool switch, MCP switches/trust, ordered instructions | `settings` | JSON `settings.json` (tool switch under compatibility key `mcpEnabled`) |
| Engine profiles | `settings` | JSON `profiles.json` v1 ([ADR-0009](../decisions/0009-profiles-and-secrets.md)) |
| Config (`dbPath`, `logLevel`, `mcpServers`) | `platform/config` | `config.json`; legacy keys ignored; MCP section hand-edited ([ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md)) |
| `lily.log`, `lily.log.1` | `platform/logging` | `<configDir>/lily.log` JSONL, 25 MiB, one `.1` backup ([journal.md](journal.md)) |
| Secrets | `settings` / `platform/secrets` | OS keyring, `.env`/env fallback; `env > keyring > .env`; `LILY_<TYPE>_<ID>` |
| Voice audio, transcripts and presentation events | `voice` | audio not persisted; presentation events spill to SQLite `voice_event_spool` |
| Channel bindings (future) | none yet | no table, domain, port or repository; `internal/integrations` is a root contract only |

- One SQLite adapter serves dialogue, event spool and usage over one database, pool, PRAGMA set
  and migration; it imports only consumer ports, domains and libraries, contexts never import
  it, and usage may use engine pricing value objects ([contexts.md](contexts.md)). No
  integration binding adapter exists.
- Wiring ([runtime.md](runtime.md#startup-and-shutdown)): open (read-only validation of an
  existing non-empty file), migrate, build repositories; clear the spool at start (2 s timeout,
  failure warns) before voice; close order is voice stop (final drain), conversation shutdown,
  MCP session close, database close. The path comes from the composition root.
- In-memory ports are test doubles only; adapter conformance is a compile-time assertion.
  Repositories use domain getters and event-free restore constructors.

### File storage outside SQLite

JSON is not SQLite: settings and profiles sit next to `config.json` in `%APPDATA%\Lily` and are
written atomically (temp file in the same directory, fsync, rename; error prefixes `config:` and
`settings/file:`); platform imports no adapters. A missing file means defaults; validation and
load errors belong to [settings-contracts.md](settings-contracts.md); the only config writer
(key-preserving, atomic, env-locked) belongs to [journal.md](journal.md); paths to
[runtime.md](runtime.md). Profile secrets never go in SQLite or JSON; no secret reference is
persisted (old field ignored, dropped on save); no migration from legacy engine or generic secret
names ([ADR-0009](../decisions/0009-profiles-and-secrets.md)). The single plaintext exception is
MCP server env/headers in the hand-edited `config.json` section
([ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md)); audio is not stored;
PostgreSQL is possible behind ports, not designed.

## Database path and legacy guard

- Default file: Windows `%APPDATA%\Lily\lily-dialogue.db`; Linux later:
  `$XDG_DATA_HOME/lily/`. The legacy multi-conversation `lily.db` is a separate file and is never
  opened, migrated, reset or deleted by Lily.
- Path resolution: process `LILY_DB_PATH` beats `.env` `LILY_DB_PATH`, which beats `config.json`
  `dbPath`, which beats the default. An explicit process or `.env` `LILY_DB_PATH` whose basename
  is `lily.db` fails closed with `config.ErrLegacyDBPath` (any directory). A `config.json` path
  equal to the legacy default `<configDir>/lily.db` is redirected to the sibling
  `<configDir>/lily-dialogue.db`; other custom config paths are preserved.
- Existing non-empty files are inspected through a read-only connection before any write or
  journal-mode change: an incompatible or legacy schema fails with
  `sqlite.ErrIncompatibleSchema` and the file stays byte-for-byte untouched. A clean file opens
  with no `-wal`/`-shm` sidecars during validation.
- There is no upgrade or data transfer from the old database. Legacy rows are not migrated; a
  fresh database starts with the single-dialogue schema.

## SQLite connection and transactions

- Opening creates directories with mode `0o700`, validates an existing file, opens with a 1/1
  pool and pings; errors are wrapped `sqlite: …`; migration is separate. Read-only validation
  uses an immutable read-only URI unless a non-empty `-wal` exists, then a plain read-only URI.
- PRAGMAs (and why): WAL journal — readers do not block the writer and commits are cheaper;
  synchronous NORMAL — WAL keeps crash integrity, only OS or power loss drops the last
  transactions (accepted; FULL is stricter); foreign keys on — needed for cascade deletes on
  every connection; busy timeout 5000 ms — waits for a lock instead of failing with
  `SQLITE_BUSY`; immediate transaction lock — write lock up front, no upgrade deadlock or abrupt
  write `SQLITE_BUSY`.
- Pool of 1 open and 1 idle connection: one writer is SQLite's limit; one connection removes
  in-process lock errors and deadlocks and orders operations; reads wait for an in-flight write
  (transactions are short). Touching the raw pool inside a transaction is forbidden (it
  self-blocks until context cancellation); writes use an immediate transaction, reads a read-only
  transaction. The context reaches every call; cancellation returns `ctx.Err()`.

## Schema invariants

One SQL-only migration creates all tables, constraints and indexes. All application tables are
`STRICT`.

- IDs are `TEXT`: readable prefix plus UUIDv7 (`msg_`, `use_`), no surrogate keys, roughly
  time-sortable; message sequence is a stable monotonic key, never reused, used for history and
  cursors.
- Time is integer unix milliseconds UTC; activity timing keeps nanosecond precision.
- Enum text columns carry `CHECK` constraints that catch mapping errors on write; new enum values
  need a table-recreating migration because SQLite cannot alter `CHECK`.
- Child tool calls, activity rounds, activity entries and message stats cascade with their
  message; activity entries also cascade with their round or tool call through composite foreign
  keys. Usage records have no foreign key to messages and no cascade: deleting a message leaves
  attribution as an unknown id (unattributed view).
- A partial unique index enforces at most one `pending`/`streaming` assistant row; other indexes
  support completion-only context reads, latest assistant stats, global usage order and
  per-message usage reads.
- No version column: one in-process writer and turn serialization exclude concurrent writers;
  optimistic locking is future and changes domain and port.
- Rows map manually into flat structs; unknown enum text → `ErrCorruptData`, never coerced.

### Table-specific semantics

- **Messages**: roles user, assistant and system; statuses pending, streaming, completed, failed
  and cancelled; pending and streaming are assistant-only. Reasoning and activity version are
  nullable assistant-only; null activity version means no index, values >= 1 index an activity
  payload. Rows are append-only except the active assistant row updated by checkpoint, finalize
  and recovery.
- **Tool calls**: positioned under a message, unique record ID per message, FK cascade; typed
  status, error flag, duration (bounded 0..9223372036854) and truncation flag with `CHECK`s.
  Arguments and result are opaque text, not necessarily JSON; clipping and 16 KiB caps stay domain
  rules.
- **Activity rounds and entries**: rounds are unique per message with boundary `open`,
  `tool_calls`, `completed`, `failed`, `cancelled` or `unknown`, and nullable nanosecond
  start/end/duration with ordering and non-negative `CHECK`s. Entries have a stable ID and
  position, cascade to message, round and tool call, and `CHECK`s encode the version-1 shape:
  text entries carry a range and round placement; action entries use tool-boundary placement,
  reference a tool call and have no range; generic entries have no tool call; non-generic entries
  require a round; metadata columns are all null or all set. Restore validates contiguous
  positions from 0 and the domain range, round, reference and timing rules; invalid rows or
  activity rows without a version yield `ErrCorruptData` without a partial aggregate. Unknown
  future activity versions restore as one generic fallback entry; saving keeps the version but
  rewrites entries as that fallback (not lossless). Child writes are changed-only and batched;
  positions and rounds are stable append/update keys (reorder unsupported).
- **Message stats**: 1:1 with a message, FK cascade; scalar totals derive from steps in
  milliseconds and are re-derived on load, where a mismatch is corrupt. Steps form an ordered
  JSON array with nanosecond and millisecond timings (nanoseconds preferred, milliseconds
  fallback), usage and known flag, failure flag, tool name and finish reason; unknown JSON fields
  are ignored (additive); bad JSON, out-of-range nanoseconds, invalid steps or scalar mismatch →
  `ErrCorruptData`; no row → nil stats.
- **Usage records**: append-only global ledger, never updated or deleted; message id exists for
  every kind (empty = unattributed) without foreign key; pricing snapshot is written only when
  usable; cost is null for unpriced and 0 for priced-free; decision detail is nullable, stored
  verbatim, bounded by the 64 KiB provider cap and re-validated on read. The usage service
  validates, costs and assigns IDs and timestamps before append (one batch per reply, one row per
  voice call). Repository rules and no-retention: [statistics.md](statistics.md).
- **Voice event spool**: sequence primary key gives FIFO; priority 1 protects state events;
  payload is a JSON envelope `{"v":1,"kind","data"}` covering only `voice.state`,
  `voice.transcript` and `voice.interruption`. Reply events, live reasoning/tool/activity
  payloads, microphone levels and ephemeral voice draft snapshots bypass the spool. Bounded by the voice app (256 + 768 = 1024;
  memory-only fallback at 256) and cleared at startup
  ([ADR-0008](../decisions/0008-voice-playback-and-event-spool.md)).

## Repositories

### `DialogueRepository`

- `BeginTurn`: one immediate transaction; validates the prepared turn (at least one completed
  user message with non-empty trimmed text and no artifacts, at least one assistant
  pending/streaming reply, unique IDs, valid timestamps), rejects if any assistant row is
  pending/streaming (`ErrGenerationInProgress`), inserts all user rows then the reply row with
  empty child rows, and commits. Any failure rolls back all.
- `AppendUserMessages`: one immediate transaction for the user-only barge-in `silence` batch;
  validates at least one completed user message with non-empty trimmed text, no artifacts,
  unique IDs and valid timestamps; rejects if any assistant row is pending/streaming
  (`ErrGenerationInProgress`); inserts all user rows in input order and commits, writing nothing
  on validation, active-reply or write failure. It creates no assistant row, and the appended
  rows are ordinary completed user messages for history and context groups.
- `CheckpointReply`: one immediate transaction; requires the named reply to be the active
  pending/streaming assistant row (else `ErrStaleReply`); updates only that row and its child
  tool-call/activity rows changed-only (no history rewrite, no stats write); bounded work, never
  scans history.
- `FinalizeReply`: one immediate transaction; requires the named active reply (different ID or
  terminal → `ErrStaleReply`), updates it to a terminal status with content, reasoning and
  activity, syncs child rows, upserts or deletes message stats to match the reply stats (nil
  removes a stale row) and commits. Terminal state and stats never diverge.
- `RecoverInterrupted`: one immediate transaction; for each pending/streaming assistant reply in
  sequence order closes open activity entries and rounds as failed, marks running tool calls
  failed with error, deletes stats, sets status failed and updates the timestamp; commits;
  context cancellation rolls back.
- `ReadHistory`: normalized by the port; a read-only transaction returns one page chronological
  inside the page. Keyset queries order by sequence descending for newest/older and ascending for
  newer; the cursor is base64url JSON `{v:1, seq}`, validated and re-encoded for equality;
  cursors are set only when a row exists beyond the page. Stats, artifacts and activity restore
  in batches; corrupt data wraps `ErrCorruptData`.
- `ContextGroups`: streaming query over completed user/assistant rows in descending sequence,
  reading only sequence, role, content and reasoning; groups are reverse-ordered chronologically,
  bounded by limit (default 16) with a has-more flag; never touches child tables or stats and
  uses the context index. Tail read: one query over role and content descending with limit,
  reversed for interruption history. Latest assistant stats: newest assistant row stats, nil when
  none.
- No whole-aggregate get or save, delete, list, exchange move or owner resolution; messages are
  never rewritten by streaming and settled turns are immutable.

### `UsageRepository`

- `Append`: one immediate transaction, batched inserts (40 rows per batch under the 999-parameter
  limit); an empty batch is a no-op; validates each record and total tokens = prompt plus
  completion; rolls back all on error.
- `Summary`: read-only transaction over the whole ledger, validates every row then aggregates
  global all-time totals and per-profile totals; a corrupt row → `ErrCorruptData`.
- `ListPage`: ascending keyset page by occurrence time then id, cursor base64url JSON
  `{v:1, at, id}` validated and re-encoded; default 50, max 200; next cursor only when a later
  row exists; stable under appends; returns only requested rows.
- `ListByMessageIDs`: batched message-ID lookups (500 ids per batch), ordered by occurrence then
  id, returning only the requested ids; no full-ledger scan.
- `ListUnattributed`: records with empty or unknown message id ordered by occurrence, used for
  the global unattributed detail bucket.

### Errors and failure behavior

| Situation | Error | Check |
|---|---|---|
| stale, finalized or unknown active reply on checkpoint/finalize | `convports.ErrStaleReply` | `errors.Is` |
| malformed history or usage cursor | `convports.ErrInvalidCursor` / `usageports.ErrInvalidCursor` | `errors.Is` |
| existing incompatible or legacy database | `sqlite.ErrIncompatibleSchema` | `errors.Is` |
| explicit legacy config path | `config.ErrLegacyDBPath` | `errors.Is` |
| corrupted or invalid row on read (messages, stats, ledger, spool) | `sqlite.ErrCorruptData` (nested domain error via `%w`) | `errors.Is` |
| context cancellation or deadline | `ctx.Err()` (wrapped, never substituted with not-found) | `errors.Is(err, context.Canceled)` |
| other (disk, lock, SQL bug, CHECK) | raw error with operation and id via `%w` | — |

No-rows errors are handled only where one row is expected (latest assistant stats, active-reply
checks); scan and constraint errors are never coerced. Error text contains no secrets or full
user text ([ports.md](ports.md#shared-error-semantics)).

## Migrations and schema validation

- Embedded SQL migrations carry Up and Down; there is exactly one initial migration with
  SQL-only tables and indexes and a test-only Down that drops them. Versions are tracked in the
  migration version table (never edited); repeated migration is a no-op.
- Open validates an existing non-empty database read-only before opening it read/write or
  changing the journal mode. Migration validates the schema before applying migrations, so an
  incompatible database is never modified. Validation accepts only an empty database, a version
  table with no applied migration (version 0), or the exact single-dialogue schema: expected
  tables and columns present, forbidden legacy columns absent (`messages.conversation_id`,
  `messages.position`, `usage_records.conversation_id`), version-table shape valid, applied max
  version 1, and all expected indexes present. Anything else fails `ErrIncompatibleSchema`.
- Open and migration run once in the composition root after configuration load, before
  repositories, services, recovery and voice ([runtime.md](runtime.md#startup-and-shutdown)).
  Forward only: applied migrations are never edited; future changes add numbered files.
  Migrations run in a transaction (SQLite transactional DDL); future table rebuilds run without
  an encompassing transaction with foreign keys re-enabled and checked. No ORM or schema
  generation from structs.
- Legacy `lily.db` files are not opened, copied, upgraded, reset or deleted. Pointing the code at
  a legacy or unknown schema fails closed; old files stay untouched with no WAL sidecars created.

## Operations, risks, recovery

- **One owner process per data directory** (accepted MVP limitation): a second instance can open
  the file (WAL permits it), but writes are last-write-wins without a version; a future safeguard
  is a version/CAS or a fail-fast start lock file.
- **Accepted MVP trade-offs**: one connection serializes reads and writes; stream deltas
  checkpoint the active reply per text delta (bounded, not whole history); voice spool pushes are
  synchronous. Revisiting: reader/writer pools, throttled checkpoints, async spool writes.
- **Roaming `%APPDATA%`**: a redirected network share does not support WAL; if that occurs,
  allocate `%LOCALAPPDATA%` (delegated to platform/bootstrap).
- **WAL files**: `-wal` and `-shm` sit next to the database; normal close of the last connection
  checkpoints and removes them; a crash recovers from the WAL. Never copy a single database file
  while running.
- **Backup**: `VACUUM INTO 'backup.db'` gives a consistent snapshot (WAL-aware, not inside a
  transaction); restore stopped: replace the database and remove old `-wal`/`-shm`; a future CLI
  or UI wrapper is planned.
- **Unfinished turns after a crash**: pending and streaming replies restore validly (at most one
  active reply); startup recovery after migrations and before services or UI marks them failed
  with `"interrupted by restart"`, keeping the accepted user batch and stable reply ID, and
  closes activity and tools. Any error aborts startup; the repository changes nothing on load.
- **History growth**: no retention; usage grows one row per metered call; no retention or
  aggregation jobs in P1 (P2). Auto-vacuum is off; manual `VACUUM` (up to 2× space, stops
  writes) when needed; optimize on close as the database grows.
- **Statistics privacy**: stats tables hold numbers, tool names, profile ids and model names only
  — no message text, prompt, state or audio; the database is local. Exception
  ([ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md)): decision
  detail stores the raw decision-model response body (adapter's 64 KiB cap) plus the parsed
  answer and applied decision/fallback; panel message text comes from messages via the API; there
  is no conversation cascade; retention, clear and export are undecided.
- **No database encryption on disk**: protection is directory permissions and OS profile;
  SQLCipher needs CGO and another driver plus a separate decision — not planned without a
  requirement.

## Compatibility and legacy guard

Fresh schema only: there is no upgrade path, data transfer, compatibility migration or fallback
from the legacy `lily.db`; legacy data is left untouched and inaccessible to the new schema.
Within a fresh database, rows may still lack optional artifacts or stats (null activity version,
no stats row, empty reasoning) and restore accepts these legacy-shaped values; unknown future
activity versions fall back as described above. Legacy settings and profiles migration is
separate ([settings-contracts.md](settings-contracts.md#compatibility)); legacy usage rows from
the old file are never imported.

## Verification and pending gates

SQLite tests run on temporary files ([testing.md](../standards/testing.md)). Automated checks
cover migrations and rollback, schema constraints and cascades, legacy and unknown schema
rejection without touching data, incompatible-schema rejection before migration, turn and
finalize atomicity, user-message-only append atomicity and active-reply rejection, checkpoints,
changed-only child writes, stale replies, recovery, history
pagination and cursors, context grouping and bounded reads, corrupt data, usage append, ordering,
summary, unattributed and message-id reads, and spool behavior. Only temporary databases are
used; no live or user database. No pending storage gates.

## References

- ADRs: [ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0034 silence as a barge-in outcome](../decisions/0034-silence-barge-in-outcome.md)
- Related: [domain-model.md](domain-model.md), [ports.md](ports.md), [statistics.md](statistics.md),
  [settings-contracts.md](settings-contracts.md), [journal.md](journal.md), [runtime.md](runtime.md),
  [testing.md](../standards/testing.md)
