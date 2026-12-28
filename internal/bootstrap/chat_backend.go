package bootstrap

import (
	"context"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	lilyapp "github.com/lynvael/Lily/internal/lily/app"
	"github.com/lynvael/Lily/internal/ui"
)

// chatBackend adapts conversation/app and lily/app to ui.ChatBackend:
// history, CRUD, cancellation and shutdown stay direct on conversation, while
// sending messages uses the shared Lily entry with single text normalized to a
// batch.
type chatBackend struct {
	conversations *conversationapp.Service
	lily          *lilyapp.Service[conversationapp.ReplyStream]
}

var _ ui.ChatBackend = (*chatBackend)(nil)

func newChatBackend(
	conversations *conversationapp.Service,
	lily *lilyapp.Service[conversationapp.ReplyStream],
) *chatBackend {
	return &chatBackend{conversations: conversations, lily: lily}
}

func (b *chatBackend) CreateConversation(ctx context.Context, title string) (convdomain.Conversation, error) {
	return b.conversations.CreateConversation(ctx, title)
}

func (b *chatBackend) SendMessage(
	ctx context.Context,
	cmd conversationapp.SendMessageCommand,
) (conversationapp.ReplyStream, error) {
	return b.lily.SendMessages(ctx, lilyapp.SendMessagesCommand{
		ConversationID: string(cmd.ConversationID),
		Texts:          []string{cmd.Text},
	})
}

func (b *chatBackend) GetConversation(
	ctx context.Context,
	id convdomain.ConversationID,
) (convdomain.Conversation, error) {
	return b.conversations.GetConversation(ctx, id)
}

func (b *chatBackend) ListConversations(ctx context.Context) ([]convports.ConversationSummary, error) {
	return b.conversations.ListConversations(ctx)
}

func (b *chatBackend) RenameConversation(
	ctx context.Context,
	id convdomain.ConversationID,
	title string,
) error {
	return b.conversations.RenameConversation(ctx, id, title)
}

func (b *chatBackend) DeleteConversation(ctx context.Context, id convdomain.ConversationID) error {
	return b.conversations.DeleteConversation(ctx, id)
}

func (b *chatBackend) CancelGeneration(ctx context.Context, id convdomain.ConversationID) error {
	return b.conversations.CancelGeneration(ctx, id)
}

func (b *chatBackend) CancelReply(
	ctx context.Context,
	conversationID convdomain.ConversationID,
	expectedReplyID convdomain.MessageID,
) error {
	return b.conversations.CancelReply(ctx, conversationID, expectedReplyID)
}
