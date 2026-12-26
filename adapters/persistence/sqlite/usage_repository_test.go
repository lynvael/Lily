package sqlite

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

func floatPtr(v float64) *float64 { return &v }
func int64Ptr(v int64) *int64     { return &v }

func convIDFromString(s string) convdomain.ConversationID {
	return convdomain.ConversationID(s)
}

func splitSQL(script string) []string {
	parts := strings.Split(script, ";")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func mustUsageRecord(t *testing.T, rec usagedomain.Record) usagedomain.Record {
	t.Helper()
	if rec.OccurredAt.IsZero() {
		rec.OccurredAt = testBaseTime
	}
	out, err := usagedomain.NewRecord(rec)
	require.NoError(t, err)
	return out
}

func seedConversation(t *testing.T, db *DB, conversationID string) {
	t.Helper()
	execSQL(t, db,
		`INSERT INTO conversations (id, title, created_at, updated_at) VALUES (?, 'Chat', 1, 1)`,
		conversationID,
	)
}

func TestUsageRepositoryAppendAndListOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	seedConversation(t, db, "conv_1")
	seedConversation(t, db, "conv_2")
	repo := NewUsageRepository(db)

	pricing := &usagedomain.Pricing{
		InputPerMTok:  floatPtr(3),
		OutputPerMTok: floatPtr(15),
	}
	llm := mustUsageRecord(t, usagedomain.Record{
		ID:             "use_1",
		ConversationID: "conv_1",
		MessageID:      "msg_1",
		Kind:           usagedomain.KindLLM,
		ProfileID:      "llm-main",
		Model:          "gpt-a",
		Outcome:        usagedomain.OutcomeOK,
		OccurredAt:     testBaseTime.Add(2 * time.Second),
		DurationMs:     1200,
		TTFTMs:         int64Ptr(250),
		TokensKnown:    true,
		Tokens: usagedomain.TokenUsage{
			PromptTokens: 1000, CompletionTokens: 200, TotalTokens: 1200,
			CachedPromptTokens: 100, CacheWriteTokens: 50, ReasoningTokens: 30,
		},
		Pricing: pricing,
	})
	tool := mustUsageRecord(t, usagedomain.Record{
		ID:             "use_2",
		ConversationID: "conv_1",
		MessageID:      "msg_1",
		Kind:           usagedomain.KindTool,
		Tool:           "create_conversation",
		Outcome:        usagedomain.OutcomeFailed,
		OccurredAt:     testBaseTime.Add(1 * time.Second),
		DurationMs:     40,
	})
	stt := mustUsageRecord(t, usagedomain.Record{
		ID:             "use_3",
		ConversationID: "conv_1",
		SessionID:      "vs_1",
		Kind:           usagedomain.KindSTT,
		ProfileID:      "stt-1",
		Model:          "whisper",
		Outcome:        usagedomain.OutcomeOK,
		OccurredAt:     testBaseTime.Add(3 * time.Second),
		DurationMs:     300,
		AudioInMs:      60_000,
		Pricing:        &usagedomain.Pricing{PerMinute: floatPtr(0.006)},
	})
	// Same occurred_at as the llm record; ordered by id.
	tie := mustUsageRecord(t, usagedomain.Record{
		ID:             "use_0",
		ConversationID: "conv_1",
		Kind:           usagedomain.KindTTS,
		ProfileID:      "tts-1",
		Model:          "voice",
		Outcome:        usagedomain.OutcomeCancelled,
		OccurredAt:     testBaseTime.Add(2 * time.Second),
		CharsIn:        12,
		AudioOutMs:     500,
	})
	other := mustUsageRecord(t, usagedomain.Record{
		ID:             "use_4",
		ConversationID: "conv_2",
		Kind:           usagedomain.KindLLM,
		ProfileID:      "llm-main",
		Model:          "gpt-a",
		Outcome:        usagedomain.OutcomeOK,
		OccurredAt:     testBaseTime,
	})

	require.NoError(t, repo.Append(ctx, []usagedomain.Record{llm, tool, stt, tie, other}))

	got, err := repo.ListByConversation(ctx, "conv_1")
	require.NoError(t, err)
	require.Equal(t, []usagedomain.Record{tool, tie, llm, stt}, got)

	// Round-trip exact pointer/nil fields.
	require.Equal(t, int64(250), *got[2].TTFTMs)
	require.Equal(t, "gpt-a", got[2].Model)
	require.True(t, got[2].TokensKnown)
	require.Equal(t, int64(1000*3+200*15), *got[2].CostMicros)
	require.NotNil(t, got[2].Pricing)
	require.Equal(t, 3.0, *got[2].Pricing.InputPerMTok)
	require.Nil(t, got[0].TTFTMs)
	require.Nil(t, got[0].Pricing)
	require.Nil(t, got[0].CostMicros)
	require.Equal(t, usagedomain.OutcomeCancelled, got[1].Outcome)

	empty, err := repo.ListByConversation(ctx, "conv_missing")
	require.NoError(t, err)
	require.NotNil(t, empty)
	require.Empty(t, empty)

	require.NoError(t, repo.Append(ctx, nil))
}

func TestUsageRepositoryDecisionDetailRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	seedConversation(t, db, "conv_1")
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
		Fallback:      "",
		Response:      json.RawMessage(rawResponse),
	}
	stt := mustUsageRecord(t, usagedomain.Record{
		ID: "use_1", ConversationID: "conv_1", MessageID: "msg_user_1", SessionID: "vs_1",
		Kind: usagedomain.KindSTT, ProfileID: "stt-1", Model: "whisper",
		Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime,
		DurationMs: 300, AudioInMs: 60_000,
	})
	tts := mustUsageRecord(t, usagedomain.Record{
		ID: "use_2", ConversationID: "conv_1", MessageID: "msg_reply_1", SessionID: "vs_1",
		Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
		Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime,
		TTFTMs: int64Ptr(120), CharsIn: 100, AudioOutMs: 500,
	})
	decision := mustUsageRecord(t, usagedomain.Record{
		ID: "use_3", ConversationID: "conv_1", MessageID: "msg_reply_1", SessionID: "vs_1",
		Kind: usagedomain.KindDecision, ProfileID: "dec-1", Model: "jev",
		Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime,
		DurationMs: 700, TokensKnown: true,
		Tokens:  usagedomain.TokenUsage{PromptTokens: 633, CompletionTokens: 73, TotalTokens: 706},
		Pricing: &usagedomain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(5)},
		Detail:  detail,
	})
	require.NoError(t, repo.Append(ctx, []usagedomain.Record{stt, tts, decision}))

	got, err := repo.ListByConversation(ctx, "conv_1")
	require.NoError(t, err)
	require.Len(t, got, 3)
	require.Equal(t, stt, got[0])
	require.Equal(t, tts, got[1])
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
	require.NotNil(t, read.Detail.Confidence)
	require.Equal(t, 0.82, *read.Detail.Confidence)
	require.NotNil(t, read.Detail.Threshold)
	require.Equal(t, 0.5, *read.Detail.Threshold)
	require.Equal(t, map[string]float64{"yield": 0.18, "retort": 0.82}, read.Detail.Probabilities)
}

func TestUsageRepositoryOutOfRangeDecisionDetailPersists(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	seedConversation(t, db, "conv_1")
	repo := NewUsageRepository(db)

	confidence := 1.2
	threshold := -0.1
	record := mustUsageRecord(t, usagedomain.Record{
		ID: "use_1", ConversationID: "conv_1", MessageID: "msg_1", SessionID: "vs_1",
		Kind: usagedomain.KindDecision, ProfileID: "dec-1", Model: "jev",
		Outcome: usagedomain.OutcomeFailed, OccurredAt: testBaseTime, DurationMs: 10,
		Detail: &usagedomain.DecisionDetail{
			QuestionKey:   "interruption_decision",
			ModelChoice:   "yield",
			Confidence:    &confidence,
			Threshold:     &threshold,
			Probabilities: map[string]float64{"yield": 1.5, "continue": -0.1},
			Effective:     "yield",
			Fallback:      "invalid_response",
			Response:      json.RawMessage(`{"id":"bad"}`),
		},
	})
	require.NoError(t, repo.Append(ctx, []usagedomain.Record{record}))

	got, err := repo.ListByConversation(ctx, "conv_1")
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.NotNil(t, got[0].Detail)
	require.Equal(t, 1.2, *got[0].Detail.Confidence)
	require.Equal(t, -0.1, *got[0].Detail.Threshold)
	require.Equal(t, map[string]float64{"yield": 1.5, "continue": -0.1}, got[0].Detail.Probabilities)
	require.Equal(t, "invalid_response", got[0].Detail.Fallback)
}

