package sqlite

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
)

func newTestDB(t *testing.T) *DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lily.db")
	db, err := Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.Migrate(context.Background()))
	return db
}

func TestOpenCreatesFileAndPragmas(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "data")
	path := filepath.Join(dir, "lily.db")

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

	db, err := Open(context.Background(), filepath.Join(path, "lily.db"))
	require.Error(t, err)
	require.Nil(t, db)
}

func TestMigrateFreshAndIdempotent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lily.db")
	db, err := Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	require.NoError(t, db.Migrate(ctx))

	for _, table := range []string{
		"conversations", "messages", "channel_bindings", "voice_event_spool",
		"message_stats", "usage_records", "message_tool_calls",
		"message_activity_rounds", "message_activity_entries", "goose_db_version",
	} {
		require.Equal(t, 1, tableCount(t, db, table), "table %s", table)
	}
	require.Equal(t, 1, indexCount(t, db, "idx_channel_bindings_conversation_id"))
	require.Equal(t, 1, indexCount(t, db, "idx_usage_records_conversation_id"))
	require.Equal(t, 1, indexCount(t, db, "idx_message_activity_entries_round"))
	require.Equal(t, 1, indexCount(t, db, "idx_message_activity_entries_tool"))
	require.Equal(t, int64(6), appliedVersion(t, db))

	require.NoError(t, db.Migrate(ctx))

	require.Equal(t, 1, appliedRows(t, db, 1))
	require.Equal(t, 1, appliedRows(t, db, 2))
	require.Equal(t, 1, appliedRows(t, db, 3))
	require.Equal(t, 1, appliedRows(t, db, 4))
	require.Equal(t, 1, appliedRows(t, db, 5))
	require.Equal(t, 1, appliedRows(t, db, 6))
	require.Equal(t, int64(6), appliedVersion(t, db))
	for _, table := range []string{
		"conversations", "messages", "channel_bindings", "voice_event_spool",
		"message_stats", "usage_records", "message_tool_calls",
		"message_activity_rounds", "message_activity_entries",
	} {
		require.Equal(t, 1, tableCount(t, db, table), "table %s", table)
	}
}

func TestMigrateDownAndUpAgain(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lily.db")
	db, err := Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.Migrate(ctx))

	sub, err := fs.Sub(migrationsFS, "migrations")
	require.NoError(t, err)
	provider, err := goose.NewProvider(
		goose.DialectSQLite3,
		db.sql.DB,
		sub,
		goose.WithDisableGlobalRegistry(true),
	)
	require.NoError(t, err)
	_, err = provider.DownTo(ctx, 0)
	require.NoError(t, err)

	for _, table := range []string{
		"conversations", "messages", "channel_bindings", "voice_event_spool",
		"message_stats", "usage_records", "message_tool_calls",
		"message_activity_rounds", "message_activity_entries",
	} {
		require.Equal(t, 0, tableCount(t, db, table), "table %s", table)
	}
	require.Equal(t, 0, indexCount(t, db, "idx_channel_bindings_conversation_id"))
	require.Equal(t, 0, indexCount(t, db, "idx_usage_records_conversation_id"))
	require.Equal(t, 0, indexCount(t, db, "idx_message_activity_entries_round"))
	require.Equal(t, 0, indexCount(t, db, "idx_message_activity_entries_tool"))
	require.Equal(t, int64(0), appliedVersion(t, db))

	require.NoError(t, db.Migrate(ctx))
	for _, table := range []string{
		"conversations", "messages", "channel_bindings", "voice_event_spool",
		"message_stats", "usage_records", "message_tool_calls",
		"message_activity_rounds", "message_activity_entries",
	} {
		require.Equal(t, 1, tableCount(t, db, table), "table %s", table)
	}
	require.Equal(t, int64(6), appliedVersion(t, db))
}

