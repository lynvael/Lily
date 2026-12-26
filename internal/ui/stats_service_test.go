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
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/ui"
	usageapp "github.com/lynvael/Lily/internal/usage/app"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

var uiBaseTime = time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)

func int64Ptr(v int64) *int64 { return &v }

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
	summary      usagedomain.DialogueSummary
	report       usagedomain.MessageUsageReport
	costs        map[string]usagedomain.MessageCost
	err          error
	detailsErr   error
	lastID       string
	lastKnownIDs []string
	detailsCalls int
}

func (f *fakeUsageBackend) DialogueSummary(_ context.Context, conversationID string) (usagedomain.DialogueSummary, error) {
	f.lastID = conversationID
	if f.err != nil {
		return usagedomain.DialogueSummary{}, f.err
	}
	return f.summary, nil
}

func (f *fakeUsageBackend) MessageUsageDetails(
	_ context.Context,
	conversationID string,
	knownMessageIDs []string,
) (usageapp.MessageUsageDetails, error) {
	f.lastID = conversationID
	f.lastKnownIDs = append([]string(nil), knownMessageIDs...)
	f.detailsCalls++
	if f.detailsErr != nil {
		return usageapp.MessageUsageDetails{}, f.detailsErr
	}
	return usageapp.MessageUsageDetails{Report: f.report, Costs: f.costs}, nil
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

func uiFixtureMessagesConversation(
	t *testing.T,
	stats *domain.ReplyStats,
) (domain.Conversation, domain.MessageID, domain.MessageID) {
	t.Helper()
	convID, err := domain.NewConversationID()
	require.NoError(t, err)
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
	conv, err := domain.RestoreConversation(
		convID, "Chat", uiBaseTime, uiBaseTime.Add(2*time.Second),
		[]domain.Message{user, assistant, unmetered},
	)
	require.NoError(t, err)
	return *conv, userID, assistantID
}

func TestUsageServiceGetDialogueMessages(t *testing.T) {
	stats := uiFixtureStats(t)
	conv, userID, assistantID := uiFixtureMessagesConversation(t, stats)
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
						Cost: usagedomain.CostSummary{UnpricedCalls: 1},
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
				Cost: usagedomain.CostSummary{CostMicros: &ttsCost, PricedCalls: 1},
			},
		},
	}

	backend := &fakeUsageBackend{report: report, costs: costs}
	reader := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{conv.ID(): conv}}
	svc := ui.NewUsageService(backend, ui.WithConversationReader(reader))

	got, err := svc.GetDialogueMessages(string(conv.ID()))
	require.NoError(t, err)
	require.Equal(t, string(conv.ID()), backend.lastID)
	require.Equal(t, 1, backend.detailsCalls)
	wantKnown := make([]string, 0, len(conv.Messages()))
	for _, message := range conv.Messages() {
		wantKnown = append(wantKnown, string(message.ID()))
	}
	require.Equal(t, wantKnown, backend.lastKnownIDs)

	// Reply stats parity with ChatService for the same message and costs.
	chatBackend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{conv.ID(): conv}}
	chatSvc := ui.NewChatService(chatBackend, &fakeEmitter{}, ui.WithMessageCosts(&fakeCostBackend{costs: costs}))
	chatConv, err := chatSvc.GetConversation(string(conv.ID()))
	require.NoError(t, err)
	require.Len(t, chatConv.Messages, 3)
	replyStats := chatConv.Messages[1].Stats
	require.NotNil(t, replyStats)
	require.NotNil(t, replyStats.CostMicros)
	require.Equal(t, replyCost, *replyStats.CostMicros)

	want := ui.DialogueMessages{
		Messages: []ui.DialogueMessage{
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
		Unattributed: []ui.MessageKindUsage{
			{
				Kind: "tts", ProfileID: "tts-1", Model: "voice",
				Calls: 1, CharsIn: 42, AudioOutMs: 800, AvgTtftMs: &ttsAvg,
				Cost:      ui.CostSummary{CostMicros: &ttsCost, PricedCalls: 1},
				Decisions: []ui.DecisionCall{},
			},
		},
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
		Messages     []map[string]any `json:"messages"`
		Unattributed []map[string]any `json:"unattributed"`
	}
	require.NoError(t, json.Unmarshal(payload, &decoded))
	require.Len(t, decoded.Messages, 2)
	require.NotContains(t, decoded.Messages[0], "reply")
	require.Contains(t, decoded.Messages[1], "reply")
	require.Equal(t, "2026-12-24T09:00:00Z", decoded.Messages[0]["createdAt"])
	require.Len(t, decoded.Unattributed, 1)
}

type domainUsageBackend struct {
	fakeUsageBackend
	records []usagedomain.Record
}

