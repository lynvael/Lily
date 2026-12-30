package bootstrap

import (
	"context"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/ui"
)

// chatBackend adapts the shared turn coordinator and dialogue history to
// ui.ChatBackend.
type chatBackend struct {
	coordinator *turnCoordinator
}

var _ ui.ChatBackend = (*chatBackend)(nil)

func newChatBackend(coordinator *turnCoordinator) *chatBackend {
	return &chatBackend{coordinator: coordinator}
}

func (b *chatBackend) SendMessage(ctx context.Context, text string) (convdomain.MessageID, error) {
	return b.coordinator.SendText(ctx, text)
}

func (b *chatBackend) GetHistory(
	ctx context.Context,
	query convports.HistoryPageQuery,
) (convports.HistoryPage, error) {
	return b.coordinator.GetHistory(ctx, query)
}

func (b *chatBackend) CancelReply(ctx context.Context, replyID convdomain.MessageID) error {
	return b.coordinator.CancelReply(ctx, replyID)
}

func (b *chatBackend) LatestAssistantStats(ctx context.Context) (*convdomain.ReplyStats, error) {
	return b.coordinator.LatestAssistantStats(ctx)
}
