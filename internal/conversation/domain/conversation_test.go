package domain_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
)

var testNow = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func mustConversationID(t *testing.T) domain.ConversationID {
	t.Helper()
	id, err := domain.NewConversationID()
	require.NoError(t, err)
	return id
}

func mustMessageID(t *testing.T) domain.MessageID {
	t.Helper()
	id, err := domain.NewMessageID()
	require.NoError(t, err)
	return id
}

func newTestConversation(t *testing.T) *domain.Conversation {
	t.Helper()
	conv, err := domain.NewConversation(mustConversationID(t), "Test chat", testNow)
	require.NoError(t, err)
	return conv
}

func TestNewConversation(t *testing.T) {
	tests := []struct {
		name    string
		title   string
		wantErr error
	}{
		{name: "valid title", title: "Hello", wantErr: nil},
		{name: "title with spaces trimmed", title: "  Hello  ", wantErr: nil},
		{name: "empty title", title: "   ", wantErr: domain.ErrInvalidTitle},
		{name: "title too long", title: repeat("a", 201), wantErr: domain.ErrInvalidTitle},
		{name: "title exactly 200 chars", title: repeat("a", 200), wantErr: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			conv, err := domain.NewConversation(mustConversationID(t), tc.title, testNow)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, strings.TrimSpace(tc.title), conv.Title())
			require.Equal(t, testNow, conv.CreatedAt())
			require.Equal(t, testNow, conv.UpdatedAt())
			require.Empty(t, conv.Messages())
		})
	}

	t.Run("invalid conversation id rejected", func(t *testing.T) {
		_, err := domain.NewConversation(domain.ConversationID("bad-id"), "x", testNow)
		require.Error(t, err)
	})

	t.Run("creation event emitted", func(t *testing.T) {
		conv := newTestConversation(t)
		events := conv.PullEvents()
		require.Len(t, events, 1)
		created, ok := events[0].(domain.ConversationCreated)
		require.True(t, ok)
		require.Equal(t, conv.ID(), created.ConversationID)
		require.Empty(t, conv.PullEvents())
	})
}