func TestSchemaConstraints(t *testing.T) {
	baseConv := "INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('conv_base', 'Chat', 1, 1)"
	validMsg := `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at)
	             VALUES ('msg_base', 'conv_base', 0, 'user', 'hi', 'completed', 1, 1)`
	validBinding := `INSERT INTO channel_bindings (id, channel, external_ref, conversation_id, created_at)
	                 VALUES ('bind_base', 'discord', 'chan-1', 'conv_base', 1)`

	tests := []struct {
		name    string
		setup   []string
		stmt    string
		wantErr bool
	}{
		{
			name:    "message with missing conversation fails FK",
			setup:   nil,
			stmt:    `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at) VALUES ('msg_1', 'conv_missing', 0, 'user', 'hi', 'completed', 1, 1)`,
			wantErr: true,
		},
		{
			name:    "negative position rejected",
			setup:   []string{baseConv},
			stmt:    `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at) VALUES ('msg_1', 'conv_base', -1, 'user', 'hi', 'completed', 1, 1)`,
			wantErr: true,
		},
		{
			name:    "duplicate conversation position rejected",
			setup:   []string{baseConv, validMsg},
			stmt:    `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at) VALUES ('msg_2', 'conv_base', 0, 'assistant', 'yo', 'completed', 1, 1)`,
			wantErr: true,
		},
		{
			name:    "unknown role rejected by CHECK",
			setup:   []string{baseConv},
			stmt:    `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at) VALUES ('msg_1', 'conv_base', 0, 'tool', 'hi', 'completed', 1, 1)`,
			wantErr: true,
		},
		{
			name:    "unknown status rejected by CHECK",
			setup:   []string{baseConv},
			stmt:    `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at) VALUES ('msg_1', 'conv_base', 0, 'user', 'hi', 'done', 1, 1)`,
			wantErr: true,
		},
		{
			name:    "non-integer timestamp rejected by STRICT",
			setup:   nil,
			stmt:    `INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('conv_strict', 'Chat', 'abc', 1)`,
			wantErr: true,
		},
		{
			name:    "unknown channel rejected by CHECK",
			setup:   []string{baseConv},
			stmt:    `INSERT INTO channel_bindings (id, channel, external_ref, conversation_id, created_at) VALUES ('bind_1', 'slack', 'x', 'conv_base', 1)`,
			wantErr: true,
		},
		{
			name:    "duplicate channel binding rejected",
			setup:   []string{baseConv, validBinding},
			stmt:    `INSERT INTO channel_bindings (id, channel, external_ref, conversation_id, created_at) VALUES ('bind_2', 'discord', 'chan-1', 'conv_base', 2)`,
			wantErr: true,
		},
		{
			name:    "binding with missing conversation fails FK",
			setup:   nil,
			stmt:    `INSERT INTO channel_bindings (id, channel, external_ref, conversation_id, created_at) VALUES ('bind_1', 'discord', 'chan-1', 'conv_missing', 1)`,
			wantErr: true,
		},
		{
			name:    "same external ref on another channel allowed",
			setup:   []string{baseConv, validBinding},
			stmt:    `INSERT INTO channel_bindings (id, channel, external_ref, conversation_id, created_at) VALUES ('bind_2', 'opencode', 'chan-1', 'conv_base', 2)`,
			wantErr: false,
		},
		{
			name:    "different external ref on same channel allowed",
			setup:   []string{baseConv, validBinding},
			stmt:    `INSERT INTO channel_bindings (id, channel, external_ref, conversation_id, created_at) VALUES ('bind_2', 'discord', 'chan-2', 'conv_base', 2)`,
			wantErr: false,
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

func TestConversationDeleteCascades(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	stmts := []string{
		`INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('conv_1', 'Chat', 1, 2)`,
		`INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at) VALUES ('msg_1', 'conv_1', 0, 'user', 'hi', 'completed', 1, 1)`,
		`INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, activity_version) VALUES ('msg_2', 'conv_1', 1, 'assistant', 'yo', 'completed', 2, 2, 1)`,
		`INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_2', 0, 'call_1', 'tool', '{}', 'ok', 'completed', 0, 5, 0)`,
		`INSERT INTO message_activity_rounds (message_id, round_number, boundary) VALUES ('msg_2', 1, 'completed')`,
		`INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, range_source, range_start, range_end) VALUES ('msg_2', 0, 'seg_1', 'final', 'round', 1, 'text', 0, 1)`,
		`INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, tool_call_id) VALUES ('msg_2', 1, 'call_1', 'action', 'tool_boundary', 1, 'call_1')`,
		`INSERT INTO channel_bindings (id, channel, external_ref, conversation_id, created_at) VALUES ('bind_1', 'discord', 'chan-1', 'conv_1', 3)`,
		`INSERT INTO channel_bindings (id, channel, external_ref, conversation_id, created_at) VALUES ('bind_2', 'opencode', 'sess-1', 'conv_1', 3)`,
	}
	for _, q := range stmts {
		_, err := db.sql.ExecContext(ctx, q)
		require.NoError(t, err)
	}

	_, err := db.sql.ExecContext(ctx, `DELETE FROM conversations WHERE id = 'conv_1'`)
	require.NoError(t, err)

	for _, table := range []string{
		"conversations", "messages", "channel_bindings", "message_tool_calls",
		"message_activity_rounds", "message_activity_entries",
	} {
		require.Equal(t, 0, rowCount(t, db, table), "table %s", table)
	}
}

func tableCount(t *testing.T, db *DB, name string) int {
	t.Helper()
	return queryCount(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name)
}

func indexCount(t *testing.T, db *DB, name string) int {
	t.Helper()
	return queryCount(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, name)
}

func rowCount(t *testing.T, db *DB, table string) int {
	t.Helper()
	return queryCount(t, db, fmt.Sprintf(`SELECT COUNT(*) FROM %s`, table))
}

func queryCount(t *testing.T, db *DB, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, db.sql.QueryRowContext(context.Background(), query, args...).Scan(&n))
	return n
}

func appliedVersion(t *testing.T, db *DB) int64 {
	t.Helper()
	var v int64
	require.NoError(t, db.sql.QueryRowContext(context.Background(),
		`SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version WHERE is_applied = 1`,
	).Scan(&v))
	return v
}

func appliedRows(t *testing.T, db *DB, version int64) int {
	t.Helper()
	var n int
	require.NoError(t, db.sql.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM goose_db_version WHERE version_id = ? AND is_applied = 1`,
		version,
	).Scan(&n))
	return n
}
