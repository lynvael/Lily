// Package omnivoice implements the voice Synthesizer and StreamingSynthesizer
// ports against the local omnivoice.cpp TTS server (POST {endpoint}/v1/audio/speech,
// streaming PCM and one-shot WAV).
package omnivoice

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/httpx"
	"github.com/lynvael/Lily/internal/voice/ports"
)

// EngineID is the registration id of this adapter.
const EngineID = engines.EngineID("omnivoice")

var statusErrors = httpx.StatusErrors{
	InvalidRequest:      ports.ErrInvalidRequest,
	Unauthorized:        ports.ErrProviderUnauthorized,
	RateLimited:         ports.ErrRateLimited,
	ProviderUnavailable: ports.ErrProviderUnavailable,
}

const (
	defaultInstructions = "mita"
	defaultLanguage     = "ru"
	defaultFormat       = "pcm"
	formatPCM           = "pcm"
	formatWAV           = "wav"
	pcmSampleRate       = 24000
	minSpeed            = 0.25
	maxSpeed            = 4.0
	maxDurationSeconds  = 300
	maxResponseBytes    = 64 << 20
	streamReadBuffer    = 8 << 10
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

type config struct {
	httpClient        *http.Client
	logger            *slog.Logger
	timeout           time.Duration
	streamTimeout     time.Duration
	streamIdleTimeout time.Duration
}

// Option configures a Synthesizer.
type Option func(*config)

func WithHTTPClient(client *http.Client) Option {
	return func(c *config) { c.httpClient = client }
}

func WithLogger(logger *slog.Logger) Option {
	return func(c *config) { c.logger = logger }
}

// WithTimeout caps one-shot requests (default 180 s; 0 disables). A positive
// value also bounds the whole streamed body; the default adds no cap to
// streaming PCM, which uses the stream idle timeout instead.
func WithTimeout(d time.Duration) Option {
	return func(c *config) {
		c.timeout = d
		c.streamTimeout = max(d, 0)
	}
}

// WithStreamIdleTimeout bounds the gap between streaming PCM body reads
// (default 60 s; a non-positive value disables the idle timeout).
func WithStreamIdleTimeout(d time.Duration) Option {
	return func(c *config) { c.streamIdleTimeout = d }
}

// Synthesizer is a ports.Synthesizer over an omnivoice server.
type Synthesizer struct {
	cfg               Config
	client            *http.Client
	streamClient      *http.Client
	streamIdleTimeout time.Duration
	logger            *slog.Logger
}

var (
	_ ports.Synthesizer          = (*Synthesizer)(nil)
	_ ports.StreamingSynthesizer = (*Synthesizer)(nil)
)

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
		httpClient:        &http.Client{},
		logger:            slog.Default(),
		timeout:           httpx.DefaultRequestTimeout,
		streamIdleTimeout: httpx.DefaultStreamIdleTimeout,
	}
	for _, opt := range opts {
		opt(&c)
	}
	c.logger = httpx.OrDefaultLogger(c.logger)
	// streamClient inherits a caller-supplied client's own Timeout; the
	// default client has Timeout 0, so streaming PCM has no whole-body cap
	// unless WithTimeout or the caller caps the request.
	return &Synthesizer{
		cfg:               cfg,
		client:            httpx.ClientWithTimeout(c.httpClient, c.timeout),
		streamClient:      httpx.ClientWithTimeout(c.httpClient, c.streamTimeout),
		streamIdleTimeout: c.streamIdleTimeout,
		logger:            c.logger,
	}, nil
}

