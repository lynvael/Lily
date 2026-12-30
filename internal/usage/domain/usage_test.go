package domain_test

import (
	"encoding/json"
	"math"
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
		ID:         "use_00000000-0000-7000-8000-000000000001",
		Kind:       kind,
		Outcome:    domain.OutcomeOK,
		OccurredAt: testTime,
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
	require.Regexp(t, `^use_[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`, id)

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
		ID: "use_1", MessageID: "msg_1",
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
		ID: "use_2", MessageID: "msg_2",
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
		ID: "use_3", MessageID: "msg_3",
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

func TestDecisionDetailValidation(t *testing.T) {
	validDetail := func() *domain.DecisionDetail {
		return &domain.DecisionDetail{
			QuestionKey:   "interruption_decision",
			ModelChoice:   "yield",
			Confidence:    floatPtr(0.9),
			Threshold:     floatPtr(0.5),
			Probabilities: map[string]float64{"yield": 0.9, "continue": 0.05},
			ResponseID:    "resp_1",
			Model:         "jev",
			Provider:      "TypeSafe",
			Effective:     "yield",
			Fallback:      "",
			Response:      json.RawMessage(`{"id":"resp_1","answers":{}}`),
		}
	}
	decisionRecord := func(detail *domain.DecisionDetail) domain.Record {
		rec := baseRecord(domain.KindDecision)
		rec.Detail = detail
		return rec
	}
	withDetail := func(mutate func(*domain.DecisionDetail)) domain.Record {
		detail := validDetail()
		mutate(detail)
		return decisionRecord(detail)
	}

	tests := []struct {
		name    string
		record  domain.Record
		wantErr bool
	}{
		{name: "valid", record: decisionRecord(validDetail())},
		{name: "decision without detail allowed", record: decisionRecord(nil)},
		{
			name: "detail on llm rejected",
			record: func() domain.Record {
				rec := baseRecord(domain.KindLLM)
				rec.Detail = validDetail()
				return rec
			}(),
			wantErr: true,
		},
		{
			name: "detail on tts rejected",
			record: func() domain.Record {
				rec := baseRecord(domain.KindTTS)
				rec.Detail = validDetail()
				return rec
			}(),
			wantErr: true,
		},
		{
			name:    "empty effective rejected",
			record:  withDetail(func(d *domain.DecisionDetail) { d.Effective = "" }),
			wantErr: true,
		},
		{
			name:    "unknown effective rejected",
			record:  withDetail(func(d *domain.DecisionDetail) { d.Effective = "yield " }),
			wantErr: true,
		},
		{
			name:    "unknown fallback rejected",
			record:  withDetail(func(d *domain.DecisionDetail) { d.Fallback = "bogus" }),
			wantErr: true,
		},
		{
			name:    "nan confidence rejected",
			record:  withDetail(func(d *domain.DecisionDetail) { d.Confidence = floatPtr(math.NaN()) }),
			wantErr: true,
		},
		{
			name:    "infinite threshold rejected",
			record:  withDetail(func(d *domain.DecisionDetail) { d.Threshold = floatPtr(math.Inf(1)) }),
			wantErr: true,
		},
		{
			name: "negative probability accepted",
			record: withDetail(func(d *domain.DecisionDetail) {
				d.Probabilities = map[string]float64{"yield": 0.9, "continue": -0.1}
			}),
		},
		{
			name: "probability above one accepted",
			record: withDetail(func(d *domain.DecisionDetail) {
				d.Probabilities = map[string]float64{"yield": 1.5}
			}),
		},
		{
			name: "out-of-range confidence and threshold accepted",
			record: withDetail(func(d *domain.DecisionDetail) {
				d.Confidence = floatPtr(1.2)
				d.Threshold = floatPtr(-0.1)
			}),
		},
		{
			name: "nan probability rejected",
			record: withDetail(func(d *domain.DecisionDetail) {
				d.Probabilities = map[string]float64{"yield": math.NaN()}
			}),
			wantErr: true,
		},
		{
			name: "infinite probability rejected",
			record: withDetail(func(d *domain.DecisionDetail) {
				d.Probabilities = map[string]float64{"yield": math.Inf(1)}
			}),
			wantErr: true,
		},
		{
			name: "invalid response json rejected",
			record: withDetail(func(d *domain.DecisionDetail) {
				d.Response = json.RawMessage(`{"id":`)
			}),
			wantErr: true,
		},
		{
			name: "response nil allowed",
			record: withDetail(func(d *domain.DecisionDetail) {
				d.Response = nil
			}),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := domain.NewRecord(tc.record)
			if tc.wantErr {
				require.ErrorIs(t, err, domain.ErrInvalidRecord)
				return
			}
			require.NoError(t, err)
		})
	}

	for _, effective := range []string{"yield", "continue", "retort", "silence"} {
		t.Run("effective "+effective, func(t *testing.T) {
			_, err := domain.NewRecord(withDetail(func(d *domain.DecisionDetail) {
				d.Effective = effective
			}))
			require.NoError(t, err)
		})
	}

	for _, fallback := range []string{
		"",
		"low_confidence",
		"refused",
		"invalid_response",
		"provider_error",
		"rate_limited",
		"unauthorized",
		"invalid_request",
		"timeout",
		"cancelled",
	} {
		t.Run("fallback "+fallback, func(t *testing.T) {
			_, err := domain.NewRecord(withDetail(func(d *domain.DecisionDetail) {
				d.Fallback = fallback
			}))
			require.NoError(t, err)
		})
	}

	t.Run("unknown json fields ignored on decode", func(t *testing.T) {
		var detail domain.DecisionDetail
		require.NoError(t, json.Unmarshal(
			[]byte(`{"effective":"yield","futureField":123,"nested":{"x":true}}`),
			&detail,
		))
		require.Equal(t, "yield", detail.Effective)
	})
}

