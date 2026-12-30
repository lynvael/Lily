package sqlite

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
	usageports "github.com/lynvael/Lily/internal/usage/ports"
)

func floatPtr(v float64) *float64 { return &v }
func int64Ptr(v int64) *int64     { return &v }

func mustUsageRecord(t *testing.T, rec usagedomain.Record) usagedomain.Record {
	t.Helper()
	if rec.OccurredAt.IsZero() {
		rec.OccurredAt = testBaseTime
	}
	out, err := usagedomain.NewRecord(rec)
	require.NoError(t, err)
	return out
}

func seedExistingMessage(t *testing.T, db *DB, id string) {
	t.Helper()
	base := testBaseTime.UnixMilli()
	execSQL(t, db,
		`INSERT INTO messages (id, role, content, status, created_at, updated_at)
		 VALUES (?, 'user', 'hi', 'completed', ?, ?)`, id, base, base)
}

func TestUsageRepositoryAppendAndPageOrderRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewUsageRepository(db)

	pricing := &usagedomain.Pricing{
		InputPerMTok:  floatPtr(3),
		OutputPerMTok: floatPtr(15),
	}
	llm := mustUsageRecord(t, usagedomain.Record{
		ID:          "use_1",
		MessageID:   "msg_1",
		Kind:        usagedomain.KindLLM,
		ProfileID:   "llm-main",
		Model:       "gpt-a",
		Outcome:     usagedomain.OutcomeOK,
		OccurredAt:  testBaseTime.Add(2 * time.Second),
		DurationMs:  1200,
		TTFTMs:      int64Ptr(250),
		TokensKnown: true,
		Tokens: usagedomain.TokenUsage{
			PromptTokens: 1000, CompletionTokens: 200, TotalTokens: 1200,
			CachedPromptTokens: 100, CacheWriteTokens: 50, ReasoningTokens: 30,
		},
		Pricing: pricing,
	})
	tool := mustUsageRecord(t, usagedomain.Record{
		ID:         "use_2",
		MessageID:  "msg_1",
		Kind:       usagedomain.KindTool,
		Tool:       "lookup",
		Outcome:    usagedomain.OutcomeFailed,
		OccurredAt: testBaseTime.Add(1 * time.Second),
		DurationMs: 40,
	})
	stt := mustUsageRecord(t, usagedomain.Record{
		ID:         "use_3",
		MessageID:  "msg_1",
		SessionID:  "vs_1",
		Kind:       usagedomain.KindSTT,
		ProfileID:  "stt-1",
		Model:      "whisper",
		Outcome:    usagedomain.OutcomeOK,
		OccurredAt: testBaseTime.Add(3 * time.Second),
		DurationMs: 300,
		AudioInMs:  60_000,
		Pricing:    &usagedomain.Pricing{PerMinute: floatPtr(0.006)},
	})
	tie := mustUsageRecord(t, usagedomain.Record{
		ID:         "use_0",
		Kind:       usagedomain.KindTTS,
		ProfileID:  "tts-1",
		Model:      "voice",
		Outcome:    usagedomain.OutcomeCancelled,
		OccurredAt: testBaseTime.Add(2 * time.Second),
		CharsIn:    12,
		AudioOutMs: 500,
	})
	oldest := mustUsageRecord(t, usagedomain.Record{
		ID:         "use_4",
		Kind:       usagedomain.KindLLM,
		ProfileID:  "llm-main",
		Model:      "gpt-a",
		Outcome:    usagedomain.OutcomeOK,
		OccurredAt: testBaseTime,
	})

	require.NoError(t, repo.Append(ctx, []usagedomain.Record{llm, tool, stt, tie, oldest}))
	require.NoError(t, repo.Append(ctx, nil))

	var got []usagedomain.Record
	cursor := ""
	for {
		page, err := repo.ListPage(ctx, usageports.PageQuery{Cursor: cursor, Limit: 2})
		require.NoError(t, err)
		require.LessOrEqual(t, len(page.Records), 2)
		got = append(got, page.Records...)
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	require.Equal(t, []usagedomain.Record{oldest, tool, tie, llm, stt}, got)
	require.Equal(t, int64(250), *got[3].TTFTMs)
	require.Equal(t, "gpt-a", got[3].Model)
	require.True(t, got[3].TokensKnown)
	require.Equal(t, int64(1000*3+200*15), *got[3].CostMicros)
	require.NotNil(t, got[3].Pricing)
	require.Equal(t, 3.0, *got[3].Pricing.InputPerMTok)
	require.Nil(t, got[1].TTFTMs)
	require.Nil(t, got[1].Pricing)
	require.Nil(t, got[1].CostMicros)
	require.Equal(t, usagedomain.OutcomeCancelled, got[2].Outcome)

	empty, err := repo.ListPage(ctx, usageports.PageQuery{Cursor: encodeUsageCursor(testBaseTime.Add(time.Hour).UnixMilli(), "use_zzz")})
	require.NoError(t, err)
	require.NotNil(t, empty.Records)
	require.Empty(t, empty.Records)
	require.Empty(t, empty.NextCursor)
}

