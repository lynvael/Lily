package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

func activityBudgetConversation(t *testing.T, withActivity bool, content, reasoning string) *domain.Conversation {
	t.Helper()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	convID, err := domain.NewConversationID()
	require.NoError(t, err)
	conv, err := domain.NewConversation(convID, "Chat", now)
	require.NoError(t, err)
	userID, err := domain.NewMessageID()
	require.NoError(t, err)
	userMsg, err := conv.AppendUserMessage(userID, "old question", now)
	require.NoError(t, err)
	replyID, err := domain.NewMessageID()
	require.NoError(t, err)
	artifacts := domain.RestoredArtifacts{
		Reasoning: reasoning,
		ToolCalls: []domain.ToolCallRecord{{
			ID:        "call_1",
			Name:      "custom",
			Arguments: `{"x":1}`,
			Result:    `{"ok":true}`,
			Status:    domain.ToolCallCompleted,
			Duration:  time.Second,
		}},
	}
	if withActivity {
		artifacts.Activity = &domain.ActivityIndex{
			Version: domain.ActivityIndexVersion,
			Entries: []domain.ActivityEntry{
				{
					ID:        "seg_1",
					Kind:      domain.ActivityKindReasoning,
					Round:     1,
					Placement: domain.ActivityPlacementRound,
					Range: &domain.ActivityRange{
						Source: domain.ActivitySourceReasoning,
						Start:  0,
						End:    len(reasoning),
					},
				},
				{
					ID:        "seg_2",
					Kind:      domain.ActivityKindFinal,
					Round:     1,
					Placement: domain.ActivityPlacementRound,
					Range: &domain.ActivityRange{
						Source: domain.ActivitySourceText,
						Start:  0,
						End:    len(content),
					},
				},
				{
					ID:        "call_1",
					Kind:      domain.ActivityKindAction,
					Round:     1,
					Placement: domain.ActivityPlacementToolBoundary,
				},
			},
			Rounds: []domain.ActivityRound{{
				Number:   1,
				Boundary: domain.ActivityBoundaryCompleted,
			}},
		}
	}
	reply, err := domain.RestoreMessage(
		replyID,
		domain.RoleAssistant,
		content,
		domain.MessageCompleted,
		now,
		now,
		artifacts,
		nil,
	)
	require.NoError(t, err)
	restored, err := domain.RestoreConversation(convID, "Chat", now, now, []domain.Message{userMsg, reply})
	require.NoError(t, err)
	return restored
}

func TestActivityNotCountedInHistoryBudget(t *testing.T) {
	content := strings.Repeat("answer ", 20)
	reasoning := strings.Repeat("think ", 10)
	withActivity := activityBudgetConversation(t, true, content, reasoning)
	legacy := activityBudgetConversation(t, false, content, reasoning)
	require.NotNil(t, withActivity.Messages()[1].Activity())
	require.Nil(t, legacy.Messages()[1].Activity())

	tools := []ports.ToolDefinition{{
		Name:        "create_conversation",
		Description: "Create a new conversation.",
		Parameters:  json.RawMessage(`{"type":"object"}`),
	}}
	for _, preserve := range []bool{true, false} {
		historyWith := buildHistory(withActivity, preserve)
		historyLegacy := buildHistory(legacy, preserve)
		require.Equal(t, historyLegacy, historyWith)
		require.Equal(t, messagesTokens(historyLegacy), messagesTokens(historyWith))

		for window := 1; window <= 600; window++ {
			model := budgetTestModel{window: window}
			params := domain.DefaultGenerationParams()
			withBudget, withErr := planRequestBudget(model, params, "You are Lily.", historyWith, tools, nil)
			legacyBudget, legacyErr := planRequestBudget(model, params, "You are Lily.", historyLegacy, tools, nil)
			if withErr != nil || legacyErr != nil {
				require.Error(t, withErr)
				require.Error(t, legacyErr)
				require.Equal(t, withErr.Error(), legacyErr.Error())
				continue
			}
			require.Equal(t, legacyBudget, withBudget)
		}
	}
}
