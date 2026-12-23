// Package app implements conversation use cases: creating conversations,
// streaming assistant replies, cancellation and external turns.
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
	Delta          string
	Text           string                // set in ReplyDone
	Err            error                 // set in ReplyFailed
	ConversationID domain.ConversationID // set in ReplyConversationCreated
	Title          string                // set in ReplyConversationCreated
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
	return func(s *Service) { s.tools = registry }
}

// ErrStopped marks operations rejected after Shutdown began.
var ErrStopped = errors.New("conversation: service stopped")

type generation struct {
	cancel context.CancelFunc
}

// Service orchestrates conversation aggregates and chat engines.
type Service struct {
	store    ports.ConversationRepository
	chat     ports.ChatModelFactory
	profiles ports.ProfileProvider
	logger   *slog.Logger
	clock    func() time.Time
	tools    ToolRegistry

	mu           sync.Mutex
	locks        map[domain.ConversationID]*sync.Mutex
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
		locks:        map[domain.ConversationID]*sync.Mutex{},
		gens:         map[domain.ConversationID]*generation{},
		shutdownDone: make(chan struct{}),
	}
	for _, opt := range opts {
		opt(s)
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
	if !s.begin() {
		return nil, fmt.Errorf("conversation: send %s: %w", cmd.ConversationID, ErrStopped)
	}
	defer s.end()

	lock := s.convLock(cmd.ConversationID)
	lock.Lock()
	handedOff := false
	defer func() {
		if !handedOff {
			lock.Unlock()
		}
	}()
	if s.isStopped() {
		return nil, fmt.Errorf("conversation: send %s: %w", cmd.ConversationID, ErrStopped)
	}
	if strings.TrimSpace(cmd.Text) == "" {
		return nil, fmt.Errorf(
			"conversation: send %s: %w: user message text is empty",
			cmd.ConversationID,
			domain.ErrEmptyMessage,
		)
	}

	conv, err := s.store.Get(ctx, cmd.ConversationID)
	if err != nil {
		return nil, fmt.Errorf("conversation: load %s: %w", cmd.ConversationID, err)
	}

	profile, err := s.profiles.ActiveModelProfile(ctx)
	if err != nil {
		return nil, fmt.Errorf("conversation: send %s: active profile: %w", cmd.ConversationID, err)
	}
	if profile.LLMProfile == "" {
		return nil, fmt.Errorf("conversation: send %s: no model profile configured", cmd.ConversationID)
	}
	model, err := s.chat.Build(ctx, profile.LLMProfile)
	if err != nil {
		return nil, fmt.Errorf("conversation: send %s: build chat model: %w", cmd.ConversationID, err)
	}

	userMsgID, err := domain.NewMessageID()
	if err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send %s: %w", cmd.ConversationID, err)
	}
	if _, err := conv.AppendUserMessage(userMsgID, cmd.Text, s.clock()); err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send %s: %w", cmd.ConversationID, err)
	}
	replyID, err := domain.NewMessageID()
	if err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send %s: %w", cmd.ConversationID, err)
	}
	if _, err := conv.BeginAssistantReply(replyID, s.clock()); err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send %s: %w", cmd.ConversationID, err)
	}
	if err := conv.StartAssistantStreaming(replyID, s.clock()); err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send %s: %w", cmd.ConversationID, err)
	}
	if err := s.store.Save(ctx, conv); err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send %s: %w", cmd.ConversationID, err)
	}

	genCtx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	if s.closed {
		cancel()
	}
	s.active++
	s.gens[cmd.ConversationID] = &generation{cancel: cancel}
	s.mu.Unlock()

	stream := newReplyStream(genCtx, cancel)
	handedOff = true
	go s.runGeneration(stream, conv, replyID, model, profile, cmd.Directive)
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

	lock := s.convLock(id)
	lock.Lock()
	defer lock.Unlock()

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

	lock := s.convLock(conversationID)
	lock.Lock()
	defer lock.Unlock()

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

// BeginExternalTurnCommand starts a turn whose assistant reply is produced
// by an external system instead of a ChatModel.
type BeginExternalTurnCommand struct {
	ConversationID domain.ConversationID
	UserText       string
}

// ExternalTurn lets an external system drive one assistant reply through the
// aggregate invariants.
type ExternalTurn interface {
	MessageID() domain.MessageID
	AppendDelta(delta string) error
	Complete(text string) error
	Fail(reason string) error
	Cancel() error
}

