# Data storage: SQLite

Status: up to date (agreed 2026-12-23; updated 2026-12-24 for keyring availability/delete cleanup, provider HTTP helper, graceful shutdown and audit-fix trade-offs, audio device fields in `settings.json`, dialogue statistics (`message_stats`) and the usage metering ledger (`usage_records`); updated 2026-12-25 for the `config.json` `logLevel` writer and the JSON Lines log files; updated 2026-12-26 for the `ttsPhraseLimitRunes` setting field, [ADR-0018](../decisions/0018-tts-phrase-limit.md), and for per-message statistics — migration 4 `usage_records.detail_json`, `message_id` for all kinds, [ADR-0020](../decisions/0020-per-message-statistics.md))
Date: 2026-12-26

Owner decision: conversation history and channel bindings are stored in SQLite from the start; the in-memory MVP for history is cancelled (closes item 3 of [product-decisions.md](../product-decisions.md)). Stack: `github.com/jmoiron/sqlx` v1.4.0, driver `modernc.org/sqlite` v1.64.0 (pure Go, no CGO), migrations `github.com/pressly/goose/v3` v3.30.2 with embedded SQL; no ORM is used. The target OS is currently Windows, Linux — later. Versions were verified against the Go module proxy on 2026-12-23.

One DB file `lily.db` per application data directory; SQL in code and migrations is explicit. All other storage is outside the DB (see the table).

## Boundaries and owners

| Data | Owner | Port | Where it lives |
|---|---|---|---|
| `Conversation`, `Message`, `ReplyStats` | `conversation` | `conversation/ports.ConversationRepository` | SQLite: `conversations`, `messages`, `message_stats` (migration 3, 1:1 with messages) |
| Usage ledger (`Record`, per-message cost, per-message usage report) | `usage` | `usage/ports.UsageRepository` | SQLite: `usage_records` (migration 3, append-only; migration 4 adds nullable `detail_json`; `message_id` is filled for all kinds) |
| `ChannelBinding` (planned) | `integrations` (planned) | `integrations/ports.ChannelBindingRepository` (planned) | SQLite table `channel_bindings` exists in migration 1; repository/domain not implemented yet |
| `Settings`, `ModelProfile`, `GenerationParams`, arbiter prompts, voice preferences (incl. TTS phrase limit and audio device IDs) | `settings` | `settings/ports.SettingsStore` | JSON `adapters/settings/file`: `settings.json` |
| Engine profiles (`ProfileCatalog` / `engines.Profile`) | `settings` | `settings/ports.ProfileStore` | JSON `adapters/settings/file`: `profiles.json` v1 (not SQLite; [ADR-0009](../decisions/0009-profiles-and-secrets.md)) |
| Scalar config (`dbPath`, `logLevel`) | `platform/config` | — | `config.json` (JSON + env overrides; legacy `engines.*`/`arbiterProfileId` ignored); `logLevel` is written back alone by `config.WriteLogLevel` (key-preserving, atomic, mutex; env/`.env` override reported as `LogLevelSource` and locks UI edits) |
| Log files (`lily.log`, `lily.log.1`) | `platform/logging` | `logging.Reader` (`Stat`/`Tail`/`Since`; no open handles kept) | `<configDir>/lily.log` JSON Lines (RFC3339Nano `time`, uppercase `level`, `msg`, top-level attrs), 25 MiB cap, one `.1` backup, written at the shared live recording level; legacy text lines stay in place and are rendered raw by the Journal ([ADR-0017](../decisions/0017-journal-window-and-jsonl-log.md)) |
| Secrets | `settings/ports.SecretStore` ← `platform/secrets.Store` | `secrets.Keyring`/`SecretStore` | OS keyring (Windows Credential Manager), fallback `.env`/env; precedence `env > keyring > .env`; engine profile refs are derived `LILY_<TYPE>_<ID>` (not stored in `profiles.json`); keyring availability is probed independently of profiles (`KeyringAvailable`); deleting a profile best-effort removes its derived keyring entry |
| `VoiceSession`, `SpeechSegment`, `Transcript` | `voice` | — | audio is not persisted; presentation events can spill to `voice_event_spool` (bounded, cleared at startup) |
| Voice presentation events | `voice` | `voice/ports.EventSpool` | SQLite: `voice_event_spool` (migration 2) |

