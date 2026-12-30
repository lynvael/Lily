package app

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

func budgetLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, nil)), &buf
}

func repoWithGroups(groups ...ports.ContextGroup) *contextRepo {
	return &contextRepo{pages: map[int64]ports.ContextPage{
		0: {Groups: groups},
	}}
}

func userGroup(seq int64, texts ...string) ports.ContextGroup {
	msgs := make([]ports.ContextMessage, 0, len(texts))
	for _, text := range texts {
		msgs = append(msgs, ports.ContextMessage{Role: domain.RoleUser, Text: text})
	}
	return ports.ContextGroup{Seq: seq, Messages: msgs}
}

func assistantGroup(seq int64, text, reasoning string) ports.ContextGroup {
	return ports.ContextGroup{Seq: seq, Messages: []ports.ContextMessage{{
		Role: domain.RoleAssistant, Text: text, Reasoning: reasoning,
	}}}
}

func pairGroup(seq int64, user, assistant, reasoning string) ports.ContextGroup {
	return ports.ContextGroup{Seq: seq, Messages: []ports.ContextMessage{
		{Role: domain.RoleUser, Text: user},
		{Role: domain.RoleAssistant, Text: assistant, Reasoning: reasoning},
	}}
}

func TestEstimateTokens(t *testing.T) {
	tests := []struct {
		name string
		text string
		want int
	}{
		{name: "empty", text: "", want: 0},
		{name: "one rune", text: "a", want: 1},
		{name: "two runes", text: "ab", want: 1},
		{name: "three runes", text: "abc", want: 2},
		{name: "cyrillic six runes", text: "привет", want: 3},
		{name: "cyrillic with space", text: "Привет мир", want: 5},
		{name: "single emoji", text: "😀", want: 1},
		{name: "two emoji", text: "😀😀", want: 1},
		{name: "three emoji", text: "😀😀😀", want: 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, estimateTokens(tc.text))
		})
	}
}

func TestMessageTokensCountReasoningAndToolCalls(t *testing.T) {
	tests := []struct {
		name string
		msg  ports.ChatMessage
		want int
	}{
		{
			name: "text only",
			msg:  ports.ChatMessage{Role: domain.RoleAssistant, Content: "abcd"},
			want: 2 + messageOverheadTokens,
		},
		{
			name: "reasoning only",
			msg:  ports.ChatMessage{Role: domain.RoleAssistant, ReasoningContent: "abcd"},
			want: 2 + messageOverheadTokens,
		},
		{
			name: "text and reasoning add up",
			msg:  ports.ChatMessage{Role: domain.RoleAssistant, Content: "abcd", ReasoningContent: "efgh"},
			want: 4 + messageOverheadTokens,
		},
		{
			name: "empty message",
			msg:  ports.ChatMessage{Role: domain.RoleAssistant},
			want: messageOverheadTokens,
		},
		{
			name: "tool calls add name and arguments",
			msg: ports.ChatMessage{
				Role:      domain.RoleAssistant,
				ToolCalls: []ports.ToolCall{{ID: "call_1", Name: "abcd", Arguments: "efgh"}},
			},
			want: 4 + messageOverheadTokens,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, messageTokens(tc.msg))
		})
	}
}

func TestOutputReserve(t *testing.T) {
	tests := []struct {
		name      string
		window    int
		maxTokens int
		want      int
	}{
		{name: "quarter of window", window: 4096, maxTokens: 2048, want: 1024},
		{name: "max tokens below quarter", window: 16384, maxTokens: 2048, want: 2048},
		{name: "max tokens above quarter", window: 16384, maxTokens: 8192, want: 4096},
		{name: "max tokens equals quarter", window: 4096, maxTokens: 1024, want: 1024},
		{name: "minimum schema window", window: 1024, maxTokens: 2048, want: 256},
		{name: "tiny window clamps to one token", window: 5, maxTokens: 10, want: 1},
		{name: "window smaller than four", window: 3, maxTokens: 10, want: 1},
		{name: "small max tokens preserved", window: 1024, maxTokens: 100, want: 100},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, outputReserve(tc.window, tc.maxTokens))
		})
	}
}

