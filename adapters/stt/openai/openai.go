// Package openai implements the voice Transcriber port against
// OpenAI-compatible /audio/transcriptions servers.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/textproto"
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
	requiredSampleRate = 16000
	responseFormat     = "json"
	audioFilename      = "audio.wav"
	maxResponseBytes   = 1 << 20
)

// Config carries profile-derived settings for one STT instance.
type Config struct {
	Endpoint string
	Model    string
	Secret   string
	Params   Params
}

// Params are the engine-specific settings from engines.Profile.Params.
type Params struct {
	Language string `json:"language,omitempty"` // optional BCP-47 tag; empty = auto/not sent
}

type config struct {
	httpClient *http.Client
	logger     *slog.Logger
	timeout    time.Duration
}

// Option configures a Transcriber.
type Option func(*config)

func WithHTTPClient(client *http.Client) Option {
	return func(c *config) { c.httpClient = client }
}

func WithLogger(logger *slog.Logger) Option {
	return func(c *config) { c.logger = logger }
}

// WithTimeout caps the whole transcription request (default 180 s; 0 disables).
func WithTimeout(d time.Duration) Option {
	return func(c *config) { c.timeout = d }
}

// Transcriber is a ports.Transcriber over an OpenAI-compatible endpoint.
type Transcriber struct {
	cfg    Config
	client *http.Client
	logger *slog.Logger
}

var _ ports.Transcriber = (*Transcriber)(nil)

func New(cfg Config, opts ...Option) (*Transcriber, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, fmt.Errorf("%w: openai stt: empty endpoint", ports.ErrInvalidRequest)
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, fmt.Errorf("%w: openai stt: empty model", ports.ErrInvalidRequest)
	}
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
	return &Transcriber{cfg: cfg, client: c.httpClient, logger: c.logger}, nil
}

// Transcribe posts the audio segment as a 16 kHz mono WAV multipart file.
func (t *Transcriber) Transcribe(ctx context.Context, req ports.TranscribeRequest) (ports.Transcript, error) {
	if len(req.Audio.Samples) == 0 {
		return ports.Transcript{}, fmt.Errorf("%w: openai stt: empty audio", ports.ErrInvalidRequest)
	}
	if req.Audio.SampleRate != requiredSampleRate {
		return ports.Transcript{}, fmt.Errorf(
			"%w: openai stt: sample rate %d, want %d",
			ports.ErrInvalidRequest,
			req.Audio.SampleRate,
			requiredSampleRate,
		)
	}

	body, contentType, err := buildMultipart(req, t.cfg)
	if err != nil {
		return ports.Transcript{}, err
	}

	url := strings.TrimRight(t.cfg.Endpoint, "/") + "/audio/transcriptions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return ports.Transcript{}, fmt.Errorf("%w: openai stt: new request: %w", ports.ErrInvalidRequest, err)
	}
	httpReq.Header.Set("Content-Type", contentType)
	httpReq.Header.Set("Accept", "application/json")
	if t.cfg.Secret != "" {
		httpReq.Header.Set("Authorization", "Bearer "+t.cfg.Secret)
	}

	started := time.Now()
	t.logger.DebugContext(ctx, "openai stt: transcribe request",
		"model", t.cfg.Model,
		"sample_rate", req.Audio.SampleRate,
		"samples", len(req.Audio.Samples),
	)
	resp, err := t.client.Do(httpReq)
	latency := time.Since(started)
	if err != nil {
		t.logger.DebugContext(ctx, "openai stt: transcribe request failed",
			"model", t.cfg.Model,
			"latency_ms", latency.Milliseconds(),
			"error", httpx.RedactSecret(err.Error(), t.cfg.Secret),
		)
		return ports.Transcript{}, httpx.RequestError("openai stt: transcribe", ctx, ports.ErrProviderUnavailable, err)
	}
	if resp.StatusCode != http.StatusOK {
		t.logger.DebugContext(ctx, "openai stt: transcribe rejected",
			"model", t.cfg.Model,
			"status", resp.StatusCode,
			"latency_ms", latency.Milliseconds(),
		)
		return ports.Transcript{}, mapStatusError(resp, t.cfg.Secret)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return ports.Transcript{}, httpx.RequestError("openai stt: read response", ctx, ports.ErrProviderUnavailable, err)
	}
	if len(data) > maxResponseBytes {
		return ports.Transcript{}, fmt.Errorf(
			"%w: openai stt: response exceeds %d bytes",
			ports.ErrProviderUnavailable,
			maxResponseBytes,
		)
	}
	var dto transcriptionDTO
	if err := json.Unmarshal(data, &dto); err != nil {
		return ports.Transcript{}, fmt.Errorf(
			"%w: openai stt: decode response: %w",
			ports.ErrProviderUnavailable,
			err,
		)
	}
	text := strings.TrimSpace(dto.Text)
	t.logger.DebugContext(ctx, "openai stt: transcribe complete",
		"model", t.cfg.Model,
		"status", resp.StatusCode,
		"latency_ms", time.Since(started).Milliseconds(),
		"text_len", utf8.RuneCountInString(text),
	)
	return ports.Transcript{Text: text, Language: ""}, nil
}

