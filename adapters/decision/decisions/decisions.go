// Package decisions implements the voice DecisionModel port over a
// TypeSafe Jev POST {endpoint}/decisions choice API.
package decisions

import (
	"github.com/lynvael/Lily/internal/engines"
)

// EngineID is the registration id of this adapter.
const EngineID = engines.EngineID("decisions")

// DecisionDescriptor describes the engine for the registry.
func DecisionDescriptor() engines.Descriptor {
	specs := []engines.ParamSpec{
		{
			Key:     "confidence_threshold",
			Label:   "Confidence threshold",
			Help:    "Answers below this confidence fall back to yield (0..1); default 0.5.",
			Kind:    engines.ParamNumber,
			Default: 0.5,
			Min:     floatPtr(0),
			Max:     floatPtr(1),
			Step:    floatPtr(0.05),
		},
		{
			Key:     "context_window",
			Label:   "Context window",
			Help:    "Decision model context window in tokens; the arbiter trims its state to fit (default 16384).",
			Kind:    engines.ParamInteger,
			Default: 16384,
			Min:     floatPtr(1024),
			Max:     floatPtr(131072),
			Step:    floatPtr(1024),
		},
	}
	specs = append(specs, engines.TokenPriceSpecs()...)
	return engines.Descriptor{
		EngineID:    EngineID,
		Type:        engines.EngineDecision,
		DisplayName: "Decisions API",
		Description: "Decision model over a TypeSafe Jev /decisions choice API",
		Capabilities: engines.Capabilities{
			Streaming: false,
		},
		Params: specs,
	}
}

// ValidateDecisionProfileRules checks the decision profile fields beyond the
// params schema; Registry.ValidateProfile checks the schema before calling it.
func ValidateDecisionProfileRules(p engines.Profile) error {
	return engines.ValidateEndpointAndModel(p)
}

// ValidateDecisionProfile checks the decision profile fields and params
// without a network call.
func ValidateDecisionProfile(p engines.Profile) error {
	if err := engines.ValidateParams(DecisionDescriptor().Params, p.Params); err != nil {
		return err
	}
	return ValidateDecisionProfileRules(p)
}

func floatPtr(v float64) *float64 { return &v }
