package sqlite

import (
	"context"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

func TestMigrateFromV2ToV3PreservesData(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lily.db")
	db, err := Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	sub, err := fs.Sub(migrationsFS, "migrations")
	require.NoError(t, err)
	provider, err := goose.NewProvider(
		goose.DialectSQLite3,
		db.sql.DB,
		sub,
		goose.WithDisableGlobalRegistry(true),
	)
	require.NoError(t, err)
	_, err = provider.UpTo(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, int64(2), appliedVersion(t, db))
	require.Equal(t, 0, tableCount(t, db, "message_stats"))
	require.Equal(t, 0, tableCount(t, db, "usage_records"))

	created := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	legacyID := convID(1)
	legacyMsgID := msgID(1)
	execSQL(t, db, `INSERT INTO conversations (id, title, created_at, updated_at) VALUES (?, 'Old chat', ?, ?)`,
		string(legacyID), created.UnixMilli(), created.UnixMilli())
	execSQL(t, db, `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at)
	                VALUES (?, ?, 0, 'assistant', 'legacy reply', 'completed', ?, ?)`,
		string(legacyMsgID), string(legacyID), created.UnixMilli(), created.UnixMilli())

	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(5), appliedVersion(t, db))
	for _, table := range []string{"message_stats", "usage_records"} {
		require.Equal(t, 1, tableCount(t, db, table), "table %s", table)
	}
	require.Equal(t, 1, indexCount(t, db, "idx_usage_records_conversation_id"))

	repo := NewConversationRepository(db)
	got, err := repo.Get(ctx, legacyID)
	require.NoError(t, err)
	require.Equal(t, "Old chat", got.Title())
	require.Len(t, got.Messages(), 1)
	require.Equal(t, "legacy reply", got.Messages()[0].Text())
	require.Nil(t, got.Messages()[0].Stats())

	usageRepo := NewUsageRepository(db)
	rec := mustUsageRecord(t, usagedomain.Record{
		ID:             "use_v2",
		ConversationID: string(legacyID),
		Kind:           usagedomain.KindTTS,
		ProfileID:      "tts-1",
		Model:          "voice",
		Outcome:        usagedomain.OutcomeOK,
		OccurredAt:     created,
		CharsIn:        1,
	})
	require.NoError(t, usageRepo.Append(ctx, []usagedomain.Record{rec}))
	records, err := usageRepo.ListByConversation(ctx, string(legacyID))
	require.NoError(t, err)
	require.Len(t, records, 1)
}