func TestUsageRepositoryPageLimitsAndInvalidCursor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewUsageRepository(db)
	const total = usageports.MaxPageLimit + 5
	records := make([]usagedomain.Record, 0, total)
	for i := 0; i < total; i++ {
		records = append(records, mustUsageRecord(t, usagedomain.Record{
			ID:         fmt.Sprintf("use_%04d", i),
			Kind:       usagedomain.KindTTS,
			ProfileID:  "tts",
			Model:      "voice",
			Outcome:    usagedomain.OutcomeOK,
			OccurredAt: testBaseTime.Add(time.Duration(i) * time.Millisecond),
			CharsIn:    1,
		}))
	}
	require.NoError(t, repo.Append(ctx, records))

	page, err := repo.ListPage(ctx, usageports.PageQuery{})
	require.NoError(t, err)
	require.Len(t, page.Records, usageports.DefaultPageLimit)
	require.NotEmpty(t, page.NextCursor)

	clamped, err := repo.ListPage(ctx, usageports.PageQuery{Limit: 10_000})
	require.NoError(t, err)
	require.Len(t, clamped.Records, usageports.MaxPageLimit)
	require.NotEmpty(t, clamped.NextCursor)

	last, err := repo.ListPage(ctx, usageports.PageQuery{Cursor: clamped.NextCursor, Limit: 100})
	require.NoError(t, err)
	require.Len(t, last.Records, 5)
	require.Empty(t, last.NextCursor)

	valid := page.NextCursor
	invalid := []string{
		"not-a-cursor",
		"AAAA",
		valid[:len(valid)-1],
		valid + "x",
		encodeRawUsageCursor(`{"v":1,"at":1,"id":""}`),
		encodeRawUsageCursor(`{"v":2,"at":1,"id":"use_1"}`),
		encodeRawUsageCursor(`{"at":1,"id":"use_1"}`),
		encodeRawUsageCursor(`{"v":1,"id":"use_1"}`),
		encodeRawUsageCursor(`[]`),
	}
	for _, cursor := range invalid {
		_, err := repo.ListPage(ctx, usageports.PageQuery{Cursor: cursor})
		require.ErrorIs(t, err, usageports.ErrInvalidCursor, "cursor %q", cursor)
	}
}

func TestUsageRepositoryListPageStableUnderAppends(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewUsageRepository(db)
	records := make([]usagedomain.Record, 0, 5)
	for i := 0; i < 5; i++ {
		records = append(records, mustUsageRecord(t, usagedomain.Record{
			ID:         fmt.Sprintf("use_%d", i+1),
			Kind:       usagedomain.KindTTS,
			ProfileID:  "tts",
			Model:      "voice",
			Outcome:    usagedomain.OutcomeOK,
			OccurredAt: testBaseTime.Add(time.Duration(i) * time.Second),
			CharsIn:    1,
		}))
	}
	require.NoError(t, repo.Append(ctx, records))

	page1, err := repo.ListPage(ctx, usageports.PageQuery{Limit: 2})
	require.NoError(t, err)
	require.Equal(t, []string{"use_1", "use_2"}, usageIDs(page1.Records))
	require.NotEmpty(t, page1.NextCursor)

	later := make([]usagedomain.Record, 0, 2)
	for i := 5; i < 7; i++ {
		later = append(later, mustUsageRecord(t, usagedomain.Record{
			ID:         fmt.Sprintf("use_%d", i+1),
			Kind:       usagedomain.KindTTS,
			ProfileID:  "tts",
			Model:      "voice",
			Outcome:    usagedomain.OutcomeOK,
			OccurredAt: testBaseTime.Add(time.Duration(i) * time.Second),
			CharsIn:    1,
		}))
	}
	require.NoError(t, repo.Append(ctx, later))

	page2, err := repo.ListPage(ctx, usageports.PageQuery{Cursor: page1.NextCursor, Limit: 2})
	require.NoError(t, err)
	require.Equal(t, []string{"use_3", "use_4"}, usageIDs(page2.Records))
	require.NotEmpty(t, page2.NextCursor)

	page3, err := repo.ListPage(ctx, usageports.PageQuery{Cursor: page2.NextCursor, Limit: 2})
	require.NoError(t, err)
	require.Equal(t, []string{"use_5", "use_6"}, usageIDs(page3.Records))
	require.NotEmpty(t, page3.NextCursor)

	page4, err := repo.ListPage(ctx, usageports.PageQuery{Cursor: page3.NextCursor, Limit: 2})
	require.NoError(t, err)
	require.Equal(t, []string{"use_7"}, usageIDs(page4.Records))
	require.Empty(t, page4.NextCursor)
}

func TestUsageRepositoryAppendRollsBackOnFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewUsageRepository(db)

	base := mustUsageRecord(t, usagedomain.Record{
		ID:         "use_1",
		Kind:       usagedomain.KindTTS,
		ProfileID:  "tts-1",
		Model:      "v",
		Outcome:    usagedomain.OutcomeOK,
		OccurredAt: testBaseTime,
		CharsIn:    10,
	})
	dup := base
	require.Error(t, repo.Append(ctx, []usagedomain.Record{base, dup}))
	require.Equal(t, 0, rowCount(t, db, "usage_records"))

	// Duplicate in a later insert batch rolls back the whole batch.
	batch := make([]usagedomain.Record, 0, usageInsertBatchSize+5)
	for i := 0; i < usageInsertBatchSize+5; i++ {
		rec := base
		rec.ID = fmt.Sprintf("use_batch_%03d", i)
		if i == usageInsertBatchSize+4 {
			rec.ID = "use_batch_000"
		}
		rec.OccurredAt = testBaseTime.Add(time.Duration(i) * time.Millisecond)
		validated, err := usagedomain.NewRecord(rec)
		require.NoError(t, err)
		batch = append(batch, validated)
	}
	require.Error(t, repo.Append(ctx, batch))
	require.Equal(t, 0, rowCount(t, db, "usage_records"))

	invalid := base
	invalid.ID = "use_invalid"
	invalid.Kind = usagedomain.Kind("image")
	require.Error(t, repo.Append(ctx, []usagedomain.Record{invalid}))
	require.Equal(t, 0, rowCount(t, db, "usage_records"))

	badDetail := mustUsageRecord(t, usagedomain.Record{
		ID:         "use_bad_detail",
		Kind:       usagedomain.KindSTT,
		Outcome:    usagedomain.OutcomeOK,
		OccurredAt: testBaseTime,
	})
	badDetail.Detail = &usagedomain.DecisionDetail{Effective: "yield"}
	require.Error(t, repo.Append(ctx, []usagedomain.Record{badDetail}))
	require.Equal(t, 0, rowCount(t, db, "usage_records"))
}