func messageUsageFixture(t *testing.T) ([]domain.Record, *domain.DecisionDetail, *domain.DecisionDetail, *domain.DecisionDetail) {
	t.Helper()
	pricing := &domain.Pricing{
		InputPerMTok:       floatPtr(3),
		OutputPerMTok:      floatPtr(15),
		CachedInputPerMTok: floatPtr(0.3),
	}
	detailA := &domain.DecisionDetail{
		QuestionKey:   "interruption_decision",
		ModelChoice:   "retort",
		Confidence:    floatPtr(0.8),
		Threshold:     floatPtr(0.5),
		Probabilities: map[string]float64{"yield": 0.1, "retort": 0.8},
		ResponseID:    "resp_a",
		Model:         "jev",
		Provider:      "TypeSafe",
		Effective:     "retort",
		Response:      json.RawMessage(`{"id":"resp_a"}`),
	}
	detailB := &domain.DecisionDetail{
		QuestionKey: "interruption_decision",
		ModelChoice: "yield",
		Confidence:  floatPtr(0.2),
		Threshold:   floatPtr(0.5),
		Effective:   "yield",
		Fallback:    "low_confidence",
	}
	detailC := &domain.DecisionDetail{
		QuestionKey: "interruption_decision",
		ModelChoice: "yield",
		Confidence:  floatPtr(0.6),
		Effective:   "yield",
		ResponseID:  "resp_c",
	}

	mustRecord := func(rec domain.Record) domain.Record {
		t.Helper()
		if rec.ID == "" {
			rec.ID = "use_placeholder"
		}
		if rec.OccurredAt.IsZero() {
			rec.OccurredAt = testTime
		}
		got, err := domain.NewRecord(rec)
		require.NoError(t, err)
		return got
	}

	records := []domain.Record{
		mustRecord(domain.Record{
			ID: "use_tool_a", MessageID: "msg_a", Kind: domain.KindTool, Tool: "create_conversation",
			Outcome: domain.OutcomeOK, DurationMs: 40,
		}),
		mustRecord(domain.Record{
			ID: "use_llm_b", MessageID: "msg_b", Kind: domain.KindLLM, ProfileID: "llm-main", Model: "gpt-a",
			Outcome: domain.OutcomeOK, DurationMs: 500, TTFTMs: int64Ptr(50), TokensKnown: true,
			Tokens:  domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5},
			Pricing: &domain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(2)},
		}),
		mustRecord(domain.Record{
			ID: "use_stt_u", Kind: domain.KindSTT, ProfileID: "stt-1", Model: "whisper",
			Outcome: domain.OutcomeOK, DurationMs: 200, AudioInMs: 30_000,
			Pricing: &domain.Pricing{PerMinute: floatPtr(0.006)},
		}),
		mustRecord(domain.Record{
			ID: "use_tts_a", MessageID: "msg_a", Kind: domain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: domain.OutcomeOK, TTFTMs: int64Ptr(500), CharsIn: 1000, AudioOutMs: 2000,
			Pricing: &domain.Pricing{PerMChar: floatPtr(15)},
		}),
		mustRecord(domain.Record{
			ID: "use_dec_a", MessageID: "msg_a", Kind: domain.KindDecision, ProfileID: "dec-1", Model: "jev",
			Outcome: domain.OutcomeFailed, DurationMs: 700, OccurredAt: testTime.Add(2 * time.Second),
			Detail: detailA,
		}),
		mustRecord(domain.Record{
			ID: "use_llm_1", MessageID: "msg_a", Kind: domain.KindLLM, ProfileID: "llm-main", Model: "gpt-a",
			Outcome: domain.OutcomeOK, DurationMs: 1000, TTFTMs: int64Ptr(200), TokensKnown: true,
			Tokens:  domain.TokenUsage{PromptTokens: 100, CompletionTokens: 40, CachedPromptTokens: 20},
			Pricing: pricing,
		}),
		mustRecord(domain.Record{
			ID: "use_stt_a", MessageID: "msg_a", Kind: domain.KindSTT, ProfileID: "stt-1", Model: "whisper",
			Outcome: domain.OutcomeOK, DurationMs: 400, AudioInMs: 60_000,
			Pricing: &domain.Pricing{PerMinute: floatPtr(0.006)},
		}),
		mustRecord(domain.Record{
			ID: "use_tts_a_unpriced", MessageID: "msg_a", Kind: domain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: domain.OutcomeCancelled, TTFTMs: int64Ptr(300), CharsIn: 500, AudioOutMs: 1000,
		}),
		mustRecord(domain.Record{
			ID: "use_dec_b", MessageID: "msg_a", Kind: domain.KindDecision, ProfileID: "dec-1", Model: "jev",
			Outcome: domain.OutcomeOK, DurationMs: 300, OccurredAt: testTime.Add(1 * time.Second),
			TokensKnown: true, Tokens: domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5},
			Pricing: &domain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(2)},
			Detail:  detailB,
		}),
		mustRecord(domain.Record{
			ID: "use_tool_u", Kind: domain.KindTool, Tool: "create_conversation",
			Outcome: domain.OutcomeFailed, DurationMs: 10,
		}),
		mustRecord(domain.Record{
			ID: "use_dec_0", MessageID: "msg_a", Kind: domain.KindDecision, ProfileID: "dec-1", Model: "jev",
			Outcome: domain.OutcomeCancelled, DurationMs: 100, OccurredAt: testTime.Add(1 * time.Second),
			Detail: detailC,
		}),
		mustRecord(domain.Record{
			ID: "use_llm_2", MessageID: "msg_a", Kind: domain.KindLLM, ProfileID: "llm-main", Model: "gpt-a",
			Outcome: domain.OutcomeOK, DurationMs: 600, TTFTMs: int64Ptr(100), TokensKnown: true,
			Tokens:  domain.TokenUsage{PromptTokens: 50, CompletionTokens: 10},
			Pricing: pricing,
		}),
		mustRecord(domain.Record{
			ID: "use_tts_u", Kind: domain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: domain.OutcomeOK, TTFTMs: int64Ptr(100), CharsIn: 100, AudioOutMs: 500,
			Pricing: &domain.Pricing{PerMChar: floatPtr(15)},
		}),
	}
	return records, detailA, detailB, detailC
}