func (s *Service) BeginExternalTurn(ctx context.Context, cmd BeginExternalTurnCommand) (ExternalTurn, error) {
	if !s.begin() {
		return nil, fmt.Errorf("conversation: external turn %s: %w", cmd.ConversationID, ErrStopped)
	}
	defer s.end()

	conv, err := s.store.Get(ctx, cmd.ConversationID)
	if err != nil {
		return nil, fmt.Errorf("conversation: external turn %s: %w", cmd.ConversationID, err)
	}
	userMsgID, err := domain.NewMessageID()
	if err != nil {
		return nil, fmt.Errorf("conversation: external turn %s: %w", cmd.ConversationID, err)
	}
	if _, err := conv.AppendUserMessage(userMsgID, cmd.UserText, s.clock()); err != nil {
		return nil, fmt.Errorf("conversation: external turn %s: %w", cmd.ConversationID, err)
	}
	replyID, err := domain.NewMessageID()
	if err != nil {
		return nil, fmt.Errorf("conversation: external turn %s: %w", cmd.ConversationID, err)
	}
	if _, err := conv.BeginAssistantReply(replyID, s.clock()); err != nil {
		return nil, fmt.Errorf("conversation: external turn %s: %w", cmd.ConversationID, err)
	}
	if err := s.store.Save(ctx, conv); err != nil {
		return nil, fmt.Errorf("conversation: external turn %s: %w", cmd.ConversationID, err)
	}

	return &externalTurn{
		service: s,
		conv:    conv,
		replyID: replyID,
	}, nil
}

type externalTurn struct {
	mu       sync.Mutex
	service  *Service
	conv     *domain.Conversation
	replyID  domain.MessageID
	started  bool
	finished bool
}

func (t *externalTurn) MessageID() domain.MessageID { return t.replyID }

func (t *externalTurn) AppendDelta(delta string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.finished {
		return fmt.Errorf("%w: external turn %s already finished", domain.ErrInvalidMessageState, t.replyID)
	}
	if !t.service.begin() {
		return fmt.Errorf("conversation: external turn %s: %w", t.replyID, ErrStopped)
	}
	defer t.service.end()
	if delta == "" {
		return nil
	}
	if err := t.ensureStreaming(); err != nil {
		return err
	}
	if err := t.conv.AppendAssistantDelta(t.replyID, delta, t.service.clock()); err != nil {
		return fmt.Errorf("conversation: external turn %s: %w", t.replyID, err)
	}
	if err := t.save(); err != nil {
		return err
	}
	return nil
}

func (t *externalTurn) Complete(text string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.finished {
		return fmt.Errorf("%w: external turn %s already finished", domain.ErrInvalidMessageState, t.replyID)
	}
	if !t.service.begin() {
		return fmt.Errorf("conversation: external turn %s: %w", t.replyID, ErrStopped)
	}
	defer t.service.end()
	if err := t.ensureStreaming(); err != nil {
		return err
	}
	// Deltas already accumulated win; text is only used when nothing was streamed.
	if text != "" && messageText(t.conv, t.replyID) == "" {
		if err := t.conv.AppendAssistantDelta(t.replyID, text, t.service.clock()); err != nil {
			return fmt.Errorf("conversation: external turn %s: %w", t.replyID, err)
		}
	}
	if err := t.conv.CompleteAssistantReply(t.replyID, t.service.clock()); err != nil {
		return fmt.Errorf("conversation: external turn %s: %w", t.replyID, err)
	}
	if err := t.save(); err != nil {
		return err
	}
	t.finish()
	return nil
}

func (t *externalTurn) Fail(reason string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.finished {
		return fmt.Errorf("%w: external turn %s already finished", domain.ErrInvalidMessageState, t.replyID)
	}
	if !t.service.begin() {
		return fmt.Errorf("conversation: external turn %s: %w", t.replyID, ErrStopped)
	}
	defer t.service.end()
	if err := t.ensureStreaming(); err != nil {
		return err
	}
	if err := t.conv.FailAssistantReply(t.replyID, reason, t.service.clock()); err != nil {
		return fmt.Errorf("conversation: external turn %s: %w", t.replyID, err)
	}
	if err := t.save(); err != nil {
		return err
	}
	t.finish()
	return nil
}

