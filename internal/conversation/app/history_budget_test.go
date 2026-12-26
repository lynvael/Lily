package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

type budgetTestModel struct {
	window int
}

func (budgetTestModel) Stream(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
	return nil, errors.New("unused")
}

func (budgetTestModel) Close() error { return nil }

func (m budgetTestModel) ContextWindowTokens() int { return m.window }

type plainBudgetModel struct{}

func (plainBudgetModel) Stream(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
	return nil, errors.New("unused")
}

func (plainBudgetModel) Close() error { return nil }

func budgetUser(content string) ports.ChatMessage {
	return ports.ChatMessage{Role: domain.RoleUser, Content: content}
}

func budgetAssistant(content string) ports.ChatMessage {
	return ports.ChatMessage{Role: domain.RoleAssistant, Content: content}
}

func budgetLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, nil)), &buf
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

func TestMessageTokensCountReasoning(t *testing.T) {
	tests := []struct {
		name string
		msg  ports.ChatMessage
		want int
	}{
		{
			name: "text only",
			msg:  budgetAssistant("abcd"),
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
			msg:  budgetAssistant(""),
			want: messageOverheadTokens,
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
		{name: "model without reporter", model: plainBudgetModel{}},
		{name: "model reports zero window", model: budgetTestModel{window: 0}},
		{name: "model reports negative window", model: budgetTestModel{window: -1}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			params := domain.DefaultGenerationParams()
			params.MaxTokens = 4096
			params.Temperature = 0.3
			history := []ports.ChatMessage{
				budgetUser(strings.Repeat("u", 5000)),
				budgetAssistant("ok"),
				budgetUser("hi"),
			}
			tools := []ports.ToolDefinition{{
				Name:        "tool",
				Description: strings.Repeat("d", 5000),
				Parameters:  []byte(`{"type":"object"}`),
			}}
			logger, buf := budgetLogger()

			budget, err := planRequestBudget(
				tc.model,
				params,
				strings.Repeat("s", 5000),
				history,
				tools,
				logger,
			)
			require.NoError(t, err)
			require.Equal(t, history, budget.messages)
			require.Equal(t, params, budget.params)
			require.Equal(t, tools, budget.tools)
			require.Zero(t, budget.window)
			require.NoError(t, budget.checkTransient([]ports.ChatMessage{budgetAssistant("tail")}))
			require.Empty(t, buf.String())
		})
	}
}

