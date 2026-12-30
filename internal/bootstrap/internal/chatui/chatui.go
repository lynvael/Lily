// Package chatui adapts turn commands, conversation reads and reply events to
// the UI chat contracts.
package chatui

import (
	"context"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/ui"
)

// TurnCommands is the narrow command surface used to send and cancel turns.
type TurnCommands interface {
	SendText(ctx context.Context, text string) (convdomain.MessageID, error)
	CancelReply(ctx context.Context, replyID convdomain.MessageID) error
}

// ConversationReader is the narrow dialogue read surface used by chat UI.
type ConversationReader interface {
	GetHistory(ctx context.Context, query convports.HistoryPageQuery) (convports.HistoryPage, error)
	LatestAssistantStats(ctx context.Context) (*convdomain.ReplyStats, error)
}

// Backend adapts turn commands and conversation reads to ui.ChatBackend.
type Backend struct {
	turns         TurnCommands
	conversations ConversationReader
}

var _ ui.ChatBackend = (*Backend)(nil)

// NewBackend creates the UI chat backend over commands and conversation reads.
func NewBackend(turns TurnCommands, conversations ConversationReader) *Backend {
	return &Backend{turns: turns, conversations: conversations}
}

func (b *Backend) SendMessage(ctx context.Context, text string) (convdomain.MessageID, error) {
	return b.turns.SendText(ctx, text)
}

func (b *Backend) GetHistory(
	ctx context.Context,
	query convports.HistoryPageQuery,
) (convports.HistoryPage, error) {
	return b.conversations.GetHistory(ctx, query)
}

func (b *Backend) CancelReply(ctx context.Context, replyID convdomain.MessageID) error {
	return b.turns.CancelReply(ctx, replyID)
}

func (b *Backend) LatestAssistantStats(ctx context.Context) (*convdomain.ReplyStats, error) {
	return b.conversations.LatestAssistantStats(ctx)
}

// ReplySink receives raw conversation reply events for the UI sink.
type ReplySink interface {
	EmitReplyEvent(ev conversationapp.ReplyEvent)
}

// Subscriber forwards turn events and settlement to the UI reply sink.
type Subscriber struct {
	sink ReplySink
}

// NewSubscriber creates the UI reply subscriber.
func NewSubscriber(sink ReplySink) *Subscriber {
	return &Subscriber{sink: sink}
}

func (s *Subscriber) HandleReplyEvent(
	ev conversationapp.ReplyEvent,
	_ bool,
	_ uint64,
) {
	if s.sink != nil {
		s.sink.EmitReplyEvent(ev)
	}
}

func (s *Subscriber) HandleReplySettled(string, error) {}
