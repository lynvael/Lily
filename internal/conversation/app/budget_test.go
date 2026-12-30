package app

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

type contextRepo struct {
	pages   map[int64]ports.ContextPage
	queries []ports.ContextQuery
}

func (r *contextRepo) BeginTurn(context.Context, domain.Turn) error { return nil }
func (r *contextRepo) AppendUserMessages(context.Context, []domain.Message) error {
	return nil
}
func (r *contextRepo) CheckpointReply(context.Context, domain.Reply) error { return nil }
func (r *contextRepo) FinalizeReply(context.Context, domain.Reply) error   { return nil }
func (r *contextRepo) RecoverInterrupted(context.Context, time.Time) error { return nil }
func (r *contextRepo) ReadHistory(context.Context, ports.HistoryPageQuery) (ports.HistoryPage, error) {
	return ports.HistoryPage{}, nil
}
func (r *contextRepo) ContextGroups(_ context.Context, q ports.ContextQuery) (ports.ContextPage, error) {
	r.queries = append(r.queries, q)
	return r.pages[q.BeforeSeq], nil
}
func (r *contextRepo) ReadTail(context.Context, int) ([]ports.RecentMessage, error) { return nil, nil }
func (r *contextRepo) LatestAssistantStats(context.Context) (*domain.ReplyStats, error) {
	return nil, nil
}

type windowModel struct {
	window int
}

func (m *windowModel) ContextWindowTokens() int { return m.window }
func (m *windowModel) Stream(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
	return nil, nil
}
func (m *windowModel) Close() error { return nil }

type noWindowModel struct{}

func (noWindowModel) Stream(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
	return nil, nil
}
func (noWindowModel) Close() error { return nil }

func TestContextBudgetSelectsWholeGroupsAndLoadsOnlyNeededPages(t *testing.T) {
	body := make([]byte, 100)
	for i := range body {
		body[i] = 'a'
	}
	page1 := ports.ContextPage{
		Groups: []ports.ContextGroup{
			{Seq: 50, Messages: []ports.ContextMessage{{Role: domain.RoleUser, Text: string(body)}}},
			{Seq: 40, Messages: []ports.ContextMessage{{Role: domain.RoleUser, Text: string(body)}}},
			{Seq: 30, Messages: []ports.ContextMessage{{Role: domain.RoleUser, Text: string(body)}}},
		},
		HasMore: true,
	}
	page2 := ports.ContextPage{
		Groups: []ports.ContextGroup{
			{Seq: 20, Messages: []ports.ContextMessage{{Role: domain.RoleUser, Text: string(body)}}},
			{Seq: 10, Messages: []ports.ContextMessage{{Role: domain.RoleUser, Text: string(body)}}},
		},
		HasMore: false,
	}
	repo := &contextRepo{pages: map[int64]ports.ContextPage{0: page1, 30: page2}}
	model := &windowModel{window: 500}
	budget, err := planRequestBudgetWithRepo(
		context.Background(),
		repo,
		model,
		domain.DefaultGenerationParams(),
		"sys",
		true,
		nil,
		slog.New(slog.DiscardHandler),
	)
	require.NoError(t, err)
	// avail = 500 - 125 output reserve - 128 request overhead - 1 sys token = 246.
	// Each 100-rune message costs 50 + 4 = 54; four groups fit (216), five do not.
	require.Len(t, budget.messages, 4)
	require.Len(t, repo.queries, 2)
	require.True(t, repo.queries[0].PreserveThinking)
	require.Equal(t, int64(0), repo.queries[0].BeforeSeq)
	require.Equal(t, int64(30), repo.queries[1].BeforeSeq)
	require.Equal(t, 216, budget.historyCost)
}

func TestContextBudgetNewestGroupMustFit(t *testing.T) {
	body := make([]byte, 600)
	for i := range body {
		body[i] = 'a'
	}
	repo := &contextRepo{pages: map[int64]ports.ContextPage{
		0: {Groups: []ports.ContextGroup{{
			Seq: 1, Messages: []ports.ContextMessage{{Role: domain.RoleUser, Text: string(body)}},
		}}},
	}}
	_, err := planRequestBudgetWithRepo(
		context.Background(),
		repo,
		&windowModel{window: 500},
		domain.DefaultGenerationParams(),
		"sys",
		true,
		nil,
		slog.New(slog.DiscardHandler),
	)
	require.ErrorIs(t, err, domain.ErrContextBudgetExhausted)
}

func TestContextBudgetUnknownWindowLoadsAllGroupsInOrder(t *testing.T) {
	repo := &contextRepo{pages: map[int64]ports.ContextPage{
		0: {
			Groups: []ports.ContextGroup{
				{Seq: 30, Messages: []ports.ContextMessage{{Role: domain.RoleAssistant, Text: "new", Reasoning: "new-think"}}},
				{Seq: 20, Messages: []ports.ContextMessage{{Role: domain.RoleUser, Text: "mid"}}},
			},
			HasMore: true,
		},
		20: {
			Groups: []ports.ContextGroup{
				{Seq: 10, Messages: []ports.ContextMessage{{Role: domain.RoleUser, Text: "old"}}},
			},
		},
	}}
	budget, err := planRequestBudgetWithRepo(
		context.Background(),
		repo,
		noWindowModel{},
		domain.DefaultGenerationParams(),
		"sys",
		false,
		nil,
		slog.New(slog.DiscardHandler),
	)
	require.NoError(t, err)
	require.Len(t, budget.messages, 3)
	require.Equal(t, "old", budget.messages[0].Content)
	require.Equal(t, "mid", budget.messages[1].Content)
	require.Equal(t, "new", budget.messages[2].Content)
	require.Equal(t, "new-think", budget.messages[2].ReasoningContent)
	require.False(t, repo.queries[0].PreserveThinking)
}
