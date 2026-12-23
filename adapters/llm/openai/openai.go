// Package openai implements the conversation ChatModel port against
// OpenAI-compatible Chat Completions servers with SSE streaming.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
)

// EngineID is the registration id of this adapter.
const EngineID = engines.EngineID("openai")

// Config carries profile-derived settings for one engine instance.
type Config struct {
	Endpoint string
	Model    string
	Secret   string
}

type config struct {
	httpClient *http.Client
	logger     *slog.Logger
	timeout    time.Duration
}

// Option configures an OpenAI instance.
type Option func(*config)

func WithHTTPClient(client *http.Client) Option {
	return func(c *config) { c.httpClient = client }
}

func WithLogger(logger *slog.Logger) Option {
	return func(c *config) { c.logger = logger }
}

// WithTimeout caps the whole request; 0 (default) disables it because
// streaming responses are governed by the request context.
func WithTimeout(d time.Duration) Option {
	return func(c *config) { c.timeout = d }
}

// OpenAI is a ChatModel over an OpenAI-compatible endpoint.
type OpenAI struct {
	cfg       Config
	client    *http.Client
	logger    *slog.Logger
	closeOnce sync.Once
}

var _ ports.ChatModel = (*OpenAI)(nil)

func New(cfg Config, opts ...Option) (*OpenAI, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, fmt.Errorf("openai: empty endpoint")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, fmt.Errorf("openai: empty model")
	}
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
	return &OpenAI{cfg: cfg, client: c.httpClient, logger: c.logger}, nil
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

// Stream opens a chat completion request and returns an SSE-backed stream.
func (o *OpenAI) Stream(ctx context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
	body, err := buildRequestBody(o.cfg.Model, req)
	if err != nil {
		return nil, err
	}

	url := strings.TrimRight(o.cfg.Endpoint, "/") + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("openai: new request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if o.cfg.Secret != "" {
		httpReq.Header.Set("Authorization", "Bearer "+o.cfg.Secret)
	}

	resp, err := o.client.Do(httpReq)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("openai: stream: %w", ctxErr)
		}
		return nil, fmt.Errorf("openai: stream: %w: %w", ports.ErrProviderUnavailable, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, mapStatusError(resp)
	}
	return newSSEStream(resp), nil
}

// Close is idempotent; the HTTP client holds no long-lived resources.
func (o *OpenAI) Close() error {
	o.closeOnce.Do(func() {})
	return nil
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
		Params: []engines.ParamSpec{},
	}
}

// NewChatModel is the engines.Factory[ports.ChatModel] entry point.
func NewChatModel(ctx context.Context, cfg engines.BuildConfig) (ports.ChatModel, error) {
	model, err := New(
		Config{
			Endpoint: cfg.Profile.Endpoint,
			Model:    cfg.Profile.Model,
			Secret:   cfg.Secret,
		},
		WithHTTPClient(orDefault(cfg.HTTPClient)),
		WithLogger(orDefaultLogger(cfg.Logger)),
	)
	if err != nil {
		return nil, err
	}
	return model, nil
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

type messageDTO struct {
	Role       string        `json:"role"`
	Content    string        `json:"content"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
	ToolCalls  []toolCallDTO `json:"tool_calls,omitempty"`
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

type requestDTO struct {
	Model            string       `json:"model"`
	Messages         []messageDTO `json:"messages"`
	Stream           bool         `json:"stream"`
	Temperature      float64      `json:"temperature"`
	TopP             float64      `json:"top_p"`
	MaxTokens        int          `json:"max_tokens"`
	PresencePenalty  float64      `json:"presence_penalty"`
	FrequencyPenalty float64      `json:"frequency_penalty"`
	TopK             int          `json:"top_k,omitempty"`
	Stop             []string     `json:"stop,omitempty"`
	Seed             *int64       `json:"seed,omitempty"`
	Tools            []toolDTO    `json:"tools,omitempty"`
	ToolChoice       string       `json:"tool_choice,omitempty"`
}

func buildRequestBody(model string, req ports.ChatRequest) ([]byte, error) {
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
		Role:       string(m.Role),
		Content:    m.Content,
		ToolCallID: m.ToolCallID,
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

func mapStatusError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()

	snippet := strings.TrimSpace(string(body))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: status %d: %s", ports.ErrProviderUnauthorized, resp.StatusCode, snippet)
	case resp.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("%w: status %d: %s", ports.ErrRateLimited, resp.StatusCode, snippet)
	case resp.StatusCode == http.StatusBadRequest:
		return mapBadRequestError(snippet)
	case resp.StatusCode >= 500:
		return fmt.Errorf("%w: status %d: %s", ports.ErrProviderUnavailable, resp.StatusCode, snippet)
	default:
		return fmt.Errorf("%w: status %d: %s", ports.ErrInvalidRequest, resp.StatusCode, snippet)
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
