# Data storage: SQLite

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

Owner decision: conversation history and channel bindings are stored in SQLite from the start; the in-memory MVP for history is cancelled (closes item 3 of [product-decisions.md](../product-decisions.md)). Stack: `github.com/jmoiron/sqlx` v1.4.0, driver `modernc.org/sqlite` v1.64.0 (pure Go, no CGO), migrations `github.com/pressly/goose/v3` v3.30.2 with embedded SQL; no ORM is used. The target OS is currently Windows, Linux — later. Versions were verified against the Go module proxy on 2026-12-23.

One DB file `lily.db` per application data directory; SQL in code and migrations is explicit. All other storage is outside the DB (see the table).

## Boundaries and owners

| Data | Owner | Port | Where it lives |
|---|---|---|---|
| `Conversation`, `Message` | `conversation` | `conversation/ports.ConversationRepository` | SQLite: `conversations`, `messages` |
| `ChannelBinding` | `integrations` | `integrations/ports.ChannelBindingRepository` | SQLite: `channel_bindings` |
| `Settings`, `ModelProfile`, `GenerationParams` | `settings` | `settings/ports.SettingsStore` | JSON `adapters/settings/file` |
| Engine profiles (`engines.Profile`) | `platform/config` | — | config file |
| Secrets | — | `secrets.SecretResolver` | `.env`/env (future keyring) |
| `VoiceSession`, `SpeechSegment`, `Transcript` | `voice` | — | not persisted |

Rules:
- `adapters/persistence/sqlite` is one adapter for both ports (shared file, pool, PRAGMA, migrations). It imports only consumer ports, their domains and stdlib/libraries; contexts do not import the adapter ([contexts.md](contexts.md), rules 2–5). `ChannelBinding → ConversationID` references are an allowed rule-5 supporting → core direction.
- In the composition root ([project-structure.md](project-structure.md), step 4), instead of `persistence/memory` we create `persistence/sqlite`: `sqlite.Open(ctx, dbPath)` → `db.Migrate(ctx)` → `sqlite.NewConversationRepository(db)` in `conversation/app`, `sqlite.NewChannelBindingRepository(db)` in `integrations/app`; `db.Close()` — in reverse close order (after app services and UI). The path is computed by bootstrap/platform; the adapter does not guess the path.
- In-memory port implementations remain only as test doubles of the app layer ([testing.md](../standards/testing.md)); they are not used in the product.
- Contracts — as in [ports.md](ports.md): `conversation/ports.ConversationRepository` (`Get`, `Save`, `Delete`, `List`, `ErrNotFound`) and `integrations/ports.ChannelBindingRepository` (`GetByRef`, `Save`, `Delete`, `ListByChannel`):

```go
// integrations/ports (ports.md)
type ChannelBindingRepository interface {
	GetByRef(ctx context.Context, channel domain.ChannelKind, externalRef string) (*domain.ChannelBinding, error)
	Save(ctx context.Context, b *domain.ChannelBinding) error
	Delete(ctx context.Context, id domain.BindingID) error
	ListByChannel(ctx context.Context, channel domain.ChannelKind) ([]domain.ChannelBinding, error)
}

var (
	ErrBindingNotFound = errors.New("binding not found")              // GetByRef/Delete: no row
	ErrBindingExists   = errors.New("channel binding already exists") // Save: the (channel, external_ref) pair is taken by another BindingID
)
```

- Conformance to the ports is checked at compile time in the adapter: `var _ convports.ConversationRepository = (*ConversationRepository)(nil)` and `var _ intports.ChannelBindingRepository = (*ChannelBindingRepository)(nil)`.
- Persistence relies on the domain API from [domain-model.md](domain-model.md):
  - getters for persisted fields: `Conversation.CreatedAt()`/`UpdatedAt()`, `Message.CreatedAt()`/`UpdatedAt()`, `ChannelBinding.CreatedAt()`;
  - restore constructors without domain events: `RestoreConversation(id, title, createdAt, updatedAt, messages)`, `RestoreMessage(id, role, content, status, createdAt, updatedAt)`, `RestoreChannelBinding(id, channel, externalRef, convID, createdAt)` — they validate IDs/VOs, the title, roles/statuses and the "≤1 active generation" invariant; `PullEvents` of a restored aggregate is empty;
  - The repository does not assemble the aggregate via `NewConversation`/mutators (`AppendUserMessage`, `BeginAssistantReply`, ...): that would produce events and require replaying status transitions that do not exist in the DB.

