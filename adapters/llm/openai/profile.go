package openai

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
)

const contextWindowKey = "context_window"

func paramSpecs() []engines.ParamSpec {
	specs := []engines.ParamSpec{
		{
			Key:     contextWindowKey,
			Label:   "Context window",
			Help:    "Model context window in tokens; the conversation history is trimmed to fit (leave empty for no trimming).",
			Kind:    engines.ParamInteger,
			Default: 16384,
			Min:     floatPtr(1024),
			Max:     floatPtr(1048576),
			Step:    floatPtr(1024),
		},
	}
	specs = append(specs, engines.TokenPriceSpecs()...)
	specs = append(specs, engines.CachedTokenPriceSpecs()...)
	return specs
}

type profileParams struct {
	ContextWindow *int `json:"context_window"`
}

// parseContextWindow reads the optional context window; absent or null means 0
// (no trimming).
func parseContextWindow(raw json.RawMessage) (int, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return 0, nil
	}
	var params profileParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return 0, fmt.Errorf("%w: openai: profile params: %w", ports.ErrInvalidRequest, err)
	}
	if params.ContextWindow == nil {
		return 0, nil
	}
	return *params.ContextWindow, nil
}

// ValidateLLMProfileRules checks the LLM profile fields beyond the params
// schema; Registry.ValidateProfile checks the schema before calling it.
func ValidateLLMProfileRules(p engines.Profile) error {
	return engines.ValidateEndpointAndModel(p)
}

// ValidateLLMProfile checks the LLM profile fields and params without a network call.
func ValidateLLMProfile(p engines.Profile) error {
	if err := engines.ValidateParams(LLMDescriptor().Params, p.Params); err != nil {
		return err
	}
	return ValidateLLMProfileRules(p)
}

func floatPtr(v float64) *float64 { return new(v) }
