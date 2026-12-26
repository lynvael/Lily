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
	listSeq   [][]domain.Record
	listCalls int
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
	f.listCalls++
	if f.listErr != nil {
		return nil, f.listErr
	}
	if len(f.listSeq) > 0 {
		next := f.listSeq[0]
		f.listSeq = f.listSeq[1:]
		return next, nil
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

	details, err := svc.MessageUsageDetails(
		context.Background(),
		"conv_1",
		[]string{"msg_1"},
	)
	require.NoError(t, err)
	usages := details.Report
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

	orphanDetails, err := svc.MessageUsageDetails(context.Background(), "conv_1", []string{"other"})
	require.NoError(t, err)
	orphan := orphanDetails.Report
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
	_, err = svc.MessageUsageDetails(context.Background(), "conv_1", []string{"msg_1"})
	require.ErrorIs(t, err, boom)
}

func mustUsageRecord(t *testing.T, rec domain.Record) domain.Record {
	t.Helper()
	if rec.OccurredAt.IsZero() {
		rec.OccurredAt = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	}
	out, err := domain.NewRecord(rec)
	require.NoError(t, err)
	return out
}

func TestServiceMessageUsageDetailsMatchesSeparatePaths(t *testing.T) {
	records := []domain.Record{
		mustUsageRecord(t, domain.Record{
			ID: "use_llm", ConversationID: "conv_1", MessageID: "msg_1",
			Kind: domain.KindLLM, ProfileID: "llm", Model: "m",
			Outcome: domain.OutcomeOK, DurationMs: 100,
			TokensKnown: true,
			Tokens:      domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
			Pricing:     &domain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(2)},
		}),
		mustUsageRecord(t, domain.Record{
			ID: "use_stt", ConversationID: "conv_1", MessageID: "msg_user",
			Kind: domain.KindSTT, ProfileID: "stt", Model: "whisper",
			Outcome: domain.OutcomeOK, DurationMs: 200, AudioInMs: 1000,
		}),
		mustUsageRecord(t, domain.Record{
			ID: "use_orphan", ConversationID: "conv_1", MessageID: "msg_orphan",
			Kind: domain.KindLLM, ProfileID: "llm", Model: "m",
			Outcome: domain.OutcomeOK, DurationMs: 50,
		}),
	}
	known := []string{"msg_1", "msg_user"}

	repo := &fakeRepo{list: records}
	svc := usageapp.NewService(repo)
	details, err := svc.MessageUsageDetails(context.Background(), "conv_1", known)
	require.NoError(t, err)
	require.Equal(t, 1, repo.listCalls)

	report := domain.MessageUsagesForConversation(records, known)
	require.Equal(t, report, details.Report)

	separateRepo := &fakeRepo{list: records}
	separateSvc := usageapp.NewService(separateRepo)
	costs, err := separateSvc.MessageCosts(context.Background(), "conv_1")
	require.NoError(t, err)
	require.Equal(t, 1, separateRepo.listCalls)

	require.Equal(t, costs, details.Costs)
	require.Len(t, details.Report.Messages, 2)
	require.Len(t, details.Report.Unattributed, 1)
}

