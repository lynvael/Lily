// Package omnivoice implements the voice Synthesizer port against the local
// omnivoice.cpp TTS server (POST {endpoint}/v1/audio/speech, WAV only).
package omnivoice

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/voice/ports"
)

// EngineID is the registration id of this adapter.
const EngineID = engines.EngineID("omnivoice")

const (
	defaultInstructions = "mita"
	defaultLanguage     = "ru"
	defaultVoice        = "mita"
	supportedFormat     = "wav"
	minSpeed            = 0.25
	maxSpeed            = 4.0
	maxDurationSeconds  = 300
	maxResponseBytes    = 64 << 20
	maxErrorSnippet     = 4096
)

// soundTags are the inline nonverbal sound tags supported by omnivoice.
var soundTags = []string{
	"[laughter]",
	"[sigh]",
	"[confirmation-en]",
	"[question-en]",
	"[question-ah]",
	"[question-oh]",
	"[question-ei]",
	"[question-yi]",
	"[surprise-ah]",
	"[surprise-oh]",
	"[surprise-wa]",
	"[surprise-yo]",
	"[dissatisfaction-hnn]",
}

// Config carries profile-derived settings for one TTS instance.
type Config struct {
	Endpoint string
	Secret   string
	Params   Params
}

// Params are the engine-specific settings from engines.Profile.Params.
// Pointer fields distinguish "not set" (server default) from explicit values.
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
	Denoise          *bool    `json:"denoise,omitempty"`
	PreprocessPrompt *bool    `json:"preprocess_prompt,omitempty"`
	ChunkDuration    *float64 `json:"chunk_duration,omitempty"`
	ChunkThreshold   *float64 `json:"chunk_threshold,omitempty"`
	Duration         *float64 `json:"duration,omitempty"`
}

type config struct {
	httpClient *http.Client
	logger     *slog.Logger
	timeout    time.Duration
}

// Option configures a Synthesizer.
type Option func(*config)

func WithHTTPClient(client *http.Client) Option {
	return func(c *config) { c.httpClient = client }
}

func WithLogger(logger *slog.Logger) Option {
	return func(c *config) { c.logger = logger }
}

// WithTimeout caps the whole synthesis request.
func WithTimeout(d time.Duration) Option {
	return func(c *config) { c.timeout = d }
}

// Synthesizer is a ports.Synthesizer over an omnivoice server.
type Synthesizer struct {
	cfg    Config
	client *http.Client
	logger *slog.Logger
}

var _ ports.Synthesizer = (*Synthesizer)(nil)

func New(cfg Config, opts ...Option) (*Synthesizer, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, fmt.Errorf("%w: omnivoice: empty endpoint", ports.ErrInvalidRequest)
	}
	params, err := normalizeParams(cfg.Params)
	if err != nil {
		return nil, err
	}
	cfg.Params = params

	c := config{
		httpClient: &http.Client{},
		logger:     slog.Default(),
	}
	for _, opt := range opts {
		opt(&c)
	}
	if c.httpClient == nil {
		c.httpClient = &http.Client{}
	}
	c.httpClient = withTimeout(c.httpClient, c.timeout)
	return &Synthesizer{cfg: cfg, client: c.httpClient, logger: c.logger}, nil
}

// withTimeout returns a copy of client with Timeout set, preserving its
// Transport, CheckRedirect, Jar and other fields without mutating the caller's
// client.
func withTimeout(client *http.Client, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		return client
	}
	clone := *client
	clone.Timeout = timeout
	return &clone
}

// Synthesize requests a WAV synthesis and decodes it into mono PCM.
func (s *Synthesizer) Synthesize(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
	if strings.TrimSpace(req.Text) == "" {
		return ports.AudioClip{}, fmt.Errorf("%w: omnivoice: empty text", ports.ErrInvalidRequest)
	}
	if err := validateSpeed(req.Speed); err != nil {
		return ports.AudioClip{}, err
	}

	body, err := buildRequestBody(s.cfg.Params, req)
	if err != nil {
		return ports.AudioClip{}, err
	}

	url := strings.TrimRight(s.cfg.Endpoint, "/") + "/v1/audio/speech"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return ports.AudioClip{}, fmt.Errorf("%w: omnivoice: new request: %w", ports.ErrInvalidRequest, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "audio/wav")
	if s.cfg.Secret != "" {
		httpReq.Header.Set("Authorization", "Bearer "+s.cfg.Secret)
	}

	resp, err := s.client.Do(httpReq)
	if err != nil {
		return ports.AudioClip{}, requestError("omnivoice: synthesize", ctx, err)
	}
	if resp.StatusCode != http.StatusOK {
		return ports.AudioClip{}, mapStatusError(resp)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return ports.AudioClip{}, requestError("omnivoice: read response", ctx, err)
	}
	clip, err := audio.DecodeWAV(data)
	if err != nil {
		return ports.AudioClip{}, fmt.Errorf(
			"%w: omnivoice: decode wav: %w",
			ports.ErrProviderUnavailable,
			err,
		)
	}
	return ports.AudioClip{Samples: clip.Samples, SampleRate: clip.SampleRate, Channels: 1}, nil
}

