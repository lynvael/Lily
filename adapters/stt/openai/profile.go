package openai

import (
	"fmt"
	"strings"

	"github.com/lynvael/Lily/internal/engines"
)

func paramSpecs() []engines.ParamSpec {
	specs := []engines.ParamSpec{
		{
			Key:     "language",
			Label:   "Language",
			Help:    "BCP-47 language hint; empty lets the provider detect it",
			Kind:    engines.ParamString,
			Default: "",
		},
	}
	return append(specs, engines.AudioPriceSpecs()...)
}

// ValidateSTTProfile checks the STT profile fields and params without a network call.
func ValidateSTTProfile(p engines.Profile) error {
	if err := engines.ValidateParams(STTDescriptor().Params, p.Params); err != nil {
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
