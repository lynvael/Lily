package sqlite

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/require"
)

func TestOpenCreatesFileAndPragmas(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "data")
	path := filepath.Join(dir, "lily-dialogue.db")

	db, err := Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	info, err := os.Stat(path)
	require.NoError(t, err)
	require.False(t, info.IsDir())

	tests := []struct {
		name   string
		pragma string
		want   string
	}{
		{name: "foreign keys", pragma: "PRAGMA foreign_keys", want: "1"},
		{name: "journal mode", pragma: "PRAGMA journal_mode", want: "wal"},
		{name: "synchronous", pragma: "PRAGMA synchronous", want: "1"},
		{name: "busy timeout", pragma: "PRAGMA busy_timeout", want: "5000"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			require.NoError(t, db.sql.QueryRowContext(context.Background(), tc.pragma).Scan(&got))
			require.Equal(t, tc.want, got)
		})
	}
}

func TestOpenFailsWhenDataDirIsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blocked")
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))

	db, err := Open(context.Background(), filepath.Join(path, "lily-dialogue.db"))
	require.Error(t, err)
	require.Nil(t, db)
}

func TestMigrateFreshAndIdempotent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lily-dialogue.db")
	db, err := Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	require.NoError(t, db.Migrate(ctx))

	tables := []string{
		"messages", "message_tool_calls", "message_activity_rounds",
		"message_activity_entries", "message_stats", "usage_records",
		"voice_event_spool", "background_receipts", "background_report_links",
		"goose_db_version",
	}
	for _, table := range tables {
		require.Equal(t, 1, tableCount(t, db, table), "table %s", table)
	}
	for _, legacy := range []string{"conversations", "channel_bindings"} {
		require.Equal(t, 0, tableCount(t, db, legacy), "legacy table %s", legacy)
	}
	for _, index := range append(append([]string{}, expectedIndexes...), expectedReceiptIndexes...) {
		require.Equal(t, 1, indexCount(t, db, index), "index %s", index)
	}
	require.Equal(t, int64(2), appliedVersion(t, db))
	require.Equal(t, 1, appliedRows(t, db, 1))
	require.Equal(t, 1, appliedRows(t, db, 2))
	require.False(t, hasColumn(t, db, "messages", "conversation_id"))
	require.False(t, hasColumn(t, db, "messages", "position"))
	require.False(t, hasColumn(t, db, "usage_records", "conversation_id"))
	for _, table := range []string{
		"messages", "message_tool_calls", "message_activity_rounds",
		"message_activity_entries", "message_stats", "usage_records", "voice_event_spool",
		"background_receipts", "background_report_links",
	} {
		require.True(t, isStrictTable(t, db, table), "table %s must be STRICT", table)
	}

	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, 1, appliedRows(t, db, 1))
	require.Equal(t, 1, appliedRows(t, db, 2))
	require.Equal(t, int64(2), appliedVersion(t, db))
}

func TestMigrateDownAndUpAgain(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	provider := newMigrationProvider(t, db)
	_, err := provider.DownTo(ctx, 0)
	require.NoError(t, err)

	for _, table := range []string{
		"messages", "message_tool_calls", "message_activity_rounds",
		"message_activity_entries", "message_stats", "usage_records", "voice_event_spool",
		"background_receipts", "background_report_links",
	} {
		require.Equal(t, 0, tableCount(t, db, table), "table %s", table)
	}
	for _, index := range append(append([]string{}, expectedIndexes...), expectedReceiptIndexes...) {
		require.Equal(t, 0, indexCount(t, db, index), "index %s", index)
	}
	require.Equal(t, int64(0), appliedVersion(t, db))

	require.NoError(t, db.Migrate(ctx))
	for _, table := range []string{
		"messages", "message_tool_calls", "message_activity_rounds",
		"message_activity_entries", "message_stats", "usage_records", "voice_event_spool",
		"background_receipts", "background_report_links",
	} {
		require.Equal(t, 1, tableCount(t, db, table), "table %s", table)
	}
	require.Equal(t, int64(2), appliedVersion(t, db))
	require.Equal(t, 1, appliedRows(t, db, 1))
	require.Equal(t, 1, appliedRows(t, db, 2))
}

