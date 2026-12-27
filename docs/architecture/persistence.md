# Persistence

Status: Current
Scope: storage boundaries and ownership, SQLite connection and transaction requirements, schema
compatibility, repository semantics, migration policy, failure behavior and operational risks.
Ledger rules — [statistics.md](statistics.md); settings/profile validation —
[settings-contracts.md](settings-contracts.md); logging — [journal.md](journal.md); configuration
and startup — [runtime.md](runtime.md); tests — [testing.md](../standards/testing.md).

## Storage boundaries

History and channel bindings live in SQLite from the start (in-memory history MVP cancelled;
[product-decisions.md](../product-decisions.md)). Stack: `sqlx` v1.4.0, `modernc.org/sqlite` v1.64.0
(pure Go), goose v3.30.2, embedded SQL, no ORM; one `lily.db` per data directory;
`adapters/persistence/sqlite/migrations/*.sql` is the schema source of truth; Windows first.

| Data | Owner / port | Storage |
|---|---|---|
| `Conversation`, `Message`, `ReplyStats` | `conversation` / `ConversationRepository` | SQLite `conversations`, `messages`, `message_stats` (1:1) |
| Usage ledger (`Record`, costs, reports) | `usage` / `UsageRepository` | SQLite `usage_records` (append-only except move-time `conversation_id` re-attribution; `detail_json`; `message_id` all kinds) |
| `ChannelBinding` (planned) | `integrations` / planned `ChannelBindingRepository` | `channel_bindings` (migration 1); no Go code |
| Settings, model profile, prompts, preferences | `settings` / `SettingsStore` | JSON `settings.json` (`adapters/settings/file`) |
| Engine profiles (`ProfileCatalog`) | `settings` / `ProfileStore` | JSON `profiles.json` v1 ([ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)) |
| Scalar config (`dbPath`, `logLevel`) | `platform/config` | `config.json`; legacy keys ignored |
| `lily.log`, `lily.log.1` | `platform/logging` / `logging.Reader` | `<configDir>/lily.log` JSONL, 25 MiB, one `.1` backup ([journal.md](journal.md)) |
| Secrets | `settings` ← `platform/secrets.Store` / `SecretStore` | OS keyring, `.env`/env fallback; `env > keyring > .env`; `LILY_<TYPE>_<ID>` |
| Voice audio/transcripts; events | `voice` / `EventSpool` | audio not persisted; events spill to SQLite `voice_event_spool` (migration 2) |

- `adapters/persistence/sqlite`: one adapter, one DB/pool/PRAGMA set/migrations for
  `ConversationRepository`, `EventSpool`, `UsageRepository`. Imports
  only consumer ports/domains and libraries; contexts never import it; allowed: `ChannelBinding →
  ConversationID`, usage→`engines` pricing VOs ([contexts.md](contexts.md)).
