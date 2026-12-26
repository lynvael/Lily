// Package app implements conversation use cases: creating conversations,
// streaming assistant replies, cancellation and startup recovery.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
)

const (
	defaultTitle  = "New conversation"
	maxToolRounds = 4
)

// ReplyEventKind classifies a reply stream event.
type ReplyEventKind string

const (
	ReplyStarted             ReplyEventKind = "started"
	ReplyDelta               ReplyEventKind = "delta"
	ReplyReasoning           ReplyEventKind = "reasoning"
	ReplyToolCall            ReplyEventKind = "tool_call"
	ReplyDone                ReplyEventKind = "done"
	ReplyFailed              ReplyEventKind = "failed"
	ReplyCancelled           ReplyEventKind = "cancelled"
	ReplyConversationCreated ReplyEventKind = "conversation_created"
)

// ReplyEvent is one event of a reply stream.
type ReplyEvent struct {
	Kind           ReplyEventKind
	MessageID      domain.MessageID
	UserMessageIDs []domain.MessageID // set in ReplyStarted, aligned with sent texts
	Delta          string
	Reasoning      string                 // set in ReplyReasoning
	ToolCall       *domain.ToolCallRecord // set in ReplyToolCall: running then final snapshot
	Text           string                 // set in ReplyDone
	Err            error                  // set in ReplyFailed
	ConversationID domain.ConversationID  // set in ReplyConversationCreated
	Title          string                 // set in ReplyConversationCreated
	Stats          *domain.ReplyStats     // set in terminal ReplyDone/ReplyFailed/ReplyCancelled
}

// ReplyStream delivers reply events to the caller. Recv returns io.EOF after
// the terminal event; Close cancels the generation.
type ReplyStream interface {
	Recv() (ReplyEvent, error)
	Close() error
}

// SendMessageCommand carries one user message.
type SendMessageCommand struct {
	ConversationID domain.ConversationID
	Text           string
	Directive      string // optional transient style directive; not persisted
}

// SendUserMessagesCommand carries a batch of user messages that are appended
// in order before one assistant reply is generated.
type SendUserMessagesCommand struct {
	ConversationID domain.ConversationID
	Texts          []string
	Directive      string // optional transient style directive; not persisted
}

// Option configures a Service.
type Option func(*Service)

func WithLogger(logger *slog.Logger) Option {
	return func(s *Service) { s.logger = logger }
}

func WithClock(clock func() time.Time) Option {
	return func(s *Service) { s.clock = clock }
}

// WithTools adds app tools to the built-in registry; a tool with the same
// name as a built-in shadows it.
func WithTools(registry ToolRegistry) Option {
	return func(s *Service) { s.customTools = registry }
}

// WithUsageRecorder appends reply engine/tool usage to the metering ledger;
// nil disables recording.
func WithUsageRecorder(recorder ports.UsageRecorder) Option {
	return func(s *Service) { s.usage = recorder }
}

// WithReplyPreferences supplies reply preferences such as preserveThinking;
// nil defaults to preserving stored reasoning.
func WithReplyPreferences(prefs ports.ReplyPreferences) Option {
	return func(s *Service) { s.prefs = prefs }
}

// ErrStopped marks operations rejected after Shutdown began.
var ErrStopped = errors.New("conversation: service stopped")

type generation struct {
	cancelFunc context.CancelFunc
	stream     *replyStream
}

// cancel records the cancellation request before stopping the generation so
// the terminal claim observes it when the generation has not settled yet.
func (g *generation) cancel() {
	g.stream.claim.requestCancel()
	g.cancelFunc()
}

type conversationLock struct {
	mu   sync.Mutex
	refs int
}

// Service orchestrates conversation aggregates and chat engines.
type Service struct {
	store       ports.ConversationRepository
	chat        ports.ChatModelFactory
	profiles    ports.ProfileProvider
	logger      *slog.Logger
	clock       func() time.Time
	customTools ToolRegistry
	usage       ports.UsageRecorder
	prefs       ports.ReplyPreferences
	tools       ToolRegistry

	// beforeTerminalClaim is a test seam invoked just before a reply claims its
	// terminal outcome.
	beforeTerminalClaim func()

	mu           sync.Mutex
	locks        map[domain.ConversationID]*conversationLock
	gens         map[domain.ConversationID]*generation
	closed       bool
	active       int
	shutdownDone chan struct{}
	drained      bool
}

