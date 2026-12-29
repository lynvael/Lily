package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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

	var reasoning sql.NullString
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT reasoning FROM messages WHERE id = ?`, string(msgID(2))).
		Scan(&reasoning))
	require.True(t, reasoning.Valid)
	require.Equal(t, "reasoning text", reasoning.String)
	rows := storedToolCallRows(t, db, msgID(2))
	require.Len(t, rows, 1)
	require.Equal(t, messageToolCallRow{
		MessageID:  string(msgID(2)),
		Position:   0,
		ID:         "call_1",
		Name:       "create_conversation",
		Arguments:  `{"title":"X"}`,
		Result:     `{"ok":true}`,
		Status:     "completed",
		IsError:    0,
		DurationMs: 12,
		Truncated:  0,
	}, rows[0])
	require.False(t, storedActivityVersion(t, db, msgID(2)).Valid)

	// Empty artifacts are stored as NULL and no child rows.
	require.NoError(t, repo.Save(ctx, artifactsConversation(t, convID(2), convdomain.RestoredArtifacts{})))
	var emptyReasoning sql.NullString
	require.NoError(t, db.sql.QueryRowContext(ctx,
		`SELECT reasoning FROM messages WHERE conversation_id = ? AND position = 1`, string(convID(2))).
		Scan(&emptyReasoning))
	require.False(t, emptyReasoning.Valid)
	require.Empty(t, storedToolCallRows(t, db, msgID(2)))
	require.Empty(t, storedActivityEntryRows(t, db, msgID(2)))
}

func TestConversationRepositoryMessageArtifactsCorruptData(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ignoredCheck := func(t *testing.T, db *DB, query string, args ...any) {
		t.Helper()
		execSQL(t, db, `PRAGMA ignore_check_constraints = ON`)
		execSQL(t, db, query, args...)
	}
	tests := []struct {
		name    string
		corrupt func(t *testing.T, db *DB)
	}{
		{
			name: "unknown status",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_tool_calls SET status = 'paused'
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "negative duration",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_tool_calls SET duration_ms = -1
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "duration out of range",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_tool_calls SET duration_ms = 9223372036855
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "running call on completed message",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE message_tool_calls SET status = 'running'
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "empty id",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_tool_calls SET id = ''
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "empty name",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_tool_calls SET name = ''
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "invalid is_error",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_tool_calls SET is_error = 2
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "invalid truncated",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE message_tool_calls SET truncated = 2
				      WHERE message_id = ? AND id = 'call_1'`, string(msgID(2)))
			},
		},
		{
			name: "gap in tool call positions",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `DELETE FROM message_tool_calls
				      WHERE message_id = ? AND position = 1`, string(msgID(2)))
			},
		},
		{
			name: "tool call on non-assistant message",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db,
					`INSERT INTO message_tool_calls (
					     message_id, position, id, name, arguments, result,
					     status, is_error, duration_ms, truncated
					 ) VALUES (?, 0, 'call_user', 'tool', '{}', '', 'completed', 0, 0, 0)`,
					string(msgID(1)),
				)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := newTestDB(t)
			repo := NewConversationRepository(db)
			require.NoError(t, repo.Save(ctx,
				artifactsConversation(t, convID(1), convdomain.RestoredArtifacts{ToolCalls: fixtureToolCalls()})))
			tc.corrupt(t, db)

			got, err := repo.Get(ctx, convID(1))
			require.ErrorIs(t, err, ErrCorruptData)
			require.Nil(t, got)
		})
	}
}

func TestConversationRepositoryLegacyToolCallsLoadWithoutActivity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	conv := artifactsConversation(t, convID(1), convdomain.RestoredArtifacts{ToolCalls: fixtureToolCalls()})
	require.NoError(t, repo.Save(ctx, conv))
	require.False(t, storedActivityVersion(t, db, msgID(2)).Valid)
	require.Empty(t, storedActivityRoundRows(t, db, msgID(2)))
	require.Empty(t, storedActivityEntryRows(t, db, msgID(2)))

	got, err := repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	reply, ok := got.Message(msgID(2))
	require.True(t, ok)
	require.Equal(t, fixtureToolCalls(), reply.ToolCalls())
	require.Nil(t, reply.Activity())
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

func TestConversationRepositoryToolCallArtifactsClippingAndOversized(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	conv, err := convdomain.NewConversation(convID(1), "Clipping", base)
	require.NoError(t, err)
	_, err = conv.AppendUserMessage(msgID(1), "hi", base.Add(time.Second))
	require.NoError(t, err)
	replyID := msgID(2)
	_, err = conv.BeginAssistantReply(replyID, base.Add(2*time.Second))
	require.NoError(t, err)
	require.NoError(t, conv.StartAssistantStreaming(replyID, base.Add(2*time.Second)))
	largeArgs := strings.Repeat("a", convdomain.MaxToolArgumentBytes-1) + "é" + "tail"
	index, err := conv.StartToolCall(replyID, convdomain.ToolCallRecord{
		ID:        "call_clip",
		Name:      "tool",
		Arguments: largeArgs,
	}, base.Add(3*time.Second))
	require.NoError(t, err)
	largeResult := strings.Repeat("я", convdomain.MaxToolResultBytes/2+10)
	require.NoError(t, conv.FinishToolCall(
		replyID,
		index,
		largeResult,
		convdomain.ToolCallCompleted,
		false,
		7*time.Millisecond,
		false,
		base.Add(4*time.Second),
	))
	require.NoError(t, conv.CompleteAssistantReply(replyID, base.Add(5*time.Second), nil))

	require.NoError(t, repo.Save(ctx, conv))
	got, err := repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	reply, ok := got.Message(replyID)
	require.True(t, ok)
	call := reply.ToolCalls()[0]
	require.True(t, call.Truncated)
	require.LessOrEqual(t, len(call.Arguments), convdomain.MaxToolArgumentBytes)
	require.LessOrEqual(t, len(call.Result), convdomain.MaxToolResultBytes)
	require.Equal(t, conv.Messages()[1].ToolCalls(), reply.ToolCalls())
	require.True(t, utf8.ValidString(call.Arguments))
	require.True(t, utf8.ValidString(call.Result))
	rows := storedToolCallRows(t, db, replyID)
	require.Len(t, rows, 1)
	require.Equal(t, int64(1), rows[0].Truncated)
	require.Equal(t, call.Arguments, rows[0].Arguments)
	require.Equal(t, call.Result, rows[0].Result)

	oversizedArgs := strings.Repeat("я", 10_000)
	oversizedResult := strings.Repeat("b", 20_000)
	rawMessage := mustMessageWithArtifacts(t, msgID(12), convdomain.RoleAssistant, "hello",
		convdomain.MessageCompleted, base, base,
		convdomain.RestoredArtifacts{ToolCalls: []convdomain.ToolCallRecord{{
			ID:        "call_raw",
			Name:      "tool",
			Arguments: oversizedArgs,
			Result:    oversizedResult,
			Status:    convdomain.ToolCallCompleted,
			Duration:  0,
		}}})
	rawConv := mustConversation(t, convID(2), "Oversized", base, base, rawMessage)
	require.NoError(t, repo.Save(ctx, rawConv))
	gotRaw, err := repo.Get(ctx, convID(2))
	require.NoError(t, err)
	rawGot := gotRaw.Messages()[0].ToolCalls()[0]
	require.Equal(t, oversizedArgs, rawGot.Arguments)
	require.Equal(t, oversizedResult, rawGot.Result)
	require.False(t, rawGot.Truncated)
}
