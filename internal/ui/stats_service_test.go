package ui_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/ui"
	usageapp "github.com/lynvael/Lily/internal/usage/app"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

var uiBaseTime = time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)

func uiFixtureStats(t *testing.T) *domain.ReplyStats {
	t.Helper()
	stats, err := domain.NewReplyStats("gpt-test", "openai-main", 4096, []domain.ReplyStep{
		{
			Kind:         domain.StepModel,
			Duration:     1500 * time.Millisecond,
			FirstOutput:  300 * time.Millisecond,
			Usage:        domain.Usage{PromptTokens: 100, CompletionTokens: 40, CachedPromptTokens: 10, CacheWriteTokens: 5, ReasoningTokens: 2},
			UsageKnown:   true,
			FinishReason: "tool_calls",
		},
		{
			Kind:     domain.StepTool,
			Tool:     "calculator",
			Duration: 20 * time.Millisecond,
		},
		{
			Kind:         domain.StepModel,
			Duration:     800 * time.Millisecond,
			FirstOutput:  120 * time.Millisecond,
			Usage:        domain.Usage{PromptTokens: 50, CompletionTokens: 10},
			UsageKnown:   true,
			FinishReason: "stop",
		},
	})
	require.NoError(t, err)
	return stats
}

func uiFixtureMessages(
	t *testing.T,
	stats *domain.ReplyStats,
) ([]convports.HistoryMessage, domain.MessageID, domain.MessageID) {
	t.Helper()
	userID, err := domain.NewMessageID()
	require.NoError(t, err)
	assistantID, err := domain.NewMessageID()
	require.NoError(t, err)
	user, err := domain.RestoreMessage(
		userID, domain.RoleUser, "hi", domain.MessageCompleted,
		uiBaseTime, uiBaseTime, domain.RestoredArtifacts{}, nil,
	)
	require.NoError(t, err)
	assistant, err := domain.RestoreMessage(
		assistantID, domain.RoleAssistant, "hello", domain.MessageCompleted,
		uiBaseTime, uiBaseTime.Add(500*time.Millisecond), domain.RestoredArtifacts{}, stats,
	)
	require.NoError(t, err)
	return []convports.HistoryMessage{
		{Seq: 1, Message: user},
		{Seq: 2, Message: assistant},
	}, userID, assistantID
}

func uiFixtureMessagesWithUnmetered(
	t *testing.T,
	stats *domain.ReplyStats,
) ([]convports.HistoryMessage, domain.MessageID, domain.MessageID) {
	t.Helper()
	userID, err := domain.NewMessageID()
	require.NoError(t, err)
	assistantID, err := domain.NewMessageID()
	require.NoError(t, err)
	unmeteredID, err := domain.NewMessageID()
	require.NoError(t, err)
	user, err := domain.RestoreMessage(
		userID, domain.RoleUser, "hello", domain.MessageCompleted,
		uiBaseTime, uiBaseTime, domain.RestoredArtifacts{}, nil,
	)
	require.NoError(t, err)
	assistant, err := domain.RestoreMessage(
		assistantID, domain.RoleAssistant, "hi there", domain.MessageCompleted,
		uiBaseTime.Add(time.Second), uiBaseTime.Add(1500*time.Millisecond), domain.RestoredArtifacts{}, stats,
	)
	require.NoError(t, err)
	unmetered, err := domain.RestoreMessage(
		unmeteredID, domain.RoleUser, "not metered", domain.MessageCompleted,
		uiBaseTime.Add(2*time.Second), uiBaseTime.Add(2*time.Second), domain.RestoredArtifacts{}, nil,
	)
	require.NoError(t, err)
	return []convports.HistoryMessage{
		{Seq: 1, Message: user},
		{Seq: 2, Message: assistant},
		{Seq: 3, Message: unmetered},
	}, userID, assistantID
}

