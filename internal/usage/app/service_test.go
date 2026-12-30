package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	usageapp "github.com/lynvael/Lily/internal/usage/app"
	"github.com/lynvael/Lily/internal/usage/domain"
	usageports "github.com/lynvael/Lily/internal/usage/ports"
)

type fakeRepo struct {
	summary      domain.Summary
	summaryErr   error
	summaryCalls int
	page         usageports.Page
	pageErr      error
	pageQuery    usageports.PageQuery
	pageCalls    int
	msgRecords   []domain.Record
	msgSeq       [][]domain.Record
	msgErr       error
	msgIDs       []string
	msgCalls     int
	unattributed []domain.Record
	unattrErr    error
	unattrCalls  int
	appended     []domain.Record
	appendErr    error
}

func (f *fakeRepo) Append(_ context.Context, records []domain.Record) error {
	if f.appendErr != nil {
		return f.appendErr
	}
	f.appended = append(f.appended, records...)
	return nil
}

func (f *fakeRepo) Summary(context.Context) (domain.Summary, error) {
	f.summaryCalls++
	if f.summaryErr != nil {
		return domain.Summary{}, f.summaryErr
	}
	return f.summary, nil
}

func (f *fakeRepo) ListPage(_ context.Context, query usageports.PageQuery) (usageports.Page, error) {
	f.pageCalls++
	f.pageQuery = query
	if f.pageErr != nil {
		return usageports.Page{}, f.pageErr
	}
	return f.page, nil
}

func (f *fakeRepo) ListByMessageIDs(_ context.Context, ids []string) ([]domain.Record, error) {
	f.msgCalls++
	f.msgIDs = append([]string(nil), ids...)
	if f.msgErr != nil {
		return nil, f.msgErr
	}
	if len(f.msgSeq) > 0 {
		next := f.msgSeq[0]
		f.msgSeq = f.msgSeq[1:]
		return next, nil
	}
	return f.msgRecords, nil
}

func (f *fakeRepo) ListUnattributed(context.Context) ([]domain.Record, error) {
	f.unattrCalls++
	if f.unattrErr != nil {
		return nil, f.unattrErr
	}
	return f.unattributed, nil
}

func record(id, messageID string, kind domain.Kind) domain.Record {
	return domain.Record{
		ID:          id,
		MessageID:   messageID,
		Kind:        kind,
		Outcome:     domain.OutcomeOK,
		OccurredAt:  time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC),
		DurationMs:  10,
		ProfileID:   "p1",
		Model:       "m1",
		TokensKnown: true,
		Tokens:      domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5},
		Pricing:     &domain.Pricing{InputPerMTok: ptrFloat(1), OutputPerMTok: ptrFloat(2)},
	}
}

func ptrFloat(v float64) *float64 { return new(v) }

func TestRecordAssignsIDAndCost(t *testing.T) {
	fixed := time.Date(2026, 12, 30, 11, 0, 0, 0, time.UTC)
	repo := &fakeRepo{}
	svc := usageapp.NewService(repo, usageapp.WithClock(func() time.Time { return fixed }))

	require.NoError(t, svc.Record(context.Background(), nil))
	require.Empty(t, repo.appended)

	rec := domain.Record{
		Kind:      domain.KindTTS,
		ProfileID: "tts-1",
		Model:     "voice",
		Outcome:   domain.OutcomeOK,
		CharsIn:   100,
		Pricing:   &domain.Pricing{PerMChar: ptrFloat(15)},
	}
	require.NoError(t, svc.Record(context.Background(), []domain.Record{rec}))
	require.Len(t, repo.appended, 1)
	got := repo.appended[0]
	require.Regexp(t, `^use_[0-9a-f-]{36}$`, got.ID)
	require.Equal(t, fixed, got.OccurredAt)
	require.NotNil(t, got.CostMicros)
	require.Equal(t, int64(1500), *got.CostMicros)
}

