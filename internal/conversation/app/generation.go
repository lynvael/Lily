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
	conv *domain.Conversation,
	replyID domain.MessageID,
	userMessageIDs []domain.MessageID,
	model ports.ChatModel,
	profile domain.ModelProfile,
	lock *conversationLock,
) {
	run := newGenerationRun(s, stream, gen, conv, replyID, userMessageIDs, model, profile, lock)
	defer s.end()
	defer stream.finish()
	defer func() {
		// Cleanup follows the current owner and lock, which an exchange move
		// replaces.
		s.mu.Lock()
		if s.gens[run.ownerID] == gen {
			delete(s.gens, run.ownerID)
		}
		delete(s.byReply, replyID)
		s.mu.Unlock()
		s.unlockConversation(run.ownerID, run.lock)
	}()
	defer func() {
		if err := model.Close(); err != nil {
			s.logger.Warn("conversation: close chat model", "error", err)
		}
	}()

	started := ReplyEvent{
		Kind:           ReplyStarted,
		ConversationID: run.ownerID,
		MessageID:      replyID,
		UserMessageIDs: userMessageIDs,
	}
	if err := run.prepare(); err != nil {
		stream.emit(started)
		run.finish(terminalFailed, err)
		return
	}
	started.Speech = &SpeechEvent{
		Signal: SpeechFirstRound,
		Round:  1,
	}
	stream.emit(started)
	run.execute()
}

// generationRun is the local state of one reply generation: the model request
// plan, transient tool-round messages, accumulated stats and the final
// tool-call snapshots still owed to the stream.
type generationRun struct {
	svc            *Service
	stream         *replyStream
	gen            *generation
	conv           *domain.Conversation
	ownerID        domain.ConversationID
	originID       domain.ConversationID
	lock           *conversationLock
	replyID        domain.MessageID
	userMessageIDs []domain.MessageID
	model          ports.ChatModel
	profile        domain.ModelProfile
	tools          ports.ToolExecutor[ReplyEvent]
	modelName      string
	systemPrompt   string
	budget         requestBudget
	transient      []ports.ChatMessage
	meter          replyMeter
	toolMetadata   map[string]*domain.ActivityMetadata
	technicalRound int
	toolBoundary   bool
	pendingSpeech  *SpeechEvent
	// pendingFinals holds tool-call indices whose final snapshot has not
	// been emitted yet; tool calls run sequentially, so it holds at most
	// the call currently in flight.
	pendingFinals []int

	// activeTool names the tool call executing now; an exchange request
	// completes that record on the destination candidate.
	activeTool toolExecution
	// toolTransfer is set when the current tool call committed an exchange
	// move and its completed card was persisted by the transfer transaction.
	toolTransfer *toolTransfer
	// transferUncertain holds a commit failure whose outcome could not be
	// reconciled; the run stops without saving either conversation.
	transferUncertain error
	// moved is the committed result content of the first destination;
	// repeated create_conversation calls return it without another transfer.
	moved *string
}

type toolExecution struct {
	index     int
	startedAt time.Time
}

type toolTransfer struct {
	duration time.Duration
}

func newGenerationRun(
	svc *Service,
	stream *replyStream,
	gen *generation,
	conv *domain.Conversation,
	replyID domain.MessageID,
	userMessageIDs []domain.MessageID,
	model ports.ChatModel,
	profile domain.ModelProfile,
	lock *conversationLock,
) *generationRun {
	return &generationRun{
		svc:            svc,
		stream:         stream,
		gen:            gen,
		conv:           conv,
		ownerID:        conv.ID(),
		originID:       conv.ID(),
		lock:           lock,
		replyID:        replyID,
		userMessageIDs: userMessageIDs,
		model:          model,
		profile:        profile,
	}
}

func (r *generationRun) prepare() error {
	if reporter, ok := r.model.(ports.ModelReporter); ok {
		r.modelName = reporter.ModelName()
	}
	r.tools = r.svc.tools
	definitions := r.tools.Definitions()
	r.toolMetadata = make(map[string]*domain.ActivityMetadata, len(definitions))
	for _, definition := range definitions {
		if definition.Metadata == nil {
			continue
		}
		metadata := *definition.Metadata
		r.toolMetadata[definition.Name] = &metadata
	}
	r.systemPrompt = r.profile.SystemPrompt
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
		r.technicalRound++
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
		if err := r.conv.EndAssistantRound(r.replyID, domain.ActivityBoundaryToolCalls, r.svc.clock()); err != nil {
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
	index, startErr := r.conv.StartToolCallWithMetadata(
		r.replyID,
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
	if saveErr := r.svc.store.Save(r.stream.ctx, r.conv); saveErr != nil {
		r.finish(terminalFailed, saveErr)
		return false
	}
	speech := r.takePendingSpeech()
	emitToolCall(r.stream, r.conv, r.replyID, index, speech)
	if r.stream.ctx.Err() != nil {
		r.finish(terminalCancelled, nil)
		return false
	}
	r.activeTool = toolExecution{index: index, startedAt: r.svc.clock()}
	r.toolTransfer = nil
	r.transferUncertain = nil
	toolResult, exec := r.svc.executeTool(
		r.stream.ctx,
		r.tools,
		call,
		ports.ToolCreateConversationFunc(r.requestCreateConversation),
	)
	r.activeTool = toolExecution{}
	if r.transferUncertain != nil {
		r.finishUnpersisted(r.transferUncertain)
		return false
	}
	transferred := r.toolTransfer != nil
	if transferred {
		// The transfer transaction persisted the completed tool card and the
		// move event was already emitted after the commit.
		exec = toolExec{duration: r.toolTransfer.duration}
	}
	r.meter.recordToolStep(r.stream.ctx, call, exec)
	if !transferred {
		for _, event := range toolResult.Events {
			if isTerminalReplyEvent(event.Kind) {
				r.svc.logger.Warn(
					"conversation: skipping terminal tool event",
					"tool", call.Name,
					"kind", event.Kind,
				)
				continue
			}
			event = sanitizeToolEvent(event)
			if event.ConversationID == "" {
				event.ConversationID = r.conv.ID()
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
	}
	emitToolCall(r.stream, r.conv, r.replyID, index, nil)
	r.pendingFinals = r.pendingFinals[:len(r.pendingFinals)-1]
	r.transient = append(r.transient, ports.ChatMessage{
		Role:       domain.RoleTool,
		Content:    toolResult.Content,
		ToolCallID: call.ID,
		Name:       call.Name,
	})
	if transferred && r.stream.ctx.Err() != nil {
		r.finish(terminalCancelled, nil)
		return false
	}
	return true
}

func (r *generationRun) finishUnpersisted(cause error) {
	r.svc.finishUnpersisted(
		r.stream,
		r.conv,
		r.replyID,
		r.pendingFinals,
		cause,
		r.stats(),
		r.meter.entries,
	)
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
		r.conv,
		r.modelName,
		r.profile.LLMProfile,
		r.budget.window,
		r.meter.steps,
	)
}