Package layout:

```
adapters/persistence/sqlite/
├── db.go                       # Open, Close, DSN/PRAGMA, pool
├── migrate.go                  # //go:embed migrations/*.sql, goose
├── migrations/
│   └── 00001_init.sql          # schema from this document
├── conversation_repository.go  # ConversationRepository
├── binding_repository.go       # ChannelBindingRepository
├── errors.go                   # ErrCorruptData, error mapping
└── *_test.go
```

## DB file, connection, PRAGMA

- **Path**: Windows — `%APPDATA%\Lily\lily.db` (`os.UserConfigDir()` + `Lily`). The directory is created at startup with `0o700`; the file is created by SQLite on first open (on Unix after creation — `0o600`, on Windows permissions are inherited from the profile). Linux later: data (not config) — `$XDG_DATA_HOME/lily/` (`~/.local/share/lily/`); the exact path — when the platform is added.
- `Open(ctx, path)` creates the directory, opens `sqlx.Open("sqlite", dsn)`, configures the pool and does `PingContext` (creates the file/connection). Migrations are a separate `Migrate(ctx)` call (see below), not inside `Open`.

```go
type DB struct {
	sql *sqlx.DB
}

func Open(ctx context.Context, path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("sqlite: create data dir: %w", err)
	}
	db, err := sqlx.Open("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("sqlite: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite: ping %s: %w", path, err)
	}
	return &DB{sql: db}, nil
}

// DSN: modernc.org/sqlite driver parameters; pragmas are applied on every new connection.
func dsn(path string) string {
	q := url.Values{}
	for _, p := range []string{
		"busy_timeout(5000)",
		"journal_mode(WAL)",
		"foreign_keys(1)",
		"synchronous(NORMAL)",
	} {
		q.Add("_pragma", p)
	}
	q.Set("_txlock", "immediate")
	return path + "?" + q.Encode()
}
```

With `?` in the DSN we do not use a `file:` URI — there is no reason to bother with escaping Windows paths and drive letters.

| Parameter | Value | Scope | Why |
|---|---|---|---|
| `_pragma=journal_mode(WAL)` | `WAL` | file (persistent) | readers do not block the writer; commits are cheaper |
| `_pragma=synchronous(NORMAL)` | `NORMAL` | connection | with WAL, integrity on process crash is preserved; the last transactions can be lost only on OS/power failure — acceptable for chat history (stricter option — `FULL`) |
| `_pragma=foreign_keys(1)` | `1` | connection | in SQLite FKs are off by default; `ON DELETE CASCADE` does not work without it; the DSN applies the pragma to every pool connection |
| `_pragma=busy_timeout(5000)` | 5000 ms | connection | wait for someone else's lock (a second process, a future reader pool) instead of an instant `SQLITE_BUSY` |
| `_txlock=immediate` | `immediate` | connection (DSN) | `BeginTx` takes the write-lock right away: no "deferred → upgrade" deadlock and no sudden `SQLITE_BUSY` on write |

Pool: `MaxOpenConns(1)`, `MaxIdleConns(1)` (other parameters are default). SQLite allows only one writer anyway, and a single connection in the pool eliminates `SQLITE_BUSY`/deadlocks within the process and gives a strict order of operations. The cost is that reads wait for someone else's write to finish; transactions are short (see `Save`). If profiling shows read waits — split into a writer pool (1 connection) and a reader pool (N) to the same file; WAL allows this, ports and SQL do not change.

Transactions:
- Inside a transaction it is **forbidden** to touch `*sql.DB` (with pool size 1 this self-blocks until the context is cancelled). All step queries go through `tx`; internal helpers accept `sqlx.ExtContext` — implemented by both `*sqlx.DB` and `*sqlx.Tx`.
- Write — `BeginTxx(ctx, nil)` → `BEGIN IMMEDIATE` (thanks to `_txlock=immediate`).
- Read — `BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})`: modernc does a plain `BEGIN` for `ReadOnly` (a WAL snapshot without a write-lock), whereas `nil` would give `IMMEDIATE`. Needed for consistency of several selects (`Get` reads the header and the messages).
- `ctx` is passed to all `ExecContext`/`QueryContext`/`BeginTxx`; cancellation interrupts waiting, the driver returns `ctx.Err()`.

