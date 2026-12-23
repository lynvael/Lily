package decision_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	arbiterdecision "github.com/lynvael/Lily/adapters/arbiter/decision"
	"github.com/lynvael/Lily/internal/engines"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type windowDecisionModel struct {
	*fakeDecisionModel
	window int
}

func (m *windowDecisionModel) ContextWindowTokens() int { return m.window }

func useWindow(fx *fixture, window int) {
	fx.factory.buildFn = func(context.Context, engines.ProfileID) (voiceports.DecisionModel, error) {
		return &windowDecisionModel{fakeDecisionModel: fx.model, window: window}, nil
	}
}

type stateJSON struct {
	SystemPrompt string `json:"systemPrompt"`
	Context      string `json:"context"`
	CurrentReply string `json:"currentReply"`
	UserPhrase   string `json:"userPhrase"`
}

func decideState(t *testing.T, fx *fixture, cfg voiceports.ArbiterConfig, in voiceports.ArbiterInput) stateJSON {
	t.Helper()
	_, err := fx.arbiter.Decide(context.Background(), cfg, in)
	require.NoError(t, err)
	reqs, _ := fx.model.snapshot()
	require.Len(t, reqs, 1)
	require.True(t, json.Valid(reqs[0].State))
	var state stateJSON
	require.NoError(t, json.Unmarshal(reqs[0].State, &state))
	return state
}

func TestDecideBudgetExactSharesAndTruncationDirections(t *testing.T) {
	fx := newFixture(t)
	useWindow(fx, 1024)
	cfg := baseConfig()
	cfg.DecisionInstructions = "rule"
	cfg.MainSystemPrompt = "SYS-HEAD:" + strings.Repeat("\u044f", 5000)
	in := voiceports.ArbiterInput{
		Context:      strings.Repeat("\u043a", 5000) + "CONTEXT-END",
		CurrentReply: "REPLY-START" + strings.Repeat("\u0440", 5000) + "REPLY-END",
		UserPhrase:   "PHRASE-START" + strings.Repeat("\u0443", 5000) + "PHRASE-END",
	}

	state := decideState(t, fx, cfg, in)

	// usableTokens = 1024 - 256 - 128 - 2 ("rule") = 638; usableRunes = 1276.
	// Base caps: system 191, context 446, reply 319, user 319; leftover 1 goes
	// to userPhrase first.
	require.Len(t, []rune(state.SystemPrompt), 191)
	require.True(t, strings.HasPrefix(state.SystemPrompt, "SYS-HEAD:"))
	require.Len(t, []rune(state.Context), 446)
	require.True(t, strings.HasSuffix(state.Context, "CONTEXT-END"))
	require.Len(t, []rune(state.CurrentReply), 319)
	require.True(t, strings.HasSuffix(state.CurrentReply, "REPLY-END"))
	require.False(t, strings.HasPrefix(state.CurrentReply, "REPLY-START"))
	require.Len(t, []rune(state.UserPhrase), 320)
	require.True(t, strings.HasPrefix(state.UserPhrase, "PHRASE-START"))
	require.False(t, strings.HasSuffix(state.UserPhrase, "PHRASE-END"))
	for _, field := range []string{state.SystemPrompt, state.Context, state.CurrentReply, state.UserPhrase} {
		require.True(t, utf8.ValidString(field))
	}
	total := utf8.RuneCountInString(state.SystemPrompt) +
		utf8.RuneCountInString(state.Context) +
		utf8.RuneCountInString(state.CurrentReply) +
		utf8.RuneCountInString(state.UserPhrase)
	require.Equal(t, 1276, total)
}

func TestDecideStateOmitsEmptyFieldsAndUsesFullBudget(t *testing.T) {
	fx := newFixture(t)
	useWindow(fx, 1024)
	cfg := voiceports.ArbiterConfig{
		DecisionProfileID:    "decision-main",
		DecisionInstructions: "rule",
	}
	in := voiceports.ArbiterInput{UserPhrase: "  " + strings.Repeat("u", 5000) + "  "}

	state := decideState(t, fx, cfg, in)

	reqs, _ := fx.model.snapshot()
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(reqs[0].State, &raw))
	_, hasSystem := raw["systemPrompt"]
	require.False(t, hasSystem)
	_, hasContext := raw["context"]
	require.False(t, hasContext)
	_, hasReply := raw["currentReply"]
	require.False(t, hasReply)
	require.Len(t, raw, 1)
	require.Len(t, []rune(state.UserPhrase), 1276)
}

