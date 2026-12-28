// Package openai implements the conversation ChatModel port against
// OpenAI-compatible Chat Completions servers with SSE streaming.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/httpx"
)

// EngineID is the registration id of this adapter.
const EngineID = engines.EngineID("openai")

// Config carries profile-derived settings for one engine instance.
type Config struct {
	Endpoint      string
	Model         string
	Secret        string
	ContextWindow int
}

type config struct {
	httpClient        *http.Client
	logger            *slog.Logger
	timeout           time.Duration
	streamIdleTimeout time.Duration
}

// Option configures an OpenAI instance.
type Option func(*config)

func WithHTTPClient(client *http.Client) Option {
	return func(c *config) { c.httpClient = client }
}

func WithLogger(logger *slog.Logger) Option {
	return func(c *config) { c.logger = logger }
}

// WithTimeout caps the whole request, including the streamed body; 0 (the
// default) disables it so streams are bounded by the request context and the
// stream idle timeout.
func WithTimeout(d time.Duration) Option {
	return func(c *config) { c.timeout = d }
}

// WithStreamIdleTimeout bounds the gap between streamed body reads
// (default 60 s; a non-positive value disables the idle timeout).
func WithStreamIdleTimeout(d time.Duration) Option {
	return func(c *config) { c.streamIdleTimeout = d }
}

// OpenAI is a ChatModel over an OpenAI-compatible endpoint.
type OpenAI struct {
	cfg               Config
	client            *http.Client
	streamIdleTimeout time.Duration
	logger            *slog.Logger
	usageUnsupported  atomic.Bool
}

var (
	_ ports.ChatModel             = (*OpenAI)(nil)
	_ ports.ContextWindowReporter = (*OpenAI)(nil)
	_ ports.ModelReporter         = (*OpenAI)(nil)
)

func New(cfg Config, opts ...Option) (*OpenAI, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, fmt.Errorf("%w: openai: empty endpoint", ports.ErrInvalidRequest)
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, fmt.Errorf("%w: openai: empty model", ports.ErrInvalidRequest)
	}
	c := config{
		httpClient:        &http.Client{},
		logger:            slog.Default(),
		streamIdleTimeout: httpx.DefaultStreamIdleTimeout,
	}
	for _, opt := range opts {
		opt(&c)
	}
	c.logger = httpx.OrDefaultLogger(c.logger)
	return &OpenAI{
		cfg:               cfg,
		client:            httpx.ClientWithTimeout(c.httpClient, c.timeout),
		streamIdleTimeout: c.streamIdleTimeout,
		logger:            c.logger,
	}, nil
}

// Stream opens a chat completion request and returns an SSE-backed stream.
// It asks the provider to include token usage in the stream and falls back
// once to a request without stream_options when the provider rejects it.
func (o *OpenAI) Stream(ctx context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
	url := strings.TrimRight(o.cfg.Endpoint, "/") + "/chat/completions"
	includeUsage := !o.usageUnsupported.Load()
	resp, cancel, err := o.openStream(ctx, url, req, includeUsage) //nolint:bodyclose // error bodies close in httpx.ErrorSnippet; success body is owned by the returned stream
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		snippet := httpx.ErrorSnippet(resp, o.cfg.Secret)
		if resp.StatusCode == http.StatusBadRequest &&
			includeUsage &&
			rejectsStreamOptions(strings.ToLower(snippet)) {
			o.usageUnsupported.Store(true)
			o.logger.DebugContext(ctx, "openai: stream_options unsupported, retrying without usage",
				"model", o.cfg.Model,
			)
			cancel()
			resp, cancel, err = o.openStream(ctx, url, req, false) //nolint:bodyclose // error bodies close in httpx.ErrorSnippet; success body is owned by the returned stream
			if err != nil {
				return nil, err
			}
			if resp.StatusCode != http.StatusOK {
				snippet = httpx.ErrorSnippet(resp, o.cfg.Secret)
			}
		}
		if resp.StatusCode != http.StatusOK {
			o.logger.DebugContext(ctx, "openai: stream rejected",
				"model", o.cfg.Model,
				"status", resp.StatusCode,
			)
			statusErr := mapStatusError(resp.StatusCode, snippet)
			cancel()
			return nil, statusErr
		}
	}
	o.logger.DebugContext(ctx, "openai: stream opened",
		"model", o.cfg.Model,
		"status", resp.StatusCode,
	)
	return newSSEStream(ctx, cancel, resp, o.streamIdleTimeout, o.cfg.Secret), nil
}

