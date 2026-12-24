package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

// ChatBackend is the conversation app API consumed by ChatService.
type ChatBackend interface {
	CreateConversation(ctx context.Context, title string) (domain.Conversation, error)
	SendMessage(ctx context.Context, cmd conversationapp.SendMessageCommand) (conversationapp.ReplyStream, error)
	GetConversation(ctx context.Context, id domain.ConversationID) (domain.Conversation, error)
	ListConversations(ctx context.Context) ([]ports.ConversationSummary, error)
	DeleteConversation(ctx context.Context, id domain.ConversationID) error
	CancelGeneration(ctx context.Context, id domain.ConversationID) error
}

// ChatService binds conversation use cases to the frontend.
type ChatService struct {
	chat    ChatBackend
	emitter EventEmitter
}

func NewChatService(chat ChatBackend, emitter EventEmitter) *ChatService {
	return &ChatService{chat: chat, emitter: emitter}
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
	return toConversationDTO(conv), nil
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
	return toConversationDTO(conv), nil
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
	for {
		ev, err := stream.Recv()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				s.emit(EventReplyFailed, ReplyFailedPayload{
					ConversationID: string(conversationID),
					Error:          err.Error(),
				})
			}
			return
		}
		switch ev.Kind {
		case conversationapp.ReplyDelta:
			s.emit(EventReplyDelta, ReplyDeltaPayload{
				ConversationID: string(conversationID),
				MessageID:      string(ev.MessageID),
				Delta:          ev.Delta,
			})
		case conversationapp.ReplyDone:
			s.emit(EventReplyDone, ReplyDonePayload{
				ConversationID: string(conversationID),
				MessageID:      string(ev.MessageID),
				Text:           ev.Text,
			})
		case conversationapp.ReplyFailed:
			s.emit(EventReplyFailed, ReplyFailedPayload{
				ConversationID: string(conversationID),
				MessageID:      string(ev.MessageID),
				Error:          errorText(ev.Err),
			})
		case conversationapp.ReplyCancelled:
			s.emit(EventReplyCancelled, ReplyCancelledPayload{
				ConversationID: string(conversationID),
				MessageID:      string(ev.MessageID),
			})
		case conversationapp.ReplyConversationCreated:
			s.emit(EventConversationCreated, ConversationCreatedPayload{
				ConversationID: string(ev.ConversationID),
				Title:          ev.Title,
			})
		}
	}
}

func errorText(err error) string {
	if err == nil {
		return "reply failed"
	}
	return err.Error()
}

func toConversationDTO(conv domain.Conversation) Conversation {
	messages := conv.Messages()
	out := Conversation{
		ID:        string(conv.ID()),
		Title:     conv.Title(),
		CreatedAt: conv.CreatedAt(),
		UpdatedAt: conv.UpdatedAt(),
		Messages:  make([]Message, 0, len(messages)),
	}
	for _, m := range messages {
		out.Messages = append(out.Messages, Message{
			ID:        string(m.ID()),
			Role:      string(m.Role()),
			Content:   m.Text(),
			Status:    string(m.Status()),
			CreatedAt: m.CreatedAt(),
			UpdatedAt: m.UpdatedAt(),
		})
	}
	return out
}
