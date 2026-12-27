package domain_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
)

var exchangeBase = time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)

func exchangeMessage(
	t *testing.T,
	id domain.MessageID,
	role domain.Role,
	text string,
	status domain.MessageStatus,
	createdAt, updatedAt time.Time,
	artifacts domain.RestoredArtifacts,
	stats *domain.ReplyStats,
) domain.Message {
	t.Helper()
	msg, err := domain.RestoreMessage(id, role, text, status, createdAt, updatedAt, artifacts, stats)
	require.NoError(t, err)
	return msg
}

func exchangeStats(t *testing.T) *domain.ReplyStats {
	t.Helper()
	stats, err := domain.NewReplyStats("gpt-a", "main", 128000, []domain.ReplyStep{{
		Kind:         domain.StepModel,
		Duration:     2 * time.Second,
		FirstOutput:  500 * time.Millisecond,
		Usage:        domain.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
		UsageKnown:   true,
		FinishReason: "stop",
	}})
	require.NoError(t, err)
	return stats
}

// exchangeOrigin builds an origin with an optional older history (system,
// user, completed assistant) followed by the active exchange: a two-message
// user batch and a streaming assistant reply carrying artifacts.
func exchangeOrigin(t *testing.T, withHistory bool) (*domain.Conversation, []domain.MessageID, domain.MessageID, time.Time) {
	t.Helper()
	id := mustConversationID(t)
	var initial []domain.Message
	if withHistory {
		initial = []domain.Message{
			exchangeMessage(t, mustMessageID(t), domain.RoleSystem, "system prompt",
				domain.MessageCompleted, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil),
			exchangeMessage(t, mustMessageID(t), domain.RoleUser, "old question",
				domain.MessageCompleted, exchangeBase.Add(time.Second), exchangeBase.Add(time.Second),
				domain.RestoredArtifacts{}, nil),
			exchangeMessage(t, mustMessageID(t), domain.RoleAssistant, "old answer",
				domain.MessageCompleted, exchangeBase.Add(2*time.Second), exchangeBase.Add(3*time.Second),
				domain.RestoredArtifacts{
					Reasoning: "old reasoning",
					ToolCalls: []domain.ToolCallRecord{{
						ID: "old_tc", Name: "old_tool", Arguments: `{"a":1}`, Result: `{"ok":true}`,
						Status: domain.ToolCallCompleted, Duration: 10 * time.Millisecond,
					}},
				},
				exchangeStats(t)),
		}
	}
	conv, err := domain.RestoreConversation(id, "Origin title", exchangeBase, exchangeBase, initial)
	require.NoError(t, err)

	user1ID := mustMessageID(t)
	_, err = conv.AppendUserMessage(user1ID, "  first topic  ", exchangeBase.Add(4*time.Second))
	require.NoError(t, err)
	user2ID := mustMessageID(t)
	_, err = conv.AppendUserMessage(user2ID, "second topic detail", exchangeBase.Add(5*time.Second))
	require.NoError(t, err)

	replyID := mustMessageID(t)
	_, err = conv.BeginAssistantReply(replyID, exchangeBase.Add(6*time.Second))
	require.NoError(t, err)
	require.NoError(t, conv.StartAssistantStreaming(replyID, exchangeBase.Add(6*time.Second)))
	require.NoError(t, conv.AppendAssistantDelta(replyID, "partial", exchangeBase.Add(7*time.Second)))
	_, err = conv.AppendAssistantReasoning(replyID, "thinking", exchangeBase.Add(7*time.Second))
	require.NoError(t, err)
	firstIndex, err := conv.StartToolCall(replyID, domain.ToolCallRecord{
		ID: "tc_1", Name: "create_conversation", Arguments: `{"title":"New topic"}`,
	}, exchangeBase.Add(7*time.Second))
	require.NoError(t, err)
	require.NoError(t, conv.FinishToolCall(replyID, firstIndex, `{"conversationId":"conv_new"}`,
		domain.ToolCallCompleted, false, 250*time.Millisecond, false, exchangeBase.Add(8*time.Second)))
	_, err = conv.StartToolCall(replyID, domain.ToolCallRecord{
		ID: "tc_2", Name: "lookup", Arguments: `{}`,
	}, exchangeBase.Add(8*time.Second))
	require.NoError(t, err)

	return conv, []domain.MessageID{user1ID, user2ID}, replyID, exchangeBase.Add(20 * time.Second)
}

