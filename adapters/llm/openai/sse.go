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
	"unicode/utf8"

	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/platform/httpx"
)

const (
	sseInitialBufferBytes = 64 << 10
	maxErrorDetailBytes   = 4096
)

// sseStream parses an OpenAI SSE response body into chat chunks.
type sseStream struct {
	parent    context.Context
	body      *httpx.IdleTimeoutReader
	reader    *bufio.Reader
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
) *sseStream {
	body := httpx.NewIdleTimeoutReader(parent, resp.Body, cancel, idleTimeout)
	return &sseStream{
		parent: parent,
		body:   body,
		reader: bufio.NewReaderSize(body, sseInitialBufferBytes),
	}
}

var _ ports.ChatStream = (*sseStream)(nil)

type completionDTO struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			ToolCalls []struct {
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
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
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
		chunk, done, err := parseChunk(payload)
		if err != nil {
			s.done.Store(true)
			return ports.ChatChunk{}, err
		}
		if done {
			s.done.Store(true)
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

func parseChunk(payload string) (ports.ChatChunk, bool, error) {
	var dto completionDTO
	if err := json.Unmarshal([]byte(payload), &dto); err != nil {
		return ports.ChatChunk{}, false, fmt.Errorf("openai: parse chunk: %w", err)
	}
	if err := parseStreamError(dto.Error); err != nil {
		return ports.ChatChunk{}, false, err
	}
	chunk := ports.ChatChunk{}
	if dto.Usage != nil {
		chunk.Usage = &ports.TokenUsage{
			PromptTokens:     dto.Usage.PromptTokens,
			CompletionTokens: dto.Usage.CompletionTokens,
			TotalTokens:      dto.Usage.TotalTokens,
		}
	}
	if len(dto.Choices) > 0 {
		delta := dto.Choices[0].Delta
		chunk.TextDelta = delta.Content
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
			return chunk, true, nil
		}
	}
	return chunk, false, nil
}

func parseStreamError(raw json.RawMessage) error {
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
		return newStreamError(body.Message, body.Type, scalarString(body.Code))
	}
	var message string
	if err := json.Unmarshal(raw, &message); err == nil {
		return newStreamError(message, "", "")
	}
	return newStreamError(trimmed, "", "")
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

func newStreamError(message, errorType, code string) error {
	sentinel := streamErrorSentinel(errorType, code)
	detail := streamErrorDetail(message, errorType, code)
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

func streamErrorDetail(message, errorType, code string) string {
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
	detail := strings.Join(parts, "; ")
	if len(detail) <= maxErrorDetailBytes {
		return detail
	}
	end := maxErrorDetailBytes
	for end > 0 && !utf8.RuneStart(detail[end]) {
		end--
	}
	return detail[:end] + "..."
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