func TestSchemaConstraints(t *testing.T) {
	type testCase struct {
		name    string
		setup   []string
		stmt    string
		wantErr bool
	}
	userMsg := `INSERT INTO messages (id, role, content, status, created_at, updated_at)
	            VALUES ('msg_user', 'user', 'hi', 'completed', 1, 1)`
	activeReply := `INSERT INTO messages (id, role, content, status, created_at, updated_at)
	                VALUES ('msg_reply', 'assistant', 'partial', 'streaming', 2, 2)`

	tests := []testCase{
		{
			name:    "unknown role rejected",
			stmt:    `INSERT INTO messages (id, role, content, status, created_at, updated_at) VALUES ('msg_bad', 'tool', 'x', 'completed', 1, 1)`,
			wantErr: true,
		},
		{
			name:    "unknown status rejected",
			stmt:    `INSERT INTO messages (id, role, content, status, created_at, updated_at) VALUES ('msg_bad', 'user', 'x', 'done', 1, 1)`,
			wantErr: true,
		},
		{
			name:    "active user message rejected",
			stmt:    `INSERT INTO messages (id, role, content, status, created_at, updated_at) VALUES ('msg_bad', 'user', 'x', 'pending', 1, 1)`,
			wantErr: true,
		},
		{
			name:    "reasoning on user rejected",
			stmt:    `INSERT INTO messages (id, role, content, status, created_at, updated_at, reasoning) VALUES ('msg_bad', 'user', 'x', 'completed', 1, 1, 'why')`,
			wantErr: true,
		},
		{
			name:    "negative activity version rejected",
			stmt:    `INSERT INTO messages (id, role, content, status, created_at, updated_at, activity_version) VALUES ('msg_bad', 'assistant', 'x', 'completed', 1, 1, -1)`,
			wantErr: true,
		},
		{
			name:    "empty message id rejected",
			stmt:    `INSERT INTO messages (id, role, content, status, created_at, updated_at) VALUES ('', 'user', 'x', 'completed', 1, 1)`,
			wantErr: true,
		},
		{
			name:    "blob message content rejected by STRICT",
			stmt:    `INSERT INTO messages (id, role, content, status, created_at, updated_at) VALUES ('msg_bad', 'user', x'00', 'completed', 1, 1)`,
			wantErr: true,
		},
		{
			name:    "second active reply rejected by unique partial index",
			setup:   []string{activeReply},
			stmt:    `INSERT INTO messages (id, role, content, status, created_at, updated_at) VALUES ('msg_reply2', 'assistant', 'other', 'pending', 3, 3)`,
			wantErr: true,
		},
		{
			name: "active reply allowed after previous terminal",
			setup: []string{
				`INSERT INTO messages (id, role, content, status, created_at, updated_at) VALUES ('msg_reply1', 'assistant', 'done', 'completed', 2, 2)`,
			},
			stmt:    activeReply,
			wantErr: false,
		},
		{
			name: "several completed assistants allowed",
			setup: []string{
				`INSERT INTO messages (id, role, content, status, created_at, updated_at) VALUES ('msg_reply1', 'assistant', 'done', 'completed', 2, 2)`,
			},
			stmt:    `INSERT INTO messages (id, role, content, status, created_at, updated_at) VALUES ('msg_reply2', 'assistant', 'done', 'completed', 3, 3)`,
			wantErr: false,
		},
		{
			name:    "tool call with missing message fails FK",
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_missing', 0, 'call_1', 'tool', '{}', '', 'completed', 0, 0, 0)`,
			wantErr: true,
		},
		{
			name: "tool call checks status and flags",
			setup: []string{
				userMsg,
				activeReply,
			},
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_reply', 0, 'call_1', 'tool', '{}', '', 'paused', 0, 0, 0)`,
			wantErr: true,
		},
		{
			name: "tool call duration out of range rejected",
			setup: []string{
				userMsg,
				activeReply,
			},
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_reply', 0, 'call_1', 'tool', '{}', '', 'completed', 0, 9223372036855, 0)`,
			wantErr: true,
		},
		{
			name: "activity round and entry accepted",
			setup: []string{
				userMsg,
				activeReply,
				`INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_reply', 0, 'call_1', 'tool', '{}', '', 'running', 0, 0, 0)`,
				`INSERT INTO message_activity_rounds (message_id, round_number, boundary) VALUES ('msg_reply', 1, 'open')`,
			},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, tool_call_id) VALUES ('msg_reply', 0, 'call_1', 'action', 'tool_boundary', 1, 'call_1')`,
			wantErr: false,
		},
		{
			name: "activity entry checks kind placement",
			setup: []string{
				userMsg,
				activeReply,
				`INSERT INTO message_activity_rounds (message_id, round_number, boundary) VALUES ('msg_reply', 1, 'open')`,
			},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number) VALUES ('msg_reply', 0, 'seg_1', 'final', 'tool_boundary', 1)`,
			wantErr: true,
		},
		{
			name: "message stats requires existing message",
			stmt: `INSERT INTO message_stats (message_id, model, profile_id, context_window, usage_known,
			       prompt_tokens, completion_tokens, total_tokens, cached_prompt_tokens, cache_write_tokens,
			       reasoning_tokens, model_ms, tool_ms, decode_ms, steps_json)
			       VALUES ('msg_missing', 'm', 'p', 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, '[{"kind":"model","durationMs":1}]')`,
			wantErr: true,
		},
		{
			name:    "usage record accepts empty message id",
			stmt:    `INSERT INTO usage_records (id, kind, outcome, occurred_at, duration_ms, tokens_known) VALUES ('use_1', 'llm', 'ok', 1, 1, 0)`,
			wantErr: false,
		},
		{
			name:    "usage record accepts orphan message id",
			stmt:    `INSERT INTO usage_records (id, message_id, kind, outcome, occurred_at, duration_ms, tokens_known) VALUES ('use_1', 'msg_orphan', 'llm', 'ok', 1, 1, 0)`,
			wantErr: false,
		},
		{
			name:    "usage unknown kind rejected",
			stmt:    `INSERT INTO usage_records (id, kind, outcome, occurred_at, duration_ms, tokens_known) VALUES ('use_1', 'image', 'ok', 1, 1, 0)`,
			wantErr: true,
		},
		{
			name:    "usage unknown outcome rejected",
			stmt:    `INSERT INTO usage_records (id, kind, outcome, occurred_at, duration_ms, tokens_known) VALUES ('use_1', 'llm', 'maybe', 1, 1, 0)`,
			wantErr: true,
		},
		{
			name:    "usage negative duration rejected",
			stmt:    `INSERT INTO usage_records (id, kind, outcome, occurred_at, duration_ms, tokens_known) VALUES ('use_1', 'llm', 'ok', 1, -1, 0)`,
			wantErr: true,
		},
		{
			name:    "usage negative ttft rejected",
			stmt:    `INSERT INTO usage_records (id, kind, outcome, occurred_at, duration_ms, ttft_ms, tokens_known) VALUES ('use_1', 'llm', 'ok', 1, 1, -1, 0)`,
			wantErr: true,
		},
		{
			name:    "usage negative cost rejected",
			stmt:    `INSERT INTO usage_records (id, kind, outcome, occurred_at, duration_ms, tokens_known, cost_micros) VALUES ('use_1', 'llm', 'ok', 1, 1, 0, -1)`,
			wantErr: true,
		},
		{
			name:    "usage invalid tokens_known rejected",
			stmt:    `INSERT INTO usage_records (id, kind, outcome, occurred_at, duration_ms, tokens_known) VALUES ('use_1', 'llm', 'ok', 1, 1, 2)`,
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := newTestDB(t)
			ctx := context.Background()
			for _, q := range tc.setup {
				_, err := db.sql.ExecContext(ctx, q)
				require.NoError(t, err)
			}
			_, err := db.sql.ExecContext(ctx, tc.stmt)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestMessageDeleteCascadesChildrenButNotUsage(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	stmts := []string{
		`INSERT INTO messages (id, role, content, status, created_at, updated_at, reasoning, activity_version) VALUES ('msg_assistant', 'assistant', 'done', 'completed', 1, 2, 'thinking', 1)`,
		`INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_assistant', 0, 'call_1', 'tool', '{}', 'ok', 'completed', 0, 5, 0)`,
		`INSERT INTO message_activity_rounds (message_id, round_number, boundary) VALUES ('msg_assistant', 1, 'completed')`,
		`INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, tool_call_id) VALUES ('msg_assistant', 0, 'call_1', 'action', 'tool_boundary', 1, 'call_1')`,
		`INSERT INTO message_stats (message_id, model, profile_id, context_window, usage_known, prompt_tokens, completion_tokens, total_tokens, cached_prompt_tokens, cache_write_tokens, reasoning_tokens, model_ms, tool_ms, decode_ms, steps_json) VALUES ('msg_assistant', 'm', 'p', 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, '[{"kind":"model","durationMs":1}]')`,
		`INSERT INTO usage_records (id, message_id, kind, outcome, occurred_at, duration_ms, tokens_known) VALUES ('use_1', 'msg_assistant', 'llm', 'ok', 1, 1, 0)`,
	}
	for _, q := range stmts {
		_, err := db.sql.ExecContext(ctx, q)
		require.NoError(t, err)
	}
	execSQL(t, db, `DELETE FROM messages WHERE id = 'msg_assistant'`)
	for _, table := range []string{
		"messages", "message_tool_calls", "message_activity_rounds",
		"message_activity_entries", "message_stats",
	} {
		require.Equal(t, 0, rowCount(t, db, table), "table %s", table)
	}
	require.Equal(t, 1, rowCount(t, db, "usage_records"))
}

func TestOpenRejectsLegacyV1AndV6WithoutTouchingData(t *testing.T) {
	tests := []struct {
		name string
		ddl  string
		wal  bool
	}{
		{name: "legacy version 1", ddl: legacyV1DDL},
		{name: "legacy version 6", ddl: legacyV6DDL},
		{name: "legacy version 6 in WAL mode", ddl: legacyV6DDL, wal: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			path := filepath.Join(dir, "custom-path.db")
			createLegacyDB(t, path, tc.ddl, tc.wal)
			before, err := os.ReadFile(path)
			require.NoError(t, err)
			require.NotEmpty(t, before)
			entriesBefore, err := os.ReadDir(dir)
			require.NoError(t, err)
			beforeNames := make([]string, 0, len(entriesBefore))
			for _, entry := range entriesBefore {
				beforeNames = append(beforeNames, entry.Name())
			}

			db, err := Open(ctx, path)
			require.Error(t, err)
			require.ErrorIs(t, err, ErrIncompatibleSchema)
			require.Nil(t, db)

			after, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, before, after, "legacy database file bytes changed")
			entriesAfter, err := os.ReadDir(dir)
			require.NoError(t, err)
			afterNames := make([]string, 0, len(entriesAfter))
			for _, entry := range entriesAfter {
				afterNames = append(afterNames, entry.Name())
			}
			require.ElementsMatch(t, beforeNames, afterNames, "validation created or removed sidecar files")
		})
	}
}