func TestUsageRepositorySummaryGlobalAndUnattributed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewUsageRepository(db)
	seedExistingMessage(t, db, "msg_existing")

	records := []usagedomain.Record{
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_1", MessageID: "msg_existing", Kind: usagedomain.KindLLM,
			ProfileID: "llm-main", Model: "gpt-a", Outcome: usagedomain.OutcomeOK,
			OccurredAt: testBaseTime.Add(time.Second), DurationMs: 1200, TTFTMs: int64Ptr(250),
			TokensKnown: true,
			Tokens: usagedomain.TokenUsage{
				PromptTokens: 1000, CompletionTokens: 200, TotalTokens: 1200,
				CachedPromptTokens: 100, CacheWriteTokens: 50, ReasoningTokens: 30,
			},
			Pricing: &usagedomain.Pricing{InputPerMTok: floatPtr(3), OutputPerMTok: floatPtr(15)},
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_2", MessageID: "msg_existing", Kind: usagedomain.KindTool,
			Tool: "lookup", Outcome: usagedomain.OutcomeFailed,
			OccurredAt: testBaseTime.Add(2 * time.Second), DurationMs: 40,
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_3", MessageID: "", SessionID: "vs_1", Kind: usagedomain.KindSTT,
			ProfileID: "stt-1", Model: "whisper", Outcome: usagedomain.OutcomeOK,
			OccurredAt: testBaseTime.Add(3 * time.Second), DurationMs: 300, AudioInMs: 60_000,
			Pricing: &usagedomain.Pricing{PerMinute: floatPtr(0.006)},
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_4", MessageID: "msg_orphan", Kind: usagedomain.KindTTS,
			ProfileID: "tts-1", Model: "voice", Outcome: usagedomain.OutcomeCancelled,
			OccurredAt: testBaseTime.Add(4 * time.Second), TTFTMs: int64Ptr(120),
			CharsIn: 100, AudioOutMs: 500,
			Pricing: &usagedomain.Pricing{PerMChar: floatPtr(15)},
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_5", MessageID: "msg_existing", SessionID: "vs_1", Kind: usagedomain.KindDecision,
			ProfileID: "dec-1", Model: "jev", Outcome: usagedomain.OutcomeFailed,
			OccurredAt: testBaseTime.Add(5 * time.Second), DurationMs: 700,
			TokensKnown: true,
			Tokens:      usagedomain.TokenUsage{PromptTokens: 633, CompletionTokens: 73},
			Pricing:     &usagedomain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(5)},
			Detail: &usagedomain.DecisionDetail{
				QuestionKey: "interruption_decision", ModelChoice: "yield",
				Effective: "yield", Fallback: "invalid_response",
			},
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_6", MessageID: "msg_orphan_tool", Kind: usagedomain.KindTool,
			Tool: "tool_x", Outcome: usagedomain.OutcomeOK,
			OccurredAt: testBaseTime.Add(6 * time.Second), DurationMs: 10,
		}),
	}
	require.NoError(t, repo.Append(ctx, records))

	summary, err := repo.Summary(ctx)
	require.NoError(t, err)
	expected := usagedomain.Summarize(records)
	require.Equal(t, expected, summary)

	unattributed, err := repo.ListUnattributed(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"use_3", "use_4", "use_6"}, usageIDs(unattributed))
	require.Equal(t, []usagedomain.Record{records[2], records[3], records[5]}, unattributed)

	// Deleting an attributed message turns its records into orphans.
	execSQL(t, db, `DELETE FROM messages WHERE id = 'msg_existing'`)
	unattributed, err = repo.ListUnattributed(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"use_1", "use_2", "use_3", "use_4", "use_5", "use_6"}, usageIDs(unattributed))

	// Summary is global and includes orphan/unattributed records.
	summaryAfter, err := repo.Summary(ctx)
	require.NoError(t, err)
	require.Equal(t, summary, summaryAfter)
}

func TestUsageRepositorySummaryEmptyAndCorrupt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewUsageRepository(db)
	empty, err := repo.Summary(ctx)
	require.NoError(t, err)
	require.Equal(t, usagedomain.Summarize(nil), empty)

	rec := mustUsageRecord(t, usagedomain.Record{
		ID: "use_1", Kind: usagedomain.KindLLM, ProfileID: "p", Model: "m",
		Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime, DurationMs: 10,
	})
	require.NoError(t, repo.Append(ctx, []usagedomain.Record{rec}))
	corruptCases := []string{
		`UPDATE usage_records SET kind = 'image' WHERE id = 'use_1'`,
		`UPDATE usage_records SET outcome = 'maybe' WHERE id = 'use_1'`,
		`PRAGMA ignore_check_constraints = ON; UPDATE usage_records SET tokens_known = 2 WHERE id = 'use_1'`,
		`UPDATE usage_records SET prompt_tokens = 1, completion_tokens = 1, total_tokens = 99 WHERE id = 'use_1'`,
		`PRAGMA ignore_check_constraints = ON; UPDATE usage_records SET cost_micros = -5 WHERE id = 'use_1'`,
	}
	for _, statement := range corruptCases {
		t.Run(statement, func(t *testing.T) {
			db := newTestDB(t)
			repo := NewUsageRepository(db)
			require.NoError(t, repo.Append(ctx, []usagedomain.Record{rec}))
			execSQL(t, db, `PRAGMA ignore_check_constraints = ON`)
			for _, stmt := range splitSQLScript(statement) {
				if strings.TrimSpace(stmt) == "PRAGMA ignore_check_constraints = ON" {
					continue
				}
				execSQL(t, db, stmt)
			}
			_, err := repo.Summary(ctx)
			require.ErrorIs(t, err, ErrCorruptData)
		})
	}
}

func TestUsageRepositoryDecisionDetailRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewUsageRepository(db)

	confidence := 0.82
	threshold := 0.5
	rawResponse := `{"id": "rai-dec-1",
		"model": "typesafe/jev-1.16",
		"provider": "TypeSafe",
		"answers": {"interruption_decision": {"type": "choice", "choice": "retort", "confidence": 0.82}},
		"usage": {"input_tokens": 633, "output_tokens": 73}}`
	detail := &usagedomain.DecisionDetail{
		QuestionKey:   "interruption_decision",
		ModelChoice:   "retort",
		Confidence:    &confidence,
		Threshold:     &threshold,
		Probabilities: map[string]float64{"yield": 0.18, "retort": 0.82},
		ResponseID:    "rai-dec-1",
		Model:         "typesafe/jev-1.16",
		Provider:      "TypeSafe",
		Effective:     "retort",
		Response:      json.RawMessage(rawResponse),
	}
	stt := mustUsageRecord(t, usagedomain.Record{
		ID: "use_1", MessageID: "msg_user_1", SessionID: "vs_1",
		Kind: usagedomain.KindSTT, ProfileID: "stt-1", Model: "whisper",
		Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime,
		DurationMs: 300, AudioInMs: 60_000,
	})
	tts := mustUsageRecord(t, usagedomain.Record{
		ID: "use_2", MessageID: "msg_reply_1", SessionID: "vs_1",
		Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
		Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime,
		TTFTMs: int64Ptr(120), CharsIn: 100, AudioOutMs: 500,
	})
	decision := mustUsageRecord(t, usagedomain.Record{
		ID: "use_3", MessageID: "msg_reply_1", SessionID: "vs_1",
		Kind: usagedomain.KindDecision, ProfileID: "dec-1", Model: "jev",
		Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime,
		DurationMs: 700, TokensKnown: true,
		Tokens:  usagedomain.TokenUsage{PromptTokens: 633, CompletionTokens: 73, TotalTokens: 706},
		Pricing: &usagedomain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(5)},
		Detail:  detail,
	})
	require.NoError(t, repo.Append(ctx, []usagedomain.Record{stt, tts, decision}))
	page, err := repo.ListPage(ctx, usageports.PageQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Records, 3)
	got := page.Records
	require.Nil(t, got[0].Detail)
	require.Nil(t, got[1].Detail)
	read := got[2]
	require.NotNil(t, read.Detail)
	expectedDetail := *detail
	expectedDetail.Response = read.Detail.Response
	expectedDecision := decision
	expectedDecision.Detail = &expectedDetail
	require.Equal(t, expectedDecision, read)
	require.JSONEq(t, rawResponse, string(read.Detail.Response))

	// Out-of-range finite confidence/threshold and probabilities persist.
	outOfRange := mustUsageRecord(t, usagedomain.Record{
		ID: "use_4", MessageID: "msg_1", SessionID: "vs_1",
		Kind: usagedomain.KindDecision, ProfileID: "dec-1", Model: "jev",
		Outcome: usagedomain.OutcomeFailed, OccurredAt: testBaseTime.Add(time.Second), DurationMs: 10,
		Detail: &usagedomain.DecisionDetail{
			QuestionKey: "interruption_decision", ModelChoice: "yield",
			Confidence: floatPtr(1.2), Threshold: floatPtr(-0.1),
			Probabilities: map[string]float64{"yield": 1.5, "continue": -0.1},
			Effective:     "yield", Fallback: "invalid_response",
			Response: json.RawMessage(`{"id":"bad"}`),
		},
	})
	require.NoError(t, repo.Append(ctx, []usagedomain.Record{outOfRange}))
	page, err = repo.ListPage(ctx, usageports.PageQuery{Cursor: encodeUsageCursor(testBaseTime.UnixMilli(), "use_3"), Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Records, 1)
	require.Equal(t, 1.2, *page.Records[0].Detail.Confidence)
	require.Equal(t, -0.1, *page.Records[0].Detail.Threshold)
	require.Equal(t, map[string]float64{"yield": 1.5, "continue": -0.1}, page.Records[0].Detail.Probabilities)
}