// Synthesize requests one-shot synthesis: PCM s16le 24 kHz mono is decoded
// as raw samples, WAV is decoded with the WAV reader.
func (s *Synthesizer) Synthesize(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
	if strings.TrimSpace(req.Text) == "" {
		return ports.AudioClip{}, fmt.Errorf("%w: omnivoice: empty text", ports.ErrInvalidRequest)
	}
	if err := validateSpeed(req.Speed); err != nil {
		return ports.AudioClip{}, err
	}
	format, err := resolveFormat(s.cfg.Params.ResponseFormat)
	if err != nil {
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
	httpReq.Header.Set("Accept", acceptForFormat(format))
	if s.cfg.Secret != "" {
		httpReq.Header.Set("Authorization", "Bearer "+s.cfg.Secret)
	}

	started := time.Now()
	s.logger.DebugContext(ctx, "omnivoice: synthesize request",
		"format", format,
		"text_len", utf8.RuneCountInString(req.Text),
	)
	resp, err := s.client.Do(httpReq)
	latency := time.Since(started)
	if err != nil {
		s.logger.DebugContext(ctx, "omnivoice: synthesize request failed",
			"format", format,
			"latency_ms", latency.Milliseconds(),
			"error", httpx.RedactSecret(err.Error(), s.cfg.Secret),
		)
		return ports.AudioClip{}, httpx.RequestError(
			"omnivoice: synthesize",
			ctx,
			ports.ErrProviderUnavailable,
			err,
		)
	}
	if resp.StatusCode != http.StatusOK {
		s.logger.DebugContext(ctx, "omnivoice: synthesize rejected",
			"format", format,
			"status", resp.StatusCode,
			"latency_ms", latency.Milliseconds(),
		)
		return ports.AudioClip{}, httpx.StatusError(
			resp.StatusCode,
			httpx.ErrorSnippet(resp, s.cfg.Secret),
			statusErrors,
		)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		s.logger.DebugContext(ctx, "omnivoice: synthesize read failed",
			"format", format,
			"latency_ms", time.Since(started).Milliseconds(),
			"error", httpx.RedactSecret(err.Error(), s.cfg.Secret),
		)
		return ports.AudioClip{}, httpx.RequestError(
			"omnivoice: read response",
			ctx,
			ports.ErrProviderUnavailable,
			err,
		)
	}
	if len(data) > maxResponseBytes {
		return ports.AudioClip{}, fmt.Errorf(
			"%w: omnivoice: response exceeds %d bytes",
			ports.ErrProviderUnavailable,
			maxResponseBytes,
		)
	}
	var clip ports.AudioClip
	if format == formatPCM {
		samples, err := decodePCM16Mono(data)
		if err != nil {
			return ports.AudioClip{}, err
		}
		clip = ports.AudioClip{Samples: samples, SampleRate: pcmSampleRate, Channels: 1}
	} else {
		decoded, err := audio.DecodeWAV(data)
		if err != nil {
			return ports.AudioClip{}, fmt.Errorf(
				"%w: omnivoice: decode wav: %w",
				ports.ErrProviderUnavailable,
				err,
			)
		}
		clip = ports.AudioClip{Samples: decoded.Samples, SampleRate: decoded.SampleRate, Channels: 1}
	}
	s.logger.DebugContext(ctx, "omnivoice: synthesize complete",
		"format", format,
		"status", resp.StatusCode,
		"latency_ms", time.Since(started).Milliseconds(),
		"samples", len(clip.Samples),
		"sample_rate", clip.SampleRate,
	)
	return clip, nil
}

// SynthesizeStream streams PCM chunks while the server generates them. WAV
// has no streaming wire format, so it falls back to one Synthesize call
// wrapped as a single-chunk stream.
func (s *Synthesizer) SynthesizeStream(
	ctx context.Context,
	req ports.SynthesizeRequest,
) (ports.AudioClipStream, error) {
	if strings.TrimSpace(req.Text) == "" {
		return nil, fmt.Errorf("%w: omnivoice: empty text", ports.ErrInvalidRequest)
	}
	if err := validateSpeed(req.Speed); err != nil {
		return nil, err
	}
	format, err := resolveFormat(s.cfg.Params.ResponseFormat)
	if err != nil {
		return nil, err
	}
	if format == formatWAV {
		clip, err := s.Synthesize(ctx, req)
		if err != nil {
			return nil, err
		}
		return newClipStream(clip), nil
	}
	return s.synthesizePCMStream(ctx, req)
}

func (s *Synthesizer) synthesizePCMStream(
	ctx context.Context,
	req ports.SynthesizeRequest,
) (ports.AudioClipStream, error) {
	params := s.cfg.Params
	params.ResponseFormat = formatPCM
	body, err := buildRequestBody(params, req)
	if err != nil {
		return nil, err
	}

	streamCtx, cancel := context.WithCancel(ctx)
	url := strings.TrimRight(s.cfg.Endpoint, "/") + "/v1/audio/speech"
	httpReq, err := http.NewRequestWithContext(streamCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		cancel()
		return nil, fmt.Errorf("%w: omnivoice: new request: %w", ports.ErrInvalidRequest, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "audio/pcm")
	if s.cfg.Secret != "" {
		httpReq.Header.Set("Authorization", "Bearer "+s.cfg.Secret)
	}

	started := time.Now()
	s.logger.DebugContext(ctx, "omnivoice: stream request",
		"format", formatPCM,
		"text_len", utf8.RuneCountInString(req.Text),
	)
	resp, err := s.streamClient.Do(httpReq) //nolint:bodyclose // error bodies close in httpx.ErrorSnippet; success body is owned by the returned stream
	latency := time.Since(started)
	if err != nil {
		cancel()
		s.logger.DebugContext(ctx, "omnivoice: stream request failed",
			"format", formatPCM,
			"latency_ms", latency.Milliseconds(),
			"error", httpx.RedactSecret(err.Error(), s.cfg.Secret),
		)
		return nil, httpx.RequestError(
			"omnivoice: synthesize stream",
			ctx,
			ports.ErrProviderUnavailable,
			err,
		)
	}
	if resp.StatusCode != http.StatusOK {
		s.logger.DebugContext(ctx, "omnivoice: stream rejected",
			"format", formatPCM,
			"status", resp.StatusCode,
			"latency_ms", latency.Milliseconds(),
		)
		statusErr := httpx.StatusError(
			resp.StatusCode,
			httpx.ErrorSnippet(resp, s.cfg.Secret),
			statusErrors,
		)
		cancel()
		return nil, statusErr
	}
	s.logger.DebugContext(ctx, "omnivoice: stream opened",
		"format", formatPCM,
		"status", resp.StatusCode,
		"latency_ms", latency.Milliseconds(),
	)
	streamBody := httpx.NewIdleTimeoutReader(ctx, resp.Body, cancel, s.streamIdleTimeout)
	return newPCMStream(ctx, cancel, streamBody), nil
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
		Description: "Local omnivoice.cpp TTS server (/v1/audio/speech, streaming or one-shot PCM and one-shot WAV)",
		Capabilities: engines.Capabilities{
			Streaming:   true,
			Languages:   []string{defaultLanguage},
			Voices:      []string{},
			Formats:     []string{formatPCM, formatWAV},
			SampleRates: []int{pcmSampleRate},
			SoundTags:   slices.Clone(soundTags),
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
		WithHTTPClient(httpx.OrDefaultClient(cfg.HTTPClient)),
		WithLogger(httpx.OrDefaultLogger(cfg.Logger)),
	)
	if err != nil {
		return nil, err
	}
	return synthesizer, nil
}
