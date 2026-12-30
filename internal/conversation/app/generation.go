package app

import (
	"errors"
	"fmt"
	"time"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

const maxToolRounds = 4

func (s *Service) runGeneration(
	stream *replyStream,
	gen *generation,
	turn *domain.Turn,
	model ports.ChatModel,
	profile domain.ModelProfile,
) {
	run := &generationRun{
		svc:            s,
		stream:         stream,
		gen:            gen,
		turn:           turn,
		reply:          &turn.Reply,
		replyID:        gen.replyID,
		userMessageIDs: turn.UserMessageIDs(),
		model:          model,
		profile:        profile,
		startedAt:      turn.Reply.CreatedAt(),
	}
	defer s.end()
	defer stream.finish()
	defer func() {
		s.mu.Lock()
		if s.gen == gen {
			s.gen = nil
		}
		s.mu.Unlock()
	}()
	defer func() {
		if err := model.Close(); err != nil {
			s.logger.Warn("conversation: close chat model", "error", err)
		}
	}()

	started := ReplyEvent{
		Kind:           ReplyStarted,
		MessageID:      gen.replyID,
		UserMessageIDs: run.userMessageIDs,
		Speech: &SpeechEvent{
			Signal: SpeechFirstRound,
			Round:  1,
		},
	}
	if err := run.reply.StartStreaming(s.clock()); err != nil {
		stream.emit(started)
		run.finish(terminalFailed, err)
		return
	}
	stream.emit(started)
	if err := run.prepare(); err != nil {
		run.finish(terminalFailed, err)
		return
	}
	run.execute()
}

type generationRun struct {
	svc            *Service
	stream         *replyStream
	gen            *generation
	turn           *domain.Turn
	reply          *domain.Reply
	replyID        domain.MessageID
	userMessageIDs []domain.MessageID
	startedAt      time.Time
	model          ports.ChatModel
	profile        domain.ModelProfile
	tools          ports.ToolExecutor[ReplyEvent]
	modelName      string
	systemPrompt   string
	budget         requestBudget
	transient      []ports.ChatMessage
	meter          replyMeter
	toolMetadata   map[string]*domain.ActivityMetadata
	sentTools      map[string]string
	technicalRound int
	toolBoundary   bool
	pendingSpeech  *SpeechEvent
	pendingFinals  []int
}

func (r *generationRun) prepare() error {
	if reporter, ok := r.model.(ports.ModelReporter); ok {
		r.modelName = reporter.ModelName()
	}
	r.tools = r.svc.tools
	definitions := r.tools.Definitions()
	r.toolMetadata = make(map[string]*domain.ActivityMetadata, len(definitions))
	r.sentTools = make(map[string]string, len(definitions))
	for _, definition := range definitions {
		r.sentTools[definition.Name] = definition.Binding
		if definition.Metadata == nil {
			continue
		}
		metadata := *definition.Metadata
		r.toolMetadata[definition.Name] = &metadata
	}
	r.systemPrompt = r.profile.SystemPrompt
	preserveThinking := r.svc.preserveThinking(r.stream.ctx)
	budget, err := planRequestBudgetWithRepo(
		r.stream.ctx,
		r.svc.store,
		r.model,
		r.profile.Params,
		r.systemPrompt,
		preserveThinking,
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
		r.technicalRound++
		if err := r.budget.checkTransient(r.transient); err != nil {
			r.finish(terminalFailed, err)
			return
		}
		result, roundErr := r.svc.streamRound(r.stream, r.reply, r.model, ports.ChatRequest{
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
		if err := r.reply.EndRound(domain.ActivityBoundaryToolCalls, r.svc.clock()); err != nil {
			r.finish(terminalFailed, err)
			return
		}
		if r.technicalRound == 1 {
			r.toolBoundary = true
			r.pendingSpeech = &SpeechEvent{
				Signal:            SpeechToolBoundary,
				Round:             1,
				FirstRoundHadText: result.text != "",
			}
		}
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
	roundCalls := normalizeRoundToolCalls(r.reply, result.toolCalls)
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
	index, startErr := r.reply.StartToolCallWithMetadata(
		domain.ToolCallRecord{
			ID:        recordID,
			Name:      call.Name,
			Arguments: call.Arguments,
		},
		r.toolMetadata[call.Name],
		r.svc.clock(),
	)
	if startErr != nil {
		r.finish(terminalFailed, startErr)
		return false
	}
	r.pendingFinals = append(r.pendingFinals, index)
	if saveErr := r.svc.store.CheckpointReply(r.stream.ctx, *r.reply); saveErr != nil {
		r.finish(terminalFailed, saveErr)
		return false
	}
	speech := r.takePendingSpeech()
	emitToolCall(r.stream, r.reply, index, speech)
	if r.stream.ctx.Err() != nil {
		r.finish(terminalCancelled, nil)
		return false
	}
	toolResult, exec := r.executeTool(call)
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
		if event.MessageID == "" {
			event.MessageID = r.replyID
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
	finishErr := r.reply.FinishToolCall(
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
	if saveErr := r.svc.store.CheckpointReply(r.stream.ctx, *r.reply); saveErr != nil {
		r.finish(terminalFailed, saveErr)
		return false
	}
	emitToolCall(r.stream, r.reply, index, nil)
	r.pendingFinals = r.pendingFinals[:len(r.pendingFinals)-1]
	r.transient = append(r.transient, ports.ChatMessage{
		Role:       domain.RoleTool,
		Content:    toolResult.Content,
		ToolCallID: call.ID,
		Name:       call.Name,
	})
	return true
}

func (r *generationRun) executeTool(call ports.ToolCall) (ports.ToolResult[ReplyEvent], toolExec) {
	sentBinding, sent := r.sentTools[call.Name]
	if !sent {
		return toolErrorResult[ReplyEvent](fmt.Sprintf("unknown tool %q", call.Name)), toolExec{failed: true}
	}
	currentBinding, available := r.currentToolBinding(call.Name)
	if !available || currentBinding != sentBinding {
		return toolErrorResult[ReplyEvent](
			fmt.Sprintf("tool %q is not available", call.Name),
		), toolExec{failed: true}
	}
	call.Binding = sentBinding
	return r.svc.executeTool(r.stream.ctx, r.tools, call)
}

func (r *generationRun) currentToolBinding(name string) (string, bool) {
	for _, definition := range r.tools.Definitions() {
		if definition.Name == name {
			return definition.Binding, true
		}
	}
	return "", false
}

func (r *generationRun) finish(desired terminalOutcome, cause error) {
	r.svc.finalize(
		r.stream,
		r.reply,
		r.replyID,
		r.startedAt,
		desired,
		r.pendingFinals,
		cause,
		r.stats(),
		r.meter.entries,
		&completionSpeech{
			AlreadyStreamed: !r.toolBoundary,
			Round:           r.technicalRound,
		},
	)
}

func (r *generationRun) takePendingSpeech() *SpeechEvent {
	if r.pendingSpeech == nil {
		return nil
	}
	speech := r.pendingSpeech
	r.pendingSpeech = nil
	return speech
}

func (r *generationRun) stats() *domain.ReplyStats {
	return r.svc.buildReplyStats(
		r.modelName,
		r.profile.LLMProfile,
		r.budget.window,
		r.meter.steps,
	)
}
