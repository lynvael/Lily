package sqlite

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

func openV5DB(t *testing.T) *DB {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lily.db")
	db, err := Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = newMigrationProvider(t, db).UpTo(ctx, 5)
	require.NoError(t, err)
	require.Equal(t, int64(5), appliedVersion(t, db))
	return db
}

func v5MessageInsert(t *testing.T, db *DB, id, position, role, status, toolCallsJSON string) {
	t.Helper()
	base := testBaseTime
	execSQL(t, db,
		`INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, tool_calls_json)
		 VALUES (?, ?, ?, ?, 'legacy reply', ?, ?, ?, ?)`,
		id, string(convID(1)), position, role, status,
		base.UnixMilli(), base.UnixMilli(), toolCallsJSON,
	)
}

func TestMigrateFromV5ToV6BackfillsLegacyToolCalls(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openV5DB(t)
	base := testBaseTime
	execSQL(t, db,
		`INSERT INTO conversations (id, title, created_at, updated_at) VALUES (?, 'Legacy', ?, ?)`,
		string(convID(1)), base.UnixMilli(), base.UnixMilli(),
	)

	oversizedArgs := strings.Repeat("a", 20_000)
	oversizedResult := strings.Repeat("я", 9_000)
	callsJSON := `[
		{"id":"call_1","name":"lookup","arguments":"{\"q\":\"ключ\"}","result":"line1\nline2 \"quoted\" \\ backslash","status":"completed","durationMs":12,"isError":false,"truncated":false},
		{"id":"call_2","name":"fail_tool","arguments":"{not valid json","result":"","status":"failed","durationMs":0,"isError":true},
		{"id":"call_3","name":"clipped","arguments":"` + oversizedArgs + `","result":"` + oversizedResult + `","status":"cancelled","durationMs":9223372036854,"truncated":true}
	]`
	execSQL(t, db, `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at)
	                VALUES (?, ?, 0, 'user', 'hi', 'completed', ?, ?)`,
		string(msgID(1)), string(convID(1)), base.UnixMilli(), base.UnixMilli())
	execSQL(t, db, `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, reasoning)
	                VALUES (?, ?, 1, 'assistant', 'legacy reply', 'completed', ?, ?, 'legacy reasoning')`,
		string(msgID(2)), string(convID(1)), base.UnixMilli(), base.UnixMilli())
	v5MessageInsert(t, db, string(msgID(3)), "2", "assistant", "completed", "[]")
	v5MessageInsert(t, db, string(msgID(4)), "3", "assistant", "completed", callsJSON)
	v5MessageInsert(t, db, string(msgID(5)), "4", "assistant", "completed",
		`[{"id":"call_1","name":"other","arguments":"{}","result":"ok","status":"completed","durationMs":3}]`)
	v5MessageInsert(t, db, string(msgID(6)), "5", "assistant", "streaming",
		`[{"id":"call_live","name":"slow","arguments":"{}","result":"","status":"running","durationMs":0}]`)

	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(6), appliedVersion(t, db))
	require.False(t, hasColumn(t, db, "messages", "tool_calls_json"))
	require.False(t, hasColumn(t, db, "messages", "activity_json"))
	require.True(t, hasColumn(t, db, "messages", "activity_version"))
	var colType string
	var colNotNull int
	var colDefault *string
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT type, "notnull", dflt_value FROM pragma_table_info('messages') WHERE name = 'activity_version'`).
		Scan(&colType, &colNotNull, &colDefault))
	require.Equal(t, "INTEGER", colType)
	require.Equal(t, 0, colNotNull)
	require.Nil(t, colDefault)

	require.Equal(t, 6, rowCount(t, db, "messages"))
	var versions int
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM messages WHERE activity_version IS NOT NULL`).Scan(&versions))
	require.Equal(t, 0, versions)
	require.Equal(t, 5, rowCount(t, db, "message_tool_calls"))
	require.Equal(t, 0, rowCount(t, db, "message_activity_rounds"))
	require.Equal(t, 0, rowCount(t, db, "message_activity_entries"))

	calls := storedToolCallRows(t, db, msgID(4))
	require.Len(t, calls, 3)
	require.Equal(t, "call_1", calls[0].ID)
	require.Equal(t, "lookup", calls[0].Name)
	require.Equal(t, `{"q":"ключ"}`, calls[0].Arguments)
	require.Equal(t, "line1\nline2 \"quoted\" \\ backslash", calls[0].Result)
	require.Equal(t, "completed", calls[0].Status)
	require.Equal(t, int64(0), calls[0].IsError)
	require.Equal(t, int64(12), calls[0].DurationMs)
	require.Equal(t, int64(0), calls[0].Truncated)
	require.Equal(t, int64(0), calls[0].Position)

	require.Equal(t, "call_2", calls[1].ID)
	require.Equal(t, "{not valid json", calls[1].Arguments)
	require.Empty(t, calls[1].Result)
	require.Equal(t, "failed", calls[1].Status)
	require.Equal(t, int64(1), calls[1].IsError)
	require.Equal(t, int64(0), calls[1].DurationMs)
	require.Equal(t, int64(0), calls[1].Truncated)

	require.Equal(t, "call_3", calls[2].ID)
	require.Len(t, calls[2].Arguments, len(oversizedArgs))
	require.Equal(t, oversizedArgs, calls[2].Arguments)
	require.Equal(t, oversizedResult, calls[2].Result)
	require.Equal(t, "cancelled", calls[2].Status)
	require.Equal(t, int64(0), calls[2].IsError)
	require.Equal(t, int64(9223372036854), calls[2].DurationMs)
	require.Equal(t, int64(1), calls[2].Truncated)

	otherCalls := storedToolCallRows(t, db, msgID(5))
	require.Len(t, otherCalls, 1)
	require.Equal(t, "call_1", otherCalls[0].ID)
	require.Equal(t, int64(0), otherCalls[0].IsError)
	require.Equal(t, int64(0), otherCalls[0].Truncated)
	liveCalls := storedToolCallRows(t, db, msgID(6))
	require.Len(t, liveCalls, 1)
	require.Equal(t, "running", liveCalls[0].Status)
	require.Empty(t, storedToolCallRows(t, db, msgID(2)))
	require.Empty(t, storedToolCallRows(t, db, msgID(3)))

	repo := NewConversationRepository(db)
	got, err := repo.Get(ctx, convID(1))
	require.NoError(t, err)
	require.Len(t, got.Messages(), 6)
	for i, m := range got.Messages() {
		require.Equal(t, msgID(i+1), m.ID(), "message order %d", i)
		require.Nil(t, m.Activity(), "legacy message %d activity", i)
	}
	require.Equal(t, "legacy reasoning", got.Messages()[1].Reasoning())
	gotReply, ok := got.Message(msgID(4))
	require.True(t, ok)
	require.Nil(t, gotReply.Activity())
	require.Len(t, gotReply.ToolCalls(), 3)
	require.Equal(t, "lookup", gotReply.ToolCalls()[0].Name)
	require.Equal(t, "line1\nline2 \"quoted\" \\ backslash", gotReply.ToolCalls()[0].Result)
	require.Equal(t, 12*time.Millisecond, gotReply.ToolCalls()[0].Duration)
	require.True(t, gotReply.ToolCalls()[1].IsError)
	require.Equal(t, oversizedArgs, gotReply.ToolCalls()[2].Arguments)
	require.Equal(t, 9223372036854*time.Millisecond, gotReply.ToolCalls()[2].Duration)
	require.True(t, gotReply.ToolCalls()[2].Truncated)
	gotOther, ok := got.Message(msgID(5))
	require.True(t, ok)
	require.Len(t, gotOther.ToolCalls(), 1)
	require.Equal(t, "call_1", gotOther.ToolCalls()[0].ID)
	gotLive, ok := got.Message(msgID(6))
	require.True(t, ok)
	require.Equal(t, convdomain.ToolCallRunning, gotLive.ToolCalls()[0].Status)
	require.Nil(t, gotLive.Activity())

	require.NoError(t, repo.Save(ctx, got))
	require.Equal(t, 0, rowCount(t, db, "message_activity_rounds"))
	require.Equal(t, 0, rowCount(t, db, "message_activity_entries"))
	require.Len(t, storedToolCallRows(t, db, msgID(4)), 3)
	require.False(t, storedActivityVersion(t, db, msgID(4)).Valid)
}