## Schema (`migrations/00001_init.sql`)

```sql
-- +goose Up

CREATE TABLE conversations (
    id         TEXT    NOT NULL PRIMARY KEY, -- conv_<uuidv7>
    title      TEXT    NOT NULL,
    created_at INTEGER NOT NULL,             -- unix millis, UTC
    updated_at INTEGER NOT NULL              -- unix millis, UTC
) STRICT;

CREATE TABLE messages (
    id              TEXT    NOT NULL PRIMARY KEY, -- msg_<uuidv7>
    conversation_id TEXT    NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    position        INTEGER NOT NULL CHECK (position >= 0), -- index in Conversation.Messages()
    role            TEXT    NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    content         TEXT    NOT NULL,
    status          TEXT    NOT NULL CHECK (status IN ('pending', 'streaming', 'completed', 'failed', 'cancelled')),
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    UNIQUE (conversation_id, position)
) STRICT;

CREATE TABLE channel_bindings (
    id              TEXT    NOT NULL PRIMARY KEY, -- bind_<uuidv7>
    channel         TEXT    NOT NULL CHECK (channel IN ('discord', 'opencode')),
    external_ref    TEXT    NOT NULL,
    conversation_id TEXT    NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    created_at      INTEGER NOT NULL,
    UNIQUE (channel, external_ref)
) STRICT;

CREATE INDEX idx_channel_bindings_conversation_id ON channel_bindings (conversation_id);

-- +goose Down

DROP INDEX IF EXISTS idx_channel_bindings_conversation_id;
DROP TABLE IF EXISTS channel_bindings;
DROP TABLE IF EXISTS messages;
DROP TABLE IF EXISTS conversations;
```

Decisions:
- **IDs are `TEXT` with a prefix** (`conv_`/`msg_`/`bind_` + UUIDv7), and that is also the primary key. The value of the domain VO is written as is: no surrogate keys, no mapping. The prefix is readable in logs/dumps, UUIDv7 provides rough time-based sorting.
- **Time is `INTEGER`, unix milliseconds UTC** (`UnixMilli()` / `time.UnixMilli(ms).UTC()`): compact, sortable, no time zones or string parsing. Precision is milliseconds: `Get` returns time truncated to ms; nanoseconds of `time.Time` do not survive the Save→Get round trip (tests account for this, it does not matter to the domain).
- **`position`** — an explicit message order (0..n−1, by the index of the `Messages()` slice), `UNIQUE (conversation_id, position)`: history is append-only and never reordered, and the order must not depend on clock resolution (`created_at` of two messages can coincide). This same index with a leading `conversation_id` serves message selection and the FK cascade — a separate index on `conversation_id` is not needed.
- **`STRICT`** — forbids putting a string into an INTEGER column; requires SQLite ≥ 3.37 (newer in `modernc.org/sqlite` v1.64.0).
- **`CHECK` on enum text** (`role`, `status`, `channel`) — a mapping error is caught on write, not on read. The cost: a new enum value requires a migration that recreates the table (SQLite cannot change a CHECK in place). Enums change rarely — the barrier is deliberate. We do not constrain `title`/`external_ref` with CHECK: emptiness/length is validated by the domain on restore.
- **Cascades.** `messages` is part of the aggregate, the cascade is obvious. For `channel_bindings` the cascade is forced: `conversation` does not know `integrations` (import rule), so deleting a conversation cannot unbind channels at the app level; `ON DELETE CASCADE` does not leave bindings pointing nowhere. The normal unbinding is `integrations/app` via the port's `Delete` (with the `ChannelUnbound` event); the cascade is a safety net and the conversation deletion path.
- **No `version` column in the MVP**: within the process there is one writer (pool of 1) and `conversation/app` serializes conversation changes; inter-process contention is not supported (see risks). Optimistic locking (version + compare-and-set in `Save`) is future and will require changing the domain/port.

Mapping:

