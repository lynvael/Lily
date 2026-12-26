package domain_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
)

func mustStats(t *testing.T, window int, steps ...domain.ReplyStep) *domain.ReplyStats {
	t.Helper()
	stats, err := domain.NewReplyStats("gpt-test", "openai-main", window, steps)
	require.NoError(t, err)
	return stats
}

func TestReplyStatsValidate(t *testing.T) {
	validModel := domain.ReplyStep{
		Kind:         domain.StepModel,
		Duration:     100 * time.Millisecond,
		FirstOutput:  20 * time.Millisecond,
		Usage:        domain.Usage{PromptTokens: 10, CompletionTokens: 5},
		UsageKnown:   true,
		FinishReason: "stop",
	}
	validTool := domain.ReplyStep{
		Kind:     domain.StepTool,
		Tool:     "create_conversation",
		Duration: 5 * time.Millisecond,
	}
	tests := []struct {
		name    string
		window  int
		steps   []domain.ReplyStep
		wantErr bool
	}{
		{name: "model step valid", window: 128000, steps: []domain.ReplyStep{validModel}},
		{name: "model and tool valid", window: 0, steps: []domain.ReplyStep{validModel, validTool}},
		{name: "no steps rejected", window: 0, steps: nil, wantErr: true},
		{name: "negative window rejected", window: -1, steps: []domain.ReplyStep{validModel}, wantErr: true},
		{name: "unknown kind rejected", window: 0, steps: []domain.ReplyStep{{
			Kind: "bogus", Duration: time.Second,
		}}, wantErr: true},
		{name: "model zero duration rejected", window: 0, steps: []domain.ReplyStep{{
			Kind: domain.StepModel,
		}}, wantErr: true},
		{name: "model negative duration rejected", window: 0, steps: []domain.ReplyStep{{
			Kind: domain.StepModel, Duration: -time.Millisecond,
		}}, wantErr: true},
		{name: "tool without name rejected", window: 0, steps: []domain.ReplyStep{{
			Kind: domain.StepTool, Duration: time.Millisecond,
		}}, wantErr: true},
		{name: "tool negative duration rejected", window: 0, steps: []domain.ReplyStep{{
			Kind: domain.StepTool, Tool: "x", Duration: -time.Millisecond,
		}}, wantErr: true},
		{name: "ttft after duration rejected", window: 0, steps: []domain.ReplyStep{{
			Kind: domain.StepModel, Duration: 10 * time.Millisecond, FirstOutput: 20 * time.Millisecond,
		}}, wantErr: true},
		{name: "negative first output rejected", window: 0, steps: []domain.ReplyStep{{
			Kind: domain.StepModel, Duration: 10 * time.Millisecond, FirstOutput: -time.Millisecond,
		}}, wantErr: true},
		{name: "negative token rejected", window: 0, steps: []domain.ReplyStep{{
			Kind: domain.StepModel, Duration: 10 * time.Millisecond,
			Usage: domain.Usage{PromptTokens: -1},
		}}, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := domain.NewReplyStats("m", "p", tc.window, tc.steps)
			if tc.wantErr {
				require.ErrorIs(t, err, domain.ErrInvalidReplyStats)
				return
			}
			require.NoError(t, err)
		})
	}
	require.NoError(t, domain.ValidateReplyStats(nil))
	require.ErrorIs(t, domain.ValidateReplyStats(&domain.ReplyStats{}), domain.ErrInvalidReplyStats)
}

