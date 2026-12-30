package domain_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	domain "github.com/lynvael/Lily/internal/lily/domain"
)

func TestEffectiveSystemPrompt(t *testing.T) {
	tests := []struct {
		name      string
		base      string
		directive string
		want      string
	}{
		{
			name: "base prompt only",
			base: "You are Lily.",
			want: "You are Lily.",
		},
		{
			name:      "directive appended to base prompt",
			base:      "You are Lily.",
			directive: "Be brief.",
			want:      "You are Lily.\n\nBe brief.",
		},
		{
			name:      "directive trimmed",
			base:      "You are Lily.",
			directive: " \tBe brief.\n",
			want:      "You are Lily.\n\nBe brief.",
		},
		{
			name:      "whitespace base uses directive",
			base:      "   \n",
			directive: "Be brief.",
			want:      "Be brief.",
		},
		{
			name:      "whitespace directive ignored",
			base:      "You are Lily.",
			directive: " \t\n",
			want:      "You are Lily.",
		},
		{
			name:      "base whitespace preserved without directive",
			base:      " \tYou are Lily. ",
			directive: "   ",
			want:      " \tYou are Lily. ",
		},
		{
			name:      "whitespace base preserved when directive is blank",
			base:      "   ",
			directive: "\t",
			want:      "   ",
		},
		{
			name:      "empty base uses trimmed directive",
			base:      "",
			directive: " Be brief. ",
			want:      "Be brief.",
		},
		{
			name: "both empty",
			want: "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lily := domain.NewLily()
			require.Equal(t, tc.want, lily.EffectiveSystemPrompt(tc.base, tc.directive))
		})
	}
}

func TestEffectiveSystemPromptWithInstructions(t *testing.T) {
	tests := []struct {
		name         string
		base         string
		instructions []string
		directive    string
		want         string
	}{
		{
			name:      "no instructions preserves base whitespace",
			base:      " \tYou are Lily. ",
			directive: "   ",
			want:      " \tYou are Lily. ",
		},
		{
			name:         "orders base instructions and directive",
			base:         " You are Lily. ",
			instructions: []string{" First. ", "", "Second."},
			directive:    " Be brief. ",
			want:         "You are Lily.\n\nFirst.\n\nSecond.\n\nBe brief.",
		},
		{
			name:         "blank instructions fall back to directive behavior",
			base:         "   ",
			instructions: []string{" ", "\t"},
			directive:    " Be brief. ",
			want:         "Be brief.",
		},
		{
			name:         "blank base and directive",
			instructions: []string{"First."},
			want:         "First.",
		},
		{
			name:         "directive only",
			instructions: []string{"First."},
			directive:    "Be brief.",
			want:         "First.\n\nBe brief.",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lily := domain.NewLily()
			require.Equal(t, tc.want, lily.EffectiveSystemPromptWithInstructions(
				tc.base,
				tc.instructions,
				tc.directive,
			))
		})
	}
}

func TestResolveInterruption(t *testing.T) {
	tests := []struct {
		name          string
		input         domain.InterruptionInput
		wantDecision  domain.InterruptionDecision
		wantFallback  string
		wantDirective string
	}{
		{
			name:         "yield applied",
			input:        domain.InterruptionInput{Choice: "yield"},
			wantDecision: domain.InterruptionYield,
		},
		{
			name:         "continue applied",
			input:        domain.InterruptionInput{Choice: "continue"},
			wantDecision: domain.InterruptionContinue,
		},
		{
			name:          "retort default directive",
			input:         domain.InterruptionInput{Choice: "retort"},
			wantDecision:  domain.InterruptionRetort,
			wantDirective: domain.DefaultRetortPrompt,
		},
		{
			name:          "retort custom directive trimmed",
			input:         domain.InterruptionInput{Choice: "retort", RetortPrompt: "  Snap back.  "},
			wantDecision:  domain.InterruptionRetort,
			wantDirective: "Snap back.",
		},
		{
			name:          "retort whitespace prompt uses default",
			input:         domain.InterruptionInput{Choice: "retort", RetortPrompt: " \t"},
			wantDecision:  domain.InterruptionRetort,
			wantDirective: domain.DefaultRetortPrompt,
		},
		{
			name:         "silence applied",
			input:        domain.InterruptionInput{Choice: "silence"},
			wantDecision: domain.InterruptionSilence,
		},
		{
			name:         "invalid choice falls back to yield",
			input:        domain.InterruptionInput{Choice: "dance"},
			wantDecision: domain.InterruptionYield,
			wantFallback: "invalid_response",
		},
		{
			name:         "empty choice falls back to yield",
			input:        domain.InterruptionInput{},
			wantDecision: domain.InterruptionYield,
			wantFallback: "invalid_response",
		},
		{
			name: "classified fallback yields and keeps reason",
			input: domain.InterruptionInput{
				Choice:   "continue",
				Fallback: "low_confidence",
			},
			wantDecision: domain.InterruptionYield,
			wantFallback: "low_confidence",
		},
		{
			name: "fallback wins over retort directive",
			input: domain.InterruptionInput{
				Choice:       "retort",
				Fallback:     "timeout",
				RetortPrompt: "Snap back.",
			},
			wantDecision: domain.InterruptionYield,
			wantFallback: "timeout",
		},
		{
			name: "fallback wins over silence",
			input: domain.InterruptionInput{
				Choice:   "silence",
				Fallback: "low_confidence",
			},
			wantDecision: domain.InterruptionYield,
			wantFallback: "low_confidence",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lily := domain.NewLily()
			got := lily.ResolveInterruption(tc.input)
			require.Equal(t, tc.wantDecision, got.Decision)
			require.Equal(t, tc.wantFallback, got.Fallback)
			require.Equal(t, tc.wantDirective, got.Directive)
		})
	}
}

func TestDefaultRetortPrompt(t *testing.T) {
	require.NotEmpty(t, domain.DefaultRetortPrompt)
	require.Contains(t, domain.DefaultRetortPrompt, "interrupted")
	require.Contains(t, domain.DefaultRetortPrompt, "context")
}

func TestDefaultDecisionSystemPromptCoversOutcomes(t *testing.T) {
	prompt := domain.DefaultDecisionSystemPrompt
	require.Contains(t, prompt, "Choose one of: yield, continue, retort, or silence.")
	require.Contains(t, prompt, "when in doubt, choose yield")
	require.Contains(
		t,
		prompt,
		"- silence: stop Lily's current reply and keep the user's phrase without a new reply.",
	)
	require.Contains(t, prompt, "explicit request to stop talking or not to answer")
}

func TestLilyIdentityIsStableAndNotASingleton(t *testing.T) {
	first := domain.NewLily()
	second := domain.NewLily()

	require.Equal(t, domain.ApplicationID, first.ID())
	require.Equal(t, domain.ApplicationID, second.ID())
	require.NotSame(t, first, second)
	require.Equal(t, first.ID(), second.ID())
}
