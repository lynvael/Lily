package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

// ChatBackend is the conversation app API consumed by ChatService.
type ChatBackend interface {
	CreateConversation(ctx context.Context, title string) (domain.Conversation, error)
	SendMessage(ctx context.Context, cmd conversationapp.SendMessageCommand) (conversationapp.ReplyStream, error)
	GetConversation(ctx context.Context, id domain.ConversationID) (domain.Conversation, error)
	ListConversations(ctx context.Context) ([]ports.ConversationSummary, error)
	RenameConversation(ctx context.Context, id domain.ConversationID, title string) error
	DeleteConversation(ctx context.Context, id domain.ConversationID) error
	CancelGeneration(ctx context.Context, id domain.ConversationID) error
	CancelReply(ctx context.Context, conversationID domain.ConversationID, expectedReplyID domain.MessageID) error
}

// MessageCostsBackend resolves per-message estimated cost and its breakdown
// (micro-USD) from the metering ledger.
type MessageCostsBackend interface {
	MessageCosts(ctx context.Context, conversationID string) (map[string]usagedomain.MessageCost, error)
}

// ChatOption configures ChatService.
type ChatOption func(*ChatService)

// WithMessageCosts attaches the metering ledger lookup used to fill
// MessageStats.CostMicros.
func WithMessageCosts(backend MessageCostsBackend) ChatOption {
	return func(s *ChatService) { s.costs = backend }
}

// ChatService binds conversation use cases to the frontend.
type ChatService struct {
	chat    ChatBackend
	emitter EventEmitter
	costs   MessageCostsBackend
}

func NewChatService(chat ChatBackend, emitter EventEmitter, opts ...ChatOption) *ChatService {
	s := &ChatService{chat: chat, emitter: emitter}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *ChatService) ListConversations() ([]ConversationSummary, error) {
	summaries, err := s.chat.ListConversations(context.Background())
	if err != nil {
		return nil, fmt.Errorf("ui: list conversations: %w", err)
	}
	out := make([]ConversationSummary, 0, len(summaries))
	for _, summary := range summaries {
		out = append(out, ConversationSummary{
			ID:        string(summary.ID),
			Title:     summary.Title,
			UpdatedAt: summary.UpdatedAt,
		})
	}
	return out, nil
}

func (s *ChatService) CreateConversation(title string) (Conversation, error) {
	conv, err := s.chat.CreateConversation(context.Background(), title)
	if err != nil {
		return Conversation{}, fmt.Errorf("ui: create conversation: %w", err)
	}
	return toConversationDTO(conv, nil), nil
}

func (s *ChatService) GetConversation(id string) (Conversation, error) {
	convID, err := domain.ParseConversationID(id)
	if err != nil {
		return Conversation{}, fmt.Errorf("ui: get conversation: %w", err)
	}
	conv, err := s.chat.GetConversation(context.Background(), convID)
	if err != nil {
		return Conversation{}, fmt.Errorf("ui: get conversation %s: %w", id, err)
	}
	return toConversationDTO(conv, s.messageCosts(convID)), nil
}

func (s *ChatService) RenameConversation(id string, title string) error {
	convID, err := domain.ParseConversationID(id)
	if err != nil {
		return fmt.Errorf("ui: rename conversation: %w", err)
	}
	if err := s.chat.RenameConversation(context.Background(), convID, title); err != nil {
		return fmt.Errorf("ui: rename conversation %s: %w", id, err)
	}
	return nil
}

func (s *ChatService) DeleteConversation(id string) error {
	convID, err := domain.ParseConversationID(id)
	if err != nil {
		return fmt.Errorf("ui: delete conversation: %w", err)
	}
	if err := s.chat.DeleteConversation(context.Background(), convID); err != nil {
		return fmt.Errorf("ui: delete conversation %s: %w", id, err)
	}
	return nil
}

