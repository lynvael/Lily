package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

func mustMessageWithArtifacts(
	t *testing.T,
	id convdomain.MessageID,
	role convdomain.Role,
	content string,
	status convdomain.MessageStatus,
	createdAt, updatedAt time.Time,
	artifacts convdomain.RestoredArtifacts,
) convdomain.Message {
	t.Helper()
	m, err := convdomain.RestoreMessage(id, role, content, status, createdAt, updatedAt, artifacts, nil)
	require.NoError(t, err)
	return m
}

func artifactsConversation(
	t *testing.T,
	id convdomain.ConversationID,
	assistantArtifacts convdomain.RestoredArtifacts,
) *convdomain.Conversation {
	t.Helper()
	base := testBaseTime
	user := mustMessage(t, msgID(1), convdomain.RoleUser, "hi",
		convdomain.MessageCompleted, base, base)
	assistant := mustMessageWithArtifacts(t, msgID(2), convdomain.RoleAssistant, "reply",
		convdomain.MessageCompleted, base.Add(time.Second), base.Add(time.Second), assistantArtifacts)
	return mustConversation(t, id, "Chat", base, base.Add(time.Second), user, assistant)
}

func fixtureToolCalls() []convdomain.ToolCallRecord {
	return []convdomain.ToolCallRecord{
		{
			ID:        "call_1",
			Name:      "create_conversation",
			Arguments: `{"title":"X"}`,
			Result:    `{"id":"conv_1"}`,
			Status:    convdomain.ToolCallCompleted,
			Duration:  12 * time.Millisecond,
		},
		{
			ID:        "call_2",
			Name:      "search_messages",
			Arguments: `{"query":"lily"}`,
			Result:    `{"error":"boom"}`,
			Status:    convdomain.ToolCallFailed,
			IsError:   true,
			Duration:  250 * time.Millisecond,
		},
		{
			ID:        "call_3",
			Name:      "slow_tool",
			Arguments: `{}`,
			Status:    convdomain.ToolCallCancelled,
			Duration:  3 * time.Second,
			Truncated: true,
		},
	}
}

func TestConversationRepositoryMessageArtifactsRoundTrip(t *testing.T) {
	t.Parallel()
	base := testBaseTime
	tests := []struct {
		name     string
		messages []convdomain.Message
	}{
		{
			name: "empty artifacts",
			messages: []convdomain.Message{
				mustMessage(t, msgID(1), convdomain.RoleAssistant, "hello",
					convdomain.MessageCompleted, base, base),
			},
		},
		{
			name: "reasoning only",
			messages: []convdomain.Message{
				mustMessageWithArtifacts(t, msgID(1), convdomain.RoleAssistant, "hello",
					convdomain.MessageCompleted, base, base,
					convdomain.RestoredArtifacts{Reasoning: "step by step\nwith newline"}),
			},
		},
		{
			name: "tool calls with terminal statuses",
			messages: []convdomain.Message{
				mustMessageWithArtifacts(t, msgID(1), convdomain.RoleAssistant, "hello",
					convdomain.MessageCompleted, base, base,
					convdomain.RestoredArtifacts{ToolCalls: fixtureToolCalls()}),
			},
		},
		{
			name: "combined reasoning and tool calls",
			messages: []convdomain.Message{
				mustMessageWithArtifacts(t, msgID(1), convdomain.RoleAssistant, "hello",
					convdomain.MessageCompleted, base, base,
					convdomain.RestoredArtifacts{
						Reasoning: "I should call a tool.",
						ToolCalls: fixtureToolCalls(),
					}),
			},
		},
		{
			name: "running tool call on streaming assistant",
			messages: []convdomain.Message{
				mustMessageWithArtifacts(t, msgID(1), convdomain.RoleAssistant, "hel",
					convdomain.MessageStreaming, base, base,
					convdomain.RestoredArtifacts{
						Reasoning: "thinking",
						ToolCalls: []convdomain.ToolCallRecord{{
							ID: "call_1", Name: "tool", Arguments: `{"k":"v"}`,
							Status: convdomain.ToolCallRunning,
						}},
					}),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			repo := NewConversationRepository(db)
			conv := mustConversation(t, convID(1), "Chat", base, base, tc.messages...)

			require.NoError(t, repo.Save(ctx, conv))
			got, err := repo.Get(ctx, conv.ID())
			require.NoError(t, err)
			assertConversationStored(t, conv, got)

			// Idempotent resave keeps the same stored artifacts.
			require.NoError(t, repo.Save(ctx, conv))
			gotAgain, err := repo.Get(ctx, conv.ID())
			require.NoError(t, err)
			assertConversationStored(t, conv, gotAgain)
		})
	}
}