func TestMessageUsages(t *testing.T) {
	records, detailA, detailB, detailC := messageUsageFixture(t)
	report := domain.MessageUsages(records)

	require.Equal(t, domain.MessageUsageReport{
		Messages: []domain.MessageUsage{
			{
				MessageID: "msg_a",
				Groups: []domain.MessageKindUsage{
					{
						Kind:           domain.KindDecision,
						ProfileID:      "dec-1",
						Model:          "jev",
						Calls:          3,
						FailedCalls:    1,
						CancelledCalls: 1,
						Tokens:         domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
						TokensKnown:    true,
						TimeMs:         1100,
						Cost: domain.CostSummary{
							CostMicros:    int64Ptr(20),
							PricedCalls:   1,
							UnpricedCalls: 2,
						},
						Decisions: []domain.DecisionCall{
							{
								RecordID:   "use_dec_0",
								OccurredAt: testTime.Add(1 * time.Second),
								Outcome:    domain.OutcomeCancelled,
								DurationMs: 100,
								Detail:     detailC,
							},
							{
								RecordID:    "use_dec_b",
								OccurredAt:  testTime.Add(1 * time.Second),
								Outcome:     domain.OutcomeOK,
								DurationMs:  300,
								Tokens:      domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
								TokensKnown: true,
								CostMicros:  int64Ptr(20),
								Detail:      detailB,
							},
							{
								RecordID:   "use_dec_a",
								OccurredAt: testTime.Add(2 * time.Second),
								Outcome:    domain.OutcomeFailed,
								DurationMs: 700,
								Detail:     detailA,
							},
						},
					},
					{
						Kind:        domain.KindLLM,
						ProfileID:   "llm-main",
						Model:       "gpt-a",
						Calls:       2,
						Tokens:      domain.TokenUsage{PromptTokens: 150, CompletionTokens: 50, TotalTokens: 200, CachedPromptTokens: 20},
						TokensKnown: true,
						TimeMs:      1600,
						AvgTTFTMs:   floatPtr(150),
						Cost: domain.CostSummary{
							CostMicros:  int64Ptr(1146),
							PricedCalls: 2,
						},
						Decisions: []domain.DecisionCall{},
					},
					{
						Kind:      domain.KindSTT,
						ProfileID: "stt-1",
						Model:     "whisper",
						Calls:     1,
						TimeMs:    400,
						AudioInMs: 60_000,
						Cost: domain.CostSummary{
							CostMicros:  int64Ptr(6000),
							PricedCalls: 1,
						},
						Decisions: []domain.DecisionCall{},
					},
					{
						Kind:           domain.KindTTS,
						ProfileID:      "tts-1",
						Model:          "voice",
						Calls:          2,
						CancelledCalls: 1,
						CharsIn:        1500,
						AudioOutMs:     3000,
						AvgTTFTMs:      floatPtr(400),
						Cost: domain.CostSummary{
							CostMicros:    int64Ptr(15000),
							PricedCalls:   1,
							UnpricedCalls: 1,
						},
						Decisions: []domain.DecisionCall{},
					},
				},
			},
			{
				MessageID: "msg_b",
				Groups: []domain.MessageKindUsage{
					{
						Kind:        domain.KindLLM,
						ProfileID:   "llm-main",
						Model:       "gpt-a",
						Calls:       1,
						Tokens:      domain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
						TokensKnown: true,
						TimeMs:      500,
						AvgTTFTMs:   floatPtr(50),
						Cost: domain.CostSummary{
							CostMicros:  int64Ptr(20),
							PricedCalls: 1,
						},
						Decisions: []domain.DecisionCall{},
					},
				},
			},
		},
		Unattributed: []domain.MessageKindUsage{
			{
				Kind:      domain.KindSTT,
				ProfileID: "stt-1",
				Model:     "whisper",
				Calls:     1,
				TimeMs:    200,
				AudioInMs: 30_000,
				Cost: domain.CostSummary{
					CostMicros:  int64Ptr(3000),
					PricedCalls: 1,
				},
				Decisions: []domain.DecisionCall{},
			},
			{
				Kind:       domain.KindTTS,
				ProfileID:  "tts-1",
				Model:      "voice",
				Calls:      1,
				CharsIn:    100,
				AudioOutMs: 500,
				AvgTTFTMs:  floatPtr(100),
				Cost: domain.CostSummary{
					CostMicros:  int64Ptr(1500),
					PricedCalls: 1,
				},
				Decisions: []domain.DecisionCall{},
			},
		},
	}, report)

	decisions := report.Messages[0].Groups[0].Decisions
	require.Same(t, detailC, decisions[0].Detail)
	require.Same(t, detailB, decisions[1].Detail)
	require.Same(t, detailA, decisions[2].Detail)
}

