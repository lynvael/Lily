package openai

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/platform/httpx"
)

const sseInitialBufferBytes = 64 << 10

// sseStream parses an OpenAI SSE response body into chat chunks.
type sseStream struct {
	parent    context.Context
	body      *httpx.IdleTimeoutReader
	reader    *bufio.Reader
	secret    string
	done      atomic.Bool
	closed    atomic.Bool
	closeOnce sync.Once
	closeErr  error
}

func newSSEStream(
	parent context.Context,
	cancel context.CancelFunc,
	resp *http.Response,
	idleTimeout time.Duration,
	secret string,
) *sseStream {
	body := httpx.NewIdleTimeoutReader(parent, resp.Body, cancel, idleTimeout)
	return &sseStream{
		parent: parent,
		body:   body,
		reader: bufio.NewReaderSize(body, sseInitialBufferBytes),
		secret: secret,
	}
}

var _ ports.ChatStream = (*sseStream)(nil)

type usageDetailsDTO struct {
	CachedTokens *int `json:"cached_tokens"`
}

type completionDetailsDTO struct {
	ReasoningTokens *int `json:"reasoning_tokens"`
}

type usageDTO struct {
	PromptTokens             *int                  `json:"prompt_tokens"`
	CompletionTokens         *int                  `json:"completion_tokens"`
	TotalTokens              *int                  `json:"total_tokens"`
	InputTokens              *int                  `json:"input_tokens"`
	OutputTokens             *int                  `json:"output_tokens"`
	PromptTokensDetails      *usageDetailsDTO      `json:"prompt_tokens_details"`
	CompletionTokensDetails  *completionDetailsDTO `json:"completion_tokens_details"`
	CacheReadInputTokens     *int                  `json:"cache_read_input_tokens"`
	CacheCreationInputTokens *int                  `json:"cache_creation_input_tokens"`
	PromptCacheHitTokens     *int                  `json:"prompt_cache_hit_tokens"`
	PromptCacheMissTokens    *int                  `json:"prompt_cache_miss_tokens"`
}

type completionDTO struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *usageDTO       `json:"usage"`
	Error json.RawMessage `json:"error"`
}

// Recv reads the next chunk. It returns io.EOF after the terminating chunk
// or the [DONE] sentinel. Close may be called from another goroutine.
func (s *sseStream) Recv() (ports.ChatChunk, error) {
	for {
		if s.done.Load() || s.closed.Load() {
			return ports.ChatChunk{}, io.EOF
		}
		line, err := s.reader.ReadString('\n')
		if s.closed.Load() {
			return ports.ChatChunk{}, io.EOF
		}
		if err != nil {
			s.done.Store(true)
			if errors.Is(err, io.EOF) {
				return ports.ChatChunk{}, io.EOF
			}
			return ports.ChatChunk{}, httpx.RequestError(
				"openai: read stream",
				s.parent,
				ports.ErrProviderUnavailable,
				err,
			)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" {
			continue
		}
		if payload == "[DONE]" {
			s.done.Store(true)
			return ports.ChatChunk{}, io.EOF
		}
		chunk, err := parseChunk(payload, s.secret)
		if err != nil {
			s.done.Store(true)
			return ports.ChatChunk{}, err
		}
		return chunk, nil
	}
}

// Close releases the response body. It is idempotent and safe to call
// concurrently with Recv or other Close calls.
func (s *sseStream) Close() error {
	s.closed.Store(true)
	s.done.Store(true)
	s.closeOnce.Do(func() {
		if s.body == nil {
			return
		}
		s.closeErr = s.body.Close()
	})
	return s.closeErr
}

func parseChunk(payload, secret string) (ports.ChatChunk, error) {
	var dto completionDTO
	if err := json.Unmarshal([]byte(payload), &dto); err != nil {
		return ports.ChatChunk{}, fmt.Errorf("openai: parse chunk: %w", err)
	}
	if err := parseStreamError(dto.Error, secret); err != nil {
		return ports.ChatChunk{}, err
	}
	chunk := ports.ChatChunk{}
	if usage := parseTokenUsage(dto.Usage); usage != nil {
		chunk.Usage = usage
	}
	if len(dto.Choices) > 0 {
		delta := dto.Choices[0].Delta
		chunk.TextDelta = delta.Content
		// DeepSeek sends reasoning_content; OpenRouter-style servers send
		// reasoning. When both appear in one chunk, reasoning_content wins.
		chunk.ReasoningDelta = delta.ReasoningContent
		if chunk.ReasoningDelta == "" {
			chunk.ReasoningDelta = delta.Reasoning
		}
		if len(delta.ToolCalls) > 0 {
			chunk.ToolCalls = make([]ports.ToolCallDelta, 0, len(delta.ToolCalls))
			for _, call := range delta.ToolCalls {
				chunk.ToolCalls = append(chunk.ToolCalls, ports.ToolCallDelta{
					Index:          call.Index,
					ID:             call.ID,
					Name:           call.Function.Name,
					ArgumentsDelta: call.Function.Arguments,
				})
			}
		}
		if reason := dto.Choices[0].FinishReason; reason != nil {
			chunk.FinishReason = mapFinishReason(*reason)
		}
	}
	return chunk, nil
}