func TestConversationRepositoryMessageArtifactsEncoding(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)

	artifacts := convdomain.RestoredArtifacts{
		Reasoning: "reasoning text",
		ToolCalls: []convdomain.ToolCallRecord{{
			ID:        "call_1",
			Name:      "create_conversation",
			Arguments: `{"title":"X"}`,
			Result:    `{"ok":true}`,
			Status:    convdomain.ToolCallCompleted,
			Duration:  12*time.Millisecond + 999*time.Microsecond,
		}},
	}
	require.NoError(t, repo.Save(ctx, artifactsConversation(t, convID(1), artifacts)))

	var reasoning, toolCallsJSON sql.NullString
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT reasoning, tool_calls_json FROM messages WHERE id = ?`, string(msgID(2))).
		Scan(&reasoning, &toolCallsJSON))
	require.True(t, reasoning.Valid)
	require.Equal(t, "reasoning text", reasoning.String)
	require.True(t, toolCallsJSON.Valid)
	// Compact JSON, duration truncated to whole milliseconds.
	require.Equal(t,
		`[{"id":"call_1","name":"create_conversation","arguments":"{\"title\":\"X\"}","result":"{\"ok\":true}","status":"completed","isError":false,"durationMs":12,"truncated":false}]`,
		toolCallsJSON.String,
	)

	// Empty artifacts are stored as NULL, not as empty strings or "[]".
	require.NoError(t, repo.Save(ctx, artifactsConversation(t, convID(2), convdomain.RestoredArtifacts{})))
	var emptyReasoning, emptyToolCalls sql.NullString
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT reasoning, tool_calls_json FROM messages WHERE conversation_id = ? AND position = 1`, string(convID(2))).
		Scan(&emptyReasoning, &emptyToolCalls))
	require.False(t, emptyReasoning.Valid)
	require.False(t, emptyToolCalls.Valid)
}

func TestConversationRepositoryMessageArtifactsCorruptData(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		raw  string
	}{
		{name: "empty string", raw: ``},
		{name: "whitespace only", raw: `   `},
		{name: "invalid json", raw: `{`},
		{name: "json null", raw: `null`},
		{name: "json object", raw: `{"id":"call_1"}`},
		{name: "json string", raw: `"call_1"`},
		{name: "json number", raw: `1`},
		{name: "null element", raw: `[null]`},
		{name: "scalar element", raw: `[1]`},
		{name: "array element", raw: `[[]]`},
		{name: "unknown status", raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"paused","durationMs":1}]`},
		{name: "negative duration", raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":-1}]`},
		{name: "duration out of range", raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":288230376151711744}]`},
		{name: "duration overflows int64 nanoseconds", raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":9223372036855}]`},
		{name: "running call on completed message", raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"running","durationMs":1}]`},
		{name: "missing id", raw: `[{"name":"t","arguments":"{}","result":"","status":"completed","durationMs":1}]`},
		{name: "empty id", raw: `[{"id":"","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1}]`},
		{name: "duplicate ids", raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1},{"id":"call_1","name":"t2","arguments":"{}","result":"","status":"completed","durationMs":1}]`},
		{name: "missing name", raw: `[{"id":"call_1","arguments":"{}","result":"","status":"completed","durationMs":1}]`},
		{name: "empty name", raw: `[{"id":"call_1","name":"","arguments":"{}","result":"","status":"completed","durationMs":1}]`},
		{name: "missing arguments", raw: `[{"id":"call_1","name":"t","result":"","status":"completed","durationMs":1}]`},
		{name: "missing result", raw: `[{"id":"call_1","name":"t","arguments":"{}","status":"completed","durationMs":1}]`},
		{name: "missing status", raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","durationMs":1}]`},
		{name: "missing duration", raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed"}]`},
		{name: "null duration", raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":null}]`},
		{name: "wrong name type", raw: `[{"id":"call_1","name":7,"arguments":"{}","result":"","status":"completed","durationMs":1}]`},
		{name: "wrong duration type", raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":"1"}]`},
		{name: "wrong isError type", raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1,"isError":"yes"}]`},
		{name: "wrong truncated type", raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1,"truncated":1}]`},
		{name: "second element corrupt", raw: `[{"id":"call_1","name":"t","arguments":"{}","result":"","status":"completed","durationMs":1},{"id":"call_2","name":"t2","arguments":"{}","result":"","status":"bogus","durationMs":1}]`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			repo := NewConversationRepository(db)
			require.NoError(t, repo.Save(ctx, artifactsConversation(t, convID(1), convdomain.RestoredArtifacts{})))
			execSQL(t, db, `UPDATE messages SET tool_calls_json = ? WHERE id = ?`, tc.raw, string(msgID(2)))

			got, err := repo.Get(ctx, convID(1))
			require.ErrorIs(t, err, ErrCorruptData)
			require.Nil(t, got)
		})
	}
}

func TestConversationRepositoryMessageArtifactsTolerantDecode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tests := []struct {
		name string
		raw  string
		want []convdomain.ToolCallRecord
	}{
		{
			name: "empty array",
			raw:  `[]`,
			want: nil,
		},
		{
			name: "unknown fields ignored and optional booleans default false",
			raw:  `[{"id":"call_1","name":"tool","arguments":"{}","result":"","status":"completed","durationMs":5,"futureField":"ignored"}]`,
			want: []convdomain.ToolCallRecord{{
				ID: "call_1", Name: "tool", Arguments: "{}", Status: convdomain.ToolCallCompleted,
				Duration: 5 * time.Millisecond,
			}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := newTestDB(t)
			repo := NewConversationRepository(db)
			require.NoError(t, repo.Save(ctx, artifactsConversation(t, convID(1), convdomain.RestoredArtifacts{})))
			execSQL(t, db, `UPDATE messages SET tool_calls_json = ? WHERE id = ?`, tc.raw, string(msgID(2)))
			got, err := repo.Get(ctx, convID(1))
			require.NoError(t, err)
			require.Equal(t, tc.want, got.Messages()[1].ToolCalls())
		})
	}
}