func NewService(store ports.ConversationRepository, chat ports.ChatModelFactory, profiles ports.ProfileProvider, opts ...Option) *Service {
	s := &Service{
		store:        store,
		chat:         chat,
		profiles:     profiles,
		logger:       slog.Default(),
		clock:        time.Now,
		locks:        map[domain.ConversationID]*conversationLock{},
		gens:         map[domain.ConversationID]*generation{},
		shutdownDone: make(chan struct{}),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	builtin := NewToolRegistry(&createConversationTool{service: s})
	if s.customTools == nil {
		s.tools = builtin
	} else {
		s.tools = overlayRegistry{primary: s.customTools, fallback: builtin}
	}
	return s
}

// Shutdown stops accepting new operations, cancels active generations and
// waits until in-flight work releases its locks and stops writing. It is
// idempotent and respects ctx.
func (s *Service) Shutdown(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		for _, gen := range s.gens {
			gen.cancel()
		}
		s.maybeCloseShutdownLocked()
	}
	done := s.shutdownDone
	s.mu.Unlock()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) begin() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.active++
	return true
}

func (s *Service) end() {
	s.mu.Lock()
	s.active--
	s.maybeCloseShutdownLocked()
	s.mu.Unlock()
}

func (s *Service) maybeCloseShutdownLocked() {
	if s.closed && s.active == 0 && !s.drained {
		s.drained = true
		close(s.shutdownDone)
	}
}

func (s *Service) isStopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *Service) CreateConversation(ctx context.Context, title string) (domain.Conversation, error) {
	if !s.begin() {
		return domain.Conversation{}, fmt.Errorf("conversation: create: %w", ErrStopped)
	}
	defer s.end()

	normalized := strings.TrimSpace(title)
	if normalized == "" {
		normalized = defaultTitle
	}
	id, err := domain.NewConversationID()
	if err != nil {
		return domain.Conversation{}, fmt.Errorf("conversation: create: %w", err)
	}
	conv, err := domain.NewConversation(id, normalized, s.clock())
	if err != nil {
		return domain.Conversation{}, fmt.Errorf("conversation: create: %w", err)
	}
	if err := s.store.Save(ctx, conv); err != nil {
		return domain.Conversation{}, fmt.Errorf("conversation: save %s: %w", id, err)
	}
	s.drainEvents(conv)
	return *conv, nil
}

func (s *Service) GetConversation(ctx context.Context, id domain.ConversationID) (domain.Conversation, error) {
	if !s.begin() {
		return domain.Conversation{}, fmt.Errorf("conversation: get %s: %w", id, ErrStopped)
	}
	defer s.end()

	conv, err := s.store.Get(ctx, id)
	if err != nil {
		return domain.Conversation{}, fmt.Errorf("conversation: get %s: %w", id, err)
	}
	return *conv, nil
}

func (s *Service) ListConversations(ctx context.Context) ([]ports.ConversationSummary, error) {
	if !s.begin() {
		return nil, fmt.Errorf("conversation: list: %w", ErrStopped)
	}
	defer s.end()

	summaries, err := s.store.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("conversation: list: %w", err)
	}
	return summaries, nil
}

// SendMessage appends the user message, opens a chat stream for the active
// profile and returns a ReplyStream. The returned stream owns the chat model
// and closes it after the terminal event or Close.
func (s *Service) SendMessage(ctx context.Context, cmd SendMessageCommand) (ReplyStream, error) {
	return s.sendUserTexts(ctx, cmd.ConversationID, []string{cmd.Text}, cmd.Directive)
}

// SendUserMessages appends every text as a separate user message in order,
// then starts one assistant reply with the optional transient directive.
func (s *Service) SendUserMessages(ctx context.Context, cmd SendUserMessagesCommand) (ReplyStream, error) {
	return s.sendUserTexts(ctx, cmd.ConversationID, cmd.Texts, cmd.Directive)
}

