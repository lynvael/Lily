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
	Text           string                // set in ReplyDone
	Err            error                 // set in ReplyFailed
	ConversationID domain.ConversationID // set in ReplyConversationCreated
	Title          string                // set in ReplyConversationCreated
	Stats          *domain.ReplyStats    // set in terminal ReplyDone/ReplyFailed/ReplyCancelled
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

// ErrStopped marks operations rejected after Shutdown began.
var ErrStopped = errors.New("conversation: service stopped")

type generation struct {
	cancel context.CancelFunc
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
	tools       ToolRegistry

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
	s.mu.Lock()
	if s.closed {
		cancel()
	}
	s.active++
	s.gens[conversationID] = &generation{cancel: cancel}
	s.mu.Unlock()

	stream := newReplyStream(genCtx, cancel)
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
	budget, err := planRequestBudget(
		model,
		profile.Params,
		systemPrompt,
		buildHistory(conv),
		definitions,
		s.logger,
	)
	if err != nil {
		s.finalizeFailure(stream, conv, replyID, err, nil, nil)
		return
	}

	var (
		transient []ports.ChatMessage
		steps     []domain.ReplyStep
		entries   []ports.UsageEntry
	)
	buildStats := func() *domain.ReplyStats {
		return s.buildReplyStats(conv, modelName, profile.LLMProfile, budget.window, steps)
	}

	for toolRounds := 0; ; {
		if err := budget.checkTransient(transient); err != nil {
			s.finalizeFailure(stream, conv, replyID, err, buildStats(), entries)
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
			if stream.ctx.Err() != nil {
				s.finalizeCancel(stream, conv, replyID, buildStats(), entries)
				return
			}
			s.finalizeFailure(stream, conv, replyID, roundErr, buildStats(), entries)
			return
		}

		if result.finishReason != ports.FinishToolCalls {
			// Tool-call fragments without a tool_calls finish reason mean the
			// stream ended mid-round; completing silently would drop the calls.
			if len(result.toolCalls) > 0 {
				s.finalizeFailure(
					stream,
					conv,
					replyID,
					errors.New("conversation: stream ended before tool call round completed"),
					buildStats(),
					entries,
				)
				return
			}
			s.finalizeComplete(stream, conv, replyID, buildStats(), entries)
			return
		}
		if len(result.toolCalls) == 0 {
			s.finalizeFailure(
				stream,
				conv,
				replyID,
				errors.New("conversation: model requested tool calls without returning any"),
				buildStats(),
				entries,
			)
			return
		}
		if toolRounds >= maxToolRounds {
			s.finalizeFailure(
				stream,
				conv,
				replyID,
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
		transient = append(transient, ports.ChatMessage{
			Role:      domain.RoleAssistant,
			Content:   result.text,
			ToolCalls: result.toolCalls,
		})
		for _, call := range result.toolCalls {
			if stream.ctx.Err() != nil {
				s.finalizeCancel(stream, conv, replyID, buildStats(), entries)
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
				s.finalizeCancel(stream, conv, replyID, buildStats(), entries)
				return
			}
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
	var calls toolCallAccumulator
	firstSeen := false
	for {
		chunk, err := chatStream.Recv()
		if err != nil {
			result.text = text.String()
			result.toolCalls = calls.result()
			res := finish()
			if errors.Is(err, io.EOF) {
				return res, nil
			}
			return res, err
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
		if chunk.TextDelta == "" {
			continue
		}
		if aerr := conv.AppendAssistantDelta(replyID, chunk.TextDelta, s.clock()); aerr != nil {
			result.text = text.String()
			result.toolCalls = calls.result()
			return finish(), aerr
		}
		if serr := s.store.Save(stream.ctx, conv); serr != nil {
			result.text = text.String()
			result.toolCalls = calls.result()
			return finish(), serr
		}
		stream.emit(ReplyEvent{Kind: ReplyDelta, MessageID: replyID, Delta: chunk.TextDelta})
		text.WriteString(chunk.TextDelta)
	}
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

func (s *Service) finalizeComplete(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
) {
	if err := conv.CompleteAssistantReply(replyID, s.clock(), stats); err != nil {
		s.finalizeFailure(stream, conv, replyID, err, nil, entries)
		return
	}
	if err := s.store.Save(context.WithoutCancel(stream.ctx), conv); err != nil {
		s.drainEvents(conv)
		s.logger.Warn("conversation: save completed reply", "conversation", string(conv.ID()), "error", err)
		s.finalizePersistedFailure(stream, conv.ID(), replyID, err, nil, entries)
		return
	}
	s.drainEvents(conv)
	s.recordUsage(conv.ID(), replyID, entries)
	stream.emit(ReplyEvent{Kind: ReplyDone, MessageID: replyID, Text: messageText(conv, replyID), Stats: stats})
}

func (s *Service) finalizeFailure(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	cause error,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
) {
	if err := conv.FailAssistantReply(replyID, cause.Error(), s.clock(), stats); err != nil {
		s.logger.Warn("conversation: mark reply failed", "conversation", string(conv.ID()), "error", err)
		s.finalizePersistedFailure(stream, conv.ID(), replyID, cause, stats, entries)
		return
	}
	if err := s.store.Save(context.WithoutCancel(stream.ctx), conv); err != nil {
		s.drainEvents(conv)
		s.logger.Warn("conversation: save failed reply", "conversation", string(conv.ID()), "error", err)
		s.finalizePersistedFailure(stream, conv.ID(), replyID, cause, stats, entries)
		return
	}
	s.drainEvents(conv)
	s.recordUsage(conv.ID(), replyID, entries)
	stream.emit(ReplyEvent{Kind: ReplyFailed, MessageID: replyID, Err: cause, Stats: stats})
}

// finalizePersistedFailure fails the still-active reply in the persisted
// aggregate after the in-memory terminal state could not be saved. The caller
// still owns the per-conversation lock, so the snapshot is reconciled without
// racing other writers.
func (s *Service) finalizePersistedFailure(
	stream *replyStream,
	conversationID domain.ConversationID,
	replyID domain.MessageID,
	cause error,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
) {
	if err := s.reconcilePersistedTerminal(stream, conversationID, func(persisted *domain.Conversation) error {
		return persisted.FailAssistantReply(replyID, cause.Error(), s.clock(), stats)
	}); err != nil {
		s.logger.Warn("conversation: reconcile failed reply", "conversation", string(conversationID), "error", err)
	}
	s.recordUsage(conversationID, replyID, entries)
	stream.emit(ReplyEvent{Kind: ReplyFailed, MessageID: replyID, Err: cause, Stats: stats})
}

func (s *Service) finalizeCancel(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	stats *domain.ReplyStats,
	entries []ports.UsageEntry,
) {
	if err := conv.CancelAssistantReply(replyID, s.clock(), stats); err != nil {
		s.finalizeFailure(stream, conv, replyID, err, nil, entries)
		return
	}
	if err := s.store.Save(context.WithoutCancel(stream.ctx), conv); err != nil {
		s.drainEvents(conv)
		s.logger.Warn("conversation: save cancelled reply", "conversation", string(conv.ID()), "error", err)
		if reconcileErr := s.reconcilePersistedTerminal(stream, conv.ID(), func(persisted *domain.Conversation) error {
			return persisted.CancelAssistantReply(replyID, s.clock(), stats)
		}); reconcileErr != nil {
			s.logger.Warn(
				"conversation: reconcile cancelled reply",
				"conversation",
				string(conv.ID()),
				"error",
				reconcileErr,
			)
			s.recordUsage(conv.ID(), replyID, entries)
			stream.emit(ReplyEvent{Kind: ReplyFailed, MessageID: replyID, Err: err, Stats: stats})
			return
		}
	} else {
		s.drainEvents(conv)
	}
	s.recordUsage(conv.ID(), replyID, entries)
	stream.emit(ReplyEvent{Kind: ReplyCancelled, MessageID: replyID, Stats: stats})
}

func (s *Service) reconcilePersistedTerminal(
	stream *replyStream,
	conversationID domain.ConversationID,
	transition func(*domain.Conversation) error,
) error {
	ctx := context.WithoutCancel(stream.ctx)
	persisted, err := s.store.Get(ctx, conversationID)
	if err != nil {
		return fmt.Errorf("load persisted conversation: %w", err)
	}
	if err := transition(persisted); err != nil {
		return fmt.Errorf("apply persisted terminal state: %w", err)
	}
	if err := s.store.Save(ctx, persisted); err != nil {
		return fmt.Errorf("save persisted terminal state: %w", err)
	}
	s.drainEvents(persisted)
	return nil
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

func buildHistory(conv *domain.Conversation) []ports.ChatMessage {
	messages := make([]ports.ChatMessage, 0, len(conv.Messages()))
	for _, m := range conv.Messages() {
		if m.Role() == domain.RoleSystem || m.Status() != domain.MessageCompleted {
			continue
		}
		messages = append(messages, ports.ChatMessage{Role: m.Role(), Content: m.Text()})
	}
	return messages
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