func TestChatServiceGetHistoryMapsStatsAndContext(t *testing.T) {
	stats := uiFixtureStats(t)
	messages, _, assistantID := uiFixtureMessages(t, stats)
	backend := &fakeChatBackend{
		page:   convports.HistoryPage{Messages: messages, OlderCursor: "older-1", NewerCursor: "newer-1"},
		latest: stats,
	}
	cost := int64(12345)
	costs := &fakeCosts{costs: map[string]usagedomain.MessageCost{
		string(assistantID): {
			Micros: cost,
			Breakdown: usagedomain.CostBreakdown{
				InputMicros: 7000, CachedMicros: 300, CacheWriteMicros: 45, OutputMicros: 5000,
			},
		},
	}}
	svc := ui.NewChatService(backend, &emitter{}, ui.WithMessageCosts(costs))

	got, err := svc.GetHistory("", "", 10)
	require.NoError(t, err)
	require.Equal(t, "older-1", got.OlderCursor)
	require.Equal(t, "newer-1", got.NewerCursor)
	require.Len(t, got.Messages, 2)
	require.Nil(t, got.Messages[0].Stats)
	msgStats := got.Messages[1].Stats
	require.NotNil(t, msgStats)

	require.Equal(t, "gpt-test", msgStats.Model)
	require.Equal(t, "openai-main", msgStats.ProfileID)
	require.NotNil(t, msgStats.CostMicros)
	require.Equal(t, int64(12345), *msgStats.CostMicros)
	require.NotNil(t, msgStats.CostBreakdown)
	require.NotNil(t, msgStats.CostBreakdown.InputMicros)
	require.Equal(t, int64(7000), *msgStats.CostBreakdown.InputMicros)
	require.Equal(t, int64(300), *msgStats.CostBreakdown.CachedMicros)
	require.Equal(t, int64(45), *msgStats.CostBreakdown.CacheWriteMicros)
	require.Equal(t, int64(5000), *msgStats.CostBreakdown.OutputMicros)
	require.Equal(t, int64(300), *msgStats.TTFTMs)
	require.Equal(t, int64(2300), msgStats.ModelMs)
	require.Equal(t, int64(20), msgStats.ToolMs)
	require.Equal(t, int64(1880), msgStats.DecodeMs)
	require.Equal(t, int64(500), msgStats.WallMs)
	require.Equal(t, 4096, msgStats.ContextWindow)
	require.Equal(t, int64(60), *msgStats.ContextTokens)
	require.InDelta(t, 50.0/1.88, *msgStats.DecodeTokensPerSecond, 1e-9)

	require.NotNil(t, msgStats.Tokens)
	require.Equal(t, ui.TokenStats{
		Prompt: 150, Completion: 50, Total: 200, CachedPrompt: 10, CacheWrite: 5, Reasoning: 2,
	}, *msgStats.Tokens)

	require.Len(t, msgStats.Steps, 3)
	require.Equal(t, "model", msgStats.Steps[0].Kind)
	require.Equal(t, int64(1500), msgStats.Steps[0].DurationMs)
	require.Equal(t, int64(300), *msgStats.Steps[0].TTFTMs)
	require.Equal(t, ui.TokenStats{
		Prompt: 100, Completion: 40, Total: 140, CachedPrompt: 10, CacheWrite: 5, Reasoning: 2,
	}, *msgStats.Steps[0].Tokens)
	require.Equal(t, "tool", msgStats.Steps[1].Kind)
	require.Equal(t, "calculator", msgStats.Steps[1].Tool)
	require.Equal(t, int64(20), msgStats.Steps[1].DurationMs)
	require.Nil(t, msgStats.Steps[1].TTFTMs)
	require.Nil(t, msgStats.Steps[1].Tokens)
	require.Equal(t, "model", msgStats.Steps[2].Kind)
	require.Equal(t, int64(120), *msgStats.Steps[2].TTFTMs)
	require.Equal(t, ui.TokenStats{Prompt: 50, Completion: 10, Total: 60}, *msgStats.Steps[2].Tokens)

	require.Equal(t, []ui.ToolCallStats{{
		Name: "calculator", Count: 1, Failed: 0, TotalMs: 20,
	}}, msgStats.ToolCalls)

	require.NotNil(t, got.Context)
	require.Equal(t, ui.ContextOccupancy{UsedTokens: 60, WindowTokens: 4096}, *got.Context)
	require.Contains(t, costs.requestedIDs(), string(assistantID))

	payload, err := json.Marshal(got)
	require.NoError(t, err)
	require.Contains(t, string(payload), `"stats":null`)
	require.Contains(t, string(payload), `"context":{"usedTokens":60,"windowTokens":4096}`)
	require.Contains(t, string(payload), `"olderCursor":"older-1"`)
	require.Contains(t, string(payload), `"newerCursor":"newer-1"`)
	require.Contains(t, string(payload), `"cachedPrompt":10`)
	require.Contains(t, string(payload), `"costMicros":12345`)
	require.Contains(t, string(payload), `"costBreakdown":{"inputMicros":7000,"cachedMicros":300,"cacheWriteMicros":45,"outputMicros":5000}`)
	require.Contains(t, string(payload), `"toolCalls":[{"name":"calculator","count":1,"failed":0,"totalMs":20}]`)
}

func TestChatServiceHistoryLegacyAndUnknownTokens(t *testing.T) {
	t.Run("legacy messages have nil stats and nil context", func(t *testing.T) {
		messages, _, _ := uiFixtureMessages(t, nil)
		backend := &fakeChatBackend{page: convports.HistoryPage{Messages: messages}}
		svc := ui.NewChatService(backend, &emitter{})
		got, err := svc.GetHistory("", "", 10)
		require.NoError(t, err)
		require.Nil(t, got.Messages[1].Stats)
		require.Nil(t, got.Context)
		payload, err := json.Marshal(got)
		require.NoError(t, err)
		require.Contains(t, string(payload), `"context":null`)
	})

	t.Run("unknown last step tokens leaves context nil", func(t *testing.T) {
		stats, err := domain.NewReplyStats("m", "p", 4096, []domain.ReplyStep{{
			Kind: domain.StepModel, Duration: 100 * time.Millisecond, FirstOutput: 10 * time.Millisecond,
		}})
		require.NoError(t, err)
		messages, _, _ := uiFixtureMessages(t, stats)
		backend := &fakeChatBackend{page: convports.HistoryPage{Messages: messages}, latest: stats}
		svc := ui.NewChatService(backend, &emitter{})
		got, err := svc.GetHistory("", "", 10)
		require.NoError(t, err)
		require.NotNil(t, got.Messages[1].Stats)
		require.Nil(t, got.Messages[1].Stats.Tokens)
		require.NotNil(t, got.Messages[1].Stats.TTFTMs)
		require.Equal(t, int64(10), *got.Messages[1].Stats.TTFTMs)
		require.Nil(t, got.Messages[1].Stats.DecodeTokensPerSecond)
		require.Nil(t, got.Messages[1].Stats.ContextTokens)
		require.NotNil(t, got.Messages[1].Stats.Steps)
		require.NotNil(t, got.Messages[1].Stats.ToolCalls)
		require.Nil(t, got.Context)
	})

	t.Run("cost backend failure is best-effort", func(t *testing.T) {
		stats := uiFixtureStats(t)
		messages, _, _ := uiFixtureMessages(t, stats)
		backend := &fakeChatBackend{page: convports.HistoryPage{Messages: messages}, latest: stats}
		svc := ui.NewChatService(backend, &emitter{}, ui.WithMessageCosts(&fakeCosts{err: errors.New("boom")}))
		got, err := svc.GetHistory("", "", 10)
		require.NoError(t, err)
		require.NotNil(t, got.Messages[1].Stats)
		require.Nil(t, got.Messages[1].Stats.CostMicros)
		require.Nil(t, got.Messages[1].Stats.CostBreakdown)
	})
}

