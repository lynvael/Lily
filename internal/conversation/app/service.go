// Package app implements conversation use cases for the single dialogue:
// starting turns, streaming and cancelling replies, paged history reads and
// startup recovery.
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

// ReplyEventKind classifies a reply stream event.
type ReplyEventKind string

const (
	ReplyStarted   ReplyEventKind = "started"
	ReplyDelta     ReplyEventKind = "delta"
	ReplyReasoning ReplyEventKind = "reasoning"
	ReplyToolCall  ReplyEventKind = "tool_call"
	ReplyDone      ReplyEventKind = "done"
	ReplyFailed    ReplyEventKind = "failed"
	ReplyCancelled ReplyEventKind = "cancelled"
)

// SpeechSignal is an explicit reply-structure signal for speech eligibility.
type SpeechSignal string

const (
	SpeechFirstRound   SpeechSignal = "first_round"
	SpeechToolBoundary SpeechSignal = "tool_boundary"
	SpeechFinal        SpeechSignal = "final"
)

// SpeechEvent carries one speech-eligibility signal of a reply.
type SpeechEvent struct {
	Signal            SpeechSignal
	Round             int
	FirstRoundHadText bool
	FinalText         string
	AlreadyStreamed   bool
}

// ReplyEvent is one event of a reply stream. MessageID is the stable reply ID
// on every event.
type ReplyEvent struct {
	Kind           ReplyEventKind
	MessageID      domain.MessageID
	UserMessageIDs []domain.MessageID // ReplyStarted: sent texts in order
	Delta          string
	Reasoning      string                 // ReplyReasoning
	ToolCall       *domain.ToolCallRecord // ReplyToolCall: running then final snapshot
	Text           string                 // ReplyDone
	Err            error                  // ReplyFailed
	Stats          *domain.ReplyStats     // terminal ReplyDone/ReplyFailed/ReplyCancelled
	CreatedAt      time.Time              // terminal events
	UpdatedAt      time.Time              // terminal events
	// ActivityEntries/ActivityRounds carry only changed entries/rounds.
	ActivityEntries []domain.ActivityEntry
	ActivityRounds  []domain.ActivityRound
	Speech          *SpeechEvent
}

// ReplyStream delivers reply events to the caller. Recv returns io.EOF after
// the terminal event; Close requests cancellation.
type ReplyStream interface {
	Recv() (ReplyEvent, error)
	Close() error
}

// SendMessageCommand carries one user message.
type SendMessageCommand struct {
	Text                string
	ComposeSystemPrompt func(basePrompt string) string
}

// SendUserMessagesCommand carries a batch of user messages appended in order
// before one assistant reply is generated.
type SendUserMessagesCommand struct {
	Texts               []string
	ComposeSystemPrompt func(basePrompt string) string
}

// Option configures a Service.
type Option func(*Service)

func WithLogger(logger *slog.Logger) Option {
	return func(s *Service) { s.logger = logger }
}

func WithClock(clock func() time.Time) Option {
	return func(s *Service) { s.clock = clock }
}

func WithUsageRecorder(recorder ports.UsageRecorder) Option {
	return func(s *Service) { s.usage = recorder }
}

func WithReplyPreferences(prefs ports.ReplyPreferences) Option {
	return func(s *Service) { s.prefs = prefs }
}

// ErrStopped marks operations rejected after Shutdown began.
var ErrStopped = errors.New("conversation: service stopped")

type generation struct {
	cancelFunc context.CancelFunc
	stream     *replyStream
	replyID    domain.MessageID
}

func (g *generation) cancel() {
	g.stream.claim.requestCancel()
	g.cancelFunc()
}

// Service orchestrates the single dialogue and chat engines.
type Service struct {
	store    ports.DialogueRepository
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
	admitMu      sync.Mutex
	gen          *generation
	closed       bool
	active       int
	shutdownDone chan struct{}
	drained      bool
}

