package sqlite

import (
	"context"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
)

func hasColumn(t *testing.T, db *DB, table, column string) bool {
	t.Helper()
	return queryCount(t, db, `SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, column) == 1
}

func newMigrationProvider(t *testing.T, db *DB) *goose.Provider {
	t.Helper()
	sub, err := fs.Sub(migrationsFS, "migrations")
	require.NoError(t, err)
	provider, err := goose.NewProvider(
		goose.DialectSQLite3,
		db.sql.DB,
		sub,
		goose.WithDisableGlobalRegistry(true),
	)
	require.NoError(t, err)
	return provider
}

func TestMigrateFromV3ToV4PreservesData(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lily.db")
	db, err := Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	_, err = newMigrationProvider(t, db).UpTo(ctx, 3)
	require.NoError(t, err)
	require.Equal(t, int64(3), appliedVersion(t, db))
	require.False(t, hasColumn(t, db, "usage_records", "detail_json"))

	execSQL(t, db, `INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('conv_v3', 'Old chat', 1, 1)`)
	execSQL(t, db, `INSERT INTO usage_records (id, conversation_id, message_id, kind, outcome, occurred_at, duration_ms, tokens_known)
	                VALUES ('use_v3', 'conv_v3', 'msg_v3', 'llm', 'ok', 1000, 5, 1)`)

	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(5), appliedVersion(t, db))
	require.True(t, hasColumn(t, db, "usage_records", "detail_json"))
	var colType string
	var colNotNull int
	var colDefault *string
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT type, "notnull", dflt_value FROM pragma_table_info('usage_records') WHERE name = 'detail_json'`).
		Scan(&colType, &colNotNull, &colDefault))
	require.Equal(t, "TEXT", colType)
	require.Equal(t, 0, colNotNull, "detail_json must be nullable")
	require.Nil(t, colDefault)
	require.Equal(t, 1, indexCount(t, db, "idx_usage_records_conversation_id"))

	var messageID string
	var detailJSON *string
	err = db.sql.QueryRowContext(ctx, `SELECT message_id, detail_json FROM usage_records WHERE id = 'use_v3'`).
		Scan(&messageID, &detailJSON)
	require.NoError(t, err)
	require.Equal(t, "msg_v3", messageID)
	require.Nil(t, detailJSON, "legacy rows must read NULL detail_json")

	// A new decision row can carry a detail snapshot while other kinds may leave it NULL.
	execSQL(t, db, `INSERT INTO usage_records (id, conversation_id, message_id, kind, outcome, occurred_at, duration_ms, tokens_known, detail_json)
	                VALUES ('use_decision', 'conv_v3', 'msg_v3', 'decision', 'ok', 2000, 7, 1, '{"chosen":"speak"}')`)
	var stored string
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT detail_json FROM usage_records WHERE id = 'use_decision'`).Scan(&stored))
	require.JSONEq(t, `{"chosen":"speak"}`, stored)
}

func TestUsageRecordsV4ConstraintsStillEnforced(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	valid := `INSERT INTO usage_records (id, conversation_id, kind, outcome, occurred_at, duration_ms, tokens_known, detail_json)
	          VALUES ('use_1', 'conv_1', 'decision', 'ok', 1, 1, 0, '{"a":1}')`

	tests := []struct {
		name    string
		stmt    string
		wantErr bool
	}{
		{
			name:    "valid decision row with detail_json",
			stmt:    valid,
			wantErr: false,
		},
		{
			name:    "detail_json accepts NULL",
			stmt:    `INSERT INTO usage_records (id, conversation_id, kind, outcome, occurred_at, duration_ms, tokens_known, detail_json) VALUES ('use_2', 'conv_1', 'decision', 'ok', 1, 1, 0, NULL)`,
			wantErr: false,
		},
		{
			// STRICT coerces INTEGER 42 to text '42', but a BLOB cannot become TEXT.
			name:    "blob detail_json rejected by STRICT",
			stmt:    `INSERT INTO usage_records (id, conversation_id, kind, outcome, occurred_at, duration_ms, tokens_known, detail_json) VALUES ('use_3', 'conv_1', 'decision', 'ok', 1, 1, 0, x'00')`,
			wantErr: true,
		},
		{
			name:    "unknown kind still rejected by CHECK",
			stmt:    `INSERT INTO usage_records (id, conversation_id, kind, outcome, occurred_at, duration_ms, tokens_known) VALUES ('use_4', 'conv_1', 'image', 'ok', 1, 1, 0)`,
			wantErr: true,
		},
		{
			name:    "missing conversation still fails FK",
			stmt:    `INSERT INTO usage_records (id, conversation_id, kind, outcome, occurred_at, duration_ms, tokens_known) VALUES ('use_5', 'conv_missing', 'decision', 'ok', 1, 1, 0)`,
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := newTestDB(t)
			execSQL(t, db, `INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('conv_1', 'Chat', 1, 1)`)
			_, err := db.sql.ExecContext(ctx, tc.stmt)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestMigrateV4DownAndUpAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lily.db")
	db, err := Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(5), appliedVersion(t, db))

	execSQL(t, db, `INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('conv_1', 'Chat', 1, 1)`)
	execSQL(t, db, `INSERT INTO usage_records (id, conversation_id, kind, outcome, occurred_at, duration_ms, tokens_known, detail_json)
	                VALUES ('use_1', 'conv_1', 'decision', 'ok', 1, 1, 0, '{}')`)

	provider := newMigrationProvider(t, db)
	_, err = provider.DownTo(ctx, 3)
	require.NoError(t, err)
	require.Equal(t, int64(3), appliedVersion(t, db))
	require.False(t, hasColumn(t, db, "usage_records", "detail_json"))
	require.Equal(t, 1, indexCount(t, db, "idx_usage_records_conversation_id"))
	require.Equal(t, 1, rowCount(t, db, "usage_records"), "down keeps existing usage rows")

	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(5), appliedVersion(t, db))
	require.True(t, hasColumn(t, db, "usage_records", "detail_json"))
	require.Equal(t, 1, rowCount(t, db, "usage_records"))
	var detailJSON *string
	require.NoError(t, db.sql.QueryRowContext(ctx, `SELECT detail_json FROM usage_records WHERE id = 'use_1'`).Scan(&detailJSON))
	require.Nil(t, detailJSON)

	_, err = provider.DownTo(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, int64(0), appliedVersion(t, db))
	require.Equal(t, 0, tableCount(t, db, "usage_records"))

	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(5), appliedVersion(t, db))
	require.True(t, hasColumn(t, db, "usage_records", "detail_json"))
	require.Equal(t, 1, indexCount(t, db, "idx_usage_records_conversation_id"))
}