func (s *Service) sendUserTexts(
	ctx context.Context,
	conversationID domain.ConversationID,
	texts []string,
	directive string,
) (ReplyStream, error) {
	if !s.begin() {
		return nil, fmt.Errorf("conversation: send %s: %w", conversationID, ErrStopped)
	}
	defer s.end()

	lock := s.lockConversation(conversationID)
	handedOff := false
	defer func() {
		if !handedOff {
			s.unlockConversation(conversationID, lock)
		}
	}()
	if s.isStopped() {
		return nil, fmt.Errorf("conversation: send %s: %w", conversationID, ErrStopped)
	}
	if len(texts) == 0 {
		return nil, fmt.Errorf(
			"conversation: send %s: %w: no user messages",
			conversationID,
			domain.ErrEmptyMessage,
		)
	}
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf(
				"conversation: send %s: %w: user message text is empty",
				conversationID,
				domain.ErrEmptyMessage,
			)
		}
	}

	conv, err := s.store.Get(ctx, conversationID)
	if err != nil {
		return nil, fmt.Errorf("conversation: load %s: %w", conversationID, err)
	}

	profile, err := s.profiles.ActiveModelProfile(ctx)
	if err != nil {
		return nil, fmt.Errorf("conversation: send %s: active profile: %w", conversationID, err)
	}
	if profile.LLMProfile == "" {
		return nil, fmt.Errorf("conversation: send %s: no model profile configured", conversationID)
	}
	model, err := s.chat.Build(ctx, profile.LLMProfile)
	if err != nil {
		return nil, fmt.Errorf("conversation: send %s: build chat model: %w", conversationID, err)
	}

	userMessageIDs := make([]domain.MessageID, 0, len(texts))
	for _, text := range texts {
		userMsgID, idErr := domain.NewMessageID()
		if idErr != nil {
			_ = model.Close()
			return nil, fmt.Errorf("conversation: send %s: %w", conversationID, idErr)
		}
		if _, appendErr := conv.AppendUserMessage(userMsgID, text, s.clock()); appendErr != nil {
			_ = model.Close()
			return nil, fmt.Errorf("conversation: send %s: %w", conversationID, appendErr)
		}
		userMessageIDs = append(userMessageIDs, userMsgID)
	}
	replyID, err := domain.NewMessageID()
	if err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send %s: %w", conversationID, err)
	}
	if _, err := conv.BeginAssistantReply(replyID, s.clock()); err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send %s: %w", conversationID, err)
	}
	if err := conv.StartAssistantStreaming(replyID, s.clock()); err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send %s: %w", conversationID, err)
	}
	if err := s.store.Save(ctx, conv); err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send %s: %w", conversationID, err)
	}

	genCtx, cancel := context.WithCancel(context.Background())
	stream := newReplyStream(genCtx, cancel)
	s.mu.Lock()
	if s.closed {
		stream.claim.requestCancel()
		cancel()
	}
	s.active++
	s.gens[conversationID] = &generation{cancelFunc: cancel, stream: stream}
	s.mu.Unlock()

	handedOff = true
	go s.runGeneration(stream, conv, replyID, userMessageIDs, model, profile, directive, lock)
	return stream, nil
}

func (s *Service) CancelGeneration(ctx context.Context, id domain.ConversationID) error {
	if !s.begin() {
		return fmt.Errorf("conversation: cancel %s: %w", id, ErrStopped)
	}
	defer s.end()

	s.mu.Lock()
	gen, ok := s.gens[id]
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("conversation: cancel %s: %w", id, ports.ErrNotFound)
	}
	gen.cancel()
	return nil
}

// DeleteConversation cancels an active generation (if any), waits for it to
// settle and removes the conversation.
func (s *Service) DeleteConversation(ctx context.Context, id domain.ConversationID) error {
	if !s.begin() {
		return fmt.Errorf("conversation: delete %s: %w", id, ErrStopped)
	}
	defer s.end()

	s.mu.Lock()
	gen, ok := s.gens[id]
	s.mu.Unlock()
	if ok {
		gen.cancel()
	}

	lock := s.lockConversation(id)
	defer s.unlockConversation(id, lock)

	if err := s.store.Delete(ctx, id); err != nil {
		return fmt.Errorf("conversation: delete %s: %w", id, err)
	}
	return nil
}