func TestMigrateFromV5MalformedToolCallsRollBack(t *testing.T) {
	t.Parallel()
	validJSON := `[{"id":"ok","name":"ok_tool","arguments":"{}","result":"","status":"completed","durationMs":1}]`
	badCall := func(fields string) string {
		return `[{` + fields + `}]`
	}
	tests := []struct {
		name   string
		role   string
		status string
		raw    string
	}{
		{name: "invalid json", raw: `{`},
		{name: "empty string", raw: ``},
		{name: "whitespace only", raw: `   `},
		{name: "json null", raw: `null`},
		{name: "json object", raw: `{}`},
		{name: "json string", raw: `"[]"`},
		{name: "array scalar element", raw: `[1]`},
		{name: "array null element", raw: `[null]`},
		{name: "array array element", raw: `[[]]`},
		{
			name: "array string containing valid object",
			raw:  `["{\"id\":\"call_1\",\"name\":\"t\",\"arguments\":\"{}\",\"result\":\"\",\"status\":\"completed\",\"durationMs\":1}"]`,
		},
		{
			name: "unknown record field",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1,"unknown":true}]`,
		},
		{
			name: "duplicate record key",
			raw:  `[{"id":"call_1","id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1}]`,
		},
		{
			name: "json5 unquoted key",
			raw:  `[{id:"call_1",name:"t",arguments:"{}",result:"",status:"completed",durationMs:1}]`,
		},
		{
			name: "json5 single quotes",
			raw:  `[{'id':'call_1','name':'t','arguments':'{}','result':'','status':'completed','durationMs':1}]`,
		},
		{
			name: "json5 trailing comma",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1},]`,
		},
		{
			name: "missing id",
			raw:  `[{"name":"t","arguments":"{}","result":"","status":"completed","durationMs":1}]`,
		},
		{
			name: "empty id",
			raw:  `[{"id":"","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1}]`,
		},
		{
			name: "numeric id",
			raw:  `[{"id":7,"name":"t","arguments":"{}","result":"","status":"completed","durationMs":1}]`,
		},
		{
			name: "null id",
			raw:  `[{"id":null,"name":"t","arguments":"{}","result":"","status":"completed","durationMs":1}]`,
		},
		{
			name: "missing name",
			raw:  `[{"id":"call_1","arguments":"{}","result":"","status":"completed","durationMs":1}]`,
		},
		{
			name: "empty name",
			raw:  `[{"id":"call_1","name":"","arguments":"{}","result":"","status":"completed","durationMs":1}]`,
		},
		{
			name: "numeric name",
			raw:  `[{"id":"call_1","name":7,"arguments":"{}","result":"","status":"completed","durationMs":1}]`,
		},
		{
			name: "missing arguments",
			raw:  `[{"id":"call_1","name":"t","result":"","status":"completed","durationMs":1}]`,
		},
		{
			name: "numeric arguments",
			raw:  `[{"id":"call_1","name":"t","arguments":1,"result":"","status":"completed","durationMs":1}]`,
		},
		{
			name: "null arguments",
			raw:  `[{"id":"call_1","name":"t","arguments":null,"result":"","status":"completed","durationMs":1}]`,
		},
		{
			name: "missing result",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","status":"completed","durationMs":1}]`,
		},
		{
			name: "array result",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":[],"status":"completed","durationMs":1}]`,
		},
		{
			name: "missing status",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","durationMs":1}]`,
		},
		{
			name: "unknown status",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"paused","durationMs":1}]`,
		},
		{
			name: "numeric status",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":1,"durationMs":1}]`,
		},
		{
			name: "missing duration",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed"}]`,
		},
		{
			name: "null duration",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":null}]`,
		},
		{
			name: "string duration",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":"1"}]`,
		},
		{
			name: "real duration",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1.5}]`,
		},
		{
			name: "negative duration",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":-1}]`,
		},
		{
			name: "duration out of range",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":9223372036855}]`,
		},
		{
			name: "wrong isError type",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1,"isError":"yes"}]`,
		},
		{
			name: "numeric isError type",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1,"isError":1}]`,
		},
		{
			name: "wrong truncated type",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1,"truncated":1}]`,
		},
		{
			name: "duplicate ids in message",
			raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1},` +
				`{"id":"call_1","name":"t2","arguments":"{}","result":"","status":"completed","durationMs":1}]`,
		},
		{
			name: "call on non-assistant message",
			role: "user",
			raw:  badCall(`"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1`),
		},
		{
			name: "running call on completed message",
			raw:  badCall(`"id":"call_1","name":"t","arguments":"{}","result":"","status":"running","durationMs":1`),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := openV5DB(t)
			base := testBaseTime
			execSQL(t, db,
				`INSERT INTO conversations (id, title, created_at, updated_at) VALUES (?, 'Legacy', ?, ?)`,
				string(convID(1)), base.UnixMilli(), base.UnixMilli(),
			)
			role := tc.role
			if role == "" {
				role = "assistant"
			}
			status := tc.status
			if status == "" {
				status = "completed"
			}
			v5MessageInsert(t, db, string(msgID(1)), "0", "assistant", "completed", validJSON)
			v5MessageInsert(t, db, string(msgID(2)), "1", role, status, tc.raw)

			err := db.Migrate(ctx)
			require.Error(t, err)
			require.Equal(t, int64(5), appliedVersion(t, db))
			require.True(t, hasColumn(t, db, "messages", "tool_calls_json"))
			require.False(t, hasColumn(t, db, "messages", "activity_version"))
			require.Equal(t, 0, tableCount(t, db, "message_tool_calls"))
			require.Equal(t, 0, tableCount(t, db, "message_activity_rounds"))
			require.Equal(t, 0, tableCount(t, db, "message_activity_entries"))
			require.Equal(t, 2, rowCount(t, db, "messages"))
			var gotValid, gotBad string
			require.NoError(t, db.sql.QueryRowContext(ctx,
				`SELECT tool_calls_json FROM messages WHERE id = ?`, string(msgID(1))).Scan(&gotValid))
			require.Equal(t, validJSON, gotValid)
			require.NoError(t, db.sql.QueryRowContext(ctx,
				`SELECT tool_calls_json FROM messages WHERE id = ?`, string(msgID(2))).Scan(&gotBad))
			require.Equal(t, tc.raw, gotBad)
		})
	}
}

