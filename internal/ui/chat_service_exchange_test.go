package ui_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/ui"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

type recordingMessageCosts struct {
	mu         sync.Mutex
	requested  []string
	byConv     map[string]map[string]usagedomain.MessageCost
	defaultSet map[string]usagedomain.MessageCost
}

func (r *recordingMessageCosts) MessageCosts(
	_ context.Context,
	conversationID string,
) (map[string]usagedomain.MessageCost, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requested = append(r.requested, conversationID)
	if costs, ok := r.byConv[conversationID]; ok {
		return costs, nil
	}
	return r.defaultSet, nil
}

func (r *recordingMessageCosts) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.requested))
	copy(out, r.requested)
	return out
}

type errorReplyStream struct {
	events []conversationapp.ReplyEvent
	idx    int
	err    error
}

func (s *errorReplyStream) Recv() (conversationapp.ReplyEvent, error) {
	if s.idx >= len(s.events) {
		if s.err != nil {
			err := s.err
			s.err = nil
			return conversationapp.ReplyEvent{}, err
		}
		return conversationapp.ReplyEvent{}, io.EOF
	}
	ev := s.events[s.idx]
	s.idx++
	return ev, nil
}

func (s *errorReplyStream) Close() error { return nil }

func TestChatServicePumpUsesEventOwnershipAcrossMove(t *testing.T) {
	originID, err := domain.NewConversationID()
	require.NoError(t, err)
	destID, err := domain.NewConversationID()
	require.NoError(t, err)
	userID, err := domain.NewMessageID()
	require.NoError(t, err)
	replyID, err := domain.NewMessageID()
	require.NoError(t, err)

	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	userMsg, err := domain.RestoreMessage(
		userID, domain.RoleUser, "hello", domain.MessageCompleted,
		now, now, domain.RestoredArtifacts{}, nil,
	)
	require.NoError(t, err)
	snapshotReply, err := domain.RestoreMessage(
		replyID, domain.RoleAssistant, "partial", domain.MessageStreaming,
		now.Add(time.Second), now.Add(2*time.Second),
		domain.RestoredArtifacts{
			Reasoning: "thinking",
			ToolCalls: []domain.ToolCallRecord{{
				ID:        "call_1",
				Name:      "create_conversation",
				Arguments: `{"title":"Topic"}`,
				Result:    `{"conversationId":"conv_next","title":"Topic"}`,
				Status:    domain.ToolCallCompleted,
				Duration:  250 * time.Millisecond,
			}},
		},
		nil,
	)
	require.NoError(t, err)
	doneReply, err := domain.RestoreMessage(
		replyID, domain.RoleAssistant, "partial and more", domain.MessageCompleted,
		now.Add(time.Second), now.Add(3*time.Second),
		domain.RestoredArtifacts{}, nil,
	)
	require.NoError(t, err)
	destConv, err := domain.RestoreConversation(
		destID, "Topic", now, now.Add(4*time.Second),
		[]domain.Message{userMsg, doneReply},
	)
	require.NoError(t, err)

	stats, err := domain.NewReplyStats("gpt-a", "main", 128000, []domain.ReplyStep{{
		Kind:         domain.StepModel,
		Duration:     2 * time.Second,
		FirstOutput:  200 * time.Millisecond,
		Usage:        domain.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
		UsageKnown:   true,
		FinishReason: "stop",
	}})
	require.NoError(t, err)

	stream := &scriptedReplyStream{events: []conversationapp.ReplyEvent{
		{
			Kind:           conversationapp.ReplyStarted,
			ConversationID: originID,
			MessageID:      replyID,
			UserMessageIDs: []domain.MessageID{userID},
		},
		{Kind: conversationapp.ReplyDelta, ConversationID: originID, MessageID: replyID, Delta: "pre"},
		{
			Kind:                 conversationapp.ReplyConversationCreated,
			ConversationID:       destID,
			MessageID:            replyID,
			UserMessageIDs:       []domain.MessageID{userID},
			OriginConversationID: originID,
			OriginDeleted:        true,
			Title:                "Topic",
			Exchange:             []domain.Message{userMsg, snapshotReply},
		},
		{Kind: conversationapp.ReplyReasoning, ConversationID: destID, MessageID: replyID, Reasoning: "thinking"},
		{
			Kind:           conversationapp.ReplyToolCall,
			ConversationID: destID,
			MessageID:      replyID,
			ToolCall: &domain.ToolCallRecord{
				ID:        "call_1",
				Name:      "create_conversation",
				Arguments: `{"title":"Topic"}`,
				Result:    `{"conversationId":"conv_next","title":"Topic"}`,
				Status:    domain.ToolCallCompleted,
				Duration:  250 * time.Millisecond,
			},
		},
		{Kind: conversationapp.ReplyDelta, ConversationID: destID, MessageID: replyID, Delta: "post"},
		{
			Kind:           conversationapp.ReplyDone,
			ConversationID: destID,
			MessageID:      replyID,
			Text:           "partial and more",
			Stats:          stats,
		},
	}}
	backend := &fakeChatBackend{
		conversations: map[domain.ConversationID]domain.Conversation{destID: *destConv},
		stream:        stream,
	}
	costs := &recordingMessageCosts{
		byConv: map[string]map[string]usagedomain.MessageCost{
			string(destID): {
				string(replyID): {
					Micros: 1234,
					Breakdown: usagedomain.CostBreakdown{
						InputMicros:  1000,
						OutputMicros: 234,
					},
				},
			},
		},
	}
	emitter := &fakeEmitter{}
	svc := ui.NewChatService(backend, emitter, ui.WithMessageCosts(costs))

	gotID, err := svc.SendMessage(string(originID), "hello")
	require.NoError(t, err)
	require.Equal(t, string(replyID), gotID)
	require.Eventually(t, func() bool { return len(emitter.snapshot()) == 6 }, time.Second, 10*time.Millisecond)

	events := emitter.snapshot()
	require.Equal(t, ui.EventReplyDelta, events[0].Name)
	pre := events[0].Data.(ui.ReplyDeltaPayload)
	require.Equal(t, string(originID), pre.ConversationID)
	require.Equal(t, "pre", pre.Delta)

	require.Equal(t, ui.EventConversationCreated, events[1].Name)
	created := events[1].Data.(ui.ConversationCreatedPayload)
	require.Equal(t, string(destID), created.ConversationID)
	require.Equal(t, "Topic", created.Title)
	require.Equal(t, string(replyID), created.MessageID)
	require.Equal(t, []string{string(userID)}, created.UserMessageIDs)
	require.Equal(t, string(originID), created.OriginConversationID)
	require.True(t, created.OriginDeleted)
	require.Len(t, created.Messages, 2)
	require.Equal(t, ui.Message{
		ID:        string(userID),
		Role:      "user",
		Content:   "hello",
		ToolCalls: []ui.MessageToolCall{},
		Status:    "completed",
		CreatedAt: now,
		UpdatedAt: now,
	}, created.Messages[0])
	require.Equal(t, ui.Message{
		ID:        string(replyID),
		Role:      "assistant",
		Content:   "partial",
		Reasoning: "thinking",
		ToolCalls: []ui.MessageToolCall{{
			ID:         "call_1",
			Name:       "create_conversation",
			Arguments:  `{"title":"Topic"}`,
			Result:     `{"conversationId":"conv_next","title":"Topic"}`,
			Status:     "completed",
			DurationMs: 250,
		}},
		Status:    "streaming",
		CreatedAt: now.Add(time.Second),
		UpdatedAt: now.Add(2 * time.Second),
	}, created.Messages[1])

	payload, err := json.Marshal(created)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"conversationId":"`+string(destID)+`",
		"title":"Topic",
		"messageId":"`+string(replyID)+`",
		"userMessageIds":["`+string(userID)+`"],
		"originConversationId":"`+string(originID)+`",
		"originDeleted":true,
		"messages":[
			{
				"id":"`+string(userID)+`",
				"role":"user",
				"content":"hello",
				"toolCalls":[],
				"status":"completed",
				"createdAt":"`+now.Format(time.RFC3339)+`",
				"updatedAt":"`+now.Format(time.RFC3339)+`",
				"stats":null
			},
			{
				"id":"`+string(replyID)+`",
				"role":"assistant",
				"content":"partial",
				"reasoning":"thinking",
				"toolCalls":[{
					"id":"call_1",
					"name":"create_conversation",
					"arguments":"{\"title\":\"Topic\"}",
					"result":"{\"conversationId\":\"conv_next\",\"title\":\"Topic\"}",
					"status":"completed",
					"durationMs":250
				}],
				"status":"streaming",
				"createdAt":"`+now.Add(time.Second).Format(time.RFC3339)+`",
				"updatedAt":"`+now.Add(2*time.Second).Format(time.RFC3339)+`",
				"stats":null
			}
		]
	}`, string(payload))

	require.Equal(t, ui.EventReplyReasoning, events[2].Name)
	reasoning := events[2].Data.(ui.ReplyReasoningPayload)
	require.Equal(t, string(destID), reasoning.ConversationID)

	require.Equal(t, ui.EventReplyTool, events[3].Name)
	toolCall := events[3].Data.(ui.ReplyToolCallPayload)
	require.Equal(t, string(destID), toolCall.ConversationID)

	require.Equal(t, ui.EventReplyDelta, events[4].Name)
	post := events[4].Data.(ui.ReplyDeltaPayload)
	require.Equal(t, string(destID), post.ConversationID)
	require.Equal(t, "post", post.Delta)

	require.Equal(t, ui.EventReplyDone, events[5].Name)
	done := events[5].Data.(ui.ReplyDonePayload)
	require.Equal(t, string(destID), done.ConversationID)
	require.Equal(t, string(replyID), done.MessageID)
	require.NotNil(t, done.Stats)
	require.NotNil(t, done.Stats.CostMicros)
	require.Equal(t, int64(1234), *done.Stats.CostMicros)
	require.NotNil(t, done.Stats.CostBreakdown)
	require.Equal(t, int64(1000), *done.Stats.CostBreakdown.InputMicros)
	require.Equal(t, int64(234), *done.Stats.CostBreakdown.OutputMicros)
	require.Equal(t, int64(2000), done.Stats.WallMs)
	require.Equal(t, []string{string(destID)}, costs.snapshot())
}

func TestChatServicePumpTransportErrorUsesCurrentOwner(t *testing.T) {
	originID, err := domain.NewConversationID()
	require.NoError(t, err)
	destID, err := domain.NewConversationID()
	require.NoError(t, err)
	replyID, err := domain.NewMessageID()
	require.NoError(t, err)

	tests := []struct {
		name        string
		events      []conversationapp.ReplyEvent
		wantOwnerID domain.ConversationID
	}{
		{
			name: "before move uses origin",
			events: []conversationapp.ReplyEvent{
				{Kind: conversationapp.ReplyStarted, ConversationID: originID, MessageID: replyID},
			},
			wantOwnerID: originID,
		},
		{
			name: "after move uses destination",
			events: []conversationapp.ReplyEvent{
				{Kind: conversationapp.ReplyStarted, ConversationID: originID, MessageID: replyID},
				{
					Kind:                 conversationapp.ReplyConversationCreated,
					ConversationID:       destID,
					MessageID:            replyID,
					OriginConversationID: originID,
					Title:                "Topic",
				},
			},
			wantOwnerID: destID,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stream := &errorReplyStream{
				events: tc.events,
				err:    errors.New("transport broke"),
			}
			backend := &fakeChatBackend{
				conversations: map[domain.ConversationID]domain.Conversation{},
				stream:        stream,
			}
			emitter := &fakeEmitter{}
			svc := ui.NewChatService(backend, emitter)

			_, err := svc.SendMessage(string(originID), "hello")
			require.NoError(t, err)
			require.Eventually(t, func() bool {
				for _, ev := range emitter.snapshot() {
					if ev.Name == ui.EventReplyFailed {
						return true
					}
				}
				return false
			}, time.Second, 10*time.Millisecond)

			var failed ui.ReplyFailedPayload
			for _, ev := range emitter.snapshot() {
				if ev.Name == ui.EventReplyFailed {
					failed = ev.Data.(ui.ReplyFailedPayload)
				}
			}
			require.Equal(t, string(tc.wantOwnerID), failed.ConversationID)
			require.Equal(t, "transport broke", failed.Error)
		})
	}
}

func TestChatServiceCancelReply(t *testing.T) {
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}}
	svc := ui.NewChatService(backend, &fakeEmitter{})
	originID, err := domain.NewConversationID()
	require.NoError(t, err)
	replyID, err := domain.NewMessageID()
	require.NoError(t, err)

	require.NoError(t, svc.CancelReply(string(originID), string(replyID)))
	require.Equal(t, []cancelledReplyCall{{
		conversationID: originID,
		messageID:      replyID,
	}}, backend.cancelledReplies)

	require.ErrorContains(t, svc.CancelReply("bogus", string(replyID)), "ui: cancel reply")
	require.ErrorContains(t, svc.CancelReply(string(originID), "bogus"), "ui: cancel reply")
	require.Len(t, backend.cancelledReplies, 1)

	boom := errors.New("boom")
	backend.cancelReplyErr = boom
	err = svc.CancelReply(string(originID), string(replyID))
	require.ErrorIs(t, err, boom)
	require.ErrorContains(t, err, "ui: cancel reply "+string(replyID))
}