func TestReplyStatsDerivedHelpers(t *testing.T) {
	steps := []domain.ReplyStep{
		{
			Kind:         domain.StepModel,
			Duration:     1500 * time.Millisecond,
			FirstOutput:  300 * time.Millisecond,
			Usage:        domain.Usage{PromptTokens: 100, CompletionTokens: 40, CachedPromptTokens: 10, ReasoningTokens: 5},
			UsageKnown:   true,
			FinishReason: "tool_calls",
		},
		{
			Kind:     domain.StepTool,
			Tool:     "create_conversation",
			Duration: 20 * time.Millisecond,
		},
		{
			Kind:     domain.StepTool,
			Tool:     "lookup",
			Failed:   true,
			Duration: 10 * time.Millisecond,
		},
		{
			Kind:        domain.StepModel,
			Failed:      true,
			Duration:    700 * time.Millisecond,
			FirstOutput: 0,
			UsageKnown:  false,
		},
	}
	stats := mustStats(t, 128000, steps...)

	totals, ok := stats.Totals()
	require.True(t, ok)
	require.Equal(t, domain.Usage{
		PromptTokens: 100, CompletionTokens: 40, TotalTokens: 140,
		CachedPromptTokens: 10, ReasoningTokens: 5,
	}, totals)
	require.Equal(t, 2200*time.Millisecond, stats.ModelTime())
	require.Equal(t, 30*time.Millisecond, stats.ToolTime())
	require.Equal(t, 1200*time.Millisecond, stats.DecodeTime())

	rate, ok := stats.DecodeTokensPerSec()
	require.True(t, ok)
	require.InDelta(t, 40.0/1.2, rate, 1e-9)

	ttft, ok := stats.TTFT()
	require.True(t, ok)
	require.Equal(t, 300*time.Millisecond, ttft)

	require.Equal(t, []domain.ToolCallSummary{
		{Name: "create_conversation", Count: 1, Failed: 0, Total: 20 * time.Millisecond},
		{Name: "lookup", Count: 1, Failed: 1, Total: 10 * time.Millisecond},
	}, stats.ToolCalls())

	_, _, ok = stats.LastStepTokens()
	require.False(t, ok, "last model step has unknown usage")

	noUsage := mustStats(t, 0, domain.ReplyStep{
		Kind: domain.StepModel, Duration: 50 * time.Millisecond, FirstOutput: 10 * time.Millisecond,
	})
	_, ok = noUsage.Totals()
	require.False(t, ok)
	_, _, ok = noUsage.LastStepTokens()
	require.False(t, ok)
	_, ok = noUsage.DecodeTokensPerSec()
	require.False(t, ok)
	require.Empty(t, noUsage.ToolCalls())

	var nilStats *domain.ReplyStats
	_, ok = nilStats.Totals()
	require.False(t, ok)
	require.Zero(t, nilStats.ModelTime())
	require.Zero(t, nilStats.ToolTime())
	require.Zero(t, nilStats.DecodeTime())
	_, ok = nilStats.DecodeTokensPerSec()
	require.False(t, ok)
	_, ok = nilStats.TTFT()
	require.False(t, ok)
	require.Empty(t, nilStats.ToolCalls())
	_, _, ok = nilStats.LastStepTokens()
	require.False(t, ok)
}

func TestReplyStatsLastStepTokens(t *testing.T) {
	stats := mustStats(t, 0,
		domain.ReplyStep{
			Kind: domain.StepModel, Duration: time.Second, FirstOutput: 10 * time.Millisecond,
			Usage: domain.Usage{PromptTokens: 10, CompletionTokens: 5}, UsageKnown: true,
		},
		domain.ReplyStep{Kind: domain.StepTool, Tool: "x", Duration: time.Millisecond},
		domain.ReplyStep{
			Kind: domain.StepModel, Duration: time.Second, FirstOutput: 20 * time.Millisecond,
			Usage: domain.Usage{PromptTokens: 30, CompletionTokens: 7}, UsageKnown: true,
		},
	)
	prompt, completion, ok := stats.LastStepTokens()
	require.True(t, ok)
	require.Equal(t, 30, prompt)
	require.Equal(t, 7, completion)
}

