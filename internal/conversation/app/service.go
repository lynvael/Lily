// Package app implements conversation use cases: creating conversations,
// streaming assistant replies, cancellation and startup recovery.
package app

import (
	"context"
	"errors"
	"fmt"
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
	ReplyStarted             ReplyEventKind = "started"
	ReplyDelta               ReplyEventKind = "delta"
	ReplyReasoning           ReplyEventKind = "reasoning"
	ReplyToolCall            ReplyEventKind = "tool_call"
	ReplyDone                ReplyEventKind = "done"
	ReplyFailed              ReplyEventKind = "failed"
	ReplyCancelled           ReplyEventKind = "cancelled"
	ReplyConversationCreated ReplyEventKind = "conversation_created"
)

// SpeechSignal is an explicit reply-structure signal for speech eligibility;
// playback is driven from these signals in a later increment.
type SpeechSignal string

const (
	SpeechFirstRound   SpeechSignal = "first_round"
	SpeechToolBoundary SpeechSignal = "tool_boundary"
	SpeechFinal        SpeechSignal = "final"
)

// SpeechEvent carries one speech-eligibility signal of a reply.
type SpeechEvent struct {
	Signal SpeechSignal
	// Round is the 1-based technical round the signal describes.
	Round int
	// FirstRoundHadText reports whether the first technical round produced
	// ordinary text before its tool boundary; false is a silent first round.
	FirstRoundHadText bool
	// FinalText is the projected final reply text for a confirmed successful
	// completion; empty is allowed (action-only success).
	FinalText string
	// AlreadyStreamed reports that the final text was already streamed as the
	// first technical round; the final step must not speak it again.
	AlreadyStreamed bool
}

// ReplyEvent is one event of a reply stream. ConversationID is the current
// owner of the reply on every event (the destination after an exchange move);
// queued events keep the owner they were emitted under.
type ReplyEvent struct {
	Kind                 ReplyEventKind
	ConversationID       domain.ConversationID
	MessageID            domain.MessageID
	UserMessageIDs       []domain.MessageID // ReplyStarted: sent texts; ReplyConversationCreated: moved exchange
	Delta                string
	Reasoning            string                 // set in ReplyReasoning
	ToolCall             *domain.ToolCallRecord // set in ReplyToolCall: running then final snapshot
	Text                 string                 // set in ReplyDone
	Err                  error                  // set in ReplyFailed
	Title                string                 // set in ReplyConversationCreated
	OriginConversationID domain.ConversationID  // set in ReplyConversationCreated
	OriginDeleted        bool                   // set in ReplyConversationCreated
	Exchange             []domain.Message       // set in ReplyConversationCreated: snapshot at the transfer boundary
	Stats                *domain.ReplyStats     // set in terminal ReplyDone/ReplyFailed/ReplyCancelled
	// ActivityEntries/ActivityRounds carry only the entries/rounds changed
	// before this event; consumers upsert by ID/number.
	ActivityEntries []domain.ActivityEntry
	ActivityRounds  []domain.ActivityRound
	// Speech carries an explicit reply-structure signal on Started (first
	// technical round), the first tool-call event (tool boundary flush) or
	// Done (final confirmed).
	Speech *SpeechEvent
}

// ReplyStream delivers reply events to the caller. Recv returns io.EOF after
// the terminal event; Close cancels the generation.
type ReplyStream interface {
	Recv() (ReplyEvent, error)
	Close() error
}

// SendMessageCommand carries one user message.
type SendMessageCommand struct {
	ConversationID      domain.ConversationID
	Text                string
	ComposeSystemPrompt func(basePrompt string) string // optional per-turn composer
}

// SendUserMessagesCommand carries a batch of user messages that are appended
// in order before one assistant reply is generated.
type SendUserMessagesCommand struct {
	ConversationID      domain.ConversationID
	Texts               []string
	ComposeSystemPrompt func(basePrompt string) string // optional per-turn composer
}

// Option configures a Service.
type Option func(*Service)

func WithLogger(logger *slog.Logger) Option {
	return func(s *Service) { s.logger = logger }
}

