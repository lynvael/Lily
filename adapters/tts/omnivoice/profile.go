package omnivoice

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/lynvael/Lily/internal/engines"
)

func paramSpecs() []engines.ParamSpec {
	specs := []engines.ParamSpec{
		{
			Key:     "instructions",
			Label:   "Instructions",
			Help:    "Speaker style instructions",
			Kind:    engines.ParamString,
			Default: defaultInstructions,
		},
		{
			Key:     "language",
			Label:   "Language",
			Help:    "Language code",
			Kind:    engines.ParamString,
			Default: defaultLanguage,
		},
		{
			Key:     "response_format",
			Label:   "Response format",
			Help:    "PCM streams audio while it is generated, WAV returns a one-shot file; fork default is pcm",
			Kind:    engines.ParamEnum,
			Default: defaultFormat,
			Enum: []engines.ParamOption{
				{Value: formatPCM, Label: "PCM"},
				{Value: formatWAV, Label: "WAV"},
			},
		},
		{
			Key:     "voice",
			Label:   "Voice",
			Help:    "Server-registered cloned voice name; empty uses the server default and voice design through instructions",
			Kind:    engines.ParamString,
			Default: "",
		},
		{Key: "seed", Label: "Seed", Kind: engines.ParamInteger},
		{Key: "num_step", Label: "Steps", Kind: engines.ParamInteger},
		{Key: "guidance_scale", Label: "Guidance scale", Kind: engines.ParamNumber},
		{Key: "t_shift", Label: "T-shift", Kind: engines.ParamNumber},
		{Key: "denoise", Label: "Denoise", Kind: engines.ParamBoolean, Default: false},
		{Key: "preprocess_prompt", Label: "Preprocess prompt", Kind: engines.ParamBoolean, Default: false},
		{Key: "chunk_duration", Label: "Chunk duration", Kind: engines.ParamNumber},
		{Key: "chunk_threshold", Label: "Chunk threshold", Kind: engines.ParamNumber},
		{
			Key:      "speed",
			Label:    "Speed",
			Help:     "Speech speed multiplier (0.25–4.0); server default when unset; duration overrides speed on the server.",
			Kind:     engines.ParamNumber,
			Required: false,
			Min:      floatSpecPtr(minSpeed),
			Max:      floatSpecPtr(maxSpeed),
			Step:     floatSpecPtr(0.05),
		},
		{Key: "duration", Label: "Duration", Kind: engines.ParamNumber},
	}
	return append(specs, engines.TextPriceSpecs()...)
}

func floatSpecPtr(v float64) *float64 { return &v }

// ValidateProfileRules checks the omnivoice profile fields and params rules
// beyond the params schema; Registry.ValidateProfile checks the schema before
// calling it.
func ValidateProfileRules(p engines.Profile) error {
	endpoint := strings.TrimSpace(p.Endpoint)
	if endpoint == "" {
		return fmt.Errorf("%w: endpoint is required", engines.ErrInvalidProfileParams)
	}
	if strings.HasSuffix(strings.TrimRight(endpoint, "/"), "/v1") {
		return fmt.Errorf("%w: endpoint must not include /v1", engines.ErrInvalidProfileParams)
	}
	return validateDuration(p.Params)
}

// ValidateProfile checks the omnivoice profile fields and params without a network call.
func ValidateProfile(p engines.Profile) error {
	if err := engines.ValidateParams(TTSDescriptor().Params, p.Params); err != nil {
		return err
	}
	return ValidateProfileRules(p)
}

func validateDuration(raw json.RawMessage) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var params struct {
		Duration *float64 `json:"duration"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return fmt.Errorf("%w: parse params: %v", engines.ErrInvalidProfileParams, err)
	}
	if params.Duration == nil {
		return nil
	}
	duration := *params.Duration
	invalid := math.IsNaN(duration) || duration <= 0 || duration > maxDurationSeconds
	if invalid {
		return fmt.Errorf(
			"%w: duration: value %v must be in (0, %d]",
			engines.ErrInvalidProfileParams,
			duration,
			maxDurationSeconds,
		)
	}
	return nil
}