func TestOpenRejectsUnknownSchemaAndAcceptsNewSchemaReopen(t *testing.T) {
	ctx := context.Background()
	t.Run("unknown table rejected", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "custom-path.db")
		raw, err := sqlx.Open("sqlite", path)
		require.NoError(t, err)
		_, err = raw.ExecContext(ctx, `CREATE TABLE unrelated (id INTEGER PRIMARY KEY)`)
		require.NoError(t, err)
		require.NoError(t, raw.Close())
		db, err := Open(ctx, path)
		require.ErrorIs(t, err, ErrIncompatibleSchema)
		require.Nil(t, db)
	})

	t.Run("valid new schema reopens", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "lily-dialogue.db")
		db, err := Open(ctx, path)
		require.NoError(t, err)
		require.NoError(t, db.Migrate(ctx))
		execSQL(t, db, `INSERT INTO messages (id, role, content, status, created_at, updated_at) VALUES ('msg_1', 'user', 'hi', 'completed', 1, 1)`)
		require.NoError(t, db.Close())

		reopened, err := Open(ctx, path)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, reopened.Close()) })
		require.NoError(t, reopened.Migrate(ctx))
		require.Equal(t, 1, rowCount(t, reopened, "messages"))
		require.Equal(t, int64(2), appliedVersion(t, reopened))
	})

	t.Run("empty zero byte file accepted", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "empty.db")
		require.NoError(t, os.WriteFile(path, nil, 0o600))
		db, err := Open(ctx, path)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, db.Close()) })
		require.NoError(t, db.Migrate(ctx))
		require.Equal(t, int64(2), appliedVersion(t, db))
	})
}