func TestTrimHistoryToBudget(t *testing.T) {
	const window = 4096
	tenRunes := strings.Repeat("a", 10)
	tests := []struct {
		name        string
		history     []ports.ChatMessage
		avail       int
		want        []ports.ChatMessage
		wantErr     bool
		wantContain string
	}{
		{
			name: "all units fit leaves history unchanged",
			history: []ports.ChatMessage{
				budgetUser("aaaaaaaaaa"),
				budgetAssistant("bbbbbbbbbb"),
				budgetUser("cccccccccc"),
				budgetAssistant("dddddddddd"),
				budgetUser("eeeeeeeeee"),
			},
			avail: 100,
			want: []ports.ChatMessage{
				budgetUser("aaaaaaaaaa"),
				budgetAssistant("bbbbbbbbbb"),
				budgetUser("cccccccccc"),
				budgetAssistant("dddddddddd"),
				budgetUser("eeeeeeeeee"),
			},
		},
		{
			name: "keeps newest whole units",
			history: []ports.ChatMessage{
				budgetUser("aaaaaaaaaa"),
				budgetAssistant("bbbbbbbbbb"),
				budgetUser("cccccccccc"),
				budgetAssistant("dddddddddd"),
				budgetUser("eeeeeeeeee"),
			},
			avail: 27,
			want: []ports.ChatMessage{
				budgetUser("cccccccccc"),
				budgetAssistant("dddddddddd"),
				budgetUser("eeeeeeeeee"),
			},
		},
		{
			name: "stops at first non-fitting older unit",
			history: []ports.ChatMessage{
				budgetUser("a"),
				budgetAssistant("b"),
				budgetUser(strings.Repeat("x", 80)),
				budgetAssistant(strings.Repeat("y", 80)),
				budgetUser("c"),
			},
			avail: 60,
			want:  []ports.ChatMessage{budgetUser("c")},
		},
		{
			name: "consecutive user messages form one newest unit",
			history: []ports.ChatMessage{
				budgetUser("oldq"),
				budgetAssistant("olda"),
				budgetUser("p"),
				budgetUser("q"),
				budgetUser("r"),
			},
			avail: 20,
			want: []ports.ChatMessage{
				budgetUser("p"),
				budgetUser("q"),
				budgetUser("r"),
			},
		},
		{
			name: "batch newest unit is never split",
			history: []ports.ChatMessage{
				budgetUser("oldq"),
				budgetAssistant("olda"),
				budgetUser("p"),
				budgetUser("q"),
				budgetUser("r"),
			},
			avail:   14,
			wantErr: true,
		},
		{
			name: "newest message does not fit",
			history: []ports.ChatMessage{
				budgetUser("hello"),
			},
			avail:       6,
			wantErr:     true,
			wantContain: "context window 4096 tokens",
		},
		{
			name: "leading assistant message is its own unit",
			history: []ports.ChatMessage{
				budgetAssistant("a0"),
				budgetUser("u1"),
				budgetAssistant("a1"),
			},
			avail: 12,
			want: []ports.ChatMessage{
				budgetUser("u1"),
				budgetAssistant("a1"),
			},
		},
		{
			name:    "empty history",
			history: nil,
			avail:   10,
			want:    nil,
		},
		{
			name: "utf8 content counted by runes fits",
			history: []ports.ChatMessage{
				budgetUser("привет"),
				budgetAssistant("мир"),
				budgetUser("你好"),
			},
			avail: 18,
			want: []ports.ChatMessage{
				budgetUser("привет"),
				budgetAssistant("мир"),
				budgetUser("你好"),
			},
		},
		{
			name: "utf8 older unit dropped",
			history: []ports.ChatMessage{
				budgetUser("привет"),
				budgetAssistant("мир"),
				budgetUser("你好"),
			},
			avail: 17,
			want:  []ports.ChatMessage{budgetUser("你好")},
		},
		{
			name: "single message uses fixed example",
			history: []ports.ChatMessage{
				budgetUser(tenRunes),
			},
			avail: 9,
			want:  []ports.ChatMessage{budgetUser(tenRunes)},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := trimHistoryToBudget(tc.history, tc.avail, window)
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
		{
			name:          "window quarter smaller than max tokens",
			window:        4096,
			maxTokens:     2048,
			wantMaxTokens: 1024,
		},
		{
			name:          "max tokens smaller than window quarter",
			window:        16384,
			maxTokens:     2048,
			wantMaxTokens: 2048,
		},
		{
			name:          "minimum schema window",
			window:        1024,
			maxTokens:     2048,
			wantMaxTokens: 256,
		},
		{
			name:          "max tokens equal to window quarter",
			window:        4096,
			maxTokens:     1024,
			wantMaxTokens: 1024,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			params := domain.DefaultGenerationParams()
			params.MaxTokens = tc.maxTokens
			params.Temperature = 0.3
			params.TopP = 0.8

			budget, err := planRequestBudget(
				budgetTestModel{window: tc.window},
				params,
				"",
				[]ports.ChatMessage{budgetUser("hi")},
				nil,
				nil,
			)
			require.NoError(t, err)
			require.Equal(t, tc.wantMaxTokens, budget.params.MaxTokens)
			require.Equal(t, params.Temperature, budget.params.Temperature)
			require.Equal(t, params.TopP, budget.params.TopP)
			require.Equal(t, tc.window, budget.window)
			require.Equal(t, []ports.ChatMessage{budgetUser("hi")}, budget.messages)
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

	budget, err := planRequestBudget(
		budgetTestModel{window: 4096},
		params,
		"",
		[]ports.ChatMessage{budgetUser("hi")},
		tools,
		logger,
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

	budget, err := planRequestBudget(
		budgetTestModel{window: 1024},
		params,
		"",
		[]ports.ChatMessage{budgetUser("hi")},
		tools,
		logger,
	)
	require.NoError(t, err)
	require.Empty(t, budget.tools)
	require.Equal(t, []ports.ChatMessage{budgetUser("hi")}, budget.messages)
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
			_, err := planRequestBudget(
				budgetTestModel{window: 1024},
				domain.DefaultGenerationParams(),
				tc.systemPrompt,
				[]ports.ChatMessage{budgetUser("hi")},
				tc.tools,
				logger,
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
		{
			name:         "short system prompt leaves room",
			systemPrompt: "You are Lily.",
		},
		{
			name:         "long system prompt leaves no room for the message",
			systemPrompt: strings.Repeat("s", 1200),
			wantErr:      true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := planRequestBudget(
				budgetTestModel{window: 1024},
				domain.DefaultGenerationParams(),
				tc.systemPrompt,
				[]ports.ChatMessage{budgetUser(strings.Repeat("u", 160))},
				nil,
				nil,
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
	_, err := planRequestBudget(
		budgetTestModel{window: 1024},
		domain.DefaultGenerationParams(),
		"",
		[]ports.ChatMessage{budgetUser(strings.Repeat("x", 1400))},
		nil,
		nil,
	)
	require.ErrorIs(t, err, domain.ErrContextBudgetExhausted)
	require.ErrorContains(t, err, "context window 1024 tokens")
	require.ErrorContains(t, err, "new message")
}

func TestPlanRequestBudgetCountsToolsAgainstHistory(t *testing.T) {
	// With window 1024 and maxTokens 2048 the message budget is 640 without
	// tools; the 4-token tool definition leaves 636. The old unit (634) plus
	// the newest message (5) totals 639: kept without tools, dropped with them.
	oldUnit := []ports.ChatMessage{
		budgetUser(strings.Repeat("u", 1250)),
		budgetAssistant("a"),
	}
	newest := budgetUser("hi")
	history := append(append([]ports.ChatMessage{}, oldUnit...), newest)
	tools := []ports.ToolDefinition{{
		Name:        "t",
		Description: "tool",
		Parameters:  []byte(`{}`),
	}}

	withTools, err := planRequestBudget(
		budgetTestModel{window: 1024},
		domain.DefaultGenerationParams(),
		"",
		history,
		tools,
		nil,
	)
	require.NoError(t, err)
	require.Equal(t, 636, withTools.messageBudget)
	require.Equal(t, []ports.ChatMessage{newest}, withTools.messages)

	withoutTools, err := planRequestBudget(
		budgetTestModel{window: 1024},
		domain.DefaultGenerationParams(),
		"",
		history,
		nil,
		nil,
	)
	require.NoError(t, err)
	require.Equal(t, 640, withoutTools.messageBudget)
	require.Equal(t, history, withoutTools.messages)
}

func TestRequestBudgetCheckTransient(t *testing.T) {
	params := domain.DefaultGenerationParams()
	history := []ports.ChatMessage{budgetUser("hi")}

	unfitted, err := planRequestBudget(plainBudgetModel{}, params, "", history, nil, nil)
	require.NoError(t, err)
	require.NoError(t, unfitted.checkTransient([]ports.ChatMessage{
		budgetUser(strings.Repeat("x", 10000)),
	}))

	budget, err := planRequestBudget(budgetTestModel{window: 1024}, params, "", history, nil, nil)
	require.NoError(t, err)
	require.Equal(t, 5, budget.historyCost)
	require.Equal(t, 640, budget.messageBudget)

	// history 5 + result 604 = 609 fits the 640 budget.
	require.NoError(t, budget.checkTransient([]ports.ChatMessage{
		budgetAssistant(strings.Repeat("x", 1200)),
	}))

	// history 5 + result 654 = 659 overflows.
	err = budget.checkTransient([]ports.ChatMessage{
		budgetAssistant(strings.Repeat("x", 1300)),
	})
	require.ErrorIs(t, err, domain.ErrContextBudgetExhausted)
	require.ErrorContains(t, err, "context window 1024 tokens")

	// Tool call names and arguments count toward the transient tail.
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
