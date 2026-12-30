package domain_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
)

var testNow = time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)

func mustMessageID(t *testing.T) domain.MessageID {
	t.Helper()
	id, err := domain.NewMessageID()
	require.NoError(t, err)
	return id
}

func TestMessageIDRoundTrip(t *testing.T) {
	id := mustMessageID(t)
	parsed, err := domain.ParseMessageID(string(id))
	require.NoError(t, err)
	require.Equal(t, id, parsed)
	require.Error(t, domain.MessageID("bad").Validate())
}

func TestNewUserMessagesBuildsOrderedCompletedMessages(t *testing.T) {
	u1, u2 := mustMessageID(t), mustMessageID(t)
	messages, err := domain.NewUserMessages([]domain.MessageID{u1, u2}, []string{" one ", "two"}, testNow)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	for i, want := range []struct {
		id   domain.MessageID
		text string
	}{{u1, "one"}, {u2, "two"}} {
		msg := messages[i]
		require.Equal(t, want.id, msg.ID())
		require.Equal(t, domain.RoleUser, msg.Role())
		require.Equal(t, domain.MessageCompleted, msg.Status())
		require.Equal(t, want.text, msg.Text())
		require.Equal(t, testNow, msg.CreatedAt())
		require.Equal(t, testNow, msg.UpdatedAt())
		require.Nil(t, msg.Stats())
		require.Nil(t, msg.ToolCalls())
		require.Nil(t, msg.Activity())
	}

	_, err = domain.NewUserMessages(nil, nil, testNow)
	require.ErrorIs(t, err, domain.ErrEmptyMessage)
	_, err = domain.NewUserMessages([]domain.MessageID{u1}, []string{"   "}, testNow)
	require.ErrorIs(t, err, domain.ErrEmptyMessage)
	_, err = domain.NewUserMessages([]domain.MessageID{u1}, []string{"x", "y"}, testNow)
	require.Error(t, err)
	_, err = domain.NewUserMessages([]domain.MessageID{u1, u1}, []string{"x", "y"}, testNow)
	require.Error(t, err)
	_, err = domain.NewUserMessages([]domain.MessageID{domain.MessageID("bad")}, []string{"x"}, testNow)
	require.Error(t, err)
}

func TestNewTurnValidatesBatchAndBuildsOrderedMessages(t *testing.T) {
	replyID := mustMessageID(t)
	u1, u2 := mustMessageID(t), mustMessageID(t)
	turn, err := domain.NewTurn([]domain.MessageID{u1, u2}, replyID, []string{" one ", "two"}, testNow)
	require.NoError(t, err)
	require.Len(t, turn.UserMessages, 2)
	require.Equal(t, "one", turn.UserMessages[0].Text())
	require.Equal(t, "two", turn.UserMessages[1].Text())
	require.Equal(t, []domain.MessageID{u1, u2}, turn.UserMessageIDs())
	require.Equal(t, replyID, turn.Reply.ID())
	require.Equal(t, domain.MessagePending, turn.Reply.Status())

	_, err = domain.NewTurn([]domain.MessageID{}, replyID, nil, testNow)
	require.ErrorIs(t, err, domain.ErrEmptyMessage)
	_, err = domain.NewTurn([]domain.MessageID{u1}, replyID, []string{"   "}, testNow)
	require.ErrorIs(t, err, domain.ErrEmptyMessage)
	_, err = domain.NewTurn([]domain.MessageID{u1}, replyID, []string{"x", "y"}, testNow)
	require.Error(t, err)
	_, err = domain.NewTurn([]domain.MessageID{u1, u1}, replyID, []string{"x", "y"}, testNow)
	require.Error(t, err)
	_, err = domain.NewTurn([]domain.MessageID{replyID}, replyID, []string{"x"}, testNow)
	require.Error(t, err)
}