func (f *domainUsageBackend) MessageUsageDetails(
	_ context.Context,
	conversationID string,
	knownMessageIDs []string,
) (usageapp.MessageUsageDetails, error) {
	f.lastID = conversationID
	f.lastKnownIDs = append([]string(nil), knownMessageIDs...)
	f.detailsCalls++
	return usageapp.MessageUsageDetails{
		Report: usagedomain.MessageUsagesForConversation(f.records, knownMessageIDs),
		Costs:  usagedomain.MessageCosts(f.records),
	}, nil
}

func uiMustUsageRecord(t *testing.T, rec usagedomain.Record) usagedomain.Record {
	t.Helper()
	if rec.OccurredAt.IsZero() {
		rec.OccurredAt = uiBaseTime
	}
	out, err := usagedomain.NewRecord(rec)
	require.NoError(t, err)
	return out
}

func TestUsageServiceGetDialogueMessagesMovesOrphanToUnattributed(t *testing.T) {
	stats := uiFixtureStats(t)
	conv, assistantID := uiFixtureConversation(t, stats)
	userID := conv.Messages()[0].ID()
	records := []usagedomain.Record{
		uiMustUsageRecord(t, usagedomain.Record{
			ID: "use_known", ConversationID: string(conv.ID()), MessageID: string(userID),
			Kind: usagedomain.KindSTT, ProfileID: "stt-1", Model: "whisper",
			Outcome: usagedomain.OutcomeOK, DurationMs: 200, AudioInMs: 1000,
		}),
		uiMustUsageRecord(t, usagedomain.Record{
			ID: "use_orphan", ConversationID: string(conv.ID()), MessageID: "msg_orphan",
			Kind: usagedomain.KindLLM, ProfileID: "llm-1", Model: "gpt",
			Outcome: usagedomain.OutcomeOK, DurationMs: 500, TTFTMs: int64Ptr(100),
			TokensKnown: true, Tokens: usagedomain.TokenUsage{PromptTokens: 10, CompletionTokens: 5},
			Pricing: &usagedomain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(2)},
		}),
		uiMustUsageRecord(t, usagedomain.Record{
			ID: "use_unattributed", ConversationID: string(conv.ID()),
			Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: usagedomain.OutcomeOK, DurationMs: 300, CharsIn: 50, AudioOutMs: 400,
			Pricing: &usagedomain.Pricing{PerMChar: floatPtr(15)},
		}),
	}
	backend := &domainUsageBackend{records: records}
	reader := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{conv.ID(): conv}}
	svc := ui.NewUsageService(backend, ui.WithConversationReader(reader))

	got, err := svc.GetDialogueMessages(string(conv.ID()))
	require.NoError(t, err)
	require.Equal(t, string(conv.ID()), backend.lastID)
	require.Equal(t, []string{string(userID), string(assistantID)}, backend.lastKnownIDs)

	require.Len(t, got.Messages, 2)
	require.Equal(t, string(userID), got.Messages[0].MessageID)
	require.Equal(t, "user", got.Messages[0].Role)
	require.Len(t, got.Messages[0].Groups, 1)
	require.Equal(t, "stt", got.Messages[0].Groups[0].Kind)
	require.Equal(t, 1, got.Messages[0].Groups[0].Calls)
	require.Equal(t, int64(1000), got.Messages[0].Groups[0].AudioInMs)
	require.Equal(t, string(assistantID), got.Messages[1].MessageID)
	require.NotNil(t, got.Messages[1].Reply)
	require.NotNil(t, got.Messages[1].Groups)
	require.Empty(t, got.Messages[1].Groups)
	for _, message := range got.Messages {
		require.NotEqual(t, "msg_orphan", message.MessageID)
	}

	require.Len(t, got.Unattributed, 2)
	orphan := got.Unattributed[0]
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

	unattributed := got.Unattributed[1]
	require.Equal(t, "tts", unattributed.Kind)
	require.Equal(t, "tts-1", unattributed.ProfileID)
	require.Equal(t, 50, unattributed.CharsIn)
	require.NotNil(t, unattributed.Cost.CostMicros)
	require.Equal(t, int64(750), *unattributed.Cost.CostMicros)
}

