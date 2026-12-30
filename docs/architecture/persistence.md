# Persistence

Status: Current
Scope: storage boundaries and ownership, SQLite connection and transaction requirements, the
single-dialogue schema, repository semantics, migration and legacy-file guard, failure behavior
and operational risks. Ledger rules — [statistics.md](statistics.md); settings/profile validation —
[settings-contracts.md](settings-contracts.md); logging — [journal.md](journal.md); configuration
and startup — [runtime.md](runtime.md); tests — [testing.md](../standards/testing.md). Decision:
[ADR-0028](../decisions/0028-one-lily-one-history.md).

## Storage boundaries

History lives in SQLite from the start (in-memory history MVP cancelled;
[product-decisions.md](../product-decisions.md)). Stack: `sqlx` v1.4.0, `modernc.org/sqlite`
v1.64.0 (pure Go), goose v3.30.2, embedded SQL, no ORM; one `lily-dialogue.db` per data directory;
`adapters/persistence/sqlite/migrations/000001_init.sql` is the single schema source of truth;
Windows first. There is no conversation table and no channel bindings table.

| Data | Owner / port | Storage |
|---|---|---|
| `Message` (artifacts + activity index), `ReplyStats`, `Turn` writes | `conversation` / `DialogueRepository` | SQLite `messages`, `message_tool_calls`, `message_activity_rounds`, `message_activity_entries`, `message_stats` |
| Global usage ledger (`Record`, costs, reports) | `usage` / `UsageRepository` | SQLite `usage_records` (append-only; `detail_json`; `message_id` for all kinds; no conversation column) |
| Settings, model profile, prompts, preferences | `settings` / `SettingsStore` | JSON `settings.json` (`adapters/settings/file`) |
| Engine profiles (`ProfileCatalog`) | `settings` / `ProfileStore` | JSON `profiles.json` v1 ([ADR-0009](../decisions/0009-profiles-and-secrets.md)) |
| Scalar config (`dbPath`, `logLevel`) | `platform/config` | `config.json`; legacy keys ignored |
| `lily.log`, `lily.log.1` | `platform/logging` / `logging.Reader` | `<configDir>/lily.log` JSONL, 25 MiB, one `.1` backup ([journal.md](journal.md)) |
| Secrets | `settings` ← `platform/secrets.Store` / `SecretStore` | OS keyring, `.env`/env fallback; `env > keyring > .env`; `LILY_<TYPE>_<ID>` |
| Voice audio/transcripts; presentation events | `voice` / `EventSpool` | audio not persisted; voice presentation events spill to SQLite `voice_event_spool` |
| Channel bindings (future) | none yet | no table/domain/port/repository; `internal/integrations` is a root channel contract only |

- `adapters/persistence/sqlite`: one adapter, one DB/pool/PRAGMA set/migration for
  `DialogueRepository`, `EventSpool`, `UsageRepository`. Imports only consumer ports/domains and
  libraries; contexts never import it; usage→`engines` pricing VOs allowed
  ([contexts.md](contexts.md)); no integration binding adapter exists.