func assertExchangeMessageEqual(t *testing.T, want, got domain.Message, label string) {
	t.Helper()
	require.Equal(t, want.ID(), got.ID(), label+" id")
	require.Equal(t, want.Role(), got.Role(), label+" role")
	require.Equal(t, want.Text(), got.Text(), label+" text")
	require.Equal(t, want.Status(), got.Status(), label+" status")
	require.Equal(t, want.CreatedAt(), got.CreatedAt(), label+" createdAt")
	require.Equal(t, want.UpdatedAt(), got.UpdatedAt(), label+" updatedAt")
	require.Equal(t, want.Reasoning(), got.Reasoning(), label+" reasoning")
	require.Equal(t, want.ToolCalls(), got.ToolCalls(), label+" tool calls")
	require.Equal(t, want.Stats(), got.Stats(), label+" stats")
}

func TestPlanExchangeMoveTransfersExchangeSuffix(t *testing.T) {
	t.Run("with history retained", func(t *testing.T) {
		firstOrigin, _, _, _ := exchangeOrigin(t, true)
		beforeEvents := len(firstOrigin.PullEvents())
		require.NotZero(t, beforeEvents)
		// Rebuild the fixture because pulling events drained the live origin.
		origin, userIDs, replyID, moveAt := exchangeOrigin(t, true)
		beforeUpdatedAt := origin.UpdatedAt()

		destinationID := mustConversationID(t)
		destination, err := domain.NewConversation(destinationID, "  New topic  ", moveAt)
		require.NoError(t, err)

		liveBefore := origin.Messages()
		move, err := origin.PlanExchangeMove(destination, userIDs, replyID, moveAt)
		require.NoError(t, err)
		require.False(t, move.DeleteOrigin())

		resultOrigin := move.Origin()
		require.NotNil(t, resultOrigin)
		require.Equal(t, origin.ID(), resultOrigin.ID())
		require.Equal(t, origin.Title(), resultOrigin.Title())
		require.Equal(t, origin.CreatedAt(), resultOrigin.CreatedAt())
		require.Equal(t, moveAt, resultOrigin.UpdatedAt())
		retained := resultOrigin.Messages()
		require.Len(t, retained, 3)
		for i := range retained {
			assertExchangeMessageEqual(t, liveBefore[i], retained[i], "retained")
		}
		require.Equal(t, domain.MessageCompleted, retained[2].Status())
		require.Equal(t, exchangeStats(t), retained[2].Stats())
		require.Equal(t, beforeUpdatedAt, origin.UpdatedAt(), "live origin updatedAt untouched")

		resultDestination := move.Destination()
		require.NotNil(t, resultDestination)
		require.Equal(t, destinationID, resultDestination.ID())
		require.Equal(t, "New topic", resultDestination.Title())
		require.Equal(t, moveAt, resultDestination.CreatedAt())
		require.Equal(t, moveAt, resultDestination.UpdatedAt())
		moved := resultDestination.Messages()
		require.Len(t, moved, 3)
		for i := range moved {
			assertExchangeMessageEqual(t, liveBefore[3+i], moved[i], "moved")
		}
		require.Equal(t, domain.MessageStreaming, moved[2].Status())
		require.Equal(t, "thinking", moved[2].Reasoning())
		toolCalls := moved[2].ToolCalls()
		require.Len(t, toolCalls, 2)
		require.Equal(t, domain.ToolCallCompleted, toolCalls[0].Status)
		require.Equal(t, 250*time.Millisecond, toolCalls[0].Duration)
		require.Equal(t, `{"conversationId":"conv_new"}`, toolCalls[0].Result)
		require.Equal(t, domain.ToolCallRunning, toolCalls[1].Status)

		// The live origin aggregate is not mutated.
		liveAfter := origin.Messages()
		require.Len(t, liveAfter, 6)
		for i := range liveAfter {
			assertExchangeMessageEqual(t, liveBefore[i], liveAfter[i], "live origin")
		}
		require.Equal(t, beforeUpdatedAt, origin.UpdatedAt())

		// Events stay with the copies: destination keeps its creation event,
		// origin keeps the events accumulated before the move.
		destEvents := move.Destination().PullEvents()
		require.Len(t, destEvents, 1)
		_, ok := destEvents[0].(domain.ConversationCreated)
		require.True(t, ok)
		require.Len(t, move.Origin().PullEvents(), beforeEvents)
	})

	t.Run("copies are isolated", func(t *testing.T) {
		origin, userIDs, replyID, moveAt := exchangeOrigin(t, false)
		destination, err := domain.NewConversation(mustConversationID(t), "New topic", moveAt)
		require.NoError(t, err)
		move, err := origin.PlanExchangeMove(destination, userIDs, replyID, moveAt)
		require.NoError(t, err)

		mutated := move.Destination()
		require.NoError(t, mutated.AppendAssistantDelta(replyID, " more", moveAt))
		require.NoError(t, mutated.Rename("Changed", moveAt))

		fresh := move.Destination()
		require.Equal(t, "New topic", fresh.Title())
		msg, ok := fresh.Message(replyID)
		require.True(t, ok)
		require.Equal(t, "partial", msg.Text())
		require.Equal(t, "Origin title", move.Origin().Title())
		require.Equal(t, "Origin title", origin.Title())
	})

	t.Run("preserves runtime tool-call and reasoning state", func(t *testing.T) {
		origin, userIDs, replyID, moveAt := exchangeOrigin(t, false)
		copied := origin
		destination, err := domain.NewConversation(mustConversationID(t), "New topic", moveAt)
		require.NoError(t, err)
		move, err := copied.PlanExchangeMove(destination, userIDs, replyID, moveAt)
		require.NoError(t, err)

		// The running tool call keeps its process-local start time, so a
		// later failure measures its elapsed duration from that start.
		failedAt := exchangeBase.Add(10 * time.Second)
		dest := move.Destination()
		require.NoError(t, dest.FailAssistantReply(replyID, "boom", failedAt, nil))
		got, ok := dest.Message(replyID)
		require.True(t, ok)
		require.Equal(t, domain.MessageFailed, got.Status())
		calls := got.ToolCalls()
		require.Len(t, calls, 2)
		require.Equal(t, domain.ToolCallFailed, calls[1].Status)
		require.True(t, calls[1].IsError)
		require.Equal(t, failedAt.Sub(exchangeBase.Add(8*time.Second)), calls[1].Duration)
	})

	t.Run("preserves reasoning clip latch", func(t *testing.T) {
		origin, err := domain.RestoreConversation(mustConversationID(t), "Origin", exchangeBase, exchangeBase, nil)
		require.NoError(t, err)
		userID := mustMessageID(t)
		_, err = origin.AppendUserMessage(userID, "topic", exchangeBase)
		require.NoError(t, err)
		replyID := mustMessageID(t)
		_, err = origin.BeginAssistantReply(replyID, exchangeBase)
		require.NoError(t, err)
		require.NoError(t, origin.StartAssistantStreaming(replyID, exchangeBase))
		full := make([]byte, domain.MaxReasoningBytes)
		for i := range full {
			full[i] = 'a'
		}
		_, err = origin.AppendAssistantReasoning(replyID, string(full), exchangeBase)
		require.NoError(t, err)
		_, err = origin.AppendAssistantReasoning(replyID, "b", exchangeBase)
		require.NoError(t, err)

		moveAt := exchangeBase.Add(time.Second)
		destination, err := domain.NewConversation(mustConversationID(t), "New", moveAt)
		require.NoError(t, err)
		move, err := origin.PlanExchangeMove(destination, []domain.MessageID{userID}, replyID, moveAt)
		require.NoError(t, err)

		dest := move.Destination()
		accepted, err := dest.AppendAssistantReasoning(replyID, "b", moveAt)
		require.NoError(t, err)
		require.Empty(t, accepted)
		got, ok := dest.Message(replyID)
		require.True(t, ok)
		require.Len(t, got.Reasoning(), domain.MaxReasoningBytes)
	})
}