| SQLite | Domain | Note |
|---|---|---|
| `conversations.id` | `ConversationID` | TEXT as is |
| `conversations.title` | `Conversation.Title()` | |
| `conversations.created_at` / `updated_at` | `Conversation.CreatedAt()` / `UpdatedAt()` | unix ms → `time.Time` UTC |
| `messages.id` | `MessageID` | |
| `messages.conversation_id` | `ConversationID` | aggregate relation |
| `messages.position` | index in `Conversation.Messages()` | loaded with `ORDER BY position` |
| `messages.role` | `domain.Role` | `user`/`assistant`/`system` |
| `messages.content` | `Message.Text()` | |
| `messages.status` | `domain.MessageStatus` | `pending`/`streaming`/`completed`/`failed`/`cancelled` |
| `messages.created_at` / `updated_at` | `Message.CreatedAt()` / `UpdatedAt()` | |
| `channel_bindings.id` | `BindingID` | |
| `channel_bindings.channel` | `domain.ChannelKind` | `discord`/`opencode` |
| `channel_bindings.external_ref` | `ChannelBinding.ExternalRef()` | |
| `channel_bindings.conversation_id` | `ChannelBinding.ConversationID()` | |
| `channel_bindings.created_at` | `ChannelBinding.CreatedAt()` | |

Rows are scanned into flat structs with `int64` times; conversion to `time.Time`/enum is manual (no `_time_format`). Unknown text in an enum column is an error (`ErrCorruptData`), not a "silent" coercion. The `failed` reason is not stored: in the domain it exists only in the `AssistantReplyFailed` event, `Message` does not have it.

## `ConversationRepository`

```sql
-- Get: header
SELECT id, title, created_at, updated_at
FROM conversations
WHERE id = ?;

-- Get: messages in aggregate order
SELECT id, position, role, content, status, created_at, updated_at
FROM messages
WHERE conversation_id = ?
ORDER BY position;
```

- `Get` executes both selects in one read-only transaction (a snapshot). `sql.ErrNoRows` on the header → `ports.ErrNotFound` (wrapped: `fmt.Errorf("sqlite: get conversation %s: %w", id, ports.ErrNotFound)`). Zero messages — a valid empty conversation.
- Restore: message rows → `domain.RestoreMessage(...)`, then the aggregate — `domain.RestoreConversation(id, title, createdAt, updatedAt, messages)` ([domain-model.md](domain-model.md)). The constructors validate IDs/title, known role/status and "≤1 active generation", and produce no events. Additionally the repository checks the times (`updated_at >= created_at`; otherwise `ErrCorruptData`). A conversation with an active generation is restored as is — the policy "what to do with stuck `pending`/`streaming` after a crash" belongs to `conversation/app`, not the repository.
- Corrupted records are **not skipped silently**: any unreadable row/invalid domain → `sqlite.ErrCorruptData`, wrapped together with the domain error (double `%w`), without a partially restored aggregate. Otherwise a lost message would look like a successful load.

`Save` — one immediate transaction:

```go
func (r *ConversationRepository) Save(ctx context.Context, c *domain.Conversation) error {
	tx, err := r.db.sql.BeginTxx(ctx, nil) // BEGIN IMMEDIATE
	if err != nil {
		return fmt.Errorf("sqlite: begin save %s: %w", c.ID(), err)
	}
	defer func() { _ = tx.Rollback() }() // after Commit — sql.ErrTxDone, ignore

	// 1) upsert the header, 2) upsert messages by slice index, 3) delete missing ones
	if err := upsertConversation(ctx, tx, c); err != nil {
		return fmt.Errorf("sqlite: save conversation %s: %w", c.ID(), err)
	}
	if err := syncMessages(ctx, tx, c); err != nil {
		return fmt.Errorf("sqlite: save conversation %s: %w", c.ID(), err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: commit save %s: %w", c.ID(), err)
	}
	return nil
}
```

The strategy is **upsert + delete missing** (not "delete everything and insert again"): rewriting the whole history on every `Save` would bloat the WAL and the work, while an upsert with a condition on changed columns rewrites only the changed rows.

```sql
-- header: created_at is written only on insert
INSERT INTO conversations (id, title, created_at, updated_at)
VALUES (?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    title      = excluded.title,
    updated_at = excluded.updated_at
WHERE conversations.title      <> excluded.title
   OR conversations.updated_at <> excluded.updated_at;

-- message (position = slice index; batching — NamedExecContext over the row slice)
INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    conversation_id = excluded.conversation_id,
    position        = excluded.position,
    content         = excluded.content,
    status          = excluded.status,
    created_at      = excluded.created_at,
    updated_at      = excluded.updated_at
WHERE messages.conversation_id <> excluded.conversation_id
   OR messages.position        <> excluded.position
   OR messages.content         <> excluded.content
   OR messages.status          <> excluded.status
   OR messages.created_at      <> excluded.created_at
   OR messages.updated_at      <> excluded.updated_at;

-- delete messages that are no longer in the slice (the domain never deletes messages; protection against desync)
DELETE FROM messages
WHERE conversation_id = ?
  AND id NOT IN (?, ?, ...);   -- sqlx.In; if there are no messages — no NOT IN
```