- Wiring ([runtime.md](runtime.md#startup-and-shutdown)): `sqlite.Open` (read-only validation of
  an existing non-empty file first) → `db.Migrate` → `DialogueRepository`/`UsageRepository` →
  `newUsageAdapter`; spool `Clear` at start (2 s timeout, failure warning) before the voice
  service; close order voice `Stop` (final drain) → `conversation/app.Shutdown` → `db.Close`; path
  from bootstrap/platform, not the adapter.
- In-memory ports are test doubles only; adapter conformance is a compile-time assertion.
  Repositories use domain getters and event-free restore constructors (`RestoreMessage`,
  `RestoreReply`); `PullEvents` was removed with domain events. Representative code:
  `adapters/persistence/sqlite` (`db.go`, `dialogue_repository.go`, `event_spool.go`,
  `usage_repository.go`, `errors.go`). No `binding_repository.go` exists.

### File storage outside SQLite

JSON is not SQLite: `settings.json`/`profiles.json` sit next to `config.json` in `%APPDATA%\Lily`
and are written atomically via `internal/platform/atomicfile.Write` (temp same dir + fsync + rename;
callers wrap `config:`/`settings/file:`); `platform` imports no adapters. Missing file = defaults;
validation/load errors in [settings-contracts.md](settings-contracts.md); the only config writer
(`WriteLogLevel`, key-preserving, atomic, env-locked) in [journal.md](journal.md); paths in
[runtime.md](runtime.md). Secrets never in SQLite/JSON; no `secret_ref` persisted (old field
ignored, dropped on save); no migration from legacy `engines.*`/generic secret names
([ADR-0009](../decisions/0009-profiles-and-secrets.md)); audio not stored; PostgreSQL possible
behind ports, not designed.

## Database path and legacy guard

- Default file: Windows `%APPDATA%\Lily\lily-dialogue.db`; Linux later:
  `$XDG_DATA_HOME/lily/`. The legacy multi-conversation `lily.db` is a separate file and is never
  opened, migrated, reset or deleted by Lily.
- Path resolution (`config.resolveDBPath`): process `LILY_DB_PATH` beats `.env` `LILY_DB_PATH`,
  which beats `config.json` `dbPath`, which beats the default. An explicit process or `.env`
  `LILY_DB_PATH` whose basename is `lily.db` fails closed with `config.ErrLegacyDBPath` (any
  directory). A `config.json` path equal to the legacy default `<configDir>/lily.db` is redirected
  to the sibling `<configDir>/lily-dialogue.db`; other custom config paths are preserved.
- Existing non-empty files are inspected through a read-only connection before any write or
  journal-mode change: an incompatible/legacy schema fails with `sqlite.ErrIncompatibleSchema` and
  the file stays byte-for-byte untouched. A clean file opens with no `-wal`/`-shm` sidecars during
  validation.
- There is no upgrade or data transfer from the old database. Legacy rows are not migrated; a
  fresh database starts with the single-dialogue schema.

## SQLite connection and transactions

- `sqlite.Open(ctx, path)`: `os.MkdirAll` (`0o700`), existing-file validation, `sqlx.Open`, pool
  1/1, `PingContext`, returns `*DB`; errors wrapped `sqlite: …`; `Migrate(ctx)` separate. DSN
  `path + "?" + query`, repeated `_pragma` via `url.Values`; read-only validation uses a `file:`
  URI (`mode=ro&immutable=1` unless a non-empty `-wal` exists, then `mode=ro`).
- PRAGMAs (why): `journal_mode(WAL)` file — readers do not block writer, cheaper commits;
  `synchronous(NORMAL)` — WAL keeps crash integrity, only OS/power loss drops last transactions
  (accepted; `FULL` stricter); `foreign_keys(1)` — FKs default off, needed for `ON DELETE CASCADE`,
  every connection; `busy_timeout(5000)` ms — waits for a lock, not instant `SQLITE_BUSY`;
  `_txlock=immediate` (DSN) — write lock up front, no upgrade deadlock or abrupt write `SQLITE_BUSY`.
- Pool `MaxOpenConns(1)`/`MaxIdleConns(1)`: one writer is SQLite's limit; one connection removes
  in-process `SQLITE_BUSY`/deadlocks and orders operations; reads wait for an in-flight write
  (transactions short). Touching `*sql.DB` inside a transaction is forbidden (pool 1 self-blocks
  until `ctx` cancelled); writes: `BeginTxx(ctx, nil)` → `BEGIN IMMEDIATE`; reads:
  `BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})`. `ctx` reaches every call; cancellation returns
  `ctx.Err()`.

## Schema invariants

One SQL-only Goose migration, `adapters/persistence/sqlite/migrations/000001_init.sql`, creates
all tables, constraints and indexes. All application tables are `STRICT` (SQLite ≥ 3.37, met by
`modernc.org/sqlite` v1.64.0).

- IDs: `TEXT` keys, readable prefix + UUIDv7 (`msg_`, `use_`), domain value as is (no surrogate
  keys); readable, roughly time-sortable. Message sequence: `messages.seq INTEGER PRIMARY KEY
  AUTOINCREMENT` is the stable monotonic history/cursor key (never reused).
- Time: `INTEGER` unix ms UTC (`UnixMilli()`/`time.UnixMilli(ms).UTC()`), sortable; ns columns in
  activity timing retain precision.
- `CHECK` on enum text (`role`/`status`, usage kind/outcome, tool-call status, activity
  kind/placement/boundary/source, spool priority) catches mapping errors on write; new enum values
  need a table-recreating migration (SQLite cannot alter `CHECK`).
- Cascades: `message_tool_calls`, `message_activity_rounds`, `message_activity_entries` and
  `message_stats` cascade with their `messages` row; activity entries also cascade with their
  round/tool call through composite foreign keys. `usage_records` has no foreign key to messages
  and no cascade; deleting a message leaves attribution as an unknown id (unattributed view).
- Partial indexes: `idx_messages_single_active_reply` enforces at most one `pending`/`streaming`
  assistant row (`UNIQUE` on `role WHERE role='assistant' AND status IN ('pending','streaming')`);
  `idx_messages_context` supports completion-only context reads; `idx_messages_assistant_seq`
  supports latest assistant stats; `idx_usage_records_occurred_id` supports global summary/page
  order; `idx_usage_records_message_id` supports per-message reads.
- No `version` column: one in-process writer (pool 1), `conversation/app` serializes turns; no
  inter-process contention; optimistic locking is future and changes domain/port.
- Rows map manually into flat structs; unknown enum text → `ErrCorruptData`, never coerced.

### Table-specific semantics

- **`messages`**: `(seq, id UNIQUE, role, content, status, created_at, updated_at, reasoning,
  activity_version)`. `role` in `user`/`assistant`/`system`; `status` in `pending`/`streaming`/
  `completed`/`failed`/`cancelled`; `pending`/`streaming` are assistant-only and rejected for
  non-assistant rows. `reasoning` nullable assistant-only text; `activity_version` nullable
  (`NULL` = no index; `>= 1` when present). Message rows are append-only except the active
  assistant row updated by `CheckpointReply`/`FinalizeReply` and `RecoverInterrupted`.
- **`message_tool_calls`**: `(message_id, position)` PK, `UNIQUE (message_id, id)`, FK cascade;
  typed columns `id`, `name`, `arguments`, `result`, `status`, `is_error`, `duration_ms`
  (0..9223372036854), `truncated` with `CHECK`s; `arguments`/`result` are opaque `TEXT` and need
  not be JSON; clipping and 16 KiB caps stay domain rules.
- **`message_activity_rounds`**: `(message_id, round_number)` PK, FK cascade; `boundary`
  (`open`/`tool_calls`/`completed`/`failed`/`cancelled`/`unknown`) and nullable nanosecond
  start/end/duration with ordering/non-negative `CHECK`s.
- **`message_activity_entries`**: `(message_id, position)` PK, `UNIQUE (message_id, entry_id)`,
  FKs cascade to message, round and tool call with matching indexes. `CHECK`s encode the version-1
  shape: `reasoning`/`commentary`/`final` carry a text/reasoning range and round placement;
  `action` has placement `tool_boundary`, `tool_call_id = entry_id` and no range; `generic` has no
  tool call; non-generic entries require a round; metadata columns are all `NULL` or all set.
  Restore validates positions contiguous from 0 and domain range/round/reference/timing rules;
  invalid rows or activity rows without `activity_version` yield `ErrCorruptData` without a partial
  aggregate. Unknown future `activity_version` values restore as one generic fallback entry;
  saving keeps the version number but rewrites entries as that fallback (not lossless). Cycle and
  child writes are changed-only and batched; positions/rounds are stable append/update keys
  (reorder unsupported).
- **`message_stats`**: 1:1 with `messages` (`message_id` PK, FK cascade); scalar totals derive from
  steps in Go (ms), re-derived on load, mismatch corrupt. `steps_json` ordered array (`kind`,
  `tool`, `failed`, `durationMs`, `firstOutputMs`, `durationNs`/`firstOutputNs` `omitempty`,
  `usage{…}`, `usageKnown`, `finishReason`); Ns preferred, legacy ms fallback, scalar columns ms;
  unknown JSON fields ignored (additive); bad JSON, out-of-range Ns, invalid steps or scalar
  mismatch → `ErrCorruptData`; no row → `Stats() == nil`.
- **`usage_records`**: append-only global ledger; never updated or deleted (no conversation
  cascade); `message_id` exists for every kind (`""` = unattributed) but has no foreign key;
  `pricing_json` mirrors `engines.Pricing`, written only when usable; `cost_micros` `NULL`
  unpriced, `0` priced-for-free; `detail_json` nullable decision detail stored verbatim (bounded
  64 KiB provider cap, re-validated on read). Indexes `(occurred_at, id)` and `(message_id,
  occurred_at, id)`. `usage/app.Service.Record` validates, costs and assigns IDs/timestamps before
  `Append` (one batch per reply, one row per voice call). Repository rules and no-retention:
  [statistics.md](statistics.md).
- **`voice_event_spool`**: `STRICT`; `seq` AUTOINCREMENT PK gives FIFO; `priority` 0/1 (`1`
  protects `VoiceStateEvent`); `payload BLOB` JSON envelope `{"v":1,"kind","data"}` covering only
  `voice.state`, `voice.transcript` and `voice.interruption`; reply events, live reasoning/tool/
  activity payloads and microphone levels bypass the spool. Bounded by `voice/app` (256 + 768 =
  1024; memory-only fallback at 256), cleared at startup
  ([ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md)).

## Repositories

### `DialogueRepository`

- `BeginTurn(ctx, turn)`: one immediate transaction; validates prepared turn (at least one
  completed user message with non-empty trimmed text and no artifacts, at least one assistant
  pending/streaming reply, unique IDs, valid timestamps), rejects if any assistant row is
  pending/streaming (`ErrGenerationInProgress`), inserts all user rows then the reply row in one
  transaction (child rows empty), commits. Any failure rolls back all.
- `CheckpointReply(ctx, reply)`: one immediate transaction; requires the named reply to be the
  active `pending`/`streaming` assistant row (else `ErrStaleReply`); updates only that row's
  content/reasoning/status/updated_at/activity_version and its child tool-call/activity rows
  changed-only (no history rewrite and no stats write). `TestCheckpointReplyQueriesDoNotScanHistory`
  pins bounded work.
- `FinalizeReply(ctx, reply)`: one immediate transaction; requires the named active reply (rows
  with different ID or already terminal → `ErrStaleReply`), updates the row to a terminal status
  with content/reasoning/activity, syncs child rows, upserts or deletes `message_stats` to match
  `reply.Stats()` (nil removes any stale row), commits. Terminal state and stats never diverge.
- `RecoverInterrupted(ctx, now)`: one immediate transaction; for each pending/streaming assistant
  reply in `seq` order closes open activity entries for running actions, closes open activity
  rounds as `failed`, marks running tool calls `failed` with `is_error=1`, deletes any
  `message_stats` row, sets status `failed` and `updated_at=now`; commits; context cancellation
  rolls back.
- `ReadHistory(ctx, query)`: normalized by port; read-only transaction returns one page
  chronological inside the page. Queries use `ORDER BY seq DESC LIMIT` (newest/older) or
  `ORDER BY seq ASC LIMIT` (newer); cursor is base64url JSON `{v:1, seq}` validated and
  re-encoded for equality; older/newer cursors are set only when a row exists beyond the page.
  Messages restore stats/artifacts/activity in batches; corrupt data wraps `ErrCorruptData`.
- `ContextGroups(ctx, query)`: streaming query over completed user/assistant rows in descending
  `seq`, reading only `seq, role, content, reasoning`; groups reverse-ordered into chronological
  units, bounded by `limit` (default 16) with `HasMore`; never touches child tables/stats and uses
  `idx_messages_context`. `ReadTail(ctx, limit)`: single SQL tail query (`role, content` ordered
  by `seq DESC LIMIT`) reversed to chronological for interruption history, skipping sub-views.
  `LatestAssistantStats(ctx)`: join of newest assistant row's stats, `nil` when none.
- No `Get`/`Save` of a whole aggregate, no `Delete`, `List`, `MoveExchange` or owner resolution;
  messages are never rewritten by streaming and settled turns are immutable.

### `UsageRepository`

- `Append(ctx, records)`: one immediate transaction, batched inserts (40 rows/batch under the
  legacy 999-parameter limit); empty batch is a no-op; validates each record and `total_tokens =
  prompt + completion`; rolls back all on error.
- `Summary(ctx)`: read-only transaction over all `usage_records`, validates every row then
  aggregates (`domain.Summarize`) into global all-time `Overall` plus per-profile totals; corrupt
  row → `ErrCorruptData`.
- `ListPage(ctx, PageQuery)`: ascending keyset page by `(occurred_at, id)`, cursor base64url JSON
  `{v:1, at, id}` validated/re-encoded; default 50, max 200; `NextCursor` only when a later row
  exists; stable under appends; returns only requested rows (no full-ledger read for page).
- `ListByMessageIDs(ctx, ids)`: batched `message_id IN (...)` lookups (500 ids per batch), ordered
  by `occurred_at, id`, returns records only for the requested ids; no full-ledger scan.
- `ListUnattributed(ctx)`: left join to `messages`, returns records with empty or unknown
  `message_id` ordered by occurrence, used for the global unattributed detail bucket.

### Errors and failure behavior

| Situation | Error | Check |
|---|---|---|
| stale/finalized/unknown active reply on checkpoint/finalize | `convports.ErrStaleReply` | `errors.Is` |
| malformed history/usage cursor | `convports.ErrInvalidCursor` / `usageports.ErrInvalidCursor` | `errors.Is` |
| existing incompatible/legacy database | `sqlite.ErrIncompatibleSchema` | `errors.Is` |
| explicit legacy config path | `config.ErrLegacyDBPath` | `errors.Is` |
| corrupted/invalid row on read (messages, stats, ledger, spool) | `sqlite.ErrCorruptData` (nested domain error via `%w`) | `errors.Is` |
| context cancellation/deadline | `ctx.Err()` (wrapped, never substituted with not-found) | `errors.Is(err, context.Canceled)` |
| other (disk, lock, SQL bug, CHECK) | raw error with `op`/`id` via `%w` | — |

`sql.ErrNoRows` is handled only where one row is expected (`LatestAssistantStats`, active-reply
checks); scan/constraint errors are never silently coerced. Error text contains no secrets or
full user text ([ports.md](ports.md#shared-error-semantics)).

## Migrations and schema validation

- Embedded goose files (`-- +goose Up`/`Down`, `//go:embed migrations/*.sql`): exactly one,
  `000001_init.sql`, with SQL-only tables/indexes and a test-only Down that drops them. Versions
  live in `goose_db_version` (never edit); repeated `Migrate` is a no-op.
- `Open` validates an existing non-empty database read-only before opening for read/write or
  changing journal mode. `Migrate` validates the schema before goose runs, so an incompatible
  database is never modified. `validateSchema` accepts only an empty database, a
  `goose_db_version` table with no applied migration (version 0), or the exact single-dialogue
  schema: expected tables/columns present, forbidden legacy columns absent (`messages.conversation_id`,
  `messages.position`, `usage_records.conversation_id`), `goose_db_version` shape valid, applied
  max version exactly 1, and all expected indexes present. Anything else fails `ErrIncompatibleSchema`.
- `Open`/`Migrate` run once in bootstrap right after `config.Load` before repositories, services,
  recovery and voice ([runtime.md](runtime.md#startup-and-shutdown)). Forward only: applied
  migrations are never edited; future changes add numbered files. Migrations run in a goose
  transaction (SQLite transactional DDL); future table rebuilds use the goose no-transaction
  pattern with foreign keys re-enabled and checked. No ORM or schema generation from structs.
- Legacy `lily.db` files are not opened, copied, upgraded, reset or deleted. Pointing the new code
  at legacy or unknown schema fails closed; old files stay untouched with no WAL sidecars created.

## Operations, risks, recovery

- **One owner process per data directory** (accepted MVP limitation): a second instance (app process
  or manual `sqlite3`) can open the file (WAL permits it), but writes are last-write-wins without a
  version; future safeguard: version/CAS or fail-fast start lock file.
- **Accepted MVP trade-offs**: the single connection serializes all reads/writes; stream deltas
  checkpoint the active reply on each text delta (bounded work, not whole history); voice spool
  pushes are synchronous. Revisiting: writer/reader pools (WAL), throttled/batched checkpoints,
  async spool writes.
- **Roaming `%APPDATA%`**: a redirected network share does not support WAL; if that occurs,
  allocate `%LOCALAPPDATA%`. The MVP path follows the owner decision, delegated to
  platform/bootstrap.
- **WAL files**: `lily-dialogue.db-wal`/`-shm` sit next to the DB; normal `Close()` of the last
  connection checkpoints and removes them; a crash recovers from the WAL. Never copy a single
  database file while running — fresh commits may be in `-wal`.
- **Backup**: `VACUUM INTO 'backup.db'` gives a consistent snapshot (WAL-aware; not inside a tx);
  restore stopped: replace the database, remove old `-wal`/`-shm`; future CLI/UI wrapper.
- **Unfinished turns after a crash**: `pending`/`streaming` restore validly (at most one active
  reply); `conversation/app.RecoverInterrupted` at startup after migrations, before services/UI,
  marks them failed with `"interrupted by restart"`, keeping the accepted user batch and stable
  reply ID, and closes activity/tools. Any error aborts startup; the repository changes nothing on
  load.
- **History growth**: no retention; `usage_records` grows one row per metered call; no
  retention/aggregation jobs in P1 (P2). `auto_vacuum` off; manual `VACUUM` (up to 2× space, stops
  writes) as needed; `PRAGMA optimize` on close as the DB grows.
- **Statistics privacy**: stats tables hold numbers, tool names, profile ids, model names only — no
  message text, prompt, state or audio; DB is local. Exception
  ([ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md)): `detail_json`
  stores the raw decision-model response body (adapter's 64 KiB cap) plus parsed answer and
  applied decision/fallback; panel message text comes from `messages` via the API; there is no
  conversation cascade; retention/clear/export are undecided.
- **No DB encryption on disk**: protection is directory permissions/OS profile; SQLCipher needs
  CGO/another driver and a separate decision — not planned without a requirement.

## Compatibility and legacy guard

- Fresh schema only: there is no upgrade path, data transfer, compatibility migration or fallback
  from the legacy `lily.db`; legacy data is left untouched and inaccessible to the new schema.
- Within a fresh database, rows may still have optional artifacts/stats absent (`NULL`
  activity_version, no stats row, empty reasoning); restore accepts these legacy-shaped values.
  Unknown future activity versions fall back as described above.
- Legacy settings/profiles migration is separate ([settings-contracts.md](settings-contracts.md#compatibility));
  legacy usage rows from the old file are never imported.

## Verification and pending gates

SQLite tests are ordinary unit tests on temporary files under `t.TempDir()`; strategy and coverage:
[testing.md](../standards/testing.md). `db_test.go` covers fresh/idempotent migration, Down/Up,
schema constraints/cascades, legacy v1/v6 and unknown-schema rejection without touching data,
`Open`/`Migrate` rejecting incompatible schemas before goose, and reopening the new schema.
`dialogue_repository_test.go`, `dialogue_history_test.go`, `dialogue_context_test.go`,
`dialogue_activity_test.go`, `dialogue_stats_test.go`, `dialogue_regressions_test.go` and
`test_helpers_test.go` cover turn atomicity/rollback, current-reply checkpoints and changed-only
child writes, finalize/stats atomicity and stale replies, recovery closing activity/tools,
keyset history pagination/stability/invalid cursors/limits, context grouping and index use,
latest stats, tail, corrupt data, and race/parallel behavior. `usage_repository_test.go` covers
append/page order/limits/cursors, global summary/unattributed, message-ID lookup, indexes,
corruption and concurrency; `event_spool_test.go` covers FIFO/eviction/clear/persistence/schema.
All use temporary databases only; no live/user database was used. No pending storage gates.

## References

- ADRs: [ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
- Related: [domain-model.md](domain-model.md), [ports.md](ports.md), [statistics.md](statistics.md),
  [settings-contracts.md](settings-contracts.md), [journal.md](journal.md), [runtime.md](runtime.md),
  [testing.md](../standards/testing.md)