// Close is idempotent; the adapter holds no long-lived resources.
func (t *Transcriber) Close() error {
	return nil
}

// STTDescriptor describes the engine for the STT registry.
func STTDescriptor() engines.Descriptor {
	return engines.Descriptor{
		EngineID:    EngineID,
		Type:        engines.EngineSTT,
		DisplayName: "OpenAI-compatible STT",
		Description: "OpenAI-compatible audio transcriptions (/audio/transcriptions)",
		Capabilities: engines.Capabilities{
			Streaming: false,
		},
		Params: paramSpecs(),
	}
}

// NewTranscriber is the engines.Factory[ports.Transcriber] entry point.
func NewTranscriber(_ context.Context, cfg engines.BuildConfig) (ports.Transcriber, error) {
	params, err := parseParams(cfg.Profile.Params)
	if err != nil {
		return nil, err
	}
	transcriber, err := New(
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
	return transcriber, nil
}

type transcriptionDTO struct {
	Text string `json:"text"`
}

type formField struct {
	name  string
	value string
}

func buildMultipart(req ports.TranscribeRequest, cfg Config) ([]byte, string, error) {
	wav, err := audio.EncodeWAVPCM16(req.Audio.Samples, req.Audio.SampleRate)
	if err != nil {
		return nil, "", fmt.Errorf("%w: openai stt: encode wav: %w", ports.ErrInvalidRequest, err)
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, audioFilename))
	header.Set("Content-Type", "audio/wav")
	part, err := writer.CreatePart(header)
	if err != nil {
		return nil, "", fmt.Errorf("openai stt: build multipart: %w", err)
	}
	if _, err := part.Write(wav); err != nil {
		return nil, "", fmt.Errorf("openai stt: build multipart: %w", err)
	}

	fields := []formField{
		{name: "model", value: cfg.Model},
		{name: "response_format", value: responseFormat},
	}
	if language := resolveLanguage(req.Language, cfg.Params.Language); language != "" {
		fields = append(fields, formField{name: "language", value: language})
	}
	if prompt := strings.TrimSpace(req.Prompt); prompt != "" {
		fields = append(fields, formField{name: "prompt", value: prompt})
	}
	for _, field := range fields {
		if err := writer.WriteField(field.name, field.value); err != nil {
			return nil, "", fmt.Errorf("openai stt: build multipart: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", fmt.Errorf("openai stt: build multipart: %w", err)
	}
	return body.Bytes(), writer.FormDataContentType(), nil
}

func resolveLanguage(request, configured string) string {
	if code := normalizeLanguage(request); code != "" {
		return code
	}
	return normalizeLanguage(configured)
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
		return Params{}, fmt.Errorf("%w: openai stt: profile params: %w", ports.ErrInvalidRequest, err)
	}
	params.Language = strings.TrimSpace(params.Language)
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