// RecordAssistantMessage records a completed assistant message without a user
// message or chat generation. It respects the single active generation rule.
func (s *Service) RecordAssistantMessage(ctx context.Context, conversationID domain.ConversationID, text string) (domain.MessageID, error) {
	if !s.begin() {
		return "", fmt.Errorf("conversation: record assistant message %s: %w", conversationID, ErrStopped)
	}
	defer s.end()

	lock := s.lockConversation(conversationID)
	defer s.unlockConversation(conversationID, lock)

	conv, err := s.store.Get(ctx, conversationID)
	if err != nil {
		return "", fmt.Errorf("conversation: record assistant message %s: %w", conversationID, err)
	}
	id, err := domain.NewMessageID()
	if err != nil {
		return "", fmt.Errorf("conversation: record assistant message %s: %w", conversationID, err)
	}
	if _, err := conv.AppendAssistantMessage(id, text, s.clock()); err != nil {
		return "", fmt.Errorf("conversation: record assistant message %s: %w", conversationID, err)
	}
	if err := s.store.Save(ctx, conv); err != nil {
		return "", fmt.Errorf("conversation: record assistant message %s: %w", conversationID, err)
	}
	s.drainEvents(conv)
	return id, nil
}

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

	modelName := ""
	if reporter, ok := model.(ports.ModelReporter); ok {
		modelName = reporter.ModelName()
	}
	tools := s.tools
	definitions := tools.Definitions()
	systemPrompt := effectiveSystemPrompt(profile.SystemPrompt, directive)
	preserveThinking := s.preserveThinking(stream.ctx)
	budget, err := planRequestBudget(
		model,
		profile.Params,
		systemPrompt,
		buildHistory(conv, preserveThinking),
		definitions,
		s.logger,
	)
	if err != nil {
		s.finalize(stream, conv, replyID, terminalFailed, nil, err, nil, nil)
		return
	}

	var (
		transient []ports.ChatMessage
		steps     []domain.ReplyStep
		entries   []ports.UsageEntry
		// pendingFinals holds tool-call indices whose final snapshot has not
		// been emitted yet; tool calls run sequentially, so it holds at most
		// the call currently in flight.
		pendingFinals []int
	)
	buildStats := func() *domain.ReplyStats {
		return s.buildReplyStats(conv, modelName, profile.LLMProfile, budget.window, steps)
	}

	for toolRounds := 0; ; {
		if err := budget.checkTransient(transient); err != nil {
			s.finalize(stream, conv, replyID, terminalFailed, pendingFinals, err, buildStats(), entries)
			return
		}
		messages := budget.messages
		if len(transient) > 0 {
			messages = make([]ports.ChatMessage, 0, len(budget.messages)+len(transient))
			messages = append(messages, budget.messages...)
			messages = append(messages, transient...)
		}
		result, roundErr := s.streamRound(stream, conv, replyID, model, ports.ChatRequest{
			SystemPrompt: systemPrompt,
			Messages:     messages,
			Params:       budget.params,
			Tools:        budget.tools,
		})
		failed := roundErr != nil
		steps = append(steps, domain.ReplyStep{
			Kind:         domain.StepModel,
			Failed:       failed,
			Duration:     result.duration,
			FirstOutput:  result.firstOutput,
			Usage:        usageFromPorts(result.usage),
			UsageKnown:   result.usageKnown,
			FinishReason: string(result.finishReason),
		})
		entries = append(entries, ports.UsageEntry{
			Kind:        domain.UsageKindLLM,
			Outcome:     modelStepOutcome(failed, stream.ctx),
			Duration:    result.duration,
			TTFT:        result.firstOutput,
			Tokens:      result.usage,
			TokensKnown: result.usageKnown,
		})
		if roundErr != nil {
			s.finalize(stream, conv, replyID, terminalFailed, pendingFinals, roundErr, buildStats(), entries)
			return
		}

		if result.finishReason != ports.FinishToolCalls {
			// Tool-call fragments without a tool_calls finish reason mean the
			// stream ended mid-round; completing silently would drop the calls.
			if len(result.toolCalls) > 0 {
				s.finalize(
					stream,
					conv,
					replyID,
					terminalFailed,
					pendingFinals,
					errors.New("conversation: stream ended before tool call round completed"),
					buildStats(),
					entries,
				)
				return
			}
			s.finalize(stream, conv, replyID, terminalComplete, pendingFinals, nil, buildStats(), entries)
			return
		}
		if len(result.toolCalls) == 0 {
			s.finalize(
				stream,
				conv,
				replyID,
				terminalFailed,
				pendingFinals,
				errors.New("conversation: model requested tool calls without returning any"),
				buildStats(),
				entries,
			)
			return
		}
		if toolRounds >= maxToolRounds {
			s.finalize(
				stream,
				conv,
				replyID,
				terminalFailed,
				pendingFinals,
				fmt.Errorf("conversation: tool loop exceeded %d rounds", maxToolRounds),
				buildStats(),
				entries,
			)
			return
		}
		toolRounds++

		// Text streamed in a tool-call round stays visible in the same
		// assistant message (deltas were already emitted and persisted);
		// only the assistant tool-call message and tool results are transient.
		// The round's reasoning goes back with the tool-call message regardless
		// of the history replay setting.
		roundCalls := normalizeRoundToolCalls(conv, replyID, result.toolCalls)
		wireCalls := make([]ports.ToolCall, 0, len(roundCalls))
		for _, roundCall := range roundCalls {
			wireCalls = append(wireCalls, roundCall.call)
		}
		transient = append(transient, ports.ChatMessage{
			Role:             domain.RoleAssistant,
			Content:          result.text,
			ReasoningContent: result.reasoning,
			ToolCalls:        wireCalls,
		})
		for _, roundCall := range roundCalls {
			call := roundCall.call
			if stream.ctx.Err() != nil {
				s.finalize(stream, conv, replyID, terminalCancelled, pendingFinals, nil, buildStats(), entries)
				return
			}
			index, startErr := conv.StartToolCall(replyID, domain.ToolCallRecord{
				ID:        roundCall.recordID,
				Name:      call.Name,
				Arguments: call.Arguments,
			}, s.clock())
			if startErr != nil {
				s.finalize(stream, conv, replyID, terminalFailed, pendingFinals, startErr, buildStats(), entries)
				return
			}
			pendingFinals = append(pendingFinals, index)
			if saveErr := s.store.Save(stream.ctx, conv); saveErr != nil {
				s.finalize(stream, conv, replyID, terminalFailed, pendingFinals, saveErr, buildStats(), entries)
				return
			}
			emitToolCall(stream, conv, replyID, index)
			if stream.ctx.Err() != nil {
				s.finalize(stream, conv, replyID, terminalCancelled, pendingFinals, nil, buildStats(), entries)
				return
			}
			toolResult, exec := s.executeTool(stream.ctx, tools, call)
			steps = append(steps, domain.ReplyStep{
				Kind:     domain.StepTool,
				Tool:     call.Name,
				Failed:   exec.failed,
				Duration: exec.duration,
			})
			entries = append(entries, ports.UsageEntry{
				Kind:     domain.UsageKindTool,
				Tool:     call.Name,
				Outcome:  toolStepOutcome(exec.failed, stream.ctx),
				Duration: exec.duration,
			})
			for _, event := range toolResult.Events {
				if isTerminalReplyEvent(event.Kind) {
					s.logger.Warn(
						"conversation: skipping terminal tool event",
						"tool", call.Name,
						"kind", event.Kind,
					)
					continue
				}
				stream.emit(event)
			}
			if stream.ctx.Err() != nil {
				s.finalize(stream, conv, replyID, terminalCancelled, pendingFinals, nil, buildStats(), entries)
				return
			}
			status := domain.ToolCallCompleted
			if exec.failed {
				status = domain.ToolCallFailed
			}
			finishErr := conv.FinishToolCall(
				replyID,
				index,
				toolResult.Content,
				status,
				toolResult.IsError,
				exec.duration,
				false,
				s.clock(),
			)
			if finishErr != nil {
				s.finalize(stream, conv, replyID, terminalFailed, pendingFinals, finishErr, buildStats(), entries)
				return
			}
			if saveErr := s.store.Save(stream.ctx, conv); saveErr != nil {
				s.finalize(stream, conv, replyID, terminalFailed, pendingFinals, saveErr, buildStats(), entries)
				return
			}
			emitToolCall(stream, conv, replyID, index)
			pendingFinals = pendingFinals[:len(pendingFinals)-1]
			transient = append(transient, ports.ChatMessage{
				Role:       domain.RoleTool,
				Content:    toolResult.Content,
				ToolCallID: call.ID,
				Name:       call.Name,
			})
		}
	}
}

