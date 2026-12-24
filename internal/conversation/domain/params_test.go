package domain_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
)

func TestGenerationParamsValidate(t *testing.T) {
	valid := domain.DefaultGenerationParams()

	tests := []struct {
		name    string
		params  domain.GenerationParams
		wantErr error
	}{
		{name: "defaults", params: domain.DefaultGenerationParams(), wantErr: nil},
		{name: "temperature zero", params: withTemperature(valid, 0), wantErr: nil},
		{name: "temperature two", params: withTemperature(valid, 2), wantErr: nil},
		{name: "temperature negative", params: withTemperature(valid, -0.1), wantErr: domain.ErrInvalidGenerationParams},
		{name: "temperature too high", params: withTemperature(valid, 3), wantErr: domain.ErrInvalidGenerationParams},
		{name: "temperature NaN", params: withTemperature(valid, math.NaN()), wantErr: domain.ErrInvalidGenerationParams},
		{name: "temperature Inf", params: withTemperature(valid, math.Inf(1)), wantErr: domain.ErrInvalidGenerationParams},
		{name: "temperature negative Inf", params: withTemperature(valid, math.Inf(-1)), wantErr: domain.ErrInvalidGenerationParams},
		{name: "top_p zero", params: withTopP(valid, 0), wantErr: domain.ErrInvalidGenerationParams},
		{name: "top_p one", params: withTopP(valid, 1), wantErr: nil},
		{name: "top_p above one", params: withTopP(valid, 1.1), wantErr: domain.ErrInvalidGenerationParams},
		{name: "top_p NaN", params: withTopP(valid, math.NaN()), wantErr: domain.ErrInvalidGenerationParams},
		{name: "top_p Inf", params: withTopP(valid, math.Inf(1)), wantErr: domain.ErrInvalidGenerationParams},
		{name: "top_k zero means unset", params: withTopK(valid, 0), wantErr: nil},
		{name: "top_k negative", params: withTopK(valid, -1), wantErr: domain.ErrInvalidGenerationParams},
		{name: "max_tokens zero", params: withMaxTokens(valid, 0), wantErr: domain.ErrInvalidGenerationParams},
		{name: "max_tokens negative", params: withMaxTokens(valid, -5), wantErr: domain.ErrInvalidGenerationParams},
		{name: "presence penalty bounds", params: withPresence(valid, 2), wantErr: nil},
		{name: "presence penalty out of range", params: withPresence(valid, -2.5), wantErr: domain.ErrInvalidGenerationParams},
		{name: "presence penalty NaN", params: withPresence(valid, math.NaN()), wantErr: domain.ErrInvalidGenerationParams},
		{name: "presence penalty Inf", params: withPresence(valid, math.Inf(1)), wantErr: domain.ErrInvalidGenerationParams},
		{name: "frequency penalty out of range", params: withFrequency(valid, 2.1), wantErr: domain.ErrInvalidGenerationParams},
		{name: "frequency penalty NaN", params: withFrequency(valid, math.NaN()), wantErr: domain.ErrInvalidGenerationParams},
		{name: "frequency penalty negative Inf", params: withFrequency(valid, math.Inf(-1)), wantErr: domain.ErrInvalidGenerationParams},
		{name: "four stop sequences", params: withStop(valid, []string{"a", "b", "c", "d"}), wantErr: nil},
		{name: "five stop sequences", params: withStop(valid, []string{"a", "b", "c", "d", "e"}), wantErr: domain.ErrInvalidGenerationParams},
		{name: "seed set", params: withSeed(valid, 42), wantErr: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.params.Validate()
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestModelProfileValidate(t *testing.T) {
	tests := []struct {
		name    string
		profile domain.ModelProfile
		wantErr error
	}{
		{
			name: "valid",
			profile: domain.ModelProfile{
				LLMProfile:   "openai-main",
				SystemPrompt: "You are Lily.",
				Params:       domain.DefaultGenerationParams(),
			},
			wantErr: nil,
		},
		{
			name: "empty system prompt allowed",
			profile: domain.ModelProfile{
				LLMProfile: "openai-main",
				Params:     domain.DefaultGenerationParams(),
			},
			wantErr: nil,
		},
		{
			name:    "empty llm profile",
			profile: domain.ModelProfile{Params: domain.DefaultGenerationParams()},
			wantErr: domain.ErrInvalidModelProfile,
		},
		{
			name: "invalid params",
			profile: domain.ModelProfile{
				LLMProfile: engines.ProfileID("openai-main"),
				Params:     domain.GenerationParams{Temperature: 5, TopP: 1, MaxTokens: 1},
			},
			wantErr: domain.ErrInvalidGenerationParams,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.profile.Validate()
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func withTemperature(p domain.GenerationParams, v float64) domain.GenerationParams {
	p.Temperature = v
	return p
}

func withTopP(p domain.GenerationParams, v float64) domain.GenerationParams {
	p.TopP = v
	return p
}

func withTopK(p domain.GenerationParams, v int) domain.GenerationParams {
	p.TopK = v
	return p
}

func withMaxTokens(p domain.GenerationParams, v int) domain.GenerationParams {
	p.MaxTokens = v
	return p
}

func withPresence(p domain.GenerationParams, v float64) domain.GenerationParams {
	p.PresencePenalty = v
	return p
}

func withFrequency(p domain.GenerationParams, v float64) domain.GenerationParams {
	p.FrequencyPenalty = v
	return p
}

func withStop(p domain.GenerationParams, v []string) domain.GenerationParams {
	p.Stop = v
	return p
}

func withSeed(p domain.GenerationParams, v int64) domain.GenerationParams {
	p.Seed = &v
	return p
}