- Wiring ([runtime.md](runtime.md#startup-and-shutdown)): `sqlite.Open` → `db.Migrate` →
  repositories for `conversation/app`/`usage/app`; spool `Clear` at start (2 s timeout, failure
  warning) before the voice service; close order voice `Stop` (final drain) →
  `conversation/app.Shutdown` → `db.Close`; path from bootstrap/platform, not the adapter.
- In-memory ports are test doubles only; adapter conformance is a compile-time assertion;
  methods/sentinels in [ports.md](ports.md). Repositories use domain getters and event-free restore
  constructors (`RestoreConversation`, `RestoreMessage`, planned `RestoreChannelBinding`) validating
  persisted state; `PullEvents` is empty; never `NewConversation`/mutators (would emit events and
  replay absent transitions). Representative code: `adapters/persistence/sqlite` (repositories,
  `message_stats.go`, `message_artifacts.go`, `exchange_move.go`, `event_spool.go`; `ErrCorruptData`
  in `conversation_repository.go`); `binding_repository.go` planned.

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
  place and renumbers them from 0 in the destination; index also serves selection/cascade.
- `CHECK` on enum text (`role`/`status`/`channel`, usage kind/outcome) catches mapping errors on
  write; new enum values need a table-recreating migration (SQLite cannot alter `CHECK`);
  `title`/`external_ref` are validated by the domain on restore.
- Cascades: `messages` cascade with their conversation; `channel_bindings` cascade is forced because
  `conversation` does not know `integrations` (import rule), so app-level unbind on delete is
  impossible; normal unbinding is `integrations/app` `Delete` (`ChannelUnbound`);
  `idx_channel_bindings_conversation_id` serves the cascade.
- No `version` column: one in-process writer (pool 1), `conversation/app` serializes changes; no
  inter-process contention; optimistic locking (version + CAS in `Save`) is future and changes
  domain/port.
- Rows map manually into flat structs (`int64` times); unknown enum text → `ErrCorruptData`, never
  coerced; `failed` reason not stored (only in `AssistantReplyFailed`; `Message` has no field).

### Table-specific semantics

- **`messages` artifacts (migration 5)**: nullable `reasoning`/`tool_calls_json` (`STRICT`, no new
  index/constraint, Go validation). `reasoning` = assistant reasoning (`NULL` when
  none/non-assistant/legacy/reasoning-less). `tool_calls_json` = `NULL` without calls, else
  call-order JSON array (`id`, `name`, `arguments`, `result`, `status`
  running/completed/failed/cancelled, `isError`, `durationMs` ≥ 0, `truncated`). Decode needs those
  six fields typed, ignores unknown fields (forward compat), rejects empty names, unknown statuses,
  negative durations, `durationMs` overflow, non-array/object; `RestoreMessage` rejects empty/
  duplicate tool-call IDs and running calls on terminal messages. Errors → `ErrCorruptData`; legacy
  `NULL` → `""`/nil.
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

- `Get` in one read-only snapshot tx: header, ordered messages, stats join; header `sql.ErrNoRows` →
  `ports.ErrNotFound` (wrapped op/id); zero messages valid; repo also requires
  `updated_at >= created_at` (else `ErrCorruptData`); active generations restore as is (crash policy
  in `conversation/app`).
- Corrupted rows are never skipped: `sqlite.ErrCorruptData` wraps the domain error, no partial
  aggregate (includes bad `message_stats` JSON/steps/totals/Ns).
- `Save`: one immediate tx, rollback on error — upsert header, sync messages, sync `message_stats`,
  commit; errors wrap op + conversation id. **Upsert + delete missing**, not delete-all/insert-all
  (WAL/work bloat); changed-column `WHERE` no-ops unchanged rows (stream delta touches one message
  row + header); `created_at` insert-only. Batched upserts and stale-id `IN` pruning (stored minus
  retained) stay under SQLite's legacy 999-parameter limit; `NOT IN` over retained ids cannot be
  chunked safely (a retained id in a later chunk would be deleted) and grows with history. Any
  encode/later-batch error rolls back all. `message_stats` same tx pattern: upsert rows with
  `Stats() != nil`, prune stale ids incl. stats becoming `nil`; no row without stats
  (legacy/recovered/user/system); message delete cascades it.
- `MoveExchange` is one immediate transaction over the validated `domain.ExchangeMove`: verify the
  persisted origin exists and holds exactly the retained messages followed by the moved exchange
  (IDs, order, roles; `ports.ErrExchangeConflict` otherwise); ensure the destination header is
  absent (`ErrExchangeConflict` if present) and insert it; reparent each moved message row in place
  (`conversation_id` to the destination, `position` from 0, current message state incl. reasoning
  and `tool_calls_json`; `message_stats` stays keyed by message ID); reattribute origin usage rows
  carrying moved message IDs (only `conversation_id`, batched under the 999-parameter limit); then
  update the surviving origin header or delete the origin header when empty. Any error rolls back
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

### `ChannelBindingRepository` (planned, not implemented)

Table exists since migration 1; no Go port/repository. `GetByRef` selects `(channel, external_ref)`
(unique index), restores via `domain.RestoreChannelBinding` without events (`ChannelBound` never
surfaces on reads). `Save` checks and inserts in one `BEGIN IMMEDIATE` tx: free → insert; same
`BindingID` (repeated immutable save) → no-op `nil`; another → `ErrBindingExists`; unique index is
the final guarantee (SQLite error text not parsed); no `UPDATE` (re-binding = new binding).
`Delete` by id (`RowsAffected()==0` → `ErrBindingNotFound`); `ListByChannel` orders `created_at,
id`; conversation delete cascades.

## Migrations

- Embedded goose files (`-- +goose Up`/`Down`, `//go:embed migrations/*.sql`): `00001_init`
  (conversations, messages, channel_bindings), `00002_voice_event_spool`, `00003_dialogue_stats`
  (message_stats, usage_records), `00004_voice_message_attribution` (decision `detail_json`),
  `00005_message_artifacts`. Versions live in `goose_db_version` (never edit); version = file-name
  number. Exchange moves need no schema change (`message_stats` stays keyed by message ID).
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
| no row for a binding / pair taken (planned) | `integrations/ports.ErrBindingNotFound` / `ErrBindingExists` | `errors.Is` |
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
Migration tests cover populated upgrades v2→head, v3→head, v4→head and down/up round-trips. Corrupt
rows written by direct SQL (e.g. `PRAGMA ignore_check_constraints=ON`) must yield `ErrCorruptData`
without a partial aggregate. Exchange-move transaction tests (`exchange_move_test.go`) cover
reparenting/renumbering, origin retention or deletion, rollback, context cancellation, usage
re-attribution and `Append` owner resolution in either order. No pending storage gates.

## References

- ADRs: [ADR-0008 voice playback and event spool](../decisions/0008-voice-playback-and-event-spool.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md)
- Related: [domain-model.md](domain-model.md), [ports.md](ports.md), [statistics.md](statistics.md),
  [settings-contracts.md](settings-contracts.md), [journal.md](journal.md), [runtime.md](runtime.md),
  [testing.md](../standards/testing.md)