Rules:
- `adapters/persistence/sqlite` is one adapter over one DB file/pool/PRAGMA/migrations for `ConversationRepository`, `EventSpool` and `UsageRepository`; `ChannelBindingRepository` is planned. It imports only consumer ports, their domains and stdlib/libraries; contexts do not import the adapter ([contexts.md](contexts.md), rules 2–5). `ChannelBinding → ConversationID` references and the usage context's usage of `engines` pricing value types are allowed directions.
- In the composition root ([project-structure.md](project-structure.md)), instead of `persistence/memory` we create `persistence/sqlite`: `sqlite.Open(ctx, dbPath)` → `db.Migrate(ctx)` → `sqlite.NewConversationRepository(db)` in `conversation/app`, `sqlite.NewUsageRepository(db)` in `usage/app` (wrapped by the bootstrap usage adapter for the `conversation`/`voice` recorder ports and `ui.UsageService`/`ChatService`), `sqlite.NewEventSpool(db)` cleared at startup (`Clear` with a 2 s timeout; a failure is logged as a warning) before the voice service is created; `sqlite.NewChannelBindingRepository(db)` in a future `integrations/app` is planned. `db.Close()` runs in the unified close order: voice `Stop` (final event drain) → `conversation/app.Shutdown` → `db.Close`. The path is computed by bootstrap/platform; the adapter does not guess the path.
- **Profiles and settings are not in SQLite**: `profiles.json` (`adapters/settings/file.ProfileStore`, `{"version":1,"profiles":[...]}`) and `settings.json` (`adapters/settings/file.Store`) live next to `config.json` in `%APPDATA%\Lily`. Both are written atomically (temp file in the same directory + rename); a missing file is a default state (empty catalog / default settings), invalid JSON, missing/unsupported profiles version, duplicate keys, derived-secret-reference collisions or invalid profiles are load errors. `config.json` is normally hand-edited (`config.example.json` is the template), with one exception: changing the recording level in the Journal rewrites **only** the `logLevel` key via `platform/config.WriteLogLevel` — it parses the file as a raw JSON map, keeps every other key (raw values re-indented), writes 2-space-indented JSON sorted by key with a trailing newline, refuses invalid existing JSON (leaving the file untouched) or an invalid level (`ErrInvalidLogLevel`), creates a missing file, writes atomically (temp file + fsync + rename; `platform/config/atomic.go` mirrors `adapters/settings/file/atomic.go` because `platform` must not import adapters) and serializes calls with a mutex. The write is refused when `.env`/process env locks the level (`ErrLogLevelLocked`); the app never writes `.env` or environment variables. `settings.json` includes the voice preferences `bargeIn`, `noiseSuppression`, `noiseSuppressionDb`, `ttsPhraseLimitRunes`, `playbackVolume`, `ttsVoice` and the opaque device IDs `audioInputDevice`/`audioOutputDevice` (JSON keys of the same names; the device IDs default to `""` and legacy files without them load as `""`, values longer than 256 runes after trimming fail with `ErrInvalidAudioDevice`; `ttsPhraseLimitRunes` is an integer 20..1000, default 120, legacy files without the key load 120, and an explicit stored value outside 20..1000 fails load with `ErrInvalidTTSPhraseLimitRunes` — no silent clamp). Profiles have no `secret_ref` field: the secret reference is derived from the profile type and id (`LILY_<TYPE>_<ID>`) and is not persisted; an old `profiles.json` that still contains `secret_ref` loads (unknown field ignored) and saves without it (no migration). Secrets are not in SQLite or JSON files; values live in the OS keyring (env/`.env` fallback) under the derived names; old generic key names are not migrated; keyring availability is probed with `LILY_KEYRING_PROBE` (`KeyringAvailable`) and a failed per-profile status degrades to empty metadata in `GetProfiles`; deleting a profile best-effort deletes its derived keyring credential. Detailed decisions — [ADR-0009](../decisions/0009-profiles-and-secrets.md).
- In-memory port implementations remain only as test doubles of the app layer ([testing.md](../standards/testing.md)); they are not used in the product.
- Contracts — as in [ports.md](ports.md): `conversation/ports.ConversationRepository` (`Get`, `Save`, `Delete`, `List`, `ErrNotFound`), `voice/ports.EventSpool` (`Push`, `Pop`, `Len`, `EvictOldestNonPriority`, `Clear`) and `usage/ports.UsageRepository` (`Append`, `ListByConversation`). The planned `integrations/ports.ChannelBindingRepository` (`GetByRef`, `Save`, `Delete`, `ListByChannel`) is kept below for reference only:

```go
// integrations/ports (planned; ports.md)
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

- Conformance to the ports is checked at compile time in the adapter: `var _ convports.ConversationRepository = (*ConversationRepository)(nil)`, `var _ ports.EventSpool = (*EventSpool)(nil)` and `var _ usageports.UsageRepository = (*UsageRepository)(nil)`. `ChannelBindingRepository` is planned (no implementation yet).
- Persistence relies on the domain API from [domain-model.md](domain-model.md):
  - getters for persisted fields: `Conversation.CreatedAt()`/`UpdatedAt()`, `Message.CreatedAt()`/`UpdatedAt()`/`Stats()` (`ChannelBinding.CreatedAt()` is planned);
  - restore constructors without domain events: `RestoreConversation(id, title, createdAt, updatedAt, messages)`, `RestoreMessage(id, role, content, status, createdAt, updatedAt, stats)` (and planned `RestoreChannelBinding(id, channel, externalRef, convID, createdAt)`) — they validate IDs/VOs, the title, roles/statuses, the "≤1 active generation" invariant and (when stats are present) terminal-assistant-only stats; `PullEvents` of a restored aggregate is empty;
  - The repository does not assemble the aggregate via `NewConversation`/mutators (`AppendUserMessage`, `BeginAssistantReply`, ...): that would produce events and require replaying status transitions that do not exist in the DB.

Package layout (actual):

```
adapters/persistence/sqlite/
├── db.go                       # Open, Close, DSN/PRAGMA, pool
├── migrations.go               # //go:embed migrations/*.sql, goose.NewProvider (serialized)
├── migrations/
│   ├── 00001_init.sql          # conversations, messages, channel_bindings
│   ├── 00002_voice_event_spool.sql  # voice_event_spool
│   ├── 00003_dialogue_stats.sql # message_stats, usage_records
│   └── 00004_voice_message_attribution.sql # usage_records.detail_json (decision response snapshot)
├── conversation_repository.go  # ConversationRepository, ErrCorruptData
├── message_stats.go            # message_stats row mapping, steps_json Ns+ms encode/decode, load/sync
├── usage_repository.go         # UsageRepository (usage/ports.UsageRepository), detail_json encode/decode
├── event_spool.go              # EventSpool (voice/ports.EventSpool)
└── *_test.go                   # incl. migration_dialogue_stats_test.go, migration_voice_message_attribution_test.go, message_stats_test.go, usage_repository_test.go
```

Planned (not created): `binding_repository.go` for `integrations/ports.ChannelBindingRepository` (the port itself and `internal/integrations` do not exist yet). There is no separate `errors.go`: `ErrCorruptData` is declared in `conversation_repository.go`.

## DB file, connection, PRAGMA

- **Path**: Windows — `%APPDATA%\Lily\lily.db` (`os.UserConfigDir()` + `Lily`). The directory is created at startup with `0o700`; the file is created by SQLite on first open (the adapter does not chmod it; on Windows permissions are inherited from the profile). Linux later: data (not config) — `$XDG_DATA_HOME/lily/` (`~/.local/share/lily/`); the exact path — when the platform is added.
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

## Schema (`migrations/00002_voice_event_spool.sql`)

```sql
-- +goose Up

