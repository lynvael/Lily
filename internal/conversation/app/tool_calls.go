package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

type roundToolCall struct {
	recordID string
	call     ports.ToolCall // wire call sent back to the provider
}

// normalizeRoundToolCalls assigns record IDs unique across the whole reply and
// keeps wire IDs intact when the provider supplied them: a missing wire ID is
// synthesized to match its record ID, while a colliding provider ID stays
// unchanged on the wire and only the record gets a deduplicated ID. Provider
// IDs in the round are reserved before synthesizing so a synthesized wire ID
// never collides with a supplied one.
func normalizeRoundToolCalls(
	conv *domain.Conversation,
	replyID domain.MessageID,
	calls []ports.ToolCall,
) []roundToolCall {
	used := make([]string, 0, len(calls))
	if msg, ok := conv.Message(replyID); ok {
		for _, rec := range msg.ToolCalls() {
			used = append(used, rec.ID)
		}
	}
	existing := len(used)
	normalized := make([]roundToolCall, len(calls))
	for i, call := range calls {
		if call.ID == "" {
			continue
		}
		recordID := domain.UniqueToolCallID(used, call.ID, existing+i+1)
		used = append(used, recordID)
		normalized[i] = roundToolCall{
			recordID: recordID,
			call: ports.ToolCall{
				ID:        call.ID,
				Name:      call.Name,
				Arguments: call.Arguments,
			},
		}
	}
	for i, call := range calls {
		if call.ID != "" {
			continue
		}
		recordID := domain.UniqueToolCallID(used, "", existing+i+1)
		used = append(used, recordID)
		normalized[i] = roundToolCall{
			recordID: recordID,
			call: ports.ToolCall{
				ID:        recordID,
				Name:      call.Name,
				Arguments: call.Arguments,
			},
		}
	}
	return normalized
}

// toolCallRecords returns copies of the tool-call records at the given indices.
func toolCallRecords(
	conv *domain.Conversation,
	replyID domain.MessageID,
	indices []int,
) []domain.ToolCallRecord {
	if len(indices) == 0 {
		return nil
	}
	msg, ok := conv.Message(replyID)
	if !ok {
		return nil
	}
	calls := msg.ToolCalls()
	records := make([]domain.ToolCallRecord, 0, len(indices))
	for _, index := range indices {
		if index < 0 || index >= len(calls) {
			continue
		}
		records = append(records, calls[index])
	}
	return records
}

// emitFinalToolCalls publishes final tool-call snapshots; critical emission
// keeps them from being dropped by cancellation backpressure.
func emitFinalToolCalls(
	stream *replyStream,
	conversationID domain.ConversationID,
	replyID domain.MessageID,
	records []domain.ToolCallRecord,
) {
	for i := range records {
		rec := records[i]
		stream.emitCritical(ReplyEvent{
			Kind:           ReplyToolCall,
			ConversationID: conversationID,
			MessageID:      replyID,
			ToolCall:       &rec,
		})
	}
}

// emitToolCall streams the current aggregate snapshot of one recorded tool
// call: running before execution and final after it. Final snapshots are
// critical so cancellation cannot drop the last live state.
func emitToolCall(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	index int,
) {
	msg, ok := conv.Message(replyID)
	if !ok {
		return
	}
	calls := msg.ToolCalls()
	if index < 0 || index >= len(calls) {
		return
	}
	rec := calls[index]
	ev := ReplyEvent{
		Kind:           ReplyToolCall,
		ConversationID: conv.ID(),
		MessageID:      replyID,
		ToolCall:       &rec,
	}
	if rec.Status == domain.ToolCallRunning {
		stream.emit(ev)
		return
	}
	stream.emitCritical(ev)
}

type toolExec struct {
	duration time.Duration
	failed   bool
}

func (s *Service) executeTool(ctx context.Context, tools ToolRegistry, call ports.ToolCall) (ToolResult, toolExec) {
	start := s.clock()
	finish := func(result ToolResult, failed bool) (ToolResult, toolExec) {
		duration := s.clock().Sub(start)
		if duration < 0 {
			duration = 0
		}
		return result, toolExec{duration: duration, failed: failed}
	}
	tool, ok := tools.Lookup(call.Name)
	if !ok {
		return finish(errorToolResult(fmt.Sprintf("unknown tool %q", call.Name)), true)
	}
	if !isJSONObject(call.Arguments) {
		return finish(
			errorToolResult(fmt.Sprintf("invalid arguments for tool %q: expected a JSON object", call.Name)),
			true,
		)
	}
	result, err := tool.Execute(ctx, call)
	if err != nil {
		return finish(errorToolResult(fmt.Sprintf("tool %q failed: %v", call.Name, err)), true)
	}
	if result.IsError && result.Content == "" {
		result.Content = encodeToolError(fmt.Sprintf("tool %q failed", call.Name))
	}
	return finish(result, result.IsError)
}

type toolCallAccumulator struct {
	indices []int
	calls   map[int]*pendingToolCall
}

type pendingToolCall struct {
	id   string
	name string
	args strings.Builder
}

func (a *toolCallAccumulator) add(delta ports.ToolCallDelta) {
	if a.calls == nil {
		a.calls = make(map[int]*pendingToolCall)
	}
	pending, ok := a.calls[delta.Index]
	if !ok {
		pending = &pendingToolCall{}
		a.calls[delta.Index] = pending
		a.indices = append(a.indices, delta.Index)
	}
	if pending.id == "" {
		pending.id = delta.ID
	}
	if pending.name == "" {
		pending.name = delta.Name
	}
	if delta.ArgumentsDelta != "" {
		pending.args.WriteString(delta.ArgumentsDelta)
	}
}

func (a *toolCallAccumulator) result() []ports.ToolCall {
	if len(a.indices) == 0 {
		return nil
	}
	indices := slices.Clone(a.indices)
	slices.Sort(indices)
	calls := make([]ports.ToolCall, 0, len(indices))
	for _, idx := range indices {
		pending := a.calls[idx]
		calls = append(calls, ports.ToolCall{
			ID:        pending.id,
			Name:      pending.name,
			Arguments: pending.args.String(),
		})
	}
	return calls
}