func TestPlanExchangeMoveRetainsPrecedingMessagesOfAnyStatus(t *testing.T) {
	system := exchangeMessage(t, mustMessageID(t), domain.RoleSystem, "system",
		domain.MessageCompleted, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
	failed := exchangeMessage(t, mustMessageID(t), domain.RoleAssistant, "failed",
		domain.MessageFailed, exchangeBase.Add(time.Second), exchangeBase.Add(2*time.Second), domain.RestoredArtifacts{}, nil)
	cancelled := exchangeMessage(t, mustMessageID(t), domain.RoleAssistant, "cancelled",
		domain.MessageCancelled, exchangeBase.Add(3*time.Second), exchangeBase.Add(4*time.Second), domain.RestoredArtifacts{}, nil)
	user := exchangeMessage(t, mustMessageID(t), domain.RoleUser, "topic",
		domain.MessageCompleted, exchangeBase.Add(5*time.Second), exchangeBase.Add(5*time.Second), domain.RestoredArtifacts{}, nil)
	reply := exchangeMessage(t, mustMessageID(t), domain.RoleAssistant, "partial",
		domain.MessageStreaming, exchangeBase.Add(6*time.Second), exchangeBase.Add(7*time.Second), domain.RestoredArtifacts{}, nil)
	origin, err := domain.RestoreConversation(mustConversationID(t), "Origin", exchangeBase, exchangeBase.Add(7*time.Second),
		[]domain.Message{system, failed, cancelled, user, reply})
	require.NoError(t, err)
	moveAt := exchangeBase.Add(10 * time.Second)
	destination, err := domain.NewConversation(mustConversationID(t), "Destination", moveAt)
	require.NoError(t, err)
	move, err := origin.PlanExchangeMove(destination, []domain.MessageID{user.ID()}, reply.ID(), moveAt)
	require.NoError(t, err)
	require.False(t, move.DeleteOrigin())

	retained := move.Origin().Messages()
	require.Len(t, retained, 3)
	assertExchangeMessageEqual(t, system, retained[0], "system")
	assertExchangeMessageEqual(t, failed, retained[1], "failed")
	assertExchangeMessageEqual(t, cancelled, retained[2], "cancelled")
	require.Len(t, move.Destination().Messages(), 2)
}

func TestPlanExchangeMoveDeletesEmptyOrigin(t *testing.T) {
	tests := []struct {
		name       string
		withSystem bool
		wantDelete bool
		wantKeep   int
	}{
		{name: "exchange only", withSystem: false, wantDelete: true, wantKeep: 0},
		{name: "system message retained", withSystem: true, wantDelete: false, wantKeep: 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			originID := mustConversationID(t)
			var initial []domain.Message
			if tc.withSystem {
				initial = append(initial, exchangeMessage(t, mustMessageID(t), domain.RoleSystem, "system",
					domain.MessageCompleted, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil))
			}
			origin, err := domain.RestoreConversation(originID, "Origin", exchangeBase, exchangeBase, initial)
			require.NoError(t, err)
			userID := mustMessageID(t)
			_, err = origin.AppendUserMessage(userID, "topic", exchangeBase.Add(time.Second))
			require.NoError(t, err)
			replyID := mustMessageID(t)
			_, err = origin.BeginAssistantReply(replyID, exchangeBase.Add(2*time.Second))
			require.NoError(t, err)
			require.NoError(t, origin.StartAssistantStreaming(replyID, exchangeBase.Add(2*time.Second)))

			moveAt := exchangeBase.Add(3 * time.Second)
			destination, err := domain.NewConversation(mustConversationID(t), "New", moveAt)
			require.NoError(t, err)
			move, err := origin.PlanExchangeMove(destination, []domain.MessageID{userID}, replyID, moveAt)
			require.NoError(t, err)
			require.Equal(t, tc.wantDelete, move.DeleteOrigin())
			require.Len(t, move.Origin().Messages(), tc.wantKeep)
			require.Len(t, move.Destination().Messages(), 2)
			require.Len(t, origin.Messages(), tc.wantKeep+2)
		})
	}
}