func TestRecordValidationAndRepoError(t *testing.T) {
	repo := &fakeRepo{}
	svc := usageapp.NewService(repo)

	bad := domain.Record{
		Kind:       domain.Kind("bogus"),
		Outcome:    domain.OutcomeOK,
		OccurredAt: time.Now(),
	}
	err := svc.Record(context.Background(), []domain.Record{bad})
	require.ErrorIs(t, err, domain.ErrInvalidRecord)
	require.Empty(t, repo.appended)

	boom := errors.New("disk full")
	repo.appendErr = boom
	err = svc.Record(context.Background(), []domain.Record{{
		Kind:       domain.KindTTS,
		Outcome:    domain.OutcomeOK,
		OccurredAt: time.Now(),
	}})
	require.ErrorIs(t, err, boom)
}

func TestGlobalSummaryIncludesUnattributed(t *testing.T) {
	llm := domain.Record{
		ID: "u1", Kind: domain.KindLLM, ProfileID: "llm", Model: "m",
		Outcome: domain.OutcomeOK, OccurredAt: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC),
		DurationMs: 100, TokensKnown: true,
		Tokens:  domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5},
		Pricing: &domain.Pricing{InputPerMTok: ptrFloat(1), OutputPerMTok: ptrFloat(2)},
	}
	normalizedLLM, err := domain.NewRecord(llm)
	require.NoError(t, err)
	tts := record("u2", "missing", domain.KindTTS)
	normalizedTTS, err := domain.NewRecord(tts)
	require.NoError(t, err)

	repo := &fakeRepo{
		summary:      domain.Summary{Overall: domain.OverallTotals{LLMCalls: 1}},
		unattributed: []domain.Record{normalizedLLM, normalizedTTS},
	}
	svc := usageapp.NewService(repo)
	got, err := svc.GlobalSummary(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, got.Summary.Overall.LLMCalls)
	require.Equal(t, 1, repo.summaryCalls)
	require.Equal(t, 1, repo.unattrCalls)
	require.Len(t, got.Unattributed, 2)
	require.Equal(t, domain.KindLLM, got.Unattributed[0].Kind)
	require.Equal(t, 1, got.Unattributed[0].Calls)
	require.Equal(t, int64(20), *got.Unattributed[0].Cost.CostMicros)
	require.Equal(t, domain.KindTTS, got.Unattributed[1].Kind)
	require.Equal(t, 1, got.Unattributed[1].Calls)
}

func TestGlobalSummaryPropagatesErrors(t *testing.T) {
	svc := usageapp.NewService(&fakeRepo{summaryErr: errors.New("boom")})
	_, err := svc.GlobalSummary(context.Background())
	require.ErrorContains(t, err, "usage: summary: boom")

	repo := &fakeRepo{unattrErr: errors.New("unattributed down")}
	svc = usageapp.NewService(repo)
	_, err = svc.GlobalSummary(context.Background())
	require.ErrorContains(t, err, "usage: unattributed: unattributed down")
	require.Equal(t, 1, repo.summaryCalls)
	require.Equal(t, 1, repo.unattrCalls)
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
			ID: "use_llm", MessageID: "msg_1",
			Kind: domain.KindLLM, ProfileID: "llm", Model: "m",
			Outcome: domain.OutcomeOK, DurationMs: 100,
			TokensKnown: true,
			Tokens:      domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
			Pricing:     &domain.Pricing{InputPerMTok: ptrFloat(1), OutputPerMTok: ptrFloat(2)},
		}),
		mustUsageRecord(t, domain.Record{
			ID: "use_stt", MessageID: "msg_user",
			Kind: domain.KindSTT, ProfileID: "stt", Model: "whisper",
			Outcome: domain.OutcomeOK, DurationMs: 200, AudioInMs: 1000,
		}),
		mustUsageRecord(t, domain.Record{
			ID: "use_orphan", MessageID: "msg_orphan",
			Kind: domain.KindLLM, ProfileID: "llm", Model: "m",
			Outcome: domain.OutcomeOK, DurationMs: 50,
		}),
	}
	known := []string{"msg_1", "msg_user"}

	repo := &fakeRepo{msgRecords: records}
	svc := usageapp.NewService(repo)
	details, err := svc.MessageUsageDetails(context.Background(), known)
	require.NoError(t, err)
	require.Equal(t, 1, repo.msgCalls)
	require.Equal(t, known, repo.msgIDs)

	report := domain.MessageUsagesForKnown(records, known)
	require.Equal(t, report, details.Report)

	separateRepo := &fakeRepo{msgRecords: records}
	separateSvc := usageapp.NewService(separateRepo)
	costs, err := separateSvc.MessageCosts(context.Background(), known)
	require.NoError(t, err)
	require.Equal(t, 1, separateRepo.msgCalls)
	require.Equal(t, known, separateRepo.msgIDs)

	require.Equal(t, costs, details.Costs)
	require.Len(t, details.Report.Messages, 2)
	require.Len(t, details.Report.Unattributed, 1)
}

