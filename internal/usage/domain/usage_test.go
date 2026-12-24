package domain_test

import (
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/usage/domain"
)

var testTime = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

func floatPtr(v float64) *float64 { return &v }
func int64Ptr(v int64) *int64     { return &v }

func baseRecord(kind domain.Kind) domain.Record {
	return domain.Record{
		ID:             "use_00000000-0000-7000-8000-000000000001",
		ConversationID: "conv_1",
		Kind:           kind,
		Outcome:        domain.OutcomeOK,
		OccurredAt:     testTime,
	}
}

func TestNewRecordCostMath(t *testing.T) {
	pricing := &domain.Pricing{
		InputPerMTok:       floatPtr(3),
		OutputPerMTok:      floatPtr(15),
		CachedInputPerMTok: floatPtr(0.3),
		CacheWritePerMTok:  floatPtr(3.75),
	}

	tests := []struct {
		name     string
		record   domain.Record
		wantCost *int64
	}{
		{
			name: "llm uncached input and output",
			record: func() domain.Record {
				rec := baseRecord(domain.KindLLM)
				rec.TokensKnown = true
				rec.Tokens = domain.TokenUsage{PromptTokens: 1_000_000, CompletionTokens: 100_000}
				rec.Pricing = pricing
				return rec
			}(),
			wantCost: int64Ptr(3_000_000 + 1_500_000),
		},
		{
			name: "llm cached and cache write separate prices",
			record: func() domain.Record {
				rec := baseRecord(domain.KindLLM)
				rec.TokensKnown = true
				rec.Tokens = domain.TokenUsage{
					PromptTokens:       1_000_000,
					CachedPromptTokens: 400_000,
					CacheWriteTokens:   100_000,
					CompletionTokens:   10,
				}
				rec.Pricing = pricing
				return rec
			}(),
			wantCost: int64Ptr(500_000*3 + 400_000*0.3 + 100_000*3.75 + 10*15),
		},
		{
			name: "llm cached price falls back to input price",
			record: func() domain.Record {
				rec := baseRecord(domain.KindLLM)
				rec.TokensKnown = true
				rec.Tokens = domain.TokenUsage{PromptTokens: 1_000_000, CachedPromptTokens: 500_000}
				rec.Pricing = &domain.Pricing{InputPerMTok: floatPtr(2)}
				return rec
			}(),
			wantCost: int64Ptr(1_000_000 * 2),
		},
		{
			name: "llm cache write price falls back to input price",
			record: func() domain.Record {
				rec := baseRecord(domain.KindLLM)
				rec.TokensKnown = true
				rec.Tokens = domain.TokenUsage{PromptTokens: 10, CacheWriteTokens: 4}
				rec.Pricing = &domain.Pricing{InputPerMTok: floatPtr(2)}
				return rec
			}(),
			wantCost: int64Ptr(20),
		},
		{
			name: "llm explicit zero price is free not unpriced",
			record: func() domain.Record {
				rec := baseRecord(domain.KindLLM)
				rec.TokensKnown = true
				rec.Tokens = domain.TokenUsage{PromptTokens: 1000, CompletionTokens: 100}
				rec.Pricing = &domain.Pricing{
					InputPerMTok:  floatPtr(0),
					OutputPerMTok: floatPtr(0),
				}
				return rec
			}(),
			wantCost: int64Ptr(0),
		},
		{
			name: "llm rounded half up",
			record: func() domain.Record {
				rec := baseRecord(domain.KindLLM)
				rec.TokensKnown = true
				rec.Tokens = domain.TokenUsage{PromptTokens: 1}
				rec.Pricing = &domain.Pricing{InputPerMTok: floatPtr(0.5)}
				return rec
			}(),
			wantCost: int64Ptr(1),
		},
		{
			name: "llm rounds below half down",
			record: func() domain.Record {
				rec := baseRecord(domain.KindLLM)
				rec.TokensKnown = true
				rec.Tokens = domain.TokenUsage{PromptTokens: 1}
				rec.Pricing = &domain.Pricing{InputPerMTok: floatPtr(0.49)}
				return rec
			}(),
			wantCost: int64Ptr(0),
		},
		{
			name: "llm unpriced when input price missing",
			record: func() domain.Record {
				rec := baseRecord(domain.KindLLM)
				rec.TokensKnown = true
				rec.Tokens = domain.TokenUsage{PromptTokens: 100}
				rec.Pricing = &domain.Pricing{OutputPerMTok: floatPtr(15)}
				return rec
			}(),
			wantCost: nil,
		},
		{
			name: "llm unpriced when output price missing",
			record: func() domain.Record {
				rec := baseRecord(domain.KindLLM)
				rec.TokensKnown = true
				rec.Tokens = domain.TokenUsage{CompletionTokens: 100}
				rec.Pricing = &domain.Pricing{InputPerMTok: floatPtr(3)}
				return rec
			}(),
			wantCost: nil,
		},
		{
			name: "llm unpriced when tokens unknown",
			record: func() domain.Record {
				rec := baseRecord(domain.KindLLM)
				rec.TokensKnown = false
				rec.Tokens = domain.TokenUsage{PromptTokens: 100, CompletionTokens: 50}
				rec.Pricing = pricing
				return rec
			}(),
			wantCost: nil,
		},
		{
			name: "llm no pricing snapshot is unpriced",
			record: func() domain.Record {
				rec := baseRecord(domain.KindLLM)
				rec.TokensKnown = true
				rec.Tokens = domain.TokenUsage{PromptTokens: 100}
				return rec
			}(),
			wantCost: nil,
		},
		{
			name: "decision tokens priced like llm",
			record: func() domain.Record {
				rec := baseRecord(domain.KindDecision)
				rec.TokensKnown = true
				rec.Tokens = domain.TokenUsage{PromptTokens: 1000, CompletionTokens: 200}
				rec.Pricing = &domain.Pricing{
					InputPerMTok:  floatPtr(1),
					OutputPerMTok: floatPtr(5),
				}
				return rec
			}(),
			wantCost: int64Ptr(2000),
		},
		{
			name: "stt per minute",
			record: func() domain.Record {
				rec := baseRecord(domain.KindSTT)
				rec.AudioInMs = 60_000
				rec.Pricing = &domain.Pricing{PerMinute: floatPtr(0.006)}
				return rec
			}(),
			wantCost: int64Ptr(6000),
		},
		{
			name: "stt fractional minute rounded",
			record: func() domain.Record {
				rec := baseRecord(domain.KindSTT)
				rec.AudioInMs = 1
				rec.Pricing = &domain.Pricing{PerMinute: floatPtr(30)}
				return rec
			}(),
			wantCost: int64Ptr(500), // 1 * 30 * 1000 / 60 = 500
		},
		{
			name: "stt zero audio is unpriced",
			record: func() domain.Record {
				rec := baseRecord(domain.KindSTT)
				rec.Pricing = &domain.Pricing{PerMinute: floatPtr(0.006)}
				return rec
			}(),
			wantCost: nil,
		},
		{
			name: "stt missing minute price is unpriced",
			record: func() domain.Record {
				rec := baseRecord(domain.KindSTT)
				rec.AudioInMs = 60_000
				return rec
			}(),
			wantCost: nil,
		},
		{
			name: "tts per million characters",
			record: func() domain.Record {
				rec := baseRecord(domain.KindTTS)
				rec.CharsIn = 1500
				rec.Pricing = &domain.Pricing{PerMChar: floatPtr(15)}
				return rec
			}(),
			wantCost: int64Ptr(22_500),
		},
		{
			name: "tts zero chars is unpriced",
			record: func() domain.Record {
				rec := baseRecord(domain.KindTTS)
				rec.Pricing = &domain.Pricing{PerMChar: floatPtr(15)}
				return rec
			}(),
			wantCost: nil,
		},
		{
			name: "tts missing character price is unpriced",
			record: func() domain.Record {
				rec := baseRecord(domain.KindTTS)
				rec.CharsIn = 100
				return rec
			}(),
			wantCost: nil,
		},
		{
			name: "tool never priced",
			record: func() domain.Record {
				rec := baseRecord(domain.KindTool)
				rec.Tool = "create_conversation"
				rec.Pricing = pricing
				return rec
			}(),
			wantCost: nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := domain.NewRecord(tc.record)
			require.NoError(t, err)
			require.Equal(t, tc.wantCost, got.CostMicros)
			if tc.wantCost == nil {
				require.Nil(t, got.Pricing)
			} else {
				require.NotNil(t, got.Pricing)
			}
		})
	}
}