func TestConversationMessageFlow(t *testing.T) {
	t.Run("user message stored completed", func(t *testing.T) {
		conv := newTestConversation(t)
		id := mustMessageID(t)
		msg, err := conv.AppendUserMessage(id, "  hi  ", testNow)
		require.NoError(t, err)
		require.Equal(t, domain.RoleUser, msg.Role())
		require.Equal(t, domain.MessageCompleted, msg.Status())
		require.Equal(t, "hi", msg.Text())

		messages := conv.Messages()
		require.Len(t, messages, 1)
		require.Equal(t, id, messages[0].ID())

		events := conv.PullEvents()
		require.Len(t, events, 2)
		added, ok := events[1].(domain.UserMessageAdded)
		require.True(t, ok)
		require.Equal(t, "hi", added.Text)
	})

	t.Run("empty user message rejected", func(t *testing.T) {
		conv := newTestConversation(t)
		_, err := conv.AppendUserMessage(mustMessageID(t), "   ", testNow)
		require.ErrorIs(t, err, domain.ErrEmptyMessage)
		require.Empty(t, conv.Messages())
	})

	t.Run("full assistant lifecycle", func(t *testing.T) {
		conv := newTestConversation(t)
		replyID := mustMessageID(t)

		_, err := conv.BeginAssistantReply(replyID, testNow)
		require.NoError(t, err)
		require.Equal(t, domain.MessagePending, conv.Messages()[0].Status())

		require.NoError(t, conv.StartAssistantStreaming(replyID, testNow))
		require.Equal(t, domain.MessageStreaming, conv.Messages()[0].Status())

		require.NoError(t, conv.AppendAssistantDelta(replyID, "Hello", testNow))
		require.NoError(t, conv.AppendAssistantDelta(replyID, "", testNow))
		require.NoError(t, conv.AppendAssistantDelta(replyID, " world", testNow))
		require.Equal(t, "Hello world", conv.Messages()[0].Text())

		require.NoError(t, conv.CompleteAssistantReply(replyID, testNow, nil))
		require.Equal(t, domain.MessageCompleted, conv.Messages()[0].Status())

		events := conv.PullEvents()
		require.Len(t, events, 3)
		completed, ok := events[2].(domain.AssistantReplyCompleted)
		require.True(t, ok)
		require.Equal(t, "Hello world", completed.Text)
	})

	t.Run("second generation blocked while active", func(t *testing.T) {
		conv := newTestConversation(t)
		_, err := conv.BeginAssistantReply(mustMessageID(t), testNow)
		require.NoError(t, err)

		_, err = conv.BeginAssistantReply(mustMessageID(t), testNow)
		require.ErrorIs(t, err, domain.ErrGenerationInProgress)
	})

	t.Run("delta requires streaming state", func(t *testing.T) {
		conv := newTestConversation(t)
		replyID := mustMessageID(t)
		_, err := conv.BeginAssistantReply(replyID, testNow)
		require.NoError(t, err)

		err = conv.AppendAssistantDelta(replyID, "x", testNow)
		require.ErrorIs(t, err, domain.ErrInvalidMessageState)
	})

	t.Run("complete and fail from completed forbidden", func(t *testing.T) {
		conv := newTestConversation(t)
		replyID := mustMessageID(t)
		_, err := conv.BeginAssistantReply(replyID, testNow)
		require.NoError(t, err)
		require.NoError(t, conv.StartAssistantStreaming(replyID, testNow))
		require.NoError(t, conv.CompleteAssistantReply(replyID, testNow, nil))

		require.ErrorIs(t, conv.FailAssistantReply(replyID, "boom", testNow, nil), domain.ErrInvalidMessageState)
		require.ErrorIs(t, conv.CancelAssistantReply(replyID, testNow, nil), domain.ErrInvalidMessageState)
	})

	t.Run("fail keeps reason in event", func(t *testing.T) {
		conv := newTestConversation(t)
		replyID := mustMessageID(t)
		_, err := conv.BeginAssistantReply(replyID, testNow)
		require.NoError(t, err)
		require.NoError(t, conv.StartAssistantStreaming(replyID, testNow))
		require.NoError(t, conv.FailAssistantReply(replyID, "provider down", testNow, nil))
		require.Equal(t, domain.MessageFailed, conv.Messages()[0].Status())

		events := conv.PullEvents()
		failed, ok := events[len(events)-1].(domain.AssistantReplyFailed)
		require.True(t, ok)
		require.Equal(t, "provider down", failed.Reason)
	})

	t.Run("fail from pending frees the generation slot", func(t *testing.T) {
		conv := newTestConversation(t)
		replyID := mustMessageID(t)
		_, err := conv.BeginAssistantReply(replyID, testNow)
		require.NoError(t, err)
		require.NoError(t, conv.FailAssistantReply(replyID, "interrupted by restart", testNow, nil))
		require.Equal(t, domain.MessageFailed, conv.Messages()[0].Status())

		events := conv.PullEvents()
		failed, ok := events[len(events)-1].(domain.AssistantReplyFailed)
		require.True(t, ok)
		require.Equal(t, "interrupted by restart", failed.Reason)

		require.ErrorIs(t, conv.FailAssistantReply(replyID, "again", testNow, nil), domain.ErrInvalidMessageState)
		require.ErrorIs(t, conv.CancelAssistantReply(replyID, testNow, nil), domain.ErrInvalidMessageState)
		_, err = conv.BeginAssistantReply(mustMessageID(t), testNow)
		require.NoError(t, err)
	})

	t.Run("cancel from pending and streaming", func(t *testing.T) {
		conv := newTestConversation(t)
		replyID := mustMessageID(t)
		_, err := conv.BeginAssistantReply(replyID, testNow)
		require.NoError(t, err)
		require.NoError(t, conv.CancelAssistantReply(replyID, testNow, nil))
		require.Equal(t, domain.MessageCancelled, conv.Messages()[0].Status())

		// After cancel a new generation can start.
		_, err = conv.BeginAssistantReply(mustMessageID(t), testNow)
		require.NoError(t, err)
	})

	t.Run("unknown message id", func(t *testing.T) {
		conv := newTestConversation(t)
		err := conv.CompleteAssistantReply(mustMessageID(t), testNow, nil)
		require.ErrorIs(t, err, domain.ErrMessageNotFound)
	})

	t.Run("updatedAt advances on change", func(t *testing.T) {
		conv := newTestConversation(t)
		later := testNow.Add(time.Hour)
		_, err := conv.AppendUserMessage(mustMessageID(t), "hi", later)
		require.NoError(t, err)
		require.Equal(t, later, conv.UpdatedAt())
	})

	t.Run("messages copy does not mutate aggregate", func(t *testing.T) {
		conv := newTestConversation(t)
		_, err := conv.AppendUserMessage(mustMessageID(t), "hi", testNow)
		require.NoError(t, err)
		messages := conv.Messages()
		messages[0] = domain.Message{}
		require.Equal(t, "hi", conv.Messages()[0].Text())
	})

	t.Run("rename validates title", func(t *testing.T) {
		conv := newTestConversation(t)
		require.NoError(t, conv.Rename("New name", testNow))
		require.Equal(t, "New name", conv.Title())
		require.ErrorIs(t, conv.Rename("  ", testNow), domain.ErrInvalidTitle)
	})
}

