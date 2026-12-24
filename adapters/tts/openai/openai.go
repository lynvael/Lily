// Package openai implements the voice Synthesizer port against
// OpenAI-compatible /audio/speech servers.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/httpx"
	"github.com/lynvael/Lily/internal/voice/ports"
)

// EngineID is the registration id of this adapter.
const EngineID = engines.EngineID("openai")

const (
	defaultVoice     = "alloy"
	responseFormat   = "wav"
	minSpeed         = 0.25
	maxSpeed         = 4.0
	maxResponseBytes = 64 << 20
)

// Config carries profile-derived settings for one TTS instance.
type Config struct {
	Endpoint string
	Model    string
	Secret   string
	Params   Params
}

// Params are the engine-specific settings from engines.Profile.Params.
type Params struct {
	Voice        string `json:"voice,omitempty"`
	Instructions string `json:"instructions,omitempty"`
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

// WithTimeout caps the whole synthesis request (default 180 s; 0 disables).
func WithTimeout(d time.Duration) Option {
	return func(c *config) { c.timeout = d }
}

// Synthesizer is a ports.Synthesizer over an OpenAI-compatible endpoint.
type Synthesizer struct {
	cfg    Config
	client *http.Client
	logger *slog.Logger
}

var _ ports.Synthesizer = (*Synthesizer)(nil)

func New(cfg Config, opts ...Option) (*Synthesizer, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, fmt.Errorf("%w: openai tts: empty endpoint", ports.ErrInvalidRequest)
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, fmt.Errorf("%w: openai tts: empty model", ports.ErrInvalidRequest)
	}
	cfg.Params.Voice = strings.TrimSpace(cfg.Params.Voice)
	if cfg.Params.Voice == "" {
		cfg.Params.Voice = defaultVoice
	}
	cfg.Params.Instructions = strings.TrimSpace(cfg.Params.Instructions)

	c := config{
		httpClient: &http.Client{},
		logger:     slog.Default(),
		timeout:    httpx.DefaultRequestTimeout,
	}
	for _, opt := range opts {
		opt(&c)
	}
	c.httpClient = httpx.ClientWithTimeout(c.httpClient, c.timeout)
	c.logger = httpx.OrDefaultLogger(c.logger)
	return &Synthesizer{cfg: cfg, client: c.httpClient, logger: c.logger}, nil
}

