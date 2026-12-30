package turns

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

type fakeAppender struct {
	mu     sync.Mutex
	calls  int
	texts  [][]string
	ids    []convdomain.MessageID
	err    error
	fn     func(ctx context.Context, texts []string) ([]convdomain.MessageID, error)
	passed context.Context
}

func (a *fakeAppender) AppendUserMessages(
	ctx context.Context,
	texts []string,
) ([]convdomain.MessageID, error) {
	a.mu.Lock()
	a.calls++
	a.texts = append(a.texts, append([]string(nil), texts...))
	a.passed = ctx
	fn := a.fn
	ids := append([]convdomain.MessageID(nil), a.ids...)
	err := a.err
	a.mu.Unlock()
	if fn != nil {
		return fn(ctx, texts)
	}
	return ids, err
}

func (a *fakeAppender) callCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}

func (a *fakeAppender) snapshot() (int, [][]string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls, append([][]string(nil), a.texts...)
}

func TestCoordinatorAppendWaitsForPreviousPumpAndReturnsIDs(t *testing.T) {
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	user1, err := convdomain.NewMessageID()
	require.NoError(t, err)
	user2, err := convdomain.NewMessageID()
	require.NoError(t, err)
	stream := newStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id},
		{Kind: conversationapp.ReplyDone, MessageID: id, Text: "ok"},
	}, nil)
	stream.gateAt = 2
	stream.gate = make(chan struct{})
	stream.entered = make(chan struct{})
	starter := &fakeStarter{replies: []streamReply{{stream: stream}}}
	ui := &recordingSubscriber{}
	appender := &fakeAppender{ids: []convdomain.MessageID{user1, user2}}
	coord := NewWithAppender(starter, &fakeCanceller{}, appender, nil, ui)

	_, err = coord.SendText(context.Background(), "first")
	require.NoError(t, err)
	select {
	case <-stream.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("pump did not reach gate")
	}

	type result struct {
		ids []convdomain.MessageID
		err error
	}
	done := make(chan result, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		ids, appendErr := coord.AppendUserMessages(ctx, []string{"pending", "current"})
		done <- result{ids: ids, err: appendErr}
	}()

	time.Sleep(20 * time.Millisecond)
	require.Zero(t, appender.callCount(), "append must wait for the previous pump")
	close(stream.gate)

	var got result
	select {
	case got = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("append did not finish after pump drained")
	}
	require.NoError(t, got.err)
	require.Equal(t, []convdomain.MessageID{user1, user2}, got.ids)
	calls, texts := appender.snapshot()
	require.Equal(t, 1, calls)
	require.Equal(t, [][]string{{"pending", "current"}}, texts)

	events, settlements := ui.snapshot()
	require.Len(t, events, 2, "append must not emit reply events")
	require.Equal(t, conversationapp.ReplyStarted, events[0].ev.Kind)
	require.Equal(t, conversationapp.ReplyDone, events[1].ev.Kind)
	require.Len(t, settlements, 1)
}

func TestCoordinatorAppendContextCancellationAndErrors(t *testing.T) {
	t.Run("canceled before admission", func(t *testing.T) {
		appender := &fakeAppender{}
		coord := NewWithAppender(&fakeStarter{}, &fakeCanceller{}, appender, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := coord.AppendUserMessages(ctx, []string{"x"})
		require.ErrorIs(t, err, context.Canceled)
		require.Zero(t, appender.callCount())
	})

	t.Run("canceled while waiting for pump", func(t *testing.T) {
		id, idErr := convdomain.NewMessageID()
		require.NoError(t, idErr)
		stream := newStream([]conversationapp.ReplyEvent{
			{Kind: conversationapp.ReplyStarted, MessageID: id},
		}, nil)
		stream.gateAt = 2
		stream.gate = make(chan struct{})
		stream.entered = make(chan struct{})
		starter := &fakeStarter{replies: []streamReply{{stream: stream}}}
		appender := &fakeAppender{}
		coord := NewWithAppender(starter, &fakeCanceller{}, appender, nil)
		_, err := coord.SendText(context.Background(), "first")
		require.NoError(t, err)
		select {
		case <-stream.entered:
		case <-time.After(2 * time.Second):
			t.Fatal("pump did not reach gate")
		}

		ctx, cancel := context.WithCancel(context.Background())
		resultErr := make(chan error, 1)
		go func() {
			_, appendErr := coord.AppendUserMessages(ctx, []string{"x"})
			resultErr <- appendErr
		}()
		time.Sleep(20 * time.Millisecond)
		require.Zero(t, appender.callCount())
		cancel()
		select {
		case appendErr := <-resultErr:
			require.ErrorIs(t, appendErr, context.Canceled)
		case <-time.After(2 * time.Second):
			t.Fatal("append did not return on cancellation")
		}
		require.Zero(t, appender.callCount())
		close(stream.gate)
	})

	t.Run("appender error propagates", func(t *testing.T) {
		boom := errors.New("append failed")
		appender := &fakeAppender{err: boom}
		coord := NewWithAppender(&fakeStarter{}, &fakeCanceller{}, appender, nil)
		_, err := coord.AppendUserMessages(context.Background(), []string{"x"})
		require.ErrorIs(t, err, boom)
		calls, texts := appender.snapshot()
		require.Equal(t, 1, calls)
		require.Equal(t, [][]string{{"x"}}, texts)
	})

	t.Run("missing appender", func(t *testing.T) {
		coord := New(&fakeStarter{}, &fakeCanceller{}, nil)
		_, err := coord.AppendUserMessages(context.Background(), []string{"x"})
		require.ErrorContains(t, err, "no user message appender")
	})
}

func TestCoordinatorAppendSerializesWithTurnAdmission(t *testing.T) {
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	userID, err := convdomain.NewMessageID()
	require.NoError(t, err)
	stream := newStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id},
		{Kind: conversationapp.ReplyDone, MessageID: id, Text: "ok"},
	}, nil)
	starter := &fakeStarter{replies: []streamReply{{stream: stream}}}
	appender := &fakeAppender{ids: []convdomain.MessageID{userID}}
	appendEntered := make(chan struct{})
	appendRelease := make(chan struct{})
	var once sync.Once
	appender.fn = func(context.Context, []string) ([]convdomain.MessageID, error) {
		once.Do(func() { close(appendEntered) })
		<-appendRelease
		return []convdomain.MessageID{userID}, nil
	}
	ui := &recordingSubscriber{}
	coord := NewWithAppender(starter, &fakeCanceller{}, appender, nil, ui)

	appendDone := make(chan error, 1)
	go func() {
		_, appendErr := coord.AppendUserMessages(context.Background(), []string{"silent"})
		appendDone <- appendErr
	}()
	select {
	case <-appendEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("append did not enter")
	}

	var sent atomic.Bool
	sendDone := make(chan error, 1)
	go func() {
		_, sendErr := coord.SendText(context.Background(), "typed")
		sent.Store(true)
		sendDone <- sendErr
	}()
	time.Sleep(20 * time.Millisecond)
	require.Empty(t, starter.requestSnapshot(), "turn admission must wait for append")
	events, _ := ui.snapshot()
	require.Empty(t, events)

	close(appendRelease)
	require.NoError(t, <-appendDone)
	require.NoError(t, <-sendDone)
	require.True(t, sent.Load())
	require.Len(t, starter.requestSnapshot(), 1)
}