func TestPlanExchangeMoveValidation(t *testing.T) {
	completed := domain.MessageCompleted

	tests := []struct {
		name    string
		arrange func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID)
	}{
		{
			name: "trailing message breaks suffix",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				user := exchangeMessage(t, mustMessageID(t), domain.RoleUser, "hi", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				reply := exchangeMessage(t, mustMessageID(t), domain.RoleAssistant, "part", domain.MessageStreaming, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				trailing := exchangeMessage(t, mustMessageID(t), domain.RoleSystem, "tail", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				conv, err := domain.RestoreConversation(mustConversationID(t), "Origin", exchangeBase, exchangeBase, []domain.Message{user, reply, trailing})
				require.NoError(t, err)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", exchangeBase)
				require.NoError(t, err)
				return conv, dest, []domain.MessageID{user.ID()}, reply.ID()
			},
		},
		{
			name: "historic matching user id is not suffix",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				oldUser := exchangeMessage(t, mustMessageID(t), domain.RoleUser, "old", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				oldReply := exchangeMessage(t, mustMessageID(t), domain.RoleAssistant, "old reply", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				newUser := exchangeMessage(t, mustMessageID(t), domain.RoleUser, "new", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				reply := exchangeMessage(t, mustMessageID(t), domain.RoleAssistant, "part", domain.MessageStreaming, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				conv, err := domain.RestoreConversation(mustConversationID(t), "Origin", exchangeBase, exchangeBase, []domain.Message{oldUser, oldReply, newUser, reply})
				require.NoError(t, err)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", exchangeBase)
				require.NoError(t, err)
				return conv, dest, []domain.MessageID{oldUser.ID()}, reply.ID()
			},
		},
		{
			name: "unknown user message id",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				conv, userIDs, replyID, moveAt := exchangeOrigin(t, true)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", moveAt)
				require.NoError(t, err)
				userIDs[0] = mustMessageID(t)
				return conv, dest, userIDs, replyID
			},
		},
		{
			name: "user messages out of order",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				conv, userIDs, replyID, moveAt := exchangeOrigin(t, true)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", moveAt)
				require.NoError(t, err)
				return conv, dest, []domain.MessageID{userIDs[1], userIDs[0]}, replyID
			},
		},
		{
			name: "duplicate user message id",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				conv, userIDs, replyID, moveAt := exchangeOrigin(t, true)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", moveAt)
				require.NoError(t, err)
				return conv, dest, []domain.MessageID{userIDs[0], userIDs[0]}, replyID
			},
		},
		{
			name: "reply listed as user message",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				conv, _, replyID, moveAt := exchangeOrigin(t, true)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", moveAt)
				require.NoError(t, err)
				return conv, dest, []domain.MessageID{replyID}, replyID
			},
		},
		{
			name: "listed user id is an assistant message",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				oldAssistant := exchangeMessage(t, mustMessageID(t), domain.RoleAssistant, "old", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				reply := exchangeMessage(t, mustMessageID(t), domain.RoleAssistant, "part", domain.MessageStreaming, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				conv, err := domain.RestoreConversation(mustConversationID(t), "Origin", exchangeBase, exchangeBase, []domain.Message{oldAssistant, reply})
				require.NoError(t, err)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", exchangeBase)
				require.NoError(t, err)
				return conv, dest, []domain.MessageID{oldAssistant.ID()}, reply.ID()
			},
		},
		{
			name: "reply is not an assistant message",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				user1 := exchangeMessage(t, mustMessageID(t), domain.RoleUser, "one", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				user2 := exchangeMessage(t, mustMessageID(t), domain.RoleUser, "two", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				conv, err := domain.RestoreConversation(mustConversationID(t), "Origin", exchangeBase, exchangeBase, []domain.Message{user1, user2})
				require.NoError(t, err)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", exchangeBase)
				require.NoError(t, err)
				return conv, dest, []domain.MessageID{user1.ID()}, user2.ID()
			},
		},
		{
			name: "pending reply is not streaming",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				user := exchangeMessage(t, mustMessageID(t), domain.RoleUser, "hi", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				reply := exchangeMessage(t, mustMessageID(t), domain.RoleAssistant, "", domain.MessagePending, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				conv, err := domain.RestoreConversation(mustConversationID(t), "Origin", exchangeBase, exchangeBase, []domain.Message{user, reply})
				require.NoError(t, err)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", exchangeBase)
				require.NoError(t, err)
				return conv, dest, []domain.MessageID{user.ID()}, reply.ID()
			},
		},
		{
			name: "completed reply is not streaming",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				user := exchangeMessage(t, mustMessageID(t), domain.RoleUser, "hi", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				reply := exchangeMessage(t, mustMessageID(t), domain.RoleAssistant, "done", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				conv, err := domain.RestoreConversation(mustConversationID(t), "Origin", exchangeBase, exchangeBase, []domain.Message{user, reply})
				require.NoError(t, err)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", exchangeBase)
				require.NoError(t, err)
				return conv, dest, []domain.MessageID{user.ID()}, reply.ID()
			},
		},
		{
			name: "failed reply is not streaming",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				user := exchangeMessage(t, mustMessageID(t), domain.RoleUser, "hi", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				reply := exchangeMessage(t, mustMessageID(t), domain.RoleAssistant, "bad", domain.MessageFailed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				conv, err := domain.RestoreConversation(mustConversationID(t), "Origin", exchangeBase, exchangeBase, []domain.Message{user, reply})
				require.NoError(t, err)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", exchangeBase)
				require.NoError(t, err)
				return conv, dest, []domain.MessageID{user.ID()}, reply.ID()
			},
		},
		{
			name: "cancelled reply is not streaming",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				user := exchangeMessage(t, mustMessageID(t), domain.RoleUser, "hi", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				reply := exchangeMessage(t, mustMessageID(t), domain.RoleAssistant, "stopped", domain.MessageCancelled, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				conv, err := domain.RestoreConversation(mustConversationID(t), "Origin", exchangeBase, exchangeBase, []domain.Message{user, reply})
				require.NoError(t, err)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", exchangeBase)
				require.NoError(t, err)
				return conv, dest, []domain.MessageID{user.ID()}, reply.ID()
			},
		},
		{
			name: "destination is not new",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				conv, userIDs, replyID, _ := exchangeOrigin(t, true)
				existing := exchangeMessage(t, mustMessageID(t), domain.RoleUser, "exists", completed, exchangeBase, exchangeBase, domain.RestoredArtifacts{}, nil)
				dest, err := domain.RestoreConversation(mustConversationID(t), "Dest", exchangeBase, exchangeBase, []domain.Message{existing})
				require.NoError(t, err)
				return conv, dest, userIDs, replyID
			},
		},
		{
			name: "destination is the origin",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				conv, userIDs, replyID, _ := exchangeOrigin(t, true)
				return conv, conv, userIDs, replyID
			},
		},
		{
			name: "destination is nil",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				conv, userIDs, replyID, _ := exchangeOrigin(t, true)
				return conv, nil, userIDs, replyID
			},
		},
		{
			name: "no user messages",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				conv, _, replyID, moveAt := exchangeOrigin(t, true)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", moveAt)
				require.NoError(t, err)
				return conv, dest, nil, replyID
			},
		},
		{
			name: "malformed user message id",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				conv, _, replyID, moveAt := exchangeOrigin(t, true)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", moveAt)
				require.NoError(t, err)
				return conv, dest, []domain.MessageID{domain.MessageID("msg_bad")}, replyID
			},
		},
		{
			name: "origin too short",
			arrange: func(t *testing.T) (*domain.Conversation, *domain.Conversation, []domain.MessageID, domain.MessageID) {
				conv, err := domain.RestoreConversation(mustConversationID(t), "Origin", exchangeBase, exchangeBase, nil)
				require.NoError(t, err)
				dest, err := domain.NewConversation(mustConversationID(t), "Dest", exchangeBase)
				require.NoError(t, err)
				return conv, dest, []domain.MessageID{mustMessageID(t)}, mustMessageID(t)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			origin, dest, userIDs, replyID := tc.arrange(t)
			originBefore := len(origin.Messages())
			originUpdatedAt := origin.UpdatedAt()
			var destBefore int
			if dest != nil {
				destBefore = len(dest.Messages())
			}
			_, err := origin.PlanExchangeMove(dest, userIDs, replyID, exchangeBase.Add(30*time.Second))
			require.ErrorIs(t, err, domain.ErrInvalidExchange)
			require.Len(t, origin.Messages(), originBefore)
			require.Equal(t, originUpdatedAt, origin.UpdatedAt())
			if dest != nil && dest.ID() != origin.ID() {
				require.Len(t, dest.Messages(), destBefore)
			}
		})
	}
}
