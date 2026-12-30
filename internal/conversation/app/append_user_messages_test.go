package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

func TestAppendUserMessagesStoresBatchAndFeedsHistoryAndContext(t *testing.T) {
	repo := newMemRepo()
	seedCompletedTurn(t, repo, []string{"old question"}, "old answer", domain.RestoredArtifacts{}, nil)

	factory := &fakeModelFactory{model: &fakeChatModel{}, err: errFake}
	profiles := &profileProvider{err: errFake}
	appendAt := fixedTestTime().Add(time.Minute)
	svc := app.NewService(
		repo,
		factory,
		profiles,
		&fakeToolExecutor{},
		app.WithLogger(discardLogger()),
		app.WithClock(func() time.Time { return appendAt }),
	)

	ids, err := svc.AppendUserMessages(context.Background(), []string{" pending ", "current"})
	require.NoError(t, err)
	require.Len(t, ids, 2)
	require.Zero(t, factory.build, "append must not build a model")
	require.Equal(t, 1, repo.appendCalls)

	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 4)
	for i, want := range []struct {
		id   domain.MessageID
		text string
	}{{ids[0], "pending"}, {ids[1], "current"}} {
		msg := msgs[i+2].message
		require.Equal(t, want.id, msg.ID())
		require.Equal(t, domain.RoleUser, msg.Role())
		require.Equal(t, domain.MessageCompleted, msg.Status())
		require.Equal(t, want.text, msg.Text())
		require.Equal(t, appendAt, msg.CreatedAt())
		require.Equal(t, appendAt, msg.UpdatedAt())
		require.Nil(t, msg.Stats())
		require.Empty(t, msg.Reasoning())
		require.Empty(t, msg.ToolCalls())
		require.Nil(t, msg.Activity())
	}

	page, err := svc.GetHistory(context.Background(), ports.HistoryPageQuery{})
	require.NoError(t, err)
	require.Len(t, page.Messages, 4)
	require.Equal(t, []string{"old question", "old answer", "pending", "current"}, historyTexts(page.Messages))
	require.Equal(t, domain.MessageCompleted, page.Messages[2].Message.Status())
	require.Equal(t, domain.MessageCompleted, page.Messages[3].Message.Status())

	contextPage, err := repo.ContextGroups(context.Background(), ports.ContextQuery{
		PreserveThinking: true,
		Limit:            10,
	})
	require.NoError(t, err)
	require.False(t, contextPage.HasMore)
	require.Len(t, contextPage.Groups, 2)
	require.Equal(t, []string{"pending", "current"}, contextGroupTexts(contextPage.Groups[0]))
	require.Equal(t, []string{"old question", "old answer"}, contextGroupTexts(contextPage.Groups[1]))

	model := &fakeChatModel{rounds: [][]ports.ChatChunk{{
		{TextDelta: "ok", FinishReason: ports.FinishStop},
	}}}
	nextSvc := app.NewService(
		repo,
		&fakeModelFactory{model: model},
		&profileProvider{profile: testProfile()},
		&fakeToolExecutor{},
		app.WithLogger(discardLogger()),
		app.WithClock(func() time.Time { return appendAt.Add(time.Second) }),
	)
	stream, err := nextSvc.SendMessage(context.Background(), app.SendMessageCommand{Text: "next"})
	require.NoError(t, err)
	_ = collect(stream)

	requests := model.requestLog()
	require.Len(t, requests, 1)
	require.Len(t, requests[0].Messages, 5)
	require.Equal(t, []string{"old question", "old answer", "pending", "current", "next"}, chatMessageContents(requests[0].Messages))
	require.Equal(t, domain.RoleUser, requests[0].Messages[2].Role)
	require.Equal(t, domain.RoleUser, requests[0].Messages[3].Role)
}

func historyTexts(messages []ports.HistoryMessage) []string {
	out := make([]string, len(messages))
	for i, msg := range messages {
		out[i] = msg.Message.Text()
	}
	return out
}