func TestMessageUsagesEmpty(t *testing.T) {
	report := domain.MessageUsages(nil)
	require.NotNil(t, report.Messages)
	require.Empty(t, report.Messages)
	require.NotNil(t, report.Unattributed)
	require.Empty(t, report.Unattributed)
}

func TestMessageUsagesForKnown(t *testing.T) {
	records, _, _, _ := messageUsageFixture(t)
	raw := domain.MessageUsages(records)

	allKnown := domain.MessageUsagesForKnown(records, []string{"msg_a", "msg_b"})
	require.Equal(t, raw, allKnown)

	filtered := domain.MessageUsagesForKnown(records, []string{"msg_a"})
	require.Len(t, filtered.Messages, 1)
	require.Equal(t, "msg_a", filtered.Messages[0].MessageID)
	require.Equal(t, raw.Messages[0].Groups, filtered.Messages[0].Groups)
	require.Len(t, filtered.Unattributed, 3)
	require.Equal(t, domain.KindLLM, filtered.Unattributed[0].Kind)
	require.Equal(t, raw.Messages[1].Groups[0], filtered.Unattributed[0])
	require.Equal(t, raw.Unattributed[0], filtered.Unattributed[1])
	require.Equal(t, raw.Unattributed[1], filtered.Unattributed[2])
	require.Equal(t, []string{"msg_a", "msg_b"}, func() []string {
		out := make([]string, 0, len(raw.Messages))
		for _, m := range raw.Messages {
			out = append(out, m.MessageID)
		}
		return out
	}())

	// Nothing known: all non-tool records fold into the unattributed bucket
	// and groups with the same (kind, profileId, model) merge.
	merged := domain.MessageUsagesForKnown(records, nil)
	require.NotNil(t, merged.Messages)
	require.Empty(t, merged.Messages)
	require.Len(t, merged.Unattributed, 4)
	byKind := map[domain.Kind]domain.MessageKindUsage{}
	for _, group := range merged.Unattributed {
		byKind[group.Kind] = group
	}
	require.Equal(t, domain.KindDecision, merged.Unattributed[0].Kind)
	require.Equal(t, domain.KindLLM, merged.Unattributed[1].Kind)
	require.Equal(t, domain.KindSTT, merged.Unattributed[2].Kind)
	require.Equal(t, domain.KindTTS, merged.Unattributed[3].Kind)

	llm := byKind[domain.KindLLM]
	require.Equal(t, 3, llm.Calls)
	require.Equal(t, domain.TokenUsage{
		PromptTokens: 160, CompletionTokens: 55, TotalTokens: 215, CachedPromptTokens: 20,
	}, llm.Tokens)
	require.True(t, llm.TokensKnown)
	require.Equal(t, int64(2100), llm.TimeMs)
	require.NotNil(t, llm.AvgTTFTMs)
	require.InDelta(t, (200.0+100.0+50.0)/3.0, *llm.AvgTTFTMs, 1e-9)
	require.Equal(t, domain.CostSummary{
		CostMicros: int64Ptr(1146 + 20), PricedCalls: 3,
	}, llm.Cost)

	decision := byKind[domain.KindDecision]
	require.Equal(t, 3, decision.Calls)
	require.Equal(t, 1, decision.FailedCalls)
	require.Equal(t, 1, decision.CancelledCalls)
	require.Len(t, decision.Decisions, 3)

	stt := byKind[domain.KindSTT]
	require.Equal(t, 2, stt.Calls)
	require.Equal(t, int64(90_000), stt.AudioInMs)
	require.Equal(t, int64(600), stt.TimeMs)
	require.Equal(t, domain.CostSummary{
		CostMicros: int64Ptr(6000 + 3000), PricedCalls: 2,
	}, stt.Cost)

	tts := byKind[domain.KindTTS]
	require.Equal(t, 3, tts.Calls)
	require.Equal(t, 1, tts.CancelledCalls)
	require.Equal(t, 1600, tts.CharsIn)
	require.Equal(t, int64(3500), tts.AudioOutMs)
	require.NotNil(t, tts.AvgTTFTMs)
	require.InDelta(t, (500.0+300.0+100.0)/3.0, *tts.AvgTTFTMs, 1e-9)
	require.Equal(t, domain.CostSummary{
		CostMicros: int64Ptr(15000 + 1500), PricedCalls: 2, UnpricedCalls: 1,
	}, tts.Cost)
}