func TestConversationRepositoryMessageArtifactsOnNonAssistantCorrupt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	require.NoError(t, repo.Save(ctx, artifactsConversation(t, convID(1), convdomain.RestoredArtifacts{})))
	execSQL(t, db, `UPDATE messages SET reasoning = 'nope' WHERE id = ?`, string(msgID(1)))

	got, err := repo.Get(ctx, convID(1))
	require.ErrorIs(t, err, ErrCorruptData)
	require.Nil(t, got)
}

func TestConversationRepositorySaveDetectsArtifactsChange(t *testing.T) {
	t.Parallel()
	call := func(id, name, result string, status convdomain.ToolCallStatus, duration time.Duration) []convdomain.ToolCallRecord {
		return []convdomain.ToolCallRecord{{
			ID: id, Name: name, Arguments: `{}`, Result: result, Status: status, Duration: duration,
		}}
	}

	tests := []struct {
		name   string
		before convdomain.RestoredArtifacts
		after  convdomain.RestoredArtifacts
	}{
		{
			name:   "reasoning added",
			before: convdomain.RestoredArtifacts{},
			after:  convdomain.RestoredArtifacts{Reasoning: "thinking"},
		},
		{
			name:   "reasoning changed",
			before: convdomain.RestoredArtifacts{Reasoning: "first"},
			after:  convdomain.RestoredArtifacts{Reasoning: "second"},
		},
		{
			name:   "reasoning cleared",
			before: convdomain.RestoredArtifacts{Reasoning: "first"},
			after:  convdomain.RestoredArtifacts{},
		},
		{
			name:   "tool calls added",
			before: convdomain.RestoredArtifacts{},
			after: convdomain.RestoredArtifacts{
				ToolCalls: call("call_1", "create_conversation", `{"id":"conv_1"}`,
					convdomain.ToolCallCompleted, 12*time.Millisecond),
			},
		},
		{
			name: "tool call status and result changed",
			before: convdomain.RestoredArtifacts{
				ToolCalls: call("call_1", "search", "", convdomain.ToolCallCancelled, 0),
			},
			after: convdomain.RestoredArtifacts{
				ToolCalls: call("call_1", "search", "found", convdomain.ToolCallCompleted, 40*time.Millisecond),
			},
		},
		{
			name: "tool calls cleared",
			before: convdomain.RestoredArtifacts{
				Reasoning: "kept reasoning",
				ToolCalls: call("call_1", "search", "found", convdomain.ToolCallCompleted, 40*time.Millisecond),
			},
			after: convdomain.RestoredArtifacts{Reasoning: "kept reasoning"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			repo := NewConversationRepository(db)

			before := artifactsConversation(t, convID(1), tc.before)
			require.NoError(t, repo.Save(ctx, before))
			gotBefore, err := repo.Get(ctx, convID(1))
			require.NoError(t, err)
			assertConversationStored(t, before, gotBefore)

			after := artifactsConversation(t, convID(1), tc.after)
			require.NoError(t, repo.Save(ctx, after))
			gotAfter, err := repo.Get(ctx, convID(1))
			require.NoError(t, err)
			assertConversationStored(t, after, gotAfter)
			require.Equal(t, after.Messages()[1].Reasoning(), gotAfter.Messages()[1].Reasoning())
			require.Equal(t, after.Messages()[1].ToolCalls(), gotAfter.Messages()[1].ToolCalls())
		})
	}
}

func TestConversationRepositorySaveBatchesMessagesWithArtifacts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	total := messageUpsertBatchSize*2 + 5
	msgs := make([]convdomain.Message, 0, total)
	for i := 1; i <= total; i++ {
		msgs = append(msgs, mustMessageWithArtifacts(t, msgID(i), convdomain.RoleAssistant,
			fmt.Sprintf("message %d", i), convdomain.MessageCompleted, base, base,
			convdomain.RestoredArtifacts{
				Reasoning: fmt.Sprintf("reasoning %d", i),
				ToolCalls: []convdomain.ToolCallRecord{{
					ID:        fmt.Sprintf("call_%d", i),
					Name:      "tool",
					Arguments: fmt.Sprintf(`{"i":%d}`, i),
					Result:    "ok",
					Status:    convdomain.ToolCallCompleted,
					Duration:  time.Duration(i) * time.Millisecond,
				}},
			}))
	}
	conv := mustConversation(t, convID(1), "Long artifacts chat", base, base.Add(time.Second), msgs...)
	require.NoError(t, repo.Save(ctx, conv))
	require.Equal(t, total, rowCount(t, db, "messages"))

	got, err := repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	assertConversationStored(t, conv, got)
}