Because of the `WHERE` clause of `DO UPDATE`, unchanged messages are not rewritten: a `Save` after a stream delta touches 1 message row and the header row, the rest are only compared. This is not a general diff, but it is cheap for an aggregate of tens–hundreds of messages.

Strategy limitations (deliberate):
- `position`s are stable: history is append-only. If reordering ever appears — in the same transaction first delete the conversation's rows, then insert them again (otherwise `UNIQUE (conversation_id, position)` may be violated at an intermediate step).
- `Save` is idempotent for the aggregate; concurrent `Save`s of one conversation are not supported — last-write-wins, serialized by `conversation/app`.
- One `Save` = one atomic commit: "the aggregate is saved whole or not changed".

```sql
-- Delete: a single statement is atomic; messages and bindings go away via cascade
DELETE FROM conversations WHERE id = ?;
```

`Delete` of a missing conversation → `ports.ErrNotFound` (`RowsAffected() == 0`). The cascade also removes `channel_bindings` without the `ChannelUnbound` event.

```sql
-- List: summaries, newest first; deterministic tie-break
SELECT id, title, updated_at
FROM conversations
ORDER BY updated_at DESC, id DESC;
```

- Returns `[]ports.ConversationSummary`; with an empty table — an empty non-nil slice.
- No pagination: the `List(ctx)` port does not take a limit, and the MVP local history is hundreds of conversations. Sorting by `updated_at` runs without an index (scan + sort of a small table). When the history grows — add limit/cursor to the port and an index `conversations (updated_at DESC, id DESC)`; this is a deliberate contract change, not done in advance.

## `ChannelBindingRepository`

```sql
-- GetByRef (served by UNIQUE (channel, external_ref))
SELECT id, channel, external_ref, conversation_id, created_at
FROM channel_bindings
WHERE channel = ? AND external_ref = ?;

-- Save, step 1: check the pair in the same immediate transaction
SELECT id FROM channel_bindings WHERE channel = ? AND external_ref = ?;

-- Save, step 2: insert only — a binding is immutable, re-binding = a new binding
INSERT INTO channel_bindings (id, channel, external_ref, conversation_id, created_at)
VALUES (?, ?, ?, ?, ?);

-- Delete
DELETE FROM channel_bindings WHERE id = ?;

-- ListByChannel (ORDER BY for a deterministic result; filtering — via the UNIQUE index)
SELECT id, channel, external_ref, conversation_id, created_at
FROM channel_bindings
WHERE channel = ?
ORDER BY created_at, id;
```

Semantics:
- `GetByRef` finds nothing → `integrations/ports.ErrBindingNotFound`. Restore is via `domain.RestoreChannelBinding(...)` (without events: `ChannelBound` must not surface on every read).
- `Save`: the pair is free → `INSERT`; the pair is taken by the same `BindingID` (a repeated `Save` of the same immutable binding) → no-op, `nil`; the pair is taken by another `BindingID` → `ErrBindingExists`. The check and insert in one `BEGIN IMMEDIATE` transaction (pool of 1 + write-lock) prevent a race; `UNIQUE (channel, external_ref)` is the final guarantee, we do not parse the SQLite error text. `UPDATE` is not provided.
- `Delete`: `RowsAffected() == 0` → `ErrBindingNotFound`.
- `ListByChannel`: returns `[]domain.ChannelBinding` (values), order `created_at, id`; deleting a conversation removes its bindings via cascade (see above) — the `idx_channel_bindings_conversation_id` index is needed precisely for the FK cascade on `DELETE conversations`.

## Migrations (goose)

- Files: `adapters/persistence/sqlite/migrations/NNNNN_<name>.sql` (`00001_init.sql`), each with `-- +goose Up` / `-- +goose Down`, embedded via `//go:embed migrations/*.sql`.
- goose tracks applied migrations itself in the `goose_db_version` table (creates it automatically; this is a service table, do not touch it by hand). The version is the number from the file name.
- `Migrate` is called in bootstrap once at startup: after `Open`, before creating repositories/services.