func TestServiceMessageUsageDetails(t *testing.T) {
	tests := []struct {
		name      string
		records   []domain.Record
		known     []string
		listErr   error
		wantReads int
		check     func(t *testing.T, details usageapp.MessageUsageDetails)
	}{
		{
			name:      "empty ledger",
			records:   []domain.Record{},
			known:     []string{"msg_1"},
			wantReads: 1,
			check: func(t *testing.T, details usageapp.MessageUsageDetails) {
				require.NotNil(t, details.Report.Messages)
				require.Empty(t, details.Report.Messages)
				require.NotNil(t, details.Report.Unattributed)
				require.Empty(t, details.Report.Unattributed)
				require.NotNil(t, details.Costs)
				require.Empty(t, details.Costs)
			},
		},
		{
			name: "record without decision detail",
			records: []domain.Record{
				mustUsageRecord(t, domain.Record{
					ID: "use_decision", ConversationID: "conv_1", MessageID: "msg_1",
					Kind: domain.KindDecision, ProfileID: "dec", Model: "jev",
					Outcome: domain.OutcomeFailed, DurationMs: 300,
				}),
			},
			known:     []string{"msg_1"},
			wantReads: 1,
			check: func(t *testing.T, details usageapp.MessageUsageDetails) {
				require.Len(t, details.Report.Messages, 1)
				require.Equal(t, "msg_1", details.Report.Messages[0].MessageID)
				groups := details.Report.Messages[0].Groups
				require.Len(t, groups, 1)
				require.Equal(t, domain.KindDecision, groups[0].Kind)
				require.Len(t, groups[0].Decisions, 1)
				require.Equal(t, "use_decision", groups[0].Decisions[0].RecordID)
				require.Nil(t, groups[0].Decisions[0].Detail)
				require.Empty(t, details.Costs)
			},
		},
		{
			name:      "repository error",
			listErr:   errors.New("disk full"),
			known:     []string{"msg_1"},
			wantReads: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{list: tc.records, listErr: tc.listErr}
			svc := usageapp.NewService(repo)
			details, err := svc.MessageUsageDetails(context.Background(), "conv_1", tc.known)
			require.Equal(t, 1, repo.listCalls)
			if tc.listErr != nil {
				require.ErrorIs(t, err, tc.listErr)
				require.Contains(t, err.Error(), "usage: message usages conv_1")
				require.Equal(t, usageapp.MessageUsageDetails{}, details)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantReads, repo.listCalls)
			require.Equal(t, domain.MessageUsagesForConversation(tc.records, tc.known), details.Report)
			require.Equal(t, domain.MessageCosts(tc.records), details.Costs)
			if tc.check != nil {
				tc.check(t, details)
			}
		})
	}
}

func TestServiceMessageUsageDetailsSnapshotIsConsistent(t *testing.T) {
	first := []domain.Record{
		mustUsageRecord(t, domain.Record{
			ID: "use_llm", ConversationID: "conv_1", MessageID: "msg_1",
			Kind: domain.KindLLM, ProfileID: "llm", Model: "m",
			Outcome: domain.OutcomeOK, DurationMs: 100,
			TokensKnown: true,
			Tokens:      domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
			Pricing:     &domain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(2)},
		}),
	}
	second := []domain.Record{
		mustUsageRecord(t, domain.Record{
			ID: "use_llm_next", ConversationID: "conv_1", MessageID: "msg_1",
			Kind: domain.KindLLM, ProfileID: "llm", Model: "m",
			Outcome: domain.OutcomeOK, DurationMs: 100,
			TokensKnown: true,
			Tokens:      domain.TokenUsage{PromptTokens: 50, CompletionTokens: 50, TotalTokens: 100},
			Pricing:     &domain.Pricing{InputPerMTok: floatPtr(10), OutputPerMTok: floatPtr(10)},
		}),
	}
	repo := &fakeRepo{listSeq: [][]domain.Record{first, second}}
	svc := usageapp.NewService(repo)

	details, err := svc.MessageUsageDetails(context.Background(), "conv_1", []string{"msg_1"})
	require.NoError(t, err)
	require.Equal(t, 1, repo.listCalls)
	require.Equal(t, int64(20), details.Costs["msg_1"].Micros)
	require.Len(t, details.Report.Messages, 1)
	require.Equal(t, int64(20), *details.Report.Messages[0].Groups[0].Cost.CostMicros)

	next, err := svc.MessageUsageDetails(context.Background(), "conv_1", []string{"msg_1"})
	require.NoError(t, err)
	require.Equal(t, 2, repo.listCalls)
	require.Equal(t, int64(1000), next.Costs["msg_1"].Micros)
	require.Equal(t, int64(1000), *next.Report.Messages[0].Groups[0].Cost.CostMicros)
}
