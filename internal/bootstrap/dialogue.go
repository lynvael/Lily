package bootstrap

import (
	"context"
	"errors"
	"fmt"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	lilyapp "github.com/lynvael/Lily/internal/lily/app"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

// dialogueAdapter adapts voice/ports.Dialogue to the shared Lily entry for
// sending and directly to conversation/app.Service for history.
type dialogueAdapter struct {
	conversations *conversationapp.Service
	lily          *lilyapp.Service[conversationapp.ReplyStream]
}

var _ voiceports.Dialogue = (*dialogueAdapter)(nil)

func newDialogueAdapter(
	conversations *conversationapp.Service,
	lily *lilyapp.Service[conversationapp.ReplyStream],
) *dialogueAdapter {
	return &dialogueAdapter{conversations: conversations, lily: lily}
}

func (a *dialogueAdapter) SendMessages(
	ctx context.Context,
	conversationID string,
	texts []string,
	directive string,
) (voiceports.DialogueStream, error) {
	id, err := convdomain.ParseConversationID(conversationID)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", voiceports.ErrDialogueNotFound, err)
	}
	stream, err := a.lily.SendMessages(ctx, lilyapp.SendMessagesCommand{
		ConversationID: string(id),
		Texts:          texts,
		Directive:      directive,
	})
	if err != nil {
		return nil, mapDialogueError(err)
	}
	return &dialogueStream{stream: stream}, nil
}

func (a *dialogueAdapter) Messages(ctx context.Context, conversationID string, limit int) ([]voiceports.DialogueMessage, error) {
	id, err := convdomain.ParseConversationID(conversationID)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", voiceports.ErrDialogueNotFound, err)
	}
	conv, err := a.conversations.GetConversation(ctx, id)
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
	for {
		ev, err := s.stream.Recv()
		if err != nil {
			return voiceports.DialogueEvent{}, err
		}
		// Reasoning and tool-call events stay out of the voice bridge (and its
		// spool); voice turns read the artifacts from the conversation instead.
		if ev.Kind == conversationapp.ReplyReasoning || ev.Kind == conversationapp.ReplyToolCall {
			continue
		}
		// ReplyConversationCreated's Exchange snapshot is text-UI-only: voice
		// follows the move metadata and reads artifacts through Messages.
		return voiceports.DialogueEvent{
			Kind:                 mapDialogueEventKind(ev.Kind),
			MessageID:            string(ev.MessageID),
			UserMessageIDs:       userMessageIDs(ev.UserMessageIDs),
			Delta:                ev.Delta,
			Text:                 ev.Text,
			Err:                  ev.Err,
			ConversationID:       string(ev.ConversationID),
			Title:                ev.Title,
			OriginConversationID: string(ev.OriginConversationID),
			OriginDeleted:        ev.OriginDeleted,
		}, nil
	}
}

func userMessageIDs(ids []convdomain.MessageID) []string {
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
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
