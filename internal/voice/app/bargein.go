package app

import "github.com/lynvael/Lily/internal/voice/ports"

func decisionTokens(usage *ports.DecisionTokenUsage) ports.DecisionTokenUsage {
	if usage == nil {
		return ports.DecisionTokenUsage{}
	}
	return *usage
}
