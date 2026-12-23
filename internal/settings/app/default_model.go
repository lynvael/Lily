package app

import (
	"context"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
)

// DefaultModelPatch is a partial update of the default model profile.
// Omitted (nil) parameters fall back to DefaultGenerationParams; explicit
// zero values are preserved.
type DefaultModelPatch struct {
	LLMProfile   engines.ProfileID
	SystemPrompt string
	Params       GenerationParamsPatch
}

// GenerationParamsPatch overrides selected sampling parameters.
type GenerationParamsPatch struct {
	Temperature      *float64
	TopP             *float64
	TopK             *int
	MaxTokens        *int
	PresencePenalty  *float64
	FrequencyPenalty *float64
	Stop             []string
	Seed             *int64
}

// UpdateDefaultModelPatch validates and persists a partial default model update.
func (s *Service) UpdateDefaultModelPatch(ctx context.Context, patch DefaultModelPatch) error {
	return s.UpdateDefaultModel(ctx, patch.modelProfile())
}

func (p DefaultModelPatch) modelProfile() convdomain.ModelProfile {
	params := convdomain.DefaultGenerationParams()
	if p.Params.Temperature != nil {
		params.Temperature = *p.Params.Temperature
	}
	if p.Params.TopP != nil {
		params.TopP = *p.Params.TopP
	}
	if p.Params.TopK != nil {
		params.TopK = *p.Params.TopK
	}
	if p.Params.MaxTokens != nil {
		params.MaxTokens = *p.Params.MaxTokens
	}
	if p.Params.PresencePenalty != nil {
		params.PresencePenalty = *p.Params.PresencePenalty
	}
	if p.Params.FrequencyPenalty != nil {
		params.FrequencyPenalty = *p.Params.FrequencyPenalty
	}
	if p.Params.Stop != nil {
		params.Stop = p.Params.Stop
	}
	if p.Params.Seed != nil {
		params.Seed = p.Params.Seed
	}
	return convdomain.ModelProfile{
		LLMProfile:   p.LLMProfile,
		SystemPrompt: p.SystemPrompt,
		Params:       params,
	}
}
