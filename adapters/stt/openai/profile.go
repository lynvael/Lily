package openai

import (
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

// ValidateSTTProfileRules checks the STT profile fields beyond the params
// schema; Registry.ValidateProfile checks the schema before calling it.
func ValidateSTTProfileRules(p engines.Profile) error {
	return engines.ValidateEndpointAndModel(p)
}

// ValidateSTTProfile checks the STT profile fields and params without a network call.
func ValidateSTTProfile(p engines.Profile) error {
	if err := engines.ValidateParams(STTDescriptor().Params, p.Params); err != nil {
		return err
	}
	return ValidateSTTProfileRules(p)
}