func (s *Service) buildReplyStats(
	conv *domain.Conversation,
	modelName string,
	profileID engines.ProfileID,
	window int,
	steps []domain.ReplyStep,
) *domain.ReplyStats {
	if len(steps) == 0 {
		return nil
	}
	stats, err := domain.NewReplyStats(modelName, string(profileID), window, steps)
	if err != nil {
		s.logger.Warn("conversation: invalid reply stats", "conversation", string(conv.ID()), "error", err)
		return nil
	}
	return stats
}

func usageFromPorts(usage ports.TokenUsage) domain.Usage {
	return domain.Usage{
		PromptTokens:       usage.PromptTokens,
		CompletionTokens:   usage.CompletionTokens,
		TotalTokens:        usage.PromptTokens + usage.CompletionTokens,
		CachedPromptTokens: usage.CachedPromptTokens,
		CacheWriteTokens:   usage.CacheWriteTokens,
		ReasoningTokens:    usage.ReasoningTokens,
	}
}

func modelStepOutcome(failed bool, ctx context.Context) domain.UsageOutcome {
	if !failed {
		return domain.UsageOutcomeOK
	}
	if ctx.Err() != nil {
		return domain.UsageOutcomeCancelled
	}
	return domain.UsageOutcomeFailed
}

func toolStepOutcome(failed bool, ctx context.Context) domain.UsageOutcome {
	if ctx.Err() != nil {
		return domain.UsageOutcomeCancelled
	}
	if failed {
		return domain.UsageOutcomeFailed
	}
	return domain.UsageOutcomeOK
}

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
				stream.emit(ReplyEvent{
					Kind:      ReplyReasoning,
					MessageID: replyID,
					Reasoning: accepted,
				})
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
		stream.emit(ReplyEvent{Kind: ReplyDelta, MessageID: replyID, Delta: chunk.TextDelta})
		text.WriteString(chunk.TextDelta)
	}
}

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
	replyID domain.MessageID,
	records []domain.ToolCallRecord,
) {
	for i := range records {
		rec := records[i]
		stream.emitCritical(ReplyEvent{Kind: ReplyToolCall, MessageID: replyID, ToolCall: &rec})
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
	ev := ReplyEvent{Kind: ReplyToolCall, MessageID: replyID, ToolCall: &rec}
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

// finalize claims the reply's single terminal outcome before mutating the
// aggregate. A cancellation requested before the claim wins over the desired
// outcome; a claim made first makes later cancellation requests no-ops. The
// claimed decision drives both persistence and the terminal event.
func (s *Service) finalize(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	desired terminalOutcome,
	pendingFinals []int,
	cause error,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
) {
	if s.beforeTerminalClaim != nil {
		s.beforeTerminalClaim()
	}
	outcome, claimed := stream.claim.claim(desired)
	if !claimed {
		return
	}
	switch outcome {
	case terminalCancelled:
		s.finishCancelled(stream, conv, replyID, pendingFinals, stats, entries)
	case terminalFailed:
		s.finishFailed(stream, conv, replyID, pendingFinals, cause, stats, entries)
	default:
		s.finishCompleted(stream, conv, replyID, stats, entries)
	}
}

func (s *Service) finishCompleted(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
) {
	if err := conv.CompleteAssistantReply(replyID, s.clock(), stats); err != nil {
		s.finishFailed(stream, conv, replyID, nil, err, nil, entries)
		return
	}
	if err := s.store.Save(context.WithoutCancel(stream.ctx), conv); err != nil {
		s.drainEvents(conv)
		s.logger.Warn("conversation: save completed reply", "conversation", string(conv.ID()), "error", err)
		s.finalizePersistedFailure(stream, conv.ID(), replyID, nil, err, nil, entries, nil)
		return
	}
	s.drainEvents(conv)
	s.recordUsage(conv.ID(), replyID, entries)
	stream.emitCritical(ReplyEvent{Kind: ReplyDone, MessageID: replyID, Text: messageText(conv, replyID), Stats: stats})
}

func (s *Service) finishFailed(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	pendingFinals []int,
	cause error,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
) {
	if err := conv.FailAssistantReply(replyID, cause.Error(), s.clock(), stats); err != nil {
		s.logger.Warn("conversation: mark reply failed", "conversation", string(conv.ID()), "error", err)
		s.finalizePersistedFailure(stream, conv.ID(), replyID, pendingFinals, cause, stats, entries, nil)
		return
	}
	localFinal := toolCallRecords(conv, replyID, pendingFinals)
	if err := s.store.Save(context.WithoutCancel(stream.ctx), conv); err != nil {
		s.drainEvents(conv)
		s.logger.Warn("conversation: save failed reply", "conversation", string(conv.ID()), "error", err)
		s.finalizePersistedFailure(stream, conv.ID(), replyID, pendingFinals, cause, stats, entries, localFinal)
		return
	}
	s.drainEvents(conv)
	emitFinalToolCalls(stream, replyID, localFinal)
	s.recordUsage(conv.ID(), replyID, entries)
	stream.emitCritical(ReplyEvent{Kind: ReplyFailed, MessageID: replyID, Err: cause, Stats: stats})
}

// finalizePersistedFailure fails the still-active reply in the persisted
// aggregate after the in-memory terminal state could not be saved. The caller
// still owns the per-conversation lock, so the snapshot is reconciled without
// racing other writers. localFinal carries the locally finalized tool-call
// snapshots and is emitted when reconciliation cannot provide a saved state.
func (s *Service) finalizePersistedFailure(
	stream *replyStream,
	conversationID domain.ConversationID,
	replyID domain.MessageID,
	pendingFinals []int,
	cause error,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
	localFinal []domain.ToolCallRecord,
) {
	persisted, err := s.reconcilePersistedTerminal(stream, conversationID, func(persisted *domain.Conversation) error {
		return persisted.FailAssistantReply(replyID, cause.Error(), s.clock(), stats)
	})
	if err != nil {
		s.logger.Warn("conversation: reconcile failed reply", "conversation", string(conversationID), "error", err)
		emitFinalToolCalls(stream, replyID, localFinal)
	} else {
		emitFinalToolCalls(stream, replyID, toolCallRecords(persisted, replyID, pendingFinals))
	}
	s.recordUsage(conversationID, replyID, entries)
	stream.emitCritical(ReplyEvent{Kind: ReplyFailed, MessageID: replyID, Err: cause, Stats: stats})
}

func (s *Service) finishCancelled(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	pendingFinals []int,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
) {
	if err := conv.CancelAssistantReply(replyID, s.clock(), stats); err != nil {
		s.finishFailed(stream, conv, replyID, pendingFinals, err, nil, entries)
		return
	}
	localFinal := toolCallRecords(conv, replyID, pendingFinals)
	if err := s.store.Save(context.WithoutCancel(stream.ctx), conv); err != nil {
		s.drainEvents(conv)
		s.logger.Warn("conversation: save cancelled reply", "conversation", string(conv.ID()), "error", err)
		persisted, reconcileErr := s.reconcilePersistedTerminal(stream, conv.ID(), func(persisted *domain.Conversation) error {
			return persisted.CancelAssistantReply(replyID, s.clock(), stats)
		})
		if reconcileErr != nil {
			s.logger.Warn(
				"conversation: reconcile cancelled reply",
				"conversation",
				string(conv.ID()),
				"error",
				reconcileErr,
			)
			emitFinalToolCalls(stream, replyID, localFinal)
			s.recordUsage(conv.ID(), replyID, entries)
			stream.emitCritical(ReplyEvent{Kind: ReplyFailed, MessageID: replyID, Err: err, Stats: stats})
			return
		}
		emitFinalToolCalls(stream, replyID, toolCallRecords(persisted, replyID, pendingFinals))
	} else {
		s.drainEvents(conv)
		emitFinalToolCalls(stream, replyID, localFinal)
	}
	s.recordUsage(conv.ID(), replyID, entries)
	stream.emitCritical(ReplyEvent{Kind: ReplyCancelled, MessageID: replyID, Stats: stats})
}

func (s *Service) reconcilePersistedTerminal(
	stream *replyStream,
	conversationID domain.ConversationID,
	transition func(*domain.Conversation) error,
) (*domain.Conversation, error) {
	ctx := context.WithoutCancel(stream.ctx)
	persisted, err := s.store.Get(ctx, conversationID)
	if err != nil {
		return nil, fmt.Errorf("load persisted conversation: %w", err)
	}
	if err := transition(persisted); err != nil {
		return nil, fmt.Errorf("apply persisted terminal state: %w", err)
	}
	if err := s.store.Save(ctx, persisted); err != nil {
		return nil, fmt.Errorf("save persisted terminal state: %w", err)
	}
	s.drainEvents(persisted)
	return persisted, nil
}

const usageRecordTimeout = 2 * time.Second

func (s *Service) recordUsage(
	conversationID domain.ConversationID,
	messageID domain.MessageID,
	entries []ports.UsageEntry,
) {
	if s.usage == nil || len(entries) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), usageRecordTimeout)
	defer cancel()
	if err := s.usage.RecordUsage(ctx, conversationID, messageID, entries); err != nil {
		s.logger.Warn(
			"usage: record reply",
			"conversation", string(conversationID),
			"message", string(messageID),
			"error", err,
		)
	}
}

