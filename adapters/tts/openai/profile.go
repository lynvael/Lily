package openai

import (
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

// ValidateTTSProfileRules checks the TTS profile fields beyond the params
// schema; Registry.ValidateProfile checks the schema before calling it.
func ValidateTTSProfileRules(p engines.Profile) error {
	return engines.ValidateEndpointAndModel(p)
}

// ValidateTTSProfile checks the TTS profile fields and params without a network call.
func ValidateTTSProfile(p engines.Profile) error {
	if err := engines.ValidateParams(TTSDescriptor().Params, p.Params); err != nil {
		return err
	}
	return ValidateTTSProfileRules(p)
}