func TestUsageRepositoryLegacyNullDetailAndUnknownFields(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	seedConversation(t, db, "conv_1")
	execSQL(t, db, `INSERT INTO usage_records (
		id, conversation_id, message_id, kind, outcome, occurred_at, duration_ms, tokens_known, detail_json
	) VALUES ('use_legacy', 'conv_1', 'msg_1', 'decision', 'ok', 1000, 10, 0, NULL)`)
	execSQL(t, db, `INSERT INTO usage_records (
		id, conversation_id, message_id, kind, outcome, occurred_at, duration_ms, tokens_known, detail_json
	) VALUES ('use_future', 'conv_1', 'msg_1', 'decision', 'ok', 2000, 10, 0,
	          '{"effective":"yield","fallback":"cancelled","futureField":123}')`)

	got, err := NewUsageRepository(db).ListByConversation(ctx, "conv_1")
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, "use_legacy", got[0].ID)
	require.Nil(t, got[0].Detail)
	require.Equal(t, "use_future", got[1].ID)
	require.NotNil(t, got[1].Detail)
	require.Equal(t, "yield", got[1].Detail.Effective)
	require.Equal(t, "cancelled", got[1].Detail.Fallback)
}

func TestUsageRepositoryAppendRollsBackOnFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	seedConversation(t, db, "conv_1")
	repo := NewUsageRepository(db)

	first := mustUsageRecord(t, usagedomain.Record{
		ID: "use_1", ConversationID: "conv_1", Kind: usagedomain.KindTTS,
		ProfileID: "tts-1", Model: "v", Outcome: usagedomain.OutcomeOK,
		OccurredAt: testBaseTime, CharsIn: 10,
	})
	dup := first
	require.Error(t, repo.Append(ctx, []usagedomain.Record{first, dup}))
	require.Equal(t, 0, rowCount(t, db, "usage_records"))

	missingConv := first
	missingConv.ID = "use_2"
	missingConv.ConversationID = "conv_missing"
	require.Error(t, repo.Append(ctx, []usagedomain.Record{missingConv}))
}

func TestUsageRepositoryCascadeOnConversationDelete(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	seedConversation(t, db, "conv_1")
	seedConversation(t, db, "conv_2")
	repo := NewUsageRepository(db)

	rec1 := mustUsageRecord(t, usagedomain.Record{
		ID: "use_1", ConversationID: "conv_1", Kind: usagedomain.KindTTS,
		ProfileID: "tts-1", Model: "v", Outcome: usagedomain.OutcomeOK,
		OccurredAt: testBaseTime, CharsIn: 10,
	})
	rec2 := rec1
	rec2.ID = "use_2"
	rec2.ConversationID = "conv_2"
	require.NoError(t, repo.Append(ctx, []usagedomain.Record{rec1, rec2}))

	repoConv := NewConversationRepository(db)
	require.NoError(t, repoConv.Delete(ctx, convIDFromString("conv_1")))

	require.Equal(t, 1, rowCount(t, db, "usage_records"))
	got, err := repo.ListByConversation(ctx, "conv_2")
	require.NoError(t, err)
	require.Len(t, got, 1)
}