func (o *OpenAI) openStream(
	ctx context.Context,
	url string,
	req ports.ChatRequest,
	includeUsage bool,
) (*http.Response, context.CancelFunc, error) {
	body, err := buildRequestBody(o.cfg.Model, req, includeUsage)
	if err != nil {
		return nil, nil, err
	}
	streamCtx, cancel := context.WithCancel(ctx)
	httpReq, err := http.NewRequestWithContext(streamCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		cancel()
		return nil, nil, fmt.Errorf("openai: new request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if o.cfg.Secret != "" {
		httpReq.Header.Set("Authorization", "Bearer "+o.cfg.Secret)
	}
	started := time.Now()
	o.logger.DebugContext(ctx, "openai: stream request",
		"model", o.cfg.Model,
		"messages", len(req.Messages),
		"tools", len(req.Tools),
		"include_usage", includeUsage,
	)
	resp, err := o.client.Do(httpReq)
	latency := time.Since(started)
	if err != nil {
		cancel()
		o.logger.DebugContext(ctx, "openai: stream request failed",
			"model", o.cfg.Model,
			"latency_ms", latency.Milliseconds(),
			"error", httpx.RedactSecret(err.Error(), o.cfg.Secret),
		)
		return nil, nil, httpx.RequestError("openai: stream", ctx, ports.ErrProviderUnavailable, err)
	}
	return resp, cancel, nil
}

// Close is idempotent; the HTTP client holds no long-lived resources.
func (o *OpenAI) Close() error {
	return nil
}

// ContextWindowTokens returns the configured model context window (0 = unset).
func (o *OpenAI) ContextWindowTokens() int {
	return o.cfg.ContextWindow
}

// ModelName returns the configured display model name.
func (o *OpenAI) ModelName() string {
	return o.cfg.Model
}

// LLMDescriptor describes the engine for the registry.
func LLMDescriptor() engines.Descriptor {
	return engines.Descriptor{
		EngineID:    EngineID,
		Type:        engines.EngineLLM,
		DisplayName: "OpenAI-compatible",
		Description: "OpenAI-compatible Chat Completions with SSE streaming",
		Capabilities: engines.Capabilities{
			Streaming: true,
		},
		Params: paramSpecs(),
	}
}

// NewChatModel is the engines.Factory[ports.ChatModel] entry point.
func NewChatModel(ctx context.Context, cfg engines.BuildConfig) (ports.ChatModel, error) {
	contextWindow, err := parseContextWindow(cfg.Profile.Params)
	if err != nil {
		return nil, err
	}
	model, err := New(
		Config{
			Endpoint:      cfg.Profile.Endpoint,
			Model:         cfg.Profile.Model,
			Secret:        cfg.Secret,
			ContextWindow: contextWindow,
		},
		WithHTTPClient(httpx.OrDefaultClient(cfg.HTTPClient)),
		WithLogger(httpx.OrDefaultLogger(cfg.Logger)),
	)
	if err != nil {
		return nil, err
	}
	return model, nil
}

type messageDTO struct {
	Role             string        `json:"role"`
	Content          string        `json:"content"`
	ReasoningContent string        `json:"reasoning_content,omitempty"`
	ToolCallID       string        `json:"tool_call_id,omitempty"`
	ToolCalls        []toolCallDTO `json:"tool_calls,omitempty"`
}

type toolCallDTO struct {
	ID       string              `json:"id"`
	Type     string              `json:"type"`
	Function toolCallFunctionDTO `json:"function"`
}

type toolCallFunctionDTO struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type toolDTO struct {
	Type     string          `json:"type"`
	Function toolFunctionDTO `json:"function"`
}

type toolFunctionDTO struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type streamOptionsDTO struct {
	IncludeUsage bool `json:"include_usage"`
}

type requestDTO struct {
	Model            string            `json:"model"`
	Messages         []messageDTO      `json:"messages"`
	Stream           bool              `json:"stream"`
	StreamOptions    *streamOptionsDTO `json:"stream_options,omitempty"`
	Temperature      float64           `json:"temperature"`
	TopP             float64           `json:"top_p"`
	MaxTokens        int               `json:"max_tokens"`
	PresencePenalty  float64           `json:"presence_penalty"`
	FrequencyPenalty float64           `json:"frequency_penalty"`
	TopK             int               `json:"top_k,omitempty"`
	Stop             []string          `json:"stop,omitempty"`
	Seed             *int64            `json:"seed,omitempty"`
	Tools            []toolDTO         `json:"tools,omitempty"`
	ToolChoice       string            `json:"tool_choice,omitempty"`
}

func buildRequestBody(model string, req ports.ChatRequest, includeUsage bool) ([]byte, error) {
	if err := req.Params.Validate(); err != nil {
		return nil, fmt.Errorf("openai: invalid params: %w", err)
	}
	messages := make([]messageDTO, 0, len(req.Messages)+1)
	if strings.TrimSpace(req.SystemPrompt) != "" {
		messages = append(messages, messageDTO{Role: string(domain.RoleSystem), Content: req.SystemPrompt})
	}
	for _, m := range req.Messages {
		messages = append(messages, toMessageDTO(m))
	}
	dto := requestDTO{
		Model:            model,
		Messages:         messages,
		Stream:           true,
		Temperature:      req.Params.Temperature,
		TopP:             req.Params.TopP,
		MaxTokens:        req.Params.MaxTokens,
		PresencePenalty:  req.Params.PresencePenalty,
		FrequencyPenalty: req.Params.FrequencyPenalty,
		TopK:             req.Params.TopK,
		Stop:             req.Params.Stop,
		Seed:             req.Params.Seed,
	}
	if includeUsage {
		dto.StreamOptions = &streamOptionsDTO{IncludeUsage: true}
	}
	if len(req.Tools) > 0 {
		dto.Tools = make([]toolDTO, 0, len(req.Tools))
		for _, tool := range req.Tools {
			dto.Tools = append(dto.Tools, toToolDTO(tool))
		}
		dto.ToolChoice = "auto"
	}
	data, err := json.Marshal(dto)
	if err != nil {
		return nil, fmt.Errorf("openai: encode request: %w", err)
	}
	return data, nil
}

func toMessageDTO(m ports.ChatMessage) messageDTO {
	dto := messageDTO{
		Role:             string(m.Role),
		Content:          m.Content,
		ReasoningContent: m.ReasoningContent,
		ToolCallID:       m.ToolCallID,
	}
	if len(m.ToolCalls) == 0 {
		return dto
	}
	dto.ToolCalls = make([]toolCallDTO, 0, len(m.ToolCalls))
	for _, call := range m.ToolCalls {
		dto.ToolCalls = append(dto.ToolCalls, toolCallDTO{
			ID:   call.ID,
			Type: "function",
			Function: toolCallFunctionDTO{
				Name:      call.Name,
				Arguments: call.Arguments,
			},
		})
	}
	return dto
}

func toToolDTO(tool ports.ToolDefinition) toolDTO {
	parameters := tool.Parameters
	if len(parameters) == 0 {
		parameters = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return toolDTO{
		Type: "function",
		Function: toolFunctionDTO{
			Name:        tool.Name,
			Description: tool.Description,
			Parameters:  parameters,
		},
	}
}

func mapStatusError(status int, snippet string) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Errorf("%w: status %d: %s", ports.ErrProviderUnauthorized, status, snippet)
	case status == http.StatusTooManyRequests:
		return fmt.Errorf("%w: status %d: %s", ports.ErrRateLimited, status, snippet)
	case status == http.StatusBadRequest:
		return mapBadRequestError(snippet)
	case status >= 500:
		return fmt.Errorf("%w: status %d: %s", ports.ErrProviderUnavailable, status, snippet)
	default:
		return fmt.Errorf("%w: status %d: %s", ports.ErrInvalidRequest, status, snippet)
	}
}