func TestConversationAppendAssistantMessage(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		prepare func(t *testing.T, conv *domain.Conversation)
		wantErr error
	}{
		{name: "plain text", text: "Hello"},
		{name: "trimmed text", text: "  Hello  "},
		{name: "empty text", text: "", wantErr: domain.ErrEmptyMessage},
		{name: "whitespace text", text: "   \n\t ", wantErr: domain.ErrEmptyMessage},
		{
			name: "pending generation active",
			text: "Hello",
			prepare: func(t *testing.T, conv *domain.Conversation) {
				_, err := conv.BeginAssistantReply(mustMessageID(t), testNow)
				require.NoError(t, err)
			},
			wantErr: domain.ErrGenerationInProgress,
		},
		{
			name: "streaming generation active",
			text: "Hello",
			prepare: func(t *testing.T, conv *domain.Conversation) {
				id := mustMessageID(t)
				_, err := conv.BeginAssistantReply(id, testNow)
				require.NoError(t, err)
				require.NoError(t, conv.StartAssistantStreaming(id, testNow))
			},
			wantErr: domain.ErrGenerationInProgress,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			conv := newTestConversation(t)
			conv.PullEvents()
			if tc.prepare != nil {
				tc.prepare(t, conv)
				conv.PullEvents()
			}
			before := len(conv.Messages())
			later := testNow.Add(time.Hour)

			id := mustMessageID(t)
			msg, err := conv.AppendAssistantMessage(id, tc.text, later)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Len(t, conv.Messages(), before)
				require.True(t, conv.UpdatedAt().Equal(testNow))
				require.Empty(t, conv.PullEvents())
				return
			}
			require.NoError(t, err)
			want := strings.TrimSpace(tc.text)
			require.Equal(t, id, msg.ID())
			require.Equal(t, domain.RoleAssistant, msg.Role())
			require.Equal(t, want, msg.Text())
			require.Equal(t, domain.MessageCompleted, msg.Status())
			require.True(t, msg.CreatedAt().Equal(later))
			require.True(t, msg.UpdatedAt().Equal(later))
			require.True(t, conv.UpdatedAt().Equal(later))
			require.Len(t, conv.Messages(), before+1)

			events := conv.PullEvents()
			require.Len(t, events, 1)
			completed, ok := events[0].(domain.AssistantReplyCompleted)
			require.True(t, ok)
			require.Equal(t, conv.ID(), completed.ConversationID)
			require.Equal(t, id, completed.MessageID)
			require.Equal(t, want, completed.Text)
			require.True(t, completed.OccurredAt.Equal(later))
		})
	}

	t.Run("invalid message id rejected", func(t *testing.T) {
		conv := newTestConversation(t)
		conv.PullEvents()
		_, err := conv.AppendAssistantMessage(domain.MessageID("bad-id"), "Hello", testNow)
		require.Error(t, err)
		require.Empty(t, conv.Messages())
		require.Empty(t, conv.PullEvents())
	})

	t.Run("allowed after completed reply", func(t *testing.T) {
		conv := newTestConversation(t)
		conv.PullEvents()
		replyID := mustMessageID(t)
		_, err := conv.BeginAssistantReply(replyID, testNow)
		require.NoError(t, err)
		require.NoError(t, conv.StartAssistantStreaming(replyID, testNow))
		require.NoError(t, conv.CompleteAssistantReply(replyID, testNow, nil))
		conv.PullEvents()

		msg, err := conv.AppendAssistantMessage(mustMessageID(t), "retort", testNow.Add(time.Minute))
		require.NoError(t, err)
		require.Equal(t, domain.MessageCompleted, msg.Status())
		require.Len(t, conv.Messages(), 2)
	})
}