func (t *externalTurn) Cancel() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.finished {
		return fmt.Errorf("%w: external turn %s already finished", domain.ErrInvalidMessageState, t.replyID)
	}
	if !t.service.begin() {
		return fmt.Errorf("conversation: external turn %s: %w", t.replyID, ErrStopped)
	}
	defer t.service.end()
	if err := t.conv.CancelAssistantReply(t.replyID, t.service.clock()); err != nil {
		return fmt.Errorf("conversation: external turn %s: %w", t.replyID, err)
	}
	if err := t.save(); err != nil {
		return err
	}
	t.finish()
	return nil
}

func (t *externalTurn) ensureStreaming() error {
	if t.started {
		return nil
	}
	if err := t.conv.StartAssistantStreaming(t.replyID, t.service.clock()); err != nil {
		return fmt.Errorf("conversation: external turn %s: %w", t.replyID, err)
	}
	t.started = true
	return nil
}

func (t *externalTurn) save() error {
	if err := t.service.store.Save(context.WithoutCancel(context.Background()), t.conv); err != nil {
		return fmt.Errorf("conversation: external turn %s: save: %w", t.replyID, err)
	}
	return nil
}

func (t *externalTurn) finish() {
	t.finished = true
}

func (s *Service) runGeneration(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	model ports.ChatModel,
	profile domain.ModelProfile,
	directive string,
) {
	defer s.end()
	defer stream.finish()
	defer func() {
		s.mu.Lock()
		delete(s.gens, conv.ID())
		s.mu.Unlock()
		s.convLock(conv.ID()).Unlock()
	}()
	defer func() {
		if err := model.Close(); err != nil {
			s.logger.Warn("conversation: close chat model", "error", err)
		}
	}()

	stream.emit(ReplyEvent{Kind: ReplyStarted, MessageID: replyID})

	tools := s.turnTools(stream)
	definitions := tools.Definitions()
	systemPrompt := effectiveSystemPrompt(profile.SystemPrompt, directive)
	history := buildHistory(conv)

	for toolRounds := 0; ; {
		result, err := s.streamRound(stream, conv, replyID, model, ports.ChatRequest{
			SystemPrompt: systemPrompt,
			Messages:     history,
			Params:       profile.Params,
			Tools:        definitions,
		})
		if err != nil {
			if stream.ctx.Err() != nil {
				s.finalizeCancel(stream, conv, replyID)
				return
			}
			s.finalizeFailure(stream, conv, replyID, err)
			return
		}

		if result.finishReason != ports.FinishToolCalls {
			// Tool-call fragments without a tool_calls finish reason mean the
			// stream ended mid-round; completing silently would drop the calls.
			if len(result.toolCalls) > 0 {
				s.finalizeFailure(stream, conv, replyID, errors.New("conversation: stream ended before tool call round completed"))
				return
			}
			s.finalizeComplete(stream, conv, replyID)
			return
		}
		if len(result.toolCalls) == 0 {
			s.finalizeFailure(stream, conv, replyID, errors.New("conversation: model requested tool calls without returning any"))
			return
		}
		if toolRounds >= maxToolRounds {
			s.finalizeFailure(stream, conv, replyID, fmt.Errorf("conversation: tool loop exceeded %d rounds", maxToolRounds))
			return
		}
		toolRounds++

		// Text streamed in a tool-call round stays visible in the same
		// assistant message (deltas were already emitted and persisted);
		// only the assistant tool-call message and tool results are transient.
		history = append(history, ports.ChatMessage{
			Role:      domain.RoleAssistant,
			Content:   result.text,
			ToolCalls: result.toolCalls,
		})
		for _, call := range result.toolCalls {
			if stream.ctx.Err() != nil {
				s.finalizeCancel(stream, conv, replyID)
				return
			}
			toolResult := s.executeTool(stream.ctx, tools, call)
			if stream.ctx.Err() != nil {
				s.finalizeCancel(stream, conv, replyID)
				return
			}
			history = append(history, ports.ChatMessage{
				Role:       domain.RoleTool,
				Content:    toolResult.Content,
				ToolCallID: call.ID,
				Name:       call.Name,
			})
		}
	}
}

type roundResult struct {
	text         string
	toolCalls    []ports.ToolCall
	finishReason ports.FinishReason
}