// SendMessage sends the user text and returns the assistant message ID.
// The reply stream is drained in the background; progress reaches the
// frontend through reply.* events.
func (s *ChatService) SendMessage(conversationID string, text string) (string, error) {
	convID, err := domain.ParseConversationID(conversationID)
	if err != nil {
		return "", fmt.Errorf("ui: send message: %w", err)
	}
	stream, err := s.chat.SendMessage(context.Background(), conversationapp.SendMessageCommand{
		ConversationID: convID,
		Text:           text,
	})
	if err != nil {
		return "", fmt.Errorf("ui: send message: %w", err)
	}

	started, err := stream.Recv()
	if err != nil {
		_ = stream.Close()
		return "", fmt.Errorf("ui: send message: %w", err)
	}
	if started.Kind == conversationapp.ReplyFailed {
		_ = stream.Close()
		if started.Err != nil {
			return "", fmt.Errorf("ui: send message: %w", started.Err)
		}
		return "", fmt.Errorf("ui: send message: %w", errors.New("reply failed"))
	}

	go s.pump(stream, convID)
	return string(started.MessageID), nil
}

func (s *ChatService) CancelGeneration(conversationID string) error {
	convID, err := domain.ParseConversationID(conversationID)
	if err != nil {
		return fmt.Errorf("ui: cancel generation: %w", err)
	}
	if err := s.chat.CancelGeneration(context.Background(), convID); err != nil {
		return fmt.Errorf("ui: cancel generation %s: %w", conversationID, err)
	}
	return nil
}

// CancelReply stops the active reply generation for messageID. The reply id is
// the stable identity of a generation across an exchange move, so a stop
// issued while ownership changes still reaches the same generation;
// conversationID must be its current or original owner.
func (s *ChatService) CancelReply(conversationID string, messageID string) error {
	convID, err := domain.ParseConversationID(conversationID)
	if err != nil {
		return fmt.Errorf("ui: cancel reply: %w", err)
	}
	replyID, err := domain.ParseMessageID(messageID)
	if err != nil {
		return fmt.Errorf("ui: cancel reply: %w", err)
	}
	if err := s.chat.CancelReply(context.Background(), convID, replyID); err != nil {
		return fmt.Errorf("ui: cancel reply %s: %w", messageID, err)
	}
	return nil
}

func (s *ChatService) emit(name string, data any) {
	if s.emitter == nil {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			slog.Error("ui: chat event emitter panic", "event", name, "panic", recovered)
		}
	}()
	s.emitter.Emit(name, data)
}

func (s *ChatService) pump(stream conversationapp.ReplyStream, conversationID domain.ConversationID) {
	defer func() {
		if recovered := recover(); recovered != nil {
			slog.Error("ui: reply pump panic", "panic", recovered)
		}
	}()
	defer func() { _ = stream.Close() }()
	// owner follows the event ownership and only backs the transport-error
	// payload, which has no event of its own.
	owner := conversationID
	for {
		ev, err := stream.Recv()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				s.emit(EventReplyFailed, ReplyFailedPayload{
					ConversationID: string(owner),
					Error:          err.Error(),
				})
			}
			return
		}
		evOwner := ev.ConversationID
		if evOwner == "" {
			evOwner = owner
		}
		switch ev.Kind {
		case conversationapp.ReplyDelta:
			s.emit(EventReplyDelta, ReplyDeltaPayload{
				ConversationID: string(evOwner),
				MessageID:      string(ev.MessageID),
				Delta:          ev.Delta,
			})
			s.emitActivity(evOwner, ev)
		case conversationapp.ReplyReasoning:
			s.emit(EventReplyReasoning, ReplyReasoningPayload{
				ConversationID: string(evOwner),
				MessageID:      string(ev.MessageID),
				Delta:          ev.Reasoning,
			})
			s.emitActivity(evOwner, ev)
		case conversationapp.ReplyToolCall:
			if ev.ToolCall == nil {
				s.emitActivity(evOwner, ev)
				continue
			}
			s.emit(EventReplyTool, ReplyToolCallPayload{
				ConversationID: string(evOwner),
				MessageID:      string(ev.MessageID),
				Call:           toMessageToolCall(*ev.ToolCall),
			})
			s.emitActivity(evOwner, ev)
		case conversationapp.ReplyDone:
			s.emitActivity(evOwner, ev)
			s.emit(EventReplyDone, ReplyDonePayload{
				ConversationID: string(evOwner),
				MessageID:      string(ev.MessageID),
				Text:           ev.Text,
				Stats:          s.eventMessageStats(evOwner, ev.MessageID, ev.Stats),
			})
		case conversationapp.ReplyFailed:
			s.emitActivity(evOwner, ev)
			s.emit(EventReplyFailed, ReplyFailedPayload{
				ConversationID: string(evOwner),
				MessageID:      string(ev.MessageID),
				Error:          errorText(ev.Err),
				Stats:          s.eventMessageStats(evOwner, ev.MessageID, ev.Stats),
			})
		case conversationapp.ReplyCancelled:
			s.emitActivity(evOwner, ev)
			s.emit(EventReplyCancelled, ReplyCancelledPayload{
				ConversationID: string(evOwner),
				MessageID:      string(ev.MessageID),
				Stats:          s.eventMessageStats(evOwner, ev.MessageID, ev.Stats),
			})
		case conversationapp.ReplyConversationCreated:
			if ev.MessageID != "" && ev.ConversationID != "" {
				owner = ev.ConversationID
			}
			s.emit(EventConversationCreated, ConversationCreatedPayload{
				ConversationID:       string(evOwner),
				Title:                ev.Title,
				MessageID:            string(ev.MessageID),
				UserMessageIDs:       messageIDStrings(ev.UserMessageIDs),
				OriginConversationID: string(ev.OriginConversationID),
				OriginDeleted:        ev.OriginDeleted,
				Messages:             toMessageDTOs(ev.Exchange),
			})
			s.emitActivity(evOwner, ev)
		default:
			s.emitActivity(evOwner, ev)
		}
	}
}

