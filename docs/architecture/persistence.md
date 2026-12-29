# Persistence

Status: Current
Scope: storage boundaries and ownership, SQLite connection and transaction requirements, schema
compatibility, repository semantics, migration policy, failure behavior and operational risks.
Ledger rules — [statistics.md](statistics.md); settings/profile validation —
[settings-contracts.md](settings-contracts.md); logging — [journal.md](journal.md); configuration
and startup — [runtime.md](runtime.md); tests — [testing.md](../standards/testing.md).

## Storage boundaries

History lives in SQLite from the start (in-memory history MVP cancelled;
[product-decisions.md](../product-decisions.md)); the `channel_bindings` table exists from migration
1 but no binding contract/runtime uses it yet. Stack: `sqlx` v1.4.0, `modernc.org/sqlite` v1.64.0
(pure Go), goose v3.30.2, embedded SQL, no ORM; one `lily.db` per data directory;
`adapters/persistence/sqlite/migrations/*.sql` is the schema source of truth; Windows first.

| Data | Owner / port | Storage |
|---|---|---|
| `Conversation`, `Message`, `ReplyStats` | `conversation` / `ConversationRepository` | SQLite `conversations`, `messages`, `message_stats` (1:1), `message_tool_calls`, `message_activity_rounds`, `message_activity_entries` |
| Usage ledger (`Record`, costs, reports) | `usage` / `UsageRepository` | SQLite `usage_records` (append-only except move-time `conversation_id` re-attribution; `detail_json`; `message_id` all kinds) |
| Channel bindings (future) | none yet | `channel_bindings` (migration 1); no binding domain/port/repository; `internal/integrations` is a root channel contract only |
| Settings, model profile, prompts, preferences | `settings` / `SettingsStore` | JSON `settings.json` (`adapters/settings/file`) |
| Engine profiles (`ProfileCatalog`) | `settings` / `ProfileStore` | JSON `profiles.json` v1 ([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)) |
| Scalar config (`dbPath`, `logLevel`) | `platform/config` | `config.json`; legacy keys ignored |
| `lily.log`, `lily.log.1` | `platform/logging` / `logging.Reader` | `<configDir>/lily.log` JSONL, 25 MiB, one `.1` backup ([journal.md](journal.md)) |
| Secrets | `settings` ← `platform/secrets.Store` / `SecretStore` | OS keyring, `.env`/env fallback; `env > keyring > .env`; `LILY_<TYPE>_<ID>` |
| Voice audio/transcripts; events | `voice` / `EventSpool` | audio not persisted; events spill to SQLite `voice_event_spool` (migration 2) |

- `adapters/persistence/sqlite`: one adapter, one DB/pool/PRAGMA set/migrations for
  `ConversationRepository`, `EventSpool`, `UsageRepository`. Imports
  only consumer ports/domains and libraries; contexts never import it; allowed: usage→`engines`
  pricing VOs ([contexts.md](contexts.md)); no integration binding adapter exists.
