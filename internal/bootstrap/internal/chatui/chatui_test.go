package chatui

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
)

type fakeCommands struct {
	text      string
	sentID    convdomain.MessageID
	sendErr   error
	cancelID  convdomain.MessageID
	cancelErr error
}

func (f *fakeCommands) SendText(_ context.Context, text string) (convdomain.MessageID, error) {
	f.text = text
	return f.sentID, f.sendErr
}

func (f *fakeCommands) CancelReply(_ context.Context, replyID convdomain.MessageID) error {
	f.cancelID = replyID
	return f.cancelErr
}

type fakeReader struct {
	query convports.HistoryPageQuery
	page  convports.HistoryPage
	err   error
	stats *convdomain.ReplyStats
}

func (f *fakeReader) GetHistory(
	_ context.Context,
	query convports.HistoryPageQuery,
) (convports.HistoryPage, error) {
	f.query = query
	return f.page, f.err
}

func (f *fakeReader) LatestAssistantStats(context.Context) (*convdomain.ReplyStats, error) {
	return f.stats, f.err
}

func TestBackendDelegatesCommandsAndReads(t *testing.T) {
	ctx := context.Background()
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	commands := &fakeCommands{sentID: id}
	stats := &convdomain.ReplyStats{}
	reader := &fakeReader{
		page:  convports.HistoryPage{Messages: []convports.HistoryMessage{}},
		stats: stats,
	}
	backend := NewBackend(commands, reader)

	gotID, err := backend.SendMessage(ctx, "hello")
	require.NoError(t, err)
	require.Equal(t, id, gotID)
	require.Equal(t, "hello", commands.text)

	require.NoError(t, backend.CancelReply(ctx, id))
	require.Equal(t, id, commands.cancelID)

	query := convports.HistoryPageQuery{Limit: 5}
	page, err := backend.GetHistory(ctx, query)
	require.NoError(t, err)
	require.Equal(t, reader.page, page)
	require.Equal(t, query, reader.query)

	gotStats, err := backend.LatestAssistantStats(ctx)
	require.NoError(t, err)
	require.Same(t, stats, gotStats)

	sendErr := errors.New("send failed")
	commands.sendErr = sendErr
	_, err = backend.SendMessage(ctx, "x")
	require.ErrorIs(t, err, sendErr)
}

type fakeSink struct {
	events []conversationapp.ReplyEvent
}

func (s *fakeSink) EmitReplyEvent(ev conversationapp.ReplyEvent) {
	s.events = append(s.events, ev)
}

func TestSubscriberForwardsRawEventsAndIgnoresSettlement(t *testing.T) {
	sink := &fakeSink{}
	subscriber := NewSubscriber(sink)
	event := conversationapp.ReplyEvent{
		Kind:      conversationapp.ReplyDelta,
		MessageID: "msg_1",
		Delta:     "hi",
	}
	subscriber.HandleReplyEvent(event, true, 7)
	subscriber.HandleReplySettled("msg_1", errors.New("done"))

	require.Len(t, sink.events, 1)
	require.Equal(t, event, sink.events[0])

	empty := NewSubscriber(nil)
	empty.HandleReplyEvent(event, false, 1)
	empty.HandleReplySettled("msg_1", nil)
}
