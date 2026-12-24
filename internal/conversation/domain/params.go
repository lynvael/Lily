package domain

import (
	"fmt"
	"math"

	"github.com/lynvael/Lily/internal/engines"
)

const (
	defaultTemperature = 0.7
	defaultTopP        = 1.0
	// DefaultMaxTokens is the default completion token budget.
	DefaultMaxTokens = 2048
	maxStopSequences = 4
)

// GenerationParams holds sampling parameters for a chat completion.
type GenerationParams struct {
	Temperature      float64
	TopP             float64
	TopK             int
	MaxTokens        int
	PresencePenalty  float64
	FrequencyPenalty float64
	Stop             []string
	Seed             *int64
}

func DefaultGenerationParams() GenerationParams {
	return GenerationParams{
		Temperature: defaultTemperature,
		TopP:        defaultTopP,
		MaxTokens:   DefaultMaxTokens,
	}
}

func (p GenerationParams) Validate() error {
	if !isFinite(p.Temperature) || p.Temperature < 0 || p.Temperature > 2 {
		return fmt.Errorf("%w: temperature %v out of [0, 2]", ErrInvalidGenerationParams, p.Temperature)
	}
	if !isFinite(p.TopP) || p.TopP <= 0 || p.TopP > 1 {
		return fmt.Errorf("%w: top_p %v out of (0, 1]", ErrInvalidGenerationParams, p.TopP)
	}
	if p.TopK < 0 {
		return fmt.Errorf("%w: top_k %d must be >= 0", ErrInvalidGenerationParams, p.TopK)
	}
	if p.MaxTokens <= 0 {
		return fmt.Errorf("%w: max_tokens %d must be > 0", ErrInvalidGenerationParams, p.MaxTokens)
	}
	if !isFinite(p.PresencePenalty) || p.PresencePenalty < -2 || p.PresencePenalty > 2 {
		return fmt.Errorf("%w: presence_penalty %v out of [-2, 2]", ErrInvalidGenerationParams, p.PresencePenalty)
	}
	if !isFinite(p.FrequencyPenalty) || p.FrequencyPenalty < -2 || p.FrequencyPenalty > 2 {
		return fmt.Errorf("%w: frequency_penalty %v out of [-2, 2]", ErrInvalidGenerationParams, p.FrequencyPenalty)
	}
	if len(p.Stop) > maxStopSequences {
		return fmt.Errorf("%w: stop has %d entries, max %d", ErrInvalidGenerationParams, len(p.Stop), maxStopSequences)
	}
	return nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// ModelProfile links an LLM engine profile with a system prompt and sampling params.
// It belongs to the conversation core language but is edited by the Settings aggregate.
type ModelProfile struct {
	LLMProfile   engines.ProfileID
	SystemPrompt string
	Params       GenerationParams
}

func (p ModelProfile) Validate() error {
	if p.LLMProfile == "" {
		return fmt.Errorf("%w: empty llm profile", ErrInvalidModelProfile)
	}
	if err := p.Params.Validate(); err != nil {
		return err
	}
	return nil
}