func contextGroupTexts(group ports.ContextGroup) []string {
	out := make([]string, len(group.Messages))
	for i, msg := range group.Messages {
		out[i] = msg.Text
	}
	return out
}

func chatMessageContents(messages []ports.ChatMessage) []string {
	out := make([]string, len(messages))
	for i, msg := range messages {
		out[i] = msg.Content
	}
	return out
}

func TestAppendUserMessagesRejectsActiveServiceReply(t *testing.T) {
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return newBlockingStream(ctx), nil
	}}
	svc, repo, _ := setup(t, model)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)

	ids, err := svc.AppendUserMessages(context.Background(), []string{"pending", "current"})
	require.ErrorIs(t, err, domain.ErrGenerationInProgress)
	require.Nil(t, ids)
	require.Zero(t, repo.appendCalls)
	require.Len(t, repo.snapshotMessages(), 2)

	require.NoError(t, stream.Close())
	_ = collect(stream)

	ids, err = svc.AppendUserMessages(context.Background(), []string{"after"})
	require.NoError(t, err)
	require.Len(t, ids, 1)
	require.Equal(t, 1, repo.appendCalls)
	require.Len(t, repo.snapshotMessages(), 3)
}

func TestAppendUserMessagesRejectsActiveStoredReply(t *testing.T) {
	repo := newMemRepo()
	turn := beginTestTurn(t, repo, []string{"active"})
	svc := testService(repo, &fakeChatModel{}, &profileProvider{profile: testProfile()}, &fakeToolExecutor{})

	ids, err := svc.AppendUserMessages(context.Background(), []string{"pending"})
	require.ErrorIs(t, err, domain.ErrGenerationInProgress)
	require.Nil(t, ids)
	require.Equal(t, 1, repo.appendCalls)
	require.Len(t, repo.snapshotMessages(), 2)

	require.NoError(t, turn.Reply.Fail("done", fixedTestTime().Add(time.Second), nil))
	require.NoError(t, repo.FinalizeReply(context.Background(), turn.Reply))

	ids, err = svc.AppendUserMessages(context.Background(), []string{"pending"})
	require.NoError(t, err)
	require.Len(t, ids, 1)
	require.Len(t, repo.snapshotMessages(), 3)
}

func TestAppendUserMessagesValidationAndRollback(t *testing.T) {
	tests := []struct {
		name  string
		texts []string
	}{
		{name: "nil batch", texts: nil},
		{name: "empty batch", texts: []string{}},
		{name: "blank text", texts: []string{"   "}},
		{name: "blank in batch", texts: []string{"ok", "\t"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, _ := setup(t, &fakeChatModel{})
			ids, err := svc.AppendUserMessages(context.Background(), tc.texts)
			require.ErrorIs(t, err, domain.ErrEmptyMessage)
			require.Nil(t, ids)
			require.Zero(t, repo.appendCalls)
			require.Empty(t, repo.snapshotMessages())
		})
	}

	t.Run("store failure leaves nothing", func(t *testing.T) {
		repo := newMemRepo()
		repo.appendErr = errFake
		svc := testService(repo, &fakeChatModel{}, &profileProvider{profile: testProfile()}, &fakeToolExecutor{})
		ids, err := svc.AppendUserMessages(context.Background(), []string{"one", "two"})
		require.ErrorIs(t, err, errFake)
		require.Nil(t, ids)
		require.Equal(t, 1, repo.appendCalls)
		require.Empty(t, repo.snapshotMessages())
	})

	t.Run("stopped service", func(t *testing.T) {
		svc, repo, _ := setup(t, &fakeChatModel{})
		require.NoError(t, svc.Shutdown(context.Background()))
		ids, err := svc.AppendUserMessages(context.Background(), []string{"late"})
		require.ErrorIs(t, err, app.ErrStopped)
		require.Nil(t, ids)
		require.Zero(t, repo.appendCalls)
		require.Empty(t, repo.snapshotMessages())
	})
}