func TestMigrateFromV5MalformedRollbackCanBeRetried(t *testing.T) {
	t.Parallel()
	validJSON := `[{"id":"ok","name":"ok_tool","arguments":"{}","result":"","status":"completed","durationMs":1}]`
	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "unknown field",
			raw:  `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1,"unknown":true}]`,
		},
		{
			name: "duplicate key",
			raw:  `[{"id":"call_1","id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1}]`,
		},
		{
			name: "json5",
			raw:  `[{id:"call_1",name:"t",arguments:"{}",result:"",status:"completed",durationMs:1}]`,
		},
		{
			name: "string element containing object",
			raw:  `["{\"id\":\"call_1\",\"name\":\"t\",\"arguments\":\"{}\",\"result\":\"\",\"status\":\"completed\",\"durationMs\":1}"]`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := openV5DB(t)
			base := testBaseTime
			execSQL(t, db,
				`INSERT INTO conversations (id, title, created_at, updated_at) VALUES (?, 'Legacy', ?, ?)`,
				string(convID(1)), base.UnixMilli(), base.UnixMilli(),
			)
			v5MessageInsert(t, db, string(msgID(1)), "0", "assistant", "completed", validJSON)
			v5MessageInsert(t, db, string(msgID(2)), "1", "assistant", "completed", tc.raw)

			require.Error(t, db.Migrate(ctx))
			require.Equal(t, int64(5), appliedVersion(t, db))
			require.True(t, hasColumn(t, db, "messages", "tool_calls_json"))
			require.False(t, hasColumn(t, db, "messages", "activity_version"))
			require.Equal(t, 0, tableCount(t, db, "message_tool_calls"))
			require.Equal(t, 0, tableCount(t, db, "message_activity_rounds"))
			require.Equal(t, 0, tableCount(t, db, "message_activity_entries"))
			require.Equal(t, 2, rowCount(t, db, "messages"))

			execSQL(t, db, `UPDATE messages SET tool_calls_json = NULL WHERE id = ?`, string(msgID(2)))
			require.NoError(t, db.Migrate(ctx))
			require.Equal(t, int64(6), appliedVersion(t, db))
			require.Equal(t, 1, rowCount(t, db, "message_tool_calls"))
			require.Len(t, storedToolCallRows(t, db, msgID(1)), 1)
			require.Empty(t, storedToolCallRows(t, db, msgID(2)))
		})
	}
}