func TestServiceMessageUsageDetails(t *testing.T) {
	tests := []struct {
		name        string
		records     []domain.Record
		messageIDs  []string
		msgErr      error
		wantCalls   int
		wantErrText string
		check       func(t *testing.T, details usageapp.MessageUsageDetails)
	}{
		{
			name:       "empty ledger",
			records:    []domain.Record{},
			messageIDs: []string{"msg_1"},
			wantCalls:  1,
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
			name:       "empty message ids short-circuit",
			messageIDs: nil,
			wantCalls:  0,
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
					ID: "use_decision", MessageID: "msg_1",
					Kind: domain.KindDecision, ProfileID: "dec", Model: "jev",
					Outcome: domain.OutcomeFailed, DurationMs: 300,
				}),
			},
			messageIDs: []string{"msg_1"},
			wantCalls:  1,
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
			name:        "repository error",
			msgErr:      errors.New("disk full"),
			messageIDs:  []string{"msg_1"},
			wantCalls:   1,
			wantErrText: "usage: message usages: disk full",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{msgRecords: tc.records, msgErr: tc.msgErr}
			svc := usageapp.NewService(repo)
			details, err := svc.MessageUsageDetails(context.Background(), tc.messageIDs)
			require.Equal(t, tc.wantCalls, repo.msgCalls)
			if tc.wantErrText != "" {
				require.ErrorContains(t, err, tc.wantErrText)
				require.Equal(t, usageapp.MessageUsageDetails{}, details)
				return
			}
			require.NoError(t, err)
			if tc.wantCalls > 0 {
				require.Equal(t, tc.messageIDs, repo.msgIDs)
			}
			require.Equal(t, domain.MessageUsagesForKnown(tc.records, tc.messageIDs), details.Report)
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
			ID: "use_llm", MessageID: "msg_1",
			Kind: domain.KindLLM, ProfileID: "llm", Model: "m",
			Outcome: domain.OutcomeOK, DurationMs: 100,
			TokensKnown: true,
			Tokens:      domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
			Pricing:     &domain.Pricing{InputPerMTok: ptrFloat(1), OutputPerMTok: ptrFloat(2)},
		}),
	}
	second := []domain.Record{
		mustUsageRecord(t, domain.Record{
			ID: "use_llm_next", MessageID: "msg_1",
			Kind: domain.KindLLM, ProfileID: "llm", Model: "m",
			Outcome: domain.OutcomeOK, DurationMs: 100,
			TokensKnown: true,
			Tokens:      domain.TokenUsage{PromptTokens: 50, CompletionTokens: 50, TotalTokens: 100},
			Pricing:     &domain.Pricing{InputPerMTok: ptrFloat(10), OutputPerMTok: ptrFloat(10)},
		}),
	}
	repo := &fakeRepo{msgSeq: [][]domain.Record{first, second}}
	svc := usageapp.NewService(repo)

	details, err := svc.MessageUsageDetails(context.Background(), []string{"msg_1"})
	require.NoError(t, err)
	require.Equal(t, 1, repo.msgCalls)
	require.Equal(t, int64(20), details.Costs["msg_1"].Micros)
	require.Len(t, details.Report.Messages, 1)
	require.Equal(t, int64(20), *details.Report.Messages[0].Groups[0].Cost.CostMicros)

	next, err := svc.MessageUsageDetails(context.Background(), []string{"msg_1"})
	require.NoError(t, err)
	require.Equal(t, 2, repo.msgCalls)
	require.Equal(t, int64(1000), next.Costs["msg_1"].Micros)
	require.Equal(t, int64(1000), *next.Report.Messages[0].Groups[0].Cost.CostMicros)
}