// Close is idempotent; the adapter holds no long-lived resources.
func (s *Synthesizer) Close() error {
	return nil
}

// TTSDescriptor describes the engine for the TTS registry.
func TTSDescriptor() engines.Descriptor {
	return engines.Descriptor{
		EngineID:    EngineID,
		Type:        engines.EngineTTS,
		DisplayName: "OmniVoice",
		Description: "Local omnivoice.cpp TTS server (/v1/audio/speech, WAV only)",
		Capabilities: engines.Capabilities{
			Streaming: false,
			Languages: []string{defaultLanguage},
			Voices:    []string{},
			Formats:   []string{supportedFormat},
			SoundTags: slices.Clone(soundTags),
		},
		Params: paramSpecs(),
	}
}

// NewSynthesizer is the engines.Factory[ports.Synthesizer] entry point.
func NewSynthesizer(_ context.Context, cfg engines.BuildConfig) (ports.Synthesizer, error) {
	params, err := parseParams(cfg.Profile.Params)
	if err != nil {
		return nil, err
	}
	synthesizer, err := New(
		Config{
			Endpoint: cfg.Profile.Endpoint,
			Secret:   cfg.Secret,
			Params:   params,
		},
		WithHTTPClient(orDefault(cfg.HTTPClient)),
		WithLogger(orDefaultLogger(cfg.Logger)),
	)
	if err != nil {
		return nil, err
	}
	return synthesizer, nil
}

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
	Denoise          *bool    `json:"denoise,omitempty"`
	PreprocessPrompt *bool    `json:"preprocess_prompt,omitempty"`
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
	dto := speechRequest{
		Input:            req.Text,
		Language:         language,
		Instructions:     params.Instructions,
		Voice:            voice,
		Seed:             params.Seed,
		ResponseFormat:   params.ResponseFormat,
		Speed:            req.Speed,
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

	format := strings.ToLower(strings.TrimSpace(params.ResponseFormat))
	if format == "" {
		format = supportedFormat
	}
	if format != supportedFormat {
		return Params{}, fmt.Errorf(
			"%w: omnivoice: response_format %q is not supported, only %q",
			ports.ErrUnsupportedCapability,
			params.ResponseFormat,
			supportedFormat,
		)
	}
	params.ResponseFormat = format

	params.Voice = strings.TrimSpace(params.Voice)
	if params.Voice == "" {
		params.Voice = defaultVoice
	}

	if params.NumStep == nil && params.Steps != nil {
		params.NumStep = params.Steps
	}
	params.Steps = nil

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

func requestError(op string, ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("%s: %w", op, ctxErr)
	}
	return fmt.Errorf("%s: %w: %w", op, ports.ErrProviderUnavailable, err)
}

func mapStatusError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorSnippet))
	_ = resp.Body.Close()
	snippet := strings.TrimSpace(string(body))

	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: status %d: %s", ports.ErrProviderUnauthorized, resp.StatusCode, snippet)
	case resp.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("%w: status %d: %s", ports.ErrRateLimited, resp.StatusCode, snippet)
	case resp.StatusCode >= http.StatusInternalServerError:
		return fmt.Errorf("%w: status %d: %s", ports.ErrProviderUnavailable, resp.StatusCode, snippet)
	default:
		return fmt.Errorf("%w: status %d: %s", ports.ErrInvalidRequest, resp.StatusCode, snippet)
	}
}

func orDefault(client *http.Client) *http.Client {
	if client == nil {
		return &http.Client{}
	}
	return client
}

func orDefaultLogger(logger *slog.Logger) *slog.Logger {
	if logger == nil {
		return slog.Default()
	}
	return logger
}
