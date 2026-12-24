// Package omnivoice implements the voice Synthesizer and StreamingSynthesizer
// ports against the local omnivoice.cpp TTS server (POST {endpoint}/v1/audio/speech,
// streaming PCM and one-shot WAV).
package omnivoice

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/httpx"
	"github.com/lynvael/Lily/internal/voice/ports"
)

// EngineID is the registration id of this adapter.
const EngineID = engines.EngineID("omnivoice")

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
		return ports.AudioClip{}, mapStatusError(resp, s.cfg.Secret)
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
	resp, err := s.streamClient.Do(httpReq)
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
		statusErr := mapStatusError(resp, s.cfg.Secret)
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

func acceptForFormat(format string) string {
	if format == formatWAV {
		return "audio/wav"
	}
	return "audio/pcm"
}

func decodePCM16Mono(data []byte) ([]float32, error) {
	if len(data)%2 != 0 {
		return nil, fmt.Errorf(
			"%w: omnivoice: odd pcm payload length %d",
			ports.ErrProviderUnavailable,
			len(data),
		)
	}
	return pcmBytesToSamples(data), nil
}

func pcmBytesToSamples(data []byte) []float32 {
	samples := make([]float32, len(data)/2)
	for i := range samples {
		value := int16(binary.LittleEndian.Uint16(data[2*i : 2*i+2]))
		samples[i] = float32(value) / 32768
	}
	return samples
}

type pcmStream struct {
	ctx        context.Context
	cancel     context.CancelFunc
	body       io.ReadCloser
	closed     atomic.Bool
	closeOnce  sync.Once
	buf        []byte
	pending    byte
	hasPending bool
	eof        bool
}

var _ ports.AudioClipStream = (*pcmStream)(nil)

func newPCMStream(ctx context.Context, cancel context.CancelFunc, body io.ReadCloser) *pcmStream {
	return &pcmStream{
		ctx:    ctx,
		cancel: cancel,
		body:   body,
		buf:    make([]byte, streamReadBuffer),
	}
}

// Recv returns the next decoded mono chunk. After Close or at stream end it
// returns io.EOF; context cancellation returns the context error; an idle
// timeout returns ErrProviderUnavailable wrapping httpx.ErrIdleTimeout.
func (s *pcmStream) Recv() (ports.AudioChunk, error) {
	for {
		if s.closed.Load() || s.eof {
			return ports.AudioChunk{}, io.EOF
		}
		start := 0
		if s.hasPending {
			s.buf[0] = s.pending
			s.hasPending = false
			start = 1
		}
		n, readErr := s.body.Read(s.buf[start:])
		total := start + n
		if s.closed.Load() {
			return ports.AudioChunk{}, io.EOF
		}
		atEOF := errors.Is(readErr, io.EOF)
		if readErr != nil && !atEOF {
			if ctxErr := s.ctx.Err(); ctxErr != nil {
				return ports.AudioChunk{}, ctxErr
			}
			if errors.Is(readErr, httpx.ErrIdleTimeout) {
				return ports.AudioChunk{}, fmt.Errorf(
					"%w: omnivoice: pcm stream idle timeout: %w",
					ports.ErrProviderUnavailable,
					readErr,
				)
			}
			return ports.AudioChunk{}, fmt.Errorf(
				"%w: omnivoice: read pcm stream: %w",
				ports.ErrProviderUnavailable,
				readErr,
			)
		}
		raw := s.buf[:total]
		if total%2 == 1 {
			if atEOF {
				return ports.AudioChunk{}, fmt.Errorf(
					"%w: omnivoice: odd pcm payload length",
					ports.ErrProviderUnavailable,
				)
			}
			s.pending = raw[total-1]
			s.hasPending = true
			raw = raw[:total-1]
		}
		if atEOF {
			s.eof = true
		}
		if len(raw) == 0 {
			if atEOF {
				return ports.AudioChunk{}, io.EOF
			}
			continue
		}
		return ports.AudioChunk{Samples: pcmBytesToSamples(raw), SampleRate: pcmSampleRate}, nil
	}
}

// Close is idempotent: it cancels the request context, closes the response
// body and unblocks Recv (which then returns io.EOF).
func (s *pcmStream) Close() error {
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		s.cancel()
		if s.body != nil {
			_ = s.body.Close()
		}
	})
	return nil
}

type clipStream struct {
	mu     sync.Mutex
	clip   ports.AudioClip
	sent   bool
	closed bool
}

var _ ports.AudioClipStream = (*clipStream)(nil)

func newClipStream(clip ports.AudioClip) *clipStream {
	return &clipStream{clip: clip}
}

func (s *clipStream) Recv() (ports.AudioChunk, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.sent {
		return ports.AudioChunk{}, io.EOF
	}
	s.sent = true
	return ports.AudioChunk{
		Samples:    append([]float32(nil), s.clip.Samples...),
		SampleRate: s.clip.SampleRate,
	}, nil
}

func (s *clipStream) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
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