func TestChatServiceTerminalEventsIncludeStats(t *testing.T) {
	tests := []struct {
		name        string
		eventKind   conversationapp.ReplyEventKind
		wantEvent   string
		wantPayload func(data any) *ui.MessageStats
		wantError   string
	}{
		{
			name:      "done",
			eventKind: conversationapp.ReplyDone,
			wantEvent: ui.EventReplyDone,
			wantPayload: func(data any) *ui.MessageStats {
				payload, ok := data.(ui.ReplyDonePayload)
				if !ok {
					return nil
				}
				return payload.Stats
			},
		},
		{
			name:      "failed",
			eventKind: conversationapp.ReplyFailed,
			wantEvent: ui.EventReplyFailed,
			wantPayload: func(data any) *ui.MessageStats {
				payload, ok := data.(ui.ReplyFailedPayload)
				if !ok {
					return nil
				}
				return payload.Stats
			},
			wantError: "boom",
		},
		{
			name:      "cancelled",
			eventKind: conversationapp.ReplyCancelled,
			wantEvent: ui.EventReplyCancelled,
			wantPayload: func(data any) *ui.MessageStats {
				payload, ok := data.(ui.ReplyCancelledPayload)
				if !ok {
					return nil
				}
				return payload.Stats
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stats := uiFixtureStats(t)
			messageID, err := domain.NewMessageID()
			require.NoError(t, err)
			cost := int64(777)
			event := conversationapp.ReplyEvent{
				Kind:      tc.eventKind,
				MessageID: messageID,
				Text:      "hello",
				Err:       errors.New("boom"),
				Stats:     stats,
				CreatedAt: uiBaseTime,
				UpdatedAt: uiBaseTime.Add(500 * time.Millisecond),
			}
			costs := &fakeCosts{costs: map[string]usagedomain.MessageCost{
				string(messageID): {
					Micros: cost,
					Breakdown: usagedomain.CostBreakdown{
						InputMicros: 700, CachedMicros: 7, CacheWriteMicros: 0, OutputMicros: 70,
					},
				},
			}}
			emitter := &emitter{}
			sink := ui.NewReplyEventSink(emitter, costs)
			sink.EmitReplyEvent(event)

			events := emitter.snapshot()
			require.Len(t, events, 1)
			require.Equal(t, tc.wantEvent, events[0].name)
			statsDTO := tc.wantPayload(events[0].data)
			require.NotNil(t, statsDTO)
			require.Equal(t, "gpt-test", statsDTO.Model)
			require.NotNil(t, statsDTO.CostMicros)
			require.Equal(t, int64(777), *statsDTO.CostMicros)
			require.NotNil(t, statsDTO.CostBreakdown)
			require.Equal(t, int64(700), *statsDTO.CostBreakdown.InputMicros)
			require.Equal(t, int64(7), *statsDTO.CostBreakdown.CachedMicros)
			require.NotNil(t, statsDTO.CostBreakdown.CacheWriteMicros)
			require.Equal(t, int64(0), *statsDTO.CostBreakdown.CacheWriteMicros)
			require.Equal(t, int64(70), *statsDTO.CostBreakdown.OutputMicros)
			require.Equal(t, int64(500), statsDTO.WallMs)
			require.Equal(t, int64(60), *statsDTO.ContextTokens)
			require.Contains(t, costs.requestedIDs(), string(messageID))

			if tc.wantError != "" {
				failed, ok := events[0].data.(ui.ReplyFailedPayload)
				require.True(t, ok)
				require.Equal(t, tc.wantError, failed.Error)
			}

			encoded, err := json.Marshal(events[0].data)
			require.NoError(t, err)
			require.Contains(t, string(encoded), `"stats":{`)
			require.Contains(t, string(encoded), `"profileId":"openai-main"`)
			require.Contains(t, string(encoded), `"costBreakdown":{"inputMicros":700,"cachedMicros":7,"cacheWriteMicros":0,"outputMicros":70}`)
		})
	}
}

func TestChatServiceTerminalEventNilStatsOmitted(t *testing.T) {
	payloads := []any{
		ui.ReplyDonePayload{MessageID: "msg_1", Text: "hi"},
		ui.ReplyFailedPayload{MessageID: "msg_1", Error: "boom"},
		ui.ReplyCancelledPayload{MessageID: "msg_1"},
	}
	for _, payload := range payloads {
		encoded, err := json.Marshal(payload)
		require.NoError(t, err)
		require.NotContains(t, string(encoded), "stats")
	}
}