func TestPlanRequestBudgetWithoutWindowLeavesRequestUnchanged(t *testing.T) {
	tests := []struct {
		name  string
		model ports.ChatModel
	}{
		{name: "model without reporter", model: noWindowModel{}},
		{name: "model reports zero window", model: &windowModel{window: 0}},
		{name: "model reports negative window", model: &windowModel{window: -1}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			params := domain.DefaultGenerationParams()
			params.MaxTokens = 4096
			params.Temperature = 0.3
			history := []ports.ContextMessage{
				{Role: domain.RoleUser, Text: strings.Repeat("u", 5000)},
				{Role: domain.RoleAssistant, Text: "ok"},
				{Role: domain.RoleUser, Text: "hi"},
			}
			groups := []ports.ContextGroup{
				{Seq: 3, Messages: history[2:]},
				{Seq: 1, Messages: history[:2]},
			}
			repo := &contextRepo{pages: map[int64]ports.ContextPage{0: {Groups: groups}}}
			tools := []ports.ToolDefinition{{
				Name:        "tool",
				Description: strings.Repeat("d", 5000),
				Parameters:  []byte(`{"type":"object"}`),
			}}
			logger, buf := budgetLogger()
			budget, err := planRequestBudgetWithRepo(
				context.Background(), repo, tc.model, params,
				strings.Repeat("s", 5000), true, tools, logger,
			)
			require.NoError(t, err)
			require.Equal(t, []ports.ChatMessage{
				{Role: domain.RoleUser, Content: strings.Repeat("u", 5000)},
				{Role: domain.RoleAssistant, Content: "ok"},
				{Role: domain.RoleUser, Content: "hi"},
			}, budget.messages)
			require.Equal(t, params, budget.params)
			require.Equal(t, tools, budget.tools)
			require.Zero(t, budget.window)
			require.NoError(t, budget.checkTransient([]ports.ChatMessage{{Role: domain.RoleAssistant, Content: "tail"}}))
			require.Empty(t, buf.String())
		})
	}
}