func TestUnattributedMessageUsages(t *testing.T) {
	records, _, _, _ := messageUsageFixture(t)
	report := domain.UnattributedMessageUsages(records)
	require.Equal(t, domain.MessageUsagesForKnown(records, nil).Unattributed, report)
	require.Len(t, report, 4)
	require.Equal(t, domain.KindDecision, report[0].Kind)
	require.Equal(t, 3, report[0].Calls)
	require.Equal(t, 1, report[0].FailedCalls)
	require.Equal(t, 1, report[0].CancelledCalls)
	require.Len(t, report[0].Decisions, 3)
	require.Equal(t, domain.KindLLM, report[1].Kind)
	require.Equal(t, 3, report[1].Calls)
	require.Equal(t, int64(1166), *report[1].Cost.CostMicros)
	require.Equal(t, domain.KindSTT, report[2].Kind)
	require.Equal(t, int64(9000), *report[2].Cost.CostMicros)
	require.Equal(t, domain.KindTTS, report[3].Kind)
	require.Equal(t, 3, report[3].Calls)

	empty := domain.UnattributedMessageUsages(nil)
	require.NotNil(t, empty)
	require.Empty(t, empty)

	toolsOnly := domain.UnattributedMessageUsages([]domain.Record{
		{
			ID: "use_tool", MessageID: "msg_orphan", Kind: domain.KindTool,
			Tool: "calculator", Outcome: domain.OutcomeOK, OccurredAt: testTime,
		},
	})
	require.NotNil(t, toolsOnly)
	require.Empty(t, toolsOnly)
}

