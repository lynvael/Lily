package ui_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/ui"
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
			Tool:     "create_conversation",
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

func uiFixtureConversation(t *testing.T, stats *domain.ReplyStats) (domain.Conversation, domain.MessageID) {
	t.Helper()
	convID, err := domain.NewConversationID()
	require.NoError(t, err)
	userID, err := domain.NewMessageID()
	require.NoError(t, err)
	assistantID, err := domain.NewMessageID()
	require.NoError(t, err)
	user, err := domain.RestoreMessage(userID, domain.RoleUser, "hi", domain.MessageCompleted, uiBaseTime, uiBaseTime, nil)
	require.NoError(t, err)
	assistant, err := domain.RestoreMessage(
		assistantID, domain.RoleAssistant, "hello", domain.MessageCompleted,
		uiBaseTime, uiBaseTime.Add(500*time.Millisecond), stats,
	)
	require.NoError(t, err)
	conv, err := domain.RestoreConversation(convID, "Chat", uiBaseTime, uiBaseTime.Add(500*time.Millisecond), []domain.Message{user, assistant})
	require.NoError(t, err)
	return *conv, assistantID
}

type fakeCostBackend struct {
	costs map[string]usagedomain.MessageCost
	err   error
}

func (f *fakeCostBackend) MessageCosts(context.Context, string) (map[string]usagedomain.MessageCost, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.costs, nil
}

func TestChatServiceGetConversationMapsStatsAndContext(t *testing.T) {
	stats := uiFixtureStats(t)
	conv, assistantID := uiFixtureConversation(t, stats)
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{conv.ID(): conv}}
	cost := int64(12345)
	svc := ui.NewChatService(backend, &fakeEmitter{}, ui.WithMessageCosts(&fakeCostBackend{
		costs: map[string]usagedomain.MessageCost{
			string(assistantID): {
				Micros: cost,
				Breakdown: usagedomain.CostBreakdown{
					InputMicros: 7000, CachedMicros: 300, CacheWriteMicros: 45, OutputMicros: 5000,
				},
			},
		},
	}))

	got, err := svc.GetConversation(string(conv.ID()))
	require.NoError(t, err)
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
	require.Equal(t, "create_conversation", msgStats.Steps[1].Tool)
	require.Equal(t, int64(20), msgStats.Steps[1].DurationMs)
	require.Nil(t, msgStats.Steps[1].TTFTMs)
	require.Nil(t, msgStats.Steps[1].Tokens)
	require.Equal(t, "model", msgStats.Steps[2].Kind)
	require.Equal(t, int64(120), *msgStats.Steps[2].TTFTMs)
	require.Equal(t, ui.TokenStats{Prompt: 50, Completion: 10, Total: 60}, *msgStats.Steps[2].Tokens)

	require.Equal(t, []ui.ToolCallStats{{
		Name: "create_conversation", Count: 1, Failed: 0, TotalMs: 20,
	}}, msgStats.ToolCalls)

	require.NotNil(t, got.Context)
	require.Equal(t, ui.ContextOccupancy{UsedTokens: 60, WindowTokens: 4096}, *got.Context)

	payload, err := json.Marshal(got)
	require.NoError(t, err)
	require.Contains(t, string(payload), `"stats":null`)
	require.Contains(t, string(payload), `"context":{"usedTokens":60,"windowTokens":4096}`)
	require.Contains(t, string(payload), `"cachedPrompt":10`)
	require.Contains(t, string(payload), `"costMicros":12345`)
	require.Contains(t, string(payload), `"costBreakdown":{"inputMicros":7000,"cachedMicros":300,"cacheWriteMicros":45,"outputMicros":5000}`)
	require.Contains(t, string(payload), `"toolCalls":[{"name":"create_conversation","count":1,"failed":0,"totalMs":20}]`)
}