```go
//go:embed migrations/*.sql
var migrationsFS embed.FS

// goose.SetBaseFS/SetDialect are process-global; we serialize the calls
// (parallel tests on different files, repeated Open in one process).
var migrateMu sync.Mutex

// Migrate applies unapplied migrations; a repeated call is a no-op.
func (d *DB) Migrate(ctx context.Context) error {
	migrateMu.Lock()
	defer migrateMu.Unlock()

	goose.SetBaseFS(migrationsFS)
	if err := goose.SetDialect("sqlite3"); err != nil { // goose dialect, not the driver name ("sqlite")
		return fmt.Errorf("sqlite: goose dialect: %w", err)
	}
	if err := goose.UpContext(ctx, d.sql.DB, "migrations"); err != nil {
		return fmt.Errorf("sqlite: migrate: %w", err)
	}
	return nil
}
```

Rules:
- **Forward only.** An applied migration is never edited; any schema change is a new file with the next number. `Down` in `00001_init.sql` is needed only for tests/local development (up → down → up check on an empty file); the product calls only `UpContext`.
- **Idempotency**: a repeated `Migrate` run is a no-op according to `goose_db_version`; verified by a migrations test.
- Each migration by default runs in a goose transaction (SQLite supports transactional DDL). `PRAGMA foreign_keys` cannot be changed inside a transaction: for future rebuild migrations (recreating a table because of a new enum/CHECK value) — the `-- +goose NO TRANSACTION` annotation, `PRAGMA foreign_keys=OFF` before the transaction, recreation, `PRAGMA foreign_key_check`, `PRAGMA foreign_keys=ON`.
- An alternative to the goose v3.30 global API is `goose.NewProvider(goose.DialectSQLite3, db, subFS)` (no global state, concurrency-safe methods); switching to it does not change migration files and is local to `migrate.go` if needed.
- No ORM: schema and queries are explicit SQL; there is no auto-generation of the schema from structs.

## Errors

| Situation | Error | Check |
|---|---|---|
| no row (`Get`/`Delete` of a conversation; `GetByRef`/`Delete` of a binding) | `ports.ErrNotFound` / `integrations/ports.ErrBindingNotFound` | `errors.Is` |
| the `(channel, external_ref)` pair is taken by another `BindingID` | `integrations/ports.ErrBindingExists` | `errors.Is` |
| corrupted/invalid row on read | `sqlite.ErrCorruptData` (+ nested domain error via `%w`) | `errors.Is` |
| context cancellation/deadline | `ctx.Err()` (wrapped, not substituted with `ErrNotFound`) | `errors.Is(err, context.Canceled)` |
| other (disk, lock, SQL bug, CHECK) | the raw error with `op`/`id` via `%w` | — |

`sql.ErrNoRows` is treated as "not found" only where a single row is expected (`Get`, `GetByRef`); scan and constraint errors are not turned into `ErrNotFound`. Error text contains no secrets and no full message text; the full user text is not logged (general rule in [ports.md](ports.md)).

## Testing

SQLite is embedded in the process: adapter tests are ordinary unit tests, **without** the `integration` build tag and without testcontainers (testcontainers remains for external services/future PostgreSQL, [testing.md](../standards/testing.md)). The tests run in the common `go test ./...` and in CI without Docker and CGO.

```go
func newTestDB(t *testing.T) *DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lily.db")
	db, err := Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.Migrate(context.Background()))
	return db
}
```

