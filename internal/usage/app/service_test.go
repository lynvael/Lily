package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	usageapp "github.com/lynvael/Lily/internal/usage/app"
	"github.com/lynvael/Lily/internal/usage/domain"
)

type fakeRepo struct {
	appended  []domain.Record
	list      []domain.Record
	appendErr error
	listErr   error
}

func (f *fakeRepo) Append(_ context.Context, records []domain.Record) error {
	if f.appendErr != nil {
		return f.appendErr
	}
	f.appended = append(f.appended, records...)
	return nil
}

func (f *fakeRepo) ListByConversation(_ context.Context, conversationID string) ([]domain.Record, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]domain.Record, 0)
	for _, rec := range f.list {
		if rec.ConversationID == conversationID {
			out = append(out, rec)
		}
	}
	return out, nil
}

func floatPtr(v float64) *float64 { return &v }

func TestServiceRecord(t *testing.T) {
	fixed := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	repo := &fakeRepo{}
	svc := usageapp.NewService(repo, usageapp.WithClock(func() time.Time { return fixed }))

	require.NoError(t, svc.Record(context.Background(), nil))
	require.Empty(t, repo.appended)

	rec := domain.Record{
		ConversationID: "conv_1",
		Kind:           domain.KindTTS,
		ProfileID:      "tts-1",
		Model:          "voice",
		Outcome:        domain.OutcomeOK,
		CharsIn:        100,
		Pricing:        &domain.Pricing{PerMChar: floatPtr(15)},
	}
	require.NoError(t, svc.Record(context.Background(), []domain.Record{rec}))
	require.Len(t, repo.appended, 1)
	got := repo.appended[0]
	require.Regexp(t, `^use_[0-9a-f-]{36}$`, got.ID)
	require.Equal(t, fixed, got.OccurredAt)
	require.NotNil(t, got.CostMicros)
	require.Equal(t, int64(1500), *got.CostMicros)
}

func TestServiceRecordValidationAndRepoError(t *testing.T) {
	repo := &fakeRepo{}
	svc := usageapp.NewService(repo)

	bad := domain.Record{
		ConversationID: "conv_1",
		Kind:           domain.Kind("bogus"),
		Outcome:        domain.OutcomeOK,
		OccurredAt:     time.Now(),
	}
	err := svc.Record(context.Background(), []domain.Record{bad})
	require.ErrorIs(t, err, domain.ErrInvalidRecord)
	require.Empty(t, repo.appended)

	boom := errors.New("disk full")
	repo.appendErr = boom
	err = svc.Record(context.Background(), []domain.Record{{
		ConversationID: "conv_1",
		Kind:           domain.KindTTS,
		Outcome:        domain.OutcomeOK,
		OccurredAt:     time.Now(),
	}})
	require.ErrorIs(t, err, boom)
}

func TestServiceSummaries(t *testing.T) {
	rec := domain.Record{
		ID:             "use_1",
		ConversationID: "conv_1",
		MessageID:      "msg_1",
		Kind:           domain.KindLLM,
		ProfileID:      "llm",
		Model:          "m",
		Outcome:        domain.OutcomeOK,
		OccurredAt:     time.Now(),
		DurationMs:     100,
		TokensKnown:    true,
		Tokens:         domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
		Pricing:        &domain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(2)},
	}
	normalized, err := domain.NewRecord(rec)
	require.NoError(t, err)
	repo := &fakeRepo{list: []domain.Record{normalized}}
	svc := usageapp.NewService(repo)

	summary, err := svc.DialogueSummary(context.Background(), "conv_1")
	require.NoError(t, err)
	require.Equal(t, 1, summary.Overall.LLMCalls)
	require.Equal(t, 10, summary.Overall.LLMTokens.PromptTokens)
	require.Equal(t, int64(20), *summary.Overall.Cost.CostMicros)

	costs, err := svc.MessageCosts(context.Background(), "conv_1")
	require.NoError(t, err)
	require.Equal(t, int64(20), costs["msg_1"].Micros)
	require.Equal(t, domain.CostBreakdown{InputMicros: 10, OutputMicros: 10}, costs["msg_1"].Breakdown)

	usages, err := svc.MessageUsagesForConversation(
		context.Background(),
		"conv_1",
		[]string{"msg_1"},
	)
	require.NoError(t, err)
	require.Len(t, usages.Messages, 1)
	require.Equal(t, "msg_1", usages.Messages[0].MessageID)
	require.Len(t, usages.Messages[0].Groups, 1)
	group := usages.Messages[0].Groups[0]
	require.Equal(t, domain.KindLLM, group.Kind)
	require.Equal(t, "llm", group.ProfileID)
	require.Equal(t, "m", group.Model)
	require.Equal(t, 1, group.Calls)
	require.Equal(t, domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}, group.Tokens)
	require.Equal(t, int64(20), *group.Cost.CostMicros)
	require.NotNil(t, usages.Unattributed)
	require.Empty(t, usages.Unattributed)

	orphan, err := svc.MessageUsagesForConversation(context.Background(), "conv_1", []string{"other"})
	require.NoError(t, err)
	require.NotNil(t, orphan.Messages)
	require.Empty(t, orphan.Messages)
	require.Len(t, orphan.Unattributed, 1)
	require.Equal(t, group, orphan.Unattributed[0])

	other, err := svc.DialogueSummary(context.Background(), "conv_2")
	require.NoError(t, err)
	require.Empty(t, other.Profiles)

	boom := errors.New("read failed")
	repo.listErr = boom
	_, err = svc.DialogueSummary(context.Background(), "conv_1")
	require.ErrorIs(t, err, boom)
	_, err = svc.MessageCosts(context.Background(), "conv_1")
	require.ErrorIs(t, err, boom)
	_, err = svc.MessageUsagesForConversation(context.Background(), "conv_1", []string{"msg_1"})
	require.ErrorIs(t, err, boom)
}