func TestNewRecordNormalizesTotalAndSnapshotsPricing(t *testing.T) {
	input := floatPtr(2)
	rec := baseRecord(domain.KindLLM)
	rec.TokensKnown = true
	rec.Tokens = domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 999}
	rec.Pricing = &domain.Pricing{InputPerMTok: input, OutputPerMTok: floatPtr(4)}

	got, err := domain.NewRecord(rec)
	require.NoError(t, err)
	require.Equal(t, 15, got.Tokens.TotalTokens)
	require.Equal(t, int64(10*2+5*4), *got.CostMicros)

	*input = 100
	require.Equal(t, 2.0, *got.Pricing.InputPerMTok)
	require.Equal(t, int64(40), *got.CostMicros)
}

func TestNewRecordValidation(t *testing.T) {
	valid := func() domain.Record {
		rec := baseRecord(domain.KindLLM)
		rec.ProfileID = "openai-main"
		rec.Model = "gpt"
		rec.TokensKnown = true
		rec.Tokens = domain.TokenUsage{PromptTokens: 1, CompletionTokens: 1}
		rec.Pricing = &domain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(1)}
		return rec
	}
	tests := []struct {
		name    string
		mutate  func(*domain.Record)
		wantErr bool
	}{
		{name: "valid", mutate: func(*domain.Record) {}},
		{name: "empty id", mutate: func(r *domain.Record) { r.ID = "" }, wantErr: true},
		{name: "empty conversation", mutate: func(r *domain.Record) { r.ConversationID = "" }, wantErr: true},
		{name: "unknown kind", mutate: func(r *domain.Record) { r.Kind = "image" }, wantErr: true},
		{name: "unknown outcome", mutate: func(r *domain.Record) { r.Outcome = "maybe" }, wantErr: true},
		{name: "zero occurred at", mutate: func(r *domain.Record) { r.OccurredAt = time.Time{} }, wantErr: true},
		{name: "negative duration", mutate: func(r *domain.Record) { r.DurationMs = -1 }, wantErr: true},
		{name: "negative ttft", mutate: func(r *domain.Record) { r.TTFTMs = int64Ptr(-1) }, wantErr: true},
		{name: "negative tokens", mutate: func(r *domain.Record) { r.Tokens.PromptTokens = -1 }, wantErr: true},
		{name: "negative audio", mutate: func(r *domain.Record) { r.AudioInMs = -1 }, wantErr: true},
		{name: "negative chars", mutate: func(r *domain.Record) { r.CharsIn = -1 }, wantErr: true},
		{name: "tool without name", mutate: func(r *domain.Record) {
			r.Kind = domain.KindTool
			r.TokensKnown = false
			r.Tokens = domain.TokenUsage{}
		}, wantErr: true},
		{name: "negative pricing", mutate: func(r *domain.Record) {
			r.Pricing = &domain.Pricing{InputPerMTok: floatPtr(-1)}
		}, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := valid()
			tc.mutate(&rec)
			_, err := domain.NewRecord(rec)
			if tc.wantErr {
				require.ErrorIs(t, err, domain.ErrInvalidRecord)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestNewRecordID(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	id, err := domain.NewRecordID(now)
	require.NoError(t, err)
	require.Regexp(t, regexp.MustCompile(`^use_[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`), id)

	other, err := domain.NewRecordID(now)
	require.NoError(t, err)
	require.NotEqual(t, id, other)
}

func TestSummarize(t *testing.T) {
	pricing := &domain.Pricing{
		InputPerMTok:       floatPtr(3),
		OutputPerMTok:      floatPtr(15),
		CachedInputPerMTok: floatPtr(0.3),
	}
	mustRecord := func(rec domain.Record) domain.Record {
		t.Helper()
		if rec.ID == "" {
			rec.ID = "use_placeholder"
		}
		if rec.ConversationID == "" {
			rec.ConversationID = "conv_1"
		}
		if rec.OccurredAt.IsZero() {
			rec.OccurredAt = testTime
		}
		got, err := domain.NewRecord(rec)
		require.NoError(t, err)
		return got
	}

	llm1 := mustRecord(domain.Record{
		ID: "use_1", MessageID: "msg_a", Kind: domain.KindLLM, ProfileID: "llm-main", Model: "gpt-a",
		Outcome: domain.OutcomeOK, DurationMs: 1000, TTFTMs: int64Ptr(200), TokensKnown: true,
		Tokens:  domain.TokenUsage{PromptTokens: 100, CompletionTokens: 40, CachedPromptTokens: 20},
		Pricing: pricing,
	})
	llm2 := mustRecord(domain.Record{
		ID: "use_2", MessageID: "msg_a", Kind: domain.KindLLM, ProfileID: "llm-main", Model: "gpt-a",
		Outcome: domain.OutcomeOK, DurationMs: 600, TTFTMs: int64Ptr(100), TokensKnown: true,
		Tokens:  domain.TokenUsage{PromptTokens: 50, CompletionTokens: 10},
		Pricing: pricing,
	})
	decision := mustRecord(domain.Record{
		ID: "use_3", SessionID: "vs_1", Kind: domain.KindDecision, ProfileID: "dec-1", Model: "jev",
		Outcome: domain.OutcomeFailed, DurationMs: 700,
	})
	tool := mustRecord(domain.Record{
		ID: "use_4", MessageID: "msg_a", Kind: domain.KindTool, Tool: "create_conversation",
		Outcome: domain.OutcomeFailed, DurationMs: 50,
	})
	stt := mustRecord(domain.Record{
		ID: "use_5", SessionID: "vs_1", Kind: domain.KindSTT, ProfileID: "stt-1", Model: "whisper",
		Outcome: domain.OutcomeOK, DurationMs: 400, AudioInMs: 60_000,
		Pricing: &domain.Pricing{PerMinute: floatPtr(0.006)},
	})
	ttsPriced := mustRecord(domain.Record{
		ID: "use_6", SessionID: "vs_1", Kind: domain.KindTTS, ProfileID: "tts-1", Model: "voice",
		Outcome: domain.OutcomeOK, TTFTMs: int64Ptr(500), CharsIn: 1000, AudioOutMs: 2000,
		Pricing: &domain.Pricing{PerMChar: floatPtr(15)},
	})
	ttsUnpriced := mustRecord(domain.Record{
		ID: "use_7", SessionID: "vs_1", Kind: domain.KindTTS, ProfileID: "tts-1", Model: "voice",
		Outcome: domain.OutcomeCancelled, TTFTMs: int64Ptr(300), CharsIn: 500, AudioOutMs: 1000,
	})

	summary := domain.Summarize([]domain.Record{llm1, llm2, decision, tool, stt, ttsPriced, ttsUnpriced})
	overall := summary.Overall

	require.Equal(t, 2, overall.LLMCalls)
	require.True(t, overall.LLMTokensKnown)
	require.Equal(t, domain.TokenUsage{
		PromptTokens: 150, CompletionTokens: 50, TotalTokens: 200, CachedPromptTokens: 20,
	}, overall.LLMTokens)
	require.Equal(t, int64(1600), overall.LLMMs)
	require.NotNil(t, overall.DecodeTokensPerSecond)
	require.InDelta(t, 50.0*1000/1300.0, *overall.DecodeTokensPerSecond, 1e-9)
	require.NotNil(t, overall.AvgTTFTMs)
	require.Equal(t, 150.0, *overall.AvgTTFTMs)

	require.Equal(t, 1, overall.DecisionCalls)
	require.False(t, overall.DecisionTokensKnown)
	require.Equal(t, int64(700), overall.DecisionMs)

	require.Equal(t, 1, overall.ToolCalls)
	require.Equal(t, 1, overall.ToolFailed)
	require.Equal(t, int64(50), overall.ToolMs)

	require.Equal(t, 1, overall.STTRequests)
	require.Equal(t, int64(400), overall.STTMs)
	require.Equal(t, int64(60_000), overall.AudioInMs)

	require.Equal(t, 2, overall.TTSPhrases)
	require.Equal(t, 1500, overall.CharsIn)
	require.Equal(t, int64(3000), overall.AudioOutMs)
	require.Equal(t, int64(800), overall.TTSMs)
	require.NotNil(t, overall.TTFTTtsMs)
	require.Equal(t, 400.0, *overall.TTFTTtsMs)

	require.Equal(t, 2, overall.FailedCalls)
	require.Equal(t, 1, overall.CancelledCalls)
	require.Equal(t, domain.CostSummary{
		CostMicros:    int64Ptr(846 + 300 + 6000 + 15_000),
		PricedCalls:   4,
		UnpricedCalls: 2,
	}, overall.Cost)

	require.Equal(t, []domain.ModelRef{
		{Kind: domain.KindDecision, ProfileID: "dec-1", Model: "jev"},
		{Kind: domain.KindLLM, ProfileID: "llm-main", Model: "gpt-a"},
		{Kind: domain.KindSTT, ProfileID: "stt-1", Model: "whisper"},
		{Kind: domain.KindTTS, ProfileID: "tts-1", Model: "voice"},
	}, overall.Models)

	require.Len(t, summary.Profiles, 4)
	byKey := map[domain.Kind]domain.ProfileTotals{}
	for _, profile := range summary.Profiles {
		byKey[profile.Kind] = profile
	}
	llmProfile := byKey[domain.KindLLM]
	require.Equal(t, "llm-main", llmProfile.ProfileID)
	require.Equal(t, "gpt-a", llmProfile.Model)
	require.Equal(t, 2, llmProfile.Calls)
	require.Equal(t, 0, llmProfile.FailedCalls)
	require.True(t, llmProfile.TokensKnown)
	require.Equal(t, domain.TokenUsage{
		PromptTokens: 150, CompletionTokens: 50, TotalTokens: 200, CachedPromptTokens: 20,
	}, llmProfile.Tokens)
	require.InDelta(t, 50.0*1000/1300.0, *llmProfile.DecodeTokensPerSecond, 1e-9)
	require.Equal(t, 150.0, *llmProfile.AvgTTFTMs)
	require.Equal(t, int64(1600), llmProfile.TimeMs)
	require.Equal(t, domain.CostSummary{CostMicros: int64Ptr(846 + 300), PricedCalls: 2}, llmProfile.Cost)

	decisionProfile := byKey[domain.KindDecision]
	require.Equal(t, 1, decisionProfile.Calls)
	require.Equal(t, 1, decisionProfile.FailedCalls)
	require.False(t, decisionProfile.TokensKnown)
	require.Equal(t, domain.CostSummary{UnpricedCalls: 1}, decisionProfile.Cost)

	sttProfile := byKey[domain.KindSTT]
	require.Equal(t, 1, sttProfile.Calls)
	require.Equal(t, int64(60_000), sttProfile.AudioInMs)
	require.Equal(t, int64(400), sttProfile.TimeMs)
	require.Equal(t, domain.CostSummary{CostMicros: int64Ptr(6000), PricedCalls: 1}, sttProfile.Cost)

	ttsProfile := byKey[domain.KindTTS]
	require.Equal(t, 2, ttsProfile.Calls)
	require.Equal(t, 1, ttsProfile.CancelledCalls)
	require.Equal(t, 1500, ttsProfile.CharsIn)
	require.Equal(t, int64(3000), ttsProfile.AudioOutMs)
	require.Equal(t, 400.0, *ttsProfile.AvgTTFTMs)
	require.Equal(t, domain.CostSummary{CostMicros: int64Ptr(15_000), PricedCalls: 1, UnpricedCalls: 1}, ttsProfile.Cost)
}

func TestSummarizeEmpty(t *testing.T) {
	summary := domain.Summarize(nil)
	require.Empty(t, summary.Overall.Models)
	require.NotNil(t, summary.Overall.Models)
	require.Empty(t, summary.Profiles)
	require.NotNil(t, summary.Profiles)
	require.Nil(t, summary.Overall.Cost.CostMicros)
	require.Equal(t, 0, summary.Overall.Cost.PricedCalls)
	require.Equal(t, 0, summary.Overall.Cost.UnpricedCalls)
}

func TestMessageCosts(t *testing.T) {
	mustRecord := func(rec domain.Record) domain.Record {
		t.Helper()
		if rec.OccurredAt.IsZero() {
			rec.OccurredAt = testTime
		}
		if rec.ConversationID == "" {
			rec.ConversationID = "conv_1"
		}
		got, err := domain.NewRecord(rec)
		require.NoError(t, err)
		return got
	}
	rec1 := mustRecord(domain.Record{
		ID: "use_1", MessageID: "msg_a", Kind: domain.KindLLM, Outcome: domain.OutcomeOK,
		TokensKnown: true,
		Tokens: domain.TokenUsage{
			PromptTokens: 1000, CompletionTokens: 100,
			CachedPromptTokens: 100, CacheWriteTokens: 50,
		},
		Pricing: &domain.Pricing{
			InputPerMTok: floatPtr(3), OutputPerMTok: floatPtr(15),
			CachedInputPerMTok: floatPtr(0.3), CacheWritePerMTok: floatPtr(3.75),
		},
	})
	rec2 := mustRecord(domain.Record{
		ID: "use_2", MessageID: "msg_a", Kind: domain.KindLLM, Outcome: domain.OutcomeOK,
		TokensKnown: true,
		Tokens:      domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5},
		Pricing:     &domain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(2)},
	})
	msgBPriced := mustRecord(domain.Record{
		ID: "use_3", MessageID: "msg_b", Kind: domain.KindLLM, Outcome: domain.OutcomeOK,
		TokensKnown: true,
		Tokens:      domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5},
		Pricing:     &domain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(2)},
	})
	msgBUnpriced := mustRecord(domain.Record{
		ID: "use_4", MessageID: "msg_b", Kind: domain.KindLLM, Outcome: domain.OutcomeFailed,
		TokensKnown: false,
	})
	tool := mustRecord(domain.Record{
		ID: "use_5", MessageID: "msg_c", Kind: domain.KindTool, Tool: "create_conversation",
		Outcome: domain.OutcomeOK,
	})
	decision := mustRecord(domain.Record{
		ID: "use_6", MessageID: "msg_d", Kind: domain.KindDecision, Outcome: domain.OutcomeOK,
		TokensKnown: true,
		Tokens:      domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5},
		Pricing:     &domain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(2)},
	})

	costs := domain.MessageCosts([]domain.Record{rec1, rec2, msgBPriced, msgBUnpriced, tool, decision})
	require.Len(t, costs, 1)
	costA, ok := costs["msg_a"]
	require.True(t, ok)
	require.Equal(t, int64(4288), costA.Micros)
	require.Equal(t, domain.CostBreakdown{
		InputMicros:      2550 + 10,
		CachedMicros:     30,
		CacheWriteMicros: 188,
		OutputMicros:     1500 + 10,
	}, costA.Breakdown)
	require.Equal(t, costA.Micros,
		costA.Breakdown.InputMicros+costA.Breakdown.CachedMicros+
			costA.Breakdown.CacheWriteMicros+costA.Breakdown.OutputMicros)
	require.NotContains(t, costs, "msg_b")
	require.NotContains(t, costs, "msg_c")
	require.NotContains(t, costs, "msg_d")
}