func TestMigrateRejectsIncompatibleSchemaBeforeGoose(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "custom-path.db")
	createLegacyDB(t, path, legacyV1DDL, false)
	// Simulate a DB handle opened before the schema was swapped in by using a
	// direct connection to the legacy file; Migrate must refuse to run goose.
	raw, err := sqlx.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_txlock=immediate")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, raw.Close()) })
	db := &DB{sql: raw}
	err = db.Migrate(ctx)
	require.ErrorIs(t, err, ErrIncompatibleSchema)
	require.Equal(t, 0, tableCount(t, db, "message_stats"))
	require.Equal(t, 1, tableCount(t, db, "conversations"))
}

func hasColumn(t *testing.T, db *DB, table, column string) bool {
	t.Helper()
	n := queryCount(t, db,
		fmt.Sprintf(`SELECT COUNT(*) FROM pragma_table_info('%s') WHERE name = ?`, table), column)
	return n > 0
}

func isStrictTable(t *testing.T, db *DB, table string) bool {
	t.Helper()
	var strict int
	require.NoError(t, db.sql.QueryRowContext(context.Background(),
		`SELECT strict FROM pragma_table_list WHERE schema = 'main' AND name = ?`, table,
	).Scan(&strict))
	return strict == 1
}

func createLegacyDB(t *testing.T, path, ddl string, wal bool) {
	t.Helper()
	ctx := context.Background()
	dsn := path
	if wal {
		dsn = path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	}
	db, err := sqlx.Open("sqlite", dsn)
	require.NoError(t, err)
	require.NoError(t, db.PingContext(ctx))
	for _, stmt := range splitSQLScript(ddl) {
		_, err := db.ExecContext(ctx, stmt)
		require.NoError(t, err, "legacy statement: %s", stmt)
	}
	require.NoError(t, db.Close())
}

