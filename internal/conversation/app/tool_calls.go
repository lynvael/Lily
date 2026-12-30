package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

type roundToolCall struct {
	recordID string
	call     ports.ToolCall
}

func normalizeRoundToolCalls(reply *domain.Reply, calls []ports.ToolCall) []roundToolCall {
	used := make([]string, 0, len(calls))
	if reply != nil {
		for _, rec := range reply.ToolCalls() {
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

func toolCallRecords(reply *domain.Reply, indices []int) []domain.ToolCallRecord {
	if reply == nil || len(indices) == 0 {
		return nil
	}
	calls := reply.ToolCalls()
	records := make([]domain.ToolCallRecord, 0, len(indices))
	for _, index := range indices {
		if index < 0 || index >= len(calls) {
			continue
		}
		records = append(records, calls[index])
	}
	return records
}

func emitFinalToolCalls(
	stream *replyStream,
	replyID domain.MessageID,
	records []domain.ToolCallRecord,
) {
	for i := range records {
		rec := records[i]
		stream.emitCritical(ReplyEvent{
			Kind:      ReplyToolCall,
			MessageID: replyID,
			ToolCall:  &rec,
		})
	}
}

func emitToolCall(
	stream *replyStream,
	reply *domain.Reply,
	index int,
	speech *SpeechEvent,
) {
	if reply == nil {
		return
	}
	calls := reply.ToolCalls()
	if index < 0 || index >= len(calls) {
		return
	}
	rec := calls[index]
	ev := ReplyEvent{
		Kind:      ReplyToolCall,
		MessageID: reply.ID(),
		ToolCall:  &rec,
		Speech:    speech,
	}
	attachActivityUpdates(reply, &ev)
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

func toolErrorResult[Event any](message string) ports.ToolResult[Event] {
	data, err := json.Marshal(struct {
		Error string `json:"error"`
	}{Error: message})
	if err != nil {
		return ports.ToolResult[Event]{Content: message, IsError: true}
	}
	return ports.ToolResult[Event]{Content: string(data), IsError: true}
}

func (s *Service) executeTool(
	ctx context.Context,
	tools ports.ToolExecutor[ReplyEvent],
	call ports.ToolCall,
) (ports.ToolResult[ReplyEvent], toolExec) {
	start := s.clock()
	result := tools.Execute(ctx, call)
	duration := s.clock().Sub(start)
	if duration < 0 {
		duration = 0
	}
	return result, toolExec{duration: duration, failed: result.IsError}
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