func TestUsageRepositoryLegacyNullDetailAndUnknownFields(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	execSQL(t, db, `INSERT INTO usage_records (
		id, message_id, kind, outcome, occurred_at, duration_ms, tokens_known, detail_json
	) VALUES ('use_legacy', 'msg_1', 'decision', 'ok', 1000, 10, 0, NULL)`)
	execSQL(t, db, `INSERT INTO usage_records (
		id, message_id, kind, outcome, occurred_at, duration_ms, tokens_known, detail_json
	) VALUES ('use_future', 'msg_1', 'decision', 'ok', 2000, 10, 0,
	          '{"effective":"yield","fallback":"cancelled","futureField":123}')`)

	page, err := NewUsageRepository(db).ListPage(ctx, usageports.PageQuery{})
	require.NoError(t, err)
	require.Len(t, page.Records, 2)
	require.Nil(t, page.Records[0].Detail)
	require.NotNil(t, page.Records[1].Detail)
	require.Equal(t, "yield", page.Records[1].Detail.Effective)
	require.Equal(t, "cancelled", page.Records[1].Detail.Fallback)
}

func TestUsageRepositoryListByMessageIDsAndNoFullLedger(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewUsageRepository(db)
	seedExistingMessage(t, db, "msg_a")
	seedExistingMessage(t, db, "msg_b")

	record := func(id, messageID string, offset time.Duration) usagedomain.Record {
		return mustUsageRecord(t, usagedomain.Record{
			ID: id, MessageID: messageID, Kind: usagedomain.KindLLM,
			ProfileID: "p", Model: "m", Outcome: usagedomain.OutcomeOK,
			OccurredAt: testBaseTime.Add(offset), DurationMs: 10, TokensKnown: true,
			Tokens:  usagedomain.TokenUsage{PromptTokens: 10, CompletionTokens: 20},
			Pricing: &usagedomain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(2)},
		})
	}
	recA1 := record("use_a1", "msg_a", 2*time.Second)
	recA2 := record("use_a2", "msg_a", 1*time.Second)
	recB := record("use_b", "msg_b", 2*time.Second)
	recEmpty := record("use_empty", "", 0)
	recOrphan := record("use_orphan", "msg_missing", 3*time.Second)
	recOther := record("use_other", "msg_other", 4*time.Second)
	require.NoError(t, repo.Append(ctx, []usagedomain.Record{
		recA1, recA2, recB, recEmpty, recOrphan, recOther,
	}))
	// Corrupt an unrelated record; per-message lookup must not read it.
	execSQL(t, db, `UPDATE usage_records SET detail_json = '{' WHERE id = 'use_other'`)

	got, err := repo.ListByMessageIDs(ctx, []string{"msg_b", "msg_a", "msg_a", ""})
	require.NoError(t, err)
	require.Equal(t, []usagedomain.Record{recA2, recA1, recB}, got)

	empty, err := repo.ListByMessageIDs(ctx, nil)
	require.NoError(t, err)
	require.NotNil(t, empty)
	require.Empty(t, empty)

	unknown, err := repo.ListByMessageIDs(ctx, []string{"", "msg_unknown"})
	require.NoError(t, err)
	require.NotNil(t, unknown)
	require.Empty(t, unknown)

	// Costs computed from the requested records only match domain.MessageCosts.
	costs := usagedomain.MessageCosts(got)
	require.Contains(t, costs, "msg_a")
	require.Contains(t, costs, "msg_b")
	require.Equal(t, int64(10*1+20*2)*2, costs["msg_a"].Micros)
	require.NotContains(t, costs, "msg_other")
}