func (s *ChatService) emitActivity(conversationID domain.ConversationID, ev conversationapp.ReplyEvent) {
	if len(ev.ActivityEntries) == 0 && len(ev.ActivityRounds) == 0 {
		return
	}
	s.emit(EventReplyActivity, ReplyActivityPayload{
		ConversationID: string(conversationID),
		MessageID:      string(ev.MessageID),
		Entries:        toMessageActivityEntries(ev.ActivityEntries),
		Rounds:         toMessageActivityRounds(ev.ActivityRounds),
	})
}

func errorText(err error) string {
	if err == nil {
		return "reply failed"
	}
	return err.Error()
}

func toConversationDTO(conv domain.Conversation, costs map[string]usagedomain.MessageCost) Conversation {
	messages := conv.Messages()
	out := Conversation{
		ID:        string(conv.ID()),
		Title:     conv.Title(),
		CreatedAt: conv.CreatedAt(),
		UpdatedAt: conv.UpdatedAt(),
		Messages:  make([]Message, 0, len(messages)),
	}
	var context *ContextOccupancy
	for _, m := range messages {
		stats := m.Stats()
		var (
			statsDTO *MessageStats
			cost     *usagedomain.MessageCost
		)
		if stats != nil {
			if costs != nil {
				if found, ok := costs[string(m.ID())]; ok {
					cost = &found
				}
			}
			statsDTO = toMessageStats(stats, m.CreatedAt(), m.UpdatedAt(), cost)
			if m.Role() == domain.RoleAssistant {
				context = contextFromStats(stats)
			}
		}
		out.Messages = append(out.Messages, toMessageDTO(m, statsDTO))
	}
	out.Context = context
	return out
}

func toMessageDTO(m domain.Message, stats *MessageStats) Message {
	return Message{
		ID:        string(m.ID()),
		Role:      string(m.Role()),
		Content:   m.Text(),
		Reasoning: m.Reasoning(),
		ToolCalls: toMessageToolCalls(m.ToolCalls()),
		Status:    string(m.Status()),
		CreatedAt: m.CreatedAt(),
		UpdatedAt: m.UpdatedAt(),
		Stats:     stats,
		Activity:  toMessageActivity(m.Activity()),
	}
}

func toMessageActivity(index *domain.ActivityIndex) *MessageActivity {
	if index == nil {
		return nil
	}
	return &MessageActivity{
		Version: index.Version,
		Entries: toMessageActivityEntries(index.Entries),
		Rounds:  toMessageActivityRounds(index.Rounds),
	}
}

