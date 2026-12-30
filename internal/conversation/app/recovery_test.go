package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

func beginTestTurn(t *testing.T, repo *memRepo, texts []string) *domain.Turn {
	t.Helper()
	userIDs := make([]domain.MessageID, len(texts))
	for i := range texts {
		id, err := domain.NewMessageID()
		require.NoError(t, err)
		userIDs[i] = id
	}
	replyID, err := domain.NewMessageID()
	require.NoError(t, err)
	turn, err := domain.NewTurn(userIDs, replyID, texts, fixedTestTime())
	require.NoError(t, err)
	require.NoError(t, repo.BeginTurn(context.Background(), *turn))
	return turn
}

func TestRecoverInterruptedStreamingReplyKeepsBatchAndCompletedHistory(t *testing.T) {
	repo := newMemRepo()
	seedCompletedTurn(t, repo, []string{"old question"}, "old answer", domain.RestoredArtifacts{}, nil)

	turn := beginTestTurn(t, repo, []string{"batch one", "batch two"})
	require.NoError(t, turn.StartReplyStreaming(fixedTestTime()))
	require.NoError(t, turn.Reply.AppendDelta("partial", fixedTestTime().Add(time.Second)))
	require.NoError(t, repo.CheckpointReply(context.Background(), turn.Reply))
	require.Equal(t, turn.Reply.ID(), repo.active())

	model := &fakeChatModel{rounds: [][]ports.ChatChunk{{
		{TextDelta: "next", FinishReason: ports.FinishStop},
	}}}
	svc := app.NewService(
		repo,
		&fakeModelFactory{model: model},
		&profileProvider{profile: testProfile()},
		&fakeToolExecutor{},
		app.WithClock(steppingClock(time.Millisecond)),
	)
	recoveredAt := fixedTestTime().Add(time.Hour)
	svcRecovery := app.NewService(
		repo,
		&fakeModelFactory{model: model},
		&profileProvider{profile: testProfile()},
		&fakeToolExecutor{},
		app.WithClock(func() time.Time { return recoveredAt }),
	)
	require.NoError(t, svcRecovery.RecoverInterrupted(context.Background()))
	require.Equal(t, 1, repo.recCalls)
	require.Empty(t, repo.active())

	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 5)
	require.Equal(t, domain.MessageCompleted, msgs[0].message.Status())
	require.Equal(t, domain.MessageCompleted, msgs[1].message.Status())
	require.Equal(t, "batch one", msgs[2].message.Text())
	require.Equal(t, "batch two", msgs[3].message.Text())
	failed := msgs[4].message
	require.Equal(t, turn.Reply.ID(), failed.ID())
	require.Equal(t, domain.MessageFailed, failed.Status())
	require.Equal(t, "partial", failed.Text())
	require.Equal(t, fixedTestTime(), failed.CreatedAt())
	require.Equal(t, recoveredAt, failed.UpdatedAt())
	require.Nil(t, failed.Stats())

	before := repo.snapshotMessages()
	require.NoError(t, svcRecovery.RecoverInterrupted(context.Background()))
	require.Equal(t, before, repo.snapshotMessages(), "recovery is idempotent")

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collect(stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyDone}, kinds(events))
	msgs = repo.snapshotMessages()
	require.Len(t, msgs, 7)
	require.Equal(t, domain.MessageFailed, msgs[4].message.Status())
	require.Equal(t, domain.MessageCompleted, msgs[6].message.Status())
	require.Equal(t, "next", msgs[6].message.Text())
}

func TestRecoverInterruptedPendingReply(t *testing.T) {
	repo := newMemRepo()
	turn := beginTestTurn(t, repo, []string{"accepted"})
	svc := app.NewService(
		repo,
		&fakeModelFactory{model: &fakeChatModel{}},
		&profileProvider{profile: testProfile()},
		&fakeToolExecutor{},
		app.WithClock(func() time.Time { return fixedTestTime().Add(time.Minute) }),
	)
	require.NoError(t, svc.RecoverInterrupted(context.Background()))
	msgs := repo.snapshotMessages()
	require.Len(t, msgs, 2)
	require.Equal(t, "accepted", msgs[0].message.Text())
	recovered := msgs[1].message
	require.Equal(t, turn.Reply.ID(), recovered.ID())
	require.Equal(t, domain.MessageFailed, recovered.Status())
	require.Empty(t, recovered.Text())
	require.Equal(t, fixedTestTime(), recovered.CreatedAt())
	require.Equal(t, fixedTestTime().Add(time.Minute), recovered.UpdatedAt())

	// A new turn is accepted after recovery.
	model := &fakeChatModel{}
	svc = app.NewService(
		repo,
		&fakeModelFactory{model: model},
		&profileProvider{profile: testProfile()},
		&fakeToolExecutor{},
		app.WithClock(steppingClock(time.Millisecond)),
	)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "after"})
	require.NoError(t, err)
	events := collect(stream)
	require.Equal(t, app.ReplyDone, events[len(events)-1].Kind)
}

func TestRecoverInterruptedGenerationsErrors(t *testing.T) {
	t.Run("store failure is returned", func(t *testing.T) {
		repo := newMemRepo()
		boom := errors.New("database unavailable")
		repo.setRecoverErr(boom)
		svc := app.NewService(repo, &fakeModelFactory{model: &fakeChatModel{}},
			&profileProvider{profile: testProfile()}, &fakeToolExecutor{}, app.WithClock(fixedTestTime))
		err := svc.RecoverInterrupted(context.Background())
		require.ErrorIs(t, err, boom)
	})

	t.Run("cancelled context returns context.Canceled", func(t *testing.T) {
		repo := newMemRepo()
		beginTestTurn(t, repo, []string{"q"})
		svc := app.NewService(repo, &fakeModelFactory{model: &fakeChatModel{}},
			&profileProvider{profile: testProfile()}, &fakeToolExecutor{}, app.WithClock(fixedTestTime))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := svc.RecoverInterrupted(ctx)
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("stopped service rejects recovery", func(t *testing.T) {
		repo := newMemRepo()
		svc := app.NewService(repo, &fakeModelFactory{model: &fakeChatModel{}},
			&profileProvider{profile: testProfile()}, &fakeToolExecutor{}, app.WithClock(fixedTestTime))
		require.NoError(t, svc.Shutdown(context.Background()))
		err := svc.RecoverInterrupted(context.Background())
		require.ErrorIs(t, err, app.ErrStopped)
		require.Zero(t, repo.recCalls)
	})
}