func WithClock(clock func() time.Time) Option {
	return func(s *Service) { s.clock = clock }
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
	replyID    domain.MessageID
	originID   domain.ConversationID

	// moveMu serializes an exchange commit and its gens re-keying with
	// ownership-based cancellation and deletion lookups, so an origin lookup
	// never cancels a generation whose move already committed.
	moveMu sync.Mutex

	// owner is the conversation currently owning this generation; guarded by
	// Service.mu.
	owner domain.ConversationID

	// pendingAbort records a delete or cancel request observed for the owned
	// conversation while a move attempt may be in flight; guarded by
	// Service.mu. A failed attempt consumes it and cancels the generation
	// before releasing moveMu, while a committed move clears it because the
	// request no longer applies to the destination.
	pendingAbort bool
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
	store    ports.ConversationRepository
	chat     ports.ChatModelFactory
	profiles ports.ProfileProvider
	logger   *slog.Logger
	clock    func() time.Time
	usage    ports.UsageRecorder
	prefs    ports.ReplyPreferences
	tools    ports.ToolExecutor[ReplyEvent]

	// beforeTerminalClaim is a test seam invoked just before a reply claims its
	// terminal outcome.
	beforeTerminalClaim func()

	mu           sync.Mutex
	locks        map[domain.ConversationID]*conversationLock
	gens         map[domain.ConversationID]*generation
	byReply      map[domain.MessageID]*generation
	closed       bool
	active       int
	shutdownDone chan struct{}
	drained      bool
}

func NewService(
	store ports.ConversationRepository,
	chat ports.ChatModelFactory,
	profiles ports.ProfileProvider,
	tools ports.ToolExecutor[ReplyEvent],
	opts ...Option,
) *Service {
	s := &Service{
		store:        store,
		chat:         chat,
		profiles:     profiles,
		logger:       slog.Default(),
		clock:        time.Now,
		tools:        tools,
		locks:        map[domain.ConversationID]*conversationLock{},
		gens:         map[domain.ConversationID]*generation{},
		byReply:      map[domain.MessageID]*generation{},
		shutdownDone: make(chan struct{}),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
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

	normalized := normalizeConversationTitle(title)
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

// RenameConversation validates and trims title, updates the conversation
// header and persists the aggregate under the conversation lock.
func (s *Service) RenameConversation(ctx context.Context, id domain.ConversationID, title string) error {
	if !s.begin() {
		return fmt.Errorf("conversation: rename %s: %w", id, ErrStopped)
	}
	defer s.end()

	lock := s.lockConversation(id)
	defer s.unlockConversation(id, lock)

	conv, err := s.store.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("conversation: rename %s: %w", id, err)
	}
	if err := conv.Rename(title, s.clock()); err != nil {
		return fmt.Errorf("conversation: rename %s: %w", id, err)
	}
	if err := s.store.Save(ctx, conv); err != nil {
		return fmt.Errorf("conversation: rename %s: %w", id, err)
	}
	return nil
}

// SendMessage appends the user message, opens a chat stream for the active
// profile and returns a ReplyStream. The returned stream owns the chat model
// and closes it after the terminal event or Close.
func (s *Service) SendMessage(ctx context.Context, cmd SendMessageCommand) (ReplyStream, error) {
	return s.sendUserTexts(ctx, cmd.ConversationID, []string{cmd.Text}, cmd.ComposeSystemPrompt)
}

// SendUserMessages appends every text as a separate user message in order,
// then starts one assistant reply with the optional per-turn prompt composer.
func (s *Service) SendUserMessages(ctx context.Context, cmd SendUserMessagesCommand) (ReplyStream, error) {
	return s.sendUserTexts(ctx, cmd.ConversationID, cmd.Texts, cmd.ComposeSystemPrompt)
}

func (s *Service) sendUserTexts(
	ctx context.Context,
	conversationID domain.ConversationID,
	texts []string,
	composeSystemPrompt func(basePrompt string) string,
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
	if composeSystemPrompt != nil {
		profile.SystemPrompt = composeSystemPrompt(profile.SystemPrompt)
	}

	genCtx, cancel := context.WithCancel(context.Background())
	stream := newReplyStream(genCtx, cancel)
	gen := &generation{
		cancelFunc: cancel,
		stream:     stream,
		replyID:    replyID,
		originID:   conversationID,
		owner:      conversationID,
	}
	s.mu.Lock()
	if s.closed {
		stream.claim.requestCancel()
		cancel()
	}
	s.active++
	s.gens[conversationID] = gen
	s.byReply[replyID] = gen
	s.mu.Unlock()

	handedOff = true
	go s.runGeneration(stream, gen, conv, replyID, userMessageIDs, model, profile, lock)
	return stream, nil
}

func normalizeConversationTitle(title string) string {
	normalized := strings.TrimSpace(title)
	if normalized == "" {
		return defaultTitle
	}
	return normalized
}

func (s *Service) CancelGeneration(ctx context.Context, id domain.ConversationID) error {
	if !s.begin() {
		return fmt.Errorf("conversation: cancel %s: %w", id, ErrStopped)
	}
	defer s.end()

	s.mu.Lock()
	gen, ok := s.gens[id]
	if ok {
		gen.pendingAbort = true
	}
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("conversation: cancel %s: %w", id, ports.ErrNotFound)
	}
	gen.moveMu.Lock()
	defer gen.moveMu.Unlock()
	if !s.generationOwns(gen, id) {
		return fmt.Errorf("conversation: cancel %s: %w", id, ports.ErrNotFound)
	}
	s.clearPendingAbort(gen)
	gen.cancel()
	return nil
}