func TestUsageServiceGetDialogueMessagesSingleReadSnapshot(t *testing.T) {
	stats := uiFixtureStats(t)
	conv, assistantID := uiFixtureConversation(t, stats)
	records := []usagedomain.Record{
		uiMustUsageRecord(t, usagedomain.Record{
			ID: "use_llm", ConversationID: string(conv.ID()), MessageID: string(assistantID),
			Kind: usagedomain.KindLLM, ProfileID: "openai-main", Model: "gpt-test",
			Outcome: usagedomain.OutcomeOK, DurationMs: 500,
			TokensKnown: true,
			Tokens:      usagedomain.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
			Pricing:     &usagedomain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(2)},
		}),
	}
	backend := &domainUsageBackend{records: records}
	reader := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{conv.ID(): conv}}
	svc := ui.NewUsageService(backend, ui.WithConversationReader(reader))

	got, err := svc.GetDialogueMessages(string(conv.ID()))
	require.NoError(t, err)
	require.Equal(t, 1, backend.detailsCalls)
	require.Len(t, got.Messages, 1)
	require.Equal(t, string(assistantID), got.Messages[0].MessageID)
	require.NotNil(t, got.Messages[0].Reply)
	require.NotNil(t, got.Messages[0].Reply.CostMicros)
	require.Equal(t, int64(20), *got.Messages[0].Reply.CostMicros)
	require.Len(t, got.Messages[0].Groups, 1)
	require.NotNil(t, got.Messages[0].Groups[0].Cost.CostMicros)
	require.Equal(t, int64(20), *got.Messages[0].Groups[0].Cost.CostMicros)
}

func TestUsageServiceGetDialogueMessagesEmptyAndErrors(t *testing.T) {
	t.Run("empty report without stats", func(t *testing.T) {
		conv, _ := uiFixtureConversation(t, nil)
		backend := &fakeUsageBackend{}
		reader := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{conv.ID(): conv}}
		svc := ui.NewUsageService(backend, ui.WithConversationReader(reader))

		got, err := svc.GetDialogueMessages(string(conv.ID()))
		require.NoError(t, err)
		require.NotNil(t, got.Messages)
		require.Empty(t, got.Messages)
		require.NotNil(t, got.Unattributed)
		require.Empty(t, got.Unattributed)
		payload, err := json.Marshal(got)
		require.NoError(t, err)
		require.JSONEq(t, `{"messages":[],"unattributed":[]}`, string(payload))
	})

	t.Run("stats without ledger groups", func(t *testing.T) {
		stats := uiFixtureStats(t)
		conv, assistantID := uiFixtureConversation(t, stats)
		backend := &fakeUsageBackend{}
		reader := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{conv.ID(): conv}}
		svc := ui.NewUsageService(backend, ui.WithConversationReader(reader))

		got, err := svc.GetDialogueMessages(string(conv.ID()))
		require.NoError(t, err)
		require.Len(t, got.Messages, 1)
		require.Equal(t, string(assistantID), got.Messages[0].MessageID)
		require.NotNil(t, got.Messages[0].Reply)
		require.NotNil(t, got.Messages[0].Groups)
		require.Empty(t, got.Messages[0].Groups)
		require.NotNil(t, got.Unattributed)
		require.Empty(t, got.Unattributed)
	})

	t.Run("invalid conversation id", func(t *testing.T) {
		backend := &fakeUsageBackend{}
		svc := ui.NewUsageService(backend, ui.WithConversationReader(&fakeChatBackend{}))
		_, err := svc.GetDialogueMessages("bogus")
		require.Error(t, err)
		require.Contains(t, err.Error(), "ui: get dialogue messages")
		require.Empty(t, backend.lastID)
	})

	t.Run("missing conversation", func(t *testing.T) {
		convID, err := domain.NewConversationID()
		require.NoError(t, err)
		backend := &fakeUsageBackend{}
		reader := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}}
		svc := ui.NewUsageService(backend, ui.WithConversationReader(reader))
		_, err = svc.GetDialogueMessages(string(convID))
		require.ErrorIs(t, err, convports.ErrNotFound)
		require.Contains(t, err.Error(), "ui: get dialogue messages "+string(convID))
		require.Empty(t, backend.lastID)
	})

	t.Run("message usages error", func(t *testing.T) {
		conv, _ := uiFixtureConversation(t, nil)
		boom := errors.New("ledger down")
		backend := &fakeUsageBackend{detailsErr: boom}
		reader := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{conv.ID(): conv}}
		svc := ui.NewUsageService(backend, ui.WithConversationReader(reader))
		_, err := svc.GetDialogueMessages(string(conv.ID()))
		require.ErrorIs(t, err, boom)
		require.Contains(t, err.Error(), "ui: get dialogue messages "+string(conv.ID()))
		require.Equal(t, 1, backend.detailsCalls)
	})

	t.Run("missing conversation reader", func(t *testing.T) {
		convID, err := domain.NewConversationID()
		require.NoError(t, err)
		backend := &fakeUsageBackend{}
		svc := ui.NewUsageService(backend)
		_, err = svc.GetDialogueMessages(string(convID))
		require.Error(t, err)
		require.Contains(t, err.Error(), "conversation reader unavailable")
		require.Empty(t, backend.lastID)
	})
}