func TestMessageCostsUsesOnlyRequestedIDs(t *testing.T) {
	records := []domain.Record{
		mustUsageRecord(t, domain.Record{
			ID: "use_a", MessageID: "msg_a", Kind: domain.KindLLM, ProfileID: "p", Model: "m",
			Outcome: domain.OutcomeOK, DurationMs: 10,
			TokensKnown: true,
			Tokens:      domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5},
			Pricing:     &domain.Pricing{InputPerMTok: ptrFloat(1), OutputPerMTok: ptrFloat(2)},
		}),
		mustUsageRecord(t, domain.Record{
			ID: "use_b", MessageID: "msg_b", Kind: domain.KindLLM, ProfileID: "p", Model: "m",
			Outcome: domain.OutcomeOK, DurationMs: 10,
			TokensKnown: true,
			Tokens:      domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5},
			Pricing:     &domain.Pricing{InputPerMTok: ptrFloat(1), OutputPerMTok: ptrFloat(2)},
		}),
	}
	repo := &fakeRepo{msgRecords: records}
	svc := usageapp.NewService(repo)

	costs, err := svc.MessageCosts(context.Background(), []string{"msg_a"})
	require.NoError(t, err)
	require.Equal(t, []string{"msg_a"}, repo.msgIDs)
	require.Equal(t, 1, repo.msgCalls)
	require.Equal(t, int64(20), costs["msg_a"].Micros)
	require.Equal(t, domain.CostBreakdown{InputMicros: 10, OutputMicros: 10}, costs["msg_a"].Breakdown)

	empty, err := svc.MessageCosts(context.Background(), nil)
	require.NoError(t, err)
	require.NotNil(t, empty)
	require.Empty(t, empty)
	require.Equal(t, 1, repo.msgCalls)

	repo.msgErr = errors.New("boom")
	_, err = svc.MessageCosts(context.Background(), []string{"msg_a"})
	require.ErrorContains(t, err, "usage: message costs: boom")
}

func TestRecordsPageNormalizesLimit(t *testing.T) {
	repo := &fakeRepo{page: usageports.Page{Records: []domain.Record{}, NextCursor: "n"}}
	svc := usageapp.NewService(repo)

	got, err := svc.RecordsPage(context.Background(), "c", 0)
	require.NoError(t, err)
	require.Equal(t, "n", got.NextCursor)
	require.NotNil(t, got.Records)
	require.Equal(t, usageports.PageQuery{Cursor: "c", Limit: usageports.DefaultPageLimit}, repo.pageQuery)

	_, err = svc.RecordsPage(context.Background(), "", -5)
	require.NoError(t, err)
	require.Equal(t, usageports.DefaultPageLimit, repo.pageQuery.Limit)
	require.Empty(t, repo.pageQuery.Cursor)

	_, err = svc.RecordsPage(context.Background(), "c", usageports.MaxPageLimit+50)
	require.NoError(t, err)
	require.Equal(t, usageports.MaxPageLimit, repo.pageQuery.Limit)

	repo.page = usageports.Page{}
	got, err = svc.RecordsPage(context.Background(), "", 10)
	require.NoError(t, err)
	require.NotNil(t, got.Records)
	require.Empty(t, got.Records)
	require.Equal(t, 4, repo.pageCalls)
}

func TestRecordsPagePropagatesErrors(t *testing.T) {
	repo := &fakeRepo{pageErr: errors.New("cursor broke")}
	svc := usageapp.NewService(repo)
	_, err := svc.RecordsPage(context.Background(), "bad", 10)
	require.ErrorIs(t, err, repo.pageErr)
	require.ErrorContains(t, err, "usage: records page")
	require.Equal(t, 1, repo.pageCalls)

	repo = &fakeRepo{pageErr: usageports.ErrInvalidCursor}
	svc = usageapp.NewService(repo)
	_, err = svc.RecordsPage(context.Background(), "bad", 10)
	require.ErrorIs(t, err, usageports.ErrInvalidCursor)
}

func TestMessageUsageDetailsEmptyIDsDoesNotReadLedger(t *testing.T) {
	repo := &fakeRepo{}
	svc := usageapp.NewService(repo)
	got, err := svc.MessageUsageDetails(context.Background(), []string{})
	require.NoError(t, err)
	require.NotNil(t, got.Report.Messages)
	require.NotNil(t, got.Report.Unattributed)
	require.NotNil(t, got.Costs)
	require.Equal(t, 0, repo.msgCalls)
}