// parseTokenUsage normalizes provider-specific usage shapes into the
// provider-neutral port accounting. Total is derived from prompt + completion.
func parseTokenUsage(u *usageDTO) *ports.TokenUsage {
	if u == nil || !hasUsageFields(u) {
		return nil
	}
	cacheRead := intValue(u.CacheReadInputTokens)
	cacheWrite := intValue(u.CacheCreationInputTokens)
	cacheHit := intValue(u.PromptCacheHitTokens)
	prompt := 0
	switch {
	case u.PromptTokens != nil:
		prompt = *u.PromptTokens
	case u.InputTokens != nil:
		prompt = *u.InputTokens + cacheRead + cacheWrite
	case u.PromptCacheHitTokens != nil || u.PromptCacheMissTokens != nil:
		prompt = cacheHit + intValue(u.PromptCacheMissTokens)
	}
	completion := 0
	if u.CompletionTokens != nil {
		completion = *u.CompletionTokens
	} else if u.OutputTokens != nil {
		completion = *u.OutputTokens
	}
	cached := 0
	if u.PromptTokensDetails != nil && u.PromptTokensDetails.CachedTokens != nil {
		cached = *u.PromptTokensDetails.CachedTokens
	}
	if cached == 0 {
		cached = cacheRead
	}
	if cached == 0 {
		cached = cacheHit
	}
	reasoning := 0
	if u.CompletionTokensDetails != nil && u.CompletionTokensDetails.ReasoningTokens != nil {
		reasoning = *u.CompletionTokensDetails.ReasoningTokens
	}
	if prompt < 0 {
		prompt = 0
	}
	if completion < 0 {
		completion = 0
	}
	if cached < 0 {
		cached = 0
	}
	if cacheWrite < 0 {
		cacheWrite = 0
	}
	if reasoning < 0 {
		reasoning = 0
	}
	return &ports.TokenUsage{
		PromptTokens:       prompt,
		CompletionTokens:   completion,
		TotalTokens:        prompt + completion,
		CachedPromptTokens: cached,
		CacheWriteTokens:   cacheWrite,
		ReasoningTokens:    reasoning,
	}
}

func hasUsageFields(u *usageDTO) bool {
	if u.PromptTokens != nil || u.CompletionTokens != nil || u.TotalTokens != nil ||
		u.InputTokens != nil || u.OutputTokens != nil ||
		u.CacheReadInputTokens != nil || u.CacheCreationInputTokens != nil ||
		u.PromptCacheHitTokens != nil || u.PromptCacheMissTokens != nil {
		return true
	}
	if u.PromptTokensDetails != nil && u.PromptTokensDetails.CachedTokens != nil {
		return true
	}
	if u.CompletionTokensDetails != nil && u.CompletionTokensDetails.ReasoningTokens != nil {
		return true
	}
	return false
}

func intValue(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

func parseStreamError(raw json.RawMessage, secret string) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var body struct {
		Message string          `json:"message"`
		Type    string          `json:"type"`
		Code    json.RawMessage `json:"code"`
	}
	if err := json.Unmarshal(raw, &body); err == nil {
		return newStreamError(body.Message, body.Type, scalarString(body.Code), secret)
	}
	var message string
	if err := json.Unmarshal(raw, &message); err == nil {
		return newStreamError(message, "", "", secret)
	}
	return newStreamError(trimmed, "", "", secret)
}

func scalarString(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}
	return trimmed
}

func newStreamError(message, errorType, code, secret string) error {
	sentinel := streamErrorSentinel(errorType, code)
	detail := streamErrorDetail(message, errorType, code, secret)
	if detail == "" {
		return fmt.Errorf("%w: openai: stream error", sentinel)
	}
	return fmt.Errorf("%w: openai: stream error: %s", sentinel, detail)
}

func streamErrorSentinel(errorType, code string) error {
	signal := strings.ToLower(errorType + " " + code)
	switch {
	case strings.Contains(signal, "context_length") || strings.Contains(signal, "context length"):
		return ports.ErrContextLengthExceeded
	case strings.Contains(signal, "rate_limit") || strings.Contains(signal, "rate limit") ||
		strings.Contains(signal, "insufficient_quota"):
		return ports.ErrRateLimited
	case strings.Contains(signal, "authentication") || strings.Contains(signal, "unauthorized") ||
		strings.Contains(signal, "permission") || strings.Contains(signal, "invalid_api_key"):
		return ports.ErrProviderUnauthorized
	case strings.Contains(signal, "invalid_request") || strings.Contains(signal, "invalid request"):
		return ports.ErrInvalidRequest
	default:
		return ports.ErrProviderUnavailable
	}
}

func streamErrorDetail(message, errorType, code, secret string) string {
	parts := make([]string, 0, 3)
	if text := strings.TrimSpace(message); text != "" {
		parts = append(parts, text)
	}
	if text := strings.TrimSpace(errorType); text != "" {
		parts = append(parts, "type="+text)
	}
	if text := strings.TrimSpace(code); text != "" {
		parts = append(parts, "code="+text)
	}
	return httpx.SafeSnippet(strings.Join(parts, "; "), secret)
}

func mapFinishReason(reason string) ports.FinishReason {
	switch reason {
	case "stop":
		return ports.FinishStop
	case "length":
		return ports.FinishLength
	case "tool_calls":
		return ports.FinishToolCalls
	case "content_filter":
		return ports.FinishContentFilter
	default:
		return ports.FinishError
	}
}