func TestUsageRepositoryListByMessageIDsBatched(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewUsageRepository(db)
	const total = usageMessageLookupBatchSize + 5
	records := make([]usagedomain.Record, 0, total)
	ids := make([]string, 0, total)
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("msg_batch_%04d", i)
		ids = append(ids, id)
		occurred := testBaseTime.Add(time.Duration(i/2) * time.Second)
		records = append(records, mustUsageRecord(t, usagedomain.Record{
			ID: fmt.Sprintf("use_batch_%04d", i), MessageID: id,
			Kind: usagedomain.KindTTS, ProfileID: "tts", Model: "voice",
			Outcome: usagedomain.OutcomeOK, OccurredAt: occurred, CharsIn: 1,
		}))
	}
	require.NoError(t, repo.Append(ctx, records))
	// Request in reverse order; result must be ordered by (occurred_at, id).
	reversed := make([]string, len(ids))
	for i := range ids {
		reversed[len(ids)-1-i] = ids[i]
	}
	got, err := repo.ListByMessageIDs(ctx, reversed)
	require.NoError(t, err)
	require.Len(t, got, total)
	for i := 1; i < len(got); i++ {
		prev, cur := got[i-1], got[i]
		if prev.OccurredAt.Equal(cur.OccurredAt) {
			require.Less(t, prev.ID, cur.ID)
		} else {
			require.True(t, prev.OccurredAt.Before(cur.OccurredAt))
		}
	}
}

func TestUsageRepositoryCorruptData(t *testing.T) {
	t.Parallel()
	ignoredCheck := func(t *testing.T, db *DB, query string) {
		t.Helper()
		execSQL(t, db, `PRAGMA ignore_check_constraints = ON`)
		execSQL(t, db, query)
	}
	validID := "use_1"
	tests := []struct {
		name    string
		corrupt func(t *testing.T, db *DB)
	}{
		{
			name: "unknown kind",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE usage_records SET kind = 'image' WHERE id = 'use_1'`)
			},
		},
		{
			name: "unknown outcome",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE usage_records SET outcome = 'maybe' WHERE id = 'use_1'`)
			},
		},
		{
			name: "invalid tokens known flag",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE usage_records SET tokens_known = 2 WHERE id = 'use_1'`)
			},
		},
		{
			name: "negative tokens",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE usage_records SET prompt_tokens = -1 WHERE id = 'use_1'`)
			},
		},
		{
			name: "total tokens mismatch",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE usage_records SET prompt_tokens = 5, completion_tokens = 5, total_tokens = 99 WHERE id = 'use_1'`)
			},
		},
		{
			name: "malformed pricing json",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE usage_records SET pricing_json = '{' WHERE id = 'use_1'`)
			},
		},
		{
			name: "malformed detail json",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE usage_records SET kind = 'decision', detail_json = '{' WHERE id = 'use_1'`)
			},
		},
		{
			name: "detail unknown effective",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE usage_records SET kind = 'decision', detail_json = '{"effective":"dance"}' WHERE id = 'use_1'`)
			},
		},
		{
			name: "detail unknown fallback",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE usage_records SET kind = 'decision', detail_json = '{"effective":"yield","fallback":"bogus"}' WHERE id = 'use_1'`)
			},
		},
		{
			name: "detail on non-decision record",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE usage_records SET detail_json = '{"effective":"yield"}' WHERE id = 'use_1'`)
			},
		},
		{
			name: "detail wrong field type",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE usage_records SET kind = 'decision', detail_json = '{"effective":"yield","confidence":"high"}' WHERE id = 'use_1'`)
			},
		},
		{
			name: "detail not an object",
			corrupt: func(t *testing.T, db *DB) {
				execSQL(t, db, `UPDATE usage_records SET kind = 'decision', detail_json = '[]' WHERE id = 'use_1'`)
			},
		},
		{
			name: "negative cost",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE usage_records SET cost_micros = -5 WHERE id = 'use_1'`)
			},
		},
		{
			name: "negative duration",
			corrupt: func(t *testing.T, db *DB) {
				ignoredCheck(t, db, `UPDATE usage_records SET duration_ms = -1 WHERE id = 'use_1'`)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			execSQL(t, db, `INSERT INTO usage_records (
				id, message_id, kind, outcome, occurred_at, duration_ms, tokens_known, total_tokens
			) VALUES (?, 'msg_1', 'llm', 'ok', 1000, 10, 0, 0)`, validID)
			tc.corrupt(t, db)
			repo := NewUsageRepository(db)
			page, err := repo.ListPage(ctx, usageports.PageQuery{Limit: 10})
			require.ErrorIs(t, err, ErrCorruptData)
			require.Nil(t, page.Records)

			_, err = repo.ListByMessageIDs(ctx, []string{"msg_1"})
			require.ErrorIs(t, err, ErrCorruptData)

			_, err = repo.ListUnattributed(ctx)
			if tc.name == "negative duration" || tc.name == "negative tokens" ||
				tc.name == "invalid tokens known flag" || tc.name == "unknown kind" ||
				tc.name == "unknown outcome" || tc.name == "total tokens mismatch" ||
				tc.name == "malformed pricing json" || tc.name == "malformed detail json" ||
				tc.name == "detail unknown effective" || tc.name == "detail unknown fallback" ||
				tc.name == "detail on non-decision record" || tc.name == "detail wrong field type" ||
				tc.name == "detail not an object" || tc.name == "negative cost" {
				require.ErrorIs(t, err, ErrCorruptData)
			}
		})
	}
}

