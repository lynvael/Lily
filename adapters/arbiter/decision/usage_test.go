package decision_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestDecidePropagatesUsage(t *testing.T) {
	fix := newFixture(t)
	usage := &ports.DecisionTokenUsage{PromptTokens: 12, CompletionTokens: 3, TotalTokens: 15}
	fix.model.decideFn = func(_ context.Context, req ports.DecisionRequest) (ports.DecisionResult, error) {
		return ports.DecisionResult{
			Key:        req.Question.Key,
			Choice:     ports.DecisionKeyYield,
			Confidence: 0.9,
			Usage:      usage,
		}, nil
	}
	result, err := fix.arbiter.Decide(context.Background(), baseConfig(), baseInput())
	require.NoError(t, err)
	require.Equal(t, ports.ArbiterYield, result.Decision)
	require.Equal(t, usage, result.Usage)
}

func TestDecidePropagatesUsageOnError(t *testing.T) {
	fix := newFixture(t)
	usage := &ports.DecisionTokenUsage{PromptTokens: 12, CompletionTokens: 3, TotalTokens: 15}
	fix.model.decideFn = func(context.Context, ports.DecisionRequest) (ports.DecisionResult, error) {
		return ports.DecisionResult{Usage: usage}, errors.New("low confidence")
	}
	result, err := fix.arbiter.Decide(context.Background(), baseConfig(), baseInput())
	require.Error(t, err)
	require.Equal(t, usage, result.Usage)
}