func toMessageActivityEntries(entries []domain.ActivityEntry) []MessageActivityEntry {
	out := make([]MessageActivityEntry, 0, len(entries))
	for _, entry := range entries {
		dto := MessageActivityEntry{
			ID:        entry.ID,
			Kind:      string(entry.Kind),
			Round:     entry.Round,
			Placement: string(entry.Placement),
		}
		if entry.Range != nil {
			dto.Range = &MessageActivityRange{
				Source: string(entry.Range.Source),
				Start:  entry.Range.Start,
				End:    entry.Range.End,
			}
		}
		dto.Timing = toMessageActivityTiming(entry.Timing)
		if entry.Metadata != nil {
			dto.Metadata = &MessageActivityMetadata{
				Kind:  entry.Metadata.Kind,
				Label: entry.Metadata.Label,
				Icon:  entry.Metadata.Icon,
				Group: entry.Metadata.Group,
			}
		}
		out = append(out, dto)
	}
	return out
}

func toMessageActivityRounds(rounds []domain.ActivityRound) []MessageActivityRound {
	out := make([]MessageActivityRound, 0, len(rounds))
	for _, round := range rounds {
		out = append(out, MessageActivityRound{
			Number:   round.Number,
			Boundary: string(round.Boundary),
			Timing:   toMessageActivityTiming(round.Timing),
		})
	}
	return out
}

func toMessageActivityTiming(timing domain.ActivityTiming) *MessageActivityTiming {
	if timing.Start == nil && timing.End == nil && timing.Duration == nil {
		return nil
	}
	dto := &MessageActivityTiming{
		StartedAt: timing.Start,
		EndedAt:   timing.End,
	}
	if timing.Duration != nil {
		ms := timing.Duration.Milliseconds()
		dto.DurationMs = &ms
	}
	return dto
}

func toMessageDTOs(messages []domain.Message) []Message {
	if len(messages) == 0 {
		return nil
	}
	out := make([]Message, 0, len(messages))
	for _, m := range messages {
		out = append(out, toMessageDTO(m, nil))
	}
	return out
}

func messageIDStrings(ids []domain.MessageID) []string {
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}

// toMessageToolCalls always returns a non-nil slice so JSON encodes [].
func toMessageToolCalls(records []domain.ToolCallRecord) []MessageToolCall {
	out := make([]MessageToolCall, 0, len(records))
	for _, rec := range records {
		out = append(out, toMessageToolCall(rec))
	}
	return out
}

func toMessageToolCall(rec domain.ToolCallRecord) MessageToolCall {
	return MessageToolCall{
		ID:         rec.ID,
		Name:       rec.Name,
		Arguments:  rec.Arguments,
		Result:     rec.Result,
		Status:     string(rec.Status),
		IsError:    rec.IsError,
		DurationMs: rec.Duration.Milliseconds(),
		Truncated:  rec.Truncated,
	}
}

func (s *ChatService) messageCosts(conversationID domain.ConversationID) map[string]usagedomain.MessageCost {
	return loadMessageCosts(s.costs, conversationID)
}

func loadMessageCosts(
	backend MessageCostsBackend,
	conversationID domain.ConversationID,
) map[string]usagedomain.MessageCost {
	if backend == nil {
		return nil
	}
	costs, err := backend.MessageCosts(context.Background(), string(conversationID))
	if err != nil {
		slog.Warn("ui: load message costs", "conversation", string(conversationID), "error", err)
		return nil
	}
	return costs
}

func (s *ChatService) eventMessageStats(
	conversationID domain.ConversationID,
	messageID domain.MessageID,
	stats *domain.ReplyStats,
) *MessageStats {
	if stats == nil {
		return nil
	}
	var (
		createdAt time.Time
		updatedAt time.Time
	)
	conv, err := s.chat.GetConversation(context.Background(), conversationID)
	if err != nil {
		slog.Warn(
			"ui: load conversation for reply stats",
			"conversation", string(conversationID),
			"error", err,
		)
	} else if msg, ok := conv.Message(messageID); ok {
		createdAt = msg.CreatedAt()
		updatedAt = msg.UpdatedAt()
	}
	var cost *usagedomain.MessageCost
	if costs := s.messageCosts(conversationID); costs != nil {
		if found, ok := costs[string(messageID)]; ok {
			cost = &found
		}
	}
	return toMessageStats(stats, createdAt, updatedAt, cost)
}