- **A file in `t.TempDir()`, not `:memory:`.** With `:memory:` every new connection is a separate empty DB (reopening/recreating a connection by the pool loses the schema), and WAL is not supported for in-memory. A file in `t.TempDir()` isolates tests: subtests can run `t.Parallel()`, `Migrate` is serialized by a mutex.
- **Migrations**: from scratch on an empty file — after `Migrate` there is exactly the applied version 1 in `goose_db_version` and the tables exist; a repeated `Migrate` — no errors and no duplicates (idempotency); down→up via goose (in a test) confirms a working `Down`; a repeated run after down applies the migration again.
- **PRAGMA and constraints** (table cases): `PRAGMA foreign_keys` = 1, `PRAGMA journal_mode` = `wal`, `PRAGMA synchronous` = 1 on every pool connection; a message with a nonexistent `conversation_id` → FK error; `UNIQUE (channel, external_ref)` and `UNIQUE (conversation_id, position)` are violated; unknown `role`/`status`/`channel` are rejected by CHECK; `DELETE conversations` removes `messages` and `channel_bindings` via cascade.
- **Conversation repository** (table tests + testify, style of [testing.md](../standards/testing.md)): round-trip `Save` → `Get` (fields, message order, statuses, times with ms precision); appending messages and changing status/text (delta) updates existing rows; `Save` without changes does not fail; `Get`/`Delete` of a missing one → `ErrNotFound`; `List` — an empty non-nil slice, sorting `updated_at DESC, id DESC`; context cancellation → `context.Canceled`/`DeadlineExceeded`.
- **Corrupted data**: modeled by direct SQL bypassing the repository — for example, `PRAGMA ignore_check_constraints=ON` and writing an unknown status, or two active (`pending`+`streaming`) messages; `Get` must return `ErrCorruptData`, without a partial aggregate.
- **Binding repository**: `Save` → `GetByRef` round-trip; a repeated `Save` of the same binding — no-op; an occupied pair with another `BindingID` → `ErrBindingExists`; `Delete`/a missing one → `ErrBindingNotFound`; `ListByChannel` (filtering and order); deleting a conversation removes bindings via cascade.
- **Concurrency**: N goroutines write different conversations and read in parallel on one `*DB` under `-race` — no `SQLITE_BUSY` and no races (pool of 1 serializes). Concurrent `Save` of one aggregate is not counted as correct behavior (serialization is in `conversation/app`).
- Ports in app-layer tests are in-memory fakes, as before.

## Operations, risks, future

- **One owner process per data directory** (an accepted MVP limitation). A second instance (desktop and server on the same machine, manual `sqlite3`) will open the file — WAL technically allows this — but `Save` works on a last-write-wins basis without a version, so someone else's changes may be lost. Future safeguard: version/compare-and-set or a lock file with fail-fast at startup.
- **Roaming `%APPDATA%`.** In a Windows domain, `%APPDATA%` may be redirected to a network share; WAL does not work on network file systems (shared memory/local locks are required). If this occurs — allocate a local directory for the DB (`%LOCALAPPDATA%`); in the MVP the path follows the owner decision, the question is delegated to platform/bootstrap.
- **WAL files**: `lily.db-wal`, `lily.db-shm` sit next to the DB. A normal `Close()` of the last connection checkpoints and removes them; after a crash SQLite recovers from the WAL by itself. While the application is running, do not copy a single `lily.db` — fresh commits may still be in `-wal`. We do not touch `wal_autocheckpoint` by default.
- **Backup**: `VACUUM INTO 'backup.db'` — a consistent snapshot (accounts for WAL, does not run inside a transaction). Restore — with the application stopped, replace `lily.db` (removing the old `-wal`/`-shm`). The wrapper is a future CLI/UI.
- **Unfinished generations after a crash**: `pending`/`streaming` remain on disk and are restored validly (≤1 active). Moving such messages to `failed`/`cancelled` at startup is a `conversation/app` policy (future); the repository changes nothing on load.
- **History growth**: there is no retention or archiving; `DELETE` does not shrink the file (pages go to the freelist), we do not enable `auto_vacuum`, a manual `VACUUM` (requires up to 2× space and stops writes) — as needed; exporting/deleting old conversations is future.
- **No DB encryption on disk**: protection is directory permissions/OS profile; SQLCipher would require CGO/another driver and a separate decision — not planned without a requirement.
- **Planner statistics** are not maintained: queries are PK/index selects, plans are trivial; as it grows — `PRAGMA optimize` on close.
- Audio is not stored (`voice`), settings are a JSON file, secrets are env; moving to PostgreSQL/an external DB remains possible behind the ports ([product-decisions.md](../product-decisions.md)), but is not designed.

## See also

- [domain-model.md](domain-model.md) — aggregates, VOs, message statuses, `ChannelKind`, events.
- [ports.md](ports.md) — `ConversationRepository`, `ChannelBindingRepository`, `ErrNotFound`/`ErrBindingNotFound`/`ErrBindingExists`, cancellation/error rules.
- [contexts.md](contexts.md) — data ownership and import rules.
- [project-structure.md](project-structure.md) — adapters and assembly order in the composition root.
- [testing.md](../standards/testing.md) — table tests, testify, testcontainers under the `integration` tag.
- [libraries.md](../standards/libraries.md) — dependency versions.
