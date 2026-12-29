package app

import (
	"errors"
	"io"
	"strings"
	"time"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

type roundResult struct {
	text         string
	reasoning    string
	toolCalls    []ports.ToolCall
	finishReason ports.FinishReason
	duration     time.Duration
	firstOutput  time.Duration
	usage        ports.TokenUsage
	usageKnown   bool
}

func (s *Service) streamRound(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	model ports.ChatModel,
	req ports.ChatRequest,
) (roundResult, error) {
	start := s.clock()
	var result roundResult
	finish := func() roundResult {
		result.duration = s.clock().Sub(start)
		if result.duration < 0 {
			result.duration = 0
		}
		return result
	}
	if err := conv.StartAssistantRound(replyID, start); err != nil {
		return finish(), err
	}
	chatStream, err := model.Stream(stream.ctx, req)
	if err != nil {
		return finish(), err
	}
	defer func() { _ = chatStream.Close() }()

	var text strings.Builder
	var reasoning strings.Builder
	var calls toolCallAccumulator
	firstSeen := false
	abort := func(err error) (roundResult, error) {
		result.text = text.String()
		result.reasoning = reasoning.String()
		result.toolCalls = calls.result()
		return finish(), err
	}
	for {
		// A cancelled generation must not consume or process more provider
		// chunks, and EOF after cancellation is not a successful completion.
		if cerr := stream.ctx.Err(); cerr != nil {
			return abort(cerr)
		}
		chunk, err := chatStream.Recv()
		if err != nil {
			if cerr := stream.ctx.Err(); cerr != nil {
				return abort(cerr)
			}
			if errors.Is(err, io.EOF) {
				return abort(nil)
			}
			return abort(err)
		}
		if cerr := stream.ctx.Err(); cerr != nil {
			return abort(cerr)
		}
		if chunk.FinishReason != "" {
			result.finishReason = chunk.FinishReason
		}
		if chunk.Usage != nil {
			result.usage = *chunk.Usage
			result.usageKnown = true
		}
		if !firstSeen && (chunk.TextDelta != "" || len(chunk.ToolCalls) > 0) {
			firstSeen = true
			result.firstOutput = s.clock().Sub(start)
			if result.firstOutput < 0 {
				result.firstOutput = 0
			}
		}
		for _, delta := range chunk.ToolCalls {
			calls.add(delta)
		}
		if chunk.ReasoningDelta != "" {
			// Reasoning is saved with the next text delta or the terminal
			// save; per-chunk saves stay text-only as before. The live event
			// carries only the fragment the aggregate accepted, while the
			// provider replay keeps the full stream.
			accepted, aerr := conv.AppendAssistantReasoning(replyID, chunk.ReasoningDelta, s.clock())
			if aerr != nil {
				return abort(aerr)
			}
			if accepted != "" {
				event := ReplyEvent{
					Kind:           ReplyReasoning,
					ConversationID: conv.ID(),
					MessageID:      replyID,
					Reasoning:      accepted,
				}
				attachActivityUpdates(conv, &event)
				stream.emit(event)
			}
			reasoning.WriteString(chunk.ReasoningDelta)
		}
		if chunk.TextDelta == "" {
			continue
		}
		if aerr := conv.AppendAssistantDelta(replyID, chunk.TextDelta, s.clock()); aerr != nil {
			return abort(aerr)
		}
		if serr := s.store.Save(stream.ctx, conv); serr != nil {
			return abort(serr)
		}
		event := ReplyEvent{
			Kind:           ReplyDelta,
			ConversationID: conv.ID(),
			MessageID:      replyID,
			Delta:          chunk.TextDelta,
		}
		attachActivityUpdates(conv, &event)
		stream.emit(event)
		text.WriteString(chunk.TextDelta)
	}
}