func TestDecideBudgetWaterFillPriority(t *testing.T) {
	tests := []struct {
		name         string
		systemPrompt string
		contextText  string
		currentReply string
		userPhrase   string
		want         map[string]int
		absent       []string
	}{
		{
			name:         "short user phrase and reply give leftover to context",
			systemPrompt: "",
			contextText:  strings.Repeat("c", 5000),
			currentReply: "now",
			userPhrase:   "go",
			want: map[string]int{
				"context":      1271,
				"currentReply": 3,
				"userPhrase":   2,
			},
			absent: []string{"systemPrompt"},
		},
		{
			name:         "leftover stops at current reply before context and system",
			systemPrompt: strings.Repeat("s", 5000),
			contextText:  strings.Repeat("c", 100),
			currentReply: strings.Repeat("r", 5000),
			userPhrase:   "go",
			want: map[string]int{
				"systemPrompt": 191,
				"context":      100,
				"currentReply": 983,
				"userPhrase":   2,
			},
		},
		{
			name:         "leftover reaches context before system",
			systemPrompt: strings.Repeat("s", 5000),
			contextText:  strings.Repeat("c", 5000),
			currentReply: strings.Repeat("r", 10),
			userPhrase:   "go",
			want: map[string]int{
				"systemPrompt": 191,
				"context":      1073,
				"currentReply": 10,
				"userPhrase":   2,
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			useWindow(fx, 1024)
			cfg := baseConfig()
			cfg.DecisionInstructions = "rule"
			cfg.MainSystemPrompt = tc.systemPrompt
			in := voiceports.ArbiterInput{
				Context:      tc.contextText,
				CurrentReply: tc.currentReply,
				UserPhrase:   tc.userPhrase,
			}
			_, err := fx.arbiter.Decide(context.Background(), cfg, in)
			require.NoError(t, err)
			reqs, _ := fx.model.snapshot()
			require.Len(t, reqs, 1)
			var raw map[string]string
			require.NoError(t, json.Unmarshal(reqs[0].State, &raw))
			for _, absent := range tc.absent {
				_, ok := raw[absent]
				require.False(t, ok, "field %s must be omitted", absent)
			}
			total := 0
			for field, wantLen := range tc.want {
				value, ok := raw[field]
				require.True(t, ok, "field %s must be present", field)
				require.Len(t, []rune(value), wantLen, "field %s", field)
				total += wantLen
			}
			require.Equal(t, 1276, total)
		})
	}
}

func TestDecideInstructionsReduceBudget(t *testing.T) {
	tests := []struct {
		name         string
		instructions string
		wantRunes    int
	}{
		{name: "one rune instruction", instructions: "x", wantRunes: 1278},
		{name: "two token instruction", instructions: "rule", wantRunes: 1276},
		{name: "even rune instruction", instructions: strings.Repeat("x", 204), wantRunes: 1076},
		{name: "odd rune instruction rounds up", instructions: strings.Repeat("x", 205), wantRunes: 1074},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			useWindow(fx, 1024)
			cfg := baseConfig()
			cfg.DecisionInstructions = tc.instructions
			cfg.MainSystemPrompt = ""
			state := decideState(t, fx, cfg, voiceports.ArbiterInput{
				UserPhrase: strings.Repeat("u", 5000),
			})
			require.Len(t, []rune(state.UserPhrase), tc.wantRunes)
		})
	}
}

func TestDecideContextWindowTooSmallForInstructions(t *testing.T) {
	fx := newFixture(t)
	useWindow(fx, 1024)
	cfg := voiceports.ArbiterConfig{
		DecisionProfileID:    "decision-main",
		DecisionInstructions: strings.Repeat("x", 1300),
	}
	_, err := fx.arbiter.Decide(context.Background(), cfg, baseInput())
	require.ErrorIs(t, err, arbiterdecision.ErrInvalidConfig)
	require.Contains(t, err.Error(), "context window")
	require.Contains(t, err.Error(), "instructions")

	reqs, closes := fx.model.snapshot()
	require.Empty(t, reqs)
	require.Equal(t, 1, closes)
}

func TestDecideDefaultContextWindowFallback(t *testing.T) {
	defaultTokens := (utf8.RuneCountInString(arbiterdecision.DefaultSystemPrompt) + 1) / 2
	defaultRunes := (16384 - 256 - 128 - defaultTokens) * 2
	overrideRunes := (2048 - 256 - 128 - defaultTokens) * 2
	tests := []struct {
		name      string
		window    *int
		wantRunes int
	}{
		{name: "model without window reporter uses fallback", wantRunes: defaultRunes},
		{name: "zero reported window uses fallback", window: intPtr(0), wantRunes: defaultRunes},
		{name: "reported window overrides fallback", window: intPtr(2048), wantRunes: overrideRunes},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			if tc.window != nil {
				useWindow(fx, *tc.window)
			}
			cfg := voiceports.ArbiterConfig{
				DecisionProfileID:    "decision-main",
				DecisionInstructions: "",
			}
			state := decideState(t, fx, cfg, voiceports.ArbiterInput{
				UserPhrase: strings.Repeat("u", 40000),
			})
			require.Len(t, []rune(state.UserPhrase), tc.wantRunes)
			require.Empty(t, state.SystemPrompt)
			require.Empty(t, state.Context)
			require.Empty(t, state.CurrentReply)
		})
	}
}

func TestDecideContextKeepsNewestLines(t *testing.T) {
	fx := newFixture(t)
	useWindow(fx, 1024)
	cfg := baseConfig()
	cfg.DecisionInstructions = "rule"
	cfg.MainSystemPrompt = ""
	contextText := "oldest\n" + strings.Repeat("x", 1270) + "\nnewest"
	state := decideState(t, fx, cfg, voiceports.ArbiterInput{
		Context:    contextText,
		UserPhrase: "go",
	})
	// Context budget is 1274 runes; oldest+middle lines do not fit, the whole
	// oversized middle line is dropped and the newest line is kept intact.
	require.Equal(t, "newest", state.Context)
	require.Equal(t, "go", state.UserPhrase)
}

func intPtr(v int) *int { return &v }
