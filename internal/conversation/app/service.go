// Package app implements conversation use cases: creating conversations,
// streaming assistant replies, cancellation and external turns.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

const defaultTitle = "New conversation"

// ReplyEventKind classifies a reply stream event.
type ReplyEventKind string

const (
	ReplyStarted   ReplyEventKind = "started"
	ReplyDelta     ReplyEventKind = "delta"
	ReplyDone      ReplyEventKind = "done"
	ReplyFailed    ReplyEventKind = "failed"
	ReplyCancelled ReplyEventKind = "cancelled"
)

// ReplyEvent is one event of a reply stream.
type ReplyEvent struct {
	Kind      ReplyEventKind
	MessageID domain.MessageID
	Delta     string
	Text      string
	Err       error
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
}

// Option configures a Service.
type Option func(*Service)

func WithLogger(logger *slog.Logger) Option {
	return func(s *Service) { s.logger = logger }
}

func WithClock(clock func() time.Time) Option {
	return func(s *Service) { s.clock = clock }
}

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

	mu    sync.Mutex
	locks map[domain.ConversationID]*sync.Mutex
	gens  map[domain.ConversationID]*generation
}

func NewService(store ports.ConversationRepository, chat ports.ChatModelFactory, profiles ports.ProfileProvider, opts ...Option) *Service {
	s := &Service{
		store:    store,
		chat:     chat,
		profiles: profiles,
		logger:   slog.Default(),
		clock:    time.Now,
		locks:    map[domain.ConversationID]*sync.Mutex{},
		gens:     map[domain.ConversationID]*generation{},
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *Service) CreateConversation(ctx context.Context, title string) (domain.Conversation, error) {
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
	conv, err := s.store.Get(ctx, id)
	if err != nil {
		return domain.Conversation{}, fmt.Errorf("conversation: get %s: %w", id, err)
	}
	return *conv, nil
}

func (s *Service) ListConversations(ctx context.Context) ([]ports.ConversationSummary, error) {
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
	lock := s.convLock(cmd.ConversationID)
	lock.Lock()
	handedOff := false
	defer func() {
		if !handedOff {
			lock.Unlock()
		}
	}()

	conv, err := s.store.Get(ctx, cmd.ConversationID)
	if err != nil {
		return nil, fmt.Errorf("conversation: load %s: %w", cmd.ConversationID, err)
	}

	userMsgID, err := domain.NewMessageID()
	if err != nil {
		return nil, fmt.Errorf("conversation: send %s: %w", cmd.ConversationID, err)
	}
	if _, err := conv.AppendUserMessage(userMsgID, cmd.Text, s.clock()); err != nil {
		return nil, fmt.Errorf("conversation: send %s: %w", cmd.ConversationID, err)
	}
	if err := s.store.Save(ctx, conv); err != nil {
		return nil, fmt.Errorf("conversation: send %s: %w", cmd.ConversationID, err)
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
	s.gens[cmd.ConversationID] = &generation{cancel: cancel}
	s.mu.Unlock()

	stream := newReplyStream(genCtx, cancel)
	handedOff = true
	go s.runGeneration(stream, conv, replyID, model, profile)
	return stream, nil
}

func (s *Service) CancelGeneration(ctx context.Context, id domain.ConversationID) error {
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
) {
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

	chatStream, err := model.Stream(stream.ctx, buildRequest(profile, conv))
	if err != nil {
		s.finalizeFailure(stream, conv, replyID, err)
		return
	}
	defer func() { _ = chatStream.Close() }()

	for {
		chunk, err := chatStream.Recv()
		if err == nil {
			if chunk.TextDelta != "" {
				if aerr := conv.AppendAssistantDelta(replyID, chunk.TextDelta, s.clock()); aerr != nil {
					s.finalizeFailure(stream, conv, replyID, aerr)
					return
				}
				if serr := s.store.Save(stream.ctx, conv); serr != nil {
					s.finalizeFailure(stream, conv, replyID, serr)
					return
				}
				stream.emit(ReplyEvent{Kind: ReplyDelta, MessageID: replyID, Delta: chunk.TextDelta})
			}
			continue
		}
		if errors.Is(err, io.EOF) {
			s.finalizeComplete(stream, conv, replyID)
			return
		}
		if stream.ctx.Err() != nil {
			s.finalizeCancel(stream, conv, replyID)
			return
		}
		s.finalizeFailure(stream, conv, replyID, err)
		return
	}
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

func buildRequest(profile domain.ModelProfile, conv *domain.Conversation) ports.ChatRequest {
	messages := make([]ports.ChatMessage, 0, len(conv.Messages()))
	for _, m := range conv.Messages() {
		if m.Role() == domain.RoleSystem || m.Status() != domain.MessageCompleted {
			continue
		}
		messages = append(messages, ports.ChatMessage{Role: m.Role(), Content: m.Text()})
	}
	return ports.ChatRequest{
		SystemPrompt: profile.SystemPrompt,
		Messages:     messages,
		Params:       profile.Params,
	}
}