func TestMessageCostsRoundingKeepsComponentsSummingToTotal(t *testing.T) {
	// Four fractional components whose individually rounded sum differs from
	// the rounded total.
	rec := domain.Record{
		ID: "use_1", ConversationID: "conv_1", MessageID: "msg_1",
		Kind: domain.KindLLM, Outcome: domain.OutcomeOK, OccurredAt: testTime,
		TokensKnown: true,
		Tokens: domain.TokenUsage{
			PromptTokens: 40, CompletionTokens: 2,
			CachedPromptTokens: 20, CacheWriteTokens: 10,
		},
		Pricing: &domain.Pricing{
			InputPerMTok:       floatPtr(0.01),
			OutputPerMTok:      floatPtr(0.26),
			CachedInputPerMTok: floatPtr(0.02),
			CacheWritePerMTok:  floatPtr(0.04),
		},
	}
	// raw components: uncached 10*0.01=0.1, cached 20*0.02=0.4,
	// write 10*0.04=0.4, output 2*0.26=0.52; total raw 1.42 -> total 1 micro.
	// Individual rounding would give 0 + 0 + 0 + 1 = 1 (already matches);
	// use 4 x 0.4 = 1.6 -> total 2, rounds 0+0+0+0 = 0 so residual handling
	// must still sum to the stored total.
	rec2 := domain.Record{
		ID: "use_2", ConversationID: "conv_1", MessageID: "msg_2",
		Kind: domain.KindLLM, Outcome: domain.OutcomeOK, OccurredAt: testTime,
		TokensKnown: true,
		Tokens: domain.TokenUsage{
			PromptTokens: 40, CompletionTokens: 4,
			CachedPromptTokens: 20, CacheWriteTokens: 10,
		},
		Pricing: &domain.Pricing{
			InputPerMTok:       floatPtr(0.01),
			OutputPerMTok:      floatPtr(0.1),
			CachedInputPerMTok: floatPtr(0.02),
			CacheWritePerMTok:  floatPtr(0.04),
		},
	}
	// raw components: 0.1 + 0.4 + 0.4 + 0.4 = 1.3 -> total 1 micro.
	rec3 := domain.Record{
		ID: "use_3", ConversationID: "conv_1", MessageID: "msg_3",
		Kind: domain.KindLLM, Outcome: domain.OutcomeOK, OccurredAt: testTime,
		TokensKnown: true,
		Tokens: domain.TokenUsage{
			PromptTokens: 105, CompletionTokens: 6,
			CachedPromptTokens: 30, CacheWriteTokens: 15,
		},
		Pricing: &domain.Pricing{
			InputPerMTok:       floatPtr(0.01),
			OutputPerMTok:      floatPtr(0.1),
			CachedInputPerMTok: floatPtr(0.02),
			CacheWritePerMTok:  floatPtr(0.04),
		},
	}
	// raw components: 0.6 + 0.6 + 0.6 + 0.6 = 2.4 -> total 2 micros;
	// individual rounding would give 1 + 1 + 1 + 1 = 4.
	rec3, err := domain.NewRecord(rec3)
	require.NoError(t, err)
	cost3 := domain.MessageCosts([]domain.Record{rec3})["msg_3"]
	require.Equal(t, int64(2), cost3.Micros)
	require.Equal(t, cost3.Micros,
		cost3.Breakdown.InputMicros+cost3.Breakdown.CachedMicros+
			cost3.Breakdown.CacheWriteMicros+cost3.Breakdown.OutputMicros)

	for _, item := range []domain.Record{rec, rec2} {
		got, err := domain.NewRecord(item)
		require.NoError(t, err)
		costs := domain.MessageCosts([]domain.Record{got})
		cost := costs[got.MessageID]
		breakdown := cost.Breakdown
		require.Equal(t, cost.Micros,
			breakdown.InputMicros+breakdown.CachedMicros+
				breakdown.CacheWriteMicros+breakdown.OutputMicros)
		require.GreaterOrEqual(t, breakdown.InputMicros, int64(0))
		require.GreaterOrEqual(t, breakdown.CachedMicros, int64(0))
		require.GreaterOrEqual(t, breakdown.CacheWriteMicros, int64(0))
		require.GreaterOrEqual(t, breakdown.OutputMicros, int64(0))
	}
}

func TestPricingAliasMatchesEngines(t *testing.T) {
	takeEnginesPricing := func(p engines.Pricing) { require.Equal(t, 1.0, *p.InputPerMTok) }
	takeEnginesPricing(domain.Pricing{InputPerMTok: floatPtr(1)})
}
