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

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/engines"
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
	maxErrorSnippet  = 4096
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

// WithTimeout caps the whole synthesis request.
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

	resp, err := s.client.Do(httpReq)
	if err != nil {
		return ports.AudioClip{}, requestError("openai tts: synthesize", ctx, err)
	}
	if resp.StatusCode != http.StatusOK {
		return ports.AudioClip{}, mapStatusError(resp)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return ports.AudioClip{}, requestError("openai tts: read response", ctx, err)
	}
	clip, err := audio.DecodeWAV(data)
	if err != nil {
		return ports.AudioClip{}, fmt.Errorf(
			"%w: openai tts: decode wav: %w",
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
		WithHTTPClient(orDefault(cfg.HTTPClient)),
		WithLogger(orDefaultLogger(cfg.Logger)),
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