// Synthesize requests a WAV synthesis and decodes it into mono PCM.
func (s *Synthesizer) Synthesize(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
	if strings.TrimSpace(req.Text) == "" {
		return ports.AudioClip{}, fmt.Errorf("%w: openai tts: empty text", ports.ErrInvalidRequest)
	}
	if err := validateSpeed(req.Speed); err != nil {
		return ports.AudioClip{}, err
	}

	body, err := buildRequestBody(s.cfg, req)
	if err != nil {
		return ports.AudioClip{}, err
	}

	url := strings.TrimRight(s.cfg.Endpoint, "/") + "/audio/speech"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return ports.AudioClip{}, fmt.Errorf("%w: openai tts: new request: %w", ports.ErrInvalidRequest, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "audio/wav")
	if s.cfg.Secret != "" {
		httpReq.Header.Set("Authorization", "Bearer "+s.cfg.Secret)
	}

	started := time.Now()
	s.logger.DebugContext(ctx, "openai tts: synthesize request",
		"model", s.cfg.Model,
		"text_len", utf8.RuneCountInString(req.Text),
		"speed", req.Speed,
	)
	resp, err := s.client.Do(httpReq)
	latency := time.Since(started)
	if err != nil {
		s.logger.DebugContext(ctx, "openai tts: synthesize request failed",
			"model", s.cfg.Model,
			"latency_ms", latency.Milliseconds(),
			"error", httpx.RedactSecret(err.Error(), s.cfg.Secret),
		)
		return ports.AudioClip{}, httpx.RequestError(
			"openai tts: synthesize",
			ctx,
			ports.ErrProviderUnavailable,
			err,
		)
	}
	if resp.StatusCode != http.StatusOK {
		s.logger.DebugContext(ctx, "openai tts: synthesize rejected",
			"model", s.cfg.Model,
			"status", resp.StatusCode,
			"latency_ms", latency.Milliseconds(),
		)
		return ports.AudioClip{}, mapStatusError(resp, s.cfg.Secret)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		s.logger.DebugContext(ctx, "openai tts: synthesize read failed",
			"model", s.cfg.Model,
			"latency_ms", time.Since(started).Milliseconds(),
			"error", httpx.RedactSecret(err.Error(), s.cfg.Secret),
		)
		return ports.AudioClip{}, httpx.RequestError(
			"openai tts: read response",
			ctx,
			ports.ErrProviderUnavailable,
			err,
		)
	}
	if len(data) > maxResponseBytes {
		return ports.AudioClip{}, fmt.Errorf(
			"%w: openai tts: response exceeds %d bytes",
			ports.ErrProviderUnavailable,
			maxResponseBytes,
		)
	}
	clip, err := audio.DecodeWAV(data)
	if err != nil {
		return ports.AudioClip{}, fmt.Errorf(
			"%w: openai tts: decode wav: %w",
			ports.ErrProviderUnavailable,
			err,
		)
	}
	s.logger.DebugContext(ctx, "openai tts: synthesize complete",
		"model", s.cfg.Model,
		"status", resp.StatusCode,
		"latency_ms", time.Since(started).Milliseconds(),
		"samples", len(clip.Samples),
		"sample_rate", clip.SampleRate,
	)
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
		DisplayName: "OpenAI-compatible TTS",
		Description: "OpenAI-compatible speech synthesis (/audio/speech, WAV)",
		Capabilities: engines.Capabilities{
			Streaming: false,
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
			Model:    cfg.Profile.Model,
			Secret:   cfg.Secret,
			Params:   params,
		},
		WithHTTPClient(httpx.OrDefaultClient(cfg.HTTPClient)),
		WithLogger(httpx.OrDefaultLogger(cfg.Logger)),
	)
	if err != nil {
		return nil, err
	}
	return synthesizer, nil
}

type speechRequest struct {
	Model          string  `json:"model"`
	Input          string  `json:"input"`
	Voice          string  `json:"voice"`
	ResponseFormat string  `json:"response_format"`
	Instructions   string  `json:"instructions,omitempty"`
	Speed          float64 `json:"speed,omitempty"`
}

func buildRequestBody(cfg Config, req ports.SynthesizeRequest) ([]byte, error) {
	voice := strings.TrimSpace(req.Voice)
	if voice == "" {
		voice = cfg.Params.Voice
	}
	dto := speechRequest{
		Model:          cfg.Model,
		Input:          req.Text,
		Voice:          voice,
		ResponseFormat: responseFormat,
		Instructions:   cfg.Params.Instructions,
		Speed:          req.Speed,
	}
	data, err := json.Marshal(dto)
	if err != nil {
		return nil, fmt.Errorf("openai tts: encode request: %w", err)
	}
	return data, nil
}

func validateSpeed(speed float64) error {
	if speed == 0 {
		return nil
	}
	if math.IsNaN(speed) || speed < minSpeed || speed > maxSpeed {
		return fmt.Errorf(
			"%w: openai tts: speed %v outside [%v, %v]",
			ports.ErrInvalidRequest,
			speed,
			minSpeed,
			maxSpeed,
		)
	}
	return nil
}

func parseParams(raw json.RawMessage) (Params, error) {
	var params Params
	if len(bytes.TrimSpace(raw)) == 0 {
		return params, nil
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return Params{}, fmt.Errorf("%w: openai tts: profile params: %w", ports.ErrInvalidRequest, err)
	}
	return params, nil
}

func mapStatusError(resp *http.Response, secret string) error {
	snippet := httpx.ErrorSnippet(resp, secret)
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