func TestMessageTerminalStats(t *testing.T) {
	tests := []struct {
		name string
		op   func(conv *domain.Conversation, id domain.MessageID, now time.Time, stats *domain.ReplyStats) error
	}{
		{
			name: "complete",
			op: func(conv *domain.Conversation, id domain.MessageID, now time.Time, stats *domain.ReplyStats) error {
				require.NoError(t, conv.StartAssistantStreaming(id, now))
				return conv.CompleteAssistantReply(id, now, stats)
			},
		},
		{
			name: "fail streaming",
			op: func(conv *domain.Conversation, id domain.MessageID, now time.Time, stats *domain.ReplyStats) error {
				require.NoError(t, conv.StartAssistantStreaming(id, now))
				return conv.FailAssistantReply(id, "boom", now, stats)
			},
		},
		{
			name: "fail pending",
			op: func(conv *domain.Conversation, id domain.MessageID, now time.Time, stats *domain.ReplyStats) error {
				return conv.FailAssistantReply(id, "boom", now, stats)
			},
		},
		{
			name: "cancel streaming",
			op: func(conv *domain.Conversation, id domain.MessageID, now time.Time, stats *domain.ReplyStats) error {
				require.NoError(t, conv.StartAssistantStreaming(id, now))
				return conv.CancelAssistantReply(id, now, stats)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			conv := newTestConversation(t)
			id := mustMessageID(t)
			_, err := conv.BeginAssistantReply(id, testNow)
			require.NoError(t, err)
			stats := mustStats(t, 4096, domain.ReplyStep{
				Kind: domain.StepModel, Duration: 100 * time.Millisecond, FirstOutput: 10 * time.Millisecond,
				Usage: domain.Usage{PromptTokens: 3, CompletionTokens: 1}, UsageKnown: true,
			})
			require.NoError(t, tc.op(conv, id, testNow.Add(time.Second), stats))
			msg, ok := conv.Message(id)
			require.True(t, ok)
			got := msg.Stats()
			require.NotNil(t, got)
			require.Equal(t, stats, got)

			// Stats return a copy.
			got.Steps[0].Duration = time.Hour
			got.Model = "mutated"
			again := msg.Stats()
			require.Equal(t, "gpt-test", again.Model)
			require.Equal(t, 100*time.Millisecond, again.Steps[0].Duration)
		})
	}

	t.Run("invalid stats leave state unchanged", func(t *testing.T) {
		conv := newTestConversation(t)
		id := mustMessageID(t)
		_, err := conv.BeginAssistantReply(id, testNow)
		require.NoError(t, err)
		require.NoError(t, conv.StartAssistantStreaming(id, testNow))
		invalid := &domain.ReplyStats{Steps: []domain.ReplyStep{{Kind: domain.StepModel}}}
		err = conv.CompleteAssistantReply(id, testNow.Add(time.Second), invalid)
		require.ErrorIs(t, err, domain.ErrInvalidReplyStats)
		msg, ok := conv.Message(id)
		require.True(t, ok)
		require.Equal(t, domain.MessageStreaming, msg.Status())
		require.Nil(t, msg.Stats())
	})

	t.Run("nil stats legacy allowed", func(t *testing.T) {
		conv := newTestConversation(t)
		id := mustMessageID(t)
		_, err := conv.BeginAssistantReply(id, testNow)
		require.NoError(t, err)
		require.NoError(t, conv.StartAssistantStreaming(id, testNow))
		require.NoError(t, conv.CompleteAssistantReply(id, testNow.Add(time.Second), nil))
		msg, ok := conv.Message(id)
		require.True(t, ok)
		require.Nil(t, msg.Stats())
	})
}

func TestRestoreMessageStatsRules(t *testing.T) {
	valid := mustStats(t, 1024, domain.ReplyStep{
		Kind: domain.StepModel, Duration: 5 * time.Millisecond,
	})
	tests := []struct {
		name    string
		role    domain.Role
		status  domain.MessageStatus
		stats   *domain.ReplyStats
		wantErr bool
	}{
		{name: "legacy nil stats", role: domain.RoleAssistant, status: domain.MessageCompleted, stats: nil},
		{name: "assistant completed stats", role: domain.RoleAssistant, status: domain.MessageCompleted, stats: valid},
		{name: "assistant failed stats", role: domain.RoleAssistant, status: domain.MessageFailed, stats: valid},
		{name: "assistant cancelled stats", role: domain.RoleAssistant, status: domain.MessageCancelled, stats: valid},
		{name: "assistant pending stats rejected", role: domain.RoleAssistant, status: domain.MessagePending, stats: valid, wantErr: true},
		{name: "assistant streaming stats rejected", role: domain.RoleAssistant, status: domain.MessageStreaming, stats: valid, wantErr: true},
		{name: "user stats rejected", role: domain.RoleUser, status: domain.MessageCompleted, stats: valid, wantErr: true},
		{name: "system stats rejected", role: domain.RoleSystem, status: domain.MessageCompleted, stats: valid, wantErr: true},
		{
			name: "invalid stats rejected", role: domain.RoleAssistant, status: domain.MessageCompleted,
			stats: &domain.ReplyStats{}, wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			msg, err := domain.RestoreMessage(
				mustMessageID(t),
				tc.role,
				"text",
				tc.status,
				testNow,
				testNow,
				domain.RestoredArtifacts{},
				tc.stats,
			)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.stats, msg.Stats())
		})
	}
}
