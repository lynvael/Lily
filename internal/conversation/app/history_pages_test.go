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

func sendCompleted(t *testing.T, svc *app.Service, text string) {
	t.Helper()
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: text})
	require.NoError(t, err)
	events := collect(stream)
	require.NotEmpty(t, events)
	require.Equal(t, app.ReplyDone, events[len(events)-1].Kind)
}

func TestGetHistoryPagesStableAcrossAppends(t *testing.T) {
	model := &fakeChatModel{rounds: [][]ports.ChatChunk{
		{{TextDelta: "a1", FinishReason: ports.FinishStop}},
		{{TextDelta: "a2", FinishReason: ports.FinishStop}},
		{{TextDelta: "a3", FinishReason: ports.FinishStop}},
		{{TextDelta: "a4", FinishReason: ports.FinishStop}},
	}}
	svc, repo, _ := setup(t, model)
	for _, text := range []string{"u1", "u2", "u3"} {
		sendCompleted(t, svc, text)
	}

	newest, err := svc.GetHistory(context.Background(), ports.HistoryPageQuery{Limit: 2})
	require.NoError(t, err)
	require.Len(t, newest.Messages, 2)
	require.Equal(t, []string{"u3", "a3"}, messageTexts(newest))
	require.NotEmpty(t, newest.OlderCursor)
	require.Empty(t, newest.NewerCursor)
	require.Less(t, newest.Messages[0].Seq, newest.Messages[1].Seq)

	older, err := svc.GetHistory(context.Background(), ports.HistoryPageQuery{
		Cursor: newest.OlderCursor, Direction: ports.PageOlder, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"u2", "a2"}, messageTexts(older))
	require.NotEmpty(t, older.OlderCursor)
	require.NotEmpty(t, older.NewerCursor)

	// Append a new turn; older pages stay stable.
	sendCompleted(t, svc, "u4")
	oldest, err := svc.GetHistory(context.Background(), ports.HistoryPageQuery{
		Cursor: older.OlderCursor, Direction: ports.PageOlder, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"u1", "a1"}, messageTexts(oldest))
	require.Empty(t, oldest.OlderCursor)
	require.NotEmpty(t, oldest.NewerCursor)

	newer, err := svc.GetHistory(context.Background(), ports.HistoryPageQuery{
		Cursor: oldest.NewerCursor, Direction: ports.PageNewer, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"u2", "a2"}, messageTexts(newer))

	newer, err = svc.GetHistory(context.Background(), ports.HistoryPageQuery{
		Cursor: newest.OlderCursor, Direction: ports.PageNewer, Limit: 2,
	})
	require.NoError(t, err)
	require.Len(t, newer.Messages, 2)
	require.Equal(t, []string{"a3", "u4"}, messageTexts(newer))

	tail, err := svc.GetHistory(context.Background(), ports.HistoryPageQuery{
		Cursor: newer.NewerCursor, Direction: ports.PageNewer, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"a4"}, messageTexts(tail))
	require.Empty(t, tail.NewerCursor)
	require.NotEmpty(t, tail.OlderCursor)

	// The same page is returned for the same cursor without duplicates.
	again, err := svc.GetHistory(context.Background(), ports.HistoryPageQuery{
		Cursor: older.OlderCursor, Direction: ports.PageOlder, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, oldest, again)
	_ = repo
}

func messageTexts(page ports.HistoryPage) []string {
	out := make([]string, 0, len(page.Messages))
	for _, m := range page.Messages {
		out = append(out, m.Message.Text())
	}
	return out
}

func TestGetHistoryEmptyNormalizesAndRejectsInvalidInput(t *testing.T) {
	svc, repo, _ := setup(t, &fakeChatModel{})
	empty, err := svc.GetHistory(context.Background(), ports.HistoryPageQuery{})
	require.NoError(t, err)
	require.NotNil(t, empty.Messages)
	require.Empty(t, empty.Messages)
	require.Empty(t, empty.OlderCursor)
	require.Empty(t, empty.NewerCursor)
	require.Len(t, repo.historyQueries, 1)
	require.Equal(t, ports.PageOlder, repo.historyQueries[0].Direction)
	require.Equal(t, ports.DefaultHistoryLimit, repo.historyQueries[0].Limit)

	_, err = svc.GetHistory(context.Background(), ports.HistoryPageQuery{
		Direction: ports.PageNewer, Limit: ports.MaxHistoryLimit + 100,
	})
	require.NoError(t, err)
	require.Equal(t, ports.PageNewer, repo.historyQueries[1].Direction)
	require.Equal(t, ports.MaxHistoryLimit, repo.historyQueries[1].Limit)

	_, err = svc.GetHistory(context.Background(), ports.HistoryPageQuery{})
	require.NoError(t, err)
	require.Equal(t, ports.DefaultHistoryLimit, repo.historyQueries[2].Limit)

	before := len(repo.historyQueries)
	_, err = svc.GetHistory(context.Background(), ports.HistoryPageQuery{Direction: ports.PageDirection("sideways")})
	require.Error(t, err)
	require.Len(t, repo.historyQueries, before, "invalid query must not reach storage")

	seedCompletedTurn(t, repo, []string{"u"}, "a", domain.RestoredArtifacts{}, nil)
	_, err = svc.GetHistory(context.Background(), ports.HistoryPageQuery{Cursor: "not-a-cursor"})
	require.ErrorIs(t, err, ports.ErrInvalidCursor)

	repoErr := errors.New("history read failed")
	repo.setReadHistoryFn(func(ports.HistoryPageQuery) (ports.HistoryPage, error) {
		return ports.HistoryPage{}, repoErr
	})
	_, err = svc.GetHistory(context.Background(), ports.HistoryPageQuery{})
	require.ErrorIs(t, err, repoErr)
}

func TestLatestAssistantStatsAndRecentMessagesTail(t *testing.T) {
	model := &fakeChatModel{rounds: [][]ports.ChatChunk{
		{{TextDelta: "one", FinishReason: ports.FinishStop}},
		{{TextDelta: "two", FinishReason: ports.FinishStop}},
	}}
	svc, _, _ := setupWithOptions(t, model, app.WithClock(steppingClock(time.Millisecond)))
	stats, err := svc.LatestAssistantStats(context.Background())
	require.NoError(t, err)
	require.Nil(t, stats)

	sendCompleted(t, svc, "q1")
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "q2"})
	require.NoError(t, err)
	events := collect(stream)
	done := events[len(events)-1]
	require.NotNil(t, done.Stats)

	latest, err := svc.LatestAssistantStats(context.Background())
	require.NoError(t, err)
	require.Equal(t, done.Stats, latest)

	recent, err := svc.RecentMessages(context.Background(), 2)
	require.NoError(t, err)
	require.Equal(t, []ports.RecentMessage{
		{Role: domain.RoleUser, Text: "q2"},
		{Role: domain.RoleAssistant, Text: "two"},
	}, recent)

	zero, err := svc.RecentMessages(context.Background(), 0)
	require.NoError(t, err)
	require.NotNil(t, zero)
	require.Empty(t, zero)
}
