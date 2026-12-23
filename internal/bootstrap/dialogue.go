package bootstrap

import (
	"context"
	"errors"
	"fmt"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

// dialogueAdapter adapts conversation/app.Service to voice/ports.Dialogue.
type dialogueAdapter struct {
	service *conversationapp.Service
}

var _ voiceports.Dialogue = (*dialogueAdapter)(nil)

func (a *dialogueAdapter) SendMessage(ctx context.Context, conversationID, text, directive string) (voiceports.DialogueStream, error) {
	id, err := convdomain.ParseConversationID(conversationID)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", voiceports.ErrDialogueNotFound, err)
	}
	stream, err := a.service.SendMessage(ctx, conversationapp.SendMessageCommand{
		ConversationID: id,
		Text:           text,
		Directive:      directive,
	})
	if err != nil {
		return nil, mapDialogueError(err)
	}
	return &dialogueStream{stream: stream}, nil
}

func (a *dialogueAdapter) RecordAssistantMessage(ctx context.Context, conversationID, text string) (string, error) {
	id, err := convdomain.ParseConversationID(conversationID)
	if err != nil {
		return "", fmt.Errorf("%w: %w", voiceports.ErrDialogueNotFound, err)
	}
	messageID, err := a.service.RecordAssistantMessage(ctx, id, text)
	if err != nil {
		return "", mapDialogueError(err)
	}
	return string(messageID), nil
}

func (a *dialogueAdapter) Messages(ctx context.Context, conversationID string, limit int) ([]voiceports.DialogueMessage, error) {
	id, err := convdomain.ParseConversationID(conversationID)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", voiceports.ErrDialogueNotFound, err)
	}
	conv, err := a.service.GetConversation(ctx, id)
	if err != nil {
		return nil, mapDialogueError(err)
	}
	if limit <= 0 {
		return []voiceports.DialogueMessage{}, nil
	}
	messages := conv.Messages()
	start := len(messages) - limit
	if start < 0 {
		start = 0
	}
	out := make([]voiceports.DialogueMessage, 0, len(messages)-start)
	for _, m := range messages[start:] {
		out = append(out, voiceports.DialogueMessage{
			Role: string(m.Role()),
			Text: m.Text(),
		})
	}
	return out, nil
}

func mapDialogueError(err error) error {
	if errors.Is(err, convports.ErrNotFound) {
		return fmt.Errorf("%w: %w", voiceports.ErrDialogueNotFound, err)
	}
	return err
}

type dialogueStream struct {
	stream conversationapp.ReplyStream
}

var _ voiceports.DialogueStream = (*dialogueStream)(nil)

func (s *dialogueStream) Recv() (voiceports.DialogueEvent, error) {
	ev, err := s.stream.Recv()
	if err != nil {
		return voiceports.DialogueEvent{}, err
	}
	return voiceports.DialogueEvent{
		Kind:           mapDialogueEventKind(ev.Kind),
		MessageID:      string(ev.MessageID),
		Delta:          ev.Delta,
		Text:           ev.Text,
		Err:            ev.Err,
		ConversationID: string(ev.ConversationID),
		Title:          ev.Title,
	}, nil
}

func (s *dialogueStream) Close() error {
	return s.stream.Close()
}

func mapDialogueEventKind(kind conversationapp.ReplyEventKind) voiceports.DialogueEventKind {
	switch kind {
	case conversationapp.ReplyStarted:
		return voiceports.DialogueStarted
	case conversationapp.ReplyDelta:
		return voiceports.DialogueDelta
	case conversationapp.ReplyDone:
		return voiceports.DialogueDone
	case conversationapp.ReplyFailed:
		return voiceports.DialogueFailed
	case conversationapp.ReplyCancelled:
		return voiceports.DialogueCancelled
	case conversationapp.ReplyConversationCreated:
		return voiceports.DialogueConversationCreated
	default:
		return voiceports.DialogueEventKind(kind)
	}
}