func TestMessagesV6ActivitySchemaConstraints(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	baseSetup := []string{
		`INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('conv_1', 'Chat', 1, 1)`,
		`INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, reasoning, activity_version)
		 VALUES ('msg_a', 'conv_1', 0, 'assistant', 'hello', 'completed', 1, 1, 'think', 1)`,
		`INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, activity_version)
		 VALUES ('msg_b', 'conv_1', 1, 'assistant', 'other', 'completed', 1, 1, 1)`,
	}
	validToolCall := `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated)
	                   VALUES ('msg_a', 0, 'call_1', 'tool', '{}', 'ok', 'completed', 0, 10, 0)`
	validRound := `INSERT INTO message_activity_rounds (message_id, round_number, boundary, started_at_ns, ended_at_ns, duration_ns)
	               VALUES ('msg_a', 1, 'completed', 100, 200, 100)`
	validActionSetup := []string{
		validToolCall,
		validRound,
		`INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, tool_call_id)
		 VALUES ('msg_a', 0, 'call_1', 'action', 'tool_boundary', 1, 'call_1')`,
	}

	tests := []struct {
		name    string
		setup   []string
		stmt    string
		args    []any
		wantErr bool
	}{
		{
			name: "activity version accepts NULL",
			stmt: `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, activity_version)
			       VALUES ('msg_c', 'conv_1', 2, 'assistant', 'x', 'completed', 1, 1, NULL)`,
		},
		{
			name: "activity version accepts positive",
			stmt: `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, activity_version)
			       VALUES ('msg_c', 'conv_1', 2, 'assistant', 'x', 'completed', 1, 1, 2)`,
		},
		{
			name: "activity version zero rejected by CHECK",
			stmt: `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, activity_version)
			          VALUES ('msg_c', 'conv_1', 2, 'assistant', 'x', 'completed', 1, 1, 0)`,
			wantErr: true,
		},
		{
			name: "negative activity version rejected by CHECK",
			stmt: `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, activity_version)
			          VALUES ('msg_c', 'conv_1', 2, 'assistant', 'x', 'completed', 1, 1, -1)`,
			wantErr: true,
		},
		{
			name: "activity version rejects blob by STRICT",
			stmt: `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, activity_version)
			          VALUES ('msg_c', 'conv_1', 2, 'assistant', 'x', 'completed', 1, 1, x'00')`,
			wantErr: true,
		},
		{
			name:  "valid tool call",
			stmt:  validToolCall,
			setup: nil,
		},
		{
			name:    "tool call on another message and position",
			setup:   []string{validToolCall},
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_b', 0, 'call_1', 'tool', '{}', 'ok', 'completed', 0, 10, 0)`,
			wantErr: false,
		},
		{
			name:    "duplicate tool call position in message",
			setup:   []string{validToolCall},
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_a', 0, 'call_2', 'tool', '{}', 'ok', 'completed', 0, 10, 0)`,
			wantErr: true,
		},
		{
			name:    "duplicate tool call id in message",
			setup:   []string{validToolCall},
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_a', 1, 'call_1', 'tool', '{}', 'ok', 'completed', 0, 10, 0)`,
			wantErr: true,
		},
		{
			name:    "negative tool call position",
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_a', -1, 'call_1', 'tool', '{}', 'ok', 'completed', 0, 10, 0)`,
			wantErr: true,
		},
		{
			name:    "empty tool call id",
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_a', 0, '', 'tool', '{}', 'ok', 'completed', 0, 10, 0)`,
			wantErr: true,
		},
		{
			name:    "empty tool call name",
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_a', 0, 'call_1', '', '{}', 'ok', 'completed', 0, 10, 0)`,
			wantErr: true,
		},
		{
			name:    "unknown tool call status",
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_a', 0, 'call_1', 'tool', '{}', 'ok', 'paused', 0, 10, 0)`,
			wantErr: true,
		},
		{
			name:    "invalid tool call is_error",
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_a', 0, 'call_1', 'tool', '{}', 'ok', 'completed', 2, 10, 0)`,
			wantErr: true,
		},
		{
			name:    "invalid tool call truncated",
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_a', 0, 'call_1', 'tool', '{}', 'ok', 'completed', 0, 10, 2)`,
			wantErr: true,
		},
		{
			name:    "negative tool call duration",
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_a', 0, 'call_1', 'tool', '{}', 'ok', 'completed', 0, -1, 0)`,
			wantErr: true,
		},
		{
			name:    "tool call duration out of range",
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_a', 0, 'call_1', 'tool', '{}', 'ok', 'completed', 0, 9223372036855, 0)`,
			wantErr: true,
		},
		{
			name:    "tool call rejects blob arguments by STRICT",
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_a', 0, 'call_1', 'tool', x'00', 'ok', 'completed', 0, 10, 0)`,
			wantErr: true,
		},
		{
			name:    "tool call missing message fails FK",
			stmt:    `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_missing', 0, 'call_1', 'tool', '{}', 'ok', 'completed', 0, 10, 0)`,
			wantErr: true,
		},
		{
			name: "valid round with timings",
			stmt: validRound,
		},
		{
			name: "round with null timings",
			stmt: `INSERT INTO message_activity_rounds (message_id, round_number, boundary) VALUES ('msg_a', 2, 'unknown')`,
		},
		{
			name:    "round number zero rejected",
			stmt:    `INSERT INTO message_activity_rounds (message_id, round_number, boundary) VALUES ('msg_a', 0, 'completed')`,
			wantErr: true,
		},
		{
			name:    "negative round number rejected",
			stmt:    `INSERT INTO message_activity_rounds (message_id, round_number, boundary) VALUES ('msg_a', -1, 'completed')`,
			wantErr: true,
		},
		{
			name:    "invalid round boundary rejected",
			stmt:    `INSERT INTO message_activity_rounds (message_id, round_number, boundary) VALUES ('msg_a', 1, 'weird')`,
			wantErr: true,
		},
		{
			name:    "duplicate round rejected",
			setup:   []string{validRound},
			stmt:    `INSERT INTO message_activity_rounds (message_id, round_number, boundary) VALUES ('msg_a', 1, 'completed')`,
			wantErr: true,
		},
		{
			name:    "negative round duration rejected",
			stmt:    `INSERT INTO message_activity_rounds (message_id, round_number, boundary, duration_ns) VALUES ('msg_a', 1, 'completed', -1)`,
			wantErr: true,
		},
		{
			name:    "round end before start rejected",
			stmt:    `INSERT INTO message_activity_rounds (message_id, round_number, boundary, started_at_ns, ended_at_ns) VALUES ('msg_a', 1, 'completed', 200, 100)`,
			wantErr: true,
		},
		{
			name:    "round missing message fails FK",
			stmt:    `INSERT INTO message_activity_rounds (message_id, round_number, boundary) VALUES ('msg_missing', 1, 'completed')`,
			wantErr: true,
		},
		{
			name:  "valid reasoning entry",
			setup: []string{validRound},
			stmt: `INSERT INTO message_activity_entries (
			           message_id, position, entry_id, kind, placement, round_number,
			           range_source, range_start, range_end, started_at_ns, ended_at_ns, duration_ns
			       ) VALUES ('msg_a', 0, 'seg_1', 'reasoning', 'round', 1, 'reasoning', 0, 5, 100, 200, 100)`,
		},
		{
			name:  "valid commentary entry",
			setup: []string{validRound},
			stmt: `INSERT INTO message_activity_entries (
			           message_id, position, entry_id, kind, placement, round_number, range_source, range_start, range_end
			       ) VALUES ('msg_a', 0, 'seg_1', 'commentary', 'round', 1, 'text', 0, 5)`,
		},
		{
			name:  "valid final entry with metadata",
			setup: []string{validRound},
			stmt: `INSERT INTO message_activity_entries (
			           message_id, position, entry_id, kind, placement, round_number,
			           range_source, range_start, range_end,
			           metadata_kind, metadata_label, metadata_icon, metadata_group
			       ) VALUES ('msg_a', 0, 'seg_1', 'final', 'round', 1, 'text', 0, 5, 'k', 'l', 'i', 'g')`,
		},
		{
			name:  "valid action entry",
			setup: []string{validToolCall, validRound},
			stmt: `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, tool_call_id)
			       VALUES ('msg_a', 0, 'call_1', 'action', 'tool_boundary', 1, 'call_1')`,
		},
		{
			name:  "valid generic entry without round or range",
			setup: nil,
			stmt: `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement)
			       VALUES ('msg_a', 0, 'generic_1', 'generic', 'unknown')`,
		},
		{
			name:    "entry on another message can reuse position and id",
			setup:   []string{`INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement) VALUES ('msg_a', 0, 'generic_1', 'generic', 'unknown')`},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement) VALUES ('msg_b', 0, 'generic_1', 'generic', 'unknown')`,
			wantErr: false,
		},
		{
			name:    "duplicate entry position in message",
			setup:   []string{`INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement) VALUES ('msg_a', 0, 'generic_1', 'generic', 'unknown')`},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement) VALUES ('msg_a', 0, 'generic_2', 'generic', 'unknown')`,
			wantErr: true,
		},
		{
			name:    "duplicate entry id in message",
			setup:   []string{`INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement) VALUES ('msg_a', 0, 'generic_1', 'generic', 'unknown')`},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement) VALUES ('msg_a', 1, 'generic_1', 'generic', 'unknown')`,
			wantErr: true,
		},
		{
			name:    "negative entry position",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement) VALUES ('msg_a', -1, 'generic_1', 'generic', 'unknown')`,
			wantErr: true,
		},
		{
			name:    "empty entry id",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement) VALUES ('msg_a', 0, '', 'generic', 'unknown')`,
			wantErr: true,
		},
		{
			name:    "invalid entry kind",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement) VALUES ('msg_a', 0, 'x', 'hologram', 'unknown')`,
			wantErr: true,
		},
		{
			name:    "invalid entry placement",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement) VALUES ('msg_a', 0, 'x', 'generic', 'elsewhere')`,
			wantErr: true,
		},
		{
			name:    "partial range rejected",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, range_source, range_start) VALUES ('msg_a', 0, 'x', 'generic', 'unknown', 'text', 0)`,
			wantErr: true,
		},
		{
			name:    "empty range rejected",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, range_source, range_start, range_end) VALUES ('msg_a', 0, 'x', 'generic', 'unknown', 'text', 5, 5)`,
			wantErr: true,
		},
		{
			name:    "negative range start rejected",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, range_source, range_start, range_end) VALUES ('msg_a', 0, 'x', 'generic', 'unknown', 'text', -1, 5)`,
			wantErr: true,
		},
		{
			name:    "invalid range source rejected",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, range_source, range_start, range_end) VALUES ('msg_a', 0, 'x', 'generic', 'unknown', 'other', 0, 5)`,
			wantErr: true,
		},
		{
			name:    "reasoning with text source rejected",
			setup:   []string{validRound},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, range_source, range_start, range_end) VALUES ('msg_a', 0, 'x', 'reasoning', 'round', 1, 'text', 0, 5)`,
			wantErr: true,
		},
		{
			name:    "final with wrong placement rejected",
			setup:   []string{validRound},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, range_source, range_start, range_end) VALUES ('msg_a', 0, 'x', 'final', 'tool_boundary', 1, 'text', 0, 5)`,
			wantErr: true,
		},
		{
			name:    "final missing range rejected",
			setup:   []string{validRound},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number) VALUES ('msg_a', 0, 'x', 'final', 'round', 1)`,
			wantErr: true,
		},
		{
			name:    "entry referencing unknown round fails composite FK",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, range_source, range_start, range_end) VALUES ('msg_a', 0, 'x', 'final', 'round', 99, 'text', 0, 5)`,
			wantErr: true,
		},
		{
			name:    "entry referencing round from another message fails composite FK",
			setup:   []string{`INSERT INTO message_activity_rounds (message_id, round_number, boundary) VALUES ('msg_b', 1, 'completed')`},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, range_source, range_start, range_end) VALUES ('msg_a', 0, 'x', 'final', 'round', 1, 'text', 0, 5)`,
			wantErr: true,
		},
		{
			name:    "action with range rejected",
			setup:   append(append([]string{}, validActionSetup[:1]...), validRound),
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, range_source, range_start, range_end, tool_call_id) VALUES ('msg_a', 1, 'call_1', 'action', 'tool_boundary', 1, 'text', 0, 5, 'call_1')`,
			wantErr: true,
		},
		{
			name:    "action with wrong placement rejected",
			setup:   validActionSetup[:1],
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, tool_call_id) VALUES ('msg_a', 0, 'call_1', 'action', 'round', 'call_1')`,
			wantErr: true,
		},
		{
			name:    "non-generic entry without round rejected",
			setup:   []string{validRound},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, range_source, range_start, range_end) VALUES ('msg_a', 0, 'seg_1', 'final', 'round', 'text', 0, 5)`,
			wantErr: true,
		},
		{
			name:    "action without round rejected",
			setup:   validActionSetup[:1],
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, tool_call_id) VALUES ('msg_a', 0, 'call_1', 'action', 'tool_boundary', 'call_1')`,
			wantErr: true,
		},
		{
			name:    "action missing tool_call_id rejected",
			setup:   []string{validToolCall, validRound},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number) VALUES ('msg_a', 0, 'call_1', 'action', 'tool_boundary', 1)`,
			wantErr: true,
		},
		{
			name:    "action tool_call_id mismatch rejected",
			setup:   []string{validToolCall, validRound},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, tool_call_id) VALUES ('msg_a', 0, 'call_1', 'action', 'tool_boundary', 1, 'other')`,
			wantErr: true,
		},
		{
			name:    "action referencing missing tool call fails composite FK",
			setup:   []string{validRound},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, tool_call_id) VALUES ('msg_a', 0, 'call_missing', 'action', 'tool_boundary', 1, 'call_missing')`,
			wantErr: true,
		},
		{
			name:    "action referencing tool call from another message fails composite FK",
			setup:   []string{validRound, `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated) VALUES ('msg_b', 0, 'call_b', 'tool', '{}', 'ok', 'completed', 0, 10, 0)`},
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, tool_call_id) VALUES ('msg_a', 0, 'call_b', 'action', 'tool_boundary', 1, 'call_b')`,
			wantErr: true,
		},
		{
			name:    "non-action entry with tool_call_id rejected",
			setup:   validActionSetup[:1],
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, tool_call_id) VALUES ('msg_a', 0, 'seg_1', 'generic', 'unknown', 'call_1')`,
			wantErr: true,
		},
		{
			name:    "negative entry duration rejected",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, duration_ns) VALUES ('msg_a', 0, 'generic_1', 'generic', 'unknown', -1)`,
			wantErr: true,
		},
		{
			name:    "entry end before start rejected",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, started_at_ns, ended_at_ns) VALUES ('msg_a', 0, 'generic_1', 'generic', 'unknown', 200, 100)`,
			wantErr: true,
		},
		{
			name:    "partial metadata rejected",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, metadata_kind, metadata_label) VALUES ('msg_a', 0, 'generic_1', 'generic', 'unknown', 'k', 'l')`,
			wantErr: true,
		},
		{
			name:    "entry rejects blob id by STRICT",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement) VALUES ('msg_a', 0, x'00', 'generic', 'unknown')`,
			wantErr: true,
		},
		{
			name:    "entry missing message fails FK",
			stmt:    `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement) VALUES ('msg_missing', 0, 'generic_1', 'generic', 'unknown')`,
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := newTestDB(t)
			for _, q := range baseSetup {
				execSQL(t, db, q)
			}
			for _, q := range tc.setup {
				execSQL(t, db, q)
			}
			_, err := db.sql.ExecContext(ctx, tc.stmt, tc.args...)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestMessagesV6CascadesAndLegacyToolsWithoutRounds(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	execSQL(t, db, `INSERT INTO conversations (id, title, created_at, updated_at) VALUES ('conv_1', 'Chat', 1, 1)`)
	execSQL(t, db, `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at)
	                VALUES ('msg_legacy', 'conv_1', 0, 'assistant', 'hello', 'completed', 1, 1)`)
	execSQL(t, db, `INSERT INTO message_tool_calls (message_id, position, id, name, arguments, result, status, is_error, duration_ms, truncated)
	                VALUES ('msg_legacy', 0, 'call_1', 'tool', '{}', 'ok', 'completed', 0, 10, 0)`)
	require.Equal(t, 1, rowCount(t, db, "message_tool_calls"))
	require.Equal(t, 0, rowCount(t, db, "message_activity_rounds"))

	execSQL(t, db, `INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at, activity_version)
	                VALUES ('msg_activity', 'conv_1', 1, 'assistant', 'hello', 'completed', 1, 1, 1)`)
	execSQL(t, db, `INSERT INTO message_activity_rounds (message_id, round_number, boundary) VALUES ('msg_activity', 1, 'completed')`)
	execSQL(t, db, `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement)
	                VALUES ('msg_activity', 0, 'generic_1', 'generic', 'unknown')`)
	execSQL(t, db, `INSERT INTO message_activity_entries (message_id, position, entry_id, kind, placement, round_number, range_source, range_start, range_end)
	                VALUES ('msg_activity', 1, 'seg_1', 'final', 'round', 1, 'text', 0, 5)`)

	execSQL(t, db, `DELETE FROM message_activity_rounds WHERE message_id = 'msg_activity' AND round_number = 1`)
	require.Equal(t, 1, rowCount(t, db, "message_activity_entries"))
	require.Equal(t, 1, rowCount(t, db, "message_tool_calls"))

	execSQL(t, db, `DELETE FROM message_activity_entries WHERE message_id = 'msg_activity'`)
	execSQL(t, db, `DELETE FROM messages WHERE id = 'msg_legacy'`)
	require.Equal(t, 0, rowCount(t, db, "message_tool_calls"))
	require.Equal(t, 0, rowCount(t, db, "message_activity_rounds"))
	require.Equal(t, 0, rowCount(t, db, "message_activity_entries"))
}

func TestMigrateV6DownRestoresToolCallsAndUpAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lily.db")
	db, err := Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(6), appliedVersion(t, db))
	repo := NewConversationRepository(db)

	activityConv := activityConversation(t, convID(1))
	require.NoError(t, repo.Save(ctx, activityConv))

	base := testBaseTime
	oversized := strings.Repeat("я", 12_000)
	oddCalls := []convdomain.ToolCallRecord{
		{
			ID:        "call_odd",
			Name:      "odd \"name\"\nline",
			Arguments: `{"bad":"` + oversized,
			Result:    "line1\n\"quoted\" \\ backslash",
			Status:    convdomain.ToolCallFailed,
			IsError:   true,
			Duration:  125 * time.Millisecond,
			Truncated: true,
		},
		{
			ID:        "call_zero",
			Name:      "zero",
			Arguments: "{}",
			Result:    "",
			Status:    convdomain.ToolCallCancelled,
			Duration:  0,
		},
	}
	assistant := mustMessageWithArtifacts(t, msgID(32), convdomain.RoleAssistant, "reply",
		convdomain.MessageCompleted, base.Add(time.Second), base.Add(time.Second),
		convdomain.RestoredArtifacts{Reasoning: "why", ToolCalls: oddCalls})
	oddConv := mustConversation(t, convID(2), "Odd", base, base.Add(time.Second),
		mustMessage(t, msgID(31), convdomain.RoleUser, "hi", convdomain.MessageCompleted, base, base),
		assistant)
	require.NoError(t, repo.Save(ctx, oddConv))
	activityOnly := mustConversation(t, convID(3), "Activity only", base, base.Add(time.Second),
		mustMessage(t, msgID(41), convdomain.RoleUser, "hi", convdomain.MessageCompleted, base, base),
		mustMessageWithArtifacts(t, msgID(42), convdomain.RoleAssistant, "hello",
			convdomain.MessageCompleted, base.Add(time.Second), base.Add(time.Second),
			convdomain.RestoredArtifacts{Activity: completedActivity("answer")}))
	require.NoError(t, repo.Save(ctx, activityOnly))

	provider := newMigrationProvider(t, db)
	_, err = provider.DownTo(ctx, 5)
	require.NoError(t, err)
	require.Equal(t, int64(5), appliedVersion(t, db))
	require.True(t, hasColumn(t, db, "messages", "tool_calls_json"))
	require.False(t, hasColumn(t, db, "messages", "activity_version"))
	for _, table := range []string{"message_tool_calls", "message_activity_rounds", "message_activity_entries"} {
		require.Equal(t, 0, tableCount(t, db, table), "table %s", table)
	}
	require.Equal(t, 6, rowCount(t, db, "messages"))

	var activityJSON string
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT tool_calls_json FROM messages WHERE id = ?`, string(msgID(2))).Scan(&activityJSON))
	var decoded []struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Arguments  string `json:"arguments"`
		Result     string `json:"result"`
		Status     string `json:"status"`
		IsError    bool   `json:"isError"`
		DurationMs int64  `json:"durationMs"`
		Truncated  bool   `json:"truncated"`
	}
	require.NoError(t, json.Unmarshal([]byte(activityJSON), &decoded))
	require.Len(t, decoded, 1)
	require.Equal(t, "call_1", decoded[0].ID)
	require.Equal(t, "lookup", decoded[0].Name)
	require.Equal(t, `{"q":"ключ"}`, decoded[0].Arguments)
	require.Equal(t, "результат", decoded[0].Result)
	require.Equal(t, "completed", decoded[0].Status)
	require.False(t, decoded[0].IsError)
	require.Equal(t, int64(5), decoded[0].DurationMs)
	require.False(t, decoded[0].Truncated)
	require.Contains(t, activityJSON, `"isError":false`)
	require.Contains(t, activityJSON, `"truncated":false`)

	var oddJSON string
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT tool_calls_json FROM messages WHERE id = ?`, string(msgID(32))).Scan(&oddJSON))
	require.NoError(t, json.Unmarshal([]byte(oddJSON), &decoded))
	require.Len(t, decoded, 2)
	require.Equal(t, "call_odd", decoded[0].ID)
	require.Equal(t, "odd \"name\"\nline", decoded[0].Name)
	require.Equal(t, `{"bad":"`+oversized, decoded[0].Arguments)
	require.Equal(t, "line1\n\"quoted\" \\ backslash", decoded[0].Result)
	require.Equal(t, "failed", decoded[0].Status)
	require.True(t, decoded[0].IsError)
	require.Equal(t, int64(125), decoded[0].DurationMs)
	require.True(t, decoded[0].Truncated)
	require.Equal(t, "call_zero", decoded[1].ID)
	require.False(t, decoded[1].IsError)
	require.Equal(t, int64(0), decoded[1].DurationMs)
	require.False(t, decoded[1].Truncated)

	var nullCalls *string
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT tool_calls_json FROM messages WHERE id = ?`, string(msgID(42))).Scan(&nullCalls))
	require.Nil(t, nullCalls)

	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(6), appliedVersion(t, db))
	require.False(t, hasColumn(t, db, "messages", "tool_calls_json"))
	require.True(t, hasColumn(t, db, "messages", "activity_version"))
	require.Equal(t, 0, rowCount(t, db, "message_activity_rounds"))
	require.Equal(t, 0, rowCount(t, db, "message_activity_entries"))
	require.Equal(t, 0, queryCount(t, db, `SELECT COUNT(*) FROM messages WHERE activity_version IS NOT NULL`))
	require.Equal(t, 3, rowCount(t, db, "message_tool_calls"))

	var upActivityVersion *int64
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT activity_version FROM messages WHERE id = ?`, string(msgID(2))).Scan(&upActivityVersion))
	require.Nil(t, upActivityVersion)

	gotActivityConv, err := repo.Get(ctx, convID(1))
	require.NoError(t, err)
	gotReply, ok := gotActivityConv.Message(msgID(2))
	require.True(t, ok)
	require.Equal(t, "Привет, мирОтвет!", gotReply.Text())
	require.Equal(t, "Думаю", gotReply.Reasoning())
	require.Nil(t, gotReply.Activity())
	require.Len(t, gotReply.ToolCalls(), 1)
	require.Equal(t, "call_1", gotReply.ToolCalls()[0].ID)
	require.Equal(t, `{"q":"ключ"}`, gotReply.ToolCalls()[0].Arguments)
	require.Equal(t, "результат", gotReply.ToolCalls()[0].Result)
	require.Equal(t, 5*time.Millisecond, gotReply.ToolCalls()[0].Duration)

	gotOddConv, err := repo.Get(ctx, convID(2))
	require.NoError(t, err)
	gotOdd, ok := gotOddConv.Message(msgID(32))
	require.True(t, ok)
	require.Equal(t, oddCalls, gotOdd.ToolCalls())
	require.Nil(t, gotOdd.Activity())

	_, err = provider.DownTo(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, int64(0), appliedVersion(t, db))
	for _, table := range []string{"messages", "message_tool_calls", "message_activity_rounds", "message_activity_entries"} {
		require.Equal(t, 0, tableCount(t, db, table), "table %s", table)
	}

	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(6), appliedVersion(t, db))
	require.True(t, hasColumn(t, db, "messages", "activity_version"))
	require.Equal(t, 1, tableCount(t, db, "message_tool_calls"))
	require.Equal(t, 1, tableCount(t, db, "message_activity_rounds"))
	require.Equal(t, 1, tableCount(t, db, "message_activity_entries"))
}

func TestMigrateV6DownNullsWhenNoToolCalls(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	conv := activityOnlyConversation(t, completedActivity("answer"))
	require.NoError(t, repo.Save(ctx, conv))
	require.Equal(t, 1, queryCount(t, db,
		`SELECT COUNT(*) FROM messages WHERE id = ?`, string(msgID(2))))
	_, err := newMigrationProvider(t, db).DownTo(ctx, 5)
	require.NoError(t, err)
	require.Equal(t, int64(5), appliedVersion(t, db))
	var toolCallsJSON *string
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT tool_calls_json FROM messages WHERE id = ?`, string(msgID(2))).Scan(&toolCallsJSON))
	require.Nil(t, toolCallsJSON)
	require.Equal(t, 0, queryCount(t, db,
		`SELECT COUNT(*) FROM messages WHERE tool_calls_json IS NOT NULL`))
}
