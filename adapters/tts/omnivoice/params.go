package omnivoice

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/lynvael/Lily/internal/voice/ports"
)

// Params are the engine-specific settings from engines.Profile.Params.
type Params struct {
	Instructions     string   `json:"instructions,omitempty"`
	Language         string   `json:"language,omitempty"`
	ResponseFormat   string   `json:"response_format,omitempty"`
	Voice            string   `json:"voice,omitempty"`
	Seed             *int64   `json:"seed,omitempty"`
	NumStep          *int     `json:"num_step,omitempty"`
	Steps            *int     `json:"steps,omitempty"` // alias for num_step
	GuidanceScale    *float64 `json:"guidance_scale,omitempty"`
	TShift           *float64 `json:"t_shift,omitempty"`
	Denoise          bool     `json:"denoise"`
	PreprocessPrompt bool     `json:"preprocess_prompt"`
	ChunkDuration    *float64 `json:"chunk_duration,omitempty"`
	ChunkThreshold   *float64 `json:"chunk_threshold,omitempty"`
	Speed            *float64 `json:"speed,omitempty"`
	Duration         *float64 `json:"duration,omitempty"`
}

func parseParams(raw json.RawMessage) (Params, error) {
	var params Params
	if len(bytes.TrimSpace(raw)) == 0 {
		return params, nil
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return Params{}, fmt.Errorf("%w: omnivoice: profile params: %w", ports.ErrInvalidRequest, err)
	}
	return params, nil
}

func normalizeParams(params Params) (Params, error) {
	params.Instructions = strings.TrimSpace(params.Instructions)
	if params.Instructions == "" {
		params.Instructions = defaultInstructions
	}

	language := normalizeLanguage(params.Language)
	if language == "" {
		language = defaultLanguage
	}
	params.Language = language

	format, err := resolveFormat(params.ResponseFormat)
	if err != nil {
		return Params{}, err
	}
	params.ResponseFormat = format

	params.Voice = strings.TrimSpace(params.Voice)

	if params.NumStep == nil && params.Steps != nil {
		params.NumStep = params.Steps
	}
	params.Steps = nil

	if params.Speed != nil {
		speed := *params.Speed
		invalid := math.IsNaN(speed) || math.IsInf(speed, 0) ||
			speed < minSpeed || speed > maxSpeed
		if invalid {
			return Params{}, fmt.Errorf(
				"%w: omnivoice: speed %v outside [%v, %v]",
				ports.ErrInvalidRequest,
				speed,
				minSpeed,
				maxSpeed,
			)
		}
	}
	if params.Duration != nil {
		invalid := math.IsNaN(*params.Duration) ||
			*params.Duration <= 0 ||
			*params.Duration > maxDurationSeconds
		if invalid {
			return Params{}, fmt.Errorf(
				"%w: omnivoice: duration %v outside (0, %d]",
				ports.ErrInvalidRequest,
				*params.Duration,
				maxDurationSeconds,
			)
		}
	}
	return params, nil
}

func resolveFormat(raw string) (string, error) {
	format := strings.ToLower(strings.TrimSpace(raw))
	if format == "" {
		format = defaultFormat
	}
	switch format {
	case formatPCM, formatWAV:
		return format, nil
	default:
		return "", fmt.Errorf(
			"%w: omnivoice: response_format %q is not supported, use %q or %q",
			ports.ErrUnsupportedCapability,
			raw,
			formatPCM,
			formatWAV,
		)
	}
}

func responseFormatOrDefault(format string) string {
	if format == "" {
		return defaultFormat
	}
	return format
}

func validateSpeed(speed float64) error {
	if speed == 0 {
		return nil
	}
	if math.IsNaN(speed) || speed < minSpeed || speed > maxSpeed {
		return fmt.Errorf(
			"%w: omnivoice: speed %v outside [%v, %v]",
			ports.ErrInvalidRequest,
			speed,
			minSpeed,
			maxSpeed,
		)
	}
	return nil
}

func normalizeLanguage(tag string) string {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return ""
	}
	if i := strings.IndexAny(tag, "-_"); i >= 0 {
		tag = tag[:i]
	}
	return strings.ToLower(tag)
}