CREATE TABLE voice_event_spool (
    seq      INTEGER PRIMARY KEY AUTOINCREMENT,
    priority INTEGER NOT NULL CHECK (priority IN (0, 1)),
    payload  BLOB    NOT NULL
) STRICT;

-- +goose Down

DROP TABLE IF EXISTS voice_event_spool;
```

The `seq` autoincrement value is the FIFO order; `priority` marks protected records (`1` = `VoiceStateEvent` and terminal reply events); `payload` is the JSON event envelope (`{"v":1,"kind","data"}`). The table is bounded by `voice/app` (memory 256 + spool 768, total 1024) and cleared at startup. See [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md) and [ports.md](ports.md).

## Schema (`migrations/00003_dialogue_stats.sql`)

One migration, two tables ([ADR-0016](../decisions/0016-dialogue-statistics.md)):

```sql
-- +goose Up

CREATE TABLE message_stats (
    message_id           TEXT    NOT NULL PRIMARY KEY REFERENCES messages (id) ON DELETE CASCADE,
    model                TEXT    NOT NULL,
    profile_id           TEXT    NOT NULL,
    context_window       INTEGER NOT NULL DEFAULT 0 CHECK (context_window >= 0),
    usage_known          INTEGER NOT NULL CHECK (usage_known IN (0, 1)),
    prompt_tokens        INTEGER NOT NULL CHECK (prompt_tokens >= 0),
    completion_tokens    INTEGER NOT NULL CHECK (completion_tokens >= 0),
    total_tokens         INTEGER NOT NULL CHECK (total_tokens >= 0),
    cached_prompt_tokens INTEGER NOT NULL CHECK (cached_prompt_tokens >= 0),
    cache_write_tokens   INTEGER NOT NULL CHECK (cache_write_tokens >= 0),
    reasoning_tokens     INTEGER NOT NULL CHECK (reasoning_tokens >= 0),
    model_ms             INTEGER NOT NULL CHECK (model_ms >= 0),
    tool_ms              INTEGER NOT NULL CHECK (tool_ms >= 0),
    decode_ms            INTEGER NOT NULL CHECK (decode_ms >= 0),
    steps_json           TEXT    NOT NULL
) STRICT;

CREATE TABLE usage_records (
    id              TEXT    NOT NULL PRIMARY KEY,             -- use_<uuidv7>
    conversation_id TEXT    NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    message_id      TEXT    NOT NULL DEFAULT '',              -- all kinds: llm/tool/tts reply, stt user message, decision interrupted reply; '' = unattributed
    session_id      TEXT    NOT NULL DEFAULT '',              -- voice session
    kind            TEXT    NOT NULL CHECK (kind IN ('llm', 'tool', 'decision', 'stt', 'tts')),
    profile_id      TEXT    NOT NULL DEFAULT '',
    model           TEXT    NOT NULL DEFAULT '',
    tool            TEXT    NOT NULL DEFAULT '',
    outcome         TEXT    NOT NULL CHECK (outcome IN ('ok', 'failed', 'cancelled')),
    occurred_at     INTEGER NOT NULL,                         -- unix ms UTC
    duration_ms     INTEGER NOT NULL CHECK (duration_ms >= 0),
    ttft_ms         INTEGER     NULL CHECK (ttft_ms IS NULL OR ttft_ms >= 0),
    tokens_known    INTEGER NOT NULL CHECK (tokens_known IN (0, 1)),
    prompt_tokens         INTEGER NOT NULL DEFAULT 0 CHECK (prompt_tokens >= 0),
    completion_tokens     INTEGER NOT NULL DEFAULT 0 CHECK (completion_tokens >= 0),
    total_tokens          INTEGER NOT NULL DEFAULT 0 CHECK (total_tokens >= 0),
    cached_prompt_tokens  INTEGER NOT NULL DEFAULT 0 CHECK (cached_prompt_tokens >= 0),
    cache_write_tokens    INTEGER NOT NULL DEFAULT 0 CHECK (cache_write_tokens >= 0),
    reasoning_tokens      INTEGER NOT NULL DEFAULT 0 CHECK (reasoning_tokens >= 0),
    audio_in_ms     INTEGER NOT NULL DEFAULT 0 CHECK (audio_in_ms >= 0),
    chars_in        INTEGER NOT NULL DEFAULT 0 CHECK (chars_in >= 0),
    audio_out_ms    INTEGER NOT NULL DEFAULT 0 CHECK (audio_out_ms >= 0),
    pricing_json    TEXT        NULL,
    cost_micros     INTEGER     NULL CHECK (cost_micros IS NULL OR cost_micros >= 0)
) STRICT;

