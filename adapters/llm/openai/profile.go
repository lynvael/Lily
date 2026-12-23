package openai

import (
	"fmt"
	"strings"

	"github.com/lynvael/Lily/internal/engines"
)

// ValidateLLMProfile checks the LLM profile fields and params without a network call.
func ValidateLLMProfile(p engines.Profile) error {
	if err := engines.ValidateParams(LLMDescriptor().Params, p.Params); err != nil {
		return err
	}
	if strings.TrimSpace(p.Endpoint) == "" {
		return fmt.Errorf("%w: endpoint is required", engines.ErrInvalidProfileParams)
	}
	if strings.TrimSpace(p.Model) == "" {
		return fmt.Errorf("%w: model is required", engines.ErrInvalidProfileParams)
	}
	return nil
}
