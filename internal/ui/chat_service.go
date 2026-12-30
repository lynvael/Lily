package ui

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

// ChatBackend is the dialogue API consumed by ChatService. SendMessage goes
// through Lily and returns the stable reply ID; reply events are delivered by
// the shared reply reader through ReplyEventSink.
type ChatBackend interface {
	SendMessage(ctx context.Context, text string) (domain.MessageID, error)
	GetHistory(ctx context.Context, query ports.HistoryPageQuery) (ports.HistoryPage, error)
	CancelReply(ctx context.Context, replyID domain.MessageID) error
	LatestAssistantStats(ctx context.Context) (*domain.ReplyStats, error)
}

// MessageCostsBackend resolves per-message estimated cost and its breakdown
// (micro-USD) for the requested message ids without reading the full ledger.
type MessageCostsBackend interface {
	MessageCosts(ctx context.Context, messageIDs []string) (map[string]usagedomain.MessageCost, error)
}

// ChatOption configures ChatService.
type ChatOption func(*ChatService)

// WithMessageCosts attaches the metering ledger lookup used to fill
// MessageStats.CostMicros.
func WithMessageCosts(backend MessageCostsBackend) ChatOption {
	return func(s *ChatService) { s.costs = backend }
}

// ChatService binds dialogue use cases to the frontend history page.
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

// SendMessage sends one user text through Lily and returns the stable reply ID.
// Reply progress reaches the frontend through reply.* events from the shared
// reader.
func (s *ChatService) SendMessage(text string) (string, error) {
	replyID, err := s.chat.SendMessage(context.Background(), text)
	if err != nil {
		return "", fmt.Errorf("ui: send message: %w", err)
	}
	return string(replyID), nil
}

// GetHistory returns one keyset page of the dialogue with opaque cursors.
// direction is "older" or "newer" (empty defaults to "older"); limit <= 0 uses
// the default and is clamped to the maximum.
func (s *ChatService) GetHistory(cursor string, direction string, limit int) (HistoryPage, error) {
	query, err := ports.NormalizeHistoryPageQuery(cursor, ports.PageDirection(direction), limit)
	if err != nil {
		return HistoryPage{}, fmt.Errorf("ui: get history: %w", err)
	}
	page, err := s.chat.GetHistory(context.Background(), query)
	if err != nil {
		return HistoryPage{}, fmt.Errorf("ui: get history: %w", err)
	}
	messages := make([]Message, 0, len(page.Messages))
	ids := make([]string, 0, len(page.Messages))
	for _, item := range page.Messages {
		ids = append(ids, string(item.Message.ID()))
	}
	costs := loadMessageCosts(s.costs, ids)
	for _, item := range page.Messages {
		var statsDTO *MessageStats
		if stats := item.Message.Stats(); stats != nil {
			var cost *usagedomain.MessageCost
			if costs != nil {
				if found, ok := costs[string(item.Message.ID())]; ok {
					cost = &found
				}
			}
			statsDTO = toMessageStats(stats, item.Message.CreatedAt(), item.Message.UpdatedAt(), cost)
		}
		messages = append(messages, toMessageDTO(item.Message, statsDTO))
	}
	latest, err := s.chat.LatestAssistantStats(context.Background())
	if err != nil {
		return HistoryPage{}, fmt.Errorf("ui: get history context: %w", err)
	}
	return HistoryPage{
		Messages:    messages,
		OlderCursor: page.OlderCursor,
		NewerCursor: page.NewerCursor,
		Context:     contextFromStats(latest),
	}, nil
}

// CancelReply requests cancellation of the active generation identified by the
// stable reply ID; stale or already-finished ids are safe no-ops.
func (s *ChatService) CancelReply(replyID string) error {
	parsed, err := domain.ParseMessageID(replyID)
	if err != nil {
		return fmt.Errorf("ui: cancel reply: %w", err)
	}
	if err := s.chat.CancelReply(context.Background(), parsed); err != nil {
		return fmt.Errorf("ui: cancel reply %s: %w", replyID, err)
	}
	return nil
}

// ReplyEventSink translates shared reply reader events into Wails reply.*
// events for both text and voice turns.
type ReplyEventSink struct {
	emitter EventEmitter
	costs   MessageCostsBackend
}