func mapBadRequestError(snippet string) error {
	lowered := strings.ToLower(snippet)
	if strings.Contains(lowered, "context length") || strings.Contains(lowered, "maximum context") {
		return fmt.Errorf("%w: status %d: %s", ports.ErrContextLengthExceeded, http.StatusBadRequest, snippet)
	}
	if rejectsTools(lowered) {
		return fmt.Errorf("%w: status %d: %s", ports.ErrUnsupportedCapability, http.StatusBadRequest, snippet)
	}
	return fmt.Errorf("%w: status %d: %s", ports.ErrInvalidRequest, http.StatusBadRequest, snippet)
}

func rejectsTools(lowered string) bool {
	mentionsFunctionCalling := strings.Contains(lowered, "tool") || strings.Contains(lowered, "function")
	if !mentionsFunctionCalling {
		return false
	}
	return hasRejectionPhrase(lowered)
}

func rejectsStreamOptions(lowered string) bool {
	mentionsStreamOptions := strings.Contains(lowered, "stream_options") ||
		strings.Contains(lowered, "include_usage")
	if !mentionsStreamOptions {
		return false
	}
	return hasRejectionPhrase(lowered)
}

func hasRejectionPhrase(lowered string) bool {
	for _, phrase := range []string{
		"not support",
		"unsupported",
		"unknown field",
		"unrecognized request argument",
		"unknown parameter",
		"unexpected field",
	} {
		if strings.Contains(lowered, phrase) {
			return true
		}
	}
	return false
}