func (s *Service) lockConversation(id domain.ConversationID) *conversationLock {
	s.mu.Lock()
	lock, ok := s.locks[id]
	if !ok {
		lock = &conversationLock{}
		s.locks[id] = lock
	}
	lock.refs++
	s.mu.Unlock()
	lock.mu.Lock()
	return lock
}

func (s *Service) unlockConversation(id domain.ConversationID, lock *conversationLock) {
	lock.mu.Unlock()
	s.mu.Lock()
	lock.refs--
	if lock.refs == 0 {
		delete(s.locks, id)
	}
	s.mu.Unlock()
}

func (s *Service) drainEvents(conv *domain.Conversation) {
	for range conv.PullEvents() {
	}
}

func messageText(conv *domain.Conversation, id domain.MessageID) string {
	if m, ok := conv.Message(id); ok {
		return m.Text()
	}
	return ""
}

func buildHistory(conv *domain.Conversation, preserveThinking bool) []ports.ChatMessage {
	messages := make([]ports.ChatMessage, 0, len(conv.Messages()))
	for _, m := range conv.Messages() {
		if m.Role() == domain.RoleSystem || m.Status() != domain.MessageCompleted {
			continue
		}
		message := ports.ChatMessage{Role: m.Role(), Content: m.Text()}
		if preserveThinking && m.Role() == domain.RoleAssistant {
			message.ReasoningContent = m.Reasoning()
		}
		messages = append(messages, message)
	}
	return messages
}

const replyPreferenceTimeout = 2 * time.Second

// preserveThinking is read once per reply so a settings change applies from
// the next reply; read errors fall back to the default (preserve).
func (s *Service) preserveThinking(ctx context.Context) bool {
	if s.prefs == nil {
		return true
	}
	readCtx, cancel := context.WithTimeout(ctx, replyPreferenceTimeout)
	defer cancel()
	preserve, err := s.prefs.PreserveThinking(readCtx)
	if err != nil {
		s.logger.Warn("conversation: read preserve thinking preference, using default", "error", err)
		return true
	}
	return preserve
}

func effectiveSystemPrompt(base, directive string) string {
	directive = strings.TrimSpace(directive)
	if directive == "" {
		return base
	}
	base = strings.TrimSpace(base)
	if base == "" {
		return directive
	}
	return base + "\n\n" + directive
}