func TestUsageServiceGetUsageSummary(t *testing.T) {
	cost := int64(123)
	rate := 42.5
	avg := 150.0
	ttsTTFT := 400.0
	unattributedCost := int64(300)
	unattributedAvg := 120.0
	summary := usageapp.GlobalSummary{
		Summary: usagedomain.Summary{
			Overall: usagedomain.OverallTotals{
				Models: []usagedomain.ModelRef{
					{Kind: usagedomain.KindLLM, ProfileID: "llm-1", Model: "gpt"},
					{Kind: usagedomain.KindSTT, ProfileID: "stt-1", Model: "whisper"},
				},
				LLMTokens:             usagedomain.TokenUsage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 999, CachedPromptTokens: 5},
				LLMTokensKnown:        true,
				LLMCalls:              2,
				DecodeTokensPerSecond: &rate,
				AvgTTFTMs:             &avg,
				LLMMs:                 1500,
				DecisionCalls:         1,
				DecisionTokens:        usagedomain.TokenUsage{PromptTokens: 30, CompletionTokens: 3},
				DecisionTokensKnown:   true,
				DecisionMs:            700,
				ToolCalls:             1,
				ToolFailed:            1,
				ToolMs:                40,
				STTRequests:           2,
				STTFailed:             1,
				STTMs:                 500,
				AudioInMs:             60_000,
				TTSPhrases:            3,
				TTSFailed:             0,
				TTSMs:                 900,
				CharsIn:               250,
				AudioOutMs:            3000,
				TTFTTtsMs:             &ttsTTFT,
				FailedCalls:           2,
				CancelledCalls:        1,
				Cost: usagedomain.CostSummary{
					CostMicros: &cost, PricedCalls: 4, UnpricedCalls: 2,
				},
			},
			Profiles: []usagedomain.ProfileTotals{
				{
					Kind: usagedomain.KindLLM, ProfileID: "llm-1", Model: "gpt",
					Calls: 2, FailedCalls: 0, CancelledCalls: 0,
					Tokens:      usagedomain.TokenUsage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120},
					TokensKnown: true, DecodeTokensPerSecond: &rate, AvgTTFTMs: &avg,
					TimeMs: 1500,
					Cost:   usagedomain.CostSummary{CostMicros: &cost, PricedCalls: 2},
				},
			},
		},
		Unattributed: []usagedomain.MessageKindUsage{
			{
				Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
				Calls: 1, CharsIn: 42, AudioOutMs: 800, AvgTTFTMs: &unattributedAvg,
				Cost:      usagedomain.CostSummary{CostMicros: &unattributedCost, PricedCalls: 1},
				Decisions: []usagedomain.DecisionCall{},
			},
		},
	}
	backend := &fakeUsageBackend{summary: summary}
	svc := ui.NewUsageService(backend)

	got, err := svc.GetUsageSummary()
	require.NoError(t, err)
	require.Equal(t, 1, backend.summaryCalls)

	require.Equal(t, []ui.ModelRef{
		{Kind: "llm", ProfileID: "llm-1", Model: "gpt"},
		{Kind: "stt", ProfileID: "stt-1", Model: "whisper"},
	}, got.Overall.Models)
	require.Equal(t, ui.TokenStats{
		Prompt: 100, Completion: 20, Total: 120, CachedPrompt: 5,
	}, got.Overall.LLMTokens)
	require.True(t, got.Overall.LLMTokensKnown)
	require.Equal(t, 2, got.Overall.LLMCalls)
	require.Equal(t, ui.TokenStats{Prompt: 30, Completion: 3, Total: 33}, got.Overall.DecisionTokens)
	require.True(t, got.Overall.DecisionTokensKnown)
	require.Equal(t, 1, got.Overall.DecisionCalls)
	require.Equal(t, int64(700), got.Overall.DecisionMs)
	require.Equal(t, 42.5, *got.Overall.DecodeTokensPerSecond)
	require.Equal(t, 150.0, *got.Overall.AvgTtftMs)
	require.Equal(t, int64(1500), got.Overall.LLMMs)
	require.Equal(t, 400.0, *got.Overall.TTFTTtsMs)
	require.Equal(t, ui.CostSummary{CostMicros: &cost, PricedCalls: 4, UnpricedCalls: 2}, got.Overall.Cost)
	require.Equal(t, 1, got.Overall.ToolCalls)
	require.Equal(t, 1, got.Overall.ToolFailed)
	require.Equal(t, int64(40), got.Overall.ToolMs)
	require.Equal(t, 2, got.Overall.STTRequests)
	require.Equal(t, 1, got.Overall.STTFailed)
	require.Equal(t, int64(500), got.Overall.STTMs)
	require.Equal(t, int64(60_000), got.Overall.AudioInMs)
	require.Equal(t, 3, got.Overall.TTSPhrases)
	require.Equal(t, int64(900), got.Overall.TTSMs)
	require.Equal(t, 250, got.Overall.CharsIn)
	require.Equal(t, int64(3000), got.Overall.AudioOutMs)
	require.Equal(t, 2, got.Overall.FailedCalls)
	require.Equal(t, 1, got.Overall.CancelledCalls)

	require.Len(t, got.Profiles, 1)
	profile := got.Profiles[0]
	require.Equal(t, "llm", profile.Kind)
	require.Equal(t, "llm-1", profile.ProfileID)
	require.Equal(t, "gpt", profile.Model)
	require.Equal(t, 2, profile.Calls)
	require.Equal(t, ui.TokenStats{Prompt: 100, Completion: 20, Total: 120}, profile.Tokens)
	require.True(t, profile.TokensKnown)
	require.Equal(t, 42.5, *profile.DecodeTokensPerSecond)
	require.Equal(t, 150.0, *profile.AvgTtftMs)
	require.Equal(t, int64(1500), profile.TimeMs)
	require.Equal(t, ui.CostSummary{CostMicros: &cost, PricedCalls: 2}, profile.Cost)

	require.Len(t, got.Unattributed, 1)
	unattributed := got.Unattributed[0]
	require.Equal(t, "tts", unattributed.Kind)
	require.Equal(t, "tts-1", unattributed.ProfileID)
	require.Equal(t, "voice", unattributed.Model)
	require.Equal(t, 1, unattributed.Calls)
	require.Equal(t, 42, unattributed.CharsIn)
	require.Equal(t, int64(800), unattributed.AudioOutMs)
	require.Equal(t, 120.0, *unattributed.AvgTtftMs)
	require.Equal(t, ui.CostSummary{CostMicros: &unattributedCost, PricedCalls: 1}, unattributed.Cost)
	require.NotNil(t, unattributed.Decisions)
	require.Empty(t, unattributed.Decisions)

	payload, err := json.Marshal(got)
	require.NoError(t, err)
	require.Contains(t, string(payload), `"overall":{`)
	require.Contains(t, string(payload), `"llmTokens":{"prompt":100,"completion":20,"total":120`)
	require.Contains(t, string(payload), `"cost":{"costMicros":123,"pricedCalls":4,"unpricedCalls":2}`)
	require.Contains(t, string(payload), `"profiles":[`)
	require.Contains(t, string(payload), `"unattributed":[`)
}