func TestMessageUsagesMatchesSummarizeProfiles(t *testing.T) {
	records, _, _, _ := messageUsageFixture(t)
	report := domain.MessageUsages(records)
	summary := domain.Summarize(records)

	type totals struct {
		calls       int
		failed      int
		cancelled   int
		tokens      domain.TokenUsage
		tokensKnown bool
		timeMs      int64
		audioInMs   int64
		charsIn     int
		audioOutMs  int64
		priced      int
		unpriced    int
		costMicros  int64
	}
	fromGroups := func(groups []domain.MessageKindUsage, out map[domain.ModelRef]*totals) {
		for _, group := range groups {
			ref := domain.ModelRef{Kind: group.Kind, ProfileID: group.ProfileID, Model: group.Model}
			acc := out[ref]
			if acc == nil {
				acc = &totals{}
				out[ref] = acc
			}
			acc.calls += group.Calls
			acc.failed += group.FailedCalls
			acc.cancelled += group.CancelledCalls
			acc.tokensKnown = acc.tokensKnown || group.TokensKnown
			acc.tokens.PromptTokens += group.Tokens.PromptTokens
			acc.tokens.CompletionTokens += group.Tokens.CompletionTokens
			acc.tokens.TotalTokens += group.Tokens.TotalTokens
			acc.tokens.CachedPromptTokens += group.Tokens.CachedPromptTokens
			acc.tokens.CacheWriteTokens += group.Tokens.CacheWriteTokens
			acc.tokens.ReasoningTokens += group.Tokens.ReasoningTokens
			acc.timeMs += group.TimeMs
			acc.audioInMs += group.AudioInMs
			acc.charsIn += group.CharsIn
			acc.audioOutMs += group.AudioOutMs
			acc.priced += group.Cost.PricedCalls
			acc.unpriced += group.Cost.UnpricedCalls
			if group.Cost.CostMicros != nil {
				acc.costMicros += *group.Cost.CostMicros
			}
		}
	}

	got := map[domain.ModelRef]*totals{}
	for _, message := range report.Messages {
		fromGroups(message.Groups, got)
	}
	fromGroups(report.Unattributed, got)
	require.Len(t, got, len(summary.Profiles))
	for _, profile := range summary.Profiles {
		ref := domain.ModelRef{Kind: profile.Kind, ProfileID: profile.ProfileID, Model: profile.Model}
		acc := got[ref]
		require.NotNil(t, acc, "profile %+v", ref)
		require.Equal(t, profile.Calls, acc.calls)
		require.Equal(t, profile.FailedCalls, acc.failed)
		require.Equal(t, profile.CancelledCalls, acc.cancelled)
		require.Equal(t, profile.TokensKnown, acc.tokensKnown)
		require.Equal(t, profile.Tokens, acc.tokens)
		require.Equal(t, profile.TimeMs, acc.timeMs)
		require.Equal(t, profile.AudioInMs, acc.audioInMs)
		require.Equal(t, profile.CharsIn, acc.charsIn)
		require.Equal(t, profile.AudioOutMs, acc.audioOutMs)
		require.Equal(t, profile.Cost.PricedCalls, acc.priced)
		require.Equal(t, profile.Cost.UnpricedCalls, acc.unpriced)
		if profile.Cost.CostMicros == nil {
			require.Zero(t, acc.costMicros)
		} else {
			require.Equal(t, *profile.Cost.CostMicros, acc.costMicros)
		}
	}
}
