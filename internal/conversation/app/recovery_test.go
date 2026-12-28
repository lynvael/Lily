package app_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

type eventRecordingStore struct {
	*fakeStore
	mu     sync.Mutex
	failed []domain.AssistantReplyFailed
}

func (s *eventRecordingStore) Save(ctx context.Context, c *domain.Conversation) error {
	for _, ev := range c.PullEvents() {
		if failed, ok := ev.(domain.AssistantReplyFailed); ok {
			s.mu.Lock()
			s.failed = append(s.failed, failed)
			s.mu.Unlock()
		}
	}
	return s.fakeStore.Save(ctx, c)
}

func (s *eventRecordingStore) failedEvents() []domain.AssistantReplyFailed {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.AssistantReplyFailed, len(s.failed))
	copy(out, s.failed)
	return out
}

func resetFailedEvents(s *eventRecordingStore) {
	s.mu.Lock()
	s.failed = nil
	s.mu.Unlock()
}

func seedConversation(t *testing.T, store *fakeStore, title, stage string) (domain.ConversationID, domain.MessageID) {
	t.Helper()
	id, err := domain.NewConversationID()
	require.NoError(t, err)
	conv, err := domain.NewConversation(id, title, fixedTestTime())
	require.NoError(t, err)
	userID, err := domain.NewMessageID()
	require.NoError(t, err)
	_, err = conv.AppendUserMessage(userID, "q "+title, fixedTestTime())
	require.NoError(t, err)
	replyID, err := domain.NewMessageID()
	require.NoError(t, err)
	_, err = conv.BeginAssistantReply(replyID, fixedTestTime())
	require.NoError(t, err)
	switch stage {
	case "pending":
	case "streaming":
		require.NoError(t, conv.StartAssistantStreaming(replyID, fixedTestTime()))
		require.NoError(t, conv.AppendAssistantDelta(replyID, "partial", fixedTestTime()))
	case "completed":
		require.NoError(t, conv.StartAssistantStreaming(replyID, fixedTestTime()))
		require.NoError(t, conv.AppendAssistantDelta(replyID, "full", fixedTestTime()))
		require.NoError(t, conv.CompleteAssistantReply(replyID, fixedTestTime(), nil))
	default:
		t.Fatalf("unknown stage %q", stage)
	}
	require.NoError(t, store.Save(context.Background(), conv))
	return id, replyID
}

func TestRecoverInterruptedGenerations(t *testing.T) {
	store := newFakeStore()
	pendingID, pendingReplyID := seedConversation(t, store, "Pending", "pending")
	streamingID, streamingReplyID := seedConversation(t, store, "Streaming", "streaming")
	completedID, _ := seedConversation(t, store, "Completed", "completed")

	recorder := &eventRecordingStore{fakeStore: store}
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "next", FinishReason: ports.FinishStop}}}, nil
	}}
	svc := app.NewService(
		recorder,
		&fakeChatFactory{model: model},
		staticProfileProvider{profile: testProfile()},
		newTestToolExecutor(nil),
		app.WithClock(fixedTestTime),
	)

	require.NoError(t, svc.RecoverInterruptedGenerations(context.Background()))

	failedEvents := recorder.failedEvents()
	require.Len(t, failedEvents, 2)
	reasons := map[domain.MessageID]string{}
	for _, ev := range failedEvents {
		reasons[ev.MessageID] = ev.Reason
	}
	require.Equal(t, "interrupted by restart", reasons[pendingReplyID])
	require.Equal(t, "interrupted by restart", reasons[streamingReplyID])

	pendingConv, err := store.Get(context.Background(), pendingID)
	require.NoError(t, err)
	require.Equal(t, domain.MessageFailed, pendingConv.Messages()[1].Status())
	require.Empty(t, pendingConv.Messages()[1].Text())

	streamingConv, err := store.Get(context.Background(), streamingID)
	require.NoError(t, err)
	require.Equal(t, domain.MessageFailed, streamingConv.Messages()[1].Status())
	require.Equal(t, "partial", streamingConv.Messages()[1].Text())

	completedConv, err := store.Get(context.Background(), completedID)
	require.NoError(t, err)
	require.Equal(t, domain.MessageCompleted, completedConv.Messages()[1].Status())
	require.Equal(t, "full", completedConv.Messages()[1].Text())

	// Recovery is a no-op once no active generations remain.
	savesAfterRecovery := store.saveCount()
	resetFailedEvents(recorder)
	require.NoError(t, svc.RecoverInterruptedGenerations(context.Background()))
	require.Equal(t, savesAfterRecovery, store.saveCount())
	require.Empty(t, recorder.failedEvents())

	// New generations work in recovered conversations.
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: pendingID, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyDone}, kinds(events))

	pendingConv, err = store.Get(context.Background(), pendingID)
	require.NoError(t, err)
	messages := pendingConv.Messages()
	require.Len(t, messages, 4)
	require.Equal(t, domain.MessageFailed, messages[1].Status())
	require.Equal(t, domain.MessageCompleted, messages[3].Status())
	require.Equal(t, "next", messages[3].Text())
}

func TestRecoverInterruptedGenerationsErrors(t *testing.T) {
	t.Run("list failure is returned", func(t *testing.T) {
		store := newFakeStore()
		listErr := errors.New("database unavailable")
		store.setListErr(listErr)
		svc := app.NewService(
			store,
			&fakeChatFactory{model: &fakeChatModel{}},
			staticProfileProvider{profile: testProfile()},
			newTestToolExecutor(nil),
			app.WithClock(fixedTestTime),
		)
		err := svc.RecoverInterruptedGenerations(context.Background())
		require.ErrorIs(t, err, listErr)
	})

	t.Run("cancelled context returns context.Canceled", func(t *testing.T) {
		store := newFakeStore()
		seedConversation(t, store, "Pending", "pending")
		svc := app.NewService(
			store,
			&fakeChatFactory{model: &fakeChatModel{}},
			staticProfileProvider{profile: testProfile()},
			newTestToolExecutor(nil),
			app.WithClock(fixedTestTime),
		)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := svc.RecoverInterruptedGenerations(ctx)
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("corrupt conversation is skipped", func(t *testing.T) {
		store := newFakeStore()
		corruptID, _ := seedConversation(t, store, "Corrupt", "pending")
		healthyID, healthyReplyID := seedConversation(t, store, "Healthy", "pending")
		store.setGetErr(corruptID, errors.New("corrupt data"))
		svc := app.NewService(
			store,
			&fakeChatFactory{model: &fakeChatModel{}},
			staticProfileProvider{profile: testProfile()},
			newTestToolExecutor(nil),
			app.WithClock(fixedTestTime),
		)

		require.NoError(t, svc.RecoverInterruptedGenerations(context.Background()))

		healthy, err := store.Get(context.Background(), healthyID)
		require.NoError(t, err)
		require.Equal(t, domain.MessageFailed, healthy.Messages()[1].Status())
		require.Equal(t, healthyReplyID, healthy.Messages()[1].ID())
	})
}