func TestUsageServiceEmptySummaryAndErrors(t *testing.T) {
	backend := &fakeUsageBackend{summary: usageapp.GlobalSummary{
		Summary: usagedomain.Summarize(nil),
	}}
	svc := ui.NewUsageService(backend)
	got, err := svc.GetUsageSummary()
	require.NoError(t, err)
	require.NotNil(t, got.Overall.Models)
	require.Empty(t, got.Overall.Models)
	require.NotNil(t, got.Profiles)
	require.Empty(t, got.Profiles)
	require.NotNil(t, got.Unattributed)
	require.Empty(t, got.Unattributed)
	require.Nil(t, got.Overall.Cost.CostMicros)

	backend.summaryErr = errors.New("db failed")
	_, err = svc.GetUsageSummary()
	require.ErrorIs(t, err, backend.summaryErr)
	require.Contains(t, err.Error(), "ui: get usage summary: db failed")
}

func TestUsageServiceGetUsageMessages(t *testing.T) {
	stats := uiFixtureStats(t)
	messages, userID, assistantID := uiFixtureMessagesWithUnmetered(t, stats)
	replyCost := int64(12345)
	decisionCost := int64(20)
	ttsCost := int64(300)
	llmAvg := 210.0
	ttsAvg := 120.0
	confidence := 0.82
	threshold := 0.5
	costs := map[string]usagedomain.MessageCost{
		string(assistantID): {
			Micros: replyCost,
			Breakdown: usagedomain.CostBreakdown{
				InputMicros: 7000, CachedMicros: 300, CacheWriteMicros: 45, OutputMicros: 5000,
			},
		},
	}
	report := usagedomain.MessageUsageReport{
		Messages: []usagedomain.MessageUsage{
			{
				MessageID: string(userID),
				Groups: []usagedomain.MessageKindUsage{
					{
						Kind: usagedomain.KindSTT, ProfileID: "stt-1", Model: "whisper",
						Calls: 1, TimeMs: 400, AudioInMs: 1500,
						Cost:      usagedomain.CostSummary{UnpricedCalls: 1},
						Decisions: []usagedomain.DecisionCall{},
					},
				},
			},
			{
				MessageID: string(assistantID),
				Groups: []usagedomain.MessageKindUsage{
					{
						Kind: usagedomain.KindLLM, ProfileID: "openai-main", Model: "gpt-test",
						Calls: 2, FailedCalls: 1,
						Tokens: usagedomain.TokenUsage{
							PromptTokens: 150, CompletionTokens: 50, TotalTokens: 200,
							CachedPromptTokens: 10, CacheWriteTokens: 5, ReasoningTokens: 2,
						},
						TokensKnown: true, TimeMs: 2300, AvgTTFTMs: &llmAvg,
						Cost: usagedomain.CostSummary{
							CostMicros: &replyCost, PricedCalls: 2,
						},
						Decisions: []usagedomain.DecisionCall{},
					},
					{
						Kind: usagedomain.KindDecision, ProfileID: "dec-1", Model: "jev",
						Calls: 2, FailedCalls: 1,
						Tokens: usagedomain.TokenUsage{
							PromptTokens: 30, CompletionTokens: 3, TotalTokens: 33,
						},
						TokensKnown: true, TimeMs: 1100,
						Cost: usagedomain.CostSummary{
							CostMicros: &decisionCost, PricedCalls: 1, UnpricedCalls: 1,
						},
						Decisions: []usagedomain.DecisionCall{
							{
								RecordID:   "use_dec_0",
								OccurredAt: uiBaseTime.Add(2 * time.Second),
								Outcome:    usagedomain.OutcomeCancelled,
								DurationMs: 100,
								Detail: &usagedomain.DecisionDetail{
									QuestionKey:   "interruption_decision",
									ModelChoice:   "retort",
									Confidence:    &confidence,
									Threshold:     &threshold,
									Probabilities: map[string]float64{"retort": 0.8, "yield": 0.2},
									ResponseID:    "resp_1",
									Model:         "jev-1",
									Provider:      "TypeSafe",
									Effective:     "retort",
									Response:      json.RawMessage(`{"id":"resp_1"}`),
								},
							},
							{
								RecordID:    "use_dec_1",
								OccurredAt:  uiBaseTime.Add(3 * time.Second),
								Outcome:     usagedomain.OutcomeFailed,
								DurationMs:  300,
								Tokens:      usagedomain.TokenUsage{PromptTokens: 10, CompletionTokens: 1, TotalTokens: 11},
								TokensKnown: true,
								CostMicros:  &decisionCost,
								Detail: &usagedomain.DecisionDetail{
									QuestionKey: "interruption_decision",
									Effective:   "yield",
									Fallback:    "low_confidence",
								},
							},
						},
					},
				},
			},
		},
		Unattributed: []usagedomain.MessageKindUsage{
			{
				Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
				Calls: 1, CharsIn: 42, AudioOutMs: 800, AvgTTFTMs: &ttsAvg,
				Cost:      usagedomain.CostSummary{CostMicros: &ttsCost, PricedCalls: 1},
				Decisions: []usagedomain.DecisionCall{},
			},
		},
	}

	backend := &fakeUsageBackend{details: usageapp.MessageUsageDetails{Report: report, Costs: costs}}
	page := convports.HistoryPage{Messages: messages, OlderCursor: "older-cur", NewerCursor: "newer-cur"}
	reader := &fakeHistoryReader{page: page}
	svc := ui.NewUsageService(backend, ui.WithHistoryReader(reader))

	got, err := svc.GetUsageMessages("cursor-1", "newer", 10)
	require.NoError(t, err)
	require.Equal(t, convports.HistoryPageQuery{
		Cursor: "cursor-1", Direction: convports.PageNewer, Limit: 10,
	}, reader.query)
	require.Equal(t, 1, reader.calls)
	require.Equal(t, 1, backend.detailCalls)
	wantKnown := make([]string, 0, len(messages))
	for _, message := range messages {
		wantKnown = append(wantKnown, string(message.Message.ID()))
	}
	require.Equal(t, wantKnown, backend.ids)

	// Reply stats parity with ChatService for the same message and costs.
	chatBackend := &fakeChatBackend{page: page, latest: stats}
	chatSvc := ui.NewChatService(chatBackend, &emitter{}, ui.WithMessageCosts(&fakeCosts{costs: costs}))
	chatPage, err := chatSvc.GetHistory("cursor-1", "newer", 10)
	require.NoError(t, err)
	require.Len(t, chatPage.Messages, 3)
	replyStats := chatPage.Messages[1].Stats
	require.NotNil(t, replyStats)
	require.NotNil(t, replyStats.CostMicros)
	require.Equal(t, replyCost, *replyStats.CostMicros)

	want := ui.UsageMessagesPage{
		Messages: []ui.UsageMessage{
			{
				MessageID: string(userID),
				Role:      "user",
				Status:    "completed",
				CreatedAt: uiBaseTime,
				Text:      "hello",
				Groups: []ui.MessageKindUsage{
					{
						Kind: "stt", ProfileID: "stt-1", Model: "whisper",
						Calls: 1, TimeMs: 400, AudioInMs: 1500,
						Cost:      ui.CostSummary{UnpricedCalls: 1},
						Decisions: []ui.DecisionCall{},
					},
				},
			},
			{
				MessageID: string(assistantID),
				Role:      "assistant",
				Status:    "completed",
				CreatedAt: uiBaseTime.Add(time.Second),
				Text:      "hi there",
				Reply:     replyStats,
				Groups: []ui.MessageKindUsage{
					{
						Kind: "llm", ProfileID: "openai-main", Model: "gpt-test",
						Calls: 2, FailedCalls: 1,
						Tokens: ui.TokenStats{
							Prompt: 150, Completion: 50, Total: 200,
							CachedPrompt: 10, CacheWrite: 5, Reasoning: 2,
						},
						TokensKnown: true, TimeMs: 2300, AvgTtftMs: &llmAvg,
						Cost:      ui.CostSummary{CostMicros: &replyCost, PricedCalls: 2},
						Decisions: []ui.DecisionCall{},
					},
					{
						Kind: "decision", ProfileID: "dec-1", Model: "jev",
						Calls: 2, FailedCalls: 1,
						Tokens:      ui.TokenStats{Prompt: 30, Completion: 3, Total: 33},
						TokensKnown: true, TimeMs: 1100,
						Cost: ui.CostSummary{
							CostMicros: &decisionCost, PricedCalls: 1, UnpricedCalls: 1,
						},
						Decisions: []ui.DecisionCall{
							{
								RecordID:   "use_dec_0",
								OccurredAt: uiBaseTime.Add(2 * time.Second),
								Outcome:    "cancelled",
								DurationMs: 100,
								Detail: &ui.DecisionDetail{
									QuestionKey:   "interruption_decision",
									ModelChoice:   "retort",
									Confidence:    &confidence,
									Threshold:     &threshold,
									Probabilities: map[string]float64{"retort": 0.8, "yield": 0.2},
									ResponseID:    "resp_1",
									Model:         "jev-1",
									Provider:      "TypeSafe",
									Effective:     "retort",
									ResponseJSON:  `{"id":"resp_1"}`,
								},
							},
							{
								RecordID:    "use_dec_1",
								OccurredAt:  uiBaseTime.Add(3 * time.Second),
								Outcome:     "failed",
								DurationMs:  300,
								Tokens:      ui.TokenStats{Prompt: 10, Completion: 1, Total: 11},
								TokensKnown: true,
								CostMicros:  &decisionCost,
								Detail: &ui.DecisionDetail{
									QuestionKey: "interruption_decision",
									Effective:   "yield",
									Fallback:    "low_confidence",
								},
							},
						},
					},
				},
			},
		},
		OlderCursor: "older-cur",
		NewerCursor: "newer-cur",
	}
	require.Equal(t, want, got)

	detailJSON, err := json.Marshal(got.Messages[1].Groups[1].Decisions[0].Detail)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"questionKey": "interruption_decision",
		"modelChoice": "retort",
		"confidence": 0.82,
		"threshold": 0.5,
		"probabilities": {"retort": 0.8, "yield": 0.2},
		"responseId": "resp_1",
		"model": "jev-1",
		"provider": "TypeSafe",
		"effective": "retort",
		"responseJson": "{\"id\":\"resp_1\"}"
	}`, string(detailJSON))

	payload, err := json.Marshal(got)
	require.NoError(t, err)
	var decoded struct {
		Messages    []map[string]any `json:"messages"`
		OlderCursor string           `json:"olderCursor"`
		NewerCursor string           `json:"newerCursor"`
	}
	require.NoError(t, json.Unmarshal(payload, &decoded))
	require.Len(t, decoded.Messages, 2)
	require.NotContains(t, decoded.Messages[0], "reply")
	require.Contains(t, decoded.Messages[1], "reply")
	require.Equal(t, "2026-12-24T09:00:00Z", decoded.Messages[0]["createdAt"])
	require.Equal(t, "older-cur", decoded.OlderCursor)
	require.Equal(t, "newer-cur", decoded.NewerCursor)
	require.NotContains(t, string(payload), "unattributed")
}

func TestUsageServiceGetUsageMessagesIgnoresUnknownGroupsAndSummaryReportsUnattributed(t *testing.T) {
	stats := uiFixtureStats(t)
	messages, userID, _ := uiFixtureMessages(t, stats)
	orphanID := "msg_orphan"
	orphanCost := int64(20)
	unattributedTTS := int64(750)
	ttsAvg := 120.0
	llmAvg := 100.0
	detailsReport := usagedomain.MessageUsageReport{
		Messages: []usagedomain.MessageUsage{
			{
				MessageID: string(userID),
				Groups: []usagedomain.MessageKindUsage{
					{
						Kind: usagedomain.KindSTT, ProfileID: "stt-1", Model: "whisper",
						Calls: 1, TimeMs: 200, AudioInMs: 1000,
						Cost:      usagedomain.CostSummary{UnpricedCalls: 1},
						Decisions: []usagedomain.DecisionCall{},
					},
				},
			},
			{
				MessageID: orphanID,
				Groups: []usagedomain.MessageKindUsage{
					{
						Kind: usagedomain.KindLLM, ProfileID: "llm-1", Model: "gpt",
						Calls: 1, TimeMs: 500, AvgTTFTMs: &llmAvg,
						Tokens:      usagedomain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
						TokensKnown: true,
						Cost:        usagedomain.CostSummary{CostMicros: &orphanCost, PricedCalls: 1},
						Decisions:   []usagedomain.DecisionCall{},
					},
				},
			},
		},
		Unattributed: []usagedomain.MessageKindUsage{},
	}
	summary := usageapp.GlobalSummary{
		Summary: usagedomain.Summary{Overall: usagedomain.OverallTotals{LLMCalls: 1}},
		Unattributed: []usagedomain.MessageKindUsage{
			{
				Kind: usagedomain.KindLLM, ProfileID: "llm-1", Model: "gpt",
				Calls: 1, TimeMs: 500, AvgTTFTMs: &llmAvg,
				Tokens:      usagedomain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
				TokensKnown: true,
				Cost:        usagedomain.CostSummary{CostMicros: &orphanCost, PricedCalls: 1},
				Decisions:   []usagedomain.DecisionCall{},
			},
			{
				Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
				Calls: 1, CharsIn: 50, AudioOutMs: 400, AvgTTFTMs: &ttsAvg,
				Cost:      usagedomain.CostSummary{CostMicros: &unattributedTTS, PricedCalls: 1},
				Decisions: []usagedomain.DecisionCall{},
			},
		},
	}
	backend := &fakeUsageBackend{
		summary: summary,
		details: usageapp.MessageUsageDetails{
			Report: detailsReport,
			Costs:  map[string]usagedomain.MessageCost{},
		},
	}
	reader := &fakeHistoryReader{page: convports.HistoryPage{Messages: messages}}
	svc := ui.NewUsageService(backend, ui.WithHistoryReader(reader))

	gotPage, err := svc.GetUsageMessages("", "", 10)
	require.NoError(t, err)
	require.Equal(t, []string{string(userID), string(messages[1].Message.ID())}, backend.ids)
	require.Len(t, gotPage.Messages, 2)
	require.Equal(t, string(userID), gotPage.Messages[0].MessageID)
	require.Len(t, gotPage.Messages[0].Groups, 1)
	require.Equal(t, "stt", gotPage.Messages[0].Groups[0].Kind)
	require.Empty(t, gotPage.Messages[1].Groups)
	require.NotNil(t, gotPage.Messages[1].Reply)
	for _, message := range gotPage.Messages {
		require.NotEqual(t, orphanID, message.MessageID)
	}

	gotSummary, err := svc.GetUsageSummary()
	require.NoError(t, err)
	require.Len(t, gotSummary.Unattributed, 2)
	orphan := gotSummary.Unattributed[0]
	require.Equal(t, "llm", orphan.Kind)
	require.Equal(t, "llm-1", orphan.ProfileID)
	require.Equal(t, "gpt", orphan.Model)
	require.Equal(t, 1, orphan.Calls)
	require.Equal(t, ui.TokenStats{Prompt: 10, Completion: 5, Total: 15}, orphan.Tokens)
	require.True(t, orphan.TokensKnown)
	require.NotNil(t, orphan.AvgTtftMs)
	require.Equal(t, 100.0, *orphan.AvgTtftMs)
	require.NotNil(t, orphan.Cost.CostMicros)
	require.Equal(t, int64(20), *orphan.Cost.CostMicros)
	require.Equal(t, 1, orphan.Cost.PricedCalls)

	unattributed := gotSummary.Unattributed[1]
	require.Equal(t, "tts", unattributed.Kind)
	require.Equal(t, "tts-1", unattributed.ProfileID)
	require.Equal(t, 50, unattributed.CharsIn)
	require.NotNil(t, unattributed.Cost.CostMicros)
	require.Equal(t, int64(750), *unattributed.Cost.CostMicros)
}

func TestUsageServiceGetUsageMessagesSingleReadSnapshot(t *testing.T) {
	stats := uiFixtureStats(t)
	messages, _, assistantID := uiFixtureMessages(t, stats)
	cost := int64(20)
	details := usageapp.MessageUsageDetails{
		Report: usagedomain.MessageUsageReport{
			Messages: []usagedomain.MessageUsage{
				{
					MessageID: string(assistantID),
					Groups: []usagedomain.MessageKindUsage{
						{
							Kind: usagedomain.KindLLM, ProfileID: "openai-main", Model: "gpt-test",
							Calls: 1, TimeMs: 500,
							Tokens:      usagedomain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
							TokensKnown: true,
							Cost:        usagedomain.CostSummary{CostMicros: &cost, PricedCalls: 1},
							Decisions:   []usagedomain.DecisionCall{},
						},
					},
				},
			},
			Unattributed: []usagedomain.MessageKindUsage{},
		},
		Costs: map[string]usagedomain.MessageCost{
			string(assistantID): {
				Micros:    cost,
				Breakdown: usagedomain.CostBreakdown{InputMicros: 10, OutputMicros: 10},
			},
		},
	}
	backend := &fakeUsageBackend{details: details}
	reader := &fakeHistoryReader{page: convports.HistoryPage{Messages: messages}}
	svc := ui.NewUsageService(backend, ui.WithHistoryReader(reader))

	got, err := svc.GetUsageMessages("", "", 10)
	require.NoError(t, err)
	require.Equal(t, 1, backend.detailCalls)
	wantIDs := make([]string, 0, len(messages))
	for _, message := range messages {
		wantIDs = append(wantIDs, string(message.Message.ID()))
	}
	require.Equal(t, wantIDs, backend.ids)
	require.Len(t, got.Messages, 1)
	require.Equal(t, string(assistantID), got.Messages[0].MessageID)
	require.NotNil(t, got.Messages[0].Reply)
	require.NotNil(t, got.Messages[0].Reply.CostMicros)
	require.Equal(t, int64(20), *got.Messages[0].Reply.CostMicros)
	require.Len(t, got.Messages[0].Groups, 1)
	require.NotNil(t, got.Messages[0].Groups[0].Cost.CostMicros)
	require.Equal(t, int64(20), *got.Messages[0].Groups[0].Cost.CostMicros)
}

func TestUsageServiceGetUsageMessagesEmptyAndErrors(t *testing.T) {
	t.Run("empty page without stats", func(t *testing.T) {
		messages, _, _ := uiFixtureMessages(t, nil)
		backend := &fakeUsageBackend{}
		reader := &fakeHistoryReader{page: convports.HistoryPage{Messages: messages}}
		svc := ui.NewUsageService(backend, ui.WithHistoryReader(reader))

		got, err := svc.GetUsageMessages("", "", 10)
		require.NoError(t, err)
		require.NotNil(t, got.Messages)
		require.Empty(t, got.Messages)
		require.Equal(t, 1, backend.detailCalls)
		wantIDs := make([]string, 0, len(messages))
		for _, message := range messages {
			wantIDs = append(wantIDs, string(message.Message.ID()))
		}
		require.Equal(t, wantIDs, backend.ids)
		payload, err := json.Marshal(got)
		require.NoError(t, err)
		require.JSONEq(t, `{"messages":[],"olderCursor":"","newerCursor":""}`, string(payload))
	})

	t.Run("stats without ledger groups", func(t *testing.T) {
		stats := uiFixtureStats(t)
		messages, _, assistantID := uiFixtureMessages(t, stats)
		backend := &fakeUsageBackend{}
		reader := &fakeHistoryReader{page: convports.HistoryPage{Messages: messages, OlderCursor: "o"}}
		svc := ui.NewUsageService(backend, ui.WithHistoryReader(reader))

		got, err := svc.GetUsageMessages("", "", 10)
		require.NoError(t, err)
		require.Len(t, got.Messages, 1)
		require.Equal(t, "o", got.OlderCursor)
		require.Equal(t, string(assistantID), got.Messages[0].MessageID)
		require.NotNil(t, got.Messages[0].Reply)
		require.NotNil(t, got.Messages[0].Groups)
		require.Empty(t, got.Messages[0].Groups)
	})

	t.Run("invalid direction", func(t *testing.T) {
		backend := &fakeUsageBackend{}
		reader := &fakeHistoryReader{}
		svc := ui.NewUsageService(backend, ui.WithHistoryReader(reader))
		_, err := svc.GetUsageMessages("", "sideways", 10)
		require.Error(t, err)
		require.Contains(t, err.Error(), "ui: get usage messages")
		require.Equal(t, 0, reader.calls)
		require.Equal(t, 0, backend.detailCalls)
	})

	t.Run("missing history reader", func(t *testing.T) {
		backend := &fakeUsageBackend{}
		svc := ui.NewUsageService(backend)
		_, err := svc.GetUsageMessages("", "", 10)
		require.Error(t, err)
		require.Contains(t, err.Error(), "history reader unavailable")
		require.Equal(t, 0, backend.detailCalls)
	})

	t.Run("history error", func(t *testing.T) {
		backend := &fakeUsageBackend{}
		boom := errors.New("history down")
		reader := &fakeHistoryReader{err: boom}
		svc := ui.NewUsageService(backend, ui.WithHistoryReader(reader))
		_, err := svc.GetUsageMessages("", "", 10)
		require.ErrorIs(t, err, boom)
		require.Contains(t, err.Error(), "ui: get usage messages")
		require.Equal(t, 0, backend.detailCalls)
	})

	t.Run("invalid cursor from reader", func(t *testing.T) {
		backend := &fakeUsageBackend{}
		reader := &fakeHistoryReader{err: convports.ErrInvalidCursor}
		svc := ui.NewUsageService(backend, ui.WithHistoryReader(reader))
		_, err := svc.GetUsageMessages("bad", "", 10)
		require.ErrorIs(t, err, convports.ErrInvalidCursor)
		require.Contains(t, err.Error(), "ui: get usage messages")
		require.Equal(t, 0, backend.detailCalls)
	})

	t.Run("message usages error", func(t *testing.T) {
		stats := uiFixtureStats(t)
		messages, _, _ := uiFixtureMessages(t, stats)
		boom := errors.New("ledger down")
		backend := &fakeUsageBackend{detailsErr: boom}
		reader := &fakeHistoryReader{page: convports.HistoryPage{Messages: messages}}
		svc := ui.NewUsageService(backend, ui.WithHistoryReader(reader))
		_, err := svc.GetUsageMessages("", "", 10)
		require.ErrorIs(t, err, boom)
		require.Contains(t, err.Error(), "ui: get usage messages: ledger down")
		require.Equal(t, 1, backend.detailCalls)
	})
}

func TestUsageServiceGetUsageMessagesNormalizesQuery(t *testing.T) {
	backend := &fakeUsageBackend{}
	reader := &fakeHistoryReader{}
	svc := ui.NewUsageService(backend, ui.WithHistoryReader(reader))

	_, err := svc.GetUsageMessages("", "", 0)
	require.NoError(t, err)
	require.Equal(t, convports.HistoryPageQuery{
		Direction: convports.PageOlder, Limit: convports.DefaultHistoryLimit,
	}, reader.query)

	_, err = svc.GetUsageMessages("cur", "newer", convports.MaxHistoryLimit+100)
	require.NoError(t, err)
	require.Equal(t, convports.HistoryPageQuery{
		Cursor: "cur", Direction: convports.PageNewer, Limit: convports.MaxHistoryLimit,
	}, reader.query)
}