func splitSQLScript(script string) []string {
	parts := strings.Split(script, ";")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

const legacyGooseV1 = `
CREATE TABLE goose_db_version (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    version_id INTEGER NOT NULL,
    is_applied INTEGER NOT NULL,
    tstamp TIMESTAMP DEFAULT (datetime('now'))
);
INSERT INTO goose_db_version (version_id, is_applied) VALUES (0, 1);
INSERT INTO goose_db_version (version_id, is_applied) VALUES (1, 1);
`

const legacyV1DDL = `
CREATE TABLE conversations (
    id TEXT NOT NULL PRIMARY KEY,
    title TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;
CREATE TABLE messages (
    id TEXT NOT NULL PRIMARY KEY,
    conversation_id TEXT NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    position INTEGER NOT NULL CHECK (position >= 0),
    role TEXT NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    content TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'streaming', 'completed', 'failed', 'cancelled')),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (conversation_id, position)
) STRICT;
CREATE TABLE channel_bindings (
    id TEXT NOT NULL PRIMARY KEY,
    channel TEXT NOT NULL CHECK (channel IN ('discord', 'opencode')),
    external_ref TEXT NOT NULL,
    conversation_id TEXT NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    UNIQUE (channel, external_ref)
) STRICT;
CREATE INDEX idx_channel_bindings_conversation_id ON channel_bindings (conversation_id);
INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('conv_1', 'Legacy', 1, 1);
INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at)
VALUES ('msg_1', 'conv_1', 0, 'user', 'legacy', 'completed', 1, 1);
` + legacyGooseV1

const legacyV6DDL = `
CREATE TABLE conversations (
    id TEXT NOT NULL PRIMARY KEY,
    title TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;
CREATE TABLE messages (
    id TEXT NOT NULL PRIMARY KEY,
    conversation_id TEXT NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    position INTEGER NOT NULL CHECK (position >= 0),
    role TEXT NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    content TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'streaming', 'completed', 'failed', 'cancelled')),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    reasoning TEXT NULL,
    activity_version INTEGER NULL CHECK (activity_version IS NULL OR activity_version >= 1),
    UNIQUE (conversation_id, position)
) STRICT;
CREATE TABLE channel_bindings (
    id TEXT NOT NULL PRIMARY KEY,
    channel TEXT NOT NULL CHECK (channel IN ('discord', 'opencode')),
    external_ref TEXT NOT NULL,
    conversation_id TEXT NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    UNIQUE (channel, external_ref)
) STRICT;
CREATE TABLE message_tool_calls (
    message_id TEXT NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    position INTEGER NOT NULL CHECK (position >= 0),
    id TEXT NOT NULL CHECK (length(id) > 0),
    name TEXT NOT NULL CHECK (length(name) > 0),
    arguments TEXT NOT NULL,
    result TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('running', 'completed', 'failed', 'cancelled')),
    is_error INTEGER NOT NULL CHECK (is_error IN (0, 1)),
    duration_ms INTEGER NOT NULL CHECK (duration_ms >= 0 AND duration_ms <= 9223372036854),
    truncated INTEGER NOT NULL CHECK (truncated IN (0, 1)),
    PRIMARY KEY (message_id, position),
    UNIQUE (message_id, id)
) STRICT;
CREATE TABLE message_activity_rounds (
    message_id TEXT NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    round_number INTEGER NOT NULL CHECK (round_number >= 1),
    boundary TEXT NOT NULL CHECK (boundary IN ('open', 'tool_calls', 'completed', 'failed', 'cancelled', 'unknown')),
    started_at_ns INTEGER NULL,
    ended_at_ns INTEGER NULL,
    duration_ns INTEGER NULL CHECK (duration_ns IS NULL OR duration_ns >= 0),
    PRIMARY KEY (message_id, round_number)
) STRICT;
CREATE TABLE message_activity_entries (
    message_id TEXT NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    position INTEGER NOT NULL CHECK (position >= 0),
    entry_id TEXT NOT NULL CHECK (length(entry_id) > 0),
    kind TEXT NOT NULL CHECK (kind IN ('reasoning', 'commentary', 'final', 'action', 'generic')),
    placement TEXT NOT NULL CHECK (placement IN ('round', 'tool_boundary', 'unknown')),
    round_number INTEGER NULL CHECK (round_number IS NULL OR round_number >= 1),
    range_source TEXT NULL CHECK (range_source IS NULL OR range_source IN ('text', 'reasoning')),
    range_start INTEGER NULL,
    range_end INTEGER NULL,
    started_at_ns INTEGER NULL,
    ended_at_ns INTEGER NULL,
    duration_ns INTEGER NULL CHECK (duration_ns IS NULL OR duration_ns >= 0),
    metadata_kind TEXT NULL,
    metadata_label TEXT NULL,
    metadata_icon TEXT NULL,
    metadata_group TEXT NULL,
    tool_call_id TEXT NULL,
    PRIMARY KEY (message_id, position),
    UNIQUE (message_id, entry_id)
) STRICT;
CREATE TABLE message_stats (
    message_id TEXT NOT NULL PRIMARY KEY REFERENCES messages (id) ON DELETE CASCADE,
    model TEXT NOT NULL,
    profile_id TEXT NOT NULL,
    context_window INTEGER NOT NULL DEFAULT 0 CHECK (context_window >= 0),
    usage_known INTEGER NOT NULL CHECK (usage_known IN (0, 1)),
    prompt_tokens INTEGER NOT NULL CHECK (prompt_tokens >= 0),
    completion_tokens INTEGER NOT NULL CHECK (completion_tokens >= 0),
    total_tokens INTEGER NOT NULL CHECK (total_tokens >= 0),
    cached_prompt_tokens INTEGER NOT NULL CHECK (cached_prompt_tokens >= 0),
    cache_write_tokens INTEGER NOT NULL CHECK (cache_write_tokens >= 0),
    reasoning_tokens INTEGER NOT NULL CHECK (reasoning_tokens >= 0),
    model_ms INTEGER NOT NULL CHECK (model_ms >= 0),
    tool_ms INTEGER NOT NULL CHECK (tool_ms >= 0),
    decode_ms INTEGER NOT NULL CHECK (decode_ms >= 0),
    steps_json TEXT NOT NULL
) STRICT;
CREATE TABLE usage_records (
    id TEXT NOT NULL PRIMARY KEY,
    conversation_id TEXT NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    message_id TEXT NOT NULL DEFAULT '',
    session_id TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL CHECK (kind IN ('llm', 'tool', 'decision', 'stt', 'tts')),
    profile_id TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    tool TEXT NOT NULL DEFAULT '',
    outcome TEXT NOT NULL CHECK (outcome IN ('ok', 'failed', 'cancelled')),
    occurred_at INTEGER NOT NULL,
    duration_ms INTEGER NOT NULL CHECK (duration_ms >= 0),
    ttft_ms INTEGER NULL CHECK (ttft_ms IS NULL OR ttft_ms >= 0),
    tokens_known INTEGER NOT NULL CHECK (tokens_known IN (0, 1)),
    prompt_tokens INTEGER NOT NULL DEFAULT 0,
    completion_tokens INTEGER NOT NULL DEFAULT 0,
    total_tokens INTEGER NOT NULL DEFAULT 0,
    cached_prompt_tokens INTEGER NOT NULL DEFAULT 0,
    cache_write_tokens INTEGER NOT NULL DEFAULT 0,
    reasoning_tokens INTEGER NOT NULL DEFAULT 0,
    audio_in_ms INTEGER NOT NULL DEFAULT 0,
    chars_in INTEGER NOT NULL DEFAULT 0,
    audio_out_ms INTEGER NOT NULL DEFAULT 0,
    pricing_json TEXT NULL,
    cost_micros INTEGER NULL,
    detail_json TEXT NULL
) STRICT;
CREATE TABLE voice_event_spool (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    priority INTEGER NOT NULL CHECK (priority IN (0, 1)),
    payload BLOB NOT NULL
) STRICT;
CREATE INDEX idx_channel_bindings_conversation_id ON channel_bindings (conversation_id);
CREATE INDEX idx_usage_records_conversation_id ON usage_records (conversation_id, occurred_at);
CREATE INDEX idx_message_activity_entries_round ON message_activity_entries (message_id, round_number);
CREATE INDEX idx_message_activity_entries_tool ON message_activity_entries (message_id, tool_call_id);
CREATE TABLE goose_db_version (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    version_id INTEGER NOT NULL,
    is_applied INTEGER NOT NULL,
    tstamp TIMESTAMP DEFAULT (datetime('now'))
);
INSERT INTO goose_db_version (version_id, is_applied) VALUES (0, 1);
INSERT INTO goose_db_version (version_id, is_applied) VALUES (1, 1);
INSERT INTO goose_db_version (version_id, is_applied) VALUES (2, 1);
INSERT INTO goose_db_version (version_id, is_applied) VALUES (3, 1);
INSERT INTO goose_db_version (version_id, is_applied) VALUES (4, 1);
INSERT INTO goose_db_version (version_id, is_applied) VALUES (5, 1);
INSERT INTO goose_db_version (version_id, is_applied) VALUES (6, 1);
INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('conv_1', 'Legacy', 1, 1);
INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at)
VALUES ('msg_1', 'conv_1', 0, 'assistant', 'legacy reply', 'completed', 1, 1);
INSERT INTO usage_records (id, conversation_id, message_id, kind, outcome, occurred_at, duration_ms, tokens_known)
VALUES ('use_1', 'conv_1', 'msg_1', 'llm', 'ok', 1, 1, 0);
`