// CancelReply cancels the active generation for the assistant reply
// expectedReplyID. The reply id is the stable identity of a generation across
// an exchange move; conversationID must be the generation's current owner or
// the conversation the reply started in, so a stop issued while ownership
// changes still reaches the same generation.
func (s *Service) CancelReply(
	ctx context.Context,
	conversationID domain.ConversationID,
	expectedReplyID domain.MessageID,
) error {
	if !s.begin() {
		return fmt.Errorf("conversation: cancel reply %s: %w", expectedReplyID, ErrStopped)
	}
	defer s.end()

	s.mu.Lock()
	gen, ok := s.byReply[expectedReplyID]
	allowed := false
	if ok && gen.replyID == expectedReplyID {
		allowed = conversationID == gen.owner || conversationID == gen.originID
	}
	s.mu.Unlock()
	if !ok || !allowed {
		return fmt.Errorf("conversation: cancel reply %s: %w", expectedReplyID, ports.ErrNotFound)
	}
	gen.cancel()
	return nil
}

func (s *Service) generationOwns(gen *generation, id domain.ConversationID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return gen.owner == id && s.gens[id] == gen
}

// clearPendingAbort drops a pending delete or cancel request recorded for gen;
// the caller holds gen.moveMu and cancels the generation directly.
func (s *Service) clearPendingAbort(gen *generation) {
	s.mu.Lock()
	gen.pendingAbort = false
	s.mu.Unlock()
}

// releaseMoveAttempt unlocks gen.moveMu after an exchange attempt did not
// commit. A delete or cancel recorded while the attempt was in flight cancels
// the generation before the lock is released, so the generation cannot
// continue past the failed attempt before the request takes effect. The lock
// is released while holding Service.mu so a concurrent request is ordered
// either before this check or after the release.
func (s *Service) releaseMoveAttempt(gen *generation) {
	s.mu.Lock()
	abort := gen.pendingAbort
	gen.pendingAbort = false
	if abort {
		gen.cancel()
	}
	gen.moveMu.Unlock()
	s.mu.Unlock()
}

// DeleteConversation cancels an active generation owning the conversation (if
// any), waits for it to settle and removes the conversation. A delete racing
// an exchange move follows the commit boundary: when the move committed, the
// destination generation keeps running and an auto-deleted origin is an
// idempotent success.
func (s *Service) DeleteConversation(ctx context.Context, id domain.ConversationID) error {
	if !s.begin() {
		return fmt.Errorf("conversation: delete %s: %w", id, ErrStopped)
	}
	defer s.end()

	s.mu.Lock()
	gen, ok := s.gens[id]
	if ok {
		gen.pendingAbort = true
	}
	movedOrigin := false
	if !ok {
		for _, candidate := range s.gens {
			if candidate.originID == id && candidate.owner != id {
				movedOrigin = true
				break
			}
		}
	}
	s.mu.Unlock()

	if ok {
		gen.moveMu.Lock()
		if s.generationOwns(gen, id) {
			s.clearPendingAbort(gen)
			gen.cancel()
		} else {
			movedOrigin = true
		}
		gen.moveMu.Unlock()
	}

	lock := s.lockConversation(id)
	defer s.unlockConversation(id, lock)

	if err := s.store.Delete(ctx, id); err != nil {
		if movedOrigin && errors.Is(err, ports.ErrNotFound) {
			return nil
		}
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