func TestUsageRepositoryCorruptData(t *testing.T) {
	t.Parallel()
	valid := `INSERT INTO usage_records (
		id, conversation_id, kind, outcome, occurred_at, duration_ms, tokens_known, total_tokens
	) VALUES ('use_1', 'conv_1', 'llm', 'ok', 1000, 10, 0, 0)`
	tests := []struct {
		name    string
		corrupt string
	}{
		{
			name:    "unknown kind",
			corrupt: `UPDATE usage_records SET kind = 'image' WHERE id = 'use_1'`,
		},
		{
			name:    "unknown outcome",
			corrupt: `UPDATE usage_records SET outcome = 'maybe' WHERE id = 'use_1'`,
		},
		{
			name:    "invalid tokens known flag",
			corrupt: `PRAGMA ignore_check_constraints = ON; UPDATE usage_records SET tokens_known = 2 WHERE id = 'use_1'`,
		},
		{
			name:    "negative tokens",
			corrupt: `PRAGMA ignore_check_constraints = ON; UPDATE usage_records SET prompt_tokens = -1 WHERE id = 'use_1'`,
		},
		{
			name:    "total tokens mismatch",
			corrupt: `UPDATE usage_records SET prompt_tokens = 5, completion_tokens = 5, total_tokens = 99 WHERE id = 'use_1'`,
		},
		{
			name:    "malformed pricing json",
			corrupt: `UPDATE usage_records SET pricing_json = '{' WHERE id = 'use_1'`,
		},
		{
			name:    "malformed detail json",
			corrupt: `UPDATE usage_records SET kind = 'decision', detail_json = '{' WHERE id = 'use_1'`,
		},
		{
			name:    "detail unknown effective",
			corrupt: `UPDATE usage_records SET kind = 'decision', detail_json = '{"effective":"dance"}' WHERE id = 'use_1'`,
		},
		{
			name:    "detail unknown fallback",
			corrupt: `UPDATE usage_records SET kind = 'decision', detail_json = '{"effective":"yield","fallback":"bogus"}' WHERE id = 'use_1'`,
		},
		{
			name:    "detail on non-decision record",
			corrupt: `UPDATE usage_records SET detail_json = '{"effective":"yield"}' WHERE id = 'use_1'`,
		},
		{
			name:    "detail wrong field type",
			corrupt: `UPDATE usage_records SET kind = 'decision', detail_json = '{"effective":"yield","confidence":"high"}' WHERE id = 'use_1'`,
		},
		{
			name:    "detail not an object",
			corrupt: `UPDATE usage_records SET kind = 'decision', detail_json = '[]' WHERE id = 'use_1'`,
		},
		{
			name:    "negative cost",
			corrupt: `PRAGMA ignore_check_constraints = ON; UPDATE usage_records SET cost_micros = -5 WHERE id = 'use_1'`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			seedConversation(t, db, "conv_1")
			execSQL(t, db, valid)
			execSQL(t, db, `PRAGMA ignore_check_constraints = ON`)
			for _, stmt := range splitSQL(tc.corrupt) {
				execSQL(t, db, stmt)
			}
			repo := NewUsageRepository(db)
			got, err := repo.ListByConversation(ctx, "conv_1")
			require.ErrorIs(t, err, ErrCorruptData)
			require.Nil(t, got)
		})
	}
}

func TestUsageSchemaConstraints(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	seedConversation(t, db, "conv_1")
	tests := []struct {
		name string
		stmt string
	}{
		{
			name: "unknown kind rejected",
			stmt: `INSERT INTO usage_records (id, conversation_id, kind, outcome, occurred_at, duration_ms, tokens_known) VALUES ('use_1', 'conv_1', 'image', 'ok', 1, 1, 0)`,
		},
		{
			name: "unknown outcome rejected",
			stmt: `INSERT INTO usage_records (id, conversation_id, kind, outcome, occurred_at, duration_ms, tokens_known) VALUES ('use_1', 'conv_1', 'llm', 'maybe', 1, 1, 0)`,
		},
		{
			name: "negative duration rejected",
			stmt: `INSERT INTO usage_records (id, conversation_id, kind, outcome, occurred_at, duration_ms, tokens_known) VALUES ('use_1', 'conv_1', 'llm', 'ok', 1, -1, 0)`,
		},
		{
			name: "negative ttft rejected",
			stmt: `INSERT INTO usage_records (id, conversation_id, kind, outcome, occurred_at, duration_ms, ttft_ms, tokens_known) VALUES ('use_1', 'conv_1', 'llm', 'ok', 1, 1, -1, 0)`,
		},
		{
			name: "negative cost rejected",
			stmt: `INSERT INTO usage_records (id, conversation_id, kind, outcome, occurred_at, duration_ms, tokens_known, cost_micros) VALUES ('use_1', 'conv_1', 'llm', 'ok', 1, 1, 0, -1)`,
		},
		{
			name: "missing conversation fails FK",
			stmt: `INSERT INTO usage_records (id, conversation_id, kind, outcome, occurred_at, duration_ms, tokens_known) VALUES ('use_1', 'conv_missing', 'llm', 'ok', 1, 1, 0)`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := db.sql.ExecContext(context.Background(), tc.stmt)
			require.Error(t, err)
		})
	}
}
