package omnivoice

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lynvael/Lily/internal/voice/ports"
)

type speechRequest struct {
	Input            string   `json:"input"`
	Language         string   `json:"language,omitempty"`
	Instructions     string   `json:"instructions,omitempty"`
	Voice            string   `json:"voice,omitempty"`
	Seed             *int64   `json:"seed,omitempty"`
	ResponseFormat   string   `json:"response_format,omitempty"`
	Speed            float64  `json:"speed,omitempty"`
	Duration         *float64 `json:"duration,omitempty"`
	NumStep          *int     `json:"num_step,omitempty"`
	GuidanceScale    *float64 `json:"guidance_scale,omitempty"`
	TShift           *float64 `json:"t_shift,omitempty"`
	Denoise          bool     `json:"denoise"`
	PreprocessPrompt bool     `json:"preprocess_prompt"`
	ChunkDuration    *float64 `json:"chunk_duration,omitempty"`
	ChunkThreshold   *float64 `json:"chunk_threshold,omitempty"`
}

func buildRequestBody(params Params, req ports.SynthesizeRequest) ([]byte, error) {
	language := normalizeLanguage(req.Language)
	if language == "" {
		language = params.Language
	}
	voice := strings.TrimSpace(req.Voice)
	if voice == "" {
		voice = params.Voice
	}
	speed := req.Speed
	if speed == 0 && params.Speed != nil {
		speed = *params.Speed
	}
	if err := validateSpeed(speed); err != nil {
		return nil, err
	}
	dto := speechRequest{
		Input:            req.Text,
		Language:         language,
		Instructions:     params.Instructions,
		Voice:            voice,
		Seed:             params.Seed,
		ResponseFormat:   responseFormatOrDefault(params.ResponseFormat),
		Speed:            speed,
		Duration:         params.Duration,
		NumStep:          params.NumStep,
		GuidanceScale:    params.GuidanceScale,
		TShift:           params.TShift,
		Denoise:          params.Denoise,
		PreprocessPrompt: params.PreprocessPrompt,
		ChunkDuration:    params.ChunkDuration,
		ChunkThreshold:   params.ChunkThreshold,
	}
	data, err := json.Marshal(dto)
	if err != nil {
		return nil, fmt.Errorf("omnivoice: encode request: %w", err)
	}
	return data, nil
}

func acceptForFormat(format string) string {
	if format == formatWAV {
		return "audio/wav"
	}
	return "audio/pcm"
}
