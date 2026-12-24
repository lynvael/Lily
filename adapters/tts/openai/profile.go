package openai

import (
	"fmt"
	"strings"

	"github.com/lynvael/Lily/internal/engines"
)

func paramSpecs() []engines.ParamSpec {
	specs := []engines.ParamSpec{
		{
			Key:     "voice",
			Label:   "Voice",
			Help:    "Provider voice name",
			Kind:    engines.ParamString,
			Default: defaultVoice,
		},
		{
			Key:     "instructions",
			Label:   "Instructions",
			Help:    "Optional speaking style instructions",
			Kind:    engines.ParamString,
			Default: "",
		},
	}
	return append(specs, engines.TextPriceSpecs()...)
}

// ValidateTTSProfile checks the TTS profile fields and params without a network call.
func ValidateTTSProfile(p engines.Profile) error {
	if err := engines.ValidateParams(TTSDescriptor().Params, p.Params); err != nil {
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