func TestReplyLifecycleActivityAndStats(t *testing.T) {
	id := mustMessageID(t)
	reply, err := domain.NewPendingReply(id, testNow)
	require.NoError(t, err)
	require.NoError(t, reply.StartStreaming(testNow))
	require.NoError(t, reply.StartRound(testNow.Add(time.Second)))
	accepted, err := reply.AppendReasoning("think", testNow.Add(2*time.Second))
	require.NoError(t, err)
	require.Equal(t, "think", accepted)
	require.NoError(t, reply.AppendDelta("checking ", testNow.Add(3*time.Second)))
	require.NoError(t, reply.EndRound(domain.ActivityBoundaryToolCalls, testNow.Add(4*time.Second)))
	idx, err := reply.StartToolCall(domain.ToolCallRecord{ID: "call_1", Name: "custom", Arguments: `{"x":1}`}, testNow.Add(5*time.Second))
	require.NoError(t, err)
	require.NoError(t, reply.FinishToolCall(idx, "ok", domain.ToolCallCompleted, false, 5*time.Millisecond, false, testNow.Add(6*time.Second)))
	require.NoError(t, reply.StartRound(testNow.Add(7*time.Second)))
	require.NoError(t, reply.AppendDelta("answer", testNow.Add(8*time.Second)))
	stats, err := domain.NewReplyStats("model", "profile", 4096, []domain.ReplyStep{{
		Kind: domain.StepModel, Duration: time.Second, FirstOutput: 100 * time.Millisecond,
		Usage: domain.Usage{PromptTokens: 1, CompletionTokens: 2}, UsageKnown: true,
	}})
	require.NoError(t, err)
	require.NoError(t, reply.Complete(testNow.Add(9*time.Second), stats))

	require.Equal(t, domain.MessageCompleted, reply.Status())
	require.Equal(t, "checking answer", reply.Text())
	require.Equal(t, "answer", reply.FinalText())
	require.Equal(t, "checking ", reply.CommentaryText())
	require.Equal(t, "think", reply.Reasoning())
	require.Len(t, reply.ToolCalls(), 1)
	msg := reply.Message()
	require.Equal(t, domain.RoleAssistant, msg.Role())
	require.NotNil(t, msg.Stats())
	require.Error(t, reply.StartStreaming(testNow))
}

func TestReplyClipsReasoningAndToolPayloads(t *testing.T) {
	id := mustMessageID(t)
	reply, err := domain.NewPendingReply(id, testNow)
	require.NoError(t, err)
	require.NoError(t, reply.StartStreaming(testNow))
	first, err := reply.AppendReasoning(strings.Repeat("я", domain.MaxReasoningBytes/2+10), testNow)
	// multi-byte runes clip at a rune boundary
	require.NoError(t, err)
	require.NotEmpty(t, first)
	require.LessOrEqual(t, len(reply.Reasoning()), domain.MaxReasoningBytes)
	second, err := reply.AppendReasoning("tail", testNow)
	require.NoError(t, err)
	require.Empty(t, second)

	idx, err := reply.StartToolCall(domain.ToolCallRecord{
		Name:      "t",
		Arguments: strings.Repeat("a", domain.MaxToolArgumentBytes+10),
	}, testNow)
	require.NoError(t, err)
	require.True(t, reply.ToolCalls()[idx].Truncated)
	require.Len(t, reply.ToolCalls()[idx].Arguments, domain.MaxToolArgumentBytes)
	require.NoError(t, reply.FinishToolCall(idx, strings.Repeat("b", domain.MaxToolResultBytes+10), domain.ToolCallCompleted, false, 0, true, testNow))
	require.True(t, reply.ToolCalls()[idx].Truncated)
	require.Len(t, reply.ToolCalls()[idx].Result, domain.MaxToolResultBytes)
}

func TestRestoreMessageRejectsCorruptArtifacts(t *testing.T) {
	id := mustMessageID(t)
	_, err := domain.RestoreMessage(id, domain.RoleUser, "x", domain.MessageCompleted, testNow, testNow, domain.RestoredArtifacts{Reasoning: "r"}, nil)
	require.ErrorIs(t, err, domain.ErrInvalidMessageArtifacts)
	_, err = domain.RestoreMessage(id, domain.RoleAssistant, "x", domain.MessageCompleted, testNow, testNow, domain.RestoredArtifacts{
		ToolCalls: []domain.ToolCallRecord{{ID: "a", Name: "t", Status: domain.ToolCallRunning}},
	}, nil)
	require.ErrorIs(t, err, domain.ErrInvalidToolCall)
	stats, err := domain.NewReplyStats("m", "p", 1, []domain.ReplyStep{{Kind: domain.StepTool, Tool: "t", Duration: 0}})
	require.NoError(t, err)
	_, err = domain.RestoreMessage(id, domain.RoleUser, "x", domain.MessageCompleted, testNow, testNow, domain.RestoredArtifacts{}, stats)
	require.ErrorIs(t, err, domain.ErrInvalidReplyStats)
}

func TestReplyStatsHelpers(t *testing.T) {
	stats, err := domain.NewReplyStats("gpt-test", "openai-main", 4096, []domain.ReplyStep{
		{Kind: domain.StepModel, Duration: 1500 * time.Millisecond, FirstOutput: 300 * time.Millisecond,
			Usage: domain.Usage{PromptTokens: 100, CompletionTokens: 40}, UsageKnown: true},
		{Kind: domain.StepTool, Tool: "custom", Duration: 20 * time.Millisecond},
	})
	require.NoError(t, err)
	totals, ok := stats.Totals()
	require.True(t, ok)
	require.Equal(t, 140, totals.PromptTokens+totals.CompletionTokens)
	timeout, ok := stats.TTFT()
	require.True(t, ok)
	require.Equal(t, 300*time.Millisecond, timeout)
	require.Equal(t, 20*time.Millisecond, stats.ToolTime())
	require.ErrorIs(t, (&domain.ReplyStats{}).Validate(), domain.ErrInvalidReplyStats)
}