CREATE INDEX idx_usage_records_conversation_id ON usage_records (conversation_id, occurred_at);

-- +goose Down
DROP INDEX IF EXISTS idx_usage_records_conversation_id;
DROP TABLE IF EXISTS usage_records;
DROP TABLE IF EXISTS message_stats;
```

- **`message_stats`** is 1:1 with `messages` (`ON DELETE CASCADE`). Scalar totals are derived from the steps once in Go (`Totals()`, `ModelTime()`, `ToolTime()`, `DecodeTime()`) and stored in ms; on load `restoreMessageStats` re-derives them from `steps_json` and rejects a mismatch as corrupt. `steps_json` is a JSON array of ordered steps: `kind`, `tool`, `failed`, `durationMs`, `firstOutputMs` (legacy milliseconds), `durationNs`, `firstOutputNs` (nanoseconds, `omitempty`), `usage{promptTokens, completionTokens, totalTokens, cachedPromptTokens, cacheWriteTokens, reasoningTokens}`, `usageKnown`, `finishReason`. Decode prefers `durationNs`/`firstOutputNs` and falls back to the ms fields for older rows; the scalar columns stay ms (round-trip preserves sub-millisecond step precision via Ns). Unknown JSON fields are ignored (additive versioning); empty/non-array JSON, negative/oversized Ns (outside `time.Duration` range), invalid step fields or scalar mismatches → `ErrCorruptData`. Legacy messages without a row have `Stats() == nil`.
- **`usage_records`** is append-only; rows are never updated or deleted individually. `conversation_id` cascades on conversation delete; there is no individual message FK (records may be unattributed: empty, failed or abandoned calls). `message_id` is persisted for every kind: `llm`/`tool` → assistant reply; `tts` → assistant reply; `stt` → user message (deferred attribution, `''` for empty/failed transcripts); `decision` → interrupted assistant reply (`''` when no turn is active) ([ADR-0020](../decisions/0020-per-message-statistics.md)). `pricing_json` mirrors `engines.Pricing` and is written only when a price could be used (`NewRecord` clears the pricing snapshot for unpriced records); `cost_micros` is NULL for unpriced, 0 with pricing for free. `ttft_ms` is NULL when not measured. Index `idx_usage_records_conversation_id (conversation_id, occurred_at)` serves per-dialogue listing in `occurred_at, id` order and the cascade.

### Migration 4 (`migrations/00004_voice_message_attribution.sql`)

Per [ADR-0020](../decisions/0020-per-message-statistics.md), one column ([ADR-0016](../decisions/0016-dialogue-statistics.md) amendment):

```sql
-- +goose Up
ALTER TABLE usage_records ADD COLUMN detail_json TEXT NULL;