func toMessageStats(
	stats *domain.ReplyStats,
	createdAt, updatedAt time.Time,
	cost *usagedomain.MessageCost,
) *MessageStats {
	if stats == nil {
		return nil
	}
	dto := &MessageStats{
		Model:         stats.Model,
		ProfileID:     stats.Profile,
		ModelMs:       stats.ModelTime().Milliseconds(),
		ToolMs:        stats.ToolTime().Milliseconds(),
		DecodeMs:      stats.DecodeTime().Milliseconds(),
		WallMs:        wallMs(createdAt, updatedAt),
		ContextWindow: stats.Window,
		Steps:         make([]ReplyStepStats, 0, len(stats.Steps)),
		ToolCalls:     make([]ToolCallStats, 0),
	}
	if cost != nil {
		costMicros := cost.Micros
		dto.CostMicros = &costMicros
		dto.CostBreakdown = &CostBreakdown{
			InputMicros:      int64Ptr(cost.Breakdown.InputMicros),
			CachedMicros:     int64Ptr(cost.Breakdown.CachedMicros),
			CacheWriteMicros: int64Ptr(cost.Breakdown.CacheWriteMicros),
			OutputMicros:     int64Ptr(cost.Breakdown.OutputMicros),
		}
	}
	if totals, ok := stats.Totals(); ok {
		tokens := tokenStats(totals)
		dto.Tokens = &tokens
	}
	if ttft, ok := stats.TTFT(); ok {
		ms := ttft.Milliseconds()
		dto.TTFTMs = &ms
	}
	if rate, ok := stats.DecodeTokensPerSec(); ok {
		dto.DecodeTokensPerSecond = &rate
	}
	if prompt, completion, ok := stats.LastStepTokens(); ok {
		used := int64(prompt + completion)
		dto.ContextTokens = &used
	}
	for _, step := range stats.Steps {
		stepDTO := ReplyStepStats{
			Kind:       string(step.Kind),
			Tool:       step.Tool,
			Failed:     step.Failed,
			DurationMs: step.Duration.Milliseconds(),
		}
		if step.Kind == domain.StepModel && step.FirstOutput > 0 {
			ms := step.FirstOutput.Milliseconds()
			stepDTO.TTFTMs = &ms
		}
		if step.UsageKnown {
			tokens := tokenStats(step.Usage)
			stepDTO.Tokens = &tokens
		}
		dto.Steps = append(dto.Steps, stepDTO)
	}
	for _, call := range stats.ToolCalls() {
		dto.ToolCalls = append(dto.ToolCalls, ToolCallStats{
			Name:    call.Name,
			Count:   call.Count,
			Failed:  call.Failed,
			TotalMs: call.Total.Milliseconds(),
		})
	}
	return dto
}

func tokenStats(usage domain.Usage) TokenStats {
	return TokenStats{
		Prompt:       usage.PromptTokens,
		Completion:   usage.CompletionTokens,
		Total:        usage.PromptTokens + usage.CompletionTokens,
		CachedPrompt: usage.CachedPromptTokens,
		CacheWrite:   usage.CacheWriteTokens,
		Reasoning:    usage.ReasoningTokens,
	}
}

func contextFromStats(stats *domain.ReplyStats) *ContextOccupancy {
	if stats == nil {
		return nil
	}
	prompt, completion, ok := stats.LastStepTokens()
	if !ok {
		return nil
	}
	return &ContextOccupancy{
		UsedTokens:   prompt + completion,
		WindowTokens: stats.Window,
	}
}

func wallMs(createdAt, updatedAt time.Time) int64 {
	if createdAt.IsZero() || updatedAt.Before(createdAt) {
		return 0
	}
	return updatedAt.Sub(createdAt).Milliseconds()
}

func int64Ptr(v int64) *int64 { return &v }