func TestChatServiceConversationLegacyAndUnknownTokens(t *testing.T) {
	t.Run("legacy messages have nil stats and nil context", func(t *testing.T) {
		conv, _ := uiFixtureConversation(t, nil)
		backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{conv.ID(): conv}}
		svc := ui.NewChatService(backend, &fakeEmitter{})
		got, err := svc.GetConversation(string(conv.ID()))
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
		conv, _ := uiFixtureConversation(t, stats)
		backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{conv.ID(): conv}}
		svc := ui.NewChatService(backend, &fakeEmitter{})
		got, err := svc.GetConversation(string(conv.ID()))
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
		conv, _ := uiFixtureConversation(t, stats)
		backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{conv.ID(): conv}}
		svc := ui.NewChatService(backend, &fakeEmitter{}, ui.WithMessageCosts(&fakeCostBackend{err: errors.New("boom")}))
		got, err := svc.GetConversation(string(conv.ID()))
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
		wantPayload func(t *testing.T, data any) *ui.MessageStats
	}{
		{
			name:      "done",
			eventKind: conversationapp.ReplyDone,
			wantEvent: ui.EventReplyDone,
			wantPayload: func(_ *testing.T, data any) *ui.MessageStats {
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
			wantPayload: func(_ *testing.T, data any) *ui.MessageStats {
				payload, ok := data.(ui.ReplyFailedPayload)
				if !ok {
					return nil
				}
				return payload.Stats
			},
		},
		{
			name:      "cancelled",
			eventKind: conversationapp.ReplyCancelled,
			wantEvent: ui.EventReplyCancelled,
			wantPayload: func(_ *testing.T, data any) *ui.MessageStats {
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
			conv, messageID := uiFixtureConversation(t, stats)
			cost := int64(777)
			event := conversationapp.ReplyEvent{
				Kind:      tc.eventKind,
				MessageID: messageID,
				Text:      "hello",
				Err:       errors.New("boom"),
				Stats:     stats,
			}
			stream := &scriptedReplyStream{events: []conversationapp.ReplyEvent{
				{Kind: conversationapp.ReplyStarted, MessageID: messageID},
				event,
			}}
			backend := &fakeChatBackend{
				conversations: map[domain.ConversationID]domain.Conversation{conv.ID(): conv},
				stream:        stream,
			}
			emitter := &fakeEmitter{}
			svc := ui.NewChatService(backend, emitter, ui.WithMessageCosts(&fakeCostBackend{
				costs: map[string]usagedomain.MessageCost{
					string(messageID): {
						Micros: cost,
						Breakdown: usagedomain.CostBreakdown{
							InputMicros: 700, CachedMicros: 7, CacheWriteMicros: 0, OutputMicros: 70,
						},
					},
				},
			}))
			msgID, err := svc.SendMessage(string(conv.ID()), "hi")
			require.NoError(t, err)
			require.Equal(t, string(messageID), msgID)
			require.Eventually(t, func() bool {
				for _, rec := range emitter.snapshot() {
					if rec.Name == tc.wantEvent {
						return true
					}
				}
				return false
			}, time.Second, 10*time.Millisecond)

			var payload any
			for _, rec := range emitter.snapshot() {
				if rec.Name == tc.wantEvent {
					payload = rec.Data
				}
			}
			statsDTO := tc.wantPayload(t, payload)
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

			encoded, err := json.Marshal(payload)
			require.NoError(t, err)
			require.Contains(t, string(encoded), `"stats":{`)
			require.Contains(t, string(encoded), `"profileId":"openai-main"`)
			require.Contains(t, string(encoded), `"costBreakdown":{"inputMicros":700,"cachedMicros":7,"cacheWriteMicros":0,"outputMicros":70}`)
		})
	}
}

func TestChatServiceTerminalEventNilStatsOmitted(t *testing.T) {
	payload, err := json.Marshal(ui.ReplyDonePayload{
		ConversationID: "conv_1",
		MessageID:      "msg_1",
		Text:           "hi",
	})
	require.NoError(t, err)
	require.NotContains(t, string(payload), "stats")
}