func NewService(
	store ports.DialogueRepository,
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
		shutdownDone: make(chan struct{}),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Shutdown stops accepting new operations, cancels the active generation and
// waits until in-flight work releases its locks and stops writing.
func (s *Service) Shutdown(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		if s.gen != nil {
			s.gen.cancel()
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

// GetHistory returns one keyset page of the single dialogue.
func (s *Service) GetHistory(ctx context.Context, query ports.HistoryPageQuery) (ports.HistoryPage, error) {
	if !s.begin() {
		return ports.HistoryPage{}, fmt.Errorf("conversation: history: %w", ErrStopped)
	}
	defer s.end()
	normalized, err := ports.NormalizeHistoryPageQuery(query.Cursor, query.Direction, query.Limit)
	if err != nil {
		return ports.HistoryPage{}, fmt.Errorf("conversation: history: %w", err)
	}
	page, err := s.store.ReadHistory(ctx, normalized)
	if err != nil {
		return ports.HistoryPage{}, fmt.Errorf("conversation: history: %w", err)
	}
	if page.Messages == nil {
		page.Messages = []ports.HistoryMessage{}
	}
	return page, nil
}

// LatestAssistantStats returns the latest stored assistant stats snapshot.
func (s *Service) LatestAssistantStats(ctx context.Context) (*domain.ReplyStats, error) {
	if !s.begin() {
		return nil, fmt.Errorf("conversation: latest stats: %w", ErrStopped)
	}
	defer s.end()
	stats, err := s.store.LatestAssistantStats(ctx)
	if err != nil {
		return nil, fmt.Errorf("conversation: latest stats: %w", err)
	}
	return stats, nil
}

// RecentMessages returns up to the last limit raw messages via the SQL tail.
func (s *Service) RecentMessages(ctx context.Context, limit int) ([]ports.RecentMessage, error) {
	if !s.begin() {
		return nil, fmt.Errorf("conversation: recent messages: %w", ErrStopped)
	}
	defer s.end()
	if limit <= 0 {
		return []ports.RecentMessage{}, nil
	}
	messages, err := s.store.ReadTail(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("conversation: recent messages: %w", err)
	}
	if messages == nil {
		messages = []ports.RecentMessage{}
	}
	return messages, nil
}

// SendMessage appends one user message and starts one assistant reply.
func (s *Service) SendMessage(ctx context.Context, cmd SendMessageCommand) (ReplyStream, error) {
	return s.sendUserTexts(ctx, []string{cmd.Text}, cmd.ComposeSystemPrompt)
}

// SendUserMessages appends every text as a separate user message in order and
// starts one assistant reply.
func (s *Service) SendUserMessages(ctx context.Context, cmd SendUserMessagesCommand) (ReplyStream, error) {
	return s.sendUserTexts(ctx, cmd.Texts, cmd.ComposeSystemPrompt)
}

// AppendUserMessages appends every text as a completed user message in order
// without starting a reply or resolving profile and model.
func (s *Service) AppendUserMessages(ctx context.Context, texts []string) ([]domain.MessageID, error) {
	if !s.begin() {
		return nil, fmt.Errorf("conversation: append user messages: %w", ErrStopped)
	}
	defer s.end()

	if len(texts) == 0 {
		return nil, fmt.Errorf("conversation: append user messages: %w: no user messages", domain.ErrEmptyMessage)
	}
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("conversation: append user messages: %w: user message text is empty", domain.ErrEmptyMessage)
		}
	}
	s.admitMu.Lock()
	defer s.admitMu.Unlock()
	s.mu.Lock()
	active := s.gen != nil
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return nil, fmt.Errorf("conversation: append user messages: %w", ErrStopped)
	}
	if active {
		return nil, fmt.Errorf("conversation: append user messages: %w", domain.ErrGenerationInProgress)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("conversation: append user messages: %w", err)
	}

	ids := make([]domain.MessageID, 0, len(texts))
	for range texts {
		id, err := domain.NewMessageID()
		if err != nil {
			return nil, fmt.Errorf("conversation: append user messages: %w", err)
		}
		ids = append(ids, id)
	}
	messages, err := domain.NewUserMessages(ids, texts, s.clock())
	if err != nil {
		return nil, fmt.Errorf("conversation: append user messages: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("conversation: append user messages: %w", err)
	}
	if err := s.store.AppendUserMessages(ctx, messages); err != nil {
		return nil, fmt.Errorf("conversation: append user messages: %w", err)
	}
	return ids, nil
}

func (s *Service) sendUserTexts(
	ctx context.Context,
	texts []string,
	composeSystemPrompt func(basePrompt string) string,
) (ReplyStream, error) {
	if !s.begin() {
		return nil, fmt.Errorf("conversation: send: %w", ErrStopped)
	}
	defer s.end()

	if len(texts) == 0 {
		return nil, fmt.Errorf("conversation: send: %w: no user messages", domain.ErrEmptyMessage)
	}
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("conversation: send: %w: user message text is empty", domain.ErrEmptyMessage)
		}
	}
	s.admitMu.Lock()
	defer s.admitMu.Unlock()
	s.mu.Lock()
	active := s.gen != nil
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return nil, fmt.Errorf("conversation: send: %w", ErrStopped)
	}
	if active {
		return nil, fmt.Errorf("conversation: send: %w", domain.ErrGenerationInProgress)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("conversation: send: %w", err)
	}

	profile, err := s.profiles.ActiveModelProfile(ctx)
	if err != nil {
		return nil, fmt.Errorf("conversation: send: active profile: %w", err)
	}
	if profile.LLMProfile == "" {
		return nil, fmt.Errorf("conversation: send: no model profile configured")
	}
	model, err := s.chat.Build(ctx, profile.LLMProfile)
	if err != nil {
		return nil, fmt.Errorf("conversation: send: build chat model: %w", err)
	}
	userIDs := make([]domain.MessageID, 0, len(texts))
	for range texts {
		id, idErr := domain.NewMessageID()
		if idErr != nil {
			_ = model.Close()
			return nil, fmt.Errorf("conversation: send: %w", idErr)
		}
		userIDs = append(userIDs, id)
	}
	replyID, err := domain.NewMessageID()
	if err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send: %w", err)
	}
	now := s.clock()
	turn, err := domain.NewTurn(userIDs, replyID, texts, now)
	if err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send: %w", err)
	}
	if err := ctx.Err(); err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send: %w", err)
	}
	if err := s.store.BeginTurn(ctx, *turn); err != nil {
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send: begin turn: %w", err)
	}
	if composeSystemPrompt != nil {
		profile.SystemPrompt = composeSystemPrompt(profile.SystemPrompt)
	}

	genCtx, cancel := context.WithCancel(context.Background())
	stream := newReplyStream(genCtx, cancel)
	gen := &generation{cancelFunc: cancel, stream: stream, replyID: replyID}
	s.mu.Lock()
	if s.closed {
		stream.claim.requestCancel()
		cancel()
	}
	if s.gen != nil {
		// BeginTurn serialized acceptance; a second in-memory generation would
		// be a bug, keep it rejected without overwriting the active one.
		s.mu.Unlock()
		stream.claim.requestCancel()
		cancel()
		_ = model.Close()
		return nil, fmt.Errorf("conversation: send: %w", domain.ErrGenerationInProgress)
	}
	s.gen = gen
	s.active++
	s.mu.Unlock()

	go s.runGeneration(stream, gen, turn, model, profile)
	return stream, nil
}

// CancelReply requests cancellation of the active reply with the given
// expected reply ID. A stale, unknown or already-terminal ID is a safe no-op.
func (s *Service) CancelReply(ctx context.Context, replyID domain.MessageID) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if !s.begin() {
		return nil
	}
	defer s.end()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := replyID.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	gen := s.gen
	matches := gen != nil && gen.replyID == replyID
	if matches && !s.closed {
		gen.cancel()
	}
	s.mu.Unlock()
	return nil
}

const replyPreferenceTimeout = 2 * time.Second

// preserveThinking is read once per reply; read errors fall back to true.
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
