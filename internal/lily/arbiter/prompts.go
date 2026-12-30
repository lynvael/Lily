package arbiter

import (
	"strings"

	lilydomain "github.com/lynvael/Lily/internal/lily/domain"
	"github.com/lynvael/Lily/internal/lily/ports"
)

// decisionInstructions resolves the configured prompt or the single built-in
// decision prompt owned by domain.
func decisionInstructions(configured string) string {
	if instructions := strings.TrimSpace(configured); instructions != "" {
		return instructions
	}
	return lilydomain.DefaultDecisionSystemPrompt
}

func interruptionQuestion(instructions string) ports.DecisionQuestion {
	return ports.DecisionQuestion{
		Key:    ports.DecisionKey,
		Prompt: instructions,
		Options: []string{
			ports.DecisionKeyYield,
			ports.DecisionKeyContinue,
			ports.DecisionKeyRetort,
			ports.DecisionKeySilence,
		},
	}
}