- Wiring ([runtime.md](runtime.md#startup-and-shutdown)): `sqlite.Open` → `db.Migrate` →
  repositories for `conversation/app`/`usage/app`; spool `Clear` at start (2 s timeout, failure
  warning) before the voice service; close order voice `Stop` (final drain) →
  `conversation/app.Shutdown` → `db.Close`; path from bootstrap/platform, not the adapter.
- In-memory ports are test doubles only; adapter conformance is a compile-time assertion;
  methods/sentinels in [ports.md](ports.md). Repositories use domain getters and event-free restore
  constructors (`RestoreConversation`, `RestoreMessage`) validating persisted state; `PullEvents`
  is empty; never `NewConversation`/mutators (would emit events and replay absent transitions).
  Representative code: `adapters/persistence/sqlite` (repositories, `message_stats.go`,
  `message_artifacts.go`, `exchange_move.go`, `event_spool.go`; `ErrCorruptData` in
  `conversation_repository.go`). No `binding_repository.go` exists.

### File storage outside SQLite

JSON is not SQLite: `settings.json`/`profiles.json` sit next to `config.json` in `%APPDATA%\Lily`
and are written atomically via `internal/platform/atomicfile.Write` (temp same dir + fsync + rename;
callers wrap `config:`/`settings/file:`); `platform` imports no adapters. Missing file = defaults;
validation/load errors in [settings-contracts.md](settings-contracts.md); the only config writer
(`WriteLogLevel`, key-preserving, atomic, env-locked) in [journal.md](journal.md); paths in
[runtime.md](runtime.md). Secrets never in SQLite/JSON; no `secret_ref` persisted (old field
ignored, dropped on save); no migration from legacy `engines.*`/generic secret names
([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)); audio not stored; PostgreSQL possible
behind ports, not designed ([product-decisions.md](../product-decisions.md)).

## SQLite connection and transactions

- Path: Windows `%APPDATA%\Lily\lily.db`; dir created at start (`0o700`), file created on first
  open (no chmod; Windows profile permissions). Linux later: `$XDG_DATA_HOME/lily/`. `Open(ctx,
  path)`: `os.MkdirAll` (`0o700`), `sqlx.Open`, pool 1/1, `PingContext`, returns `*DB`; errors
  wrapped `sqlite: …`; `Migrate(ctx)` separate. DSN `path + "?" + query`, repeated `_pragma` via
  `url.Values`, no `file:` URI.
- PRAGMAs (why): `journal_mode(WAL)` file — readers do not block writer, cheaper commits;
  `synchronous(NORMAL)` — WAL keeps crash integrity, only OS/power loss drops last transactions
  (accepted; `FULL` stricter); `foreign_keys(1)` — FKs default off, needed for `ON DELETE CASCADE`,
  every connection; `busy_timeout(5000)` ms — waits for a lock, not instant `SQLITE_BUSY`;
  `_txlock=immediate` (DSN) — write lock up front, no upgrade deadlock or abrupt write `SQLITE_BUSY`.
- Pool `MaxOpenConns(1)`/`MaxIdleConns(1)`: one writer is SQLite's limit; one connection removes
  in-process `SQLITE_BUSY`/deadlocks and orders operations; reads wait for an in-flight write
  (transactions short). If read waits appear, split writer (1)/reader (N) pools on the same file
  (WAL permits it; ports/SQL unchanged).
- Touching `*sql.DB` inside a transaction is forbidden (pool 1 self-blocks until `ctx` cancelled);
  helpers take `sqlx.ExtContext`. Writes: `BeginTxx(ctx, nil)` → `BEGIN IMMEDIATE`; reads:
  `BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})` → plain `BEGIN` snapshot where selects must agree
  (`Get`). `ctx` reaches every call; cancellation returns `ctx.Err()`.

## Schema invariants

All application tables are `STRICT` (no string in an INTEGER column; needs SQLite ≥ 3.37, met by
`modernc.org/sqlite` v1.64.0).

- IDs: `TEXT` primary keys, readable prefix + UUIDv7 (`conv_`, `msg_`, `bind_`, `use_`), domain
  value as is (no surrogate keys); readable, roughly time-sortable.
- Time: `INTEGER` unix ms UTC (`UnixMilli()`/`time.UnixMilli(ms).UTC()`), sortable; `Get` truncates
  to ms (ns lost on `Save`→`Get`, irrelevant to domain).
- `position`: explicit order 0..n−1 with `UNIQUE (conversation_id, position)`; never reordered,
  clock-independent; append-only except an exchange move, which reparents the moved suffix rows in
  place and renumbers them from 0 in the destination; index also serves selection/cascade. Child
  row positions (`message_tool_calls`, `message_activity_entries`) and round numbers
  (`message_activity_rounds`) are stable keys in the same way: append/update only, reorder is not
  supported (see `Save`).
- `CHECK` on enum text (`role`/`status`/`channel`, usage kind/outcome, tool-call status, activity
  kind/placement/boundary/source) catches mapping errors on write; new enum values need a
  table-recreating migration (SQLite cannot alter `CHECK`); `title`/`external_ref` are validated
  by the domain on restore.
- Cascades: `messages` cascade with their conversation; `message_tool_calls`,
  `message_activity_rounds` and `message_activity_entries` cascade with their message, and
  activity entries also cascade with their round/tool call through composite foreign keys;
  `channel_bindings` has a conversation cascade and `idx_channel_bindings_conversation_id` in the
  table definition, but no binding domain/port/repository or runtime uses the table yet.
- No `version` column: one in-process writer (pool 1), `conversation/app` serializes changes; no
  inter-process contention; optimistic locking (version + CAS in `Save`) is future and changes
  domain/port.
- Rows map manually into flat structs (`int64` times); unknown enum text → `ErrCorruptData`, never
  coerced; `failed` reason not stored (only in `AssistantReplyFailed`; `Message` has no field).

### Table-specific semantics

- **`messages` artifacts and reply activity (migrations 5, 6)**: `reasoning` (migration 5) stays a
  nullable `TEXT` column (`NULL` when none/non-assistant/legacy/reasoning-less). Migration 6 adds
  nullable `INTEGER activity_version` (`NULL` = legacy or no index, `CHECK (version >= 1)`), moves
  tool calls and activity out of JSON into three `STRICT` child tables keyed by message ID, and
  migrates/drops the v5 `tool_calls_json` column. There is no artifact JSON column and no JSON
  codec at runtime.
  - **`message_tool_calls`**: `(message_id, position)` primary key, `UNIQUE (message_id, id)`, FK
    cascade to `messages`; typed columns `id`, `name`, `arguments`, `result`, `status`
    (`running`/`completed`/`failed`/`cancelled`), `is_error`, `duration_ms` (0..9223372036854
    ms), `truncated` with `CHECK`s (non-empty id/name, 0/1 flags, non-negative position).
    `arguments` and `result` are opaque `TEXT` and need not be JSON; clipping and 16 KiB caps stay
    domain rules.
  - **`message_activity_rounds`**: `(message_id, round_number)` primary key, FK cascade; `boundary`
    (`open`/`tool_calls`/`completed`/`failed`/`cancelled`/`unknown`) and nullable nanosecond
    start/end/duration with ordering and non-negative `CHECK`s.
  - **`message_activity_entries`**: `(message_id, position)` primary key, `UNIQUE (message_id,
    entry_id)`, FKs cascade to the message, its round (`(message_id, round_number)`) and its tool
    call (`(message_id, tool_call_id)`) with matching indexes. `CHECK`s encode the version-1 entry
    shape: `reasoning`/`commentary`/`final` carry a text/reasoning range and round placement;
    `action` has placement `tool_boundary`, `tool_call_id = entry_id` and no range; `generic` has
    no tool call; non-generic entries require a round; metadata columns are all `NULL` or all set.
  - Restore scans typed columns (no JSON decoding): positions must be contiguous from 0,
    IDs/rounds/ranges/metadata/timing must pass domain validation (UTF-8-aligned in-bounds ranges,
    referenced rounds and tool calls, ordering, timing), and invalid rows or activity rows
    without `activity_version` yield `ErrCorruptData` without a partial aggregate. Unknown future
    `activity_version` values restore as one generic fallback entry; saving an unknown future
    version keeps its version number but rewrites entries as that fallback entry (not losslessly
    preserved). Legacy `NULL` `activity_version` loads `Activity() == nil` with no child rows;
    legacy `reasoning` `NULL` loads `""` and no tool-call rows loads nil. Saved atomically with the
    message row in the same transaction; exchange moves keep message IDs, so child rows stay
    attached.
- **`message_stats` (migration 3)**: 1:1 with `messages` (FK cascade); scalar totals derive from
  steps in Go (ms), re-derived on load, mismatch corrupt. `steps_json` ordered array (`kind`, `tool`,
  `failed`, `durationMs`, `firstOutputMs`, `durationNs`/`firstOutputNs` `omitempty`, `usage{…}`,
  `usageKnown`, `finishReason`); Ns preferred, legacy ms fallback, scalar columns ms; unknown JSON
  fields ignored (additive); bad JSON, out-of-range Ns, invalid steps or scalar mismatch →
  `ErrCorruptData`; no row → `Stats() == nil`.
- **`usage_records` (migrations 3, 4)**: append-only except the narrow exchange-move exception
  (only `conversation_id` changes, for moved message IDs in the move transaction; all other fields
  preserved, rows never duplicated); otherwise never updated, deleted only by conversation cascade;
  `conversation_id` cascades; no per-message FK (unattributed: empty/failed/abandoned).
  `pricing_json` mirrors
  `engines.Pricing`, written only when usable (unpriced snapshot cleared); `cost_micros` `NULL`
  unpriced, `0` priced-for-free. Index `(conversation_id, occurred_at)` serves listing
  (`occurred_at, id`) and cascade. Migration 4 adds nullable `detail_json TEXT` (Down `DROP COLUMN`,
  bundled SQLite 3.54.1), no new constraint; legacy/non-decision rows NULL; stored verbatim as
  untrusted provider values (finite numbers, valid JSON, out-of-range accepted); malformed →
  `ErrCorruptData`, re-validated; `usage/app.Service.Record` validates, costs and assigns
  ids/timestamps before `Append` (one batch per reply, one row per voice call); `Append` resolves
  each known message ID to its message's current conversation owner inside its own write
  transaction (unknown/empty message IDs keep the supplied conversation; the single writer
  serializes lookup and exchange move). Repository rules and no-retention:
  [statistics.md](statistics.md), [ADR-0023](../decisions/0023-move-exchange-on-create-conversation.md).
- **`voice_event_spool` (migration 2)**: `STRICT`; `seq` AUTOINCREMENT PK gives FIFO; `priority`
  0/1 (`1` protected: `VoiceStateEvent`, committed move notifications
  (`VoiceConversationCreatedEvent`), terminal reply events); `payload BLOB` JSON envelope
  `{"v":1,"kind","data"}`; bounded by `voice/app` (256 + 768 = 1024), cleared at startup
  ([ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md)).

## Repositories

### `ConversationRepository`

- `Get` in one read-only snapshot tx: header, ordered messages, child tool-call/activity rows,
  stats join; header `sql.ErrNoRows` → `ports.ErrNotFound` (wrapped op/id); zero messages valid;
  repo also requires `updated_at >= created_at` (else `ErrCorruptData`); active generations
  restore as is (crash policy in `conversation/app`).
- Corrupted rows are never skipped: `sqlite.ErrCorruptData` wraps the domain error, no partial
  aggregate (includes bad `message_stats` JSON/steps/totals/Ns).
- `Save`: one immediate tx, rollback on error — upsert header, sync messages, sync message child
  rows (tool calls, rounds, entries), sync `message_stats`, commit; errors wrap op + conversation
  id. **Upsert + delete missing**, not delete-all/insert-all (WAL/work bloat); changed-column
  `WHERE` no-ops unchanged rows (stream delta touches one message row + its changed child rows +
  header; message sync includes `activity_version`); `created_at` insert-only. Child rows are
  upserted by stable position/round and stale rows are pruned by rowid `IN` batches; positions are
  append/update only — reordering existing tool calls or entries is not supported by `Save`
  (renumbering would collide with the per-message unique ID, and a delete-and-reinsert path is not
  implemented). Batched upserts stay under SQLite's legacy 999-parameter limit: 10 parameters per
  message row (90 rows), 10 per tool-call row (90), 6 per round (150), 17 per entry (50); stale-id
  `IN` pruning (stored minus retained) is batched at 100 messages/500 child rows; `NOT IN` over
  retained ids cannot be chunked safely (a retained id in a later chunk would be deleted) and
  grows with history. Any encode/later-batch error rolls back all. `message_stats` same tx pattern:
  upsert rows with `Stats() != nil`, prune stale ids incl. stats becoming `nil`; no row without
  stats (legacy/recovered/user/system); message delete cascades it and its child rows.
- `MoveExchange` is one immediate transaction over the validated `domain.ExchangeMove`: verify the
  persisted origin exists and holds exactly the retained messages followed by the moved exchange
  (IDs, order, roles; `ports.ErrExchangeConflict` otherwise); ensure the destination header is
  absent (`ErrExchangeConflict` if present) and insert it; reparent each moved message row in place
  (`conversation_id` to the destination, `position` from 0, current message state incl. reasoning
  and `activity_version`; `message_stats` and child rows stay keyed by message ID); reattribute
  origin usage rows carrying moved message IDs (only `conversation_id`, batched under the
  999-parameter limit); then update the surviving origin header or delete the origin header when
  empty. Any error rolls back
  all; a racing delete of an already auto-deleted origin is handled in `conversation/app`.
- `Delete` is one atomic `DELETE FROM conversations WHERE id = ?`; messages, stats, usage records
  and bindings cascade (`RowsAffected() == 0` → `ports.ErrNotFound`); `channel_bindings` go without
  the `ChannelUnbound` event.
- `List`: `[]ports.ConversationSummary` ordered `updated_at DESC, id DESC` (deterministic
  tie-break), empty non-nil slice when empty; no pagination (port has no limit, local history is
  hundreds of conversations); growth adds limit/cursor + index as a deliberate contract change.
- Deliberate limits: `position` values are stable; an exchange move updates the moved rows'
  `conversation_id`/`position` in place inside its transaction, and other reordering deletes then
  reinserts rows in one tx (else `UNIQUE (conversation_id, position)` breaks mid-step). `Save` is
  idempotent for the aggregate; concurrent `Save`s of one conversation unsupported
  (last-write-wins, serialized by `conversation/app`). One `Save` = one atomic commit: aggregate
  saved whole or unchanged.

### Channel bindings table (unused)

The `channel_bindings` table exists since migration 1, but there is no binding domain type, port,
repository or runtime; `internal/integrations` holds only the root channel contract
(`ChannelKind`, `ChannelRef{Kind, ExternalRef}`, `ChannelResponder.SendText` outbound text) and
imports no contexts. Any future binding semantics are not designed here.

## Migrations

- Embedded goose files (`-- +goose Up`/`Down`, `//go:embed migrations/*.sql`): `00001_init`
  (conversations, messages, channel_bindings), `00002_voice_event_spool`, `00003_dialogue_stats`
  (message_stats, usage_records), `00004_voice_message_attribution` (decision `detail_json`),
  `00005_message_artifacts` (reasoning, tool_calls_json), `00006_message_activity` (SQL-only:
  `activity_version`, `message_tool_calls`, `message_activity_rounds`, `message_activity_entries`,
  v5 `tool_calls_json` migration and drop). Versions live in `goose_db_version` (never edit);
  version = file-name number. Exchange moves need no schema change (`message_stats` and child rows
  stay keyed by message ID). The draft JSON-column version of 00006 was replaced before it was
  ever applied to a database, so the forward-only rule holds and no live database was migrated.
  Migration 6 adds no activity backfill; legacy messages keep `activity_version = NULL` and no
  child rows. Its v5 → v6 tool-call conversion is strict and atomic: valid JSON arrays of objects
  with exactly the known record keys, duplicate-key and JSON5 rejection, typed required fields
  (optional `isError`/`truncated` default false), unique IDs/positions, assistant-only messages
  and no running call on a terminal message are enforced in SQL; any violation aborts the
  transaction, leaving v5 schema, `tool_calls_json` and all rows untouched. Startup calls
  `Migrate` before services and returns the error, so a corrupt migration aborts startup until
  the data is fixed and the migration retried. `arguments` and `result` (opaque text, not
  necessarily JSON) are preserved without validation or clipping.
- Migration 6 `Down` is test/local-development only: it rebuilds `messages.tool_calls_json` from
  `message_tool_calls` (NULL when no calls), drops the three child tables and `activity_version`,
  and loses all activity rounds/entries (there is no down-conversion of the activity index).
- `Migrate` runs once in bootstrap right after `Open`, before repositories/services/recovery/voice
  ([runtime.md](runtime.md#startup-and-shutdown)): `goose.NewProvider(goose.DialectSQLite3, …)` over
  the embedded FS with `goose.WithDisableGlobalRegistry(true)`, package mutex around setup and
  `provider.Up(ctx)`; errors wrap `sqlite: migrations fs`/`goose provider`/`migrate`.
- Forward only: applied migrations are never edited; changes are new files with the next number.
  `Down` serves tests/local development only (`provider.DownTo(ctx, 0)` up → down → up); the product
  calls only `Up`; repeated `Migrate` is a no-op per `goose_db_version` (tested).
- Migrations run in a goose transaction (SQLite transactional DDL). `PRAGMA foreign_keys` cannot
  change inside a transaction, so future table rebuilds (new `CHECK` value) use
  `-- +goose NO TRANSACTION`, `PRAGMA foreign_keys=OFF`, recreate, `PRAGMA foreign_key_check`,
  `PRAGMA foreign_keys=ON`. No ORM or schema generation from structs.

## Errors and failure behavior

| Situation | Error | Check |
|---|---|---|
| no row (`Get`/`Delete` of a conversation) | `ports.ErrNotFound` | `errors.Is` |
| exchange move conflict (ownership mismatch, occupied destination) | `ports.ErrExchangeConflict` | `errors.Is` |
| corrupted/invalid row on read (messages, stats, ledger, spool) | `sqlite.ErrCorruptData` (in `conversation_repository.go`; nested domain error via `%w`) | `errors.Is` |
| context cancellation/deadline | `ctx.Err()` (wrapped, never substituted with `ErrNotFound`) | `errors.Is(err, context.Canceled)` |
| other (disk, lock, SQL bug, CHECK) | raw error with `op`/`id` via `%w` | — |

`sql.ErrNoRows` is "not found" only where one row is expected (`Get`); scan/constraint errors are
never `ErrNotFound`. Error text contains no secrets or full user text
([ports.md](ports.md#shared-error-semantics)).

## Operations, risks, recovery

- **One owner process per data directory** (accepted MVP limitation): a second instance (app process
  or manual `sqlite3`) can open the file (WAL permits it), but `Save` is last-write-wins without a
  version, so its changes can be lost; future safeguard: version/CAS or fail-fast start lock file.
- **Accepted MVP trade-offs** (revisit only if server/multi-user deployment returns; server mode
  dropped 2026-12-24): the single connection serializes all reads/writes; `conversation/app` saves
  the whole aggregate on stream deltas; voice spool pushes are synchronous. Revisiting: writer/reader
  pools (WAL), throttled/batched streaming saves, async spool writes; ports/SQL unchanged.
- **Roaming `%APPDATA%`**: a redirected network share does not support WAL; if that occurs, allocate
  `%LOCALAPPDATA%`. The MVP path follows the owner decision, delegated to platform/bootstrap.
- **WAL files**: `lily.db-wal`/`lily.db-shm` sit next to the DB; normal `Close()` of the last
  connection checkpoints and removes them; a crash recovers from the WAL. Never copy a single
  `lily.db` while running — fresh commits may be in `-wal`; `wal_autocheckpoint` stays default.
- **Backup**: `VACUUM INTO 'backup.db'` gives a consistent snapshot (WAL-aware; not inside a tx);
  restore stopped: replace `lily.db`, remove old `-wal`/`-shm`; future CLI/UI wrapper.
- **Unfinished generations after a crash**: `pending`/`streaming` restore validly (≤1 active);
  `conversation/app.RecoverInterruptedGenerations` at startup after migrations, before services/UI,
  marks them `failed` with reason `"interrupted by restart"` and saves; corrupt conversations are
  skipped with a log, a list failure is fatal; the repository changes nothing on load. An exchange
  move is one transaction: a crash before commit leaves only the original exchange in the origin;
  after commit the destination holds the exchange (and an empty origin is gone), and recovery marks
  the moved reply interrupted on the destination.
- **History growth**: no retention; `DELETE` does not shrink the file (freelist), `auto_vacuum` off,
  manual `VACUUM` (up to 2× space, stops writes) as needed; export/delete of old conversations is
  future. `usage_records` grows one row per metered call, removed with its conversation; no
  retention/aggregation jobs in P1 (P2). Planner stats are not maintained; `PRAGMA optimize` on close
  as the DB grows.
- **Statistics privacy**: stats tables hold numbers, tool names, profile ids, model names only — no
  message text, prompt, state or audio; DB is local. Exception
  ([ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md)): `detail_json` stores the raw
  decision-model response body (adapter's 64 KiB cap) plus parsed answer and applied
  decision/fallback; panel message text comes from `messages` via the API; conversation delete
  cascades stats/ledger rows including `detail_json`.
- **No DB encryption on disk**: protection is directory permissions/OS profile; SQLCipher needs
  CGO/another driver and a separate decision — not planned without a requirement.

## Verification and pending gates

SQLite tests are ordinary unit tests; strategy and coverage: [testing.md](../standards/testing.md).
Migration tests cover populated upgrades v2→head, v3→head, v4→head, v5→head (strict v5
`tool_calls_json` conversion with opaque arguments/results, `activity_version` NULL with no
backfill, abort/rollback of malformed containers with original rows retained and retry after
fixing data, and down/up round-trips where Down loses activity). All SQLite tests use temporary
databases under `t.TempDir()`; no live database was used. Corrupt rows written by direct SQL (e.g.
`PRAGMA ignore_check_constraints=ON`) must yield `ErrCorruptData` without a partial aggregate;
`conversation_activity_test.go` covers typed activity round-trips, schema constraint/cascade
tests, corrupt data, future-version fallback, save rollback and startup recovery;
`conversation_children_test.go` covers changed-only child updates and child-failure rollback.
Exchange-move transaction tests (`exchange_move_test.go`) cover reparenting/renumbering
(including activity and tool-call rows), origin retention or deletion, rollback, context
cancellation, usage re-attribution and `Append` owner resolution in either order. No pending
storage gates.

## References

- ADRs: [ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md)
- Related: [domain-model.md](domain-model.md), [ports.md](ports.md), [statistics.md](statistics.md),
  [settings-contracts.md](settings-contracts.md), [journal.md](journal.md), [runtime.md](runtime.md),
  [testing.md](../standards/testing.md)