func TestRestoreConversation(t *testing.T) {
	t.Run("restores without events", func(t *testing.T) {
		msgID := mustMessageID(t)
		msg, err := domain.RestoreMessage(msgID, domain.RoleUser, "hi", domain.MessageCompleted, testNow, testNow, domain.RestoredArtifacts{}, nil)
		require.NoError(t, err)

		conv, err := domain.RestoreConversation(mustConversationID(t), "Restored", testNow, testNow, []domain.Message{msg})
		require.NoError(t, err)
		require.Equal(t, "Restored", conv.Title())
		require.Len(t, conv.Messages(), 1)
		require.Empty(t, conv.PullEvents())
	})

	t.Run("two active generations rejected", func(t *testing.T) {
		id := mustMessageID(t)
		first, err := domain.RestoreMessage(id, domain.RoleAssistant, "", domain.MessagePending, testNow, testNow, domain.RestoredArtifacts{}, nil)
		require.NoError(t, err)
		second, err := domain.RestoreMessage(mustMessageID(t), domain.RoleAssistant, "", domain.MessageStreaming, testNow, testNow, domain.RestoredArtifacts{}, nil)
		require.NoError(t, err)

		_, err = domain.RestoreConversation(mustConversationID(t), "x", testNow, testNow, []domain.Message{first, second})
		require.ErrorIs(t, err, domain.ErrGenerationInProgress)
	})

	t.Run("invalid title rejected", func(t *testing.T) {
		_, err := domain.RestoreConversation(mustConversationID(t), " ", testNow, testNow, nil)
		require.ErrorIs(t, err, domain.ErrInvalidTitle)
	})

	t.Run("restore message validates role and status", func(t *testing.T) {
		tests := []struct {
			name    string
			role    domain.Role
			status  domain.MessageStatus
			wantErr bool
		}{
			{name: "valid", role: domain.RoleAssistant, status: domain.MessageStreaming},
			{name: "tool role rejected", role: domain.RoleTool, status: domain.MessageCompleted, wantErr: true},
			{name: "unknown role", role: domain.Role("weird"), status: domain.MessageCompleted, wantErr: true},
			{name: "unknown status", role: domain.RoleUser, status: domain.MessageStatus("weird"), wantErr: true},
			{name: "active user message", role: domain.RoleUser, status: domain.MessagePending, wantErr: true},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, err := domain.RestoreMessage(mustMessageID(t), tc.role, "", tc.status, testNow, testNow, domain.RestoredArtifacts{}, nil)
				if tc.wantErr {
					require.Error(t, err)
					return
				}
				require.NoError(t, err)
			})
		}
	})
}

func repeat(s string, n int) string {
	out := make([]rune, 0, n)
	for range n {
		out = append(out, []rune(s)...)
	}
	return string(out)
}
