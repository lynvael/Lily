package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

func TestMigrateFromV4ToV5PreservesMessages(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lily.db")
	db, err := Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	_, err = newMigrationProvider(t, db).UpTo(ctx, 4)
	require.NoError(t, err)
	require.Equal(t, int64(4), appliedVersion(t, db))
	require.False(t, hasColumn(t, db, "messages", "reasoning"))
	require.False(t, hasColumn(t, db, "messages", "tool_calls_json"))

	base := testBaseTime
	execSQL(t, db, `INSERT INTO conversations (id, title, created_at, updated_at) VALUES (?, 'Old chat', ?, ?)`,
		string(convID(1)), base.UnixMilli(), base.UnixMilli())
	execSQL(t, db, `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at)
	                VALUES (?, ?, 0, 'assistant', 'legacy reply', 'completed', ?, ?)`,
		string(msgID(1)), string(convID(1)), base.UnixMilli(), base.UnixMilli())

	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(6), appliedVersion(t, db))
	for _, column := range []string{"reasoning", "activity_version"} {
		require.True(t, hasColumn(t, db, "messages", column), "column %s", column)
		var colType string
		var colNotNull int
		var colDefault *string
		require.NoError(t, db.sql.QueryRowContext(ctx,
			`SELECT type, "notnull", dflt_value FROM pragma_table_info('messages') WHERE name = ?`, column).
			Scan(&colType, &colNotNull, &colDefault))
		if column == "activity_version" {
			require.Equal(t, "INTEGER", colType)
		} else {
			require.Equal(t, "TEXT", colType)
		}
		require.Equal(t, 0, colNotNull, "%s must be nullable", column)
		require.Nil(t, colDefault)
	}
	require.False(t, hasColumn(t, db, "messages", "tool_calls_json"))
	require.False(t, hasColumn(t, db, "messages", "activity_json"))
	require.Equal(t, 1, rowCount(t, db, "messages"))
	for _, table := range []string{"message_tool_calls", "message_activity_rounds", "message_activity_entries"} {
		require.Equal(t, 1, tableCount(t, db, table), "table %s", table)
	}

	got, err := NewConversationRepository(db).Get(ctx, convID(1))
	require.NoError(t, err)
	require.Len(t, got.Messages(), 1)
	require.Equal(t, "legacy reply", got.Messages()[0].Text())
	require.Empty(t, got.Messages()[0].Reasoning())
	require.Nil(t, got.Messages()[0].ToolCalls())
	require.Nil(t, got.Messages()[0].Activity())
}

func TestMessagesV5ColumnsConstraints(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	valid := `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, reasoning, tool_calls_json)
	          VALUES ('msg_1', 'conv_1', 0, 'assistant', 'hi', 'completed', 1, 1, 'thinking', '[]')`

	tests := []struct {
		name    string
		stmt    string
		wantErr bool
	}{
		{
			name:    "valid message with artifacts",
			stmt:    valid,
			wantErr: false,
		},
		{
			name:    "artifact columns accept NULL",
			stmt:    `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, reasoning, tool_calls_json) VALUES ('msg_2', 'conv_1', 1, 'assistant', 'yo', 'completed', 1, 1, NULL, NULL)`,
			wantErr: false,
		},
		{
			// STRICT coerces INTEGER to TEXT, but a BLOB cannot become TEXT.
			name:    "blob tool_calls_json rejected by STRICT",
			stmt:    `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, tool_calls_json) VALUES ('msg_3', 'conv_1', 2, 'assistant', 'yo', 'completed', 1, 1, x'00')`,
			wantErr: true,
		},
		{
			name:    "blob reasoning rejected by STRICT",
			stmt:    `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, reasoning) VALUES ('msg_4', 'conv_1', 3, 'assistant', 'yo', 'completed', 1, 1, x'00')`,
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "lily.db")
			db, err := Open(ctx, path)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, db.Close()) })
			_, err = newMigrationProvider(t, db).UpTo(ctx, 5)
			require.NoError(t, err)
			require.Equal(t, int64(5), appliedVersion(t, db))
			execSQL(t, db, `INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('conv_1', 'Chat', 1, 1)`)
			_, err = db.sql.ExecContext(ctx, tc.stmt)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestMigrateV5DownAndUpAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lily.db")
	db, err := Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(6), appliedVersion(t, db))

	base := testBaseTime
	msg := mustMessageWithArtifacts(t, msgID(1), convdomain.RoleAssistant, "reply",
		convdomain.MessageCompleted, base, base, convdomain.RestoredArtifacts{
			Reasoning: "why",
			ToolCalls: []convdomain.ToolCallRecord{{
				ID: "call_1", Name: "search", Result: "ok", Status: convdomain.ToolCallCompleted, Duration: 12 * time.Millisecond,
			}},
		})
	conv := mustConversation(t, convID(1), "Chat", base, base, msg)
	require.NoError(t, NewConversationRepository(db).Save(ctx, conv))

	provider := newMigrationProvider(t, db)
	_, err = provider.DownTo(ctx, 4)
	require.NoError(t, err)
	require.Equal(t, int64(4), appliedVersion(t, db))
	require.False(t, hasColumn(t, db, "messages", "reasoning"))
	require.False(t, hasColumn(t, db, "messages", "tool_calls_json"))
	require.False(t, hasColumn(t, db, "messages", "activity_version"))
	require.Equal(t, 0, tableCount(t, db, "message_tool_calls"))
	require.Equal(t, 0, tableCount(t, db, "message_activity_rounds"))
	require.Equal(t, 0, tableCount(t, db, "message_activity_entries"))
	require.Equal(t, 1, rowCount(t, db, "messages"), "down keeps existing messages")

	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(6), appliedVersion(t, db))
	require.True(t, hasColumn(t, db, "messages", "reasoning"))
	require.True(t, hasColumn(t, db, "messages", "activity_version"))
	require.False(t, hasColumn(t, db, "messages", "tool_calls_json"))
	require.Equal(t, 1, rowCount(t, db, "messages"))
	var reasoning, activityVersion *string
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT reasoning, activity_version FROM messages WHERE id = ?`, string(msgID(1))).
		Scan(&reasoning, &activityVersion))
	require.Nil(t, reasoning)
	require.Nil(t, activityVersion)
	got, err := NewConversationRepository(db).Get(ctx, convID(1))
	require.NoError(t, err)
	require.Empty(t, got.Messages()[0].Reasoning())
	require.Nil(t, got.Messages()[0].ToolCalls())
	require.Nil(t, got.Messages()[0].Activity())

	_, err = provider.DownTo(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, int64(0), appliedVersion(t, db))
	require.Equal(t, 0, tableCount(t, db, "messages"))

	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(6), appliedVersion(t, db))
	require.True(t, hasColumn(t, db, "messages", "reasoning"))
	require.True(t, hasColumn(t, db, "messages", "activity_version"))
	require.False(t, hasColumn(t, db, "messages", "tool_calls_json"))
	require.Equal(t, 1, tableCount(t, db, "message_tool_calls"))
	require.Equal(t, 1, tableCount(t, db, "message_activity_rounds"))
	require.Equal(t, 1, tableCount(t, db, "message_activity_entries"))
}