func (s *Service) streamRound(
	stream *replyStream,
	conv *domain.Conversation,
	replyID domain.MessageID,
	model ports.ChatModel,
	req ports.ChatRequest,
) (roundResult, error) {
	chatStream, err := model.Stream(stream.ctx, req)
	if err != nil {
		return roundResult{}, err
	}
	defer func() { _ = chatStream.Close() }()

	var result roundResult
	var text strings.Builder
	var calls toolCallAccumulator
	for {
		chunk, err := chatStream.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				result.text = text.String()
				result.toolCalls = calls.result()
				return result, nil
			}
			return roundResult{}, err
		}
		if chunk.FinishReason != "" {
			result.finishReason = chunk.FinishReason
		}
		for _, delta := range chunk.ToolCalls {
			calls.add(delta)
		}
		if chunk.TextDelta == "" {
			continue
		}
		if aerr := conv.AppendAssistantDelta(replyID, chunk.TextDelta, s.clock()); aerr != nil {
			return roundResult{}, aerr
		}
		if serr := s.store.Save(stream.ctx, conv); serr != nil {
			return roundResult{}, serr
		}
		stream.emit(ReplyEvent{Kind: ReplyDelta, MessageID: replyID, Delta: chunk.TextDelta})
		text.WriteString(chunk.TextDelta)
	}
}

func (s *Service) executeTool(ctx context.Context, tools ToolRegistry, call ports.ToolCall) ToolResult {
	tool, ok := tools.Lookup(call.Name)
	if !ok {
		return errorToolResult(fmt.Sprintf("unknown tool %q", call.Name))
	}
	if !isJSONObject(call.Arguments) {
		return errorToolResult(fmt.Sprintf("invalid arguments for tool %q: expected a JSON object", call.Name))
	}
	result, err := tool.Execute(ctx, call)
	if err != nil {
		return errorToolResult(fmt.Sprintf("tool %q failed: %v", call.Name, err))
	}
	if result.IsError && result.Content == "" {
		result.Content = encodeToolError(fmt.Sprintf("tool %q failed", call.Name))
	}
	return result
}

func (s *Service) turnTools(stream *replyStream) ToolRegistry {
	builtin := NewToolRegistry(&createConversationTool{service: s, stream: stream})
	if s.tools == nil {
		return builtin
	}
	return overlayRegistry{primary: s.tools, fallback: builtin}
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

func (s *Service) finalizeComplete(stream *replyStream, conv *domain.Conversation, replyID domain.MessageID) {
	if err := conv.CompleteAssistantReply(replyID, s.clock()); err != nil {
		s.finalizeFailure(stream, conv, replyID, err)
		return
	}
	if err := s.store.Save(context.WithoutCancel(stream.ctx), conv); err != nil {
		s.finalizeFailure(stream, conv, replyID, err)
		return
	}
	s.drainEvents(conv)
	stream.emit(ReplyEvent{Kind: ReplyDone, MessageID: replyID, Text: messageText(conv, replyID)})
}

func (s *Service) finalizeFailure(stream *replyStream, conv *domain.Conversation, replyID domain.MessageID, cause error) {
	if err := conv.FailAssistantReply(replyID, cause.Error(), s.clock()); err != nil {
		s.logger.Warn("conversation: mark reply failed", "conversation", string(conv.ID()), "error", err)
	} else if err := s.store.Save(context.WithoutCancel(stream.ctx), conv); err != nil {
		s.logger.Warn("conversation: save failed reply", "conversation", string(conv.ID()), "error", err)
	}
	stream.emit(ReplyEvent{Kind: ReplyFailed, MessageID: replyID, Err: cause})
}

func (s *Service) finalizeCancel(stream *replyStream, conv *domain.Conversation, replyID domain.MessageID) {
	if err := conv.CancelAssistantReply(replyID, s.clock()); err != nil {
		s.finalizeFailure(stream, conv, replyID, err)
		return
	}
	if err := s.store.Save(context.WithoutCancel(stream.ctx), conv); err != nil {
		s.logger.Warn("conversation: save cancelled reply", "conversation", string(conv.ID()), "error", err)
	}
	s.drainEvents(conv)
	stream.emit(ReplyEvent{Kind: ReplyCancelled, MessageID: replyID})
}

func (s *Service) convLock(id domain.ConversationID) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, ok := s.locks[id]
	if !ok {
		lock = &sync.Mutex{}
		s.locks[id] = lock
	}
	return lock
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