func TestUsageRepositoryQueriesUseIndexes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewUsageRepository(db)
	require.NoError(t, repo.Append(ctx, []usagedomain.Record{mustUsageRecord(t, usagedomain.Record{
		ID: "use_1", MessageID: "msg_1", Kind: usagedomain.KindLLM, ProfileID: "p", Model: "m",
		Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime, DurationMs: 1,
	})}))
	query := `SELECT ` + usageSelectColumns + ` FROM usage_records WHERE message_id IN (?, ?)`
	plans := []struct {
		name  string
		query string
		args  []any
		want  string
	}{
		{name: "oldest page", query: usagePageOldestSQL, args: []any{50}, want: "idx_usage_records_occurred_id"},
		{name: "after cursor page", query: usagePageAfterSQL, args: []any{int64(1), "use_0", 50}, want: "idx_usage_records_occurred_id"},
		{name: "by message ids", query: query, args: []any{"msg_a", "msg_b"}, want: "idx_usage_records_message_id"},
		{name: "unattributed", query: usageUnattributedSQL, want: "idx_usage_records_occurred_id"},
	}
	for _, tc := range plans {
		t.Run(tc.name, func(t *testing.T) {
			details := explainQueryPlan(t, db, tc.query, tc.args...)
			joined := strings.Join(details, "\n")
			require.NotContains(t, joined, "TEMP B-TREE", "unexpected sort: %s", joined)
			require.Contains(t, joined, tc.want, "expected index %s: %s", tc.want, joined)
		})
	}
}

func TestUsageRepositoryConcurrentAppendAndRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewUsageRepository(db)
	const workers = 6
	const perWorker = 20
	workerRecords := make([][]usagedomain.Record, workers)
	for w := 0; w < workers; w++ {
		workerRecords[w] = make([]usagedomain.Record, 0, perWorker)
		for i := 0; i < perWorker; i++ {
			workerRecords[w] = append(workerRecords[w], mustUsageRecord(t, usagedomain.Record{
				ID:         fmt.Sprintf("use_w%d_%02d", w, i),
				MessageID:  fmt.Sprintf("msg_w%d_%02d", w, i),
				Kind:       usagedomain.KindTTS,
				ProfileID:  "tts",
				Model:      "voice",
				Outcome:    usagedomain.OutcomeOK,
				OccurredAt: testBaseTime.Add(time.Duration(w*perWorker+i) * time.Millisecond),
				CharsIn:    1,
			}))
		}
	}

	var wg sync.WaitGroup
	errCh := make(chan error, workers*2)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for _, rec := range workerRecords[w] {
				if err := repo.Append(ctx, []usagedomain.Record{rec}); err != nil {
					errCh <- err
					return
				}
			}
		}(w)
	}
	for w := 0; w < 2; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				if _, err := repo.ListPage(ctx, usageports.PageQuery{Limit: 10}); err != nil {
					errCh <- err
					return
				}
				if _, err := repo.Summary(ctx); err != nil {
					errCh <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		require.NoError(t, err)
	}
	require.Equal(t, workers*perWorker, rowCount(t, db, "usage_records"))
	summary, err := repo.Summary(ctx)
	require.NoError(t, err)
	require.Equal(t, workers*perWorker, summary.Overall.TTSPhrases)
}

func usageIDs(records []usagedomain.Record) []string {
	out := make([]string, len(records))
	for i, rec := range records {
		out[i] = rec.ID
	}
	return out
}

func encodeRawUsageCursor(raw string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}