func TestLoadBudgetedContextWholeGroups(t *testing.T) {
	const window = 4096
	tenRunes := strings.Repeat("a", 10)
	tests := []struct {
		name        string
		groups      []ports.ContextGroup
		avail       int
		want        []ports.ChatMessage
		wantErr     bool
		wantContain string
	}{
		{
			name: "all units fit leaves history unchanged",
			groups: []ports.ContextGroup{
				userGroup(5, "eeeeeeeeee"),
				{Seq: 3, Messages: []ports.ContextMessage{
					{Role: domain.RoleUser, Text: "cccccccccc"},
					{Role: domain.RoleAssistant, Text: "dddddddddd"},
				}},
				{Seq: 1, Messages: []ports.ContextMessage{
					{Role: domain.RoleUser, Text: "aaaaaaaaaa"},
					{Role: domain.RoleAssistant, Text: "bbbbbbbbbb"},
				}},
			},
			avail: 100,
			want: []ports.ChatMessage{
				{Role: domain.RoleUser, Content: "aaaaaaaaaa"},
				{Role: domain.RoleAssistant, Content: "bbbbbbbbbb"},
				{Role: domain.RoleUser, Content: "cccccccccc"},
				{Role: domain.RoleAssistant, Content: "dddddddddd"},
				{Role: domain.RoleUser, Content: "eeeeeeeeee"},
			},
		},
		{
			name: "keeps newest whole units",
			groups: []ports.ContextGroup{
				userGroup(5, "eeeeeeeeee"),
				{Seq: 3, Messages: []ports.ContextMessage{
					{Role: domain.RoleUser, Text: "cccccccccc"},
					{Role: domain.RoleAssistant, Text: "dddddddddd"},
				}},
				{Seq: 1, Messages: []ports.ContextMessage{
					{Role: domain.RoleUser, Text: "aaaaaaaaaa"},
					{Role: domain.RoleAssistant, Text: "bbbbbbbbbb"},
				}},
			},
			avail: 27,
			want: []ports.ChatMessage{
				{Role: domain.RoleUser, Content: "cccccccccc"},
				{Role: domain.RoleAssistant, Content: "dddddddddd"},
				{Role: domain.RoleUser, Content: "eeeeeeeeee"},
			},
		},
		{
			name: "stops at first non-fitting older unit",
			groups: []ports.ContextGroup{
				userGroup(5, "c"),
				{Seq: 3, Messages: []ports.ContextMessage{
					{Role: domain.RoleUser, Text: strings.Repeat("x", 80)},
					{Role: domain.RoleAssistant, Text: strings.Repeat("y", 80)},
				}},
				{Seq: 1, Messages: []ports.ContextMessage{
					{Role: domain.RoleUser, Text: "a"},
					{Role: domain.RoleAssistant, Text: "b"},
				}},
			},
			avail: 60,
			want:  []ports.ChatMessage{{Role: domain.RoleUser, Content: "c"}},
		},
		{
			name: "consecutive user messages form one newest unit",
			groups: []ports.ContextGroup{
				userGroup(5, "p", "q", "r"),
				pairGroup(1, "oldq", "olda", ""),
			},
			avail: 20,
			want: []ports.ChatMessage{
				{Role: domain.RoleUser, Content: "p"},
				{Role: domain.RoleUser, Content: "q"},
				{Role: domain.RoleUser, Content: "r"},
			},
		},
		{
			name: "batch newest unit is never split",
			groups: []ports.ContextGroup{
				userGroup(5, "p", "q", "r"),
				pairGroup(1, "oldq", "olda", ""),
			},
			avail:   14,
			wantErr: true,
		},
		{
			name: "newest message does not fit",
			groups: []ports.ContextGroup{
				userGroup(1, "hello"),
			},
			avail:       6,
			wantErr:     true,
			wantContain: "context window 4096 tokens",
		},
		{
			name: "leading assistant message is its own unit",
			groups: []ports.ContextGroup{
				{Seq: 2, Messages: []ports.ContextMessage{
					{Role: domain.RoleUser, Text: "u1"},
					{Role: domain.RoleAssistant, Text: "a1"},
				}},
				assistantGroup(1, "a0", ""),
			},
			avail: 12,
			want: []ports.ChatMessage{
				{Role: domain.RoleUser, Content: "u1"},
				{Role: domain.RoleAssistant, Content: "a1"},
			},
		},
		{
			name:    "empty history",
			groups:  nil,
			avail:   10,
			want:    []ports.ChatMessage{},
			wantErr: false,
		},
		{
			name: "utf8 content counted by runes fits",
			groups: []ports.ContextGroup{
				userGroup(3, "你好"),
				{Seq: 1, Messages: []ports.ContextMessage{
					{Role: domain.RoleUser, Text: "привет"},
					{Role: domain.RoleAssistant, Text: "мир"},
				}},
			},
			avail: 18,
			want: []ports.ChatMessage{
				{Role: domain.RoleUser, Content: "привет"},
				{Role: domain.RoleAssistant, Content: "мир"},
				{Role: domain.RoleUser, Content: "你好"},
			},
		},
		{
			name: "utf8 older unit dropped",
			groups: []ports.ContextGroup{
				userGroup(3, "你好"),
				{Seq: 1, Messages: []ports.ContextMessage{
					{Role: domain.RoleUser, Text: "привет"},
					{Role: domain.RoleAssistant, Text: "мир"},
				}},
			},
			avail: 17,
			want:  []ports.ChatMessage{{Role: domain.RoleUser, Content: "你好"}},
		},
		{
			name:   "single message uses fixed example",
			groups: []ports.ContextGroup{userGroup(1, tenRunes)},
			avail:  9,
			want:   []ports.ChatMessage{{Role: domain.RoleUser, Content: tenRunes}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &contextRepo{pages: map[int64]ports.ContextPage{
				0: {Groups: tc.groups},
			}}
			got, _, err := loadBudgetedContext(context.Background(), repo, false, tc.avail, window)
			if tc.wantErr {
				require.ErrorIs(t, err, domain.ErrContextBudgetExhausted)
				if tc.wantContain != "" {
					require.ErrorContains(t, err, tc.wantContain)
				}
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestPlanRequestBudgetClampsMaxTokens(t *testing.T) {
	tests := []struct {
		name          string
		window        int
		maxTokens     int
		wantMaxTokens int
	}{
		{name: "window quarter smaller than max tokens", window: 4096, maxTokens: 2048, wantMaxTokens: 1024},
		{name: "max tokens smaller than window quarter", window: 16384, maxTokens: 2048, wantMaxTokens: 2048},
		{name: "minimum schema window", window: 1024, maxTokens: 2048, wantMaxTokens: 256},
		{name: "max tokens equal to window quarter", window: 4096, maxTokens: 1024, wantMaxTokens: 1024},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			params := domain.DefaultGenerationParams()
			params.MaxTokens = tc.maxTokens
			params.Temperature = 0.3
			params.TopP = 0.8
			repo := repoWithGroups(userGroup(1, "hi"))
			budget, err := planRequestBudgetWithRepo(
				context.Background(), repo, &windowModel{window: tc.window}, params,
				"", false, nil, nil,
			)
			require.NoError(t, err)
			require.Equal(t, tc.wantMaxTokens, budget.params.MaxTokens)
			require.Equal(t, params.Temperature, budget.params.Temperature)
			require.Equal(t, params.TopP, budget.params.TopP)
			require.Equal(t, tc.window, budget.window)
			require.Equal(t, []ports.ChatMessage{{Role: domain.RoleUser, Content: "hi"}}, budget.messages)
		})
	}
}

func TestPlanRequestBudgetToolsFitting(t *testing.T) {
	params := domain.DefaultGenerationParams()
	tools := []ports.ToolDefinition{{
		Name:        "t",
		Description: "tool",
		Parameters:  []byte(`{}`),
	}}
	logger, buf := budgetLogger()
	repo := repoWithGroups(userGroup(1, "hi"))
	budget, err := planRequestBudgetWithRepo(
		context.Background(), repo, &windowModel{window: 4096}, params,
		"", true, tools, logger,
	)
	require.NoError(t, err)
	require.Equal(t, tools, budget.tools)
	require.Equal(t, 4096-128-1024-4, budget.messageBudget)
	require.Empty(t, buf.String())
}

func TestPlanRequestBudgetDropsToolsWhenTheyDoNotFit(t *testing.T) {
	params := domain.DefaultGenerationParams()
	tools := []ports.ToolDefinition{{
		Name:        "t",
		Description: strings.Repeat("d", 1500),
		Parameters:  []byte(`{}`),
	}}
	logger, buf := budgetLogger()
	repo := repoWithGroups(userGroup(1, "hi"))
	budget, err := planRequestBudgetWithRepo(
		context.Background(), repo, &windowModel{window: 1024}, params,
		"", true, tools, logger,
	)
	require.NoError(t, err)
	require.Empty(t, budget.tools)
	require.Equal(t, []ports.ChatMessage{{Role: domain.RoleUser, Content: "hi"}}, budget.messages)
	require.Equal(t, 1024-128-256, budget.messageBudget)
	logs := buf.String()
	require.Contains(t, logs, "level=WARN")
	require.Contains(t, logs, "dropping tools")
	require.Contains(t, logs, "window=1024")
}

func TestPlanRequestBudgetErrorsWhenSystemPromptDoesNotFit(t *testing.T) {
	tests := []struct {
		name         string
		systemPrompt string
		tools        []ports.ToolDefinition
		wantWarn     bool
	}{
		{
			name:         "system prompt too large without tools",
			systemPrompt: strings.Repeat("s", 1400),
		},
		{
			name:         "system prompt plus tools do not fit",
			systemPrompt: strings.Repeat("s", 1400),
			tools: []ports.ToolDefinition{{
				Name:        "t",
				Description: strings.Repeat("d", 1500),
				Parameters:  []byte(`{}`),
			}},
			wantWarn: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logger, buf := budgetLogger()
			repo := repoWithGroups(userGroup(1, "hi"))
			_, err := planRequestBudgetWithRepo(
				context.Background(), repo, &windowModel{window: 1024},
				domain.DefaultGenerationParams(), tc.systemPrompt, true, tc.tools, logger,
			)
			require.ErrorIs(t, err, domain.ErrContextBudgetExhausted)
			require.ErrorContains(t, err, "context window 1024 tokens")
			require.ErrorContains(t, err, "system prompt")
			if tc.wantWarn {
				require.Contains(t, buf.String(), "dropping tools")
			} else {
				require.Empty(t, buf.String())
			}
		})
	}
}

func TestPlanRequestBudgetSystemPromptEstimated(t *testing.T) {
	tests := []struct {
		name         string
		systemPrompt string
		wantErr      bool
	}{
		{name: "short system prompt leaves room", systemPrompt: "You are Lily."},
		{
			name:         "long system prompt leaves no room for the message",
			systemPrompt: strings.Repeat("s", 1200),
			wantErr:      true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := repoWithGroups(userGroup(1, strings.Repeat("u", 160)))
			_, err := planRequestBudgetWithRepo(
				context.Background(), repo, &windowModel{window: 1024},
				domain.DefaultGenerationParams(), tc.systemPrompt, true, nil, nil,
			)
			if tc.wantErr {
				require.ErrorIs(t, err, domain.ErrContextBudgetExhausted)
				require.ErrorContains(t, err, "new message")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestPlanRequestBudgetNewestUnitTooLarge(t *testing.T) {
	repo := repoWithGroups(userGroup(1, strings.Repeat("x", 1400)))
	_, err := planRequestBudgetWithRepo(
		context.Background(), repo, &windowModel{window: 1024},
		domain.DefaultGenerationParams(), "", true, nil, nil,
	)
	require.ErrorIs(t, err, domain.ErrContextBudgetExhausted)
	require.ErrorContains(t, err, "context window 1024 tokens")
	require.ErrorContains(t, err, "new message")
}

func TestPlanRequestBudgetCountsToolsAgainstHistory(t *testing.T) {
	oldUnit := ports.ContextGroup{Seq: 1, Messages: []ports.ContextMessage{
		{Role: domain.RoleUser, Text: strings.Repeat("u", 1250)},
		{Role: domain.RoleAssistant, Text: "a"},
	}}
	newest := userGroup(2, "hi")
	repo := repoWithGroups(newest, oldUnit)
	tools := []ports.ToolDefinition{{
		Name:        "t",
		Description: "tool",
		Parameters:  []byte(`{}`),
	}}
	withTools, err := planRequestBudgetWithRepo(
		context.Background(), repo, &windowModel{window: 1024},
		domain.DefaultGenerationParams(), "", true, tools, nil,
	)
	require.NoError(t, err)
	require.Equal(t, 636, withTools.messageBudget)
	require.Equal(t, []ports.ChatMessage{{Role: domain.RoleUser, Content: "hi"}}, withTools.messages)

	withoutTools, err := planRequestBudgetWithRepo(
		context.Background(), repo, &windowModel{window: 1024},
		domain.DefaultGenerationParams(), "", true, nil, nil,
	)
	require.NoError(t, err)
	require.Equal(t, 640, withoutTools.messageBudget)
	require.Equal(t, []ports.ChatMessage{
		{Role: domain.RoleUser, Content: strings.Repeat("u", 1250)},
		{Role: domain.RoleAssistant, Content: "a"},
		{Role: domain.RoleUser, Content: "hi"},
	}, withoutTools.messages)
}

func TestRequestBudgetCheckTransient(t *testing.T) {
	params := domain.DefaultGenerationParams()
	repo := repoWithGroups(userGroup(1, "hi"))
	unfitted, err := planRequestBudgetWithRepo(
		context.Background(), repo, noWindowModel{}, params, "", false, nil, nil,
	)
	require.NoError(t, err)
	require.NoError(t, unfitted.checkTransient([]ports.ChatMessage{
		{Role: domain.RoleUser, Content: strings.Repeat("x", 10000)},
	}))

	budget, err := planRequestBudgetWithRepo(
		context.Background(), repo, &windowModel{window: 1024}, params, "", false, nil, nil,
	)
	require.NoError(t, err)
	require.Equal(t, 5, budget.historyCost)
	require.Equal(t, 640, budget.messageBudget)

	require.NoError(t, budget.checkTransient([]ports.ChatMessage{
		{Role: domain.RoleAssistant, Content: strings.Repeat("x", 1200)},
	}))
	err = budget.checkTransient([]ports.ChatMessage{
		{Role: domain.RoleAssistant, Content: strings.Repeat("x", 1300)},
	})
	require.ErrorIs(t, err, domain.ErrContextBudgetExhausted)
	require.ErrorContains(t, err, "context window 1024 tokens")

	callTail := []ports.ChatMessage{{
		Role: domain.RoleAssistant,
		ToolCalls: []ports.ToolCall{{
			ID:        "call_1",
			Name:      strings.Repeat("t", 1300),
			Arguments: "{}",
		}},
	}}
	err = budget.checkTransient(callTail)
	require.ErrorIs(t, err, domain.ErrContextBudgetExhausted)
}

var _ = json.Valid