type fakeUsageBackend struct {
	summary usagedomain.DialogueSummary
	err     error
	lastID  string
}

func (f *fakeUsageBackend) DialogueSummary(_ context.Context, conversationID string) (usagedomain.DialogueSummary, error) {
	f.lastID = conversationID
	if f.err != nil {
		return usagedomain.DialogueSummary{}, f.err
	}
	return f.summary, nil
}

func TestUsageServiceGetDialogueUsage(t *testing.T) {
	cost := int64(123)
	rate := 42.5
	avg := 150.0
	ttsTTFT := 400.0
	summary := usagedomain.DialogueSummary{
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
	}
	convID, err := domain.NewConversationID()
	require.NoError(t, err)
	backend := &fakeUsageBackend{summary: summary}
	svc := ui.NewUsageService(backend)

	got, err := svc.GetDialogueUsage(string(convID))
	require.NoError(t, err)
	require.Equal(t, string(convID), backend.lastID)

	require.Equal(t, []ui.ModelRef{
		{Kind: "llm", ProfileID: "llm-1", Model: "gpt"},
		{Kind: "stt", ProfileID: "stt-1", Model: "whisper"},
	}, got.Overall.Models)
	require.Equal(t, ui.TokenStats{
		Prompt: 100, Completion: 20, Total: 120, CachedPrompt: 5,
	}, got.Overall.LLMTokens)
	require.True(t, got.Overall.LLMTokensKnown)
	require.Equal(t, ui.TokenStats{Prompt: 30, Completion: 3, Total: 33}, got.Overall.DecisionTokens)
	require.True(t, got.Overall.DecisionTokensKnown)
	require.Equal(t, 42.5, *got.Overall.DecodeTokensPerSecond)
	require.Equal(t, 150.0, *got.Overall.AvgTtftMs)
	require.Equal(t, 400.0, *got.Overall.TTFTTtsMs)
	require.Equal(t, ui.CostSummary{CostMicros: &cost, PricedCalls: 4, UnpricedCalls: 2}, got.Overall.Cost)
	require.Equal(t, 1, got.Overall.ToolCalls)
	require.Equal(t, 1, got.Overall.ToolFailed)
	require.Equal(t, 2, got.Overall.STTRequests)
	require.Equal(t, 1, got.Overall.STTFailed)
	require.Equal(t, 3, got.Overall.TTSPhrases)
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

	payload, err := json.Marshal(got)
	require.NoError(t, err)
	require.Contains(t, string(payload), `"overall":{`)
	require.Contains(t, string(payload), `"llmTokens":{"prompt":100,"completion":20,"total":120`)
	require.Contains(t, string(payload), `"cost":{"costMicros":123,"pricedCalls":4,"unpricedCalls":2}`)
	require.Contains(t, string(payload), `"profiles":[`)
}

func TestUsageServiceEmptySummaryAndErrors(t *testing.T) {
	convID, err := domain.NewConversationID()
	require.NoError(t, err)
	backend := &fakeUsageBackend{summary: usagedomain.Summarize(nil)}
	svc := ui.NewUsageService(backend)
	got, err := svc.GetDialogueUsage(string(convID))
	require.NoError(t, err)
	require.NotNil(t, got.Overall.Models)
	require.Empty(t, got.Overall.Models)
	require.NotNil(t, got.Profiles)
	require.Empty(t, got.Profiles)
	require.Nil(t, got.Overall.Cost.CostMicros)

	backend.lastID = ""
	_, err = svc.GetDialogueUsage("bogus")
	require.Error(t, err)
	require.Contains(t, err.Error(), "ui: get dialogue usage")
	require.Empty(t, backend.lastID)

	backend.err = errors.New("db failed")
	_, err = svc.GetDialogueUsage(string(convID))
	require.ErrorIs(t, err, backend.err)
	require.Contains(t, err.Error(), "ui: get dialogue usage "+string(convID))
}
