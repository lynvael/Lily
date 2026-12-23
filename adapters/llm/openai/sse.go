package openai

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/lynvael/Lily/internal/conversation/ports"
)

const maxLineBytes = 1 << 20

// sseStream parses an OpenAI SSE response body into chat chunks.
type sseStream struct {
	resp   *http.Response
	reader *bufio.Reader
	done   bool
}

func newSSEStream(resp *http.Response) *sseStream {
	return &sseStream{
		resp:   resp,
		reader: bufio.NewReaderSize(resp.Body, maxLineBytes),
	}
}

var _ ports.ChatStream = (*sseStream)(nil)

type completionDTO struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

// Recv reads the next chunk. It returns io.EOF after the terminating chunk
// or the [DONE] sentinel.
func (s *sseStream) Recv() (ports.ChatChunk, error) {
	if s.done {
		return ports.ChatChunk{}, io.EOF
	}
	for {
		line, err := s.reader.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				s.done = true
				return ports.ChatChunk{}, io.EOF
			}
			s.done = true
			return ports.ChatChunk{}, fmt.Errorf("openai: read stream: %w", err)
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
			s.done = true
			return ports.ChatChunk{}, io.EOF
		}
		chunk, done, err := parseChunk(payload)
		if err != nil {
			s.done = true
			return ports.ChatChunk{}, err
		}
		if done {
			s.done = true
		}
		return chunk, nil
	}
}

// Close releases the response body.
func (s *sseStream) Close() error {
	s.done = true
	return s.resp.Body.Close()
}

func parseChunk(payload string) (ports.ChatChunk, bool, error) {
	var dto completionDTO
	if err := json.Unmarshal([]byte(payload), &dto); err != nil {
		return ports.ChatChunk{}, false, fmt.Errorf("openai: parse chunk: %w", err)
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
		chunk.TextDelta = dto.Choices[0].Delta.Content
		if reason := dto.Choices[0].FinishReason; reason != nil {
			chunk.FinishReason = mapFinishReason(*reason)
			return chunk, true, nil
		}
	}
	return chunk, false, nil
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
