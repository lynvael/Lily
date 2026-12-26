package app

import (
	"errors"
	"fmt"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

const maxToolRounds = 4

func (s *Service) runGeneration(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	userMessageIDs []domain.MessageID,
	model ports.ChatModel,
	profile domain.ModelProfile,
	directive string,
	lock *conversationLock,
) {
	defer s.end()
	defer stream.finish()
	defer func() {
		s.mu.Lock()
		delete(s.gens, conv.ID())
		s.mu.Unlock()
		s.unlockConversation(conv.ID(), lock)
	}()
	defer func() {
		if err := model.Close(); err != nil {
			s.logger.Warn("conversation: close chat model", "error", err)
		}
	}()

	stream.emit(ReplyEvent{
		Kind:           ReplyStarted,
		MessageID:      replyID,
		UserMessageIDs: userMessageIDs,
	})

	run := newGenerationRun(s, stream, conv, replyID, model, profile)
	if err := run.prepare(directive); err != nil {
		run.finish(terminalFailed, err)
		return
	}
	run.execute()
}

// generationRun is the local state of one reply generation: the model request
// plan, transient tool-round messages, accumulated stats and the final
// tool-call snapshots still owed to the stream.
type generationRun struct {
	svc          *Service
	stream       *replyStream
	conv         *domain.Conversation
	replyID      domain.MessageID
	model        ports.ChatModel
	profile      domain.ModelProfile
	tools        ToolRegistry
	modelName    string
	systemPrompt string
	budget       requestBudget
	transient    []ports.ChatMessage
	meter        replyMeter
	// pendingFinals holds tool-call indices whose final snapshot has not
	// been emitted yet; tool calls run sequentially, so it holds at most
	// the call currently in flight.
	pendingFinals []int
}

func newGenerationRun(
	svc *Service,
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	model ports.ChatModel,
	profile domain.ModelProfile,
) *generationRun {
	return &generationRun{
		svc:     svc,
		stream:  stream,
		conv:    conv,
		replyID: replyID,
		model:   model,
		profile: profile,
	}
}

func (r *generationRun) prepare(directive string) error {
	if reporter, ok := r.model.(ports.ModelReporter); ok {
		r.modelName = reporter.ModelName()
	}
	r.tools = r.svc.tools
	definitions := r.tools.Definitions()
	r.systemPrompt = effectiveSystemPrompt(r.profile.SystemPrompt, directive)
	preserveThinking := r.svc.preserveThinking(r.stream.ctx)
	budget, err := planRequestBudget(
		r.model,
		r.profile.Params,
		r.systemPrompt,
		buildHistory(r.conv, preserveThinking),
		definitions,
		r.svc.logger,
	)
	if err != nil {
		return err
	}
	r.budget = budget
	return nil
}

func (r *generationRun) execute() {
	for toolRounds := 0; ; {
		if err := r.budget.checkTransient(r.transient); err != nil {
			r.finish(terminalFailed, err)
			return
		}
		result, roundErr := r.svc.streamRound(r.stream, r.conv, r.replyID, r.model, ports.ChatRequest{
			SystemPrompt: r.systemPrompt,
			Messages:     r.requestMessages(),
			Params:       r.budget.params,
			Tools:        r.budget.tools,
		})
		r.meter.recordModelStep(r.stream.ctx, result, roundErr != nil)
		if roundErr != nil {
			r.finish(terminalFailed, roundErr)
			return
		}

		if result.finishReason != ports.FinishToolCalls {
			// Tool-call fragments without a tool_calls finish reason mean the
			// stream ended mid-round; completing silently would drop the calls.
			if len(result.toolCalls) > 0 {
				r.finish(
					terminalFailed,
					errors.New("conversation: stream ended before tool call round completed"),
				)
				return
			}
			r.finish(terminalComplete, nil)
			return
		}
		if len(result.toolCalls) == 0 {
			r.finish(
				terminalFailed,
				errors.New("conversation: model requested tool calls without returning any"),
			)
			return
		}
		if toolRounds >= maxToolRounds {
			r.finish(
				terminalFailed,
				fmt.Errorf("conversation: tool loop exceeded %d rounds", maxToolRounds),
			)
			return
		}
		toolRounds++
		if !r.runToolRound(result) {
			return
		}
	}
}

func (r *generationRun) requestMessages() []ports.ChatMessage {
	if len(r.transient) == 0 {
		return r.budget.messages
	}
	messages := make([]ports.ChatMessage, 0, len(r.budget.messages)+len(r.transient))
	messages = append(messages, r.budget.messages...)
	messages = append(messages, r.transient...)
	return messages
}

func (r *generationRun) runToolRound(result roundResult) bool {
	// Text streamed in a tool-call round stays visible in the same
	// assistant message (deltas were already emitted and persisted);
	// only the assistant tool-call message and tool results are transient.
	// The round's reasoning goes back with the tool-call message regardless
	// of the history replay setting.
	roundCalls := normalizeRoundToolCalls(r.conv, r.replyID, result.toolCalls)
	wireCalls := make([]ports.ToolCall, 0, len(roundCalls))
	for _, roundCall := range roundCalls {
		wireCalls = append(wireCalls, roundCall.call)
	}
	r.transient = append(r.transient, ports.ChatMessage{
		Role:             domain.RoleAssistant,
		Content:          result.text,
		ReasoningContent: result.reasoning,
		ToolCalls:        wireCalls,
	})
	for _, roundCall := range roundCalls {
		if !r.runToolCall(roundCall.call, roundCall.recordID) {
			return false
		}
	}
	return true
}

func (r *generationRun) runToolCall(call ports.ToolCall, recordID string) bool {
	if r.stream.ctx.Err() != nil {
		r.finish(terminalCancelled, nil)
		return false
	}
	index, startErr := r.conv.StartToolCall(r.replyID, domain.ToolCallRecord{
		ID:        recordID,
		Name:      call.Name,
		Arguments: call.Arguments,
	}, r.svc.clock())
	if startErr != nil {
		r.finish(terminalFailed, startErr)
		return false
	}
	r.pendingFinals = append(r.pendingFinals, index)
	if saveErr := r.svc.store.Save(r.stream.ctx, r.conv); saveErr != nil {
		r.finish(terminalFailed, saveErr)
		return false
	}
	emitToolCall(r.stream, r.conv, r.replyID, index)
	if r.stream.ctx.Err() != nil {
		r.finish(terminalCancelled, nil)
		return false
	}
	toolResult, exec := r.svc.executeTool(r.stream.ctx, r.tools, call)
	r.meter.recordToolStep(r.stream.ctx, call, exec)
	for _, event := range toolResult.Events {
		if isTerminalReplyEvent(event.Kind) {
			r.svc.logger.Warn(
				"conversation: skipping terminal tool event",
				"tool", call.Name,
				"kind", event.Kind,
			)
			continue
		}
		r.stream.emit(event)
	}
	if r.stream.ctx.Err() != nil {
		r.finish(terminalCancelled, nil)
		return false
	}
	status := domain.ToolCallCompleted
	if exec.failed {
		status = domain.ToolCallFailed
	}
	finishErr := r.conv.FinishToolCall(
		r.replyID,
		index,
		toolResult.Content,
		status,
		toolResult.IsError,
		exec.duration,
		false,
		r.svc.clock(),
	)
	if finishErr != nil {
		r.finish(terminalFailed, finishErr)
		return false
	}
	if saveErr := r.svc.store.Save(r.stream.ctx, r.conv); saveErr != nil {
		r.finish(terminalFailed, saveErr)
		return false
	}
	emitToolCall(r.stream, r.conv, r.replyID, index)
	r.pendingFinals = r.pendingFinals[:len(r.pendingFinals)-1]
	r.transient = append(r.transient, ports.ChatMessage{
		Role:       domain.RoleTool,
		Content:    toolResult.Content,
		ToolCallID: call.ID,
		Name:       call.Name,
	})
	return true
}

// finish hands the reply's accumulated state to the single terminal
// arbitration path.
func (r *generationRun) finish(desired terminalOutcome, cause error) {
	r.svc.finalize(
		r.stream,
		r.conv,
		r.replyID,
		desired,
		r.pendingFinals,
		cause,
		r.stats(),
		r.meter.entries,
	)
}

func (r *generationRun) stats() *domain.ReplyStats {
	return r.svc.buildReplyStats(
		r.conv,
		r.modelName,
		r.profile.LLMProfile,
		r.budget.window,
		r.meter.steps,
	)
}
