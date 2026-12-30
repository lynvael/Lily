package sqlite

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

var testBaseTime = time.Date(2026, 1, 2, 3, 4, 5, 123_000_000, time.UTC)

func newTestDB(t *testing.T) *DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lily-dialogue.db")
	db, err := Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.Migrate(context.Background()))
	return db
}

func execSQL(t *testing.T, db *DB, query string, args ...any) {
	t.Helper()
	_, err := db.sql.ExecContext(context.Background(), query, args...)
	require.NoError(t, err)
}

func queryCount(t *testing.T, db *DB, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, db.sql.QueryRowContext(context.Background(), query, args...).Scan(&n))
	return n
}

func tableCount(t *testing.T, db *DB, name string) int {
	t.Helper()
	return queryCount(t, db,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name)
}

func indexCount(t *testing.T, db *DB, name string) int {
	t.Helper()
	return queryCount(t, db,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, name)
}

func rowCount(t *testing.T, db *DB, table string) int {
	t.Helper()
	return queryCount(t, db, fmt.Sprintf(`SELECT COUNT(*) FROM %s`, table))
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
	return queryCount(t, db,
		`SELECT COUNT(*) FROM goose_db_version WHERE version_id = ? AND is_applied = 1`, version)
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

func msgID(n int) convdomain.MessageID {
	return convdomain.MessageID(fmt.Sprintf("msg_018f0000-0000-7000-8000-%012d", n))
}

func mustMessage(
	t *testing.T,
	id convdomain.MessageID,
	role convdomain.Role,
	content string,
	status convdomain.MessageStatus,
	createdAt, updatedAt time.Time,
) convdomain.Message {
	t.Helper()
	m, err := convdomain.RestoreMessage(id, role, content, status, createdAt, updatedAt,
		convdomain.RestoredArtifacts{}, nil)
	require.NoError(t, err)
	return m
}

func mustTurn(
	t *testing.T,
	userIDs []convdomain.MessageID,
	replyID convdomain.MessageID,
	texts []string,
	now time.Time,
) convdomain.Turn {
	t.Helper()
	turn, err := convdomain.NewTurn(userIDs, replyID, texts, now)
	require.NoError(t, err)
	return *turn
}

func fixtureReplyStats(t *testing.T) *convdomain.ReplyStats {
	t.Helper()
	steps := []convdomain.ReplyStep{
		{
			Kind:         convdomain.StepModel,
			Duration:     1500 * time.Millisecond,
			FirstOutput:  350 * time.Millisecond,
			Usage:        convdomain.Usage{PromptTokens: 1200, CompletionTokens: 120, TotalTokens: 1320, CachedPromptTokens: 400, CacheWriteTokens: 50, ReasoningTokens: 30},
			UsageKnown:   true,
			FinishReason: "tool_calls",
		},
		{
			Kind:     convdomain.StepTool,
			Tool:     "lookup",
			Failed:   false,
			Duration: 25 * time.Millisecond,
		},
		{
			Kind:         convdomain.StepModel,
			Duration:     800 * time.Millisecond,
			FirstOutput:  120 * time.Millisecond,
			Usage:        convdomain.Usage{PromptTokens: 1400, CompletionTokens: 60, TotalTokens: 1460},
			UsageKnown:   true,
			FinishReason: "stop",
		},
	}
	stats, err := convdomain.NewReplyStats("gpt-4o-mini", "openai-main", 128000, steps)
	require.NoError(t, err)
	return stats
}

func assertTimeMillis(t *testing.T, want, got time.Time) {
	t.Helper()
	require.Equal(t, time.UTC, got.Location())
	require.True(t, want.UTC().Truncate(time.Millisecond).Equal(got),
		"want %s, got %s", want.UTC().Truncate(time.Millisecond), got)
}