func NewReplyEventSink(emitter EventEmitter, costs MessageCostsBackend) *ReplyEventSink {
	return &ReplyEventSink{emitter: emitter, costs: costs}
}

func (s *ReplyEventSink) emit(name string, data any) {
	if s.emitter == nil {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			slog.Error("ui: reply event emitter panic", "event", name, "panic", recovered)
		}
	}()
	s.emitter.Emit(name, data)
}

// EmitReplyEvent maps one conversation reply event to its Wails event. The
// caller (shared reply reader) invokes it once per event for every turn.
func (s *ReplyEventSink) EmitReplyEvent(ev conversationapp.ReplyEvent) {
	switch ev.Kind {
	case conversationapp.ReplyStarted:
		s.emit(EventReplyStarted, ReplyStartedPayload{
			MessageID: string(ev.MessageID),
		})
	case conversationapp.ReplyDelta:
		s.emit(EventReplyDelta, ReplyDeltaPayload{
			MessageID: string(ev.MessageID),
			Delta:     ev.Delta,
		})
		s.emitActivity(ev)
	case conversationapp.ReplyReasoning:
		s.emit(EventReplyReasoning, ReplyReasoningPayload{
			MessageID: string(ev.MessageID),
			Delta:     ev.Reasoning,
		})
		s.emitActivity(ev)
	case conversationapp.ReplyToolCall:
		if ev.ToolCall == nil {
			s.emitActivity(ev)
			return
		}
		s.emit(EventReplyTool, ReplyToolCallPayload{
			MessageID: string(ev.MessageID),
			Call:      toMessageToolCall(*ev.ToolCall),
		})
		s.emitActivity(ev)
	case conversationapp.ReplyDone:
		s.emitActivity(ev)
		s.emit(EventReplyDone, ReplyDonePayload{
			MessageID: string(ev.MessageID),
			Text:      ev.Text,
			Stats:     s.eventMessageStats(ev),
		})
	case conversationapp.ReplyFailed:
		s.emitActivity(ev)
		s.emit(EventReplyFailed, ReplyFailedPayload{
			MessageID: string(ev.MessageID),
			Error:     errorText(ev.Err),
			Stats:     s.eventMessageStats(ev),
		})
	case conversationapp.ReplyCancelled:
		s.emitActivity(ev)
		s.emit(EventReplyCancelled, ReplyCancelledPayload{
			MessageID: string(ev.MessageID),
			Stats:     s.eventMessageStats(ev),
		})
	default:
		s.emitActivity(ev)
	}
}

func (s *ReplyEventSink) emitActivity(ev conversationapp.ReplyEvent) {
	if len(ev.ActivityEntries) == 0 && len(ev.ActivityRounds) == 0 {
		return
	}
	s.emit(EventReplyActivity, ReplyActivityPayload{
		MessageID: string(ev.MessageID),
		Entries:   toMessageActivityEntries(ev.ActivityEntries),
		Rounds:    toMessageActivityRounds(ev.ActivityRounds),
	})
}

func errorText(err error) string {
	if err == nil {
		return "reply failed"
	}
	return err.Error()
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

func loadMessageCosts(
	backend MessageCostsBackend,
	messageIDs []string,
) map[string]usagedomain.MessageCost {
	if backend == nil || len(messageIDs) == 0 {
		return nil
	}
	costs, err := backend.MessageCosts(context.Background(), messageIDs)
	if err != nil {
		slog.Warn("ui: load message costs", "messages", len(messageIDs), "error", err)
		return nil
	}
	return costs
}

func (s *ReplyEventSink) eventMessageStats(ev conversationapp.ReplyEvent) *MessageStats {
	if ev.Stats == nil {
		return nil
	}
	var cost *usagedomain.MessageCost
	ids := []string{string(ev.MessageID)}
	if costs := loadMessageCosts(s.costs, ids); costs != nil {
		if found, ok := costs[string(ev.MessageID)]; ok {
			cost = &found
		}
	}
	return toMessageStats(ev.Stats, ev.CreatedAt, ev.UpdatedAt, cost)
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