-- +goose Down
ALTER TABLE usage_records DROP COLUMN detail_json;
```

- `detail_json` is nullable `TEXT` on the existing `STRICT` table; no new table, index or constraint (value validation lives in Go: `usage/domain.ValidateRecord`). `DROP COLUMN` is supported by the bundled SQLite 3.54.1 (`modernc.org/sqlite` v1.64). Legacy rows (and all non-decision rows) read `detail_json IS NULL`.
- **Decision detail shape** (`usage/domain.DecisionDetail`, camelCase JSON, decoded with unknown fields ignored): `questionKey`, `modelChoice`, `confidence` (nullable), `threshold` (nullable), `probabilities` (optional map), `refusal`, `responseId`, `model`, `provider`, `effective` (`yield`/`continue`/`retort`), `fallback` (`""` or `low_confidence`/`refused`/`invalid_response`/`provider_error`/`rate_limited`/`unauthorized`/`invalid_request`/`timeout`/`cancelled`), `response` (raw provider response body JSON, ≤ 64 KiB from the adapter's response cap). Snapshots are stored verbatim as untrusted provider values: validation requires only finite numbers for `confidence`/`threshold`/`probabilities` and valid JSON for `response`; negative/out-of-range provider values are accepted and persisted.
- `usage_repository.go` encodes `Record.Detail` (nil → `NULL`) on `Append` and decodes `detail_json` into `usage/domain.DecisionDetail` on `ListByConversation`; malformed JSON fails as `sqlite.ErrCorruptData` and the decoded record is re-validated.
- Migration tests (`migration_voice_message_attribution_test.go`): `TestMigrateFromV3ToV4PreservesData` (populated v3 → v4, legacy `detail_json` NULL, new decision row with detail), `TestUsageRecordsV4ConstraintsStillEnforced` (nullable detail, STRICT rejects BLOB, CHECK/FK unchanged), `TestMigrateV4DownAndUpAgain` (Down keeps rows, drops the column; up again restores it with NULL details; down to zero).
- Migration test `TestMigrateFromV2ToV3PreservesData`: upgrades a populated v2 DB to v4 (via v3), expects both new tables and the index, and verifies legacy messages still load with `Stats() == nil` while new usage rows can be appended.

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

- `Get` executes the selects in one read-only transaction (a snapshot): the header, the messages, and `message_stats` joined to the conversation's messages (`loadMessageStats`). `sql.ErrNoRows` on the header → `ports.ErrNotFound` (wrapped: `fmt.Errorf("sqlite: get conversation %s: %w", id, ports.ErrNotFound)`). Zero messages — a valid empty conversation.
- Restore: message rows → `domain.RestoreMessage(..., statsByMessage[m.ID])` (no stats row → `nil`), then the aggregate — `domain.RestoreConversation(id, title, createdAt, updatedAt, messages)` ([domain-model.md](domain-model.md)). The constructors validate IDs/title, known role/status, "≤1 active generation" and terminal-assistant-only stats, and produce no events. Additionally the repository checks the times (`updated_at >= created_at`; otherwise `ErrCorruptData`). A conversation with an active generation is restored as is — the policy "what to do with stuck `pending`/`streaming` after a crash" belongs to `conversation/app`, not the repository.
- Corrupted records are **not skipped silently**: any unreadable row/invalid domain → `sqlite.ErrCorruptData`, wrapped together with the domain error (double `%w`), without a partially restored aggregate. This covers corrupt `message_stats` (bad JSON, invalid steps/values, scalar totals not matching `steps_json`, negative/out-of-range Ns). Otherwise a lost message would look like a successful load.

`Save` — one immediate transaction:

```go
func (r *ConversationRepository) Save(ctx context.Context, c *domain.Conversation) error {
	tx, err := r.db.sql.BeginTxx(ctx, nil) // BEGIN IMMEDIATE
	if err != nil {
		return fmt.Errorf("sqlite: begin save %s: %w", c.ID(), err)
	}
	defer func() { _ = tx.Rollback() }() // after Commit — sql.ErrTxDone, ignore

	// 1) upsert the header, 2) upsert messages by slice index, 3) delete missing ones,
	// 4) upsert changed message_stats rows and delete orphan ones
	if err := upsertConversation(ctx, tx, c); err != nil {
		return fmt.Errorf("sqlite: save conversation %s: %w", c.ID(), err)
	}
	if err := syncMessages(ctx, tx, c); err != nil {
		return fmt.Errorf("sqlite: save conversation %s: %w", c.ID(), err)
	}
	if err := syncMessageStats(ctx, tx, c); err != nil {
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

-- message (position = slice index; upserted in slices of 100 rows — NamedExecContext)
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

-- prune messages that are no longer in the slice (the domain never deletes messages; protection against desync)
SELECT id FROM messages WHERE conversation_id = ?;              -- same transaction, after the upserts
DELETE FROM messages WHERE conversation_id = ? AND id IN (?, ...);  -- sqlx.In, 100 stale ids per batch
```

`syncMessages` keeps every statement under SQLite's legacy 999 host-parameter limit: 8 parameters per message row, so `messageUpsertBatchSize = 100` (800 parameters); the delete adds the conversation id to `messageDeleteBatchSize = 100` ids (101 parameters). Instead of one `NOT IN` over retained ids, it reads the conversation's stored message ids in the same transaction, computes the exact stale set (stored minus retained) and deletes those ids in bounded `id IN (?)` batches — a `NOT IN` list cannot be chunked safely (a retained id missing from a later chunk would be deleted) and grows with history, while stale-id `IN` lists stay bounded and execute no delete when nothing is stale. Because of the `WHERE` clause of `DO UPDATE`, unchanged messages are not rewritten: a `Save` after a stream delta touches 1 message row and the header row, the rest are only compared. This is not a general diff, but it is cheap for an aggregate of tens–hundreds of messages.

`message_stats` follows the same pattern inside the same transaction (`syncMessageStats` in `message_stats.go`): upsert every message that has `Stats() != nil` by `message_id` in batches of 50 rows (`messageStatsUpsertBatchSize`; 15 parameters per row = 750) with a `WHERE` clause on changed columns (no-op when unchanged; a message with stats gets its row when its terminal transition is saved), then read the conversation's existing stats ids through the `messages` join, drop the retained ids and prune the exact stale ids in `message_id IN (?)` batches of 100 (`messageStatsDeleteBatchSize`) — this removes rows for dropped messages as well as for retained messages whose stats became `nil`. Deleting a message (or conversation) removes the stats row via the `messages` FK cascade; messages without stats (legacy, recovered, user/system) have no row. If a stats row fails to build/encode, the whole `Save` rolls back; likewise a later batch failure rolls back the whole transaction.

## `UsageRepository`

`usage_repository.go` implements `usage/ports.UsageRepository` over the same DB:

```sql
-- Append: batch insert all rows in one immediate transaction (NamedExecContext)
INSERT INTO usage_records (
    id, conversation_id, message_id, session_id, kind, profile_id, model, tool,
    outcome, occurred_at, duration_ms, ttft_ms, tokens_known,
    prompt_tokens, completion_tokens, total_tokens,
    cached_prompt_tokens, cache_write_tokens, reasoning_tokens,
    audio_in_ms, chars_in, audio_out_ms, pricing_json, cost_micros, detail_json
) VALUES (...);

-- ListByConversation: one read-only transaction, deterministic order
SELECT id, conversation_id, message_id, session_id, kind, profile_id, model, tool,
       outcome, occurred_at, duration_ms, ttft_ms, tokens_known,
       prompt_tokens, completion_tokens, total_tokens,
       cached_prompt_tokens, cache_write_tokens, reasoning_tokens,
       audio_in_ms, chars_in, audio_out_ms, pricing_json, cost_micros, detail_json
FROM usage_records
WHERE conversation_id = ?
ORDER BY occurred_at, id;
```

- `Append` is a no-op for an empty slice; a failure rolls back the whole batch (`TestUsageRepositoryAppendRollsBackOnFailure`). There is no update or delete method — rows are immutable; deletion happens only through the conversation cascade.
- `ListByConversation` returns a non-nil slice of `usage/domain.Record`; `occurred_at` ms → UTC `time.Time`; `ttft_ms`/`pricing_json`/`cost_micros`/`detail_json` map to pointer fields; `pricing_json` is decoded into `usage/domain.Pricing` (`engines.Pricing`), `detail_json` into `usage/domain.DecisionDetail`. Validation is repeated on read: invalid `tokens_known`, unknown kind/outcome, `total_tokens != prompt + completion`, bad pricing/detail JSON or `ValidateRecord` failure wraps `sqlite.ErrCorruptData`.
- `usage/app.Service.Record` assigns ids/timestamps and validates/costs records before calling `Append` (one batch per reply or one row per voice call); the table is append-only so reads are cheap index range scans on `(conversation_id, occurred_at)`. No retention/archival (same as messages).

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

## `ChannelBindingRepository` (planned, not implemented)

This section describes the agreed design for the future `integrations` binding repository; the table exists in migration 1, but no Go port/repository exists yet.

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

- Files: `adapters/persistence/sqlite/migrations/NNNNN_<name>.sql` (`00001_init.sql`, `00002_voice_event_spool.sql`, `00003_dialogue_stats.sql`, `00004_voice_message_attribution.sql`), each with `-- +goose Up` / `-- +goose Down`, embedded via `//go:embed migrations/*.sql` in `migrations.go`.
- goose tracks applied migrations itself in the `goose_db_version` table (creates it automatically; this is a service table, do not touch it by hand). The version is the number from the file name (after a fresh migrate there are applied versions 1, 2, 3 and 4).
- `Migrate` is called in bootstrap once at startup: after `Open`, before creating repositories/services (and before `RecoverInterruptedGenerations` and the voice service). The actual implementation uses `goose.NewProvider` with `WithDisableGlobalRegistry(true)` and a mutex around provider setup/run:

```go
//go:embed migrations/*.sql
var migrationsFS embed.FS

var migrateMu sync.Mutex

// Migrate applies pending embedded migrations; repeated calls are a no-op.
func (d *DB) Migrate(ctx context.Context) error {
	migrateMu.Lock()
	defer migrateMu.Unlock()

	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("sqlite: migrations fs: %w", err)
	}
	provider, err := goose.NewProvider(
		goose.DialectSQLite3,
		d.sql.DB,
		sub,
		goose.WithDisableGlobalRegistry(true),
	)
	if err != nil {
		return fmt.Errorf("sqlite: goose provider: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("sqlite: migrate: %w", err)
	}
	return nil
}
```

Rules:
- **Forward only.** An applied migration is never edited; any schema change is a new file with the next number. `Down` in the migration files is needed only for tests/local development (up → down all → up check on an empty file; the tests use `provider.DownTo(ctx, 0)`); the product calls only `Up`.
- **Idempotency**: a repeated `Migrate` run is a no-op according to `goose_db_version`; verified by a migrations test.
- Each migration by default runs in a goose transaction (SQLite supports transactional DDL). `PRAGMA foreign_keys` cannot be changed inside a transaction: for future rebuild migrations (recreating a table because of a new enum/CHECK value) — the `-- +goose NO TRANSACTION` annotation, `PRAGMA foreign_keys=OFF` before the transaction, recreation, `PRAGMA foreign_key_check`, `PRAGMA foreign_keys=ON`.
- No ORM: schema and queries are explicit SQL; there is no auto-generation of the schema from structs.

## Errors

| Situation | Error | Check |
|---|---|---|
| no row (`Get`/`Delete` of a conversation) | `ports.ErrNotFound` | `errors.Is` |
| no row for a binding (planned) / pair taken (planned) | `integrations/ports.ErrBindingNotFound` / `ErrBindingExists` | `errors.Is` |
| corrupted/invalid row on read (messages, `message_stats`, `usage_records`, event spool) | `sqlite.ErrCorruptData` (declared in `conversation_repository.go`; nested domain error via `%w`) | `errors.Is` |
| context cancellation/deadline | `ctx.Err()` (wrapped, not substituted with `ErrNotFound`) | `errors.Is(err, context.Canceled)` |
| other (disk, lock, SQL bug, CHECK) | the raw error with `op`/`id` via `%w` | — |

`sql.ErrNoRows` is treated as "not found" only where a single row is expected (`Get`); scan and constraint errors are not turned into `ErrNotFound`. Error text contains no secrets and no full message text; the full user text is not logged (general rule in [ports.md](ports.md)).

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
- **Migrations**: from scratch on an empty file — after `Migrate` applied versions 1, 2, 3 and 4 exist in `goose_db_version` and the tables exist (`conversations`, `messages`, `channel_bindings`, `voice_event_spool`, `message_stats`, `usage_records`); a repeated `Migrate` — no errors and no duplicates (idempotency); down-all (`provider.DownTo(ctx, 0)`) → up via goose (in a test) confirms working `Down`/`Up`; a repeated run after down applies the migrations again. `migration_dialogue_stats_test.go` upgrades a populated v2 DB to the current head (v3 plus v4 via `UpTo(ctx, 2)` then `Migrate`) and checks that legacy data loads, the new tables/index exist and usage rows can be appended. `migration_voice_message_attribution_test.go` upgrades a populated v3 DB to v4 (`UpTo(ctx, 3)`), checking `detail_json` is added as a nullable `TEXT` column, legacy rows read NULL, decision detail can be stored, STRICT/CHECK/FK still hold, and a Down/Up round-trip preserves rows (see Migration 4 above).
- **PRAGMA and constraints** (table cases): `PRAGMA foreign_keys` = 1, `PRAGMA journal_mode` = `wal`, `PRAGMA synchronous` = 1 on every pool connection; a message with a nonexistent `conversation_id` → FK error; `UNIQUE (channel, external_ref)` and `UNIQUE (conversation_id, position)` are violated; unknown `role`/`status`/`channel` are rejected by CHECK; `DELETE conversations` removes `messages`, `channel_bindings`, `message_stats` and `usage_records` via cascade; `voice_event_spool.priority` CHECK accepts only 0/1 and `payload` is NOT NULL; the new tables' CHECKs/STRICT constraints are covered by `TestUsageSchemaConstraints`.
- **Conversation repository** (table tests + testify, style of [testing.md](../standards/testing.md)): round-trip `Save` → `Get` (fields, message order, statuses, times with ms precision); appending messages and changing status/text (delta) updates existing rows; `Save` without changes does not fail; `Get`/`Delete` of a missing one → `ErrNotFound`; `List` — an empty non-nil slice, sorting `updated_at DESC, id DESC`; context cancellation → `context.Canceled`/`DeadlineExceeded`; `sync_batching_test.go` — long histories across upsert batches, pruning stale message ids in bounded batches, clearing a long conversation and rollback of the whole `Save` when a later message batch fails.
- **Message stats** (`message_stats_test.go`): round-trip with steps and scalar totals; stats added at the terminal transition and orphan rows deleted; sub-millisecond step durations preserved via `durationNs`/`firstOutputNs` while scalar columns stay ms; legacy ms-only `steps_json` still decodes; unknown JSON fields ignored; corrupt data (bad JSON, invalid steps, scalar totals not matching steps, negative/out-of-range nanoseconds) → `ErrCorruptData`; deleting a conversation cascades `message_stats` and `usage_records`; `sync_batching_test.go` — stats upserts across batches, bounded stale-id pruning, dropped stats on retained messages and rollback on a later stats batch failure.
- **Usage repository** (`usage_repository_test.go`): append/list order (`occurred_at, id`), nullable TTFT/pricing/cost round-trip, `message_id` round-trip for all kinds, decision `detail_json` round-trip (legacy NULL detail, unknown fields ignored, out-of-range provider values accepted verbatim, corrupt detail JSON → `ErrCorruptData`), whole-batch rollback on failure, cascade on conversation delete, corrupt rows → `ErrCorruptData`, schema constraints.
- **Corrupted data**: modeled by direct SQL bypassing the repository — for example, `PRAGMA ignore_check_constraints=ON` and writing an unknown status, or two active (`pending`+`streaming`) messages; `Get` must return `ErrCorruptData`, without a partial aggregate.
- **Event spool** (`event_spool_test.go`): FIFO push/pop and `Len`; `EvictOldestNonPriority` skips priority records; `Clear`; persistence across reopen of the same file; concurrent access under `-race`; schema constraints. Tests cover selective stats/close behavior as well.
- **Binding repository (planned)**: the `channel_bindings` table constraints/cascade are covered by schema tests; repository tests will be added with the planned `ChannelBindingRepository` implementation.
- **Concurrency**: N goroutines write different conversations and read in parallel on one `*DB` under `-race` — no `SQLITE_BUSY` and no races (pool of 1 serializes). Concurrent `Save` of one aggregate is not counted as correct behavior (serialization is in `conversation/app`).
- Ports in app-layer tests are in-memory fakes, as before.

## Operations, risks, future

- **One owner process per data directory** (an accepted MVP limitation). A second instance (for example a second app process or manual `sqlite3`) will open the file — WAL technically allows this — but `Save` works on a last-write-wins basis without a version, so someone else's changes may be lost. Future safeguard: version/compare-and-set or a lock file with fail-fast at startup.
- **Accepted MVP trade-offs (revisit if a server/multi-user deployment is ever in scope; server mode was dropped on 2026-12-24)**: a single SQLite connection (`MaxOpenConns(1)`) serializes every read and write in the process; `conversation/app` calls `Save` for the whole aggregate on stream deltas; voice event-spool pushes run synchronously on the voice path. This keeps ordering and code simple for a single-user desktop. If that scope returns, revisit with a writer/reader pool split (WAL permits it), throttled/batched saves during streaming, and asynchronous spool writes; ports and SQL do not need to change.
- **Roaming `%APPDATA%`.** In a Windows domain, `%APPDATA%` may be redirected to a network share; WAL does not work on network file systems (shared memory/local locks are required). If this occurs — allocate a local directory for the DB (`%LOCALAPPDATA%`); in the MVP the path follows the owner decision, the question is delegated to platform/bootstrap.
- **WAL files**: `lily.db-wal`, `lily.db-shm` sit next to the DB. A normal `Close()` of the last connection checkpoints and removes them; after a crash SQLite recovers from the WAL by itself. While the application is running, do not copy a single `lily.db` — fresh commits may still be in `-wal`. We do not touch `wal_autocheckpoint` by default.
- **Backup**: `VACUUM INTO 'backup.db'` — a consistent snapshot (accounts for WAL, does not run inside a transaction). Restore — with the application stopped, replace `lily.db` (removing the old `-wal`/`-shm`). The wrapper is a future CLI/UI.
- **Unfinished generations after a crash**: `pending`/`streaming` remain on disk and are restored validly (≤1 active). `conversation/app.RecoverInterruptedGenerations` runs at startup after migrations and before services/UI, marking such assistant messages `failed` with reason `"interrupted by restart"` and saving them; a corrupt conversation is logged and skipped, while a list failure is fatal. The repository itself changes nothing on load.
- **History growth**: there is no retention or archiving; `DELETE` does not shrink the file (pages go to the freelist), we do not enable `auto_vacuum`, a manual `VACUUM` (requires up to 2× space and stops writes) — as needed; exporting/deleting old conversations is future. `usage_records` grows by one small row per metered call (append-only) and is removed with its conversation via cascade; no retention/aggregation jobs in P1 (P2).
- **Statistics privacy**: `usage_records` and `message_stats` hold numbers, tool names, profile ids and model names only — no message text, no prompt, no state, no audio, local DB only. Exception since [ADR-0020](../decisions/0020-per-message-statistics.md): a decision record's `detail_json` stores the raw decision-model provider response body (bounded by the adapter's 64 KiB cap) plus the parsed answer and applied decision/fallback; message text shown in the stats panel is read from `messages` through the API, never from stats tables. Deleting a conversation removes its stats and ledger rows (including `detail_json`) via cascade.
- **No DB encryption on disk**: protection is directory permissions/OS profile; SQLCipher would require CGO/another driver and a separate decision — not planned without a requirement.
- **Planner statistics** are not maintained: queries are PK/index selects, plans are trivial; as it grows — `PRAGMA optimize` on close.
- **Event spool at startup**: `voice_event_spool` is cleared once in bootstrap before the voice service is created (2 s timeout; a failure is logged as a warning) so stale presentation events are never replayed; the `voice/app` memory/spill limits and priority policy are in [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md).
- **JSON files and secrets**: `config.json` (scalar), `settings.json`, `profiles.json` are owned by `platform/config`/`adapters/settings/file`; there is no migration from legacy `engines.*` config keys ([ADR-0009](../decisions/0009-profiles-and-secrets.md)). Engine profiles store no `secret_ref` — the reference is derived from type/id (`LILY_<TYPE>_<ID>`); old `secret_ref` fields/keys are ignored and not migrated. Secrets are stored in the OS keyring (`adapters/secrets/keyring`) under the derived names, with `.env`/environment as fallback/override; keyring availability is probed with `KeyringAvailable`; deleting a profile best-effort removes its derived keyring entry (`settings/app.Service.DeleteProfile`, detached 2 s timeout, warning on failure); the app never writes `.env` or environment variables.
- Audio is not stored (`voice`), settings/profiles are JSON files, secrets are in the OS keyring; moving to PostgreSQL/an external DB remains possible behind the ports ([product-decisions.md](../product-decisions.md)), but is not designed.

## See also

- [domain-model.md](domain-model.md) — aggregates, VOs, message statuses, `ChannelKind` (planned), reply stats and the `usage` ledger, events.
- [ports.md](ports.md) — `ConversationRepository`, `EventSpool`, `UsageRepository`, planned `ChannelBindingRepository`, `ErrNotFound`/`ErrBindingNotFound`/`ErrBindingExists` (planned), cancellation/error rules.
- [contexts.md](contexts.md) — data ownership and import rules.
- [project-structure.md](project-structure.md) — adapters and assembly order in the composition root.
- [testing.md](../standards/testing.md) — table tests, testify, planned testcontainers under the `integration` tag.
- [libraries.md](../standards/libraries.md) — dependency versions.
- [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md) — voice event spool and playback negotiation.
- [ADR-0009](../decisions/0009-profiles-and-secrets.md) — profiles (`profiles.json`), scalar config and OS keyring secrets.
- [ADR-0016](../decisions/0016-dialogue-statistics.md) — reply statistics (`message_stats`) and the usage metering ledger (`usage_records`).
- [ADR-0020](../decisions/0020-per-message-statistics.md) — per-message statistics: `message_id` for all kinds and `usage_records.detail_json` (migration 4).
